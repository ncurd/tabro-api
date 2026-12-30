package service

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/tidwall/gjson"
)

// The base price applies up to and including the first threshold. Each new
// band replaces the price of the entire request, not just the excess tokens.
type AdminModelTokenTier struct {
	AboveInputTokens                 int      `json:"above_input_tokens"`
	InputPricePerMillion             *float64 `json:"input_price_per_million"`
	OutputPricePerMillion            *float64 `json:"output_price_per_million"`
	CacheWritePricePerMillion        *float64 `json:"cache_write_price_per_million,omitempty"`
	CacheReadPricePerMillion         *float64 `json:"cache_read_price_per_million,omitempty"`
	ExplicitCacheReadPricePerMillion *float64 `json:"explicit_cache_read_price_per_million,omitempty"`
	ThinkingOutputPricePerMillion    *float64 `json:"thinking_output_price_per_million,omitempty"`
}

func validateManualPriceOptions(p *AdminModelPrice) error {
	if p.Currency != "" && p.Currency != "credits" {
		return fmt.Errorf("%w: unknown model price currency", ErrAdminModelPolicyInvalid)
	}
	if p.BillingMode != BillingModeToken && (len(p.TokenTiers) > 0 || p.CacheWrite1hPricePerMillion != nil || p.OffPeakMultiplier != nil || p.ThinkingOutputPricePerMillion != nil || p.ExplicitCacheReadPricePerMillion != nil) {
		return fmt.Errorf("%w: token price options require token billing", ErrAdminModelPolicyInvalid)
	}
	if m := p.OffPeakMultiplier; m != nil && (!validMediaPrice(*m) || *m <= 0 || *m > 1) {
		return fmt.Errorf("%w: invalid off-peak multiplier", ErrAdminModelPolicyInvalid)
	}
	if p.CacheWrite1hPricePerMillion != nil && (p.CacheWritePricePerMillion == nil || len(p.TokenTiers) > 0) {
		return fmt.Errorf("%w: one-hour cache pricing requires a flat cache write rate", ErrAdminModelPolicyInvalid)
	}
	for _, value := range []*float64{p.CacheWrite1hPricePerMillion, p.ThinkingOutputPricePerMillion, p.ExplicitCacheReadPricePerMillion} {
		if value != nil && !validMediaPrice(*value) {
			return fmt.Errorf("%w: invalid token price", ErrAdminModelPolicyInvalid)
		}
	}
	prev := 0
	for _, tier := range p.TokenTiers {
		if tier.AboveInputTokens <= prev || tier.InputPricePerMillion == nil || tier.OutputPricePerMillion == nil {
			return fmt.Errorf("%w: increasing thresholds and both token prices are required", ErrAdminModelPolicyInvalid)
		}
		for _, value := range []*float64{tier.InputPricePerMillion, tier.OutputPricePerMillion, tier.CacheReadPricePerMillion, tier.CacheWritePricePerMillion, tier.ThinkingOutputPricePerMillion, tier.ExplicitCacheReadPricePerMillion} {
			if value != nil && !validMediaPrice(*value) {
				return fmt.Errorf("%w: invalid tier price", ErrAdminModelPolicyInvalid)
			}
		}
		prev = tier.AboveInputTokens
	}
	return nil
}

func multiplyPrice(v *float64, factor float64) *float64 {
	if v == nil {
		return nil
	}
	result := *v * factor
	return &result
}

func (t AdminModelTokenTier) scaled(factor float64) AdminModelTokenTier {
	t.InputPricePerMillion = multiplyPrice(t.InputPricePerMillion, factor)
	t.OutputPricePerMillion = multiplyPrice(t.OutputPricePerMillion, factor)
	t.CacheWritePricePerMillion = multiplyPrice(t.CacheWritePricePerMillion, factor)
	t.CacheReadPricePerMillion = multiplyPrice(t.CacheReadPricePerMillion, factor)
	t.ExplicitCacheReadPricePerMillion = multiplyPrice(t.ExplicitCacheReadPricePerMillion, factor)
	t.ThinkingOutputPricePerMillion = multiplyPrice(t.ThinkingOutputPricePerMillion, factor)
	return t
}

