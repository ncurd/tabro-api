package aliyun

import (
	"slices"
	"strings"
)

// Native DashScope exposes two different input schemas. Keep the supported
// set explicit: an OpenAI-compatible ID is not evidence of native support.
// https://help.aliyun.com/zh/model-studio/qwen-api-via-dashscope
var dashScopePlainText = []string{
	"qwen-flash", "qwen-plus", "qwen-plus-latest", "qwen-max",
	"qwen3-coder-flash", "qwen3-coder-flash-2025-07-28",
}

var dashScopeMultimodalText = []string{
	"qwen4-max", "qwen3.8-max", "qwen3.8-max-0902", "qwen3.8-flash", "qwen3.8-27b",
	"qwen3.7-max", "qwen3.7-max-2026-06-08", "qwen3.7-plus", "qwen3.7-plus-2026-05-26",
	"qwen3.7-flash", "qwen3.7-flash-2026-07-15",
	"qwen3.6-plus", "qwen3.6-plus-2026-04-02", "qwen3.6-flash", "qwen3.6-flash-2026-04-16",
	"qwen3.6-27b", "qwen3.6-35b-a3b",
	"qwen3.5-plus", "qwen3.5-plus-2026-04-20", "qwen3.5-plus-2026-02-15",
	"qwen3.5-flash", "qwen3.5-flash-2026-02-23",
	"qwen3.5-397b-a17b", "qwen3.5-122b-a10b", "qwen3.5-27b", "qwen3.5-35b-a3b", "qwen3-vl-plus",
}

func IsDashScopeMultimodalTextModel(model string) bool {
	return slices.Contains(dashScopeMultimodalText, strings.ToLower(strings.TrimSpace(model)))
}

func IsDashScopeTextModel(model string) bool {
	return IsDashScopeMultimodalTextModel(model) || slices.Contains(dashScopePlainText, strings.ToLower(strings.TrimSpace(model)))
}

func DashScopeTextModelIDs(rawURL string) []string {
	if supported, _ := dashScopeBeijingEndpoint(rawURL); !supported {
		return nil
	}
	return slices.Concat(dashScopePlainText, dashScopeMultimodalText)
}

func SupportsDashScopeTextModel(rawURL, model string) bool {
	supported, _ := dashScopeBeijingEndpoint(rawURL)
	return supported && IsDashScopeTextModel(model)
}
