package application

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"

	affiliatecontract "github.com/dujiao-next/internal/modules/affiliate/contract"
	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"

	"github.com/dujiao-next/internal/constants"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
)

// HandleOrderPaid 处理订单支付成功后的佣金生成
func (s *Service) HandleOrderPaid(orderID uint) error {
	if orderID == 0 || s.repo == nil || s.orderRepo == nil {
		return nil
	}
	setting, err := s.settings.GetAffiliateSetting()
	if err != nil {
		return err
	}
	if !setting.Enabled {
		return nil
	}

	preOrder, err := s.orderRepo.GetByID(orderID)
	if err != nil {
		return err
	}
	if isOrderUncommissionable(preOrder) {
		return nil
	}
	if preOrder.AffiliateProfileID == nil && strings.TrimSpace(preOrder.AffiliateCode) == "" {
		return nil
	}

	productMap, skuMap, err := s.preloadCommissionCatalog(preOrder)
	if err != nil {
		return err
	}

	if s.orderTxRunner != nil {
		childItemsByID := make(map[uint][]orderdomain.OrderItem, len(preOrder.Children))
		childIDs := make([]uint, 0, len(preOrder.Children))
		for _, child := range preOrder.Children {
			childIDs = append(childIDs, child.ID)
			childItemsByID[child.ID] = child.Items
		}
		return s.orderTxRunner.WithinOrderTransaction(func(tx affiliatecontract.OrderCommissionTx) error {
			lockedOrder, err := tx.GetOrderForUpdate(orderID)
			if err != nil || lockedOrder == nil {
				return err
			}
			lockedOrder.Items = preOrder.Items
			if len(childIDs) > 0 {
				if lockedOrder.RefundedAmount.Decimal.GreaterThan(decimal.Zero) {
					freshChildren, err := tx.GetOrdersByIDs(childIDs)
					if err != nil {
						return err
					}
					for i := range freshChildren {
						freshChildren[i].Items = childItemsByID[freshChildren[i].ID]
					}
					lockedOrder.Children = freshChildren
				} else {
					lockedOrder.Children = preOrder.Children
				}
			}
			return s.createCommissionInOrderTx(tx.Affiliates(), lockedOrder, setting, productMap, skuMap)
		})
	}
	return s.repo.WithinTransaction(func(repoTx affiliatecontract.Store) error {
		return s.createCommissionInOrderTx(repoTx, preOrder, setting, productMap, skuMap)
	})
}

func isOrderUncommissionable(order *orderdomain.Order) bool {
	if order == nil || order.ID == 0 {
		return true
	}
	if order.Status == constants.OrderStatusRefunded || order.Status == constants.OrderStatusCanceled {
		return true
	}
	total := order.TotalAmount.Decimal.Round(2)
	if total.GreaterThan(decimal.Zero) && order.RefundedAmount.Decimal.Round(2).GreaterThanOrEqual(total) {
		return true
	}
	return false
}

func (s *Service) preloadCommissionCatalog(order *orderdomain.Order) (map[uint]productdomain.Product, map[uint]productdomain.ProductSKU, error) {
	productMap := make(map[uint]productdomain.Product)
	skuMap := make(map[uint]productdomain.ProductSKU)
	if order == nil || s.productRepo == nil {
		return productMap, skuMap, nil
	}
	productIDs := collectAffiliateItemIDs(order, func(item orderdomain.OrderItem) uint { return item.ProductID })
	if len(productIDs) == 0 {
		return productMap, skuMap, nil
	}
	products, err := s.productRepo.ListByIDs(productIDs)
	if err != nil {
		return nil, nil, err
	}
	for _, product := range products {
		productMap[product.ID] = product
	}
	skuMap, err = s.loadAffiliateSKUMap(order)
	if err != nil {
		return nil, nil, err
	}
	return productMap, skuMap, nil
}

