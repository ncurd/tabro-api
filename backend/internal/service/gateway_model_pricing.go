package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/aliyun"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

const MaxGatewayPricingModels = 100

type GatewayModelPricingResponse struct {
	Scope    string              `json:"scope"`
	Currency string              `json:"currency"`
	Items    []GatewayModelPrice `json:"items"`
	Total    int                 `json:"total"`
}

type gatewayPriceRoute struct {
	id, billingModel, path string
	group                  *Group
}

// A query can narrow the authenticated catalogue, never add a model to it.
func gatewayPriceFilter(models []string) (map[string]bool, error) {
	if len(models) > MaxGatewayPricingModels {
		return nil, ErrAdminModelPolicyInvalid
	}
	filter := make(map[string]bool, len(models))
	for _, model := range models {
		id, err := normalizeAdminModelID(model)
		if err != nil || !utf8.ValidString(model) {
			return nil, ErrAdminModelPolicyInvalid
		}
		filter[id] = true
	}
	return filter, nil
}

func gatewayPricePath(platform, target string) string {
	id := strings.ToLower(strings.TrimSpace(target))
	if platform == PlatformDashScope {
		// Price aliases by the actual target protocol. Legacy custom voice
		// deployments without a known ID retain the speech fallback below.
		if path := dashScopeModelPath(id); path != "" {
			return path
		}
	}
	switch {
	case platform == PlatformVolcengineArk || isDashScopeVideoModel(id):
		return "/v1/videos/generations"
	case id == QwenVoiceEnrollmentModel:
		return "/v1/audio/voices"
	case IsNativeRealtimeASRModel(id) || isSynchronousDashScopeASR(id):
		return "/v1/audio/transcriptions"
	case platform == PlatformAzureSpeech || platform == PlatformDashScope:
		return "/v1/audio/speech"
	case aliyun.IsImageModel(id) || strings.HasPrefix(id, "gpt-image-") || strings.HasPrefix(id, "dall-e-"):
		return "/v1/images/generations"
	default:
		return "/v1/chat/completions"
	}
}

