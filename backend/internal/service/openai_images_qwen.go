package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/aliyun"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/tidwall/gjson"
)

// See https://help.aliyun.com/zh/model-studio/qwen-image-generation-and-editing-api-reference.
// 3.0 charges separately for input images. A per-output-image price alone
// cannot cover those requests, even if the upstream accepts them.
func validateAliyunImageRequest(model string, body []byte) error {
	if !aliyun.IsImageModel(model) {
		return nil
	}
	if openAIImagesRequestWantsStream(body) || gjson.GetBytes(body, "partial_images").Exists() {
		return &OpenAIImageRequestError{Message: model + " only supports synchronous generation"}
	}
	if n := gjson.GetBytes(body, "n"); n.Exists() {
		var count int
		if json.Unmarshal([]byte(n.Raw), &count) != nil || count < 1 || count > 6 {
			return &OpenAIImageRequestError{Message: "image count must be an integer between 1 and 6"}
		}
	}
	inputAllowed := strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "qwen-image-2.1-")
	if gjson.GetBytes(body, "images").Exists() || gjson.GetBytes(body, "mask").Exists() || (!inputAllowed && gjson.GetBytes(body, "image").Exists()) {
		return &OpenAIImageRequestError{Message: "use Qwen Image 2.1 with the image field for image inputs"}
	}
	return nil
}

// Qwen selects output size for size=auto. Its 1K/2K boundary is an area,
// so an OpenAI size alias or the requested long edge cannot determine price.
func aliyunImageUsage(model string, response []byte) (int, string, error) {
	count := 0
	for _, item := range gjson.GetBytes(response, "data").Array() {
		if item.Get("url").String() != "" || item.Get("b64_json").String() != "" {
			count++
		}
	}
	usage := gjson.GetBytes(response, "usage")
	isV3 := strings.HasPrefix(strings.ToLower(strings.TrimSpace(model)), "qwen-image-3.0")
	countKey, widthKey, heightKey := "image_count", "width", "height"
	if isV3 {
		countKey, widthKey, heightKey = "output_image_count", "output_width", "output_height"
	}
	if reported := usage.Get(countKey); count == 0 || (reported.Exists() && reported.Int() != int64(count)) {
		return 0, "", errors.New("Aliyun Image output count is missing or inconsistent")
	}
	if isV3 {
		switch usage.Get("output_image_type").String() {
		case "qima_output_1k":
			return count, "1K", nil
		case "qima_output_2k":
			return count, "2K", nil
		}
	}
	width, height := usage.Get(widthKey).Int(), usage.Get(heightKey).Int()
	if width <= 0 || height <= 0 {
		return 0, "", errors.New("Aliyun Image output resolution is missing")
	}
	if strings.EqualFold(model, "wan2.7-image-pro") && width > (2048*2048)/height {
		return count, "4K", nil
	}
	if width > 2_250_000/height {
		return count, "2K", nil
	}
	return count, "1K", nil
}

func (s *OpenAIGatewayService) calculateAliyunImageCost(ctx context.Context, input *OpenAIRecordUsageInput, model string, multiplier float64) (*CostBreakdown, error) {
	key, result := input.APIKey, input.Result
	var groupConfig *ImagePriceConfig
	if group := key.Group; group != nil {
		ctx = context.WithValue(ctx, ctxkey.Group, group)
		groupConfig = &ImagePriceConfig{Price1K: group.ImagePrice1K, Price2K: group.ImagePrice2K, Price4K: group.ImagePrice4K}
	}
	if s.resolver != nil {
		resolved := s.resolver.Resolve(ctx, PricingInput{Model: model, GroupID: key.GroupID})
		if resolved.Error != nil {
			return nil, resolved.Error
		}
		if resolved.Source == PricingSourceManual || resolved.Source == PricingSourceChannel {
			if resolved.Mode != BillingModeImage && resolved.Mode != BillingModePerRequest {
				return nil, errors.New("Aliyun Image requires per-image or per-request pricing")
			}
			unit, configured := openAIImageConfiguredTierPrice(resolved, result.ImageBillingTier, result.ImageSize)
			if !configured || !finiteNonnegativeCredit(unit) {
				return nil, errors.New("Aliyun Image output tier has no configured price")
			}
			count := result.ImageCount
			if resolved.Mode == BillingModePerRequest {
				count = 1
			}
			if multiplier <= 0 {
				multiplier = 1
			}
			total := unit * float64(count)
			return &CostBreakdown{TotalCost: total, ActualCost: total * multiplier, BillingMode: string(resolved.Mode)}, nil
		}
	}
	if _, configured := configuredImageUnitPrice(groupConfig, result.ImageSize); !configured {
		return nil, errors.New("Aliyun Image has no configured image price")
	}
	return s.billingService.CalculateImageCost(model, result.ImageSize, result.ImageCount, groupConfig, multiplier), nil
}
