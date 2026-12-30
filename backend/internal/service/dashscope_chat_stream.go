package service

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
)

// Convert native data events as the existing Chat reader consumes them. Close
// still interrupts the underlying provider read during a disconnect drain.
type dashScopeChatStream struct {
	io.ReadCloser
	scanner  *bufio.Scanner
	buffer   bytes.Buffer
	model    string
	id       string
	created  int64
	finished bool
}

func newDashScopeChatStream(body io.ReadCloser, model string, maxLine int) *dashScopeChatStream {
	scanner := bufio.NewScanner(body)
	if maxLine <= 0 {
		maxLine = defaultMaxLineSize
	}
	scanner.Buffer(make([]byte, 0, 64*1024), maxLine)
	return &dashScopeChatStream{ReadCloser: body, scanner: scanner, model: model, created: time.Now().Unix()}
}

func (s *dashScopeChatStream) Read(p []byte) (int, error) {
	for s.buffer.Len() == 0 {
		if s.finished {
			return 0, io.EOF
		}
		if !s.scanner.Scan() {
			if err := s.scanner.Err(); err != nil {
				return 0, err
			}
			return 0, errors.New("DashScope Chat ended without terminal usage")
		}
		payload, ok := extractOpenAIStreamPayloadLine(s.scanner.Text())
		if !ok || payload == "" || payload == "[DONE]" {
			continue
		}
		chunk, err := s.convertChunk(payload)
		if err != nil {
			return 0, err
		}
		if chunk == nil {
			continue
		}
		line, err := apicompat.ChatChunkToSSE(*chunk)
		if err != nil {
			return 0, err
		}
		s.buffer.WriteString(line)
	}
	return s.buffer.Read(p)
}

type dashScopeChatEvent struct {
	ID      string `json:"request_id"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Output  struct {
		Choices []struct {
			Message      apicompat.ChatMessage `json:"message"`
			FinishReason string                `json:"finish_reason"`
		} `json:"choices"`
	} `json:"output"`
	Usage struct {
		Input        *int                        `json:"input_tokens"`
		Output       *int                        `json:"output_tokens"`
		Details      *apicompat.ChatTokenDetails `json:"prompt_tokens_details"`
		InputDetails *apicompat.ChatTokenDetails `json:"input_tokens_details"`
	} `json:"usage"`
}

func (s *dashScopeChatStream) convertChunk(payload string) (*apicompat.ChatCompletionsChunk, error) {
	var event dashScopeChatEvent
	if err := json.Unmarshal([]byte(payload), &event); err != nil {
		return nil, errors.New("invalid DashScope Chat event")
	}
	if event.Code != "" {
		return nil, fmt.Errorf("DashScope Chat error: %s", sanitizeUpstreamErrorMessage(event.Message))
	}
	if len(event.Output.Choices) != 1 {
		return nil, errors.New("invalid DashScope Chat output")
	}
	if event.ID != "" {
		s.id = event.ID
	}
	choice := event.Output.Choices[0]
	delta := apicompat.ChatDelta{Role: choice.Message.Role}
	if reasoning := choice.Message.ReasoningContent; reasoning != "" {
		delta.ReasoningContent = &reasoning
	}
	content := choice.Message.Content
	if len(content) > 0 && string(content) != "null" {
		var text string
		if content[0] == '[' {
			var parts []struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal(content, &parts); err != nil {
				return nil, errors.New("invalid DashScope Chat text parts")
			}
			var joined strings.Builder
			for _, part := range parts {
				joined.WriteString(part.Text)
			}
			text = joined.String()
		} else if err := json.Unmarshal(content, &text); err != nil {
			return nil, errors.New("invalid DashScope Chat text")
		}
		delta.Content = &text
	}
	chunk := &apicompat.ChatCompletionsChunk{
		ID: s.id, Object: "chat.completion.chunk", Created: s.created, Model: s.model,
		Choices: []apicompat.ChatChunkChoice{{Delta: delta}},
	}
	// Intermediate events carry cumulative counts. Only the final choice can
	// end the usage drain and authorize billing.
	if reason := choice.FinishReason; reason != "" && reason != "null" {
		usage := event.Usage
		if usage.Input == nil || usage.Output == nil || *usage.Input <= 0 || *usage.Output < 0 {
			return nil, errors.New("DashScope Chat terminal usage is missing")
		}
		if usage.Details == nil && usage.InputDetails != nil && (usage.InputDetails.CachedTokens > 0 || usage.InputDetails.CacheWriteTokens > 0) {
			usage.Details = usage.InputDetails
		}
		if d := usage.Details; d != nil && (d.CachedTokens < 0 || d.CacheWriteTokens < 0 || d.CachedTokens > *usage.Input-d.CacheWriteTokens) {
			return nil, errors.New("invalid DashScope Chat cache usage")
		}
		chunk.Choices[0].FinishReason = &reason
		chunk.Usage = &apicompat.ChatUsage{
			PromptTokens: *usage.Input, CompletionTokens: *usage.Output, TotalTokens: *usage.Input + *usage.Output, PromptTokensDetails: usage.Details,
		}
		s.finished = true
	}
	return chunk, nil
}