func (s *Service) createCommissionInOrderTx(
	repoTx affiliatecontract.Store,
	order *orderdomain.Order,
	setting settingsintegration.AffiliateSetting,
	productMap map[uint]productdomain.Product,
	skuMap map[uint]productdomain.ProductSKU,
) error {
	if repoTx == nil || isOrderUncommissionable(order) {
		return nil
	}
	profile, err := resolveAffiliateProfileForOrderTx(repoTx, order)
	if err != nil {
		return err
	}
	if profile == nil || strings.TrimSpace(profile.Status) != constants.AffiliateProfileStatusActive {
		return nil
	}
	if isSelfReferralOrder(order.UserID, order.GuestEmail, profile) {
		return nil
	}

	commissionType := constants.AffiliateCommissionTypeOrder
	existing, err := repoTx.GetCommissionByOrderAndProfile(order.ID, profile.ID, commissionType)
	if err != nil {
		return err
	}
	if existing != nil {
		return nil
	}

	if profile.CommissionCapAmount != nil {
		lockedProfile, err := repoTx.GetProfileByIDForUpdate(profile.ID)
		if err != nil {
			return err
		}
		if lockedProfile == nil || strings.TrimSpace(lockedProfile.Status) != constants.AffiliateProfileStatusActive {
			return nil
		}
		lockedProfile.User = profile.User
		profile = lockedProfile
	}

	calculation := calculateCommissionFromCatalog(order, setting.CommissionRate, profile.CommissionRatePercent, productMap, skuMap)
	if calculation.CommissionAmount.LessThanOrEqual(decimal.Zero) || calculation.Snapshot == nil {
		return nil
	}

	cappedInitial := calculation.CommissionAmount
	if profile.OrderCommissionCapAmount != nil {
		orderCap := profile.OrderCommissionCapAmount.Decimal.Round(2)
		if orderCap.GreaterThan(decimal.Zero) && cappedInitial.GreaterThan(orderCap) {
			cappedInitial = orderCap
		}
	}
	if profile.CommissionCapAmount != nil {
		cumCap := profile.CommissionCapAmount.Decimal.Round(2)
		if cumCap.LessThanOrEqual(decimal.Zero) {
			return nil
		}
		usedTotal, err := repoTx.SumActiveCommissionUsageByProfile(profile.ID)
		if err != nil {
			return err
		}
		remainingQuota := cumCap.Sub(usedTotal).Round(2)
		if remainingQuota.LessThanOrEqual(decimal.Zero) {
			return nil
		}
		if cappedInitial.GreaterThan(remainingQuota) {
			cappedInitial = remainingQuota
		}
	}
	if cappedInitial.LessThanOrEqual(decimal.Zero) {
		return nil
	}
	calculation.Snapshot.InitialCommission = money.FromDecimal(cappedInitial)

	targetCommission := computeTargetCommission(calculation.Snapshot, order)
	if targetCommission.LessThanOrEqual(decimal.Zero) {
		return nil
	}

	baseAmount := calculation.BaseAmount
	if targetCommission.LessThan(cappedInitial) && cappedInitial.GreaterThan(decimal.Zero) {
		baseAmount = baseAmount.Mul(targetCommission).Div(cappedInitial).Round(2)
	}

	paidAt := time.Now()
	if order.PaidAt != nil {
		paidAt = *order.PaidAt
	}
	status := constants.AffiliateCommissionStatusPendingConfirm
	var confirmAt *time.Time
	var availableAt *time.Time
	if setting.ConfirmDays <= 0 {
		status = constants.AffiliateCommissionStatusAvailable
		availableAt = &paidAt
	} else {
		t := paidAt.Add(time.Duration(setting.ConfirmDays) * 24 * time.Hour)
		confirmAt = &t
	}

	commission := &affiliatedomain.Commission{
		AffiliateProfileID: profile.ID,
		OrderID:            order.ID,
		CommissionType:     commissionType,
		BaseAmount:         money.FromDecimal(baseAmount),
		RatePercent:        money.FromDecimal(calculation.RatePercent),
		CommissionAmount:   money.FromDecimal(targetCommission),
		RateSource:         calculation.RateSource,
		CommissionSnapshot: calculation.Snapshot,
		Status:             status,
		ConfirmAt:          confirmAt,
		AvailableAt:        availableAt,
	}
	return repoTx.CreateCommission(commission)
}

