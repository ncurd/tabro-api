//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/stretchr/testify/require"
)

func TestBeijingCreditTiersPricePageAndFrozenUsageAgree(t *testing.T) {
	policies, _ := newAdminPolicyFixture()
	pricer, key := noChannelCreditPricer()
	pricer.gateway.resolver.SetAdminModelPolicies(policies)
	enabled := true
	model := "qwen3.7-flash"
	price := &AdminModelPrice{Currency: "credits", BillingMode: BillingModeToken, PriceUnit: "million_tokens",
		InputPricePerMillion: testPtrFloat64(2.2), OutputPricePerMillion: testPtrFloat64(8.8),
		CacheReadPricePerMillion: testPtrFloat64(.44), TokenTiers: []AdminModelTokenTier{
			{AboveInputTokens: 32000, InputPricePerMillion: testPtrFloat64(6.6), OutputPricePerMillion: testPtrFloat64(26.4), CacheReadPricePerMillion: testPtrFloat64(1.32), ExplicitCacheReadPricePerMillion: testPtrFloat64(.66)},
			{AboveInputTokens: 256000, InputPricePerMillion: testPtrFloat64(13.2), OutputPricePerMillion: testPtrFloat64(52.8)},
		}}
	ctx := context.Background()
	_, err := policies.Update(ctx, AdminModelPolicyUpdate{Model: model, Enabled: &enabled, Pricing: price})
	require.NoError(t, err)
	page := NewModelPricingPageService(modelPricingGroupsStub{groups: []Group{*key.Group}}, modelPricingAccountsStub{byGroup: map[int64][]Account{key.Group.ID: {{Credentials: map[string]any{"model_mapping": map[string]any{model: model}}}}}}, pricer.gateway.resolver, &modelPricingPolicyStub{policy: OIDCBillingPolicy{Enabled: true, RateMultiplier: 70}})
	result, err := page.ListAvailablePricing(ctx, key.UserID)
	require.NoError(t, err)
	row := result.Groups[0].Models[0]
	require.Equal(t, PricingSourceManual, row.Source)
	require.InDelta(t, 4.4, row.InputPricePerMillion, 1e-12)
	require.InDelta(t, 13.2, *row.TokenTiers[0].InputPricePerMillion, 1e-12)
	require.InDelta(t, 1.32, *row.TokenTiers[0].ExplicitCacheReadPricePerMillion, 1e-12)
	body := []byte(`{"model":"qwen3.7-flash","messages":[{"role":"user","content":[{"type":"text","text":"abc","cache_control":{"type":"ephemeral"}}]}]}`)
	pricingCtx := withAliyunPricingOptions(context.WithValue(ctx, oidcBillingMultiplierContextKey{}, 70.0), aliyunPricingForRequest(body))
	quote, err := textBillingQuoteRequest("/v1/chat/completions", "op", body)
	require.NoError(t, err)
	_, raw, err := pricer.MaximumCredit(pricingCtx, key, "/v1/chat/completions", quote)
	require.NoError(t, err)
	_, err = policies.ResetPrice(ctx, model)
	require.NoError(t, err)
	for _, tc := range []struct {
		input, read int
		want        float64
	}{
		{32000, 0, 32000*2.2 + 8.8},
		{32000, 1, 32000*6.6 + .66 + 26.4},
		{256000, 0, 256000*6.6 + 26.4},
		{256001, 0, 256001*13.2 + 52.8},
	} {
		cost, _, _, err := pricer.gateway.frozenGatewayCreditCost(ctx, &bc.Execution{GatewayPricingSnapshot: raw}, &ForwardResult{Usage: ClaudeUsage{InputTokens: tc.input, OutputTokens: 1, CacheReadInputTokens: tc.read}}, &recordUsageOpts{})
		require.NoError(t, err)
		require.InDelta(t, tc.want/1e6*key.Group.RateMultiplier, cost.ActualCost, 1e-12)
	}
}

