//go:build unit

package service

import (
	"context"
	"fmt"
	"testing"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/Wei-Shaw/sub2api/internal/pkg/aliyun"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const dashScopeImageWorkspace = "https://test-ws.cn-beijing.maas.aliyuncs.com"
const dashScopeImageResponse = `{"request_id":"ds-image-01","output":{"choices":[{"message":{"content":[{"image":"https://example.com/image.png"}]}}]},"usage":%s}`

func TestDashScopeImageAccountsUseNativeWorkspaceAndSharedRoutes(t *testing.T) {
	for _, base := range []string{"", "https://dashscope.aliyuncs.com/api/v1/", dashScopeImageWorkspace, dashScopeImageWorkspace + "/api/v1/"} {
		for _, id := range aliyun.DashScopeImageModelIDs(base) {
			t.Run(base+"/"+id, func(t *testing.T) {
				body := []byte(`{"model":"my-image","prompt":"a landscape","size":"auto"}`)
				usage, wantTier := `{"image_count":1,"width":1024,"height":1024}`, "1K"
				if id == "qwen-image-3.0" || id == "qwen-image-3.0-pro" {
					usage, wantTier = `{"output_image_count":1,"output_image_type":"qima_output_2k","output_width":2048,"output_height":2048}`, "2K"
				}
				svc, upstream, c, rec, account := mappedImagesTestContext(t, body, AccountTypeAPIKey, fmt.Sprintf(dashScopeImageResponse, usage))
				account.Platform = PlatformDashScope
				account.Credentials["base_url"] = base
				account.Credentials["model_mapping"] = map[string]any{"my-image": id}
				c.Request.Header.Set("Authorization", "Bearer end-user")
				c.Request.Header.Set("X-DashScope-Async", "enable")
				result, err := svc.ForwardImagesGenerations(context.Background(), c, account, body)
				require.NoError(t, err)
				host := dashScopeImageWorkspace
				if base == "" || base == "https://dashscope.aliyuncs.com/api/v1/" {
					host = "https://dashscope.aliyuncs.com"
				}
				require.Equal(t, host+dashScopeImagePath, upstream.lastReq.URL.String())
				require.Equal(t, "Bearer sk-test", upstream.lastReq.Header.Get("Authorization"))
				require.Empty(t, upstream.lastReq.Header.Get("X-DashScope-Async"))
				require.Equal(t, "application/json", upstream.lastReq.Header.Get("Content-Type"))
				require.Equal(t, id, gjson.GetBytes(upstream.lastBody, "model").String())
				require.Equal(t, "a landscape", gjson.GetBytes(upstream.lastBody, "input.messages.0.content.0.text").String())
				require.Equal(t, "my-image", result.Model)
				require.Equal(t, id, result.UpstreamModel)
				require.Equal(t, "ds-image-01", result.RequestID)
				require.Equal(t, wantTier, result.ImageSize)
				require.Equal(t, 1, result.ImageCount)
				require.Equal(t, "https://example.com/image.png", gjson.GetBytes(rec.Body.Bytes(), "data.0.url").String())
			})
		}
	}
}

func TestDashScopeImageQwenReferenceInputsAndDataOutput(t *testing.T) {
	for _, refs := range []string{`"https://example.com/input.png"`, `["https://example.com/input.png","data:image/png;base64,Y2F0"]`} {
		body := []byte(`{"model":"qwen-image-2.1-pro","prompt":"paint this","image":` + refs + `,"size":"1024x1024","response_format":"b64_json","enable_thinking":false}`)
		response := `{"output":{"choices":[{"message":{"content":[{"image":"data:image/png;base64,Y2F0"}]}}]},"usage":{"image_count":1,"width":1024,"height":1024}}`
		svc, upstream, c, rec, account := mappedImagesTestContext(t, body, AccountTypeAPIKey, response)
		account.Platform = PlatformDashScope
		account.Credentials["base_url"] = dashScopeImageWorkspace
		result, err := svc.ForwardImagesGenerations(context.Background(), c, account, body)
		require.NoError(t, err)
		require.Equal(t, 1, result.ImageCount)
		parts := gjson.GetBytes(upstream.lastBody, "input.messages.0.content").Array()
		require.Equal(t, "https://example.com/input.png", parts[0].Get("image").String())
		if refs[0] == '[' {
			require.Equal(t, "data:image/png;base64,Y2F0", parts[1].Get("image").String())
		}
		require.Equal(t, "paint this", parts[len(parts)-1].Get("text").String())
		require.Equal(t, "1024*1024", gjson.GetBytes(upstream.lastBody, "parameters.size").String())
		require.Equal(t, gjson.False, gjson.GetBytes(upstream.lastBody, "parameters.enable_thinking").Type)
		require.Equal(t, "b64_json", gjson.GetBytes(upstream.lastBody, "parameters.response_format").String())
		require.Equal(t, "Y2F0", gjson.GetBytes(rec.Body.Bytes(), "data.0.b64_json").String())
	}
}

func TestDashScopeImageInvalidRequestsDoNotDispatch(t *testing.T) {
	for _, tc := range []struct {
		base, accountType, key, fields string
	}{
		{"", AccountTypeOAuth, "key", `"model":"z-image-turbo"`},
		{"", AccountTypeAPIKey, "", `"model":"z-image-turbo"`},
		{"", AccountTypeAPIKey, "key", `"model":"gpt-image-2"`},
		{"", AccountTypeAPIKey, "key", `"model":"qwen-image-3.0-pro"`},
		{dashScopeImageWorkspace + ".example.org", AccountTypeAPIKey, "key", `"model":"qwen-image-2.0"`},
		{dashScopeImageWorkspace, AccountTypeAPIKey, "key", `"model":"qwen-image-3.0","image":"https://example.com/image.png"`},
		{dashScopeImageWorkspace, AccountTypeAPIKey, "key", `"model":"qwen-image-2.1-pro","image":"http://127.0.0.1/input.png"`},
		{dashScopeImageWorkspace, AccountTypeAPIKey, "key", `"model":"qwen-image-2.1-pro","image":[]`},
		{dashScopeImageWorkspace, AccountTypeAPIKey, "key", `"model":"qwen-image-2.1-pro","response_format":"b64_json","n":2`},
		{dashScopeImageWorkspace, AccountTypeAPIKey, "key", `"model":"qwen-image-2.1-pro","stream":true`},
	} {
		body := []byte(`{"prompt":"draw",` + tc.fields + `}`)
		svc, upstream, c, _, account := mappedImagesTestContext(t, body, tc.accountType, "")
		account.Platform = PlatformDashScope
		account.Credentials["base_url"], account.Credentials["api_key"] = tc.base, tc.key
		_, err := svc.ForwardImagesGenerations(context.Background(), c, account, body)
		require.Error(t, err, tc.fields)
		require.Nil(t, upstream.lastReq)
	}
}

func TestDashScopeImageEnforcesUpstreamAllowlistAndNativeUsage(t *testing.T) {
	body := []byte(`{"model":"qwen-image-3.0-pro","prompt":"landscape"}`)
	svc, upstream, c, _, account := mappedImagesTestContext(t, body, AccountTypeAPIKey, "")
	account.Platform = PlatformDashScope
	account.Credentials["base_url"] = dashScopeImageWorkspace
	svc.cfg.Security.URLAllowlist.Enabled = true
	svc.cfg.Security.URLAllowlist.UpstreamHosts = []string{"api.openai.com"}
	_, err := svc.ForwardImagesGenerations(context.Background(), c, account, body)
	require.Error(t, err)
	require.Nil(t, upstream.lastReq)

	for _, usage := range []string{`{}`, `{"image_count":1}`, `{"output_image_count":2}`} {
		_, err = dashScopeImageResult("qwen-image-3.0-pro", []byte(fmt.Sprintf(dashScopeImageResponse, usage)))
		require.Error(t, err)
	}
}

func TestDashScopeImageForwardHonorsAccountAndChannelMapping(t *testing.T) {
	body := []byte(`{"model":"qwen-image-2.0","prompt":"bridge"}`)
	response := fmt.Sprintf(dashScopeImageResponse, `{"image_count":1,"width":1024,"height":1024}`)
	svc, upstream, c, _, account := mappedImagesTestContext(t, body, AccountTypeAPIKey, response)
	account.Platform = PlatformDashScope
	account.Credentials["base_url"] = "https://dashscope.aliyuncs.com/api/v1"
	account.Credentials["model_mapping"] = map[string]any{"private-alias": "wan2.7-image"}
	_, err := svc.ForwardImagesGenerations(context.Background(), c, account, body)
	require.Error(t, err)
	require.Nil(t, upstream.lastReq)
	result, err := svc.ForwardImagesGenerations(context.Background(), c, account, body, "private-alias")
	require.NoError(t, err)
	require.Equal(t, "qwen-image-2.0", result.Model)
	require.Equal(t, "wan2.7-image", result.UpstreamModel)
	require.Equal(t, "wan2.7-image", gjson.GetBytes(upstream.lastBody, "model").String())
}

func TestDashScopeImageForwardPreservesFrozenCentralBillingProduct(t *testing.T) {
	body := []byte(`{"model":"qwen-image-2.0","prompt":"bridge","size":"auto"}`)
	response := fmt.Sprintf(dashScopeImageResponse, `{"image_count":1,"width":1024,"height":1024}`)
	svc, upstream, c, _, account := mappedImagesTestContext(t, body, AccountTypeAPIKey, response)
	account.Platform = PlatformDashScope
	account.Credentials["base_url"] = "https://dashscope.aliyuncs.com"
	ctx := bc.WithExecution(context.Background(), &bc.Execution{
		Mode: "central", ProductKey: "ai:qwen-image-2.0:images",
		Quote: bc.Quote{Request: bc.ReserveRequest{
			ServiceTier: "auto:auto", MaximumUsage: map[string]bc.Decimal{"request_count": "1", "image_count": "1"},
		}},
	})
	_, err := svc.ForwardImagesGenerations(ctx, c, account, body, "wan2.7-image")
	require.ErrorContains(t, err, "image request differs from frozen billing quote")
	require.Nil(t, upstream.lastReq)
	result, err := svc.ForwardImagesGenerations(ctx, c, account, body)
	require.NoError(t, err)
	require.Equal(t, 1, result.ImageCount)
	require.Equal(t, "qwen-image-2.0", result.UpstreamModel)
}
