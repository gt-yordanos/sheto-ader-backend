-- +goose Up
ALTER TABLE credit_entries
  ADD CONSTRAINT credit_entries_verification_fkey
  FOREIGN KEY (verification_id) REFERENCES verifications(id);

ALTER TABLE credit_entries
  ADD CONSTRAINT credit_entries_reversal_link
  CHECK ((kind = 'reversal') = (reverses_entry_id IS NOT NULL));

ALTER TABLE credit_entries
  ADD CONSTRAINT credit_entries_funding_check
  CHECK (
    (kind = 'issue' AND method IS NULL AND money_account_id IS NULL)
    OR (kind IN ('payment','reversal') AND method IN ('cash','bank') AND money_account_id IS NOT NULL)
  );

ALTER TABLE credit_entries
  ADD CONSTRAINT credit_entries_verification_kind_check
  CHECK (verification_id IS NULL OR kind = 'payment');

CREATE UNIQUE INDEX credit_entries_one_issue
  ON credit_entries (credit_id) WHERE kind = 'issue';

CREATE UNIQUE INDEX credit_entries_verification_unique
  ON credit_entries (verification_id) WHERE verification_id IS NOT NULL;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION credit_entries_append_only() RETURNS trigger AS $$
BEGIN
  RAISE EXCEPTION 'credit_entries is append-only';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS credit_entries_no_update ON credit_entries;
-- +goose StatementBegin
CREATE TRIGGER credit_entries_no_update
  BEFORE UPDATE ON credit_entries
  FOR EACH ROW EXECUTE FUNCTION credit_entries_append_only();
-- +goose StatementEnd

DROP TRIGGER IF EXISTS credit_entries_no_delete ON credit_entries;
-- +goose StatementBegin
CREATE TRIGGER credit_entries_no_delete
  BEFORE DELETE ON credit_entries
  FOR EACH ROW EXECUTE FUNCTION credit_entries_append_only();
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION credit_entries_reversal_guard() RETURNS trigger AS $$
DECLARE
  target credit_entries%ROWTYPE;
BEGIN
  IF NEW.kind <> 'reversal' THEN
    RETURN NEW;
  END IF;
  SELECT * INTO target FROM credit_entries WHERE id = NEW.reverses_entry_id;
  IF NOT FOUND
     OR target.business_id <> NEW.business_id
     OR target.credit_id <> NEW.credit_id
     OR target.kind <> 'payment' THEN
    RAISE EXCEPTION 'invalid reversal target';
  END IF;
  IF NEW.amount_santim > target.amount_santim THEN
    RAISE EXCEPTION 'reversal exceeds payment amount';
  END IF;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS credit_entries_reversal_guard ON credit_entries;
-- +goose StatementBegin
CREATE TRIGGER credit_entries_reversal_guard
  BEFORE INSERT ON credit_entries
  FOR EACH ROW EXECUTE FUNCTION credit_entries_reversal_guard();
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER IF EXISTS credit_entries_reversal_guard ON credit_entries;
DROP TRIGGER IF EXISTS credit_entries_no_delete ON credit_entries;
DROP TRIGGER IF EXISTS credit_entries_no_update ON credit_entries;
DROP FUNCTION IF EXISTS credit_entries_reversal_guard();
DROP FUNCTION IF EXISTS credit_entries_append_only();

ALTER TABLE credit_entries DROP CONSTRAINT IF EXISTS credit_entries_verification_kind_check;
ALTER TABLE credit_entries DROP CONSTRAINT IF EXISTS credit_entries_funding_check;
ALTER TABLE credit_entries DROP CONSTRAINT IF EXISTS credit_entries_reversal_link;
ALTER TABLE credit_entries DROP CONSTRAINT IF EXISTS credit_entries_verification_fkey;

DROP INDEX IF EXISTS credit_entries_verification_unique;
DROP INDEX IF EXISTS credit_entries_one_issue;
