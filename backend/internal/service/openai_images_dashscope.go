package service

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

const dashScopeImagePath = "/api/v1/services/aigc/multimodal-generation/generation"

// Text-to-image subset of the synchronous DashScope APIs:
// https://help.aliyun.com/zh/model-studio/wan-image-generation-and-editing-api-reference
// https://help.aliyun.com/zh/model-studio/qwen-image-api
// https://help.aliyun.com/zh/model-studio/z-image-api-reference
func dashScopeImageBody(body []byte) ([]byte, error) {
	req := gjson.ParseBytes(body)
	model, prompt := strings.ToLower(strings.TrimSpace(req.Get("model").String())), req.Get("prompt")
	if prompt.Type != gjson.String || strings.TrimSpace(prompt.String()) == "" {
		return nil, &OpenAIImageRequestError{Message: "image prompt is required"}
	}
	if format := req.Get("response_format").String(); format != "" && format != "url" {
		return nil, &OpenAIImageRequestError{Message: model + " only supports response_format=url"}
	}
	params := map[string]any{}
	count := req.Get("n").Int() // validated as an integer in validateAliyunImageRequest
	if count > 0 {
		params["n"] = count
	}
	if size := req.Get("size").String(); size != "" && size != "auto" {
		params["size"] = strings.Replace(size, "x", "*", 1)
	}
	options := []string{"seed", "watermark"}
	switch {
	case model == "z-image-turbo":
		if count > 1 || req.Get("prompt_extend").Bool() {
			return nil, &OpenAIImageRequestError{Message: "z-image-turbo requires n=1 and prompt_extend=false"}
		}
		delete(params, "n")
		params["prompt_extend"] = false
	case strings.HasPrefix(model, "wan2.7-image"):
		if count > 4 || req.Get("enable_sequential").Bool() {
			return nil, &OpenAIImageRequestError{Message: "Wan 2.7 supports 1–4 independent images on this gateway"}
		}
		options = append(options, "thinking_mode", "color_palette")
	default:
		options = append(options, "negative_prompt", "prompt_extend")
	}
	for _, name := range options {
		if value := req.Get(name); value.Exists() {
			params[name] = json.RawMessage(value.Raw)
		}
	}
	return json.Marshal(map[string]any{
		"model": model,
		"input": map[string]any{"messages": []any{map[string]any{
			"role": "user", "content": []any{map[string]string{"text": prompt.String()}},
		}}},
		"parameters": params,
	})
}

// Return only successful images and their measurements. Native token usage
// describes prompt processing and is not part of the per-image tariff.
func dashScopeImageResult(body []byte) ([]byte, error) {
	result := gjson.ParseBytes(body)
	var images []map[string]string
	for _, choice := range result.Get("output.choices").Array() {
		for _, part := range choice.Get("message.content").Array() {
			if image := part.Get("image").String(); image != "" {
				images = append(images, map[string]string{"url": image})
			}
		}
	}
	usage := result.Get("usage")
	if len(images) == 0 || int64(len(images)) != usage.Get("image_count").Int() {
		return nil, errors.New("DashScope image result count is missing or inconsistent")
	}
	width, height := usage.Get("width").Int(), usage.Get("height").Int()
	if w, h, ok := strings.Cut(usage.Get("size").String(), "*"); ok {
		width, _ = strconv.ParseInt(w, 10, 32)
		height, _ = strconv.ParseInt(h, 10, 32)
	}
	return json.Marshal(map[string]any{
		"created": time.Now().Unix(), "data": images,
		"usage": map[string]any{"image_count": len(images), "width": width, "height": height},
	})
}
