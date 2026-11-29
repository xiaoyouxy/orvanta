package application

import (
	"context"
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
		TitleJSON:           titleJSON,
		SKUSnapshotJSON:     skuSnapshotJSON,
	})
	if err != nil {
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
		if rawConflict, ok := op.ResultMeta["operation_conflict"].(bool); ok && rawConflict {
			operationConflict = true
			conflictReason = readSpecString(op.ResultMeta, "termination_reason")
		}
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
