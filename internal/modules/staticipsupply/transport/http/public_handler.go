package staticipsupplyhttp

import (
	"context"

	"github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

// PublicCatalogService is the narrow use-case interface consumed by storefront static IP catalog handlers.
type PublicCatalogService interface {
	GetPublicCatalog(ctx context.Context, opts contract.CatalogQueryOptions) (*contract.PublicCatalog, error)
}

// OptionalUserResolver extracts an authenticated storefront user and member level without failing anonymous requests.
type OptionalUserResolver func(c *gin.Context) (userID uint, memberLevelID uint)

// PublicHandler serves storefront static IP catalog requests.
type PublicHandler struct {
	service      PublicCatalogService
	userResolver OptionalUserResolver
}

// NewPublicHandler constructs a storefront static IP catalog handler.
func NewPublicHandler(service PublicCatalogService, userResolver OptionalUserResolver) *PublicHandler {
	if service == nil {
		panic("staticipsupply public handler: service is nil")
	}
	return &PublicHandler{
		service:      service,
		userResolver: userResolver,
	}
}

// GetCatalog handles GET /api/v1/public/static-ips/catalog.
func (h *PublicHandler) GetCatalog(c *gin.Context) {
	var opts contract.CatalogQueryOptions
	if h.userResolver != nil {
		opts.UserID, opts.MemberLevelID = h.userResolver(c)
	}
	catalog, err := h.service.GetPublicCatalog(c.Request.Context(), opts)
	if err != nil {
		ginutil.RespondError(c, response.CodeInternal, "error.static_ip_public_catalog_fetch_failed", err)
		return
	}
	response.Success(c, catalog)
}
