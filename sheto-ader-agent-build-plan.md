# ሸጦ አደር (Sheto Ader) Backend: Agent Build Plan

Backend for an Ethiopian SME finance mobile app: shops, hotels, cafes and restaurants. It handles bank/wallet receipt verification, daily money organization, credit, teams, subscriptions, and a platform admin portal.

**Stack:** Go + Gin + PostgreSQL 16. Docker-first local development. No Redis. Modular monolith with two binaries: `api` and `worker`.

---

## A. Instructions to the coding agent

1. Build in milestone order (section K). Do not start a milestone until the previous milestone's acceptance criteria pass.
2. Use Docker for all development, tests, linting, migrations and load tests. The host machine only needs Docker, Git and an editor.
3. Make small commits, one per task. Write tests in the same commit as the code.
4. Use the defaults in section B. Do not stop to ask questions. Anything undecided has a default or a pluggable interface.
5. Never invent bank endpoints, headers, field names, response shapes or secrets. Use only section H. Where section H says *not stated*, implement the parser against a fixture file supplied in `fixtures/<provider>/`. If the fixture is missing, register the variant as `needs_sample`, disabled for shops, and skip parser tests with a clear message.
6. Never publish a provider variant without a fixture set containing: success, not_found, and where relevant old receipt.
7. Never fetch a user-supplied URL. Build every outbound URL from a variant template with validated parameters and a host:port allowlist.
8. Keep the architecture simple: no microservices, no message broker, no ORM on hot paths, no Redis, no sharding.
9. Every query on tenant data takes `business_id` from the verified token, never from the request body.
10. Never log OCR text, phone numbers, account numbers, passwords, tokens, raw bank responses or screenshots.
11. All money is `int64` santim. Time is stored in UTC. Business date is computed in `Africa/Addis_Ababa`.
12. Every write is retry-safe. Follow section F.1 exactly.
13. Never say "fake" unless the bank clearly said no such payment exists. Use "could not confirm" when the bank is down, the format changed, or the response is inconclusive.
14. The screenshot is never the truth. The bank endpoint queried by the backend decides.

### Non-goals

Do not build: microservices, Kafka, GraphQL, Redis, GORM, server-side OCR, SMS reading, late fees on credit, inventory, payroll, multi-currency.

### Milestone overview

| ID | Milestone | Outcome |
|---|---|---|
| M0 | Foundation | Docker dev environment, repo, CI, config, DB, migrations, health |
| M1 | Identity | Phone auth, teams, tenancy, OTP, audit |
| M2 | Request infrastructure | Idempotency, rate limits, sync log |
| M3 | Money core | Accounts, sales, ledger, rollups, day report, closing |
| M4 | Verification engine | Registry, fetcher, parsers, matcher, claims, API |
| M5 | Providers wave 1 | Telebirr, CBE current + legacy, BOA, Dashen, Awash |
| M6 | Credit | Customers, credits, repayments, statements, aging |
| M7 | Subscriptions | Plans, prices, orders, payment verification, lifecycle |
| M8 | Admin API | Platform admin endpoints, 2FA, audit, provider management |
| M9 | Admin portal | Mobile-first PWA |
| M10 | Providers wave 2 + health | CBE Birr, Siinqee, Wegagen, Bunna, ZamZam, M-Pesa, probes |
| M11 | Hardening | Load tests, security review, backups, pilot |

---

## B. Product scope and defaults

### Product scope

1. **Receipt verification on sale.** Input is a QR payload from a bank app receipt, or OCR text from a screenshot, SMS or USSD confirmation panel. The mobile app decodes QR and runs OCR on device. The backend identifies the bank, contacts it, parses the receipt, and decides whether it is real, paid to this business, recent and unused.
2. **Daily money organization.** Per bank, wallet and cash, plus credit given; day closing with cash count.
3. **Credit registry.** Customer, date taken, total, payments, remaining balance, statement.
4. **Split payments.** Cash, bank, wallet and credit can be combined on one sale.
5. **Phone-number identity.** Login by phone + password; multiple team members per business.
6. **Subscriptions.** 1, 3, 6 and 12 months, paid by CBE/Telebirr transfer and verified by receipt scan.
7. **Platform admin portal.** Mobile-friendly PWA for businesses, users, plans, expiry, history, pricing, providers and security events.
8. **Bank changes are backend config changes.** No mobile release for URL, regex, headers, field mapping, mask rules or extra inputs.

### Defaults

All values below live in settings tables or platform settings and are editable by admins/owners where stated.

| Setting | Default |
|---|---|
| Currency / unit | ETB, stored as `int64` santim, `1 ETB = 100 santim` |
| Time zone | `Africa/Addis_Ababa`, UTC+3, no DST; store UTC |
| Business day cutoff | `00:00`; per business, e.g. `04:00` for bars |
| Receipt freshness, sales | `120` minutes |
| Receipt freshness, credit repayments | `48` hours |
| Unverified policy | `manager` |
| Scan-abuse alert threshold | `5` rejected scans per user per hour |
| Access token / refresh token | `15 minutes` / `30 days` |
| Refresh reuse grace | `30 seconds` |
| Password | minimum 8 characters, Argon2id |
| Login lockout | 5 failures per phone, then exponential backoff starting at 1 minute, capped at 15 minutes |
| OTP | 6 digits, 10 minutes, 5 attempts |
| Verification sync budget | 8 seconds, then `202` and the app polls |
| Idempotency key retention | 7 days |
| Raw bank data retention, `raw_min` | 90 days |
| Subscription screenshot retention | 12 months |
| Trial | 14 days, platform setting `trial_days`; `0` disables |
| Subscription grace | 7 days of full access, then read-only; never delete data |
| Name match thresholds | Jaccard token similarity: `>= 0.6` match, `>= 0.3` partial, else mismatch |
| Provider default egress | `default`; `et` for geo-restricted variants |
| Per-user verification rate | `30/minute` |
| Daily summary reconciliation | nightly |

### Subscription seed prices

ETB, plan × months.

| Plan | Users | 1 | 3 | 6 | 12 |
|---|---:|---:|---:|---:|---:|
| Starter | 1 | 700 | 1,800 | 3,300 | 6,000 |
| Basic | 2 | 950 | 2,400 | 4,400 | 8,000 |
| Business | 5 | 1,000 | 2,700 | 5,000 | 9,000 |
| Growth | 10 | 1,200 | 3,200 | 6,000 | 11,000 | 
| Unlimited | unlimited | 1,500 | 4,000 | 7,500 | 14,000 |

---

## C. Stack, conventions and Docker development

### Libraries

| Concern | Choice |
|---|---|
| Language | Latest stable Go, pinned in Dockerfile |
| HTTP | `gin-gonic/gin`, `go-playground/validator` |
| DB | PostgreSQL 16, `jackc/pgx/v5`, `sqlc`, `pressly/goose/v3` |
| IDs | UUIDv7, `google/uuid` |
| Auth | `golang.org/x/crypto/argon2`, `golang-jwt/jwt/v5` EdDSA/Ed25519, `pquerna/otp` for admin TOTP |
| Jobs | `riverqueue/river`, Postgres-backed |
| Resilience | `golang.org/x/sync/singleflight`, `sony/gobreaker`, `golang.org/x/time/rate`, semaphores |
| Parsing | `tidwall/gjson`, `PuerkitoBio/goquery`, poppler `pdftotext` subprocess |
| API contract | OpenAPI 3 + `oapi-codegen` Gin server stubs |
| Observability | `log/slog` JSON, Prometheus client, `getsentry/sentry-go` |
| Tests | `testing`, `testify`, `testcontainers-go`, `k6` |
| Lint / security | `golangci-lint`, `govulncheck` |
| Deploy | Docker, Caddy, WAL-G or pgBackRest |

### Conventions

- JSON field names are `snake_case`.
- Every money field ends with `_santim` and is an integer.
- Timestamps are RFC 3339 UTC.
- `business_date` is `YYYY-MM-DD` in Addis time.
- IDs are UUIDv7. The phone generates IDs for sales, payment lines, credit entries and verification `client_id`.
- Pagination: `?limit=50&cursor=<opaque>`, response includes `next_cursor`. Keyset only, never `OFFSET`.
- Request headers: `Authorization: Bearer`, `Idempotency-Key`, `X-Device-Id`, `X-App-Version`, `Accept-Language`.
- Error envelope:

```json
{
  "error": {
    "code": "SEAT_LIMIT_REACHED",
    "message": "Seat limit reached",
    "details": {},
    "request_id": "01J..."
  }
}
```

- `code` is stable and machine-readable. The app translates it to Amharic, Afan Oromo or English.
- Configuration is environment-based. Required: `DATABASE_URL`, `JWT_PRIVATE_KEY`, `JWT_PUBLIC_KEY`, `DATA_ENCRYPTION_KEY`, `SMS_PROVIDER`, `APP_ENV`. Optional: `ET_PROXY_URL`, `SENTRY_DSN`.
- Interfaces with stub implementations: `SmsSender` log-only, `PushSender` log-only, `ObjectStore` local disk.
- Graceful shutdown, request IDs, panic recovery, structured access logs without sensitive fields.

### Docker-first development

Use Docker for every local development operation. Do not require developers to install Go, PostgreSQL, poppler, Node or migration tools on the host.

Host requirements:

- Docker Engine 24+ or Docker Desktop with Compose v2.
- Git.
- Editor.
- On Windows, enable Docker Desktop WSL2 integration.

Development services:

| Service | Purpose | Host port |
|---|---|---:|
| `postgres` | PostgreSQL 16 with named volume | `5432` |
| `migrate` | Goose migration runner, exits after success | none |
| `api` | Gin API with hot restart/watch | `8080` |
| `worker` | River workers and periodic jobs | none |
| `admin-web` | React + Vite + TypeScript admin PWA | `5173` |
| `test` | Go test runner | none |
| `tools` | psql, key generation, maintenance scripts | none |
| `k6` | load tests against `api:8080` | none |

