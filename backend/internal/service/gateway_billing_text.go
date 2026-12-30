package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/Wei-Shaw/sub2api/internal/pkg/aliyun"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

func textBillingQuoteRequest(path, operationID string, body []byte, prices ...*PricingService) (bc.QuoteRequest, error) {
	q := bc.QuoteRequest{OperationID: operationID, ServiceTier: "default", RequestPayloadHash: HashUsageRequestPayload(append([]byte(path+"\x00"), body...))}
	actualPath := path
	path = billingCanonicalTextPath(path)
	switch path {
	case "/v1/messages", "/v1/responses", "/responses", "/v1/chat/completions", "/chat/completions", "/ws/responses":
	default:
		return q, NewBillingRequestError(BillingRequestUnsupported, "central billing does not yet support this endpoint")
	}
	var payload map[string]json.RawMessage
	if json.Unmarshal(body, &payload) != nil {
		return q, NewBillingRequestError(BillingRequestInvalid, "invalid model request")
	}
	var model string
	if json.Unmarshal(payload["model"], &model) != nil || strings.TrimSpace(model) == "" {
		return q, NewBillingRequestError(BillingRequestInvalid, "model is required")
	}
	searchLimit, err := nativeSearchBound(actualPath, model, payload)
	if err != nil {
		return q, err
	}
	// Non-realtime Qwen3.8 Omni bills all input modalities as prompt tokens
	// at the same rate. Only its native Chat adapter preserves input_audio.
	entry, _ := aliyun.LookupTextModel(model)
	allowAudio := entry.ID == aliyun.QwenOmniFlash && strings.HasSuffix(path, "/chat/completions") && len(payload["messages"]) != 0
	var raw any
	_ = json.Unmarshal(body, &raw)
	var textOnly func(any) bool
	textOnly = func(v any) bool {
		switch x := v.(type) {
		case map[string]any:
			if typ, ok := x["type"].(string); ok {
				if typ == "mcp" || typ == "file_search" || (strings.HasPrefix(typ, "web_search") && !allowedSearchItem(typ, searchLimit)) || strings.HasPrefix(typ, "code_execution") || strings.HasPrefix(typ, "tool_search") {
					return false
				}
				switch typ {
				case "input_audio":
					if !allowAudio {
						return false
					}
				case "audio", "file", "input_file", "video", "video_read", "computer_use_preview", "image_generation", "code_interpreter":
					return false
				}
			}
			for _, child := range x {
				if !textOnly(child) {
					return false
				}
			}
		case []any:
			for _, child := range x {
				if !textOnly(child) {
					return false
				}
			}
		}
		return true
	}
	if !textOnly(raw) || (len(payload["previous_response_id"]) > 0 && path != "/ws/responses") {
		return q, NewBillingRequestError(BillingRequestUnsupported, "central billing requires a fully bounded text request")
	}
	var pricing *PricingService
	if len(prices) > 0 {
		pricing = prices[0]
	}
	_, maxOutput, err := boundTextRequest(path, body, pricing)
	if err != nil {
		return q, err
	}
	if background, ok := payload["background"]; ok && strings.TrimSpace(string(background)) != "null" && strings.TrimSpace(string(background)) != "false" {
		return q, NewBillingRequestError(BillingRequestUnsupported, "central billing requires synchronous execution")
	}
	if v, ok := payload["n"]; ok && strings.TrimSpace(string(v)) != "null" {
		var n int
		if json.Unmarshal(v, &n) != nil || n != 1 {
			return q, NewBillingRequestError(BillingRequestUnsupported, "central billing requires one completion")
		}
	}
	if v, ok := payload["service_tier"]; ok {
		var tier string
		if json.Unmarshal(v, &tier) != nil {
			return q, NewBillingRequestError(BillingRequestInvalid, "invalid service tier")
		}
		if tier != "" && tier != "auto" {
			q.ServiceTier = tier
		}
	}
	if v, ok := payload["speed"]; ok {
		var speed string
		_ = json.Unmarshal(v, &speed)
		if speed == "fast" {
			q.ServiceTier = "anthropic_fast"
		}
	}
	q.ProductKey = "ai:" + model
	// Account transforms may add hidden instructions after this middleware.
	// The model's full input cap also bounds vision, references and WS history.
	capability, _ := pricing.GetTextModelCapabilities(model)
	if capability.MaxInputTokens <= 0 {
		return q, NewBillingRequestError(BillingModelCapabilitiesUnavailable, "central billing requires a catalogued input limit")
	}
	input := bc.Decimal(strconv.FormatInt(capability.MaxInputTokens, 10))
	output := bc.Decimal(strconv.FormatInt(maxOutput, 10))
	q.MaximumUsage = map[string]bc.Decimal{"input_tokens": input, "output_tokens": output, "cache_read_tokens": input, "cache_write_tokens": input, "cache_write_5m_tokens": input, "cache_write_1h_tokens": input, "image_output_tokens": "0", "request_count": "1", "image_count": "0"}
	if searchLimit > 0 {
		q.MaximumUsage[searchMeter] = bc.Decimal(strconv.Itoa(searchLimit))
	}
	return q, nil
}

