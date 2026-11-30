-- +goose Up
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
  scan_alert_threshold int NOT NULL DEFAULT 5,
  created_at timestamptz NOT NULL DEFAULT now()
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
  device_id uuid REFERENCES devices(id),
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
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','disabled')),
  created_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS platform_admins;
DROP TABLE IF EXISTS otp_codes;
DROP TABLE IF EXISTS login_attempts;
DROP TABLE IF EXISTS refresh_tokens;
DROP TABLE IF EXISTS devices;
DROP INDEX IF EXISTS memberships_one_owner;
DROP TABLE IF EXISTS memberships;
DROP TABLE IF EXISTS business_settings;
DROP TABLE IF EXISTS businesses;
DROP TABLE IF EXISTS users;
