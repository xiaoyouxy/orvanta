package application

import (
	"strings"
	"time"

	affiliatecontract "github.com/dujiao-next/internal/modules/affiliate/contract"
	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
)

// ApplyWithdraw 用户提交提现申请
func (s *Service) ApplyWithdraw(userID uint, input WithdrawApplyInput) (*affiliatedomain.WithdrawRequest, error) {
	if userID == 0 || s.repo == nil {
		return nil, ErrNotOpened
	}
	setting, err := s.settings.GetAffiliateSetting()
	if err != nil {
		return nil, err
	}
	if !setting.Enabled {
		return nil, ErrDisabled
	}

	amount := input.Amount.Round(2)
	if amount.LessThanOrEqual(decimal.Zero) {
		return nil, ErrWithdrawAmountInvalid
	}
	minAmount := decimal.NewFromFloat(setting.MinWithdrawAmount).Round(2)
	if amount.LessThan(minAmount) {
		return nil, ErrWithdrawAmountInvalid
	}
	channel := strings.TrimSpace(input.Channel)
	account := strings.TrimSpace(input.Account)
	if channel == "" || account == "" {
		return nil, ErrWithdrawChannelInvalid
	}
	if len(setting.WithdrawChannels) > 0 && !containsWithdrawChannel(setting.WithdrawChannels, channel) {
		return nil, ErrWithdrawChannelInvalid
	}
	if err := s.ConfirmDueCommissions(time.Now()); err != nil {
		return nil, err
	}

	var createdID uint
	err = s.repo.WithinTransaction(func(repoTx affiliatecontract.Store) error {
		profile, err := repoTx.GetProfileByUserIDForUpdate(userID)
		if err != nil {
			return err
		}
		if profile == nil {
			return ErrNotOpened
		}
		if strings.TrimSpace(profile.Status) != constants.AffiliateProfileStatusActive {
			return ErrNotOpened
		}

		commissions, err := repoTx.ListAvailableCommissionsForUpdate(profile.ID)
		if err != nil {
			return err
		}

		remaining := amount
		selectedIDs := make([]uint, 0)
		now := time.Now()
		for _, commission := range commissions {
			if remaining.LessThanOrEqual(decimal.Zero) {
				break
			}
			rowAmount := commission.CommissionAmount.Decimal.Round(2)
			if rowAmount.LessThanOrEqual(decimal.Zero) {
				continue
			}
			if rowAmount.LessThanOrEqual(remaining) {
				selectedIDs = append(selectedIDs, commission.ID)
				remaining = remaining.Sub(rowAmount).Round(2)
				continue
			}

			boundAmount := remaining.Round(2)
			remainAmount := rowAmount.Sub(boundAmount).Round(2)
			rowBase := commission.BaseAmount.Decimal.Round(2)
			boundBase := decimal.Zero
			remainBase := decimal.Zero
			if rowBase.GreaterThan(decimal.Zero) && rowAmount.GreaterThan(decimal.Zero) {
				boundBase = rowBase.Mul(boundAmount).Div(rowAmount).Round(2)
				if boundBase.GreaterThan(rowBase) {
					boundBase = rowBase
				}
				remainBase = rowBase.Sub(boundBase).Round(2)
			}
			commission.BaseAmount = money.FromDecimal(boundBase)
			commission.CommissionAmount = money.FromDecimal(boundAmount)
			commission.UpdatedAt = now
			if err := repoTx.UpdateCommission(&commission); err != nil {
				return err
			}

			remainCommission := commission
			remainCommission.ID = 0
			remainCommission.CommissionType = buildSplitCommissionType()
			remainCommission.BaseAmount = money.FromDecimal(remainBase)
			remainCommission.CommissionAmount = money.FromDecimal(remainAmount)
			remainCommission.CommissionSnapshot = nil
			remainCommission.DeferredRefundDeduct = money.FromDecimal(decimal.Zero)
			remainCommission.WithdrawRequestID = nil
			remainCommission.Status = constants.AffiliateCommissionStatusAvailable
			remainCommission.InvalidReason = ""
			remainCommission.CreatedAt = now
			remainCommission.UpdatedAt = now
			if err := repoTx.CreateCommission(&remainCommission); err != nil {
				return err
			}

			selectedIDs = append(selectedIDs, commission.ID)
			remaining = decimal.Zero
			break
		}
		if remaining.GreaterThan(decimal.Zero) {
			return ErrWithdrawInsufficient
		}

		req := &affiliatedomain.WithdrawRequest{
			AffiliateProfileID: profile.ID,
			Amount:             money.FromDecimal(amount),
			Channel:            channel,
			Account:            account,
			Status:             constants.AffiliateWithdrawStatusPendingReview,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		if err := repoTx.CreateWithdraw(req); err != nil {
			return err
		}
		if err := repoTx.BatchUpdateCommissions(selectedIDs, map[string]interface{}{
			"withdraw_request_id": req.ID,
			"updated_at":          now,
		}); err != nil {
			return err
		}
		createdID = req.ID
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.repo.GetWithdrawByID(createdID)
}

// ReviewWithdraw 管理端审核提现申请
func (s *Service) ReviewWithdraw(adminID, withdrawID uint, action, rejectReason string) (*affiliatedomain.WithdrawRequest, error) {
	if withdrawID == 0 || s.repo == nil {
		return nil, ErrNotFound
	}
	act := strings.ToLower(strings.TrimSpace(action))
	if act != constants.AffiliateWithdrawActionReject && act != constants.AffiliateWithdrawActionPay {
		return nil, ErrWithdrawStatusInvalid
	}
	rejectReason = strings.TrimSpace(rejectReason)

	err := s.repo.WithinTransaction(func(repoTx affiliatecontract.Store) error {
		req, err := repoTx.GetWithdrawByIDForUpdate(withdrawID)
		if err != nil {
			return err
		}
		if req == nil {
			return ErrNotFound
		}
		if req.Status != constants.AffiliateWithdrawStatusPendingReview {
			return ErrWithdrawStatusInvalid
		}

		now := time.Now()
		req.ProcessedBy = &adminID
		req.ProcessedAt = &now
		req.UpdatedAt = now
		if act == constants.AffiliateWithdrawActionReject {
			commissions, err := repoTx.ListCommissionsByWithdrawIDForUpdate(withdrawID)
			if err != nil {
				return err
			}
			req.Status = constants.AffiliateWithdrawStatusRejected
			req.RejectReason = rejectReason
			cleanIDs := make([]uint, 0, len(commissions))
			for i := range commissions {
				item := commissions[i]
				deduct := item.DeferredRefundDeduct.Decimal.Round(2)
				if deduct.LessThanOrEqual(decimal.Zero) {
					cleanIDs = append(cleanIDs, item.ID)
					continue
				}
				curAmount := item.CommissionAmount.Decimal.Round(2)
				nextAmount := curAmount.Sub(deduct).Round(2)
				if nextAmount.IsNegative() {
					nextAmount = decimal.Zero
				}
				curBase := item.BaseAmount.Decimal.Round(2)
				nextBase := decimal.Zero
				if nextAmount.GreaterThan(decimal.Zero) && curAmount.GreaterThan(decimal.Zero) && curBase.GreaterThan(decimal.Zero) {
					nextBase = curBase.Mul(nextAmount).Div(curAmount).Round(2)
					if nextBase.GreaterThan(curBase) {
						nextBase = curBase
					}
				}
				item.CommissionAmount = money.FromDecimal(nextAmount)
				item.BaseAmount = money.FromDecimal(nextBase)
				item.DeferredRefundDeduct = money.FromDecimal(decimal.Zero)
				item.WithdrawRequestID = nil
				item.UpdatedAt = now
				if nextAmount.LessThanOrEqual(decimal.Zero) {
					item.Status = constants.AffiliateCommissionStatusRejected
					if strings.TrimSpace(item.InvalidReason) == "" {
						item.InvalidReason = "order_refunded"
					}
					item.ConfirmAt = nil
					item.AvailableAt = nil
				} else {
					item.Status = constants.AffiliateCommissionStatusAvailable
				}
				if err := repoTx.UpdateCommission(&item); err != nil {
					return err
				}
			}
			if len(cleanIDs) > 0 {
				if err := repoTx.BatchUpdateCommissions(cleanIDs, map[string]interface{}{
					"withdraw_request_id": nil,
					"updated_at":          now,
				}); err != nil {
					return err
				}
			}
		} else {
			if req.AffiliateProfileID > 0 {
				if _, err := repoTx.GetProfileByIDForUpdate(req.AffiliateProfileID); err != nil {
					return err
				}
			}
			allRows, err := repoTx.ListCommissionsForWithdrawPayForUpdate(withdrawID)
			if err != nil {
				return err
			}
			req.Status = constants.AffiliateWithdrawStatusPaid
			req.RejectReason = ""
			boundIDs := make([]uint, 0, len(allRows))
			totalDeferred := decimal.Zero
			uncollectedByOrder := make(map[uint]decimal.Decimal)
			siblingsByOrder := make(map[uint][]affiliatedomain.Commission)
			for _, row := range allRows {
				if row.WithdrawRequestID != nil && *row.WithdrawRequestID == withdrawID {
					boundIDs = append(boundIDs, row.ID)
					deduct := row.DeferredRefundDeduct.Decimal.Round(2)
					if deduct.GreaterThan(decimal.Zero) {
						totalDeferred = totalDeferred.Add(deduct)
						uncollectedByOrder[row.OrderID] = uncollectedByOrder[row.OrderID].Add(deduct).Round(2)
					}
					continue
				}
				if row.Status != constants.AffiliateCommissionStatusRejected && row.Status != constants.AffiliateCommissionStatusWithdrawn {
					siblingsByOrder[row.OrderID] = append(siblingsByOrder[row.OrderID], row)
				}
			}
			if totalDeferred.GreaterThan(decimal.Zero) {
				logger.Warnw("affiliate_withdraw_paid_with_refund_warning",
					"withdraw_id", withdrawID,
					"admin_id", adminID,
					"deferred_refund_deduct", totalDeferred.StringFixed(2),
				)
			}
			if err := repoTx.BatchUpdateCommissions(boundIDs, map[string]interface{}{
				"status":                 constants.AffiliateCommissionStatusWithdrawn,
				"deferred_refund_deduct": money.FromDecimal(decimal.Zero),
				"updated_at":             now,
			}); err != nil {
				return err
			}
			for orderID, needShift := range uncollectedByOrder {
				if needShift.LessThanOrEqual(decimal.Zero) {
					continue
				}
				siblings := siblingsByOrder[orderID]
				if len(siblings) == 0 {
					continue
				}
				freeIndices := make([]int, 0, len(siblings))
				frozenIndices := make([]int, 0, len(siblings))
				for i := range siblings {
					if siblings[i].WithdrawRequestID == nil {
						freeIndices = append(freeIndices, i)
					} else {
						frozenIndices = append(frozenIndices, i)
					}
				}
				for idx := len(freeIndices) - 1; idx >= 0 && needShift.GreaterThan(decimal.Zero); idx-- {
					item := siblings[freeIndices[idx]]
					curAmount := item.CommissionAmount.Decimal.Round(2)
					if curAmount.LessThanOrEqual(decimal.Zero) {
						continue
					}
					take := curAmount
					if needShift.LessThan(take) {
						take = needShift
					}
					nextAmount := curAmount.Sub(take).Round(2)
					if nextAmount.IsNegative() {
						nextAmount = decimal.Zero
					}
					curBase := item.BaseAmount.Decimal.Round(2)
					nextBase := decimal.Zero
					if nextAmount.GreaterThan(decimal.Zero) && curBase.GreaterThan(decimal.Zero) {
						nextBase = curBase.Mul(nextAmount).Div(curAmount).Round(2)
						if nextBase.GreaterThan(curBase) {
							nextBase = curBase
						}
					}
					item.CommissionAmount = money.FromDecimal(nextAmount)
					item.BaseAmount = money.FromDecimal(nextBase)
					item.UpdatedAt = now
					if nextAmount.LessThanOrEqual(decimal.Zero) {
						item.Status = constants.AffiliateCommissionStatusRejected
						item.InvalidReason = "order_refunded"
						item.ConfirmAt = nil
						item.AvailableAt = nil
					}
					if err := repoTx.UpdateCommission(&item); err != nil {
						return err
					}
					needShift = needShift.Sub(take).Round(2)
				}
				for idx := len(frozenIndices) - 1; idx >= 0 && needShift.GreaterThan(decimal.Zero); idx-- {
					item := siblings[frozenIndices[idx]]
					curAmount := item.CommissionAmount.Decimal.Round(2)
					curDeduct := item.DeferredRefundDeduct.Decimal.Round(2)
					room := curAmount.Sub(curDeduct).Round(2)
					if room.LessThanOrEqual(decimal.Zero) {
						continue
					}
					add := room
					if needShift.LessThan(add) {
						add = needShift
					}
					item.DeferredRefundDeduct = money.FromDecimal(curDeduct.Add(add).Round(2))
					item.UpdatedAt = now
					if err := repoTx.UpdateCommission(&item); err != nil {
						return err
					}
					needShift = needShift.Sub(add).Round(2)
				}
			}
		}
		return repoTx.UpdateWithdraw(req)
	})
	if err != nil {
		return nil, err
	}
	return s.repo.GetWithdrawByID(withdrawID)
}

func containsWithdrawChannel(channels []string, channel string) bool {
	target := strings.ToLower(strings.TrimSpace(channel))
	if target == "" {
		return false
	}
	for _, item := range channels {
		if strings.ToLower(strings.TrimSpace(item)) == target {
			return true
		}
	}
	return false
}
