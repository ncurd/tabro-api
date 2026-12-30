package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAliyunChatLimitsFromModelCards(t *testing.T) {
	const path = "/v1/chat/completions"
	for _, tc := range []struct {
		body            string
		input, reserved bc.Decimal
	}{
		{`{"model":"qwen4-35b-a3b","messages":[]}`, "1000000", "262144"},
		{`{"model":"qwen4-35b-a3b","enable_thinking":false,"messages":[]}`, "1000000", "131072"},
		{`{"model":"deepseek-v4.1-flash-1214","messages":[]}`, "1000000", "393216"},
		{`{"model":"vanchin/deepseek-v4.1-flash-1214","messages":[]}`, "1048576", "393216"},
		{`{"model":"kimi-k2.7-code","messages":[]}`, "229376", "16384"},
		{`{"model":"kimi/kimi-k2.7-code","messages":[]}`, "262144", "262144"},
		{`{"model":"ZHIPU/GLM-5.4","messages":[]}`, "1048576", "131072"},
		{`{"model":"stepfun/step-5","messages":[]}`, "1048576", "65536"},
		{`{"model":"stepfun/step-5-preview","messages":[]}`, "1048576", "1048576"},
		{`{"model":"MiniMax/MiniMax-M4","messages":[]}`, "1048576", "131082"},
		{`{"model":"MiniMax/MiniMax-M3.1-Flash","max_completion_tokens":512,"messages":[]}`, "1000000", "522"},
		{`{"model":"MiniMax/MiniMax-M3","max_completion_tokens":256,"messages":[]}`, "1048576", "266"},
	} {
		quote, err := textBillingQuoteRequest(path, "op", []byte(tc.body))
		require.NoError(t, err, tc.body)
		require.Equal(t, tc.input, quote.MaximumUsage["input_tokens"], tc.body)
		require.Equal(t, tc.reserved, quote.MaximumUsage["output_tokens"], tc.body)
	}
	for _, body := range []string{
		`{"model":"MiniMax/MiniMax-M3.1-Flash"}`,
		`{"model":"MiniMax/MiniMax-M3.1-Flash","max_completion_tokens":null}`,
		`{"model":"MiniMax/MiniMax-M4","max_completion_tokens":1048577}`,
		`{"model":"MiniMax/MiniMax-M4","max_completion_tokens":9,"max_tokens":4}`,
		`{"model":"MiniMax/MiniMax-M4-custom","max_completion_tokens":200}`,
		`{"model":"qwen4-35b-a3b","enable_thinking":false,"max_completion_tokens":131073}`,
	} {
		_, err := textBillingQuoteRequest(path, "op", []byte(body))
		require.Error(t, err, body)
	}
	// A Chat limit is not a model maximum and must not be reused for WebSockets or OAuth.
	caps, known := (*PricingService)(nil).GetTextModelCapabilities("MiniMax/MiniMax-M4")
	require.False(t, known)
	require.Zero(t, caps.MaxOutputTokens)
	_, _, err := boundTextRequest("/ws/responses", []byte(`{"model":"MiniMax/MiniMax-M4","max_completion_tokens":512}`), nil)
	require.Error(t, err)
}

func aliyunChatFixture(t *testing.T, contentType, reply string) (*OpenAIGatewayService, *Account, *httpUpstreamRecorder, *gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {contentType}}, Body: io.NopCloser(strings.NewReader(reply))}}
	svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
	account := &Account{Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": "https://ws-123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1/", "api_key": "test-only"}}
	return svc, account, upstream, c, rec
}

