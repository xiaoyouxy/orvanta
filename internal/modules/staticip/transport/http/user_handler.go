package staticiphttp

import (
	"context"
	"errors"
	"strings"

	reseller "github.com/dujiao-next/internal/modules/reseller/contract"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/dujiao-next/internal/shared/affiliatekey"
	"github.com/gin-gonic/gin"
)

// UserService 定义用户中心静态 IP HTTP 处理器依赖的窄应用接口。
type UserService interface {
	ListUserInstances(userID uint, filter staticipcontract.InstanceListFilter) ([]domain.UserInstanceView, int64, error)
	SummarizeUserInstances(userID uint) (staticipcontract.UserInstanceSummary, error)
	GetUserInstance(userID, instanceID uint) (*domain.UserInstanceView, error)
	UpdateUserNote(userID, instanceID uint, rawNote string) (*domain.UserInstanceView, error)
	SyncUserInstance(ctx context.Context, userID, instanceID uint) (*domain.UserInstanceView, error)
	ResetUserInstancePassword(ctx context.Context, userID, instanceID uint) (*domain.UserInstanceView, error)
	CreateRenewOrder(ctx context.Context, input staticipcontract.CreateRenewOrderInput) (*domain.RenewOrderView, error)
	QuoteBandwidthChange(userID, instanceID uint, targetMbps int) (*domain.BandwidthChangeQuoteView, error)
	CreateBandwidthChangeOrder(ctx context.Context, input staticipcontract.CreateBandwidthChangeOrderInput) (*staticipcontract.BandwidthChangeOrderView, error)
}

// UserHandler 处理注册会员“我的静态 IP”查询与单实例同步请求。
type UserHandler struct {
	service UserService
}

// NewUserHandler 创建用户中心静态 IP 处理器。
func NewUserHandler(service UserService) *UserHandler {
	if service == nil {
		panic("staticip user handler: service is nil")
	}
	return &UserHandler{service: service}
}

// ListMyInstances 分页查询当前会员名下的静态 IP 实例列表。
func (h *UserHandler) ListMyInstances(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	page, pageSize := ginutil.ParsePagination(c)
	filter := staticipcontract.InstanceListFilter{
		Status:   strings.TrimSpace(c.Query("status")),
		OrderNo:  strings.TrimSpace(c.Query("order_no")),
		ExitIP:   strings.TrimSpace(c.Query("exit_ip")),
		Keyword:  strings.TrimSpace(c.Query("keyword")),
		Page:     page,
		PageSize: pageSize,
	}
	items, total, err := h.service.ListUserInstances(userID, filter)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_fetch_failed")
		return
	}
	response.SuccessWithPage(c, items, response.BuildPagination(page, pageSize, total))
}

func (h *UserHandler) GetMySummary(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	summary, err := h.service.SummarizeUserInstances(userID)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_fetch_failed")
		return
	}
	response.Success(c, summary)
}

// GetMyInstance 查询当前会员单条静态 IP 实例详情。
func (h *UserHandler) GetMyInstance(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	view, err := h.service.GetUserInstance(userID, id)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_fetch_failed")
		return
	}
	response.Success(c, view)
}

type UpdateUserNoteRequest struct {
	UserNote string `json:"user_note"`
}

func (h *UserHandler) UpdateMyInstanceNote(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	var req UpdateUserNoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	view, err := h.service.UpdateUserNote(userID, id, req.UserNote)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_note_update_failed")
		return
	}
	response.Success(c, view)
}

// SyncMyInstance 主动从上游供应商同步当前会员单条静态 IP 实例最新状态。
func (h *UserHandler) SyncMyInstance(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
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

	view, err := h.service.SyncUserInstance(ctx, userID, id)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_sync_failed")
		return
	}
	response.Success(c, view)
}

func (h *UserHandler) ResetMyInstancePassword(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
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

	view, err := h.service.ResetUserInstancePassword(ctx, userID, id)
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_password_reset_failed")
		return
	}
	response.Success(c, view)
}

// CreateRenewOrderRequest 会员发起单个或同连接批量静态 IP 续费下单请求体。
type CreateRenewOrderRequest struct {
	InstanceIDs         []uint `json:"instance_ids" binding:"required,min=1"`
	RenewPlanID         uint   `json:"renew_plan_id" binding:"required"`
	AffiliateCode       string `json:"affiliate_code"`
	AffiliateVisitorKey string `json:"affiliate_visitor_key"`
}

