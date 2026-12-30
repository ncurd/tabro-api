package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/tidwall/gjson"
)

var ErrMediaPricingNotConfigured = errors.New("media pricing is not configured")
var ErrMediaBillingUnavailable = errors.New("media billing is unavailable")
var ErrMediaUsageIncomplete = errors.New("upstream media usage is incomplete")

type mediaPricingSource interface {
	GetChannelModelPricing(context.Context, int64, string) *ChannelModelPricing
	GetChannelForGroup(context.Context, int64) (*Channel, error)
	ResolveChannelMapping(context.Context, int64, string) ChannelMappingResult
}

type MediaBillingService struct {
	pricing       mediaPricingSource
	ledger        UsageBillingRepository
	usage         UsageLogRepository
	cache         *BillingCacheService
	rates         UserGroupRateRepository
	apiKeys       *APIKeyService
	cfg           *config.Config
	modelPolicies mediaModelPolicyPricing
}

func NewMediaBillingService(pricing *ChannelService, ledger UsageBillingRepository, usage UsageLogRepository, cache *BillingCacheService, rates UserGroupRateRepository, apiKeys *APIKeyService, cfg *config.Config) *MediaBillingService {
	return &MediaBillingService{pricing: pricing, ledger: ledger, usage: usage, cache: cache, rates: rates, apiKeys: apiKeys, cfg: cfg}
}

type MediaPriceSnapshot struct {
	Mode         BillingMode             `json:"mode"`
	Unit         string                  `json:"unit,omitempty"`
	Default      *float64                `json:"default,omitempty"`
	Tiers        map[string]float64      `json:"tiers,omitempty"`
	VideoRates   map[string]videoIORates `json:"video_rates,omitempty"`
	VideoOptions *videoBillingOptions    `json:"video_options,omitempty"`
}

// Only prices and verified billing identity are persisted; never credentials or input media.
type MediaBillingSnapshot struct {
	Center                *bc.ExecutionSnapshot `json:"center,omitempty"`
	Version               int                   `json:"version"`
	Kind                  string                `json:"kind"`
	UserID                int64                 `json:"user_id"`
	APIKeyID              int64                 `json:"api_key_id"`
	AccountID             int64                 `json:"account_id"`
	AccountType           string                `json:"account_type"`
	GroupID               *int64                `json:"group_id,omitempty"`
	SubscriptionID        *int64                `json:"subscription_id,omitempty"`
	ChannelID             int64                 `json:"channel_id,omitempty"`
	Model                 string                `json:"model"`
	RequestedModel        string                `json:"requested_model"`
	UpstreamModel         string                `json:"upstream_model"`
	Price                 MediaPriceSnapshot    `json:"price"`
	AccountPrice          *MediaPriceSnapshot   `json:"account_price,omitempty"`
	RateMultiplier        float64               `json:"rate_multiplier"`
	AccountRateMultiplier float64               `json:"account_rate_multiplier"`
	ChargeAPIKeyQuota     bool                  `json:"charge_api_key_quota"`
	ChargeRateLimits      bool                  `json:"charge_rate_limits"`
	ChargeAccountQuota    bool                  `json:"charge_account_quota"`
	PayloadHash           string                `json:"payload_hash"`
	OIDCIssuer            *string               `json:"oidc_issuer,omitempty"`
	OIDCSubject           *string               `json:"oidc_subject,omitempty"`
	OIDCTenant            *string               `json:"oidc_tenant,omitempty"`
	TabroRunID            *string               `json:"tabro_run_id,omitempty"`
	TabroProjectID        *string               `json:"tabro_project_id,omitempty"`
}

func (s *MediaBillingSnapshot) JSON() []byte { b, _ := json.Marshal(s); return b }

