package service

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/shopspring/decimal"
)

const webSearchProduct = "web.search"

var (
	webSearchOperationID    = regexp.MustCompile("^tabro-search-v1-tool-[0-9a-f]{64}$")
	webSearchPayloadHash    = regexp.MustCompile("^[0-9a-f]{64}$")
	ErrInvalidWebSearch     = errors.New("invalid web search billing request")
	ErrWebSearchUnavailable = errors.New("web search billing unavailable")
)

// Build a verification-only server directly from the coordinator's live
// settings. The middleware attaches billing to APIKeyService later during
// startup, so using that service here would freeze the initial OIDC issuer.
func (s *GatewayBillingCoordinator) WebSearchResourceServer(cfg *config.Config) *GatewayResourceServer {
	verifier := NewGatewayResourceServer(cfg, nil)
	if s != nil {
		verifier.settings = s.settings
		verifier.live = s.settings != nil
	}
	return verifier
}

type WebSearchDispatch struct {
	OperationID string `json:"operation_id"`
	PayloadHash string `json:"payload_hash"`
}

type WebSearchCompletion struct {
	OperationID string `json:"operation_id"`
	OriginAppID string `json:"origin_app_id"`
	Success     *bool  `json:"success"`
	Provider    string `json:"provider"`
}

type WebSearchReceipt struct {
	OperationID string     `json:"operation_id"`
	OriginAppID string     `json:"origin_app_id,omitempty"`
	UnitCredits bc.Decimal `json:"unit_credits"`
	State       bc.State   `json:"state"`
}

type webSearchPrice struct {
	Product     string     `json:"product"`
	Issuer      string     `json:"issuer"`
	UnitCredits bc.Decimal `json:"unit_credits"`
}

type webSearchAuthority interface {
	WebSearchUnitCredits(context.Context) (bc.Decimal, error)
}

// WebSearchUsage is constructed from the stored financial operation, never
// from a user's completion request. No local model account or key is needed.
type WebSearchUsage struct {
	RequestID, Fingerprint, Issuer, Subject, Tenant, Provider string
	Credits                                                   bc.Decimal
}

type webSearchRepository interface {
	GetWebSearchBillingRoute(context.Context, GatewayBillingUsageIdentity) (*GatewayBillingRoute, error)
	GetTerminalEvent(context.Context, bc.Key) (bc.Event, error)
	EnqueueWebSearch(context.Context, bc.Event, WebSearchUsage) error
}

func sameSearchCredits(actual, expected bc.Decimal) bool {
	value, err := decimal.NewFromString(string(actual))
	price, priceErr := decimal.NewFromString(string(expected))
	return err == nil && priceErr == nil && !price.IsNegative() && value.Equal(price)
}

// A search uses the immutable 1:1 gateway credit product, with its entire price
// reserved before dispatch. Neither model pricing nor a rate multiplier applies.
func (s *GatewayBillingCoordinator) quoteWebSearch(ctx context.Context, key bc.Key, p *GatewayOIDCPrincipal, proof, hash string) (bc.Operation, error) {
	prices, ok := s.authority.(webSearchAuthority)
	if !ok {
		return bc.Operation{}, ErrWebSearchUnavailable
	}
	unit, err := prices.WebSearchUnitCredits(ctx)
	if err != nil {
		return bc.Operation{}, err
	}
	if value, parseErr := decimal.NewFromString(string(unit)); parseErr != nil || !validSearchPrice(value) {
		return bc.Operation{}, ErrWebSearchUnavailable
	}
	req := bc.QuoteRequest{OperationID: key.OperationID, ProductKey: gatewayCreditProductKey,
		MaximumUsage: map[string]bc.Decimal{gatewayCreditMeter: unit}, ServiceTier: "default", QuoteMode: "admission", RequestPayloadHash: hash}
	quote, err := s.authority.Quote(ctx, gatewayBillingProof(key.OriginAppID, proof, nil, req))
	if err != nil {
		return bc.Operation{}, err
	}
	if quote.WalletUnit != "legacy_credit" || quote.ProductVersion != "gateway-credits-v1" || !sameSearchCredits(quote.EstimatedAmount, unit) {
		return bc.Operation{}, bc.ErrConflict
	}
	snapshot, err := json.Marshal(webSearchPrice{Product: webSearchProduct, Issuer: p.Issuer, UnitCredits: unit})
	if err != nil {
		return bc.Operation{}, err
	}
	return bc.NewScheduledIntent(key, p.Subject, p.Tenant, "central", quote.Request, time.Time{}, snapshot)
}

