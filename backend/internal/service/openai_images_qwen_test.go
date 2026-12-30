//go:build unit

package service

import (
	"context"
	"fmt"
	"testing"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const qwenImagesWorkspaceURL = "https://workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"

func TestQwenImageWorkspaceCatalogAndPricesFollowEndpointAndMappings(t *testing.T) {
	a := Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": qwenImagesWorkspaceURL}}
	images := []string{"qwen-image-3.0-pro", "qwen-image-3.0", "qwen-image-2.1-pro", "qwen-image-2.1-turbo"}
	pricing := ModelPricingPageService{accountProvider: modelPricingAccountsStub{byGroup: map[int64][]Account{1: {a}}}}
	group := Group{ID: 1, Platform: PlatformOpenAI}
	require.Subset(t, gatewayAccountModelIDs(&a), images)
	require.Subset(t, pricing.availableModelIDsForGroup(context.Background(), group), images)
	for _, base := range []string{"https://dashscope.aliyuncs.com/compatible-mode/v1", "https://workspace.cn-beijing.maas.aliyuncs.com.example.org/compatible-mode/v1", "https://workspace.cn-beijing.maas.aliyuncs.com/api/v1"} {
		a.Credentials["base_url"] = base
		require.NotContains(t, gatewayAccountModelIDs(&a), images[0])
	}
	a.Credentials["base_url"] = qwenImagesWorkspaceURL
	a.Credentials["model_mapping"] = map[string]any{"private-image": "qwen-image-3.0"}
	require.Equal(t, []string{"private-image"}, gatewayAccountModelIDs(&a))
	require.Equal(t, []string{"private-image"}, pricing.availableModelIDsForGroup(context.Background(), group))
}

func TestQwenImageForwardUsesActualOutputTierAndCount(t *testing.T) {
	for _, tc := range []struct {
		model, usage, tier string
	}{
		{"qwen-image-3.0-pro", `{"output_image_count":1,"output_image_type":"qima_output_2k"}`, "2K"},
		{"qwen-image-3.0", `{"output_image_count":1,"output_image_type":"qima_output_1k"}`, "1K"},
		{"qwen-image-3.0-pro", `{"output_image_count":1,"output_width":1500,"output_height":1500}`, "1K"},
		{"qwen-image-3.0-pro", `{"output_image_count":1,"output_width":1501,"output_height":1500}`, "2K"},
		{"qwen-image-2.1-pro", `{"image_count":1,"width":2048,"height":2048}`, "2K"},
		{"qwen-image-2.1-turbo", `{"image_count":1,"width":1024,"height":1024}`, "1K"},
	} {
		body := []byte(fmt.Sprintf(`{"model":%q,"prompt":"a cat","n":2,"size":"auto"}`, tc.model))
		response := fmt.Sprintf(`{"data":[{"url":"https://example.com/cat.png"}],"usage":%s}`, tc.usage)
		svc, upstream, c, rec, account := mappedImagesTestContext(t, body, AccountTypeAPIKey, response)
		account.Credentials["base_url"] = qwenImagesWorkspaceURL
		result, err := svc.ForwardImagesGenerations(context.Background(), c, account, body)
		require.NoError(t, err)
		require.Equal(t, qwenImagesWorkspaceURL+"/images/generations", upstream.lastReq.URL.String())
		require.JSONEq(t, string(body), string(upstream.lastBody))
		require.JSONEq(t, response, rec.Body.String())
		require.Equal(t, tc.tier, result.ImageSize)
		require.Equal(t, 1, result.ImageCount)
	}
}

func TestQwenImageRejectsUnsupportedRequestsAndIncompleteMeters(t *testing.T) {
	for _, fields := range []string{`"n":7`, `"n":1.5`, `"stream":true`, `"image":"https://example.com/source.jpg"`} {
		body := []byte(fmt.Sprintf(`{"model":"my-image","prompt":"draw",%s}`, fields))
		svc, upstream, c, _, account := mappedImagesTestContext(t, body, AccountTypeAPIKey, "")
		account.Credentials["base_url"] = qwenImagesWorkspaceURL
		account.Credentials["model_mapping"] = map[string]any{"my-image": "qwen-image-3.0-pro"}
		_, err := svc.ForwardImagesGenerations(context.Background(), c, account, body)
		var invalid *OpenAIImageRequestError
		require.ErrorAs(t, err, &invalid)
		require.Nil(t, upstream.lastReq)
	}
	require.NoError(t, validateAliyunImageRequest("qwen-image-2.1-pro", []byte(`{"prompt":"edit","image":"https://example.com/source.jpg"}`)))
	for _, response := range []string{`{"data":[]}`, `{"data":[{"url":"https://example.com/cat.png"}]}`, `{"data":[{"b64_json":"Y2F0"}],"usage":{"output_image_count":2,"output_image_type":"qima_output_1k"}}`} {
		_, _, err := aliyunImageUsage("qwen-image-3.0-pro", []byte(response))
		require.Error(t, err)
	}
}

func TestQwenImageUsageUsesExplicitPriceAndGroupRate(t *testing.T) {
	model := "qwen-image-3.0"
	result := &OpenAIForwardResult{RequestID: "qwen-image-render", Model: model, ImageCount: 2, ImageSize: "2K"}
	svc, input, logs, users := image26RecordFixture(t, result)
	pricer, _ := noChannelCreditPricer()
	svc.resolver = pricer.gateway.resolver
	policies, _ := newAdminPolicyFixture()
	svc.resolver.SetAdminModelPolicies(policies)
	require.Error(t, svc.RecordUsage(context.Background(), input))
	enabled := true
	_, err := policies.Update(context.Background(), AdminModelPolicyUpdate{Model: model, Enabled: &enabled, Pricing: &AdminModelPrice{
		BillingMode: BillingModeImage, PriceUnit: "image", UnitPrice: mediaPricePtr(1.98),
	}})
	require.NoError(t, err)
	require.NoError(t, svc.RecordUsage(context.Background(), input))
	require.InDelta(t, 3.96, logs.lastLog.TotalCost, 1e-10)
	require.InDelta(t, 5.94, users.lastAmount, 1e-10)
}

func TestAliyunNativeImageModelsUseTheSameWorkspaceAndOutputCount(t *testing.T) {
	for _, model := range []string{
		"wan2.7-image", "wan2.7-image-pro", "z-image-turbo",
		"qwen-image-2.0", "qwen-image-2.0-2026-03-03",
		"qwen-image-2.0-pro", "qwen-image-2.0-pro-2026-06-22", "qwen-image-2.0-pro-2026-04-22", "qwen-image-2.0-pro-2026-03-03",
	} {
		t.Run(model, func(t *testing.T) {
			body := []byte(fmt.Sprintf(`{"model":%q,"prompt":"a cat","n":1,"size":"1024x1024","seed":17}`, model))
			usage := `{"image_count":1,"width":1024,"height":1024}`
			if model == "wan2.7-image" || model == "wan2.7-image-pro" {
				usage = `{"image_count":1,"size":"1024*1024","input_tokens":514,"output_tokens":2}`
			}
			response := fmt.Sprintf(`{"request_id":"abc123","output":{"choices":[{"message":{"content":[{"text":"prompt"},{"image":"https://example.com/cat.png"}]}}]},"usage":%s}`, usage)
			svc, upstream, c, rec, account := mappedImagesTestContext(t, body, AccountTypeAPIKey, response)
			account.Credentials["base_url"] = qwenImagesWorkspaceURL + "/"
			require.Contains(t, gatewayAccountModelIDs(account), model)
			result, err := svc.ForwardImagesGenerations(context.Background(), c, account, body)
			require.NoError(t, err)
			require.Equal(t, "https://workspace.cn-beijing.maas.aliyuncs.com"+dashScopeImagePath, upstream.lastReq.URL.String())
			require.Equal(t, "a cat", gjson.GetBytes(upstream.lastBody, "input.messages.0.content.0.text").String())
			require.Equal(t, "1024*1024", gjson.GetBytes(upstream.lastBody, "parameters.size").String())
			if model == "z-image-turbo" {
				require.Equal(t, gjson.False, gjson.GetBytes(upstream.lastBody, "parameters.prompt_extend").Type)
				require.False(t, gjson.GetBytes(upstream.lastBody, "parameters.n").Exists())
			}
			require.Equal(t, "https://example.com/cat.png", gjson.GetBytes(rec.Body.Bytes(), "data.0.url").String())
			require.Equal(t, "abc123", result.RequestID)
			require.Equal(t, "1K", result.ImageSize)
			require.Equal(t, 1, result.ImageCount)
			require.Zero(t, result.Usage.InputTokens)
		})
	}
}

func TestAliyunNativeImageRejectsUnsupportedOptionsBeforeDispatch(t *testing.T) {
	for _, fields := range []string{
		`"model":"z-image-turbo","prompt_extend":true`, `"model":"z-image-turbo","n":2`,
		`"model":"wan2.7-image","n":5`, `"model":"wan2.7-image","enable_sequential":true`,
		`"model":"qwen-image-2.0","response_format":"b64_json"`, `"model":"qwen-image-2.0","image":"https://example.com/cat.png"`,
	} {
		body := []byte(fmt.Sprintf(`{"prompt":"draw",%s}`, fields))
		svc, upstream, c, _, account := mappedImagesTestContext(t, body, AccountTypeAPIKey, "")
		account.Credentials["base_url"] = qwenImagesWorkspaceURL
		_, err := svc.ForwardImagesGenerations(context.Background(), c, account, body)
		var invalid *OpenAIImageRequestError
		require.ErrorAs(t, err, &invalid)
		require.Nil(t, upstream.lastReq)
	}
}

func TestAliyunImageCreditPriceFrozenByOutputTier(t *testing.T) {
	model := "qwen-image-3.0-pro"
	ctx := context.WithValue(context.Background(), oidcBillingMultiplierContextKey{}, 10.0)
	pricer, key := noChannelCreditPricer()
	policies, _ := newAdminPolicyFixture()
	pricer.gateway.resolver.SetAdminModelPolicies(policies)
	enabled := true
	price := &AdminModelPrice{Currency: "credits", BillingMode: BillingModeImage, PriceUnit: "image", ResolutionPrices: []AdminModelResolutionPrice{
		{Resolution: "1K", UnitPrice: mediaPricePtr(2.75)},
		{Resolution: "2K", UnitPrice: mediaPricePtr(5.5)},
	}}
	_, err := policies.Update(ctx, AdminModelPolicyUpdate{Model: model, Enabled: &enabled, Pricing: price})
	require.NoError(t, err)
	body := []byte(`{"model":"qwen-image-3.0-pro","prompt":"a cat","n":2,"size":"auto"}`)
	quote, err := imageBillingQuoteRequest("/v1/images/generations", "qwen-img", body, body)
	require.NoError(t, err)
	maximum, raw, err := pricer.MaximumCredit(ctx, key, "/v1/images/generations", quote)
	require.NoError(t, err)
	expected, err := gatewayCreditDecimal(5.5*2*key.Group.RateMultiplier, true)
	require.NoError(t, err)
	require.Equal(t, expected, maximum)
	for size, unit := range map[string]float64{"1K": 2.75, "2K": 5.5} {
		cost, _, _, err := pricer.gateway.frozenGatewayCreditCost(ctx, &bc.Execution{GatewayPricingSnapshot: raw, ProductKey: quote.ProductKey},
			&ForwardResult{ImageCount: 1, ImageSize: size}, &recordUsageOpts{})
		require.NoError(t, err)
		require.InDelta(t, unit*key.Group.RateMultiplier, cost.ActualCost, 1e-12)
	}
}
