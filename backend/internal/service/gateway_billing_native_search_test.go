//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/stretchr/testify/require"
)

type searchTestAuthority struct {
	*gatewayBillingAuthorityStub
	price bc.Decimal
	err   error
	calls int
}

func (a *searchTestAuthority) WebSearchUnitCredits(context.Context) (bc.Decimal, error) {
	a.calls++
	return a.price, a.err
}

const testSearchRequest = `{"model":"gpt-6.1-sol","max_output_tokens":20,"tools":[{"type":"web_search"}],"max_tool_calls":3,"input":[{"type":"web_search_call","id":"previous","status":"completed","action":{"type":"search"}}],"web_search_requests":99}`
const testSearchResult = `{"status":"completed","usage":{"input_tokens":17,"output_tokens":4,"x_tools":{"web_search":{"count":9}}},"output":[
 {"type":"web_search_call","id":"a","status":"completed","action":{"type":"search"}},
 {"type":"web_search_call","id":"a","status":"completed","action":{"type":"search"}},
 {"type":"web_search_call","id":"b","status":"completed","action":{"type":"open_page"}},
 {"type":"web_search_call","id":"c","status":"completed","action":{"type":"find_in_page"}},
 {"type":"web_search_call","id":"d","status":"failed"},
 {"type":"web_search_call","id":"e","status":"completed","action":{"type":"search"}}]}`

func TestNativeSearchPriceFrozenOnceAndAddedToOnlySettlement(t *testing.T) {
	s, repo, authority, principal, key := gatewayPricingReplayFixture(t)
	a := &searchTestAuthority{gatewayBillingAuthorityStub: authority, price: "0.0120000001"}
	s.authority = a
	ctx := context.WithValue(context.Background(), oidcBillingMultiplierContextKey{}, 10.0)
	prepare := func() (*bc.Execution, error) {
		return s.PrepareForKey(ctx, *repo.route, principal, "proof", "/v1/responses", "search", []byte(testSearchRequest), key)
	}
	e, err := prepare()
	require.NoError(t, err)
	require.Equal(t, bc.Decimal("3"), e.OriginalMaximumUsage[searchMeter])
	require.Len(t, a.quoted.MaximumUsage, 1)
	var snap gatewayCreditPriceSnapshot
	require.NoError(t, json.Unmarshal(e.GatewayPricingSnapshot, &snap))
	require.Equal(t, 20.0, snap.RateMultiplier)
	require.Equal(t, a.price, snap.SearchUnitCredits)
	a.price = "5"
	_, err = prepare()
	require.NoError(t, err)
	require.Equal(t, 1, a.calls)
	require.Equal(t, 1, a.quoteCalls)
	ctx = bc.WithExecution(ctx, e)
	require.NoError(t, bc.BeforeSupplierRequest(ctx))
	usage, ok := extractOpenAIUsageFromJSONBytes([]byte(testSearchResult))
	require.True(t, ok)
	cmd := &UsageBillingCommand{RequestID: "search", InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens, ActualCost: 0.125, RateMultiplier: 20, search: usage.search}
	require.NoError(t, attachCentralUsage(ctx, cmd))
	require.Equal(t, 2, cmd.WebSearchRequests)
	require.Equal(t, bc.Decimal("0.0240000002"), cmd.WebSearchCredits)
	require.Equal(t, bc.Decimal("0.1490000002"), cmd.ExactActualCost)
	require.Equal(t, bc.Decimal("2"), cmd.ExactUsage[searchMeter])
	var settlement bc.SettleRequest
	require.NoError(t, json.Unmarshal(cmd.CentralEvent.Body, &settlement))
	require.Equal(t, map[string]bc.Decimal{gatewayCreditMeter: "0.1490000002"}, settlement.Usage)
	before := cmd.RequestFingerprint
	require.NoError(t, attachCentralUsage(ctx, cmd))
	require.Equal(t, before, cmd.RequestFingerprint)
	for _, bad := range []*searchReceipt{nil, {complete: false, calls: 1}, {complete: true, calls: 4}, {complete: true, invalid: true}} {
		invalid := &UsageBillingCommand{RequestID: "bad", InputTokens: 1, ActualCost: 0.125, search: bad}
		require.ErrorIs(t, attachCentralUsage(ctx, invalid), bc.ErrState)
		require.Nil(t, invalid.CentralEvent)
	}
	noSearch, ok := extractOpenAIUsageFromJSONBytes([]byte(`{"status":"completed","output":[{"type":"message"}]}`))
	require.True(t, ok)
	zero := &UsageBillingCommand{RequestID: "zero", InputTokens: 1, ActualCost: 0.125, search: noSearch.search}
	require.NoError(t, attachCentralUsage(ctx, zero))
	require.Zero(t, zero.WebSearchRequests)
	require.Equal(t, bc.Decimal("0.125"), zero.ExactActualCost)
}

