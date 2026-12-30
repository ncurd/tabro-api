import type { AdminModelPolicy, AdminModelPrice, AdminTokenRates, AdminTokenTier, ModelBillingMode, ModelPriceUnit } from '@/api/admin/models'
import { videoRateFields, type VideoTierRates } from './videoPricing'

type PriceInput = string | number
type ResolutionInput = { resolution: string; unit_price: PriceInput }
type TokenRateForm = { [K in keyof AdminTokenRates]: PriceInput }
type TokenTierForm = TokenRateForm & { above_input_tokens: number }

export const tokenPriceFields = [
  'input_price_per_million', 'output_price_per_million', 'cache_write_price_per_million',
  'cache_read_price_per_million', 'explicit_cache_read_price_per_million', 'thinking_output_price_per_million'
] as const

export interface ModelPriceForm extends TokenRateForm {
  currency: 'usd' | 'credits'
  token_tiers: TokenTierForm[]
  cache_write_1h_price_per_million?: PriceInput
  off_peak_multiplier?: number
  billing_mode: ModelBillingMode
  price_unit: ModelPriceUnit
  input_price_per_million: string | number
  output_price_per_million: string | number
  cache_write_price_per_million: string | number
  cache_read_price_per_million: string | number
  input_audio_price_per_second: string | number
  output_audio_price_per_second: string | number
  output_video_price_per_second: string | number
  unit_price: string | number
  resolution_prices: ResolutionInput[]
  video_io_prices: Array<VideoTierRates<PriceInput> & { resolution: string }>
  image_resolution_prices: ResolutionInput[]
}

export const durationPriceFields = ['input_audio_price_per_second', 'output_audio_price_per_second', 'output_video_price_per_second'] as const
export const videoResolutions = ['480P', '720P', '1080P'] as const
const knownVideoModel = /^(?:wan3\.0-video(?:-prime)?$|wan2\.7-[tir]2v(?:-\d{4}-\d{2}-\d{2})?$|happywan(?:-prime(?:-us)?)?$|happyhorse-|doubao-seedance-)/i

export function videoResolutionsForModels(models: string[], isDashScope: boolean): readonly string[] {
  // DashScope aliases can target HappyWan Prime without exposing its upstream ID.
  const include4K = models.some(model => {
    const id = model.trim().toLowerCase()
    return id === 'happywan-prime' || (isDashScope && id !== '' && !knownVideoModel.test(id))
  })
  return include4K ? [...videoResolutions, '4K'] : videoResolutions
}

export function unitsForMode(mode: ModelBillingMode, supportsVideoIO = false): ModelPriceUnit[] {
  switch (mode) {
    case 'token': return ['million_tokens']
    case 'duration': return ['second']
    case 'audio': return ['second', 'character']
    case 'video': return supportsVideoIO ? ['second', 'video_io_second'] : ['second']
    case 'image': return ['image']
    default: return ['request']
  }
}

function createVideoIORates(model: string, price: AdminModelPrice | null): ModelPriceForm['video_io_prices'] {
  const id = model.trim().toLowerCase()
  if (!['happywan', 'happywan-prime', 'wan3.0-video', 'wan3.0-video-prime'].includes(id)) return []
  const tiers = price?.price_unit === 'video_io_second' ? price.resolution_prices : undefined
  return videoResolutionsForModels([id], true).map(resolution => {
    const rate = tiers?.find(tier => tier.resolution.trim().toUpperCase() === resolution)
    return {
      resolution, input_unit_price: numberText(rate?.input_unit_price), unit_price: numberText(rate?.unit_price),
      hdr_unit_price: resolution === '4K' ? numberText(rate?.hdr_unit_price) : undefined,
      fallback_unit_price: id === 'wan3.0-video-prime' ? numberText(rate?.fallback_unit_price) : undefined
    }
  })
}

export function createModelPriceForm(model: AdminModelPolicy): ModelPriceForm {
  const price = model.pricing ?? model.default_pricing
  const mode = price?.billing_mode ?? (knownVideoModel.test(model.model.trim()) ? 'video'
    : /tts|cosyvoice/i.test(model.model) ? 'audio'
    : /asr|paraformer/i.test(model.model) ? 'audio' : 'token')
  const unit = price?.price_unit ?? (mode === 'audio' && /tts|cosyvoice/i.test(model.model) ? 'character' : unitsForMode(mode)[0])
  const labels = videoResolutionsForModels([model.model], model.platforms.includes('dashscope'))
  const resolutions = new Map<string, number | undefined>(labels.map(resolution => [resolution, undefined]))
  const imageTiers: ResolutionInput[] = []
  for (const tier of price?.resolution_prices ?? []) {
    const resolution = tier.resolution.trim().toUpperCase()
    if (mode === 'image') imageTiers.push({ resolution, unit_price: numberText(tier.unit_price) })
    if (mode === 'video' && unit === 'second') resolutions.set(resolution, tier.unit_price)
  }
  return {
    currency: price?.currency ?? 'usd',
    billing_mode: mode, price_unit: unit,
    token_tiers: (price?.token_tiers ?? []).map(tier => ({ ...tier })),
    off_peak_multiplier: price?.off_peak_multiplier,
    image_resolution_prices: imageTiers,
    video_io_prices: createVideoIORates(model.model, price),
    cache_write_1h_price_per_million: price?.cache_write_1h_price_per_million,
    explicit_cache_read_price_per_million: price?.explicit_cache_read_price_per_million,
    thinking_output_price_per_million: price?.thinking_output_price_per_million,
    input_price_per_million: numberText(price?.input_price_per_million),
    output_price_per_million: numberText(price?.output_price_per_million),
    cache_write_price_per_million: numberText(price?.cache_write_price_per_million),
    cache_read_price_per_million: numberText(price?.cache_read_price_per_million),
    input_audio_price_per_second: numberText(price?.input_audio_price_per_second),
    output_audio_price_per_second: numberText(price?.output_audio_price_per_second),
    output_video_price_per_second: numberText(price?.output_video_price_per_second),
    unit_price: numberText(price?.unit_price),
    resolution_prices: Array.from(resolutions, ([resolution, amount]) => ({ resolution, unit_price: numberText(amount) }))
  }
}

