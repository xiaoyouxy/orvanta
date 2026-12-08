package orderadapter

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	orderriskcontract "github.com/dujiao-next/internal/modules/orderrisk/contract"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/shared/jsonslice"
	"github.com/dujiao-next/internal/shared/serial"
)

const (
	defaultPaymentExpireMinutes = 15
	minPaymentExpireMinutes     = 1
	maxPaymentExpireMinutes     = 10080
)

// RenewOrderStore 负责在单事务内原子落库订单、订单项与静态 IP 操作单。
type RenewOrderStore interface {
	CreateRenewOrderRecord(order *orderdomain.Order, item *orderdomain.OrderItem, op *domain.Operation) error
}

// ExpireMinutesReader 读取订单付款超时分钟数（事务外调用）。
type ExpireMinutesReader interface {
	GetOrderPaymentExpireMinutes(defaultValue int) (int, error)
}

// TimeoutCancelEnqueuer 负责事务提交后投递订单超时取消任务。
type TimeoutCancelEnqueuer interface {
	EnqueueOrderTimeoutCancel(payload queue.OrderTimeoutCancelPayload, delay time.Duration) error
}

// AffiliateSnapshotResolver 解析订单的推广归因快照（须在开启写事务前调用）。
type AffiliateSnapshotResolver interface {
	ResolveOrderAffiliateSnapshot(userID uint, rawCode, rawVisitorKey, guestEmail string) (*uint, string, error)
}

// UserLevelReader 读取用户当前会员等级 ID（事务外调用），用于限定会员等级的支付渠道校验。
type UserLevelReader interface {
	GetUserMemberLevelID(userID uint) (*uint, error)
}

// Adapter 将续费下单命令适配为标准本地订单 + 操作单写入与超时取消入队。
type Adapter struct {
	store             RenewOrderStore
	expireReader      ExpireMinutesReader
	defaultMinutes    int
	timeoutQueue      TimeoutCancelEnqueuer
	affiliateResolver AffiliateSnapshotResolver
	userLevelReader   UserLevelReader
}

var _ staticipcontract.RenewOrderCreator = (*Adapter)(nil)

// New 创建静态 IP 续费订单创建适配器。
func New(store RenewOrderStore, expireReader ExpireMinutesReader, defaultMinutes int, timeoutQueue TimeoutCancelEnqueuer) *Adapter {
	if isNilInterface(store) {
		panic("staticip orderadapter: store is nil")
	}
	if isNilInterface(expireReader) {
		expireReader = nil
	}
	if isNilInterface(timeoutQueue) {
		timeoutQueue = nil
	}
	var levelReader UserLevelReader
	if reader, ok := store.(UserLevelReader); ok {
		levelReader = reader
	}
	return &Adapter{
		store:           store,
		expireReader:    expireReader,
		defaultMinutes:  defaultMinutes,
		timeoutQueue:    timeoutQueue,
		userLevelReader: levelReader,
	}
}

// WithAffiliateResolver 绑定可选推广归因解析器；typed-nil 自动归一化为 nil。
func (a *Adapter) WithAffiliateResolver(resolver AffiliateSnapshotResolver) *Adapter {
	if isNilInterface(resolver) {
		a.affiliateResolver = nil
		return a
	}
	a.affiliateResolver = resolver
	return a
}

func isNilInterface(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return rv.IsNil()
	default:
		return false
	}
}

func (a *Adapter) resolvePaymentExpireMinutes() int {
	fallback := a.defaultMinutes
	if fallback < minPaymentExpireMinutes {
		fallback = defaultPaymentExpireMinutes
	}
	if fallback > maxPaymentExpireMinutes {
		fallback = maxPaymentExpireMinutes
	}
	if a.expireReader == nil {
		return fallback
	}
	minutes, err := a.expireReader.GetOrderPaymentExpireMinutes(fallback)
	if err != nil || minutes < minPaymentExpireMinutes {
		return fallback
	}
	if minutes > maxPaymentExpireMinutes {
		return maxPaymentExpireMinutes
	}
	return minutes
}

