package handler

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

// The client uses the same Chat/Images API for both protocols. Keep native
// accounts in their own scheduling pool, with the same group, quota, channel
// and concurrency checks as DashScope audio/video requests.
func (h *OpenAIGatewayHandler) selectChatOrImageAccount(
	ctx context.Context, key *service.APIKey, sessionHash, model string, mapping service.ChannelMappingResult,
	excluded map[int64]struct{}, transport service.OpenAIUpstreamTransport, path string,
) (*service.AccountSelectionResult, service.OpenAIAccountScheduleDecision, error) {
	if key.Group == nil || key.Group.Platform != service.PlatformDashScope {
		return h.gatewayService.SelectAccountWithScheduler(ctx, key.GroupID, "", sessionHash, model, excluded, transport)
	}
	decision := service.OpenAIAccountScheduleDecision{Layer: "dashscope"}
	if h.dashScopeSelector == nil {
		return nil, decision, service.ErrNoAvailableAccounts
	}
	if mapping.Mapped {
		model = mapping.MappedModel
	}
	ctx = service.WithDashScopeRequestPath(ctx, path)
	selection, err := h.dashScopeSelector.SelectAccountWithLoadAwareness(ctx, key.GroupID, "", model, excluded, "", key.UserID)
	if err != nil || selection == nil || !selection.Account.SupportsDashScopeRequest(path, model) {
		if selection != nil && selection.Acquired && selection.ReleaseFunc != nil {
			selection.ReleaseFunc()
		}
		if err == nil {
			err = service.ErrNoAvailableAccounts
		}
		return nil, decision, err
	}
	return selection, decision, nil
}
