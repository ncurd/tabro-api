package service

import (
	"slices"
	"sort"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/aliyun"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

// IsRetiredModel filters catalog suggestions by upstream lifecycle, not request
// authorization. Check mapping targets so aliases to supported models still work.
// Third-party Claude channels have independent retirement schedules.
func (a *Account) IsRetiredModel(model string) bool {
	if a == nil {
		return false
	}
	model = strings.ToLower(strings.TrimSpace(model))
	switch a.Platform {
	case PlatformOpenAI:
		return openai.IsRetiredModel(model, a.IsOAuth())
	case PlatformGemini:
		return model == "gemini-2.0-flash" || model == "gemini-2.0-flash-001"
	case PlatformAnthropic:
		if a.Type == AccountTypeBedrock {
			// All-region Bedrock EOL 2026-06-19. Other legacy Claude
			// models have region-specific schedules and remain configurable.
			return model == "claude-3-5-haiku-20241022" || model == "anthropic.claude-3-5-haiku-20241022-v1:0" || model == "us.anthropic.claude-3-5-haiku-20241022-v1:0"
		}
		// https://platform.claude.com/docs/en/about-claude/model-deprecations
		switch model {
		case "claude-3-5-sonnet-20241022", "claude-3-5-sonnet-20240620",
			"claude-3-5-haiku-20241022", "claude-3-opus-20240229",
			"claude-3-sonnet-20240229", "claude-3-haiku-20240307",
			"claude-3-7-sonnet-20250219", "claude-sonnet-4-20250514",
			"claude-opus-4-20250514", "claude-opus-4-1-20250805",
			"claude-2.1", "claude-2.0", "claude-instant-1.2":
			return true
		}
	}
	return false
}

// AvailableOpenAIModels lists the account's usable defaults or configured aliases.
func (a *Account) AvailableOpenAIModels() []openai.Model {
	defaults := openai.ModelsForAccount(a.IsOAuth())
	if a.Type == AccountTypeAPIKey && aliyun.IsCompatibleBaseURL(a.GetCredential("base_url")) {
		defaults = make([]openai.Model, 0)
		for _, id := range aliyun.CompatibleModelIDs(a.GetCredential("base_url")) {
			defaults = append(defaults, openai.Model{ID: id, Object: "model", OwnedBy: "aliyun", Type: "model", DisplayName: id})
		}
	}
	mapping := a.GetModelMapping()
	if a.IsOpenAIPassthroughEnabled() || len(mapping) == 0 {
		return defaults
	}
	metadata := make(map[string]openai.Model, len(defaults))
	for _, model := range defaults {
		metadata[model.ID] = model
	}
	models := make([]openai.Model, 0, len(mapping))
	for requested, upstream := range mapping {
		if a.IsRetiredModel(upstream) {
			continue
		}
		model, ok := metadata[requested]
		if !ok {
			model = openai.Model{ID: requested, Object: "model", Type: "model", DisplayName: requested}
		}
		models = append(models, model)
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models
}

var happyWanModels = []string{"happywan", "happywan-prime", "happywan-prime-us"}

// IsHappyWanModel only recognizes documented IDs. Resolve provider aliases
// before applying HappyWan-specific request constraints.
func IsHappyWanModel(model string) bool {
	return slices.Contains(happyWanModels, strings.ToLower(strings.TrimSpace(model)))
}

// DefaultMediaModels is a suggestion catalog; configured account mappings take precedence.
func DefaultMediaModels(platform string) []string {
	switch platform {
	case PlatformDashScope:
		return slices.Concat(happyWanModels, dashScopeVideoModels, []string{
			"qwen3-asr-flash", "qwen-audio-3.0-asr-flash", "fun-asr-flash-2026-06-15",
			"paraformer-realtime-v2", "fun-asr-realtime", "fun-asr-realtime-2026-02-28",
			"fun-asr-mtl-realtime-2025-12-10", "qwen-audio-3.0-asr-flash-streaming",
			"paraformer-realtime-8k-v2", "fun-asr-flash-8k-realtime", "fun-asr-flash-8k-realtime-2026-01-28",
			"qwen3-tts-vc-2026-01-22", "qwen3-tts-flash-realtime", "qwen3-tts-flash",
			"qwen-audio-3.1-tts-plus", "qwen-audio-3.0-tts-plus", "qwen-audio-3.0-tts-flash",
			"cosyvoice-v3-plus", "cosyvoice-v3-flash", "cosyvoice-v2",
		})
	case PlatformVolcengineArk:
		return []string{"doubao-seedance-2-0-260128", "doubao-seedance-2-5-260628"}
	case PlatformAzureSpeech:
		return []string{"azure-tts"}
	default:
		return nil
	}
}

func (a *Account) AvailableMediaModels() []openai.Model {
	ids := DefaultMediaModels(a.Platform)
	if a.Platform == PlatformDashScope {
		raw := a.GetCredential("base_url")
		// Shared endpoints omit workspace-only releases from suggestions.
		// Keep explicit legacy Wan 3.0 aliases and custom proxies intact.
		if !supportsHappyWanEndpoint(a) {
			ids = slices.DeleteFunc(ids, func(id string) bool { return strings.HasPrefix(id, "wan3.0-video") })
		}
		ids = append(ids, aliyun.DashScopeImageModelIDs(raw)...)
		ids = append(ids, aliyun.DashScopeTextModelIDs(raw)...)
	}
	if mapping := a.GetModelMapping(); len(mapping) > 0 {
		ids = make([]string, 0, len(mapping))
		for model := range mapping {
			ids = append(ids, model)
		}
		sort.Strings(ids)
	}
	models := make([]openai.Model, 0, len(ids))
	for _, id := range ids {
		if a.Platform == PlatformDashScope && !a.IsModelSupported(id) {
			continue
		}
		models = append(models, openai.Model{ID: id, Object: "model", Type: "model", DisplayName: id, OwnedBy: a.Platform})
	}
	return models
}
