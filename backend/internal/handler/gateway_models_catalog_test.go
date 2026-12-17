package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	middleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type gatewayModelsCatalogRepoStub struct {
	service.AccountRepository
	accounts  []service.Account
	listCalls int
}

func (s *gatewayModelsCatalogRepoStub) ListSchedulable(context.Context) ([]service.Account, error) {
	s.listCalls++
	return s.accounts, nil
}

func (s *gatewayModelsCatalogRepoStub) ListSchedulableByGroupID(context.Context, int64) ([]service.Account, error) {
	s.listCalls++
	return s.accounts, nil
}

func gatewayModelsCatalogRouter(repo *gatewayModelsCatalogRepoStub, platform string, pricing ...*service.PricingService) *gin.Engine {
	var billing *service.BillingService
	if len(pricing) > 0 {
		billing = service.NewBillingService(nil, pricing[0])
	}
	gw := service.NewGatewayService(
		repo,    // accountRepo
		nil,     // groupRepo
		nil,     // usageLogRepo
		nil,     // usageBillingRepo
		nil,     // userRepo
		nil,     // userSubRepo
		nil,     // userGroupRateRepo
		nil,     // cache
		nil,     // cfg
		nil,     // schedulerSnapshot
		nil,     // concurrencyService
		billing, // billingService
		nil,     // rateLimitService
		nil,     // billingCacheService
		nil,     // identityService
		nil,     // httpUpstream
		nil,     // deferredService
		nil,     // claudeTokenProvider
		nil,     // sessionLimitCache
		nil,     // rpmCache
		nil,     // digestStore
		nil,     // settingService
		nil,     // tlsFPProfileService
		nil,     // channelService
		nil,     // resolver
		nil,     // balanceNotifyService
	)
	h := &GatewayHandler{gatewayService: gw}
	router := gin.New()
	router.GET("/v1/models", func(c *gin.Context) {
		c.Set(string(middleware.ContextKeyAPIKey), &service.APIKey{
			ID: 1, Group: &service.Group{ID: 10, Platform: platform},
		})
		h.Models(c)
	})
	return router
}

func TestGatewayModelsCatalog_OAuthPreservesOpenAIMetadata(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &gatewayModelsCatalogRepoStub{accounts: []service.Account{{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth}}}
	router := gatewayModelsCatalogRouter(repo, service.PlatformOpenAI)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	require.Equal(t, http.StatusOK, w.Code)
	var response struct {
		Object string         `json:"object"`
		Data   []openai.Model `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.Equal(t, "list", response.Object)
	byID := make(map[string]openai.Model, len(response.Data))
	for _, model := range response.Data {
		byID[model.ID] = model
		require.Equal(t, "model", model.Object)
		require.Equal(t, "openai", model.OwnedBy)
		switch model.ID {
		case "gpt-6.3-astra", "gpt-6.2-astra", "gpt-6.2-sol", "gpt-image-2.6-sunburst", "gpt-image-2.6-flare":
			// Preserve the catalogue's unknown timestamp instead of inventing one.
			require.Zero(t, model.Created)
		default:
			require.Positive(t, model.Created)
		}
	}
	require.NotContains(t, byID, "gpt-5.4")
	require.NotContains(t, byID, "gpt-5.4-mini")
	for _, model := range openai.ModelsForAccount(true) {
		require.Equal(t, model, byID[model.ID])
	}
}

func TestGatewayModelCatalogGPT63AndHappyWan(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &gatewayModelsCatalogRepoStub{accounts: []service.Account{{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey}}}
	models := readGatewayModelTokenCatalog(t, gatewayModelsCatalogRouter(repo, service.PlatformOpenAI))
	require.EqualValues(t, 922000, models["gpt-6.3-astra"]["max_input_tokens"])
	require.EqualValues(t, 128000, models["gpt-6.3-astra"]["max_output_tokens"])
	require.EqualValues(t, 1050000, models["gpt-6.3-astra"]["context_window"])
	require.NotContains(t, models, "happywan")

	repo.accounts = []service.Account{{ID: 2, Platform: service.PlatformDashScope, Type: service.AccountTypeAPIKey,
		Credentials: map[string]any{"base_url": "https://workspace.cn-beijing.maas.aliyuncs.com"}}}
	models = readGatewayModelTokenCatalog(t, gatewayModelsCatalogRouter(repo, service.PlatformDashScope))
	for _, model := range []string{"happywan", "happywan-prime", "happywan-prime-us"} {
		require.Contains(t, models, model)
		require.NotContains(t, models[model], "max_input_tokens")
		require.NotContains(t, models[model], "context_window")
	}
	require.NotContains(t, models, "gpt-6.3-astra")
}

func TestGatewayModelsCatalog_RetiredWhitelistRemainsEmptyAfterCacheHit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &gatewayModelsCatalogRepoStub{accounts: []service.Account{{
		ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Credentials: map[string]any{"model_mapping": map[string]any{"legacy": "gpt-5.4-mini"}},
	}}}
	router := gatewayModelsCatalogRouter(repo, service.PlatformOpenAI)
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
		require.Equal(t, http.StatusOK, w.Code)
		require.JSONEq(t, `{"object":"list","data":[]}`, w.Body.String())
	}
	require.Equal(t, 1, repo.listCalls)
}

func TestGatewayModelsCatalogSpeechTasksFollowMappingAndDoNotAdvertiseUnsupportedProtocols(t *testing.T) {
	repo := &gatewayModelsCatalogRepoStub{accounts: []service.Account{{ID: 5, Platform: service.PlatformDashScope, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"model_mapping": map[string]any{"listen": "paraformer-realtime-v2", "speak": "qwen3-tts-flash-realtime", "qwen3-asr-flash-realtime": "qwen3-asr-flash-realtime", "new-token-asr": "qwen-audio-3.1-asr-flash-streaming"}}}}}
	router := gatewayModelsCatalogRouter(repo, service.PlatformDashScope)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	require.Equal(t, http.StatusOK, w.Code)
	var response struct {
		Data []struct {
			ID          string   `json:"id"`
			SpeechTasks []string `json:"speech_tasks"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	tasks := map[string][]string{}
	for _, model := range response.Data {
		tasks[model.ID] = model.SpeechTasks
	}
	require.Equal(t, []string{"transcription.streaming"}, tasks["listen"])
	require.Equal(t, []string{"speech.synthesis"}, tasks["speak"])
	require.NotNil(t, tasks["qwen3-asr-flash-realtime"])
	require.Empty(t, tasks["qwen3-asr-flash-realtime"])
	require.Empty(t, tasks["new-token-asr"])
}

func TestGatewayModelsCatalog_ClaudeDefaultsKeepDisplayMetadata(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repo := &gatewayModelsCatalogRepoStub{accounts: []service.Account{{ID: 1, Platform: service.PlatformAnthropic, Type: service.AccountTypeAPIKey}}}
	router := gatewayModelsCatalogRouter(repo, service.PlatformAnthropic)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	require.Equal(t, http.StatusOK, w.Code)
	var response struct {
		Data []claude.Model `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.ElementsMatch(t, claude.DefaultModels, response.Data)
}