function numberText(value: number | undefined): string { return value == null ? '' : String(value) }

export type PriceValidationError = 'requiredPrice' | 'requiredDurationPrice' | 'requiredVideoPrice' | 'requiredVideoIOPrice' | 'invalidFallbackPrice' | 'invalidPrice' | 'invalidUnit'

function readTokenRates(form: TokenRateForm, price: AdminTokenRates): PriceValidationError | undefined {
  for (const field of tokenPriceFields) {
    const text = String(form[field] ?? '').trim()
    if (!text) {
      if (field === 'input_price_per_million' || field === 'output_price_per_million') return 'requiredPrice'
      continue
    }
    const amount = Number(text)
    if (!Number.isFinite(amount) || amount < 0) return 'invalidPrice'
    price[field] = amount
  }
}

function readVideoIORates(form: ModelPriceForm, price: AdminModelPrice): PriceValidationError | undefined {
  const tiers: NonNullable<AdminModelPrice['resolution_prices']> = []
  for (const tier of form.video_io_prices) {
    const fields = videoRateFields(tier)
    if (fields.every(field => !String(tier[field]).trim())) continue
    if (fields.some(field => !String(tier[field]).trim())) return 'requiredVideoIOPrice'
    const rate = { resolution: tier.resolution, unit_price: Number(tier.unit_price), input_unit_price: Number(tier.input_unit_price),
      hdr_unit_price: tier.hdr_unit_price == null ? undefined : Number(tier.hdr_unit_price),
      fallback_unit_price: tier.fallback_unit_price == null ? undefined : Number(tier.fallback_unit_price) }
    if (fields.some(field => !Number.isFinite(rate[field]) || rate[field]! < 0)) return 'invalidPrice'
    if (rate.fallback_unit_price != null && rate.fallback_unit_price > Math.min(rate.unit_price, rate.input_unit_price)) return 'invalidFallbackPrice'
    tiers.push(rate)
  }
  if (!tiers.length) return 'requiredVideoIOPrice'
  price.resolution_prices = tiers
}

export function buildModelPrice(form: ModelPriceForm): { price: AdminModelPrice; error?: never } | { error: PriceValidationError; price?: never } {
  if (!unitsForMode(form.billing_mode, form.video_io_prices.length > 0).includes(form.price_unit)) return { error: 'invalidUnit' }
  const price: AdminModelPrice = { billing_mode: form.billing_mode, price_unit: form.price_unit }
  if (form.currency === 'credits') price.currency = 'credits'
  if (form.price_unit === 'video_io_second') {
    const error = readVideoIORates(form, price)
    return error ? { error } : { price }
  }
  if (form.billing_mode === 'token') {
    const error = readTokenRates(form, price)
    if (error) return { error }
    if (form.off_peak_multiplier != null) price.off_peak_multiplier = form.off_peak_multiplier
    if (String(form.cache_write_1h_price_per_million ?? '').trim()) {
      const amount = Number(form.cache_write_1h_price_per_million)
      if (!Number.isFinite(amount) || amount < 0) return { error: 'invalidPrice' }
      price.cache_write_1h_price_per_million = amount
    }
    for (const tier of form.token_tiers) {
      const rates: AdminTokenRates = {}
      const tierError = readTokenRates(tier, rates)
      if (tierError) return { error: tierError }
      const parsed: AdminTokenTier = { ...rates, above_input_tokens: tier.above_input_tokens,
        input_price_per_million: rates.input_price_per_million!, output_price_per_million: rates.output_price_per_million! }
      price.token_tiers ??= []
      price.token_tiers.push(parsed)
    }
    return { price }
  }
  const tieredImage = form.billing_mode === 'image' && form.image_resolution_prices.length > 0
  const fields = form.billing_mode === 'duration' ? durationPriceFields : ['unit_price'] as const
  for (const field of fields) {
    const text = String(form[field] ?? '').trim()
    const optional = form.billing_mode === 'duration' || form.billing_mode === 'video' || tieredImage
    if (!text) {
      if (optional) continue
      return { error: 'requiredPrice' }
    }
    const amount = Number(text)
    if (!Number.isFinite(amount) || amount < 0) return { error: 'invalidPrice' }
    price[field] = amount
  }
  if (form.billing_mode === 'duration' && !durationPriceFields.some(field => price[field] != null)) return { error: 'requiredDurationPrice' }
  if (form.billing_mode === 'video' || tieredImage) {
    const tiers: NonNullable<AdminModelPrice['resolution_prices']> = []
    for (const tier of tieredImage ? form.image_resolution_prices : form.resolution_prices) {
      const text = String(tier.unit_price ?? '').trim()
      if (!text && tieredImage) return { error: 'requiredPrice' }
      if (!text) continue
      const amount = Number(text)
      if (!Number.isFinite(amount) || amount < 0) return { error: 'invalidPrice' }
      tiers.push({ resolution: tier.resolution, unit_price: amount })
    }
    if (price.unit_price == null && !tiers.length) return { error: 'requiredVideoPrice' }
    if (tiers.length) price.resolution_prices = tiers
  }
  return { price }
}

export function effectiveModelPrice(model: AdminModelPolicy): AdminModelPrice | null {
  return model.pricing ?? model.default_pricing
}
