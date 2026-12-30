import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'

import ModelPricingView from '../ModelPricingView.vue'
import messages from '@/i18n/locales/zh-CN'

const { getAvailable } = vi.hoisted(() => ({ getAvailable: vi.fn() }))
vi.mock('@/api/modelPricing', () => ({ modelPricingAPI: { getAvailable } }))
vi.mock('vue-i18n', async (importOriginal) => ({ ...await importOriginal<typeof import('vue-i18n')>(), useI18n: () => ({ t: (key: string) => {
  const value = key.split('.').reduce<unknown>((current, part) => current && typeof current === 'object' ? (current as Record<string, unknown>)[part] : undefined, messages)
  return typeof value === 'string' ? value : key
} }) }))

function mountPricing() {
  return mount(ModelPricingView, {
    global: {
      stubs: { AppLayout: { template: '<div><slot /></div>' }, Icon: true }
    }
  })
}

describe('ModelPricingView media prices', () => {
  beforeEach(() => getAvailable.mockReset())

  it('shows video input and output prices including HDR and fallback rates without a second conversion', async () => {
    getAvailable.mockResolvedValue({ groups: [{
      id: 1, name: '北京', platform: 'dashscope', rate_multiplier: 1, effective_rate_multiplier: 11,
      models: [
        { id: 'happywan-prime', billing_mode: 'video', pricing_available: true, price_unit: 'video_io_second',
          tiers: [{ label: '4K', input_unit_price: 21.78, unit_price: 36.3, hdr_unit_price: 41.8 }] },
        { id: 'wan3.0-video-prime', billing_mode: 'video', pricing_available: true, price_unit: 'video_io_second',
          tiers: [{ label: '480P', input_unit_price: 4.95, unit_price: 4.95, fallback_unit_price: 0 }] }
      ]
    }] })
    const wrapper = mountPricing()
    await flushPromises()
    expect(wrapper.text()).toContain('参考视频输入 21.78 ✦ / 秒')
    expect(wrapper.text()).toContain('SDR 输出 36.3 ✦ / 秒')
    expect(wrapper.text()).toContain('HDR 输出 41.8 ✦ / 秒')
    expect(wrapper.text()).toContain('生成视频输出 4.95 ✦ / 秒')
    expect(wrapper.text()).toContain('降级后输入和输出 0 ✦ / 秒')
  })

  it('displays quoted input tiers, cache rates and time windows without another conversion', async () => {
    getAvailable.mockResolvedValue({ groups: [{
      id: 1, name: '北京', platform: 'openai', rate_multiplier: 1, effective_rate_multiplier: 70,
      models: [
        { id: 'qwen3.7-flash', pricing_available: true, billing_mode: 'token',
          input_price_per_million: 2.2, output_price_per_million: 8.8,
          token_tiers: [
            { above_input_tokens: 32000, input_price_per_million: 6.6, output_price_per_million: 26.4, explicit_cache_read_price_per_million: 0.66 },
            { above_input_tokens: 256000, input_price_per_million: 13.2, output_price_per_million: 52.8 }
          ] },
        { id: 'deepseek-v4.1-flash-1214', pricing_available: true, billing_mode: 'token',
          input_price_per_million: 22, output_price_per_million: 88, off_peak_multiplier: 0.5 }
      ]
    }] })
    const wrapper = mountPricing()
    await flushPromises()
    expect(wrapper.text()).toContain('输入 ≤ 32,000')
    const details = wrapper.get('details').text()
    expect(details).toContain('32,000 < 输入 ≤ 256,000')
    expect(details).toContain('输入 6.6000 ✦ · 输出 26.4000 ✦')
    expect(details).toContain('显式缓存读取 0.6600 ✦')
    expect(details).toContain('输出 52.8000 ✦')
    expect(wrapper.text()).toContain('闲时乘 0.5')
    expect(wrapper.text()).toContain('按响应完成时间计算')
  })

  it('displays and refreshes backend token prices for GPT-6 Sol/Luna and Opus 5.5 without applying the group multiplier again', async () => {
    // Values are already adjusted by the backend and deliberately differ from list prices.
    const models = ['gpt-6-sol', 'gpt-6-luna', 'claude-opus-5-5'].map(id => ({
      id, pricing_available: true, billing_mode: 'token', price_unit: 'million_tokens',
      input_price_per_million: 12.34, output_price_per_million: 56.78,
      cache_write_price_per_million: 15.42, cache_read_price_per_million: 1.23,
      priority_input_price_per_million: 24.68, priority_output_price_per_million: 113.56
    }))
    const group = {
      id: 3, name: '新模型', platform: 'openai', rate_multiplier: 2, effective_rate_multiplier: 3,
      models
    }
    getAvailable.mockResolvedValueOnce({ groups: [group] }).mockResolvedValueOnce({
      groups: [{ ...group, models: models.map(model => ({ ...model, input_price_per_million: 8.76 })) }]
    })

    const wrapper = mountPricing()
    await flushPromises()
    expect(wrapper.text()).toContain('有效倍率 3.00x')
    expect(wrapper.findAll('tbody tr')).toHaveLength(3)
    for (const model of models) {
      const row = wrapper.findAll('tbody tr').find(row => row.text().includes(model.id))!
      expect(row.findAll('td').slice(2).map(cell => cell.text())).toEqual([
        '12.3400 ✦', '56.7800 ✦', '15.4200 ✦', '1.2300 ✦', '24.6800 ✦', '113.5600 ✦', '暂无'
      ])
    }

    await wrapper.findAll('button').find(button => button.text() === '刷新')!.trigger('click')
    await flushPromises()
    expect(getAvailable).toHaveBeenCalledTimes(2)
    for (const row of wrapper.findAll('tbody tr')) {
      expect(row.findAll('td')[2].text()).toBe('8.7600 ✦')
    }
  })

  it('shows per-second tiers, explicit free pricing, and missing prices without token columns', async () => {
    getAvailable.mockResolvedValue({ groups: [{
      id: 1, name: '视频', platform: 'dashscope', rate_multiplier: 1, effective_rate_multiplier: 2,
      models: [
        { id: 'wan3.0-video', pricing_available: true, billing_mode: 'video', price_unit: 'second', unit_price: 0.24, tiers: [{ label: '1080P', unit_price: 0.5 }] },
        { id: 'free-video', pricing_available: true, billing_mode: 'video', price_unit: 'second', unit_price: 0 },
        { id: 'missing-video', pricing_available: false, billing_mode: 'video', price_unit: 'second' },
        { id: 'tier-only', pricing_available: true, billing_mode: 'video', price_unit: 'second', tiers: [{ label: '720P', unit_price: 0.1 }] }
      ]
    }] })
    const wrapper = mountPricing()
    await flushPromises()
    expect(wrapper.text()).toContain('默认：0.24 ✦ / 秒')
    expect(wrapper.text()).toContain('1080P：0.5 ✦ / 秒')
    expect(wrapper.text()).toContain('默认：0 ✦ / 秒')
    expect(wrapper.text()).toContain('未配置价格 · 秒')
    expect(wrapper.text()).toContain('仅已配置档位可用')
    expect(wrapper.text()).not.toContain('1M tokens')
    expect(wrapper.findAll('th').map((header) => header.text())).toEqual(['模型', '计费单位与单价'])
  })

  it('displays configured GPT Image 2.6 per-image prices and quality tiers without multiplying them again', async () => {
    getAvailable.mockResolvedValue({ groups: [{
      id: 6, name: 'GPT Image 2.6', platform: 'openai', rate_multiplier: 2, effective_rate_multiplier: 3,
      models: [
        { id: 'gpt-image-2.6-sunburst', pricing_available: true, billing_mode: 'image', price_unit: 'image', unit_price: 0.24, tiers: [{ label: '1024x1024:high', unit_price: 0.36 }] },
        { id: 'gpt-image-2.6-flare', pricing_available: true, billing_mode: 'image', price_unit: 'image', tiers: [{ label: '1024x1024:medium', unit_price: 0.12 }] }
      ]
    }] })
    const wrapper = mountPricing()
    await flushPromises()
    const rows = wrapper.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('gpt-image-2.6-sunburst')
    expect(rows[0].text()).toContain('默认：0.24 ✦ / 张')
    expect(rows[0].text()).toContain('1024x1024:high：0.36 ✦ / 张')
    expect(rows[1].text()).toContain('gpt-image-2.6-flare')
    expect(rows[1].text()).toContain('1024x1024:medium：0.12 ✦ / 张')
    expect(rows[1].text()).toContain('仅已配置档位可用')
    expect(wrapper.text()).not.toContain('1M tokens')
    expect(wrapper.text()).not.toContain('0.72 ✦')
  })

  it('shows backend GPT Image 2.6 text and image token rates independently, preserving zero and missing rates', async () => {
    getAvailable.mockResolvedValue({ groups: [{
      id: 26, name: '图片 token 价格', platform: 'openai', rate_multiplier: 2, effective_rate_multiplier: 3,
      models: [
        {
          id: 'gpt-image-2.6-sunburst', pricing_available: true, billing_mode: 'token', price_unit: 'million_tokens',
          input_price_per_million: 15.01, cache_read_price_per_million: 3.02,
          image_input_price_per_million: 24.03, cached_image_input_price_per_million: 6.04,
          image_output_price_per_million: 90.05
        },
        {
          id: 'gpt-image-2.6-flare', pricing_available: true, billing_mode: 'token', price_unit: 'million_tokens',
          image_input_price_per_million: 0, image_output_price_per_million: 0
        },
        { id: 'custom-image', pricing_available: true, billing_mode: 'image', price_unit: 'image', unit_price: 0.24 }
      ]
    }] })
    const wrapper = mountPricing()
    await flushPromises()
    expect(wrapper.findAll('th').map(header => header.text())).toEqual([
      '模型', '计费单位与单价', '输入', '输出', '缓存写入', '缓存读取', '优先输入', '优先输出', '图片输入', '缓存图片输入', '图片输出'
    ])
    const rows = wrapper.findAll('tbody tr')
    expect(rows[0].findAll('td').slice(2).map(cell => cell.text())).toEqual([
      '15.0100 ✦', '暂无', '暂无', '3.0200 ✦', '暂无', '暂无', '24.0300 ✦', '6.0400 ✦', '90.0500 ✦'
    ])
    expect(rows[1].findAll('td').slice(-3).map(cell => cell.text())).toEqual(['0.0000 ✦', '暂无', '0.0000 ✦'])
    expect(rows[2].findAll('td')[1].attributes('colspan')).toBe('10')
    expect(rows[2].text()).toContain('默认：0.24 ✦ / 张')
  })

  it('keeps token prices and uses character/request units for audio models', async () => {
    getAvailable.mockResolvedValue({ groups: [{
      id: 2, name: '混合', platform: 'openai', rate_multiplier: 1, effective_rate_multiplier: 1,
      models: [
        { id: 'gpt-llm', pricing_available: true, billing_mode: 'token', price_unit: 'million_tokens', input_price_per_million: 2 },
        { id: 'qwen3-tts-flash', pricing_available: true, billing_mode: 'audio', price_unit: 'character', unit_price: 0.0000032 },
        { id: 'qwen-voice-enrollment', pricing_available: true, billing_mode: 'per_request', price_unit: 'request', unit_price: 1.2 }
      ]
    }] })
    const wrapper = mountPricing()
    await flushPromises()
    expect(wrapper.text()).toContain('2.0000 ✦')
    expect(wrapper.text()).toContain('0.0000032 ✦ / 字符')
    expect(wrapper.text()).toContain('1.2 ✦ / 次')
    expect(wrapper.findAll('th')).toHaveLength(9)
    const audioRow = wrapper.findAll('tbody tr').find((row) => row.text().includes('qwen3-tts-flash'))
    expect(audioRow?.findAll('td')).toHaveLength(2)
    expect(audioRow?.findAll('td')[1].attributes('colspan')).toBe('8')
  })

  it('preserves converted prices on refresh without billing explanations', async () => {
    const group = {
      id: 1, name: 'Auth 模型', platform: 'openai', rate_multiplier: 2, effective_rate_multiplier: 6,
      models: [
        { id: 'text', pricing_available: true, billing_mode: 'token', input_price_per_million: 12 },
        { id: 'video', pricing_available: true, billing_mode: 'video', price_unit: 'second', unit_price: 0.6, tiers: [{ label: '1080P', unit_price: 1.2 }] }
      ]
    }
    getAvailable.mockResolvedValueOnce({ groups: [group], oidc_billing_enabled: true, oidc_billing_rate_multiplier: 3 })
      .mockResolvedValueOnce({ groups: [{ ...group, effective_rate_multiplier: 2 }], oidc_billing_enabled: false, oidc_billing_rate_multiplier: 1 })
    const wrapper = mountPricing()
    await flushPromises()
    expect(wrapper.find('[role="status"]').exists()).toBe(false)
    expect(wrapper.findAll('p').some(paragraph => paragraph.text() === '积分')).toBe(true)
    expect(wrapper.text()).toContain('有效倍率 6.00x')
    expect(wrapper.text()).not.toContain('OIDC')
    expect(wrapper.text()).toContain('12.0000 ✦')
    expect(wrapper.text()).toContain('默认：0.6 ✦ / 秒')
    expect(wrapper.text()).toContain('1080P：1.2 ✦ / 秒')
    expect(wrapper.text()).not.toContain('36.0000 ✦')
    await wrapper.findAll('button').find(button => button.text() === '刷新')!.trigger('click')
    await flushPromises()
    expect(wrapper.find('[role="status"]').exists()).toBe(false)
    expect(wrapper.text()).toContain('有效倍率 2.00x')
  })

  it('keeps small positive OIDC multipliers and prices distinguishable from free pricing', async () => {
    getAvailable.mockResolvedValue({
      oidc_billing_enabled: true, oidc_billing_rate_multiplier: 0.001,
      groups: [{ id: 1, name: '低倍率', platform: 'openai', rate_multiplier: 1, effective_rate_multiplier: 0.001,
        models: [{ id: 'text', pricing_available: true, billing_mode: 'token', input_price_per_million: 0.0000032 }] }]
    })
    const wrapper = mountPricing()
    await flushPromises()
    expect(wrapper.text()).toContain('有效倍率 0.001x')
    expect(wrapper.text()).toContain('0.0000032 ✦')
    expect(wrapper.text()).not.toContain('0.00x')
  })

  it('shows each converted duration direction per second, preserving free, small, and missing prices without applying multipliers again', async () => {
    getAvailable.mockResolvedValue({ groups: [{
      id: 7, name: '多模态时长', platform: 'dashscope', rate_multiplier: 2, effective_rate_multiplier: 6,
      models: [
        { id: 'audio-video', pricing_available: true, billing_mode: 'duration', price_unit: 'second',
          input_audio_price_per_second: 0.0123, output_audio_price_per_second: 0, output_video_price_per_second: 0.000000002 },
        { id: 'input-only', pricing_available: true, billing_mode: 'duration', price_unit: 'second', input_audio_price_per_second: 0.2 },
        { id: 'missing-duration', pricing_available: false, billing_mode: 'duration', price_unit: 'second' }
      ]
    }] })
    const wrapper = mountPricing()
    await flushPromises()
    const rows = wrapper.findAll('tbody tr')
    expect(rows[0].text()).toContain('音频输入：0.0123 ✦ / 秒')
    expect(rows[0].text()).toContain('音频输出：0 ✦ / 秒')
    expect(rows[0].text()).toContain('视频输出：0.000000002 ✦ / 秒')
    expect(rows[1].text()).toContain('音频输入：0.2 ✦ / 秒')
    expect(rows[1].text()).toContain('音频输出：未配置价格')
    expect(rows[1].text()).toContain('视频输出：未配置价格')
    expect(rows[2].text().match(/未配置价格/g)).toHaveLength(3)
    expect(wrapper.text()).not.toContain('仅已配置档位可用')
    expect(wrapper.text()).not.toContain('1M tokens')
    expect(wrapper.text()).not.toContain('1.2 ✦ / 秒')
    expect(wrapper.findAll('th')).toHaveLength(2)
  })

  it('keeps duration rows aligned with mixed token/image columns and legacy audio, video, and character prices', async () => {
    getAvailable.mockResolvedValue({ groups: [{
      id: 8, name: '兼容价格', platform: 'all', rate_multiplier: 1, effective_rate_multiplier: 1,
      models: [
        { id: 'text-image', pricing_available: true, billing_mode: 'token', input_price_per_million: 2, image_input_price_per_million: 3 },
        { id: 'duration', pricing_available: true, billing_mode: 'duration', price_unit: 'second', output_video_price_per_second: 0 },
        { id: 'legacy-asr', pricing_available: true, billing_mode: 'audio', price_unit: 'second', unit_price: 0.003 },
        { id: 'legacy-tts', pricing_available: true, billing_mode: 'audio', price_unit: 'character', unit_price: 0.0000032 },
        { id: 'legacy-video', pricing_available: true, billing_mode: 'video', price_unit: 'second', unit_price: 0.1 }
      ]
    }] })
    const wrapper = mountPricing()
    await flushPromises()
    const rows = wrapper.findAll('tbody tr')
    expect(rows[1].findAll('td')).toHaveLength(2)
    expect(rows[1].findAll('td')[1].attributes('colspan')).toBe('10')
    expect(rows[1].text()).toContain('视频输出：0 ✦ / 秒')
    expect(rows[2].text()).toContain('默认：0.003 ✦ / 秒')
    expect(rows[3].text()).toContain('默认：0.0000032 ✦ / 字符')
    expect(rows[4].text()).toContain('默认：0.1 ✦ / 秒')
    expect(rows[0].text()).toContain('3.0000 ✦')
  })
})
