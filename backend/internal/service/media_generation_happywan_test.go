package service

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const happyWanWorkspace = "https://workspace.cn-beijing.maas.aliyuncs.com"

func TestHappyWanCatalogAndWorkspaceRouting(t *testing.T) {
	workspace := routingTestCandidate(3, PlatformDashScope)
	workspace.Accounts[0].Credentials = map[string]any{"base_url": happyWanWorkspace + "/api/v1/"}
	require.Equal(t, happyWanWorkspace, dashScopeBaseURL(&workspace.Accounts[0]))
	ark := routingTestCandidate(1, PlatformVolcengineArk)
	shared := routingTestCandidate(2, PlatformDashScope)
	s := &APIKeyService{groupRepo: &gatewayRoutingGroupsStub{candidates: []GatewayRoutingCandidate{ark, shared, workspace}}}
	mixed := append(routingTestCandidate(4, PlatformOpenAI).Accounts, workspace.Accounts...)
	for _, model := range []string{"happywan", "happywan-prime", "happywan-prime-us"} {
		require.Contains(t, DefaultMediaModels(PlatformDashScope), model)
		require.NotContains(t, DefaultMediaModels(PlatformVolcengineArk), model)
		req := GatewayGroupRequest{Path: "/v1/videos/generations", Model: model}
		require.Equal(t, []string{PlatformDashScope}, gatewayPreferredPlatforms(req))
		resolved, _, err := s.ResolveGatewayGroup(context.Background(), routingTestKey(), req)
		require.NoError(t, err)
		require.Equal(t, workspace.Group.ID, *resolved.GroupID)
		platform, err := gatewayModelPlatform(context.Background(), &Group{Platform: PlatformAll}, mixed, model, nil)
		require.NoError(t, err)
		require.Equal(t, PlatformDashScope, platform)
	}
	require.False(t, IsHappyWanModel("happywan-preview"))
	for _, base := range []string{"", "https://dashscope.aliyuncs.com", "https://dashscope-intl.aliyuncs.com", "https://cn-beijing.maas.aliyuncs.com", happyWanWorkspace + "/compatible-mode/v1", "https://token-plan.cn-beijing.maas.aliyuncs.com"} {
		account := &Account{Platform: PlatformDashScope, Credentials: map[string]any{"base_url": base, "model_mapping": map[string]any{"movie": "happywan", "speech": "qwen3-asr-flash"}}}
		require.False(t, account.IsModelSupported("movie"), base)
		require.True(t, account.IsModelSupported("speech"), base)
		require.Equal(t, []string{"speech"}, gatewayAccountModelIDs(account))
	}
	mixed[1].Credentials = map[string]any{"base_url": happyWanWorkspace, "model_mapping": map[string]any{"movie": "happywan-prime"}}
	platform, err := gatewayModelPlatform(context.Background(), &Group{Platform: PlatformAll}, mixed, "movie", nil)
	require.NoError(t, err)
	require.Equal(t, PlatformDashScope, platform)
}