// The operation prefix alone is not proof of its business type. Check the
// frozen financial identity, including the tagged snapshot and the sole meter.
func frozenWebSearch(op bc.Operation) (webSearchPrice, bc.ReserveRequest, error) {
	var price webSearchPrice
	var req bc.ReserveRequest
	if op.Mode != "central" || !webSearchOperationID.MatchString(op.OperationID) ||
		json.Unmarshal(op.GatewayPricingSnapshot, &price) != nil || price.Product != webSearchProduct || price.Issuer == "" ||
		json.Unmarshal(op.RequestPayload, &req) != nil || req.OperationID != op.OperationID || req.OwnerEpoch != op.OwnerEpoch ||
		req.BillingAccountID == "" || req.BalanceID == "" || req.PriceVersionID == "" || req.ServiceTier != "default" ||
		req.ChargeMode != "" || !webSearchPayloadHash.MatchString(req.RequestPayloadHash) || len(req.MaximumUsage) != 1 ||
		!sameSearchCredits(req.MaximumUsage[gatewayCreditMeter], price.UnitCredits) {
		return price, req, bc.ErrConflict
	}
	original, err := bc.NewScheduledIntent(op.Key, op.ActorUserID, op.TenantID, op.Mode, req, time.Time{}, op.GatewayPricingSnapshot)
	if err != nil || original.RequestFingerprint != op.RequestFingerprint {
		return price, req, bc.ErrConflict
	}
	return price, req, nil
}

func (s *GatewayBillingCoordinator) DispatchWebSearch(ctx context.Context, p *GatewayOIDCPrincipal, proof string, in WebSearchDispatch) (WebSearchReceipt, error) {
	var result WebSearchReceipt
	if !webSearchOperationID.MatchString(in.OperationID) || !webSearchPayloadHash.MatchString(in.PayloadHash) {
		return result, ErrInvalidWebSearch
	}
	if p == nil || strings.TrimSpace(proof) == "" || strings.TrimSpace(p.Issuer) == "" || strings.TrimSpace(p.Subject) == "" ||
		strings.TrimSpace(p.Tenant) == "" || strings.TrimSpace(p.ClientID) == "" || p.ClientID == "legacy-api-key" ||
		!slices.Contains(p.Scopes, "llm.invoke") {
		return result, ErrGatewayOIDCScopeDenied
	}

	if s != nil && s.runtime != nil {
		s.runtime.admission.RLock()
		defer s.runtime.admission.RUnlock()
	}
	current, err := s.current(ctx)
	if err != nil {
		return result, err
	}
	repo, ok := current.repo.(webSearchRepository)
	if !ok || !current.enabled || current.authority == nil || current.producer == "" {
		return result, ErrWebSearchUnavailable
	}
	if current.owner != nil && (!current.connection.ResourceServer.Enabled || current.connection.ResourceServer.IssuerURL != p.Issuer) {
		return result, ErrGatewayOIDCScopeDenied
	}
	key := bc.Key{ProducerClientID: current.producer, OriginAppID: p.ClientID, OperationID: in.OperationID}
	if key.Validate() != nil {
		return result, ErrInvalidWebSearch
	}

	// Respect workspace and personal migration fences, even without a model key.
	route, err := repo.GetWebSearchBillingRoute(ctx, GatewayBillingUsageIdentity{Issuer: p.Issuer, Subject: p.Subject, Tenant: p.Tenant, AppID: p.ClientID})
	if err != nil {
		return result, err
	}
	policy, err := current.oidcBillingPolicy(ctx)
	if err != nil {
		return result, err
	}
	if (route == nil && !policy.Enabled) || (route != nil && route.Mode != "central") {
		return result, ErrWebSearchUnavailable
	}

	op, err := current.repo.Get(ctx, key)
	if errors.Is(err, bc.ErrNotFound) {
		op, err = current.quoteWebSearch(ctx, key, p, proof, in.PayloadHash)
	} else if err == nil && op.State != bc.Intent && op.State != bc.Reserved {
		return result, bc.ErrConflict
	}
	if err != nil {
		return result, err
	}
	price, request, err := frozenWebSearch(op)
	if err != nil || op.Key != key || op.ActorUserID != p.Subject || op.TenantID != p.Tenant || price.Issuer != p.Issuer ||
		request.RequestPayloadHash != in.PayloadHash || route != nil && (route.BillingAccountID != request.BillingAccountID || route.OwnerEpoch != request.OwnerEpoch) {
		return result, bc.ErrConflict
	}
	coordinator := bc.Coordinator{Store: current.repo, Authority: current.authority}
	reserved, err := coordinator.Reserve(ctx, op, gatewayBillingProof(key.OriginAppID, proof, nil, request))
	if err != nil {
		return result, err
	}
	var hold bc.Reservation
	if reserved.State != bc.Reserved || json.Unmarshal(reserved.Snapshot, &hold) != nil || hold.ReservationID != reserved.ReservationID ||
		hold.BillingAccountID != request.BillingAccountID || hold.OwnerEpoch != request.OwnerEpoch || hold.BalanceID != request.BalanceID ||
		hold.PriceVersionID != request.PriceVersionID || hold.MemberAllocationID != request.MemberAllocationID || !sameSearchCredits(hold.ReservedAmount, price.UnitCredits) {
		return result, bc.ErrConflict
	}
	granted, err := coordinator.Dispatch(ctx, key)
	if err != nil {
		return result, err
	}
	if !granted {
		return result, bc.ErrConflict
	}
	return WebSearchReceipt{OperationID: key.OperationID, OriginAppID: key.OriginAppID, State: bc.Dispatched, UnitCredits: price.UnitCredits}, nil
}

