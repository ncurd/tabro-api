package repository

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"net"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

const (
	usageBillingApplyMaxAttempts = 3
	usageBillingRetryBaseDelay   = 50 * time.Millisecond
)

type usageBillingRepository struct {
	db *sql.DB
}

func NewUsageBillingRepository(_ *dbent.Client, sqlDB *sql.DB) service.UsageBillingRepository {
	return &usageBillingRepository{db: sqlDB}
}

func (r *usageBillingRepository) Apply(ctx context.Context, cmd *service.UsageBillingCommand) (_ *service.UsageBillingApplyResult, err error) {
	if cmd == nil {
		return &service.UsageBillingApplyResult{}, nil
	}
	if r == nil || r.db == nil {
		return nil, errors.New("usage billing repository db is nil")
	}

	cmd.Normalize()
	if cmd.RequestID == "" {
		return nil, service.ErrUsageBillingRequestIDRequired
	}

	var lastErr error
	for attempt := 1; attempt <= usageBillingApplyMaxAttempts; attempt++ {
		result, applyErr := r.applyOnce(ctx, cmd)
		if applyErr == nil {
			return result, nil
		}
		lastErr = applyErr
		if attempt == usageBillingApplyMaxAttempts || !isRetryableUsageBillingError(applyErr) {
			return nil, applyErr
		}

		delay := usageBillingRetryBaseDelay * time.Duration(1<<(attempt-1))
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, lastErr
		case <-timer.C:
		}
	}
	return nil, lastErr
}

// applyOnce commits the dedup claim, durable ledger and every monetary/quota
// effect in one transaction. Apply may safely retry this operation after an
// ambiguous transient database failure: a committed first attempt is observed
// through the same request-id/fingerprint claim and cannot be charged twice.
func (r *usageBillingRepository) applyOnce(ctx context.Context, cmd *service.UsageBillingCommand) (_ *service.UsageBillingApplyResult, err error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	applied, err := r.claimUsageBillingKey(ctx, tx, cmd)
	if err != nil {
		return nil, err
	}
	if !applied {
		return &service.UsageBillingApplyResult{Applied: false}, nil
	}

	if cmd.CentralEvent != nil {
		if cmd.BalanceCost != 0 || cmd.SubscriptionCost != 0 || cmd.APIKeyQuotaCost != 0 || cmd.APIKeyRateLimitCost != 0 {
			return nil, bc.ErrConflict
		}
		center := NewBillingCenterRepository(r.db, cmd.CentralEvent.ProducerClientID)
		inserted, enqueueErr := center.EnqueueTx(ctx, tx, *cmd.CentralEvent)
		if enqueueErr != nil {
			return nil, enqueueErr
		}
		if !inserted {
			return &service.UsageBillingApplyResult{Applied: false}, nil
		}
	}
	result := &service.UsageBillingApplyResult{Applied: true}
	if err := r.applyUsageBillingEffects(ctx, tx, cmd, result); err != nil {
		return nil, err
	}
	if err := insertGatewayUsageLedger(ctx, tx, cmd); err != nil {
		return nil, err
	}

	if execution := bc.ExecutionFromContext(ctx); execution != nil && execution.Mode == "shadow" {
		usage, usageErr := service.BillingCenterUsageForProduct(cmd, execution.ProductKey)
		encoded, encodeErr := json.Marshal(usage)
		if cmd.ShadowUsageIncomplete || usageErr != nil || encodeErr != nil {
			_, auditErr := tx.ExecContext(ctx, `INSERT INTO billing_center_shadow_failures(producer_client_id,origin_app_id,operation_id,local_user_id,request_payload_hash,stage) VALUES($1,$2,$3,$4,$5,'usage_incomplete') ON CONFLICT DO NOTHING`, execution.Key.ProducerClientID, execution.Key.OriginAppID, execution.Key.OperationID, cmd.UserID, execution.RequestPayloadHash)
			if auditErr != nil {
				return nil, auditErr
			}
		} else if _, updateErr := tx.ExecContext(ctx, `UPDATE billing_center_shadow_observations SET usage=$4,local_actual_cost=$5,updated_at=NOW() WHERE producer_client_id=$1 AND origin_app_id=$2 AND operation_id=$3 AND request_payload_hash=$6`, execution.Key.ProducerClientID, execution.Key.OriginAppID, execution.Key.OperationID, string(encoded), cmd.ActualCost, execution.RequestPayloadHash); updateErr != nil {
			return nil, updateErr
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	tx = nil
	return result, nil
}

func isRetryableUsageBillingError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, service.ErrUsageBillingRequestIDRequired) || errors.Is(err, service.ErrUsageBillingRequestConflict) {
		return false
	}
	if errors.Is(err, driver.ErrBadConn) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr != nil && (netErr.Timeout() || netErr.Temporary()) {
		return true
	}
	var pqErr *pq.Error
	if !errors.As(err, &pqErr) || pqErr == nil {
		return false
	}
	code := string(pqErr.Code)
	return strings.HasPrefix(code, "08") || // connection_exception
		strings.HasPrefix(code, "40") || // transaction_rollback, including serialization/deadlock
		code == "53300" || // too_many_connections
		code == "55P03" || // lock_not_available
		code == "57P01" || // admin_shutdown
		code == "57P02" || // crash_shutdown
		code == "57P03" || // cannot_connect_now
		code == "58030" // io_error
}