// ConfirmDueCommissions 将到期佣金转可提现
func (s *Service) ConfirmDueCommissions(now time.Time) error {
	if s.repo == nil {
		return nil
	}
	_, err := s.repo.MarkPendingCommissionsAvailable(now, now)
	return err
}

// HandleOrderCanceled 处理订单取消/退款后的佣金逆向
func (s *Service) HandleOrderCanceled(orderID uint, reason string) error {
	if orderID == 0 || s.repo == nil {
		return nil
	}
	rows, err := s.repo.ListCommissionsByOrder(orderID, []string{
		constants.AffiliateCommissionStatusPendingConfirm,
		constants.AffiliateCommissionStatusAvailable,
	})
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}

	now := time.Now()
	reasonText := strings.TrimSpace(reason)
	if reasonText == "" {
		reasonText = "order_canceled"
	}
	for i := range rows {
		item := rows[i]
		if item.WithdrawRequestID != nil {
			continue
		}
		item.Status = constants.AffiliateCommissionStatusRejected
		item.InvalidReason = reasonText
		item.UpdatedAt = now
		if err := s.repo.UpdateCommission(&item); err != nil {
			return err
		}
	}
	return nil
}

// ReconcileOrderCommission idempotently converges all non-deleted commission rows of a root order to the snapshot target.
func (s *Service) ReconcileOrderCommission(
	repoTx affiliatecontract.Store,
	rootOrder *orderdomain.Order,
	reason string,
) error {
	if repoTx == nil || rootOrder == nil || rootOrder.ID == 0 {
		return nil
	}
	if rootOrder.AffiliateProfileID != nil && *rootOrder.AffiliateProfileID > 0 {
		if _, err := repoTx.GetProfileByIDForUpdate(*rootOrder.AffiliateProfileID); err != nil {
			return err
		}
	}
	rows, err := repoTx.ListCommissionsByOrderForUpdate(rootOrder.ID, nil)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}

	now := time.Now()
	reasonText := strings.TrimSpace(reason)
	if reasonText == "" {
		reasonText = "order_refunded"
	}

	profileOrder := make([]uint, 0, 1)
	grouped := make(map[uint][]affiliatedomain.Commission, 1)
	for _, row := range rows {
		if _, ok := grouped[row.AffiliateProfileID]; !ok {
			profileOrder = append(profileOrder, row.AffiliateProfileID)
		}
		grouped[row.AffiliateProfileID] = append(grouped[row.AffiliateProfileID], row)
	}

	for _, profileID := range profileOrder {
		group := grouped[profileID]
		var snapshot *affiliatedomain.CommissionSnapshot
		for i := range group {
			if group[i].CommissionSnapshot != nil {
				snapshot = group[i].CommissionSnapshot
				break
			}
		}
		if snapshot == nil {
			continue
		}

		targetCommission := computeTargetCommission(snapshot, rootOrder)

		paidSum := decimal.Zero
		freeSum := decimal.Zero
		frozenNetSum := decimal.Zero
		freeIndices := make([]int, 0, len(group))
		frozenIndices := make([]int, 0, len(group))

		for i := range group {
			row := group[i]
			if row.Status == constants.AffiliateCommissionStatusRejected {
				continue
			}
			amount := row.CommissionAmount.Decimal.Round(2)
			if row.Status == constants.AffiliateCommissionStatusWithdrawn {
				paidSum = paidSum.Add(amount)
				continue
			}
			if row.WithdrawRequestID != nil {
				deduct := row.DeferredRefundDeduct.Decimal.Round(2)
				net := amount.Sub(deduct).Round(2)
				if net.IsNegative() {
					net = decimal.Zero
				}
				frozenNetSum = frozenNetSum.Add(net)
				frozenIndices = append(frozenIndices, i)
				continue
			}
			freeSum = freeSum.Add(amount)
			freeIndices = append(freeIndices, i)
		}

		currentNetSum := paidSum.Add(freeSum).Add(frozenNetSum).Round(2)
		needDeduct := currentNetSum.Sub(targetCommission).Round(2)
		if needDeduct.LessThanOrEqual(decimal.Zero) {
			continue
		}

		for idx := len(freeIndices) - 1; idx >= 0 && needDeduct.GreaterThan(decimal.Zero); idx-- {
			item := group[freeIndices[idx]]
			curAmount := item.CommissionAmount.Decimal.Round(2)
			if curAmount.LessThanOrEqual(decimal.Zero) {
				item.Status = constants.AffiliateCommissionStatusRejected
				item.InvalidReason = reasonText
				item.ConfirmAt = nil
				item.AvailableAt = nil
				item.UpdatedAt = now
				if err := repoTx.UpdateCommission(&item); err != nil {
					return err
				}
				continue
			}

			take := curAmount
			if needDeduct.LessThan(take) {
				take = needDeduct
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
				item.InvalidReason = reasonText
				item.ConfirmAt = nil
				item.AvailableAt = nil
			}
			if err := repoTx.UpdateCommission(&item); err != nil {
				return err
			}
			needDeduct = needDeduct.Sub(take).Round(2)
		}

		for idx := len(frozenIndices) - 1; idx >= 0 && needDeduct.GreaterThan(decimal.Zero); idx-- {
			item := group[frozenIndices[idx]]
			curAmount := item.CommissionAmount.Decimal.Round(2)
			curDeduct := item.DeferredRefundDeduct.Decimal.Round(2)
			room := curAmount.Sub(curDeduct).Round(2)
			if room.LessThanOrEqual(decimal.Zero) {
				continue
			}
			add := room
			if needDeduct.LessThan(add) {
				add = needDeduct
			}
			item.DeferredRefundDeduct = money.FromDecimal(curDeduct.Add(add).Round(2))
			item.UpdatedAt = now
			if err := repoTx.UpdateCommission(&item); err != nil {
				return err
			}
			needDeduct = needDeduct.Sub(add).Round(2)
		}
	}
	return nil
}

