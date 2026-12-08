package refund

import (
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"

	orderapp "github.com/dujiao-next/internal/modules/order/application"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
)

// AdminRefundToWalletInput describes an order refund whose settlement target
// is the registered user's wallet. Reference enables transactional idempotency;
// SkipRefundWindowCheck bypasses MaxRefundDays for internal automated refunds.
type AdminRefundToWalletInput struct {
	OrderID                 uint
	Amount                  money.Amount
	Remark                  string
	Reference               string
	SkipRefundWindowCheck   bool
	SkipMemberSpendReversal bool
}

// AdminRefundToWallet executes the order refund workflow and delegates only
// the account credit to Wallet. Order state, refund records, affiliate
// reversals, and reseller accounting remain owned by the order context.
func (s *Service) AdminRefundToWallet(
	input AdminRefundToWalletInput,
) (*orderdomain.Order, *walletdomain.Transaction, *orderdomain.OrderRefundRecord, error) {
	if input.OrderID == 0 {
		return nil, nil, nil, ErrOrderNotFound
	}
	amount := input.Amount.Decimal.Round(2)
	if amount.LessThanOrEqual(decimal.Zero) {
		return nil, nil, nil, walletcontract.ErrInvalidAmount
	}
	if s == nil || s.wallets == nil {
		return nil, nil, nil, walletcontract.ErrAccountNotFound
	}

	remark := strings.TrimSpace(input.Remark)
	walletRemark := remark
	if walletRemark == "" {
		walletRemark = "管理员退款到余额"
	}
	customReference := strings.TrimSpace(input.Reference)
	reference := customReference
	if reference == "" {
		reference = fmt.Sprintf("order:%d:admin_refund:%d", input.OrderID, time.Now().UnixNano())
	}
	var (
		transactionResult  *walletdomain.Transaction
		refundRecordResult *orderdomain.OrderRefundRecord
	)

	config := settingsapp.DefaultOrderRefundConfig()
	if !input.SkipRefundWindowCheck && s.settingService != nil {
		loaded, err := s.settingService.GetOrderRefundConfig()
		if err != nil {
			return nil, nil, nil, err
		}
		config = loaded
	}
	if initialOrder, fetchErr := s.orderStore.GetByID(input.OrderID); fetchErr != nil {
		return nil, nil, nil, ErrOrderFetchFailed
	} else if initialOrder != nil {
		if err := s.validateStaticIPFullRefundAllowed(initialOrder, amount); err != nil {
			return nil, nil, nil, err
		}
	}

	err := s.orderStore.WithinTransaction(func(tx ordercontract.Transaction) error {
		orderRepository := tx.Orders()
		locked, err := orderRepository.GetByIDForUpdate(input.OrderID)
		if err != nil {
			return err
		}
		if locked == nil {
			return ErrOrderNotFound
		}
		if customReference != "" {
			existingTxn, err := findExistingWalletRefund(tx, customReference)
			if err != nil {
				return err
			}
			if existingTxn != nil {
				transactionResult = existingTxn
				return nil
			}
		}
		order := *locked
		if order.UserID == 0 {
			return walletcontract.ErrNotSupportedForGuest
		}
		if order.PaidAt == nil {
			return ErrOrderStatusInvalid
		}
		now := time.Now()
		if !input.SkipRefundWindowCheck && settingsapp.IsOrderRefundWindowExpired(order.CreatedAt, order.PaidAt, config.MaxRefundDays, now) {
			return ErrOrderRefundExpired
		}
		if order.TotalAmount.Decimal.LessThanOrEqual(decimal.Zero) {
			return ErrOrderStatusInvalid
		}
		refundedBefore := order.RefundedAmount.Decimal.Round(2)
		refundable := order.TotalAmount.Decimal.Sub(refundedBefore).Round(2)
		if amount.GreaterThan(refundable) {
			return walletcontract.ErrRefundExceeded
		}
		newRefunded := refundedBefore.Add(amount).Round(2)
		if newRefunded.GreaterThanOrEqual(order.TotalAmount.Decimal.Round(2)) {
			hasPending, checkErr := orderRepository.HasPendingManualStaticIPRenewalForOrder(order.ID)
			if checkErr != nil {
				return checkErr
			}
			if hasPending {
				return ErrStaticIPOperationPending
			}
		}
		if err := reserveParentRefund(orderRepository, &order, amount, now); err != nil {
			return err
		}

		_, transaction, err := s.wallets.CreditInTransaction(
			tx.Wallets(),
			walletcontract.CreditInput{
				UserID:    order.UserID,
				Amount:    money.FromDecimal(amount),
				Currency:  order.Currency,
				Type:      constants.WalletTxnTypeAdminRefund,
				Reference: reference,
				Remark:    walletRemark,
				OrderID:   &order.ID,
			},
		)
		if err != nil {
			return err
		}

		updates := map[string]interface{}{
			"refunded_amount": money.FromDecimal(newRefunded),
			"updated_at":      now,
		}
		markRefunded := newRefunded.GreaterThanOrEqual(order.TotalAmount.Decimal.Round(2))
		if markRefunded {
			updates["status"] = constants.OrderStatusRefunded
		} else {
			updates["status"] = constants.OrderStatusPartiallyRefunded
		}
		if err := orderRepository.UpdateFields(order.ID, updates); err != nil {
			return ErrOrderUpdateFailed
		}
		if order.ParentID == nil {
			targetStatus := constants.OrderStatusPartiallyRefunded
			if markRefunded {
				targetStatus = constants.OrderStatusRefunded
			}
			if err := applyParentRefundChildStatusUpdates(orderRepository, order.ID, targetStatus, now); err != nil {
				return ErrOrderUpdateFailed
			}
		} else if _, err := orderapp.SyncParentStatus(orderRepository, *order.ParentID, now); err != nil {
			return ErrOrderUpdateFailed
		}
		if s.affiliateRefund != nil {
			rootOrderID := order.ID
			if order.ParentID != nil && *order.ParentID > 0 {
				rootOrderID = *order.ParentID
			}
			rootOrder, err := orderRepository.GetByID(rootOrderID)
			if err != nil {
				return err
			}
			if rootOrder != nil {
				if err := s.affiliateRefund.ReconcileOrderCommission(
					tx.Affiliates(),
					rootOrder,
					"order_refunded_to_wallet",
				); err != nil {
					return err
				}
			}
		}

		currency := strings.ToUpper(strings.TrimSpace(order.Currency))
		if currency == "" {
			currency = "CNY"
		}
		record := &orderdomain.OrderRefundRecord{
			UserID:                   order.UserID,
			GuestEmail:               order.GuestEmail,
			OrderID:                  order.ID,
			Type:                     constants.OrderRefundTypeWallet,
			Amount:                   money.FromDecimal(amount),
			PaymentFeeRefunded:       false,
			PaymentFeeRefundedAmount: money.FromDecimal(decimal.Zero),
			Currency:                 currency,
			Remark:                   remark,
			CreatedAt:                now,
			UpdatedAt:                now,
		}
		if err := orderRepository.CreateRefundRecord(record); err != nil {
			return ErrRefundRecordCreateFailed
		}
		if s.resellerAccounting != nil {
			if err := s.resellerAccounting.HandleRefundDeduct(tx.ResellerAccounting(), &order, record, refundedBefore); err != nil {
				return err
			}
		}
		if !input.SkipMemberSpendReversal {
			if err := orderRepository.ApplyOrderRefund(order.UserID, amount); err != nil {
				return err
			}
		}
		transactionResult = transaction
		refundRecordResult = record
		return nil
	})
	if err != nil {
		return nil, nil, nil, err
	}

	order, err := s.orderStore.GetByID(input.OrderID)
	if err != nil {
		return nil, nil, nil, ErrOrderFetchFailed
	}
	if order == nil {
		return nil, nil, nil, ErrOrderNotFound
	}
	s.revokeStaticIPsForFullRefund(order, remark)
	return order, transactionResult, refundRecordResult, nil
}

func findExistingWalletRefund(tx ordercontract.Transaction, reference string) (*walletdomain.Transaction, error) {
	walletTx := tx.Wallets()
	if walletTx == nil || walletTx.Wallets() == nil {
		return nil, walletcontract.ErrTransactionRequired
	}
	return walletTx.Wallets().GetTransactionByReference(reference)
}
