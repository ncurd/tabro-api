package service

import (
	"context"
	"net/http"
	"testing"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestGPT63ForwardingKeepsModelAndEffort(t *testing.T) {
	const model = "gpt-6.3-astra"
	for _, tc := range []struct {
		endpoint, accountType, body, effort string
	}{
		{"/v1/responses", AccountTypeOAuth, `{"model":"gpt-6.3-astra-xhigh","input":"Hello"}`, "xhigh"},
		{"/v1/messages", AccountTypeOAuth, `{"model":"gpt-6.3-astra-max","messages":[{"role":"user","content":"Hello"}],"max_tokens":16}`, "max"},
		{"/v1/chat/completions", AccountTypeAPIKey, `{"model":"gpt-6.3-astra","reasoning_effort":"high","messages":[{"role":"user","content":"Hello"}]}`, "high"},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			body := []byte(tc.body)
			svc, c, rec, account, upstream := retirementForwardFixture(t, tc.endpoint, body, tc.accountType, model)
			var result *OpenAIForwardResult
			var err error
			switch tc.endpoint {
			case "/v1/chat/completions":
				result, err = svc.ForwardAsChatCompletions(context.Background(), c, account, body, "", "")
			case "/v1/messages":
				result, err = svc.ForwardAsAnthropic(context.Background(), c, account, body, "", "")
			default:
				result, err = svc.Forward(context.Background(), c, account, body)
			}
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, rec.Code)
			require.Equal(t, model, result.UpstreamModel)
			require.Equal(t, model, gjson.GetBytes(upstream.lastBody, "model").String())
			require.Equal(t, tc.effort, gjson.GetBytes(upstream.lastBody, "reasoning.effort").String())
		})
	}
}

func TestGPT63CapabilitiesAndCreditBounds(t *testing.T) {
	for _, id := range []string{"gpt-6.3-astra", "openai/gpt-6.3-astra", "openai/gpt-6.3-astra-max"} {
		caps, ok := (*PricingService)(nil).GetTextModelCapabilities(id)
		require.True(t, ok)
		require.EqualValues(t, 1050000, caps.ContextWindow)
		require.True(t, caps.MayUseCodexOAuth)
	}
	prices := &PricingService{pricingData: map[string]*LiteLLMModelPricing{
		"gpt-5.1-codex": {InputCostPerToken: 123},
		"gpt-6.3-astra": {InputCostPerToken: 456},
	}}
	require.Same(t, prices.pricingData["gpt-6.3-astra"], prices.GetModelPricing("openai/gpt-6.3-astra-high"))
	for _, id := range []string{"gpt-6.3", "gpt-6.3-sol", "gpt-6.3-astra-20261217", "gpt-6.3-astra-none"} {
		_, ok := prices.GetTextModelCapabilities(id)
		require.False(t, ok)
		require.Nil(t, prices.GetModelPricing(id))
		require.Equal(t, id, normalizeCodexOAuthModel(id), "must not fall back to another model")
	}
	quote, err := textBillingQuoteRequest("/v1/responses", "gpt63", []byte(`{"model":"gpt-6.3-astra","max_output_tokens":50,"service_tier":"fast"}`))
	require.NoError(t, err)
	require.Equal(t, "ai:gpt-6.3-astra", quote.ProductKey)
	require.Equal(t, bc.Decimal("922000"), quote.MaximumUsage["input_tokens"])
	require.Equal(t, bc.Decimal("128000"), quote.MaximumUsage["output_tokens"])
	_, err = textBillingQuoteRequest("/v1/responses", "gpt63", []byte(`{"model":"gpt-6.3-astra","max_output_tokens":128001}`))
	require.ErrorContains(t, err, "exceeds model capability")
}

func TestGPT63ResponsesPreservesAudioAndExplicitReasoningOptions(t *testing.T) {
	for _, body := range []string{
		`{"model":"gpt-6.3-astra","input":[{"role":"user","content":[{"type":"input_audio","file_id":"file-test"},{"type":"input_text","text":"Describe the audio"}]}],"service_tier":"fast"}`,
		`{"model":"gpt-6.3-astra","input":"Analyze this","reasoning":{"experimental":{"persistent":{"deadline":"24h"}}},"tools":[{"type":"clock"}]}`,
	} {
		svc, c, _, account, upstream := retirementForwardFixture(t, "/v1/responses", []byte(body), AccountTypeAPIKey, "gpt-6.3-astra")
		_, err := svc.Forward(context.Background(), c, account, []byte(body))
		require.NoError(t, err)
		for _, field := range []string{"model", "input", "service_tier", "reasoning", "tools"} {
			require.Equal(t, gjson.Get(body, field).Value(), gjson.GetBytes(upstream.lastBody, field).Value(), field)
		}
	}
}

func TestGPT63IncompatibleModesRejectedBeforeForwardAndQuote(t *testing.T) {
	for _, request := range []string{
		`{"model":"gpt-6.3-astra","input":"hello","service_tier":"ultrafast"}`,
		`{"model":"gpt-6.3-astra","input":"hello","reasoning":{"mode":"pro"}}`,
		`{"model":"gpt-6.3-astra-high","input":"hello","reasoning":{"experimental":{"persistent":{"deadline":"24h"}}}}`,
	} {
		body := []byte(request)
		svc, c, rec, account, upstream := retirementForwardFixture(t, "/v1/responses", body, AccountTypeOAuth, "gpt-6.3-astra")
		_, err := svc.Forward(context.Background(), c, account, body)
		require.Error(t, err)
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Nil(t, upstream.lastReq)
		_, err = textBillingQuoteRequest("/v1/responses", "gpt63", body)
		require.ErrorContains(t, err, string(BillingRequestInvalid))
	}
	_, err := textBillingQuoteRequest("/v1/responses", "gpt63", []byte(`{"model":"gpt-6.3-astra","tools":[{"type":"video_read","execution":"server"}]}`))
	require.ErrorContains(t, err, string(BillingRequestUnsupported))
}