Do not add Redis, Kafka or a separate queue service to Compose. River uses Postgres tables.

Root Docker files:

- `Dockerfile`: multi-stage build with targets `base`, `dev-api`, `api`, `worker`, `migrate`, `test`.
- `web/admin/Dockerfile`: Vite dev and production targets.
- `docker-compose.yml`: development stack.
- `docker-compose.prod.yml`: production deployment with Caddy, not used for normal development.
- `.dockerignore`: excludes `.git`, `.env`, `node_modules`, `var`, local secrets and coverage files.
- `.env.example`: committed. `.env` is never committed.
- `Makefile`: wraps all common Docker commands.

`Dockerfile` requirements:

- Use a pinned stable Go image.
- Install `ca-certificates`, `tzdata` and `poppler-utils` in runtime/dev images that parse PDFs.
- Build a static Go binary for production targets.
- Run as non-root.
- Copy migrations, seeds and fixtures into the image where needed.
- Use build cache and module cache volumes in development.

Example `docker-compose.yml` shape:

```yaml
services:
  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_USER: sheto
      POSTGRES_PASSWORD: sheto
      POSTGRES_DB: sheto
    ports:
      - "5432:5432"
    volumes:
      - postgres_data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U sheto -d sheto"]
      interval: 3s
      timeout: 3s
      retries: 20

  migrate:
    build:
      context: .
      target: migrate
    env_file: .env
    depends_on:
      postgres:
        condition: service_healthy
    command: ["up"]

  api:
    build:
      context: .
      target: dev-api
    env_file: .env
    ports:
      - "8080:8080"
      - "9090:9090"
    depends_on:
      migrate:
        condition: service_completed_successfully
    volumes:
      - .:/src
      - go_cache:/go/pkg/mod
    command: ["go", "run", "./cmd/api"]

  worker:
    build:
      context: .
      target: dev-api
    env_file: .env
    depends_on:
      migrate:
        condition: service_completed_successfully
    volumes:
      - .:/src
      - go_cache:/go/pkg/mod
    command: ["go", "run", "./cmd/worker"]

  admin-web:
    build:
      context: ./web/admin
      target: dev
    ports:
      - "5173:5173"
    volumes:
      - ./web/admin:/app
      - admin_node_modules:/app/node_modules

  test:
    build:
      context: .
      target: test
    env_file: .env
    depends_on:
      postgres:
        condition: service_healthy
    volumes:
      - .:/src
      - go_cache:/go/pkg/mod
    command: ["go", "test", "./..."]

  tools:
    image: alpine:3.20
    volumes:
      - .:/work
    working_dir: /work

volumes:
  postgres_data:
  go_cache:
  admin_node_modules:
```

Required Make targets:

| Command | Action |
|---|---|
| `make env` | Copy `.env.example` to `.env` if missing |
| `make keys` | Generate Ed25519 JWT keys and `DATA_ENCRYPTION_KEY` through Docker into untracked local files |
| `make dev` | Start `postgres`, run migrations, start `api`, `worker`, `admin-web` |
| `make dev-watch` | Same as `make dev` plus `docker compose watch` for hot reload |
| `make stop` | Stop containers without deleting DB volume |
| `make down` | Stop and remove containers |
| `make reset-db` | Stop services, remove `postgres_data`, start fresh |
| `make migrate` | Run `docker compose run --rm migrate up` |
| `make migrate-down` | Run `docker compose run --rm migrate down` |
| `make psql` | Open psql inside the `postgres` service |
| `make test` | Run all Go tests through Docker |
| `make test-integration` | Run integration tests through Docker with testcontainers |
| `make lint` | Run `golangci-lint` through Docker |
| `make vuln` | Run `govulncheck` through Docker |
| `make sqlc` | Regenerate sqlc code through Docker |
| `make oapi` | Regenerate OpenAPI stubs through Docker |
| `make k6` | Run k6 load tests against `api:8080` |

`.env.example` defaults:

```env
APP_ENV=dev
DATABASE_URL=postgres://sheto:sheto@postgres:5432/sheto?sslmode=disable
JWT_PRIVATE_KEY=/src/secrets/jwt_private.pem
JWT_PUBLIC_KEY=/src/secrets/jwt_public.pem
DATA_ENCRYPTION_KEY=/src/secrets/data_encryption_key.b64
SMS_PROVIDER=log
PUSH_PROVIDER=log
OBJECT_STORE=local
OBJECT_STORE_DIR=/src/var/objects
ET_PROXY_URL=
SENTRY_DSN=
TRIAL_DAYS=14
HTTP_PORT=8080
METRICS_PORT=9090
```

Development rules:

- Inside Compose, the DB host is `postgres`, not `localhost`.
- From the host, the DB is available at `localhost:5432`.
- `migrate` must finish before `api` and `worker` start.
- River tables are installed by `cmd/migrate`, not manually.
- Use the local disk object store under `var/objects`; mount it for persistence.
- `admin-web` proxies `/admin/v1` to `api:8080` inside the Compose network.
- Caddy is production only. Development uses plain HTTP.
- CI uses the same Docker images for lint, tests and code generation to avoid host drift.
- Testcontainers tests require Docker. They spawn their own ephemeral Postgres database.

---

## D. Repository layout

```text
cmd/
  api/                main for the HTTP API
  worker/             main for River workers and periodic jobs
  migrate/            goose runner, includes River tables

internal/
  platform/           config, db, logger, middleware, errors, idempotency, ratelimit, crypto, clock
  auth/               register, login, refresh, otp, devices
  business/           businesses, settings, memberships, team
  money/              money_accounts, ledger, rollups
  sales/              sales, sale_payments, void
  closing/            day report, day closing
  credit/             customers, credits, entries, statements, aging
  subscription/       plans, prices, orders, payments, entitlements
  verify/
    engine.go
    detector.go
    registry.go
    fetcher.go
    claims.go
    matcher.go
    redact.go
    parsers/          json.go, html_labels.go, pdf_labels.go, pdf_positional.go
    hooks/            telebirr_qr.go, dashen_qr.go, wegagen.go, zamzam.go, bunna.go, cbe_dashed.go
    probe/            health probes
  admin/              admin auth, dashboard, businesses, payments, pricing, providers, security events
  audit/              append-only audit writer
  notify/             push + SMS dispatch
  sync/               change_log, push/pull

api/openapi.yaml      source of truth for the HTTP contract
db/migrations/        goose SQL migrations
db/queries/           sqlc query files
providers/seed/       provider and variant seed JSON
fixtures/             per-provider redacted samples + expected parse output
web/admin/            React + Vite + TypeScript admin PWA
deploy/               production Dockerfile helpers, Caddyfile, backup scripts
tests/k6/             load test scripts

Dockerfile
docker-compose.yml
docker-compose.prod.yml
Makefile
.env.example
.dockerignore
```

---

## E. Database schema

Create ordered Goose migrations. Add `created_at timestamptz NOT NULL DEFAULT now()` where not shown. Use `bigint` for all money. The application DB role must not have `UPDATE`/`DELETE` on `money_movements` or `audit_log`, and must not be able to delete `receipt_claims`.

### E.1 Identity and tenancy

```sql
CREATE TABLE users (
  id uuid PRIMARY KEY,
  phone text NOT NULL UNIQUE CHECK (phone ~ '^\+251[79][0-9]{8}$'),
  password_hash text NOT NULL,
  name text NOT NULL,
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','disabled')),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE businesses (
  id uuid PRIMARY KEY,
  name text NOT NULL,
  type text NOT NULL CHECK (type IN ('shop','hotel','cafe','restaurant','other')),
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','suspended')),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE business_settings (
  business_id uuid PRIMARY KEY REFERENCES businesses(id),
  day_cutoff time NOT NULL DEFAULT '00:00',
  freshness_minutes int NOT NULL DEFAULT 120 CHECK (freshness_minutes BETWEEN 5 AND 1440),
  repayment_window_hours int NOT NULL DEFAULT 48 CHECK (repayment_window_hours BETWEEN 1 AND 720),
  unverified_policy text NOT NULL DEFAULT 'manager' CHECK (unverified_policy IN ('none','manager','cashier')),
  scan_alert_threshold int NOT NULL DEFAULT 5
);

CREATE TABLE memberships (
  business_id uuid NOT NULL REFERENCES businesses(id),
  user_id uuid NOT NULL REFERENCES users(id),
  role text NOT NULL CHECK (role IN ('owner','manager','cashier')),
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','removed')),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (business_id, user_id)
);

CREATE UNIQUE INDEX memberships_one_owner
  ON memberships (business_id)
  WHERE role = 'owner' AND status = 'active';

CREATE TABLE devices (
  id uuid PRIMARY KEY,
  user_id uuid NOT NULL REFERENCES users(id),
  platform text,
  app_version text,
  push_token text,
  last_seen_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE refresh_tokens (
  id uuid PRIMARY KEY,
  subject_type text NOT NULL CHECK (subject_type IN ('user','admin')),
  subject_id uuid NOT NULL,
  device_id uuid,
  family_id uuid NOT NULL,
  token_hash bytea NOT NULL UNIQUE,
  expires_at timestamptz NOT NULL,
  rotated_at timestamptz,
  replaced_by uuid,
  revoked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE login_attempts (
  phone text NOT NULL,
  ip inet,
  ok boolean NOT NULL,
  at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX login_attempts_phone_at ON login_attempts (phone, at DESC);

CREATE TABLE otp_codes (
  id uuid PRIMARY KEY,
  phone text NOT NULL,
  purpose text NOT NULL,
  code_hash bytea NOT NULL,
  expires_at timestamptz NOT NULL,
  attempts int NOT NULL DEFAULT 0,
  consumed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE platform_admins (
  id uuid PRIMARY KEY,
  phone text NOT NULL UNIQUE,
  name text NOT NULL,
  password_hash text NOT NULL,
  role text NOT NULL CHECK (role IN ('super_admin','finance','support')),
  totp_secret_enc bytea,
  totp_enabled boolean NOT NULL DEFAULT false,
  status text NOT NULL DEFAULT 'active',
  created_at timestamptz NOT NULL DEFAULT now()
);
```

