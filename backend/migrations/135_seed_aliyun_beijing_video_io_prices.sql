-- https://help.aliyun.com/zh/model-studio/model-pricing
-- Beijing on-demand CNY per second, 2026-12-30. Only insert missing policies.
-- Explicitly distinguish these from older output-only video prices.
WITH cny(model, resolution, input_rate, output_rate, hdr_output, fallback_rate) AS (
    VALUES
    ('happywan',           '480P',  0.30, 0.30, NULL, NULL),
    ('happywan',           '720P',  0.60, 0.60, NULL, NULL),
    ('happywan',           '1080P', 1.20, 1.20, NULL, NULL),
    ('happywan-prime',     '480P',  0.27, 0.45, NULL, NULL),
    ('happywan-prime',     '720P',  0.54, 0.90, NULL, NULL),
    ('happywan-prime',     '1080P', 1.08, 1.80, NULL, NULL),
    ('happywan-prime',     '4K',    1.98, 3.30, 3.80, NULL),
    ('wan3.0-video',       '480P',  0.30, 0.30, NULL, NULL),
    ('wan3.0-video',       '720P',  0.60, 0.60, NULL, NULL),
    ('wan3.0-video',       '1080P', 1.20, 1.20, NULL, NULL),
    ('wan3.0-video-prime', '480P',  0.45, 0.45, NULL, 0.30),
    ('wan3.0-video-prime', '720P',  0.90, 0.90, NULL, 0.60),
    ('wan3.0-video-prime', '1080P', 1.80, 1.80, NULL, 1.20)
), policies AS (
    SELECT model, jsonb_build_object(
        'currency', 'credits', 'billing_mode', 'video', 'price_unit', 'video_io_second',
        'resolution_prices', jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
            'resolution', resolution, 'input_unit_price', input_rate * credits,
            'unit_price', output_rate * credits, 'hdr_unit_price', hdr_output * credits,
            'fallback_unit_price', fallback_rate * credits
        )) ORDER BY array_position(ARRAY['480P','720P','1080P','4K'], resolution))
    ) AS pricing
    FROM cny CROSS JOIN (SELECT 11::numeric AS credits) conversion
    GROUP BY model
)
INSERT INTO settings (key, value)
SELECT 'gateway_model_policy_v1:' || encode(sha256(convert_to(lower(model), 'UTF8')), 'hex'),
       jsonb_build_object('model', model, 'enabled', true, 'updated_at', CURRENT_TIMESTAMP,
                          'pricing', pricing)::text
FROM policies
ON CONFLICT (key) DO NOTHING;
