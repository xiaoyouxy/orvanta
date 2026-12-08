package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/shopspring/decimal"
)

// CreateRenewOrder 为注册会员创建单个或同连接批量静态 IP 续费订单，复用标准支付与采购链路。
func (s *Service) CreateRenewOrder(_ context.Context, input staticipcontract.CreateRenewOrderInput) (*domain.RenewOrderView, error) {
	if input.UserID == 0 {
		return nil, staticipcontract.ErrForbidden
	}
	if s.orderCreator == nil {
		return nil, staticipcontract.ErrRenewOrderCreateFailed
	}
	if input.RenewPlanID == 0 || len(input.InstanceIDs) == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}

	uniqueIDs, err := dedupePositiveIDs(input.InstanceIDs)
	if err != nil {
		return nil, err
	}

	loaded, err := s.instances.ListByIDs(uniqueIDs)
	if err != nil {
		return nil, err
	}
	byID := make(map[uint]domain.Instance, len(loaded))
	for _, inst := range loaded {
		byID[inst.ID] = inst
	}

	ordered := make([]domain.Instance, 0, len(uniqueIDs))
	var connID uint
	for _, id := range uniqueIDs {
		inst, exists := byID[id]
		if !exists || inst.UserID != input.UserID {
			return nil, staticipcontract.ErrNotFound
		}
		if inst.ConnectionID == 0 {
			return nil, staticipcontract.ErrConnectionNotFound
		}
		if connID == 0 {
			connID = inst.ConnectionID
		} else if inst.ConnectionID != connID {
			return nil, staticipcontract.ErrRenewCrossConnection
		}
		if inst.Status == constants.StaticIPStatusFailed || inst.Status == constants.StaticIPStatusReleased {
			return nil, staticipcontract.ErrInstanceNotRenewable
		}
		ordered = append(ordered, inst)
	}

	conn, err := s.bindings.GetConnectionSummary(connID)
	if err != nil {
		return nil, err
	}
	if conn == nil {
		return nil, staticipcontract.ErrConnectionNotFound
	}
	caps := upstream.ProtocolCapabilities(conn.Protocol)
	if !caps.SupportsRenew {
		return nil, staticipcontract.ErrConnectionUnsupported
	}
	if conn.Status == constants.ConnectionStatusDisabled || !conn.AllowRenew {
		return nil, staticipcontract.ErrRenewNotAllowed
	}

	now := time.Now().UTC()
	cutoff := time.Duration(caps.RenewCutoffMinutes) * time.Minute
	for _, inst := range ordered {
		if !caps.SupportsExpiredRenew && inst.Status == constants.StaticIPStatusExpired {
			return nil, fmt.Errorf("%w: expired instance cannot be renewed", staticipcontract.ErrInstanceNotRenewable)
		}
		if inst.ExpireAt != nil && !inst.ExpireAt.IsZero() {
			expireAt := inst.ExpireAt.UTC()
			if !caps.SupportsExpiredRenew && !now.Before(expireAt) {
				return nil, fmt.Errorf("%w: expired instance cannot be renewed", staticipcontract.ErrInstanceNotRenewable)
			}
			if caps.RenewCutoffMinutes > 0 && !now.Add(cutoff).Before(expireAt) {
				return nil, fmt.Errorf("%w: renew cutoff window closed", staticipcontract.ErrInstanceNotRenewable)
			}
		}
	}

	plan, err := s.renewPlans.GetByID(input.RenewPlanID)
	if err != nil {
		return nil, err
	}
	if plan == nil || !plan.IsActive || plan.DurationDays <= 0 || !plan.PriceAmount.Decimal.GreaterThan(decimal.Zero) {
		return nil, staticipcontract.ErrInvalidRenewPlan
	}
	if plan.ConnectionID != connID {
		return nil, staticipcontract.ErrRenewPlanMismatch
	}

	externalIDs := make([]string, 0, len(ordered))
	for _, inst := range ordered {
		if !instanceMatchesRenewPlan(inst, *plan) {
			return nil, staticipcontract.ErrRenewPlanMismatch
		}
		extID := strings.TrimSpace(inst.ExternalInstanceID)
		if extID == "" {
			return nil, staticipcontract.ErrInvalidInput
		}
		externalIDs = append(externalIDs, extID)
	}

	qty := len(ordered)
	unitPrice := plan.PriceAmount
	totalAmount := money.FromDecimal(unitPrice.Decimal.Mul(decimal.NewFromInt(int64(qty))).Round(roundScale))
	unitCost := money.FromDecimal(ConvertCostPrice(plan.UpstreamPrice.Decimal, conn.ExchangeRate))

	currency := strings.ToUpper(strings.TrimSpace(plan.Currency))
	if currency == "" {
		currency = s.resolveSiteCurrency()
	}

	localProductID := plan.LocalProductID
	if localProductID == 0 {
		localProductID = ordered[0].LocalProductID
	}
	localSKUID := plan.LocalSKUID
	if localSKUID == 0 {
		localSKUID = ordered[0].LocalSKUID
	}

	titleJSON := buildRenewOrderTitleJSON(plan.Name, plan.DurationDays, qty)
	skuSnapshotJSON := jsonmap.JSON{
		"action":                constants.ProcurementActionRenew,
		"connection_id":         connID,
		"renew_plan_id":         plan.ID,
		"renew_plan_name":       plan.Name,
		"provider_plan_id":      plan.ProviderPlanID,
		"duration_days":         plan.DurationDays,
		"target_instance_ids":   uniqueIDs,
		"external_instance_ids": externalIDs,
	}

	created, err := s.orderCreator.CreateRenewOrder(staticipcontract.CreateRenewOrderCommand{
		UserID:              input.UserID,
		ConnectionID:        connID,
		LocalProductID:      localProductID,
		LocalSKUID:          localSKUID,
		RenewPlanID:         plan.ID,
		RenewPlanName:       plan.Name,
		ProviderPlanID:      plan.ProviderPlanID,
		DurationDays:        plan.DurationDays,
		InstanceIDs:         uniqueIDs,
		ExternalInstanceIDs: externalIDs,
		Quantity:            qty,
		UnitPrice:           unitPrice,
		UnitCost:            unitCost,
		TotalAmount:         totalAmount,
		Currency:            currency,
		ClientIP:            strings.TrimSpace(input.ClientIP),
		AffiliateCode:       strings.TrimSpace(input.AffiliateCode),
		AffiliateVisitorKey: strings.TrimSpace(input.AffiliateVisitorKey),
		SkipAffiliate:       input.SkipAffiliate,
		TitleJSON:           titleJSON,
		SKUSnapshotJSON:     skuSnapshotJSON,
	})
	if err != nil {
		if errors.Is(err, staticipcontract.ErrInstanceOperationPending) {
			return nil, staticipcontract.ErrInstanceOperationPending
		}
		return nil, err
	}

	return &domain.RenewOrderView{
		OrderID:        created.OrderID,
		OrderNo:        created.OrderNo,
		OperationID:    created.OperationID,
		ConnectionID:   connID,
		RenewPlanID:    plan.ID,
		ProviderPlanID: plan.ProviderPlanID,
		DurationDays:   plan.DurationDays,
		InstanceIDs:    uniqueIDs,
		Quantity:       qty,
		UnitPrice:      unitPrice,
		TotalAmount:    totalAmount,
		Currency:       currency,
		Status:         created.Status,
		ExpiresAt:      created.ExpiresAt,
	}, nil
}

