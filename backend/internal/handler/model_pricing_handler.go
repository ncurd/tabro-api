package handler

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type ModelPricingService interface {
	ListAvailablePricing(ctx context.Context, userID int64) (*service.AvailableModelPricingResponse, error)
	ListGatewayPricing(ctx context.Context, key *service.APIKey, models []string) (*service.GatewayModelPricingResponse, error)
}

type ModelPricingHandler struct {
	modelPricingService ModelPricingService
}

func NewModelPricingHandler(modelPricingService ModelPricingService) *ModelPricingHandler {
	return &ModelPricingHandler{modelPricingService: modelPricingService}
}

// GetGatewayPricing is a private read using the same model identity as
// invocation. No user, tenant, group or pricing inputs come from the client.
func (h *ModelPricingHandler) GetGatewayPricing(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	ctx := c.Request.Context()
	key, ok := middleware2.GetAPIKeyFromContext(c)
	subject, signedIn := middleware2.GetAuthSubjectFromContext(c)
	oidcSubject, _ := ctx.Value(ctxkey.OIDCSubject).(string)
	if !ok || key == nil || !signedIn || subject.UserID <= 0 || subject.UserID != key.UserID || strings.TrimSpace(oidcSubject) == "" {
		response.Unauthorized(c, "A user model access token is required")
		return
	}
	raw := c.Request.URL.RawQuery
	query, err := url.ParseQuery(raw)
	models := query["model"]
	if err != nil || (raw != "" && (len(query) != 1 || len(models) == 0)) {
		response.BadRequest(c, "Use repeated model parameters or omit the query")
		return
	}
	result, err := h.modelPricingService.ListGatewayPricing(ctx, key, models)
	switch {
	case errors.Is(err, service.ErrAdminModelPolicyInvalid):
		response.BadRequest(c, "Use up to 100 exact model IDs")
	case errors.Is(err, service.ErrGroupNotAllowed):
		response.Forbidden(c, "Model pricing access denied")
	case err != nil || result == nil:
		response.Error(c, http.StatusServiceUnavailable, "Model prices are temporarily unavailable")
	default:
		response.Success(c, result)
	}
}

func (h *ModelPricingHandler) GetAvailable(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}

	result, err := h.modelPricingService.ListAvailablePricing(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	response.Success(c, result)
}
