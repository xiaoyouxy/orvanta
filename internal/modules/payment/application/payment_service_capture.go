package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"

	orderapp "github.com/dujiao-next/internal/modules/order/application"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	paymentcontract "github.com/dujiao-next/internal/modules/payment/contract"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
)

// CapturePaymentInput 捕获支付输入。
type CapturePaymentInput struct {
	PaymentID uint
	Context   context.Context
}

func (s *PaymentService) CapturePayment(input CapturePaymentInput) (*paymentdomain.Payment, error) {
	if input.PaymentID == 0 {
		return nil, ErrPaymentInvalid
	}
	payment, err := s.paymentRepo.GetByID(input.PaymentID)
	if err != nil {
		return nil, ErrPaymentUpdateFailed
	}
	if payment == nil {
		return nil, ErrPaymentNotFound
	}
	if payment.Status == constants.PaymentStatusSuccess {
		return payment, nil
	}

	channel, err := s.channelRepo.GetByID(payment.ChannelID)
	if err != nil {
		return nil, ErrPaymentUpdateFailed
	}
	if channel == nil {
		return nil, ErrPaymentChannelNotFound
	}

	providerType := strings.ToLower(strings.TrimSpace(channel.ProviderType))
	if providerType != constants.PaymentProviderOfficial {
		return nil, ErrPaymentProviderNotSupported
	}
	if strings.TrimSpace(payment.ProviderRef) == "" {
		return nil, ErrPaymentInvalid
	}

	// 统一通过 Registry 路由。Registry.Lookup 会返回 channel 对应的 adapter,
	// 如果 adapter 不实现 Capturer,type assertion 失败,返回 ErrPaymentProviderNotSupported。
	// 因此无需在此显式检查 channel 是否支持 capture。
	return s.captureViaRegistry(input, payment, channel)
}

// captureViaRegistry 通过 PaymentProviderRegistry 路由调用 QueryPayment。
// stripe + paypal + wechat 实现了 paymentcontract.GatewayCapturer 接口,其它 channel
// (alipay / epay / epusdt / bepusdt / tokenpay / okpay) 仅实现 webhook 回调,
// type assertion 失败时返回 ErrPaymentProviderNotSupported。
func (s *PaymentService) captureViaRegistry(input CapturePaymentInput, payment *paymentdomain.Payment, channel *paymentdomain.PaymentChannel) (*paymentdomain.Payment, error) {
	logger.Infow("payment_capture_via_registry",
		"payment_id", payment.ID,
		"provider_type", channel.ProviderType,
		"channel_type", channel.ChannelType,
	)
	if s.paymentProviderRegistry == nil {
		return nil, ErrPaymentProviderNotSupported
	}
	p, ok := s.paymentProviderRegistry.Lookup(channel.ProviderType, channel.ChannelType)
	if !ok {
		return nil, ErrPaymentProviderNotSupported
	}
	capturer, ok := p.(paymentcontract.GatewayCapturer)
	if !ok {
		logger.Warnw("payment_provider_capture_not_implemented",
			"provider_type", channel.ProviderType,
			"channel_type", channel.ChannelType,
		)
		return nil, ErrPaymentProviderNotSupported
	}

	// 第二参数是 interactionMode,不是 channelType。stripe/wechat adapter
	// 会拒绝任何非法 mode,传 channelType 会导致  一律 ErrConfigInvalid。
	if err := capturer.ValidateConfig(channel.ConfigJSON, channel.InteractionMode); err != nil {
		return nil, mapProviderErrorToService(err)
	}

	ctx, cancel := detachOutboundRequestContext(input.Context)
	defer cancel()

	queryResult, err := capturer.QueryPayment(ctx, channel.ConfigJSON, payment.ProviderRef)
	if err != nil {
		return nil, mapProviderErrorToService(err)
	}

	payload := jsonmap.JSON{}
	if queryResult.Payload != nil {
		payload = queryResult.Payload
	}
	status := strings.TrimSpace(queryResult.Status)
	if status == "" {
		status = constants.PaymentStatusPending
	}

	callbackInput := PaymentCallbackInput{
		PaymentID:   payment.ID,
		ChannelID:   channel.ID,
		Status:      status,
		ProviderRef: pickFirstNonEmpty(queryResult.ProviderRef, payment.ProviderRef),
		Amount:      queryResult.Amount,
		Currency:    strings.ToUpper(strings.TrimSpace(queryResult.Currency)),
		PaidAt:      queryResult.PaidAt,
		Payload:     payload,
	}
	return s.HandleCallback(callbackInput)
}