// QuoteBandwidthChange 在纯本地 DB 读取下试算静态 IP 带宽升配差价，零上游 HTTP 调用。
func (s *Service) QuoteBandwidthChange(userID, instanceID uint, targetMbps int) (*domain.BandwidthChangeQuoteView, error) {
	_, _, quote, err := s.quoteBandwidthChangeDetail(userID, instanceID, targetMbps)
	if err != nil {
		return nil, err
	}
	return quote, nil
}

// CreateBandwidthChangeOrder 为注册会员创建单条静态 IP 升配带宽订单，复用标准支付与采购链路。
func (s *Service) CreateBandwidthChangeOrder(_ context.Context, input staticipcontract.CreateBandwidthChangeOrderInput) (*staticipcontract.BandwidthChangeOrderView, error) {
	if input.UserID == 0 {
		return nil, staticipcontract.ErrForbidden
	}
	if s.orderCreator == nil {
		return nil, staticipcontract.ErrRenewOrderCreateFailed
	}
	inst, conn, quote, err := s.quoteBandwidthChangeDetail(input.UserID, input.InstanceID, input.TargetMbps)
	if err != nil {
		return nil, err
	}
	extID := strings.TrimSpace(inst.ExternalInstanceID)
	if extID == "" {
		return nil, staticipcontract.ErrInvalidInput
	}

	unitCost := money.FromDecimal(ConvertCostPrice(quote.UpstreamPrice.Decimal, conn.ExchangeRate))
	titleJSON := buildBandwidthChangeOrderTitleJSON(inst.Mbps, input.TargetMbps)
	skuSnapshotJSON := jsonmap.JSON{
		"action":               constants.ProcurementActionChangeBandwidth,
		"connection_id":        inst.ConnectionID,
		"instance_id":          inst.ID,
		"external_instance_id": extID,
		"previous_mbps":        inst.Mbps,
		"target_mbps":          input.TargetMbps,
		"next_spec_key":        quote.NextSpecKey,
		"remaining_days":       quote.RemainingDays,
		"step_mbps":            quote.StepMbps,
		"steps":                quote.Steps,
	}
	resultMeta := jsonmap.JSON{
		"previous_mbps":  inst.Mbps,
		"target_mbps":    input.TargetMbps,
		"next_spec_key":  quote.NextSpecKey,
		"remaining_days": quote.RemainingDays,
		"step_mbps":      quote.StepMbps,
		"steps":          quote.Steps,
	}

	created, err := s.orderCreator.CreateRenewOrder(staticipcontract.CreateRenewOrderCommand{
		UserID:              input.UserID,
		ConnectionID:        inst.ConnectionID,
		ActionType:          constants.ProcurementActionChangeBandwidth,
		LocalProductID:      inst.LocalProductID,
		LocalSKUID:          inst.LocalSKUID,
		InstanceIDs:         []uint{inst.ID},
		ExternalInstanceIDs: []string{extID},
		Quantity:            1,
		UnitPrice:           quote.PriceAmount,
		UnitCost:            unitCost,
		TotalAmount:         quote.PriceAmount,
		Currency:            quote.Currency,
		ClientIP:            strings.TrimSpace(input.ClientIP),
		AffiliateCode:       strings.TrimSpace(input.AffiliateCode),
		AffiliateVisitorKey: strings.TrimSpace(input.AffiliateVisitorKey),
		SkipAffiliate:       input.SkipAffiliate,
		TitleJSON:           titleJSON,
		SKUSnapshotJSON:     skuSnapshotJSON,
		ResultMeta:          resultMeta,
	})
	if err != nil {
		if errors.Is(err, staticipcontract.ErrInstanceOperationPending) {
			return nil, staticipcontract.ErrInstanceOperationPending
		}
		return nil, err
	}

	return &staticipcontract.BandwidthChangeOrderView{
		OrderID:       created.OrderID,
		OrderNo:       created.OrderNo,
		OperationID:   created.OperationID,
		InstanceID:    inst.ID,
		ConnectionID:  inst.ConnectionID,
		CurrentMbps:   inst.Mbps,
		TargetMbps:    input.TargetMbps,
		StepMbps:      quote.StepMbps,
		Steps:         quote.Steps,
		NextSpecKey:   quote.NextSpecKey,
		RemainingDays: quote.RemainingDays,
		TotalAmount:   quote.PriceAmount,
		Currency:      quote.Currency,
		Status:        created.Status,
		ExpiresAt:     created.ExpiresAt,
	}, nil
}

