# Aliyun text model catalogue

The 2026-12-30 Beijing update uses the [Model Studio catalogue](https://www.qianwenai.com/models?region=cn-beijing&service-site=asia-pacific-china),
[text model list](https://help.aliyun.com/zh/model-studio/model-list-text-generation)
and [retirement notices](https://help.aliyun.com/zh/model-studio/model-depreciation).
Each record in `text_models.json` links to its official source.

The catalogue stores input limits, output limits and context windows separately.
Input and output maxima cannot be added to infer context capacity. Thinking
and non-thinking limits remain separate where the provider documents a
distinction. An absent limit remains unknown. When a model card rounds the
input maximum, `reserve_context_for_input` explicitly allows billing to reserve
the full documented context as a safe upper bound.

Bare Model Studio IDs and supplier-qualified IDs are distinct records. For
example, `glm-5` and `ZHIPU/GLM-5` have different hosted limits. Only the explicit
`aliyun/` and `dashscope/` namespaces resolve to the same Model Studio record.
Arbitrary aliases, unlisted snapshots and guessed suffixes do not inherit limits.

`default_suggestion` controls the recommended model list. Historical model IDs
can retain verified limits for existing account mappings without being suggested
for new configurations. `beijing_only` limits suggestions to Beijing
pay-as-you-go endpoints. A configured account whitelist still takes precedence.

## Calling models

For official Model Studio API key accounts, use `/v1/chat/completions` with
`messages`. Catalogued models use the supplier's native Chat endpoint so
translation options, thinking controls, multimedia parts and cache options
reach the supplier. Streaming requests collect terminal usage even when
the client omits `stream_options.include_usage`. The non-realtime
`qwen3.8-omni-flash` accepts `input_audio` and returns text. Its prompt token
count includes audio. The gateway buffers the required upstream stream for
clients that request a single response.

Central billing requires an executable output limit. For
`MiniMax/MiniMax-M3` and `MiniMax/MiniMax-M3.1-Flash` supply
`max_completion_tokens`. For `MiniMax/MiniMax-M4`, the default is the
[recommended 131072](https://help.aliyun.com/zh/model-studio/minimax-api-by-minimax).
All three leave the model output maximum unset. Their reservations allow the
[documented ten-token reporting variance](https://help.aliyun.com/zh/model-studio/qwen-api-via-openai-chat-completions)
without changing the supplier request. On older Chat APIs where `max_tokens`
only limits the visible answer, the reservation covers the model output ceiling.

## Updating the catalogue

This file contains capabilities only. It never installs a zero price or changes
pricing. Capability discovery and credit reservation can therefore work even
when a remote pricing mirror has not added the model yet. Calls still need a
configured or otherwise available price.

The frontend suggestion list is derived from the same records and checked by
`TestFrontendAndBackendAliyunSuggestionsStayInSync`. After updating the catalogue,
regenerate `frontend/src/data/aliyunTextModels.json` from the IDs whose
`default_suggestion` is true. Also regenerate
`frontend/src/data/aliyunBeijingTextModels.json` from the subset with
`beijing_only` set. Preserve catalogue order in both files.