// mapProviderErrorToService 把 provider.ErrXxx 转换为 service 层的 ErrPaymentXxx。
func mapProviderErrorToService(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, paymentcontract.ErrGatewayConfigInvalid):
		return fmt.Errorf("%w: %v", ErrPaymentChannelConfigInvalid, err)
	case errors.Is(err, paymentcontract.ErrGatewayRequestFailed), errors.Is(err, paymentcontract.ErrGatewayAuthFailed):
		return fmt.Errorf("%w: %v", ErrPaymentGatewayRequestFailed, err)
	case errors.Is(err, paymentcontract.ErrGatewayResponseInvalid), errors.Is(err, paymentcontract.ErrGatewaySignatureInvalid):
		return fmt.Errorf("%w: %v", ErrPaymentGatewayResponseInvalid, err)
	case errors.Is(err, paymentcontract.ErrGatewayUnsupportedChannel), errors.Is(err, paymentcontract.ErrGatewayProviderNotFound):
		return ErrPaymentProviderNotSupported
	default:
		return fmt.Errorf("%w: %v", ErrPaymentGatewayRequestFailed, err)
	}
}

// ManualConfirmPaymentInput 后台人工确认支付输入。
type ManualConfirmPaymentInput struct {
	OrderID     uint
	PaymentID   uint // 必填：明确要确认的那一条支付记录
	AdminID     uint
	ProviderRef string // 第三方支付流水号 / 链上交易 Hash（可选）
	Remark      string
}

// ManualConfirmPayment 管理员在支付渠道侧核实到账后，手动把订单恢复为已支付并继续履约。
//
// 它复用支付回调的事务路径（金额/币种校验、库存消耗、分销利润入账），
// 提交后同样触发自动发货、邮件、通知、采购等后续流程，不是简单改订单状态。
// 订单已被超时取消时，会在同一事务内重开订单并重新占用自动发货卡密，库存不足则整体回滚。
func (s *PaymentService) ManualConfirmPayment(input ManualConfirmPaymentInput) (*paymentdomain.Payment, error) {
	if input.OrderID == 0 || input.AdminID == 0 || input.PaymentID == 0 {
		return nil, ErrPaymentInvalid
	}
	order, err := s.orderRepo.GetByID(input.OrderID)
	if err != nil {
		return nil, orderapp.ErrOrderFetchFailed
	}
	if order == nil {
		return nil, orderapp.ErrOrderNotFound
	}
	if order.ParentID != nil || order.PaidAt != nil ||
		(order.Status != constants.OrderStatusPendingPayment && order.Status != constants.OrderStatusCanceled) {
		return nil, orderapp.ErrOrderStatusInvalid
	}

	payment, err := s.loadManualConfirmPayment(order.ID, input.PaymentID)
	if err != nil {
		return nil, err
	}

	ref := strings.TrimSpace(input.ProviderRef)
	callbackRef := ""
	if strings.TrimSpace(payment.ProviderRef) == "" {
		callbackRef = ref
	}
	now := time.Now()
	return s.HandleCallback(PaymentCallbackInput{
		PaymentID:   payment.ID,
		OrderNo:     order.OrderNo,
		ChannelID:   payment.ChannelID,
		Status:      constants.PaymentStatusSuccess,
		ProviderRef: callbackRef,
		Amount:      payment.Amount,
		Currency:    payment.Currency,
		Payload: jsonmap.JSON{
			"manual_confirm": jsonmap.JSON{
				"admin_id":                input.AdminID,
				"remark":                  strings.TrimSpace(input.Remark),
				"provider_ref":            ref,
				"previous_order_status":   order.Status,
				"previous_payment_status": payment.Status,
				"confirmed_at":            now.Format(time.RFC3339),
			},
		},
		manualConfirm: true,
	})
}

