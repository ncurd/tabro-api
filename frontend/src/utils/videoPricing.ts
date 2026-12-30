export interface VideoTierRates<T = number> {
  unit_price: T
  input_unit_price?: T
  hdr_unit_price?: T
  fallback_unit_price?: T
}

const fields = ['input_unit_price', 'unit_price', 'hdr_unit_price', 'fallback_unit_price'] as const

// A zero rate is explicit. The editor also uses empty strings for available
// fields so it can distinguish unused resolutions from incomplete prices.
export function videoRateFields(tier: VideoTierRates<number | string>) {
  return fields.filter(field => tier[field] != null)
}

export function videoRateLabel(tier: VideoTierRates<number | string>, field: typeof fields[number]) {
  return field === 'unit_price' && tier.hdr_unit_price != null ? 'videoRates.sdr' : `videoRates.${field}`
}
