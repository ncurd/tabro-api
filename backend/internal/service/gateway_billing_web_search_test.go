package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/stretchr/testify/require"
)

type webSearchStoreStub struct {
	*gatewayBillingStoreStub
	terminal      bc.Event
	ledger        []WebSearchUsage
	routeIdentity GatewayBillingUsageIdentity
}

func (s *webSearchStoreStub) GetWebSearchBillingRoute(_ context.Context, p GatewayBillingUsageIdentity) (*GatewayBillingRoute, error) {
	s.routeIdentity = p
	return s.workspace, nil
}

func (s *webSearchStoreStub) BindReservation(ctx context.Context, key bc.Key, version int64, r bc.Reservation) error {
	snapshot, err := json.Marshal(r)
	if err != nil {
		return err
	}
	s.op.Snapshot = snapshot
	return s.gatewayBillingStoreStub.BindReservation(ctx, key, version, r)
}

func (s *webSearchStoreStub) GetTerminalEvent(context.Context, bc.Key) (bc.Event, error) {
	return s.terminal, nil
}

func (s *webSearchStoreStub) Enqueue(_ context.Context, event bc.Event) (bool, error) {
	if s.terminal.ID != "" {
		if s.terminal.ID != event.ID || string(s.terminal.Body) != string(event.Body) {
			return false, bc.ErrConflict
		}
		return false, nil
	}
	s.terminal = event
	s.op.State = bc.ReleasePending
	if event.Kind == bc.SettleEvent {
		s.op.State = bc.SettlementPending
	}
	return true, nil
}

func (s *webSearchStoreStub) EnqueueWebSearch(ctx context.Context, event bc.Event, u WebSearchUsage) error {
	inserted, err := s.Enqueue(ctx, event)
	if inserted {
		s.ledger = append(s.ledger, u)
	}
	return err
}

type webSearchAuthStub struct {
	*gatewayBillingAuthorityStub
	unit       bc.Decimal
	priceErr   error
	priceReads int
	reserve    bc.ProofRequest[bc.ReserveRequest]
	held       bc.Decimal
}

func (a *webSearchAuthStub) WebSearchUnitCredits(context.Context) (bc.Decimal, error) {
	a.priceReads++
	return a.unit, a.priceErr
}

func (a *webSearchAuthStub) Reserve(ctx context.Context, request bc.ProofRequest[bc.ReserveRequest]) (bc.Reservation, error) {
	a.reserve = request
	r, err := a.gatewayBillingAuthorityStub.Reserve(ctx, request)
	r.ReservedAmount = a.held
	r.SettledAmount = "0"
	r.BillingAccountID = request.Request.BillingAccountID
	r.PriceVersionID = request.Request.PriceVersionID
	r.BalanceID = request.Request.BalanceID
	r.MemberAllocationID = request.Request.MemberAllocationID
	return r, err
}

func webSearchFixture() (*GatewayBillingCoordinator, *webSearchStoreStub, *webSearchAuthStub, *GatewayOIDCPrincipal, WebSearchDispatch) {
	s, baseRepo, baseAuth, p := gatewayBillingFixture()
	repo := &webSearchStoreStub{gatewayBillingStoreStub: baseRepo}
	auth := &webSearchAuthStub{gatewayBillingAuthorityStub: baseAuth, unit: "0.01", held: "0.0100000000"}
	auth.quote.WalletUnit = "legacy_credit"
	auth.quote.ProductVersion = "gateway-credits-v1"
	auth.quote.EstimatedAmount = "0.010000"
	auth.quote.Request.MemberAllocationID = "member-budget"
	s.repo, s.authority = repo, auth
	repo.workspace = baseRepo.route
	p.Scopes = []string{"llm.invoke"}
	return s, repo, auth, p, WebSearchDispatch{OperationID: "tabro-search-v1-tool-" + strings.Repeat("a", 64), PayloadHash: strings.Repeat("b", 64)}
}