// loadManualConfirmPayment 取出管理员明确指定要确认的支付记录：必须属于该订单。
// 异常码为 underpaid_payment_succeeded 的记录，款项已转入用户余额，不能再拿来履约，否则会重复给付。
func (s *PaymentService) loadManualConfirmPayment(orderID, paymentID uint) (*paymentdomain.Payment, error) {
	payment, err := s.paymentRepo.GetByID(paymentID)
	if err != nil {
		return nil, ErrPaymentUpdateFailed
	}
	if payment == nil {
		return nil, ErrPaymentNotFound
	}
	if payment.OrderID != orderID {
		return nil, ErrPaymentInvalid
	}
	if payment.ExceptionCode == constants.PaymentExceptionUnderpaidSucceeded {
		return nil, ErrPaymentUnderpaidCredited
	}
	return payment, nil
}

// GetWalletRechargeDetail 根据充值单 ID 查询充值单及其关联的支付记录。
// 充值单不存在时返回 ErrRechargeNotFound；关联支付查询失败时保留充值单并返回错误。
func (s *PaymentService) GetWalletRechargeDetail(id uint) (*walletdomain.RechargeOrder, *paymentdomain.Payment, error) {
	recharge, err := s.walletRepo.GetRechargeOrderByID(id)
	if err != nil {
		return nil, nil, ErrPaymentUpdateFailed
	}
	if recharge == nil {
		return nil, nil, walletcontract.ErrRechargeNotFound
	}
	payment, err := s.GetPayment(recharge.PaymentID)
	return recharge, payment, err
}

// ManualConfirmWalletRechargeInput 管理端人工确认充值支付的输入。
type ManualConfirmWalletRechargeInput struct {
	RechargeID  uint
	PaymentID   uint
	AdminID     uint
	ProviderRef string
	Remark      string
}

// ManualConfirmWalletRecharge 在管理员核实渠道到账后，人工确认充值支付并将充值金额计入用户钱包。
func (s *PaymentService) ManualConfirmWalletRecharge(input ManualConfirmWalletRechargeInput) (*paymentdomain.Payment, error) {
	if input.RechargeID == 0 || input.AdminID == 0 || input.PaymentID == 0 {
		return nil, ErrPaymentInvalid
	}
	recharge, payment, err := s.GetWalletRechargeDetail(input.RechargeID)
	if err != nil {
		return nil, err
	}
	if payment == nil || payment.OrderID != 0 || payment.ID != input.PaymentID {
		return nil, ErrPaymentInvalid
	}
	ref := strings.TrimSpace(input.ProviderRef)
	callbackRef := ""
	if strings.TrimSpace(payment.ProviderRef) == "" {
		callbackRef = ref
	}
	return s.HandleCallback(PaymentCallbackInput{
		PaymentID: payment.ID, ChannelID: payment.ChannelID, OrderNo: recharge.RechargeNo,
		ProviderRef: callbackRef, Status: constants.PaymentStatusSuccess, Amount: payment.Amount, Currency: payment.Currency,
		Payload:       jsonmap.JSON{"manual_confirm": jsonmap.JSON{"admin_id": input.AdminID, "remark": strings.TrimSpace(input.Remark), "provider_ref": ref, "confirmed_at": time.Now().Format(time.RFC3339)}},
		manualConfirm: true,
	})
}