### E.2 Money

```sql
CREATE TABLE money_accounts (
  id uuid PRIMARY KEY,
  business_id uuid NOT NULL REFERENCES businesses(id),
  kind text NOT NULL CHECK (kind IN ('cash','bank','wallet')),
  provider_code text,
  label text NOT NULL,
  holder_name text,
  acct_number_enc bytea,
  acct_last4 text,
  phone text,
  active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX money_accounts_business ON money_accounts (business_id) WHERE active;

CREATE TABLE customers (
  id uuid PRIMARY KEY,
  business_id uuid NOT NULL REFERENCES businesses(id),
  name text NOT NULL,
  phone text,
  note text,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sales (
  id uuid PRIMARY KEY,
  business_id uuid NOT NULL REFERENCES businesses(id),
  user_id uuid NOT NULL REFERENCES users(id),
  business_date date NOT NULL,
  occurred_at timestamptz NOT NULL,
  received_at timestamptz NOT NULL DEFAULT now(),
  total_santim bigint NOT NULL CHECK (total_santim > 0),
  note text,
  payload_hash bytea NOT NULL,
  late_entry boolean NOT NULL DEFAULT false,
  voided_at timestamptz,
  voided_by uuid,
  void_reason text
);

CREATE INDEX sales_business_date ON sales (business_id, business_date);

CREATE TABLE sale_payments (
  id uuid PRIMARY KEY,
  sale_id uuid NOT NULL REFERENCES sales(id),
  business_id uuid NOT NULL,
  method text NOT NULL CHECK (method IN ('cash','bank','credit')),
  money_account_id uuid REFERENCES money_accounts(id),
  amount_santim bigint NOT NULL CHECK (amount_santim > 0),
  verification_id uuid,
  verification_state text NOT NULL DEFAULT 'none'
    CHECK (verification_state IN ('none','verified','unverified','pending','failed_reverify')),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX sale_payments_sale ON sale_payments (sale_id);
CREATE INDEX sale_payments_unverified
  ON sale_payments (business_id)
  WHERE verification_state IN ('unverified','pending');

CREATE TABLE money_movements (
  id uuid PRIMARY KEY,
  business_id uuid NOT NULL,
  account_id uuid NOT NULL REFERENCES money_accounts(id),
  direction text NOT NULL CHECK (direction IN ('in','out')),
  amount_santim bigint NOT NULL CHECK (amount_santim > 0),
  source_type text NOT NULL CHECK (
    source_type IN ('sale','sale_void','credit_payment','credit_reversal','adjustment')
  ),
  source_id uuid NOT NULL,
  line_no int NOT NULL DEFAULT 0,
  business_date date NOT NULL,
  occurred_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (source_type, source_id, line_no)
);

CREATE INDEX money_movements_day
  ON money_movements (business_id, business_date, account_id);

CREATE TABLE daily_summaries (
  business_id uuid NOT NULL,
  business_date date NOT NULL,
  bucket text NOT NULL,
  source_type text NOT NULL,
  in_santim bigint NOT NULL DEFAULT 0,
  out_santim bigint NOT NULL DEFAULT 0,
  movement_count int NOT NULL DEFAULT 0,
  PRIMARY KEY (business_id, business_date, bucket, source_type)
);

CREATE TABLE day_closings (
  business_id uuid NOT NULL,
  business_date date NOT NULL,
  expected jsonb NOT NULL,
  counted_cash_santim bigint NOT NULL,
  variance_santim bigint NOT NULL,
  opening_float_santim bigint NOT NULL DEFAULT 0,
  closed_by uuid NOT NULL,
  closed_at timestamptz NOT NULL DEFAULT now(),
  reopened_by uuid,
  reopened_at timestamptz,
  reopen_reason text,
  PRIMARY KEY (business_id, business_date)
);
```

Create exactly one cash money account per business at registration. `money_movements` is the source of truth. `daily_summaries` is the rollup updated in the same transaction. Corrections are reversal rows. Never update or delete money rows.

Day total equals cash + each bank/wallet + credit given. Credit repayments appear as collected on the day they arrive. Unverified payments appear on their own line.

### E.3 Credit

```sql
CREATE TABLE credits (
  id uuid PRIMARY KEY,
  business_id uuid NOT NULL,
  customer_id uuid NOT NULL REFERENCES customers(id),
  sale_id uuid REFERENCES sales(id),
  principal_santim bigint NOT NULL CHECK (principal_santim > 0),
  balance_santim bigint NOT NULL,
  issued_on date NOT NULL,
  due_on date,
  status text NOT NULL DEFAULT 'open' CHECK (status IN ('open','partial','paid')),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX credits_customer ON credits (business_id, customer_id);
CREATE INDEX credits_open ON credits (business_id, due_on) WHERE status <> 'paid';

CREATE TABLE credit_entries (
  id uuid PRIMARY KEY,
  credit_id uuid NOT NULL REFERENCES credits(id),
  business_id uuid NOT NULL,
  kind text NOT NULL CHECK (kind IN ('issue','payment','reversal')),
  amount_santim bigint NOT NULL CHECK (amount_santim > 0),
  reverses_entry_id uuid REFERENCES credit_entries(id),
  balance_after_santim bigint NOT NULL,
  method text CHECK (method IN ('cash','bank')),
  money_account_id uuid,
  verification_id uuid,
  by_user uuid NOT NULL,
  occurred_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
```

`overdue` is computed from `due_on`, not stored. Corrections use `reversal` entries.

### E.4 Verification

```sql
CREATE TABLE providers (
  code text PRIMARY KEY,
  name text NOT NULL,
  kind text NOT NULL CHECK (kind IN ('bank','wallet','platform')),
  status text NOT NULL CHECK (
    status IN ('live','beta','degraded','dev','needs_sample','research','none','disabled')
  ),
  geo_restricted boolean NOT NULL DEFAULT false,
  egress text NOT NULL DEFAULT 'default' CHECK (egress IN ('default','et')),
  priority int NOT NULL DEFAULT 100
);

CREATE TABLE provider_variants (
  id uuid PRIMARY KEY,
  provider_code text NOT NULL REFERENCES providers(code),
  variant_code text NOT NULL UNIQUE,
  generation text NOT NULL CHECK (generation IN ('current','legacy')),
  detect_only boolean NOT NULL DEFAULT false,
  rewrite_to text,
  input_modes text[] NOT NULL,
  enabled boolean NOT NULL DEFAULT true,
  active_version int NOT NULL DEFAULT 1,
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE provider_variant_versions (
  variant_code text NOT NULL REFERENCES provider_variants(variant_code),
  version int NOT NULL,
  config jsonb NOT NULL,
  state text NOT NULL CHECK (state IN ('draft','published','rolled_back')),
  published_by uuid,
  published_at timestamptz,
  note text,
  PRIMARY KEY (variant_code, version)
);

CREATE TABLE provider_secrets (
  provider_code text NOT NULL REFERENCES providers(code),
  name text NOT NULL,
  value_enc bytea NOT NULL,
  updated_by uuid,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (provider_code, name)
);

CREATE TABLE provider_fixtures (
  id uuid PRIMARY KEY,
  variant_code text NOT NULL,
  label text NOT NULL,
  input jsonb NOT NULL,
  response_body bytea,
  response_status int,
  response_headers jsonb,
  expected jsonb NOT NULL,
  is_old_receipt boolean NOT NULL DEFAULT false
);

CREATE TABLE provider_health (
  variant_code text NOT NULL,
  checked_at timestamptz NOT NULL DEFAULT now(),
  shape_ok boolean NOT NULL,
  latency_ms int,
  error text
);

CREATE INDEX provider_health_variant
  ON provider_health (variant_code, checked_at DESC);

CREATE TABLE verifications (
  id uuid PRIMARY KEY,
  business_id uuid NOT NULL,
  user_id uuid NOT NULL,
  device_id uuid,
  client_id uuid NOT NULL,
  context text NOT NULL CHECK (context IN ('sale','credit_payment','subscription')),
  source text NOT NULL CHECK (source IN ('qr','ocr','link','manual')),
  provider text,
  variant text,
  input_fp bytea,
  canonical_ref text,
  outcome text NOT NULL,
  primary_reason text,
  receiver_match text CHECK (receiver_match IN ('strong','weak','none','n/a')),
  checks jsonb NOT NULL DEFAULT '{}',
  amount_santim bigint,
  payer_name text,
  payer_acct_masked text,
  receiver_name text,
  receiver_acct_masked text,
  receipt_time timestamptz,
  time_precision text CHECK (time_precision IN ('datetime','date')),
  config_version int,
  raw_min jsonb,
  override_kind text CHECK (override_kind IN ('weak_receiver','stale')),
  override_by uuid,
  override_reason text,
  override_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (business_id, client_id)
);

CREATE INDEX verifications_user
  ON verifications (business_id, user_id, created_at DESC);

CREATE INDEX verifications_cache
  ON verifications (provider, input_fp)
  WHERE outcome = 'verified';

CREATE TABLE receipt_claims (
  provider text NOT NULL,
  ref_canonical text NOT NULL,
  business_id uuid NOT NULL,
  purpose text NOT NULL CHECK (purpose IN ('sale','credit_payment','subscription')),
  ref_id uuid NOT NULL,
  claimed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (provider, ref_canonical)
);

CREATE TABLE security_events (
  id uuid PRIMARY KEY,
  business_id uuid,
  user_id uuid,
  device_id uuid,
  kind text NOT NULL,
  detail jsonb NOT NULL DEFAULT '{}',
  at timestamptz NOT NULL DEFAULT now()
);
```