func TestNativeSearchRepeatedApplyNeverAddsFeesToTheCombinedLog(t *testing.T) {
	s, repo, authority, principal, key := gatewayPricingReplayFixture(t)
	s.authority = &searchTestAuthority{gatewayBillingAuthorityStub: authority, price: "0.0120000001"}
	ctx := context.Background()
	e, err := s.PrepareForKey(ctx, *repo.route, principal, "proof", "/v1/responses", "retry", []byte(testSearchRequest), key)
	require.NoError(t, err)
	ctx = bc.WithExecution(ctx, e)
	require.NoError(t, bc.BeforeSupplierRequest(ctx))
	usage, ok := extractOpenAIUsageFromJSONBytes([]byte(testSearchResult))
	require.True(t, ok)
	log := &UsageLog{InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens, ActualCost: 0.125}
	params := &postUsageBillingParams{APIKey: key, User: &User{}, Account: &Account{},
		Cost: &CostBreakdown{ActualCost: 0.125}, search: usage.search}
	deps := &billingDeps{deferredService: &DeferredService{}}
	store := &openAIRecordUsageBillingRepoStub{err: errors.New("failed transaction")}
	_, err = applyUsageBilling(ctx, "retry", log, params, deps, store)
	require.ErrorIs(t, err, store.err)
	require.Equal(t, 0.125, log.ActualCost)
	original := store.lastCmd
	store.err = nil
	for _, fresh := range []bool{true, false} {
		store.result = &UsageBillingApplyResult{Applied: fresh}
		applied, err := applyUsageBilling(ctx, "retry", log, params, deps, store)
		require.NoError(t, err)
		require.Equal(t, fresh, applied)
		require.Equal(t, 0.1490000002, log.ActualCost)
		require.Equal(t, bc.Decimal("0.1490000002"), store.lastCmd.ExactActualCost)
		require.Equal(t, original.RequestFingerprint, store.lastCmd.RequestFingerprint)
		require.Equal(t, original.CentralEvent.Body, store.lastCmd.CentralEvent.Body)
		require.Zero(t, store.lastCmd.BalanceCost)
	}
}

func TestNativeSearchAdmissionFailsClosed(t *testing.T) {
	for _, tc := range []struct{ path, body string }{
		{"/ws/responses", testSearchRequest},
		{"/v1/chat/completions", testSearchRequest},
		{"/v1/messages", testSearchRequest},
		{"/v1/responses", `{"model":"gpt-6.1-sol","tools":[{"type":"web_search"}]}`},
		{"/v1/responses", `{"model":"gpt-6.1-sol","tools":[{"type":"web_search"}],"max_tool_calls":6}`},
		{"/v1/responses", `{"model":"gpt-6.1-sol","tools":[{"type":"web_search"},{"type":"web_search"}],"max_tool_calls":5}`},
		{"/v1/responses", `{"model":"gpt-6.1-sol","tools":[{"type":"web_search_preview"}],"max_tool_calls":1}`},
		{"/v1/responses", `{"model":"qwen3.8-max","tools":[{"type":"web_search"}]}`},
		{"/v1/chat/completions", `{"model":"kimi-k3","tools":[{"type":"builtin_function","function":{"name":"$web_search"}}]}`},
		{"/v1/chat/completions", `{"model":"qwen4-max","enable_search":true}`},
		{"/v1/chat/completions", `{"model":"gpt-6.1-sol","web_search_options":{}}`},
		{"/v1/messages", `{"model":"claude-opus-5-5","tools":[{"type":"web_search_20250305","name":"web_search","max_uses":6}]}`},
	} {
		_, err := textBillingQuoteRequest(tc.path, "bad", []byte(tc.body))
		require.Error(t, err, tc.body)
	}
	s, repo, authority, principal, key := gatewayPricingReplayFixture(t)
	a := &searchTestAuthority{gatewayBillingAuthorityStub: authority, err: errors.New("unavailable")}
	s.authority = a
	_, err := s.PrepareForKey(context.Background(), *repo.route, principal, "proof", "/v1/responses", "price-failure", []byte(testSearchRequest), key)
	require.ErrorIs(t, err, bc.ErrState)
	require.Zero(t, a.reserves)
	require.Zero(t, a.quoteCalls)
	a.price = "0.012"
	a.err = nil
	max, _, err := s.freezeSearchPrice(context.Background(), "5", "9.99", json.RawMessage(`{}`))
	require.NoError(t, err)
	require.Equal(t, bc.Decimal("10.05"), max)
	_, _, err = s.freezeSearchPrice(context.Background(), "5", "9999999999.99", json.RawMessage(`{}`))
	require.ErrorIs(t, err, bc.ErrState)
	q, err := textBillingQuoteRequest("/v1/responses", "ok", []byte(testSearchRequest))
	require.NoError(t, err)
	e := &bc.Execution{OriginalMaximumUsage: q.MaximumUsage, ProductKey: q.ProductKey}
	var payload map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(testSearchRequest), &payload))
	require.NoError(t, checkNativeSearchBody(e, "/v1/responses", "gpt-6.1-sol", payload))
	payload["max_tool_calls"] = json.RawMessage("4")
	require.Error(t, checkNativeSearchBody(e, "/v1/responses", "gpt-6.1-sol", payload))
	delete(payload, "tools")
	require.Error(t, checkNativeSearchBody(e, "/v1/responses", "gpt-6.1-sol", payload))
}

