package service

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestDashScopeVideoModelCatalogAndProviderInputs(t *testing.T) {
	mixed := append(routingTestCandidate(4, PlatformOpenAI).Accounts, routingTestCandidate(3, PlatformDashScope).Accounts...)
	for _, model := range []string{
		"happyhorse-1.1-t2v", "happyhorse-1.1-i2v", "happyhorse-1.1-r2v",
		"happyhorse-1.0-t2v", "happyhorse-1.0-i2v", "happyhorse-1.0-r2v",
		"wan2.7-t2v", "wan2.7-t2v-2026-06-12", "wan2.7-t2v-2026-04-25",
		"wan2.7-i2v", "wan2.7-i2v-2026-04-25", "wan2.7-r2v", "wan2.7-r2v-2026-06-12",
	} {
		t.Run(model, func(t *testing.T) {
			require.Contains(t, DefaultMediaModels(PlatformDashScope), model)
			platform, err := gatewayModelPlatform(context.Background(), &Group{Platform: PlatformAll}, mixed, model, nil)
			require.NoError(t, err)
			require.Equal(t, PlatformDashScope, platform)
			req := VideoGenerationRequest{Model: model, Prompt: "a cat", Duration: 5, Resolution: "720p"}
			switch {
			case strings.Contains(model, "-i2v"):
				req.Media = []VideoGenerationMedia{{Type: "first_frame", URL: "https://example.com/cat.jpg"}}
			case strings.Contains(model, "-r2v"):
				req.Media = []VideoGenerationMedia{{Type: "reference_image", URL: "https://example.com/cat.jpg"}}
			}
			if strings.HasPrefix(model, "wan2.7-") && !strings.Contains(model, "-r2v") {
				req.Media = append(req.Media, VideoGenerationMedia{Type: "reference_audio", URL: "https://example.com/audio.mp3"})
			}
			body, err := buildDashScopeVideoRequest(req)
			require.NoError(t, err)
			require.Equal(t, model, gjson.GetBytes(body, "model").String())
			require.Equal(t, "720P", gjson.GetBytes(body, "parameters.resolution").String())
			if strings.HasPrefix(model, "wan2.7-t2v") {
				require.False(t, gjson.GetBytes(body, "input.media").Exists())
				require.Equal(t, "https://example.com/audio.mp3", gjson.GetBytes(body, "input.audio_url").String())
			}
			if strings.HasPrefix(model, "wan2.7-i2v") {
				require.Equal(t, "driving_audio", gjson.GetBytes(body, "input.media.1.type").String())
				require.Equal(t, "reference_audio", req.Media[1].Type)
			}
		})
	}
	require.False(t, isDashScopeVideoModel("wan2.7-i2v-invented"))
}

func TestDashScopeVideoModelInvalidOptions(t *testing.T) {
	for _, req := range []VideoGenerationRequest{
		{Model: "happyhorse-1.1-t2v", Prompt: "cat", Duration: 2},
		{Model: "happyhorse-1.1-i2v", Prompt: "cat"},
		{Model: "happyhorse-1.0-t2v", Prompt: "cat", Resolution: "480P"},
		{Model: "wan2.7-t2v", Prompt: "cat", Resolution: "480P"},
		{Model: "wan2.7-r2v", Prompt: "cat", Media: []VideoGenerationMedia{{Type: "reference_video", URL: "https://example.com/clip.mp4"}}},
		{Model: "wan2.7-i2v", Media: []VideoGenerationMedia{{Type: "last_frame", URL: "https://example.com/cat.jpg"}}},
	} {
		_, err := buildDashScopeVideoRequest(req)
		var invalid *InvalidMediaRequestError
		require.ErrorAs(t, err, &invalid)
	}
}