// CreateRenewOrder 在单事务内写入 orders、order_items、static_ip_operations，并在提交后入队超时取消任务。
func (a *Adapter) CreateRenewOrder(cmd staticipcontract.CreateRenewOrderCommand) (*staticipcontract.CreatedRenewOrder, error) {
	if a.timeoutQueue == nil {
		return nil, staticipcontract.ErrQueueUnavailable
	}
	sourceType := strings.TrimSpace(cmd.SourceType)
	if sourceType == "" {
		sourceType = constants.StaticIPSourceUpstream
	}
	if cmd.UserID == 0 || cmd.Quantity <= 0 || len(cmd.InstanceIDs) == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	if sourceType != constants.StaticIPSourceManual && cmd.ConnectionID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}

	var memberLevelID *uint
	if a.userLevelReader != nil {
		lvlID, lvlErr := a.userLevelReader.GetUserMemberLevelID(cmd.UserID)
		if lvlErr != nil {
			return nil, lvlErr
		}
		memberLevelID = lvlID
	}

	var (
		affiliateProfileID *uint
		affiliateCode      string
	)
	if !cmd.SkipAffiliate && a.affiliateResolver != nil {
		resolvedID, resolvedCode, resolveErr := a.affiliateResolver.ResolveOrderAffiliateSnapshot(
			cmd.UserID,
			strings.TrimSpace(cmd.AffiliateCode),
			strings.TrimSpace(cmd.AffiliateVisitorKey),
			"",
		)
		if resolveErr != nil {
			return nil, resolveErr
		}
		affiliateProfileID = resolvedID
		affiliateCode = resolvedCode
	}

	expireMinutes := a.resolvePaymentExpireMinutes()
	now := time.Now().UTC()
	expiresAt := now.Add(time.Duration(expireMinutes) * time.Minute)
	if cmd.MaxExpiresAt != nil && !cmd.MaxExpiresAt.IsZero() {
		maxExp := cmd.MaxExpiresAt.UTC()
		if !maxExp.After(now) {
			return nil, staticipcontract.ErrManualRenewCutoffPassed
		}
		if maxExp.Before(expiresAt) {
			expiresAt = maxExp
		}
	}
	orderNo := serial.Generate("DJ")
	clientIP := strings.TrimSpace(cmd.ClientIP)
	riskIP := ""
	if clientIP != "" {
		riskIP = orderriskcontract.NormalizeRiskIP(clientIP)
	}

	order := &orderdomain.Order{
		OrderNo:            orderNo,
		UserID:             cmd.UserID,
		MemberLevelID:      memberLevelID,
		ResellerID:         cmd.ResellerID,
		ResellerDomain:     strings.TrimSpace(cmd.ResellerDomain),
		Status:             constants.OrderStatusPendingPayment,
		Currency:           cmd.Currency,
		OriginalAmount:     cmd.TotalAmount,
		TotalAmount:        cmd.TotalAmount,
		AffiliateProfileID: affiliateProfileID,
		AffiliateCode:      affiliateCode,
		ClientIP:           clientIP,
		RiskIP:             riskIP,
		ExpiresAt:          &expiresAt,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	fulfillmentType := strings.TrimSpace(cmd.FulfillmentType)
	if fulfillmentType == "" {
		if sourceType == constants.StaticIPSourceManual {
			fulfillmentType = constants.FulfillmentTypeManual
		} else {
			fulfillmentType = constants.FulfillmentTypeUpstream
		}
	}

	item := &orderdomain.OrderItem{
		ProductID:          cmd.LocalProductID,
		SKUID:              cmd.LocalSKUID,
		TitleJSON:          cmd.TitleJSON,
		SKUSnapshotJSON:    cmd.SKUSnapshotJSON,
		OriginalUnitPrice:  cmd.UnitPrice,
		UnitPrice:          cmd.UnitPrice,
		CostPrice:          cmd.UnitCost,
		Quantity:           cmd.Quantity,
		OriginalTotalPrice: cmd.TotalAmount,
		TotalPrice:         cmd.TotalAmount,
		FulfillmentType:    fulfillmentType,
		CreatedAt:          now,
		UpdatedAt:          now,
	}

	actionType := strings.TrimSpace(cmd.ActionType)
	if actionType == "" {
		actionType = constants.ProcurementActionRenew
	}

	op := &domain.Operation{
		SourceType:          sourceType,
		UserID:              cmd.UserID,
		ConnectionID:        cmd.ConnectionID,
		ActionType:          actionType,
		RenewPlanID:         cmd.RenewPlanID,
		ProviderPlanID:      cmd.ProviderPlanID,
		DurationDays:        cmd.DurationDays,
		TargetInstanceIDs:   domain.UintSlice(cmd.InstanceIDs),
		ExternalInstanceIDs: jsonslice.Strings(cmd.ExternalInstanceIDs),
		Quantity:            cmd.Quantity,
		UnitPrice:           cmd.UnitPrice,
		TotalAmount:         cmd.TotalAmount,
		Currency:            cmd.Currency,
		Status:              constants.StaticIPOperationStatusPending,
		ResultMeta:          cmd.ResultMeta,
		CreatedAt:           now,
		UpdatedAt:           now,
	}

	if err := a.store.CreateRenewOrderRecord(order, item, op); err != nil {
		if errors.Is(err, staticipcontract.ErrInstanceOperationPending) {
			return nil, staticipcontract.ErrInstanceOperationPending
		}
		return nil, fmt.Errorf("%w: %w", staticipcontract.ErrRenewOrderCreateFailed, err)
	}

	if a.timeoutQueue != nil {
		delay := expiresAt.Sub(now)
		if delay < time.Second {
			delay = time.Second
		}
		if err := a.timeoutQueue.EnqueueOrderTimeoutCancel(queue.OrderTimeoutCancelPayload{OrderID: order.ID}, delay); err != nil {
			logger.Warnw("static_ip_renew_enqueue_timeout_cancel_failed",
				"order_id", order.ID,
				"order_no", order.OrderNo,
				"error", err,
			)
		}
	}

	return &staticipcontract.CreatedRenewOrder{
		OrderID:     order.ID,
		OrderNo:     order.OrderNo,
		OperationID: op.ID,
		Status:      order.Status,
		ExpiresAt:   order.ExpiresAt,
	}, nil
}
