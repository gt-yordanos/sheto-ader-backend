-- +goose Up
INSERT INTO providers (code, name, kind, status, geo_restricted, egress, priority)
VALUES
  ('cbe', 'Commercial Bank of Ethiopia', 'bank', 'live', false, 'default', 10),
  ('telebirr', 'Telebirr', 'wallet', 'live', true, 'et', 10),
  ('boa', 'Bank of Abyssinia', 'bank', 'live', false, 'default', 20),
  ('dashen', 'Dashen Bank', 'bank', 'live', false, 'default', 20),
  ('awash', 'Awash Bank', 'bank', 'live', false, 'default', 20)
ON CONFLICT (code) DO UPDATE SET
  name = EXCLUDED.name,
  kind = EXCLUDED.kind,
  status = EXCLUDED.status,
  geo_restricted = EXCLUDED.geo_restricted,
  egress = EXCLUDED.egress,
  priority = EXCLUDED.priority;

INSERT INTO provider_variants (
  id, provider_code, variant_code, generation, detect_only, rewrite_to, input_modes, enabled, active_version
)
VALUES
  (gen_random_uuid(), 'cbe', 'cbe.current', 'current', false, NULL, ARRAY['qr','link'], false, 1),
  (gen_random_uuid(), 'cbe', 'cbe.legacy_ft', 'legacy', false, NULL, ARRAY['ocr','link'], false, 1),
  (gen_random_uuid(), 'telebirr', 'telebirr.current', 'current', false, NULL, ARRAY['qr','ocr','link'], false, 1),
  (gen_random_uuid(), 'boa', 'boa.current', 'current', false, NULL, ARRAY['ocr','link'], false, 1),
  (gen_random_uuid(), 'dashen', 'dashen.current', 'current', false, NULL, ARRAY['qr','ocr','link'], false, 1),
  (gen_random_uuid(), 'awash', 'awash.current', 'current', false, NULL, ARRAY['link'], false, 1)
ON CONFLICT (variant_code) DO UPDATE SET
  provider_code = EXCLUDED.provider_code,
  generation = EXCLUDED.generation,
  detect_only = EXCLUDED.detect_only,
  rewrite_to = EXCLUDED.rewrite_to,
  input_modes = EXCLUDED.input_modes,
  enabled = EXCLUDED.enabled,
  active_version = EXCLUDED.active_version,
  updated_at = now();