func TestAliyunNativeChatPreservesExtensionsAndValidatesFinalBound(t *testing.T) {
	svc, account, upstream, c, rec := aliyunChatFixture(t, "application/json", `{"object":"chat.completion","model":"qwen-mt-plus","choices":[{"index":0,"message":{"role":"assistant","content":"hello","custom_data":"detail"},"finish_reason":"stop"}],"usage":{"prompt_tokens":19,"completion_tokens":2}}`)
	body, _, err := boundTextRequest("/v1/chat/completions", []byte(`{"model":"aliyun/qwen-mt-plus","messages":[{"role":"user","content":"你好"}],"translation_options":{"source_lang":"Chinese","target_lang":"English"},"max_tokens":20}`), nil)
	require.NoError(t, err)
	quote, err := textBillingQuoteRequest("/v1/chat/completions", "op", body)
	require.NoError(t, err)
	e := &bc.Execution{Mode: "central", Quote: bc.Quote{Request: bc.ReserveRequest{MaximumUsage: quote.MaximumUsage}}}
	ctx := bc.WithExecution(context.Background(), e)
	result, err := svc.ForwardAsChatCompletions(ctx, c, account, body, "", "")
	require.NoError(t, err)
	require.Equal(t, "https://ws-123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1/chat/completions", upstream.lastReq.URL.String())
	require.Equal(t, "qwen-mt-plus", gjson.GetBytes(upstream.lastBody, "model").String())
	require.Equal(t, "English", gjson.GetBytes(upstream.lastBody, "translation_options.target_lang").String())
	require.EqualValues(t, 20, gjson.GetBytes(upstream.lastBody, "max_tokens").Int())
	require.False(t, gjson.GetBytes(upstream.lastBody, "max_completion_tokens").Exists())
	require.False(t, gjson.GetBytes(upstream.lastBody, "input").Exists())
	require.Equal(t, "aliyun/qwen-mt-plus", gjson.GetBytes(rec.Body.Bytes(), "model").String())
	require.Equal(t, "detail", gjson.GetBytes(rec.Body.Bytes(), "choices.0.message.custom_data").String())
	require.Equal(t, 19, result.Usage.InputTokens)
	require.Equal(t, 2, result.Usage.OutputTokens)
	e.Quote.Request.MaximumUsage["input_tokens"] = "1"
	upstream.lastReq = nil
	_, err = svc.ForwardAsChatCompletions(ctx, c, account, body, "", "")
	require.ErrorContains(t, err, "input exceeds reserved capability")
	require.Nil(t, upstream.lastReq)
}

const aliyunChatStream = `data: {"object":"chat.completion.chunk","model":"MiniMax/MiniMax-M4","choices":[{"index":0,"delta":{"content":"ok","reasoning_content":"thinking"},"finish_reason":"stop"}]}

data: {"object":"chat.completion.chunk","model":"MiniMax/MiniMax-M4","choices":[],"usage":{"prompt_tokens":20,"completion_tokens":3,"prompt_tokens_details":{"cached_tokens":4,"cache_creation_input_tokens":5,"cache_creation":{"ephemeral_5m_input_tokens":2,"ephemeral_1h_input_tokens":3}}}}

data: [DONE]

`

func TestAliyunNativeChatStreamIncludesUsageUpstreamAndPricesCachedTokens(t *testing.T) {
	svc, account, upstream, c, rec := aliyunChatFixture(t, "text/event-stream", aliyunChatStream)
	body, _, err := boundTextRequest("/v1/chat/completions", []byte(`{"model":"MiniMax/MiniMax-M4","messages":[{"role":"user","content":[{"type":"text","text":"hi","cache_control":{"type":"ephemeral"}}]}],"stream":true,"stream_options":{"include_usage":false},"enable_thinking":true}`), nil)
	require.NoError(t, err)
	quote, err := textBillingQuoteRequest("/v1/chat/completions", "op", body)
	require.NoError(t, err)
	e := &bc.Execution{Mode: "central", Quote: bc.Quote{Request: bc.ReserveRequest{MaximumUsage: quote.MaximumUsage}}}
	ctx := bc.WithExecution(context.Background(), e)
	result, err := svc.ForwardAsChatCompletions(ctx, c, account, body, "", "")
	require.NoError(t, err)
	require.True(t, gjson.GetBytes(upstream.lastBody, "stream_options.include_usage").Bool())
	require.EqualValues(t, 131072, gjson.GetBytes(upstream.lastBody, "max_completion_tokens").Int())
	require.True(t, result.aliyunPricing.thinking)
	require.True(t, result.aliyunPricing.explicitCache)
	require.False(t, result.aliyunPricing.completedAt.IsZero())
	require.Equal(t, 20, result.Usage.InputTokens)
	require.Equal(t, 4, result.Usage.CacheReadInputTokens)
	require.Equal(t, 5, result.Usage.CacheCreationInputTokens)
	require.Equal(t, 2, result.Usage.CacheCreation5mTokens)
	require.Equal(t, 3, result.Usage.CacheCreation1hTokens)
	require.Equal(t, 3, result.Usage.OutputTokens)
	require.Contains(t, rec.Body.String(), `"reasoning_content":"thinking"`)
	require.NotContains(t, rec.Body.String(), `"usage"`)
	require.Equal(t, 1, strings.Count(rec.Body.String(), `"finish_reason":"stop"`))
	require.Equal(t, 1, strings.Count(rec.Body.String(), "[DONE]"))
	// The extra ten tokens cover supplier reporting drift only.
	altered := strings.Replace(string(upstream.lastBody), "131072", "131073", 1)
	require.ErrorContains(t, svc.validateCentralOpenAIBound(ctx, account, []byte(altered), "/v1/chat/completions"), "exceeds central reservation")
}

