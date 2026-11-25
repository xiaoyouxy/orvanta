package gormstore

import (
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store 实现 staticip 模块的全部 GORM 持久化端口。
type Store struct {
	db *gorm.DB
}

// RenewPlanStore 实现 RenewPlanRepository，避免 GetByID 与 InstanceRepository 签名冲突。
type RenewPlanStore struct {
	db *gorm.DB
}

var (
	_ staticipcontract.InstanceRepository  = (*Store)(nil)
	_ staticipcontract.BindingStore        = (*Store)(nil)
	_ staticipcontract.OperationRepository = (*Store)(nil)
	_ staticipcontract.RenewPlanRepository = (*RenewPlanStore)(nil)
)

// New 创建 staticip GORM 仓库。
func New(db *gorm.DB) *Store {
	if db == nil {
		panic("staticip gormstore: db is nil")
	}
	return &Store{db: db}
}

// RenewPlans 返回续费方案专用 GORM 仓储视图。
func (s *Store) RenewPlans() *RenewPlanStore {
	return &RenewPlanStore{db: s.db}
}

func (s *Store) GetByID(id uint) (*domain.Instance, error) {
	var inst domain.Instance
	if err := s.db.Where("deleted_at IS NULL").First(&inst, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &inst, nil
}

func (s *Store) ListByIDs(ids []uint) ([]domain.Instance, error) {
	if len(ids) == 0 {
		return []domain.Instance{}, nil
	}
	var items []domain.Instance
	if err := s.db.Where("deleted_at IS NULL AND id IN ?", ids).Order("id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Store) ListForExpiryScan(afterID uint, expiringBefore time.Time, limit int) ([]domain.Instance, error) {
	if limit <= 0 {
		limit = 200
	}
	var items []domain.Instance
	err := s.db.Where(
		"deleted_at IS NULL AND id > ? AND expire_at IS NOT NULL AND expire_at <= ? AND status IN ?",
		afterID,
		expiringBefore.UTC(),
		[]string{constants.StaticIPStatusActive, constants.StaticIPStatusExpiringSoon},
	).Order("id ASC").Limit(limit).Find(&items).Error
	if err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Store) UpdateStatusIfCurrent(id uint, fromStatus, toStatus string, now time.Time) (bool, error) {
	if id == 0 || strings.TrimSpace(fromStatus) == "" || strings.TrimSpace(toStatus) == "" {
		return false, staticipcontract.ErrInvalidInput
	}
	res := s.db.Model(&domain.Instance{}).
		Where("id = ? AND deleted_at IS NULL AND status = ?", id, fromStatus).
		Updates(map[string]any{
			"status":     toStatus,
			"updated_at": now.UTC(),
		})
	return res.RowsAffected > 0, res.Error
}

func (s *Store) ClaimExpiryReminder(id uint, expireAt time.Time, tierDays int, now time.Time) (bool, error) {
	if id == 0 || expireAt.IsZero() || tierDays <= 0 {
		return false, staticipcontract.ErrInvalidInput
	}
	normExpire := expireAt.UTC().Truncate(time.Second)
	res := s.db.Model(&domain.Instance{}).
		Where(
			"id = ? AND deleted_at IS NULL AND (reminded_expire_at IS NULL OR reminded_expire_at <> ? OR reminded_tier_days = 0 OR reminded_tier_days > ?)",
			id,
			normExpire,
			tierDays,
		).
		Updates(map[string]any{
			"reminded_tier_days": tierDays,
			"reminded_expire_at": normExpire,
			"updated_at":         now.UTC(),
		})
	return res.RowsAffected > 0, res.Error
}

func (s *Store) GetByConnectionAndExternalID(connectionID uint, externalInstanceID string) (*domain.Instance, error) {
	var inst domain.Instance
	err := s.db.Where("deleted_at IS NULL AND connection_id = ? AND external_instance_id = ?", connectionID, externalInstanceID).First(&inst).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &inst, nil
}

func (s *Store) List(filter staticipcontract.InstanceListFilter) ([]domain.Instance, int64, error) {
	query := s.db.Model(&domain.Instance{}).Where("deleted_at IS NULL")
	if filter.UserID > 0 {
		query = query.Where("user_id = ?", filter.UserID)
	}
	if filter.ConnectionID > 0 {
		query = query.Where("connection_id = ?", filter.ConnectionID)
	}
	if filter.OrderID > 0 {
		query = query.Where("order_id = ?", filter.OrderID)
	}
	if orderNo := strings.TrimSpace(filter.OrderNo); orderNo != "" {
		query = query.Where("order_no = ?", orderNo)
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		query = query.Where("status = ?", status)
	}
	if exitIP := strings.TrimSpace(filter.ExitIP); exitIP != "" {
		query = query.Where("exit_ip = ?", exitIP)
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		pattern := "%" + strings.ToLower(keyword) + "%"
		query = query.Where(
			"LOWER(exit_ip) LIKE ? OR LOWER(host) LIKE ? OR LOWER(order_no) LIKE ? OR LOWER(external_instance_id) LIKE ? OR LOWER(country_name) LIKE ? OR LOWER(city_name) LIKE ?",
			pattern, pattern, pattern, pattern, pattern, pattern,
		)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	page := filter.Page
	if page <= 0 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}

	var items []domain.Instance
	if err := query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (s *Store) UpsertBatch(instances []*domain.Instance) error {
	if len(instances) == 0 {
		return nil
	}
	now := time.Now().UTC()
	return s.db.Transaction(func(tx *gorm.DB) error {
		for _, inst := range instances {
			if inst == nil {
				continue
			}
			inst.ActivatedAt = normalizeTimePtrUTC(inst.ActivatedAt)
			inst.ExpireAt = normalizeTimePtrUTC(inst.ExpireAt)
			inst.LastSyncedAt = normalizeTimePtrUTC(inst.LastSyncedAt)
			inst.RemindedExpireAt = normalizeTimePtrUTC(inst.RemindedExpireAt)
			var existing domain.Instance
			err := tx.Unscoped().
				Where("connection_id = ? AND external_instance_id = ?", inst.ConnectionID, inst.ExternalInstanceID).
				First(&existing).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				if inst.CreatedAt.IsZero() {
					inst.CreatedAt = now
				}
				inst.UpdatedAt = now
				if createErr := tx.Create(inst).Error; createErr != nil {
					return createErr
				}
				continue
			}
			if err != nil {
				return err
			}

			updates := map[string]any{
				"user_id":              inst.UserID,
				"order_id":             inst.OrderID,
				"order_no":             inst.OrderNo,
				"procurement_order_id": inst.ProcurementOrderID,
				"provider_protocol":    inst.ProviderProtocol,
				"local_product_id":     inst.LocalProductID,
				"local_sku_id":         inst.LocalSKUID,
				"spec_key":             inst.SpecKey,
				"proxy_type":           inst.ProxyType,
				"area_code":            inst.AreaCode,
				"area_name":            inst.AreaName,
				"country_code":         inst.CountryCode,
				"country_name":         inst.CountryName,
				"city_code":            inst.CityCode,
				"city_name":            inst.CityName,
				"host":                 inst.Host,
				"exit_ip":              inst.ExitIP,
				"port":                 inst.Port,
				"username":             inst.Username,
				"password":             inst.Password,
				"protocol":             inst.Protocol,
				"status":               inst.Status,
				"native_type":          inst.NativeType,
				"mbps":                 inst.Mbps,
				"is_special_offer":     inst.IsSpecialOffer,
				"activated_at":         inst.ActivatedAt,
				"expire_at":            inst.ExpireAt,
				"last_synced_at":       inst.LastSyncedAt,
				"provider_meta":        inst.ProviderMeta,
				"deleted_at":           nil,
				"updated_at":           now,
			}
			if updateErr := tx.Unscoped().Model(&domain.Instance{}).Where("id = ?", existing.ID).Updates(updates).Error; updateErr != nil {
				return updateErr
			}
			inst.ID = existing.ID
		}
		return nil
	})
}

func (s *Store) Update(instance *domain.Instance) error {
	if instance == nil || instance.ID == 0 {
		return staticipcontract.ErrInvalidInput
	}
	now := time.Now().UTC()
	if instance.UpdatedAt.IsZero() {
		instance.UpdatedAt = now
	}
	instance.ActivatedAt = normalizeTimePtrUTC(instance.ActivatedAt)
	instance.ExpireAt = normalizeTimePtrUTC(instance.ExpireAt)
	instance.LastSyncedAt = normalizeTimePtrUTC(instance.LastSyncedAt)
	return s.db.Model(&domain.Instance{}).
		Where("id = ? AND deleted_at IS NULL", instance.ID).
		Updates(map[string]any{
			"proxy_type":       instance.ProxyType,
			"area_code":        instance.AreaCode,
			"area_name":        instance.AreaName,
			"country_code":     instance.CountryCode,
			"country_name":     instance.CountryName,
			"city_code":        instance.CityCode,
			"city_name":        instance.CityName,
			"host":             instance.Host,
			"exit_ip":          instance.ExitIP,
			"port":             instance.Port,
			"username":         instance.Username,
			"password":         instance.Password,
			"protocol":         instance.Protocol,
			"status":           instance.Status,
			"native_type":      instance.NativeType,
			"mbps":             instance.Mbps,
			"is_special_offer": instance.IsSpecialOffer,
			"activated_at":     instance.ActivatedAt,
			"expire_at":        instance.ExpireAt,
			"last_synced_at":   instance.LastSyncedAt,
			"provider_meta":    instance.ProviderMeta,
			"updated_at":       instance.UpdatedAt,
		}).Error
}

func (s *RenewPlanStore) GetByID(id uint) (*domain.RenewPlan, error) {
	if id == 0 {
		return nil, nil
	}
	var plan domain.RenewPlan
	if err := s.db.Where("deleted_at IS NULL").First(&plan, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &plan, nil
}

func (s *RenewPlanStore) ListByConnectionAndSKU(connectionID, localSKUID uint, activeOnly bool) ([]domain.RenewPlan, error) {
	query := s.db.Model(&domain.RenewPlan{}).
		Where("deleted_at IS NULL AND connection_id = ? AND local_sku_id = ?", connectionID, localSKUID)
	if activeOnly {
		query = query.Where("is_active = ?", true)
	}
	var plans []domain.RenewPlan
	if err := query.Order("sort_order ASC, duration_days ASC, id ASC").Find(&plans).Error; err != nil {
		return nil, err
	}
	return plans, nil
}

func (s *RenewPlanStore) ListActiveByConnectionIDs(connectionIDs []uint) ([]domain.RenewPlan, error) {
	if len(connectionIDs) == 0 {
		return []domain.RenewPlan{}, nil
	}
	var plans []domain.RenewPlan
	if err := s.db.Model(&domain.RenewPlan{}).
		Where("deleted_at IS NULL AND is_active = ? AND connection_id IN ?", true, connectionIDs).
		Order("sort_order ASC, duration_days ASC, id ASC").
		Find(&plans).Error; err != nil {
		return nil, err
	}
	return plans, nil
}

func (s *RenewPlanStore) ReplaceForConnectionSKU(connectionID, localSKUID uint, plans []domain.RenewPlan) error {
	now := time.Now().UTC()
	return s.db.Transaction(func(tx *gorm.DB) error {
		return replaceRenewPlansTx(tx, connectionID, localSKUID, plans, now)
	})
}

func (s *Store) GetByOrderID(orderID uint) (*domain.Operation, error) {
	if orderID == 0 {
		return nil, nil
	}
	var op domain.Operation
	if err := s.db.Where("deleted_at IS NULL AND local_order_id = ?", orderID).First(&op).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &op, nil
}

// CreateRenewOrderRecord 在单事务内原子写入 orders、order_items 与 static_ip_operations。
func (s *Store) CreateRenewOrderRecord(order *orderdomain.Order, item *orderdomain.OrderItem, op *domain.Operation) error {
	if order == nil || item == nil || op == nil {
		return staticipcontract.ErrInvalidInput
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(order).Error; err != nil {
			return err
		}
		item.OrderID = order.ID
		if err := tx.Create(item).Error; err != nil {
			return err
		}
		op.LocalOrderID = order.ID
		op.LocalOrderNo = order.OrderNo
		if err := tx.Create(op).Error; err != nil {
			return err
		}
		return nil
	})
}

func (s *Store) ApplyRenewFulfillment(cmd staticipcontract.ApplyRenewFulfillmentCommand) (*domain.Operation, error) {
	if cmd.OperationID == 0 || cmd.LocalOrderID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	completedAt := cmd.CompletedAt.UTC()
	if completedAt.IsZero() {
		completedAt = time.Now().UTC()
	}

	var result domain.Operation
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var op domain.Operation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND id = ?", cmd.OperationID).
			First(&op).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return staticipcontract.ErrNotFound
			}
			return err
		}

		if op.Status == constants.StaticIPOperationStatusCompleted {
			if err := ensureRenewFulfillmentRecordTx(tx, cmd.LocalOrderID, cmd.FulfillmentPayload, cmd.FulfillmentDeliveryData, completedAt, false); err != nil {
				return err
			}
			result = op
			return nil
		}

		for _, u := range cmd.Updates {
			if u.InstanceID == 0 || u.ExpireAt.IsZero() {
				continue
			}
			expireUTC := u.ExpireAt.UTC()
			updates := map[string]any{
				"expire_at":          expireUTC,
				"status":             constants.StaticIPStatusActive,
				"last_synced_at":     completedAt,
				"reminded_tier_days": 0,
				"reminded_expire_at": nil,
				"updated_at":         completedAt,
			}
			if v := strings.TrimSpace(u.Host); v != "" {
				updates["host"] = v
			}
			if v := strings.TrimSpace(u.ExitIP); v != "" {
				updates["exit_ip"] = v
			}
			if v := strings.TrimSpace(u.Port); v != "" {
				updates["port"] = v
			}
			if v := strings.TrimSpace(u.Username); v != "" {
				updates["username"] = v
			}
			if v := strings.TrimSpace(u.Password); v != "" {
				updates["password"] = v
			}
			if v := strings.TrimSpace(u.Protocol); v != "" {
				updates["protocol"] = v
			}
			if u.Mbps > 0 {
				updates["mbps"] = u.Mbps
			}
			if len(u.ProviderMeta) > 0 {
				updates["provider_meta"] = u.ProviderMeta
			}
			if err := tx.Model(&domain.Instance{}).
				Where("id = ? AND deleted_at IS NULL", u.InstanceID).
				Updates(updates).Error; err != nil {
				return err
			}
		}

		opUpdates := map[string]any{
			"status":               constants.StaticIPOperationStatusCompleted,
			"procurement_order_id": cmd.ProcurementOrderID,
			"result_meta":          cmd.Receipt,
			"completed_at":         completedAt,
			"updated_at":           completedAt,
		}
		if err := tx.Model(&domain.Operation{}).
			Where("id = ? AND deleted_at IS NULL", op.ID).
			Updates(opUpdates).Error; err != nil {
			return err
		}

		if err := ensureRenewFulfillmentRecordTx(tx, cmd.LocalOrderID, cmd.FulfillmentPayload, cmd.FulfillmentDeliveryData, completedAt, true); err != nil {
			return err
		}

		op.Status = constants.StaticIPOperationStatusCompleted
		op.ProcurementOrderID = cmd.ProcurementOrderID
		op.ResultMeta = cmd.Receipt
		op.CompletedAt = &completedAt
		op.UpdatedAt = completedAt
		result = op
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func ensureRenewFulfillmentRecordTx(tx *gorm.DB, localOrderID uint, payload string, deliveryData jsonmap.JSON, completedAt time.Time, forceEnrich bool) error {
	if localOrderID == 0 {
		return nil
	}
	var existing fulfillmentdomain.Fulfillment
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("deleted_at IS NULL AND order_id = ?", localOrderID).
		First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		record := &fulfillmentdomain.Fulfillment{
			OrderID:       localOrderID,
			Type:          constants.FulfillmentTypeUpstream,
			Status:        constants.FulfillmentStatusDelivered,
			Payload:       payload,
			LogisticsJSON: deliveryData,
			DeliveredAt:   &completedAt,
			CreatedAt:     completedAt,
			UpdatedAt:     completedAt,
		}
		return tx.Create(record).Error
	}
	if err != nil {
		return err
	}

	hasRenewReceipt := existing.LogisticsJSON != nil && existing.LogisticsJSON["action"] == constants.ProcurementActionRenew
	if !forceEnrich && hasRenewReceipt {
		return nil
	}
	updates := map[string]any{
		"logistics_json": deliveryData,
		"updated_at":     completedAt,
	}
	if strings.TrimSpace(payload) != "" {
		updates["payload"] = payload
	}
	return tx.Model(&fulfillmentdomain.Fulfillment{}).
		Where("id = ? AND deleted_at IS NULL", existing.ID).
		Updates(updates).Error
}

func normalizeTimePtrUTC(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	utc := t.UTC()
	return &utc
}

func (s *Store) GetProductSKUMeta(productID, skuID uint) (*staticipcontract.ProductSKUMeta, error) {
	var product productdomain.Product
	if err := s.db.Select("id", "purchase_type", "fulfillment_type").
		Where("deleted_at IS NULL AND id = ?", productID).
		First(&product).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, staticipcontract.ErrProductNotFound
		}
		return nil, err
	}

	var sku productdomain.ProductSKU
	if err := s.db.Select("id", "product_id", "price_amount", "cost_price_amount", "is_active").
		Where("deleted_at IS NULL AND id = ?", skuID).
		First(&sku).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, staticipcontract.ErrSKUNotFound
		}
		return nil, err
	}
	if sku.ProductID != product.ID {
		return nil, staticipcontract.ErrSKUMismatch
	}

	return &staticipcontract.ProductSKUMeta{
		ProductID:          product.ID,
		SKUID:              sku.ID,
		PurchaseType:       product.PurchaseType,
		FulfillmentType:    product.FulfillmentType,
		SKUPriceAmount:     sku.PriceAmount,
		SKUCostPriceAmount: sku.CostPriceAmount,
		IsActive:           sku.IsActive,
	}, nil
}