func TestGatewayWebSearchReservesOnceUsingVerifiedIdentityAndFreezesPrice(t *testing.T) {
	s, repo, auth, p, in := webSearchFixture()
	ctx := context.Background()
	receipt, err := s.DispatchWebSearch(ctx, p, "transient-proof", in)
	require.NoError(t, err)
	require.Equal(t, WebSearchReceipt{OperationID: in.OperationID, OriginAppID: p.ClientID, State: bc.Dispatched, UnitCredits: "0.01"}, receipt)
	require.Equal(t, GatewayBillingUsageIdentity{Issuer: p.Issuer, Subject: p.Subject, Tenant: p.Tenant, AppID: p.ClientID}, repo.routeIdentity)
	require.Equal(t, "gateway:credits", auth.quoted.ProductKey)
	require.Equal(t, "admission", auth.quoted.QuoteMode)
	require.Empty(t, auth.reserve.Request.ChargeMode)
	require.Equal(t, "transient-proof", auth.reserve.SubjectProof)
	require.Equal(t, p.ClientID, auth.reserve.OriginAppID)
	require.Equal(t, "member-budget", auth.reserve.Request.MemberAllocationID)
	require.Equal(t, map[string]bc.Decimal{"credit_amount": "0.01"}, auth.reserve.Request.MaximumUsage)
	stored, err := json.Marshal(repo.op)
	require.NoError(t, err)
	require.NotContains(t, string(stored), "transient-proof")
	_, err = s.DispatchWebSearch(ctx, p, "new-proof", in)
	require.ErrorIs(t, err, bc.ErrConflict)
	require.Equal(t, 1, auth.dispatches)
	require.Equal(t, 1, auth.reserves)
	repo.workspace = nil // New admissions are disabled. Already dispatched tools still need settlement.
	auth.unit = "8"
	auth.priceErr = errors.New("offline")
	ok := true
	complete := WebSearchCompletion{OperationID: in.OperationID, OriginAppID: p.ClientID, Success: &ok, Provider: "searxng"}
	pending, err := s.CompleteWebSearch(ctx, complete)
	require.NoError(t, err)
	require.Equal(t, bc.SettlementPending, pending.State)
	require.Equal(t, bc.Decimal("0.01"), pending.UnitCredits)
	retry, err := s.CompleteWebSearch(ctx, complete)
	require.NoError(t, err)
	require.Equal(t, pending, retry)
	repo.op.State, repo.op.RemoteVersion = bc.Settled, 3
	done, err := s.CompleteWebSearch(ctx, complete)
	require.NoError(t, err)
	require.Equal(t, bc.Settled, done.State)
	require.Len(t, repo.ledger, 1)
	require.Equal(t, bc.Decimal("0.01"), repo.ledger[0].Credits)
	require.Equal(t, "searxng", repo.ledger[0].Provider)
	require.Equal(t, p.Subject, repo.ledger[0].Subject)
	require.Equal(t, 1, auth.priceReads)
	var bill bc.SettleRequest
	require.NoError(t, json.Unmarshal(repo.terminal.Body, &bill))
	require.Equal(t, map[string]bc.Decimal{"credit_amount": "0.01"}, bill.Usage)
	require.Equal(t, int64(2), bill.ExpectedVersion)
	require.True(t, bill.UsageComplete)
	complete.Provider = "tavily"
	_, err = s.CompleteWebSearch(ctx, complete)
	require.ErrorIs(t, err, bc.ErrConflict)
	ok, complete.Provider = false, ""
	_, err = s.CompleteWebSearch(ctx, complete)
	require.ErrorIs(t, err, bc.ErrConflict)
}

