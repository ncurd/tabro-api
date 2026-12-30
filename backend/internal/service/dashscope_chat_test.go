//go:build unit

package service

import (
	"context"
	"net/http"
	"strings"
	"testing"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const nativeDashScopeReply = `id:1
event:result
data:{"request_id":"request-12","output":{"choices":[{"message":{"role":"assistant","content":"hel"},"finish_reason":"null"}]},"usage":{"input_tokens":24,"output_tokens":1}}

id:2
event:result
data:{"request_id":"request-12","output":{"choices":[{"message":{"role":"assistant","content":"lo"},"finish_reason":"stop"}]},"usage":{"input_tokens":24,"output_tokens":6,"prompt_tokens_details":{"cached_tokens":4,"cache_creation_input_tokens":5,"cache_creation":{"ephemeral_5m_input_tokens":5}}}}

`

func TestDashScopeNativeChatBufferedBoundAndCache(t *testing.T) {
	service, account, upstream, c, recorder := aliyunChatFixture(t, "text/event-stream", nativeDashScopeReply)
	account.Platform = PlatformDashScope
	account.Credentials["base_url"] = "https://ws-id.cn-beijing.maas.aliyuncs.com/api/v1/"
	const path = "/v1/chat/completions"
	body, _, err := boundTextRequest(path, []byte(`{"model":"qwen-plus","messages":[{"role":"user","content":[{"type":"text","text":"greeting","cache_control":{"type":"ephemeral"}}]}],"max_completion_tokens":30,"enable_thinking":true,"temperature":0.25}`), nil)
	require.NoError(t, err)
	quote, err := textBillingQuoteRequest(path, "op", body)
	require.NoError(t, err)
	e := &bc.Execution{Mode: "central", Quote: bc.Quote{Request: bc.ReserveRequest{MaximumUsage: quote.MaximumUsage}}}
	ctx := bc.WithExecution(context.Background(), e)
	result, err := service.ForwardAsChatCompletions(ctx, c, account, body, "", "")
	require.NoError(t, err)
	require.Equal(t, "https://ws-id.cn-beijing.maas.aliyuncs.com/api/v1/services/aigc/text-generation/generation", upstream.lastReq.URL.String())
	require.Equal(t, "enable", upstream.lastReq.Header.Get("X-DashScope-SSE"))
	require.Equal(t, "Bearer test-only", upstream.lastReq.Header.Get("Authorization"))
	require.JSONEq(t, `{"model":"qwen-plus","input":{"messages":[{"role":"user","content":[{"text":"greeting","cache_control":{"type":"ephemeral"}}]}]},"parameters":{"max_tokens":30,"temperature":0.25,"enable_thinking":true,"incremental_output":true,"result_format":"message"}}`, string(upstream.lastBody))
	require.Equal(t, "hello", gjson.GetBytes(recorder.Body.Bytes(), "choices.0.message.content").String())
	require.Equal(t, "request-12", result.RequestID)
	require.Equal(t, 24, result.Usage.InputTokens)
	require.Equal(t, 6, result.Usage.OutputTokens)
	require.Equal(t, 4, result.Usage.CacheReadInputTokens)
	require.Equal(t, 5, result.Usage.CacheCreationInputTokens)
	require.Equal(t, 5, result.Usage.CacheCreation5mTokens)
	require.True(t, result.aliyunPricing.explicitCache)
	require.True(t, result.aliyunPricing.thinking)
	e.Quote.Request.MaximumUsage["input_tokens"] = "1"
	upstream.lastReq = nil
	_, err = service.ForwardAsChatCompletions(ctx, c, account, body, "", "")
	require.ErrorContains(t, err, "input exceeds reserved capability")
	require.Nil(t, upstream.lastReq)
}

func TestDashScopeNativeChatStreamConvertsTextBlocksAndRespectsMappedModel(t *testing.T) {
	reply := strings.ReplaceAll(nativeDashScopeReply, `"content":"hel"`, `"content":[{"text":"he"},{"text":"l"}],"reasoning_content":"why"`)
	for _, usage := range []string{"false", "true"} {
		service, account, upstream, c, recorder := aliyunChatFixture(t, "text/event-stream", reply)
		account.Platform = PlatformDashScope
		delete(account.Credentials, "base_url")
		account.Credentials["model_mapping"] = map[string]any{"routed": "qwen3.7-plus"}
		result, err := service.ForwardAsChatCompletions(context.Background(), c, account, []byte(`{"model":"alias","messages":[{"role":"user","content":"hi"}],"max_tokens":32,"stream":true,"stream_options":{"include_usage":`+usage+`}}`), "", "routed")
		require.NoError(t, err)
		require.Equal(t, "https://dashscope.aliyuncs.com/api/v1/services/aigc/multimodal-generation/generation", upstream.lastReq.URL.String())
		require.Equal(t, "qwen3.7-plus", gjson.GetBytes(upstream.lastBody, "model").String())
		require.Equal(t, "hi", gjson.GetBytes(upstream.lastBody, "input.messages.0.content.0.text").String())
		require.EqualValues(t, 32, gjson.GetBytes(upstream.lastBody, "parameters.max_completion_tokens").Int())
		require.False(t, gjson.GetBytes(upstream.lastBody, "parameters.max_tokens").Exists())
		require.Equal(t, "qwen3.7-plus", result.UpstreamModel)
		require.Equal(t, 6, result.Usage.OutputTokens)
		require.Equal(t, 24, result.Usage.InputTokens)
		require.Contains(t, recorder.Body.String(), `"model":"alias"`)
		require.Contains(t, recorder.Body.String(), `"content":"hel"`)
		require.Contains(t, recorder.Body.String(), `"reasoning_content":"why"`)
		require.Equal(t, usage == "true", strings.Contains(recorder.Body.String(), `"usage"`))
		require.Equal(t, 1, strings.Count(recorder.Body.String(), "[DONE]"))
	}
}

func TestDashScopeNativeChatRejectsWrongModelsAndExtensionsBeforeDispatch(t *testing.T) {
	for _, raw := range []string{
		`{"model":"qwen-plus","input":"hi"}`,
		`{"model":"qwen-plus","messages":[{"role":"user","content":"hi"}],"enable_search":true}`,
		`{"model":"qwen-plus","messages":[{"role":"user","content":"hi"}],"tools":[{"type":"web_search"}]}`,
		`{"model":"qwen-plus","messages":[{"role":"user","content":"hi"}],"n":2}`,
		`{"model":"qwen-plus","messages":[{"role":"user","content":"hi"}],"enable_thinking":"true"}`,
		`{"model":"qwen-plus","messages":[{"role":"user","content":"hi"}],"parameters":{"enable_search":true}}`,
		`{"model":"qwen-plus","messages":[{"role":"user","content":[{"type":"text","text":"hi","image":"https://example.org"}]}]}`,
		`{"model":"qwen-image-3.0","messages":[{"role":"user","content":"hi"}]}`,
		`{"model":"MiniMax/MiniMax-M4","messages":[{"role":"user","content":"hi"}]}`,
	} {
		service, account, upstream, c, recorder := aliyunChatFixture(t, "", "")
		account.Platform = PlatformDashScope
		account.Credentials["base_url"] = "https://dashscope.aliyuncs.com"
		_, err := service.ForwardAsChatCompletions(context.Background(), c, account, []byte(raw), "", "")
		require.Error(t, err, raw)
		require.Nil(t, upstream.lastReq, raw)
		require.Equal(t, http.StatusBadRequest, recorder.Code, raw)
	}
}

func TestDashScopeNativeChatIncompleteUsageIsNeverSuccess(t *testing.T) {
	for _, stream := range []string{"true", "false"} {
		service, account, _, c, recorder := aliyunChatFixture(t, "text/event-stream", strings.Split(nativeDashScopeReply, "id:2")[0])
		account.Platform = PlatformDashScope
		account.Credentials["base_url"] = "https://dashscope.aliyuncs.com"
		_, err := service.ForwardAsChatCompletions(context.Background(), c, account, []byte(`{"model":"qwen-plus","messages":[{"role":"user","content":"hi"}],"stream":`+stream+`}`), "", "")
		require.Error(t, err)
		require.NotContains(t, recorder.Body.String(), "[DONE]")
		require.NotContains(t, recorder.Body.String(), `"object":"chat.completion"`)
	}
}
