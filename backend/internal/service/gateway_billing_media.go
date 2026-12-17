package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// Admission and submission must agree on explicit defaults. HappyWan edits
// require automatic duration even when the client omits the field.
func (req *VideoGenerationRequest) applyCentralDefaults() {
	if req.Duration == 0 {
		req.Duration = 5
		if IsHappyWanModel(req.Model) && req.ReferenceTaskType == "edit" {
			req.Duration = -1
		}
	}
	if req.Resolution == "" {
		req.Resolution = "720P"
	}
}

func automaticVideoDurationBound(model string) int {
	switch {
	case IsHappyWanModel(model):
		return happyWanMaxDuration
	case strings.HasPrefix(model, "doubao-seedance-2-0"):
		return 15
	default:
		return 0
	}
}

func mediaBillingQuoteRequest(path, operationID string, body []byte) (bc.QuoteRequest, bool, error) {
	path = strings.TrimPrefix(path, "/v1")
	q := bc.QuoteRequest{OperationID: operationID, ServiceTier: "default", RequestPayloadHash: HashUsageRequestPayload(append([]byte(path+"\x00"), body...))}
	switch path {
	case "/videos/generations", "/audio/transcriptions", "/audio/transcriptions/stream", "/audio/voices", "/audio/speech", "/audio/speech/jobs":
	default:
		return q, false, nil
	}
	if !json.Valid(body) {
		return q, true, bc.ErrConflict
	}
	model := strings.TrimSpace(gjson.GetBytes(body, "model").String())
	if model == "" {
		return q, true, fmt.Errorf("model is required")
	}
	q.ProductKey = "ai:" + model
	q.MaximumUsage = map[string]bc.Decimal{"request_count": "1"}
	switch path {
	case "/videos/generations":
		var req VideoGenerationRequest
		if json.Unmarshal(body, &req) != nil {
			return q, true, bc.ErrConflict
		}
		req.applyCentralDefaults()
		duration := req.Duration
		if IsHappyWanModel(model) {
			if err := validateHappyWanDuration(duration); err != nil {
				return q, true, NewBillingRequestError(BillingRequestInvalid, err.Error(), err)
			}
		}
		if duration == -1 {
			duration = automaticVideoDurationBound(model)
		}
		if duration <= 0 || duration > 3600 {
			return q, true, fmt.Errorf("video duration requires an enforced positive bound")
		}
		q.MaximumUsage["video_seconds"] = bc.Decimal(strconv.Itoa(duration))
		q.ServiceTier = normalizeMediaBillingTier(req.Resolution)
	case "/audio/transcriptions":
		// Only the realtime Flash family is accepted by the service. Its documented
		// provider limit is one file of at most five minutes; file-trans is separate.
		if model != "qwen3-asr-flash" && model != "qwen3-asr-flash-2026-02-10" && model != "qwen3-asr-flash-2025-09-08" {
			return q, true, fmt.Errorf("audio model has no verified duration bound")
		}
		q.MaximumUsage["audio_seconds"] = "300"
	case "/audio/transcriptions/stream":
		// The relay enforces this limit on both wall time and raw PCM samples.
		q.MaximumUsage["audio_seconds"] = "600"
	case "/audio/voices":
		q.ProductKey = "ai:" + QwenVoiceEnrollmentModel
	case "/audio/speech", "/audio/speech/jobs":
		input := gjson.GetBytes(body, "input").String()
		if len([]rune(input)) == 0 {
			return q, true, fmt.Errorf("speech input is required")
		}
		characters := len([]rune(input))
		if IsQwenRealtimeTTSModel(model) || model != "azure-tts" && !strings.HasPrefix(model, "qwen3-tts-vc") && !strings.HasPrefix(gjson.GetBytes(body, "voice").String(), "voice_") {
			characters = AliyunSpeechCharacters(input)
		}
		q.MaximumUsage["audio_characters"] = bc.Decimal(strconv.Itoa(characters))
	}
	return q, true, nil
}

// Persisted media jobs contain only the frozen quote and operation identity.
// A worker never needs to retain an end-user bearer token to settle the result.
func handoffMediaExecution(ctx context.Context) {
	if e := bc.ExecutionFromContext(ctx); e != nil {
		e.MarkHandedOff()
	}
}

func exactPositiveMediaQuantity(value gjson.Result) (decimal.Decimal, error) {
	raw := value.Raw
	if value.Type == gjson.String {
		raw = value.String()
	}
	v, err := decimal.NewFromString(raw)
	if err != nil || !v.IsPositive() {
		return decimal.Zero, ErrMediaUsageIncomplete
	}
	return v, nil
}
func mediaBillingMeters(job *MediaGenerationJob) (map[string]bc.Decimal, error) {
	usage := map[string]bc.Decimal{"request_count": "1"}
	body := job.UpstreamResponseJSON
	switch job.Kind {
	case MediaJobKindVideoGeneration:
		duration := gjson.GetBytes(body, "duration")
		if job.Provider == MediaProviderDashScope {
			duration = job.dashScopeOutputVideoDuration(body)
		} else if !duration.Exists() {
			duration = gjson.GetBytes(body, "usage.duration")
		}
		value, err := exactPositiveMediaQuantity(duration)
		if err != nil && job.Provider == MediaProviderVolcengineArk {
			frames, e1 := exactPositiveMediaQuantity(gjson.GetBytes(body, "frames"))
			fps, e2 := exactPositiveMediaQuantity(gjson.GetBytes(body, "framespersecond"))
			if e1 == nil && e2 == nil {
				value = frames.DivRound(fps, 12)
				err = nil
			}
		}
		if err != nil {
			return nil, err
		}
		usage["video_seconds"] = bc.Decimal(value.String())
	case MediaJobKindAudioSpeech:
		var snapshot MediaBillingSnapshot
		if len(job.BillingSnapshotJSON) > 0 && json.Unmarshal(job.BillingSnapshotJSON, &snapshot) == nil && snapshot.Price.Mode == BillingModeDuration && snapshot.Price.Unit == mediaUnitOutputAudioSecond && !shadowSpeechUsesCharacterQuote(snapshot.Center) {
			value, err := exactPositiveMediaQuantity(gjson.GetBytes(body, "usage.audio_seconds"))
			if err != nil {
				return nil, err
			}
			usage["audio_seconds"] = bc.Decimal(value.String())
			break
		}
		value, err := exactPositiveMediaQuantity(gjson.GetBytes(body, "usage.characters"))
		if err != nil && job.AudioCharacterCount > 0 {
			value = decimal.NewFromInt(int64(job.AudioCharacterCount))
			err = nil
		}
		if err != nil {
			return nil, err
		}
		usage["audio_characters"] = bc.Decimal(value.String())
	case MediaJobKindAudioTranscription:
		value, err := exactPositiveMediaQuantity(gjson.GetBytes(body, "usage.seconds"))
		if err != nil {
			return nil, err
		}
		usage["audio_seconds"] = bc.Decimal(value.String())
	case MediaJobKindVoiceClone:
	default:
		return nil, ErrMediaUsageIncomplete
	}
	return usage, nil
}
