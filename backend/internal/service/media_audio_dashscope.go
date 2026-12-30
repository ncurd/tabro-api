package service

import (
	"context"
	"errors"
	"net/url"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

const dashScopeSynthesizerPath = "/api/v1/services/audio/tts/SpeechSynthesizer"

// The Qwen-Audio and Fun-ASR Flash HTTP APIs share their input_audio schema.
// Qwen3-ASR uses a different message and parameter schema at the same endpoint.
func dashScopeTranscriptionPayload(model, audio string, req AudioTranscriptionRequest) (map[string]any, error) {
	messages := make([]map[string]any, 0, 2)
	params := map[string]any{}
	if usesDashScopeInputAudio(model) {
		format := dashScopeInputAudioFormat(audio, req.MIMEType)
		if format == "" {
			return nil, &InvalidMediaRequestError{Message: "provide a supported audio file extension or mime_type"}
		}
		if req.EnableITN != nil {
			return nil, &InvalidMediaRequestError{Message: "enable_itn is not supported by this transcription model"}
		}
		params["format"] = format
		if req.Language != "" && req.Language != "auto" {
			params["language_hints"] = []string{req.Language}
		}
		if req.Prompt != "" {
			messages = append(messages, map[string]any{"role": "user", "content": []map[string]string{{"type": "input_text", "text": req.Prompt}}})
		}
		messages = append(messages, map[string]any{"role": "user", "content": []map[string]any{{"type": "input_audio", "input_audio": map[string]string{"data": audio}}}})
	} else {
		if req.Prompt != "" {
			messages = append(messages, map[string]any{"role": "system", "content": []map[string]string{{"text": req.Prompt}}})
		}
		messages = append(messages, map[string]any{"role": "user", "content": []map[string]string{{"audio": audio}}})
		options := map[string]any{}
		if req.Language != "" {
			options["language"] = req.Language
		}
		if req.EnableITN != nil {
			options["enable_itn"] = *req.EnableITN
		}
		params["asr_options"] = options
	}
	return map[string]any{"model": model, "input": map[string]any{"messages": messages}, "parameters": params}, nil
}

func dashScopeInputAudioFormat(audio, mimeType string) string {
	// Input URLs and data URI envelopes have already passed normalizeAudioInput.
	var format string
	if strings.HasPrefix(audio, "data:") {
		mimeType, _, _ = strings.Cut(strings.TrimPrefix(audio, "data:"), ";")
	}
	if mimeType != "" {
		format = strings.TrimPrefix(strings.ToLower(mimeType), "audio/")
		switch format {
		case "x-wav":
			format = "wav"
		case "mpeg":
			format = "mp3"
		case "x-m4a":
			format = "m4a"
		}
	} else if u, err := url.Parse(audio); err == nil {
		format = strings.TrimPrefix(strings.ToLower(path.Ext(u.Path)), ".")
	}
	switch format {
	case "aac", "amr", "avi", "flac", "flv", "m4a", "mkv", "mov", "mp3", "mp4", "mpeg", "ogg", "opus", "wav", "webm", "wma", "wmv":
		return format
	}
	return ""
}

// Provider-created voices have model-prefixed IDs with hyphens. They must
// never bypass the local voice_* ownership and account checks.
var dashScopeSystemVoice = regexp.MustCompile(`^[a-zA-Z0-9_.]+$`)

func (s *MediaGenerationService) SynthesizeDashScopeURLSpeech(ctx context.Context, meta MediaRequestMeta, account *Account, req AzureSpeechRequest) (*ClonedSpeechResult, error) {
	if err := validateQwenAudioAccount(account, req.Model); err != nil {
		return nil, err
	}
	model, err := s.resolveMediaUpstreamModel(ctx, meta, account, req.Model)
	if err != nil {
		return nil, err
	}
	if !IsDashScopeURLSpeechModel(model) {
		return nil, &InvalidMediaRequestError{Message: "unsupported DashScope URL speech model"}
	}
	if req.ResponseFormat != "" && req.ResponseFormat != "url" {
		return nil, &InvalidMediaRequestError{Message: "this model supports only response_format=url"}
	}
	if !dashScopeSystemVoice.MatchString(req.Voice) || strings.HasPrefix(req.Voice, "voice_") {
		return nil, &InvalidMediaRequestError{Message: "voice must be a built-in voice for the selected model"}
	}
	if strings.TrimSpace(req.Input) == "" {
		return nil, &InvalidMediaRequestError{Message: "speech input is required"}
	}
	input := map[string]any{"text": req.Input, "voice": req.Voice}
	endpoint := dashScopeSynthesizerPath
	if model == "qwen3-tts-flash" {
		endpoint = qwenMultimodalPath
		if utf8.RuneCountInString(req.Input) > 600 || req.Speed != 0 && req.Speed != 1 {
			return nil, &InvalidMediaRequestError{Message: "qwen3-tts-flash supports up to 600 characters at normal speed"}
		}
		if req.Language != "" {
			input["language_type"] = qwenSpeechLanguage(req.Language)
		}
	} else {
		if req.Speed != 0 {
			if req.Speed < 0.5 || req.Speed > 2 {
				return nil, &InvalidMediaRequestError{Message: "speed must be between 0.5 and 2"}
			}
			input["rate"] = req.Speed
		}
		if req.Language != "" && req.Language != "auto" {
			input["language_hints"] = []string{req.Language}
		}
	}
	snapshot, err := s.prepareQwenAudioBilling(ctx, meta, account, req.Model, model, MediaJobKindAudioSpeech)
	if err != nil {
		return nil, err
	}
	if mediaSpeechDurationRequired(snapshot) {
		return nil, mediaUnsupportedSpeechDuration("URL-only speech has no measured output duration")
	}
	job, err := s.beginQwenAudioJob(ctx, meta, account, req.Model, MediaJobKindAudioSpeech, nil, snapshot, AliyunSpeechCharacters(req.Input), req.Voice)
	if err != nil {
		return nil, err
	}
	body, err := s.callQwenAudio(ctx, account, endpoint, map[string]any{"model": model, "input": input})
	if err != nil {
		s.failQwenAudioJob(ctx, job)
		return nil, err
	}
	chars := gjson.GetBytes(body, "usage.characters")
	requestID := gjson.GetBytes(body, "request_id").String()
	if chars.Type != gjson.Number || chars.Int() <= 0 || chars.Float() != float64(chars.Int()) || chars.Int() > int64(job.AudioCharacterCount) ||
		ValidateMediaInputURL(gjson.GetBytes(body, "output.audio.url").String(), "audio", false, false) != nil {
		return nil, errors.Join(invalidQwenAudioResponse([]byte("missing or invalid speech URL or usage")), s.retainUncertainSpeechUsage(ctx, job, speechUsageEvidence(requestID, "characters", chars.Int(), false)))
	}
	return s.finishURLSpeech(ctx, job, body, speechUsageEvidence(requestID, "characters", chars.Int(), true))
}
