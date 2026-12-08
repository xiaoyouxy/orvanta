package staticipsupplyhttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/modules/staticipsupply/application"
	"github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

const offerSyncTimeout = 45 * time.Second

// AdminService defines the narrow application contract consumed by admin static IP supply endpoints.
type AdminService interface {
	ListProductLines() ([]contract.ProductLineAdminView, error)
	GetProductLine(id uint) (*contract.ProductLineAdminView, error)
	CreateProductLine(input contract.CreateProductLineInput) (*contract.ProductLineAdminView, error)
	UpdateProductLine(input contract.UpdateProductLineInput) (*contract.ProductLineAdminView, error)
	GetHotCountries() ([]string, error)
	SaveHotCountries(countries []string) ([]string, error)
	ListCatalogCountries() []contract.CatalogCountryOption
	ListRoutes(filter contract.RouteListFilter) ([]contract.RouteAdminView, int64, error)
	UpsertRoute(input contract.UpsertRouteInput) (*domain.SKURoute, error)
	UpdateRoute(input contract.UpdateRouteInput) (*domain.SKURoute, error)
	ResetRouteCircuit(routeID uint) (*domain.SKURoute, error)
	SyncOffers(ctx context.Context, input contract.SyncOffersInput) (*contract.SyncOffersResult, error)
	PreviewReprice(input application.RepriceInput) (*application.RepricePreviewResult, error)
	ApplyReprice(input application.RepriceInput) (*application.RepriceApplyResult, error)
	ListSupplyRenewPlans(filter contract.SupplyRenewPlanListFilter) ([]contract.SupplyRenewPlanAdminView, int64, error)
	CreateSupplyRenewPlan(input contract.CreateSupplyRenewPlanInput) (*contract.SupplyRenewPlanAdminView, error)
	UpdateSupplyRenewPlan(input contract.UpdateSupplyRenewPlanInput) (*contract.SupplyRenewPlanAdminView, error)
}

// AdminHandler serves admin static IP product line, hot-country, route, and offer sync endpoints.
type AdminHandler struct {
	service AdminService
}

// NewAdminHandler creates an admin static IP supply HTTP handler.
func NewAdminHandler(service AdminService) *AdminHandler {
	if service == nil {
		panic("staticipsupply admin handler: service is nil")
	}
	return &AdminHandler{service: service}
}

func (h *AdminHandler) ListProductLines(c *gin.Context) {
	items, err := h.service.ListProductLines()
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_fetch_failed")
		return
	}
	response.Success(c, items)
}

func (h *AdminHandler) GetProductLine(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	line, err := h.service.GetProductLine(id)
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_line_not_found")
		return
	}
	response.Success(c, line)
}

type createProductLineRequest struct {
	Code                 string          `json:"code"`
	ProxyCategory        string          `json:"proxy_category"`
	Name                 jsonmap.JSON    `json:"name"`
	Description          jsonmap.JSON    `json:"description"`
	CapabilityContract   jsonmap.JSON    `json:"capability_contract"`
	Status               string          `json:"status"`
	SortOrder            int             `json:"sort_order"`
	CategoryID           uint            `json:"category_id"`
	AffiliateRatePercent json.RawMessage `json:"affiliate_rate_percent"`
}

type updateProductLineRequest struct {
	ID                   uint            `json:"id"`
	ProxyCategory        *string         `json:"proxy_category,omitempty"`
	Name                 jsonmap.JSON    `json:"name,omitempty"`
	Description          jsonmap.JSON    `json:"description,omitempty"`
	CapabilityContract   jsonmap.JSON    `json:"capability_contract,omitempty"`
	Status               *string         `json:"status,omitempty"`
	SortOrder            *int            `json:"sort_order,omitempty"`
	AffiliateRatePercent json.RawMessage `json:"affiliate_rate_percent"`
}

func parseOptionalRate(raw json.RawMessage) (*money.Amount, bool, error) {
	if len(raw) == 0 {
		return nil, false, nil
	}
	if strings.TrimSpace(string(raw)) == "null" {
		return nil, true, nil
	}
	var parsed decimal.Decimal
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, false, fmt.Errorf("%w: invalid affiliate_rate_percent", contract.ErrInvalidInput)
	}
	if parsed.LessThan(decimal.Zero) || parsed.GreaterThan(decimal.NewFromInt(100)) {
		return nil, false, fmt.Errorf("%w: affiliate_rate_percent must be between 0 and 100", contract.ErrInvalidInput)
	}
	amount := money.FromDecimal(parsed)
	return &amount, true, nil
}

