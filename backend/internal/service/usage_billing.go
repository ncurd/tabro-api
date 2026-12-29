package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"strings"
)

var ErrUsageBillingRequestIDRequired = errors.New("usage billing request_id is required")
var ErrUsageBillingRequestConflict = errors.New("usage billing request fingerprint conflict")

// UsageBillingCommand describes one billable request that must be applied at most once.
type UsageBillingCommand struct {
	search            *searchReceipt
	WebSearchRequests int
	WebSearchCredits  bc.Decimal
	// ExactActualCost preserves a combined credit amount across SQL and Auth.
	// ActualCost stays the model amount so replay never adds the same fee twice.
	ExactActualCost bc.Decimal
	// CentralEvent is committed atomically with provider effects and evidence.
	CentralEvent *bc.Event
	// ExactUsage carries validated non-token meters for durable media settlement.
	ExactUsage            map[string]bc.Decimal
	ShadowUsageIncomplete bool
	RequestID             string
	// UpstreamRequestID is the provider-assigned request identifier used for
	// reconciliation. RequestID remains the stable gateway billing/dedup key.
	UpstreamRequestID  string
	APIKeyID           int64
	RequestFingerprint string
	RequestPayloadHash string

	UserID                int64
	AccountID             int64
	SubscriptionID        *int64
	AccountType           string
	OIDCIssuer            *string
	OIDCSubject           *string
	OIDCTenant            *string
	TabroRunID            *string
	TabroProjectID        *string
	Model                 string
	RequestedModel        string
	UpstreamModel         *string
	ServiceTier           string
	ReasoningEffort       string
	BillingType           int8
	BillingMode           string
	InputTokens           int
	OutputTokens          int
	CacheCreationTokens   int
	CacheReadTokens       int
	CacheCreation5mTokens int
	CacheCreation1hTokens int
	ImageOutputTokens     int
	ImageCount            int
	MediaType             string
	InputCost             float64
	OutputCost            float64
	CacheCreationCost     float64
	CacheReadCost         float64
	ImageOutputCost       float64
	TotalCost             float64
	ActualCost            float64
	RateMultiplier        float64
	AccountRateMultiplier *float64

	BalanceCost         float64
	SubscriptionCost    float64
	APIKeyQuotaCost     float64
	APIKeyRateLimitCost float64
	AccountQuotaCost    float64
}

func (c *UsageBillingCommand) Normalize() {
	if c == nil {
		return
	}
	c.RequestID = strings.TrimSpace(c.RequestID)
	c.UpstreamRequestID = strings.TrimSpace(c.UpstreamRequestID)
	c.Model = strings.TrimSpace(c.Model)
	c.RequestedModel = strings.TrimSpace(c.RequestedModel)
	if c.RequestedModel == "" {
		c.RequestedModel = c.Model
	}
	if strings.TrimSpace(c.RequestFingerprint) == "" {
		c.RequestFingerprint = buildUsageBillingFingerprint(c)
	}
}

func buildUsageBillingFingerprint(c *UsageBillingCommand) string {
	if c == nil {
		return ""
	}
	raw := fmt.Sprintf(
		"%d|%d|%d|%s|%s|%s|%s|%d|%d|%d|%d|%d|%d|%s|%d|%0.10f|%0.10f|%0.10f|%0.10f|%0.10f",
		c.UserID,
		c.AccountID,
		c.APIKeyID,
		strings.TrimSpace(c.AccountType),
		strings.TrimSpace(c.Model),
		strings.TrimSpace(c.ServiceTier),
		strings.TrimSpace(c.ReasoningEffort),
		c.BillingType,
		c.InputTokens,
		c.OutputTokens,
		c.CacheCreationTokens,
		c.CacheReadTokens,
		c.ImageCount,
		strings.TrimSpace(c.MediaType),
		valueOrZero(c.SubscriptionID),
		c.BalanceCost,
		c.SubscriptionCost,
		c.APIKeyQuotaCost,
		c.APIKeyRateLimitCost,
		c.AccountQuotaCost,
	)
	if payloadHash := strings.TrimSpace(c.RequestPayloadHash); payloadHash != "" {
		raw += "|" + payloadHash
	}
	if c.CentralEvent != nil {
		eventHash := sha256.Sum256(c.CentralEvent.Body)
		raw += "|central|" + c.CentralEvent.ProducerClientID + "|" + c.CentralEvent.OriginAppID + "|" + c.CentralEvent.OperationID + "|" + c.CentralEvent.ID + "|" + hex.EncodeToString(eventHash[:])
	}
	if c.ExactUsage != nil {
		if hash, err := bc.Fingerprint(c.ExactUsage); err == nil {
			raw += "|meters|" + hash
		}
	}
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func HashUsageRequestPayload(payload []byte) string {
	if len(payload) == 0 {
		return ""
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func valueOrZero(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

// AccountQuotaState holds the post-increment quota state returned by the DB transaction.
// All values are post-update (i.e., already include the increment).
type AccountQuotaState struct {
	TotalUsed   float64
	TotalLimit  float64
	DailyUsed   float64
	DailyLimit  float64
	WeeklyUsed  float64
	WeeklyLimit float64
}

type UsageBillingApplyResult struct {
	Applied              bool
	APIKeyQuotaExhausted bool
	NewBalance           *float64           // post-deduction balance (nil = no balance deduction)
	QuotaState           *AccountQuotaState // post-increment quota state (nil = no quota increment)
}

type UsageBillingRepository interface {
	Apply(ctx context.Context, cmd *UsageBillingCommand) (*UsageBillingApplyResult, error)
}
