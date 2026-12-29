package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	servermiddleware "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func newGatewayRoutesTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()

	RegisterGatewayRoutes(
		router,
		&handler.Handlers{
			Gateway:         &handler.GatewayHandler{},
			OpenAIGateway:   &handler.OpenAIGatewayHandler{},
			MediaGeneration: &handler.MediaGenerationHandler{},
		},
		servermiddleware.APIKeyAuthMiddleware(func(c *gin.Context) {
			c.Next()
		}),
		nil,
		nil,
		nil,
		nil,
		nil,
		&config.Config{},
	)

	return router
}

func TestGatewayBillingUsageRouteBypassesInvocationAuthenticationAndRouting(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	authCalls := 0
	RegisterGatewayRoutes(router, &handler.Handlers{}, servermiddleware.APIKeyAuthMiddleware(func(c *gin.Context) {
		authCalls++
		c.AbortWithStatus(http.StatusTeapot)
	}), nil, nil, nil, nil, nil, &config.Config{})
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/billing/usage", nil))
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	require.Zero(t, authCalls, "billing reads never enter the supplier admission chain")
}

func TestGatewayWebSearchRoutesBypassModelRoutingAndRequirePrivateKey(t *testing.T) {
	router := gin.New()
	RegisterGatewayRoutes(router, &handler.Handlers{}, servermiddleware.APIKeyAuthMiddleware(func(c *gin.Context) {
		c.AbortWithStatus(http.StatusTeapot)
	}), nil, nil, nil, nil, nil, &config.Config{})
	for _, action := range []string{"dispatch", "complete"} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/billing/web-search/"+action, nil))
		require.Equal(t, http.StatusServiceUnavailable, w.Code)
		require.JSONEq(t, `{"error":"web_search_billing_unavailable"}`, w.Body.String())
	}
}

func TestGatewayRoutesOpenAIResponsesCompactPathIsRegistered(t *testing.T) {
	router := newGatewayRoutesTestRouter()

	for _, path := range []string{"/v1/responses/compact", "/responses/compact"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"gpt-5"}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)
		require.NotEqual(t, http.StatusNotFound, w.Code, "path=%s should hit OpenAI responses handler", path)
	}
}

func TestGatewayRoutesOpenAIImagesGenerationsPathIsRegistered(t *testing.T) {
	router := newGatewayRoutesTestRouter()

	for _, path := range []string{"/v1/images/generations", "/images/generations"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"gpt-image-2","prompt":"draw"}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()

		router.ServeHTTP(w, req)
		require.NotEqual(t, http.StatusNotFound, w.Code, "path=%s should hit OpenAI images handler", path)
	}
}

func TestGatewayRoutesOpenAIImagesEditsRequiresAuthentication(t *testing.T) {
	router := newGatewayRoutesTestRouter()
	for _, path := range []string{"/v1/images/edits", "/images/edits"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"model":"gpt-image-2","prompt":"edit","images":[{"image_url":"https://example.com/image.png"}]}`))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			router.ServeHTTP(w, req)
			require.Equal(t, http.StatusUnauthorized, w.Code)
			require.Contains(t, w.Body.String(), "Invalid API key")
		})
	}
}

func TestGatewayRoutesMediaGenerationPathsAreRegistered(t *testing.T) {
	router := newGatewayRoutesTestRouter()

	tests := []struct {
		method string
		path   string
		body   string
	}{
		{method: http.MethodPost, path: "/v1/audio/transcriptions", body: `{}`},
		{method: http.MethodGet, path: "/v1/audio/transcriptions/stream?model=paraformer-realtime-v2"},
		{method: http.MethodPost, path: "/v1/audio/voices", body: `{}`},
		{method: http.MethodGet, path: "/v1/audio/voices"},
		{method: http.MethodGet, path: "/v1/audio/voices/voice_test"},
		{method: http.MethodDelete, path: "/v1/audio/voices/voice_test"},
		{method: http.MethodPost, path: "/audio/transcriptions", body: `{}`},
		{method: http.MethodGet, path: "/audio/transcriptions/stream?model=paraformer-realtime-v2"},
		{method: http.MethodPost, path: "/audio/voices", body: `{}`},
		{method: http.MethodGet, path: "/audio/voices"},
		{method: http.MethodGet, path: "/audio/voices/voice_test"},
		{method: http.MethodDelete, path: "/audio/voices/voice_test"},
		{method: http.MethodPost, path: "/v1/audio/speech", body: `{"model":"tts-1","input":"hello"}`},
		{method: http.MethodPost, path: "/v1/audio/speech/jobs", body: `{"model":"tts-1","input":"long text"}`},
		{method: http.MethodGet, path: "/v1/audio/speech/jobs/audjob_test"},
		{method: http.MethodPost, path: "/v1/videos/generations", body: `{"model":"happyhorse-1.0-r2v","prompt":"draw"}`},
		{method: http.MethodGet, path: "/v1/videos/generations/vidjob_test"},
		{method: http.MethodPost, path: "/audio/speech", body: `{"model":"tts-1","input":"hello"}`},
		{method: http.MethodGet, path: "/videos/generations/vidjob_test"},
	}

	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()

			router.ServeHTTP(w, req)

			require.NotEqual(t, http.StatusNotFound, w.Code, "path=%s should hit media generation handler", tt.path)
		})
	}
}
