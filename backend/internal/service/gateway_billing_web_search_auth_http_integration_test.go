//go:build billing_auth_integration && unit

package service

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Use the same short-lived Kestrel fixture as billingcenter/auth_http_integration_test.go.
// Only the supplier response, pricing catalogue and local store are test doubles.
// Auth verifies both credentials and checks the final PostgreSQL wallet and ledger.
func TestWebSearchAuthRealHTTPContract(t *testing.T) {
	path := os.Getenv("BILLING_AUTH_TEST_FIXTURE")
	if path == "" {
		t.Skip("isolated Auth HTTP fixture is not configured")
	}
	path, err := filepath.EvalSymlinks(path)
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(path, "/private/tmp/") || strings.HasPrefix(path, "/tmp/"))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var fixture struct {
		BaseURL      string `json:"base_url"`
		TokenURL     string `json:"token_url"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		Proof        string `json:"web_search_subject_proof"`
		Tenant       string `json:"web_search_tenant_id"`
		Issuer       string `json:"issuer"`
		Subject      string `json:"actor_user_id"`
		App          string `json:"origin_app_id"`
	}
	require.NoError(t, json.Unmarshal(data, &fixture))
	base, err := url.Parse(fixture.BaseURL)
	require.NoError(t, err)
	require.True(t, net.ParseIP(base.Hostname()).IsLoopback())
	require.Equal(t, fixture.BaseURL+"/connect/token", fixture.TokenURL)
	tokens, err := bc.NewClientCredentialsTokenSource(bc.TokenConfig{
		TokenURL: fixture.TokenURL, ClientID: fixture.ClientID, ClientSecret: fixture.ClientSecret,
		Scopes: []string{"billing.read", "billing.reserve", "billing.dispatch", "billing.settle"}, InsecureLocal: true,
	}, nil)
	require.NoError(t, err)
	client, err := bc.NewClient(bc.Config{BaseURL: fixture.BaseURL, ProducerClientID: fixture.ClientID, InsecureLocal: true}, tokens, nil)
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	p := &GatewayOIDCPrincipal{Issuer: fixture.Issuer, Subject: fixture.Subject, Tenant: fixture.Tenant, ClientID: fixture.App,
		AuthBilled: true, Scopes: []string{"llm.invoke"}}
	const unit bc.Decimal = "0.0120000001"
	deliver := func(event bc.Event, expected bc.Decimal) {
		t.Helper()
		settled, err := client.Deliver(ctx, event)
		require.NoError(t, err)
		require.Equal(t, "settled", settled.State)
		require.True(t, bc.PaymentAmountsEqual(expected, settled.SettledAmount))
		replay, err := client.Deliver(ctx, event)
		require.NoError(t, err)
		require.Equal(t, settled, replay)
	}

	// Standalone search holds one full price before supplier dispatch.
	tool, store, _, _, request := webSearchFixture()
	tool.producer, tool.authority = fixture.ClientID, client
	tool.settings, _ = gatewayOIDCBillingSettings()
	store.workspace = nil // Let Auth resolve the payer from the verified subject.
	receipt, err := tool.DispatchWebSearch(ctx, p, fixture.Proof, request)
	require.NoError(t, err)
	require.Equal(t, unit, receipt.UnitCredits)
	held, err := client.GetOperation(ctx, store.op.Key)
	require.NoError(t, err)
	require.Equal(t, "dispatched", held.State)
	require.True(t, bc.PaymentAmountsEqual(unit, held.ReservedAmount))
	success := true
	_, err = tool.CompleteWebSearch(ctx, WebSearchCompletion{OperationID: receipt.OperationID, OriginAppID: receipt.OriginAppID, Success: &success, Provider: "tavily"})
	require.NoError(t, err)
	require.Len(t, store.ledger, 1)
	deliver(store.terminal, unit)

	// Model usage and the two completed searches must share one actual-usage debit.
	s, repo, _, _ := gatewayBillingFixture()
	s.producer, s.authority, s.creditPricer = fixture.ClientID, client, &policyCreditPricer{}
	s.settings, _ = gatewayOIDCBillingSettings()
	route := GatewayBillingRoute{Mode: "central", DynamicAuthority: true, Issuer: p.Issuer, TenantID: p.Tenant, ActorUserID: p.Subject}
	body := []byte(`{"model":"gpt-6-sol","max_output_tokens":50,"tools":[{"type":"web_search"}],"max_tool_calls":2}`)
	opID := "go-native-search-" + uuid.NewString()
	group := &Group{ID: 1, Platform: PlatformOpenAI, Status: StatusActive, Hydrated: true, RateMultiplier: 1}
	key := &APIKey{UserID: 1, GroupID: &group.ID, Group: group}
	e, err := s.PrepareForKey(ctx, route, p, fixture.Proof, "/v1/responses", opID, body, key)
	require.NoError(t, err)
	require.Equal(t, bc.Reserved, repo.op.State)
	require.Equal(t, bc.ChargeModeActualUsage, e.Quote.Request.ChargeMode)
	require.True(t, bc.PaymentAmountsEqual("0", e.Quote.Request.MaximumUsage[gatewayCreditMeter]))
	var frozen gatewayCreditPriceSnapshot
	require.NoError(t, json.Unmarshal(e.GatewayPricingSnapshot, &frozen))
	require.Equal(t, unit, frozen.SearchUnitCredits)
	ctx = bc.WithExecution(ctx, e)
	require.NoError(t, bc.BeforeSupplierRequest(ctx))
	require.Equal(t, bc.Dispatched, repo.op.State)
	usage, ok := extractOpenAIUsageFromJSONBytes([]byte(`{"status":"completed","usage":{"input_tokens":10,"output_tokens":20},"output":[
		{"type":"web_search_call","id":"a","status":"completed","action":{"type":"search"}},
		{"type":"web_search_call","id":"b","status":"completed","action":{"type":"search"}}]}`))
	require.True(t, ok)
	modelUsage := ClaudeUsage{InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens}
	gateway := &GatewayService{billingService: &BillingService{}, resolver: &ModelPricingResolver{}}
	cost, _, rate, err := gateway.frozenGatewayCreditCost(ctx, e, &ForwardResult{Usage: modelUsage}, &recordUsageOpts{})
	require.NoError(t, err)
	require.Equal(t, 12.5, cost.ActualCost)
	cmd := &UsageBillingCommand{RequestID: opID, InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
		ActualCost: cost.ActualCost, RateMultiplier: rate, search: usage.search}
	require.NoError(t, attachCentralUsage(ctx, cmd))
	require.Equal(t, 2, cmd.WebSearchRequests)
	require.Equal(t, bc.Decimal("0.0240000002"), cmd.WebSearchCredits)
	require.NotNil(t, cmd.CentralEvent)
	var bill bc.SettleRequest
	require.NoError(t, json.Unmarshal(cmd.CentralEvent.Body, &bill))
	require.Equal(t, map[string]bc.Decimal{gatewayCreditMeter: "12.5240000002"}, bill.Usage)
	deliver(*cmd.CentralEvent, "12.5240000002")
	require.NoError(t, os.WriteFile(path+".web-search-done", nil, 0600))
}