func TestNativeSearchResponsesReceiptsAndActualUsage(t *testing.T) {
	svc := &OpenAIGatewayService{}
	var usage OpenAIUsage
	svc.parseSSEUsage(`{"type":"response.web_search_call.completed","item_id":"a"}`, &usage)
	_, err := usage.search.measured("openai")
	require.Error(t, err)
	svc.parseSSEUsage(`{"type":"response.completed","response":`+testSearchResult+`}`, &usage)
	for _, source := range []string{"openai", "kimi"} {
		count, err := usage.search.measured(source)
		require.NoError(t, err)
		require.Equal(t, 2, count)
	}
	_, err = usage.search.measured("qwen")
	require.Error(t, err)
	for _, model := range []string{"qwen4-max", "kimi-k3"} {
		t.Run(model, func(t *testing.T) {
			s, repo, authority, principal, key := gatewayPricingReplayFixture(t)
			s.authority = &searchTestAuthority{gatewayBillingAuthorityStub: authority, price: "0.012"}
			body := []byte(`{"model":"` + model + `","max_output_tokens":20,"tools":[{"type":"web_search"}]}`)
			prepare := func() (*bc.Execution, error) {
				return s.PrepareForKey(context.Background(), *repo.route, principal, "proof", "/v1/responses", "usage", body, key)
			}
			_, err := prepare()
			require.Error(t, err)
			if model == "kimi-k3" {
				// Kimi has no built-in token price. A real deployment needs the
				// provider's catalog or a platform administrator's model price.
				policies, _ := newAdminPolicyFixture()
				enabled := true
				_, err := policies.Update(context.Background(), AdminModelPolicyUpdate{Model: model, Enabled: &enabled,
					Pricing: &AdminModelPrice{BillingMode: BillingModeToken, PriceUnit: "million_tokens", InputPricePerMillion: testPtrFloat64(1), OutputPricePerMillion: testPtrFloat64(2)}})
				require.NoError(t, err)
				s.creditPricer.(*gatewayCreditPriceCalculator).gateway.resolver.SetAdminModelPolicies(policies)
			}
			s.settings, _ = gatewayOIDCBillingSettings()
			e, err := prepare()
			require.NoError(t, err)
			require.Equal(t, bc.ChargeModeActualUsage, e.Quote.Request.ChargeMode)
			require.Equal(t, bc.Decimal("100"), e.OriginalMaximumUsage[searchMeter])
			ctx := bc.WithExecution(context.Background(), e)
			require.NoError(t, bc.BeforeSupplierRequest(ctx))
			input := usage
			expected := bc.Decimal("0.149")
			if model == "qwen4-max" {
				expected = "0.161"
				svc.parseSSEUsage(`{"type":"response.completed","response":{"tool_usage":{"web_search":{"num_requests":3}},`+testSearchResult[1:]+`}`, &input)
			}
			cmd := &UsageBillingCommand{RequestID: "usage", InputTokens: 17, ActualCost: 0.125, search: input.search}
			require.NoError(t, attachCentralUsage(ctx, cmd))
			require.Equal(t, expected, cmd.ExactActualCost)
		})
	}
	for _, invalid := range []string{`"2"`, "-1", "101", "0.1"} {
		u, _ := extractOpenAIUsageFromJSONBytes([]byte(`{"status":"completed","output":[],"tool_usage":{"web_search":{"num_requests":` + invalid + `}}}`))
		_, err = u.search.measured("qwen")
		require.Error(t, err)
	}
}

