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

func IsBeijingImageEndpoint(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || strings.TrimRight(u.Path, "/") != "/compatible-mode/v1" {
		return false
	}
	host := strings.ToLower(u.Hostname())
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
