-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION plan_prices_append_only() RETURNS trigger AS $$
BEGIN
  RAISE EXCEPTION 'plan_prices is append-only';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS plan_prices_no_update ON plan_prices;
CREATE TRIGGER plan_prices_no_update
  BEFORE UPDATE ON plan_prices
  FOR EACH ROW EXECUTE FUNCTION plan_prices_append_only();

DROP TRIGGER IF EXISTS plan_prices_no_delete ON plan_prices;
CREATE TRIGGER plan_prices_no_delete
  BEFORE DELETE ON plan_prices
  FOR EACH ROW EXECUTE FUNCTION plan_prices_append_only();

-- +goose Down
DROP TRIGGER IF EXISTS plan_prices_no_delete ON plan_prices;
DROP TRIGGER IF EXISTS plan_prices_no_update ON plan_prices;
DROP FUNCTION IF EXISTS plan_prices_append_only();