// TextModelCapabilities comes from an exact catalog entry or an explicit
// compatibility alias. Fuzzy price matching must never promise an upper usage
// limit for an unknown model.
type TextModelCapabilities struct {
	MaxInputTokens   int64
	MaxOutputTokens  int64
	ContextWindow    int64
	MayUseCodexOAuth bool
}

func (s *PricingService) GetTextModelCapabilities(model string) (TextModelCapabilities, bool) {
	model = strings.ToLower(strings.TrimSpace(model))
	if entry, known := aliyun.LookupTextModel(model); known {
		input := entry.MaxInputTokens
		if entry.ReserveContextForInput {
			// Rounded input limits are unsuitable for a strict usage ceiling.
			input = entry.ContextWindow
		}
		return TextModelCapabilities{MaxInputTokens: input, MaxOutputTokens: entry.MaxOutputTokens, ContextWindow: entry.ContextWindow}, input > 0 && entry.MaxOutputTokens > 0
	}
	// Reasoning aliases are accepted only when the compatibility adapter has an
	// explicit mapping to this exact model. Unknown suffixes remain unbounded.
	if normalized, _, ok := splitOpenAICompatReasoningModel(model); ok && normalized == openai.RequiredReasoningFamily(normalized) {
		model = normalized
	}
	var pricing *LiteLLMModelPricing
	if s != nil {
		s.mu.RLock()
		if entry := s.pricingData[model]; entry != nil {
			copy := *entry
			pricing = &copy
		}
		// Provider-qualified catalog entries are explicit aliases, not fuzzy
		// price-family matches. Only the exact requested ID is considered.
		if pricing == nil {
			for _, candidate := range providerModelLookupCandidates(model) {
				if entry := s.pricingData[candidate]; entry != nil && entry.MaxInputTokens > 0 && entry.MaxOutputTokens > 0 {
					copy := *entry
					pricing = &copy
					break
				}
			}
		}
		s.mu.RUnlock()
	}
	// Keep newly released models usable if the remote catalog has not caught up.
	var fallback *LiteLLMModelPricing
	switch model {
	case "gpt-6.3-astra", "openai/gpt-6.3-astra", "gpt-6.2-astra":
		fallback = openAIGPT62AstraFallbackPricing
	case "gpt-6.2-sol":
		fallback = openAIGPT62SolFallbackPricing
	case "gpt-6-astra":
		fallback = openAIGPT6AstraFallbackPricing
	case "gpt-6.1-sol":
		fallback = openAIGPT61SolFallbackPricing
	case "gpt-6-sol":
		fallback = openAIGPT6SolFallbackPricing
	case "gpt-6-luna":
		fallback = openAIGPT6LunaFallbackPricing
	case "gpt-5.6", "gpt-5.6-sol":
		fallback = openAIGPT56SolFallbackPricing
	case "gpt-5.6-terra":
		fallback = openAIGPT56TerraFallbackPricing
	case "gpt-5.6-luna":
		fallback = openAIGPT56LunaFallbackPricing
	case "claude-opus-5-5":
		fallback = anthropicOpus55FallbackPricing
	case "claude-opus-5":
		fallback = anthropicOpus5FallbackPricing
	}
	if pricing == nil || pricing.MaxOutputTokens <= 0 {
		pricing = fallback
	}
	if pricing == nil || pricing.MaxOutputTokens <= 0 || pricing.MaxOutputTokens > 1000000 {
		return TextModelCapabilities{}, false
	}
	input := pricing.MaxInputTokens
	if input <= 0 && fallback != nil {
		input = fallback.MaxInputTokens
	}
	window := pricing.ContextWindow
	if window <= 0 && fallback != nil {
		window = fallback.ContextWindow
	}
	return TextModelCapabilities{
		MaxInputTokens: int64(input), MaxOutputTokens: int64(pricing.MaxOutputTokens), ContextWindow: int64(window),
		MayUseCodexOAuth: strings.HasPrefix(model, "gpt-") || strings.HasPrefix(model, "o1") || strings.HasPrefix(model, "o3") || strings.HasPrefix(model, "o4") || pricing.LiteLLMProvider == "openai",
	}, true
}