func (t AdminModelTokenTier) interval(opts aliyunPricingOptions) PricingInterval {
	unit := t.scaled(1.0 / pricePerMillionMultiplier)
	if opts.thinking && unit.ThinkingOutputPricePerMillion != nil {
		unit.OutputPricePerMillion = unit.ThinkingOutputPricePerMillion
	}
	if opts.explicitCache && unit.ExplicitCacheReadPricePerMillion != nil {
		unit.CacheReadPricePerMillion = unit.ExplicitCacheReadPricePerMillion
	}
	return PricingInterval{
		MinTokens:  t.AboveInputTokens,
		InputPrice: unit.InputPricePerMillion, OutputPrice: unit.OutputPricePerMillion,
		CacheReadPrice: unit.CacheReadPricePerMillion, CacheWritePrice: unit.CacheWritePricePerMillion,
	}
}

func (p AdminModelPrice) runtimePricing(ctx context.Context, model string) (*ChannelModelPricing, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	// The gateway snapshots all prices in base units before applying the
	// user/group rate and OIDC conversion. Use the SAME request-scoped rate
	// here, never a second settings read or a fixed USD exchange rate.
	factor := 1.0
	if p.Currency == "credits" {
		if rate, ok := ctx.Value(oidcBillingMultiplierContextKey{}).(float64); ok {
			if !finiteNonnegativeCredit(rate) || rate <= 0 || !finiteNonnegativeCredit(1/rate) {
				return nil, fmt.Errorf("%w: invalid credit conversion", ErrAdminModelPolicyInvalid)
			}
			factor = 1 / rate
		}
	}
	result := &ChannelModelPricing{
		Models: []string{model}, BillingMode: p.BillingMode, PriceUnit: p.PriceUnit,
		PerRequestPrice:           multiplyPrice(p.UnitPrice, factor),
		InputAudioPricePerSecond:  multiplyPrice(p.InputAudioPricePerSecond, factor),
		OutputAudioPricePerSecond: multiplyPrice(p.OutputAudioPricePerSecond, factor),
		OutputVideoPricePerSecond: multiplyPrice(p.OutputVideoPricePerSecond, factor),
	}
	for _, tier := range p.ResolutionPrices {
		result.Intervals = append(result.Intervals, PricingInterval{
			TierLabel:         normalizeMediaBillingTier(tier.Resolution),
			PerRequestPrice:   multiplyPrice(tier.UnitPrice, factor),
			InputUnitPrice:    multiplyPrice(tier.InputUnitPrice, factor),
			HDRUnitPrice:      multiplyPrice(tier.HDRUnitPrice, factor),
			FallbackUnitPrice: multiplyPrice(tier.FallbackUnitPrice, factor),
		})
	}
	if p.BillingMode != BillingModeToken {
		return result, nil
	}

	opts, _ := ctx.Value(aliyunOptionsKey{}).(aliyunPricingOptions)
	base := AdminModelTokenTier{
		InputPricePerMillion:             p.InputPricePerMillion,
		OutputPricePerMillion:            p.OutputPricePerMillion,
		CacheWritePricePerMillion:        p.CacheWritePricePerMillion,
		CacheReadPricePerMillion:         p.CacheReadPricePerMillion,
		ThinkingOutputPricePerMillion:    p.ThinkingOutputPricePerMillion,
		ExplicitCacheReadPricePerMillion: p.ExplicitCacheReadPricePerMillion,
	}.scaled(factor)
	first := base.interval(opts)
	result.InputPrice, result.OutputPrice = first.InputPrice, first.OutputPrice
	result.CacheReadPrice, result.CacheWritePrice = first.CacheReadPrice, first.CacheWritePrice
	// Retain scaled optional rates for display without mutating the policy.
	// Frozen execution uses the selected values.
	p.CacheWrite1hPricePerMillion = multiplyPrice(p.CacheWrite1hPricePerMillion, factor)
	p.ThinkingOutputPricePerMillion = base.ThinkingOutputPricePerMillion
	p.ExplicitCacheReadPricePerMillion = base.ExplicitCacheReadPricePerMillion
	tiers := p.TokenTiers
	p.TokenTiers = make([]AdminModelTokenTier, len(tiers))
	for i, tier := range tiers {
		p.TokenTiers[i] = tier.scaled(factor)
	}
	for i := range p.TokenTiers {
		iv := p.TokenTiers[i].interval(opts)
		if i+1 < len(p.TokenTiers) {
			iv.MaxTokens = &p.TokenTiers[i+1].AboveInputTokens
		}
		result.Intervals = append(result.Intervals, iv)
	}
	result.manualPrice = &p
	return result, nil
}

