import type { AdminModelPolicy, AdminModelPrice, ModelBillingMode, ModelPriceUnit } from '@/api/admin/models'

export interface ModelPriceForm {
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
  resolution_prices: { resolution: string; unit_price: string | number }[]
}

export const durationPriceFields = ['input_audio_price_per_second', 'output_audio_price_per_second', 'output_video_price_per_second'] as const
export const videoResolutions = ['480P', '720P', '1080P'] as const
const knownVideoModel = /^(?:wan3\.0-video(?:-prime)?$|happywan(?:-prime(?:-us)?)?$|happyhorse-|doubao-seedance-)/i

export function videoResolutionsForModels(models: string[], isDashScope: boolean): readonly string[] {
  // DashScope aliases can target HappyWan Prime without exposing its upstream ID.
  const include4K = models.some(model => {
    const id = model.trim().toLowerCase()
    return id === 'happywan-prime' || (isDashScope && id !== '' && !knownVideoModel.test(id))
  })
  return include4K ? [...videoResolutions, '4K'] : videoResolutions
}

export function unitsForMode(mode: ModelBillingMode): ModelPriceUnit[] {
  switch (mode) {
    case 'token': return ['million_tokens']
    case 'duration': return ['second']
    case 'audio': return ['second', 'character']
    case 'video': return ['second']
    case 'image': return ['image']
    default: return ['request']
  }
}

export function createModelPriceForm(model: AdminModelPolicy): ModelPriceForm {
  const price = model.pricing ?? model.default_pricing
  const mode = price?.billing_mode ?? (knownVideoModel.test(model.model.trim()) ? 'video'
    : /tts|cosyvoice/i.test(model.model) ? 'audio'
    : /asr|paraformer/i.test(model.model) ? 'audio' : 'token')
  const unit = price?.price_unit ?? (mode === 'audio' && /tts|cosyvoice/i.test(model.model) ? 'character' : unitsForMode(mode)[0])
  const labels = videoResolutionsForModels([model.model], model.platforms.includes('dashscope'))
  const resolutions = new Map<string, number | undefined>(labels.map(resolution => [resolution, undefined]))
  for (const tier of price?.resolution_prices ?? []) resolutions.set(tier.resolution.trim().toUpperCase(), tier.unit_price)
  return {
    billing_mode: mode, price_unit: unit,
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

export type PriceValidationError = 'requiredPrice' | 'requiredDurationPrice' | 'requiredVideoPrice' | 'invalidPrice' | 'invalidUnit'

export function buildModelPrice(form: ModelPriceForm): { price: AdminModelPrice; error?: never } | { error: PriceValidationError; price?: never } {
  if (!unitsForMode(form.billing_mode).includes(form.price_unit)) return { error: 'invalidUnit' }
  const price: AdminModelPrice = { billing_mode: form.billing_mode, price_unit: form.price_unit }
  const fields = form.billing_mode === 'token'
    ? ['input_price_per_million', 'output_price_per_million', 'cache_write_price_per_million', 'cache_read_price_per_million'] as const
    : form.billing_mode === 'duration' ? durationPriceFields
    : ['unit_price'] as const
  for (const field of fields) {
    const text = String(form[field] ?? '').trim()
    const optional = form.billing_mode === 'duration' || form.billing_mode === 'video' || field === 'cache_write_price_per_million' || field === 'cache_read_price_per_million'
    if (!text) {
      if (optional) continue
      return { error: 'requiredPrice' }
    }
    const amount = Number(text)
    if (!Number.isFinite(amount) || amount < 0) return { error: 'invalidPrice' }
    // The API uses prices per million tokens too; never apply a second unit conversion.
    price[field] = amount
  }
  if (form.billing_mode === 'duration' && !durationPriceFields.some(field => price[field] != null)) return { error: 'requiredDurationPrice' }
  if (form.billing_mode === 'video') {
    const tiers: NonNullable<AdminModelPrice['resolution_prices']> = []
    for (const tier of form.resolution_prices) {
      const text = String(tier.unit_price ?? '').trim()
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
