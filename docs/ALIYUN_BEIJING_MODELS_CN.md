# 阿里云北京地域模型与自定义积分价

2026 年 12 月 30 日按[千问北京模型市场](https://www.qianwenai.com/models?region=cn-beijing&service-site=asia-pacific-china)、[阿里云模型目录](https://help.aliyun.com/zh/model-studio/models)、[模型价格](https://help.aliyun.com/zh/model-studio/model-pricing)和[上下文缓存](https://help.aliyun.com/zh/model-studio/context-cache)核对。选用中国内地北京地域按量标准价，每 1 元人民币折算 11 积分。不计免费额度、限时优惠、资源包、订阅或 Batch 折扣。

| 类别 | 新增推荐 ID | 写入自定义价格的 ID | 默认计费单位 |
| --- | ---: | ---: | --- |
| 文本和多模态对话 | 48 | 120 | 每百万 Token，区分输入和输出 |
| 图像生成 | 13 | 13 | 每张 |
| 视频生成 | 12 | 17 | 每秒，按分辨率选档，4 款分别计输入和输出 |
| 语音识别、合成 | 14 | 19 | 每秒或每计费字符 |
| 音色注册 | 0 | 1 | 每次 |
| 合计 | **87** | **170** | |

按精确 API 模型 ID 去重，不同快照、供应商前缀各计一项。北京的 117 个默认文本 ID 均已定价。另外 3 个旧快照仅供已有授权映射使用。移出默认推荐的 17 个下线或退役 ID 仍保留历史映射，见[下线公告](https://help.aliyun.com/zh/model-studio/model-depreciation)。推荐目录不会授予上游权限，已有账号白名单继续生效。

## 新增推荐

- **千问通用和专用模型**（18） `qwen4-35b-a3b`、`qwen3.8-omni-flash`、`qwen-long`、`qwen-mt-plus`、`qwen-mt-flash`、`qwen-mt-lite`、`qwen-doc-turbo`、`qwen-plus-character`、`qwen-flash-character`、`qwen-flash-character-2026-02-26`、`qwen3.5-ocr`、`qwen-vl-ocr`、`qwen-vl-ocr-2025-11-20`、`gui-plus`、`gui-plus-2026-02-26`、`tongyi-intent-detect-v3`、`tongyi-xiaomi-analysis-flash`、`tongyi-xiaomi-analysis-pro`。
- **GLM 和 DeepSeek**（7） `glm-5.3-prime`、`glm-5.4`、`ZHIPU/GLM-5.4`、`deepseek-v4.1-flash-1214`、`vanchin/deepseek-v4.1-flash-1017`、`vanchin/deepseek-v4.1-flash-1214`、`vanchin/deepseek-ocr`。
- **Kimi**（10） `kimi-k3.1-pro`、`kimi-k3.1-pro-prime`、`kimi-k2.7-code`、`kimi-k2.6`、`kimi/kimi-k3.1-pro-highspeed`、`kimi/kimi-k3.1-pro`、`kimi/kimi-k3`、`kimi/kimi-k2.7-code-highspeed`、`kimi/kimi-k2.7-code`、`kimi/kimi-k2.6`。
- **MiniMax**（5） `MiniMax/MiniMax-M4`、`MiniMax/MiniMax-M3.1-Flash`、`MiniMax/MiniMax-M2.7`、`MiniMax/MiniMax-M2.5`、`MiniMax/MiniMax-M2.1`。
- **其他供应商**（8） `xiaomi/mimo-v2.6-pro-ultraspeed`、`stepfun/step-5`、`stepfun/step-5-preview`、`stepfun/step-3.7-flash`、`unisound/unisound-u2`、`antdigital/Ling-3.1-flash`、`antdigital/ling-3.2-air`、`Xing/Xing4.1-Preview`。
- **图像**（13） `qwen-image-2.0`、`qwen-image-2.0-2026-03-03`、`qwen-image-2.0-pro`、`qwen-image-2.0-pro-2026-03-03`、`qwen-image-2.0-pro-2026-04-22`、`qwen-image-2.0-pro-2026-06-22`、`qwen-image-2.1-pro`、`qwen-image-2.1-turbo`、`qwen-image-3.0`、`qwen-image-3.0-pro`、`wan2.7-image`、`wan2.7-image-pro`、`z-image-turbo`。
- **视频**（12） `happyhorse-1.0-i2v`、`happyhorse-1.0-t2v`、`happyhorse-1.1-i2v`、`happyhorse-1.1-r2v`、`happyhorse-1.1-t2v`、`wan2.7-i2v`、`wan2.7-i2v-2026-04-25`、`wan2.7-r2v`、`wan2.7-r2v-2026-06-12`、`wan2.7-t2v`、`wan2.7-t2v-2026-04-25`、`wan2.7-t2v-2026-06-12`。
- **语音**（14） `cosyvoice-v2`、`cosyvoice-v3-flash`、`cosyvoice-v3-plus`、`fun-asr-flash-2026-06-15`、`fun-asr-flash-8k-realtime`、`fun-asr-flash-8k-realtime-2026-01-28`、`fun-asr-mtl-realtime-2025-12-10`、`fun-asr-realtime-2026-02-28`、`paraformer-realtime-8k-v2`、`qwen-audio-3.0-asr-flash`、`qwen-audio-3.0-tts-flash`、`qwen-audio-3.0-tts-plus`、`qwen-audio-3.1-tts-plus`、`qwen3-tts-flash`。

仅为历史映射保留 `qwen-plus-2025-01-25`、`qwen-plus-2025-04-28`、`qwen-plus-2025-07-14`。

## 积分与结算

后端启动时自动执行[迁移 134](../backend/migrations/134_seed_aliyun_beijing_credit_prices.sql)和[迁移 135](../backend/migrations/135_seed_aliyun_beijing_video_io_prices.sql)。脚本保留人民币原始单价，数据库用十进制乘以 11，按模型 ID 写入带 `currency: "credits"` 的自定义价格。两个协议共享相同 ID 的价格。迁移只补缺项，保留已有价格、停用和重置记录，不修改账号或渠道。以后调价可在管理端修改或增加迁移，已执行的迁移文件应保持不变。

1. 使用包含上述迁移的新版后端和配套管理端。旧版无法识别双向视频价格单位 `video_io_second`，升级时避免新旧服务同时读写。
2. 打开「模型管理」（`/admin/models`），将默认的「有提供方」改为「全部模型」，按 ID 搜索。价格来源为「手动价格」。
3. 需要修改时点击「调整价格」，确认币种为「积分」。表内已换算，直接输入积分单价。渠道覆盖优先于手动价格，用户或分组倍率仍生效。

170 条包括两种接入方式可选的 166 个不同 ID、3 个历史快照及 1 个音色注册计费 ID。OpenAI 兼容方式覆盖 121 项，DashScope 原生覆盖 82 项，其中 37 项共用。另有美国专属的 `happywan-prime-us` 及[已下线](https://help.aliyun.com/zh/model-studio/model-depreciation)的 `qwen3-tts-vc-2026-01-22` 保留在原有映射中，不写入北京现行价。

| 模型 | 用量或价格档位 | 人民币 | 积分 |
| --- | --- | ---: | ---: |
| [qwen4-max](https://www.qianwenai.com/models/qwen4-max?region=cn-beijing) | 输入 / 输出，每百万 Token | 10 / 30 | 110 / 330 |
| qwen4-35b-a3b | 输入 / 输出，每百万 Token | 0.4 / 2.4 | 4.4 / 26.4 |
| qwen3.7-flash | 输入 32,001 到 256,000 Token，输入 / 输出每百万 | 0.6 / 2.4 | 6.6 / 26.4 |
| deepseek-v4.1-flash-1214 | 忙时输入 / 输出，每百万 Token | 2 / 8 | 22 / 88 |
| qwen-image-3.0-pro | 1K / 2K 每张 | 0.25 / 0.5 | 2.75 / 5.5 |
| wan2.7-t2v | 720P / 1080P 每秒 | 0.6 / 1 | 6.6 / 11 |
| happywan-prime | 720P 输入 / 输出，每秒 | 0.54 / 0.9 | 5.94 / 9.9 |
| happywan-prime | 4K 输入 / SDR 输出 / HDR 输出，每秒 | 1.98 / 3.3 / 3.8 | 21.78 / 36.3 / 41.8 |
| wan3.0-video-prime | 720P 正常服务 / 降级服务，每秒 | 0.9 / 0.6 | 9.9 / 6.6 |
| qwen-audio-3.1-tts-plus | 每万计费字符 | 1.4 | 15.4 |
| qwen-voice-enrollment | 每次 | 0.01 | 0.11 |

- 自定义价格对同一公开模型 ID 全局生效，忽略大小写。不同地域或供应商复用一个 ID 时，可用渠道价格或独立别名区分。渠道价优先。积分价仍应用用户专属或分组倍率，OIDC 不重复兑换。详见[计费说明](BILLING_CENTER_GATEWAY_CN.md)。
- 文本的 1K 按 1,000 Token 计算。按含缓存的总输入量选档，整次使用同一档。缓存读取、显式缓存、5 分钟和 1 小时写入、思考输出按各型号配置区分。以 qwen3.7-flash 为例，32,000 Token 用首档，32,001 Token 全部用第二档。
- 5 款 DeepSeek 按响应完成时刻计费。北京时间工作日周一至周五 09:00–12:00 和 14:00–18:00 为忙时，节假日及周末含调休上班日为闲时，闲时半价。网关按忙时上限预留。日历覆盖[2026 年](https://www.beijing.gov.cn/cs/gncs/zcwj/202603/t20260327_4568275.html)和[2027 年](https://chinajob.mohrss.gov.cn/h5/c/2026-11-09/635850.shtml)，后续年份需同步放假安排。
- 图片自动尺寸按最高可用价格预留，按实际分辨率结算。语音合成按上游报告的计费字符数计算，每万字符报价先除以 10,000。

### 参考视频计费

`happywan`、`happywan-prime`、`wan3.0-video` 和 `wan3.0-video-prime` 的新预置价按输出分辨率选档。费用为输入秒数 × 输入单价 + 输出秒数 × 输出单价。已配置的单向秒价继续按输出结算。

- [HappyWan](https://help.aliyun.com/zh/model-studio/happywan-video-generation-api-reference) 有参考视频时，输入上限为 45 秒。4K HDR 单独选输出价。例如 4 秒参考视频和 5.5 秒 HDR 输出合计 4 × 21.78 + 5.5 × 41.8 = 317.02 积分。
- [Wan 3.0](https://help.aliyun.com/zh/model-studio/wan3-video-generation-api-reference) 输入上限 15 秒，输入与输出合计不超过 30 秒。Prime 请求按照 `usage.served_model` 选价格，降级时使用冻结的标准服务价。
- 结算读取 `usage.input_video_duration` 和 `usage.output_video_duration`。有参考视频但缺少输入时长、缺少输出时长、无法确认 4K 动态范围或 Prime 实际服务模型时，等待补全上游用量，避免重复或错误扣费。

## 配置两种接入方式

进入「账号管理 → 添加账号 → 阿里云」，选择接入方式并填写同地域的百炼 API Key。以下数量指北京按量账号的推荐目录，实际还取决于业务空间授权、账号白名单、渠道限制、模型启停和价格。

| 接入方式 | 北京共享地址 | 千问北京地域或北京专属工作空间 | 保存的平台和可用分组 |
| --- | --- | --- | --- |
| OpenAI 兼容 | 117 个文本及多模态 ID | 另有 4 个 Qwen Image 2.1 / 3.0 ID | `openai`，OpenAI 分组或全平台分组 |
| DashScope 原生 | 33 个千问文本、9 个图像、13 个视频和 20 个语音 ID | 图像增加至 13 个，视频增加至 18 个 | `dashscope`，DashScope 分组或全平台分组 |

- 新建阿里云账号时，选择接入方式会自动填入[千问北京地域](https://platform.qianwenai.com/docs/developer-guides/getting-started/regions)的地址。OpenAI 兼容地址为 `https://cn-beijing.maas.qianwenaiapi.com/compatible-mode/v1`，DashScope 原生地址为 `https://cn-beijing.maas.qianwenaiapi.com/api/v1`。手动指定其他地域或专属工作空间后，切换接入方式会保留所选主机。原域名 `maas.qianwenaiapi.com` 与北京等效。Token Plan 使用单独的 `token-plan.maas.qianwenaiapi.com`，仅可选 OpenAI 兼容方式。
- 原共享地址 `https://dashscope.aliyuncs.com` 仍可使用。已有 DashScope 账号未设置地址时，网关仍沿用该共享地址。专属工作空间使用 `https://<WorkspaceId>.cn-beijing.maas.aliyuncs.com`，请替换工作空间 ID。兼容方式自动补齐 `/compatible-mode/v1`。原生方式保存根地址，由网关选择具体的 `/api/v1` 或 WebSocket 路径。参见[官方地域和端点表](https://help.aliyun.com/zh/model-studio/base-url)。
- 两种方式同时使用时，分别创建两个 API Key 账号，可绑定同一个全平台分组。具备两种接口权限的同一地域密钥可复用。若希望固定某一模型的协议，可仅在目标账号白名单中保留该模型，或通过独立分组和客户端 Key 指定。切换新建账号的接入方式会重置模型选择，保留可用的分组。已保存账号的协议固定，旧的兼容账号及图片转换映射继续可用。
- 对于同一全平台分组内两种方式均已显式配置的相同 ID，对话优先 OpenAI 兼容，图片生成优先 DashScope。独立分组仍按各自的路由优先级执行。测试连接只发送文本请求，纯媒体白名单请使用相应的业务接口验证。
- 对话统一调用 `POST /v1/chat/completions`。原生分支按[DashScope 文本接口](https://help.aliyun.com/zh/model-studio/qwen-api-via-dashscope)分别转发至 text-generation 或 multimodal-generation，目前接收纯文本消息，支持流式及非流式响应。工具、联网搜索和媒体附件不会在原生分支中转发。模型见[兼容目录](../frontend/src/data/aliyunTextModels.json)及[原生文本目录](../frontend/src/data/aliyunDashScopeTextModels.json)。兼容方式的 MiniMax M3 和 M3.1-Flash 中心计费请求需传 `max_completion_tokens`，M4 默认 131,072。
- 图片统一调用 `POST /v1/images/generations`。DashScope 共享地址可使用 Qwen Image 2.0、Wan 2.7、Z-Image，千问北京地域和专属工作空间另支持 Qwen Image 2.1 和 3.0。启用中心计费时，图片模型使用精确的上游 ID，避免修改计费产品。
- 语音和视频走 DashScope 账号。3 款 8 kHz 转写需传 8 kHz 单声道 PCM16。Qwen Image 2.1 可用参考图。Qwen Image 3.0 的付费图片输入、Wan 2.7 的参考视频输入暂未开放。参见[语音接口](REALTIME_SPEECH_CN.md)与[公开 API](../frontend/src/docs/public-api.mdx)。
- 本批只接入可匹配现有调用协议并有可执行计费上限的用法。按 Token 结算的 Qwen-Audio 3.1 ASR Flash 和 TTS Flash、使用另一套实时协议的 qwen3-asr-flash-realtime 暂未接入。历史文本型号 `qwen3-max` 已下线，保留原价格配置。
