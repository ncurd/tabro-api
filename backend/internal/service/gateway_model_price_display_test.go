//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/stretchr/testify/require"
)

func TestGatewayDisplayPriceManualCreditTiersAtQueryTime(t *testing.T) {
	amount := testPtrFloat64
	p := AdminModelPrice{
		Currency: "credits", BillingMode: BillingModeToken, PriceUnit: "million_tokens",
		InputPricePerMillion: amount(2.2), OutputPricePerMillion: amount(8.8),
		CacheReadPricePerMillion: amount(0), CacheWritePricePerMillion: amount(0),
		ExplicitCacheReadPricePerMillion: amount(.22), ThinkingOutputPricePerMillion: amount(13.2),
		OffPeakMultiplier: amount(.5),
		TokenTiers: []AdminModelTokenTier{
			{AboveInputTokens: 32000, InputPricePerMillion: amount(6.6), OutputPricePerMillion: amount(26.4), ExplicitCacheReadPricePerMillion: amount(.66), ThinkingOutputPricePerMillion: amount(33)},
			{AboveInputTokens: 256000, InputPricePerMillion: amount(13.2), OutputPricePerMillion: amount(52.8)},
		},
	}
	ctx := context.WithValue(context.Background(), oidcBillingMultiplierContextKey{}, 70.0)
	configured, err := p.runtimePricing(ctx, "private-upstream")
	require.NoError(t, err)
	resolver := &ModelPricingResolver{billingService: &BillingService{}}
	resolved := &ResolvedPricing{Mode: BillingModeToken, Source: PricingSourceManual}
	resolver.applyManualTokenOverrides(configured, resolved)
	page := &ModelPricingPageService{resolver: resolver}
	for _, tc := range []struct {
		hour   int
		period string
		want   float64
	}{{10, "peak", 2}, {18, "off_peak", 1}} {
		t.Run(tc.period, func(t *testing.T) {
			query := withAliyunPricingOptions(ctx, aliyunPricingOptions{completedAt: time.Date(2026, 12, 30, tc.hour, 0, 0, 0, time.FixedZone("CST", 8*3600))})
			group := &Group{ID: 1234, Name: "sensitive-group", RateMultiplier: 13}
			row, err := page.gatewayDisplayPrice(query, "alias", "private-upstream", "/v1/chat/completions", group, resolved, 140)
			require.NoError(t, err)
			require.True(t, row.PricingAvailable)
			require.Equal(t, tc.period, row.PricingPeriod)
			require.Equal(t, 2.2*tc.want, *row.InputPricePerMillion)
			require.Equal(t, 8.8*tc.want, *row.OutputPricePerMillion)
			require.Equal(t, .22*tc.want, *row.ExplicitCacheReadPricePerMillion)
			require.Equal(t, 13.2*tc.want, *row.ThinkingOutputPricePerMillion)
			require.Len(t, row.TokenTiers, 2)
			require.Equal(t, 32000, row.TokenTiers[0].AboveInputTokens)
			require.Equal(t, 256000, *row.TokenTiers[0].UpToInputTokens)
			require.Nil(t, row.TokenTiers[1].UpToInputTokens)
			require.Equal(t, 6.6*tc.want, *row.TokenTiers[0].InputPricePerMillion)
			require.Equal(t, .66*tc.want, *row.TokenTiers[0].ExplicitCacheReadPricePerMillion)
			require.Equal(t, 33*tc.want, *row.TokenTiers[0].ThinkingOutputPricePerMillion)
			data, err := json.Marshal(row)
			require.NoError(t, err)
			require.Contains(t, string(data), `"cache_read_price_per_million":0`)
			require.Contains(t, string(data), `"cache_write_price_per_million":0`)
			for _, field := range []string{"multiplier", "group", "source", "upstream", "account", "oidc"} {
				require.NotContains(t, string(data), field)
			}
		})
	}
}

func TestGatewayDisplayPriceChannelIntervalsAndAutomaticLongContext(t *testing.T) {
	ctx := context.Background()
	page := &ModelPricingPageService{}
	upper := 2000
	base := &ModelPricing{
		InputPricePerToken: 2e-6, OutputPricePerToken: 4e-6,
		InputPricePerTokenPriority: 6e-6, CacheCreationPricePerToken: 1e-6,
		CacheCreation12hPricePerToken: 2e-6, HasImageOutputPricing: true,
		HasImageInputPricing: true, ImageInputPricePerToken: 3e-6,
	}
	price := &ResolvedPricing{Source: PricingSourceChannel, Mode: BillingModeToken, BasePricing: base, Intervals: []PricingInterval{
		{MinTokens: 0, MaxTokens: &upper, InputPrice: testPtrFloat64(0)},
		{MinTokens: 5000, OutputPrice: testPtrFloat64(8e-6)},
	}}
	row, err := page.gatewayDisplayPrice(ctx, "public", "gpt-5.4", "/v1/chat/completions", nil, price, 3)
	require.NoError(t, err)
	require.Len(t, row.TokenTiers, 2)
	require.Equal(t, 2000, *row.TokenTiers[0].UpToInputTokens)
	require.Zero(t, *row.TokenTiers[0].InputPricePerMillion)
	require.Equal(t, 12.0, *row.TokenTiers[0].OutputPricePerMillion)
	require.Equal(t, 24.0, *row.TokenTiers[1].OutputPricePerMillion)
	require.Equal(t, 6.0, *row.InputPricePerMillion)
	require.Equal(t, 18.0, *row.PriorityInputPricePerMillion)
	require.Equal(t, 9.0, *row.ImageInputPricePerMillion)
	require.Zero(t, *row.ImageOutputPricePerMillion)
	price.Intervals = nil
	row, err = page.gatewayDisplayPrice(ctx, "public", "gpt-5.4", "/v1/responses", nil, price, 3)
	require.NoError(t, err)
	require.Len(t, row.TokenTiers, 1)
	long := row.TokenTiers[0]
	require.Equal(t, 272000, long.AboveInputTokens)
	require.Equal(t, 12.0, *long.InputPricePerMillion)
	require.Equal(t, 18.0, *long.OutputPricePerMillion)
	require.Equal(t, 12.0, *long.CacheWrite12hPricePerMillion)
	require.Equal(t, 36.0, *long.PriorityInputPricePerMillion)
	require.Equal(t, 9.0, *long.ImageInputPricePerMillion)
	require.Zero(t, base.LongContextInputThreshold)
}

