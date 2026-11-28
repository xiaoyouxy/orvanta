package orderwiring

import (
	"strings"

	orderrefund "github.com/dujiao-next/internal/modules/order/application/refund"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

const defaultProcurementAutoRefundRemark = "采购失败自动退款到余额"

// AutoRefundInput describes an automated wallet refund triggered by procurement failure.
type AutoRefundInput struct {
	OrderID     uint
	FailedCount int
	TotalCount  int
	Reference   string
	Remark      string
}

// AutoRefundResult contains the converged order state, wallet transaction, and refund record.
type AutoRefundResult struct {
	Order        *orderdomain.Order
	Transaction  *walletdomain.Transaction
	RefundRecord *orderdomain.OrderRefundRecord
	RefundAmount money.Amount
}

// ComputeAutoRefundAmount calculates the wallet refund amount for a full or partial
// procurement failure, capping partial allocations at the remaining refundable balance.
func ComputeAutoRefundAmount(
	totalAmount money.Amount,
	refundedAmount money.Amount,
	failedCount int,
	totalCount int,
) (money.Amount, error) {
	total := totalAmount.Decimal.Round(2)
	refunded := refundedAmount.Decimal.Round(2)
	refundable := total.Sub(refunded).Round(2)

	if total.LessThanOrEqual(decimal.Zero) {
		return money.Amount{}, orderrefund.ErrOrderStatusInvalid
	}
	if refundable.LessThanOrEqual(decimal.Zero) {
		return money.FromDecimal(decimal.Zero), nil
	}
	if failedCount <= 0 || totalCount <= 0 || failedCount >= totalCount {
		return money.FromDecimal(refundable), nil
	}

	allocated := total.
		Mul(decimal.NewFromInt(int64(failedCount))).
		Div(decimal.NewFromInt(int64(totalCount))).
		Round(2)
	if allocated.GreaterThan(refundable) {
		allocated = refundable
	}
	if allocated.LessThanOrEqual(decimal.Zero) {
		return money.Amount{}, walletcontract.ErrInvalidAmount
	}
	return money.FromDecimal(allocated), nil
}

// AutoRefunder bridges cross-module automated refunds into the order refund service
// without exposing internal flags over HTTP or creating module import cycles.
type AutoRefunder struct {
	orders  ordercontract.Store
	refunds *orderrefund.Service
}

// NewAutoRefunder constructs an AutoRefunder backed by the order store and refund service.
func NewAutoRefunder(orders ordercontract.Store, refunds *orderrefund.Service) *AutoRefunder {
	return &AutoRefunder{
		orders:  orders,
		refunds: refunds,
	}
}

// RefundProcurementFailure computes the refundable amount for a failed procurement
// and credits the user's wallet idempotently without enforcing the manual refund window.
func (a *AutoRefunder) RefundProcurementFailure(input AutoRefundInput) (*AutoRefundResult, error) {
	if a == nil || a.orders == nil || a.refunds == nil {
		return nil, orderrefund.ErrOrderFetchFailed
	}
	if input.OrderID == 0 {
		return nil, orderrefund.ErrOrderNotFound
	}

	order, err := a.orders.GetByID(input.OrderID)
	if err != nil {
		return nil, orderrefund.ErrOrderFetchFailed
	}
	if order == nil {
		return nil, orderrefund.ErrOrderNotFound
	}

	amount, err := ComputeAutoRefundAmount(order.TotalAmount, order.RefundedAmount, input.FailedCount, input.TotalCount)
	if err != nil {
		return nil, err
	}
	if amount.Decimal.IsZero() {
		return &AutoRefundResult{
			Order:        order,
			RefundAmount: amount,
		}, nil
	}

	remark := strings.TrimSpace(input.Remark)
	if remark == "" {
		remark = defaultProcurementAutoRefundRemark
	}

	updatedOrder, txn, record, err := a.refunds.AdminRefundToWallet(orderrefund.AdminRefundToWalletInput{
		OrderID:               order.ID,
		Amount:                amount,
		Remark:                remark,
		Reference:             strings.TrimSpace(input.Reference),
		SkipRefundWindowCheck: true,
	})
	if err != nil {
		return nil, err
	}

	return &AutoRefundResult{
		Order:        updatedOrder,
		Transaction:  txn,
		RefundRecord: record,
		RefundAmount: amount,
	}, nil
}
