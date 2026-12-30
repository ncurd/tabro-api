package service

import (
	"context"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/aliyun"
)

type dashScopeRequestPathKey struct{}

// WithDashScopeRequestPath makes account selection aware of the API family.
// Otherwise an unrestricted audio/video account could win the scheduling
// race for a chat or image alias configured on a different account.
func WithDashScopeRequestPath(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, dashScopeRequestPathKey{}, path)
}

// Account model mappings are public aliases. Both the endpoint and protocol
// checks must run on the supplier ID after resolving them.
func (a *Account) supportsDashScopeEndpoint(upstream string) bool {
	raw := a.GetCredential("base_url")
	switch {
	case IsHappyWanModel(upstream):
		return supportsHappyWanEndpoint(a)
	case aliyun.IsDashScopeImageModel(upstream):
		return aliyun.SupportsDashScopeImageModel(raw, upstream)
	case aliyun.IsDashScopeTextModel(upstream):
		return aliyun.SupportsDashScopeTextModel(raw, upstream)
	}
	if _, known := aliyun.LookupTextModel(upstream); known {
		return false
	}
	// Preserve custom audio/video deployments and their existing validation.
	return true
}

func dashScopeModelPath(upstream string) string {
	id := strings.ToLower(strings.TrimSpace(upstream))
	switch {
	case aliyun.IsDashScopeImageModel(id):
		return "/v1/images/generations"
	case aliyun.IsDashScopeTextModel(id):
		return "/v1/chat/completions"
	case isDashScopeVideoModel(id):
		return "/v1/videos/generations"
	case isSynchronousDashScopeASR(id), IsNativeRealtimeASRModel(id):
		return "/v1/audio/transcriptions"
	case IsDashScopeURLSpeechModel(id), IsQwenRealtimeTTSModel(id), id == QwenVoiceCloneModel:
		return "/v1/audio/speech"
	case id == QwenVoiceEnrollmentModel:
		return "/v1/audio/voices"
	default:
		return ""
	}
}

// SupportsDashScopeRequest restricts the shared chat and image routes to native
// adapters. Never let an unrestricted audio/video account catch arbitrary text.
func (a *Account) SupportsDashScopeRequest(path, model string) bool {
	if a == nil || a.Platform != PlatformDashScope || !a.IsModelSupported(model) {
		return false
	}
	kind := dashScopeModelPath(a.GetMappedModel(model))
	switch {
	case strings.HasSuffix(path, "/chat/completions"):
		return a.Type == AccountTypeAPIKey && kind == "/v1/chat/completions"
	case strings.HasSuffix(path, "/images/generations"):
		return a.Type == AccountTypeAPIKey && kind == "/v1/images/generations"
	default:
		return kind != "/v1/chat/completions" && kind != "/v1/images/generations"
	}
}
