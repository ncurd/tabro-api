package repository

import (
	"context"
	"database/sql"
	"errors"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// Use the same workspace-first ownership rule as RouteForPrincipal without
// requiring the caller to have provisioned a local model API key.
func (r *BillingCenterRepository) GetWebSearchBillingRoute(ctx context.Context, p service.GatewayBillingUsageIdentity) (*service.GatewayBillingRoute, error) {
	if team, err := r.GetBillingWorkspaceRoute(ctx, p.Issuer, p.Tenant); err != nil || team != nil {
		return team, err
	}
	var route service.GatewayBillingRoute
	err := r.db.QueryRowContext(ctx, `SELECT billing_mode,billing_account_id,owner_epoch FROM billing_center_account_routes
 WHERE oidc_issuer=$1 AND actor_user_id=$2 AND tenant_id=$3 AND origin_app_id=$4`,
		p.Issuer, p.Subject, p.Tenant, p.AppID).Scan(&route.Mode, &route.BillingAccountID, &route.OwnerEpoch)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &route, nil
}

// Insert usage evidence once, in the transaction that creates the immutable
// settlement. Zero local IDs mean no local API key, payer or supplier account.
// The verified OIDC identity and scoped operation are the only billing identity.
func (r *BillingCenterRepository) EnqueueWebSearch(ctx context.Context, event bc.Event, usage service.WebSearchUsage) error {
	if event.Kind != bc.SettleEvent {
		return bc.ErrConflict
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	inserted, err := r.EnqueueTx(ctx, tx, event)
	if err != nil {
		return err
	}
	if inserted {
		_, err = tx.ExecContext(ctx, `INSERT INTO gateway_usage_ledger (
 request_id, request_fingerprint, api_key_id, user_id, account_id,
 oidc_issuer, oidc_subject, oidc_tenant, model, requested_model, upstream_model,
 billing_mode, billing_producer_client_id, billing_origin_app_id, billing_operation_id,
 total_cost, actual_cost, rate_multiplier, web_search_requests, web_search_credits)
 VALUES ($1,$2,0,0,0,$3,$4,$5,'web.search','web.search',$6,'central',$7,$8,$9,$10,$10,1,1,$10)`,
			usage.RequestID, usage.Fingerprint, usage.Issuer, usage.Subject, usage.Tenant, usage.Provider,
			event.ProducerClientID, event.OriginAppID, event.OperationID, string(usage.Credits))
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
