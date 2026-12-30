package service

import (
	"context"
	"sort"
	"strings"
	"unicode"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

const SpeechTaskTranscriptionStreaming = "transcription.streaming"
const SpeechTaskTranscriptionStreaming8K = "transcription.streaming.8k"
const SpeechTaskSynthesis = "speech.synthesis"
const SpeechTaskSynthesisURL = "speech.synthesis.url"
const SpeechTaskTranscription = "transcription"

// Both native HTTP protocols accept at most five minutes of audio. Filetrans
// and token-priced models have different admission and settlement requirements.
func isSynchronousDashScopeASR(model string) bool {
	switch model {
	case "qwen3-asr-flash", "qwen3-asr-flash-2026-02-10", "qwen3-asr-flash-2025-09-08":
		return true
	default:
		return usesDashScopeInputAudio(model)
	}
}

func usesDashScopeInputAudio(model string) bool {
	return model == "qwen-audio-3.0-asr-flash" || model == "fun-asr-flash-2026-06-15"
}

// Only include models that support built-in voices and character billing.
func IsDashScopeURLSpeechModel(model string) bool {
	switch model {
	case "qwen3-tts-flash", "qwen-audio-3.1-tts-plus", "qwen-audio-3.0-tts-plus", "qwen-audio-3.0-tts-flash",
		"cosyvoice-v3-plus", "cosyvoice-v3-flash", "cosyvoice-v2":
		return true
	}
	return false
}

func isDashScope8KASR(id string) bool {
	switch id {
	case "paraformer-realtime-8k-v2", "fun-asr-flash-8k-realtime", "fun-asr-flash-8k-realtime-2026-01-28":
		return true
	}
	return false
}

// Only advertise protocols and billing meters implemented by this gateway.
func IsNativeRealtimeASRModel(model string) bool {
	id := strings.ToLower(strings.TrimSpace(model))
	if strings.Contains(id, "-8k") {
		return isDashScope8KASR(id)
	}
	return strings.HasPrefix(id, "paraformer-realtime-") || id == "paraformer-realtime" ||
		strings.HasPrefix(id, "fun-asr") && strings.Contains(id, "realtime") ||
		strings.HasPrefix(id, "qwen-audio-3.0-asr-flash-streaming")
}

func IsQwenRealtimeTTSModel(model string) bool {
	id := strings.ToLower(strings.TrimSpace(model))
	return id == "qwen3-tts-flash-realtime" || strings.HasPrefix(id, "qwen3-tts-flash-realtime-")
}

// Aliyun counts Han characters twice. Do not apply this rule to legacy Azure or cloned voices.
func AliyunSpeechCharacters(text string) int {
	n := 0
	for _, r := range text {
		n++
		if unicode.Is(unicode.Han, r) {
			n++
		}
	}
	return n
}

func implementedSpeechTasks(upstream string) []string {
	if isSynchronousDashScopeASR(upstream) {
		return []string{SpeechTaskTranscription}
	}
	if IsDashScopeURLSpeechModel(upstream) {
		return []string{SpeechTaskSynthesisURL}
	}
	if IsNativeRealtimeASRModel(upstream) {
		if isDashScope8KASR(strings.ToLower(strings.TrimSpace(upstream))) {
			return []string{SpeechTaskTranscriptionStreaming8K}
		}
		return []string{SpeechTaskTranscriptionStreaming}
	}
	if IsQwenRealtimeTTSModel(upstream) {
		return []string{SpeechTaskSynthesis}
	}
	return []string{}
}

// SpeechModelTaskCatalog resolves all advertised aliases with one account lookup per authorized group.
func (s *GatewayService) SpeechModelTaskCatalog(ctx context.Context, models []string) map[string][]string {
	result := make(map[string][]string, len(models))
	for _, model := range models {
		result[model] = []string{}
	}
	if len(models) == 0 || s == nil || s.accountRepo == nil {
		return result
	}
	groups, scoped := GatewayModelGroups(ctx)
	if !scoped {
		if group, ok := ctx.Value(ctxkey.Group).(*Group); ok && group != nil {
			groups = []*Group{group}
		}
	}
	readAccounts := func(group *Group) {
		var accounts []Account
		var err error
		if group != nil {
			accounts, err = s.accountRepo.ListSchedulableByGroupID(ctx, group.ID)
		} else {
			accounts, err = s.accountRepo.ListSchedulable(ctx)
		}
		if err != nil {
			return
		}
		for _, model := range models {
			mapped := model
			if group != nil && s.channelService != nil {
				groupCtx := context.WithValue(ctx, ctxkey.Group, group)
				mapping := s.channelService.ResolveChannelMapping(groupCtx, group.ID, model)
				mapped = firstNonEmpty(mapping.MappedModel, model)
			}
			tasks := map[string]bool{}
			for _, task := range result[model] {
				tasks[task] = true
			}
			for i := range accounts {
				account := &accounts[i]
				if account.Platform != PlatformDashScope || !account.IsModelSupported(mapped) {
					continue
				}
				if group != nil && (group.RequireOAuthOnly && account.Type == AccountTypeAPIKey || group.RequirePrivacySet && !account.IsPrivacySet()) {
					continue
				}
				for _, task := range implementedSpeechTasks(account.GetMappedModel(mapped)) {
					tasks[task] = true
				}
			}
			for task := range tasks {
				if !containsSpeechTask(result[model], task) {
					result[model] = append(result[model], task)
				}
			}
			sort.Strings(result[model])
		}
	}
	if len(groups) == 0 && !scoped {
		readAccounts(nil)
	} else {
		for _, group := range groups {
			if group != nil {
				readAccounts(group)
			}
		}
	}
	return result
}
func containsSpeechTask(tasks []string, task string) bool {
	for _, item := range tasks {
		if item == task {
			return true
		}
	}
	return false
}
