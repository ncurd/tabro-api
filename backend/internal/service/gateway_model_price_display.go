package service

import (
	"context"
	"errors"
	"strconv"
	"strings"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
)

// GatewayModelPrice only describes the requested public ID. Neither the
// upstream ID nor the routing, account and multiplier data leave the gateway.
type GatewayModelPrice struct {
	ID                        string                      `json:"id"`
	PricingAvailable          bool                        `json:"pricing_available"`
	BillingMode               BillingMode                 `json:"billing_mode,omitempty"`
	PriceUnit                 string                      `json:"price_unit,omitempty"`
	PricingPeriod             string                      `json:"pricing_period,omitempty"`
	UnitPrice                 *float64                    `json:"unit_price,omitempty"`
	InputAudioPricePerSecond  *float64                    `json:"input_audio_price_per_second,omitempty"`
	OutputAudioPricePerSecond *float64                    `json:"output_audio_price_per_second,omitempty"`
	OutputVideoPricePerSecond *float64                    `json:"output_video_price_per_second,omitempty"`
	Tiers                     []AvailableModelPricingTier `json:"tiers,omitempty"`
	TokenTiers                []GatewayTokenPriceTier     `json:"token_tiers,omitempty"`
	GatewayTokenPrices
}

// Missing prices must remain distinguishable from explicitly free units.
type GatewayTokenPrices struct {
	InputPricePerMillion              *float64 `json:"input_price_per_million,omitempty"`
	OutputPricePerMillion             *float64 `json:"output_price_per_million,omitempty"`
	CacheReadPricePerMillion          *float64 `json:"cache_read_price_per_million,omitempty"`
	CacheWritePricePerMillion         *float64 `json:"cache_write_price_per_million,omitempty"`
	CacheWrite1hPricePerMillion       *float64 `json:"cache_write_1h_price_per_million,omitempty"`
	CacheWrite12hPricePerMillion      *float64 `json:"cache_write_12h_price_per_million,omitempty"`
	ExplicitCacheReadPricePerMillion  *float64 `json:"explicit_cache_read_price_per_million,omitempty"`
	ThinkingOutputPricePerMillion     *float64 `json:"thinking_output_price_per_million,omitempty"`
	PriorityInputPricePerMillion      *float64 `json:"priority_input_price_per_million,omitempty"`
	PriorityOutputPricePerMillion     *float64 `json:"priority_output_price_per_million,omitempty"`
	PriorityCacheReadPricePerMillion  *float64 `json:"priority_cache_read_price_per_million,omitempty"`
	PriorityCacheWritePricePerMillion *float64 `json:"priority_cache_write_price_per_million,omitempty"`
	ImageInputPricePerMillion         *float64 `json:"image_input_price_per_million,omitempty"`
	ImageOutputPricePerMillion        *float64 `json:"image_output_price_per_million,omitempty"`
	CachedImageInputPricePerMillion   *float64 `json:"cached_image_input_price_per_million,omitempty"`
}

type GatewayTokenPriceTier struct {
	AboveInputTokens int  `json:"above_input_tokens"`
	UpToInputTokens  *int `json:"up_to_input_tokens,omitempty"`
	GatewayTokenPrices
}

// Keep significant digits rather than rounding small per-character prices
// to cents. Conversion to base units and back can introduce float noise.
type gatewayPriceScale struct {
	rate float64
	err  error
}

func (p *gatewayPriceScale) amount(unit float64) *float64 {
	value := unit * p.rate
	if !finiteNonnegativeCredit(unit) || !finiteNonnegativeCredit(value) {
		p.err = errors.New("invalid gateway display price")
		return nil
	}
	result, err := strconv.ParseFloat(strconv.FormatFloat(value, 'g', 15, 64), 64)
	if err != nil {
		p.err = err
		return nil
	}
	return &result
}

func (p *gatewayPriceScale) optional(unit *float64) *float64 {
	if unit == nil {
		return nil
	}
	return p.amount(*unit)
}

