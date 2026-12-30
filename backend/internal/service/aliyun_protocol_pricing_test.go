//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDashScopeGatewayPricingUsesNativeChatAndImagePaths(t *testing.T) {
	candidate := routingTestCandidate(2, PlatformDashScope, "qwen4-max", "qwen-image-3.0-pro", "qwen3-tts-flash", "wan2.7-t2v")
	candidate.Accounts[0].Credentials["base_url"] = dashScopeImageWorkspace + "/api/v1"
	page, key, _ := gatewayPriceFixture(t, candidate)
	ctx := WithGatewayModelGroups(context.Background(), []*Group{candidate.Group})
	on := true
	_, err := page.modelPolicies.Update(ctx, AdminModelPolicyUpdate{
		Model: "qwen-image-3.0-pro", Enabled: &on,
		Pricing: &AdminModelPrice{Currency: "credits", BillingMode: BillingModeImage, PriceUnit: "image",
			ResolutionPrices: []AdminModelResolutionPrice{
				{Resolution: "1K", UnitPrice: testPtrFloat64(2.75)},
				{Resolution: "2K", UnitPrice: testPtrFloat64(5.5)},
			}},
	})
	require.NoError(t, err)
	routes, err := page.gatewayPriceRoutes(ctx, key, nil, nil)
	require.NoError(t, err)
	paths := make(map[string]string)
	for _, r := range routes {
		paths[r.id] = r.path
	}
	require.Equal(t, map[string]string{
		"qwen4-max":          "/v1/chat/completions",
		"qwen-image-3.0-pro": "/v1/images/generations",
		"qwen3-tts-flash":    "/v1/audio/speech",
		"wan2.7-t2v":         "/v1/videos/generations",
	}, paths)

	for _, scoped := range []bool{true, false} {
		query := ctx
		if !scoped {
			query = context.Background()
			key.Group, key.GroupID, key.GroupScope = candidate.Group, &candidate.Group.ID, APIKeyGroupScopeSingle
		}
		result, err := page.ListGatewayPricing(query, key, []string{"qwen4-max", "qwen-image-3.0-pro"})
		require.NoError(t, err)
		require.Len(t, result.Items, 2)
		image, chat := result.Items[0], result.Items[1]
		require.True(t, image.PricingAvailable)
		require.Equal(t, "image", image.PriceUnit)
		require.Len(t, image.Tiers, 2)
		require.Equal(t, 1.375, image.Tiers[0].UnitPrice)
		require.Equal(t, 2.75, image.Tiers[1].UnitPrice)
		require.True(t, chat.PricingAvailable)
		require.Equal(t, "million_tokens", chat.PriceUnit)
		require.Equal(t, 55.0, *chat.InputPricePerMillion)
		require.Equal(t, 165.0, *chat.OutputPricePerMillion)
	}
}

func TestDashScopePricePageUsesEligibleAccountCatalogues(t *testing.T) {
	candidate := routingTestCandidate(1, PlatformDashScope)
	limited := routingTestCandidate(2, PlatformDashScope).Accounts[0]
	limited.Credentials = map[string]any{"base_url": dashScopeImageWorkspace, "model_mapping": map[string]any{
		"portrait": "qwen-image-3.0-pro", "native-chat": "qwen-plus", "unsupported": "MiniMax/MiniMax-M4",
	}}
	unavailable := routingTestCandidate(3, PlatformDashScope, "hidden").Accounts[0]
	unavailable.Schedulable = false
	other := routingTestCandidate(4, PlatformOpenAI, "other-platform").Accounts[0]
	candidate.Accounts = append(candidate.Accounts, limited, unavailable, other)
	page, key, _ := gatewayPriceFixture(t, candidate)
	page.groupProvider = modelPricingGroupsStub{groups: []Group{*candidate.Group}}
	result, err := page.ListAvailablePricing(context.Background(), key.UserID)
	require.NoError(t, err)
	require.Len(t, result.Groups, 1)
	ids := availableModelIDs(result.Groups[0].Models)
	for _, model := range []string{"qwen4-max", "z-image-turbo", "wan2.7-image", "qwen3-tts-flash", "wan2.7-t2v", "portrait", "native-chat"} {
		require.Contains(t, ids, model)
	}
	for _, model := range []string{"qwen-image-3.0-pro", "happywan", "unsupported", "MiniMax/MiniMax-M4", "other-platform", "hidden"} {
		require.NotContains(t, ids, model)
	}
	chat, ok := availableModelByID(result.Groups[0].Models, "qwen4-max")
	require.True(t, ok)
	require.True(t, chat.PricingAvailable)
	require.InDelta(t, 110.0, chat.InputPricePerMillion, 1e-10)
}

