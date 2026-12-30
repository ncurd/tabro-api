-- Beijing (cn-beijing), 2026-12-30. Standard, synchronous list prices in CNY.
-- https://www.qianwenai.com/models?region=cn-beijing&service-site=asia-pacific-china
-- https://help.aliyun.com/zh/model-studio/model-pricing
-- https://help.aliyun.com/zh/model-studio/context-cache
-- Unit conversion is applied exactly once, using PostgreSQL numeric arithmetic.
-- A policy is global to its exact public model ID. Do not change the account
-- whitelist or any prior administrator decision (including a price reset).
WITH conversion AS (SELECT 11::numeric AS credits),
-- Token amounts per million. First band starts at zero. Later thresholds are
-- exclusive, in tokens (1K = 1000). Shared rows list exact IDs, never patterns.
token_cny(ids, above_tokens, input_cny, output_cny, hit, write_5m, explicit_hit, write_1h, thinking_output, off_peak) AS (
    VALUES
    ('qwen4-max', 0, 10, 30, 0.5, 12.5, NULL, 20, NULL, NULL),
    ('qwen4-35b-a3b', 0, 0.4, 2.4, 0.02, 0.5, NULL, 0.8, NULL, NULL),
    ('qwen3.8-max,qwen3.8-max-0902,qwen3.8-max-2026-09-02,qwen3.8-2.4t-a95b', 0, 12, 36, 1.5, 15, 1, NULL, NULL, NULL),
    ('qwen3.8-27b', 0, 3, 12, 0.6, 3.75, 0.3, NULL, NULL, NULL),
    ('qwen3.8-flash', 0, 0.8, 2.7, 0.1, 1.25, NULL, NULL, NULL, NULL),
    ('qwen3.8-omni-flash', 0, 0.8, 2.7, 0.1, NULL, NULL, NULL, NULL, NULL),
    ('qwen3.7-max,qwen3.7-max-2026-06-08,qwen3.7-max-2026-05-20', 0, 12, 36, 2.4, 15, 1.2, NULL, NULL, NULL),
    ('qwen3.7-max-preview,qwen3.7-max-2026-05-17', 0, 12, 36, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen3.7-plus,qwen3.7-plus-2026-05-26', 0, 2, 8, 0.4, 2.5, 0.2, NULL, NULL, NULL),
    ('qwen3.7-plus,qwen3.7-plus-2026-05-26', 256000, 6, 24, 1.2, 7.5, 0.6, NULL, NULL, NULL),
    ('qwen3.7-flash,qwen3.7-flash-2026-07-15', 0, 0.2, 0.8, 0.04, 0.25, 0.02, NULL, NULL, NULL),
    ('qwen3.7-flash,qwen3.7-flash-2026-07-15', 32000, 0.6, 2.4, 0.12, 0.75, 0.06, NULL, NULL, NULL),
    ('qwen3.7-flash,qwen3.7-flash-2026-07-15', 256000, 1.2, 4.8, 0.24, 1.5, 0.12, NULL, NULL, NULL),
    ('qwen3.6-plus,qwen3.6-plus-2026-04-02', 0, 2, 12, 0.2, 2.5, NULL, NULL, NULL, NULL),
    ('qwen3.6-plus,qwen3.6-plus-2026-04-02', 256000, 8, 48, 0.8, 10, NULL, NULL, NULL, NULL),
    ('qwen3.6-flash,qwen3.6-flash-2026-04-16', 0, 1.2, 7.2, 0.12, 1.5, NULL, NULL, NULL, NULL),
    ('qwen3.6-flash,qwen3.6-flash-2026-04-16', 256000, 4.8, 28.8, 0.48, 6, NULL, NULL, NULL, NULL),
    ('qwen3.6-27b', 0, 3, 18, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen3.6-35b-a3b', 0, 1.8, 10.8, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen3.5-plus,qwen3.5-plus-2026-04-20,qwen3.5-plus-2026-02-15', 0, 0.8, 4.8, 0.08, 1, NULL, NULL, NULL, NULL),
    ('qwen3.5-plus,qwen3.5-plus-2026-04-20,qwen3.5-plus-2026-02-15', 128000, 2, 12, 0.2, 2.5, NULL, NULL, NULL, NULL),
    ('qwen3.5-plus,qwen3.5-plus-2026-04-20,qwen3.5-plus-2026-02-15', 256000, 4, 24, 0.4, 5, NULL, NULL, NULL, NULL),
    ('qwen3.5-flash,qwen3.5-flash-2026-02-23', 0, 0.2, 2, 0.02, 0.25, NULL, NULL, NULL, NULL),
    ('qwen3.5-flash,qwen3.5-flash-2026-02-23', 128000, 0.8, 8, 0.08, 1, NULL, NULL, NULL, NULL),
    ('qwen3.5-flash,qwen3.5-flash-2026-02-23', 256000, 1.2, 12, 0.12, 1.5, NULL, NULL, NULL, NULL),
    ('qwen3.5-397b-a17b', 0, 1.2, 7.2, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen3.5-397b-a17b', 128000, 3, 18, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen3.5-122b-a10b', 0, 0.8, 6.4, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen3.5-122b-a10b', 128000, 2, 16, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen3.5-27b', 0, 0.6, 4.8, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen3.5-27b', 128000, 1.8, 14.4, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen3.5-35b-a3b', 0, 0.4, 3.2, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen3.5-35b-a3b', 128000, 1.6, 12.8, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen3-coder-flash,qwen3-coder-flash-2025-07-28', 0, 1, 4, 0.2, 1.25, 0.1, NULL, NULL, NULL),
    ('qwen3-coder-flash,qwen3-coder-flash-2025-07-28', 32000, 1.5, 6, 0.3, 1.875, 0.15, NULL, NULL, NULL),
    ('qwen3-coder-flash,qwen3-coder-flash-2025-07-28', 128000, 2.5, 10, 0.5, 3.125, 0.25, NULL, NULL, NULL),
    ('qwen3-coder-flash,qwen3-coder-flash-2025-07-28', 256000, 5, 25, 1, 6.25, 0.5, NULL, NULL, NULL),
    ('qwen3-vl-plus', 0, 1, 10, 0.2, 1.25, 0.1, NULL, NULL, NULL),
    ('qwen3-vl-plus', 32000, 1.5, 15, 0.3, 1.875, 0.15, NULL, NULL, NULL),
    ('qwen3-vl-plus', 128000, 3, 30, 0.6, 3.75, 0.3, NULL, NULL, NULL),
    ('qwen-plus,qwen-plus-latest', 0, 0.8, 2, 0.16, 1, 0.08, NULL, 8, NULL),
    ('qwen-plus,qwen-plus-latest', 128000, 2.4, 20, 0.48, 3, 0.24, NULL, 24, NULL),
    ('qwen-plus,qwen-plus-latest', 256000, 4.8, 48, 0.96, 6, 0.48, NULL, 64, NULL),
    ('qwen-plus-2025-07-14,qwen-plus-2025-04-28', 0, 0.8, 2, NULL, NULL, NULL, NULL, 8, NULL),
    ('qwen-plus-2025-01-25', 0, 0.8, 2, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen-flash', 0, 0.15, 1.5, 0.03, 0.188, 0.015, NULL, NULL, NULL),
    ('qwen-flash', 128000, 0.6, 6, 0.12, 0.75, 0.06, NULL, NULL, NULL),
    ('qwen-flash', 256000, 1.2, 12, 0.24, 1.5, 0.12, NULL, NULL, NULL),
    ('qwen-max', 0, 2.4, 9.6, 0.48, NULL, NULL, NULL, NULL, NULL),
    ('qwen-long,qwen3.5-ocr', 0, 0.5, 2, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen-mt-plus', 0, 1.8, 5.4, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen-mt-flash', 0, 0.7, 1.95, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen-mt-lite', 0, 0.6, 1.6, NULL, NULL, NULL, NULL, NULL, NULL),
    ('qwen-doc-turbo', 0, 0.6, 1, 0.12, 0.75, 0.06, NULL, NULL, NULL),
    ('qwen-plus-character', 0, 0.8, 2, 0.16, 1, 0.08, NULL, NULL, NULL),
    ('qwen-flash-character', 0, 0.25, 1.5, 0.05, NULL, NULL, NULL, NULL, NULL),
    ('qwen-flash-character-2026-02-26', 0, 0.18, 1.5, 0.036, NULL, NULL, NULL, NULL, NULL),
    ('qwen-vl-ocr,qwen-vl-ocr-2025-11-20', 0, 0.3, 0.5, NULL, NULL, NULL, NULL, NULL, NULL),
    ('gui-plus,gui-plus-2026-02-26', 0, 1.5, 4.5, NULL, NULL, NULL, NULL, NULL, NULL),
    ('tongyi-intent-detect-v3', 0, 0.4, 1, NULL, NULL, NULL, NULL, NULL, NULL),
    ('tongyi-xiaomi-analysis-flash', 0, 0.2, 0.4, 0.04, NULL, NULL, NULL, NULL, NULL),
    ('tongyi-xiaomi-analysis-pro', 0, 1, 2.7, 0.2, NULL, NULL, NULL, NULL, NULL),
    ('glm-5', 0, 4, 18, 0.8, NULL, NULL, NULL, NULL, NULL),
    ('glm-5', 32000, 6, 22, 1.2, NULL, NULL, NULL, NULL, NULL),
    ('glm-5.1', 0, 6, 24, 1.2, 7.5, 0.6, NULL, NULL, NULL),
    ('glm-5.1', 32000, 8, 28, 1.6, 10, 0.8, NULL, NULL, NULL),
    ('glm-5.2,glm-5.3,glm-5.4,ZHIPU/GLM-5.1,ZHIPU/GLM-5.2,ZHIPU/GLM-5.3,ZHIPU/GLM-5.4', 0, 8, 28, 2, NULL, NULL, NULL, NULL, NULL),
    ('glm-5.2-fast-preview,glm-5.3-prime', 0, 16, 56, 4, NULL, NULL, NULL, NULL, NULL),
    ('ZHIPU/GLM-5', 0, 6, 22, 1.5, NULL, NULL, NULL, NULL, NULL),
    ('ZHIPU/GLM-5.3-Flash', 0, 0.8, 2.8, 0.23, NULL, NULL, NULL, NULL, NULL),
    ('ZHIPU/GLM-5.3-FlashX', 0, 2, 7, 0.57, NULL, NULL, NULL, NULL, NULL),
    ('deepseek-v4-pro', 0, 12, 24, 1, NULL, NULL, NULL, NULL, NULL),
    ('deepseek-v4-pro-0813', 0, 9, 27, 0.9, NULL, NULL, NULL, NULL, 0.5),
    ('deepseek-v4-flash-0731', 0, 3, 9, 0.3, NULL, NULL, NULL, NULL, 0.5),
    ('deepseek-v4.1-flash,deepseek-v4.1-flash-1017,deepseek-v4.1-flash-1214', 0, 2, 8, 0.04, NULL, NULL, NULL, NULL, 0.5),
    ('siliconflow/deepseek-r1-0528', 0, 4, 16, NULL, NULL, NULL, NULL, NULL, NULL),
    ('siliconflow/deepseek-v3-0324', 0, 2, 8, NULL, NULL, NULL, NULL, NULL, NULL),
    ('siliconflow/deepseek-v3.1-terminus', 0, 4, 12, NULL, NULL, NULL, NULL, NULL, NULL),
    ('siliconflow/deepseek-v3.2', 0, 2, 3, NULL, NULL, NULL, NULL, NULL, NULL),
    ('vanchin/deepseek-r1', 0, 4, 16, 1.6, NULL, NULL, NULL, NULL, NULL),
    ('vanchin/deepseek-v3', 0, 2, 8, 0.8, NULL, NULL, NULL, NULL, NULL),
    ('vanchin/deepseek-v3.1-terminus', 0, 4, 12, 1.6, NULL, NULL, NULL, NULL, NULL),
    ('vanchin/deepseek-v3.2-think', 0, 2, 3, 0.2, NULL, NULL, NULL, NULL, NULL),
    ('vanchin/deepseek-v4-pro', 0, 12, 24, 1, NULL, NULL, NULL, NULL, NULL),
    ('vanchin/deepseek-v4-pro-0813', 0, 9, 27, 0.3, NULL, NULL, NULL, NULL, NULL),
    ('vanchin/deepseek-v4.1-flash,vanchin/deepseek-v4.1-flash-1017,vanchin/deepseek-v4.1-flash-1214', 0, 2, 8, 0.04, NULL, NULL, NULL, NULL, NULL),
    ('vanchin/deepseek-ocr', 0, 0.216, 0.216, NULL, NULL, NULL, NULL, NULL, NULL),
    ('kimi-k3.1-pro', 0, 13, 68, 1.3, 13, NULL, 26, NULL, NULL),
    ('kimi-k3.1-pro-prime,kimi/kimi-k3.1-pro-highspeed', 0, 26, 136, 1.3, NULL, NULL, NULL, NULL, NULL),
    ('kimi-k3', 0, 20, 100, 2, 20, NULL, 40, NULL, NULL),
    ('kimi-k2.7-code,kimi-k2.6', 0, 6.5, 27, 1.3, 8.125, 0.65, NULL, NULL, NULL),
    ('kimi-k2.5', 0, 4, 21, 0.8, 5, 0.4, NULL, NULL, NULL),
    ('kimi/kimi-k3.1-pro', 0, 13, 68, 1.3, NULL, NULL, NULL, NULL, NULL),
    ('kimi/kimi-k3', 0, 20, 100, 2, NULL, NULL, NULL, NULL, NULL),
    ('kimi/kimi-k2.7-code-highspeed', 0, 13, 54, 2.6, NULL, NULL, NULL, NULL, NULL),
    ('kimi/kimi-k2.7-code', 0, 6.5, 27, 1.3, NULL, NULL, NULL, NULL, NULL),
    ('kimi/kimi-k2.6', 0, 6.5, 27, 1.1, NULL, NULL, NULL, NULL, NULL),
    ('MiniMax/MiniMax-M4', 0, 5, 20, 0.3, NULL, NULL, NULL, NULL, NULL),
    ('MiniMax/MiniMax-M3.1-Flash', 0, 1, 4, 0.1, NULL, NULL, NULL, NULL, NULL),
    ('MiniMax/MiniMax-M3', 0, 4.2, 16.8, 0.84, NULL, NULL, NULL, NULL, NULL),
    ('MiniMax/MiniMax-M2.7,MiniMax-M2.5', 0, 2.1, 8.4, 0.42, NULL, NULL, NULL, NULL, NULL),
    ('MiniMax/MiniMax-M2.5,MiniMax/MiniMax-M2.1', 0, 2.1, 8.4, 0.21, NULL, NULL, NULL, NULL, NULL),
    ('xiaomi/mimo-v2.6-pro-ultraspeed', 0, 30, 60, 0.25, NULL, NULL, NULL, NULL, NULL),
    ('stepfun/step-5', 0, 7, 20, 0.7, NULL, NULL, NULL, NULL, NULL),
    ('stepfun/step-5-preview', 0, 7, 20, 0.35, NULL, NULL, NULL, NULL, NULL),
    ('stepfun/step-3.7-flash', 0, 1.35, 8.1, 0.27, NULL, NULL, NULL, NULL, NULL),
    ('unisound/unisound-u2', 0, 1, 2, 0.2, NULL, NULL, NULL, NULL, NULL),
    ('antdigital/Ling-3.1-flash', 0, 2, 6, 0.4, NULL, NULL, NULL, NULL, NULL),
    ('antdigital/ling-3.2-air', 0, 0.5, 1.5, 0.1, NULL, NULL, NULL, NULL, NULL),
    ('Xing/Xing4.1-Preview', 0, 1.5, 6, 0.03, NULL, NULL, NULL, NULL, NULL)
),
token_rates AS (
    SELECT model, above_tokens, jsonb_strip_nulls(jsonb_build_object(
        'input_price_per_million', input_cny * credits,
        'output_price_per_million', output_cny * credits,
        'cache_read_price_per_million', hit * credits,
        'cache_write_price_per_million', write_5m * credits,
        'explicit_cache_read_price_per_million', explicit_hit * credits,
        'cache_write_1h_price_per_million', write_1h * credits,
        'thinking_output_price_per_million', thinking_output * credits,
        'off_peak_multiplier', off_peak
    )) AS rates
    FROM token_cny CROSS JOIN conversion CROSS JOIN LATERAL unnest(string_to_array(ids, ',')) AS ids(model)
),
unit_cny(ids, mode, unit, amount) AS (
    VALUES
    ('qwen3-asr-flash,qwen-audio-3.0-asr-flash,fun-asr-flash-2026-06-15,fun-asr-flash-8k-realtime,fun-asr-flash-8k-realtime-2026-01-28', 'audio', 'second', 0.00022),
    ('paraformer-realtime-v2,paraformer-realtime-8k-v2', 'audio', 'second', 0.00024),
    ('fun-asr-realtime,fun-asr-realtime-2026-02-28,fun-asr-mtl-realtime-2025-12-10,qwen-audio-3.0-asr-flash-streaming', 'audio', 'second', 0.00033),
    -- TTS prices are published per 10,000 billing characters.
    ('qwen3-tts-flash', 'audio', 'character', 0.8 / 10000),
    ('qwen3-tts-flash-realtime,qwen-audio-3.0-tts-flash,cosyvoice-v3-flash', 'audio', 'character', 1.0 / 10000),
    ('qwen-audio-3.1-tts-plus,qwen-audio-3.0-tts-plus', 'audio', 'character', 1.4 / 10000),
    ('cosyvoice-v3-plus,cosyvoice-v2', 'audio', 'character', 2.0 / 10000),
    ('qwen-voice-enrollment', 'per_request', 'request', 0.01),
    ('qwen-image-3.0', 'image', 'image', 0.18),
    ('qwen-image-2.1-pro', 'image', 'image', 0.25),
    ('qwen-image-2.1-turbo,z-image-turbo', 'image', 'image', 0.10),
    ('qwen-image-2.0,qwen-image-2.0-2026-03-03,wan2.7-image', 'image', 'image', 0.20),
    ('qwen-image-2.0-pro,qwen-image-2.0-pro-2026-06-22,qwen-image-2.0-pro-2026-04-22,qwen-image-2.0-pro-2026-03-03,wan2.7-image-pro', 'image', 'image', 0.50)
),
resolution_cny(ids, mode, unit, prices) AS (
    VALUES
    ('qwen-image-3.0-pro', 'image', 'image', '{"1K":0.25,"2K":0.5}'::jsonb),
    ('happyhorse-1.1-t2v,happyhorse-1.1-i2v,happyhorse-1.1-r2v', 'video', 'second', '{"480P":0.45,"720P":0.9,"1080P":1.2}'),
    ('happyhorse-1.0-t2v,happyhorse-1.0-i2v,happyhorse-1.0-r2v', 'video', 'second', '{"720P":0.9,"1080P":1.6}'),
    ('wan2.7-t2v,wan2.7-t2v-2026-06-12,wan2.7-t2v-2026-04-25,wan2.7-i2v,wan2.7-i2v-2026-04-25,wan2.7-r2v,wan2.7-r2v-2026-06-12', 'video', 'second', '{"720P":0.6,"1080P":1}')
),
policies AS (
    SELECT base.model, base.rates || jsonb_strip_nulls(jsonb_build_object(
        'billing_mode', 'token', 'price_unit', 'million_tokens',
        'token_tiers', (SELECT jsonb_agg(t.rates || jsonb_build_object('above_input_tokens', t.above_tokens) ORDER BY t.above_tokens)
                        FROM token_rates t WHERE t.model = base.model AND t.above_tokens > 0)
    )) AS pricing
    FROM token_rates base WHERE above_tokens = 0
    UNION ALL
    SELECT model, jsonb_build_object('billing_mode', mode, 'price_unit', unit, 'unit_price', amount * credits)
    FROM unit_cny CROSS JOIN conversion CROSS JOIN LATERAL unnest(string_to_array(ids, ',')) AS ids(model)
    UNION ALL
    SELECT model, jsonb_build_object('billing_mode', mode, 'price_unit', unit,
        'resolution_prices', (SELECT jsonb_agg(jsonb_build_object('resolution', key, 'unit_price', value::numeric * credits)
                                              ORDER BY length(key), key) FROM jsonb_each_text(prices)))
    FROM resolution_cny CROSS JOIN conversion CROSS JOIN LATERAL unnest(string_to_array(ids, ',')) AS ids(model)
)
INSERT INTO settings (key, value)
SELECT 'gateway_model_policy_v1:' || encode(sha256(convert_to(lower(model), 'UTF8')), 'hex'),
       jsonb_build_object('model', model, 'enabled', true, 'updated_at', CURRENT_TIMESTAMP,
                          'pricing', pricing || '{"currency":"credits"}'::jsonb)::text
FROM policies
ON CONFLICT (key) DO NOTHING;