// CreateRenewOrder 为当前注册会员创建静态 IP 续费订单。
func (h *UserHandler) CreateRenewOrder(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	var req CreateRenewOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	tenant := reseller.TenantOrMain(c.Request.Context())
	var (
		resellerID     *uint
		resellerDomain string
	)
	if tenant.IsReseller() {
		resellerID = tenant.ResellerID
		resellerDomain = tenant.Host
		if resellerDomain == "" {
			resellerDomain = tenant.PrimaryDomain
		}
	}
	view, err := h.service.CreateRenewOrder(c.Request.Context(), staticipcontract.CreateRenewOrderInput{
		UserID:              userID,
		InstanceIDs:         req.InstanceIDs,
		RenewPlanID:         req.RenewPlanID,
		ClientIP:            c.ClientIP(),
		ResellerID:          resellerID,
		ResellerDomain:      resellerDomain,
		AffiliateCode:       req.AffiliateCode,
		AffiliateVisitorKey: affiliatekey.SanitizePublicVisitorKey(req.AffiliateVisitorKey),
		SkipAffiliate:       tenant.IsReseller(),
	})
	if err != nil {
		respondUserStaticIPError(c, err, "error.static_ip_renew_order_create_failed")
		return
	}
	response.Success(c, view)
}

type ChangeBandwidthRequest struct {
	TargetMbps          int    `json:"target_mbps" binding:"required,gt=0"`
	AffiliateCode       string `json:"affiliate_code"`
	AffiliateVisitorKey string `json:"affiliate_visitor_key"`
}

func (h *UserHandler) QuoteMyInstanceBandwidthChange(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	var req ChangeBandwidthRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	quote, err := h.service.QuoteBandwidthChange(userID, id, req.TargetMbps)
	if err != nil {
		respondUserStaticIPError(c, err, "error.static_ip_bandwidth_quote_failed")
		return
	}
	response.Success(c, quote)
}

func (h *UserHandler) CreateMyInstanceBandwidthChangeOrder(c *gin.Context) {
	userID, ok := ginutil.GetUserID(c)
	if !ok {
		return
	}
	id, err := ginutil.ParseParamUint(c, "id")
	if err != nil {
		ginutil.RespondError(c, response.CodeBadRequest, "error.bad_request", err)
		return
	}
	var req ChangeBandwidthRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		ginutil.RespondBindError(c, err)
		return
	}
	view, err := h.service.CreateBandwidthChangeOrder(c.Request.Context(), staticipcontract.CreateBandwidthChangeOrderInput{
		UserID:              userID,
		InstanceID:          id,
		TargetMbps:          req.TargetMbps,
		ClientIP:            c.ClientIP(),
		AffiliateCode:       req.AffiliateCode,
		AffiliateVisitorKey: affiliatekey.SanitizePublicVisitorKey(req.AffiliateVisitorKey),
		SkipAffiliate:       reseller.TenantOrMain(c.Request.Context()).IsReseller(),
	})
	if err != nil {
		respondUserStaticIPError(c, err, "error.static_ip_bandwidth_order_create_failed")
		return
	}
	response.Success(c, view)
}

func respondUserStaticIPError(c *gin.Context, err error, fallbackKey string) {
	switch {
	case errors.Is(err, staticipcontract.ErrInstanceOperationPending):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_operation_pending", nil)
	case errors.Is(err, staticipcontract.ErrBandwidthChangeUnsupported):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_bandwidth_change_unsupported", nil)
	case errors.Is(err, staticipcontract.ErrBandwidthChangeNotAllowed):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_bandwidth_change_not_allowed", nil)
	case errors.Is(err, staticipcontract.ErrBandwidthStepNotConfigured):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_bandwidth_step_not_configured", nil)
	case errors.Is(err, staticipcontract.ErrBandwidthTargetInvalid):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_bandwidth_target_invalid", nil)
	case errors.Is(err, staticipcontract.ErrBandwidthTargetPlanMissing):
		ginutil.RespondError(c, response.CodeBadRequest, "error.static_ip_bandwidth_target_plan_missing", nil)
	default:
		respondStaticIPError(c, err, fallbackKey)
	}
}