func (s *MediaBillingService) Prepare(ctx context.Context, meta MediaRequestMeta, account *Account, model, upstreamModel, kind, tier string) (*MediaBillingSnapshot, error) {
	if s == nil || s.ledger == nil || s.pricing == nil || s.usage == nil {
		return nil, ErrMediaBillingUnavailable
	}
	key := meta.APIKey
	if key == nil || account == nil || key.UserID != meta.UserID || key.ID != meta.APIKeyID || key.GroupID == nil || key.Group == nil || *key.GroupID != key.Group.ID {
		return nil, fmt.Errorf("%w: authenticated billing context is required", ErrMediaBillingUnavailable)
	}
	mapping := s.pricing.ResolveChannelMapping(ctx, *key.GroupID, model)
	billingModel := model
	switch mapping.BillingModelSource {
	case BillingModelSourceUpstream:
		billingModel = upstreamModel
	case BillingModelSourceChannelMapped:
		billingModel = firstNonEmpty(mapping.MappedModel, model)
	}
	var price *MediaPriceSnapshot
	var err error
	var creditSnapshot *gatewayCreditPriceSnapshot
	if execution := bc.ExecutionFromContext(ctx); execution != nil && execution.Quote.Request.MaximumUsage[gatewayCreditMeter] != "" {
		var frozen gatewayCreditPriceSnapshot
		if json.Unmarshal(execution.GatewayPricingSnapshot, &frozen) != nil || frozen.MediaPrice == nil ||
			frozen.MediaKind != kind || frozen.BillingModel != billingModel ||
			(kind == MediaJobKindVideoGeneration && frozen.MediaTier != normalizeMediaBillingTier(firstNonEmpty(tier, "720P"))) {
			return nil, fmt.Errorf("%w: media price differs from reserved gateway credits", ErrMediaBillingUnavailable)
		}
		creditSnapshot = &frozen
		price = frozen.MediaPrice
	} else {
		price, err = resolveMediaModelPrice(ctx, s.pricing.GetChannelModelPricing(ctx, *key.GroupID, billingModel), s.modelPolicies, billingModel, kind)
		if err != nil {
			return nil, fmt.Errorf("media pricing for model %s: %w", billingModel, err)
		}
	}
	pricedTier := tier
	if kind == MediaJobKindVideoGeneration {
		pricedTier = firstNonEmpty(tier, "720P")
	}
	if _, err = price.UnitPrice(pricedTier); err != nil {
		return nil, fmt.Errorf("%w for model %s resolution %s", ErrMediaPricingNotConfigured, billingModel, tier)
	}
	if price.Unit == mediaUnitVideoIOSecond {
		var req VideoGenerationRequest
		if account.Platform != PlatformDashScope || !strings.EqualFold(billingModel, upstreamModel) || json.Unmarshal(meta.RequestJSON, &req) != nil {
			return nil, fmt.Errorf("%w: video I/O pricing requires the exact DashScope upstream model and request", ErrMediaPricingNotConfigured)
		}
		options := req.billingOptions()
		if creditSnapshot != nil && (price.VideoOptions == nil || *price.VideoOptions != options) || (bc.IsCentral(ctx) && creditSnapshot == nil) {
			return nil, fmt.Errorf("%w: video options differ from the frozen quote", ErrMediaBillingUnavailable)
		}
		price.VideoOptions = &options
		if _, _, _, err = price.videoRates(billingModel, pricedTier); err != nil {
			return nil, err
		}
	}
	if price.Unit == mediaUnitOutputAudioSecond {
		if execution := bc.ExecutionFromContext(ctx); execution != nil && execution.Mode == "central" {
			if execution.Quote.Request.MaximumUsage[gatewayCreditMeter] == "" || execution.OriginalMaximumUsage["audio_seconds"] == "" {
				return nil, fmt.Errorf("%w: output audio seconds require a frozen gateway duration bound", ErrMediaBillingUnavailable)
			}
		}
	}
	multiplier := key.Group.RateMultiplier
	if s.rates != nil {
		rate, rateErr := s.rates.GetByUserAndGroup(ctx, meta.UserID, *key.GroupID)
		if rateErr != nil {
			return nil, fmt.Errorf("%w: resolve user rate: %v", ErrMediaBillingUnavailable, rateErr)
		}
		if rate != nil {
			multiplier = *rate
		}
	}
	if creditSnapshot != nil {
		multiplier = creditSnapshot.RateMultiplier
	}
	accountRate := account.BillingRateMultiplier()
	if !validMediaPrice(multiplier) || !validMediaPrice(accountRate) {
		return nil, fmt.Errorf("%w: invalid multiplier", ErrMediaPricingNotConfigured)
	}
	snap := &MediaBillingSnapshot{Version: 1, Kind: kind, UserID: meta.UserID, APIKeyID: meta.APIKeyID, AccountID: account.ID, AccountType: account.Type, GroupID: copyMediaInt64(key.GroupID), ChannelID: mapping.ChannelID, Model: billingModel, RequestedModel: model, UpstreamModel: upstreamModel, Price: *price, RateMultiplier: multiplier, AccountRateMultiplier: accountRate, ChargeAPIKeyQuota: key.Quota > 0, ChargeRateLimits: key.HasRateLimits(), ChargeAccountQuota: account.IsAPIKeyOrBedrock() && account.HasAnyQuotaLimit(), PayloadHash: HashUsageRequestPayload(meta.RequestJSON)}
	if execution := bc.ExecutionFromContext(ctx); execution != nil {
		frozen := execution.Snapshot()
		snap.Center = frozen
	}
	if key.Group.IsSubscriptionType() && !bc.IsCentral(ctx) {
		if meta.Subscription == nil || meta.Subscription.UserID != meta.UserID || meta.Subscription.GroupID != *key.GroupID {
			return nil, fmt.Errorf("%w: subscription context is required", ErrMediaBillingUnavailable)
		}
		id := meta.Subscription.ID
		snap.SubscriptionID = &id
	}
	identity := &UsageLog{}
	identity.ApplyGatewayUsageContext(ctx)
	snap.OIDCIssuer, snap.OIDCSubject, snap.OIDCTenant = identity.OIDCIssuer, identity.OIDCSubject, identity.OIDCTenant
	snap.TabroRunID, snap.TabroProjectID = identity.TabroRunID, identity.TabroProjectID
	channel, chErr := s.pricing.GetChannelForGroup(ctx, *key.GroupID)
	if chErr != nil {
		return nil, fmt.Errorf("%w: load account pricing: %v", ErrMediaBillingUnavailable, chErr)
	}
	if channel != nil {
		for _, rule := range channel.AccountStatsPricingRules {
			if !matchAccountStatsRule(&rule, account.ID, *key.GroupID) {
				continue
			}
			accountPricing := findPricingForModel(rule.Pricing, account.Platform, strings.ToLower(upstreamModel))
			if accountPricing == nil {
				continue
			}
			snap.AccountPrice, err = snapshotMediaPrice(accountPricing, kind)
			if err != nil {
				return nil, fmt.Errorf("%w: account statistics price: %v", ErrMediaPricingNotConfigured, err)
			}
			if _, err = snap.AccountPrice.UnitPrice(tier); err != nil {
				return nil, fmt.Errorf("%w: account statistics resolution price", ErrMediaPricingNotConfigured)
			}
			break
		}
		if snap.AccountPrice == nil && channel.ApplyPricingToAccountStats {
			cp := snap.Price
			snap.AccountPrice = &cp
		}
	}
	return snap, nil
}