`receipt_claims` is global across businesses. Verification never writes a claim. Claims are created only when a receipt is attached to a sale, credit payment or subscription payment.

### E.5 Subscriptions and platform

```sql
CREATE TABLE plans (
  code text PRIMARY KEY,
  name text NOT NULL,
  max_users int,
  sort int NOT NULL,
  active boolean NOT NULL DEFAULT true
);

CREATE TABLE plan_prices (
  id uuid PRIMARY KEY,
  plan_code text NOT NULL REFERENCES plans(code),
  months int NOT NULL CHECK (months IN (1,3,6,12)),
  amount_santim bigint NOT NULL CHECK (amount_santim > 0),
  effective_from timestamptz NOT NULL,
  created_by uuid,
  reason text,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX plan_prices_lookup
  ON plan_prices (plan_code, months, effective_from DESC);

CREATE TABLE platform_accounts (
  id uuid PRIMARY KEY,
  kind text NOT NULL CHECK (kind IN ('bank','wallet')),
  provider_code text NOT NULL,
  label text NOT NULL,
  holder_name text NOT NULL,
  acct_number_enc bytea,
  acct_last4 text,
  phone text,
  active boolean NOT NULL DEFAULT true
);

CREATE TABLE sub_orders (
  id uuid PRIMARY KEY,
  business_id uuid NOT NULL REFERENCES businesses(id),
  plan_code text NOT NULL REFERENCES plans(code),
  months int NOT NULL,
  amount_santim bigint NOT NULL,
  status text NOT NULL DEFAULT 'pending'
    CHECK (status IN ('pending','paid','rejected','expired','canceled')),
  created_by uuid NOT NULL,
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sub_payments (
  id uuid PRIMARY KEY,
  order_id uuid NOT NULL REFERENCES sub_orders(id),
  verification_id uuid,
  screenshot_key text,
  status text NOT NULL CHECK (
    status IN ('auto_approved','pending_review','approved','rejected')
  ),
  reviewed_by uuid,
  reviewed_at timestamptz,
  note text,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE subscriptions (
  id uuid PRIMARY KEY,
  business_id uuid NOT NULL REFERENCES businesses(id),
  order_id uuid UNIQUE REFERENCES sub_orders(id),
  plan_code text NOT NULL REFERENCES plans(code),
  months int,
  price_paid_santim bigint NOT NULL DEFAULT 0,
  starts_at timestamptz NOT NULL,
  ends_at timestamptz NOT NULL,
  source text NOT NULL CHECK (source IN ('payment','admin_grant','trial')),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX subscriptions_business
  ON subscriptions (business_id, ends_at DESC);

CREATE TABLE platform_settings (
  key text PRIMARY KEY,
  value jsonb NOT NULL,
  updated_by uuid,
  updated_at timestamptz NOT NULL DEFAULT now()
);
```

### E.6 Cross-cutting

```sql
CREATE TABLE idempotency_keys (
  scope_id uuid NOT NULL,
  key text NOT NULL,
  endpoint text NOT NULL,
  request_hash bytea NOT NULL,
  state text NOT NULL CHECK (state IN ('in_progress','done')),
  resp_status int,
  resp_body jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (scope_id, key)
);

CREATE TABLE change_log (
  seq bigserial PRIMARY KEY,
  business_id uuid NOT NULL,
  entity text NOT NULL,
  entity_id uuid NOT NULL,
  op text NOT NULL,
  at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX change_log_business ON change_log (business_id, seq);

CREATE TABLE audit_log (
  id uuid PRIMARY KEY,
  actor_type text NOT NULL,
  actor_id uuid NOT NULL,
  action text NOT NULL,
  entity text,
  entity_id text,
  before jsonb,
  after jsonb,
  ip inet,
  device text,
  at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX audit_log_entity
  ON audit_log (entity, entity_id, at DESC);
```

River adds its own tables through its migration command. Include that command in `cmd/migrate`.

---

## F. Cross-cutting specifications

### F.1 Idempotency

Mandatory on every write path.

**Creates with phone-generated IDs:** `sales`, `sale_payments`, `credit_entries`, `verifications.client_id`.

1. Compute `payload_hash` as SHA-256 of the canonical request body.
2. `INSERT ... ON CONFLICT (id) DO NOTHING`.
3. If 0 rows were inserted, load the existing row:
   - same `payload_hash`: return stored result with `200`;
   - different hash: return `409 IDEMPOTENCY_MISMATCH`;
   - skip all other writes.
4. Write all child rows in the same transaction: payments, ledger rows, rollup increments, claims, change log.
5. Increment `daily_summaries` only when the ledger insert returned a row using `INSERT ... ON CONFLICT DO NOTHING RETURNING id`.
6. Receipt claims:
   - `INSERT INTO receipt_claims ... ON CONFLICT DO NOTHING`;
   - read the owner;
   - owner `ref_id` equals this payment ID: retry success;
   - owner is another payment: `DUPLICATE_RECEIPT`.

**Commands without a client-named row:** void, reopen day, create order, approve/reject payment, price change, verification override and admin actions.

Use the `Idempotency-Key` header:

1. Insert `idempotency_keys` row with state `in_progress` using `ON CONFLICT DO NOTHING`.
2. If inserted, run the handler.
3. Existing `done` with same `request_hash`: return stored response and add `Idempotent-Replayed: true`.
4. Existing `in_progress`: `409 IDEMPOTENCY_IN_PROGRESS` with `Retry-After: 1`.
5. Existing with different `request_hash`: `422 IDEMPOTENCY_MISMATCH`.
6. Store response and set `done` in the same transaction as the business write.
7. A River job purges keys older than 7 days.

**Other guards:**

- Verification retries must not re-contact the bank: return stored result for `(business_id, client_id)`.
- Reuse confirmed receipts by `(provider, input_fp)`.
- Subscription activation uses `UNIQUE (order_id)` on `subscriptions` and `UPDATE sub_orders SET status='paid' WHERE id=$1 AND status='pending'`. Proceed only if one row changed.
- Credit payments use `SELECT ... FOR UPDATE` on the credit row before computing `balance_after`.
- River jobs are at-least-once: every handler checks state first.
- Reminders use unique jobs and a `UNIQUE (subscription_id, kind)` guard.
- Admin edits use `If-Match` version checks.
- Refresh tokens rotate with a 30-second grace window where the previous token returns the same successor pair. Reuse outside the window revokes the whole `family_id`.

### F.2 Authentication and tenancy

- Phone normalization accepts `09XXXXXXXX`, `07XXXXXXXX`, `+2519XXXXXXXX`, `+2517XXXXXXXX`, `2519...`, `2517...`. Store `+251` plus 9 digits starting with `9` or `7`. Reject anything else with `VALIDATION_FAILED`.
- Endpoints: register, login, refresh, logout, OTP request/verify, change password.
- Registration creates: user, business, owner membership, cash account, business settings and trial subscription.
- Token claims: `sub`, `bid`, `role`, `did`, `exp`.
- Switching business issues a new token after verifying membership.
- Roles:
  - cashier: sales, scan, credit payments;
  - manager: void, close/reopen day, overrides, reports, credit edits;
  - owner: team, money accounts, settings, subscription.
- Seat limit: active memberships must not exceed `plans.max_users` of the current entitlement. Exceeding returns `SEAT_LIMIT_REACHED`.
- Rate limits:
  - per-phone login lockout in Postgres;
  - per-IP token bucket in process;
  - per-user verification limit in process, default 30/minute.
- Tenant isolation: repository functions take `business_id`. Handlers read it only from the token. Integration tests authenticate as business A and request business B's IDs on every endpoint; all must return `404`.
- Entitlement middleware: write endpoints return `SUBSCRIPTION_READ_ONLY` when the business is read-only. Reads and exports still work.

### F.3 Entitlement state

Entitlement is computed, not stored as mutable state.

Let `latest` be the subscription row with max `ends_at`.

- `now <= latest.ends_at` → `active`
- `latest.ends_at < now <= latest.ends_at + 7 days` → `grace`, full access plus banner
- otherwise → `read_only`
- no subscription rows → `read_only`

`GET /v1/me` returns:

```json
{
  "plan": "basic",
  "max_users": 2,
  "ends_at": "2026-12-31T23:59:59Z",
  "state": "active",
  "seats_used": 1
}
```

The app uses this for offline access until `ends_at`.

### F.4 Error codes

Initial stable set:

`VALIDATION_FAILED`, `AUTH_INVALID_CREDENTIALS`, `AUTH_LOCKED`, `AUTH_TOKEN_EXPIRED`, `AUTH_REFRESH_REUSED`, `FORBIDDEN`, `NOT_FOUND`, `RATE_LIMITED`, `IDEMPOTENCY_IN_PROGRESS`, `IDEMPOTENCY_MISMATCH`, `DAY_CLOSED`, `LATE_ENTRY_REQUIRES_APPROVAL`, `SUBSCRIPTION_READ_ONLY`, `SEAT_LIMIT_REACHED`, `DOWNGRADE_BLOCKED_SEATS`, `VERIFY_NEEDS_INPUT`, `VERIFY_RECEIVER_MISMATCH`, `DUPLICATE_RECEIPT`, `VERIFY_STALE`, `VERIFY_AMOUNT_SHORT`, `VERIFY_NOT_CONFIRMED`, `VERIFY_PROVIDER_UNAVAILABLE`, `OVERRIDE_NOT_ALLOWED`, `ORDER_NOT_PENDING`, `ADMIN_STEP_UP_REQUIRED`, `ADMIN_2FA_REQUIRED`.

---

## G. Verification engine

### G.1 Split

Mobile:

