//go:build unit

package service

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/stretchr/testify/require"
)

func videoIOTestPrice(tier string, input, output float64, hdr, fallback *float64) *ChannelModelPricing {
	return &ChannelModelPricing{
		BillingMode: BillingModeVideo, PriceUnit: mediaUnitVideoIOSecond,
		Intervals: []PricingInterval{{TierLabel: tier, PerRequestPrice: mediaPricePtr(output),
			InputUnitPrice: mediaPricePtr(input), HDRUnitPrice: hdr, FallbackUnitPrice: fallback}},
	}
}

func TestAliyunVideoIOFrozenCentralPrice(t *testing.T) {
	ctx := context.Background()
	coordinator, store, authority, principal := gatewayBillingFixture()
	pricer, key := noChannelCreditPricer()
	key.ID, key.UserID, key.Group.Platform, key.Group.RateMultiplier = 2, 1, PlatformDashScope, 1
	price := videoIOTestPrice("4K", 21.78, 36.3, mediaPricePtr(41.8), nil)
	policies := &mediaAdminPriceStub{price: price}
	pricer.gateway.mediaModelPolicies = policies
	coordinator.creditPricer = pricer
	svc, _, ledger, logs, meta, account := mediaBillingFixture()
	svc.apiKeys = &APIKeyService{GatewayBilling: coordinator}
	meta.APIKey, meta.GroupID = key, key.GroupID
	meta.RequestJSON = []byte(`{"model":"happywan-prime","resolution":"4K","dynamic_range":"hdr","duration":6,"media":[{"type":"reference_video","url":"https://example.com/secret.mp4"}]}`)
	execution, err := coordinator.PrepareForKey(ctx, *store.route, principal, "proof", "/v1/videos/generations", "video-hdr", meta.RequestJSON, key)
	require.NoError(t, err)
	require.Equal(t, bc.Decimal("45"), execution.OriginalMaximumUsage["input_video_seconds"])
	require.Equal(t, bc.Decimal("6"), execution.OriginalMaximumUsage["video_seconds"])
	require.NotContains(t, string(execution.GatewayPricingSnapshot), "secret.mp4")
	bound, err := strconv.ParseFloat(string(authority.quoted.MaximumUsage[gatewayCreditMeter]), 64)
	require.NoError(t, err)
	require.InDelta(t, 45*21.78+6*41.8, bound, 1e-8)
	*price.Intervals[0].HDRUnitPrice = 99
	*price.Intervals[0].InputUnitPrice = 99
	ctx = bc.WithExecution(ctx, execution)
	snapshot, err := svc.Prepare(ctx, meta, account, "happywan-prime", "happywan-prime", MediaJobKindVideoGeneration, "4K")
	require.NoError(t, err)
	require.NoError(t, bc.BeforeSupplierRequest(ctx))
	job := billingTestJob(snapshot)
	job.Model = snapshot.Model
	job.UpstreamResponseJSON = []byte(`{"usage":{"output_video_duration":5.5,"input_video_duration":4,"duration":9.5,"SR":2160,"dynamic_range":"hdr"}}`)
	require.NoError(t, svc.Settle(context.Background(), job))
	cmd := ledger.commands[job.PublicID]
	require.InDelta(t, 4*21.78, cmd.InputCost, 1e-8)
	require.InDelta(t, 5.5*41.8, cmd.OutputCost, 1e-8)
	require.InDelta(t, 317.02, cmd.ActualCost, 1e-8)
	require.Equal(t, 5500, *logs.logs[job.PublicID].DurationMs)
	var settled bc.SettleRequest
	require.NoError(t, json.Unmarshal(cmd.CentralEvent.Body, &settled))
	require.Equal(t, bc.Decimal("317.02"), settled.Usage[gatewayCreditMeter])
}

