package service

import (
	"fmt"
	"strings"
)

const happyWanMaxDuration = 45

func validateHappyWanDuration(duration int) error {
	// Zero means omitted in the gateway's unified video request.
	if duration == 0 || duration == -1 || (duration >= 2 && duration <= happyWanMaxDuration) {
		return nil
	}
	return &InvalidMediaRequestError{Message: fmt.Sprintf("HappyWan duration must be -1 or between 2 and %d seconds", happyWanMaxDuration)}
}

// Validate the mapped model: an account or channel can use a custom name.
// https://help.aliyun.com/zh/model-studio/happywan-video-generation-api-reference
func validateHappyWanRequest(req VideoGenerationRequest) error {
	if err := validateHappyWanDuration(req.Duration); err != nil {
		return err
	}
	if req.OutputFormat != "" && req.OutputFormat != "mp4" && req.OutputFormat != "mov" {
		return &InvalidMediaRequestError{Message: "HappyWan output_format must be mp4 or mov"}
	}
	if req.DynamicRange != "" && req.DynamicRange != "sdr" && req.DynamicRange != "hdr" {
		return &InvalidMediaRequestError{Message: "HappyWan dynamic_range must be sdr or hdr"}
	}
	switch req.Ratio {
	case "", "adaptive", "21:9", "16:9", "4:3", "1:1", "3:4", "9:16", "UHD", "DCI":
	default:
		return &InvalidMediaRequestError{Message: "unsupported HappyWan ratio"}
	}
	resolution := normalizeDashScopeResolution(req.Resolution)
	switch resolution {
	case "", "480P", "720P", "1080P":
		if req.DynamicRange == "hdr" || req.Ratio == "UHD" || req.Ratio == "DCI" {
			return &InvalidMediaRequestError{Message: "HappyWan HDR, UHD and DCI require 4K resolution"}
		}
	case "4K":
		if !strings.EqualFold(strings.TrimSpace(req.Model), "happywan-prime") || req.OutputFormat == "mov" {
			return &InvalidMediaRequestError{Message: "4K resolution requires happywan-prime and mp4 output"}
		}
	default:
		return &InvalidMediaRequestError{Message: "unsupported HappyWan resolution"}
	}
	return validateHappyWanMedia(req, resolution)
}

func validateHappyWanMedia(req VideoGenerationRequest, resolution string) error {
	limits := map[string]int{"first_frame": 1, "last_frame": 1, "reference_image": 50, "reference_video": 10, "reference_audio": 10}
	counts := make(map[string]int)
	for _, media := range req.Media {
		limit, ok := limits[media.Type]
		if !ok {
			return &InvalidMediaRequestError{Message: "unsupported HappyWan media type: " + media.Type}
		}
		counts[media.Type]++
		if counts[media.Type] > limit {
			return &InvalidMediaRequestError{Message: fmt.Sprintf("HappyWan accepts at most %d %s inputs", limit, media.Type)}
		}
	}
	frames := counts["first_frame"] + counts["last_frame"]
	if frames > 0 && frames != len(req.Media) {
		return &InvalidMediaRequestError{Message: "HappyWan first_frame and last_frame cannot be combined with reference media"}
	}
	if frames > 0 && resolution == "4K" && (req.Ratio == "UHD" || req.Ratio == "DCI" || req.Ratio == "16:9") {
		return &InvalidMediaRequestError{Message: "HappyWan frame inputs do not support UHD or DCI 4K"}
	}
	switch req.ReferenceTaskType {
	case "", "auto":
	case "reference":
		if frames > 0 || len(req.Media) == 0 {
			return &InvalidMediaRequestError{Message: "HappyWan reference tasks require reference media"}
		}
	case "edit", "extend":
		if counts["reference_video"] == 0 || (req.Ratio != "" && req.Ratio != "adaptive") {
			return &InvalidMediaRequestError{Message: "HappyWan edit and extend require reference_video and adaptive ratio"}
		}
		if req.ReferenceTaskType == "edit" && req.Duration > 0 {
			return &InvalidMediaRequestError{Message: "HappyWan edit requires automatic duration (-1)"}
		}
		if req.ReferenceTaskType == "extend" && counts["reference_video"] != len(req.Media) {
			return &InvalidMediaRequestError{Message: "HappyWan extend only accepts reference_video inputs"}
		}
	default:
		return &InvalidMediaRequestError{Message: "HappyWan reference_task_type must be auto, reference, edit or extend"}
	}
	return nil
}