- camera and gallery;
- QR decode with ML Kit/ZXing;
- on-device OCR;
- sends raw QR strings, OCR lines, optional bank hint, image hash, source and `client_id`;
- prompts for extra input when backend asks;
- for long opaque links, offers share-sheet input instead of OCR.

Backend:

- detects provider and variant;
- decodes special QR formats through hooks;
- extracts refs with config regexes;
- calls the bank;
- parses into a normalized receipt;
- matches receiver, amount and freshness;
- checks global duplicates;
- returns one outcome and, if needed, what input is needed.

OCR is viable only for short references: CBE legacy FT ref, Telebirr txn number, BOA ref, Siinqee ref. Long tokens for Bunna, Wegagen, Awash, Zemen and Ahadu are `ocr_viable: false` and require link or QR.

A shop must register its receiving account for a provider before verification for that provider is enabled. Registration stores holder name and last digits or wallet phone.

### G.2 Config schema

Provider config is versioned JSON in `provider_variant_versions.config`.

```json
{
  "detect": {
    "hosts": ["mbreciept.cbe.com.et"],
    "ref_regex": "^(fHCx|v2-)[A-Za-z0-9_-]{14,24}$",
    "priority": 10
  },
  "inputs": [
    { "name": "receipt_id", "from": "url.path[0]", "required": true }
  ],
  "request": {
    "method": "GET",
    "url": "https://mb.cbe.com.et/api/v1/transactions/public/transaction-detail/{receipt_id}",
    "headers": {
      "X-App-ID": "$secret.cbe_app_id",
      "X-App-Version": "$secret.cbe_app_ver"
    },
    "timeout_ms": 6000,
    "retries": 0,
    "allow_hosts": ["mb.cbe.com.et"]
  },
  "response": {
    "kind": "json",
    "not_found": [{ "contains": "Invalid or tampered" }],
    "not_found_confidence": "definitive",
    "map": {
      "amount": "$.amount",
      "payer": "$.senderName",
      "receiver": "$.receiverName",
      "receiver_acct": "$.receiverAccount",
      "time": "$.date",
      "reference": "$.reference"
    }
  },
  "mask_rule": "keep_first1_last4",
  "time": {
    "zone": "Africa/Addis_Ababa",
    "precision": "datetime"
  },
  "ocr_viable": false,
  "limits": { "rps": 5, "concurrency": 10 },
  "freshness": { "max_minutes": 120 }
}
```

Response kinds: `json`, `html_labels`, `pdf_labels`, `pdf_positional`. Complex QR or token algorithms call compiled hooks. URL, headers, regexes, mappings, mask rules and extra inputs are config. A genuinely new algorithm is a small deploy.

Change workflow: edit draft → schema check → run fixtures → live dry-run with a real link → publish → one-tap rollback. Every step is audited. Config hot-reloads with PostgreSQL `LISTEN/NOTIFY` plus 30-second polling.

### G.3 Normalized receipt

Every parser outputs:

- provider;
- variant;
- canonical ref;
- amount in santim;
- currency;
- payer name and masked payer account;
- receiver name and masked receiver account;
- receipt time in UTC plus precision;
- reason;
- transaction type;
- fee;
- total paid.

Redaction happens before caching or logging. `raw_min` keeps only whitelisted fields. Account numbers are masked. Siinqee customer-info block is never kept.

### G.4 Detection

1. Normalize text.
2. Extract URLs and match hosts to variants.
3. Try QR hooks: Telebirr and Dashen first; then provider-specific link QR hooks.
4. Apply `ref_regex` over OCR tokens.
5. Apply OCR fix-ups only where a position must be a digit: `O ↔ 0`, `I ↔ 1`.
6. Never change case of tokens. Siinqee and base64 tokens are case-sensitive.
7. If several providers match, verify up to 3 in parallel or return `ambiguous` so the user taps a bank logo.
8. If more input is needed, return `needs_input` with the exact field name.
9. Auto-fill from saved accounts where possible: CBE legacy last 8, BOA last 5, wallet phone.
10. If a screenshot contains both QR and OCR and they disagree, QR wins and the scan is flagged in `checks`.
11. USSD panels are unverified until real samples are captured per bank.

### G.5 Outcomes

Outcomes:

`verified`, `not_found`, `needs_input`, `unreachable`, `parse_error`, `ambiguous`, `duplicate`, `receiver_mismatch`, `stale`, `amount_mismatch`, `amount_short`, `receiver_weak`.

After the bank says verified, backend still checks:

1. receiver;
2. duplicate;
3. freshness;
4. amount.

### G.6 Receiver matching

Use per-provider `mask_rule`.

- Account: compare visible characters of the masked account with saved accounts. Wallets match by normalized phone last 9 digits. Result: `match`, `mismatch` or `unavailable`.
- Name: uppercase, strip punctuation and titles, compare token overlap using Jaccard thresholds. Result: `match`, `partial`, `mismatch` or `unavailable`.
- `strong`: account match and name is not mismatch.
- `weak`: account unavailable with name match/partial, or account match with name mismatch.
- `none`: account mismatch or nothing comparable.

Override rules:

| Result | Cashier | Manager |
|---|---|---|
| receiver none | rejected | rejected, no override |
| receiver weak | blocked | override with reason, audited, claims receipt |
| stale with receiver strong | blocked | override with reason, audited, claims receipt |
| duplicate, same or other business | blocked | no override |
| amount short | partial payment, rest cash/credit | same |
| unreachable or inconclusive | accept as unverified per `unverified_policy` | same |

Primary reason order when several apply:

`receiver_mismatch` → `duplicate` → `stale` → `amount_short` → other.

For `receiver_mismatch` or duplicate in another business, return only the reason. Never return payer, receiver, amount or business identity.

### G.7 Not-found wording

Each variant declares `not_found_confidence`: `definitive` or `inconclusive`.

Inconclusive examples:

- Bunna `FAILURE`;
- BOA HTTP 200 on miss;
- CBE Birr wrong-phone HTTP 200;
- Wegagen intermittent errors;
- OCR-sourced input.

If input came from OCR, even a definitive not-found says "not found, rescan or use the link/QR". Only QR or link not-found says "no such receipt at the bank".

### G.8 Freshness

- Sales effective window: `min(provider.freshness.max_minutes, business_settings.freshness_minutes)`.
- Credit repayments: `business_settings.repayment_window_hours`.
- Date-only providers compare calendar dates against the business day.
- Time zone is per variant. Wegagen `trnDt` is UTC and needs +3 hours. CBE Birr is Addis local. Confirm CBE printed date format with a real receipt.
- Old receipts may return `not_found` or errors. Every variant needs an old-receipt fixture.

### G.9 Duplicates

- `receipt_claims` has `UNIQUE (provider, ref_canonical)` globally across businesses.
- Verify only checks. Attaching to a payment takes the claim inside the payment transaction.
- A rejected scan never claims anything.
- Pre-check: claim held by same business short-circuits before the bank call and shows when and by whom.
- Claim held by another business returns only `already used`, with no details.
- Use the bank's canonical reference from the response. Confirm with real receipts whether CBE's current reference equals the legacy FT ref.
- Secondary soft key `(provider, amount, time, masked payer, masked receiver)` warns on cross-format duplicates.
- Image hash is only a hint. The transaction reference blocks reuse.

### G.10 Scan-abuse tracking

- Every verification stores `user_id`, `device_id`, `source` and outcome.
- After each rejection (`receiver_mismatch`, `duplicate`, `stale`), count rejections for that user in the last hour.
- At or above `scan_alert_threshold`, create a `security_events` row, push to the owner and show it in the admin portal.
- Per-user verification rate limit is in-process.
- ZamZam IDs are sequential, so perform receipt lookups only for user-initiated scans, never ranges.

### G.11 Bank-change detection

- River periodic probe job sends a fake reference in the right shape and expects the documented not-found shape.
- Parse-failure spike detector marks a variant degraded, alerts the owner and keeps a short sanitized raw snippet.
- Kill switch per variant makes the app accept manually as unverified.

### G.12 Outbound security

- Build URLs from templates with validated params and host:port allowlists. Never fetch pasted URLs.
- Cap redirects, response size and timeouts. PDF cap is 5 MB.
- Check content types.
- No `InsecureSkipVerify`. Use pinned CA bundles if a bank certificate is odd.
- Secrets are AES-GCM encrypted, referenced as `$secret.x`, write-only in the portal and never returned by any API.
- PDF parsing runs in a limited subprocess using `pdftotext`, with `-bbox-layout` for positional PDFs.
- Provider config and health are cached in an in-memory atomic pointer refreshed by `LISTEN/NOTIFY` and 30-second polling.
- Confirmed receipts are cached in `verifications` by `(provider, input_fp)` plus a small in-process LRU. Failures are never cached.
- Use singleflight, gobreaker and per-variant semaphores in process.
- Verification sync budget is 8 seconds, then return `202` and let the app poll. A sale never blocks on a bank outage.

---

## H. Provider catalog

All lookups are HTTP GET with no request body. Use only the URLs, headers, credentials and fields stated here. Anything marked *not stated* requires a redacted real fixture before a parser is publishable.

Seed rules:

- Provider status comes from the table below.
- Variant status is `needs_sample` when response format or fields are not stated.
- `detect_only` variants recognize old formats and rewrite or return a fallback; they do not call the bank.
- Every published variant needs fixtures for success, not-found and old receipt where relevant.
- All account numbers are masked before storage.
- Do not uppercase or lowercase tokens.
- Do not invent aliases or fallback hosts.

### H.1 Live providers

#### CBE current