func snapshotMediaPrice(pricing *ChannelModelPricing, kind string) (*MediaPriceSnapshot, error) {
	if pricing == nil {
		return nil, ErrMediaPricingNotConfigured
	}
	if pricing.BillingMode == BillingModeDuration {
		var price *float64
		unit := ""
		switch kind {
		case MediaJobKindAudioTranscription:
			price, unit = pricing.InputAudioPricePerSecond, mediaUnitInputAudioSecond
		case MediaJobKindAudioSpeech:
			price, unit = pricing.OutputAudioPricePerSecond, mediaUnitOutputAudioSecond
		case MediaJobKindVideoGeneration:
			price, unit = pricing.OutputVideoPricePerSecond, mediaUnitOutputVideoSecond
		}
		if price == nil || !validMediaPrice(*price) || pricing.PriceUnit != "second" {
			return nil, fmt.Errorf("%w: %s has no per-second price for its media direction", ErrMediaPricingNotConfigured, kind)
		}
		frozen := *price
		return &MediaPriceSnapshot{Mode: BillingModeDuration, Unit: unit, Default: &frozen}, nil
	}
	validMode := pricing.BillingMode == BillingModePerRequest || (kind == MediaJobKindVideoGeneration && pricing.BillingMode == BillingModeVideo) || ((kind == MediaJobKindAudioSpeech || kind == "audio_transcription") && pricing.BillingMode == BillingModeAudio)
	if !validMode {
		return nil, fmt.Errorf("%w: billing mode %s cannot price %s", ErrMediaPricingNotConfigured, pricing.BillingMode, kind)
	}
	p := &MediaPriceSnapshot{Mode: pricing.BillingMode, Tiers: map[string]float64{}}
	if pricing.PriceUnit == mediaUnitVideoIOSecond {
		if kind != MediaJobKindVideoGeneration || pricing.BillingMode != BillingModeVideo || pricing.PerRequestPrice != nil {
			return nil, ErrMediaPricingNotConfigured
		}
		p.Unit = mediaUnitVideoIOSecond
		p.VideoRates = make(map[string]videoIORates)
	}
	if pricing.PerRequestPrice != nil {
		if !validMediaPrice(*pricing.PerRequestPrice) {
			return nil, fmt.Errorf("%w: price must be finite and nonnegative", ErrMediaPricingNotConfigured)
		}
		v := *pricing.PerRequestPrice
		p.Default = &v
	}
	for _, iv := range pricing.Intervals {
		if iv.PerRequestPrice == nil {
			continue
		}
		label := normalizeMediaBillingTier(iv.TierLabel)
		if label == "" || !validMediaPrice(*iv.PerRequestPrice) {
			return nil, fmt.Errorf("%w: media tiers require a label and finite nonnegative price", ErrMediaPricingNotConfigured)
		}
		if _, exists := p.Tiers[label]; exists {
			return nil, fmt.Errorf("%w: duplicate media pricing tier %s", ErrMediaPricingNotConfigured, label)
		}
		p.Tiers[label] = *iv.PerRequestPrice
		if p.Unit == mediaUnitVideoIOSecond {
			p.VideoRates[label] = videoIORates{
				Input: multiplyPrice(iv.InputUnitPrice, 1), HDR: multiplyPrice(iv.HDRUnitPrice, 1),
				Fallback: multiplyPrice(iv.FallbackUnitPrice, 1),
			}
		}
	}
	if p.Default == nil && len(p.Tiers) == 0 {
		return nil, ErrMediaPricingNotConfigured
	}
	return p, nil
}