// HandleOrderRefunded 使用调用方提供的事务 Store 处理退款后的佣金回滚。
func (s *Service) HandleOrderRefunded(
	repoTx affiliatecontract.Store,
	order *orderdomain.Order,
	_ decimal.Decimal,
	_ decimal.Decimal,
	reason string,
) error {
	return s.ReconcileOrderCommission(repoTx, order, reason)
}

func computeTargetCommission(snapshot *affiliatedomain.CommissionSnapshot, rootOrder *orderdomain.Order) decimal.Decimal {
	if snapshot == nil || rootOrder == nil {
		return decimal.Zero
	}
	if rootOrder.Status == constants.OrderStatusCanceled || rootOrder.Status == constants.OrderStatusRefunded {
		return decimal.Zero
	}
	rootTotal := rootOrder.TotalAmount.Decimal.Round(2)
	rootRefunded := rootOrder.RefundedAmount.Decimal.Round(2)
	if rootRefunded.IsNegative() {
		rootRefunded = decimal.Zero
	}
	if rootTotal.GreaterThan(decimal.Zero) && rootRefunded.GreaterThanOrEqual(rootTotal) {
		return decimal.Zero
	}
	initial := snapshot.InitialCommission.Decimal.Round(2)
	if initial.LessThanOrEqual(decimal.Zero) || len(snapshot.Items) == 0 {
		return decimal.Zero
	}
	if rootTotal.LessThanOrEqual(decimal.Zero) {
		if rootRefunded.GreaterThan(decimal.Zero) {
			return decimal.Zero
		}
		return initial
	}

	isBaselineRootOnly := snapshot.BaselineRootRefunded.Decimal.GreaterThan(decimal.Zero) ||
		(len(snapshot.Items) == 1 && snapshot.Items[0].OrderID == rootOrder.ID && len(rootOrder.Children) > 0)
	if isBaselineRootOnly {
		item := snapshot.Items[0]
		itemTotal := item.OrderTotal.Decimal.Round(2)
		if itemTotal.LessThanOrEqual(decimal.Zero) {
			return decimal.Zero
		}
		deltaSinceBaseline := rootRefunded.Sub(snapshot.BaselineRootRefunded.Decimal.Round(2))
		if deltaSinceBaseline.IsNegative() {
			deltaSinceBaseline = decimal.Zero
		}
		remaining := itemTotal.Sub(deltaSinceBaseline)
		if remaining.LessThanOrEqual(decimal.Zero) {
			return decimal.Zero
		}
		target := initial.Mul(remaining).Div(itemTotal).Round(2)
		if target.GreaterThan(initial) {
			return initial
		}
		if target.IsNegative() {
			return decimal.Zero
		}
		return target
	}

	uncappedRemaining := decimal.Zero
	if len(rootOrder.Children) == 0 {
		netRemaining := rootTotal.Sub(rootRefunded)
		if netRemaining.LessThanOrEqual(decimal.Zero) {
			return decimal.Zero
		}
		for _, item := range snapshot.Items {
			itemTotal := item.OrderTotal.Decimal.Round(2)
			if itemTotal.LessThanOrEqual(decimal.Zero) {
				continue
			}
			ratio := netRemaining.Div(itemTotal)
			if ratio.GreaterThan(decimal.NewFromInt(1)) {
				ratio = decimal.NewFromInt(1)
			}
			uncappedRemaining = uncappedRemaining.Add(item.Commission.Decimal.Mul(ratio))
		}
	} else {
		sumChildRefunded := decimal.Zero
		childRemainingTotal := decimal.Zero
		childRemaining := make(map[uint]decimal.Decimal, len(rootOrder.Children))
		for _, child := range rootOrder.Children {
			cRef := child.RefundedAmount.Decimal.Round(2)
			if cRef.IsNegative() {
				cRef = decimal.Zero
			}
			sumChildRefunded = sumChildRefunded.Add(cRef)
			rem := child.TotalAmount.Decimal.Round(2).Sub(cRef)
			if rem.IsNegative() {
				rem = decimal.Zero
			}
			childRemaining[child.ID] = rem
			childRemainingTotal = childRemainingTotal.Add(rem)
		}
		parentDirectRefunded := rootRefunded.Sub(sumChildRefunded)
		if parentDirectRefunded.IsNegative() {
			parentDirectRefunded = decimal.Zero
		}
		if childRemainingTotal.LessThanOrEqual(parentDirectRefunded) {
			return decimal.Zero
		}
		parentFactor := decimal.NewFromInt(1).Sub(parentDirectRefunded.Div(childRemainingTotal))
		for _, item := range snapshot.Items {
			itemTotal := item.OrderTotal.Decimal.Round(2)
			if itemTotal.LessThanOrEqual(decimal.Zero) {
				continue
			}
			rem := childRemaining[item.OrderID]
			if rem.LessThanOrEqual(decimal.Zero) {
				continue
			}
			ratio := rem.Div(itemTotal).Mul(parentFactor)
			if ratio.GreaterThan(decimal.NewFromInt(1)) {
				ratio = decimal.NewFromInt(1)
			}
			uncappedRemaining = uncappedRemaining.Add(item.Commission.Decimal.Mul(ratio))
		}
	}

	uncappedTotal := snapshot.UncappedTotal.Decimal.Round(2)
	target := uncappedRemaining
	if uncappedTotal.GreaterThan(decimal.Zero) && initial.LessThan(uncappedTotal) {
		target = uncappedRemaining.Mul(initial).Div(uncappedTotal)
	}
	target = target.Round(2)
	if target.IsNegative() {
		return decimal.Zero
	}
	if target.GreaterThan(initial) {
		return initial
	}
	return target
}

