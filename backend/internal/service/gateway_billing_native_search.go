package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/shopspring/decimal"
	"github.com/tidwall/gjson"
)

const searchMeter = "web_search_requests"

func nativeSearchProvider(path, model string) string {
	model = strings.ToLower(strings.TrimSpace(model))
	if prefix, suffix, ok := strings.Cut(model, "/"); ok && (prefix == "openai" || prefix == "anthropic" || prefix == "moonshot" || prefix == "qwen") {
		model = suffix
	}
	switch path {
	case "/v1/messages":
		if strings.HasPrefix(model, "claude-") {
			return "anthropic"
		}
	case "/responses", "/v1/responses":
		switch {
		case strings.HasPrefix(model, "gpt-"):
			return "openai"
		case model == "qwen4-max":
			return "qwen"
		case model == "kimi-k3":
			return "kimi"
		}
	}
	return ""
}

// Only top-level hosted declarations grant access. Replayed assistant items
// are input history, never evidence of a new charge.
func nativeSearchBound(path, model string, payload map[string]json.RawMessage) (int, error) {
	unsupported := func() (int, error) {
		return 0, NewBillingRequestError(BillingRequestUnsupported, "web search requires a supported HTTP endpoint and bounded native tool")
	}
	if _, ok := payload["web_search_options"]; ok {
		return unsupported()
	}
	if raw, ok := payload["enable_search"]; ok && string(raw) != "false" {
		return unsupported()
	}
	if strings.Contains(strings.ToLower(model), "-search-api") {
		return unsupported()
	}
	if len(payload["tools"]) == 0 {
		return 0, nil
	}
	var tools []map[string]json.RawMessage
	if json.Unmarshal(payload["tools"], &tools) != nil {
		return unsupported()
	}
	bound := 0
	for _, tool := range tools {
		var typ, name string
		_ = json.Unmarshal(tool["type"], &typ)
		_ = json.Unmarshal(tool["name"], &name)
		if !strings.HasPrefix(typ, "web_search") {
			// The legacy emulation layer also recognizes a tool by its name.
			if typ == "google_search" || name == "$web_search" || typ == "builtin_function" {
				return unsupported()
			}
			continue
		}
		if bound != 0 {
			return unsupported()
		}
		switch nativeSearchProvider(path, model) {
		case "anthropic":
			if typ != "web_search_20250305" || name != "web_search" || json.Unmarshal(tool["max_uses"], &bound) != nil || bound < 1 || bound > 5 {
				return unsupported()
			}
		case "openai":
			if typ != "web_search" || json.Unmarshal(payload["max_tool_calls"], &bound) != nil || bound < 1 || bound > 5 {
				return unsupported()
			}
		case "qwen", "kimi":
			if typ != "web_search" {
				return unsupported()
			}
			bound = 100
		default:
			return unsupported()
		}
	}
	return bound, nil
}

// Validate the final supplier body too. Channel mapping or a protocol adapter
// must not silently remove an executable search limit or switch meters.
func checkNativeSearchBody(e *bc.Execution, path, model string, payload map[string]json.RawMessage) error {
	bound, err := nativeSearchBound(path, model, payload)
	if err != nil {
		return err
	}
	expected := e.OriginalMaximumUsage[searchMeter]
	if expected == "" && bound == 0 {
		return nil
	}
	if expected == "" || string(expected) != strconv.Itoa(bound) ||
		nativeSearchProvider(path, model) != nativeSearchProvider(path, strings.TrimPrefix(e.ProductKey, "ai:")) {
		return fmt.Errorf("%w: supplier search tool differs from admitted route", bc.ErrState)
	}
	return nil
}

func validSearchPrice(price decimal.Decimal) bool {
	return !price.IsNegative() && price.Exponent() >= -10 && price.LessThan(decimal.New(1, 8))
}

