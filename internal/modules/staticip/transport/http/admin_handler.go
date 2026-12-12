package staticiphttp

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/i18n"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/dujiao-next/internal/upstream"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

const providerCallTimeout = 20 * time.Second

// AdminService 定义后台静态 IP HTTP 处理器依赖的窄应用接口。
type AdminService interface {
	ListCatalogPackages(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyPackage, error)
	ListCatalogProducts(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyProduct, error)
	ListCatalogAreas(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyAreaNode, error)
	ListImportOffers(ctx context.Context, connectionID uint) ([]staticipcontract.ImportOffer, error)
	ImportOffers(ctx context.Context, req staticipcontract.ImportRequest) ([]staticipcontract.ImportResult, error)
	BindSKU(ctx context.Context, input staticipcontract.BindSKUInput) (*domain.BindingView, error)
	GetBindingBySKUID(localSKUID uint) (*domain.BindingView, error)
	ListRenewPlans(connectionID, localSKUID uint) ([]domain.RenewPlan, error)
	SaveRenewPlans(ctx context.Context, input staticipcontract.SaveRenewPlansInput) ([]domain.RenewPlan, error)
	ListAdminInstances(filter staticipcontract.InstanceListFilter) ([]domain.AdminInstanceView, int64, error)
	GetAdminInstance(instanceID uint) (*domain.AdminInstanceView, error)
	SyncAdminInstance(ctx context.Context, instanceID uint) (*domain.AdminInstanceView, error)
	ResetAdminInstancePassword(ctx context.Context, adminID, instanceID uint) (*domain.AdminInstanceView, error)
	AdminReleaseInstance(id uint, reason string) (*domain.Instance, error)
	ScanExpiringInstances(ctx context.Context, now time.Time) (*domain.ExpiryScanResult, error)
	ListManualTemplates(activeOnly bool) ([]domain.ManualRenewTemplate, error)
	CreateManualTemplate(input staticipcontract.SaveManualTemplateInput) (*domain.ManualRenewTemplate, error)
	UpdateManualTemplate(id uint, input staticipcontract.SaveManualTemplateInput) (*domain.ManualRenewTemplate, error)
	DeleteManualTemplate(id uint) error
	CreateManualInstance(input staticipcontract.CreateManualInstanceInput) (*domain.AdminInstanceView, error)
	UpdateManualInstance(id uint, input staticipcontract.UpdateManualInstanceInput) (*domain.AdminInstanceView, error)
	BatchImportManualInstances(input staticipcontract.BatchImportManualInstancesInput) (*staticipcontract.BatchImportManualInstancesResult, error)
	AssignManualInstances(input staticipcontract.AssignManualInstancesInput) ([]domain.AdminInstanceView, error)
	ReclaimManualInstance(id uint) (*domain.AdminInstanceView, error)
	ListManualRenewals(filter staticipcontract.ManualRenewalListFilter) ([]staticipcontract.ManualRenewalView, int64, error)
	GetManualRenewal(opID uint) (*staticipcontract.ManualRenewalView, error)
	ConfirmManualRenewal(input staticipcontract.ConfirmManualRenewalInput) (*staticipcontract.ManualRenewalView, error)
	FailManualRenewal(input staticipcontract.FailManualRenewalInput) (*staticipcontract.ManualRenewalView, error)
}

// PoolOrderFulfiller 抽象订单人工发货弹窗从自有静态 IP 库存池分配发货的跨模块工作流。
type PoolOrderFulfiller interface {
	FulfillOrderFromPool(orderID, adminID uint, instanceIDs []uint, note string) (any, error)
}

// AdminHandler 处理后台静态 IP 选品、SKU 绑定、续费方案配置及实例管理请求。
type AdminHandler struct {
	service       AdminService
	poolFulfiller PoolOrderFulfiller
}

// NewAdminHandler 创建后台静态 IP 处理器。
func NewAdminHandler(service AdminService) *AdminHandler {
	if service == nil {
		panic("staticip admin handler: service is nil")
	}
	return &AdminHandler{service: service}
}

