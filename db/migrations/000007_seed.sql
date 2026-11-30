-- +goose Up
INSERT INTO plans (code, name, max_users, sort, active) VALUES
  ('starter', 'Starter', 1, 1, true),
  ('basic', 'Basic', 2, 2, true),
  ('business', 'Business', 5, 3, true),
  ('growth', 'Growth', 10, 4, true),
  ('unlimited', 'Unlimited', NULL, 5, true);

INSERT INTO plan_prices (id, plan_code, months, amount_santim, effective_from, reason) VALUES
  (gen_random_uuid(), 'starter', 1, 70000, now(), 'seed'),
  (gen_random_uuid(), 'starter', 3, 180000, now(), 'seed'),
  (gen_random_uuid(), 'starter', 6, 330000, now(), 'seed'),
  (gen_random_uuid(), 'starter', 12, 600000, now(), 'seed'),
  (gen_random_uuid(), 'basic', 1, 95000, now(), 'seed'),
  (gen_random_uuid(), 'basic', 3, 240000, now(), 'seed'),
  (gen_random_uuid(), 'basic', 6, 440000, now(), 'seed'),
  (gen_random_uuid(), 'basic', 12, 800000, now(), 'seed'),
  (gen_random_uuid(), 'business', 1, 100000, now(), 'seed'),
  (gen_random_uuid(), 'business', 3, 270000, now(), 'seed'),
  (gen_random_uuid(), 'business', 6, 500000, now(), 'seed'),
  (gen_random_uuid(), 'business', 12, 900000, now(), 'seed'),
  (gen_random_uuid(), 'growth', 1, 120000, now(), 'seed'),
  (gen_random_uuid(), 'growth', 3, 320000, now(), 'seed'),
  (gen_random_uuid(), 'growth', 6, 600000, now(), 'seed'),
  (gen_random_uuid(), 'growth', 12, 1100000, now(), 'seed'),
  (gen_random_uuid(), 'unlimited', 1, 150000, now(), 'seed'),
  (gen_random_uuid(), 'unlimited', 3, 400000, now(), 'seed'),
  (gen_random_uuid(), 'unlimited', 6, 750000, now(), 'seed'),
  (gen_random_uuid(), 'unlimited', 12, 1400000, now(), 'seed');

INSERT INTO platform_settings (key, value) VALUES
  ('trial_days', '14'::jsonb),
  ('grace_days', '7'::jsonb),
  ('verification_sync_budget_seconds', '8'::jsonb),
  ('freshness_minutes', '120'::jsonb),
  ('repayment_window_hours', '48'::jsonb),
  ('scan_alert_threshold', '5'::jsonb);

-- +goose Down
DELETE FROM platform_settings;
DELETE FROM plan_prices;
DELETE FROM plans;