func (s *GatewayBillingCoordinator) freezeSearchPrice(ctx context.Context, bound, maximum bc.Decimal, raw json.RawMessage) (bc.Decimal, json.RawMessage, error) {
	authority, ok := s.authority.(webSearchAuthority)
	if !ok {
		return "", nil, bc.ErrState
	}
	unit, err := authority.WebSearchUnitCredits(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("%w: platform web search price unavailable: %w", bc.ErrState, err)
	}
	var snap gatewayCreditPriceSnapshot
	price, priceErr := decimal.NewFromString(string(unit))
	modelMax, maxErr := decimal.NewFromString(string(maximum))
	count, countErr := strconv.Atoi(string(bound))
	if priceErr != nil || !validSearchPrice(price) || maxErr != nil || modelMax.IsNegative() || countErr != nil || count < 1 || count > 100 || json.Unmarshal(raw, &snap) != nil {
		return "", nil, bc.ErrState
	}
	total := modelMax.Add(price.Mul(decimal.NewFromInt(int64(count))))
	if total.GreaterThanOrEqual(decimal.New(1, 10)) {
		return "", nil, bc.ErrState
	}
	snap.SearchUnitCredits = unit
	frozen, err := json.Marshal(snap)
	return bc.Decimal(total.String()), frozen, err
}

// Search evidence comes exclusively from the upstream response. Completion
// markers bound the receipts for this turn; stream deltas never increment fees.
type searchReceipt struct {
	complete bool
	invalid  bool
	calls    int
	reported *int
	seen     map[string]bool
	pending  map[string]struct{}
}

func (r *searchReceipt) readCount(value gjson.Result) {
	if !value.Exists() {
		return
	}
	count, err := strconv.Atoi(value.Raw)
	if value.Type != gjson.Number || err != nil || count < 0 || count > 100 {
		r.invalid = true
		return
	}
	r.reported = &count
}

// An upstream invocation without a final result or an authoritative count
// is not a confirmed zero. Leave it for reconciliation.
func (r *searchReceipt) started(id gjson.Result) {
	if id.Type != gjson.String || strings.TrimSpace(id.Str) == "" || len(id.Str) > 512 {
		r.invalid = true
		return
	}
	if r.pending == nil {
		r.pending = make(map[string]struct{})
	}
	if _, done := r.seen[id.Str]; done {
		return
	}
	if len(r.pending) >= 100 {
		r.invalid = true
		return
	}
	r.pending[id.Str] = struct{}{}
}

func (r *searchReceipt) observe(id gjson.Result, success bool) {
	delete(r.pending, id.Str)
	if id.Type != gjson.String || strings.TrimSpace(id.Str) == "" || len(id.Str) > 512 {
		r.invalid = true
		return
	}
	if r.seen == nil {
		r.seen = make(map[string]bool)
	}
	if previous, ok := r.seen[id.Str]; ok {
		if previous != success {
			r.invalid = true
		}
		return
	}
	if len(r.seen) >= 100 {
		r.invalid = true
		return
	}
	r.seen[id.Str] = success
	if success {
		r.calls++
	}
}

// Some Responses providers send finished items individually, then leave
// response.completed.output empty. Merge both representations by call ID.
func (r *searchReceipt) responsesItem(item gjson.Result) {
	if item.Get("type").String() != "web_search_call" {
		return
	}
	delete(r.pending, item.Get("id").String())
	switch item.Get("status").String() {
	case "failed":
		return
	case "completed":
	default:
		r.invalid = true
		return
	}
	switch item.Get("action.type").String() {
	case "search":
		r.observe(item.Get("id"), true)
	case "open_page", "find_in_page":
	default:
		r.invalid = true
	}
}

func (u *OpenAIUsage) completeSearch(response gjson.Result) {
	output := response.Get("output")
	if !output.IsArray() || response.Get("status").String() != "completed" {
		u.search = nil
		return
	}
	if u.search == nil {
		u.search = &searchReceipt{}
	}
	u.search.complete = true
	u.search.readCount(response.Get("tool_usage.web_search.num_requests"))
	output.ForEach(func(_, item gjson.Result) bool {
		u.search.responsesItem(item)
		return !u.search.invalid
	})
}

func (r *searchReceipt) anthropicBlock(block gjson.Result) {
	if block.Get("type").String() == "server_tool_use" && block.Get("name").String() == "web_search" {
		r.started(block.Get("id"))
		return
	}
	if block.Get("type").String() != "web_search_tool_result" {
		return
	}
	content := block.Get("content")
	if !content.IsArray() && content.Get("type").String() != "web_search_tool_result_error" {
		r.invalid = true
		return
	}
	r.observe(block.Get("tool_use_id"), content.IsArray())
}

