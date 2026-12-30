//go:build unit

package service

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAdminVideoIOPriceValidation(t *testing.T) {
	base := AdminModelResolutionPrice{Resolution: "720P", InputUnitPrice: testPtrFloat64(0), UnitPrice: testPtrFloat64(0)}
	price := func(tier AdminModelResolutionPrice) *AdminModelPrice {
		return &AdminModelPrice{BillingMode: BillingModeVideo, PriceUnit: mediaUnitVideoIOSecond, ResolutionPrices: []AdminModelResolutionPrice{tier}}
	}
	for _, id := range []string{"happywan", "happywan-prime", "wan3.0-video"} {
		require.NoError(t, validateAdminModelPrice(id, price(base)))
	}
	for _, id := range []string{"happywan-prime-us", "wan2.7-t2v", "alias", "wan3.0-video-prime"} {
		require.ErrorIs(t, validateAdminModelPrice(id, price(base)), ErrAdminModelPolicyInvalid)
	}
	for _, tc := range []struct {
		name   string
		model  string
		change func(*AdminModelPrice, *AdminModelResolutionPrice)
	}{
		{"no tiers", "happywan", func(p *AdminModelPrice, _ *AdminModelResolutionPrice) { p.ResolutionPrices = nil }},
		{"default", "happywan", func(p *AdminModelPrice, _ *AdminModelResolutionPrice) { p.UnitPrice = testPtrFloat64(0) }},
		{"output only unit", "happywan", func(p *AdminModelPrice, _ *AdminModelResolutionPrice) { p.PriceUnit = "second" }},
		{"image", "happywan", func(p *AdminModelPrice, r *AdminModelResolutionPrice) {
			p.BillingMode, p.PriceUnit, p.UnitPrice, r.Resolution = BillingModeImage, "image", testPtrFloat64(1), "1K"
		}},
		{"unsupported resolution", "happywan", func(_ *AdminModelPrice, r *AdminModelResolutionPrice) { r.Resolution = "2K" }},
		{"base 4K", "happywan", func(_ *AdminModelPrice, r *AdminModelResolutionPrice) {
			r.Resolution, r.HDRUnitPrice = "4K", testPtrFloat64(2)
		}},
		{"no input", "wan3.0-video", func(_ *AdminModelPrice, r *AdminModelResolutionPrice) { r.InputUnitPrice = nil }},
		{"no output", "wan3.0-video", func(_ *AdminModelPrice, r *AdminModelResolutionPrice) { r.UnitPrice = nil }},
		{"unexpected HDR", "happywan-prime", func(_ *AdminModelPrice, r *AdminModelResolutionPrice) { r.HDRUnitPrice = testPtrFloat64(1) }},
		{"no HDR", "happywan-prime", func(_ *AdminModelPrice, r *AdminModelResolutionPrice) { r.Resolution = "4K" }},
		{"unexpected fallback", "wan3.0-video", func(_ *AdminModelPrice, r *AdminModelResolutionPrice) { r.FallbackUnitPrice = testPtrFloat64(0) }},
		{"negative input", "happywan", func(_ *AdminModelPrice, r *AdminModelResolutionPrice) { r.InputUnitPrice = testPtrFloat64(-1) }},
		{"infinite HDR", "happywan-prime", func(_ *AdminModelPrice, r *AdminModelResolutionPrice) {
			r.Resolution, r.HDRUnitPrice = "4K", testPtrFloat64(math.Inf(1))
		}},
		{"NaN fallback", "wan3.0-video-prime", func(_ *AdminModelPrice, r *AdminModelResolutionPrice) {
			r.FallbackUnitPrice = testPtrFloat64(math.NaN())
		}},
		{"expensive fallback", "wan3.0-video-prime", func(_ *AdminModelPrice, r *AdminModelResolutionPrice) { r.FallbackUnitPrice = testPtrFloat64(1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := price(base)
			tc.change(p, &p.ResolutionPrices[0])
			require.ErrorIs(t, validateAdminModelPrice(tc.model, p), ErrAdminModelPolicyInvalid)
		})
	}
}

func TestAdminVideoIOPriceRuntimeAndDisplay(t *testing.T) {
	candidate := routingTestCandidate(2, PlatformDashScope, "happywan-prime", "wan3.0-video-prime")
	candidate.Accounts[0].Credentials["base_url"] = "https://workspace.cn-beijing.maas.aliyuncs.com"
	page, key, _ := gatewayPriceFixture(t, candidate)
	ctx := WithGatewayModelGroups(context.Background(), []*Group{candidate.Group})
	for _, tc := range []struct {
		id      string
		tier    AdminModelResolutionPrice
		display string
	}{
		{"happywan-prime",
			AdminModelResolutionPrice{Resolution: " 4k ", InputUnitPrice: testPtrFloat64(21.78), UnitPrice: testPtrFloat64(36.3), HDRUnitPrice: testPtrFloat64(41.8)},
			`{"label":"4K","input_unit_price":10.89,"unit_price":18.15,"hdr_unit_price":20.9}`},
		{"wan3.0-video-prime",
			AdminModelResolutionPrice{Resolution: "720P", InputUnitPrice: testPtrFloat64(9.9), UnitPrice: testPtrFloat64(9.9), FallbackUnitPrice: testPtrFloat64(6.6)},
			`{"label":"720P","input_unit_price":4.95,"unit_price":4.95,"fallback_unit_price":3.3}`},
	} {
		t.Run(tc.id, func(t *testing.T) {
			saveAdminVideoPrice(t, page.modelPolicies, tc.id, &AdminModelPrice{
				Currency: "credits", BillingMode: BillingModeVideo, PriceUnit: mediaUnitVideoIOSecond,
				ResolutionPrices: []AdminModelResolutionPrice{tc.tier},
			})
			// The fixture converts at 70 credits/base unit, with a user rate of 0.5.
			pricingCtx := context.WithValue(ctx, oidcBillingMultiplierContextKey{}, 70.0)
			resolved := page.resolver.Resolve(pricingCtx, PricingInput{Model: tc.id})
			require.NoError(t, resolved.Error)
			require.Equal(t, mediaUnitVideoIOSecond, resolved.PriceUnit)
			require.False(t, resolved.DefaultPriceConfigured)
			require.Len(t, resolved.RequestTiers, 1)
			require.InDelta(t, *tc.tier.InputUnitPrice/70, *resolved.RequestTiers[0].InputUnitPrice, 1e-12)
			raw, err := json.Marshal(resolved)
			require.NoError(t, err)
			var frozen ResolvedPricing
			require.NoError(t, json.Unmarshal(raw, &frozen))
			require.Equal(t, resolved.RequestTiers, frozen.RequestTiers)

			result, err := page.ListGatewayPricing(ctx, key, []string{tc.id})
			require.NoError(t, err)
			require.Len(t, result.Items, 1)
			item := result.Items[0]
			require.True(t, item.PricingAvailable)
			require.Equal(t, mediaUnitVideoIOSecond, item.PriceUnit)
			require.Nil(t, item.UnitPrice)
			require.Len(t, item.Tiers, 1)
			raw, err = json.Marshal(item.Tiers[0])
			require.NoError(t, err)
			require.JSONEq(t, tc.display, string(raw))

			row := page.resolveModelPricing(pricingCtx, 2, tc.id, 35)
			require.NoError(t, row.Error)
			require.Equal(t, item.PriceUnit, row.PriceUnit)
			require.Len(t, row.Tiers, 1)
			require.InDelta(t, item.Tiers[0].UnitPrice, row.Tiers[0].UnitPrice, 1e-12)
			for _, pair := range [][2]*float64{
				{item.Tiers[0].InputUnitPrice, row.Tiers[0].InputUnitPrice},
				{item.Tiers[0].HDRUnitPrice, row.Tiers[0].HDRUnitPrice},
				{item.Tiers[0].FallbackUnitPrice, row.Tiers[0].FallbackUnitPrice},
			} {
				if pair[0] == nil {
					require.Nil(t, pair[1])
				} else {
					require.NotNil(t, pair[1])
					require.InDelta(t, *pair[0], *pair[1], 1e-12)
				}
			}
		})
	}
}
