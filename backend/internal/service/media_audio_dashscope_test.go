package service

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestDashScopeHTTPASRUsesDurationAndNativeSchema(t *testing.T) {
	for _, model := range []string{"qwen-audio-3.0-asr-flash", "fun-asr-flash-2026-06-15"} {
		t.Run(model, func(t *testing.T) {
			require.Contains(t, DefaultMediaModels(PlatformDashScope), model)
			require.Equal(t, []string{SpeechTaskTranscription}, implementedSpeechTasks(model))
			quote, _, err := mediaBillingQuoteRequest("/audio/transcriptions", "op", []byte(`{"model":"`+model+`"}`))
			require.NoError(t, err)
			require.Equal(t, "300", string(quote.MaximumUsage["audio_seconds"]))
			svc, upstream, repo, _, _ := newAudioTestService(`{"request_id":"asr-id","output":{"text":"测试转写","sentence":{"text":"转写"}},"usage":{"duration":4}}`)
			billing, prices, ledger, _, meta, account := mediaBillingFixture()
			svc.cfg.RunMode, svc.mediaBilling = config.RunModeStandard, billing
			prices.price = &ChannelModelPricing{BillingMode: BillingModeDuration, PriceUnit: "second", InputAudioPricePerSecond: mediaPricePtr(.25)}
			account.Credentials["api_key"] = "key"
			account.Credentials["base_url"] = "https://workspace.cn-beijing.maas.aliyuncs.com/api/v1/"
			result, err := svc.TranscribeAudio(context.Background(), meta, account, AudioTranscriptionRequest{
				Model: model, AudioURL: "https://example.com/recording.WAV?signature=private", Prompt: "name", Language: "zh",
			})
			require.NoError(t, err)
			require.Equal(t, "测试转写", result.Text)
			require.Equal(t, qwenMultimodalPath, upstream.lastReq.URL.Path)
			require.Equal(t, "input_text", gjson.GetBytes(upstream.lastBody, "input.messages.0.content.0.type").String())
			require.Equal(t, "https://example.com/recording.WAV?signature=private", gjson.GetBytes(upstream.lastBody, "input.messages.1.content.0.input_audio.data").String())
			require.Equal(t, "zh", gjson.GetBytes(upstream.lastBody, "parameters.language_hints.0").String())
			require.Equal(t, "wav", gjson.GetBytes(upstream.lastBody, "parameters.format").String())
			job := repo.jobs[repo.created[0].PublicID]
			require.NotContains(t, string(job.UpstreamResponseJSON), "转写")
			require.NotContains(t, string(job.RequestJSON), "private")
			meters, err := mediaBillingMeters(job)
			require.NoError(t, err)
			require.Equal(t, "4", string(meters["audio_seconds"]))
			require.Equal(t, 1., ledger.commands[job.PublicID].InputCost)
		})
	}
	require.Equal(t, "mp3", dashScopeInputAudioFormat("data:audio/mpeg;base64,QQ==", ""))
	require.Empty(t, dashScopeInputAudioFormat("https://example.com/recording", ""))
}

func TestDashScopeSystemVoicesAndCharacterBilling(t *testing.T) {
	for model, voice := range map[string]string{
		"qwen3-tts-flash": "Cherry", "qwen-audio-3.1-tts-plus": "longanlingxin_v3.1",
		"qwen-audio-3.0-tts-plus": "longanlingxin", "qwen-audio-3.0-tts-flash": "longanfengyue",
		"cosyvoice-v3-plus": "longanyang", "cosyvoice-v3-flash": "longanyang", "cosyvoice-v2": "longxiaochun",
	} {
		t.Run(model, func(t *testing.T) {
			require.Contains(t, DefaultMediaModels(PlatformDashScope), model)
			require.Equal(t, []string{SpeechTaskSynthesisURL}, implementedSpeechTasks(model))
			require.Equal(t, []string{PlatformDashScope}, gatewayPreferredPlatforms(GatewayGroupRequest{Path: "/v1/audio/speech", Model: model}))
			quote, _, err := mediaBillingQuoteRequest("/v1/audio/speech", "op", []byte(`{"model":"`+model+`","input":"你好!"}`))
			require.NoError(t, err)
			require.Equal(t, "5", string(quote.MaximumUsage["audio_characters"]))
			svc, upstream, repo, _, _ := newAudioTestService(`{"request_id":"tts-id","output":{"audio":{"url":"https://example.com/a.wav","data":"private","expires_at":1900000000}},"usage":{"characters":4}}`)
			billing, prices, ledger, _, meta, account := mediaBillingFixture()
			svc.cfg.RunMode, svc.mediaBilling = config.RunModeStandard, billing
			prices.price.BillingMode = BillingModeAudio
			account.Credentials["api_key"] = "key"
			account.Credentials["base_url"] = "https://workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
			result, err := svc.SynthesizeDashScopeURLSpeech(context.Background(), meta, account, AzureSpeechRequest{
				Model: model, Voice: voice, Input: "你好!", Language: "zh", ResponseFormat: "url",
			})
			require.NoError(t, err)
			require.Equal(t, "https://example.com/a.wav", result.URL)
			require.EqualValues(t, 1900000000, *result.ExpiresAt)
			require.Equal(t, voice, result.Voice)
			require.Equal(t, model, gjson.GetBytes(upstream.lastBody, "model").String())
			require.Equal(t, voice, gjson.GetBytes(upstream.lastBody, "input.voice").String())
			if model == "qwen3-tts-flash" {
				require.Equal(t, qwenMultimodalPath, upstream.lastReq.URL.Path)
				require.Equal(t, "Chinese", gjson.GetBytes(upstream.lastBody, "input.language_type").String())
			} else {
				require.Equal(t, dashScopeSynthesizerPath, upstream.lastReq.URL.Path)
				require.Equal(t, "zh", gjson.GetBytes(upstream.lastBody, "input.language_hints.0").String())
			}
			job := repo.jobs[repo.created[0].PublicID]
			require.NotContains(t, string(job.UpstreamResponseJSON), "private")
			meters, err := mediaBillingMeters(job)
			require.NoError(t, err)
			require.Equal(t, "4", string(meters["audio_characters"]))
			require.Equal(t, 1., ledger.commands[job.PublicID].TotalCost)
		})
	}
}

func TestDashScopeSpeechRejectsUnmeasuredAndPrivateVoices(t *testing.T) {
	svc, upstream, repo, account, meta := newAudioTestService(`{"request_id":"missing","output":{"audio":{"url":"https://example.com/a.wav"}}}`)
	for _, req := range []AzureSpeechRequest{
		{Model: "qwen-audio-3.1-tts-flash", Input: "hi", Voice: "longanyang"},
		{Model: "cosyvoice-v3-flash", Input: "hi", Voice: "cosyvoice-v3-flash-other-private"},
		{Model: "cosyvoice-v3-flash", Input: "hi", Voice: "voice_private"},
		{Model: "cosyvoice-v3-flash", Input: "hi", Voice: "longanyang", ResponseFormat: "wav"},
	} {
		_, err := svc.SynthesizeDashScopeURLSpeech(context.Background(), meta, account, req)
		require.Error(t, err)
		require.Nil(t, upstream.lastReq)
	}
	_, err := svc.SynthesizeDashScopeURLSpeech(context.Background(), meta, account, AzureSpeechRequest{Model: "cosyvoice-v3-flash", Voice: "longanyang", Input: "hi"})
	require.Error(t, err)
	require.Equal(t, MediaJobStatusUnknown, repo.jobs[repo.created[0].PublicID].Status)
}