func (h *AdminHandler) CreateProductLine(c *gin.Context) {
	var req createProductLineRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	rate, rateSet, err := parseOptionalRate(req.AffiliateRatePercent)
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_line_save_failed")
		return
	}
	line, err := h.service.CreateProductLine(contract.CreateProductLineInput{
		Code:                    req.Code,
		ProxyCategory:           req.ProxyCategory,
		Name:                    req.Name,
		Description:             req.Description,
		CapabilityContract:      req.CapabilityContract,
		Status:                  req.Status,
		SortOrder:               req.SortOrder,
		CategoryID:              req.CategoryID,
		AffiliateRatePercent:    rate,
		AffiliateRatePercentSet: rateSet,
	})
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_line_save_failed")
		return
	}
	response.Success(c, line)
}

func (h *AdminHandler) UpdateProductLine(c *gin.Context) {
	var req updateProductLineRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	rate, rateSet, err := parseOptionalRate(req.AffiliateRatePercent)
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_line_save_failed")
		return
	}
	id := req.ID
	if rawID := strings.TrimSpace(c.Param("id")); rawID != "" {
		parsedID, err := ginutil.ParseParamUint(c, "id")
		if err != nil {
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
			return
		}
		id = parsedID
	}
	line, err := h.service.UpdateProductLine(contract.UpdateProductLineInput{
		ID:                      id,
		ProxyCategory:           req.ProxyCategory,
		Name:                    req.Name,
		Description:             req.Description,
		CapabilityContract:      req.CapabilityContract,
		Status:                  req.Status,
		SortOrder:               req.SortOrder,
		AffiliateRatePercent:    rate,
		AffiliateRatePercentSet: rateSet,
	})
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_line_save_failed")
		return
	}
	response.Success(c, line)
}

func (h *AdminHandler) GetHotCountries(c *gin.Context) {
	countries, err := h.service.GetHotCountries()
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_fetch_failed")
		return
	}
	response.Success(c, contract.HotCountriesConfig{
		Countries:        countries,
		CatalogCountries: h.service.ListCatalogCountries(),
	})
}

func (h *AdminHandler) SaveHotCountries(c *gin.Context) {
	var req contract.HotCountriesConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	saved, err := h.service.SaveHotCountries(req.Countries)
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_hot_countries_save_failed")
		return
	}
	response.Success(c, contract.HotCountriesConfig{
		Countries:        saved,
		CatalogCountries: h.service.ListCatalogCountries(),
	})
}

func (h *AdminHandler) ListRoutes(c *gin.Context) {
	page, pageSize := ginutil.ParsePagination(c)
	productLineID, ok := parseOptionalQueryUint(c, "product_line_id")
	if !ok {
		return
	}
	localSKUID, ok := parseOptionalQueryUint(c, "local_sku_id")
	if !ok {
		return
	}
	connectionID, ok := parseOptionalQueryUint(c, "connection_id")
	if !ok {
		return
	}
	items, total, err := h.service.ListRoutes(contract.RouteListFilter{
		ProductLineID: productLineID,
		LocalSKUID:    localSKUID,
		ConnectionID:  connectionID,
		RouteStatus:   strings.TrimSpace(c.Query("route_status")),
		CountryCode:   strings.TrimSpace(c.Query("country_code")),
		Page:          page,
		PageSize:      pageSize,
	})
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_fetch_failed")
		return
	}
	response.SuccessWithPage(c, items, response.BuildPagination(page, pageSize, total))
}

func (h *AdminHandler) UpsertRoute(c *gin.Context) {
	var req contract.UpsertRouteInput
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	route, err := h.service.UpsertRoute(req)
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_route_save_failed")
		return
	}
	response.Success(c, route)
}

func (h *AdminHandler) UpdateRoute(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	var req contract.UpdateRouteInput
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	req.ID = id
	route, err := h.service.UpdateRoute(req)
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_route_save_failed")
		return
	}
	response.Success(c, route)
}

