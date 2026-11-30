-- +goose Up
CREATE TABLE credits (
  id uuid PRIMARY KEY,
  business_id uuid NOT NULL REFERENCES businesses(id),
  customer_id uuid NOT NULL REFERENCES customers(id),
  sale_id uuid REFERENCES sales(id),
  principal_santim bigint NOT NULL CHECK (principal_santim > 0),
  balance_santim bigint NOT NULL CHECK (balance_santim >= 0),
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
  business_id uuid NOT NULL REFERENCES businesses(id),
  kind text NOT NULL CHECK (kind IN ('issue','payment','reversal')),
  amount_santim bigint NOT NULL CHECK (amount_santim > 0),
  reverses_entry_id uuid REFERENCES credit_entries(id),
  balance_after_santim bigint NOT NULL CHECK (balance_after_santim >= 0),
  method text CHECK (method IN ('cash','bank')),
  money_account_id uuid REFERENCES money_accounts(id),
  verification_id uuid,
  by_user uuid NOT NULL REFERENCES users(id),
  occurred_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX credit_entries_credit ON credit_entries (credit_id, occurred_at);

-- +goose Down
DROP TABLE IF EXISTS credit_entries;
DROP TABLE IF EXISTS credits;
