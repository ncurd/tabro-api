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

// Synchronous DashScope generation, including reference images on Qwen 2.1:
// https://help.aliyun.com/zh/model-studio/qwen-image-generation-and-editing-api-reference
// https://help.aliyun.com/zh/model-studio/wan-image-generation-and-editing-api-reference
// https://help.aliyun.com/zh/model-studio/qwen-image-api
// https://help.aliyun.com/zh/model-studio/z-image-api-reference
func dashScopeImageBody(body []byte) ([]byte, error) {
	req := gjson.ParseBytes(body)
	model, prompt := strings.ToLower(strings.TrimSpace(req.Get("model").String())), req.Get("prompt")
	if prompt.Type != gjson.String || strings.TrimSpace(prompt.String()) == "" {
		return nil, &OpenAIImageRequestError{Message: "image prompt is required"}
	}
	params := map[string]any{}
	count := req.Get("n").Int() // validated as an integer in validateAliyunImageRequest
	qwen21 := strings.HasPrefix(model, "qwen-image-2.1-")
	qwen30 := strings.HasPrefix(model, "qwen-image-3.0")
	if format := req.Get("response_format").String(); format != "" && format != "url" {
		if format != "b64_json" || !(qwen21 || qwen30) || count > 1 {
			return nil, &OpenAIImageRequestError{Message: "DashScope images require response_format=url, or b64_json with one Qwen Image 2.1/3.0 output"}
		}
		params["response_format"] = format
	}
	content := []map[string]string{}
	if ref := req.Get("image"); ref.Exists() {
		refs := ref.Array()
		if !qwen21 || len(refs) == 0 || len(refs) > 10 {
			return nil, &OpenAIImageRequestError{Message: "only Qwen Image 2.1 accepts 1–10 reference images"}
		}
		for _, image := range refs {
			if image.Type != gjson.String || ValidateMediaInputURL(image.Str, "image", true, false) != nil {
				return nil, &OpenAIImageRequestError{Message: "image must contain public image URLs or image data URLs"}
			}
			content = append(content, map[string]string{"image": image.Str})
		}
	}
	content = append(content, map[string]string{"text": prompt.String()})
	if count > 0 {
		params["n"] = count
	}
	if size := req.Get("size").String(); size != "" && size != "auto" {
		params["size"] = strings.Replace(size, "x", "*", 1)
	}
	options := []string{"seed", "watermark"}
	switch {
	case qwen21, qwen30:
		options = append(options, "prompt_extend", "prompt_extend_mode", "enable_thinking")
		if qwen30 {
			options = append(options, "negative_prompt")
		}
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
			"role": "user", "content": content,
		}}},
		"parameters": params,
	})
}

// Return only successful images and their measurements. Native token usage
// describes prompt processing and is not part of the per-image tariff.
func dashScopeImageResult(model string, body []byte) ([]byte, error) {
	result := gjson.ParseBytes(body)
	if result.Get("code").String() != "" {
		return nil, errors.New("DashScope image generation failed")
	}
	var images []map[string]string
	for _, choice := range result.Get("output.choices").Array() {
		for _, part := range choice.Get("message.content").Array() {
			if image := part.Get("image").String(); image != "" {
				if strings.HasPrefix(image, "data:") {
					mediaType, _, err := validateMediaDataURL(image)
					if err != nil || !strings.HasPrefix(mediaType, "image/") {
						return nil, errors.New("invalid DashScope image data URL")
					}
					_, encoded, _ := strings.Cut(image, ",")
					images = append(images, map[string]string{"b64_json": encoded})
					continue
				}
				images = append(images, map[string]string{"url": image})
			}
		}
	}
	usage := result.Get("usage")
	isV3 := strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "qwen-image-3.0")
	countField := "image_count"
	if isV3 {
		countField = "output_image_count"
	}
	if len(images) == 0 || int64(len(images)) != usage.Get(countField).Int() {
		return nil, errors.New("DashScope image result count is missing or inconsistent")
	}
	width, height := usage.Get("width").Int(), usage.Get("height").Int()
	if w, h, ok := strings.Cut(usage.Get("size").String(), "*"); ok {
		width, _ = strconv.ParseInt(w, 10, 32)
		height, _ = strconv.ParseInt(h, 10, 32)
	}
	meters := map[string]any{"image_count": len(images), "width": width, "height": height}
	if isV3 {
		meters = map[string]any{
			"output_image_count": len(images), "output_image_type": usage.Get("output_image_type").String(),
			"output_width": usage.Get("output_width").Int(), "output_height": usage.Get("output_height").Int(),
		}
	}
	return json.Marshal(map[string]any{"created": time.Now().Unix(), "data": images, "usage": meters})
}
