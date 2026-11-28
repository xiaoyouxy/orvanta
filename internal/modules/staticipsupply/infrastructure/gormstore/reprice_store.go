package gormstore

import (
	"time"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/staticipsupply/application"
	"github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/shared/money"
	"gorm.io/gorm"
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
