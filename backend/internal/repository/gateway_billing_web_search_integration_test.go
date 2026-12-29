//go:build billing_integration

package repository

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Exercise the actual HTTP client, coordinator, PostgreSQL transaction,
// outbox worker and user-facing usage query without a model key.
func TestGatewayWebSearchBillingIntegration(t *testing.T) {
	repo, db := billingCenterTestRepository(t)
	gatewayBillingUsageSchema(t, db)
	ctx := context.Background()
	operationID := "tabro-search-v1-tool-" + strings.Repeat("a", 64)
	hash := strings.Repeat("b", 64)
	var priceReads, dispatches, settlements atomic.Int32
	authority := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		enc := json.NewEncoder(w)
		if r.URL.Path == "/token" {
			_, _ = w.Write([]byte(`{"access_token":"producer-token","token_type":"Bearer","expires_in":3600}`))
			return
		}
		assert.Equal(t, "Bearer producer-token", r.Header.Get("Authorization"))
		reserve := bc.ReserveRequest{OperationID: operationID, BillingAccountID: "payer", OwnerEpoch: 7, PriceVersionID: "price", BalanceID: "wallet", RequestPayloadHash: hash, MaximumUsage: map[string]bc.Decimal{"credit_amount": "0.01"}, ServiceTier: "default"}
		hold := bc.Reservation{OperationID: operationID, ReservationID: "reservation", State: "reserved", Version: 1, BillingAccountID: "payer", OwnerEpoch: 7, WalletUnit: "legacy_credit", PriceVersionID: "price", ProductVersion: "gateway-credits-v1", BalanceID: "wallet", ReservedAmount: "0.0100000000", SettledAmount: "0", ExpiresAt: time.Now().UTC().Add(time.Hour)}
		switch r.URL.Path {
		case "/internal/billing/v1/web-search/price":
			priceReads.Add(1)
			_, _ = w.Write([]byte(`{"unit_credits":"0.01"}`))
		case "/internal/billing/v1/quotes":
			var q bc.ProofRequest[bc.QuoteRequest]
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&q))
			assert.Equal(t, "agent", q.OriginAppID)
			assert.Equal(t, "user-proof", q.SubjectProof)
			assert.Equal(t, "gateway:credits", q.Request.ProductKey)
			assert.Equal(t, reserve.MaximumUsage, q.Request.MaximumUsage)
			assert.NoError(t, enc.Encode(bc.Quote{QuoteID: "quote", Request: reserve, EstimatedAmount: "0.0100", WalletUnit: hold.WalletUnit, ProductVersion: hold.ProductVersion}))
		case "/internal/billing/v1/reservations":
			var q bc.ProofRequest[bc.ReserveRequest]
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&q))
			assert.Equal(t, reserve, q.Request)
			assert.Equal(t, "user-proof", q.SubjectProof)
			assert.NoError(t, enc.Encode(hold))
		case "/internal/billing/v1/reservations/reservation/dispatch":
			dispatches.Add(1)
			hold.State, hold.Version = "dispatched", 2
			assert.NoError(t, enc.Encode(hold))
		case "/internal/billing/v1/reservations/reservation/settle":
			settlements.Add(1)
			var q bc.SettleRequest
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&q))
			assert.Equal(t, reserve.MaximumUsage, q.Usage)
			assert.True(t, q.UsageComplete)
			assert.Equal(t, int64(2), q.ExpectedVersion)
			hold.State, hold.Version, hold.SettledAmount = "settled", 3, "0.01"
			assert.NoError(t, enc.Encode(hold))
		default:
			t.Errorf("unexpected authority route %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer authority.Close()
	cfg := &config.Config{BillingCenter: config.BillingCenterConfig{Enabled: true, ProducerClientID: "gateway-billing", ClientSecret: "test-only", InsecureLocal: true, BaseURL: authority.URL, TokenURL: authority.URL + "/token"}}
	billing, err := service.ProvideGatewayBillingCoordinator(cfg, repo, nil, nil, nil)
	require.NoError(t, err)
	defer billing.Stop()
	actor := &service.GatewayOIDCPrincipal{Issuer: "https://auth.example", Subject: "member", Tenant: "team", ClientID: "agent", Scopes: []string{"llm.invoke"}}
	input := service.WebSearchDispatch{OperationID: operationID, PayloadHash: hash}
	_, err = billing.DispatchWebSearch(ctx, actor, "user-proof", input)
	require.ErrorIs(t, err, service.ErrWebSearchUnavailable, "OIDC billing is off and no route was migrated")
	_, err = db.Exec(`INSERT INTO billing_center_workspace_routes(oidc_issuer,tenant_id,billing_account_id,owner_epoch,billing_mode) VALUES ($1,$2,'payer',7,'central')`, actor.Issuer, actor.Tenant)
	require.NoError(t, err)
	receipt, err := billing.DispatchWebSearch(ctx, actor, "user-proof", input)
	require.NoError(t, err)
	require.Equal(t, bc.Dispatched, receipt.State)
	_, err = billing.DispatchWebSearch(ctx, actor, "user-proof", input)
	require.ErrorIs(t, err, bc.ErrConflict)
	require.Equal(t, int32(1), dispatches.Load())
	ok := true
	complete := service.WebSearchCompletion{OperationID: operationID, OriginAppID: receipt.OriginAppID, Success: &ok, Provider: "tavily"}
	_, err = db.Exec(`ALTER TABLE gateway_usage_ledger ADD CONSTRAINT reject_test_search CHECK(web_search_requests=0)`)
	require.NoError(t, err)
	_, err = billing.CompleteWebSearch(ctx, complete)
	require.Error(t, err)
	var rows int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM billing_center_outbox`).Scan(&rows))
	require.Zero(t, rows, "ledger rejection must also roll back the terminal command")
	_, err = db.Exec(`ALTER TABLE gateway_usage_ledger DROP CONSTRAINT reject_test_search`)
	require.NoError(t, err)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			receipt, err := billing.CompleteWebSearch(ctx, complete)
			assert.NoError(t, err)
			assert.Contains(t, []bc.State{bc.SettlementPending, bc.Settled}, receipt.State)
		}()
	}
	wg.Wait()
	require.Eventually(t, func() bool {
		var state string
		return db.QueryRow(`SELECT state FROM billing_center_operations WHERE operation_id=$1`, operationID).Scan(&state) == nil && state == "settled"
	}, 12*time.Second, 100*time.Millisecond)
	done, err := billing.CompleteWebSearch(ctx, complete)
	require.NoError(t, err)
	require.Equal(t, bc.Settled, done.State)
	complete.Provider = "exa"
	_, err = billing.CompleteWebSearch(ctx, complete)
	require.ErrorIs(t, err, bc.ErrConflict)
	require.Equal(t, int32(1), priceReads.Load())
	require.Equal(t, int32(1), settlements.Load())
	q := service.GatewayBillingUsageQuery{Identity: service.GatewayBillingUsageIdentity{Issuer: actor.Issuer, Subject: actor.Subject, Tenant: actor.Tenant, AppID: actor.ClientID}, Page: 1, PageSize: 10, Timezone: "UTC", Start: time.Now().Add(-time.Hour), End: time.Now().Add(time.Hour)}
	usage := NewGatewayBillingUsageRepository(db)
	page, err := usage.ListGatewayBillingUsage(ctx, q)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	require.Equal(t, "web.search", page.Items[0].Model)
	require.Equal(t, 1, page.Items[0].WebSearchRequests)
	require.Equal(t, bc.Decimal("0.0100000000"), page.Items[0].WebSearchCredits)
	require.Equal(t, page.Items[0].Credits, page.Items[0].WebSearchCredits)
	require.Len(t, page.Daily, 1)
	require.Equal(t, page.Items[0].Credits, page.Daily[0].SettledCredits)
	q.Identity.Subject = "other"
	page, err = usage.ListGatewayBillingUsage(ctx, q)
	require.NoError(t, err)
	require.Empty(t, page.Items)
}
