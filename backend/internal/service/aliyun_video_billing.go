package service

import (
	"fmt"
	"math"
	"strings"

	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

// Only the Beijing two-way policies use these fields. Existing channel rates,
// including earlier reservations, continue to charge generated seconds only.
type videoIORates struct {
	Input    *float64 `json:"input"`
	HDR      *float64 `json:"hdr,omitempty"`
	Fallback *float64 `json:"fallback,omitempty"`
}

type videoOptionsKey struct{}
type videoBillingOptions struct {
	Reference bool `json:"reference"`
	HDR       bool `json:"hdr"`
}

func (req VideoGenerationRequest) billingOptions() videoBillingOptions {
	opts := videoBillingOptions{HDR: req.DynamicRange == "hdr"}
	for _, item := range req.Media {
		if item.Type == "reference_video" {
			opts.Reference = true
			break
		}
	}
	return opts
}

// https://help.aliyun.com/zh/model-studio/happywan-video-generation-api-reference
// https://help.aliyun.com/zh/model-studio/wan3-video-generation-api-reference
func videoInputBound(model string, opts videoBillingOptions) int {
	if !opts.Reference {
		return 0
	}
	if IsHappyWanModel(model) {
		return happyWanMaxDuration
	}
	return 15
}

func (p MediaPriceSnapshot) videoRates(model, tier string) (float64, float64, *float64, error) {
	tier = normalizeMediaBillingTier(tier)
	rates := p.VideoRates[tier]
	output, ok := p.Tiers[tier]
	if !ok || !validMediaPrice(output) || rates.Input == nil || !validMediaPrice(*rates.Input) ||
		(strings.EqualFold(model, "wan3.0-video-prime") != (rates.Fallback != nil)) ||
		(rates.Fallback != nil && !validMediaPrice(*rates.Fallback)) || p.VideoOptions == nil {
		return 0, 0, nil, ErrMediaPricingNotConfigured
	}
	if p.VideoOptions.HDR {
		if tier != "4K" || rates.HDR == nil || !validMediaPrice(*rates.HDR) {
			return 0, 0, nil, ErrMediaPricingNotConfigured
		}
		output = *rates.HDR
	}
	return *rates.Input, output, rates.Fallback, nil
}

func (p MediaPriceSnapshot) maximumVideoCost(model, tier string, seconds float64) (float64, error) {
	input, output, fallback, err := p.videoRates(model, tier)
	if err != nil {
		return 0, err
	}
	limit := float64(videoInputBound(model, *p.VideoOptions))
	if IsHappyWanModel(model) {
		return limit*input + seconds*output, nil
	}
	// Wan 3.0 permits at most 30s combined. Maximize the amount over
	// both bounds, including administrator prices with unequal directions.
	seconds = math.Min(seconds, 30)
	if input > output {
		seconds = math.Min(seconds, 30-limit)
	} else {
		limit = math.Min(limit, 30-seconds)
	}
	cost := limit*input + seconds*output
	if fallback != nil {
		cost = math.Max(cost, (limit+seconds)*(*fallback))
	}
	return cost, nil
}

type videoCharge struct {
	inputSeconds          decimal.Decimal
	inputCost, outputCost float64
}

func (p MediaPriceSnapshot) videoCharge(job *MediaGenerationJob, model, tier string) (videoCharge, error) {
	var result videoCharge
	if job.Provider != MediaProviderDashScope {
		return result, ErrMediaUsageIncomplete
	}
	input, output, fallback, err := p.videoRates(model, tier)
	if err != nil {
		return result, err
	}
	usage := gjson.GetBytes(job.UpstreamResponseJSON, "usage")
	// Never use usage.duration (the combined duration) as the output.
	generated, err := exactPositiveMediaQuantity(usage.Get("output_video_duration"))
	if err != nil {
		return result, err
	}
	raw := usage.Get("input_video_duration")
	if raw.Type == gjson.String || raw.Type == gjson.Number {
		value := raw.Raw
		if raw.Type == gjson.String {
			value = raw.Str
		}
		result.inputSeconds, err = decimal.NewFromString(value)
	} else if raw.Exists() || p.VideoOptions.Reference {
		return result, fmt.Errorf("%w: missing reference video duration", ErrMediaUsageIncomplete)
	}
	limit := videoInputBound(model, *p.VideoOptions)
	if err != nil || result.inputSeconds.IsNegative() || result.inputSeconds.GreaterThan(decimal.NewFromInt(int64(limit))) ||
		(p.VideoOptions.Reference && result.inputSeconds.IsZero()) {
		return result, fmt.Errorf("%w: invalid reference video duration", ErrMediaUsageIncomplete)
	}
	if !IsHappyWanModel(model) && generated.Add(result.inputSeconds).GreaterThan(decimal.NewFromInt(30)) {
		return result, fmt.Errorf("%w: Wan 3.0 video exceeds 30 seconds", ErrMediaUsageIncomplete)
	}
	if tier == "4K" {
		dynamicRange := strings.ToLower(usage.Get("dynamic_range").String())
		if (dynamicRange != "sdr" && dynamicRange != "hdr") || (dynamicRange == "hdr") != p.VideoOptions.HDR {
			return result, fmt.Errorf("%w: 4K dynamic range does not match the request", ErrMediaUsageIncomplete)
		}
	}
	if fallback != nil {
		switch usage.Get("served_model").String() {
		case "wan3.0-video-prime":
		case "wan3.0-video":
			input, output = *fallback, *fallback
		default:
			return result, fmt.Errorf("%w: missing or unknown actual Wan video model", ErrMediaUsageIncomplete)
		}
	}
	result.inputCost, _ = result.inputSeconds.Mul(decimal.NewFromFloat(input)).Float64()
	result.outputCost, _ = generated.Mul(decimal.NewFromFloat(output)).Float64()
	return result, nil
}