func (h *AdminHandler) ResetRouteCircuit(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	route, err := h.service.ResetRouteCircuit(id)
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_route_save_failed")
		return
	}
	response.Success(c, route)
}

func (h *AdminHandler) SyncOffers(c *gin.Context) {
	var req contract.SyncOffersInput
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), offerSyncTimeout)
	defer cancel()
	result, err := h.service.SyncOffers(ctx, req)
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_offers_sync_failed")
		return
	}
	response.Success(c, result)
}

func (h *AdminHandler) PreviewReprice(c *gin.Context) {
	var req application.RepriceInput
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	result, err := h.service.PreviewReprice(req)
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_fetch_failed")
		return
	}
	response.Success(c, result)
}

func (h *AdminHandler) ApplyReprice(c *gin.Context) {
	var req application.RepriceInput
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	result, err := h.service.ApplyReprice(req)
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_route_save_failed")
		return
	}
	response.Success(c, result)
}

func (h *AdminHandler) ListRenewPlans(c *gin.Context) {
	page, pageSize := ginutil.ParsePagination(c)
	connectionID, ok := parseOptionalQueryUint(c, "connection_id")
	if !ok {
		return
	}
	productLineID, ok := parseOptionalQueryUint(c, "product_line_id")
	if !ok {
		return
	}
	isActive, ok := parseOptionalQueryBool(c, "is_active")
	if !ok {
		return
	}
	autoPricing, ok := parseOptionalQueryBool(c, "auto_pricing")
	if !ok {
		return
	}
	items, total, err := h.service.ListSupplyRenewPlans(contract.SupplyRenewPlanListFilter{
		ConnectionID:  connectionID,
		ProductLineID: productLineID,
		SpecKey:       strings.TrimSpace(c.Query("spec_key")),
		CountryCode:   strings.TrimSpace(c.Query("country_code")),
		IsActive:      isActive,
		AutoPricing:   autoPricing,
		Page:          page,
		PageSize:      pageSize,
	})
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_renew_plan_fetch_failed")
		return
	}
	response.SuccessWithPage(c, items, response.BuildPagination(page, pageSize, total))
}

func (h *AdminHandler) CreateRenewPlan(c *gin.Context) {
	var req contract.CreateSupplyRenewPlanInput
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	plan, err := h.service.CreateSupplyRenewPlan(req)
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_renew_plan_save_failed")
		return
	}
	response.Success(c, plan)
}

func (h *AdminHandler) UpdateRenewPlan(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	var req contract.UpdateSupplyRenewPlanInput
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	req.ID = id
	plan, err := h.service.UpdateSupplyRenewPlan(req)
	if err != nil {
		respondSupplyError(c, err, "error.static_ip_renew_plan_save_failed")
		return
	}
	response.Success(c, plan)
}

func parseOptionalQueryBool(c *gin.Context, key string) (*bool, bool) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return nil, true
	}
	parsed, err := strconv.ParseBool(raw)
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return nil, false
	}
	return &parsed, true
}

func parseOptionalQueryUint(c *gin.Context, key string) (uint, bool) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return 0, true
	}
	parsed, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return 0, false
	}
	return uint(parsed), true
}

func respondSupplyError(c *gin.Context, err error, fallbackKey string) {
	switch {
	case errors.Is(err, contract.ErrInvalidInput):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_invalid_input", err)
	case errors.Is(err, contract.ErrProductLineCodeExists):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_line_code_exists", err)
	case errors.Is(err, contract.ErrNotFound):
		ginutil.RespondError(c, response.CodeNotFound, "error.static_ip_not_found", err)
	case errors.Is(err, contract.ErrConnectionNotFound):
		ginutil.RespondError(c, response.CodeNotFound, "error.static_ip_connection_not_found", err)
	case errors.Is(err, contract.ErrConnectionUnsupported):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_connection_unsupported", err)
	case errors.Is(err, contract.ErrConnectionInactive):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_import_connection", err)
	case errors.Is(err, contract.ErrSKUHasNoProductLine):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_sku_mismatch", err)
	case errors.Is(err, contract.ErrProductLineNotAvailable):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_line_unavailable", err)
	default:
		ginutil.RespondError(c, response.CodeInternal, fallbackKey, err)
	}
}