func TestNativeSearchClaudeCumulativeReceiptsAndToolErrors(t *testing.T) {
	q, err := textBillingQuoteRequest("/v1/messages", "claude", []byte(`{"model":"claude-opus-5-5","tools":[{"name":"web_search","type":"web_search_20250305","max_uses":5}],"max_tokens":512}`))
	require.NoError(t, err)
	require.Equal(t, bc.Decimal("5"), q.MaximumUsage[searchMeter])
	const reported = `{"input_tokens":12,"output_tokens":9,"server_tool_use":{"web_search_requests":2}}`
	const success = `{"type":"web_search_tool_result","tool_use_id":"a","content":[]}`
	const failed = `{"type":"web_search_tool_result","tool_use_id":"b","content":{"type":"web_search_tool_result_error","error_code":"unavailable"}}`
	svc := &GatewayService{}
	for _, parse := range []func(string, *ClaudeUsage){svc.parseSSEUsage, svc.parseSSEUsagePassthrough} {
		var usage ClaudeUsage
		parse(`{"type":"message_start","message":{"usage":`+reported+`}}`, &usage)
		parse(`{"type":"content_block_start","content_block":`+success+`}`, &usage)
		parse(`{"type":"content_block_start","content_block":`+failed+`}`, &usage)
		parse(`{"type":"message_delta","usage":`+reported+`}`, &usage)
		_, err := usage.search.measured("anthropic")
		require.Error(t, err)
		parse(`{"type":"message_stop"}`, &usage)
		count, err := usage.search.measured("anthropic")
		require.NoError(t, err)
		require.Equal(t, 1, count)
	}
	usage := parseClaudeUsageFromResponseBody([]byte(`{"usage":` + reported + `,"content":[` + success + `,` + failed + `]}`))
	count, err := usage.search.measured("anthropic")
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func TestNativeSearchRequiresTerminalAndDeduplicatesFinishedItems(t *testing.T) {
	svc := &OpenAIGatewayService{}
	done := `{"type":"response.output_item.done","item":{"type":"web_search_call","id":"a","status":"completed","action":{"type":"search"}}}`
	terminal := `{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":12,"output_tokens":5},"output":[]}}`
	var usage OpenAIUsage
	svc.parseSSEUsage(done, &usage)
	_, err := usage.search.measured("openai")
	require.ErrorIs(t, err, bc.ErrState)
	svc.parseSSEUsage(done, &usage)
	svc.parseSSEUsage(`{"type":"response.completed","response":`+testSearchResult+`}`, &usage)
	count, err := usage.search.measured("openai")
	require.NoError(t, err)
	require.Equal(t, 2, count)
	result := svc.parseSSEUsageFromBody("data: " + done + "\n\ndata: " + terminal + "\n\n")
	count, err = result.search.measured("openai")
	require.NoError(t, err)
	require.Equal(t, 1, count)
}

func TestNativeSearchMissingResultsAreNotConfirmedZero(t *testing.T) {
	claude := parseClaudeUsageFromResponseBody([]byte(`{"content":[{"type":"server_tool_use","id":"srv_1","name":"web_search"}],"usage":{"input_tokens":10,"output_tokens":4}}`))
	_, err := claude.search.measured("anthropic")
	require.ErrorIs(t, err, bc.ErrState)
	svc := &OpenAIGatewayService{}
	var usage OpenAIUsage
	svc.parseSSEUsage(`{"type":"response.output_item.added","item":{"type":"web_search_call","id":"a","status":"in_progress"}}`, &usage)
	svc.parseSSEUsage(`{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":12,"output_tokens":5},"output":[]}}`, &usage)
	_, err = usage.search.measured("openai")
	require.ErrorIs(t, err, bc.ErrState)
}
