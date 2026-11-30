-- +goose Up
CREATE TABLE plans (
  code text PRIMARY KEY,
  name text NOT NULL,
  max_users int,
  sort int NOT NULL,
  active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE plan_prices (
  id uuid PRIMARY KEY,
  plan_code text NOT NULL REFERENCES plans(code),
  months int NOT NULL CHECK (months IN (1,3,6,12)),
  amount_santim bigint NOT NULL CHECK (amount_santim > 0),
  effective_from timestamptz NOT NULL,
  created_by uuid REFERENCES platform_admins(id),
  reason text,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX plan_prices_lookup ON plan_prices (plan_code, months, effective_from DESC);

CREATE TABLE platform_accounts (
  id uuid PRIMARY KEY,
  kind text NOT NULL CHECK (kind IN ('bank','wallet')),
  provider_code text NOT NULL REFERENCES providers(code),
  label text NOT NULL,
  holder_name text NOT NULL,
  acct_number_enc bytea,
  acct_last4 text,
  phone text,
  active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sub_orders (
  id uuid PRIMARY KEY,
  business_id uuid NOT NULL REFERENCES businesses(id),
  plan_code text NOT NULL REFERENCES plans(code),
  months int NOT NULL CHECK (months IN (1,3,6,12)),
  amount_santim bigint NOT NULL CHECK (amount_santim > 0),
  status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','paid','rejected','expired','canceled')),
  created_by uuid NOT NULL REFERENCES users(id),
  expires_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE sub_payments (
  id uuid PRIMARY KEY,
  order_id uuid NOT NULL REFERENCES sub_orders(id),
  verification_id uuid,
  screenshot_key text,
  status text NOT NULL CHECK (status IN ('auto_approved','pending_review','approved','rejected')),
  reviewed_by uuid REFERENCES platform_admins(id),
  reviewed_at timestamptz,
  note text,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE subscriptions (
  id uuid PRIMARY KEY,
  business_id uuid NOT NULL REFERENCES businesses(id),
  order_id uuid UNIQUE REFERENCES sub_orders(id),
  plan_code text NOT NULL REFERENCES plans(code),
  months int CHECK (months IN (1,3,6,12)),
  price_paid_santim bigint NOT NULL DEFAULT 0 CHECK (price_paid_santim >= 0),
  starts_at timestamptz NOT NULL,
  ends_at timestamptz NOT NULL,
  source text NOT NULL CHECK (source IN ('payment','admin_grant','trial')),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX subscriptions_business ON subscriptions (business_id, ends_at DESC);

CREATE TABLE platform_settings (
  key text PRIMARY KEY,
  value jsonb NOT NULL,
  updated_by uuid REFERENCES platform_admins(id),
  updated_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS platform_settings;
DROP TABLE IF EXISTS subscriptions;
DROP TABLE IF EXISTS sub_payments;
DROP TABLE IF EXISTS sub_orders;
DROP TABLE IF EXISTS platform_accounts;
DROP TABLE IF EXISTS plan_prices;
DROP TABLE IF EXISTS plans;