// WithPoolFulfiller 绑定订单池分配发货工作流处理器。
func (h *AdminHandler) WithPoolFulfiller(fulfiller PoolOrderFulfiller) *AdminHandler {
	h.poolFulfiller = fulfiller
	return h
}

// ListCatalogPackages 拉取代理供应商时长套餐列表。
func (h *AdminHandler) ListCatalogPackages(c *gin.Context) {
	connID, ok := parseRequiredQueryUint(c, "connection_id")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), providerCallTimeout)
	defer cancel()

	items, err := h.service.ListCatalogPackages(ctx, connID, c.Query("proxy_type"))
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_catalog_fetch_failed")
		return
	}
	if items == nil {
		items = []upstream.StaticProxyPackage{}
	}
	response.Success(c, items)
}

// ListCatalogProducts 拉取代理供应商可售产品与基准价列表。
func (h *AdminHandler) ListCatalogProducts(c *gin.Context) {
	connID, ok := parseRequiredQueryUint(c, "connection_id")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), providerCallTimeout)
	defer cancel()

	items, err := h.service.ListCatalogProducts(ctx, connID, c.Query("proxy_type"))
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_catalog_fetch_failed")
		return
	}
	if items == nil {
		items = []upstream.StaticProxyProduct{}
	}
	response.Success(c, items)
}

// ListCatalogAreas 拉取代理供应商地区层级树。
func (h *AdminHandler) ListCatalogAreas(c *gin.Context) {
	connID, ok := parseRequiredQueryUint(c, "connection_id")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), providerCallTimeout)
	defer cancel()

	items, err := h.service.ListCatalogAreas(ctx, connID, c.Query("proxy_type"))
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_catalog_fetch_failed")
		return
	}
	if items == nil {
		items = []upstream.StaticProxyAreaNode{}
	}
	response.Success(c, items)
}

// GetBinding 查询指定本地 SKU 当前的静态 IP 绑定规格与续费方案。
func (h *AdminHandler) GetBinding(c *gin.Context) {
	skuID, err := ginutil.ParseParamUint(c, "sku_id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	view, err := h.service.GetBindingBySKUID(skuID)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_binding_fetch_failed")
		return
	}
	response.Success(c, view)
}

func (h *AdminHandler) ListImportOffers(c *gin.Context) {
	connectionID, ok := parseRequiredQueryUint(c, "connection_id")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), providerCallTimeout)
	defer cancel()
	offers, err := h.service.ListImportOffers(ctx, connectionID)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_catalog_fetch_failed")
		return
	}
	response.Success(c, offers)
}

func (h *AdminHandler) ImportOffers(c *gin.Context) {
	var req staticipcontract.ImportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 45*time.Second)
	defer cancel()
	results, err := h.service.ImportOffers(ctx, req)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_import_save")
		return
	}
	locale := i18n.ResolveLocale(c)
	for index := range results {
		if results[index].ErrorKey != "" {
			results[index].Message = i18n.T(locale, results[index].ErrorKey)
		}
	}
	response.Success(c, results)
}

// BindSKURequest 后台绑定本地 SKU 至静态 IP 规格请求体。
type BindSKURequest struct {
	ConnectionID         uint                    `json:"connection_id" binding:"required"`
	LocalProductID       uint                    `json:"local_product_id" binding:"required"`
	LocalSKUID           uint                    `json:"local_sku_id" binding:"required"`
	Spec                 domain.Spec             `json:"spec" binding:"required"`
	UpstreamPrice        *decimal.Decimal        `json:"upstream_price,omitempty"`
	LocalPriceAmount     *decimal.Decimal        `json:"local_price_amount,omitempty"`
	LocalCostPriceAmount *decimal.Decimal        `json:"local_cost_price_amount,omitempty"`
	AutoPricing          bool                    `json:"auto_pricing"`
	ReplaceRenewPlans    bool                    `json:"replace_renew_plans"`
	RenewPlans           []domain.RenewPlanInput `json:"renew_plans,omitempty"`
}

