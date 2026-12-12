package contract

import (
	"context"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

// AllowsManualFulfillment reports whether a procurement order status permits
// admin manual fulfillment fallback without racing an in-flight upstream attempt.
func AllowsManualFulfillment(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case constants.ProcurementStatusFailed,
		constants.ProcurementStatusRejected,
		constants.ProcurementStatusFailedDefinitive,
		constants.ProcurementStatusCanceled:
		return true
	default:
		return false
	}
}

type ListFilter struct {
	ID              uint
	ConnectionID    uint
	Status          string
	LocalOrderNo    string
	UpstreamOrderNo string
	CreatedFrom     *time.Time
	CreatedTo       *time.Time
	Page            int
	PageSize        int
}

type Fulfillment struct {
	Type             string
	Status           string
	Payload          string
	DeliveryData     jsonmap.JSON
	DeliveredAt      *time.Time
	UpstreamAmount   string
	UpstreamCurrency string
	SuccessCount     int
	FailedCount      int
}

type UpstreamOrderRef struct {
	OrderID           uint
	OrderNo           string
	DownstreamOrderNo string
}

func (r UpstreamOrderRef) IsEmpty() bool {
	return r.OrderID == 0 && r.OrderNo == ""
}

type UpstreamSKURef struct {
	SKUID uint
	Spec  jsonmap.JSON
}

type OperationSpec struct {
	ConnectionID     uint
	ActionType       string
	TargetSpec       jsonmap.JSON
	ExpectedQuantity int
}

// PurchaseRouteSpec 描述经静态 IP 路由表解析出的新购上游连接与规格参数。
type PurchaseRouteSpec struct {
	RouteID          uint
	LocalProductID   uint
	LocalSKUID       uint
	ProductLineID    uint
	ProductLineCode  string
	ConnectionID     uint
	ProviderOfferKey string
	RenewSpecKey     string
	UpstreamSpec     jsonmap.JSON
}

// AutoRefundInput 描述采购确定性失败触发的幂等钱包退款请求。
type AutoRefundInput struct {
	OrderID     uint
	FailedCount int
	TotalCount  int
	Reference   string
	Remark      string
}

type CreateOrderRequest struct {
	SKUID             uint
	UpstreamSpec      jsonmap.JSON
	ActionType        string
	Quantity          int
	ManualFormData    jsonmap.JSON
	DownstreamOrderNo string
	TraceID           string
	CallbackURL       string
}

type CreateOrderResult struct {
	OK           bool
	OrderID      uint
	OrderNo      string
	Status       string
	Amount       string
	Currency     string
	Fulfillment  *Fulfillment
	ErrorCode    string
	ErrorMessage string
}

type UpstreamOrder struct {
	OrderID        uint
	OrderNo        string
	Status         string
	Amount         string
	RefundedAmount string
	Currency       string
	ExpectedCount  int
	SuccessCount   int
	FailedCount    int
	Fulfillment    *Fulfillment
	RefundRecords  []jsonmap.JSON
}

type UpstreamConnection interface {
	Protocol() string
	CallbackURL() string
	RetryMax() int
	RetryIntervals() string
	AllowNewPurchase() bool
	AllowRenew() bool
	SupportsWebhook() bool
	SupportsUpstreamRefund() bool
	IdempotentOnReqOrderNo() bool
	CreateOrder(ctx context.Context, request CreateOrderRequest) (*CreateOrderResult, error)
	RenewOrder(ctx context.Context, request CreateOrderRequest) (*CreateOrderResult, error)
	ChangeBandwidthOrder(ctx context.Context, request CreateOrderRequest) (*CreateOrderResult, error)
	GetOrder(ctx context.Context, ref UpstreamOrderRef) (*UpstreamOrder, error)
	FindOrderByReqNo(ctx context.Context, actionType string, reqOrderNo string, submittedAt *time.Time, upstreamSpec jsonmap.JSON) (*UpstreamOrder, error)
	CancelOrder(ctx context.Context, ref UpstreamOrderRef) error
}

// UseCase 是支付、HTTP、上游回调与 Worker 共享的正式采购应用契约。
type UseCase interface {
	CreateForOrder(orderID uint) error
	SubmitToUpstream(procurementOrderID uint) error
	PollUpstreamStatus(procurementOrderID uint) error
	SyncAcceptedOrders()
	HandleUpstreamCallback(procurementOrderID uint, upstreamStatus string, fulfillment *Fulfillment) error
	GetByID(id uint) (*procurementdomain.Order, error)
	GetByLocalOrderNo(localOrderNo string) (*procurementdomain.Order, error)
	List(filter ListFilter) ([]procurementdomain.Order, int64, error)
	StatsByStatus(filter ListFilter) (map[string]int64, error)
	FillParentOrderNo(order *procurementdomain.Order)
	RetryManual(id uint) error
	CancelManual(id uint) error
}
