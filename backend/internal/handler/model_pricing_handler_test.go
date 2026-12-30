package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type modelPricingHandlerServiceStub struct {
	gotUserID int64
	resp      *service.AvailableModelPricingResponse
	models    []string
	key       *service.APIKey
	err       error
}

func (s *modelPricingHandlerServiceStub) ListGatewayPricing(_ context.Context, key *service.APIKey, models []string) (*service.GatewayModelPricingResponse, error) {
	s.key, s.models = key, models
	return &service.GatewayModelPricingResponse{Currency: "credits", Scope: "user", Items: []service.GatewayModelPrice{}}, s.err
}

func TestGatewayModelPricingHandler(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &modelPricingHandlerServiceStub{}
	h := NewModelPricingHandler(stub)
	key := &service.APIKey{UserID: 42}
	get := func(query string, userID int64, oidc string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/v1/model-pricing"+query, nil)
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ctxkey.OIDCSubject, oidc))
		if userID != 0 {
			c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: userID})
			c.Set(string(middleware2.ContextKeyAPIKey), key)
		}
		h.GetGatewayPricing(c)
		require.Equal(t, "private, no-store", rec.Header().Get("Cache-Control"))
		require.Empty(t, rec.Header().Get("ETag"))
		return rec
	}
	require.Equal(t, 401, get("", 0, "").Code)
	require.Equal(t, 401, get("", 42, "").Code)
	require.Equal(t, 401, get("", 41, "someone").Code)
	for _, query := range []string{"?group_id=8", "?model=%ZZ", "?model=hi&user_id=42", "?tenant=other", "?price=0"} {
		require.Equal(t, 400, get(query, 42, "alice").Code)
	}
	require.Nil(t, stub.key)
	res := get("?model=qwen4-max&model=MiniMax%2FMiniMax-M4", 42, "alice")
	require.Equal(t, http.StatusOK, res.Code)
	require.Same(t, key, stub.key)
	require.Equal(t, []string{"qwen4-max", "MiniMax/MiniMax-M4"}, stub.models)
	require.JSONEq(t, `{"code":0,"message":"success","data":{"scope":"user","currency":"credits","total":0,"items":[]}}`, res.Body.String())
	stub.err = service.ErrAdminModelPolicyInvalid
	require.Equal(t, 400, get("?model=", 42, "alice").Code)
	stub.err = errors.New("sensitive data")
	res = get("", 42, "alice")
	require.Equal(t, 503, res.Code)
	require.NotContains(t, res.Body.String(), "sensitive")
}

func (s *modelPricingHandlerServiceStub) ListAvailablePricing(_ context.Context, userID int64) (*service.AvailableModelPricingResponse, error) {
	s.gotUserID = userID
	return s.resp, s.err
}

func TestModelPricingHandlerGetAvailableRequiresAuth(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/model-pricing/available", nil)

	h := NewModelPricingHandler(&modelPricingHandlerServiceStub{})
	h.GetAvailable(c)

	require.Equal(t, http.StatusUnauthorized, rec.Code)
}

func TestModelPricingHandlerGetAvailableReturnsPricing(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/model-pricing/available", nil)
	c.Set(string(middleware2.ContextKeyUser), middleware2.AuthSubject{UserID: 42})

	stub := &modelPricingHandlerServiceStub{
		resp: &service.AvailableModelPricingResponse{
			OIDCBillingEnabled:        true,
			OIDCBillingRateMultiplier: 2.5,
			Groups: []service.AvailableModelPricingGroup{{
				ID:       10,
				Name:     "OpenAI",
				Platform: service.PlatformOpenAI,
				Models: []service.AvailableModelPricingModel{{
					ID:                   "gpt-5.4",
					PricingAvailable:     true,
					BillingMode:          service.BillingModeToken,
					PriceUnit:            "million_tokens",
					InputPricePerMillion: 2.5,
				}},
			}},
		},
	}
	h := NewModelPricingHandler(stub)

	h.GetAvailable(c)

	require.Equal(t, int64(42), stub.gotUserID)
	require.Equal(t, http.StatusOK, rec.Code)
	require.JSONEq(t, `{"code":0,"message":"success","data":{"oidc_billing_enabled":true,"oidc_billing_rate_multiplier":2.5,"groups":[{"id":10,"name":"OpenAI","platform":"openai","rate_multiplier":0,"effective_rate_multiplier":0,"models":[{"id":"gpt-5.4","pricing_available":true,"billing_mode":"token","price_unit":"million_tokens","input_price_per_million":2.5}]}]}}`, rec.Body.String())
}