func (s *Service) quoteBandwidthChangeDetail(userID, instanceID uint, targetMbps int) (*domain.Instance, *staticipcontract.ConnectionSummary, *domain.BandwidthChangeQuoteView, error) {
	if userID == 0 {
		return nil, nil, nil, staticipcontract.ErrForbidden
	}
	if instanceID == 0 || targetMbps <= 0 {
		return nil, nil, nil, staticipcontract.ErrInvalidInput
	}

	inst, err := s.instances.GetByID(instanceID)
	if err != nil {
		return nil, nil, nil, err
	}
	if inst == nil || inst.UserID != userID {
		return nil, nil, nil, staticipcontract.ErrNotFound
	}
	if inst.Status != constants.StaticIPStatusActive && inst.Status != constants.StaticIPStatusExpiringSoon {
		return nil, nil, nil, staticipcontract.ErrBandwidthChangeNotAllowed
	}
	now := time.Now().UTC()
	if inst.ExpireAt == nil || inst.ExpireAt.IsZero() || !now.Before(inst.ExpireAt.UTC()) {
		return nil, nil, nil, staticipcontract.ErrBandwidthChangeNotAllowed
	}
	if inst.Mbps <= 0 {
		return nil, nil, nil, staticipcontract.ErrBandwidthChangeNotAllowed
	}

	conn, err := s.bindings.GetConnectionSummary(inst.ConnectionID)
	if err != nil {
		return nil, nil, nil, err
	}
	if conn == nil {
		return nil, nil, nil, staticipcontract.ErrConnectionNotFound
	}
	protocol := strings.TrimSpace(inst.ProviderProtocol)
	if protocol == "" {
		protocol = strings.TrimSpace(conn.Protocol)
	}
	if !upstream.ProtocolCapabilities(protocol).SupportsChangeBandwidth {
		return nil, nil, nil, staticipcontract.ErrBandwidthChangeUnsupported
	}
	if conn.Status != constants.ConnectionStatusActive {
		return nil, nil, nil, staticipcontract.ErrBandwidthChangeNotAllowed
	}

	cfg := conn.PricingConfig
	if cfg.BandwidthStepMbps <= 0 || !cfg.BandwidthStepUpstreamPrice.GreaterThan(decimal.Zero) {
		return nil, nil, nil, staticipcontract.ErrBandwidthStepNotConfigured
	}
	if targetMbps <= inst.Mbps || (targetMbps-inst.Mbps)%cfg.BandwidthStepMbps != 0 {
		return nil, nil, nil, staticipcontract.ErrBandwidthTargetInvalid
	}

	nextSpecKey := domain.BuildMigratedSpecKey(inst.SpecKey, targetMbps)
	if nextSpecKey == "" || nextSpecKey == strings.TrimSpace(inst.SpecKey) {
		return nil, nil, nil, staticipcontract.ErrBandwidthTargetPlanMissing
	}
	targetPlans, err := s.renewPlans.ListActiveByConnectionAndSpecKey(inst.ConnectionID, nextSpecKey)
	if err != nil {
		return nil, nil, nil, err
	}
	var validPlan *domain.RenewPlan
	for i := range targetPlans {
		if targetPlans[i].DurationDays > 0 && targetPlans[i].PriceAmount.Decimal.GreaterThan(decimal.Zero) {
			validPlan = &targetPlans[i]
			break
		}
	}
	if validPlan == nil {
		return nil, nil, nil, staticipcontract.ErrBandwidthTargetPlanMissing
	}

	steps, remainingDays, upstreamPrice, localPrice := CalculateBandwidthUpgradeQuote(
		inst.Mbps,
		targetMbps,
		cfg.BandwidthStepMbps,
		cfg.BandwidthStepUpstreamPrice,
		inst.ExpireAt.UTC(),
		now,
		conn.ExchangeRate,
		conn.PriceMarkupPercent,
		conn.PriceRoundingMode,
	)
	if !localPrice.GreaterThan(decimal.Zero) {
		return nil, nil, nil, staticipcontract.ErrBandwidthStepNotConfigured
	}

	upstreamCurrency := strings.ToUpper(strings.TrimSpace(validPlan.UpstreamCurrency))
	if upstreamCurrency == "" {
		upstreamCurrency = "USD"
	}
	currency := strings.ToUpper(strings.TrimSpace(s.resolveSiteCurrency()))

	return inst, conn, &domain.BandwidthChangeQuoteView{
		InstanceID:       inst.ID,
		ConnectionID:     inst.ConnectionID,
		CurrentMbps:      inst.Mbps,
		TargetMbps:       targetMbps,
		StepMbps:         cfg.BandwidthStepMbps,
		Steps:            steps,
		NextSpecKey:      nextSpecKey,
		RemainingDays:    remainingDays,
		UpstreamPrice:    money.FromDecimal(upstreamPrice),
		UpstreamCurrency: upstreamCurrency,
		PriceAmount:      money.FromDecimal(localPrice),
		Currency:         currency,
	}, nil
}

