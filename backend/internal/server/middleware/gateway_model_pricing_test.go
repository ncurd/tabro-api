package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGatewayModelPricingRequiresUserOAuthAndUsesCatalogScope(t *testing.T) {
	fixture := newGatewayMiddlewareOAuthFixture(t)
	fixture.cfg.Gateway.ResourceServer.TokenExchange.RequireActor = true
	fixture.cfg.Gateway.ResourceServer.TokenExchange.AllowedActorClientIDs = gatewayMiddlewareClientID
	fixture.repo.boundKey.GroupScope = service.APIKeyGroupScopePublic
	groups := &requestRoutingGroupsStub{candidates: []service.GatewayRoutingCandidate{
		{Group: &service.Group{ID: 8, Platform: service.PlatformAll, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard}},
		{Group: &service.Group{ID: 5, Platform: service.PlatformOpenAI, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard}},
		{Group: &service.Group{ID: 2, IsExclusive: true, Status: service.StatusActive, SubscriptionType: service.SubscriptionTypeStandard}},
	}}
	keys := service.NewAPIKeyService(fixture.repo, nil, groups, nil, nil, nil, fixture.cfg)
	router := gin.New()
	router.Use(gin.HandlerFunc(NewGatewayAuthMiddleware(keys, nil, nil, fixture.cfg)))
	router.Use(GatewayInvocationIdempotency(AnthropicErrorWriter))
	router.Use(RequireGroupAssignment(nil, AnthropicErrorWriter))
	calls := 0
	router.GET("/v1/model-pricing", func(c *gin.Context) {
		calls++
		ctx := c.Request.Context()
		require.Equal(t, fixture.issuer, ctx.Value(ctxkey.OIDCIssuer))
		require.Equal(t, gatewayMiddlewareSubject, ctx.Value(ctxkey.OIDCSubject))
		require.Nil(t, ctx.Value(ctxkey.GatewayBillingRequestID))
		subject, ok := GetAuthSubjectFromContext(c)
		require.True(t, ok)
		require.Equal(t, fixture.repo.boundKey.UserID, subject.UserID)
		allowed, scoped := service.GatewayModelGroups(ctx)
		require.True(t, scoped)
		require.Len(t, allowed, 2)
		require.Equal(t, int64(5), allowed[0].ID)
		require.Equal(t, int64(8), allowed[1].ID)
		c.Status(http.StatusNoContent)
	})
	get := func(auth string, headers ...string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/model-pricing?model=vendor%2Fmodel&model=other", nil)
		req.Header.Set("Idempotency-Key", "invalid for an invocation")
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		for i := 0; i < len(headers); i += 2 {
			req.Header.Add(headers[i], headers[i+1])
		}
		router.ServeHTTP(w, req)
		require.Contains(t, w.Header().Get("Cache-Control"), "no-store")
		return w
	}
	claims := fixture.claims()
	claims["act"] = map[string]any{"sub": gatewayMiddlewareClientID}
	token := fixture.sign(t, claims)
	for _, credential := range []string{"", "local-api-key", "tbrk_central-key", "tbrk_a.b.c"} {
		require.Equal(t, http.StatusUnauthorized, get(credential).Code)
	}
	require.Equal(t, http.StatusUnauthorized, get("", "X-API-Key", token).Code)
	require.Equal(t, http.StatusUnauthorized, get(token, "X-API-Key", "another-key").Code)
	require.Equal(t, http.StatusUnauthorized, get(token, "Authorization", "Bearer "+token).Code)
	require.Equal(t, http.StatusUnauthorized, get(fixture.sign(t, fixture.claims())).Code)
	for field, value := range map[string]string{"aud": "wrong-audience", "sub": " ", "access_key_id": "key-proof"} {
		invalid := cloneGatewayMiddlewareClaims(claims)
		invalid[field] = value
		require.Equal(t, http.StatusUnauthorized, get(fixture.sign(t, invalid)).Code, field)
	}
	noScope := cloneGatewayMiddlewareClaims(claims)
	noScope["scope"] = "openid models.read"
	w := get(fixture.sign(t, noScope))
	require.Equal(t, http.StatusForbidden, w.Code)
	require.Contains(t, w.Header().Get("WWW-Authenticate"), "llm.invoke")
	require.Equal(t, http.StatusBadRequest, get(token, "Upgrade", "websocket").Code)
	require.Zero(t, fixture.repo.getByKeyCalls)
	require.Zero(t, calls)
	require.Equal(t, http.StatusNoContent, get(token).Code)
	require.Equal(t, 1, calls)
}