// The middleware has already verified the user's key and selected the allowed
// groups in invocation order. Never expand this scope via the console's list
// of all active groups. Load accounts once per group, not once per model.
func (s *ModelPricingPageService) gatewayPriceRoutes(ctx context.Context, key *APIKey, channels *ChannelService, filter map[string]bool) ([]gatewayPriceRoute, error) {
	groups, scoped := GatewayModelGroups(ctx)
	if !scoped {
		if key.EffectiveGroupScope() != APIKeyGroupScopeSingle || key.Group == nil || key.GroupID == nil || *key.GroupID != key.Group.ID || key.Group.Platform == PlatformAll {
			return nil, ErrGatewayRouteUnavailable
		}
		groups = []*Group{key.Group}
	}
	candidates := make([]GatewayRoutingCandidate, 0, len(groups))
	paths := map[string]string{}
	for _, group := range groups {
		if group == nil || group.ID <= 0 || !group.IsActive() {
			continue
		}
		groupCtx := context.WithValue(ctx, ctxkey.Group, group)
		if channels != nil {
			if _, err := channels.GetChannelForGroup(groupCtx, group.ID); err != nil {
				return nil, err
			}
		}
		accounts, err := s.accountProvider.ListSchedulableByGroupID(groupCtx, group.ID)
		if err != nil {
			return nil, err
		}
		accounts = pricingEligibleGroupAccounts(group, accounts)
		candidates = append(candidates, GatewayRoutingCandidate{Group: group, Accounts: accounts})
		for i := range accounts {
			account := &accounts[i]
			catalogueCtx := groupCtx
			if group.Platform == PlatformAll {
				effective := *group
				effective.Platform, effective.Hydrated = account.Platform, true
				catalogueCtx = context.WithValue(ctx, ctxkey.Group, &effective)
			}
			for _, model := range gatewayAccountModelIDs(account) {
				id, err := normalizeAdminModelID(model)
				if err != nil || (len(filter) > 0 && !filter[id]) {
					continue
				}
				if !gatewayCatalogueAllowsModel(catalogueCtx, channels, group.ID, account, model) {
					continue
				}
				target := model
				if channels != nil {
					target = firstNonEmpty(channels.ResolveChannelMapping(catalogueCtx, group.ID, model).MappedModel, model)
				}
				path := gatewayPricePath(account.Platform, account.GetMappedModel(target))
				if account.Platform == PlatformDashScope && !account.SupportsDashScopeRequest(path, target) {
					continue
				}
				if prior, ok := paths[model]; ok && prior != path {
					// A cross-protocol alias has no single safe display price.
					paths[model] = ""
					continue
				}
				paths[model] = path
			}
		}
	}
	ids := make([]string, 0, len(paths))
	for id := range paths {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	routes := make([]gatewayPriceRoute, 0, len(ids))
	for _, id := range ids {
		path := paths[id]
		if path == "" {
			routes = append(routes, gatewayPriceRoute{id: id})
			continue
		}
		group := key.Group
		if scoped {
			var err error
			group, err = selectGatewayGroup(ctx, candidates, GatewayGroupRequest{Model: id, Path: path}, channels, nil)
			if err != nil {
				return nil, err
			}
			if group == nil {
				continue
			}
		}
		billingModel := id
		if channels != nil {
			groupCtx := context.WithValue(ctx, ctxkey.Group, group)
			mapping := channels.ResolveChannelMapping(groupCtx, group.ID, id)
			switch mapping.BillingModelSource {
			case BillingModelSourceChannelMapped:
				billingModel = firstNonEmpty(mapping.MappedModel, id)
			case BillingModelSourceUpstream:
				// The supplier is selected at dispatch, so there is no frozen rate.
				billingModel = ""
			}
		}
		routes = append(routes, gatewayPriceRoute{id: id, billingModel: billingModel, group: group, path: path})
	}
	return routes, nil
}

func (s *ModelPricingPageService) gatewayPricePolicies(ctx context.Context, routes []gatewayPriceRoute) (map[string]*storedAdminModelPolicy, error) {
	keys := map[string]string{}
	for _, route := range routes {
		for _, id := range []string{route.id, route.billingModel} {
			if id != "" {
				keys[adminModelPolicyKey(id)] = id
			}
		}
	}
	request := make([]string, 0, len(keys))
	for k := range keys {
		request = append(request, k)
	}
	values, err := s.modelPolicies.settings.GetMultiple(ctx, request)
	if err != nil {
		return nil, err
	}
	out := make(map[string]*storedAdminModelPolicy, len(values))
	for k, raw := range values {
		id, ok := keys[k]
		if !ok {
			continue
		}
		policy, err := decodeAdminModelPolicy(raw, id)
		if err != nil {
			return nil, fmt.Errorf("invalid model price policy: %v", err)
		}
		out[strings.ToLower(id)] = policy
	}
	return out, nil
}

// ListGatewayPricing returns only current-user credit prices. It does not
// quote a transaction, reserve credits or contact a model supplier.
func (s *ModelPricingPageService) ListGatewayPricing(ctx context.Context, key *APIKey, models []string) (*GatewayModelPricingResponse, error) {
	filter, err := gatewayPriceFilter(models)
	if err != nil {
		return nil, err
	}
	if key == nil || key.UserID <= 0 || key.User == nil || key.User.ID != key.UserID || !key.User.IsActive() {
		return nil, ErrGroupNotAllowed
	}
	resolver, ok := s.resolver.(*ModelPricingResolver)
	if !ok || resolver == nil || s.modelPolicies == nil || s.modelPolicies.settings == nil || s.accountProvider == nil || s.groupProvider == nil || s.billingPolicy == nil {
		return nil, errors.New("gateway pricing dependencies unavailable")
	}
	routes, err := s.gatewayPriceRoutes(ctx, key, resolver.channelService, filter)
	if err != nil {
		return nil, err
	}
	response := &GatewayModelPricingResponse{Scope: "user", Currency: "credits", Items: make([]GatewayModelPrice, 0, len(routes))}
	if len(routes) == 0 {
		return response, nil
	}
	policies, err := s.gatewayPricePolicies(ctx, routes)
	if err != nil {
		return nil, err
	}
	enabled, oidcRate, err := s.pricingConversion(ctx)
	if err != nil {
		return nil, err
	}
	rates, err := s.groupProvider.GetUserGroupRates(ctx, key.UserID)
	if err != nil {
		return nil, err
	}
	ctx = context.WithValue(ctx, oidcBillingMultiplierContextKey{}, oidcRate)
	ctx = withAliyunPricingOptions(ctx, aliyunPricingOptions{completedAt: time.Now()})
	for _, route := range routes {
		if p := policies[strings.ToLower(route.id)]; p != nil && !p.Enabled {
			continue
		}
		if route.billingModel == "" {
			response.Items = append(response.Items, GatewayModelPrice{ID: route.id})
			continue
		}
		group := route.group
		rate, exists := rates[group.ID]
		if !exists {
			rate = group.RateMultiplier
		}
		if !finiteNonnegativeCredit(rate) || !finiteNonnegativeCredit(rate*oidcRate) {
			return nil, errors.New("invalid gateway pricing multiplier")
		}
		groupCtx := context.WithValue(ctx, ctxkey.Group, group)
		var manual *ChannelModelPricing
		policy := policies[strings.ToLower(route.billingModel)]
		if policy != nil && policy.Pricing != nil {
			manual, err = policy.Pricing.runtimePricing(groupCtx, route.billingModel)
			if err != nil {
				return nil, fmt.Errorf("invalid model conversion: %v", err)
			}
		}
		resolved := resolver.resolveWithPolicy(groupCtx, PricingInput{Model: route.billingModel, GroupID: &group.ID}, manual)
		// Without a configured conversion, never label USD as user credits.
		if !enabled && (resolved.Source != PricingSourceManual || policy == nil || policy.Pricing == nil || policy.Pricing.Currency != "credits") {
			response.Items = append(response.Items, GatewayModelPrice{ID: route.id})
			continue
		}
		item, err := s.gatewayDisplayPrice(groupCtx, route.id, route.billingModel, route.path, group, resolved, rate*oidcRate)
		if err != nil {
			return nil, err
		}
		response.Items = append(response.Items, item)
	}
	response.Total = len(response.Items)
	return response, nil
}
