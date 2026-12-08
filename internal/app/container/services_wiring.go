package container

import (
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	orderrefund "github.com/dujiao-next/internal/modules/order/application/refund"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	staticipapp "github.com/dujiao-next/internal/modules/staticip/application"
	staticipsupplycontract "github.com/dujiao-next/internal/modules/staticipsupply/contract"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

const defaultProcurementAutoRefundRemark = "采购失败自动退款到余额"

type staticIPPurchaseRouteAdapter struct {
	supply staticipsupplycontract.PurchaseRouteResolver
}

func (a staticIPPurchaseRouteAdapter) ResolvePurchaseRoute(localSKUID uint, excludeConnectionIDs []uint) (*procurementcontract.PurchaseRouteSpec, bool, error) {
	spec, owned, err := a.supply.ResolvePurchaseRoute(localSKUID, excludeConnectionIDs)
	if errors.Is(err, staticipsupplycontract.ErrNoHealthyStaticIPRoute) {
		err = procurementcontract.ErrNoHealthyStaticIPRoute
	}
	if spec == nil {
		return nil, owned, err
	}
	return &procurementcontract.PurchaseRouteSpec{
		RouteID:          spec.RouteID,
		LocalProductID:   spec.LocalProductID,
		LocalSKUID:       spec.LocalSKUID,
		ProductLineID:    spec.ProductLineID,
		ProductLineCode:  spec.ProductLineCode,
		ConnectionID:     spec.ConnectionID,
		ProviderOfferKey: spec.ProviderOfferKey,
		RenewSpecKey:     spec.RenewSpecKey,
		UpstreamSpec:     spec.UpstreamSpec,
	}, owned, err
}

func (a staticIPPurchaseRouteAdapter) RecordRouteFailure(routeID uint, failureCode string) error {
	return a.supply.RecordRouteFailure(routeID, failureCode)
}

type staticIPOrderRouteChecker struct {
	supply staticipsupplycontract.PurchaseRouteResolver
}

func (a staticIPOrderRouteChecker) EnsurePurchaseRouteHealthy(localSKUID uint) error {
	if a.supply == nil || localSKUID == 0 {
		return nil
	}
	_, owned, err := a.supply.ResolvePurchaseRoute(localSKUID, nil)
	if !owned {
		return nil
	}
	if err != nil {
		return orderapp.ErrProductNotAvailable
	}
	return nil
}

type procurementAutoRefundAdapter struct {
	orders  ordercontract.Store
	refunds *orderrefund.Service
}

func (a procurementAutoRefundAdapter) RefundProcurementFailure(input procurementcontract.AutoRefundInput) error {
	if a.orders == nil || a.refunds == nil {
		return orderrefund.ErrOrderFetchFailed
	}
	if input.OrderID == 0 {
		return orderrefund.ErrOrderNotFound
	}
	order, err := a.orders.GetByID(input.OrderID)
	if err != nil {
		return orderrefund.ErrOrderFetchFailed
	}
	if order == nil {
		return orderrefund.ErrOrderNotFound
	}

	total := order.TotalAmount.Decimal.Round(2)
	refunded := order.RefundedAmount.Decimal.Round(2)
	refundable := total.Sub(refunded).Round(2)
	if total.LessThanOrEqual(decimal.Zero) {
		return orderrefund.ErrOrderStatusInvalid
	}
	if refundable.LessThanOrEqual(decimal.Zero) {
		return nil
	}

	amount := refundable
	if input.FailedCount > 0 && input.TotalCount > 0 && input.FailedCount < input.TotalCount {
		allocated := total.
			Mul(decimal.NewFromInt(int64(input.FailedCount))).
			Div(decimal.NewFromInt(int64(input.TotalCount))).
			Round(2)
		if allocated.GreaterThan(refundable) {
			allocated = refundable
		}
		if allocated.LessThanOrEqual(decimal.Zero) {
			return walletcontract.ErrInvalidAmount
		}
		amount = allocated
	}

	remark := strings.TrimSpace(input.Remark)
	if remark == "" {
		remark = defaultProcurementAutoRefundRemark
	}
	_, _, _, err = a.refunds.AdminRefundToWallet(orderrefund.AdminRefundToWalletInput{
		OrderID:               order.ID,
		Amount:                money.FromDecimal(amount),
		Remark:                remark,
		Reference:             strings.TrimSpace(input.Reference),
		SkipRefundWindowCheck: true,
	})
	return err
}

type staticIPOperationTerminator interface {
	MarkOperationTerminatedByOrderID(localOrderID uint, status string, reason string) error
}

type fulfillmentProcurementFallbackAdapter struct {
	procurements procurementcontract.Repository
	staticIP     staticIPOperationTerminator
}

func (a fulfillmentProcurementFallbackAdapter) CanManualFulfill(orderID uint) (bool, error) {
	if a.procurements == nil || orderID == 0 {
		return false, nil
	}
	procOrder, err := a.procurements.GetByLocalOrderID(orderID)
	if err != nil {
		return false, err
	}
	if procOrder == nil {
		return false, nil
	}
	return procurementcontract.AllowsManualFulfillment(procOrder.Status), nil
}

func (a fulfillmentProcurementFallbackAdapter) SettleManualFulfillment(orderID uint, now time.Time) error {
	if orderID == 0 {
		return nil
	}
	if a.procurements != nil {
		procOrder, err := a.procurements.GetByLocalOrderID(orderID)
		if err != nil {
			return err
		}
		if procOrder != nil {
			switch strings.ToLower(strings.TrimSpace(procOrder.Status)) {
			case constants.ProcurementStatusFailed,
				constants.ProcurementStatusRejected,
				constants.ProcurementStatusFailedDefinitive:
				msg := formatManualFulfillmentSettlementMessage(procOrder.ErrorMessage)
				if _, err := a.procurements.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusCanceled, map[string]interface{}{
					"error_message": msg,
					"updated_at":    now,
				}); err != nil {
					return err
				}
			}
		}
	}
	if a.staticIP != nil {
		if err := a.staticIP.MarkOperationTerminatedByOrderID(orderID, constants.StaticIPOperationStatusCanceled, "manually fulfilled"); err != nil {
			return err
		}
	}
	return nil
}

