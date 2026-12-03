package gormstore

import (
	"errors"
	"strings"
	"time"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/staticipsupply/application"
	"github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/persistence/gormutil"
	"github.com/dujiao-next/internal/shared/money"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const repriceChunkSize = 400

var _ application.RepriceRepository = (*Store)(nil)

type renewPlanRow struct {
	ID             uint         `gorm:"column:id"`
	ConnectionID   uint         `gorm:"column:connection_id"`
	LocalProductID uint         `gorm:"column:local_product_id"`
	LocalSKUID     uint         `gorm:"column:local_sku_id"`
	SpecKey        string       `gorm:"column:spec_key"`
	ProviderPlanID string       `gorm:"column:provider_plan_id"`
	Name           string       `gorm:"column:name"`
	DurationDays   int          `gorm:"column:duration_days"`
	UpstreamPrice  money.Amount `gorm:"column:upstream_price"`
	PriceAmount    money.Amount `gorm:"column:price_amount"`
	AutoPricing    bool         `gorm:"column:auto_pricing"`
	IsActive       bool         `gorm:"column:is_active"`
}

type supplyRenewPlanRow struct {
	ID               uint         `gorm:"primarykey;column:id"`
	ConnectionID     uint         `gorm:"column:connection_id"`
	LocalProductID   uint         `gorm:"column:local_product_id"`
	LocalSKUID       uint         `gorm:"column:local_sku_id"`
	SpecKey          string       `gorm:"column:spec_key"`
	ProviderPlanID   string       `gorm:"column:provider_plan_id"`
	Name             string       `gorm:"column:name"`
	DurationDays     int          `gorm:"column:duration_days"`
	UpstreamPrice    money.Amount `gorm:"column:upstream_price"`
	UpstreamCurrency string       `gorm:"column:upstream_currency"`
	PriceAmount      money.Amount `gorm:"column:price_amount"`
	Currency         string       `gorm:"column:currency"`
	AutoPricing      bool         `gorm:"column:auto_pricing"`
	IsActive         bool         `gorm:"column:is_active"`
	SortOrder        int          `gorm:"column:sort_order"`
	CreatedAt        time.Time    `gorm:"column:created_at"`
	UpdatedAt        time.Time    `gorm:"column:updated_at"`
	DeletedAt        *time.Time   `gorm:"column:deleted_at"`
}

func (supplyRenewPlanRow) TableName() string { return "static_ip_renew_plans" }

func (r supplyRenewPlanRow) toContract() contract.SupplyRenewPlan {
	return contract.SupplyRenewPlan{
		ID:               r.ID,
		ConnectionID:     r.ConnectionID,
		LocalProductID:   r.LocalProductID,
		LocalSKUID:       r.LocalSKUID,
		SpecKey:          r.SpecKey,
		ProviderPlanID:   r.ProviderPlanID,
		Name:             r.Name,
		DurationDays:     r.DurationDays,
		UpstreamPrice:    r.UpstreamPrice,
		UpstreamCurrency: r.UpstreamCurrency,
		PriceAmount:      r.PriceAmount,
		Currency:         r.Currency,
		AutoPricing:      r.AutoPricing,
		IsActive:         r.IsActive,
		SortOrder:        r.SortOrder,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
}

func (s *Store) ListRoutesByConnectionID(connectionID, productLineID uint) ([]domain.SKURoute, error) {
	if connectionID == 0 {
		return []domain.SKURoute{}, nil
	}
	query := s.db.Model(&domain.SKURoute{}).
		Where("static_ip_sku_routes.deleted_at IS NULL AND static_ip_sku_routes.connection_id = ?", connectionID)
	if productLineID > 0 {
		query = query.Joins(
			"INNER JOIN product_skus ON product_skus.id = static_ip_sku_routes.local_sku_id AND product_skus.deleted_at IS NULL",
		).Joins(
			"INNER JOIN static_ip_product_lines ON static_ip_product_lines.local_product_id = product_skus.product_id AND static_ip_product_lines.deleted_at IS NULL",
		).Where("static_ip_product_lines.id = ?", productLineID)
	}
	var routes []domain.SKURoute
	if err := query.Select("static_ip_sku_routes.*").
		Order("static_ip_sku_routes.local_sku_id ASC, static_ip_sku_routes.priority ASC, static_ip_sku_routes.id ASC").
		Find(&routes).Error; err != nil {
		return nil, err
	}
	return routes, nil
}

func (s *Store) ListRoutesBySKUIDs(skuIDs []uint) ([]domain.SKURoute, error) {
	if len(skuIDs) == 0 {
		return []domain.SKURoute{}, nil
	}
	out := make([]domain.SKURoute, 0, len(skuIDs)*2)
	for start := 0; start < len(skuIDs); start += repriceChunkSize {
		end := start + repriceChunkSize
		if end > len(skuIDs) {
			end = len(skuIDs)
		}
		var chunk []domain.SKURoute
		if err := s.db.Where("deleted_at IS NULL AND local_sku_id IN ?", skuIDs[start:end]).
			Order("local_sku_id ASC, priority ASC, id ASC").
			Find(&chunk).Error; err != nil {
			return nil, err
		}
		out = append(out, chunk...)
	}
	return out, nil
}

func (s *Store) ListRenewPlansByConnectionID(connectionID uint) ([]application.RenewPlanSnapshot, error) {
	if connectionID == 0 {
		return []application.RenewPlanSnapshot{}, nil
	}
	var rows []renewPlanRow
	err := s.db.Table("static_ip_renew_plans").
		Select("id, connection_id, local_product_id, local_sku_id, spec_key, provider_plan_id, name, duration_days, upstream_price, price_amount, auto_pricing, is_active").
		Where("deleted_at IS NULL AND connection_id = ? AND is_active = ?", connectionID, true).
		Order("sort_order ASC, duration_days ASC, id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]application.RenewPlanSnapshot, 0, len(rows))
	for _, r := range rows {
		out = append(out, application.RenewPlanSnapshot{
			ID:             r.ID,
			ConnectionID:   r.ConnectionID,
			LocalProductID: r.LocalProductID,
			LocalSKUID:     r.LocalSKUID,
			SpecKey:        r.SpecKey,
			ProviderPlanID: r.ProviderPlanID,
			Name:           r.Name,
			DurationDays:   r.DurationDays,
			UpstreamPrice:  r.UpstreamPrice,
			PriceAmount:    r.PriceAmount,
			AutoPricing:    r.AutoPricing,
			IsActive:       r.IsActive,
		})
	}
	return out, nil
}

func (s *Store) BatchUpdateSKUPrices(updates []application.SKUPriceUpdate, now time.Time) error {
	if len(updates) == 0 {
		return nil
	}
	nowUTC := now.UTC()
	tx := s.db.Session(&gorm.Session{PrepareStmt: true})
	for _, u := range updates {
		if err := tx.Model(&productdomain.ProductSKU{}).
			Where("id = ? AND deleted_at IS NULL", u.SKUID).
			Updates(map[string]any{
				"price_amount":      u.PriceAmount,
				"cost_price_amount": u.CostPriceAmount,
				"updated_at":        nowUTC,
			}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) BatchUpdateRenewPlanPrices(updates []application.RenewPlanPriceUpdate, now time.Time) error {
	if len(updates) == 0 {
		return nil
	}
	nowUTC := now.UTC()
	tx := s.db.Session(&gorm.Session{PrepareStmt: true})
	for _, u := range updates {
		if err := tx.Table("static_ip_renew_plans").
			Where("id = ? AND deleted_at IS NULL", u.RenewPlanID).
			Updates(map[string]any{
				"price_amount": u.PriceAmount,
				"updated_at":   nowUTC,
			}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) BatchPauseRoutes(routeIDs []uint, now time.Time) error {
	if len(routeIDs) == 0 {
		return nil
	}
	nowUTC := now.UTC()
	for start := 0; start < len(routeIDs); start += repriceChunkSize {
		end := start + repriceChunkSize
		if end > len(routeIDs) {
			end = len(routeIDs)
		}
		if err := s.db.Model(&domain.SKURoute{}).
			Where("id IN ? AND deleted_at IS NULL", routeIDs[start:end]).
			Updates(map[string]any{
				"route_status": domain.RouteStatusPaused,
				"updated_at":   nowUTC,
			}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) LockConnectionForUpdate(connectionID uint) error {
	if connectionID == 0 {
		return contract.ErrInvalidInput
	}
	var id uint
	if err := s.db.Table("site_connections").
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id").
		Where("id = ? AND deleted_at IS NULL", connectionID).
		Take(&id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return contract.ErrConnectionNotFound
		}
		return err
	}
	return nil
}

func (s *Store) ListSupplyRenewPlans(filter contract.SupplyRenewPlanListFilter) ([]contract.SupplyRenewPlan, int64, error) {
	query := s.db.Model(&supplyRenewPlanRow{}).
		Where("static_ip_renew_plans.deleted_at IS NULL AND static_ip_renew_plans.local_sku_id = 0")
	if filter.ConnectionID > 0 {
		query = query.Where("static_ip_renew_plans.connection_id = ?", filter.ConnectionID)
	}
	if filter.ProductLineID > 0 {
		query = query.Joins(
			"INNER JOIN static_ip_product_lines ON static_ip_product_lines.local_product_id = static_ip_renew_plans.local_product_id AND static_ip_product_lines.deleted_at IS NULL",
		).Where("static_ip_product_lines.id = ?", filter.ProductLineID)
	}
	if specKey := strings.TrimSpace(filter.SpecKey); specKey != "" {
		like := "%" + specKey + "%"
		query = applyCaseInsensitiveLike(s.db, query, "static_ip_renew_plans.spec_key", like)
	}
	if cc := strings.ToUpper(strings.TrimSpace(filter.CountryCode)); cc != "" {
		query = applySpecKeyCountryFilter(s.db, query, "static_ip_renew_plans.spec_key", cc)
	}
	if filter.IsActive != nil {
		query = query.Where("static_ip_renew_plans.is_active = ?", *filter.IsActive)
	}
	if filter.AutoPricing != nil {
		query = query.Where("static_ip_renew_plans.auto_pricing = ?", *filter.AutoPricing)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	query = query.Select("static_ip_renew_plans.*").
		Order("static_ip_renew_plans.connection_id ASC, static_ip_renew_plans.spec_key ASC, static_ip_renew_plans.sort_order ASC, static_ip_renew_plans.duration_days ASC, static_ip_renew_plans.id ASC")
	query = gormutil.ApplyPagination(query, filter.Page, filter.PageSize)

	var rows []supplyRenewPlanRow
	if err := query.Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]contract.SupplyRenewPlan, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toContract())
	}
	return out, total, nil
}

func (s *Store) ListSupplyRenewPlansByConnectionID(connectionID uint) ([]contract.SupplyRenewPlan, error) {
	if connectionID == 0 {
		return []contract.SupplyRenewPlan{}, nil
	}
	var rows []supplyRenewPlanRow
	if err := s.db.Model(&supplyRenewPlanRow{}).
		Where("deleted_at IS NULL AND connection_id = ? AND local_sku_id = 0", connectionID).
		Order("spec_key ASC, duration_days ASC, id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]contract.SupplyRenewPlan, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toContract())
	}
	return out, nil
}

func (s *Store) GetSupplyRenewPlanByID(id uint) (*contract.SupplyRenewPlan, error) {
	if id == 0 {
		return nil, nil
	}
	var row supplyRenewPlanRow
	if err := s.db.Model(&supplyRenewPlanRow{}).
		Where("deleted_at IS NULL AND id = ? AND local_sku_id = 0", id).
		First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	plan := row.toContract()
	return &plan, nil
}

func (s *Store) GetSupplyRenewPlanByKey(connectionID uint, specKey string, durationDays int) (*contract.SupplyRenewPlan, error) {
	trimmedSpec := strings.TrimSpace(specKey)
	if connectionID == 0 || trimmedSpec == "" || durationDays <= 0 {
		return nil, nil
	}
	var row supplyRenewPlanRow
	if err := s.db.Model(&supplyRenewPlanRow{}).
		Where("deleted_at IS NULL AND connection_id = ? AND local_sku_id = 0 AND spec_key = ? AND duration_days = ?", connectionID, trimmedSpec, durationDays).
		First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	plan := row.toContract()
	return &plan, nil
}

func (s *Store) CreateSupplyRenewPlan(plan *contract.SupplyRenewPlan) error {
	if plan == nil {
		return contract.ErrInvalidInput
	}
	row := supplyRenewPlanRow{
		ConnectionID:     plan.ConnectionID,
		LocalProductID:   plan.LocalProductID,
		LocalSKUID:       0,
		SpecKey:          plan.SpecKey,
		ProviderPlanID:   plan.ProviderPlanID,
		Name:             plan.Name,
		DurationDays:     plan.DurationDays,
		UpstreamPrice:    plan.UpstreamPrice,
		UpstreamCurrency: plan.UpstreamCurrency,
		PriceAmount:      plan.PriceAmount,
		Currency:         plan.Currency,
		AutoPricing:      plan.AutoPricing,
		IsActive:         plan.IsActive,
		SortOrder:        plan.SortOrder,
		CreatedAt:        plan.CreatedAt,
		UpdatedAt:        plan.UpdatedAt,
	}
	if err := gormutil.CreatePreservingFalseBools(s.db, &row, map[string]*bool{
		"auto_pricing": &row.AutoPricing,
		"is_active":    &row.IsActive,
	}); err != nil {
		return err
	}
	plan.ID = row.ID
	plan.LocalSKUID = 0
	plan.CreatedAt = row.CreatedAt
	plan.UpdatedAt = row.UpdatedAt
	return nil
}

func (s *Store) UpdateSupplyRenewPlan(plan *contract.SupplyRenewPlan) error {
	if plan == nil || plan.ID == 0 {
		return contract.ErrInvalidInput
	}
	res := s.db.Table("static_ip_renew_plans").
		Where("id = ? AND local_sku_id = 0 AND deleted_at IS NULL", plan.ID).
		Updates(map[string]any{
			"local_product_id":  plan.LocalProductID,
			"provider_plan_id":  plan.ProviderPlanID,
			"name":              plan.Name,
			"duration_days":     plan.DurationDays,
			"upstream_price":    plan.UpstreamPrice,
			"upstream_currency": plan.UpstreamCurrency,
			"price_amount":      plan.PriceAmount,
			"currency":          plan.Currency,
			"auto_pricing":      plan.AutoPricing,
			"is_active":         plan.IsActive,
			"sort_order":        plan.SortOrder,
			"updated_at":        plan.UpdatedAt.UTC(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return contract.ErrNotFound
	}
	return nil
}
