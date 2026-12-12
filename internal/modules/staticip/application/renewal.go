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
	var (
		hasManual   bool
		hasUpstream bool
		connID      uint
	)
	for _, id := range uniqueIDs {
		inst, exists := byID[id]
		if !exists || inst.UserID != input.UserID {
			return nil, staticipcontract.ErrNotFound
		}
		if inst.IsManual() {
			hasManual = true
		} else {
			hasUpstream = true
			if inst.ConnectionID == 0 {
				return nil, staticipcontract.ErrConnectionNotFound
			}
			if connID == 0 {
				connID = inst.ConnectionID
			} else if inst.ConnectionID != connID {
				return nil, staticipcontract.ErrRenewCrossConnection
			}
		}
		if inst.Status == constants.StaticIPStatusFailed || inst.Status == constants.StaticIPStatusReleased {
			return nil, staticipcontract.ErrInstanceNotRenewable
		}
		ordered = append(ordered, inst)
	}
	if hasManual && hasUpstream {
		return nil, staticipcontract.ErrManualRenewBatchMismatch
	}
	if hasManual {
		return s.createManualRenewOrder(input, uniqueIDs, ordered)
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
	if caps.MaxRenewBatchSize > 0 && len(uniqueIDs) > caps.MaxRenewBatchSize {
		return nil, staticipcontract.ErrRenewBatchLimitExceeded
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
		SourceType:          constants.StaticIPSourceUpstream,
		FulfillmentType:     constants.FulfillmentTypeUpstream,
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
		ResellerID:          input.ResellerID,
		ResellerDomain:      strings.TrimSpace(input.ResellerDomain),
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
	if strings.TrimSpace(op.SourceType) == constants.StaticIPSourceManual {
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

func (s *Service) createManualRenewOrder(
	input staticipcontract.CreateRenewOrderInput,
	uniqueIDs []uint,
	ordered []domain.Instance,
) (*domain.RenewOrderView, error) {
	cutoffHours := s.manualRenewCutoffHours()
	cutoffDuration := time.Duration(cutoffHours) * time.Hour
	now := time.Now().UTC()

	var earliestCutoff *time.Time
	externalIDs := make([]string, 0, len(ordered))
	for _, inst := range ordered {
		if !inst.AllowRenew {
			return nil, staticipcontract.ErrRenewNotAllowed
		}
		if inst.Status != constants.StaticIPStatusActive && inst.Status != constants.StaticIPStatusExpiringSoon {
			if inst.Status == constants.StaticIPStatusExpired {
				return nil, staticipcontract.ErrManualRenewCutoffPassed
			}
			return nil, staticipcontract.ErrInstanceNotRenewable
		}
		if inst.ExpireAt == nil || inst.ExpireAt.IsZero() {
			return nil, staticipcontract.ErrInstanceNotRenewable
		}
		expireUTC := inst.ExpireAt.UTC()
		if !now.Before(expireUTC) {
			return nil, staticipcontract.ErrManualRenewCutoffPassed
		}
		liveCutoff := expireUTC.Add(-cutoffDuration)
		if !now.Before(liveCutoff) {
			return nil, staticipcontract.ErrManualRenewCutoffPassed
		}
		if earliestCutoff == nil || liveCutoff.Before(*earliestCutoff) {
			c := liveCutoff
			earliestCutoff = &c
		}
		extID := strings.TrimSpace(inst.ExternalInstanceID)
		if extID == "" {
			return nil, staticipcontract.ErrInvalidInput
		}
		externalIDs = append(externalIDs, extID)
	}

	var (
		selectedPlanID       uint
		selectedPlanName     string
		selectedProviderPlan string
		selectedDurationDays int
		selectedUnitPrice    money.Amount
		selectedCurrency     string
		selectedTemplateID   uint
	)

	if len(ordered) == 1 && len(ordered[0].CustomRenewPlans) > 0 {
		inst := ordered[0]
		found := false
		for _, p := range inst.CustomRenewPlans {
			if p.ID == input.RenewPlanID && p.IsActive && p.DurationDays > 0 && p.PriceAmount.Decimal.GreaterThan(decimal.Zero) {
				selectedPlanID = p.ID
				selectedPlanName = p.Name
				selectedProviderPlan = fmt.Sprintf("custom-%d", p.ID)
				selectedDurationDays = p.DurationDays
				selectedUnitPrice = p.PriceAmount
				selectedCurrency = strings.ToUpper(strings.TrimSpace(p.Currency))
				found = true
				break
			}
		}
		if !found {
			return nil, staticipcontract.ErrRenewPlanMismatch
		}
	} else {
		templateID := ordered[0].ManualTemplateID
		for _, inst := range ordered {
			if len(inst.CustomRenewPlans) > 0 {
				return nil, staticipcontract.ErrManualRenewBatchMismatch
			}
			if inst.ManualTemplateID == 0 || inst.ManualTemplateID != templateID {
				if len(ordered) > 1 {
					return nil, staticipcontract.ErrManualRenewBatchMismatch
				}
				return nil, staticipcontract.ErrInvalidRenewPlan
			}
		}
		if s.manualTemplates == nil {
			return nil, staticipcontract.ErrManualTemplateNotFound
		}
		tpl, err := s.manualTemplates.GetManualTemplateByID(templateID)
		if err != nil {
			return nil, err
		}
		if tpl == nil {
			return nil, staticipcontract.ErrManualTemplateNotFound
		}
		if !tpl.IsActive {
			return nil, staticipcontract.ErrManualTemplateDisabled
		}
		found := false
		for _, p := range tpl.Plans {
			if p.ID == input.RenewPlanID && p.IsActive && p.DurationDays > 0 && p.PriceAmount.Decimal.GreaterThan(decimal.Zero) {
				selectedPlanID = p.ID
				selectedPlanName = p.Name
				selectedProviderPlan = fmt.Sprintf("tpl-%d-%d", tpl.ID, p.ID)
				selectedDurationDays = p.DurationDays
				selectedUnitPrice = p.PriceAmount
				selectedCurrency = strings.ToUpper(strings.TrimSpace(tpl.Currency))
				selectedTemplateID = tpl.ID
				found = true
				break
			}
		}
		if !found {
			return nil, staticipcontract.ErrRenewPlanMismatch
		}
	}

	if selectedCurrency == "" {
		selectedCurrency = s.resolveSiteCurrency()
	}

	qty := len(ordered)
	totalAmount := money.FromDecimal(selectedUnitPrice.Decimal.Mul(decimal.NewFromInt(int64(qty))).Round(roundScale))
	titleJSON := buildManualRenewOrderTitleJSON(selectedPlanName, selectedDurationDays, qty)
	skuSnapshotJSON := jsonmap.JSON{
		"action":                constants.ProcurementActionRenew,
		"source_type":           constants.StaticIPSourceManual,
		"manual_template_id":    selectedTemplateID,
		"renew_plan_id":         selectedPlanID,
		"renew_plan_name":       selectedPlanName,
		"provider_plan_id":      selectedProviderPlan,
		"duration_days":         selectedDurationDays,
		"target_instance_ids":   uniqueIDs,
		"external_instance_ids": externalIDs,
	}
	resultMeta := jsonmap.JSON{
		"plan_name":          selectedPlanName,
		"manual_template_id": selectedTemplateID,
	}

	created, err := s.orderCreator.CreateRenewOrder(staticipcontract.CreateRenewOrderCommand{
		SourceType:          constants.StaticIPSourceManual,
		FulfillmentType:     constants.FulfillmentTypeManual,
		UserID:              input.UserID,
		ConnectionID:        0,
		ActionType:          constants.ProcurementActionRenew,
		LocalProductID:      ordered[0].LocalProductID,
		LocalSKUID:          ordered[0].LocalSKUID,
		RenewPlanID:         selectedPlanID,
		RenewPlanName:       selectedPlanName,
		ProviderPlanID:      selectedProviderPlan,
		DurationDays:        selectedDurationDays,
		InstanceIDs:         uniqueIDs,
		ExternalInstanceIDs: externalIDs,
		Quantity:            qty,
		UnitPrice:           selectedUnitPrice,
		UnitCost:            money.FromDecimal(decimal.Zero),
		TotalAmount:         totalAmount,
		Currency:            selectedCurrency,
		ClientIP:            strings.TrimSpace(input.ClientIP),
		ResellerID:          input.ResellerID,
		ResellerDomain:      strings.TrimSpace(input.ResellerDomain),
		MaxExpiresAt:        earliestCutoff,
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

	return &domain.RenewOrderView{
		OrderID:        created.OrderID,
		OrderNo:        created.OrderNo,
		OperationID:    created.OperationID,
		ConnectionID:   0,
		RenewPlanID:    selectedPlanID,
		ProviderPlanID: selectedProviderPlan,
		DurationDays:   selectedDurationDays,
		InstanceIDs:    uniqueIDs,
		Quantity:       qty,
		UnitPrice:      selectedUnitPrice,
		TotalAmount:    totalAmount,
		Currency:       selectedCurrency,
		Status:         created.Status,
		ExpiresAt:      created.ExpiresAt,
	}, nil
}

func buildManualRenewOrderTitleJSON(planName string, durationDays, quantity int) jsonmap.JSON {
	name := strings.TrimSpace(planName)
	if name == "" {
		name = fmt.Sprintf("%d Days", durationDays)
	}
	return jsonmap.JSON{
		constants.LocaleZhCN: fmt.Sprintf("静态 IP 人工续费 - %s × %d", name, quantity),
		constants.LocaleZhTW: fmt.Sprintf("靜態 IP 人工續費 - %s × %d", name, quantity),
		constants.LocaleEnUS: fmt.Sprintf("Static IP Manual Renewal - %s x %d", name, quantity),
	}
}

// ListManualRenewals 分页查询后台待人工续费操作单列表。
func (s *Service) ListManualRenewals(filter staticipcontract.ManualRenewalListFilter) ([]staticipcontract.ManualRenewalView, int64, error) {
	if s.manualRenewals == nil {
		return []staticipcontract.ManualRenewalView{}, 0, nil
	}
	ops, total, err := s.manualRenewals.ListManualRenewalOperations(filter)
	if err != nil {
		return nil, 0, err
	}
	if len(ops) == 0 {
		return []staticipcontract.ManualRenewalView{}, total, nil
	}
	views, err := s.buildManualRenewalViews(ops)
	if err != nil {
		return nil, 0, err
	}
	return views, total, nil
}

// GetManualRenewal 查询单笔人工续费待办单详情（含预填建议新到期时间）。
func (s *Service) GetManualRenewal(opID uint) (*staticipcontract.ManualRenewalView, error) {
	if s.manualRenewals == nil || opID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	op, err := s.manualRenewals.GetOperationByID(opID)
	if err != nil {
		return nil, err
	}
	if op == nil || strings.TrimSpace(op.SourceType) != constants.StaticIPSourceManual {
		return nil, staticipcontract.ErrNotFound
	}
	views, err := s.buildManualRenewalViews([]domain.Operation{*op})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// ConfirmManualRenewal 管理员确认人工续费完成，原子延长期限、写入人工交付并异步发送客户交付通知。
func (s *Service) ConfirmManualRenewal(input staticipcontract.ConfirmManualRenewalInput) (*staticipcontract.ManualRenewalView, error) {
	if s.manualRenewals == nil || input.OperationID == 0 || input.AdminID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	cutoffHours := s.manualRenewCutoffHours()
	now := time.Now().UTC()
	op, justCompleted, err := s.manualRenewals.ConfirmManualRenewalTx(staticipcontract.ConfirmManualRenewalCommand{
		OperationID:  input.OperationID,
		AdminID:      input.AdminID,
		CutoffHours:  cutoffHours,
		Now:          now,
		DeliveryNote: strings.TrimSpace(input.DeliveryNote),
		Items:        input.Items,
	})
	if err != nil {
		return nil, err
	}
	if justCompleted && s.deliveryNotifier != nil {
		s.deliveryNotifier.NotifyManualRenewalDelivered(op.LocalOrderID, op.UserID)
	}
	views, err := s.buildManualRenewalViews([]domain.Operation{*op})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// FailManualRenewal 管理员标记人工续费失败并释放实例占位锁，订单保留 fulfilling 待财务退款。
func (s *Service) FailManualRenewal(input staticipcontract.FailManualRenewalInput) (*staticipcontract.ManualRenewalView, error) {
	if s.manualRenewals == nil || input.OperationID == 0 || input.AdminID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	reason := strings.TrimSpace(input.Reason)
	if reason == "" {
		return nil, staticipcontract.ErrInvalidInput
	}
	op, err := s.manualRenewals.FailManualRenewalTx(input.OperationID, input.AdminID, reason, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	views, err := s.buildManualRenewalViews([]domain.Operation{*op})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// InspectManualRenewalOrder 供支付回调层在事务外查询订单是否属于自有静态 IP 人工续费及其动态截止时间。
func (s *Service) InspectManualRenewalOrder(orderID uint) (staticipcontract.ManualRenewalOrderMeta, error) {
	if s == nil || s.operations == nil || orderID == 0 {
		return staticipcontract.ManualRenewalOrderMeta{}, nil
	}
	op, err := s.operations.GetByOrderID(orderID)
	if err != nil || op == nil {
		return staticipcontract.ManualRenewalOrderMeta{}, err
	}
	if strings.TrimSpace(op.SourceType) != constants.StaticIPSourceManual {
		return staticipcontract.ManualRenewalOrderMeta{}, nil
	}
	meta := staticipcontract.ManualRenewalOrderMeta{
		IsManualRenewal: true,
		OperationID:     op.ID,
		OperationStatus: op.Status,
	}
	if s.instances != nil && len(op.TargetInstanceIDs) > 0 {
		instances, loadErr := s.instances.ListByIDs([]uint(op.TargetInstanceIDs))
		if loadErr != nil {
			return meta, loadErr
		}
		cutoffHours := s.manualRenewCutoffHours()
		for _, inst := range instances {
			cutoff := computeManualRenewCutoffAt(inst.ExpireAt, cutoffHours)
			if cutoff == nil {
				continue
			}
			if meta.EarliestCutoffAt == nil || cutoff.Before(*meta.EarliestCutoffAt) {
				c := *cutoff
				meta.EarliestCutoffAt = &c
			}
		}
	}
	return meta, nil
}

// OnManualRenewalOrderPaid 在支付成功或迟到回调恢复后推进人工续费操作单为 paid（或冲突时返回 conflicted=true）。
func (s *Service) OnManualRenewalOrderPaid(orderID uint, paidAt time.Time, outOfWindow bool) (bool, error) {
	if s == nil || s.manualRenewals == nil || orderID == 0 {
		return false, nil
	}
	_, conflicted, err := s.manualRenewals.MarkManualOperationPaid(orderID, paidAt, outOfWindow)
	return conflicted, err
}

// IsStaticIPManualRenewalOrder 判断订单是否关联未终结的自有静态 IP 人工续费操作单（用于拦截通用交付与改状态绕过）。
func (s *Service) IsStaticIPManualRenewalOrder(orderID uint) (bool, error) {
	if s == nil || s.operations == nil || orderID == 0 {
		return false, nil
	}
	op, err := s.operations.GetByOrderID(orderID)
	if err != nil || op == nil {
		return false, err
	}
	if strings.TrimSpace(op.SourceType) != constants.StaticIPSourceManual {
		return false, nil
	}
	return op.Status == constants.StaticIPOperationStatusPending ||
		op.Status == constants.StaticIPOperationStatusPaid ||
		op.Status == constants.StaticIPOperationStatusFailed, nil
}

// ValidateOrderRefundAllowed 供全额退款前校验：若首购池订单关联的自有 IP 存在活跃续费单，则拒绝退款。
func (s *Service) ValidateOrderRefundAllowed(orderID uint) error {
	if s == nil || s.manualRenewals == nil || orderID == 0 {
		return nil
	}
	hasPending, err := s.manualRenewals.HasPendingManualRenewalForOrderInstances(orderID)
	if err != nil {
		return err
	}
	if hasPending {
		return staticipcontract.ErrInstanceOperationPending
	}
	return nil
}

func (s *Service) buildManualRenewalViews(ops []domain.Operation) ([]staticipcontract.ManualRenewalView, error) {
	userIDSet := make(map[uint]struct{}, len(ops))
	userIDs := make([]uint, 0, len(ops))
	orderIDs := make([]uint, 0, len(ops))
	instIDSet := make(map[uint]struct{})
	instIDs := make([]uint, 0)

	for _, op := range ops {
		if op.UserID > 0 {
			if _, ok := userIDSet[op.UserID]; !ok {
				userIDSet[op.UserID] = struct{}{}
				userIDs = append(userIDs, op.UserID)
			}
		}
		if op.LocalOrderID > 0 {
			orderIDs = append(orderIDs, op.LocalOrderID)
		}
		for _, id := range op.TargetInstanceIDs {
			if id > 0 {
				if _, ok := instIDSet[id]; !ok {
					instIDSet[id] = struct{}{}
					instIDs = append(instIDs, id)
				}
			}
		}
	}

	userMap, err := s.instances.ListUserBriefsByIDs(userIDs)
	if err != nil {
		return nil, err
	}
	orderMetaMap, err := s.manualRenewals.GetOrderPaidMetaByIDs(orderIDs)
	if err != nil {
		return nil, err
	}
	loadedInsts, err := s.instances.ListByIDs(instIDs)
	if err != nil {
		return nil, err
	}
	instByID := make(map[uint]domain.Instance, len(loadedInsts))
	for _, inst := range loadedInsts {
		instByID[inst.ID] = inst
	}

	now := time.Now().UTC()
	views := make([]staticipcontract.ManualRenewalView, 0, len(ops))
	for _, op := range ops {
		user := userMap[op.UserID]
		orderMeta := orderMetaMap[op.LocalOrderID]
		planName := readSpecString(op.ResultMeta, "plan_name")
		if planName == "" && op.DurationDays > 0 {
			planName = fmt.Sprintf("%d Days", op.DurationDays)
		}
		items := make([]staticipcontract.ManualRenewalInstanceItem, 0, len(op.TargetInstanceIDs))
		for _, id := range op.TargetInstanceIDs {
			inst, ok := instByID[id]
			if !ok {
				continue
			}
			base := now
			if inst.ExpireAt != nil && inst.ExpireAt.UTC().After(base) {
				base = inst.ExpireAt.UTC()
			}
			suggested := base.Add(time.Duration(max(op.DurationDays, 1)) * 24 * time.Hour)
			items = append(items, staticipcontract.ManualRenewalInstanceItem{
				InstanceID:         inst.ID,
				ExternalInstanceID: inst.ExternalInstanceID,
				Host:               inst.Host,
				ExitIP:             inst.ExitIP,
				Port:               inst.Port,
				Username:           inst.Username,
				Password:           inst.Password,
				Protocol:           inst.Protocol,
				CountryCode:        inst.CountryCode,
				CountryName:        inst.CountryName,
				CityName:           inst.CityName,
				Status:             inst.Status,
				CurrentExpireAt:    inst.ExpireAt,
				SuggestedExpireAt:  suggested,
			})
		}
		views = append(views, staticipcontract.ManualRenewalView{
			OperationID:     op.ID,
			OrderID:         op.LocalOrderID,
			OrderNo:         op.LocalOrderNo,
			OrderStatus:     orderMeta.OrderStatus,
			UserID:          op.UserID,
			UserEmail:       user.Email,
			UserDisplayName: user.DisplayName,
			PlanName:        planName,
			DurationDays:    op.DurationDays,
			Quantity:        op.Quantity,
			UnitPrice:       op.UnitPrice,
			TotalAmount:     op.TotalAmount,
			Currency:        op.Currency,
			Status:          op.Status,
			OutOfWindow:     op.OutOfWindow,
			FailureReason:   op.FailureReason,
			PaidAt:          orderMeta.PaidAt,
			CompletedAt:     op.CompletedAt,
			CreatedAt:       op.CreatedAt,
			UpdatedAt:       op.UpdatedAt,
			Instances:       items,
		})
	}
	return views, nil
}