func (in WebSearchCompletion) valid() bool {
	if in.Success == nil || !webSearchOperationID.MatchString(in.OperationID) {
		return false
	}
	if !*in.Success {
		return in.Provider == ""
	}
	switch in.Provider {
	case "tavily", "brave", "exa", "serper", "firecrawl", "searxng":
		return true
	}
	return false
}

func (s *GatewayBillingCoordinator) CompleteWebSearch(ctx context.Context, in WebSearchCompletion) (WebSearchReceipt, error) {
	var result WebSearchReceipt
	if !in.valid() {
		return result, ErrInvalidWebSearch
	}
	if s != nil && s.runtime != nil {
		s.runtime.admission.RLock()
		defer s.runtime.admission.RUnlock()
	}
	current, err := s.current(ctx)
	if err != nil {
		return result, err
	}
	repo, ok := current.repo.(webSearchRepository)
	if !ok || !current.enabled || current.producer == "" {
		return result, ErrWebSearchUnavailable
	}
	key := bc.Key{ProducerClientID: current.producer, OriginAppID: in.OriginAppID, OperationID: in.OperationID}
	if key.Validate() != nil {
		return result, ErrInvalidWebSearch
	}
	op, err := current.repo.Get(ctx, key)
	if err != nil {
		return result, err
	}
	price, _, err := frozenWebSearch(op)
	if err != nil || op.Key != key {
		return result, bc.ErrConflict
	}
	version := op.RemoteVersion
	switch op.State {
	case bc.Dispatched:
	case bc.SettlementPending, bc.ReleasePending, bc.Settled, bc.Released:
		// Acknowledgement advances the remote version. Rebuild the original
		// command so the outbox fingerprint also rejects changed providers.
		previous, readErr := repo.GetTerminalEvent(ctx, key)
		if readErr != nil {
			return result, readErr
		}
		var transition bc.TransitionRequest
		if json.Unmarshal(previous.Body, &transition) != nil {
			return result, bc.ErrConflict
		}
		version = transition.ExpectedVersion
	default:
		return result, bc.ErrConflict
	}
	var event bc.Event
	if *in.Success {
		usage := WebSearchUsage{RequestID: "web_search_" + op.RequestFingerprint, Fingerprint: op.RequestFingerprint, Issuer: price.Issuer,
			Subject: op.ActorUserID, Tenant: op.TenantID, Provider: in.Provider, Credits: price.UnitCredits}
		event, err = bc.NewSettlement(key, op.ReservationID, bc.SettleRequest{
			TransitionRequest: bc.TransitionRequest{EventID: "settle:" + in.Provider + ":" + key.OperationID, ExpectedVersion: version},
			UsageItemID:       key.OperationID, Usage: map[string]bc.Decimal{gatewayCreditMeter: price.UnitCredits},
			EvidenceReference: "gateway_usage_ledger:" + usage.RequestID, UsageComplete: true})
		if err == nil {
			err = repo.EnqueueWebSearch(ctx, event, usage)
		}
	} else {
		event, err = bc.NewRelease(key, op.ReservationID, bc.ReleaseRequest{
			TransitionRequest: bc.TransitionRequest{EventID: "release:" + key.OperationID, ExpectedVersion: version},
			Reason:            "web_search_failed", ConfirmedNoBillableWork: true})
		if err == nil {
			_, err = current.repo.Enqueue(ctx, event)
		}
	}
	if err != nil {
		return result, err
	}
	op, err = current.repo.Get(ctx, key)
	if err != nil {
		return result, err
	}
	if (*in.Success && op.State != bc.SettlementPending && op.State != bc.Settled) ||
		(!*in.Success && op.State != bc.ReleasePending && op.State != bc.Released) {
		return result, bc.ErrConflict
	}
	return WebSearchReceipt{OperationID: key.OperationID, State: op.State, UnitCredits: price.UnitCredits}, nil
}