func TestAliyunVideoIOServedModelAndMissingUsage(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, usage string
		want        float64
	}{
		{"normal", `{"served_model":"wan3.0-video-prime","output_video_duration":5.25,"input_video_duration":3,"SR":720}`, 8.25 * 9.9},
		{"fallback", `{"served_model":"wan3.0-video","output_video_duration":5.25,"input_video_duration":3,"SR":720}`, 8.25 * 6.6},
		{"no model", `{"output_video_duration":5,"input_video_duration":3,"SR":720}`, 0},
		{"wrong model", `{"served_model":"happywan","output_video_duration":5,"input_video_duration":3,"SR":720}`, 0},
		{"input missing", `{"served_model":"wan3.0-video","output_video_duration":5,"duration":8,"SR":720}`, 0},
		{"too long", `{"served_model":"wan3.0-video","output_video_duration":20,"input_video_duration":12,"SR":720}`, 0},
		{"no output", `{"served_model":"wan3.0-video","duration":8,"input_video_duration":3,"SR":720}`, 0},
		{"negative input", `{"served_model":"wan3.0-video","output_video_duration":5,"input_video_duration":-2,"SR":720}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, ch, ledger, logs, meta, account := mediaBillingFixture()
			ch.price = nil
			ch.channel = &Channel{ApplyPricingToAccountStats: true}
			svc.modelPolicies = &mediaAdminPriceStub{price: videoIOTestPrice("720P", 9.9, 9.9, nil, mediaPricePtr(6.6))}
			meta.RequestJSON = []byte(`{"model":"wan3.0-video-prime","media":[{"type":"reference_video"}]}`)
			snap, err := svc.Prepare(ctx, meta, account, "wan3.0-video-prime", "wan3.0-video-prime", MediaJobKindVideoGeneration, "720P")
			require.NoError(t, err)
			job := billingTestJob(snap)
			job.Model = snap.Model
			job.UpstreamResponseJSON = []byte(`{"usage":` + tc.usage + `}`)
			err = svc.Settle(ctx, job)
			if tc.want == 0 {
				require.ErrorIs(t, err, ErrMediaUsageIncomplete)
				require.Zero(t, ledger.applied)
				return
			}
			require.NoError(t, err)
			require.InDelta(t, tc.want, ledger.commands[job.PublicID].TotalCost, 1e-8)
			require.InDelta(t, tc.want*1.5, ledger.commands[job.PublicID].ActualCost, 1e-8)
			require.InDelta(t, tc.want, *logs.logs[job.PublicID].AccountStatsCost, 1e-8)
		})
	}
}

func TestAliyunVideoIOBoundsAndSDR(t *testing.T) {
	quote, _, err := mediaBillingQuoteRequest("/v1/videos/generations", "wan-auto", []byte(`{"model":"wan3.0-video-prime","duration":-1}`))
	require.NoError(t, err)
	require.Equal(t, bc.Decimal("30"), quote.MaximumUsage["video_seconds"])
	p, err := snapshotMediaPrice(videoIOTestPrice("4K", 21.78, 36.3, mediaPricePtr(41.8), nil), MediaJobKindVideoGeneration)
	require.NoError(t, err)
	p.VideoOptions = &videoBillingOptions{}
	maximum, err := p.maximumVideoCost("happywan-prime", "4K", 5)
	require.NoError(t, err)
	require.InDelta(t, 5*36.3, maximum, 1e-8)
	job := &MediaGenerationJob{Provider: MediaProviderDashScope, UpstreamResponseJSON: []byte(`{"usage":{"dynamic_range":"sdr","output_video_duration":4,"input_video_duration":0}}`)}
	cost, err := p.videoCharge(job, "happywan-prime", "4K")
	require.NoError(t, err)
	require.Zero(t, cost.inputCost)
	require.InDelta(t, 4*36.3, cost.outputCost, 1e-8)
	for _, usage := range []string{`{"output_video_duration":4,"input_video_duration":0}`, `{"dynamic_range":"hdr","output_video_duration":4,"input_video_duration":0}`, `{"dynamic_range":"sdr","output_video_duration":4,"input_video_duration":1}`} {
		job.UpstreamResponseJSON = []byte(`{"usage":` + usage + `}`)
		_, err = p.videoCharge(job, "happywan-prime", "4K")
		require.ErrorIs(t, err, ErrMediaUsageIncomplete)
	}
	p, err = snapshotMediaPrice(videoIOTestPrice("720P", 9.9, 9.9, nil, mediaPricePtr(6.6)), MediaJobKindVideoGeneration)
	require.NoError(t, err)
	p.VideoOptions = &videoBillingOptions{Reference: true}
	for _, seconds := range []float64{5, 30} {
		maximum, err = p.maximumVideoCost("wan3.0-video-prime", "720P", seconds)
		require.NoError(t, err)
		require.InDelta(t, min(30, 15+seconds)*9.9, maximum, 1e-8)
	}
}
