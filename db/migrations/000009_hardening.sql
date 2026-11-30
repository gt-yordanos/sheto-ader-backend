-- +goose Up
ALTER TABLE sale_payments ADD COLUMN IF NOT EXISTS payload_hash bytea;

ALTER TABLE verifications ADD COLUMN IF NOT EXISTS request_hash bytea;
ALTER TABLE verifications ADD COLUMN IF NOT EXISTS currency text;
ALTER TABLE verifications ADD COLUMN IF NOT EXISTS fee_santim bigint;
ALTER TABLE verifications ADD COLUMN IF NOT EXISTS total_paid_santim bigint;
ALTER TABLE verifications ADD COLUMN IF NOT EXISTS transaction_type text;
ALTER TABLE verifications ADD COLUMN IF NOT EXISTS image_hash bytea;

-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conname = 'verifications_outcome_check' AND conrelid = 'verifications'::regclass
  ) THEN
    ALTER TABLE verifications
      ADD CONSTRAINT verifications_outcome_check CHECK (outcome IN (
        'pending', 'verified', 'not_found', 'needs_input', 'unreachable',
        'parse_error', 'ambiguous', 'duplicate', 'receiver_mismatch',
        'stale', 'amount_mismatch', 'amount_short', 'receiver_weak'
      ));
  END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_constraint
    WHERE conname = 'daily_summaries_nonempty' AND conrelid = 'daily_summaries'::regclass
  ) THEN
    ALTER TABLE daily_summaries
      ADD CONSTRAINT daily_summaries_nonempty CHECK (bucket <> '' AND source_type <> '');
  END IF;
END $$;
-- +goose StatementEnd

CREATE UNIQUE INDEX IF NOT EXISTS provider_variant_versions_one_published
  ON provider_variant_versions (variant_code) WHERE state = 'published';

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION money_movements_append_only() RETURNS trigger AS $$
BEGIN
  RAISE EXCEPTION 'money_movements is append-only';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS money_movements_no_update ON money_movements;
CREATE TRIGGER money_movements_no_update
  BEFORE UPDATE ON money_movements
  FOR EACH ROW EXECUTE FUNCTION money_movements_append_only();

DROP TRIGGER IF EXISTS money_movements_no_delete ON money_movements;
CREATE TRIGGER money_movements_no_delete
  BEFORE DELETE ON money_movements
  FOR EACH ROW EXECUTE FUNCTION money_movements_append_only();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION receipt_claims_no_delete() RETURNS trigger AS $$
BEGIN
  RAISE EXCEPTION 'receipt_claims cannot be deleted';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS receipt_claims_no_delete ON receipt_claims;
CREATE TRIGGER receipt_claims_no_delete
  BEFORE DELETE ON receipt_claims
  FOR EACH ROW EXECUTE FUNCTION receipt_claims_no_delete();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION notify_config_change() RETURNS trigger AS $$
BEGIN
  PERFORM pg_notify('sheto_config_changed', TG_TABLE_NAME || ':' || TG_OP);
  RETURN NULL;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS provider_variant_versions_config_changed ON provider_variant_versions;
CREATE TRIGGER provider_variant_versions_config_changed
  AFTER INSERT OR UPDATE OR DELETE ON provider_variant_versions
  FOR EACH STATEMENT EXECUTE FUNCTION notify_config_change();

DROP TRIGGER IF EXISTS platform_settings_config_changed ON platform_settings;
CREATE TRIGGER platform_settings_config_changed
  AFTER INSERT OR UPDATE OR DELETE ON platform_settings
  FOR EACH STATEMENT EXECUTE FUNCTION notify_config_change();

-- +goose Down
DROP TRIGGER IF EXISTS platform_settings_config_changed ON platform_settings;
DROP TRIGGER IF EXISTS provider_variant_versions_config_changed ON provider_variant_versions;
DROP FUNCTION IF EXISTS notify_config_change();

DROP TRIGGER IF EXISTS receipt_claims_no_delete ON receipt_claims;
DROP FUNCTION IF EXISTS receipt_claims_no_delete();

DROP TRIGGER IF EXISTS money_movements_no_delete ON money_movements;
DROP TRIGGER IF EXISTS money_movements_no_update ON money_movements;
DROP FUNCTION IF EXISTS money_movements_append_only();

DROP INDEX IF EXISTS provider_variant_versions_one_published;
ALTER TABLE daily_summaries DROP CONSTRAINT IF EXISTS daily_summaries_nonempty;
ALTER TABLE verifications DROP CONSTRAINT IF EXISTS verifications_outcome_check;
ALTER TABLE verifications DROP COLUMN IF EXISTS image_hash;
ALTER TABLE verifications DROP COLUMN IF EXISTS transaction_type;
ALTER TABLE verifications DROP COLUMN IF EXISTS total_paid_santim;
ALTER TABLE verifications DROP COLUMN IF EXISTS fee_santim;
ALTER TABLE verifications DROP COLUMN IF EXISTS currency;
ALTER TABLE verifications DROP COLUMN IF EXISTS request_hash;
ALTER TABLE sale_payments DROP COLUMN IF EXISTS payload_hash;
