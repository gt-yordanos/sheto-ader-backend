-- +goose Up
CREATE TABLE providers (
  code text PRIMARY KEY,
  name text NOT NULL,
  kind text NOT NULL CHECK (kind IN ('bank','wallet','platform')),
  status text NOT NULL CHECK (
    status IN ('live','beta','degraded','dev','needs_sample','research','none','disabled')
  ),
  geo_restricted boolean NOT NULL DEFAULT false,
  egress text NOT NULL DEFAULT 'default' CHECK (egress IN ('default','et')),
  priority int NOT NULL DEFAULT 100,
  created_at timestamptz NOT NULL DEFAULT now()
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
  updated_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE provider_variant_versions (
  variant_code text NOT NULL REFERENCES provider_variants(variant_code),
  version int NOT NULL,
  config jsonb NOT NULL,
  state text NOT NULL CHECK (state IN ('draft','published','rolled_back')),
  published_by uuid REFERENCES platform_admins(id),
  published_at timestamptz,
  note text,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (variant_code, version)
);

CREATE TABLE provider_secrets (
  provider_code text NOT NULL REFERENCES providers(code),
  name text NOT NULL,
  value_enc bytea NOT NULL,
  updated_by uuid REFERENCES platform_admins(id),
  updated_at timestamptz NOT NULL DEFAULT now(),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (provider_code, name)
);

CREATE TABLE provider_fixtures (
  id uuid PRIMARY KEY,
  variant_code text NOT NULL REFERENCES provider_variants(variant_code),
  label text NOT NULL,
  input jsonb NOT NULL,
  response_body bytea,
  response_status int,
  response_headers jsonb,
  expected jsonb NOT NULL,
  is_old_receipt boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE provider_health (
  variant_code text NOT NULL REFERENCES provider_variants(variant_code),
  checked_at timestamptz NOT NULL DEFAULT now(),
  shape_ok boolean NOT NULL,
  latency_ms int,
  error text
);

CREATE INDEX provider_health_variant ON provider_health (variant_code, checked_at DESC);

CREATE TABLE verifications (
  id uuid PRIMARY KEY,
  business_id uuid NOT NULL REFERENCES businesses(id),
  user_id uuid NOT NULL REFERENCES users(id),
  device_id uuid REFERENCES devices(id),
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
  override_by uuid REFERENCES users(id),
  override_reason text,
  override_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (business_id, client_id)
);

CREATE INDEX verifications_user ON verifications (business_id, user_id, created_at DESC);
CREATE INDEX verifications_cache ON verifications (provider, input_fp) WHERE outcome = 'verified';

CREATE TABLE receipt_claims (
  provider text NOT NULL,
  ref_canonical text NOT NULL,
  business_id uuid NOT NULL REFERENCES businesses(id),
  purpose text NOT NULL CHECK (purpose IN ('sale','credit_payment','subscription')),
  ref_id uuid NOT NULL,
  claimed_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (provider, ref_canonical)
);

CREATE TABLE security_events (
  id uuid PRIMARY KEY,
  business_id uuid REFERENCES businesses(id),
  user_id uuid REFERENCES users(id),
  device_id uuid REFERENCES devices(id),
  kind text NOT NULL,
  detail jsonb NOT NULL DEFAULT '{}',
  at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX security_events_business_at ON security_events (business_id, at DESC);

-- +goose Down
DROP TABLE IF EXISTS security_events;
DROP TABLE IF EXISTS receipt_claims;
DROP TABLE IF EXISTS verifications;
DROP TABLE IF EXISTS provider_health;
DROP TABLE IF EXISTS provider_fixtures;
DROP TABLE IF EXISTS provider_secrets;
DROP TABLE IF EXISTS provider_variant_versions;
DROP TABLE IF EXISTS provider_variants;
DROP TABLE IF EXISTS providers;
