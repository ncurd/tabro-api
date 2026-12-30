package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/aliyun"
)

// DashScopeChatRequestError indicates a request outside the supported text
// subset. Never forward an unknown extension or a billable supplier tool.
type DashScopeChatRequestError struct{ Message string }

func (e *DashScopeChatRequestError) Error() string { return e.Message }

func badDashScopeChat(format string, args ...any) error {
	return &DashScopeChatRequestError{Message: fmt.Sprintf(format, args...)}
}

func dashScopeChatURL(base, model string) string {
	root := strings.TrimSuffix(strings.TrimRight(base, "/"), "/api/v1")
	if aliyun.IsDashScopeMultimodalTextModel(model) {
		return root + "/api/v1/services/aigc/multimodal-generation/generation"
	}
	return root + "/api/v1/services/aigc/text-generation/generation"
}

// DashScope sends incremental SSE even for buffered clients because thinking
// variants can require streaming. The downstream format remains Chat.
func (s *OpenAIGatewayService) buildDashScopeChatRequest(ctx context.Context, account *Account, model aliyun.TextModel, body []byte) (*http.Request, error) {
	base, err := s.validateUpstreamBaseURL(dashScopeBaseURL(account))
	if err != nil {
		return nil, err
	}
	token := account.GetCredential("api_key")
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("DashScope API key is missing")
	}
	payload, err := dashScopeChatBody(model, body)
	if err != nil {
		return nil, err
	}
	if err := s.validateCentralOpenAIBound(ctx, account, payload, "/v1/chat/completions"); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, dashScopeChatURL(base, model.ID), bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-DashScope-SSE", "enable")
	return req, nil
}

// https://help.aliyun.com/zh/model-studio/qwen-api-via-dashscope
func dashScopeChatBody(model aliyun.TextModel, body []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return nil, badDashScopeChat("invalid DashScope Chat request")
	}
	var messages []map[string]json.RawMessage
	if json.Unmarshal(fields["messages"], &messages) != nil || len(messages) == 0 {
		return nil, badDashScopeChat("DashScope Chat requires messages")
	}
	params := map[string]any{"result_format": "message", "incremental_output": true}
	for name, raw := range fields {
		switch name {
		case "model", "messages", "stream":
		case "n":
			if string(raw) != "1" {
				return nil, badDashScopeChat("DashScope Chat supports n=1 only")
			}
		case "stream_options":
			var options map[string]bool
			if json.Unmarshal(raw, &options) != nil {
				return nil, badDashScopeChat("invalid DashScope Chat stream_options")
			}
			for key := range options {
				if key != "include_usage" {
					return nil, badDashScopeChat("unsupported stream option %q", key)
				}
			}
		case "max_tokens", "max_completion_tokens", "max_output_tokens":
			var limit int64
			if json.Unmarshal(raw, &limit) != nil || limit <= 0 {
				return nil, badDashScopeChat("invalid DashScope Chat output limit")
			}
			field := model.ChatLimitField()
			if current, exists := params[field]; exists && current != limit {
				return nil, badDashScopeChat("conflicting DashScope Chat output limits")
			}
			params[field] = limit
		case "enable_thinking":
			// The price selector reads a JSON boolean. Do not let the
			// supplier coerce another representation to a different mode.
			if string(raw) != "true" && string(raw) != "false" {
				return nil, badDashScopeChat("enable_thinking must be a boolean")
			}
			params[name] = raw
		case "temperature", "top_p", "top_k", "seed", "stop", "repetition_penalty", "presence_penalty", "frequency_penalty", "thinking_budget", "reasoning_effort":
			params[name] = raw
		default:
			return nil, badDashScopeChat("unsupported DashScope Chat parameter %q", name)
		}
	}

	for _, message := range messages {
		var role string
		if len(message) != 2 || json.Unmarshal(message["role"], &role) != nil || (role != "system" && role != "assistant" && role != "user") {
			return nil, badDashScopeChat("DashScope Chat supports only system, user and assistant messages with text content")
		}
		content, err := dashScopeTextContent(message["content"], model.ID)
		if err != nil {
			return nil, err
		}
		message["content"] = content
	}
	return json.Marshal(map[string]any{
		"model": model.ID, "input": map[string]any{"messages": messages}, "parameters": params,
	})
}

func dashScopeTextContent(raw json.RawMessage, model string) (json.RawMessage, error) {
	multimodal := aliyun.IsDashScopeMultimodalTextModel(model)
	if len(raw) > 0 && raw[0] == '"' {
		if !multimodal {
			return raw, nil
		}
		return json.Marshal([]map[string]any{{"text": raw}})
	}
	var parts []map[string]json.RawMessage
	if json.Unmarshal(raw, &parts) != nil || len(parts) == 0 {
		return nil, badDashScopeChat("DashScope Chat requires text content")
	}
	var text strings.Builder
	explicit := false
	for _, part := range parts {
		var value string
		if string(part["type"]) != `"text"` || len(part["text"]) == 0 || part["text"][0] != '"' || json.Unmarshal(part["text"], &value) != nil {
			return nil, badDashScopeChat("only text parts are supported by DashScope Chat")
		}
		delete(part, "type")
		text.WriteString(value)
		if control := part["cache_control"]; control != nil {
			var options map[string]string
			if json.Unmarshal(control, &options) != nil || options["type"] != "ephemeral" {
				return nil, badDashScopeChat("invalid DashScope cache_control")
			}
			for key, v := range options {
				if key != "type" && !(key == "ttl" && v == "5m") {
					return nil, badDashScopeChat("only ephemeral 5m cache_control is supported")
				}
			}
			explicit = true
		}
		for key := range part {
			if key != "text" && key != "cache_control" {
				return nil, badDashScopeChat("unsupported text field %q", key)
			}
		}
	}
	if !multimodal && !explicit {
		return json.Marshal(text.String())
	}
	return json.Marshal(parts)
}
