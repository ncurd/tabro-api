package aliyun

import (
	"net/url"
	"slices"
	"strings"
)

// Some models can be forwarded directly. The others need DashScope's
// multimodal-generation endpoint on the same workspace.
// https://help.aliyun.com/zh/model-studio/qwen-image-generation-and-editing-api-reference
var imageModels = []string{"qwen-image-3.0-pro", "qwen-image-3.0", "qwen-image-2.1-pro", "qwen-image-2.1-turbo"}
var nativeImageModels = []string{
	"wan2.7-image-pro", "wan2.7-image", "z-image-turbo",
	"qwen-image-2.0-pro", "qwen-image-2.0-pro-2026-06-22", "qwen-image-2.0-pro-2026-04-22", "qwen-image-2.0-pro-2026-03-03",
	"qwen-image-2.0", "qwen-image-2.0-2026-03-03",
}

func IsNativeImageModel(model string) bool {
	return slices.Contains(nativeImageModels, strings.ToLower(strings.TrimSpace(model)))
}

func IsImageModel(model string) bool {
	return slices.Contains(imageModels, strings.ToLower(strings.TrimSpace(model))) || IsNativeImageModel(model)
}

// All supported images have a synchronous DashScope API. Only imageModels
// also support direct OpenAI-compatible requests.
func IsDashScopeImageModel(model string) bool {
	return IsImageModel(model)
}

// DashScope pay-as-you-go services accept the default shared host or a
// regional endpoint. Some APIs require a dedicated workspace.
func dashScopeBeijingEndpoint(rawURL string) (supported, workspace bool) {
	raw := strings.TrimSpace(rawURL)
	if raw == "" {
		return true, false // Default DashScope Beijing host.
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		strings.Contains(raw, "#") || strings.HasSuffix(u.Host, ":") || (u.Port() != "" && u.Port() != "443") {
		return false, false
	}
	switch u.EscapedPath() {
	case "", "/", "/api/v1", "/api/v1/":
	default:
		return false, false
	}
	host := strings.ToLower(u.Hostname())
	if isQianwenBeijingHost(host) {
		return true, true
	}
	for _, suffix := range []string{".aliyuncs.com", ".aliyuncs.cn"} {
		if host == "dashscope"+suffix {
			return true, false
		}
		id, ok := strings.CutSuffix(host, ".cn-beijing.maas"+suffix)
		if ok && id != "" && id != "token-plan" && strings.Trim(id, "abcdefghijklmnopqrstuvwxyz0123456789-") == "" {
			return true, id != "trial"
		}
	}
	return false, false
}

// The older APIs explicitly support the shared Beijing endpoint. The
// Qwen Image 2.1/3.0 APIs also work on Qianwen regional endpoints.
func DashScopeImageModelIDs(rawURL string) []string {
	supported, workspace := dashScopeBeijingEndpoint(rawURL)
	if !supported {
		return nil
	}
	if workspace {
		return slices.Concat(imageModels, nativeImageModels)
	}
	return slices.Clone(nativeImageModels)
}

func SupportsDashScopeImageModel(rawURL, model string) bool {
	supported, workspace := dashScopeBeijingEndpoint(rawURL)
	return supported && (IsNativeImageModel(model) || workspace && IsDashScopeImageModel(model))
}

func IsBeijingImageEndpoint(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || strings.TrimRight(u.Path, "/") != "/compatible-mode/v1" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if isQianwenBeijingHost(host) {
		return true
	}
	return !strings.HasPrefix(host, "token-plan.") && (strings.HasSuffix(host, ".cn-beijing.maas.aliyuncs.com") || strings.HasSuffix(host, ".cn-beijing.maas.aliyuncs.cn"))
}

func CompatibleModelIDs(rawURL string) []string {
	ids := textModelIDs(IsBeijingTextEndpoint(rawURL))
	if IsBeijingImageEndpoint(rawURL) {
		ids = append(ids, imageModels...)
		ids = append(ids, nativeImageModels...)
	}
	return ids
}
