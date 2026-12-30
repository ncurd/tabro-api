//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

type priceUserRates map[int64]map[int64]float64

func (r priceUserRates) GetModelPricingGroups(context.Context, int64) ([]Group, error) {
	panic("gateway must not enumerate console groups")
}

func (r priceUserRates) GetUserGroupRates(_ context.Context, userID int64) (map[int64]float64, error) {
	return r[userID], nil
}

func gatewayPriceFixture(t *testing.T, candidates ...GatewayRoutingCandidate) (*ModelPricingPageService, *APIKey, *adminPolicySettings) {
	t.Helper()
	policies, db := newAdminPolicyFixture()
	resolver := NewModelPricingResolver(nil, policies.billing)
	resolver.SetAdminModelPolicies(policies)
	accounts := modelPricingAccountsStub{byGroup: map[int64][]Account{}}
	for _, candidate := range candidates {
		accounts.byGroup[candidate.Group.ID] = candidate.Accounts
	}
	key := routingTestKey()
	page := NewModelPricingPageService(priceUserRates{key.UserID: {1: 1.5, 2: 0.5}}, accounts, resolver, &modelPricingPolicyStub{policy: OIDCBillingPolicy{Enabled: true, RateMultiplier: 70}})
	page.SetAdminModelPolicies(policies)
	for _, model := range []string{"qwen4-max", "MiniMax/MiniMax-M4", "hidden", "disabled"} {
		on := model != "disabled"
		_, err := policies.Update(context.Background(), AdminModelPolicyUpdate{
			Model: model, Enabled: &on, Pricing: &AdminModelPrice{Currency: "credits", BillingMode: BillingModeToken, PriceUnit: "million_tokens", InputPricePerMillion: testPtrFloat64(110), OutputPricePerMillion: testPtrFloat64(330)},
		})
		require.NoError(t, err)
	}
	return page, key, db
}

func TestGatewayPricingUsesCallerAndInvocationRoute(t *testing.T) {
	one := routingTestCandidate(1, PlatformOpenAI, "qwen4-max", "disabled")
	two := routingTestCandidate(2, PlatformOpenAI, "qwen4-max", "MiniMax/MiniMax-M4")
	two.Group.Platform = PlatformAll
	other := routingTestCandidate(3, PlatformOpenAI, "hidden")
	page, key, store := gatewayPriceFixture(t, one, two, other)
	ctx := WithGatewayModelGroups(context.Background(), []*Group{one.Group, two.Group})
	prices, err := page.ListGatewayPricing(ctx, key, nil)
	require.NoError(t, err)
	require.Equal(t, 1, store.batchReads)
	require.Equal(t, "user", prices.Scope)
	require.Equal(t, "credits", prices.Currency)
	require.Len(t, prices.Items, 2)
	byModel := map[string]GatewayModelPrice{}
	for _, item := range prices.Items {
		require.True(t, item.PricingAvailable)
		byModel[item.ID] = item
	}
	require.Equal(t, 165.0, *byModel["qwen4-max"].InputPricePerMillion)
	require.Equal(t, 55.0, *byModel["MiniMax/MiniMax-M4"].InputPricePerMillion)
	require.Equal(t, 165.0, *byModel["MiniMax/MiniMax-M4"].OutputPricePerMillion)
	require.NotContains(t, byModel, "hidden")
	require.NotContains(t, byModel, "disabled")
	require.Equal(t, PlatformAll, two.Group.Platform)
	// A different session with the same allowed groups has no personal
	// override. No bulk result can be reused across the two subjects.
	second := routingTestKey()
	second.UserID, second.User.ID = 27, 27
	request := []string{"minimax/minimax-m4", "MiniMax/MiniMax-M4", "hidden", "disabled", "unknown"}
	prices, err = page.ListGatewayPricing(ctx, second, request)
	require.NoError(t, err)
	require.Len(t, prices.Items, 1)
	require.Equal(t, 220.0, *prices.Items[0].InputPricePerMillion)
	prices, err = page.ListGatewayPricing(WithGatewayModelGroups(ctx, nil), key, nil)
	require.NoError(t, err)
	require.NotNil(t, prices.Items)
	require.Empty(t, prices.Items)
	_, err = page.ListGatewayPricing(context.Background(), key, nil)
	require.ErrorIs(t, err, ErrGatewayRouteUnavailable)
}