func resolveAffiliateProfileForOrderTx(repoTx affiliatecontract.Store, order *orderdomain.Order) (*affiliatedomain.Profile, error) {
	if order == nil || repoTx == nil {
		return nil, nil
	}
	if order.AffiliateProfileID != nil && *order.AffiliateProfileID > 0 {
		return repoTx.GetProfileByID(*order.AffiliateProfileID)
	}
	if strings.TrimSpace(order.AffiliateCode) != "" {
		return repoTx.GetProfileByCode(order.AffiliateCode)
	}
	return nil, nil
}

// ResolveAffiliateRate 按 SKU → 商品 → 全站 的优先级解析返利比例（百分比）。
func ResolveAffiliateRate(skuRate, productRate *money.Amount, globalRate decimal.Decimal) decimal.Decimal {
	rate, _ := ResolveAffiliateRateWithSource(skuRate, productRate, nil, globalRate)
	return rate
}

// ResolveAffiliateRateWithSource resolves the effective commission rate and source.
// Explicit 0% on product or SKU always disables commission; otherwise a configured
// promoter exclusive rate overrides product/SKU/global rates (Plan A).
func ResolveAffiliateRateWithSource(skuRate, productRate, profileRate *money.Amount, globalRate decimal.Decimal) (decimal.Decimal, string) {
	if productRate != nil && clampAffiliateRate(productRate.Decimal).IsZero() {
		return decimal.Zero, "product"
	}
	if skuRate != nil && clampAffiliateRate(skuRate.Decimal).IsZero() {
		return decimal.Zero, "sku"
	}
	if profileRate != nil {
		return clampAffiliateRate(profileRate.Decimal), "profile"
	}
	if skuRate != nil {
		return clampAffiliateRate(skuRate.Decimal), "sku"
	}
	if productRate != nil {
		return clampAffiliateRate(productRate.Decimal), "product"
	}
	return clampAffiliateRate(globalRate), "global"
}

