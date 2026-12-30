package service

import (
	"fmt"
	"slices"
	"strings"
)

// The unified API can price these models by output duration. For Wan 2.7
// reference generation, only accept image inputs: reference video is billed
// separately by the supplier and needs a separate reservation.
// https://help.aliyun.com/zh/model-studio/video-generate-edit-model
var dashScopeVideoModels = []string{
	"wan3.0-video", "wan3.0-video-prime",
	"happyhorse-1.1-t2v", "happyhorse-1.1-i2v", "happyhorse-1.1-r2v",
	"happyhorse-1.0-t2v", "happyhorse-1.0-i2v", "happyhorse-1.0-r2v",
	"wan2.7-t2v", "wan2.7-t2v-2026-06-12", "wan2.7-t2v-2026-04-25",
	"wan2.7-i2v", "wan2.7-i2v-2026-04-25", "wan2.7-r2v", "wan2.7-r2v-2026-06-12",
}

func isDashScopeVideoModel(model string) bool {
	return IsHappyWanModel(model) || slices.Contains(dashScopeVideoModels, strings.ToLower(strings.TrimSpace(model)))
}

// Adapt gateway media roles without mutating the request used for retries.
// See the individual endpoint references linked in the public API guide.
func prepareDashScopeVideoInput(req VideoGenerationRequest, input map[string]any) error {
	model := strings.ToLower(strings.TrimSpace(req.Model))
	if !slices.Contains(dashScopeVideoModels, model) || strings.HasPrefix(model, "wan3.") {
		return nil
	}
	horse := strings.HasPrefix(model, "happyhorse-")
	minSeconds := 2
	if horse {
		minSeconds = 3
	}
	if req.Duration != 0 && (req.Duration < minSeconds || req.Duration > 15) {
		return &InvalidMediaRequestError{Message: fmt.Sprintf("%s duration must be between %d and 15 seconds", model, minSeconds)}
	}
	resolution := normalizeDashScopeResolution(req.Resolution)
	if resolution != "" && resolution != "720P" && resolution != "1080P" && !(resolution == "480P" && strings.HasPrefix(model, "happyhorse-1.1-")) {
		return &InvalidMediaRequestError{Message: "unsupported resolution for " + model}
	}
	if req.GenerateAudio != nil || (horse && req.PromptExtend != nil) {
		return &InvalidMediaRequestError{Message: "unsupported generate_audio or prompt_extend option for " + model}
	}
	if !strings.Contains(model, "-i2v") && strings.TrimSpace(req.Prompt) == "" {
		return &InvalidMediaRequestError{Message: "prompt is required for " + model}
	}
	counts := make(map[string]int)
	for _, media := range req.Media {
		counts[media.Type]++
	}
	switch {
	case strings.Contains(model, "-t2v"):
		if len(req.Media) == 0 {
			return nil
		}
		if horse || len(req.Media) != 1 || counts["reference_audio"] != 1 {
			return &InvalidMediaRequestError{Message: "unsupported media for " + model}
		}
		delete(input, "media")
		input["audio_url"] = req.Media[0].URL
	case strings.Contains(model, "-i2v"):
		if req.Ratio != "" {
			return &InvalidMediaRequestError{Message: model + " derives the aspect ratio from its first frame"}
		}
		first, last, audio := counts["first_frame"], counts["last_frame"], counts["reference_audio"]
		if first != 1 || last > 1 || audio > 1 || first+last+audio != len(req.Media) || (horse && len(req.Media) != 1) {
			return &InvalidMediaRequestError{Message: model + " requires one first_frame and supported optional inputs"}
		}
		if audio == 1 {
			media := slices.Clone(req.Media)
			for i := range media {
				if media[i].Type == "reference_audio" {
					media[i].Type = "driving_audio"
				}
			}
			input["media"] = media
		}
	case strings.Contains(model, "-r2v"):
		maxRefs, maxFrames := 5, 1
		if horse {
			maxRefs, maxFrames = 9, 0
		}
		refs, frames := counts["reference_image"], counts["first_frame"]
		if refs < 1 || refs > maxRefs || frames > maxFrames || refs+frames != len(req.Media) {
			return &InvalidMediaRequestError{Message: fmt.Sprintf("%s requires 1–%d reference_image inputs and supports images only", model, maxRefs)}
		}
	}
	return nil
}