INSERT INTO provider_variant_versions (variant_code, version, config, state, published_by, published_at, note)
VALUES
  (
    'cbe.current',
    1,
    jsonb_build_object(
      'detect', jsonb_build_object(
        'hosts', jsonb_build_array('mbreciept.cbe.com.et'),
        'ref_regex', '^(fHCx|v2-)[A-Za-z0-9_-]{14,24}$',
        'priority', 10
      ),
      'inputs', jsonb_build_array(
        jsonb_build_object('name', 'receipt_id', 'from', 'url.path[0]', 'required', true)
      ),
      'request', jsonb_build_object(
        'method', 'GET',
        'url', 'https://mb.cbe.com.et/api/v1/transactions/public/transaction-detail/{receipt_id}',
        'headers', jsonb_build_object(
          'X-App-ID', '$secret.cbe_app_id',
          'X-App-Version', '$secret.cbe_app_ver'
        ),
        'timeout_ms', 6000,
        'retries', 0,
        'allow_hosts', jsonb_build_array('mb.cbe.com.et')
      ),
      'response', jsonb_build_object(
        'kind', 'json',
        'not_found', jsonb_build_array(jsonb_build_object('contains', 'Invalid or tampered')),
        'not_found_confidence', 'definitive',
        'map', jsonb_build_object(
          'amount', '$.amount',
          'payer', '$.senderName',
          'receiver', '$.receiverName',
          'receiver_acct', '$.receiverAccount',
          'time', '$.date',
          'reference', '$.reference'
        )
      ),
      'mask_rule', 'keep_first1_last4',
      'time', jsonb_build_object('zone', 'Africa/Addis_Ababa', 'precision', 'datetime'),
      'ocr_viable', false,
      'limits', jsonb_build_object('rps', 5, 'concurrency', 10),
      'freshness', jsonb_build_object('max_minutes', 120)
    ),
    'draft',
    NULL,
    NULL,
    'm5 seed'
  ),
  (
    'cbe.legacy_ft',
    1,
    jsonb_build_object(
      'detect', jsonb_build_object(
        'hosts', jsonb_build_array('apps.cbe.com.et:100'),
        'ref_regex', '^FT[A-Za-z0-9]{10}$',
        'priority', 20
      ),
      'inputs', jsonb_build_array(
        jsonb_build_object('name', 'ft_ref', 'from', 'text.token[0]', 'required', true),
        jsonb_build_object('name', 'account_last8', 'from', 'text.token[1]', 'required', true)
      ),
      'request', jsonb_build_object(
        'method', 'GET',
        'url', 'https://apps.cbe.com.et:100/?id={ft_ref}{account_last8}',
        'headers', '{}'::jsonb,
        'timeout_ms', 20000,
        'retries', 0,
        'allow_hosts', jsonb_build_array('apps.cbe.com.et:100')
      ),
      'response', jsonb_build_object(
        'kind', 'pdf_labels',
        'not_found', jsonb_build_array(jsonb_build_object('status', 404, 'contains', 'You Are Not Allowed to See This Data, Please Check your Link')),
        'not_found_confidence', 'definitive',
        'map', '{}'::jsonb
      ),
      'mask_rule', 'keep_first1_last4',
      'time', jsonb_build_object('zone', 'Africa/Addis_Ababa', 'precision', 'datetime'),
      'ocr_viable', true,
      'limits', jsonb_build_object('rps', 1, 'concurrency', 2),
      'freshness', jsonb_build_object('max_minutes', 120)
    ),
    'draft',
    NULL,
    NULL,
    'm5 seed'
  ),
  (
    'telebirr.current',
    1,
    jsonb_build_object(
      'detect', jsonb_build_object(
        'hosts', jsonb_build_array('transactioninfo.ethiotelecom.et'),
        'ref_regex', '^[A-Z]{2,3}[A-Z0-9]{7,8}$',
        'priority', 10
      ),
      'inputs', jsonb_build_array(
        jsonb_build_object('name', 'txn_no', 'from', 'url.path[1]', 'required', true)
      ),
      'request', jsonb_build_object(
        'method', 'GET',
        'url', 'https://transactioninfo.ethiotelecom.et/receipt/{txn_no}',
        'headers', '{}'::jsonb,
        'timeout_ms', 6000,
        'retries', 0,
        'allow_hosts', jsonb_build_array('transactioninfo.ethiotelecom.et')
      ),
      'response', jsonb_build_object(
        'kind', 'html_labels',
        'not_found', jsonb_build_array(),
        'not_found_confidence', 'inconclusive',
        'map', '{}'::jsonb
      ),
      'mask_rule', 'none',
      'time', jsonb_build_object('zone', 'Africa/Addis_Ababa', 'precision', 'datetime'),
      'ocr_viable', true,
      'limits', jsonb_build_object('rps', 2, 'concurrency', 5),
      'freshness', jsonb_build_object('max_minutes', 120)
    ),
    'draft',
    NULL,
    NULL,
    'm5 seed'
  ),
  (
    'boa.current',
    1,
    jsonb_build_object(
      'detect', jsonb_build_object(
        'hosts', jsonb_build_array('cs.bankofabyssinia.com'),
        'ref_regex', '^[A-Z]{2}[A-Z0-9]+$',
        'priority', 20
      ),
      'inputs', jsonb_build_array(
        jsonb_build_object('name', 'ref_last5', 'from', 'url.query[trx]', 'required', true)
      ),
      'request', jsonb_build_object(
        'method', 'GET',
        'url', 'https://cs.bankofabyssinia.com/api/onlineSlip/getDetails/?id={ref_last5}',
        'headers', '{}'::jsonb,
        'timeout_ms', 6000,
        'retries', 0,
        'allow_hosts', jsonb_build_array('cs.bankofabyssinia.com')
      ),
      'response', jsonb_build_object(
        'kind', 'html_labels',
        'not_found', jsonb_build_array(),
        'not_found_confidence', 'inconclusive',
        'map', '{}'::jsonb
      ),
      'mask_rule', 'none',
      'time', jsonb_build_object('zone', 'Africa/Addis_Ababa', 'precision', 'datetime'),
      'ocr_viable', true,
      'limits', jsonb_build_object('rps', 2, 'concurrency', 5),
      'freshness', jsonb_build_object('max_minutes', 120)
    ),
    'draft',
    NULL,
    NULL,
    'm5 seed'
  ),
  (
    'dashen.current',
    1,
    jsonb_build_object(
      'detect', jsonb_build_object(
        'hosts', jsonb_build_array('receipts.dashenbanksc.com'),
        'ref_regex', '^[A-Z0-9]{16}$',
        'priority', 20
      ),
      'inputs', jsonb_build_array(
        jsonb_build_object('name', 'ft_ref', 'from', 'url.path[1]', 'required', true)
      ),
      'request', jsonb_build_object(
        'method', 'GET',
        'url', 'https://receipts.dashenbanksc.com/receipt/{ft_ref}',
        'headers', '{}'::jsonb,
        'timeout_ms', 6000,
        'retries', 0,
        'allow_hosts', jsonb_build_array('receipts.dashenbanksc.com')
      ),
      'response', jsonb_build_object(
        'kind', 'html_labels',
        'not_found', jsonb_build_array(),
        'not_found_confidence', 'inconclusive',
        'map', '{}'::jsonb
      ),
      'mask_rule', 'none',
      'time', jsonb_build_object('zone', 'Africa/Addis_Ababa', 'precision', 'datetime'),
      'ocr_viable', true,
      'limits', jsonb_build_object('rps', 2, 'concurrency', 5),
      'freshness', jsonb_build_object('max_minutes', 120)
    ),
    'draft',
    NULL,
    NULL,
    'm5 seed'
  ),
  (
    'awash.current',
    1,
    jsonb_build_object(
      'detect', jsonb_build_object(
        'hosts', jsonb_build_array('awashpay.awashbank.com:8225'),
        'ref_regex', '^-[A-Za-z0-9]+-[A-Za-z0-9]+$',
        'priority', 20
      ),
      'inputs', jsonb_build_array(
        jsonb_build_object('name', 'receipt_path', 'from', 'url.path[0]', 'required', true)
      ),
      'request', jsonb_build_object(
        'method', 'GET',
        'url', 'https://awashpay.awashbank.com:8225/{receipt_path}',
        'headers', '{}'::jsonb,
        'timeout_ms', 6000,
        'retries', 0,
        'allow_hosts', jsonb_build_array('awashpay.awashbank.com:8225')
      ),
      'response', jsonb_build_object(
        'kind', 'html_labels',
        'not_found', jsonb_build_array(),
        'not_found_confidence', 'inconclusive',
        'map', '{}'::jsonb
      ),
      'mask_rule', 'none',
      'time', jsonb_build_object('zone', 'Africa/Addis_Ababa', 'precision', 'datetime'),
      'ocr_viable', false,
      'limits', jsonb_build_object('rps', 1, 'concurrency', 2),
      'freshness', jsonb_build_object('max_minutes', 120)
    ),
    'draft',
    NULL,
    NULL,
    'm5 seed'
  )
ON CONFLICT (variant_code, version) DO UPDATE SET
  config = EXCLUDED.config,
  state = EXCLUDED.state,
  note = EXCLUDED.note;

-- +goose Down
DELETE FROM provider_variant_versions WHERE variant_code IN (
  'cbe.current','cbe.legacy_ft','telebirr.current','boa.current','dashen.current','awash.current'
) AND version = 1 AND note = 'm5 seed';
DELETE FROM provider_variants WHERE variant_code IN (
  'cbe.current','cbe.legacy_ft','telebirr.current','boa.current','dashen.current','awash.current'
);
DELETE FROM providers WHERE code IN ('cbe','telebirr','boa','dashen','awash');