func TestAliyunOmniAudioIsBoundedToNativeChatAndBufferedForNonStreamingClients(t *testing.T) {
	const path = "/v1/chat/completions"
	const raw = `{"model":"dashscope/qwen3.8-omni-flash","messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"data:audio/wav;base64,YWJj","format":"wav"}}]}]}`
	body, _, err := boundTextRequest(path, []byte(raw), nil)
	require.NoError(t, err)
	quote, err := textBillingQuoteRequest(path, "op", body)
	require.NoError(t, err)
	require.Equal(t, bc.Decimal("991808"), quote.MaximumUsage["input_tokens"])
	_, err = textBillingQuoteRequest("/v1/responses", "op", body)
	require.Error(t, err)
	_, err = textBillingQuoteRequest(path, "op", []byte(strings.Replace(raw, "omni-flash", "flash", 1)))
	require.Error(t, err)
	stream := strings.ReplaceAll(aliyunChatStream, "MiniMax/MiniMax-M4", "qwen3.8-omni-flash")
	svc, account, upstream, c, rec := aliyunChatFixture(t, "text/event-stream", stream)
	e := &bc.Execution{Mode: "central", ProductKey: quote.ProductKey, Quote: bc.Quote{Request: bc.ReserveRequest{MaximumUsage: quote.MaximumUsage}}}
	ctx := bc.WithExecution(context.Background(), e)
	result, err := svc.ForwardAsChatCompletions(ctx, c, account, body, "", "")
	require.NoError(t, err)
	require.True(t, gjson.GetBytes(upstream.lastBody, "stream").Bool())
	require.True(t, gjson.GetBytes(upstream.lastBody, "stream_options.include_usage").Bool())
	require.Equal(t, "wav", gjson.GetBytes(upstream.lastBody, "messages.0.content.0.input_audio.format").String())
	require.Equal(t, 20, result.Usage.InputTokens)
	require.False(t, result.Stream)
	require.Equal(t, "ok", gjson.GetBytes(rec.Body.Bytes(), "choices.0.message.content").String())
	upstream.lastReq = nil
	account.Credentials["base_url"] = "https://example.com/v1"
	_, err = svc.ForwardAsChatCompletions(ctx, c, account, body, "", "")
	require.ErrorContains(t, err, "native Omni")
	require.Nil(t, upstream.lastReq)
}

func TestAliyunStreamWithoutUsageDoesNotSignalSuccess(t *testing.T) {
	svc, account, _, c, rec := aliyunChatFixture(t, "text/event-stream", "data: [DONE]\n\n")
	_, err := svc.ForwardAsChatCompletions(context.Background(), c, account, []byte(`{"model":"glm-5.4","messages":[],"stream":true}`), "", "")
	require.ErrorContains(t, err, "without usage")
	require.NotContains(t, rec.Body.String(), "[DONE]")
}

func TestAliyunChatDisconnectKeepsBillingUsageAndOnlyOfficialAccountsUseChat(t *testing.T) {
	svc, account, _, _, _ := aliyunChatFixture(t, "text/event-stream", aliyunChatStream)
	client, writer := newDisconnectedStreamContext(t)
	result, err := svc.ForwardAsChatCompletions(context.Background(), client, account, []byte(`{"model":"MiniMax/MiniMax-M4","messages":[],"stream":true}`), "", "")
	require.NoError(t, err)
	require.Equal(t, 20, result.Usage.InputTokens)
	require.Equal(t, 1, writer.writeAttempts)

	for _, tc := range []struct{ base, model string }{
		{"https://dashscope.aliyuncs.com.invalid/compatible-mode/v1", "glm-5.4"},
		{"https://dashscope.aliyuncs.com/compatible-mode/v1", "unlisted"},
	} {
		svc, account, upstream, c, _ := aliyunChatFixture(t, "text/event-stream", openAIStreamWithLateUsage())
		account.Credentials["base_url"] = tc.base
		_, err := svc.ForwardAsChatCompletions(context.Background(), c, account, []byte(`{"model":"`+tc.model+`","messages":[],"stream":true}`), "", "")
		require.NoError(t, err)
		require.Equal(t, tc.base+"/responses", upstream.lastReq.URL.String())
	}
}