func billingCanonicalTextPath(path string) string {
	if path == "/antigravity/v1/messages" {
		return "/v1/messages"
	}
	return path
}

func isBillingTextPath(path string) bool {
	switch billingCanonicalTextPath(path) {
	case "/v1/messages", "/v1/responses", "/responses", "/v1/chat/completions", "/chat/completions", "/ws/responses":
		return true
	default:
		return false
	}
}

// BoundRequest supplies an executable output limit to ordinary API upstreams.
// Only central mode calls this method; shadow requests retain the original body.
func (s *GatewayBillingCoordinator) BoundRequest(path string, body []byte) ([]byte, error) {
	if !isBillingTextPath(path) {
		return body, nil
	}
	bounded, _, err := boundTextRequest(path, body, s.pricing)
	return bounded, err
}

func aliyunOutputLimit(entry aliyun.TextModel, thinkingRaw json.RawMessage) int64 {
	var thinking *bool
	if json.Unmarshal(thinkingRaw, &thinking) == nil && thinking != nil {
		if !*thinking && entry.NonThinkingMaxOutputTokens > 0 {
			return entry.NonThinkingMaxOutputTokens
		}
		if *thinking && entry.ThinkingMaxOutputTokens > 0 {
			return entry.ThinkingMaxOutputTokens
		}
	}
	return entry.MaxOutputTokens
}

// The Model Studio Chat API documents up to ten tokens of discrepancy
// for max_completion_tokens. This margin must never enlarge an upstream request.
const aliyunChatLimitMargin int64 = 10

func boundTextRequest(path string, body []byte, pricing *PricingService) ([]byte, int64, error) {
	path = billingCanonicalTextPath(path)
	var payload map[string]json.RawMessage
	if json.Unmarshal(body, &payload) != nil || payload == nil {
		return nil, 0, NewBillingRequestError(BillingRequestInvalid, "invalid model request")
	}
	var model string
	if json.Unmarshal(payload["model"], &model) != nil || model == "" {
		return nil, 0, NewBillingRequestError(BillingRequestInvalid, "model is required")
	}
	efforts := []string{""}
	for _, name := range []string{"reasoning_effort", "reasoning", "output_config"} {
		raw := payload[name]
		if name == "reasoning_effort" {
			var effort string
			if json.Unmarshal(raw, &effort) == nil && effort != "" {
				efforts = append(efforts, effort)
			}
		} else {
			var options struct {
				Effort string `json:"effort"`
			}
			if json.Unmarshal(raw, &options) == nil && options.Effort != "" {
				efforts = append(efforts, options.Effort)
			}
		}
	}
	targetModel := normalizeCodexModel(model)
	for _, effort := range efforts {
		if err := validateOpenAIModelOptions(model, targetModel, effort, body); err != nil {
			return nil, 0, NewBillingRequestError(BillingRequestInvalid, err.Error(), err)
		}
	}
	capability, known := pricing.GetTextModelCapabilities(model)
	entry, isAliyun := aliyun.LookupTextModel(model)
	chat := strings.HasSuffix(path, "/chat/completions")
	if !known && chat && entry.ChatOutputLimit && capability.MaxInputTokens > 0 && capability.ContextWindow > 0 {
		// MiniMax publishes no independent output maximum for these models.
		// The native chat API enforces a caller-supplied completion limit
		// including reasoning. M4 also has a documented recommended default.
		limit := entry.ChatDefaultOutputTokens
		if raw := payload["max_completion_tokens"]; raw != nil && strings.TrimSpace(string(raw)) != "null" {
			if json.Unmarshal(raw, &limit) != nil || limit <= 0 || limit > capability.ContextWindow {
				return nil, 0, NewBillingRequestError(BillingRequestInvalid, "invalid max_completion_tokens for model context")
			}
		}
		if limit == 0 {
			return nil, 0, NewBillingRequestError(BillingRequestInvalid, "max_completion_tokens is required for this model")
		}
		capability.MaxOutputTokens = limit
		known = true
	}
	if !known {
		return nil, 0, NewBillingRequestError(BillingModelCapabilitiesUnavailable, "central billing requires a catalogued model output limit")
	}
	if isAliyun && !entry.ChatOutputLimit {
		capability.MaxOutputTokens = aliyunOutputLimit(entry, payload["enable_thinking"])
	}
	maxOutput := int64(0)
	for _, name := range []string{"max_output_tokens", "max_completion_tokens", "max_tokens"} {
		if raw, found := payload[name]; found && strings.TrimSpace(string(raw)) != "null" {
			var n int64
			if json.Unmarshal(raw, &n) != nil || n <= 0 || n > capability.MaxOutputTokens {
				return nil, 0, NewBillingRequestError(BillingRequestInvalid, "output token bound exceeds model capability")
			}
			// Conflicting aliases must not allow a later transform to select a
			// larger limit than the one the caller expected.
			if maxOutput != 0 && maxOutput != n {
				return nil, 0, NewBillingRequestError(BillingRequestInvalid, "conflicting output token bounds")
			}
			maxOutput = n
		}
	}
	if maxOutput == 0 {
		maxOutput = capability.MaxOutputTokens
	}
	for _, name := range []string{"max_output_tokens", "max_completion_tokens", "max_tokens"} {
		delete(payload, name)
	}
	field := "max_output_tokens"
	if path == "/v1/messages" {
		field = "max_tokens"
	} else if chat {
		field = "max_completion_tokens"
	}
	payload[field] = json.RawMessage(strconv.FormatInt(maxOutput, 10))
	if capability.MayUseCodexOAuth && path != "/v1/messages" {
		var tier string
		if raw, exists := payload["service_tier"]; !exists || (json.Unmarshal(raw, &tier) == nil && (tier == "" || tier == "auto")) {
			payload["service_tier"] = json.RawMessage(`"default"`)
		}
	}
	bounded, err := json.Marshal(payload)
	reservedOutput := maxOutput
	// Account routing happens after reserve. Codex OAuth rejects all output
	// limit parameters, so any request that may reach Codex reserves the hard
	// model cap even if its API-key branch can enforce the smaller user limit.
	// On older native chat APIs max_tokens can bound only the visible
	// answer. Leave room for reasoning in the reservation.
	if capability.MayUseCodexOAuth || path == "/ws/responses" || (chat && isAliyun && entry.ChatLimitField() == "max_tokens") {
		reservedOutput = capability.MaxOutputTokens
	} else if chat && entry.ChatOutputLimit {
		reservedOutput = maxOutput + aliyunChatLimitMargin
	}
	return bounded, reservedOutput, err
}