func (p MediaPriceSnapshot) UnitPrice(tier string) (float64, error) {
	if v, ok := p.Tiers[normalizeMediaBillingTier(tier)]; ok && validMediaPrice(v) {
		return v, nil
	}
	if p.Default != nil && validMediaPrice(*p.Default) {
		return *p.Default, nil
	}
	return 0, ErrMediaPricingNotConfigured
}
func validMediaPrice(v float64) bool            { return v >= 0 && !math.IsNaN(v) && !math.IsInf(v, 0) }
func normalizeMediaBillingTier(v string) string { return strings.ToUpper(strings.TrimSpace(v)) }
func copyMediaInt64(v *int64) *int64 {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

func (s *MediaBillingService) Settle(ctx context.Context, job *MediaGenerationJob) error {
	if s == nil || s.ledger == nil || s.usage == nil {
		return ErrMediaBillingUnavailable
	}
	if job == nil || (job.Status != MediaJobStatusSucceeded && !(job.Kind == "voice_clone" && job.Status == MediaJobStatusCanceled && job.AudioVoice != "")) {
		return nil
	}
	var snap MediaBillingSnapshot
	if err := json.Unmarshal(job.BillingSnapshotJSON, &snap); err != nil || snap.Version != 1 {
		return fmt.Errorf("%w: invalid billing snapshot", ErrMediaBillingUnavailable)
	}
	if snap.UserID != job.UserID || snap.APIKeyID != job.APIKeyID || snap.AccountID != job.AccountID || snap.Kind != job.Kind {
		return fmt.Errorf("%w: billing identity mismatch", ErrMediaBillingUnavailable)
	}
	if snap.Center != nil {
		if s.apiKeys == nil || s.apiKeys.GatewayBilling == nil {
			return ErrMediaBillingUnavailable
		}
		execution, err := s.apiKeys.GatewayBilling.Restore(ctx, snap.Center)
		if err != nil {
			return err
		}
		ctx = bc.WithExecution(ctx, execution)
	}
	units, tier, err := mediaBillableUnitsForPrice(job, snap.Kind, snap.Price)
	if err != nil && snap.Price.Mode == BillingModePerRequest {
		units = 1
		err = nil
	}
	if err != nil {
		return err
	}
	shadowIncomplete := false
	quotedTier := ""
	if snap.Center != nil {
		quotedTier = normalizeMediaBillingTier(snap.Center.Quote.Request.ServiceTier)
		if snap.Center.Quote.Request.MaximumUsage[gatewayCreditMeter] != "" {
			var frozen gatewayCreditPriceSnapshot
			if json.Unmarshal(snap.Center.GatewayPricingSnapshot, &frozen) != nil || frozen.MediaPrice == nil {
				return fmt.Errorf("%w: frozen gateway media price is missing", ErrMediaBillingUnavailable)
			}
			quotedTier = frozen.MediaTier
		}
	}
	flatVideoDuration := snap.Price.Mode == BillingModeDuration && snap.Price.Unit == mediaUnitOutputVideoSecond &&
		snap.Price.Default != nil && len(snap.Price.Tiers) == 0 &&
		(snap.AccountPrice == nil || snap.AccountPrice.Default != nil && len(snap.AccountPrice.Tiers) == 0)
	if snap.Center != nil && snap.Kind == MediaJobKindVideoGeneration && quotedTier != tier && !flatVideoDuration {
		if snap.Center.Mode == "shadow" {
			shadowIncomplete = true
		} else {
			return fmt.Errorf("%w: actual video resolution differs from frozen quote", ErrMediaUsageIncomplete)
		}
	}
	price, err := snap.Price.UnitPrice(tier)
	if err != nil {
		return fmt.Errorf("%w: upstream result tier %s was not priced", ErrMediaUsageIncomplete, tier)
	}
	total := price
	if snap.Price.Mode != BillingModePerRequest {
		total *= units
	}
	var video videoCharge
	if snap.Price.Unit == mediaUnitVideoIOSecond {
		video, err = snap.Price.videoCharge(job, snap.Model, tier)
		if err != nil {
			return err
		}
		total = video.inputCost + video.outputCost
	}
	actual := total * snap.RateMultiplier
	accountCost := total * snap.AccountRateMultiplier
	if snap.AccountPrice != nil && snap.AccountPrice.Unit == mediaUnitVideoIOSecond {
		// ApplyPricingToAccountStats copies the complete customer price.
		accountCost = total
	} else if snap.AccountPrice != nil {
		accountUnits, accountTier, usageErr := mediaBillableUnitsForPrice(job, snap.Kind, *snap.AccountPrice)
		if usageErr != nil && snap.AccountPrice.Mode != BillingModePerRequest {
			return usageErr
		}
		if accountTier != "" {
			tier = accountTier
		}
		rate, err := snap.AccountPrice.UnitPrice(tier)
		if err != nil {
			return fmt.Errorf("%w: account result tier", ErrMediaUsageIncomplete)
		}
		accountCost = rate
		if snap.AccountPrice.Mode != BillingModePerRequest {
			accountCost *= accountUnits
		}
	}
	if !validMediaPrice(total) || !validMediaPrice(actual) || !validMediaPrice(accountCost) {
		return fmt.Errorf("%w: invalid calculated cost", ErrMediaUsageIncomplete)
	}
	mode := string(snap.Price.Mode)
	billingType := BillingTypeBalance
	if snap.SubscriptionID != nil {
		billingType = BillingTypeSubscription
	}
	durationMs := int(math.Ceil(units * 1000))
	if (snap.Kind == MediaJobKindAudioSpeech && snap.Price.Unit != mediaUnitOutputAudioSecond) || snap.Kind == "voice_clone" {
		durationMs = 0
	}
	log := &UsageLog{UserID: snap.UserID, APIKeyID: snap.APIKeyID, AccountID: snap.AccountID, RequestID: job.PublicID, GroupID: snap.GroupID, SubscriptionID: snap.SubscriptionID, Model: snap.Model, RequestedModel: snap.RequestedModel, UpstreamModel: optionalNonEqualStringPtr(snap.UpstreamModel, snap.RequestedModel), ChannelID: optionalInt64Ptr(snap.ChannelID), BillingMode: &mode, BillingTier: optionalTrimmedStringPtr(tier), BillingType: billingType, RequestType: RequestTypeSync, DurationMs: &durationMs, ImageCount: job.VideoCount, MediaType: optionalTrimmedStringPtr(tier), OutputCost: total, TotalCost: total, ActualCost: actual, RateMultiplier: snap.RateMultiplier, AccountRateMultiplier: &snap.AccountRateMultiplier, AccountStatsCost: &accountCost, OIDCIssuer: snap.OIDCIssuer, OIDCSubject: snap.OIDCSubject, OIDCTenant: snap.OIDCTenant, TabroRunID: snap.TabroRunID, TabroProjectID: snap.TabroProjectID, CreatedAt: job.CreatedAt}
	cmd := &UsageBillingCommand{RequestID: job.PublicID, UpstreamRequestID: job.UpstreamRequestID, RequestPayloadHash: snap.PayloadHash, UserID: snap.UserID, APIKeyID: snap.APIKeyID, AccountID: snap.AccountID, AccountType: snap.AccountType, SubscriptionID: snap.SubscriptionID, Model: snap.Model, RequestedModel: snap.RequestedModel, UpstreamModel: log.UpstreamModel, BillingType: billingType, BillingMode: mode, ImageCount: job.VideoCount, MediaType: tier, OutputCost: total, TotalCost: total, ActualCost: actual, RateMultiplier: snap.RateMultiplier, AccountRateMultiplier: &snap.AccountRateMultiplier, OIDCIssuer: snap.OIDCIssuer, OIDCSubject: snap.OIDCSubject, OIDCTenant: snap.OIDCTenant, TabroRunID: snap.TabroRunID, TabroProjectID: snap.TabroProjectID}
	if snap.Price.Unit == mediaUnitInputAudioSecond {
		log.InputCost, log.OutputCost = total, 0
		cmd.InputCost, cmd.OutputCost = total, 0
	} else if snap.Price.Unit == mediaUnitVideoIOSecond {
		log.InputCost, log.OutputCost = video.inputCost, video.outputCost
		cmd.InputCost, cmd.OutputCost = video.inputCost, video.outputCost
	}
	if snap.SubscriptionID != nil {
		cmd.SubscriptionCost = total
	} else {
		cmd.BalanceCost = actual
	}
	if snap.ChargeAPIKeyQuota {
		cmd.APIKeyQuotaCost = actual
	}
	if snap.ChargeRateLimits {
		cmd.APIKeyRateLimitCost = actual
	}
	if snap.ChargeAccountQuota {
		cmd.AccountQuotaCost = accountCost
	}
	if snap.Center != nil {
		cmd.ExactUsage, err = mediaBillingMeters(job)
		if err != nil && snap.Center.Mode != "shadow" {
			return err
		}
		cmd.ShadowUsageIncomplete = shadowIncomplete || err != nil
		if snap.Price.Unit == mediaUnitVideoIOSecond && bc.IsCentral(ctx) {
			cmd.ExactUsage["input_video_seconds"] = bc.Decimal(video.inputSeconds.String())
		}
		if err = attachCentralUsageMeters(ctx, cmd, cmd.ExactUsage); err != nil {
			return err
		}
		if bc.IsCentral(ctx) {
			log.SubscriptionID = nil
			log.BillingMode = &cmd.BillingMode
		}
	}
	billingCtx, cancel := detachedBillingContext(ctx)
	defer cancel()
	if _, err = s.ledger.Apply(billingCtx, cmd); err != nil {
		return fmt.Errorf("%w: %v", ErrMediaBillingUnavailable, err)
	}
	// Invalidation is retry-safe even if a prior transaction committed before its caller disconnected.
	if s.cache != nil && !bc.IsCentral(ctx) {
		if snap.SubscriptionID != nil && snap.GroupID != nil {
			_ = s.cache.InvalidateSubscription(billingCtx, snap.UserID, *snap.GroupID)
		} else {
			_ = s.cache.InvalidateUserBalance(billingCtx, snap.UserID)
		}
		if s.cache.cache != nil && snap.ChargeRateLimits {
			_ = s.cache.cache.InvalidateAPIKeyRateLimit(billingCtx, snap.APIKeyID)
		}
	}
	if s.apiKeys != nil && !bc.IsCentral(ctx) {
		s.apiKeys.InvalidateAuthCacheByUserID(billingCtx, snap.UserID)
	}
	if _, err = s.usage.Create(billingCtx, log); err != nil {
		return fmt.Errorf("%w: usage log: %v", ErrMediaBillingUnavailable, err)
	}
	return nil
}

func mediaBillableUnits(job *MediaGenerationJob, kind string) (float64, string, error) {
	body := job.UpstreamResponseJSON
	switch kind {
	case MediaJobKindVideoGeneration:
		var duration gjson.Result
		tier := ""
		if job.Provider == MediaProviderDashScope {
			duration = job.dashScopeOutputVideoDuration(body)
			tier = dashScopeVideoResolution(body)
		} else {
			duration = gjson.GetBytes(body, "duration")
			if !duration.Exists() {
				duration = gjson.GetBytes(body, "usage.duration")
			}
			tier = firstNonEmpty(gjson.GetBytes(body, "resolution").String(), gjson.GetBytes(body, "usage.resolution").String())
			if !duration.Exists() {
				frames := gjson.GetBytes(body, "frames").Float()
				fps := gjson.GetBytes(body, "framespersecond").Float()
				if frames > 0 && fps > 0 && validMediaPrice(frames) && validMediaPrice(fps) && validMediaPrice(frames/fps) {
					return frames / fps, normalizeMediaBillingTier(tier), nil
				}
			}
		}
		seconds := duration.Float()
		if !duration.Exists() || seconds <= 0 || !validMediaPrice(seconds) {
			return 0, normalizeMediaBillingTier(tier), fmt.Errorf("%w: generated video duration is missing", ErrMediaUsageIncomplete)
		}
		return seconds, normalizeMediaBillingTier(tier), nil
	case MediaJobKindAudioSpeech:
		n := gjson.GetBytes(body, "usage.characters").Float()
		if n <= 0 {
			n = float64(job.AudioCharacterCount)
		}
		if n <= 0 || !validMediaPrice(n) {
			return 0, "", fmt.Errorf("%w: speech character count", ErrMediaUsageIncomplete)
		}
		return n, "", nil
	case "audio_transcription":
		n := gjson.GetBytes(body, "usage.seconds").Float()
		if n <= 0 || !validMediaPrice(n) {
			return 0, "", fmt.Errorf("%w: transcription duration", ErrMediaUsageIncomplete)
		}
		return n, "", nil
	case "voice_clone":
		return 1, "", nil
	default:
		return 0, "", fmt.Errorf("%w: unsupported media kind %s", ErrMediaUsageIncomplete, kind)
	}
}

// A terminal video response may arrive before usage metadata. Only unpriced,
// incomplete results may be refreshed; complete results stay immutable for dedup.
func MediaJobNeedsUsageRefresh(job *MediaGenerationJob) bool {
	if job == nil || job.Kind != MediaJobKindVideoGeneration || job.Status != MediaJobStatusSucceeded || job.UsageRecordedAt != nil || len(job.BillingSnapshotJSON) == 0 {
		return false
	}
	var snap MediaBillingSnapshot
	if json.Unmarshal(job.BillingSnapshotJSON, &snap) != nil {
		return false
	}
	_, tier, err := mediaBillableUnits(job, snap.Kind)
	needsDuration := snap.Center != nil || snap.Price.Mode != BillingModePerRequest || (snap.AccountPrice != nil && snap.AccountPrice.Mode != BillingModePerRequest)
	if err != nil && needsDuration {
		return true
	}
	return tier == "" && (snap.Price.Default == nil || (snap.AccountPrice != nil && snap.AccountPrice.Default == nil))
}

// Failure is not proof that the supplier did no paid work. Keep its hold and
// expose a durable reconciliation state rather than releasing based on HTTP
// status, a canceled job, or missing usage metadata.
func (s *MediaBillingService) ReconcileFailure(ctx context.Context, job *MediaGenerationJob) error {
	if s == nil || job == nil || len(job.BillingSnapshotJSON) == 0 {
		return nil
	}
	var snapshot MediaBillingSnapshot
	if json.Unmarshal(job.BillingSnapshotJSON, &snapshot) != nil {
		return ErrMediaBillingUnavailable
	}
	if snapshot.Center == nil || snapshot.Center.Mode != "central" {
		return nil
	}
	if s.apiKeys == nil || s.apiKeys.GatewayBilling == nil {
		return ErrMediaBillingUnavailable
	}
	e, err := s.apiKeys.GatewayBilling.Restore(ctx, snapshot.Center)
	if err != nil {
		return err
	}
	op, err := e.Coordinator.Store.Get(ctx, e.Key)
	if err != nil {
		return err
	}
	if op.State == bc.Dispatched || op.State == bc.Dispatching {
		return s.apiKeys.GatewayBilling.repo.MarkReconciliation(ctx, e.Key, op.Version)
	}
	return nil
}