// ResolveForOrder 实现 procurementcontract.OperationResolver，将续费订单强路由至实例出生连接。
func (s *Service) ResolveForOrder(orderID uint) (*procurementcontract.OperationSpec, bool, error) {
	if orderID == 0 || s.operations == nil {
		return nil, false, nil
	}
	op, err := s.operations.GetByOrderID(orderID)
	if err != nil {
		return nil, false, err
	}
	if op == nil {
		return nil, false, nil
	}

	operationConflict := false
	conflictReason := ""
	switch op.Status {
	case constants.StaticIPOperationStatusCanceled:
		reopened, conflicted, reopenErr := s.operations.ReopenCanceledForOrder(orderID, time.Now().UTC())
		if reopenErr != nil {
			return nil, false, reopenErr
		}
		if reopened != nil {
			op = reopened
		}
		if conflicted {
			operationConflict = true
			conflictReason = readSpecString(op.ResultMeta, "termination_reason")
		}
	case constants.StaticIPOperationStatusFailed:
		operationConflict = true
		conflictReason = readSpecString(op.ResultMeta, "termination_reason")
		if conflictReason == "" {
			conflictReason = "static ip operation already terminated"
		}
	case constants.StaticIPOperationStatusCompleted:
		operationConflict = true
		conflictReason = "static ip operation already completed"
	}

	expectedQty := len(op.ExternalInstanceIDs)
	if expectedQty <= 0 {
		expectedQty = op.Quantity
	}
	actionType := strings.TrimSpace(op.ActionType)
	if actionType == "" {
		actionType = constants.ProcurementActionRenew
	}
	extIDs := make([]string, len(op.ExternalInstanceIDs))
	copy(extIDs, op.ExternalInstanceIDs)

	targetSpec := jsonmap.JSON{
		"external_instance_ids": extIDs,
		"provider_plan_id":      op.ProviderPlanID,
		"duration_days":         op.DurationDays,
		"operation_id":          op.ID,
		"renew_plan_id":         op.RenewPlanID,
	}
	targetMbps := 0
	if actionType == constants.ProcurementActionChangeBandwidth {
		if prevMbps := readSpecInt(op.ResultMeta, "previous_mbps"); prevMbps > 0 {
			targetSpec["previous_mbps"] = prevMbps
		}
		targetMbps = readSpecInt(op.ResultMeta, "target_mbps")
		if targetMbps > 0 {
			targetSpec["target_mbps"] = targetMbps
		}
		if nextSpecKey := readSpecString(op.ResultMeta, "next_spec_key"); nextSpecKey != "" {
			targetSpec["next_spec_key"] = nextSpecKey
		}
	}
	if operationConflict {
		targetSpec["operation_conflict"] = true
		if conflictReason != "" {
			targetSpec["operation_conflict_reason"] = conflictReason
		}
	}

	var (
		earliestExpireAt *time.Time
		protocol         string
	)
	if s.instances != nil && len(op.TargetInstanceIDs) > 0 {
		instances, loadErr := s.instances.ListByIDs([]uint(op.TargetInstanceIDs))
		if loadErr != nil {
			return nil, false, loadErr
		}
		for _, inst := range instances {
			if protocol == "" {
				protocol = strings.TrimSpace(inst.ProviderProtocol)
			}
			if actionType == constants.ProcurementActionChangeBandwidth && targetMbps > 0 && inst.Mbps >= targetMbps {
				targetSpec["already_satisfied"] = true
				targetSpec["already_satisfied_reason"] = fmt.Sprintf("instance bandwidth %d Mbps already satisfies target %d Mbps", inst.Mbps, targetMbps)
			}
			if inst.ExpireAt == nil || inst.ExpireAt.IsZero() {
				continue
			}
			exp := inst.ExpireAt.UTC()
			if earliestExpireAt == nil || exp.Before(*earliestExpireAt) {
				expCopy := exp
				earliestExpireAt = &expCopy
			}
		}
	}
	if s.bindings != nil && op.ConnectionID > 0 {
		conn, connErr := s.bindings.GetConnectionSummary(op.ConnectionID)
		if connErr != nil {
			return nil, false, connErr
		}
		if conn != nil && strings.TrimSpace(conn.Protocol) != "" {
			protocol = strings.TrimSpace(conn.Protocol)
		}
	}
	if earliestExpireAt != nil {
		targetSpec["earliest_expire_at"] = earliestExpireAt.Format(time.RFC3339)
	}
	if protocol != "" {
		caps := upstream.ProtocolCapabilities(protocol)
		targetSpec["renew_cutoff_minutes"] = caps.RenewCutoffMinutes
		targetSpec["supports_expired_renew"] = caps.SupportsExpiredRenew
	}

	return &procurementcontract.OperationSpec{
		ConnectionID:     op.ConnectionID,
		ActionType:       actionType,
		ExpectedQuantity: expectedQty,
		TargetSpec:       targetSpec,
	}, true, nil
}