// Validate the final transformed body before either Responses transport. This
// catches account model mappings whose OAuth output cap exceeds the reservation
// and API-key transforms that accidentally discarded the executable limit.
func (s *OpenAIGatewayService) validateCentralOutputBound(ctx context.Context, account *Account, body []byte) error {
	return s.validateCentralOpenAIBound(ctx, account, body, "/v1/responses")
}

func (s *OpenAIGatewayService) validateCentralOpenAIBound(ctx context.Context, account *Account, body []byte, path string) error {
	e := bc.ExecutionFromContext(ctx)
	if e == nil || e.Mode != "central" {
		return nil
	}
	bounds, boundsErr := gatewayTextBounds(e)
	if boundsErr != nil {
		return boundsErr
	}
	rawReserved, text := bounds["output_tokens"]
	if !text {
		return nil
	}
	reserved, err := strconv.ParseInt(string(rawReserved), 10, 64)
	if err != nil || reserved <= 0 {
		return errors.New("central output reservation is missing")
	}
	var payload map[string]json.RawMessage
	if json.Unmarshal(body, &payload) != nil {
		return errors.New("invalid final supplier request")
	}
	var model string
	_ = json.Unmarshal(payload["model"], &model)
	if err := checkNativeSearchBody(e, path, model, payload); err != nil {
		return err
	}
	var pricing *PricingService
	if s.billingService != nil {
		pricing = s.billingService.pricingService
	}
	capability, known := pricing.GetTextModelCapabilities(model)
	field := "max_output_tokens"
	executable := reserved
	if path == "/v1/chat/completions" {
		entry, ok := aliyun.LookupTextModel(model)
		if account.Platform == PlatformDashScope {
			// The final native wire payload keeps all limits under parameters.
			// Never accept a client-facing cap in place of the supplier cap.
			if !ok || account.Type != AccountTypeAPIKey || !aliyun.SupportsDashScopeTextModel(account.GetCredential("base_url"), model) {
				return errors.New("unrecognized DashScope chat upstream")
			}
			var params map[string]json.RawMessage
			if json.Unmarshal(payload["parameters"], &params) != nil {
				return errors.New("missing DashScope chat parameters")
			}
			payload = params
		} else if !ok || !account.IsOpenAIApiKey() || !aliyun.IsCompatibleBaseURL(account.GetOpenAIBaseURL()) {
			return errors.New("unrecognized native chat upstream")
		}
		field = entry.ChatLimitField()
		if entry.ChatOutputLimit && capability.ContextWindow > 0 {
			known = true
			executable = min(reserved-aliyunChatLimitMargin, capability.ContextWindow)
		}
		if field == "max_tokens" && aliyunOutputLimit(entry, payload["enable_thinking"]) > reserved {
			return errors.New("mapped chat model output exceeds reserved capability")
		}
	}
	input, parseErr := strconv.ParseInt(string(bounds["input_tokens"]), 10, 64)
	if !known || capability.MaxInputTokens <= 0 || parseErr != nil || capability.MaxInputTokens > input {
		return errors.New("mapped model input exceeds reserved capability")
	}
	if account.Type == AccountTypeOAuth {
		if capability.MaxOutputTokens > reserved {
			return errors.New("mapped OAuth model output exceeds reserved capability")
		}
		return nil
	}
	var limit int64
	if json.Unmarshal(payload[field], &limit) != nil || limit <= 0 || limit > executable {
		return errors.New("supplier output limit exceeds central reservation")
	}
	return nil
}

