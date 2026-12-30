import { describe, expect, it, vi } from 'vitest'
import aliyunTextModels from '@/data/aliyunTextModels.json'
import aliyunBeijingTextModels from '@/data/aliyunBeijingTextModels.json'

vi.mock('@/api/admin/accounts', () => ({
  getAntigravityDefaultModelMapping: vi.fn()
}))

import {
  buildModelMappingObject,
  getModelsByPlatform,
  getPresetMappingsByPlatform
} from '../useModelWhitelist'

describe('useModelWhitelist', () => {
  it('offers DashScope HTTP speech models separately from unsupported token-based audio protocols', () => {
    const models = getModelsByPlatform('dashscope', 'apikey')
    expect(models).toEqual(expect.arrayContaining([
      'qwen-audio-3.0-asr-flash', 'fun-asr-flash-2026-06-15', 'fun-asr-realtime-2026-02-28', 'fun-asr-mtl-realtime-2025-12-10',
      'paraformer-realtime-8k-v2', 'fun-asr-flash-8k-realtime', 'fun-asr-flash-8k-realtime-2026-01-28',
      'qwen3-tts-flash', 'qwen-audio-3.1-tts-plus', 'qwen-audio-3.0-tts-plus', 'qwen-audio-3.0-tts-flash',
      'cosyvoice-v3-plus', 'cosyvoice-v3-flash', 'cosyvoice-v2'
    ]))
    expect(models).not.toContain('qwen-audio-3.1-tts-flash')
    expect(models).not.toContain('qwen-audio-3.1-asr-flash')
  })

  it.each([
    'https://dashscope.aliyuncs.com/compatible-mode/v1',
    'https://dashscope.aliyuncs.cn/compatible-mode/v1',
    'https://workspace-123.cn-beijing.maas.aliyuncs.com/api/v1'
  ])('offers the Beijing text catalog for API keys at %s', baseUrl => {
    expect(getModelsByPlatform('openai', 'apikey', baseUrl)).toEqual(aliyunTextModels)
    expect(getModelsByPlatform('openai', 'apikey', baseUrl)).not.toContain('gpt-6.2-astra')
    expect(getPresetMappingsByPlatform('openai', 'apikey', baseUrl).map(preset => preset.to)).toEqual(aliyunTextModels)
  })

  it.each([
    'https://dashscope-intl.aliyuncs.com/compatible-mode/v1',
    'https://dashscope-us.aliyuncs.com/compatible-mode/v1',
    'https://coding.dashscope.aliyuncs.com/v1',
    'https://coding-intl.dashscope.aliyuncs.com/v1',
    'https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1',
    'https://workspace-123.ap-southeast-1.maas.aliyuncs.com/compatible-mode/v1'
  ])('omits Beijing-only releases for %s', baseUrl => {
    const shared = aliyunTextModels.filter(model => !aliyunBeijingTextModels.includes(model))
    expect(getModelsByPlatform('openai', 'apikey', baseUrl)).toEqual(shared)
    expect(getPresetMappingsByPlatform('openai', 'apikey', baseUrl).map(preset => preset.to)).toEqual(shared)
    expect(shared).not.toContain('MiniMax/MiniMax-M4')
  })

  it.each(['com', 'cn'])('suggests Qwen Image on Beijing workspace Images endpoints (.%s)', suffix => {
    const baseUrl = `https://workspace-123.cn-beijing.maas.aliyuncs.${suffix}/compatible-mode/v1/`
    const images = [
      'qwen-image-3.0-pro', 'qwen-image-3.0', 'qwen-image-2.1-pro', 'qwen-image-2.1-turbo',
      'wan2.7-image-pro', 'wan2.7-image', 'z-image-turbo',
      'qwen-image-2.0-pro', 'qwen-image-2.0-pro-2026-06-22', 'qwen-image-2.0-pro-2026-04-22', 'qwen-image-2.0-pro-2026-03-03',
      'qwen-image-2.0', 'qwen-image-2.0-2026-03-03'
    ]
    expect(getModelsByPlatform('openai', 'apikey', baseUrl)).toEqual([...aliyunTextModels, ...images])
    expect(getPresetMappingsByPlatform('openai', 'apikey', baseUrl).map(entry => entry.to)).toEqual([...aliyunTextModels, ...images])
    expect(getModelsByPlatform('openai', 'oauth', baseUrl)).not.toContain('qwen-image-3.0-pro')
    expect(getModelsByPlatform('dashscope', 'apikey', baseUrl)).not.toContain('qwen-image-3.0-pro')
  })

  it('offers Qwen, GLM and DeepSeek for explicit Aliyun or Qwen catalogs', () => {
    for (const platform of ['qwen', 'aliyun']) {
      const models = getModelsByPlatform(platform)
      expect(models).toEqual(aliyunTextModels)
      for (const prefix of ['qwen', 'glm-', 'deepseek-']) expect(models.some(model => model.startsWith(prefix))).toBe(true)
    }
  })

  it('offers HappyWan video models on DashScope separately from the Aliyun text catalog', () => {
    const baseUrl = 'https://workspace-123.cn-beijing.maas.aliyuncs.com'
    const models = [
      'happywan', 'happywan-prime', 'happywan-prime-us',
      'happyhorse-1.1-t2v', 'happyhorse-1.1-i2v', 'happyhorse-1.1-r2v',
      'happyhorse-1.0-t2v', 'happyhorse-1.0-i2v', 'happyhorse-1.0-r2v',
      'wan2.7-t2v', 'wan2.7-t2v-2026-06-12', 'wan2.7-t2v-2026-04-25',
      'wan2.7-i2v', 'wan2.7-i2v-2026-04-25', 'wan2.7-r2v', 'wan2.7-r2v-2026-06-12'
    ]
    expect(getModelsByPlatform('dashscope', 'apikey')).toEqual(expect.arrayContaining(models))
    expect(getModelsByPlatform('dashscope', 'apikey', baseUrl)).toEqual(expect.arrayContaining(models))
    for (const model of models) {
      expect(getModelsByPlatform('openai', 'apikey', baseUrl)).not.toContain(model)
    }
  })

  it.each([
    undefined, '', 'not-a-url', '/compatible-mode/v1',
    'https://api.openai.com', 'https://compatible.example.com/v1',
    'https://evil.example/dashscope.aliyuncs.com/compatible-mode/v1',
    'https://dashscope.aliyuncs.com.evil.example/v1',
    'https://dashscope.aliyuncs.com@evil.example/v1',
    'https://fake-dashscope.aliyuncs.com/v1', 'ftp://dashscope.aliyuncs.com/v1',
    'https://workspace-123.cn-beijing.maas.aliyuncs.com.evil.example/compatible-mode/v1',
    'https://evil.example/workspace-123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1',
    'https://workspace-123.cn-beijing.fake-maas.aliyuncs.com/compatible-mode/v1'
  ])('keeps the GPT catalog for ordinary or invalid compatible base URL %s', baseUrl => {
    expect(getModelsByPlatform('openai', 'apikey', baseUrl)).toEqual(getModelsByPlatform('openai', 'apikey'))
    expect(getPresetMappingsByPlatform('openai', 'apikey', baseUrl)).toEqual(getPresetMappingsByPlatform('openai', 'apikey'))
  })

  it('never changes OAuth or other platforms based on an Aliyun-looking base URL', () => {
    const baseUrl = 'https://coding.dashscope.aliyuncs.com/v1'
    expect(getModelsByPlatform('openai', 'oauth', baseUrl)).toEqual(getModelsByPlatform('openai', 'oauth'))
    expect(getModelsByPlatform('anthropic', 'apikey', baseUrl)).toEqual(getModelsByPlatform('anthropic', 'apikey'))
    expect(getModelsByPlatform('dashscope', 'apikey', baseUrl)).not.toContain('qwen4-max')
    expect(getModelsByPlatform('dashscope', 'apikey', baseUrl)).toContain('qwen3-asr-flash')
    expect(getPresetMappingsByPlatform('openai', 'oauth', baseUrl)).toEqual(getPresetMappingsByPlatform('openai', 'oauth'))
  })

  it('does not suggest retired OpenAI API models', () => {
    const models = getModelsByPlatform('openai', 'apikey')
    const presetTargets = getPresetMappingsByPlatform('openai', 'apikey').map(({ to }) => to)
    for (const retired of [
      'gpt-4-turbo-preview', 'gpt-4.5-preview', 'o1-preview', 'o1-mini',
      'gpt-5-chat-latest', 'gpt-5-codex', 'gpt-5.1-chat-latest',
      'gpt-5.1-codex', 'gpt-5.1-codex-max', 'gpt-5.1-codex-mini',
      'gpt-5.2-codex', 'gpt-5.2-chat-latest', 'chatgpt-4o-latest',
      'gpt-4o-audio-preview', 'gpt-4o-realtime-preview'
    ]) {
      expect(models).not.toContain(retired)
      expect(presetTargets).not.toContain(retired)
    }
  })

  it('filters ChatGPT-only retirements for OAuth while keeping API key availability', () => {
    const oauthModels = getModelsByPlatform('openai', 'oauth')
    const apiKeyModels = getModelsByPlatform('openai', 'apikey')
    const oauthTargets = getPresetMappingsByPlatform('openai', 'oauth').map(({ to }) => to)
    for (const model of [
      'gpt-5', 'gpt-5-2025-08-07', 'gpt-5-chat', 'gpt-5-pro', 'gpt-5-pro-2025-10-06',
      'gpt-5-mini', 'gpt-5-mini-2025-08-07', 'gpt-5-nano', 'gpt-5-nano-2025-08-07',
      'gpt-5.1', 'gpt-5.1-2025-11-13', 'gpt-5.2-pro', 'gpt-5.2-pro-2025-12-11',
      'gpt-5.2', 'gpt-5.2-2025-12-11', 'gpt-5.3-codex', 'gpt-5.3-codex-spark',
      'gpt-5.4', 'gpt-5.4-mini', 'gpt-5.4-pro', 'gpt-5.4-2026-03-05',
      'gpt-5.5', 'gpt-5.5-2026-04-23', 'gpt-5.5-pro', 'gpt-5.5-pro-2026-04-23'
    ]) {
      expect(oauthModels).not.toContain(model)
      expect(oauthTargets).not.toContain(model)
      expect(apiKeyModels).toContain(model)
    }
    expect(oauthModels).toEqual(expect.arrayContaining([
      'gpt-6.3-astra', 'gpt-6.2-astra', 'gpt-6.2-sol',
      'gpt-6.1-sol', 'gpt-6-sol', 'gpt-6-luna', 'gpt-5.6-terra', 'gpt-5.6-luna', 'gpt-image-2.5-flare'
    ]))
    expect(buildModelMappingObject('whitelist', ['gpt-5.4'], [])).toEqual({
      'gpt-5.4': 'gpt-5.4'
    })
  })

  it('removes retired Mistral and Aliyun hosted choices while preserving custom model IDs', () => {
    for (const retired of ['open-mistral-7b', 'open-mixtral-8x7b', 'open-mixtral-8x22b']) {
      expect(getModelsByPlatform('mistral')).not.toContain(retired)
    }
    const qwenModels = getModelsByPlatform('qwen')
    expect(qwenModels).toEqual(expect.arrayContaining(['qwen4-max', 'qwen4-35b-a3b', 'glm-5.4', 'ZHIPU/GLM-5.4', 'kimi/kimi-k3.1-pro', 'MiniMax/MiniMax-M4']))
    for (const retired of ['qwen4-max-preview', 'qwen4.0-max-preview', 'qwen3-coder-next', 'qwen3.6-max-preview']) {
      expect(qwenModels).not.toContain(retired)
    }
    for (const retired of ['qwen-max-longcontext', 'qwen2-72b-instruct', 'qwen2.5-72b-instruct', 'qwen2.5-coder-32b-instruct', 'qwq-32b', 'qwq-32b-preview']) {
      expect(qwenModels).not.toContain(retired)
    }
    expect(qwenModels).not.toContain('qwen3-235b-a22b')
    expect(qwenModels).not.toContain('qwen3-coder-plus')
    expect(buildModelMappingObject('whitelist', ['qwen2.5-72b-instruct', 'qwen3-235b-a22b', 'qwen3-coder-plus'], [])).toEqual({
      'qwen2.5-72b-instruct': 'qwen2.5-72b-instruct',
      'qwen3-235b-a22b': 'qwen3-235b-a22b',
      'qwen3-coder-plus': 'qwen3-coder-plus'
    })
  })

  it('removes confirmed direct Claude, Gemini and Perplexity retirements', () => {
    const claudeModels = getModelsByPlatform('anthropic')
    const claudeTargets = getPresetMappingsByPlatform('anthropic').map(({ to }) => to)
    for (const retired of [
      'claude-opus-4-1-20250805', 'claude-sonnet-4-20250514', 'claude-opus-4-20250514',
      'claude-3-haiku-20240307', 'claude-3-5-haiku-20241022', 'claude-3-7-sonnet-20250219',
      'claude-3-opus-20240229', 'claude-3-5-sonnet-20240620', 'claude-3-5-sonnet-20241022',
      'claude-2.0', 'claude-2.1', 'claude-3-sonnet-20240229', 'claude-instant-1.2'
    ]) {
      expect(claudeModels).not.toContain(retired)
      expect(claudeTargets).not.toContain(retired)
      if (retired === 'claude-3-5-haiku-20241022') {
        expect(getModelsByPlatform('anthropic', 'bedrock')).not.toContain(retired)
      } else {
        expect(getModelsByPlatform('anthropic', 'bedrock')).toContain(retired)
      }
    }
    expect(claudeModels).toContain('claude-sonnet-4-5-20250929')
    expect(getModelsByPlatform('gemini')).not.toContain('gemini-2.0-flash')
    expect(getModelsByPlatform('gemini')).toContain('gemini-3-pro-preview')
    expect(getPresetMappingsByPlatform('gemini').map(({ to }) => to)).not.toContain('gemini-2.0-flash')
    expect(getModelsByPlatform('perplexity')).toEqual(['sonar', 'sonar-pro'])
    expect(getModelsByPlatform('hunyuan')).toEqual(['hunyuan-vision'])
    expect(getModelsByPlatform('baidu')).toEqual(['ernie-4.0-8k-latest', 'ernie-3.5-128k'])
    expect(getPresetMappingsByPlatform('anthropic', 'bedrock')).toEqual(getPresetMappingsByPlatform('bedrock'))
  })

  it('claude 和 antigravity 模型列表包含 Claude Fable 5', () => {
    expect(getModelsByPlatform('anthropic')).toContain('claude-fable-5')
    expect(getModelsByPlatform('antigravity')).toContain('claude-fable-5')
  })

  it('直连模型列表包含 GPT-6 系列、Claude Fable 5.1 和 Claude Opus 5/5.5', () => {
    expect(getModelsByPlatform('openai')).toEqual(expect.arrayContaining([
      'gpt-6.3-astra', 'gpt-6.2-astra', 'gpt-6.2-sol',
      'gpt-6.1-sol', 'gpt-6-astra', 'gpt-6-sol', 'gpt-6-luna'
    ]))
    expect(getModelsByPlatform('anthropic')).toContain('claude-fable-5-1')
    expect(getModelsByPlatform('anthropic')).toContain('claude-opus-5')
    expect(getModelsByPlatform('anthropic')).toContain('claude-opus-5-5')
    expect(getModelsByPlatform('anthropic', 'bedrock')).toContain('claude-opus-5-5')

    expect(getModelsByPlatform('antigravity')).not.toContain('claude-fable-5-1')
    expect(getModelsByPlatform('antigravity')).not.toContain('claude-opus-5')
    expect(getModelsByPlatform('antigravity')).not.toContain('claude-opus-5-5')
  })

  it('直连和 Bedrock 预设包含新模型，Antigravity 预设不包含新 Claude 模型', () => {
    expect(getPresetMappingsByPlatform('openai')).toContainEqual(expect.objectContaining({
      label: 'GPT-6 Astra',
      from: 'gpt-6-astra',
      to: 'gpt-6-astra'
    }))
    expect(getPresetMappingsByPlatform('openai')).toEqual(expect.arrayContaining([
      expect.objectContaining({ label: 'GPT-6.3 Astra', from: 'gpt-6.3-astra', to: 'gpt-6.3-astra' }),
      expect.objectContaining({ label: 'GPT-6.2 Astra', from: 'gpt-6.2-astra', to: 'gpt-6.2-astra' }),
      expect.objectContaining({ label: 'GPT-6.2 Sol', from: 'gpt-6.2-sol', to: 'gpt-6.2-sol' }),
      expect.objectContaining({ label: 'GPT-6.1 Sol', from: 'gpt-6.1-sol', to: 'gpt-6.1-sol' }),
      expect.objectContaining({ label: 'GPT-6 Sol', from: 'gpt-6-sol', to: 'gpt-6-sol' }),
      expect.objectContaining({ label: 'GPT-6 Luna', from: 'gpt-6-luna', to: 'gpt-6-luna' })
    ]))
    expect(getPresetMappingsByPlatform('anthropic')).toEqual(expect.arrayContaining([
      expect.objectContaining({ from: 'claude-fable-5-1', to: 'claude-fable-5-1' }),
      expect.objectContaining({ from: 'claude-opus-5', to: 'claude-opus-5' }),
      expect.objectContaining({ label: 'Opus 5.5', from: 'claude-opus-5-5', to: 'claude-opus-5-5' })
    ]))
    expect(getPresetMappingsByPlatform('bedrock')).toEqual(expect.arrayContaining([
      expect.objectContaining({ from: 'claude-fable-5-1', to: 'anthropic.claude-fable-5-1' }),
      expect.objectContaining({ from: 'claude-opus-5', to: 'anthropic.claude-opus-5' }),
      expect.objectContaining({ from: 'claude-opus-5-5', to: 'anthropic.claude-opus-5-5' })
    ]))

    const antigravityModels = getPresetMappingsByPlatform('antigravity').map(({ from }) => from)
    expect(antigravityModels).not.toContain('claude-fable-5-1')
    expect(antigravityModels).not.toContain('claude-opus-5')
    expect(antigravityModels).not.toContain('claude-opus-5-5')
  })

  it('openai 模型列表包含 GPT-5.4 官方快照', () => {
    const models = getModelsByPlatform('openai')

    expect(models).toContain('gpt-5.4')
    expect(models).toContain('gpt-5.4-mini')
    expect(models).toContain('gpt-5.4-nano')
    expect(models).toContain('gpt-5.4-2026-03-05')
  })

  it('openai 模型列表包含 GPT-5.5 官方快照', () => {
    const models = getModelsByPlatform('openai')

    expect(models).toContain('gpt-5.5')
    expect(models).toContain('gpt-5.5-2026-04-23')
    expect(models).toContain('gpt-5.5-pro')
    expect(models).toContain('gpt-5.5-pro-2026-04-23')
  })

  it('openai 模型列表包含 GPT-5.6 Sol/Terra/Luna', () => {
    const models = getModelsByPlatform('openai')

    expect(models).toContain('gpt-5.6')
    expect(models).toContain('gpt-5.6-sol')
    expect(models).toContain('gpt-5.6-terra')
    expect(models).toContain('gpt-5.6-luna')
  })

  it('openai 模型列表包含最新图片和实时模型', () => {
    const models = getModelsByPlatform('openai')

    expect(models).toContain('gpt-image-1-mini')
    expect(models).toContain('gpt-image-1.5')
    expect(models).toContain('gpt-image-1.5-2025-12-16')
    expect(models).toContain('gpt-image-2')
    expect(models).toContain('gpt-image-2-2026-04-21')
    expect(models).toContain('gpt-image-2.5-sunburst')
    expect(models).toContain('gpt-image-2.5-sunburst-2026-09-08')
    expect(models).toContain('gpt-image-2.5-flare')
    expect(models).toContain('gpt-image-2.5-flare-2026-09-08')
    expect(models).toContain('gpt-realtime-1.5')
    expect(models).toContain('gpt-realtime-2')
    expect(models).toContain('gpt-realtime-mini')
    expect(models).toContain('gpt-realtime-translate')
  })

  it('offers complete GPT Image 2.6 IDs for configured accounts without replacing their whitelist', () => {
    const imageModels = ['gpt-image-2.6-sunburst', 'gpt-image-2.6-flare']
    for (const accountType of ['apikey', 'oauth'] as const) {
      const models = getModelsByPlatform('openai', accountType)
      const presets = getPresetMappingsByPlatform('openai', accountType)
      for (const model of imageModels) {
        expect(models).toContain(model)
        expect(presets).toContainEqual(expect.objectContaining({ from: model, to: model }))
      }
      expect(models).not.toContain('gpt-image-2.6')
      expect(models.filter(model => model.startsWith('gpt-image-2.6-'))).toEqual(imageModels)
    }
    expect(buildModelMappingObject('whitelist', [...imageModels, 'gpt-image-2'], [])).toEqual({
      'gpt-image-2.6-sunburst': 'gpt-image-2.6-sunburst',
      'gpt-image-2.6-flare': 'gpt-image-2.6-flare',
      'gpt-image-2': 'gpt-image-2'
    })
  })

  it('antigravity 模型列表包含图片模型兼容项', () => {
    const models = getModelsByPlatform('antigravity')

    expect(models).toContain('gemini-2.5-flash-image')
    expect(models).toContain('gemini-3.1-flash-image')
    expect(models).toContain('gemini-3-pro-image')
  })

  it('gemini 模型列表包含原生生图模型', () => {
    const models = getModelsByPlatform('gemini')

    expect(models).toContain('gemini-2.5-flash-image')
    expect(models).toContain('gemini-3.1-flash-image')
    expect(models.indexOf('gemini-3.1-flash-image')).toBeLessThan(models.indexOf('gemini-2.5-flash'))
    expect(models.indexOf('gemini-2.5-flash-image')).toBeLessThan(models.indexOf('gemini-2.5-flash'))
  })

  it('antigravity 模型列表会把新的 Gemini 图片模型排在前面', () => {
    const models = getModelsByPlatform('antigravity')

    expect(models.indexOf('gemini-3.1-flash-image')).toBeLessThan(models.indexOf('gemini-2.5-flash'))
    expect(models.indexOf('gemini-2.5-flash-image')).toBeLessThan(models.indexOf('gemini-2.5-flash-lite'))
  })

  it('whitelist 模式会忽略通配符条目', () => {
    const mapping = buildModelMappingObject('whitelist', ['claude-*', 'gemini-3.1-flash-image'], [])
    expect(mapping).toEqual({
      'gemini-3.1-flash-image': 'gemini-3.1-flash-image'
    })
  })

  it('whitelist 模式会保留 GPT-5.4 官方快照的精确映射', () => {
    const mapping = buildModelMappingObject('whitelist', ['gpt-5.4-2026-03-05'], [])

    expect(mapping).toEqual({
      'gpt-5.4-2026-03-05': 'gpt-5.4-2026-03-05'
    })
  })

  it('whitelist keeps GPT-5.4 mini and nano exact mappings', () => {
    const mapping = buildModelMappingObject('whitelist', ['gpt-5.4-mini', 'gpt-5.4-nano'], [])

    expect(mapping).toEqual({
      'gpt-5.4-mini': 'gpt-5.4-mini',
      'gpt-5.4-nano': 'gpt-5.4-nano'
    })
  })

  it('whitelist 模式会保留 GPT-5.5 官方快照的精确映射', () => {
    const mapping = buildModelMappingObject('whitelist', ['gpt-5.5-2026-04-23'], [])

    expect(mapping).toEqual({
      'gpt-5.5-2026-04-23': 'gpt-5.5-2026-04-23'
    })
  })

  it('whitelist 模式会保留 GPT-5.6 三档模型的精确映射', () => {
    const mapping = buildModelMappingObject('whitelist', ['gpt-5.6-sol', 'gpt-5.6-terra', 'gpt-5.6-luna'], [])

    expect(mapping).toEqual({
      'gpt-5.6-sol': 'gpt-5.6-sol',
      'gpt-5.6-terra': 'gpt-5.6-terra',
      'gpt-5.6-luna': 'gpt-5.6-luna'
    })
  })

  it('whitelist 模式会保留新增直连模型的精确映射', () => {
    const models = ['gpt-6.1-sol', 'gpt-6-astra', 'gpt-6-sol', 'gpt-6-luna', 'claude-fable-5-1', 'claude-opus-5', 'claude-opus-5-5']

    expect(buildModelMappingObject('whitelist', models, [])).toEqual({
      'gpt-6.1-sol': 'gpt-6.1-sol',
      'gpt-6-astra': 'gpt-6-astra',
      'gpt-6-sol': 'gpt-6-sol',
      'gpt-6-luna': 'gpt-6-luna',
      'claude-fable-5-1': 'claude-fable-5-1',
      'claude-opus-5': 'claude-opus-5',
      'claude-opus-5-5': 'claude-opus-5-5'
    })
  })
})
