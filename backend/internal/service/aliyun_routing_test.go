package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAliyunRoutingUsesProtocolAndModelForSharedGroup(t *testing.T) {
	mixed := routingTestCandidate(12, PlatformOpenAI, "glm-5.4", "qwen-flash", "qwen-image-3.0")
	mixed.Group.Platform = PlatformAll
	mixed.Accounts[0].Credentials["base_url"] = happyWanWorkspace + "/compatible-mode/v1"
	native := routingTestCandidate(13, PlatformDashScope)
	native.Accounts[0].Credentials = map[string]any{"base_url": happyWanWorkspace + "/api/v1"}
	mixed.Accounts = append(mixed.Accounts, native.Accounts...)
	s := &APIKeyService{groupRepo: &gatewayRoutingGroupsStub{candidates: []GatewayRoutingCandidate{mixed}}}
	for _, tc := range []struct{ path, model, platform string }{
		{"chat/completions", "glm-5.4", PlatformOpenAI},
		{"chat/completions", "qwen-flash", PlatformOpenAI},
		{"chat/completions", "qwen4-max", PlatformDashScope},
		{"images/generations", "qwen-image-3.0", PlatformOpenAI},
		{"images/generations", "wan2.7-image", PlatformDashScope},
		{"videos/generations", "happywan", PlatformDashScope},
		{"audio/transcriptions", "qwen3-asr-flash", PlatformDashScope},
		{"audio/speech", "cosyvoice-v3-plus", PlatformDashScope},
		{"images/generations", "qwen4-max", ""},
		{"chat/completions", "wan2.7-image", ""},
		{"chat/completions", "qwen3-asr-flash", ""},
		{"chat/completions", "gpt-5.5", ""},
		{"responses", "qwen4-max", ""},
		{"images/edits", "wan2.7-image", ""},
	} {
		t.Run(tc.path+"/"+tc.model, func(t *testing.T) {
			ctx := context.Background()
			key, _, err := s.ResolveGatewayGroup(ctx, routingTestKey(), GatewayGroupRequest{Path: "/v1/" + tc.path, Model: tc.model})
			if tc.platform == "" {
				require.ErrorIs(t, err, ErrGatewayRouteUnavailable)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.platform, key.Group.Platform)
			pricePlatform, err := gatewayModelPlatform(ctx, mixed.Group, mixed.Accounts, tc.model, nil)
			require.NoError(t, err)
			require.Equal(t, tc.platform, pricePlatform)
		})
	}
	require.Equal(t, PlatformAll, mixed.Group.Platform)
}

func TestAliyunDashScopeAliasesAreBoundToNativeEndpoints(t *testing.T) {
	account := &Account{Platform: PlatformDashScope, Type: AccountTypeAPIKey, Credentials: map[string]any{
		"base_url": "https://dashscope.aliyuncs.com/api/v1",
		"model_mapping": map[string]any{
			"copy": "qwen-max", "poster": "wan2.7-image", "pro": "qwen-image-3.0-pro",
			"wrong": "glm-5.4", "movie": "happywan", "clip": "wan3.0-video",
		},
	}}
	require.ElementsMatch(t, []string{"copy", "poster", "clip"}, gatewayAccountModelIDs(account))
	require.NotContains(t, gatewayAccountModelIDs(&Account{Platform: PlatformDashScope, Type: AccountTypeAPIKey}), "wan3.0-video")
	require.True(t, account.SupportsDashScopeRequest("/chat/completions", "copy"))
	require.True(t, account.SupportsDashScopeRequest("/v1/images/generations", "poster"))
	require.False(t, account.SupportsDashScopeRequest("/v1/chat/completions", "qwen-max"))
	require.False(t, account.SupportsDashScopeRequest("/v1/images/generations", "copy"))
	require.False(t, account.SupportsDashScopeRequest("/v1/images/generations", "pro"))
	require.Equal(t, "qwen-max", resolveOpenAIForwardModel(account, "public", "copy"))
	account.Credentials["base_url"] = happyWanWorkspace
	require.ElementsMatch(t, []string{"copy", "poster", "pro", "movie", "clip"}, gatewayAccountModelIDs(account))
	require.True(t, account.SupportsDashScopeRequest("/v1/images/generations", "pro"))
}

func TestDashScopeSchedulerPrefiltersNativeAliases(t *testing.T) {
	gateway := &GatewayService{}
	open := &Account{Type: AccountTypeAPIKey, Platform: PlatformDashScope}
	whitelist := &Account{Type: AccountTypeAPIKey, Platform: PlatformDashScope, Credentials: map[string]any{
		"model_mapping": map[string]any{"poster": "wan2.7-image", "copy": "qwen-plus"},
	}}
	for path, name := range map[string]string{"/v1/chat/completions": "copy", "/v1/images/generations": "poster"} {
		ctx := WithDashScopeRequestPath(context.Background(), path)
		require.False(t, gateway.isModelSupportedByAccountWithContext(ctx, open, name))
		require.True(t, gateway.isModelSupportedByAccountWithContext(ctx, whitelist, name))
	}
	require.True(t, gateway.isModelSupportedByAccountWithContext(context.Background(), open, "qwen3-asr-flash"))
}