// BindSKU 绑定本地 SKU 到静态代理规格并可选配置方案 2A 续费周期价。
func (h *AdminHandler) BindSKU(c *gin.Context) {
	var req BindSKURequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	view, err := h.service.BindSKU(c.Request.Context(), staticipcontract.BindSKUInput{
		ConnectionID:         req.ConnectionID,
		LocalProductID:       req.LocalProductID,
		LocalSKUID:           req.LocalSKUID,
		Spec:                 req.Spec,
		UpstreamPrice:        req.UpstreamPrice,
		LocalPriceAmount:     req.LocalPriceAmount,
		LocalCostPriceAmount: req.LocalCostPriceAmount,
		AutoPricing:          req.AutoPricing,
		ReplaceRenewPlans:    req.ReplaceRenewPlans,
		RenewPlans:           req.RenewPlans,
	})
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_binding_save_failed")
		return
	}
	response.Success(c, view)
}

// ListRenewPlans 查询指定 (connection_id, local_sku_id) 的续费方案列表。
func (h *AdminHandler) ListRenewPlans(c *gin.Context) {
	connID, ok := parseRequiredQueryUint(c, "connection_id")
	if !ok {
		return
	}
	skuID, ok := parseRequiredQueryUint(c, "local_sku_id")
	if !ok {
		return
	}
	plans, err := h.service.ListRenewPlans(connID, skuID)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_fetch_failed")
		return
	}
	response.Success(c, plans)
}

// SaveRenewPlansRequest 独立更新方案 2A 续费周期价请求体。
type SaveRenewPlansRequest struct {
	ConnectionID   uint                    `json:"connection_id" binding:"required"`
	LocalProductID uint                    `json:"local_product_id"`
	LocalSKUID     uint                    `json:"local_sku_id" binding:"required"`
	SpecKey        string                  `json:"spec_key"`
	RenewPlans     []domain.RenewPlanInput `json:"renew_plans"`
}

// SaveRenewPlans 替换指定 (connection_id, local_sku_id) 的方案 2A 续费周期价。
func (h *AdminHandler) SaveRenewPlans(c *gin.Context) {
	var req SaveRenewPlansRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	plans, err := h.service.SaveRenewPlans(c.Request.Context(), staticipcontract.SaveRenewPlansInput{
		ConnectionID:   req.ConnectionID,
		LocalProductID: req.LocalProductID,
		LocalSKUID:     req.LocalSKUID,
		SpecKey:        req.SpecKey,
		RenewPlans:     req.RenewPlans,
	})
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_renew_plan_save_failed")
		return
	}
	response.Success(c, plans)
}

// ListInstances 后台分页查询全部静态 IP 实例。
func (h *AdminHandler) ListInstances(c *gin.Context) {
	h.listInstancesWithSource(c, strings.TrimSpace(c.Query("source_type")))
}

// ListManualInstances 后台分页查询自有静态 IP 实例（含库存池筛选）。
func (h *AdminHandler) ListManualInstances(c *gin.Context) {
	h.listInstancesWithSource(c, constants.StaticIPSourceManual)
}

