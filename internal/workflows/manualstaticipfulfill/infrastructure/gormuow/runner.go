package gormuow

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	staticipdomain "github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/persistence/gormutil"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/upstream"
	workflowcontract "github.com/dujiao-next/internal/workflows/manualstaticipfulfill/contract"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Runner 在单一数据库事务中原子锁定订单与自有 IP 库存池并持久化完整 static_ip_v1 交付。
type Runner struct {
	db *gorm.DB
}

// New 创建订单池分配发货 GORM 工作单元。
func New(db *gorm.DB) *Runner {
	if db == nil {
		panic("manualstaticipfulfill gormuow: db is nil")
	}
	return &Runner{db: db}
}

// Execute 原子锁定订单与所选未过期 in_stock 自有 IP，完成分配、写入含 items 数组的 static_ip_v1 交付并置订单为 delivered。
func (r *Runner) Execute(input workflowcontract.ExecuteInput) (*workflowcontract.ExecuteResult, error) {
	if input.OrderID == 0 || input.AdminID == 0 || len(input.InstanceIDs) == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	uniqueIDs := dedupeSortedPositive(input.InstanceIDs)
	if len(uniqueIDs) == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	now := input.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}

	var result workflowcontract.ExecuteResult
	err := r.db.Transaction(func(tx *gorm.DB) error {
		var order orderdomain.Order
		if err := tx.Clauses(gormutil.LockForNoKeyUpdate()).
			Where("deleted_at IS NULL AND id = ?", input.OrderID).
			First(&order).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return staticipcontract.ErrNotFound
			}
			return err
		}
		if order.UserID == 0 {
			return staticipcontract.ErrManualOrderNotMember
		}
		var childCount int64
		if err := tx.Model(&orderdomain.Order{}).
			Where("deleted_at IS NULL AND parent_id = ?", order.ID).
			Count(&childCount).Error; err != nil {
			return err
		}
		if order.ParentID == nil && childCount > 0 {
			return staticipcontract.ErrInvalidInput
		}
		if order.Status != constants.OrderStatusPaid && order.Status != constants.OrderStatusFulfilling {
			return staticipcontract.ErrInvalidInput
		}

		var manualOpCount int64
		if err := tx.Model(&staticipdomain.Operation{}).
			Where("deleted_at IS NULL AND local_order_id = ? AND source_type = ? AND status IN ?",
				order.ID, constants.StaticIPSourceManual, []string{
					constants.StaticIPOperationStatusPending,
					constants.StaticIPOperationStatusPaid,
					constants.StaticIPOperationStatusFailed,
				}).
			Count(&manualOpCount).Error; err != nil {
			return err
		}
		if manualOpCount > 0 {
			return staticipcontract.ErrManualFulfillmentBlocked
		}

		var existingFulfillmentCount int64
		if err := tx.Model(&fulfillmentdomain.Fulfillment{}).
			Where("order_id = ?", order.ID).
			Count(&existingFulfillmentCount).Error; err != nil {
			return err
		}
		if existingFulfillmentCount > 0 {
			return staticipcontract.ErrInvalidInput
		}

		var orderItems []orderdomain.OrderItem
		if err := tx.Where("order_id = ?", order.ID).Order("id ASC").Find(&orderItems).Error; err != nil {
			return err
		}
		requiredQty := 0
		for _, item := range orderItems {
			ft := strings.TrimSpace(item.FulfillmentType)
			if ft != "" && ft != constants.FulfillmentTypeManual {
				return staticipcontract.ErrInvalidInput
			}
			requiredQty += item.Quantity
		}
		if requiredQty <= 0 || len(uniqueIDs) != requiredQty {
			return staticipcontract.ErrInvalidInput
		}

		var instances []staticipdomain.Instance
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND id IN ?", uniqueIDs).
			Order("id ASC").
			Find(&instances).Error; err != nil {
			return err
		}
		if len(instances) != len(uniqueIDs) {
			return staticipcontract.ErrNotFound
		}

		upstreamItems := make([]upstream.StaticIPItem, 0, len(instances))
		for i := range instances {
			inst := &instances[i]
			if !inst.IsManual() {
				return staticipcontract.ErrInvalidInput
			}
			if inst.Status != constants.StaticIPStatusInStock {
				return staticipcontract.ErrManualInstanceNotInStock
			}
			if inst.PendingOperationID > 0 {
				return staticipcontract.ErrInstanceOperationPending
			}
			if inst.ExpireAt == nil || !inst.ExpireAt.UTC().After(now) {
				return staticipcontract.ErrManualInstanceExpired
			}

			expireUTC := inst.ExpireAt.UTC()
			status := constants.StaticIPStatusActive
			if expireUTC.Sub(now) <= 7*24*time.Hour {
				status = constants.StaticIPStatusExpiringSoon
			}
			cutoff := expireUTC.Add(-time.Duration(max(input.CutoffHours, 0)) * time.Hour)
			if err := tx.Model(&staticipdomain.Instance{}).
				Where("id = ? AND deleted_at IS NULL", inst.ID).
				Updates(map[string]any{
					"user_id":            order.UserID,
					"order_id":           order.ID,
					"order_no":           order.OrderNo,
					"status":             status,
					"activated_at":       now,
					"renew_cutoff_at":    cutoff,
					"reminded_tier_days": 0,
					"reminded_expire_at": nil,
					"updated_at":         now,
				}).Error; err != nil {
				return err
			}
			inst.UserID = order.UserID
			inst.OrderID = order.ID
			inst.OrderNo = order.OrderNo
			inst.Status = status
			inst.ActivatedAt = &now
			inst.RenewCutoffAt = &cutoff
			inst.RemindedTierDays = 0
			inst.RemindedExpireAt = nil
			inst.UpdatedAt = now

			upstreamItems = append(upstreamItems, upstream.StaticIPItem{
				ExternalInstanceID: inst.ExternalInstanceID,
				ProxyType:          inst.ProxyType,
				AreaCode:           inst.AreaCode,
				AreaName:           inst.AreaName,
				CountryCode:        inst.CountryCode,
				CountryName:        inst.CountryName,
				CityCode:           inst.CityCode,
				CityName:           inst.CityName,
				Host:               inst.Host,
				ExitIP:             inst.ExitIP,
				Port:               inst.Port,
				Username:           inst.Username,
				Password:           inst.Password,
				Protocol:           inst.Protocol,
				Status:             status,
				Mbps:               inst.Mbps,
				ActivatedAt:        &now,
				ExpireAt:           &expireUTC,
			})
		}

		formatted := upstream.FormatStaticIPFulfillment(upstreamItems, &now)
		deliveryData := formatted.DeliveryData
		if deliveryData == nil {
			deliveryData = jsonmap.JSON{}
		}
		deliveryData["action"] = constants.ProcurementActionPurchase
		deliveryData["source_type"] = constants.StaticIPSourceManual
		if note := strings.TrimSpace(input.Note); note != "" {
			deliveryData["note"] = note
		}

		deliveredBy := input.AdminID
		fulfillment := &fulfillmentdomain.Fulfillment{
			OrderID:       order.ID,
			Type:          constants.FulfillmentTypeManual,
			Status:        constants.FulfillmentStatusDelivered,
			Payload:       formatted.Payload,
			LogisticsJSON: deliveryData,
			DeliveredBy:   &deliveredBy,
			DeliveredAt:   &now,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := tx.Create(fulfillment).Error; err != nil {
			return err
		}
		if err := tx.Model(&orderdomain.Order{}).
			Where("id = ? AND deleted_at IS NULL", order.ID).
			Updates(map[string]any{
				"status":     constants.OrderStatusDelivered,
				"updated_at": now,
			}).Error; err != nil {
			return err
		}
		order.Status = constants.OrderStatusDelivered
		order.UpdatedAt = now

		result = workflowcontract.ExecuteResult{
			Order:       &order,
			Fulfillment: fulfillment,
			Instances:   instances,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func dedupeSortedPositive(ids []uint) []uint {
	seen := make(map[uint]struct{}, len(ids))
	out := make([]uint, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			return nil
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}
