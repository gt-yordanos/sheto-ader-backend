-- +goose Up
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

CREATE INDEX customers_business ON customers (business_id);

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
  voided_by uuid REFERENCES users(id),
  void_reason text,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX sales_business_date ON sales (business_id, business_date);

CREATE TABLE sale_payments (
  id uuid PRIMARY KEY,
  sale_id uuid NOT NULL REFERENCES sales(id),
  business_id uuid NOT NULL REFERENCES businesses(id),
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
  business_id uuid NOT NULL REFERENCES businesses(id),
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
  business_id uuid NOT NULL REFERENCES businesses(id),
  business_date date NOT NULL,
  bucket text NOT NULL,
  source_type text NOT NULL,
  in_santim bigint NOT NULL DEFAULT 0,
  out_santim bigint NOT NULL DEFAULT 0,
  movement_count int NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (business_id, business_date, bucket, source_type)
);

CREATE TABLE day_closings (
  business_id uuid NOT NULL REFERENCES businesses(id),
  business_date date NOT NULL,
  expected jsonb NOT NULL,
  counted_cash_santim bigint NOT NULL,
  variance_santim bigint NOT NULL,
  opening_float_santim bigint NOT NULL DEFAULT 0,
  closed_by uuid NOT NULL REFERENCES users(id),
  closed_at timestamptz NOT NULL DEFAULT now(),
  reopened_by uuid REFERENCES users(id),
  reopened_at timestamptz,
  reopen_reason text,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (business_id, business_date)
);

-- +goose Down
DROP TABLE IF EXISTS day_closings;
DROP TABLE IF EXISTS daily_summaries;
DROP TABLE IF EXISTS money_movements;
DROP TABLE IF EXISTS sale_payments;
DROP TABLE IF EXISTS sales;
DROP TABLE IF EXISTS customers;
DROP TABLE IF EXISTS money_accounts;