// Use the settlement engine for the same cache TTL, priority and automatic
// long-context rules as a real request. Each component below has one unit,
// except for the long-input probe whose cost is divided by its input count.
func (p *gatewayPriceScale) tokens(billing *BillingService, price *ModelPricing, long bool, manual *AdminModelTokenTier) GatewayTokenPrices {
	var out GatewayTokenPrices
	if price == nil {
		return out
	}
	if !validGatewayTokenPrice(price) {
		p.err = errors.New("invalid gateway token price")
		return out
	}
	usage := UsageTokens{InputTokens: 1, OutputTokens: 1, CacheReadTokens: 1, CacheCreationTokens: 1}
	if long {
		usage.InputTokens = price.LongContextInputThreshold
	}
	perMillion := func(unit float64) *float64 { return p.amount(unit * pricePerMillionMultiplier) }
	cost := billing.computeTokenBreakdown(price, usage, 1, "", long)
	out.InputPricePerMillion = perMillion(cost.InputCost / float64(usage.InputTokens))
	out.OutputPricePerMillion = perMillion(cost.OutputCost)
	out.CacheReadPricePerMillion = perMillion(cost.CacheReadCost)
	out.CacheWritePricePerMillion = perMillion(cost.CacheCreationCost)
	if !price.FlatTokenPrices && usePriorityServiceTierPricing("priority", price) {
		priority := billing.computeTokenBreakdown(price, usage, 1, "priority", long)
		out.PriorityInputPricePerMillion = perMillion(priority.InputCost / float64(usage.InputTokens))
		out.PriorityOutputPricePerMillion = perMillion(priority.OutputCost)
		out.PriorityCacheReadPricePerMillion = perMillion(priority.CacheReadCost)
		out.PriorityCacheWritePricePerMillion = perMillion(priority.CacheCreationCost)
	}
	if price.SupportsCacheBreakdown {
		usage.CacheCreation1hTokens = 1
		out.CacheWrite1hPricePerMillion = perMillion(billing.computeTokenBreakdown(price, usage, 1, "", long).CacheCreationCost)
		usage.CacheCreation1hTokens = 0
	}
	if price.CacheCreation12hPricePerToken != 0 && price.CacheCreation12hPricePerToken != price.CacheCreationPricePerToken {
		usage.CacheCreation12hTokens = 1
		out.CacheWrite12hPricePerMillion = perMillion(billing.computeTokenBreakdown(price, usage, 1, "", long).CacheCreationCost)
	}
	if price.HasImageInputPricing || price.ImageInputPricePerToken != 0 {
		out.ImageInputPricePerMillion = perMillion(price.ImageInputPricePerToken)
	}
	if price.HasImageOutputPricing || price.ImageOutputPricePerToken != 0 {
		out.ImageOutputPricePerMillion = perMillion(price.ImageOutputPricePerToken)
	}
	if price.HasCacheReadImagePricing || price.CacheReadImagePricePerToken != 0 {
		out.CachedImageInputPricePerMillion = perMillion(price.CacheReadImagePricePerToken)
	}
	if manual != nil {
		out.ExplicitCacheReadPricePerMillion = p.optional(manual.ExplicitCacheReadPricePerMillion)
		out.ThinkingOutputPricePerMillion = p.optional(manual.ThinkingOutputPricePerMillion)
	}
	return out
}