// ValidateBillingModelCaps is used after a WebSocket turn resolves its actual
// upstream model, before dispatching the separately reserved turn.
func (s *GatewayBillingCoordinator) ValidateBillingModelCaps(e *bc.Execution, upstreamModel string) error {
	if e == nil || e.Mode != "central" {
		return nil
	}
	bounds, boundsErr := gatewayTextBounds(e)
	if boundsErr != nil {
		return boundsErr
	}
	capability, known := s.pricing.GetTextModelCapabilities(upstreamModel)
	if !known || capability.MaxInputTokens <= 0 {
		return errors.New("unknown mapped model capability")
	}
	for meter, cap := range map[string]int64{"input_tokens": capability.MaxInputTokens, "output_tokens": capability.MaxOutputTokens} {
		reserved, err := strconv.ParseInt(string(bounds[meter]), 10, 64)
		if err != nil || reserved < cap {
			return errors.New("mapped model capability exceeds reserved usage")
		}
	}
	return nil
}

// Anthropic and Bedrock accept max_tokens, including their OAuth/API-key paths.
// Check the transformed body just before request construction rather than
// trusting a pre-transform client parameter.
func (s *GatewayService) validateCentralAnthropicBound(ctx context.Context, body []byte, model string) error {
	e := bc.ExecutionFromContext(ctx)
	if e == nil || e.Mode != "central" {
		return nil
	}
	bounds, boundsErr := gatewayTextBounds(e)
	if boundsErr != nil {
		return boundsErr
	}
	rawReserved, text := bounds["output_tokens"]
	if !text {
		return nil
	}
	reserved, err := strconv.ParseInt(string(rawReserved), 10, 64)
	var payload map[string]json.RawMessage
	if err != nil || reserved <= 0 || json.Unmarshal(body, &payload) != nil {
		return errors.New("invalid central Anthropic reservation")
	}
	var limit int64
	if json.Unmarshal(payload["max_tokens"], &limit) != nil || limit <= 0 || limit > reserved {
		return errors.New("Anthropic output limit exceeds central reservation")
	}
	if model == "" {
		_ = json.Unmarshal(payload["model"], &model)
	}
	if err := checkNativeSearchBody(e, "/v1/messages", model, payload); err != nil {
		return err
	}
	// Bedrock's explicit namespace and inference-profile region are transport
	// wrappers, not price-family inference.
	for _, prefix := range []string{"global.", "us.", "eu.", "apac."} {
		model = strings.TrimPrefix(model, prefix)
	}
	model = strings.TrimPrefix(model, "anthropic.")
	model = strings.TrimSuffix(model, ":0")
	model = strings.TrimSuffix(model, "-v1")
	var pricing *PricingService
	if s.billingService != nil {
		pricing = s.billingService.pricingService
	}
	capability, known := pricing.GetTextModelCapabilities(model)
	input, err := strconv.ParseInt(string(bounds["input_tokens"]), 10, 64)
	if !known || capability.MaxInputTokens <= 0 || err != nil || capability.MaxInputTokens > input {
		return errors.New("mapped Anthropic model input exceeds central reservation")
	}
	return nil
}

func gatewayTextBounds(e *bc.Execution) (map[string]bc.Decimal, error) {
	if e == nil {
		return nil, bc.ErrState
	}
	if _, generic := e.Quote.Request.MaximumUsage[gatewayCreditMeter]; !generic {
		return e.Quote.Request.MaximumUsage, nil
	}
	if e.OriginalMaximumUsage["input_tokens"] == "" || e.OriginalMaximumUsage["output_tokens"] == "" {
		return nil, fmt.Errorf("%w: gateway text usage bounds are missing", bc.ErrState)
	}
	return e.OriginalMaximumUsage, nil
}
