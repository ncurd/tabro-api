# Model Pricing Data

This directory contains a local copy of the mirrored model pricing data as a fallback mechanism.

## Source
The original file is maintained by the LiteLLM project and mirrored into the `price-mirror` branch of this repository via GitHub Actions:
- Mirror branch (configurable via `PRICE_MIRROR_REPO`): https://raw.githubusercontent.com/<your-repo>/price-mirror/model_prices_and_context_window.json
- Upstream source: https://raw.githubusercontent.com/BerriAI/litellm/main/model_prices_and_context_window.json

## Purpose
This local copy serves as a fallback when the remote file cannot be downloaded due to:
- Network restrictions
- Firewall rules
- DNS resolution issues
- GitHub being blocked in certain regions
- Docker container network limitations

## Update Process
The pricingService will:
1. First attempt to download the latest version from GitHub
2. If download fails, use this local copy as fallback
3. Log a warning when using the fallback file

## Manual Update
To manually update this file with the latest pricing data (if automation is unavailable):
```bash
curl -s https://raw.githubusercontent.com/BerriAI/litellm/main/model_prices_and_context_window.json -o model_prices_and_context_window.json
```

## File Format
The file contains JSON data with model pricing information including:
- Model names and identifiers
- Input/output token costs
- Context window sizes
- Model capabilities

GPT-6.1 Sol, GPT-6 Sol, GPT-6 Luna, and Claude Opus 5.5 entries use official provider pricing:
- OpenAI: https://developers.openai.com/api/docs/pricing
- Anthropic: https://platform.claude.com/docs/en/about-claude/pricing

GPT-6.1 Sol and GPT-6 Sol/Luna include standard, priority, flex, batch, and over-272K context rates. GPT-6.1 Sol cache reads cost $0.10 per million tokens at standard rates; GPT-6 Sol cache reads cost $0.20.
Opus 5.5 includes 5-minute/1-hour cache writes, cache reads at 5% of input, and the 2x fast multiplier. It has no long-context surcharge.

The same catalog retains explicit `max_input_tokens` / `max_output_tokens` for central billing admission. GPT-6.1 Sol, GPT-6 Sol, and GPT-6 Luna allow 922,000 input and 128,000 output tokens; Opus 5.5 allows 1,000,000 context and 128,000 synchronous output tokens. Sources:
- https://developers.openai.com/api/docs/models/gpt-6.1-sol
- https://developers.openai.com/api/docs/models/gpt-6-sol
- https://developers.openai.com/api/docs/models/gpt-6-luna
- https://platform.claude.com/docs/en/models/opus-5-5/overview

Admission requires an exact capability entry. Price-family fuzzy matching is not a safe bound for unknown models. Codex OAuth strips client output limits, so a request that may use OAuth reserves the full catalogued output cap. API-key Responses retains its executable limit. No-max requests receive the model cap; all text requests reserve the full input cap to cover transformed instructions, vision and WebSocket continuations. Settlement still charges actual usage and releases the difference.

GPT Image 2.6 Sunburst and Flare use the published Standard token rates: text input $5/M, cached text input $1.25/M, image input $8/M, cached image input $2/M, and image output $30/M. Both entries retain distinct image-input and cached-image-input fields. No fixed per-image or Batch price, bare `gpt-image-2.6` alias, or unannounced dated snapshot is supplied. Sources:

- https://developers.openai.com/api/docs/models/gpt-image-2.6-sunburst
- https://developers.openai.com/api/docs/models/gpt-image-2.6-flare
- https://developers.openai.com/api/docs/pricing

Local token billing requires an upstream modality breakdown. Group and channel image prices remain explicit overrides; central billing continues to use its frozen admission price rather than estimating an unbounded image-token reservation.

GPT-6.2 Astra and GPT-6.2 Sol use Standard prices of $8/$0.40/$40 and $2/$0.10/$10 per million input/cached-input/output tokens. Default 30-minute cache writes cost $10 and $2.50 per million tokens; 12-hour writes cost $20 and $5. The upstream cache-write TTL breakdown selects the corresponding price; unclassified writes retain the default 30-minute rate. Fast/Priority is 2x Standard. Above 272K total input tokens, input/cache rates double and output rates increase by 1.5x for the full request. Batch prices are 50% of Standard; no unsupported Flex price or unannounced dated model is supplied.

Ultrafast is 3x Standard until March 1, 2027 at 00:00 Pacific, then 6x. The billing policy preserves the selected multiplier in frozen credit quotes. Both models allow 922,000 input and 128,000 output tokens (1,050,000 context), and support the low/medium/high/xhigh/max reasoning variants. `none` and `minimal` are not advertised or normalized into another model. Sources:

- https://developers.openai.com/api/docs/models/gpt-6.2-astra
- https://developers.openai.com/api/docs/models/gpt-6.2-sol
- https://developers.openai.com/api/docs/pricing
- https://developers.openai.com/api/docs/guides/latest-model
- https://developers.openai.com/api/docs/guides/prompt-caching

[GPT-6.3 Astra](https://developers.openai.com/api/docs/models/gpt-6.3-astra) uses `gpt-6.3-astra`. Its input, output and context limits match GPT-6.2 Astra, as do its Standard, Batch, Fast, cache write and long-context prices. It supports low, medium, high, xhigh and max reasoning. [OpenAI's migration guide](https://developers.openai.com/api/docs/guides/latest-model) excludes Ultrafast and Pro mode. A credit reservation therefore covers at most the Fast tier and 12-hour cache writes at the applicable context length.

Qwen4-Max (`qwen4-max`, also looked up as `dashscope/qwen4-max` or `aliyun/qwen4-max`) has an explicit default USD price even when the remote mirror lacks the model. The default is the official Singapore/International standard rate per million tokens: input $1.50, output $4.50, 5-minute cache creation $1.875, 1-hour cache creation $3.00, and cache reads $0.075. Thinking and non-thinking use the same prices, including reasoning tokens in output. There is one input range, `0 < tokens <= 1,000,000`, with no long-context surcharge or automatic reasoning surcharge.

These model-only defaults cannot detect the supplier's endpoint or account billing region. The international USD price table separately lists Beijing and Global (Hong Kong, Frankfurt, Virginia, Tokyo) rates of $1.413 input, $4.24 output, $1.767 for 5-minute cache creation, $2.827 for 1-hour cache creation, and $0.071 for cache reads, per million tokens. Set administrator or channel prices in USD when those region-specific rates are required. Chinese-site CNY prices are not used as USD prices, and subscription Credits or preview discounts are not converted into token rates. `qwen4-max-preview` and its `qwen4.0-max-preview` alias are Token Plan only and receive no inferred pay-as-you-go fallback.

The international Qwen4-Max model detail documents a 1,000,000-token context. Its independent input limits are 991,808 without thinking and 983,616 with thinking; output limits are 131,072 without thinking and 262,144 combined thinking/answer tokens with thinking. The bundled pricing entry retains these largest independent input/output bounds; the separate Aliyun capability catalog supplies protocol admission limits. Limits published for another deployment or preview are not substituted for these international limits. Sources:

- https://www.alibabacloud.com/help/en/model-studio/model-pricing
- https://www.alibabacloud.com/help/en/model-studio/qwen4-max
- https://www.alibabacloud.com/help/zh/model-studio/explicit-cache-qwen4
- https://help.aliyun.com/en/model-studio/qwen4-max-preview

Last updated: 2026-12-17
