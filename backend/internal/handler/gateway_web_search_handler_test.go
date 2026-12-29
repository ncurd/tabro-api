package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type searchBillerStub struct {
	actor    *service.GatewayOIDCPrincipal
	proof    string
	terminal service.WebSearchCompletion
	err      error
}

func (s *searchBillerStub) DispatchWebSearch(_ context.Context, p *service.GatewayOIDCPrincipal, proof string, r service.WebSearchDispatch) (service.WebSearchReceipt, error) {
	s.actor, s.proof = p, proof
	return service.WebSearchReceipt{OperationID: r.OperationID, OriginAppID: p.ClientID, State: bc.Dispatched, UnitCredits: "0.01"}, s.err
}
func (s *searchBillerStub) CompleteWebSearch(_ context.Context, c service.WebSearchCompletion) (service.WebSearchReceipt, error) {
	s.terminal = c
	return service.WebSearchReceipt{OperationID: c.OperationID, State: bc.SettlementPending, UnitCredits: "0.01"}, s.err
}

func TestGatewayWebSearchPrivateKeyAndBearerAreIndependent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	key := strings.Repeat("x", 32)
	verifier := &billingUsageVerifierStub{principal: &service.GatewayOIDCPrincipal{Subject: "user", ClientID: "agent"}}
	billing := &searchBillerStub{}
	h := &GatewayWebSearchHandler{keyHash: webSearchKeyHash(key), verifier: verifier, billing: billing}
	engine := gin.New()
	engine.POST("/dispatch", h.Dispatch)
	engine.POST("/complete", h.Complete)
	call := func(path, secret, token, body string, extra ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		if secret != "" {
			r.Header.Add("X-Tabro-Search-Key", secret)
		}
		if token != "" {
			r.Header.Add("Authorization", token)
		}
		for _, header := range extra {
			r.Header.Add(header, "other")
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		return w
	}
	const request = `{"operation_id":"op","payload_hash":"digest"}`
	const complete = `{"operation_id":"op","origin_app_id":"agent","success":true,"provider":"tavily"}`
	const bearer = "Bearer model-proof"
	for _, invalid := range []string{"", strings.Repeat("x", 31), strings.Repeat("a", 32) + "\n", strings.Repeat("a", 4097)} {
		h.keyHash = webSearchKeyHash(invalid)
		require.Equal(t, 503, call("/dispatch", key, bearer, request).Code)
	}
	h.keyHash = webSearchKeyHash(key)
	require.Equal(t, 401, call("/complete", "", bearer, complete).Code)
	require.Equal(t, 401, call("/dispatch", key, "", request).Code)
	require.Equal(t, 401, call("/dispatch", key, "Bearer tbrk_opaque", request).Code)
	require.Equal(t, 401, call("/dispatch", "wrong", bearer, request).Code)
	for _, header := range []string{"X-Tabro-Search-Key", "Authorization", "X-API-Key", "X-Goog-API-Key"} {
		require.Equal(t, 401, call("/dispatch", key, bearer, request, header).Code)
	}
	for _, invalid := range []string{request + "{}", `{"actor_user_id":"other"}`, `{"unit_credits":"0"}`, strings.Repeat(" ", 4096) + request} {
		require.Equal(t, 400, call("/dispatch", key, bearer, invalid).Code)
	}
	require.Zero(t, verifier.calls)
	verifier.err = errors.New("secret upstream response")
	require.Equal(t, 401, call("/dispatch", key, bearer, request).Code)
	require.Nil(t, billing.actor)
	verifier.err = nil
	response := call("/dispatch", key, bearer, request)
	require.Equal(t, 200, response.Code)
	require.JSONEq(t, `{"operation_id":"op","origin_app_id":"agent","unit_credits":"0.01","state":"dispatched"}`, response.Body.String())
	require.Same(t, verifier.principal, billing.actor)
	require.Equal(t, "model-proof", billing.proof)
	verifier.err = errors.New("bearer expired")
	response = call("/complete", key, "", complete)
	require.Equal(t, 200, response.Code)
	require.JSONEq(t, `{"operation_id":"op","unit_credits":"0.01","state":"settlement_pending"}`, response.Body.String())
	require.Equal(t, "tavily", billing.terminal.Provider)
	require.Equal(t, 2, verifier.calls)
	for _, tc := range []struct {
		err    error
		status int
	}{
		{bc.ErrConflict, 409}, {&bc.RemoteError{Status: 402}, 402}, {&bc.RemoteError{Status: 502, UnknownOutcome: true}, 503},
		{errors.New("secret upstream response"), 503}, {service.ErrGatewayOIDCScopeDenied, 403}, {service.ErrInvalidWebSearch, 400},
	} {
		billing.err = tc.err
		response = call("/complete", key, "", complete)
		require.Equal(t, tc.status, response.Code)
		require.NotContains(t, response.Body.String(), tc.err.Error())
	}
}
