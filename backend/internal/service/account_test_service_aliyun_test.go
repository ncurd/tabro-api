//go:build unit

package service

import (
	"io"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAccountConnectionAliyunUsesAccountProtocolAndWhitelist(t *testing.T) {
	for _, tc := range []struct{ platform, base, model, reply, target, field string }{
		{PlatformOpenAI, "https://dashscope.aliyuncs.com/compatible-mode/v1/", "qwen3.7-flash", `data: {"choices":[{"delta":{"content":"hello"},"finish_reason":"stop"}]}`, "https://dashscope.aliyuncs.com/compatible-mode/v1/chat/completions", "max_completion_tokens"},
		{PlatformDashScope, "https://dashscope.aliyuncs.com/api/v1", "qwen-plus", nativeDashScopeReply, "https://dashscope.aliyuncs.com/api/v1/services/aigc/text-generation/generation", "parameters.max_tokens"},
		{PlatformOpenAI, "https://cn-beijing.maas.qianwenaiapi.com/compatible-mode/v1", "qwen3.7-flash", `data: {"choices":[{"delta":{"content":"hello"},"finish_reason":"stop"}]}`, "https://cn-beijing.maas.qianwenaiapi.com/compatible-mode/v1/chat/completions", "max_completion_tokens"},
		{PlatformDashScope, "https://cn-beijing.maas.qianwenaiapi.com", "qwen-plus", nativeDashScopeReply, "https://cn-beijing.maas.qianwenaiapi.com/api/v1/services/aigc/text-generation/generation", "parameters.max_tokens"},
	} {
		for _, request := range []string{"", "alias"} {
			account := &Account{ID: 22, Platform: tc.platform, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": tc.base, "api_key": "test-token", "model_mapping": map[string]any{"alias": tc.model, "a-image": "qwen-image-2.0"}}}
			ctx, rec := newTestContext()
			upstream := &queuedHTTPUpstream{responses: []*http.Response{newJSONResponse(http.StatusOK, tc.reply)}}
			svc := &AccountTestService{httpUpstream: upstream, cfg: &config.Config{}, accountRepo: &mockAccountRepoForGemini{accountsByID: map[int64]*Account{account.ID: account}}}
			require.NoError(t, svc.TestAccountConnection(ctx, 22, request, ""))
			require.Len(t, upstream.requests, 1)
			req := upstream.requests[0]
			require.Equal(t, tc.target, req.URL.String())
			require.Equal(t, "Bearer test-token", req.Header.Get("Authorization"))
			data, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			require.Equal(t, tc.model, gjson.GetBytes(data, "model").String())
			require.Positive(t, gjson.GetBytes(data, tc.field).Int())
			require.False(t, gjson.GetBytes(data, "instructions").Exists())
			text, errMsg := parseTestSSEOutput(rec.Body.String())
			require.Empty(t, errMsg)
			require.Equal(t, "hello", text)
			require.Contains(t, rec.Body.String(), "test_complete")
		}
	}
}

func TestAccountConnectionAliyunSkipsUnlistedOrNonChatModels(t *testing.T) {
	for _, platform := range []string{PlatformDashScope, PlatformOpenAI} {
		for _, requested := range []string{"", "qwen-flash", "photo", "qwen3-tts-flash"} {
			account := &Account{ID: 22, Platform: platform, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://dashscope.aliyuncs.com", "api_key": "test-token", "model_mapping": map[string]any{"photo": "qwen-image-2.0", "qwen3-tts-flash": "qwen3-tts-flash"}}}
			c, rec := newTestContext()
			upstream := &queuedHTTPUpstream{}
			svc := &AccountTestService{httpUpstream: upstream, cfg: &config.Config{}, accountRepo: &mockAccountRepoForGemini{accountsByID: map[int64]*Account{account.ID: account}}}
			require.Error(t, svc.TestAccountConnection(c, 22, requested, ""))
			require.Empty(t, upstream.requests)
			require.Contains(t, rec.Body.String(), "Chat model")
		}
	}
}

func TestAccountConnectionAliyunRequiresCompleteChat(t *testing.T) {
	for _, reply := range []string{"", "data: [DONE]", `data: {"choices":[{"delta":{"content":"hi"}}]}`, `data: {"error":{"message":"invalid model"}}`} {
		ctx, rec := newTestContext()
		upstream := &queuedHTTPUpstream{responses: []*http.Response{newJSONResponse(http.StatusOK, reply)}}
		svc := &AccountTestService{httpUpstream: upstream, cfg: &config.Config{}}
		account := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://dashscope.aliyuncs.com/compatible-mode/v1", "api_key": "test-token"}}
		require.Error(t, svc.testOpenAIAccountConnection(ctx, account, ""))
		require.NotContains(t, rec.Body.String(), "test_complete")
		body, err := io.ReadAll(upstream.requests[0].Body)
		require.NoError(t, err)
		require.Equal(t, "qwen-flash", gjson.GetBytes(body, "model").String())
	}
}