func dedupePositiveIDs(ids []uint) ([]uint, error) {
	seen := make(map[uint]struct{}, len(ids))
	out := make([]uint, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			return nil, staticipcontract.ErrInvalidInput
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	return out, nil
}

func instanceMatchesRenewPlan(inst domain.Instance, plan domain.RenewPlan) bool {
	if inst.LocalSKUID > 0 && plan.LocalSKUID > 0 && inst.LocalSKUID == plan.LocalSKUID {
		return true
	}
	planSpec := strings.TrimSpace(plan.SpecKey)
	instSpec := strings.TrimSpace(inst.SpecKey)
	return planSpec != "" && instSpec != "" && instSpec == planSpec
}

func buildRenewOrderTitleJSON(planName string, durationDays, quantity int) jsonmap.JSON {
	name := strings.TrimSpace(planName)
	if name == "" {
		name = fmt.Sprintf("%d Days", durationDays)
	}
	return jsonmap.JSON{
		constants.LocaleZhCN: fmt.Sprintf("静态 IP 续费 - %s × %d", name, quantity),
		constants.LocaleZhTW: fmt.Sprintf("靜態 IP 續費 - %s × %d", name, quantity),
		constants.LocaleEnUS: fmt.Sprintf("Static IP Renewal - %s x %d", name, quantity),
	}
}

func buildBandwidthChangeOrderTitleJSON(previousMbps, targetMbps int) jsonmap.JSON {
	return jsonmap.JSON{
		constants.LocaleZhCN: fmt.Sprintf("静态 IP 升级带宽 - %d → %d Mbps", previousMbps, targetMbps),
		constants.LocaleZhTW: fmt.Sprintf("靜態 IP 升級頻寬 - %d → %d Mbps", previousMbps, targetMbps),
		constants.LocaleEnUS: fmt.Sprintf("Static IP Bandwidth Upgrade - %d -> %d Mbps", previousMbps, targetMbps),
	}
}