func (h *AdminHandler) listInstancesWithSource(c *gin.Context, sourceType string) {
	page, pageSize := ginutil.ParsePagination(c)
	filter := staticipcontract.InstanceListFilter{
		SourceType:      sourceType,
		Protocol:        strings.TrimSpace(c.Query("protocol")),
		UserEmail:       strings.TrimSpace(c.Query("user_email")),
		OrderNo:         strings.TrimSpace(c.Query("order_no")),
		UpstreamOrderNo: strings.TrimSpace(c.Query("upstream_order_no")),
		CountryCode:     strings.TrimSpace(c.Query("country_code")),
		Status:          strings.TrimSpace(c.Query("status")),
		ExitIP:          strings.TrimSpace(c.Query("exit_ip")),
		Keyword:         strings.TrimSpace(c.Query("keyword")),
		ExcludeExpired:  strings.EqualFold(strings.TrimSpace(c.Query("exclude_expired")), "true") || strings.TrimSpace(c.Query("exclude_expired")) == "1",
		Page:            page,
		PageSize:        pageSize,
	}
	if raw := strings.TrimSpace(c.Query("manual_template_id")); raw != "" {
		id, err := ginutil.ParseQueryUint(raw, true)
		if err != nil {
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
			return
		}
		filter.ManualTemplateID = id
	}
	if raw := strings.TrimSpace(c.Query("local_product_id")); raw != "" {
		id, err := ginutil.ParseQueryUint(raw, true)
		if err != nil {
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
			return
		}
		filter.LocalProductID = id
	}
	if raw := strings.TrimSpace(c.Query("user_id")); raw != "" {
		id, err := ginutil.ParseQueryUint(raw, true)
		if err != nil {
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
			return
		}
		filter.UserID = id
	}
	if raw := strings.TrimSpace(c.Query("connection_id")); raw != "" {
		id, err := ginutil.ParseQueryUint(raw, true)
		if err != nil {
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
			return
		}
		filter.ConnectionID = id
	}
	if raw := strings.TrimSpace(c.Query("order_id")); raw != "" {
		id, err := ginutil.ParseQueryUint(raw, true)
		if err != nil {
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
			return
		}
		filter.OrderID = id
	}
	if raw := strings.TrimSpace(c.Query("procurement_order_id")); raw != "" {
		id, err := ginutil.ParseQueryUint(raw, true)
		if err != nil {
			ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
			return
		}
		filter.ProcurementOrderID = id
	}

	items, total, err := h.service.ListAdminInstances(filter)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_fetch_failed")
		return
	}
	response.SuccessWithPage(c, items, response.BuildPagination(page, pageSize, total))
}

// GetInstance 后台查询单条静态 IP 实例详情。
func (h *AdminHandler) GetInstance(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	view, err := h.service.GetAdminInstance(id)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_fetch_failed")
		return
	}
	response.Success(c, view)
}

// SyncInstance 后台手动从供应商同步单条静态 IP 实例。
func (h *AdminHandler) SyncInstance(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), providerCallTimeout)
	defer cancel()

	view, err := h.service.SyncAdminInstance(ctx, id)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_sync_failed")
		return
	}
	response.Success(c, view)
}

func (h *AdminHandler) ResetInstancePassword(c *gin.Context) {
	adminID, ok := ginutil.GetAdminID(c)
	if !ok {
		return
	}
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), providerCallTimeout)
	defer cancel()

	view, err := h.service.ResetAdminInstancePassword(ctx, adminID, id)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_password_reset_failed")
		return
	}
	response.Success(c, view)
}

type releaseInstanceRequest struct {
	Reason string `json:"reason"`
}

// ReleaseInstance 管理员手动释放静态 IP 实例。
func (h *AdminHandler) ReleaseInstance(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	var req releaseInstanceRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		ginutil.RespondBindError(c, err)
		return
	}
	inst, err := h.service.AdminReleaseInstance(id, req.Reason)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_release_failed")
		return
	}
	response.Success(c, inst)
}

// TriggerExpiryScan 管理员手动触发静态 IP 到期状态流转与 7d/3d/1d 到期提醒扫描。
func (h *AdminHandler) TriggerExpiryScan(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60*time.Second)
	defer cancel()

	result, err := h.service.ScanExpiringInstances(ctx, time.Now().UTC())
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_expiry_scan_failed")
		return
	}
	response.Success(c, result)
}

// CreateManualInstance 后台单条录入自有静态 IP 实例。
func (h *AdminHandler) CreateManualInstance(c *gin.Context) {
	var req staticipcontract.CreateManualInstanceInput
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	view, err := h.service.CreateManualInstance(req)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_manual_save_failed")
		return
	}
	response.Success(c, view)
}

