package gormstore

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/persistence/gormutil"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"gorm.io/gorm"
)

// Store implements staticipsupply persistence using GORM for SQLite and PostgreSQL.
type Store struct {
	db *gorm.DB
}

var _ contract.Repository = (*Store)(nil)

// New creates a GORM-backed staticipsupply repository.
func New(db *gorm.DB) *Store {
	if db == nil {
		panic("staticipsupply gormstore: db is nil")
	}
	return &Store{db: db}
}

func (s *Store) WithinTransaction(fn func(tx contract.Repository) error) error {
	if fn == nil {
		return nil
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		return fn(&Store{db: tx})
	})
}

func (s *Store) ListProductLines() ([]domain.ProductLine, error) {
	var lines []domain.ProductLine
	if err := s.db.Where("deleted_at IS NULL").
		Order("sort_order ASC, id ASC").
		Find(&lines).Error; err != nil {
		return nil, err
	}
	return lines, nil
}

type productLineAdminRow struct {
	ID                   uint          `gorm:"column:id"`
	Code                 string        `gorm:"column:code"`
	LocalProductID       uint          `gorm:"column:local_product_id"`
	ProxyCategory        string        `gorm:"column:proxy_category"`
	NameJSON             jsonmap.JSON  `gorm:"column:name_json;type:json"`
	DescriptionJSON      jsonmap.JSON  `gorm:"column:description_json;type:json"`
	CapabilityContract   jsonmap.JSON  `gorm:"column:capability_contract;type:json"`
	Status               string        `gorm:"column:status"`
	SortOrder            int           `gorm:"column:sort_order"`
	CreatedAt            time.Time     `gorm:"column:created_at"`
	UpdatedAt            time.Time     `gorm:"column:updated_at"`
	AffiliateRatePercent *money.Amount `gorm:"column:affiliate_rate_percent"`
}

func (r productLineAdminRow) toView() contract.ProductLineAdminView {
	return contract.ProductLineAdminView{
		ProductLine: domain.ProductLine{
			ID:                 r.ID,
			Code:               r.Code,
			LocalProductID:     r.LocalProductID,
			ProxyCategory:      r.ProxyCategory,
			NameJSON:           r.NameJSON,
			DescriptionJSON:    r.DescriptionJSON,
			CapabilityContract: r.CapabilityContract,
			Status:             r.Status,
			SortOrder:          r.SortOrder,
			CreatedAt:          r.CreatedAt,
			UpdatedAt:          r.UpdatedAt,
		},
		AffiliateRatePercent: r.AffiliateRatePercent,
	}
}

func (s *Store) ListProductLineAdminViews() ([]contract.ProductLineAdminView, error) {
	var rows []productLineAdminRow
	err := s.db.Table("static_ip_product_lines AS l").
		Select(
			"l.id, l.code, l.local_product_id, l.proxy_category, l.name_json, l.description_json, " +
				"l.capability_contract, l.status, l.sort_order, l.created_at, l.updated_at, " +
				"p.affiliate_rate_percent",
		).
		Joins("LEFT JOIN products AS p ON p.id = l.local_product_id AND p.deleted_at IS NULL").
		Where("l.deleted_at IS NULL").
		Order("l.sort_order ASC, l.id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]contract.ProductLineAdminView, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toView())
	}
	return out, nil
}

func (s *Store) GetProductLineAdminViewByID(id uint) (*contract.ProductLineAdminView, error) {
	if id == 0 {
		return nil, nil
	}
	var rows []productLineAdminRow
	err := s.db.Table("static_ip_product_lines AS l").
		Select(
			"l.id, l.code, l.local_product_id, l.proxy_category, l.name_json, l.description_json, "+
				"l.capability_contract, l.status, l.sort_order, l.created_at, l.updated_at, "+
				"p.affiliate_rate_percent",
		).
		Joins("LEFT JOIN products AS p ON p.id = l.local_product_id AND p.deleted_at IS NULL").
		Where("l.deleted_at IS NULL AND l.id = ?", id).
		Limit(1).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	view := rows[0].toView()
	return &view, nil
}

