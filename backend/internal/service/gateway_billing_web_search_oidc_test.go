//go:build unit

package service

import (
	"context"
	"testing"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestGatewayWebSearchOIDCSwitchAllowsOnlyNewCentralSearches(t *testing.T) {
	s, repo, auth, actor, in := webSearchFixture()
	repo.workspace = nil
	settings, values := gatewayOIDCBillingSettings()
	s.settings = settings
	verifier := s.WebSearchResourceServer(&config.Config{})
	require.True(t, verifier.live)
	require.Same(t, settings, verifier.settings)
	ctx := context.Background()
	receipt, err := s.DispatchWebSearch(ctx, actor, "proof", in)
	require.NoError(t, err)
	require.Equal(t, bc.Decimal("0.01"), receipt.UnitCredits, "the 2.5 model multiplier must not change a standalone fee")
	values.values[SettingKeyOIDCBillingEnabled] = "false"
	_, err = s.DispatchWebSearch(ctx, actor, "proof", in)
	require.ErrorIs(t, err, ErrWebSearchUnavailable)
	require.Equal(t, 1, auth.dispatches)
	success := true
	done, err := s.CompleteWebSearch(ctx, WebSearchCompletion{OperationID: in.OperationID, OriginAppID: actor.ClientID, Success: &success, Provider: "brave"})
	require.NoError(t, err)
	require.Equal(t, bc.SettlementPending, done.State)
}