func TestGatewayDisplayPriceMediaUnitsAndFreeRates(t *testing.T) {
	page := &ModelPricingPageService{}
	ctx := bc.WithExecution(context.Background(), &bc.Execution{Mode: "central"})
	amount := testPtrFloat64
	for _, tc := range []struct {
		path  string
		price ResolvedPricing
		want  string
	}{
		{"/v1/audio/speech", ResolvedPricing{Mode: BillingModeAudio, DefaultPriceConfigured: true, DefaultPerRequestPrice: .00154 / 70},
			`{"id":"alias","pricing_available":true,"billing_mode":"audio","price_unit":"character","unit_price":0.00154}`},
		{"/v1/audio/transcriptions", ResolvedPricing{Mode: BillingModeAudio, DefaultPriceConfigured: true},
			`{"id":"alias","pricing_available":true,"billing_mode":"audio","price_unit":"second","unit_price":0}`},
		{"/v1/audio/voices", ResolvedPricing{Mode: BillingModePerRequest, DefaultPriceConfigured: true, DefaultPerRequestPrice: .11 / 70},
			`{"id":"alias","pricing_available":true,"billing_mode":"per_request","price_unit":"request","unit_price":0.11}`},
		{"/v1/audio/speech", ResolvedPricing{Mode: BillingModeDuration, OutputAudioPricePerSecond: amount(0), InputAudioPricePerSecond: amount(10)},
			`{"id":"alias","pricing_available":true,"billing_mode":"duration","price_unit":"second","output_audio_price_per_second":0}`},
		{"/v1/videos/generations", ResolvedPricing{Mode: BillingModeVideo, RequestTiers: []PricingInterval{{TierLabel: "720P", PerRequestPrice: amount(.01)}}},
			`{"id":"alias","pricing_available":true,"billing_mode":"video","price_unit":"second","tiers":[{"label":"720P","unit_price":0.7}]}`},
		{"/v1/images/generations", ResolvedPricing{Mode: BillingModeImage, RequestTiers: []PricingInterval{{TierLabel: "1K", PerRequestPrice: amount(0)}, {TierLabel: "2K", PerRequestPrice: amount(.4)}}},
			`{"id":"alias","pricing_available":true,"billing_mode":"image","price_unit":"image","tiers":[{"label":"1K","unit_price":0},{"label":"2K","unit_price":28}]}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			row, err := page.gatewayDisplayPrice(ctx, "alias", "hidden", tc.path, nil, &tc.price, 70)
			require.NoError(t, err)
			data, err := json.Marshal(row)
			require.NoError(t, err)
			require.JSONEq(t, tc.want, string(data))
		})
	}
	group := &Group{ImagePrice1K: amount(0), ImagePrice2K: amount(.5), ImagePrice4K: amount(.7)}
	auto, err := page.gatewayDisplayPrice(ctx, "alias", "hidden", "/v1/images/generations", group, &ResolvedPricing{Mode: BillingModeToken}, 2)
	require.NoError(t, err)
	require.True(t, auto.PricingAvailable)
	require.Equal(t, BillingModeImage, auto.BillingMode)
	require.Len(t, auto.Tiers, 3)
	require.Equal(t, "1K", auto.Tiers[0].Label)
	require.Zero(t, auto.Tiers[0].UnitPrice)
	require.Equal(t, 1.4, auto.Tiers[2].UnitPrice)
}

func TestGatewayDisplayPriceMissingAndInvalid(t *testing.T) {
	page := &ModelPricingPageService{}
	ctx := context.Background()
	for _, price := range []*ResolvedPricing{nil, {Mode: BillingModeToken}, {Mode: BillingModeVideo}, {Mode: BillingModeAudio, PriceUnit: "second", DefaultPriceConfigured: true}, {Mode: BillingModeDuration, InputAudioPricePerSecond: testPtrFloat64(2)}} {
		row, err := page.gatewayDisplayPrice(ctx, "x", "x", "/v1/audio/speech", nil, price, 1)
		require.NoError(t, err)
		require.False(t, row.PricingAvailable)
	}
	_, err := page.gatewayDisplayPrice(ctx, "x", "x", "/v1/chat/completions", nil, &ResolvedPricing{Error: errors.New("storage")}, 1)
	require.Error(t, err)
	_, err = page.gatewayDisplayPrice(ctx, "x", "x", "/v1/chat/completions", nil, &ResolvedPricing{BasePricing: &ModelPricing{}}, math.NaN())
	require.Error(t, err)
	free, err := page.gatewayDisplayPrice(ctx, "x", "x", "/v1/chat/completions", nil, &ResolvedPricing{BasePricing: &ModelPricing{InputPricePerToken: 3}}, 0)
	require.NoError(t, err)
	require.True(t, free.PricingAvailable)
	data, err := json.Marshal(free)
	require.NoError(t, err)
	require.Contains(t, string(data), `"input_price_per_million":0`)
	require.Contains(t, string(data), `"output_price_per_million":0`)
}