- Provider: `cbe`, kind `bank`, status `live`, egress `default`.
- Variant: `cbe.current`, generation `current`, `input_modes: [qr, link]`, `ocr_viable: false`.
- Share/QR link: `https://mbreciept.cbe.com.et/{receipt_id}`
- Request: `https://mb.cbe.com.et/api/v1/transactions/public/transaction-detail/{receipt_id}`
- Token: `fHCx…` v1 or `v2-…` v2, about 18–24 chars.
- Headers: `X-App-ID`, `X-App-Version`, plus `Origin` and `Referer`. Values are secrets/config from a real sample; missing headers return HTTP 400 "Missing Headers".
- Response JSON fields: `senderName`, `senderAccount`, `receiverName`, `receiverAccount`, `amount`, `currency`, `date`, `reference`, `reason`.
- Mask rule: keep first 1 and last 4, e.g. `1****1234`.
- Not found: "Invalid or tampered" is `definitive`.
- Trap: an FT reference sent here returns "Invalid or tampered legacy token". A receipt ID cannot be derived from an FT reference.

#### CBE legacy

- Provider: `cbe`, kind `bank`, status `beta`, egress `default`.
- Variant: `cbe.legacy_ft`, generation `legacy`, `input_modes: [ocr, link]`, `ocr_viable: true`.
- Request: `https://apps.cbe.com.et:100/?id={FT_REF}{ACCOUNT_LAST8}`
- Input: FT ref, 12 chars `FT` + 10 alnum, plus last 8 digits of the receiving account, concatenated with no separator. The payer's account does not work.
- Detect-only alias: dashed link `https://mbreciept.cbe.com.et/FT…-12345678`, rewrite to `cbe.legacy_ft`.
- Response: PDF.
- Not found: HTTP 404 text/html "You Are Not Allowed to See This Data, Please Check your Link".
- Health: host often unreachable; another verifier reports it down since July 2026; cheki's last check on 28 Nov 2026 matched the expected shape. Use long timeouts.
- Need last 8 digits from saved money account and ask for the rest only if missing.

#### Telebirr

- Provider: `telebirr`, kind `wallet`, status `live`, `geo_restricted: true`, egress `et`.
- Variant: `telebirr.current`, generation `current`, `input_modes: [qr, ocr, link]`, `ocr_viable: true`.
- Request: `https://transactioninfo.ethiotelecom.et/receipt/{txn_no}`
- `txn_no`: 10 chars, 2–3 letter prefix plus alnum. Prefixes seen: `DET`, `CHQ`, `DAB`, `DJA`, `DEL`, `ADQ`.
- QR hook `telebirr_qr`: base64 → hex string → TLV. Tag `81` contains tag `00`, the txn number in ASCII. Tag `63` is CRC-16/CCITT-FALSE over preceding characters, case-sensitive. QR contains no amount or names.
- Response format: not stated. Parser is `needs_sample` until a real fixture exists.
- Fallback when unreachable: show the official link.

#### BOA / Abyssinia

- Provider: `boa`, kind `bank`, status `live`, egress `default`.
- Variant: `boa.current`, generation `current`, `input_modes: [ocr, link]`, `ocr_viable: true`.
- Request: `https://cs.bankofabyssinia.com/api/onlineSlip/getDetails/?id={REF}{LAST5}`
- Slip link: `https://cs.bankofabyssinia.com/slip/?trx={REF}{LAST5}`
- Input: ref starts with 2 letters, plus last 5 digits of an account on the receipt. This is not always the receiver account; fee receipts use the source account.
- Trap: a miss still returns HTTP 200, so read the body. `not_found_confidence: inconclusive`.
- Fields named: `Receiver's Name`, `Receiver's Account`, `Transferred Amount`, `Service Charge`, `totalPaid`. VAT 15% is not mapped as fee VAT.
- Fee receipts such as "Account Transfer MB Maintenance" have no receiver; reject as not a payment.
- Response format: not stated. Parser is `needs_sample`.

#### Dashen

- Provider: `dashen`, kind `bank`, status `live`, egress `default`.
- Variant: `dashen.current`, generation `current`, `input_modes: [qr, ocr, link]`, `ocr_viable: true`.
- Request: `https://receipts.dashenbanksc.com/receipt/{FT_REF}`
- FT Ref: 16 chars, e.g. `B22WDTI00SAMPLE1`, labeled "FT Ref" in the app and "Transaction Reference" on the web receipt.
- Reject longer `WDTI…` / `OBTI…` transaction references.
- QR hook `dashen_qr`: `superappreceipt_<32 hex>.<32 hex>`. First half is FT ref XOR a fixed 16-byte key; take key and decoder from cheki `src/lib/qr/dashen.ts`. Raw token gets HTTP 401.
- Response: HTML, parsed by label. Field map is not stated; fixture required.
- Detect-only old host: `receipt.dashensuperapp.com` returns 502. Old PDF links on `api.dashensuperapp.com` rewrite to the new host.

#### Awash

- Provider: `awash`, kind `bank`, status `live`, egress `default`.
- Variant: `awash.current`, generation `current`, `input_modes: [link]`, `ocr_viable: false`.
- Request: `https://awashpay.awashbank.com:8225/-{BASE36_TXN_ID}-{COUNTER_TOKEN}`
- From SMS share link only. First segment about 10 chars base36, decodes to 15 digits: `YYMMDDHHMM` + 5-digit sequence. Second segment about 6 chars base36, server counter issued when shared and cannot be derived.
- Port 8225 is allowlisted. Certificate is valid.
- Retries: 0. Low rps. Aggressive retries get blocked.
- Response format: not stated. Parser is `needs_sample`.

### H.2 Beta providers

#### CBE Birr

- Provider: `cbe_birr`, kind `wallet`, status `beta`, egress `default`.
- Variant: `cbe_birr.current`, generation `current`, `input_modes: [qr, ocr, link]`, `ocr_viable: true`.
- Request: `https://cbepay1.cbe.com.et/aureceipt?TID={TID}&PH={PAYER_PHONE}`
- `TID`: 10–11 alnum, e.g. `DTS41AB2C90`.
- `PH`: `251` + 9 digits starting with 9 or 7. Accept `09…`, `07…`, `+251…`; send `251XXXXXXXXX`. A `+` makes the server drop the connection. Must be payer phone, not receiver phone.
- QR is the same URL with `TID` and `PH`.
- Miss or wrong-phone with real TID returns HTTP 200 Telerik shell → `inconclusive`.
- Response: one-page PDF about 0.5 MB. Values are out of label order, so use `pdf_positional` and group text by position into rows.
- Phones are printed in full and must be masked.
- Time is `yyyy-mm-dd HH:MM` Addis time.
- Verified on two receipts; other transaction types provisional.

#### Siinqee

- Provider: `siinqee`, kind `bank`, status `beta`, egress `default`.
- Variant: `siinqee.current`, generation `current`, `input_modes: [ocr, link]`, `ocr_viable: true`.
- Request: `https://receipts.siinqeebank.com:871/generate/{REFERENCE}`
- Port 871 allowlisted with host.
- Reference: 16 chars = 3 branch-like + 4 channel/teller code + 5 digits `YYDDD` + 4-digit sequence. `IIPS` means incoming instant payment. Case-sensitive.
- Response: HTML or PDF. `%PDF` body uses PDF extraction; otherwise strip tags and read by label.
- Success only if "Transaction is successful" and `Reference No` equals request exactly.
- One request per check, no retry. Cache confirmed receipts.
- Customer Information block is never returned or stored.
- On IIPS, Payer Name is "Incoming from Other Bank" and amount label is "Amount".
- Not yet fetched live by cheki; parser needs fixture before publish.

#### Wegagen

- Provider: `wegagen`, kind `bank`, status `beta`, egress `default`.
- Variant: `wegagen.current`, generation `current`, `input_modes: [qr, link]`, `ocr_viable: false`.
- Request: `https://transinfo.wegagenbanksc.com.et:8011/sms_wega/txn/{SHARE_ID}` with `Accept: application/json`.
- Share link: `https://transinfo.wegagenbanksc.com.et:8183/?id={SHARE_ID}`. QR is prose containing that link; read only the `id` value.
- `SHARE_ID`: exactly 24 chars = 16-char reference + first 4 digits of account + `D`/`C` flag + code such as `FTD`, `AAT`. Any other length is refused before request.
- Response JSON. Unknown id returns HTTP 200 with not-found text under JSON content type, invalid JSON → `inconclusive`.
- Record does not echo the id. Check that printed 16-char reference is a prefix of requested id.
- Fields: `trnDt` UTC, add 3 hours; `charge`; `vat` kept raw. Do not use `messageStatus` as transaction state.
- Mask rule: 13-digit account keeps first 1 + last 7; 12-char keeps first 4 + last 2; 10-char keeps first 2 + last 2. `Not_required` means no account.
- Retry once due to intermittent service.

#### Bunna

- Provider: `bunna`, kind `bank`, status `beta`, egress `default`.
- Variant: `bunna.current`, generation `current`, `input_modes: [qr, link]`, `ocr_viable: false`.
- Request: `https://online.bunnabanksc.com/st_backend/api/v1/advice?data={TOKEN}`
- Link: `https://online.bunnabanksc.com/receipt/#/{TOKEN}`. QR: `https://online.bunnabanksc.com/#/receipt-v2/{TOKEN}`. Take everything after `#/`.
- Token: standard padded base64, alphabet `A–Z a–z 0–9 + / =`, 44 chars representing 32 bytes. URL-encoded in links. Not the printed `BB…` number.
- Response always HTTP 200. `status: SUCCESS` with receipt object, or `FAILURE "Something went wrong!"` for unknown/malformed or internal error → `inconclusive`.
- Accounts masked by bank as first 4, last 4. `tranDate` is date only. `serviceCharge`, `vat`, `totalAmount` were `0.0`; do not map.
- Only one real receipt checked.

#### ZamZam