func TestHappyWanMappedCreateAndSettleActualOutput(t *testing.T) {
	ctx := context.Background()
	billing, prices, ledger, usage, meta, account := mediaBillingFixture()
	prices.price = &ChannelModelPricing{BillingMode: BillingModeVideo, Intervals: []PricingInterval{{TierLabel: "4K", PerRequestPrice: mediaPricePtr(0.4)}}}
	prices.mapping.MappedModel = "channel-video"
	account.Credentials = map[string]any{"base_url": happyWanWorkspace, "api_key": "test-key", "model_mapping": map[string]any{"channel-video": "happywan-prime"}}
	req := VideoGenerationRequest{Model: "movie", Prompt: "change the sky", ReferenceTaskType: "edit", Duration: -1,
		Resolution: "4k", DynamicRange: "hdr", Media: []VideoGenerationMedia{{Type: "reference_video", URL: "https://example.com/sky.mp4"}}}
	meta.RequestJSON, _ = json.Marshal(req)
	upstream := &mediaGenerationHTTPUpstreamRecorder{resp: jsonResponse(http.StatusOK, `{"output":{"task_id":"happy-task","task_status":"PENDING"}}`)}
	repo := newMediaGenerationJobRepoStub()
	svc := NewMediaGenerationService(nil, repo, usage, upstream, &config.Config{}, billing)
	job, err := svc.CreateVideoJob(ctx, meta, account, req)
	require.NoError(t, err)
	require.Equal(t, "movie", job.Model)
	require.Equal(t, "4K", job.VideoResolution)
	require.Equal(t, happyWanWorkspace+"/api/v1/services/aigc/video-generation/video-synthesis", upstream.lastReq.URL.String())
	require.Equal(t, "Bearer test-key", upstream.lastReq.Header.Get("Authorization"))
	require.Equal(t, "enable", upstream.lastReq.Header.Get("X-DashScope-Async"))
	require.Equal(t, "happywan-prime", gjson.GetBytes(upstream.lastBody, "model").String())
	require.Equal(t, "edit", gjson.GetBytes(upstream.lastBody, "parameters.reference_task_type").String())
	require.Equal(t, "hdr", gjson.GetBytes(upstream.lastBody, "parameters.dynamic_range").String())

	*prices.price.Intervals[0].PerRequestPrice = 99
	upstream.respBody = []byte(`{"output":{"task_status":"SUCCEEDED","video_url":"https://example.com/out.mp4","output_format":"mp4"},"usage":{"input_video_duration":6,"duration":11.875,"output_video_duration":5.875,"SR":2160,"video_count":1}}`)
	job, err = svc.RefreshVideoJob(ctx, job, account)
	require.NoError(t, err)
	require.Equal(t, http.MethodGet, upstream.lastReq.Method)
	require.Equal(t, happyWanWorkspace+"/api/v1/tasks/happy-task", upstream.lastReq.URL.String())
	require.Equal(t, "https://example.com/out.mp4", job.ResultURL)
	require.Equal(t, "4K", job.VideoResolution)
	require.Equal(t, "4K", *usage.logs[job.PublicID].BillingTier)
	require.Equal(t, 5875, *usage.logs[job.PublicID].DurationMs)
	require.InDelta(t, 2.35, ledger.commands[job.PublicID].TotalCost, 1e-10)
	meters, err := mediaBillingMeters(job)
	require.NoError(t, err)
	require.Equal(t, bc.Decimal("5.875"), meters["video_seconds"])
	_, err = svc.RefreshVideoJob(ctx, job, nil)
	require.NoError(t, err)
	require.Equal(t, 1, ledger.applied)

	// Some responses omit the upstream model. Keep the frozen mapping and
	// refuse to count total input + output seconds as generated seconds.
	job.UpstreamResponseJSON = []byte(`{"usage":{"duration":11.875,"SR":2160}}`)
	_, _, err = mediaBillableUnits(job, job.Kind)
	require.ErrorIs(t, err, ErrMediaUsageIncomplete)
	_, err = mediaBillingMeters(job)
	require.ErrorIs(t, err, ErrMediaUsageIncomplete)
}

