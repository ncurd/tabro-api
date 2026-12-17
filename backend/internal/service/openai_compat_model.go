package service

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/tidwall/gjson"
)

var ErrUnsupportedGPT61SolReasoning = errors.New("unsupported OpenAI model reasoning effort")

func NormalizeOpenAICompatRequestedModel(model string) string {
	trimmed := strings.TrimSpace(model)
	if trimmed == "" {
		return ""
	}

	normalized, _, ok := splitOpenAICompatReasoningModel(trimmed)
	if !ok || normalized == "" {
		return trimmed
	}
	return normalized
}

func applyOpenAICompatModelNormalization(req *apicompat.AnthropicRequest) {
	applyOpenAICompatModelNormalizationForTarget(req, "")
}

func applyOpenAICompatModelNormalizationForTarget(req *apicompat.AnthropicRequest, targetModel string) {
	if req == nil {
		return
	}

	originalModel := strings.TrimSpace(req.Model)
	if originalModel == "" {
		return
	}

	normalizedModel, derivedEffort, hasReasoningSuffix := splitOpenAICompatReasoningModel(originalModel)
	if hasReasoningSuffix && normalizedModel != "" {
		req.Model = normalizedModel
	}

	if req.OutputConfig != nil && strings.TrimSpace(req.OutputConfig.Effort) != "" {
		return
	}

	effortModel := strings.TrimSpace(targetModel)
	if effortModel == "" {
		effortModel = normalizedModel
	}
	claudeEffort := openAIReasoningEffortToClaudeOutputEffortForModel(derivedEffort, effortModel)
	if claudeEffort == "" {
		return
	}

	if req.OutputConfig == nil {
		req.OutputConfig = &apicompat.AnthropicOutputConfig{}
	}
	req.OutputConfig.Effort = claudeEffort
}

func splitOpenAICompatReasoningModel(model string) (normalizedModel string, reasoningEffort string, ok bool) {
	trimmed := strings.TrimSpace(model)
	if trimmed == "" {
		return "", "", false
	}

	modelID := trimmed
	if strings.Contains(modelID, "/") {
		parts := strings.Split(modelID, "/")
		modelID = parts[len(parts)-1]
	}
	modelID = strings.TrimSpace(modelID)
	if !strings.HasPrefix(strings.ToLower(modelID), "gpt-") {
		return trimmed, "", false
	}

	parts := strings.FieldsFunc(strings.ToLower(modelID), func(r rune) bool {
		switch r {
		case '-', '_', ' ':
			return true
		default:
			return false
		}
	})
	if len(parts) == 0 {
		return trimmed, "", false
	}

	normalizedModel = normalizeCodexModel(modelID)
	last := strings.NewReplacer("-", "", "_", "", " ", "").Replace(parts[len(parts)-1])
	if openai.RequiredReasoningFamily(modelID) != "" && (last == "none" || last == "minimal") {
		return trimmed, "", false
	}
	switch last {
	case "none":
		reasoningEffort = "none"
	case "minimal":
	case "low", "medium", "high":
		reasoningEffort = last
	case "max":
		if strings.EqualFold(modelID, "gpt-5.1-codex-max") {
			return trimmed, "", false
		}
		reasoningEffort = "max"
	case "xhigh", "extrahigh":
		reasoningEffort = "xhigh"
	default:
		return trimmed, "", false
	}

	return normalizedModel, reasoningEffort, true
}

func openAIReasoningEffortToClaudeOutputEffort(effort string) string {
	return openAIReasoningEffortToClaudeOutputEffortForModel(effort, "")
}

func openAIReasoningEffortToClaudeOutputEffortForModel(effort, model string) string {
	switch strings.TrimSpace(effort) {
	case "none":
		if supportsOpenAINoneReasoningEffort(model) {
			return "none"
		}
	case "low", "medium", "high", "max":
		return effort
	case "xhigh":
		if openai.SupportsIndependentReasoningEfforts(model) {
			return "xhigh"
		}
		return "max"
	default:
		return ""
	}
	return ""
}

// Check incompatible GPT-6.3 options before forwarding or reserving credit.
// A persistent Responses request must not acquire a fixed effort from an alias.
func validateOpenAIModelOptions(requestedModel, targetModel, effort string, body []byte) error {
	if err := validateGPT61SolReasoning(requestedModel, targetModel, effort); err != nil {
		return err
	}
	if openai.RequiredReasoningFamily(targetModel) != "gpt-6.3-astra" {
		return nil
	}
	options := gjson.GetManyBytes(body, "service_tier", "reasoning.mode", "reasoning.experimental.persistent")
	switch {
	case strings.EqualFold(options[0].String(), "ultrafast"):
		return errors.New("gpt-6.3-astra does not support the ultrafast service tier")
	case strings.EqualFold(options[1].String(), "pro"):
		return errors.New("gpt-6.3-astra does not support pro reasoning mode")
	case options[2].IsObject() && (effort != "" || deriveCodexRequestReasoningEffortFromModel(requestedModel) != ""):
		return errors.New("persistent reasoning cannot be combined with a fixed reasoning effort")
	}
	return nil
}

func validateGPT61SolReasoning(requestedModel, targetModel, effort string) error {
	modelID := strings.ToLower(strings.TrimSpace(requestedModel))
	if lastSlash := strings.LastIndex(modelID, "/"); lastSlash >= 0 {
		modelID = modelID[lastSlash+1:]
	}
	modelID = strings.NewReplacer("_", "-", " ", "-").Replace(modelID)
	family := openai.RequiredReasoningFamily(modelID)
	if family != "" && (modelID == family+"-none" || modelID == family+"-minimal") {
		return fmt.Errorf("%w: reasoning effort %q is not supported by %s", ErrUnsupportedGPT61SolReasoning, strings.TrimPrefix(modelID, family+"-"), family)
	}
	if family = openai.RequiredReasoningFamily(targetModel); family != "" {
		effort = strings.ToLower(strings.TrimSpace(effort))
		if effort == "" {
			effort = deriveCodexRequestReasoningEffortFromModel(requestedModel)
		}
		if effort == "none" || effort == "minimal" {
			return fmt.Errorf("%w: reasoning effort %q is not supported by %s", ErrUnsupportedGPT61SolReasoning, effort, family)
		}
	}
	return nil
}

func supportsOpenAINoneReasoningEffort(model string) bool {
	model = strings.ToLower(strings.TrimSpace(model))
	return strings.Contains(model, "gpt-6-sol") || strings.Contains(model, "gpt-6-luna") || strings.Contains(model, "gpt-5.6")
}
