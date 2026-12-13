INSERT INTO account (slug, name)
VALUES ('northstar', 'Northstar Studio'), ('harbor', 'Harbor Labs')
ON CONFLICT DO NOTHING;

INSERT INTO meter (code, name_en, name_tr, unit_en, unit_tr, price_cents)
VALUES ('api', 'API requests', 'API istekleri', 'requests', 'istek', 2),
       ('compute', 'Compute time', 'İşlem süresi', 'minutes', 'dakika', 12),
       ('storage', 'Storage usage', 'Depolama kullanımı', 'GiB-hours', 'GiB-saat', 4)
ON CONFLICT DO NOTHING;

WITH rows AS (
    SELECT account, day_index, hour_index, code, meter_index,
           CASE code
               WHEN 'api' THEN (620 + (day_index * 93 + hour_index * 211) % 850)
               WHEN 'compute' THEN (63 + (day_index * 27 + hour_index * 17) % 100)
               ELSE (130 + (day_index * 19 + hour_index * 5) % 205)
           END / CASE WHEN account = 'northstar' THEN 1 ELSE 3 END AS quantity
    FROM (VALUES ('northstar'), ('harbor')) AS accounts(account)
    CROSS JOIN generate_series(0, 11) AS day_index
    CROSS JOIN generate_series(0, 2) AS hour_index
    CROSS JOIN (VALUES ('api', 1), ('compute', 2), ('storage', 3)) AS meters(code, meter_index)
)
INSERT INTO usage_event (account, event_id, meter, quantity, occurred_at, received_at)
SELECT account, format('6cf5a420-906d-4000-9000-%s', lpad((day_index * 9 + hour_index * 3 + meter_index)::text, 12, '0'))::uuid,
       code, quantity,
       TIMESTAMPTZ '2026-12-01 08:14:00+00' + day_index * interval '1 day' + hour_index * interval '4 hours',
       TIMESTAMPTZ '2026-12-01 08:15:00+00' + day_index * interval '1 day' + hour_index * interval '4 hours'
FROM rows
ORDER BY account, day_index, hour_index, meter_index
ON CONFLICT DO NOTHING;