// UpdateManualInstance 后台编辑自有静态 IP 实例。
func (h *AdminHandler) UpdateManualInstance(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	var req staticipcontract.UpdateManualInstanceInput
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	view, err := h.service.UpdateManualInstance(id, req)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_manual_save_failed")
		return
	}
	response.Success(c, view)
}

// BatchImportManualInstances 后台按行批量导入自有静态 IP 实例（支持预览与逐行回执）。
func (h *AdminHandler) BatchImportManualInstances(c *gin.Context) {
	var req staticipcontract.BatchImportManualInstancesInput
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	res, err := h.service.BatchImportManualInstances(req)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_manual_save_failed")
		return
	}
	locale := i18n.ResolveLocale(c)
	for idx := range res.Items {
		if res.Items[idx].ErrorKey != "" {
			res.Items[idx].Message = i18n.T(locale, res.Items[idx].ErrorKey)
		}
	}
	response.Success(c, res)
}

type assignSingleManualInstanceRequest struct {
	UserID uint `json:"user_id" binding:"required"`
}

// AssignManualInstance 后台将单条库存自有静态 IP 指派给注册会员。
func (h *AdminHandler) AssignManualInstance(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	var req assignSingleManualInstanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	views, err := h.service.AssignManualInstances(staticipcontract.AssignManualInstancesInput{
		InstanceIDs: []uint{id},
		UserID:      req.UserID,
	})
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_manual_assign_failed")
		return
	}
	if len(views) == 0 {
		response.Success(c, nil)
		return
	}
	response.Success(c, views[0])
}

// BatchAssignManualInstances 后台批量将多条库存自有静态 IP 指派给注册会员。
func (h *AdminHandler) BatchAssignManualInstances(c *gin.Context) {
	var req staticipcontract.AssignManualInstancesInput
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	views, err := h.service.AssignManualInstances(req)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_manual_assign_failed")
		return
	}
	response.Success(c, views)
}

// ReclaimManualInstance 后台将无在途续费单的自有静态 IP 回收回库存池。
func (h *AdminHandler) ReclaimManualInstance(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	view, err := h.service.ReclaimManualInstance(id)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_manual_reclaim_failed")
		return
	}
	response.Success(c, view)
}

// ListManualTemplates 后台查询自有静态 IP 续费模板列表。
func (h *AdminHandler) ListManualTemplates(c *gin.Context) {
	activeOnly := strings.EqualFold(strings.TrimSpace(c.Query("active_only")), "true") || strings.TrimSpace(c.Query("active_only")) == "1"
	items, err := h.service.ListManualTemplates(activeOnly)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_manual_template_fetch_failed")
		return
	}
	response.Success(c, items)
}

// CreateManualTemplate 后台新增自有静态 IP 续费模板。
func (h *AdminHandler) CreateManualTemplate(c *gin.Context) {
	var req staticipcontract.SaveManualTemplateInput
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	tpl, err := h.service.CreateManualTemplate(req)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_manual_template_save_failed")
		return
	}
	response.Success(c, tpl)
}

// UpdateManualTemplate 后台更新自有静态 IP 续费模板。
func (h *AdminHandler) UpdateManualTemplate(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	var req staticipcontract.SaveManualTemplateInput
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	tpl, err := h.service.UpdateManualTemplate(id, req)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_manual_template_save_failed")
		return
	}
	response.Success(c, tpl)
}

