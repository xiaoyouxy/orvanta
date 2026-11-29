package staticiphttp

import (
	"context"
	"strings"

	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/platform/http/ginutil"
	"github.com/dujiao-next/internal/platform/http/response"
	"github.com/gin-gonic/gin"
)

// UserService 定义用户中心静态 IP HTTP 处理器依赖的窄应用接口。
type UserService interface {
	ListUserInstances(userID uint, filter staticipcontract.InstanceListFilter) ([]domain.UserInstanceView, int64, error)
	SummarizeUserInstances(userID uint) (staticipcontract.UserInstanceSummary, error)
	GetUserInstance(userID, instanceID uint) (*domain.UserInstanceView, error)
	SyncUserInstance(ctx context.Context, userID, instanceID uint) (*domain.UserInstanceView, error)
	ResetUserInstancePassword(ctx context.Context, userID, instanceID uint) (*domain.UserInstanceView, error)
	CreateRenewOrder(ctx context.Context, input staticipcontract.CreateRenewOrderInput) (*domain.RenewOrderView, error)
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

// GetMySummary 返回当前会员名下静态 IP 实例的全量状态汇总计数。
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
	InstanceIDs []uint `json:"instance_ids" binding:"required,min=1"`
	RenewPlanID uint   `json:"renew_plan_id" binding:"required"`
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
	view, err := h.service.CreateRenewOrder(c.Request.Context(), staticipcontract.CreateRenewOrderInput{
		UserID:      userID,
		InstanceIDs: req.InstanceIDs,
		RenewPlanID: req.RenewPlanID,
		ClientIP:    c.ClientIP(),
	})
	if err != nil {
		respondStaticIPError(c, err, "error.static_ip_renew_order_create_failed")
		return
	}
	response.Success(c, view)
}
