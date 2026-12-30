import { apiClient } from './client'
import type { VideoTierRates } from '@/utils/videoPricing'

export interface AvailableModelPricingModel {
  id: string
  pricing_available: boolean
  billing_mode?: 'token' | 'duration' | 'per_request' | 'image' | 'audio' | 'video'
  unit_price?: number | null
  price_unit?: 'million_tokens' | 'second' | 'video_io_second' | 'character' | 'image' | 'request' | 'audio_unit'
  tiers?: Array<VideoTierRates & {
    label: string
    min_tokens?: number
    max_tokens?: number | null
  }>
  off_peak_multiplier?: number
  cache_write_1h_price_per_million?: number
  explicit_cache_read_price_per_million?: number
  thinking_output_price_per_million?: number
  token_tiers?: Array<{
    above_input_tokens: number
    input_price_per_million: number
    output_price_per_million: number
    cache_write_price_per_million?: number
    cache_read_price_per_million?: number
    explicit_cache_read_price_per_million?: number
    thinking_output_price_per_million?: number
  }>
  input_price_per_million?: number
  output_price_per_million?: number
  cache_write_price_per_million?: number
  cache_read_price_per_million?: number
  priority_input_price_per_million?: number
  priority_output_price_per_million?: number
  priority_cache_read_price_per_million?: number
  image_input_price_per_million?: number
  cached_image_input_price_per_million?: number
  image_output_price_per_million?: number
  input_audio_price_per_second?: number
  output_audio_price_per_second?: number
  output_video_price_per_second?: number
  source?: string
}

export interface AvailableModelPricingGroup {
  id: number
  name: string
  platform: string
  rate_multiplier: number
  effective_rate_multiplier: number
  models: AvailableModelPricingModel[]
}

export interface AvailableModelPricingResponse {
  groups: AvailableModelPricingGroup[]
  oidc_billing_enabled?: boolean
  oidc_billing_rate_multiplier?: number
}

export const modelPricingAPI = {
  async getAvailable(): Promise<AvailableModelPricingResponse> {
    const { data } = await apiClient.get<AvailableModelPricingResponse>('/model-pricing/available')
    return data
  }
}

export default modelPricingAPI
