package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/aliyun"
	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/util/responseheaders"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Keep provider extensions (translation_options, enable_thinking, cache_control,
// etc.) that cannot survive a round trip through the Responses request schema.
func (s *OpenAIGatewayService) buildAliyunChatRequest(ctx context.Context, c *gin.Context, account *Account, model aliyun.TextModel, body []byte, token string, clientStream bool) (*http.Request, error) {
	base, err := s.validateUpstreamBaseURL(account.GetOpenAIBaseURL())
	if err != nil {
		return nil, err
	}
	base = strings.TrimSuffix(strings.TrimRight(base, "/"), "/chat/completions")
	target := strings.TrimSuffix(buildOpenAIResponsesURL(base), "/responses") + "/chat/completions"

	var payload map[string]json.RawMessage
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
		return nil, errors.New("invalid Model Studio chat request")
	}
	payload["model"], _ = json.Marshal(model.ID)
	// The non-realtime Omni model streams even for buffered clients.
	if clientStream || model.ID == aliyun.QwenOmniFlash {
		payload["stream"] = json.RawMessage("true")
		options, err := sjson.SetBytes(payload["stream_options"], "include_usage", true)
		if err != nil {
			return nil, fmt.Errorf("enable chat usage: %w", err)
		}
		payload["stream_options"] = options
	}
	// Central admission normalizes all limit aliases to max_completion_tokens.
	// Adapt it once for suppliers that only accept the older field.
	if model.ChatLimitField() == "max_tokens" && len(payload["max_completion_tokens"]) != 0 {
		payload["max_tokens"] = payload["max_completion_tokens"]
		delete(payload, "max_completion_tokens")
	}
	upstreamBody, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	if err := s.validateCentralOpenAIBound(ctx, account, upstreamBody, "/v1/chat/completions"); err != nil {
		return nil, err
	}
	return s.newOpenAIUpstreamPost(ctx, c, account, target, upstreamBody, token, "", false)
}

// Preserve supplier-specific response fields, while extracting billing data
// through the same cache-aware parser used by the buffered stream adapter.
func (s *OpenAIGatewayService) handleAliyunChatJSON(resp *http.Response, c *gin.Context, original, billing, upstream string, start time.Time) (*OpenAIForwardResult, error) {
	body, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
	if err != nil {
		return nil, err
	}
	var chat apicompat.ChatCompletionsResponse
	if err := json.Unmarshal(body, &chat); err != nil || len(chat.Choices) == 0 || chat.Usage == nil {
		writeChatCompletionsError(c, http.StatusBadGateway, "api_error", "Upstream chat response is missing choices or usage")
		return nil, errors.New("invalid Model Studio chat response")
	}
	if chat.Model != original {
		body, err = sjson.SetBytes(body, "model", original)
		if err != nil {
			return nil, err
		}
	}
	if s.responseHeaderFilter != nil {
		responseheaders.WriteFilteredHeaders(c.Writer.Header(), resp.Header, s.responseHeaderFilter)
	}
	c.Data(resp.StatusCode, "application/json", body)
	return &OpenAIForwardResult{
		RequestID: resp.Header.Get("x-request-id"), Model: original, BillingModel: billing,
		UpstreamModel: upstream, Usage: openAIUsageFromChatCompletionsResponse(&chat), Duration: time.Since(start),
	}, nil
}

func aliyunChatChunk(payload, original string, includeUsage bool) (string, *OpenAIUsage, error) {
	var usage *OpenAIUsage
	if raw := gjson.Get(payload, "usage"); raw.IsObject() {
		var report apicompat.ChatUsage
		if err := json.Unmarshal([]byte(raw.Raw), &report); err != nil {
			return "", nil, err
		}
		u := openAIUsageFromChatCompletionsResponse(&apicompat.ChatCompletionsResponse{
			Usage: &report, ServiceTier: gjson.Get(payload, "service_tier").String(),
		})
		usage = &u
		if !includeUsage {
			if gjson.Get(payload, "choices.#").Int() == 0 {
				return "", usage, nil
			}
			var err error
			if payload, err = sjson.Delete(payload, "usage"); err != nil {
				return "", usage, err
			}
		}
	}
	if model := gjson.Get(payload, "model"); model.Exists() && model.String() != original {
		line, err := sjson.Set(payload, "model", original)
		return line, usage, err
	}
	return payload, usage, nil
}