type activeLineProductRow struct {
	ID                  uint           `gorm:"column:id"`
	Code                string         `gorm:"column:code"`
	LocalProductID      uint           `gorm:"column:local_product_id"`
	ProxyCategory       string         `gorm:"column:proxy_category"`
	NameJSON            jsonmap.JSON   `gorm:"column:name_json;type:json"`
	DescriptionJSON     jsonmap.JSON   `gorm:"column:description_json;type:json"`
	CapabilityContract  jsonmap.JSON   `gorm:"column:capability_contract;type:json"`
	Status              string         `gorm:"column:status"`
	SortOrder           int            `gorm:"column:sort_order"`
	CreatedAt           time.Time      `gorm:"column:created_at"`
	UpdatedAt           time.Time      `gorm:"column:updated_at"`
	ProductIsActive     bool           `gorm:"column:product_is_active"`
	PurchaseType        string         `gorm:"column:purchase_type"`
	MinPurchaseQuantity int            `gorm:"column:min_purchase_quantity"`
	MaxPurchaseQuantity int            `gorm:"column:max_purchase_quantity"`
	WholesalePricesRaw  sql.NullString `gorm:"column:wholesale_prices"`
}

func (s *Store) ListActiveLinesWithProducts() ([]contract.ProductLineWithProduct, error) {
	var rows []activeLineProductRow
	err := s.db.Table("static_ip_product_lines AS l").
		Select(
			"l.id, l.code, l.local_product_id, l.proxy_category, l.name_json, l.description_json, "+
				"l.capability_contract, l.status, l.sort_order, l.created_at, l.updated_at, "+
				"p.is_active AS product_is_active, p.purchase_type, p.min_purchase_quantity, "+
				"p.max_purchase_quantity, p.wholesale_prices",
		).
		Joins("INNER JOIN products AS p ON p.id = l.local_product_id AND p.deleted_at IS NULL").
		Where("l.deleted_at IS NULL AND l.status = ? AND p.is_active = ?", domain.ProductLineStatusActive, true).
		Order("l.sort_order ASC, l.id ASC").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	out := make([]contract.ProductLineWithProduct, 0, len(rows))
	for _, row := range rows {
		var tiers productdomain.WholesalePriceTiers
		if row.WholesalePricesRaw.Valid && strings.TrimSpace(row.WholesalePricesRaw.String) != "" {
			_ = json.Unmarshal([]byte(row.WholesalePricesRaw.String), &tiers)
		}
		out = append(out, contract.ProductLineWithProduct{
			Line: domain.ProductLine{
				ID:                 row.ID,
				Code:               row.Code,
				LocalProductID:     row.LocalProductID,
				ProxyCategory:      row.ProxyCategory,
				NameJSON:           row.NameJSON,
				DescriptionJSON:    row.DescriptionJSON,
				CapabilityContract: row.CapabilityContract,
				Status:             row.Status,
				SortOrder:          row.SortOrder,
				CreatedAt:          row.CreatedAt,
				UpdatedAt:          row.UpdatedAt,
			},
			Product: contract.ProductSnapshot{
				ID:                  row.LocalProductID,
				IsActive:            row.ProductIsActive,
				PurchaseType:        row.PurchaseType,
				MinPurchaseQuantity: row.MinPurchaseQuantity,
				MaxPurchaseQuantity: row.MaxPurchaseQuantity,
				WholesalePrices:     tiers,
			},
		})
	}
	return out, nil
}

func (s *Store) GetProductLineByID(id uint) (*domain.ProductLine, error) {
	if id == 0 {
		return nil, nil
	}
	var line domain.ProductLine
	if err := s.db.Where("deleted_at IS NULL AND id = ?", id).First(&line).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &line, nil
}

func (s *Store) GetProductLineByCode(code string) (*domain.ProductLine, error) {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return nil, nil
	}
	var line domain.ProductLine
	if err := s.db.Where("deleted_at IS NULL AND code = ?", trimmed).First(&line).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &line, nil
}

func (s *Store) GetProductLineByLocalProductID(localProductID uint) (*domain.ProductLine, error) {
	if localProductID == 0 {
		return nil, nil
	}
	var line domain.ProductLine
	if err := s.db.Where("deleted_at IS NULL AND local_product_id = ?", localProductID).First(&line).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &line, nil
}

func (s *Store) CreateProductLine(line *domain.ProductLine) error {
	if line == nil {
		return contract.ErrInvalidInput
	}
	return s.db.Create(line).Error
}

func (s *Store) UpdateProductLine(line *domain.ProductLine) error {
	if line == nil || line.ID == 0 {
		return contract.ErrInvalidInput
	}
	return s.db.Save(line).Error
}