func TestGatewayPricingChannelAliasAndUserRate(t *testing.T) {
	candidate := routingTestCandidate(1, PlatformOpenAI, "my-model", "restricted")
	page, key, _ := gatewayPriceFixture(t, candidate)
	key.Group, key.GroupID, key.GroupScope = candidate.Group, &candidate.Group.ID, APIKeyGroupScopeSingle
	repo := &mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) {
			return []Channel{{ID: 1, Name: "private", Status: StatusActive, GroupIDs: []int64{1}, RestrictModels: true,
				BillingModelSource: BillingModelSourceChannelMapped,
				ModelMapping:       map[string]map[string]string{PlatformOpenAI: {"my-model": "qwen4-max"}},
				ModelPricing:       []ChannelModelPricing{{Platform: PlatformOpenAI, Models: []string{"qwen4-max"}, BillingMode: BillingModeToken, InputPrice: testPtrFloat64(2e-6), OutputPrice: testPtrFloat64(4e-6)}},
			}}, nil
		},
		getGroupPlatformsFn: func(context.Context, []int64) (map[int64]string, error) {
			return map[int64]string{1: PlatformOpenAI}, nil
		},
	}
	page.resolver.(*ModelPricingResolver).channelService = NewChannelService(repo, nil)
	result, err := page.ListGatewayPricing(context.Background(), key, nil)
	require.NoError(t, err)
	require.Len(t, result.Items, 1)
	item := result.Items[0]
	require.Equal(t, "my-model", item.ID)
	require.Equal(t, 210.0, *item.InputPricePerMillion)
	require.Equal(t, 420.0, *item.OutputPricePerMillion)
	raw, err := json.Marshal(result)
	require.NoError(t, err)
	for _, secret := range []string{"qwen4-max", "multiplier", "private", "group", "oidc", "source", "restricted"} {
		require.NotContains(t, string(raw), secret)
	}
	page.billingPolicy = &modelPricingPolicyStub{}
	result, err = page.ListGatewayPricing(context.Background(), key, nil)
	require.NoError(t, err)
	require.False(t, result.Items[0].PricingAvailable)
	require.Nil(t, result.Items[0].InputPricePerMillion)
}

func TestGatewayPricingMediaAndDisabledConversion(t *testing.T) {
	candidate := routingTestCandidate(2, PlatformDashScope, "wan2.7-t2v", "qwen-audio-3.1-tts-plus")
	page, key, _ := gatewayPriceFixture(t, candidate)
	page.billingPolicy = &modelPricingPolicyStub{}
	ctx := WithGatewayModelGroups(context.Background(), []*Group{candidate.Group})
	on := true
	for model, price := range map[string]*AdminModelPrice{
		"wan2.7-t2v":              {Currency: "credits", BillingMode: BillingModeVideo, PriceUnit: "second", ResolutionPrices: []AdminModelResolutionPrice{{Resolution: "720P", UnitPrice: testPtrFloat64(6.6)}}},
		"qwen-audio-3.1-tts-plus": {Currency: "credits", BillingMode: BillingModeAudio, PriceUnit: "character", UnitPrice: testPtrFloat64(.00154)},
	} {
		_, err := page.modelPolicies.Update(ctx, AdminModelPolicyUpdate{Model: model, Enabled: &on, Pricing: price})
		require.NoError(t, err)
	}
	result, err := page.ListGatewayPricing(ctx, key, nil)
	require.NoError(t, err)
	require.Len(t, result.Items, 2)
	require.Equal(t, "character", result.Items[0].PriceUnit)
	require.Equal(t, .00077, *result.Items[0].UnitPrice)
	require.Equal(t, 3.3, result.Items[1].Tiers[0].UnitPrice)
}

func TestGatewayPricingFailsClosed(t *testing.T) {
	candidate := routingTestCandidate(1, PlatformOpenAI, "qwen4-max")
	page, key, store := gatewayPriceFixture(t, candidate)
	ctx := WithGatewayModelGroups(context.Background(), []*Group{candidate.Group})
	for _, models := range [][]string{{""}, {"bad id"}, {"x*"}, {"?"}, {string([]byte{255})}, make([]string, 101)} {
		_, err := page.ListGatewayPricing(ctx, key, models)
		require.ErrorIs(t, err, ErrAdminModelPolicyInvalid)
	}
	_, err := page.ListGatewayPricing(ctx, nil, nil)
	require.ErrorIs(t, err, ErrGroupNotAllowed)
	store.fail = errors.New("db down")
	_, err = page.ListGatewayPricing(ctx, key, nil)
	require.Error(t, err)
	store.fail = nil
	page.groupProvider = priceUserRates{key.UserID: {1: math.NaN()}}
	_, err = page.ListGatewayPricing(ctx, key, nil)
	require.Error(t, err)
	page.groupProvider = priceUserRates{key.UserID: {1: 0}}
	result, err := page.ListGatewayPricing(ctx, key, nil)
	require.NoError(t, err)
	require.True(t, result.Items[0].PricingAvailable)
	require.Zero(t, *result.Items[0].InputPricePerMillion)
	page.billingPolicy = &modelPricingPolicyStub{err: errors.New("policy unavailable")}
	_, err = page.ListGatewayPricing(ctx, key, nil)
	require.Error(t, err)
}
