package container

import (
	"errors"
	"strings"

	orderrefund "github.com/dujiao-next/internal/modules/order/application/refund"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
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

// wireServiceDependencies 收口构造后才能建立的双向或延迟依赖。
func (c *Container) wireServiceDependencies() {
	c.UserAuthService.SetMemberLevelService(c.MemberLevelService)
	c.OrderRefundService.SetResellerAccounting(c.ResellerAccountingLedger)
	if c.OrderService != nil && c.StaticIPService != nil {
		c.OrderService.SetOrderCancelHook(c.StaticIPService)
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
	c.FulfillmentService.SetDownstreamCallbackService(c.DownstreamCallbackService)
}