func (s *Store) ListRoutes(filter contract.RouteListFilter) ([]domain.SKURoute, int64, error) {
	query := s.db.Model(&domain.SKURoute{}).Where("static_ip_sku_routes.deleted_at IS NULL")
	if filter.ProductLineID > 0 {
		query = query.Joins(
			"INNER JOIN product_skus ON product_skus.id = static_ip_sku_routes.local_sku_id AND product_skus.deleted_at IS NULL",
		).Joins(
			"INNER JOIN static_ip_product_lines ON static_ip_product_lines.local_product_id = product_skus.product_id AND static_ip_product_lines.deleted_at IS NULL",
		).Where("static_ip_product_lines.id = ?", filter.ProductLineID)
	}
	if filter.LocalSKUID > 0 {
		query = query.Where("static_ip_sku_routes.local_sku_id = ?", filter.LocalSKUID)
	}
	if filter.ConnectionID > 0 {
		query = query.Where("static_ip_sku_routes.connection_id = ?", filter.ConnectionID)
	}
	if status := strings.TrimSpace(filter.RouteStatus); status != "" {
		query = query.Where("static_ip_sku_routes.route_status = ?", status)
	}
	if cc := strings.ToUpper(strings.TrimSpace(filter.CountryCode)); cc != "" {
		query = applySpecKeyCountryFilter(s.db, query, "static_ip_sku_routes.renew_spec_key", cc)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	query = query.Select("static_ip_sku_routes.*").
		Order("static_ip_sku_routes.local_sku_id ASC, static_ip_sku_routes.priority ASC, static_ip_sku_routes.id ASC")
	if filter.Page > 0 && filter.PageSize > 0 {
		query = query.Offset((filter.Page - 1) * filter.PageSize).Limit(filter.PageSize)
	}

	var routes []domain.SKURoute
	if err := query.Find(&routes).Error; err != nil {
		return nil, 0, err
	}
	return routes, total, nil
}

func (s *Store) ListRoutesBySKUID(localSKUID uint) ([]domain.SKURoute, error) {
	if localSKUID == 0 {
		return []domain.SKURoute{}, nil
	}
	var routes []domain.SKURoute
	if err := s.db.Where("deleted_at IS NULL AND local_sku_id = ?", localSKUID).
		Order("priority ASC, id ASC").
		Find(&routes).Error; err != nil {
		return nil, err
	}
	return routes, nil
}

func (s *Store) ListActiveConnectionRoutesByProductIDs(productIDs []uint) ([]domain.SKURoute, error) {
	if len(productIDs) == 0 {
		return []domain.SKURoute{}, nil
	}
	type routeWithProtocol struct {
		domain.SKURoute
		ConnectionProtocol string `gorm:"column:connection_protocol"`
	}
	var rows []routeWithProtocol
	err := s.db.Table("static_ip_sku_routes").
		Select(
			"static_ip_sku_routes.id, static_ip_sku_routes.local_sku_id, static_ip_sku_routes.connection_id, static_ip_sku_routes.provider_spec_json, "+
				"static_ip_sku_routes.stock_mode, static_ip_sku_routes.stock_status, static_ip_sku_routes.stock_quantity, "+
				"static_ip_sku_routes.priority, static_ip_sku_routes.route_status, static_ip_sku_routes.circuit_open_until, "+
				"site_connections.protocol AS connection_protocol",
		).
		Joins("INNER JOIN product_skus ON product_skus.id = static_ip_sku_routes.local_sku_id").
		Joins("INNER JOIN site_connections ON site_connections.id = static_ip_sku_routes.connection_id").
		Where(
			"static_ip_sku_routes.deleted_at IS NULL "+
				"AND product_skus.deleted_at IS NULL AND product_skus.is_active = ? AND product_skus.product_id IN ? "+
				"AND site_connections.deleted_at IS NULL AND site_connections.status = ? AND site_connections.allow_new_purchase = ?",
			true, productIDs, constants.ConnectionStatusActive, true,
		).
		Order("static_ip_sku_routes.local_sku_id ASC, static_ip_sku_routes.priority ASC, static_ip_sku_routes.id ASC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	routes := make([]domain.SKURoute, len(rows))
	for i := range rows {
		routes[i] = rows[i].SKURoute
		routes[i].ConnectionProtocol = strings.TrimSpace(rows[i].ConnectionProtocol)
	}
	return routes, nil
}

func (s *Store) GetRouteByID(routeID uint) (*domain.SKURoute, error) {
	if routeID == 0 {
		return nil, nil
	}
	var route domain.SKURoute
	if err := s.db.Where("deleted_at IS NULL AND id = ?", routeID).First(&route).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &route, nil
}

func (s *Store) GetRouteByUniqueKey(localSKUID, connectionID uint, offerKey string) (*domain.SKURoute, error) {
	var route domain.SKURoute
	err := s.db.Where(
		"deleted_at IS NULL AND local_sku_id = ? AND connection_id = ? AND provider_offer_key = ?",
		localSKUID, connectionID, strings.TrimSpace(offerKey),
	).First(&route).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &route, nil
}

func (s *Store) CreateRoute(route *domain.SKURoute) error {
	if route == nil {
		return contract.ErrInvalidInput
	}
	return s.db.Create(route).Error
}

func (s *Store) UpdateRoute(route *domain.SKURoute) error {
	if route == nil || route.ID == 0 {
		return contract.ErrInvalidInput
	}
	return s.db.Save(route).Error
}

func (s *Store) ResetRouteCircuit(routeID uint, now time.Time) (*domain.SKURoute, error) {
	if routeID == 0 {
		return nil, contract.ErrInvalidInput
	}
	res := s.db.Model(&domain.SKURoute{}).
		Where("id = ? AND deleted_at IS NULL", routeID).
		Updates(map[string]any{
			"route_status":         domain.RouteStatusActive,
			"consecutive_failures": 0,
			"circuit_open_until":   nil,
			"last_failure_code":    "",
			"updated_at":           now.UTC(),
		})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, contract.ErrNotFound
	}
	return s.GetRouteByID(routeID)
}

// RecordRouteFailureAtomic increments consecutive_failures and atomically trips circuit_open in one SQL statement.
func (s *Store) RecordRouteFailureAtomic(routeID uint, failureCode string, threshold int, cooldown time.Duration, now time.Time) (*domain.SKURoute, error) {
	if routeID == 0 {
		return nil, contract.ErrInvalidInput
	}
	if threshold <= 0 {
		threshold = domain.DefaultCircuitFailureThreshold
	}
	if cooldown <= 0 {
		cooldown = domain.DefaultCircuitCooldown
	}
	nowUTC := now.UTC()
	openUntil := nowUTC.Add(cooldown)
	res := s.db.Model(&domain.SKURoute{}).
		Where("id = ? AND deleted_at IS NULL", routeID).
		Updates(map[string]any{
			"consecutive_failures": gorm.Expr("consecutive_failures + 1"),
			"route_status": gorm.Expr(
				"CASE WHEN route_status <> ? AND consecutive_failures + 1 >= ? THEN ? ELSE route_status END",
				domain.RouteStatusPaused, threshold, domain.RouteStatusCircuitOpen,
			),
			"circuit_open_until": gorm.Expr(
				"CASE WHEN route_status <> ? AND consecutive_failures + 1 >= ? THEN ? ELSE circuit_open_until END",
				domain.RouteStatusPaused, threshold, openUntil,
			),
			"last_failure_code": strings.TrimSpace(failureCode),
			"updated_at":        nowUTC,
		})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, contract.ErrNotFound
	}
	return s.GetRouteByID(routeID)
}

func applyCaseInsensitiveLike(db, query *gorm.DB, column, pattern string) *gorm.DB {
	if dialect := gormutil.DialectName(db); dialect == "postgres" || dialect == "postgresql" {
		return query.Where(column+" ILIKE ?", pattern)
	}
	return query.Where(column+" LIKE ?", pattern)
}

func applySpecKeyCountryFilter(db, query *gorm.DB, column, countryCode string) *gorm.DB {
	op := "LIKE"
	if dialect := gormutil.DialectName(db); dialect == "postgres" || dialect == "postgresql" {
		op = "ILIKE"
	}
	fourSegMatch := "%:" + countryCode + ":%:%"
	sixSegMatch := "%:%:" + countryCode + ":%:%:%"
	return query.Where(
		"(("+column+" "+op+" ? AND "+column+" NOT "+op+" '%:%:%:%:%') OR ("+column+" "+op+" ? AND "+column+" NOT "+op+" '%:%:%:%:%:%:%'))",
		fourSegMatch, sixSegMatch,
	)
}