func (u *ClaudeUsage) searchEvent(frame gjson.Result) {
	switch frame.Get("type").String() {
	case "message_start":
		u.search = &searchReceipt{}
		u.search.readCount(frame.Get("message.usage.server_tool_use.web_search_requests"))
	case "message_delta":
		if u.search != nil {
			u.search.readCount(frame.Get("usage.server_tool_use.web_search_requests"))
		}
	case "content_block_start":
		if u.search != nil {
			u.search.anthropicBlock(frame.Get("content_block"))
		}
	case "message_stop":
		if u.search != nil {
			u.search.complete = true
		}
	}
}

func anthropicSearchReceipt(body []byte) *searchReceipt {
	message := gjson.ParseBytes(body)
	if !message.Get("content").IsArray() {
		return nil
	}
	receipt := &searchReceipt{complete: true}
	receipt.readCount(message.Get("usage.server_tool_use.web_search_requests"))
	message.Get("content").ForEach(func(_, block gjson.Result) bool { receipt.anthropicBlock(block); return !receipt.invalid })
	return receipt
}

func (r *searchReceipt) measured(provider string) (int, error) {
	if r == nil || !r.complete || r.invalid {
		return 0, bc.ErrState
	}
	switch provider {
	case "anthropic":
		if r.reported != nil {
			if len(r.seen) == 0 && (len(r.pending) == 0 || *r.reported >= len(r.pending)) {
				return *r.reported, nil
			}
			if *r.reported < r.calls || *r.reported > len(r.seen) {
				return 0, bc.ErrState
			}
		}
	case "qwen":
		if r.reported != nil {
			return *r.reported, nil
		}
		if r.calls > 0 {
			return 0, bc.ErrState
		}
	case "openai", "kimi":
	default:
		return 0, bc.ErrState
	}
	if len(r.pending) > 0 {
		return 0, bc.ErrState
	}
	return r.calls, nil
}

func attachNativeSearchCharge(e *bc.Execution, cmd *UsageBillingCommand, usage map[string]bc.Decimal, modelCost bc.Decimal) (bc.Decimal, error) {
	if e.OriginalMaximumUsage[searchMeter] == "" {
		return modelCost, nil
	}
	var snap gatewayCreditPriceSnapshot
	if json.Unmarshal(e.GatewayPricingSnapshot, &snap) != nil || snap.SearchUnitCredits == "" {
		return "", bc.ErrState
	}
	path := "/v1/responses"
	if snap.EffectivePlatform == PlatformAnthropic {
		path = "/v1/messages"
	}
	count, err := cmd.search.measured(nativeSearchProvider(path, strings.TrimPrefix(e.ProductKey, "ai:")))
	if err != nil {
		return "", fmt.Errorf("%w: native search receipt is incomplete", bc.ErrState)
	}
	unit, err := decimal.NewFromString(string(snap.SearchUnitCredits))
	if err != nil || !validSearchPrice(unit) {
		return "", bc.ErrState
	}
	base, err := decimal.NewFromString(string(modelCost))
	if err != nil {
		return "", bc.ErrState
	}
	fee := unit.Mul(decimal.NewFromInt(int64(count)))
	total := base.Add(fee)
	if total.GreaterThanOrEqual(decimal.New(1, 10)) {
		return "", bc.ErrState
	}
	usage[searchMeter] = bc.Decimal(strconv.Itoa(count))
	cmd.WebSearchRequests = count
	cmd.WebSearchCredits = bc.Decimal(fee.String())
	cmd.ExactUsage = usage
	cmd.ExactActualCost = bc.Decimal(total.String())
	return cmd.ExactActualCost, nil
}

func allowedSearchItem(typ string, limit int) bool {
	switch typ {
	case "web_search", "web_search_20250305":
		return limit > 0
	case "web_search_call", "web_search_result", "web_search_tool_result", "web_search_result_location", "web_search_tool_result_error":
		return true
	}
	return false
}