// clampAffiliateRate 把比例限制在 0-100 并保留两位小数。
func clampAffiliateRate(rate decimal.Decimal) decimal.Decimal {
	rate = rate.Round(2)
	if rate.LessThan(decimal.Zero) {
		return decimal.Zero
	}
	if rate.GreaterThan(decimal.NewFromInt(100)) {
		return decimal.NewFromInt(100)
	}
	return rate
}

type commissionCalculation struct {
	BaseAmount       decimal.Decimal
	CommissionAmount decimal.Decimal
	RatePercent      decimal.Decimal
	RateSource       string
	Snapshot         *affiliatedomain.CommissionSnapshot
}

func calculateCommissionFromCatalog(
	order *orderdomain.Order,
	globalCommissionRate float64,
	profileRate *money.Amount,
	productMap map[uint]productdomain.Product,
	skuMap map[uint]productdomain.ProductSKU,
) commissionCalculation {
	result := commissionCalculation{}
	if order == nil || len(productMap) == 0 {
		return result
	}

	globalRate := decimal.NewFromFloat(globalCommissionRate).Round(2)
	targetOrders := order.Children
	if len(targetOrders) == 0 {
		targetOrders = []orderdomain.Order{*order}
	}

	baseTotal := decimal.Zero
	commissionRaw := decimal.Zero
	snapshotItems := make([]affiliatedomain.CommissionSnapshotItem, 0, len(targetOrders))
	rateSource := ""

	for _, current := range targetOrders {
		subBase := decimal.Zero
		subCommRaw := decimal.Zero
		for _, item := range current.Items {
			product, ok := productMap[item.ProductID]
			if !ok {
				continue
			}
			payable := item.TotalPrice.Decimal.Sub(item.CouponDiscount.Decimal).Round(2)
			if payable.LessThanOrEqual(decimal.Zero) {
				continue
			}
			var skuRate *money.Amount
			if item.SKUID > 0 {
				if sku, exists := skuMap[item.SKUID]; exists {
					skuRate = sku.AffiliateRatePercent
				}
			}
			rate, source := ResolveAffiliateRateWithSource(skuRate, product.AffiliateRatePercent, profileRate, globalRate)
			if rate.LessThanOrEqual(decimal.Zero) {
				continue
			}
			if rateSource == "" {
				rateSource = source
			} else if rateSource != source {
				rateSource = "mixed"
			}
			subBase = subBase.Add(payable)
			subCommRaw = subCommRaw.Add(payable.Mul(rate).Div(decimal.NewFromInt(100)))
		}
		if subCommRaw.LessThanOrEqual(decimal.Zero) {
			continue
		}
		baseTotal = baseTotal.Add(subBase)
		commissionRaw = commissionRaw.Add(subCommRaw)
		subBaseRounded := subBase.Round(2)
		subCommRounded := subCommRaw.Round(2)
		subRate := decimal.Zero
		if subBaseRounded.GreaterThan(decimal.Zero) {
			subRate = subCommRaw.Div(subBaseRounded).Mul(decimal.NewFromInt(100)).Round(2)
		}
		itemOrderTotal := current.TotalAmount.Decimal.Round(2)
		if itemOrderTotal.LessThanOrEqual(decimal.Zero) {
			itemOrderTotal = subBaseRounded
		}
		snapshotItems = append(snapshotItems, affiliatedomain.CommissionSnapshotItem{
			OrderID:     current.ID,
			OrderTotal:  money.FromDecimal(itemOrderTotal),
			BaseAmount:  money.FromDecimal(subBaseRounded),
			RatePercent: money.FromDecimal(subRate),
			Commission:  money.FromDecimal(subCommRounded),
		})
	}

	baseTotal = baseTotal.Round(2)
	commissionTotal := commissionRaw.Round(2)
	if commissionTotal.LessThanOrEqual(decimal.Zero) || len(snapshotItems) == 0 {
		return result
	}

	sumItems := decimal.Zero
	for _, it := range snapshotItems {
		sumItems = sumItems.Add(it.Commission.Decimal)
	}
	if diff := commissionTotal.Sub(sumItems).Round(2); !diff.IsZero() {
		last := &snapshotItems[len(snapshotItems)-1]
		adjusted := last.Commission.Decimal.Add(diff).Round(2)
		if adjusted.IsNegative() {
			adjusted = decimal.Zero
		}
		last.Commission = money.FromDecimal(adjusted)
	}

	result.BaseAmount = baseTotal
	result.CommissionAmount = commissionTotal
	result.RateSource = rateSource
	if baseTotal.GreaterThan(decimal.Zero) {
		result.RatePercent = commissionRaw.Div(baseTotal).Mul(decimal.NewFromInt(100)).Round(2)
	}
	result.Snapshot = &affiliatedomain.CommissionSnapshot{
		BaselineRootRefunded: money.FromDecimal(decimal.Zero),
		InitialCommission:    money.FromDecimal(commissionTotal),
		UncappedTotal:        money.FromDecimal(commissionTotal),
		Items:                snapshotItems,
	}
	return result
}

