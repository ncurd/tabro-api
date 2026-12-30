// Package aliyun contains the documented Model Studio text model inventory.
// Capability data is independent of pricing so absent prices never become free.
package aliyun

import (
	_ "embed"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
)

//go:embed text_models.json
var catalogJSON []byte

const QwenOmniFlash = "qwen3.8-omni-flash"

type TextModel struct {
	ID                         string `json:"id"`
	ContextWindow              int64  `json:"context_window"`
	MaxInputTokens             int64  `json:"max_input_tokens"`
	ReserveContextForInput     bool   `json:"reserve_context_for_input,omitempty"`
	MaxOutputTokens            int64  `json:"max_output_tokens"`
	NonThinkingMaxOutputTokens int64  `json:"non_thinking_max_output_tokens,omitempty"`
	ThinkingMaxOutputTokens    int64  `json:"thinking_max_output_tokens,omitempty"`
	// Some providers document an enforceable Chat Completions limit but
	// publish no model output maximum. Keep those concepts separate.
	ChatOutputLimit         bool   `json:"chat_output_limit,omitempty"`
	ChatDefaultOutputTokens int64  `json:"chat_default_output_tokens,omitempty"`
	BeijingOnly             bool   `json:"beijing_only,omitempty"`
	Source                  string `json:"source"`
	Notes                   string `json:"notes,omitempty"`
	DefaultSuggestion       bool   `json:"default_suggestion"`
}

var textModels = func() []TextModel {
	var models []TextModel
	if err := json.Unmarshal(catalogJSON, &models); err != nil {
		panic("invalid bundled Aliyun model catalogue: " + err.Error())
	}
	return models
}()

var textModelIndex = func() map[string]int {
	index := make(map[string]int, len(textModels))
	for i, model := range textModels {
		index[strings.ToLower(model.ID)] = i
	}
	return index
}()

// LookupTextModel accepts exact documented IDs and explicit Model Studio
// namespaces. Dates, suffixes and arbitrary user aliases are never inferred.
func LookupTextModel(model string) (TextModel, bool) {
	id := strings.ToLower(strings.TrimSpace(model))
	id = strings.TrimPrefix(id, "models/")
	for _, prefix := range []string{"aliyun/", "dashscope/"} {
		if strings.HasPrefix(id, prefix) {
			id = strings.TrimPrefix(id, prefix)
			break
		}
	}
	if i, ok := textModelIndex[id]; ok {
		return textModels[i], true
	}
	return TextModel{}, false
}

// ChatLimitField is only used after an exact catalogue lookup. The OpenAI
// compatible endpoint still uses max_tokens for several direct suppliers and
// task-specific models. See https://help.aliyun.com/zh/model-studio/qwen-api-via-openai-chat-completions
func (m TextModel) ChatLimitField() string {
	if strings.Contains(m.ID, "/") {
		if strings.HasPrefix(m.ID, "ZHIPU/") || (strings.HasPrefix(m.ID, "MiniMax/") && m.ID != "MiniMax/MiniMax-M2.1") {
			return "max_completion_tokens"
		}
		return "max_tokens"
	}
	for _, prefix := range []string{
		"qwen4-max", "qwen4.0-max", "qwen3.8-max", "qwen3.7-max",
		"qwen3.7-plus", "qwen3.6-plus", "qwen3.5-plus",
		"qwen3.8-flash", "qwen3.7-flash", "qwen3.6-flash", "qwen3.5-flash",
		"glm-5", "deepseek-v4", "kimi-k", "MiniMax-M2.5",
	} {
		if strings.HasPrefix(m.ID, prefix) {
			return "max_completion_tokens"
		}
	}
	return "max_tokens"
}

func DefaultTextModelIDs() []string {
	return textModelIDs(true)
}

func textModelIDs(includeBeijing bool) []string {
	ids := make([]string, 0, len(textModels))
	for _, model := range textModels {
		if model.DefaultSuggestion && (includeBeijing || !model.BeijingOnly) {
			ids = append(ids, model.ID)
		}
	}
	return ids
}

// Qianwen regional endpoints select a workspace using the API key.
// https://platform.qianwenai.com/docs/developer-guides/getting-started/regions
const qianwenRegionalHostPattern = `((cn-beijing|ap-southeast-1|eu-central-1|ap-northeast-1|cn-hongkong|us-east-1)\.)?maas\.qianwenaiapi\.com`

// CompatibleHostPattern is shared with the case-insensitive PostgreSQL
// account filter. Callers must match the entire hostname.
const CompatibleHostPattern = `(([a-z0-9-]+\.)*(dashscope(-intl|-us)?|maas)\.aliyuncs\.(com|cn)|` + qianwenRegionalHostPattern + `|token-plan\.maas\.qianwenaiapi\.com)`

var compatibleHost = regexp.MustCompile("^" + CompatibleHostPattern + "$")
var qianwenRegionalHost = regexp.MustCompile("^" + qianwenRegionalHostPattern + "$")

// IsQianwenRegionalHost excludes the separate Token Plan subscription service.
func IsQianwenRegionalHost(host string) bool {
	return qianwenRegionalHost.MatchString(strings.ToLower(host))
}

func isQianwenBeijingHost(host string) bool {
	return host == "cn-beijing.maas.qianwenaiapi.com" || host == "maas.qianwenaiapi.com"
}

// Beijing pay-as-you-go accounts can use the regional workspace endpoint
// or the original DashScope host. Subscription endpoints have other lists.
func IsBeijingTextEndpoint(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if isQianwenBeijingHost(host) {
		return true
	}
	for _, suffix := range []string{".aliyuncs.com", ".aliyuncs.cn"} {
		if host == "dashscope"+suffix || (strings.HasSuffix(host, ".cn-beijing.maas"+suffix) && !strings.HasPrefix(host, "token-plan.")) {
			return true
		}
	}
	return false
}

// IsCompatibleBaseURL recognizes official DashScope endpoints by hostname,
// rather than matching a provider name embedded in an unrelated URL.
func IsCompatibleBaseURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return false
	}
	return compatibleHost.MatchString(strings.ToLower(u.Hostname()))
}