- Provider: `zamzam`, kind `bank`, status `beta`, egress `default`.
- Variant: `zamzam.current`, generation `current`, `input_modes: [link]`, `ocr_viable: false`.
- Request: `https://receipt-backend.zamzambank.com.et/api/v1/invoice/{RECEIPT_ID}` with HTTP Basic credential from ZamZam's public receipt web app, stored as a secret.
- Receipt link: `https://receipt.zamzambank.com.et/receipt/{id}`. Digits only; 8 seen, accept up to 12. Not the printed transaction reference.
- Response JSON. Unknown id returns HTTP 200 with body `null`.
- Fields: `account holder name`, `acc_NUM` full so mask first digit + last 4, `drcr` flag where holder is sender on `D` and receiver on `C` (inferred), `other_NAME` may be `NULL`, `dt` date only, `parameter` may be `NULL`. Do not map `vat`.
- IDs are sequential. Look up only user-initiated scans, never ranges.
- Using a credential from a public app is a gray area; pursue official access.

#### M-Pesa Ethiopia

- Provider: `mpesa_et`, kind `wallet`, status `beta`, `geo_restricted: true`, egress `et`.
- Variant: `mpesa_et.current`, generation `current`, `input_modes: [ocr, link]`, `ocr_viable: true`.
- Request: `https://m-pesabusiness.safaricom.et/api/receipt/getReceipt?trxNo={TXN_ID}` with `Referer: https://m-pesabusiness.safaricom.et/`.
- `trxNo`: usually 10 letters/digits, Safaricom style, e.g. `UAB1CD2EF3`, from SMS or receipt. Unconfirmed.
- Response: JSON envelope with receipt as PDF in `base64Data`. Validate base64, cap decoded PDF at 5 MB, parse labels: `TRANSACTION ID`, `SENDER` or `PAYER NAME`, `RECEIPT NO`, `PAYMENT DATE`, `SETTLED AMOUNT`, `TOTAL`.
- No real receipt checked; parser is `needs_sample`.

### H.3 Degraded provider

#### eBirr shared platform

- Provider: `ebirr`, kind `platform`, status `degraded`.
- Request: `https://receipt.ebirr.com/{tenant}/{token}`
- Tenants: `nib`, `wegagen`, `ahadu`, `kaafimf`, `siinqee`.
- Token is alnum, length unconfirmed. Response layout unconfirmed. Parser is `needs_sample`.
- Unknown token returns HTTP 200; read body.
- KAAFI receipts may link to `transactioninfo.ebirr.com/kaafimf-Ebirr/receipt/{12 digits}`, which is NXDOMAIN. Never fetch it. Rewrite to `https://receipt.ebirr.com/kaafimf/{token}` and return that link as fallback.
- Detect-only legacy variant for the dead KAAFI host.

### H.4 Development providers

Seed as `dev` and disabled for shops until real receipts confirm formats.

#### Zemen

- Request: `https://share.zemenbank.com/rt/{TOKEN}/pdf`
- Token unconfirmed. Another verifier reports 24 chars: 8-char prefix + 16-char reference. A bare reference may not work. Require full share link.
- Response PDF, labels untested. Parser is `needs_sample`.

#### Nib

- `https://receipt.ebirr.com/nib/{token}`
- eBirr tenant `nib`, layout unconfirmed.

#### KAAFI

- `https://receipt.ebirr.com/kaafimf/{token}`
- eBirr tenant `kaafimf`, layout unconfirmed.

#### Ahadu

- Request: `https://receipt.ahadubank.com/digitalReceiptIPS?es={TOKEN}`
- Printed 26-char reference did not open a receipt: HTTP 302 then 404. No working `es` token seen. Response reported as PDF.
- Checkable route is eBirr tenant `https://receipt.ebirr.com/ahadu/{token}`. Do not treat the two hosts as the same service.

### H.5 No public endpoint

Seed as `none` or `research`.

| Bank | Reported host / format | Seed |
|---|---|---|
| Abay | `abaymobile.com.et`, HTML, untested | research |
| Amhara | `receipt.amharabank.com.et`, `transaction.amharabank.com.et`, JSON, untested | research |
| Berhan | `transactioninfo.berhanonline.et`, PDF, untested | research |
| Oromia International | `obinfo.oromiabank.com`, PDF, untested | research |
| Addis | no public receipt link found | none |
| Enat | no public receipt link found | none |
| Global Bank | no public receipt link found | none |
| Lion | no public receipt link found | none |
| Hibret | no public receipt link found | none |
| Hijra | no public receipt link found | none |
| Shabelle | no public receipt link found | none |
| Goh Betoch | no public receipt link found | none |
| Tsedey | no public receipt link found | none |
| Gadaa | no public receipt link found | none |
| Rammis | no public receipt link found | none |

For `none` banks, payments are accepted as unverified with screenshot attached and shown separately in the day report.

Coop is not on cheki's list. Oromia International is a different bank. Research Coop separately: pay yourself a small amount, open share/download, note the link or QR, compare two receipts, probe a fake reference for not-found shape, and test from outside Ethiopia.

### H.6 Input coverage matrix

| Provider | QR | OCR | Link | Legacy | Notes |
|---|---|---|---|---|---|
| Telebirr | yes | yes, txn no. | from txn no. | none | QR gives txn number only |
| CBE current | yes | no | yes | n/a | opaque token, not FT ref |
| CBE legacy | detect link | yes, FT ref + last 8 | dashed link | yes | host may be dying |
| Awash | not stated | no | full link required | none | full link only |
| BOA | slip link | yes, ref + last 5 | yes | none | miss returns HTTP 200 |
| Dashen | yes | yes, 16-char FT ref | from ref | old PDF links | old host dead |
| CBE Birr | yes | yes, TID + payer phone | yes | none | needs payer phone |
| Siinqee | not stated | yes, case-sensitive | yes | none | 16-char ref |
| Wegagen | yes, prose link | no | yes | none | 24-char id |
| Bunna | yes | no | yes | none | 44-char base64 token |
| ZamZam | not stated | no | yes | none | id in link, not printed ref |
| M-Pesa | not stated | yes, unconfirmed | n/a | none | receipt PDF in base64 |
| eBirr / Zemen | not stated | no | yes | KAAFI dead host | long unconfirmed tokens |

Rules:

- Long tokens require link or QR, not OCR.
- USSD panels remain unverified until real samples exist.
- If QR and OCR disagree, QR wins and the scan is flagged.
- Detect-only legacy variants appear in the admin portal and either rewrite to the current variant or return a clear fallback.

### H.7 Launch order

Wave 1: Telebirr, CBE current, CBE legacy, BOA, Dashen, Awash.

Wave 2: CBE Birr, Siinqee, Wegagen, Bunna, ZamZam, M-Pesa.

Later: Zemen, eBirr, Coop and other Phase-2 banks once real receipts confirm formats.

---

## I. API surface

Base tenant API is `/v1`; admin API is `/admin/v1`.

| Area | Endpoints |
|---|---|
| Auth | `POST /auth/register`, `POST /auth/login`, `POST /auth/refresh`, `POST /auth/logout`, `POST /auth/otp/request`, `POST /auth/otp/reset` |
| Me | `GET /me` |
| Business | `GET /business`, `PATCH /business`, `GET /business/settings`, `PATCH /business/settings`, `GET/POST /team`, `PATCH /team/{user_id}`, `POST /team/{user_id}/deactivate` |
| Accounts | `GET/POST /money-accounts`, `GET/PATCH/DELETE /money-accounts/{id}` |
| Verify | `POST /verifications`, `GET /verifications/{id}`, `POST /verifications/{id}/override` |
| Sales | `POST /sales`, `GET /sales?cursor=`, `POST /sales/{id}/void` |
| Credit | `GET/POST /customers`, `GET/PATCH /customers/{id}`, `POST /credits`, `POST /credits/{id}/payments`, `GET /credits/{id}/statement` |
| Closing | `GET /reports/day?date=`, `POST /closings`, `POST /closings/{date}/reopen` |
| Reports | `GET /reports/range`, `GET /reports/accounts`, `GET /reports/credit-aging`, `GET /reports/unverified` |
| Billing | `GET /plans`, `POST /orders`, `POST /orders/{id}/payment`, `GET /subscription` |
| Sync | `POST /sync/push`, `GET /sync/pull?cursor=` |
| Admin | `/admin/v1/{auth,dashboard,businesses,subscriptions,payments,plans,prices,providers,variants,fixtures,secrets,test,health,security-events,audit,ops}` |

Use gzip and ETags on list endpoints. `GET /verifications/{id}` may return `202` while a verification is pending.

Admin portal screens:

- dashboard: active, expiring, expired, signups, revenue, verification volume, success rate, provider health, open security events;
- businesses: search by name or phone; detail with owner, team, plan, expiry, history, payments, usage and rejected-scan counts;
- subscriptions: filters for expiring, expired and by plan;
- payment review queue: screenshot plus verification result, approve or reject;
- pricing: edit plan × duration prices and user limits with reason and effective date;
- providers: all providers and variants, QR/non-QR, legacy/current, status, geo, last probe, success rate, p95 latency, top errors and not-found confidence;
- provider test console, fixtures, versions, publish, rollback, kill switch and write-only secrets;
- platform payment accounts;
- security events;
- ops: admins, minimum app version, maintenance banner and feature flags;
- support lookup: who used this receipt first.

Admin security:

- separate admin table and tokens;
- mandatory TOTP 2FA;
- short sessions with visible session list;
- step-up re-auth for price changes, provider publish, suspend and manual grants;
- roles: `super_admin`, `finance`, `support`;
- immutable audit log enforced by DB permissions;
- optional IP allowlist;
- push/SMS alerts on admin logins and price edits.

---

## J. Offline sync, subscriptions, performance and operations

### J.1 Offline sync

- Batch push returns per-item results: `applied`, `duplicate`, `conflict`, `rejected`.
- Pull uses monotonic `change_log.seq`, not timestamps.
- Late offline sales keep `occurred_at` and `received_at`. `business_date` comes from `occurred_at`, bounded: not future, not older than N days.
- If a sale lands in a closed day, mark `late_entry` and require manager approval or day reopen. Never silently change a closed day.
- Verification needs connectivity. Otherwise the sale is `pending verification`.