type aliyunOptionsKey struct{}
type aliyunPricingOptions struct {
	thinking, explicitCache bool
	completedAt             time.Time
}

func aliyunPricingForRequest(body []byte) aliyunPricingOptions {
	opts := aliyunPricingOptions{completedAt: time.Now()}
	if bytes.Contains(body, []byte("enable_thinking")) {
		opts.thinking = gjson.GetBytes(body, "enable_thinking").Type == gjson.True
	}
	if bytes.Contains(body, []byte("cache_control")) {
		for _, path := range []string{"cache_control.type", "messages.#.content.#.cache_control.type", "system.#.cache_control.type", "tools.#.cache_control.type", "input.#.content.#.cache_control.type"} {
			if stringsContainEphemeral(gjson.GetBytes(body, path)) {
				opts.explicitCache = true
				break
			}
		}
	}
	return opts
}

func stringsContainEphemeral(r gjson.Result) bool {
	if r.Type == gjson.String {
		return r.Str == "ephemeral"
	}
	if r.IsArray() {
		for _, value := range r.Array() {
			if stringsContainEphemeral(value) {
				return true
			}
		}
	}
	return false
}

func withAliyunPricingOptions(ctx context.Context, opts aliyunPricingOptions) context.Context {
	if opts == (aliyunPricingOptions{}) {
		return ctx
	}
	return context.WithValue(ctx, aliyunOptionsKey{}, opts)
}

func aliyunResponseTime(ctx context.Context) time.Time {
	if ctx != nil {
		if opts, ok := ctx.Value(aliyunOptionsKey{}).(aliyunPricingOptions); ok && !opts.completedAt.IsZero() {
			return opts.completedAt
		}
	}
	return time.Now()
}

// Beijing peak windows are evaluated at response completion, including
// streamed results. Weekend make-up working days are always off peak.
// State Council calendars, 国办发明电〔2025〕7号 and 〔2026〕10号.
func aliyunPeakTime(at time.Time) bool {
	t := at.In(time.FixedZone("UTC+8", 8*3600))
	if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday || !(t.Hour() >= 9 && t.Hour() < 12 || t.Hour() >= 14 && t.Hour() < 18) {
		return false
	}
	day := int(t.Month())*100 + t.Day()
	switch t.Year() {
	case 2026:
		return !(day <= 103 || day >= 215 && day <= 223 || day >= 404 && day <= 406 ||
			day >= 501 && day <= 505 || day >= 619 && day <= 621 ||
			day >= 925 && day <= 927 || day >= 1001 && day <= 1007)
	case 2027:
		return !(day <= 103 || day >= 205 && day <= 213 || day >= 403 && day <= 405 ||
			day >= 501 && day <= 505 || day == 609 || day == 915 || day >= 1001 && day <= 1007)
	default:
		return day != 101 && day != 501 && day != 502 && !(day >= 1001 && day <= 1003)
	}
}

func discountedTokenPricing(price *ModelPricing, factor float64) *ModelPricing {
	p := *price
	p.InputPricePerToken *= factor
	p.OutputPricePerToken *= factor
	p.CacheReadPricePerToken *= factor
	p.CacheCreationPricePerToken *= factor
	p.CacheCreation5mPrice *= factor
	p.CacheCreation1hPrice *= factor
	p.CacheCreation12hPricePerToken *= factor
	p.ImageInputPricePerToken *= factor
	p.ImageOutputPricePerToken *= factor
	p.CacheReadImagePricePerToken *= factor
	return &p
}
