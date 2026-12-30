package handler

import (
	"context"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestDashScopeSelectsNativePoolAndRejectsWrongEndpoint(t *testing.T) {
	key := &service.APIKey{Group: &service.Group{ID: 1, Platform: service.PlatformDashScope}}
	key.GroupID = &key.Group.ID
	account := &service.Account{Platform: service.PlatformDashScope, Type: service.AccountTypeAPIKey,
		Credentials: map[string]any{"model_mapping": map[string]any{"ali": "qwen-plus"}}}
	released := 0
	selector := &mediaGenerationAccountSelectorStub{selection: &service.AccountSelectionResult{
		Account: account, Acquired: true, ReleaseFunc: func() { released++ },
	}}
	h := OpenAIGatewayHandler{dashScopeSelector: selector}
	mapping := service.ChannelMappingResult{Mapped: true, MappedModel: "ali"}
	selectFor := func(path string) (*service.AccountSelectionResult, error) {
		sel, _, err := h.selectChatOrImageAccount(context.Background(), key, "", "public", mapping, nil, service.OpenAIUpstreamTransportAny, path)
		return sel, err
	}
	selected, err := selectFor("/v1/chat/completions")
	require.NoError(t, err)
	require.Same(t, account, selected.Account)
	require.Zero(t, released)
	selected.ReleaseFunc()
	_, err = selectFor("/v1/images/generations")
	require.ErrorIs(t, err, service.ErrNoAvailableAccounts)
	require.Equal(t, 2, released)
	account.Platform = service.PlatformOpenAI
	_, err = selectFor("/v1/chat/completions")
	require.ErrorIs(t, err, service.ErrNoAvailableAccounts)
	require.Equal(t, 3, released)
}