func TestBeijingCreditPriceConversionPreservesOriginalTiers(t *testing.T) {
	p := AdminModelPrice{Currency: "credits", BillingMode: BillingModeToken, TokenTiers: []AdminModelTokenTier{
		{AboveInputTokens: 32000, InputPricePerMillion: testPtrFloat64(6.6), OutputPricePerMillion: testPtrFloat64(26.4)},
	}}
	for _, multiplier := range []float64{11, 70, 1} {
		ctx := context.WithValue(context.Background(), oidcBillingMultiplierContextKey{}, multiplier)
		price, err := p.runtimePricing(ctx, "qwen3.7-flash")
		require.NoError(t, err)
		require.InDelta(t, 6.6e-6/multiplier, *price.Intervals[0].InputPrice, 1e-15)
		require.Equal(t, 6.6, *p.TokenTiers[0].InputPricePerMillion)
	}
}

func TestBeijingCreditImageResolutionIsDeterminedAtCompletion(t *testing.T) {
	incomplete := &AdminModelPrice{Currency: "credits", BillingMode: BillingModeImage, PriceUnit: "image",
		ResolutionPrices: []AdminModelResolutionPrice{{Resolution: "1K", UnitPrice: testPtrFloat64(2.75)}}}
	require.ErrorIs(t, validateAdminModelPrice("qwen-image-3.0-pro", incomplete), ErrAdminModelPolicyInvalid)
	incomplete.UnitPrice = testPtrFloat64(5.5)
	require.NoError(t, validateAdminModelPrice("qwen-image-3.0-pro", incomplete))
	policies, _ := newAdminPolicyFixture()
	pricer, key := noChannelCreditPricer()
	pricer.gateway.resolver.SetAdminModelPolicies(policies)
	ctx := context.WithValue(context.Background(), oidcBillingMultiplierContextKey{}, 75.0)
	enabled := true
	_, err := policies.Update(ctx, AdminModelPolicyUpdate{Model: "qwen-image-3.0-pro", Enabled: &enabled, Pricing: &AdminModelPrice{Currency: "credits", BillingMode: BillingModeImage, PriceUnit: "image", ResolutionPrices: []AdminModelResolutionPrice{
		{Resolution: "1K", UnitPrice: testPtrFloat64(2.75)}, {Resolution: "2K", UnitPrice: testPtrFloat64(5.5)},
	}}})
	require.NoError(t, err)
	q := bc.QuoteRequest{ProductKey: "ai:qwen-image-3.0-pro:images", ServiceTier: "default", MaximumUsage: map[string]bc.Decimal{"image_count": "2", "request_count": "1"}}
	_, raw, err := pricer.MaximumCredit(ctx, key, "/v1/images/generations", q)
	require.NoError(t, err)
	var snap gatewayCreditPriceSnapshot
	require.NoError(t, json.Unmarshal(raw, &snap))
	require.Nil(t, snap.ImageUnitPrice)
	require.Len(t, snap.ImageUnitPrices, 2)
	for size, expected := range map[string]float64{"1K": 11, "2K": 22, "4K": -1} {
		cost, _, _, err := pricer.gateway.frozenGatewayCreditCost(ctx, &bc.Execution{ProductKey: q.ProductKey, GatewayPricingSnapshot: raw}, &ForwardResult{ImageCount: 2, ImageSize: size}, &recordUsageOpts{})
		if expected < 0 {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.InDelta(t, expected, cost.ActualCost, 1e-12)
	}
}

func TestBeijingOffPeakUsesCompletionTimeAndFrozenRate(t *testing.T) {
	policies, _ := newAdminPolicyFixture()
	resolver := NewModelPricingResolver(nil, NewBillingService(nil, nil))
	resolver.SetAdminModelPolicies(policies)
	enabled := true
	ctx := context.Background()
	model := "deepseek-v4.1-flash-1214"
	_, err := policies.Update(ctx, AdminModelPolicyUpdate{Model: model, Enabled: &enabled, Pricing: &AdminModelPrice{
		Currency: "credits", BillingMode: BillingModeToken, PriceUnit: "million_tokens",
		InputPricePerMillion: testPtrFloat64(22), OutputPricePerMillion: testPtrFloat64(88), CacheReadPricePerMillion: testPtrFloat64(.44), OffPeakMultiplier: testPtrFloat64(.5),
	}})
	require.NoError(t, err)
	raw, err := json.Marshal(resolver.Resolve(ctx, PricingInput{Model: model}))
	require.NoError(t, err)
	var frozen ResolvedPricing
	require.NoError(t, json.Unmarshal(raw, &frozen))
	for stamp, factor := range map[string]float64{
		"2026-12-30T08:59:59+08:00": .5, "2026-12-30T01:00:00Z": 1,
		"2026-12-30T12:00:00+08:00": .5, "2026-12-30T14:00:00+08:00": 1,
		"2026-12-30T18:00:00+08:00": .5, "2027-01-01T10:00:00+08:00": .5,
		"2027-01-31T10:00:00+08:00": .5, "2027-02-05T15:00:00+08:00": .5,
	} {
		now, err := time.Parse(time.RFC3339, stamp)
		require.NoError(t, err)
		cost, err := resolver.billingService.CalculateCostUnified(CostInput{Ctx: withAliyunPricingOptions(ctx, aliyunPricingOptions{completedAt: now}), Model: model, Resolved: &frozen, Resolver: resolver, Tokens: UsageTokens{InputTokens: 1, OutputTokens: 1, CacheReadTokens: 1}, RateMultiplier: 1})
		require.NoError(t, err)
		require.InDelta(t, 110.44e-6*factor, cost.ActualCost, 1e-15, stamp)
	}
}

func TestCreditPriceOptionsPreserveCacheTTLAndChannelPrecedence(t *testing.T) {
	policies, _ := newAdminPolicyFixture()
	enabled := true
	ctx := context.WithValue(context.Background(), oidcBillingMultiplierContextKey{}, 10.0)
	model := "qwen4-35b-a3b"
	price := &AdminModelPrice{Currency: "credits", BillingMode: BillingModeToken, PriceUnit: "million_tokens", InputPricePerMillion: testPtrFloat64(4.4), OutputPricePerMillion: testPtrFloat64(26.4), CacheWritePricePerMillion: testPtrFloat64(5.5), CacheWrite1hPricePerMillion: testPtrFloat64(8.8)}
	_, err := policies.Update(ctx, AdminModelPolicyUpdate{Model: model, Enabled: &enabled, Pricing: price})
	require.NoError(t, err)
	r := newResolverWithChannel(t, []ChannelModelPricing{{Platform: PlatformAnthropic, Models: []string{model}, BillingMode: BillingModeToken, InputPrice: testPtrFloat64(.01)}})
	r.SetAdminModelPolicies(policies)
	cost, err := r.billingService.CalculateCostUnified(CostInput{Ctx: ctx, Model: model, Resolver: r, RateMultiplier: 10, Tokens: UsageTokens{CacheCreationTokens: 3, CacheCreation5mTokens: 1, CacheCreation1hTokens: 2}})
	require.NoError(t, err)
	require.InDelta(t, (5.5+2*8.8)/1e6, cost.ActualCost, 1e-14)
	price.CacheWrite1hPricePerMillion = nil
	price.TokenTiers = []AdminModelTokenTier{{AboveInputTokens: 10, InputPricePerMillion: testPtrFloat64(50), OutputPricePerMillion: testPtrFloat64(150)}}
	price.ThinkingOutputPricePerMillion = testPtrFloat64(100)
	_, err = policies.Update(ctx, AdminModelPolicyUpdate{Model: model, Enabled: &enabled, Pricing: price})
	require.NoError(t, err)
	ctx = withAliyunPricingOptions(ctx, aliyunPricingForRequest([]byte(`{"enable_thinking":true}`)))
	manual := r.Resolve(ctx, PricingInput{Model: model})
	require.InDelta(t, 10e-6, manual.BasePricing.OutputPricePerToken, 1e-15)
	channel := r.Resolve(ctx, PricingInput{Model: model, GroupID: groupIDPtr()})
	require.Equal(t, PricingSourceChannel, channel.Source)
	require.Empty(t, channel.Intervals)
	require.Nil(t, channel.manualPrice)
	require.Equal(t, .01, r.GetIntervalPricing(channel, 11).InputPricePerToken)
	for _, bad := range []AdminModelPrice{{Currency: "cny"}, {BillingMode: BillingModeToken, OffPeakMultiplier: testPtrFloat64(0)}, {BillingMode: BillingModeAudio, TokenTiers: price.TokenTiers}, {BillingMode: BillingModeToken, TokenTiers: append(price.TokenTiers, price.TokenTiers...)}} {
		require.ErrorIs(t, validateManualPriceOptions(&bad), ErrAdminModelPolicyInvalid)
	}
}