// GetWalletRechargeRefundFeeSnapshot 查询充值退款可冲回的商家承担渠道手续费快照。
// 仅返回与充值单币种一致、无支付异常的成功在线支付；客户承担的手续费不属于商家成本。
func (s *PaymentService) GetWalletRechargeRefundFeeSnapshot(id uint) (walletcontract.RechargeRefundFeeSnapshot, error) {
	recharge, payment, err := s.GetWalletRechargeDetail(id)
	if err != nil {
		return walletcontract.RechargeRefundFeeSnapshot{}, err
	}
	if payment != nil && payment.Status == constants.PaymentStatusSuccess &&
		payment.ProviderType != constants.PaymentProviderWallet && payment.FeePolicy == constants.PaymentFeePolicyMerchantAbsorbed &&
		strings.TrimSpace(payment.ExceptionCode) == "" && strings.EqualFold(payment.Currency, recharge.Currency) {
		return walletcontract.RechargeRefundFeeSnapshot{PaymentAmount: payment.Amount, PaymentFee: payment.FeeAmount}, nil
	}
	return walletcontract.RechargeRefundFeeSnapshot{}, nil
}

// StaticIPManualRenewalMeta 描述支付层判定自有静态 IP 人工续费与动态截止线所需的最小摘要。
type StaticIPManualRenewalMeta struct {
	IsManualRenewal  bool
	OperationID      uint
	OperationStatus  string
	EarliestCutoffAt *time.Time
}

// StaticIPManualRenewalHook 是支付层与自有静态 IP 人工续费之间的窄回调端口。
type StaticIPManualRenewalHook interface {
	InspectManualRenewalOrder(orderID uint) (StaticIPManualRenewalMeta, error)
	OnManualRenewalOrderPaid(orderID uint, paidAt time.Time, outOfWindow bool) (conflicted bool, err error)
	AutoRefundConflictedManualRenewal(orderID uint, paymentID uint, amount decimal.Decimal) error
}

// SetStaticIPManualRenewalHook 注入自有静态 IP 人工续费支付联动钩子。
func (s *PaymentService) SetStaticIPManualRenewalHook(hook StaticIPManualRenewalHook) {
	if s == nil {
		return
	}
	s.staticIPManualHook = hook
}

func (s *PaymentService) inspectStaticIPManualRenewal(orderID uint) StaticIPManualRenewalMeta {
	if s == nil || s.staticIPManualHook == nil || orderID == 0 {
		return StaticIPManualRenewalMeta{}
	}
	meta, err := s.staticIPManualHook.InspectManualRenewalOrder(orderID)
	if err != nil {
		paymentLogger("order_id", orderID, "error", err).Warnw("static_ip_manual_renewal_inspect_failed")
		return StaticIPManualRenewalMeta{}
	}
	return meta
}

func isManualRenewalPaymentOutOfWindow(order *orderdomain.Order, meta StaticIPManualRenewalMeta, paidAt time.Time) bool {
	if !meta.IsManualRenewal {
		return false
	}
	ts := paidAt.UTC()
	if order != nil && order.ExpiresAt != nil && !order.ExpiresAt.IsZero() && ts.After(order.ExpiresAt.UTC()) {
		return true
	}
	if meta.EarliestCutoffAt != nil && !meta.EarliestCutoffAt.IsZero() && !ts.Before(meta.EarliestCutoffAt.UTC()) {
		return true
	}
	return false
}

func (s *PaymentService) recoverCanceledManualRenewalOrderTx(
	tx paymentcontract.Transaction,
	order *orderdomain.Order,
	coveredOnlineAmount decimal.Decimal,
	now time.Time,
) error {
	if err := tx.Orders().UpdateFields(order.ID, map[string]interface{}{
		"status":             constants.OrderStatusFulfilling,
		"paid_at":            now,
		"canceled_at":        nil,
		"online_paid_amount": money.FromDecimal(coveredOnlineAmount),
		"updated_at":         now,
	}); err != nil {
		return err
	}
	order.Status = constants.OrderStatusFulfilling
	order.PaidAt = &now
	order.CanceledAt = nil
	order.OnlinePaidAmount = money.FromDecimal(coveredOnlineAmount)
	order.UpdatedAt = now
	return nil
}

