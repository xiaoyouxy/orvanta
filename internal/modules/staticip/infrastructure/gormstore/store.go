package gormstore

import (
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// Store 实现 staticip 模块的全部 GORM 持久化端口。
type Store struct {
	db *gorm.DB
}

var (
	_ staticipcontract.InstanceRepository  = (*Store)(nil)
	_ staticipcontract.RenewPlanRepository = (*Store)(nil)
	_ staticipcontract.BindingStore        = (*Store)(nil)
)

// New 创建 staticip GORM 仓库。
func New(db *gorm.DB) *Store {
	if db == nil {
		panic("staticip gormstore: db is nil")
	}
	return &Store{db: db}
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
	now := time.Now()
	return s.db.Transaction(func(tx *gorm.DB) error {
		for _, inst := range instances {
			if inst == nil {
				continue
			}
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
	now := time.Now()
	if instance.UpdatedAt.IsZero() {
		instance.UpdatedAt = now
	}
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

func (s *Store) ListByConnectionAndSKU(connectionID, localSKUID uint, activeOnly bool) ([]domain.RenewPlan, error) {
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

func (s *Store) ListActiveByConnectionIDs(connectionIDs []uint) ([]domain.RenewPlan, error) {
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

func (s *Store) ReplaceForConnectionSKU(connectionID, localSKUID uint, plans []domain.RenewPlan) error {
	now := time.Now()
	return s.db.Transaction(func(tx *gorm.DB) error {
		return replaceRenewPlansTx(tx, connectionID, localSKUID, plans, now)
	})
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