func TestHappyWanDefaultsAndAutomaticDurationBounds(t *testing.T) {
	for _, tc := range []struct {
		name, body, tier, bound string
		submitted               int64
	}{
		{"local", `{"model":"happywan","prompt":"draw"}`, "1080P", "", 0},
		{"central", `{"model":"happywan-prime-us","prompt":"draw"}`, "720P", "5", 5},
		{"automatic", `{"model":"happywan-prime","prompt":"draw","duration":-1,"resolution":"4k"}`, "4K", "45", -1},
		{"edit", `{"model":"happywan","media":[{"type":"reference_video","url":"https://example.com/video.mov"}],"reference_task_type":"edit"}`, "720P", "45", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			var req VideoGenerationRequest
			require.NoError(t, json.Unmarshal([]byte(tc.body), &req))
			if tc.bound != "" {
				q, ok, err := mediaBillingQuoteRequest("/v1/videos/generations", "op", []byte(tc.body))
				require.NoError(t, err)
				require.True(t, ok)
				require.Equal(t, tc.tier, q.ServiceTier)
				require.Equal(t, bc.Decimal(tc.bound), q.MaximumUsage["video_seconds"])
				ctx = bc.WithExecution(ctx, &bc.Execution{Mode: "central"})
			}
			account := &Account{Platform: PlatformDashScope, Credentials: map[string]any{"base_url": happyWanWorkspace}}
			upstream := &mediaGenerationHTTPUpstreamRecorder{resp: jsonResponse(http.StatusOK, `{"output":{"task_id":"id","task_status":"PENDING"}}`)}
			svc := NewMediaGenerationService(nil, newMediaGenerationJobRepoStub(), nil, upstream, &config.Config{RunMode: config.RunModeSimple}, nil)
			_, err := svc.CreateVideoJob(ctx, MediaRequestMeta{}, account, req)
			require.NoError(t, err)
			require.Equal(t, tc.tier, gjson.GetBytes(upstream.lastBody, "parameters.resolution").String())
			require.Equal(t, tc.submitted, gjson.GetBytes(upstream.lastBody, "parameters.duration").Int())
		})
	}
}

func TestHappyWanInvalidMappingNeverSubmitsOrPersists(t *testing.T) {
	repo := newMediaGenerationJobRepoStub()
	upstream := &mediaGenerationHTTPUpstreamRecorder{}
	svc := NewMediaGenerationService(nil, repo, nil, upstream, &config.Config{RunMode: config.RunModeSimple}, nil)
	account := &Account{Platform: PlatformDashScope, Credentials: map[string]any{"base_url": happyWanWorkspace,
		"model_mapping": map[string]any{"movie": "happywan", "doubao-seedance-2-0-260128": "happywan-prime", "happywan": "wan3.0-video"}}}
	ctx := bc.WithExecution(context.Background(), &bc.Execution{Mode: "central"})
	for _, req := range []VideoGenerationRequest{
		{Model: "movie", Prompt: "draw", Resolution: "4K"},
		{Model: "doubao-seedance-2-0-260128", Prompt: "draw", Duration: -1},
		{Model: "happywan", Prompt: "draw", Duration: -1},
	} {
		_, err := svc.CreateVideoJob(ctx, MediaRequestMeta{}, account, req)
		var invalid *InvalidMediaRequestError
		require.ErrorAs(t, err, &invalid)
	}
	require.Empty(t, repo.created)
	require.Nil(t, upstream.lastReq)
}

func TestHappyWanInvalidDurationRejectedBeforeCreditReservation(t *testing.T) {
	for _, body := range []string{`{"model":"happywan","duration":1}`, `{"model":"happywan-prime","duration":46}`} {
		_, _, err := mediaBillingQuoteRequest("/v1/videos/generations", "op", []byte(body))
		var invalid *BillingRequestError
		require.ErrorAs(t, err, &invalid)
		require.Equal(t, BillingRequestInvalid, invalid.Code)
	}
}

func TestQianwenRegionalVideoModels(t *testing.T) {
	for _, root := range []string{"https://cn-beijing.maas.qianwenaiapi.com", "https://maas.qianwenaiapi.com/api/v1"} {
		account := &Account{Platform: PlatformDashScope, Type: AccountTypeAPIKey, Credentials: map[string]any{"base_url": root}}
		ids := gatewayAccountModelIDs(account)
		for _, model := range []string{"qwen4-max", "qwen-image-3.0", "wan3.0-video", "happywan"} {
			require.Contains(t, ids, model)
		}
	}
	for _, root := range []string{"https://token-plan.maas.qianwenaiapi.com", "https://cn-beijing.maas.qianwenaiapi.com/compatible-mode/v1", "http://cn-beijing.maas.qianwenaiapi.com", "https://cn-beijing.maas.qianwenaiapi.com:8443"} {
		require.False(t, supportsHappyWanEndpoint(&Account{Platform: PlatformDashScope, Credentials: map[string]any{"base_url": root}}), root)
	}
}