func (s *ModelPricingPageService) gatewayDisplayPrice(ctx context.Context, id, billingModel, path string, group *Group, resolved *ResolvedPricing, rate float64) (GatewayModelPrice, error) {
	row := GatewayModelPrice{ID: id}
	if !finiteNonnegativeCredit(rate) {
		return row, errors.New("invalid gateway display rate")
	}
	if resolved == nil {
		return row, nil
	}
	if resolved.Error != nil {
		return row, resolved.Error
	}
	scale := gatewayPriceScale{rate: rate}
	resolver, _ := s.resolver.(*ModelPricingResolver)
	if resolver == nil {
		resolver = &ModelPricingResolver{}
	}
	billing := resolver.billingService
	if billing == nil {
		billing = &BillingService{}
	}

	mode := resolved.Mode
	if mode == "" {
		mode = BillingModeToken
	}
	// Image generation normally charges by size, even if the text catalogue
	// also lists the ID. Local GPT Image 2.6 can instead use image tokens.
	if IsBillingImagesPath(path) && mode != BillingModeImage && mode != BillingModePerRequest {
		if resolved.Source == PricingSourceManual && bc.IsCentral(ctx) {
			return row, nil
		}
		prices, err := gatewayImageUnitPrices(billing, billingModel, group)
		if err == nil {
			row.BillingMode, row.PriceUnit, row.PricingAvailable = BillingModeImage, "image", true
			for _, label := range []string{"1K", "2K", "4K"} {
				if amount := scale.amount(prices[label]); amount != nil {
					row.Tiers = append(row.Tiers, AvailableModelPricingTier{Label: label, UnitPrice: *amount})
				}
			}
			return row, scale.err
		}
		if bc.IsCentral(ctx) || !isGPTImage26Model(billingModel) {
			return row, nil
		}
	}
	row.BillingMode, row.PriceUnit = mode, modelPricingUnit(mode, billingModel)
	if resolved.PriceUnit != "" {
		row.PriceUnit = resolved.PriceUnit
	}
	if isGatewayCreditMediaPath(path) {
		if !row.gatewayMediaUnits(path, resolved, &scale) {
			return GatewayModelPrice{ID: id}, scale.err
		}
	} else if path != "" && !IsBillingImagesPath(path) && mode != BillingModeToken && mode != BillingModePerRequest {
		return GatewayModelPrice{ID: id}, nil
	}

	switch mode {
	case BillingModeToken:
		if resolved.OffPeakMultiplier > 0 {
			row.PricingPeriod = "peak"
			if !aliyunPeakTime(aliyunResponseTime(ctx)) {
				row.PricingPeriod = "off_peak"
				scale.rate *= resolved.OffPeakMultiplier
			}
		}
		var manual *AdminModelTokenTier
		if m := resolved.manualPrice; m != nil {
			manual = &AdminModelTokenTier{ExplicitCacheReadPricePerMillion: m.ExplicitCacheReadPricePerMillion, ThinkingOutputPricePerMillion: m.ThinkingOutputPricePerMillion}
		}
		base := billing.applyModelSpecificPricingPolicy(billingModel, resolved.BasePricing)
		row.GatewayTokenPrices = scale.tokens(billing, base, false, manual)
		for i, iv := range resolved.Intervals {
			manual = nil
			if m := resolved.manualPrice; m != nil && i < len(m.TokenTiers) {
				manual = &m.TokenTiers[i]
			}
			price := resolver.GetIntervalPricing(resolved, iv.MinTokens+1)
			if price == nil {
				continue
			}
			row.TokenTiers = append(row.TokenTiers, GatewayTokenPriceTier{
				AboveInputTokens: iv.MinTokens, UpToInputTokens: iv.MaxTokens,
				GatewayTokenPrices: scale.tokens(billing, billing.applyModelSpecificPricingPolicy(billingModel, price), false, manual),
			})
		}
		if len(resolved.Intervals) == 0 && base != nil && !base.FlatTokenPrices &&
			billing.shouldApplySessionLongContextPricing(UsageTokens{InputTokens: base.LongContextInputThreshold + 1}, base) {
			row.TokenTiers = append(row.TokenTiers, GatewayTokenPriceTier{
				AboveInputTokens:   base.LongContextInputThreshold,
				GatewayTokenPrices: scale.tokens(billing, base, true, nil),
			})
		}
		row.PricingAvailable = base != nil || len(row.TokenTiers) > 0
	case BillingModeDuration:
		if path == "" {
			row.InputAudioPricePerSecond = scale.optional(resolved.InputAudioPricePerSecond)
			row.OutputAudioPricePerSecond = scale.optional(resolved.OutputAudioPricePerSecond)
			row.OutputVideoPricePerSecond = scale.optional(resolved.OutputVideoPricePerSecond)
		}
		row.PricingAvailable = row.InputAudioPricePerSecond != nil || row.OutputAudioPricePerSecond != nil || row.OutputVideoPricePerSecond != nil
	case BillingModeImage, BillingModeVideo, BillingModeAudio, BillingModePerRequest:
		if resolved.DefaultPriceConfigured {
			row.UnitPrice = scale.amount(resolved.DefaultPerRequestPrice)
		}
		for _, tier := range resolved.RequestTiers {
			if amount := scale.optional(tier.PerRequestPrice); amount != nil {
				row.Tiers = append(row.Tiers, AvailableModelPricingTier{
					Label: tier.TierLabel, UnitPrice: *amount, MinTokens: tier.MinTokens, MaxTokens: tier.MaxTokens,
					InputUnitPrice:    scale.optional(tier.InputUnitPrice),
					HDRUnitPrice:      scale.optional(tier.HDRUnitPrice),
					FallbackUnitPrice: scale.optional(tier.FallbackUnitPrice),
				})
			}
		}
		row.PricingAvailable = row.UnitPrice != nil || len(row.Tiers) > 0
	}
	return row, scale.err
}

// Aliases need the actual invocation path to distinguish ASR seconds from
// TTS characters. Duration pricing only applies in the billed direction.
func (p *GatewayModelPrice) gatewayMediaUnits(path string, resolved *ResolvedPricing, scale *gatewayPriceScale) bool {
	if p.BillingMode == BillingModePerRequest {
		return true
	}
	var mode BillingMode
	var unit string
	switch strings.TrimPrefix(path, "/v1") {
	case "/videos/generations":
		mode, unit = BillingModeVideo, "second"
		if resolved.PriceUnit == mediaUnitVideoIOSecond {
			unit = mediaUnitVideoIOSecond
		}
		p.OutputVideoPricePerSecond = scale.optional(resolved.OutputVideoPricePerSecond)
	case "/audio/transcriptions", "/audio/transcriptions/stream":
		mode, unit = BillingModeAudio, "second"
		p.InputAudioPricePerSecond = scale.optional(resolved.InputAudioPricePerSecond)
	case "/audio/speech", "/audio/speech/jobs":
		mode, unit = BillingModeAudio, "character"
		if !strings.HasSuffix(path, "/jobs") {
			p.OutputAudioPricePerSecond = scale.optional(resolved.OutputAudioPricePerSecond)
		}
	default:
		return false
	}
	if p.BillingMode == BillingModeDuration {
		return true
	}
	p.PriceUnit = unit
	return p.BillingMode == mode && (resolved.PriceUnit == "" || resolved.PriceUnit == unit)
}