func (s *PaymentService) creditLateHybridManualRenewalToWalletTx(
	tx paymentcontract.Transaction,
	order *orderdomain.Order,
	payment *paymentdomain.Payment,
	coveredAmount decimal.Decimal,
) error {
	if order == nil || payment == nil || s.walletSvc == nil || order.UserID == 0 || !coveredAmount.IsPositive() {
		return nil
	}
	orderID := order.ID
	_, _, err := s.walletSvc.CreditInTransaction(tx.Wallets(), walletcontract.CreditInput{
		UserID:    order.UserID,
		Amount:    money.FromDecimal(coveredAmount),
		Currency:  order.Currency,
		Type:      constants.WalletTxnTypeOrderUnderpaidCredit,
		Reference: fmt.Sprintf("order:%d:late_online_refund:%d", order.ID, payment.ID),
		Remark:    "静态 IP 续费订单超时关闭后收到迟到在线差额支付，自动退回余额",
		OrderID:   &orderID,
	})
	if err != nil {
		paymentLogger("order_id", order.ID, "payment_id", payment.ID, "error", err).Errorw("static_ip_manual_late_hybrid_refund_failed")
		return err
	}
	paymentLogger("order_id", order.ID, "order_no", order.OrderNo, "payment_id", payment.ID, "amount", coveredAmount.String()).Warnw("static_ip_manual_late_hybrid_refunded_to_wallet")
	return nil
}

func (s *PaymentService) settleManualRenewalAfterCommit(
	order *orderdomain.Order,
	payment *paymentdomain.Payment,
	meta StaticIPManualRenewalMeta,
	paidAt time.Time,
	lateRecovered bool,
) bool {
	if s == nil || s.staticIPManualHook == nil || order == nil || !meta.IsManualRenewal {
		return false
	}
	outOfWindow := lateRecovered || isManualRenewalPaymentOutOfWindow(order, meta, paidAt)
	conflicted, err := s.staticIPManualHook.OnManualRenewalOrderPaid(order.ID, paidAt, outOfWindow)
	if err != nil {
		paymentLogger("order_id", order.ID, "order_no", order.OrderNo, "error", err).Errorw("static_ip_manual_renewal_mark_paid_failed")
		return false
	}
	if !conflicted {
		if outOfWindow {
			appendOutOfWindowMarkerToOrderTitles(order)
		}
		return false
	}
	paymentID := uint(0)
	if payment != nil {
		paymentID = payment.ID
	}
	refundAmount := order.TotalAmount.Decimal.Round(2)
	if refundErr := s.staticIPManualHook.AutoRefundConflictedManualRenewal(order.ID, paymentID, refundAmount); refundErr != nil {
		paymentLogger("order_id", order.ID, "payment_id", paymentID, "error", refundErr).Errorw("static_ip_manual_renewal_conflict_refund_failed")
	} else {
		paymentLogger("order_id", order.ID, "payment_id", paymentID, "amount", refundAmount.String()).Warnw("static_ip_manual_renewal_conflict_refunded_to_wallet")
	}
	return true
}

func appendOutOfWindowMarkerToOrderTitles(order *orderdomain.Order) {
	if order == nil {
		return
	}
	for i := range order.Items {
		if order.Items[i].TitleJSON == nil {
			continue
		}
		cloned := make(map[string]interface{}, len(order.Items[i].TitleJSON))
		for k, v := range order.Items[i].TitleJSON {
			if s, ok := v.(string); ok {
				switch k {
				case constants.LocaleEnUS:
					cloned[k] = s + " [Out-of-Window]"
				case constants.LocaleZhTW:
					cloned[k] = s + " [超窗支付]"
				default:
					cloned[k] = s + " [超窗支付]"
				}
			} else {
				cloned[k] = v
			}
		}
		order.Items[i].TitleJSON = cloned
	}
}
