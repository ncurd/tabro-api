package openai

import "strings"

// SupportsIndependentReasoningEfforts reports whether xhigh and max are distinct.
func SupportsIndependentReasoningEfforts(model string) bool {
	model = strings.ToLower(strings.TrimSpace(model))
	return RequiredReasoningFamily(model) != "" || strings.Contains(model, "gpt-6-astra") || strings.Contains(model, "gpt-6-sol") ||
		strings.Contains(model, "gpt-6-luna") || strings.Contains(model, "gpt-5.6")
}

var reasoningModelSeparators = strings.NewReplacer("_", "-", " ", "-")

// RequiredReasoningFamily recognizes models that reject none and minimal.
// It also recognizes unsupported suffixes so they can be rejected before
// upstream selection. Only the bare family or a known effort is a valid ID.
func RequiredReasoningFamily(model string) string {
	model = strings.ToLower(strings.TrimSpace(model))
	if lastSlash := strings.LastIndex(model, "/"); lastSlash >= 0 {
		model = model[lastSlash+1:]
	}
	model = reasoningModelSeparators.Replace(model)
	for _, family := range []string{"gpt-6.3-astra", "gpt-6.2-astra", "gpt-6.2-sol", "gpt-6.1-sol"} {
		if model == family || strings.HasPrefix(model, family+"-") {
			return family
		}
	}
	return ""
}