func TestAliyunCompatiblePricePageIncludesEachAccountCatalogue(t *testing.T) {
	candidate := routingTestCandidate(1, PlatformOpenAI)
	candidate.Accounts[0].Credentials = map[string]any{"base_url": "https://dashscope.aliyuncs.com/compatible-mode/v1"}
	limited := routingTestCandidate(2, PlatformOpenAI, "image-alias").Accounts[0]
	limited.Credentials["base_url"] = qwenImagesWorkspaceURL
	limited.Credentials["model_mapping"] = map[string]any{"image-alias": "qwen-image-3.0"}
	candidate.Accounts = append(candidate.Accounts, limited)
	page, _, _ := gatewayPriceFixture(t, candidate)
	ids := page.availableModelIDsForGroup(context.Background(), *candidate.Group)
	require.Contains(t, ids, "qwen4-max")
	require.Contains(t, ids, "MiniMax/MiniMax-M4")
	require.Contains(t, ids, "image-alias")
	require.NotContains(t, ids, "qwen-image-3.0")
	require.NotContains(t, ids, "wan2.7-t2v")
}

func TestDashScopePricePageAndGatewayFollowChannelAliasesAndRestrictions(t *testing.T) {
	candidate := routingTestCandidate(1, PlatformDashScope, "chat-alias", "qwen4-max", "restricted", "invalid-alias")
	page, key, _ := gatewayPriceFixture(t, candidate)
	page.groupProvider = modelPricingGroupsStub{groups: []Group{*candidate.Group}}
	page.resolver.(*ModelPricingResolver).channelService = NewChannelService(&mockChannelRepository{
		listAllFn: func(context.Context) ([]Channel, error) {
			return []Channel{{
				ID: 91, Name: "test", Status: StatusActive, GroupIDs: []int64{1}, RestrictModels: true,
				BillingModelSource: BillingModelSourceChannelMapped,
				ModelMapping:       map[string]map[string]string{PlatformDashScope: {"chat-alias": "qwen4-max", "invalid-alias": "qwen-image-3.0-pro"}},
				ModelPricing: []ChannelModelPricing{
					{Platform: PlatformDashScope, Models: []string{"qwen4-max"}, BillingMode: BillingModeToken, InputPrice: testPtrFloat64(2e-6), OutputPrice: testPtrFloat64(4e-6)},
					{Platform: PlatformDashScope, Models: []string{"qwen-image-3.0-pro"}, BillingMode: BillingModeImage, PerRequestPrice: testPtrFloat64(.5)},
				},
			}}, nil
		},
		getGroupPlatformsFn: func(context.Context, []int64) (map[int64]string, error) {
			return map[int64]string{1: PlatformDashScope}, nil
		},
	}, nil)
	key.Group, key.GroupID, key.GroupScope = candidate.Group, &candidate.Group.ID, APIKeyGroupScopeSingle
	ctx := context.Background()
	actual, err := page.ListAvailablePricing(ctx, key.UserID)
	require.NoError(t, err)
	require.Len(t, actual.Groups, 1)
	require.Equal(t, []string{"chat-alias", "qwen4-max"}, availableModelIDs(actual.Groups[0].Models))
	gateway, err := page.ListGatewayPricing(ctx, key, nil)
	require.NoError(t, err)
	require.Len(t, gateway.Items, 2)
	for i, item := range gateway.Items {
		model := actual.Groups[0].Models[i]
		require.Equal(t, model.ID, item.ID)
		require.True(t, item.PricingAvailable)
		require.True(t, model.PricingAvailable)
		require.Equal(t, 140.0, *item.InputPricePerMillion)
		require.InDelta(t, *item.InputPricePerMillion, model.InputPricePerMillion, 1e-10)
	}
}