func insertGatewayUsageLedger(ctx context.Context, tx *sql.Tx, cmd *service.UsageBillingCommand) error {
	var producerID, appID, operationID any
	var actualCost any = cmd.ActualCost
	if cmd.ExactActualCost != "" {
		actualCost = string(cmd.ExactActualCost)
	}
	if cmd.CentralEvent != nil {
		producerID = cmd.CentralEvent.ProducerClientID
		appID = cmd.CentralEvent.OriginAppID
		operationID = cmd.CentralEvent.OperationID
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO gateway_usage_ledger (
			request_id,
			upstream_request_id,
			api_key_id,
			request_fingerprint,
			user_id,
			account_id,
			subscription_id,
			oidc_issuer,
			oidc_subject,
			oidc_tenant,
			tabro_run_id,
			tabro_project_id,
			model,
			requested_model,
			upstream_model,
			service_tier,
			reasoning_effort,
			billing_type,
			billing_mode,
			input_tokens,
			output_tokens,
			cache_creation_tokens,
			cache_read_tokens,
			cache_creation_5m_tokens,
			cache_creation_1h_tokens,
			image_output_tokens,
			image_count,
			media_type,
			input_cost,
			output_cost,
			cache_creation_cost,
			cache_read_cost,
			image_output_cost,
			total_cost,
			actual_cost,
			rate_multiplier,
			account_rate_multiplier,
			balance_cost,
			subscription_cost,
			api_key_quota_cost,
			api_key_rate_limit_cost,
			account_quota_cost,
			billing_producer_client_id,
			billing_origin_app_id,
			billing_operation_id,
			web_search_requests,
			web_search_credits
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
			$11, $12, $13, $14, $15, $16, $17, $18, $19, $20,
			$21, $22, $23, $24, $25, $26, $27, $28, $29, $30,
			$31, $32, $33, $34, $35, $36, $37, $38, $39, $40,
			$41, $42, $43, $44, $45, $46, COALESCE(NULLIF($47, '')::numeric, 0)
		)
	`,
		cmd.RequestID,
		nullableUsageBillingString(cmd.UpstreamRequestID),
		cmd.APIKeyID,
		cmd.RequestFingerprint,
		cmd.UserID,
		cmd.AccountID,
		cmd.SubscriptionID,
		cmd.OIDCIssuer,
		cmd.OIDCSubject,
		cmd.OIDCTenant,
		cmd.TabroRunID,
		cmd.TabroProjectID,
		cmd.Model,
		cmd.RequestedModel,
		cmd.UpstreamModel,
		nullableUsageBillingString(cmd.ServiceTier),
		nullableUsageBillingString(cmd.ReasoningEffort),
		cmd.BillingType,
		nullableUsageBillingString(cmd.BillingMode),
		cmd.InputTokens,
		cmd.OutputTokens,
		cmd.CacheCreationTokens,
		cmd.CacheReadTokens,
		cmd.CacheCreation5mTokens,
		cmd.CacheCreation1hTokens,
		cmd.ImageOutputTokens,
		cmd.ImageCount,
		nullableUsageBillingString(cmd.MediaType),
		cmd.InputCost,
		cmd.OutputCost,
		cmd.CacheCreationCost,
		cmd.CacheReadCost,
		cmd.ImageOutputCost,
		cmd.TotalCost,
		actualCost,
		cmd.RateMultiplier,
		cmd.AccountRateMultiplier,
		cmd.BalanceCost,
		cmd.SubscriptionCost,
		cmd.APIKeyQuotaCost,
		cmd.APIKeyRateLimitCost,
		cmd.AccountQuotaCost,
		producerID,
		appID,
		operationID,
		cmd.WebSearchRequests,
		string(cmd.WebSearchCredits),
	)
	return err
}

func nullableUsageBillingString(value string) any {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return value
}

func (r *usageBillingRepository) claimUsageBillingKey(ctx context.Context, tx *sql.Tx, cmd *service.UsageBillingCommand) (bool, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `
		INSERT INTO usage_billing_dedup (request_id, api_key_id, request_fingerprint)
		VALUES ($1, $2, $3)
		ON CONFLICT (request_id, api_key_id) DO NOTHING
		RETURNING id
	`, cmd.RequestID, cmd.APIKeyID, cmd.RequestFingerprint).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		var existingFingerprint string
		if err := tx.QueryRowContext(ctx, `
			SELECT request_fingerprint
			FROM usage_billing_dedup
			WHERE request_id = $1 AND api_key_id = $2
		`, cmd.RequestID, cmd.APIKeyID).Scan(&existingFingerprint); err != nil {
			return false, err
		}
		if strings.TrimSpace(existingFingerprint) != strings.TrimSpace(cmd.RequestFingerprint) {
			return false, service.ErrUsageBillingRequestConflict
		}
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var archivedFingerprint string
	err = tx.QueryRowContext(ctx, `
		SELECT request_fingerprint
		FROM usage_billing_dedup_archive
		WHERE request_id = $1 AND api_key_id = $2
	`, cmd.RequestID, cmd.APIKeyID).Scan(&archivedFingerprint)
	if err == nil {
		if strings.TrimSpace(archivedFingerprint) != strings.TrimSpace(cmd.RequestFingerprint) {
			return false, service.ErrUsageBillingRequestConflict
		}
		return false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	return true, nil
}

func (r *usageBillingRepository) applyUsageBillingEffects(ctx context.Context, tx *sql.Tx, cmd *service.UsageBillingCommand, result *service.UsageBillingApplyResult) error {
	if cmd.SubscriptionCost > 0 && cmd.SubscriptionID != nil {
		if err := incrementUsageBillingSubscription(ctx, tx, *cmd.SubscriptionID, cmd.SubscriptionCost); err != nil {
			return err
		}
	}

	if cmd.BalanceCost > 0 {
		newBalance, err := deductUsageBillingBalance(ctx, tx, cmd.UserID, cmd.BalanceCost)
		if err != nil {
			return err
		}
		result.NewBalance = &newBalance
	}

	if cmd.APIKeyQuotaCost > 0 {
		exhausted, err := incrementUsageBillingAPIKeyQuota(ctx, tx, cmd.APIKeyID, cmd.APIKeyQuotaCost)
		if err != nil {
			return err
		}
		result.APIKeyQuotaExhausted = exhausted
	}

	if cmd.APIKeyRateLimitCost > 0 {
		if err := incrementUsageBillingAPIKeyRateLimit(ctx, tx, cmd.APIKeyID, cmd.APIKeyRateLimitCost); err != nil {
			return err
		}
	}

	if cmd.AccountQuotaCost > 0 && (strings.EqualFold(cmd.AccountType, service.AccountTypeAPIKey) || strings.EqualFold(cmd.AccountType, service.AccountTypeBedrock)) {
		quotaState, err := incrementUsageBillingAccountQuota(ctx, tx, cmd.AccountID, cmd.AccountQuotaCost)
		if err != nil {
			return err
		}
		result.QuotaState = quotaState
	}

	return nil
}

func incrementUsageBillingSubscription(ctx context.Context, tx *sql.Tx, subscriptionID int64, costUSD float64) error {
	const updateSQL = `
		UPDATE user_subscriptions us
		SET
			daily_usage_usd = us.daily_usage_usd + $1,
			weekly_usage_usd = us.weekly_usage_usd + $1,
			monthly_usage_usd = us.monthly_usage_usd + $1,
			updated_at = NOW()
		FROM groups g
		WHERE us.id = $2
			AND us.deleted_at IS NULL
			AND us.group_id = g.id
			AND g.deleted_at IS NULL
	`
	res, err := tx.ExecContext(ctx, updateSQL, costUSD, subscriptionID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected > 0 {
		return nil
	}
	return service.ErrSubscriptionNotFound
}

func deductUsageBillingBalance(ctx context.Context, tx *sql.Tx, userID int64, amount float64) (float64, error) {
	var newBalance float64
	err := tx.QueryRowContext(ctx, `
		UPDATE users
		SET balance = balance - $1,
			updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL
		RETURNING balance
	`, amount, userID).Scan(&newBalance)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, service.ErrUserNotFound
	}
	if err != nil {
		return 0, err
	}
	return newBalance, nil
}

func incrementUsageBillingAPIKeyQuota(ctx context.Context, tx *sql.Tx, apiKeyID int64, amount float64) (bool, error) {
	var exhausted bool
	err := tx.QueryRowContext(ctx, `
		UPDATE api_keys
		SET quota_used = quota_used + $1,
			status = CASE
				WHEN quota > 0
					AND status = $3
					AND quota_used < quota
					AND quota_used + $1 >= quota
				THEN $4
				ELSE status
			END,
			updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL
		RETURNING quota > 0 AND quota_used >= quota AND quota_used - $1 < quota
	`, amount, apiKeyID, service.StatusAPIKeyActive, service.StatusAPIKeyQuotaExhausted).Scan(&exhausted)
	if errors.Is(err, sql.ErrNoRows) {
		return false, service.ErrAPIKeyNotFound
	}
	if err != nil {
		return false, err
	}
	return exhausted, nil
}

func incrementUsageBillingAPIKeyRateLimit(ctx context.Context, tx *sql.Tx, apiKeyID int64, cost float64) error {
	res, err := tx.ExecContext(ctx, `
		UPDATE api_keys SET
			usage_5h = CASE WHEN window_5h_start IS NOT NULL AND window_5h_start + INTERVAL '5 hours' <= NOW() THEN $1 ELSE usage_5h + $1 END,
			usage_1d = CASE WHEN window_1d_start IS NOT NULL AND window_1d_start + INTERVAL '24 hours' <= NOW() THEN $1 ELSE usage_1d + $1 END,
			usage_7d = CASE WHEN window_7d_start IS NOT NULL AND window_7d_start + INTERVAL '7 days' <= NOW() THEN $1 ELSE usage_7d + $1 END,
			window_5h_start = CASE WHEN window_5h_start IS NULL OR window_5h_start + INTERVAL '5 hours' <= NOW() THEN NOW() ELSE window_5h_start END,
			window_1d_start = CASE WHEN window_1d_start IS NULL OR window_1d_start + INTERVAL '24 hours' <= NOW() THEN date_trunc('day', NOW()) ELSE window_1d_start END,
			window_7d_start = CASE WHEN window_7d_start IS NULL OR window_7d_start + INTERVAL '7 days' <= NOW() THEN date_trunc('day', NOW()) ELSE window_7d_start END,
			updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL
	`, cost, apiKeyID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return service.ErrAPIKeyNotFound
	}
	return nil
}

func incrementUsageBillingAccountQuota(ctx context.Context, tx *sql.Tx, accountID int64, amount float64) (*service.AccountQuotaState, error) {
	rows, err := tx.QueryContext(ctx,
		`UPDATE accounts SET extra = (
			COALESCE(extra, '{}'::jsonb)
			|| jsonb_build_object('quota_used', COALESCE((extra->>'quota_used')::numeric, 0) + $1)
			|| CASE WHEN COALESCE((extra->>'quota_daily_limit')::numeric, 0) > 0 THEN
				jsonb_build_object(
					'quota_daily_used',
					CASE WHEN `+dailyExpiredExpr+`
					THEN $1
					ELSE COALESCE((extra->>'quota_daily_used')::numeric, 0) + $1 END,
					'quota_daily_start',
					CASE WHEN `+dailyExpiredExpr+`
					THEN `+nowUTC+`
					ELSE COALESCE(extra->>'quota_daily_start', `+nowUTC+`) END
				)
				|| CASE WHEN `+dailyExpiredExpr+` AND `+nextDailyResetAtExpr+` IS NOT NULL
				   THEN jsonb_build_object('quota_daily_reset_at', `+nextDailyResetAtExpr+`)
				   ELSE '{}'::jsonb END
			ELSE '{}'::jsonb END
			|| CASE WHEN COALESCE((extra->>'quota_weekly_limit')::numeric, 0) > 0 THEN
				jsonb_build_object(
					'quota_weekly_used',
					CASE WHEN `+weeklyExpiredExpr+`
					THEN $1
					ELSE COALESCE((extra->>'quota_weekly_used')::numeric, 0) + $1 END,
					'quota_weekly_start',
					CASE WHEN `+weeklyExpiredExpr+`
					THEN `+nowUTC+`
					ELSE COALESCE(extra->>'quota_weekly_start', `+nowUTC+`) END
				)
				|| CASE WHEN `+weeklyExpiredExpr+` AND `+nextWeeklyResetAtExpr+` IS NOT NULL
				   THEN jsonb_build_object('quota_weekly_reset_at', `+nextWeeklyResetAtExpr+`)
				   ELSE '{}'::jsonb END
			ELSE '{}'::jsonb END
		), updated_at = NOW()
		WHERE id = $2 AND deleted_at IS NULL
		RETURNING
			COALESCE((extra->>'quota_used')::numeric, 0),
			COALESCE((extra->>'quota_limit')::numeric, 0),
			COALESCE((extra->>'quota_daily_used')::numeric, 0),
			COALESCE((extra->>'quota_daily_limit')::numeric, 0),
			COALESCE((extra->>'quota_weekly_used')::numeric, 0),
			COALESCE((extra->>'quota_weekly_limit')::numeric, 0)`,
		amount, accountID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var state service.AccountQuotaState
	if rows.Next() {
		if err := rows.Scan(
			&state.TotalUsed, &state.TotalLimit,
			&state.DailyUsed, &state.DailyLimit,
			&state.WeeklyUsed, &state.WeeklyLimit,
		); err != nil {
			return nil, err
		}
	} else {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, service.ErrAccountNotFound
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if state.TotalLimit > 0 && state.TotalUsed >= state.TotalLimit && (state.TotalUsed-amount) < state.TotalLimit {
		if err := enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &accountID, nil, nil); err != nil {
			logger.LegacyPrintf("repository.usage_billing", "[SchedulerOutbox] enqueue quota exceeded failed: account=%d err=%v", accountID, err)
			return nil, err
		}
	}
	return &state, nil
}
