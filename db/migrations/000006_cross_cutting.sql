-- +goose Up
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
  business_id uuid NOT NULL REFERENCES businesses(id),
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

CREATE INDEX audit_log_entity ON audit_log (entity, entity_id, at DESC);

-- +goose Down
DROP TABLE IF EXISTS audit_log;
DROP TABLE IF EXISTS change_log;
DROP TABLE IF EXISTS idempotency_keys;
