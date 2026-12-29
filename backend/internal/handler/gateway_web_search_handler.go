package handler

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"

	bc "github.com/Wei-Shaw/sub2api/internal/billingcenter"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type webSearchBiller interface {
	DispatchWebSearch(context.Context, *service.GatewayOIDCPrincipal, string, service.WebSearchDispatch) (service.WebSearchReceipt, error)
	CompleteWebSearch(context.Context, service.WebSearchCompletion) (service.WebSearchReceipt, error)
}

type GatewayWebSearchHandler struct {
	keyHash  *[sha256.Size]byte
	verifier gatewayBillingUsageVerifier
	billing  webSearchBiller
}

func NewGatewayWebSearchHandler(cfg *config.Config, billing *service.GatewayBillingCoordinator) *GatewayWebSearchHandler {
	h := &GatewayWebSearchHandler{verifier: billing.WebSearchResourceServer(cfg), billing: billing}
	key := os.Getenv("TABRO_WEB_SEARCH_BILLING_KEY")
	if cfg != nil && key != cfg.BillingCenter.ClientSecret {
		h.keyHash = webSearchKeyHash(key)
	}
	return h
}

func webSearchKeyHash(key string) *[sha256.Size]byte {
	if len(key) < 32 || len(key) > 4096 || strings.IndexFunc(key, func(r rune) bool { return r < '!' || r > '~' }) != -1 {
		return nil
	}
	digest := sha256.Sum256([]byte(key))
	return &digest
}

// The private service key authorizes the control plane to report outcomes.
// Only a verified model bearer can additionally authorize a new reservation.
func (h *GatewayWebSearchHandler) authorize(c *gin.Context) bool {
	c.Header("Cache-Control", "no-store")
	if h == nil || h.keyHash == nil || h.billing == nil {
		writeWebSearchError(c, service.ErrWebSearchUnavailable)
		return false
	}
	headers := c.Request.Header.Values("X-Tabro-Search-Key")
	digest := sha256.Sum256([]byte(c.GetHeader("X-Tabro-Search-Key")))
	if len(headers) != 1 || subtle.ConstantTimeCompare(h.keyHash[:], digest[:]) != 1 ||
		len(c.Request.Header.Values("X-Api-Key")) != 0 || len(c.Request.Header.Values("X-Goog-Api-Key")) != 0 {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "web_search_unauthorized"})
		return false
	}
	return true
}

func readWebSearchJSON(c *gin.Context, target any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(target) != nil || dec.Decode(new(any)) != io.EOF {
		writeWebSearchError(c, service.ErrInvalidWebSearch)
		return false
	}
	return true
}

func (h *GatewayWebSearchHandler) Dispatch(c *gin.Context) {
	if !h.authorize(c) {
		return
	}
	if h.verifier == nil {
		writeWebSearchError(c, service.ErrWebSearchUnavailable)
		return
	}
	header := c.Request.Header.Values("Authorization")
	parts := strings.Fields(c.GetHeader("Authorization"))
	if len(header) != 1 || len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || strings.HasPrefix(parts[1], "tbrk_") {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_token"})
		return
	}
	var request service.WebSearchDispatch
	if !readWebSearchJSON(c, &request) {
		return
	}
	ctx := c.Request.Context()
	p, err := h.verifier.Verify(ctx, parts[1])
	if err != nil || p == nil {
		if errors.Is(err, service.ErrGatewayOIDCScopeDenied) || errors.Is(err, service.ErrGatewayOIDCUnavailable) {
			writeWebSearchError(c, err)
		} else {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "invalid_token"})
		}
		return
	}
	receipt, err := h.billing.DispatchWebSearch(ctx, p, parts[1], request)
	if err != nil {
		writeWebSearchError(c, err)
		return
	}
	c.JSON(http.StatusOK, receipt)
}

func (h *GatewayWebSearchHandler) Complete(c *gin.Context) {
	if !h.authorize(c) {
		return
	}
	var request service.WebSearchCompletion
	if !readWebSearchJSON(c, &request) {
		return
	}
	receipt, err := h.billing.CompleteWebSearch(c.Request.Context(), request)
	if err != nil {
		writeWebSearchError(c, err)
		return
	}
	c.JSON(http.StatusOK, receipt)
}

func writeWebSearchError(c *gin.Context, err error) {
	status, code := http.StatusServiceUnavailable, "web_search_billing_unavailable"
	var remote *bc.RemoteError
	switch {
	case errors.Is(err, service.ErrInvalidWebSearch):
		status, code = http.StatusBadRequest, "invalid_web_search_request"
	case errors.Is(err, service.ErrGatewayOIDCScopeDenied):
		status, code = http.StatusForbidden, "insufficient_scope"
	case errors.Is(err, bc.ErrConflict), errors.Is(err, bc.ErrNotFound):
		status, code = http.StatusConflict, "web_search_operation_conflict"
	case errors.As(err, &remote) && !remote.UnknownOutcome:
		switch remote.Status {
		case http.StatusPaymentRequired:
			status, code = http.StatusPaymentRequired, "insufficient_credits"
		case http.StatusForbidden:
			status, code = http.StatusForbidden, "web_search_forbidden"
		case http.StatusConflict:
			status, code = http.StatusConflict, "web_search_operation_conflict"
		}
	}
	c.JSON(status, gin.H{"error": code})
}