func TestGatewayWebSearchReleaseAndZeroPrice(t *testing.T) {
	s, repo, auth, p, in := webSearchFixture()
	auth.unit, auth.held, auth.quote.EstimatedAmount = "0", "0", "0"
	ctx := context.Background()
	_, err := s.DispatchWebSearch(ctx, p, "proof", in)
	require.NoError(t, err)
	ok := false
	complete := WebSearchCompletion{OperationID: in.OperationID, OriginAppID: p.ClientID, Success: &ok}
	pending, err := s.CompleteWebSearch(ctx, complete)
	require.NoError(t, err)
	require.Equal(t, bc.ReleasePending, pending.State)
	require.Equal(t, bc.Decimal("0"), pending.UnitCredits)
	var release bc.ReleaseRequest
	require.NoError(t, json.Unmarshal(repo.terminal.Body, &release))
	require.True(t, release.ConfirmedNoBillableWork)
	repo.op.State, repo.op.RemoteVersion = bc.Released, 3
	done, err := s.CompleteWebSearch(ctx, complete)
	require.NoError(t, err)
	require.Equal(t, bc.Released, done.State)
	require.Empty(t, repo.ledger)
	ok, complete.Provider = true, "tavily"
	_, err = s.CompleteWebSearch(ctx, complete)
	require.ErrorIs(t, err, bc.ErrConflict)
}

func TestGatewayWebSearchFailsClosedBeforeSupplierDispatch(t *testing.T) {
	for _, tc := range []string{"scope", "issuer", "hash", "namespace", "price", "underreserved", "overquoted", "tier", "workspace", "epoch", "disabled", "oidc-off"} {
		t.Run(tc, func(t *testing.T) {
			s, repo, auth, p, in := webSearchFixture()
			switch tc {
			case "scope":
				p.Scopes = []string{"models.read"}
			case "issuer":
				p.Issuer = ""
			case "hash":
				in.PayloadHash = strings.Repeat("A", 64)
			case "namespace":
				in.OperationID = strings.Repeat("a", 64)
			case "price":
				auth.priceErr = errors.New("unavailable")
			case "underreserved":
				auth.held = "0.009"
			case "overquoted":
				auth.quote.EstimatedAmount = "0.02"
			case "tier":
				auth.quote.Request.ServiceTier = "priority"
			case "workspace":
				repo.workspace = &GatewayBillingRoute{Mode: "fenced"}
			case "epoch":
				repo.workspace = &GatewayBillingRoute{Mode: "central", BillingAccountID: "payer", OwnerEpoch: 12}
			case "oidc-off":
				repo.workspace = nil
			case "disabled":
				s.enabled = false
			}
			result, err := s.DispatchWebSearch(context.Background(), p, "proof", in)
			require.Error(t, err)
			require.Empty(t, result.State)
			require.Zero(t, auth.dispatches)
			require.Empty(t, repo.ledger)
		})
	}
}

func TestGatewayWebSearchChecksFrozenIdentityBeforeRetryAndCompletion(t *testing.T) {
	s, repo, auth, p, in := webSearchFixture()
	ctx := context.Background()
	_, err := s.DispatchWebSearch(ctx, p, "proof", in)
	require.NoError(t, err)
	ok := true
	complete := WebSearchCompletion{OperationID: in.OperationID, OriginAppID: p.ClientID, Success: &ok, Provider: "exa"}
	repo.op.State = bc.Reserved
	_, err = s.CompleteWebSearch(ctx, complete)
	require.ErrorIs(t, err, bc.ErrConflict)
	other := *p
	other.Subject = "another-user"
	_, err = s.DispatchWebSearch(ctx, &other, "proof", in)
	require.ErrorIs(t, err, bc.ErrConflict)
	in.PayloadHash = strings.Repeat("c", 64)
	_, err = s.DispatchWebSearch(ctx, p, "proof", in)
	require.ErrorIs(t, err, bc.ErrConflict)
	require.Equal(t, 1, auth.dispatches)
	repo.op.State = bc.Dispatched
	complete.Provider = "unregistered"
	_, err = s.CompleteWebSearch(ctx, complete)
	require.ErrorIs(t, err, ErrInvalidWebSearch)
	complete.Provider = "tavily"
	complete.OriginAppID = "wrong"
	_, err = s.CompleteWebSearch(ctx, complete)
	require.ErrorIs(t, err, bc.ErrConflict)
	complete.OriginAppID = p.ClientID
	repo.op.GatewayPricingSnapshot = json.RawMessage(`{"billing_model":"gpt","rate_multiplier":1}`)
	_, err = s.CompleteWebSearch(ctx, complete)
	require.ErrorIs(t, err, bc.ErrConflict)
	require.Empty(t, repo.terminal)
}