func (s *Store) GetSKUMappingMeta(localSKUID uint) (*staticipcontract.SKUMappingMeta, error) {
	var sm mappingdomain.SKUMapping
	if err := s.db.Where("deleted_at IS NULL AND local_sku_id = ?", localSKUID).First(&sm).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var pm mappingdomain.Mapping
	if err := s.db.Where("deleted_at IS NULL AND id = ?", sm.ProductMappingID).First(&pm).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &staticipcontract.SKUMappingMeta{
		ProductMappingID:   pm.ID,
		SKUMappingID:       sm.ID,
		ConnectionID:       pm.ConnectionID,
		LocalProductID:     pm.LocalProductID,
		LocalSKUID:         sm.LocalSKUID,
		UpstreamProductKey: pm.UpstreamProductKey,
		UpstreamSpec:       sm.UpstreamSpec,
		UpstreamPrice:      sm.UpstreamPrice,
	}, nil
}

func (s *Store) SaveBinding(cmd staticipcontract.SaveBindingCommand) (*staticipcontract.SKUMappingMeta, error) {
	now := time.Now()
	var result staticipcontract.SKUMappingMeta

	err := s.db.Transaction(func(tx *gorm.DB) error {
		// 1. 强制本地商品为注册会员可购、上游履约且标记已映射。
		if err := tx.Model(&productdomain.Product{}).
			Where("id = ? AND deleted_at IS NULL", cmd.LocalProductID).
			Updates(map[string]any{
				"purchase_type":    constants.ProductPurchaseMember,
				"fulfillment_type": constants.FulfillmentTypeUpstream,
				"is_mapped":        true,
				"updated_at":       now,
			}).Error; err != nil {
			return err
		}

		// 2. 按需更新本地 SKU 售价与成本价，并同步商品展示的最低活跃 SKU 价格。
		if cmd.UpdateSKUPrice || cmd.UpdateSKUCost {
			skuUpdates := map[string]any{"updated_at": now}
			if cmd.UpdateSKUPrice {
				skuUpdates["price_amount"] = cmd.LocalPriceAmount
			}
			if cmd.UpdateSKUCost {
				skuUpdates["cost_price_amount"] = cmd.LocalCostAmount
			}
			if err := tx.Model(&productdomain.ProductSKU{}).
				Where("id = ? AND deleted_at IS NULL", cmd.LocalSKUID).
				Updates(skuUpdates).Error; err != nil {
				return err
			}

			var skus []productdomain.ProductSKU
			if err := tx.Select("price_amount", "cost_price_amount", "is_active").
				Where("product_id = ? AND deleted_at IS NULL", cmd.LocalProductID).
				Find(&skus).Error; err != nil {
				return err
			}
			minPrice, hasMinPrice, minCost, hasMinCost := computeMinSKUPrices(skus)
			productPriceUpdates := map[string]any{"updated_at": now}
			if cmd.UpdateSKUPrice && hasMinPrice {
				productPriceUpdates["price_amount"] = minPrice
			}
			if cmd.UpdateSKUCost && hasMinCost {
				productPriceUpdates["cost_price_amount"] = minCost
			}
			if len(productPriceUpdates) > 1 {
				if err := tx.Model(&productdomain.Product{}).
					Where("id = ? AND deleted_at IS NULL", cmd.LocalProductID).
					Updates(productPriceUpdates).Error; err != nil {
					return err
				}
			}
		}

		// 3. 幂等写入/复活 product_mappings。
		var pm mappingdomain.Mapping
		pmErr := tx.Unscoped().Where("local_product_id = ?", cmd.LocalProductID).First(&pm).Error
		if errors.Is(pmErr, gorm.ErrRecordNotFound) {
			pm = mappingdomain.Mapping{
				ConnectionID:            cmd.ConnectionID,
				LocalProductID:          cmd.LocalProductID,
				UpstreamProductID:       0,
				UpstreamProductKey:      cmd.SpecKey,
				UpstreamFulfillmentType: constants.FulfillmentTypeAuto,
				UpstreamStatus:          mappingdomain.UpstreamStatusActive,
				IsActive:                true,
				LastSyncedAt:            &now,
				CreatedAt:               now,
				UpdatedAt:               now,
			}
			if err := tx.Create(&pm).Error; err != nil {
				return err
			}
		} else if pmErr != nil {
			return pmErr
		} else {
			if err := tx.Unscoped().Model(&mappingdomain.Mapping{}).
				Where("id = ?", pm.ID).
				Updates(map[string]any{
					"connection_id":             cmd.ConnectionID,
					"upstream_product_id":       0,
					"upstream_product_key":      cmd.SpecKey,
					"upstream_fulfillment_type": constants.FulfillmentTypeAuto,
					"upstream_status":           mappingdomain.UpstreamStatusActive,
					"is_active":                 true,
					"last_synced_at":            &now,
					"deleted_at":                nil,
					"updated_at":                now,
				}).Error; err != nil {
				return err
			}
		}

		// 4. 幂等写入/复活 sku_mappings，并写入无限库存 -1 以通过下单库存校验。
		var sm mappingdomain.SKUMapping
		smErr := tx.Unscoped().Where("local_sku_id = ?", cmd.LocalSKUID).First(&sm).Error
		if errors.Is(smErr, gorm.ErrRecordNotFound) {
			sm = mappingdomain.SKUMapping{
				ProductMappingID: pm.ID,
				LocalSKUID:       cmd.LocalSKUID,
				UpstreamSKUID:    0,
				UpstreamSpec:     cmd.UpstreamSpec,
				UpstreamPrice:    cmd.UpstreamPrice,
				UpstreamStock:    constants.ManualStockUnlimited,
				UpstreamIsActive: true,
				StockSyncedAt:    &now,
				CreatedAt:        now,
				UpdatedAt:        now,
			}
			if err := tx.Create(&sm).Error; err != nil {
				return err
			}
		} else if smErr != nil {
			return smErr
		} else {
			if err := tx.Unscoped().Model(&mappingdomain.SKUMapping{}).
				Where("id = ?", sm.ID).
				Updates(map[string]any{
					"product_mapping_id": pm.ID,
					"upstream_sku_id":    0,
					"upstream_spec":      cmd.UpstreamSpec,
					"upstream_price":     cmd.UpstreamPrice,
					"upstream_stock":     constants.ManualStockUnlimited,
					"upstream_is_active": true,
					"stock_synced_at":    &now,
					"deleted_at":         nil,
					"updated_at":         now,
				}).Error; err != nil {
				return err
			}
		}

		// 5. 按需原子替换当前 (connection_id, local_sku_id) 的方案 2A 续费周期价，不触碰其他连接的历史方案。
		if cmd.ReplaceRenewPlans {
			if err := replaceRenewPlansTx(tx, cmd.ConnectionID, cmd.LocalSKUID, cmd.RenewPlans, now); err != nil {
				return err
			}
		}

		result = staticipcontract.SKUMappingMeta{
			ProductMappingID:   pm.ID,
			SKUMappingID:       sm.ID,
			ConnectionID:       cmd.ConnectionID,
			LocalProductID:     cmd.LocalProductID,
			LocalSKUID:         cmd.LocalSKUID,
			UpstreamProductKey: cmd.SpecKey,
			UpstreamSpec:       cmd.UpstreamSpec,
			UpstreamPrice:      cmd.UpstreamPrice,
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *Store) GetConnectionSummary(id uint) (*staticipcontract.ConnectionSummary, error) {
	if id == 0 {
		return nil, nil
	}
	var conn siteconnectiondomain.Connection
	err := s.db.Select(
		"id", "name", "protocol", "status",
		"exchange_rate", "price_markup_percent", "price_rounding_mode",
		"allow_new_purchase", "allow_renew",
	).Where("deleted_at IS NULL AND id = ?", id).First(&conn).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	summary := mapConnectionSummary(conn)
	return &summary, nil
}

func (s *Store) ListConnectionSummariesByIDs(ids []uint) (map[uint]staticipcontract.ConnectionSummary, error) {
	result := make(map[uint]staticipcontract.ConnectionSummary, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var conns []siteconnectiondomain.Connection
	if err := s.db.Select(
		"id", "name", "protocol", "status",
		"exchange_rate", "price_markup_percent", "price_rounding_mode",
		"allow_new_purchase", "allow_renew",
	).Where("deleted_at IS NULL AND id IN ?", ids).Find(&conns).Error; err != nil {
		return nil, err
	}
	for _, conn := range conns {
		result[conn.ID] = mapConnectionSummary(conn)
	}
	return result, nil
}

func replaceRenewPlansTx(tx *gorm.DB, connectionID, localSKUID uint, plans []domain.RenewPlan, now time.Time) error {
	if err := tx.Model(&domain.RenewPlan{}).
		Where("deleted_at IS NULL AND connection_id = ? AND local_sku_id = ?", connectionID, localSKUID).
		Updates(map[string]any{
			"deleted_at": now,
			"updated_at": now,
		}).Error; err != nil {
		return err
	}
	for i := range plans {
		plan := plans[i]
		plan.ID = 0
		plan.ConnectionID = connectionID
		plan.LocalSKUID = localSKUID
		plan.CreatedAt = now
		plan.UpdatedAt = now
		plan.DeletedAt = nil
		isActive := plan.IsActive
		if err := tx.Create(&plan).Error; err != nil {
			return err
		}
		// GORM 对带 default:true 的布尔字段在 Create 时会忽略 false 零值并回写 true，需显式落盘。
		if !isActive {
			if err := tx.Model(&domain.RenewPlan{}).Where("id = ?", plan.ID).UpdateColumn("is_active", false).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

func computeMinSKUPrices(skus []productdomain.ProductSKU) (money.Amount, bool, money.Amount, bool) {
	if len(skus) == 0 {
		return money.Amount{}, false, money.Amount{}, false
	}
	candidates := make([]productdomain.ProductSKU, 0, len(skus))
	for _, sku := range skus {
		if sku.IsActive {
			candidates = append(candidates, sku)
		}
	}
	if len(candidates) == 0 {
		candidates = skus
	}
	var minPrice decimal.Decimal
	var hasPrice bool
	var minCost decimal.Decimal
	var hasCost bool
	for _, sku := range candidates {
		if !hasPrice || sku.PriceAmount.Decimal.LessThan(minPrice) {
			minPrice = sku.PriceAmount.Decimal
			hasPrice = true
		}
		if sku.CostPriceAmount.Decimal.GreaterThan(decimal.Zero) {
			if !hasCost || sku.CostPriceAmount.Decimal.LessThan(minCost) {
				minCost = sku.CostPriceAmount.Decimal
				hasCost = true
			}
		}
	}
	return money.FromDecimal(minPrice), hasPrice, money.FromDecimal(minCost), hasCost
}

func mapConnectionSummary(conn siteconnectiondomain.Connection) staticipcontract.ConnectionSummary {
	return staticipcontract.ConnectionSummary{
		ID:                 conn.ID,
		Name:               conn.Name,
		Protocol:           conn.Protocol,
		Status:             conn.Status,
		ExchangeRate:       conn.ExchangeRate,
		PriceMarkupPercent: conn.PriceMarkupPercent,
		PriceRoundingMode:  conn.PriceRoundingMode,
		AllowNewPurchase:   conn.AllowNewPurchase,
		AllowRenew:         conn.AllowRenew,
	}
}