### J.2 Credit

- Customers have credits with issue date, due date, principal and immutable ledger entries.
- Repayments are cash or verified receipts using the same engine, duplicate protection and repayment freshness window.
- Repayments post to `money_movements`.
- Status is `open`, `partial`, `paid` or computed `overdue`.
- Reports: per-customer statement as image/PDF and aging buckets `0–7`, `8–30`, `30+` days.
- Corrections are reversal entries. No late fees.

### J.3 Subscriptions

- Price changes apply to new orders only. Each subscription snapshots price paid.
- Renewals stack onto current `ends_at`.
- Upgrades convert remaining value into the new plan.
- Downgrade is blocked while active seats exceed the plan limit.
- Lifecycle: `active` → `grace` 7 days full access → `read_only` view/export → expired. Never delete data.
- Payment flow: owner picks plan and duration; order gets exact amount and platform account; owner pays and scans/uploads receipt.
- Auto-activation requires: verified, receiver strong and matching platform account, exact amount, not duplicate, paid after order creation.
- Receiver `none` is a hard reject here too, no override. A finance admin can approve a weak match.
- Otherwise payment goes to manual review with screenshot.
- FCM reminders at 7, 3 and 1 days.

### J.4 Hosting and egress

Cheki reports Telebirr and M-Pesa as Ethiopian-IP only. Treat that as an observation, not settled fact. Test before choosing hosting:

- from Ethiopian server;
- from Ethiopian mobile/home connection;
- from foreign VPS;

Record whether each priority provider answers, latency and status code. If blocked only abroad, route variants with `egress: et` through a small Ethiopian proxy. If datacenter ranges are blocked, use an Ethiopian ISP IP. This is config, not a deploy.

Start with one server in Ethiopia running `api`, `worker`, Postgres and Caddy. Grow by moving Postgres to its own box, then adding a read replica for reports. Ask a lawyer about Ethiopia personal-data law.

### J.5 Performance

- Tune `pgxpool` and use prepared statements. Add PgBouncer only when there are several app instances.
- One sale is one short transaction: sale + payments + ledger + rollup + claim + change log.
- Reports read rollups and indexed ranges.
- Index `business_id, business_date` on report tables and `(business_id, user_id, created_at)` on verifications.
- Keyset pagination only.
- Partition by month only after tens of millions of rows.
- Load test with k6 through Docker before launch: sale writes, day-report reads, 500+ concurrent verifications against mocked banks.
- Target p95 under 150 ms for non-bank endpoints. Verification speed is bounded by the bank.
- Scale order: bigger box → separate DB box → read replica for reports → partitioning.

### J.6 Reliability, security and tests

- Daily base backup plus WAL archive with PITR. Test restore monthly.
- Health endpoints: `/healthz`, `/readyz`, `/metrics`.
- Graceful shutdown and request IDs.
- Alerts on error rate, job backlog, DB saturation and provider degradation.
- CI runs: `golangci-lint`, `govulncheck`, unit tests, integration tests with testcontainers Postgres, and fixture regression per provider variant.
- Idempotency tests:
  - fire one sale 50 times concurrently and assert one sale and correct rollup;
  - kill process mid-transaction and retry;
  - property test: ledger sum equals rollup after random replays.
- Matcher tests for every provider mask rule, including receipt paid to different merchant, old receipt and duplicate across two businesses.
- Tenant isolation tests on every endpoint.
- Never log OCR text, phone numbers, account numbers or raw bank responses.
- Keep only redacted raw bank data for 90 days. Store screenshots only as subscription-payment evidence for 12 months.

---

## K. Milestones and acceptance criteria

Do not start the next milestone until all criteria pass. All commands run through Docker/Make.

### M0 Foundation

Build:

- repo layout;
- `Dockerfile`, `docker-compose.yml`, `.env.example`, `.dockerignore`, `Makefile`;
- config, logger, DB pool, migrations, OpenAPI, sqlc config;
- health endpoints, request ID, panic recovery, graceful shutdown;
- CI with lint, vuln check, unit tests;
- Goose migrations including River tables.

Acceptance:

- `make env && make keys && make dev` starts everything from a clean Docker environment;
- `postgres` healthcheck passes before `migrate`;
- `migrate` completes before `api` and `worker`;
- `curl http://localhost:8080/healthz` returns `200`;
- `make test`, `make lint` and `make vuln` pass in Docker;
- `make reset-db` rebuilds a clean database.

### M1 Identity

Build register, login, refresh, logout, OTP reset, password change, devices, memberships, team roles, tenant middleware, audit writer.

Acceptance:

- phone normalization tests pass for all accepted formats;
- login lockout works from `login_attempts`;
- refresh reuse revokes `family_id` outside grace;
- registration creates user, business, owner membership, cash account, settings and trial;
- cross-tenant requests return `404`;
- every role/permission matrix test passes;
- audit rows are append-only.

### M2 Request infrastructure

Build idempotency middleware, rate limits, change log, sync push/pull framework.

Acceptance:

- 50 concurrent creates produce one row and one rollup effect;
- `Idempotency-Key` replay returns original response with `Idempotent-Replayed: true`;
- in-progress returns `409`, mismatch returns `422`/`409` as specified;
- `change_log.seq` drives sync pull with no timestamp cursor.

### M3 Money core

Build money accounts, customers, sales, split payments, ledger, rollups, day report, closing and reopen.

Acceptance:

- sale transaction writes sale, payments, ledger, rollup and change log atomically;
- replay does not double-count;
- day report matches ledger for random replay property test;
- void creates reversal rows only;
- closing locks the day;
- reopen requires manager role and writes audit;
- late entry into closed day requires approval;
- p95 non-bank report/sale endpoints under 150 ms in local k6 test.

### M4 Verification engine

Build registry, config cache, detector, fetcher, parsers, hooks, matcher, claims, redaction, override, verification API, reverify River job, probe job and scan-abuse tracking.

Acceptance:

- config changes reload through `LISTEN/NOTIFY` and 30-second polling;
- SSRF tests reject arbitrary hosts, ports, redirects and oversized bodies;
- redaction tests confirm no sensitive fields in logs or `raw_min`;
- matcher tests pass for strong, weak, none, stale and duplicate cases;
- receiver `none` has no override path;
- stale override requires strong receiver and reason;
- rejected scans do not create claims;
- claim race test allows only one winner;
- verification retry does not re-hit mocked bank.

### M5 Providers wave 1

Seed and implement Telebirr, CBE current, CBE legacy, BOA, Dashen and Awash according to section H.

Acceptance:

- providers and variants visible in registry;
- variants without fixtures are `needs_sample` and disabled;
- fixture regression passes for every enabled variant, including old receipt where relevant;
- no invented endpoint, header or field name appears in code;
- egress `et` is set for Telebirr;
- Awash retries are 0;
- BOA miss is treated as inconclusive;
- CBE FT ref is never sent to the current variant.

### M6 Credit

Build customers, credits, issue/payment/reversal entries, repayment verification, statements and aging.

Acceptance:

- credit payment locks credit row with `FOR UPDATE`;
- balance_after is correct under concurrency;
- verified receipt repayment creates claim inside same transaction;
- reversal never updates prior entries;
- statement and aging outputs match ledger.

### M7 Subscriptions

Build plans, prices, orders, payment flow, auto-activation, manual review, entitlements and reminders.

Acceptance:

- seed prices match section B;
- price changes are append-only and affect new orders only;
- `UNIQUE (order_id)` prevents double activation;
- guarded order transition allows one winner only;
- inactive/read-only businesses cannot write;
- downgrade blocked when seats exceed limit;
- `GET /me` returns correct state for active, grace and expired;
- reminders are unique jobs.

### M8 Admin API

Build admin auth, TOTP, sessions, dashboard, business management, payments, pricing, provider config, fixtures, secrets, health, security events and audit.

Acceptance:

- admin 2FA enforced;
- step-up required for price change, provider publish, suspend and manual grant;
- secrets are write-only and never returned;
- audit log cannot be updated or deleted by app role;
- provider publish runs schema check and fixtures before publish;
- rollback restores previous version.

### M9 Admin PWA

Build mobile-first React + Vite + TypeScript portal in `web/admin`.

Acceptance:

- runs in Docker at `http://localhost:5173`;
- all screens in section I are reachable;
- admin token stored securely and session list visible;
- pricing and provider publish require step-up;
- all admin actions show request IDs and audit confirmation;
- PWA works on a phone-sized viewport.

### M10 Providers wave 2 + health

Seed and implement CBE Birr, Siinqee, Wegagen, Bunna, ZamZam and M-Pesa. Add probes, degradation detection and kill switches.

Acceptance:

- each provider's documented input modes and time zone are in config;
- positional PDF parser passes CBE Birr fixture;
- Wegagen mask rule tests pass for 13, 12 and 10-char accounts;
- Bunna token parser rejects wrong alphabets and accepts padded 44-char tokens;
- ZamZam masks full account number and never stores it raw;
- M-Pesa base64 PDF cap is enforced;
- probe job marks variant degraded on shape failures;
- kill switch returns unverifiable path.

### M11 Hardening

Run k6 load tests, security review, backup drill and pilot preparation.

Acceptance:

- k6 run through Docker covers sale writes, day-report reads and 500+ concurrent verifications against mocked banks;
- security review finds no tenant leak, SSRF, secret leak or sensitive logging;
- backup restore drill succeeds from Docker-run backup tooling;
- alerts verified for error rate, job backlog, DB saturation and provider degradation;
- 5–10 shop pilot plan documented;
- Zemen, eBirr, Coop and other research providers remain disabled until real receipts are captured.
