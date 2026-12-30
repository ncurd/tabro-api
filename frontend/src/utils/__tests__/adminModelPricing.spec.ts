import { describe, expect, it } from 'vitest'
import { buildModelPrice, createModelPriceForm, unitsForMode } from '../adminModelPricing'
import type { AdminModelPolicy } from '@/api/admin/models'

const model: AdminModelPolicy = { model: 'test', platforms: ['openai'], has_provider: true, enabled: true, source: 'automatic',
  pricing: null, default_pricing: { billing_mode: 'token', price_unit: 'million_tokens', input_price_per_million: 2.5, output_price_per_million: 10 }, channel_override: false }

describe('administrator model price form', () => {
  it('keeps directional video prices separate from legacy defaults and unsupported models', () => {
    const formFor = (id: string) => createModelPriceForm({ ...model, model: id, default_pricing: null })
    for (const id of ['happywan-prime-us', 'wan2.7-i2v', 'video-alias']) {
      const form = formFor(id)
      form.billing_mode = 'video'
      form.price_unit = 'video_io_second'
      expect(buildModelPrice(form).error).toBe('invalidUnit')
    }
    for (const id of ['happywan', 'wan3.0-video']) {
      const form = formFor(id)
      form.price_unit = 'video_io_second'
      form.unit_price = 42
      expect(buildModelPrice(form).error).toBe('requiredVideoIOPrice')
      form.video_io_prices[1].unit_price = '6.6'
      expect(buildModelPrice(form).error).toBe('requiredVideoIOPrice')
      form.video_io_prices[1].input_unit_price = 0
      expect(buildModelPrice(form).price).toEqual({ billing_mode: 'video', price_unit: 'video_io_second',
        resolution_prices: [{ resolution: '720P', input_unit_price: 0, unit_price: 6.6 }] })
      form.price_unit = 'second'
      expect(buildModelPrice(form).price).toEqual({ billing_mode: 'video', price_unit: 'second', unit_price: 42 })
    }
  })

  it('requires a complete Wan Prime fallback rate and validates it against both directions', () => {
    const tier = { resolution: '480P', unit_price: 5, input_unit_price: 4, fallback_unit_price: 3.3 }
    const form = createModelPriceForm({ ...model, model: 'wan3.0-video-prime', pricing: {
      billing_mode: 'video', price_unit: 'video_io_second', resolution_prices: [tier]
    } })
    expect(buildModelPrice(form).price?.resolution_prices).toEqual([tier])
    const rate = form.video_io_prices[0]
    rate.fallback_unit_price = ''
    expect(buildModelPrice(form).error).toBe('requiredVideoIOPrice')
    rate.fallback_unit_price = -1
    expect(buildModelPrice(form).error).toBe('invalidPrice')
    rate.fallback_unit_price = 4.1
    expect(buildModelPrice(form).error).toBe('invalidFallbackPrice')
    rate.fallback_unit_price = 0
    expect(buildModelPrice(form).price?.resolution_prices?.[0].fallback_unit_price).toBe(0)
  })

  it('round-trips credit pricing, all cache fields and the off-peak schedule', () => {
    const pricing = {
      billing_mode: 'token', price_unit: 'million_tokens', currency: 'credits',
      input_price_per_million: 11, output_price_per_million: 22, thinking_output_price_per_million: 44,
      cache_read_price_per_million: 0, cache_write_price_per_million: 13.75,
      cache_write_1h_price_per_million: 22, explicit_cache_read_price_per_million: 1.1, off_peak_multiplier: 0.5
    } as const
    const form = createModelPriceForm({ ...model, pricing })
    expect(buildModelPrice(form)).toEqual({ price: pricing })
    form.billing_mode = 'audio'
    form.price_unit = 'character'
    form.unit_price = '0.00154'
    expect(buildModelPrice(form)).toEqual({ price: { billing_mode: 'audio', price_unit: 'character', currency: 'credits', unit_price: 0.00154 } })
  })

  it('edits tier rates independently and validates required input and output amounts', () => {
    const tier = { above_input_tokens: 32000, input_price_per_million: 4, output_price_per_million: 8,
      cache_write_price_per_million: 5, cache_read_price_per_million: 0.4, explicit_cache_read_price_per_million: 0.2,
      thinking_output_price_per_million: 12 }
    const form = createModelPriceForm({ ...model, pricing: { ...model.default_pricing!, currency: 'credits', token_tiers: [tier] } })
    form.token_tiers[0].input_price_per_million = ''
    expect(buildModelPrice(form).error).toBe('requiredPrice')
    form.token_tiers[0].input_price_per_million = '0'
    expect(buildModelPrice(form).price?.token_tiers).toEqual([{ ...tier, input_price_per_million: 0 }])
    expect(tier.input_price_per_million).toBe(4)
    form.token_tiers[0].thinking_output_price_per_million = -1
    expect(buildModelPrice(form).error).toBe('invalidPrice')
    form.billing_mode = 'video'
    form.price_unit = 'second'
    form.resolution_prices[0].unit_price = '2'
    expect(buildModelPrice(form).price).toEqual({ billing_mode: 'video', price_unit: 'second', currency: 'credits',
      resolution_prices: [{ resolution: '480P', unit_price: 2 }] })
  })

  it('keeps credit image tiers separate from video options and retains flat image support', () => {
    const tiers = [{ resolution: '1K', unit_price: 1 }, { resolution: '2K', unit_price: 2 }]
    const form = createModelPriceForm({ ...model, pricing: { billing_mode: 'image', price_unit: 'image', currency: 'credits', resolution_prices: tiers } })
    expect(buildModelPrice(form).price).toEqual({ billing_mode: 'image', price_unit: 'image', currency: 'credits', resolution_prices: tiers })
    form.image_resolution_prices[1].unit_price = ''
    expect(buildModelPrice(form).error).toBe('requiredPrice')
    form.billing_mode = 'video'
    form.price_unit = 'second'
    expect(buildModelPrice(form).error).toBe('requiredVideoPrice')
    const flat = createModelPriceForm({ ...model, pricing: { billing_mode: 'image', price_unit: 'image', unit_price: 0.5 } })
    expect(buildModelPrice(flat).price).toEqual({ billing_mode: 'image', price_unit: 'image', unit_price: 0.5 })
  })

  it('sends per-million token prices unchanged and preserves an explicit free price', () => {
    const form = createModelPriceForm(model)
    form.input_price_per_million = '0'
    form.cache_read_price_per_million = '0.0000000001'
    expect(buildModelPrice(form)).toEqual({ price: {
      billing_mode: 'token', price_unit: 'million_tokens', input_price_per_million: 0,
      output_price_per_million: 10, cache_read_price_per_million: 0.0000000001
    } })
  })

  it('supports numeric v-model values without losing zero', () => {
    const form = createModelPriceForm(model)
    form.input_price_per_million = 0
    expect(buildModelPrice(form).price?.input_price_per_million).toBe(0)
  })

  it.each(['', ' ', '-1', 'NaN', 'Infinity', '-Infinity', 'not-a-price'])('rejects missing or invalid required price %j', value => {
    const form = createModelPriceForm(model)
    form.output_price_per_million = value
    expect(buildModelPrice(form).error).toBeTruthy()
  })

  it('keeps missing optional cache prices absent and rejects invalid supplied ones', () => {
    const form = createModelPriceForm(model)
    expect(buildModelPrice(form).price).not.toHaveProperty('cache_write_price_per_million')
    form.cache_write_price_per_million = '-0.1'
    expect(buildModelPrice(form).error).toBe('invalidPrice')
  })

  it('uses ASR seconds and TTS characters, and never treats an empty unit price as free', () => {
    const asr = createModelPriceForm({ ...model, model: 'paraformer-realtime-v2', default_pricing: null })
    expect(asr.price_unit).toBe('second')
    expect(buildModelPrice(asr).error).toBe('requiredPrice')
    asr.unit_price = '0.0002'
    expect(buildModelPrice(asr)).toEqual({ price: { billing_mode: 'audio', price_unit: 'second', unit_price: 0.0002 } })
    const tts = createModelPriceForm({ ...model, model: 'qwen3-tts-flash-realtime', default_pricing: null })
    expect(tts.price_unit).toBe('character')
    tts.unit_price = 0
    expect(buildModelPrice(tts).price?.unit_price).toBe(0)
  })

  it('limits units to the billing mode', () => {
    expect(unitsForMode('duration')).toEqual(['second'])
    expect(unitsForMode('video')).toEqual(['second'])
    expect(unitsForMode('image')).toEqual(['image'])
    expect(unitsForMode('per_request')).toEqual(['request'])
    const form = createModelPriceForm(model)
    form.price_unit = 'second'
    expect(buildModelPrice(form).error).toBe('invalidUnit')
  })

  it('preserves separate per-second directions, explicit zero, and absent prices without token or unit fields', () => {
    const form = createModelPriceForm({ ...model, pricing: { billing_mode: 'duration', price_unit: 'second',
      input_audio_price_per_second: 0, output_video_price_per_second: 0.0000000001 } })
    expect(form.input_audio_price_per_second).toBe('0')
    expect(form.output_audio_price_per_second).toBe('')
    // Switching from another mode must not submit hidden prices from that mode.
    form.input_price_per_million = '10'
    form.unit_price = '5'
    expect(buildModelPrice(form)).toEqual({ price: { billing_mode: 'duration', price_unit: 'second',
      input_audio_price_per_second: 0, output_video_price_per_second: 0.0000000001 } })
    form.billing_mode = 'audio'
    expect(buildModelPrice(form)).toEqual({ price: { billing_mode: 'audio', price_unit: 'second', unit_price: 5 } })
  })

  it('requires at least one explicit duration price and accepts numeric zero as the only configured direction', () => {
    const form = createModelPriceForm(model)
    form.billing_mode = 'duration'; form.price_unit = 'second'
    expect(buildModelPrice(form).error).toBe('requiredDurationPrice')
    form.output_audio_price_per_second = 0
    expect(buildModelPrice(form)).toEqual({ price: { billing_mode: 'duration', price_unit: 'second', output_audio_price_per_second: 0 } })
    form.price_unit = 'character'
    expect(buildModelPrice(form).error).toBe('invalidUnit')
  })

  it.each(['input_audio_price_per_second', 'output_audio_price_per_second', 'output_video_price_per_second'] as const)(
    'rejects invalid supplied duration direction %s even when another direction is valid', field => {
      const form = createModelPriceForm(model)
      form.billing_mode = 'duration'; form.price_unit = 'second'
      form.input_audio_price_per_second = '0.001'
      for (const invalid of ['-0.01', 'NaN', 'Infinity', '-Infinity', 'invalid', Number.NaN, Number.POSITIVE_INFINITY]) {
        form[field] = invalid
        expect(buildModelPrice(form).error).toBe('invalidPrice')
      }
    })

  it('prefills video resolution prices case-insensitively, preserving zero and other configured resolutions', () => {
    const form = createModelPriceForm({ ...model, pricing: { billing_mode: 'video', price_unit: 'second', resolution_prices: [
      { resolution: '480p', unit_price: 0 }, { resolution: '1080P', unit_price: 0.3 }, { resolution: '4k', unit_price: 0.8 }
    ] } })
    expect(form.unit_price).toBe('')
    expect(form.resolution_prices).toEqual([
      { resolution: '480P', unit_price: '0' }, { resolution: '720P', unit_price: '' },
      { resolution: '1080P', unit_price: '0.3' }, { resolution: '4K', unit_price: '0.8' }
    ])
    expect(buildModelPrice(form)).toEqual({ price: { billing_mode: 'video', price_unit: 'second', resolution_prices: [
      { resolution: '480P', unit_price: 0 }, { resolution: '1080P', unit_price: 0.3 }, { resolution: '4K', unit_price: 0.8 }
    ] } })
  })

  it('requires an explicit video default or resolution price and never invents a default', () => {
    const form = createModelPriceForm({ ...model, default_pricing: null })
    form.billing_mode = 'video'; form.price_unit = 'second'
    expect(form.unit_price).toBe('')
    expect(form.resolution_prices.every(tier => tier.unit_price === '')).toBe(true)
    expect(buildModelPrice(form).error).toBe('requiredVideoPrice')
    form.resolution_prices[0].unit_price = 0
    expect(buildModelPrice(form)).toEqual({ price: { billing_mode: 'video', price_unit: 'second',
      resolution_prices: [{ resolution: '480P', unit_price: 0 }] } })
  })

  it('opens known unpriced video models in video mode without overriding an existing billing mode', () => {
    for (const name of ['happywan', 'happywan-prime', 'happywan-prime-us', 'wan3.0-video', 'wan3.0-video-prime', 'happyhorse-1.0-r2v', 'doubao-seedance-2-0-260128', 'doubao-seedance-2-5-260628']) {
      const form = createModelPriceForm({ ...model, model: name, default_pricing: null })
      expect(form.billing_mode).toBe('video')
      expect(form.price_unit).toBe('second')
      expect(form.unit_price).toBe('')
      expect(buildModelPrice(form).error).toBe('requiredVideoPrice')
    }
    expect(createModelPriceForm({ ...model, model: 'wan3.0-video', pricing: {
      billing_mode: 'per_request', price_unit: 'request', unit_price: 0.5
    } }).billing_mode).toBe('per_request')
  })

  it('offers a 4K tier for HappyWan Prime and custom DashScope aliases without inferring prices', () => {
    const formFor = (id: string) => createModelPriceForm({ ...model, model: id, platforms: ['dashscope'], default_pricing: null })
    for (const id of ['happywan', 'happywan-prime-us', 'wan3.0-video-prime']) {
      expect(formFor(id).resolution_prices.map(tier => tier.resolution)).toEqual(['480P', '720P', '1080P'])
    }
    for (const id of ['happywan-prime', 'my-video-alias']) {
      const form = formFor(id)
      form.billing_mode = 'video'
      form.price_unit = 'second'
      expect(form.resolution_prices.map(tier => tier.resolution)).toEqual(['480P', '720P', '1080P', '4K'])
      form.resolution_prices[3].unit_price = '0.6'
      expect(buildModelPrice(form)).toEqual({ price: {
        billing_mode: 'video', price_unit: 'second', resolution_prices: [{ resolution: '4K', unit_price: 0.6 }]
      } })
    }
    expect(formFor('happywan-custom').billing_mode).toBe('token')
  })

  it('keeps legacy video default prices and optionally combines them with resolution overrides', () => {
    const form = createModelPriceForm({ ...model, pricing: { billing_mode: 'video', price_unit: 'second', unit_price: 0 } })
    expect(buildModelPrice(form)).toEqual({ price: { billing_mode: 'video', price_unit: 'second', unit_price: 0 } })
    form.unit_price = '0.1'
    form.resolution_prices[1].unit_price = '0.25'
    expect(buildModelPrice(form)).toEqual({ price: { billing_mode: 'video', price_unit: 'second', unit_price: 0.1,
      resolution_prices: [{ resolution: '720P', unit_price: 0.25 }] } })
  })

  it.each(['-0.01', 'NaN', 'Infinity', '-Infinity', 'invalid', Number.NaN, Number.POSITIVE_INFINITY])(
    'rejects an invalid video resolution price %j even with a valid default', value => {
      const form = createModelPriceForm({ ...model, pricing: { billing_mode: 'video', price_unit: 'second', unit_price: 0.1 } })
      form.resolution_prices[0].unit_price = value
      expect(buildModelPrice(form).error).toBe('invalidPrice')
      form.resolution_prices[0].unit_price = '0.2'
      form.unit_price = value
      expect(buildModelPrice(form).error).toBe('invalidPrice')
    })

  it('omits hidden video resolution prices when switching to another billing mode', () => {
    const form = createModelPriceForm({ ...model, pricing: { billing_mode: 'video', price_unit: 'second', resolution_prices: [
      { resolution: '720P', unit_price: 0.2 }
    ] } })
    form.billing_mode = 'per_request'; form.price_unit = 'request'; form.unit_price = 0.5
    expect(buildModelPrice(form)).toEqual({ price: { billing_mode: 'per_request', price_unit: 'request', unit_price: 0.5 } })
  })
})