// DeleteManualTemplate 后台删除未被未释放实例引用的自有静态 IP 续费模板。
func (h *AdminHandler) DeleteManualTemplate(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	if err := h.service.DeleteManualTemplate(id); err != nil {
		respondStaticIPError(c, err, "error.static_ip_manual_template_save_failed")
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

// ListManualRenewals 后台分页查询待人工续费与历史人工续费操作单列表。
func (h *AdminHandler) ListManualRenewals(c *gin.Context) {
	page, pageSize := ginutil.ParsePagination(c)
	filter := staticipcontract.ManualRenewalListFilter{
		Status:   strings.TrimSpace(c.Query("status")),
		OrderNo:  strings.TrimSpace(c.Query("order_no")),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Page:     page,
		PageSize: pageSize,
	}
	if raw := strings.TrimSpace(c.Query("out_of_window")); raw != "" {
		val := strings.EqualFold(raw, "true") || raw == "1"
		filter.OutOfWindow = &val
	}
	items, total, err := h.service.ListManualRenewals(filter)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_fetch_failed")
		return
	}
	response.SuccessWithPage(c, items, response.BuildPagination(page, pageSize, total))
}

// GetManualRenewal 后台查询单笔人工续费待办单详情及建议新到期时间。
func (h *AdminHandler) GetManualRenewal(c *gin.Context) {
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	view, err := h.service.GetManualRenewal(id)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_fetch_failed")
		return
	}
	response.Success(c, view)
}

// ConfirmManualRenewal 后台确认人工续费完成。
func (h *AdminHandler) ConfirmManualRenewal(c *gin.Context) {
	adminID, ok := ginutil.GetAdminID(c)
	if !ok {
		return
	}
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	var req staticipcontract.ConfirmManualRenewalInput
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		ginutil.RespondBindError(c, err)
		return
	}
	req.OperationID = id
	req.AdminID = adminID
	view, err := h.service.ConfirmManualRenewal(req)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_manual_save_failed")
		return
	}
	response.Success(c, view)
}

// FailManualRenewal 后台标记人工续费失败并释放实例占位锁。
func (h *AdminHandler) FailManualRenewal(c *gin.Context) {
	adminID, ok := ginutil.GetAdminID(c)
	if !ok {
		return
	}
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	var req staticipcontract.FailManualRenewalInput
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	req.OperationID = id
	req.AdminID = adminID
	view, err := h.service.FailManualRenewal(req)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_manual_save_failed")
		return
	}
	response.Success(c, view)
}

type fulfillOrderFromManualPoolRequest struct {
	OrderID     uint   `json:"order_id" binding:"required"`
	InstanceIDs []uint `json:"instance_ids" binding:"required,min=1"`
	Note        string `json:"note"`
}

// FulfillOrderFromManualPool 后台在订单人工发货弹窗中从自有静态 IP 池原子分配并交付。
func (h *AdminHandler) FulfillOrderFromManualPool(c *gin.Context) {
	if h.poolFulfiller == nil {
		ginutil.RespondError(c, response.CodeInternal, "error.fulfillment_create_failed", nil)
		return
	}
	adminID, ok := ginutil.GetAdminID(c)
	if !ok {
		return
	}
	var req fulfillOrderFromManualPoolRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	res, err := h.poolFulfiller.FulfillOrderFromPool(req.OrderID, adminID, req.InstanceIDs, req.Note)
	if err != nil {
		respondStaticIPError(c, err, "error.fulfillment_create_failed")
		return
	}
	response.Success(c, res)
}

func parseRequiredQueryUint(c *gin.Context, key string) (uint, bool) {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", nil)
		return 0, false
	}
	val, err := ginutil.ParseQueryUint(raw, true)
	if err != nil || val == 0 {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return 0, false
	}
	return val, true
}

