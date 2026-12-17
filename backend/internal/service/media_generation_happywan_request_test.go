package service

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestBuildHappyWanVideoRequest(t *testing.T) {
	var req VideoGenerationRequest
	require.NoError(t, json.Unmarshal([]byte(`{
		"model":"happywan-prime", "prompt":"Follow the boat",
		"reference_task_type":"reference", "duration":45, "ratio":"DCI", "resolution":"4k",
		"dynamic_range":"hdr", "generate_audio":false, "watermark":false,
		"return_last_frame":true, "output_format":"mp4", "seed":7, "prompt_extend":true,
		"media":[
			{"type":"reference_image","url":"data:image/heic;base64,aW1hZ2U="},
			{"type":"reference_video","url":"https://example.com/boat.mov"},
			{"type":"reference_audio","url":"data:audio/mp3;base64,YXVkaW8="}
		]
	}`), &req))
	body, err := buildDashScopeVideoRequest(req)
	require.NoError(t, err)
	require.JSONEq(t, `{
		"model":"happywan-prime",
		"input":{"prompt":"Follow the boat","media":[
			{"type":"reference_image","url":"data:image/heic;base64,aW1hZ2U="},
			{"type":"reference_video","url":"https://example.com/boat.mov"},
			{"type":"reference_audio","url":"data:audio/mp3;base64,YXVkaW8="}
		]},
		"parameters":{
			"reference_task_type":"reference", "duration":45, "ratio":"DCI", "resolution":"4K",
			"dynamic_range":"hdr", "audio":false, "watermark":false,
			"return_last_frame":true, "output_format":"mp4"
		}
	}`, string(body))

	req.Model, req.Media = "wan3.0-video", nil
	req.Resolution, req.Ratio, req.Duration = "720P", "16:9", 5
	body, err = buildDashScopeVideoRequest(req)
	require.NoError(t, err)
	require.JSONEq(t, `{"duration":5,"resolution":"720P","ratio":"16:9","audio":false,"watermark":false,"seed":7,"prompt_extend":true}`, gjson.GetBytes(body, "parameters").Raw)
}

func TestHappyWanVideoTaskModes(t *testing.T) {
	frame := VideoGenerationMedia{Type: "last_frame", URL: "https://example.com/end.jpg"}
	image := VideoGenerationMedia{Type: "reference_image", URL: "https://example.com/ref.png"}
	video := VideoGenerationMedia{Type: "reference_video", URL: "https://example.com/ref.mov"}
	audio := VideoGenerationMedia{Type: "reference_audio", URL: "data:audio/wav;base64,YXVkaW8="}
	for _, req := range []VideoGenerationRequest{
		{Model: "happywan", Prompt: "A boat at sea", Duration: 2},
		{Model: "happywan-prime-us", ReferenceTaskType: "auto", Media: []VideoGenerationMedia{frame}},
		{Model: "happywan", ReferenceTaskType: "edit", Media: []VideoGenerationMedia{video, image, audio}, Duration: -1, Ratio: "adaptive", OutputFormat: "mov"},
		{Model: "happywan-prime", ReferenceTaskType: "extend", Media: []VideoGenerationMedia{video}},
		{Model: "happywan", ReferenceTaskType: "reference", Media: slices.Concat(slices.Repeat([]VideoGenerationMedia{image}, 50), slices.Repeat([]VideoGenerationMedia{video}, 10), slices.Repeat([]VideoGenerationMedia{audio}, 10))},
	} {
		body, err := buildDashScopeVideoRequest(req)
		require.NoError(t, err, req.ReferenceTaskType)
		require.Equal(t, req.ReferenceTaskType, gjson.GetBytes(body, "parameters.reference_task_type").String())
		require.Equal(t, req.OutputFormat, gjson.GetBytes(body, "parameters.output_format").String())
		require.Equal(t, int64(req.Duration), gjson.GetBytes(body, "parameters.duration").Int())
		require.Equal(t, len(req.Media), len(gjson.GetBytes(body, "input.media").Array()))
		require.False(t, gjson.GetBytes(body, "parameters.audio").Exists())
	}
}

func TestHappyWanRejectsInvalidVideoOptionsAndMedia(t *testing.T) {
	frame := VideoGenerationMedia{Type: "first_frame", URL: "https://example.com/start.jpg"}
	video := VideoGenerationMedia{Type: "reference_video", URL: "https://example.com/ref.mov"}
	image := VideoGenerationMedia{Type: "reference_image", URL: "https://example.com/ref.png"}
	for _, tc := range []struct {
		field string
		req   VideoGenerationRequest
	}{
		{"duration", VideoGenerationRequest{Duration: 1}},
		{"duration", VideoGenerationRequest{Duration: 46}},
		{"resolution", VideoGenerationRequest{Resolution: "8K"}},
		{"happywan-prime", VideoGenerationRequest{Model: "happywan", Resolution: "4K"}},
		{"mp4", VideoGenerationRequest{Resolution: "4K", OutputFormat: "mov"}},
		{"4K", VideoGenerationRequest{Resolution: "1080P", DynamicRange: "hdr"}},
		{"4K", VideoGenerationRequest{Ratio: "UHD"}},
		{"4K", VideoGenerationRequest{Resolution: "4K", Ratio: "DCI", Media: []VideoGenerationMedia{frame}}},
		{"reference_task_type", VideoGenerationRequest{ReferenceTaskType: "unknown"}},
		{"reference media", VideoGenerationRequest{ReferenceTaskType: "reference"}},
		{"reference_video", VideoGenerationRequest{ReferenceTaskType: "edit", Media: []VideoGenerationMedia{image}}},
		{"duration", VideoGenerationRequest{ReferenceTaskType: "edit", Media: []VideoGenerationMedia{video}, Duration: 5}},
		{"adaptive", VideoGenerationRequest{ReferenceTaskType: "extend", Media: []VideoGenerationMedia{video}, Ratio: "16:9"}},
		{"reference_video", VideoGenerationRequest{ReferenceTaskType: "extend", Media: []VideoGenerationMedia{video, image}}},
		{"first_frame", VideoGenerationRequest{Media: []VideoGenerationMedia{frame, frame}}},
		{"first_frame", VideoGenerationRequest{Media: []VideoGenerationMedia{frame, image}}},
		{"reference_image", VideoGenerationRequest{Media: slices.Repeat([]VideoGenerationMedia{image}, 51)}},
		{"reference_video", VideoGenerationRequest{Media: slices.Repeat([]VideoGenerationMedia{video}, 11)}},
		{"file", VideoGenerationRequest{Media: []VideoGenerationMedia{{Type: "file", URL: "https://example.com/file.pdf"}}}},
		{"public HTTP(S)", VideoGenerationRequest{Media: []VideoGenerationMedia{{Type: "reference_video", URL: "asset://source"}}}},
		{"public HTTP(S)", VideoGenerationRequest{Media: []VideoGenerationMedia{{Type: "reference_video", URL: "data:video/mp4;base64,dmlkZW8="}}}},
		{"MIME", VideoGenerationRequest{Media: []VideoGenerationMedia{{Type: "reference_audio", URL: "data:audio/ogg;base64,YXVkaW8="}}}},
	} {
		if tc.req.Model == "" {
			tc.req.Model = "happywan-prime"
		}
		tc.req.Prompt = "Test"
		_, err := buildDashScopeVideoRequest(tc.req)
		var invalid *InvalidMediaRequestError
		require.ErrorAs(t, err, &invalid, tc.field)
		require.ErrorContains(t, err, tc.field)
	}
}