func formatManualFulfillmentSettlementMessage(prev string) string {
	const prefix = "manually fulfilled"
	trimmed := strings.TrimSpace(prev)
	if trimmed == "" {
		return prefix
	}
	if trimmed == prefix || strings.HasPrefix(trimmed, prefix+": ") {
		return trimmed
	}
	return prefix + ": " + trimmed
}

type staticIPManualPaymentHookAdapter struct {
	staticIP *staticipapp.Service
	refunds  *orderrefund.Service
}

func (a staticIPManualPaymentHookAdapter) InspectManualRenewalOrder(orderID uint) (paymentapp.StaticIPManualRenewalMeta, error) {
	if a.staticIP == nil {
		return paymentapp.StaticIPManualRenewalMeta{}, nil
	}
	meta, err := a.staticIP.InspectManualRenewalOrder(orderID)
	if err != nil {
		return paymentapp.StaticIPManualRenewalMeta{}, err
	}
	return paymentapp.StaticIPManualRenewalMeta{
		IsManualRenewal:  meta.IsManualRenewal,
		OperationID:      meta.OperationID,
		OperationStatus:  meta.OperationStatus,
		EarliestCutoffAt: meta.EarliestCutoffAt,
	}, nil
}

func (a staticIPManualPaymentHookAdapter) OnManualRenewalOrderPaid(orderID uint, paidAt time.Time, outOfWindow bool) (bool, error) {
	if a.staticIP == nil {
		return false, nil
	}
	return a.staticIP.OnManualRenewalOrderPaid(orderID, paidAt, outOfWindow)
}

func (a staticIPManualPaymentHookAdapter) AutoRefundConflictedManualRenewal(orderID uint, paymentID uint, amount decimal.Decimal) error {
	if a.refunds == nil || orderID == 0 || !amount.IsPositive() {
		return nil
	}
	_, _, _, err := a.refunds.AdminRefundToWallet(orderrefund.AdminRefundToWalletInput{
		OrderID:                 orderID,
		Amount:                  money.FromDecimal(amount),
		Remark:                  "自有静态 IP 超窗迟到支付与新续费单冲突，自动退回余额",
		Reference:               "order:" + formatUint(orderID) + ":late_conflict_refund:" + formatUint(paymentID),
		SkipRefundWindowCheck:   true,
		SkipMemberSpendReversal: true,
	})
	return err
}

func formatUint(v uint) string {
	return decimal.NewFromInt(int64(v)).String()
}

// wireServiceDependencies 收口构造后才能建立的双向或延迟依赖。
func (c *Container) wireServiceDependencies() {
	c.UserAuthService.SetMemberLevelService(c.MemberLevelService)
	c.UserAuthService.SetAffiliateReferralBinder(c.AffiliateService)
	c.OrderRefundService.SetResellerAccounting(c.ResellerAccountingLedger)
	if c.OrderRefundService != nil && c.StaticIPService != nil {
		c.OrderRefundService.SetStaticIPRevoker(c.StaticIPService)
	}
	if c.OrderService != nil && c.StaticIPService != nil {
		c.OrderService.SetOrderCancelHook(c.StaticIPService)
		c.OrderService.SetStaticIPManualRenewalChecker(c.StaticIPService)
	}
	if c.OrderService != nil && c.StaticIPSupplyService != nil {
		c.OrderService.SetStaticIPRouteChecker(staticIPOrderRouteChecker{
			supply: c.StaticIPSupplyService,
		})
	}
	if c.ProcurementOrderService != nil {
		if c.StaticIPSupplyService != nil {
			c.ProcurementOrderService.PurchaseRouteResolver = staticIPPurchaseRouteAdapter{
				supply: c.StaticIPSupplyService,
			}
		}
		if c.OrderStore != nil && c.OrderRefundService != nil {
			c.ProcurementOrderService.OrderRefund = procurementAutoRefundAdapter{
				orders:  c.OrderStore,
				refunds: c.OrderRefundService,
			}
		}
	}
	c.PaymentService.SetMemberLevelService(c.MemberLevelService)
	c.PaymentService.SetProcurementService(c.ProcurementOrderService)
	c.PaymentService.SetDownstreamCallbackService(c.DownstreamCallbackService)
	if c.StaticIPService != nil {
		c.PaymentService.SetStaticIPManualRenewalHook(staticIPManualPaymentHookAdapter{
			staticIP: c.StaticIPService,
			refunds:  c.OrderRefundService,
		})
		if c.ManualStaticIPFulfillService != nil {
			c.StaticIPService.SetDeliveryNotifier(c.ManualStaticIPFulfillService)
		}
	}
	c.FulfillmentService.SetDownstreamCallbackService(c.DownstreamCallbackService)
	if c.FulfillmentService != nil && c.StaticIPService != nil {
		c.FulfillmentService.SetStaticIPManualRenewalChecker(c.StaticIPService)
	}
	if c.FulfillmentService != nil && c.ProcurementOrderRepo != nil {
		var staticIPTerminator staticIPOperationTerminator
		if c.StaticIPService != nil {
			staticIPTerminator = c.StaticIPService
		}
		c.FulfillmentService.SetProcurementFallback(fulfillmentProcurementFallbackAdapter{
			procurements: c.ProcurementOrderRepo,
			staticIP:     staticIPTerminator,
		})
	}
}