func respondStaticIPError(c *gin.Context, err error, fallbackKey string) {
	switch {
	case errors.Is(err, staticipcontract.ErrNotFound):
		ginutil.RespondError(c, response.CodeNotFound, "error.static_ip_not_found", nil)
	case errors.Is(err, staticipcontract.ErrForbidden):
		ginutil.RespondError(c, response.CodeForbidden, "error.static_ip_forbidden", nil)
	case errors.Is(err, staticipcontract.ErrInvalidInput):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_invalid_input", err)
	case errors.Is(err, staticipcontract.ErrConnectionNotFound):
		ginutil.RespondError(c, response.CodeNotFound, "error.static_ip_connection_not_found", nil)
	case errors.Is(err, staticipcontract.ErrConnectionUnsupported):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_connection_unsupported", nil)
	case errors.Is(err, staticipcontract.ErrImportConnection):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_import_connection", nil)
	case errors.Is(err, staticipcontract.ErrImportCurrency):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_import_currency", nil)
	case errors.Is(err, staticipcontract.ErrProductNotFound):
		ginutil.RespondError(c, response.CodeNotFound, "error.static_ip_product_not_found", nil)
	case errors.Is(err, staticipcontract.ErrSKUNotFound):
		ginutil.RespondError(c, response.CodeNotFound, "error.static_ip_sku_not_found", nil)
	case errors.Is(err, staticipcontract.ErrSKUMismatch):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_sku_mismatch", nil)
	case errors.Is(err, staticipcontract.ErrInvalidRenewPlan):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_renew_plan_invalid", err)
	case errors.Is(err, staticipcontract.ErrRenewNotAllowed):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_renew_not_allowed", nil)
	case errors.Is(err, staticipcontract.ErrRenewCrossConnection):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_renew_cross_connection", nil)
	case errors.Is(err, staticipcontract.ErrRenewBatchLimitExceeded):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_renew_batch_limit_exceeded", nil)
	case errors.Is(err, staticipcontract.ErrInstanceNotRenewable):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_not_renewable", nil)
	case errors.Is(err, staticipcontract.ErrRenewPlanMismatch):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_renew_plan_mismatch", nil)
	case errors.Is(err, staticipcontract.ErrRenewOrderCreateFailed):
		ginutil.RespondError(c, response.CodeInternal, "error.static_ip_renew_order_create_failed", err)
	case errors.Is(err, staticipcontract.ErrPasswordResetUnsupported):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_password_reset_unsupported", nil)
	case errors.Is(err, staticipcontract.ErrPasswordResetNotAllowed):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_password_reset_not_allowed", nil)
	case errors.Is(err, staticipcontract.ErrPasswordResetCooldown):
		ginutil.RespondError(c, response.CodeTooManyRequests, "error.static_ip_password_reset_cooldown", nil)
	case errors.Is(err, staticipcontract.ErrInstanceReleased):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_released", nil)
	case errors.Is(err, staticipcontract.ErrInstanceOperationPending):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_operation_pending", nil)
	case errors.Is(err, staticipcontract.ErrManualTemplateNotFound):
		ginutil.RespondError(c, response.CodeNotFound, "error.static_ip_manual_template_not_found", nil)
	case errors.Is(err, staticipcontract.ErrManualTemplateInUse):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_manual_template_in_use", nil)
	case errors.Is(err, staticipcontract.ErrManualTemplateDisabled):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_manual_template_disabled", nil)
	case errors.Is(err, staticipcontract.ErrManualInstanceNotInStock):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_manual_not_in_stock", nil)
	case errors.Is(err, staticipcontract.ErrManualInstanceDuplicate):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_manual_duplicate", nil)
	case errors.Is(err, staticipcontract.ErrManualInstanceExpired):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_manual_expired", nil)
	case errors.Is(err, staticipcontract.ErrManualRenewBatchMismatch):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_manual_renew_batch_mismatch", nil)
	case errors.Is(err, staticipcontract.ErrManualRenewCutoffPassed):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_manual_renew_cutoff_passed", nil)
	case errors.Is(err, staticipcontract.ErrManualOperationNotPaid):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_manual_operation_not_paid", nil)
	case errors.Is(err, staticipcontract.ErrManualOrderNotMember):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_manual_order_not_member", nil)
	case errors.Is(err, staticipcontract.ErrManualFulfillmentBlocked):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_manual_fulfillment_blocked", nil)
	case errors.Is(err, staticipcontract.ErrManualUserNotFound):
		ginutil.RespondError(c, response.CodeNotFound, "error.static_ip_manual_user_not_found", nil)
	case errors.Is(err, staticipcontract.ErrQueueUnavailable):
		ginutil.RespondError(c, response.CodeInternal, "error.queue_unavailable", nil)
	default:
		ginutil.RespondError(c, response.CodeInternal, fallbackKey, err)
	}
}
