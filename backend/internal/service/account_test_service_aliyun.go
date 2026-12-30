package service

import (
	"bufio"
	"errors"
	"fmt"
	"io"

	"github.com/Wei-Shaw/sub2api/internal/pkg/aliyun"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Resolve aliases before checking the upstream capability. An explicit choice
// must never fall back to another (potentially billable) model.
func aliyunAccountTestModel(account *Account, requested string) (aliyun.TextModel, error) {
	lookup := func(id string) (aliyun.TextModel, bool) {
		if !account.IsModelSupported(id) {
			return aliyun.TextModel{}, false
		}
		if account.Platform == PlatformDashScope && !account.SupportsDashScopeRequest("/v1/chat/completions", id) {
			return aliyun.TextModel{}, false
		}
		return aliyun.LookupTextModel(account.GetMappedModel(id))
	}
	if requested != "" {
		if entry, ok := lookup(requested); ok {
			return entry, nil
		}
		return aliyun.TextModel{}, errors.New("select a permitted Alibaba Cloud Chat model for connection testing; image, audio and video models require their own endpoints")
	}
	if entry, ok := lookup("qwen-flash"); ok {
		return entry, nil
	}
	models := account.AvailableOpenAIModels()
	if account.Platform == PlatformDashScope {
		models = account.AvailableMediaModels()
	}
	for _, model := range models {
		if entry, ok := lookup(model.ID); ok {
			return entry, nil
		}
	}
	return aliyun.TextModel{}, errors.New("no supported Alibaba Cloud Chat model in the account whitelist")
}

// Chat Completions uses choices[].delta instead of Responses events. Do not
// treat an empty response, a provider error or an interrupted stream as success.
func (s *AccountTestService) processAliyunTestChat(c *gin.Context, body io.Reader) error {
	scanner := bufio.NewScanner(body)
	var received, finished bool
	for scanner.Scan() {
		line, ok := extractOpenAIStreamPayloadLine(scanner.Text())
		if !ok || line == "" {
			continue
		}
		if line == "[DONE]" {
			finished = true
			break
		}
		if !gjson.Valid(line) {
			return s.sendErrorAndEnd(c, "Invalid Chat Completions response")
		}
		chunk := gjson.Parse(line)
		if chunk.Get("error").Exists() || chunk.Get("code").String() != "" {
			return s.sendErrorAndEnd(c, firstNonEmpty(chunk.Get("error.message").String(), chunk.Get("message").String(), "Alibaba Cloud Chat request failed"))
		}
		choice := chunk.Get("choices.0")
		if !choice.Exists() {
			continue
		}
		if choice.Get("finish_reason").String() != "" {
			finished = true
		}
		text := choice.Get("delta.content").String()
		if message := choice.Get("message.content"); message.Exists() {
			text = message.String()
			finished = true
		}
		if text != "" {
			s.sendEvent(c, TestEvent{Type: "content", Text: text})
			received = true
		}
		// Thinking models can exhaust the small probe budget before producing
		// a visible answer. Avoid exposing their reasoning in test logs.
		if choice.Get("delta.reasoning_content").String() != "" {
			received = true
		}
	}
	if err := scanner.Err(); err != nil {
		return s.sendErrorAndEnd(c, fmt.Sprintf("Chat stream read error: %s", err))
	}
	if !received || !finished {
		return s.sendErrorAndEnd(c, "Missing or incomplete Chat Completions response")
	}
	s.sendEvent(c, TestEvent{Type: "test_complete", Success: true})
	return nil
}