// loadAffiliateSKUMap 批量读取订单项引用的 SKU，用于解析 SKU 级返利比例。
// 仅当订单中出现具体 SKU 时才查询；缺失的 SKU（已删除）会回退到商品级比例。
func (s *Service) loadAffiliateSKUMap(order *orderdomain.Order) (map[uint]productdomain.ProductSKU, error) {
	if order == nil || s.skuRepo == nil {
		return map[uint]productdomain.ProductSKU{}, nil
	}
	skuIDs := collectAffiliateItemIDs(order, func(item orderdomain.OrderItem) uint { return item.SKUID })
	if len(skuIDs) == 0 {
		return map[uint]productdomain.ProductSKU{}, nil
	}
	skus, err := s.skuRepo.ListByIDs(skuIDs)
	if err != nil {
		return nil, err
	}
	result := make(map[uint]productdomain.ProductSKU, len(skus))
	for _, sku := range skus {
		result[sku.ID] = sku
	}
	return result, nil
}

// collectAffiliateItemIDs 收集订单（含子订单）订单项里去重后的非零 ID，pick 决定取商品 ID 还是 SKU ID。
func collectAffiliateItemIDs(order *orderdomain.Order, pick func(orderdomain.OrderItem) uint) []uint {
	if order == nil {
		return nil
	}
	ids := make([]uint, 0)
	seen := make(map[uint]struct{})
	appendItem := func(item orderdomain.OrderItem) {
		id := pick(item)
		if id == 0 {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, item := range order.Items {
		appendItem(item)
	}
	for _, child := range order.Children {
		for _, item := range child.Items {
			appendItem(item)
		}
	}
	return ids
}

func buildSplitCommissionType() string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		panic(err)
	}
	return affiliateSplitTypePrefix + hex.EncodeToString(buf[:])
}
