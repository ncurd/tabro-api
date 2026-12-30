package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type gatewayBillingUsageRepository struct{ db *sql.DB }

func NewGatewayBillingUsageRepository(db *sql.DB) service.GatewayBillingUsageRepository {
	return &gatewayBillingUsageRepository{db: db}
}

const gatewayBillingUsageModel = `COALESCE(NULLIF(g.requested_model,''),g.model)`

// Both the immutable billing operation and its atomic usage evidence must agree
// with every verified identity component. Sharing a local key never shares usage.
const gatewayBillingUsageFrom = ` FROM gateway_usage_ledger g
 JOIN billing_center_operations o ON o.producer_client_id=g.billing_producer_client_id
 AND o.origin_app_id=g.billing_origin_app_id AND o.operation_id=g.billing_operation_id
 WHERE g.oidc_issuer=$1 AND g.oidc_subject=$2 AND g.oidc_tenant=$3
 AND o.actor_user_id=$2 AND o.tenant_id=$3 AND o.origin_app_id=$4
 AND g.billing_mode='central' AND o.billing_mode='central'
 AND g.created_at >= $5 AND g.created_at < $6
 AND ($7='' OR o.operation_id=$7)`

func (r *gatewayBillingUsageRepository) ListGatewayBillingUsage(ctx context.Context, q service.GatewayBillingUsageQuery) (_ *service.GatewayBillingUsagePage, err error) {
	identity := q.Identity
	for _, value := range []string{identity.Issuer, identity.Subject, identity.Tenant, identity.AppID} {
		if strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("verified billing identity is required")
		}
	}
	if !q.Start.Before(q.End) || q.Page < 1 || q.Page > 10000 || q.PageSize < 1 || q.PageSize > 100 || q.Timezone == "" {
		return nil, fmt.Errorf("invalid billing usage query")
	}
	args := []any{identity.Issuer, identity.Subject, identity.Tenant, identity.AppID, q.Start, q.End, q.OperationID}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	page := &service.GatewayBillingUsagePage{
		Unit: "credit", Timezone: q.Timezone, Page: q.Page, PageSize: q.PageSize,
		Items:   make([]service.GatewayBillingUsageItem, 0),
		Daily:   make([]service.GatewayBillingUsageDay, 0),
		ByModel: make([]service.GatewayBillingUsageModel, 0),
	}
	itemsArgs := append(append([]any{}, args...), q.PageSize, (q.Page-1)*q.PageSize)
	rows, err := tx.QueryContext(ctx, `SELECT g.id::text,o.operation_id,g.request_id,
 `+gatewayBillingUsageModel+`,COALESCE(g.service_tier,''),
 g.input_tokens,g.output_tokens,g.cache_creation_tokens,g.cache_read_tokens,g.image_count,
 COALESCE(g.media_type,''),g.actual_cost::text,g.web_search_requests,g.web_search_credits::text,
 COALESCE((o.gateway_pricing_snapshot->>'rate_multiplier')::numeric,g.rate_multiplier)::text,
 o.state,g.created_at,CASE WHEN o.state='settled' THEN o.updated_at END`+
		gatewayBillingUsageFrom+` ORDER BY g.created_at DESC,g.id DESC LIMIT $8 OFFSET $9`, itemsArgs...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var item service.GatewayBillingUsageItem
		var confirmedAt sql.NullTime
		if err = rows.Scan(&item.ID, &item.OperationID, &item.RequestID, &item.Model, &item.ServiceTier,
			&item.InputTokens, &item.OutputTokens, &item.CacheCreationTokens, &item.CacheReadTokens, &item.ImageCount,
			&item.MediaType, &item.Credits, &item.WebSearchRequests, &item.WebSearchCredits, &item.RateMultiplier, &item.State, &item.CreatedAt, &confirmedAt); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if confirmedAt.Valid {
			item.SettledAt = &confirmedAt.Time
		}
		page.Items = append(page.Items, item)
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	// Aggregate both dimensions over the full authorized range in one scan.
	// Each ledger row belongs to exactly one local day, which also gives Total.
	rows, err = tx.QueryContext(ctx, `SELECT usage_day, display_model, count(*),
 sum(actual_cost)::text,
 COALESCE(sum(actual_cost) FILTER (WHERE state='settled'),0)::text,
 COALESCE(sum(actual_cost) FILTER (WHERE state NOT IN ('settled','released')),0)::text,
 COALESCE(sum(actual_cost) FILTER (WHERE state='released'),0)::text
 FROM (SELECT to_char(g.created_at AT TIME ZONE $8,'YYYY-MM-DD') AS usage_day,
 `+gatewayBillingUsageModel+` AS display_model, g.actual_cost, o.state`+gatewayBillingUsageFrom+`) AS ledger
 GROUP BY GROUPING SETS ((usage_day), (display_model))
 ORDER BY usage_day DESC NULLS LAST, display_model ASC`, append(args, q.Timezone)...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var day, model sql.NullString
		var totals service.GatewayBillingUsageTotals
		if err = rows.Scan(&day, &model, &totals.RequestCount, &totals.Credits, &totals.SettledCredits, &totals.PendingCredits, &totals.WaivedCredits); err != nil {
			_ = rows.Close()
			return nil, err
		}
		if day.Valid {
			page.Total += totals.RequestCount
			page.Daily = append(page.Daily, service.GatewayBillingUsageDay{Date: day.String, GatewayBillingUsageTotals: totals})
		} else {
			page.ByModel = append(page.ByModel, service.GatewayBillingUsageModel{Model: model.String, GatewayBillingUsageTotals: totals})
		}
	}
	err = rows.Err()
	_ = rows.Close()
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return page, nil
}
