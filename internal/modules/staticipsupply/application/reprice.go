package application

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/logger"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

const (
	RepriceImpactBackupRoute = "backup_route"
	RepriceImpactFixedPrice  = "fixed_price"
)

// RepriceInput selects the connection (and optional product line) to preview or apply batch repricing.
type RepriceInput struct {
	ConnectionID  uint `json:"connection_id"`
	ProductLineID uint `json:"product_line_id,omitempty"`
}

// RepriceRenewPlanItem describes the price delta for one primary connection renew plan.
type RepriceRenewPlanItem struct {
	RenewPlanID    uint         `json:"renew_plan_id"`
	ProviderPlanID string       `json:"provider_plan_id"`
	Name           string       `json:"name"`
	DurationDays   int          `json:"duration_days"`
	UpstreamPrice  money.Amount `json:"upstream_price"`
	OldPrice       money.Amount `json:"old_price"`
	NewPrice       money.Amount `json:"new_price"`
	PriceChanged   bool         `json:"price_changed"`
}

// RepricePrimaryItem describes a local auto-priced SKU whose highest-priority active route belongs to the target connection.
type RepricePrimaryItem struct {
	contract.SpecDisplay
	RouteID          uint                   `json:"route_id"`
	LocalSKUID       uint                   `json:"local_sku_id"`
	LocalProductID   uint                   `json:"local_product_id"`
	ProductLineID    uint                   `json:"product_line_id"`
	ProductLineCode  string                 `json:"product_line_code"`
	SKUCode          string                 `json:"sku_code"`
	DurationDays     int                    `json:"duration_days,omitempty"`
	RenewSpecKey     string                 `json:"renew_spec_key"`
	Priority         int                    `json:"priority"`
	UpstreamPrice    money.Amount           `json:"upstream_price"`
	UpstreamCurrency string                 `json:"upstream_currency"`
	LocalCost        money.Amount           `json:"local_cost"`
	OldLocalPrice    money.Amount           `json:"old_local_price"`
	NewLocalPrice    money.Amount           `json:"new_local_price"`
	PriceChanged     bool                   `json:"price_changed"`
	MarginAmount     money.Amount           `json:"margin_amount"`
	MarginPercent    decimal.Decimal        `json:"margin_percent"`
	MarginWarning    bool                   `json:"margin_warning"`
	RenewPlans       []RepriceRenewPlanItem `json:"renew_plans"`
}

// RepriceBackupMarginItem describes a backup route or fixed-price SKU whose retail price is preserved while margin is audited.
type RepriceBackupMarginItem struct {
	contract.SpecDisplay
	RouteID          uint            `json:"route_id"`
	LocalSKUID       uint            `json:"local_sku_id"`
	LocalProductID   uint            `json:"local_product_id"`
	ProductLineID    uint            `json:"product_line_id"`
	ProductLineCode  string          `json:"product_line_code"`
	SKUCode          string          `json:"sku_code"`
	DurationDays     int             `json:"duration_days,omitempty"`
	RenewSpecKey     string          `json:"renew_spec_key"`
	Priority         int             `json:"priority"`
	RouteStatus      string          `json:"route_status"`
	PricingMode      string          `json:"pricing_mode"`
	ImpactType       string          `json:"impact_type"`
	PrimaryConnID    uint            `json:"primary_connection_id,omitempty"`
	UpstreamPrice    money.Amount    `json:"upstream_price"`
	UpstreamCurrency string          `json:"upstream_currency"`
	LocalCost        money.Amount    `json:"local_cost"`
	LocalRetailPrice money.Amount    `json:"local_retail_price"`
	MarginAmount     money.Amount    `json:"margin_amount"`
	MarginPercent    decimal.Decimal `json:"margin_percent"`
	MarginWarning    bool            `json:"margin_warning"`
	NegativeMargin   bool            `json:"negative_margin"`
	WillPause        bool            `json:"will_pause"`
}

// RepriceSummary aggregates preview and apply counters.
type RepriceSummary struct {
	TotalRoutes           int `json:"total_routes"`
	PrimaryItemCount      int `json:"primary_item_count"`
	PrimaryPriceChanged   int `json:"primary_price_changed"`
	RenewPlanCount        int `json:"renew_plan_count"`
	RenewPlanPriceChanged int `json:"renew_plan_price_changed"`
	BackupMarginItemCount int `json:"backup_margin_item_count"`
	MarginWarningCount    int `json:"margin_warning_count"`
	NegativeMarginCount   int `json:"negative_margin_count"`
	WillPauseCount        int `json:"will_pause_count"`
}

// RepricePreviewResult separates primary-anchored repricing from backup/fixed-price margin impacts.
type RepricePreviewResult struct {
	ConnectionID       uint                      `json:"connection_id"`
	ConnectionName     string                    `json:"connection_name"`
	ExchangeRate       decimal.Decimal           `json:"exchange_rate"`
	PriceMarkupPercent decimal.Decimal           `json:"price_markup_percent"`
	PriceRoundingMode  string                    `json:"price_rounding_mode"`
	MinMarginPercent   decimal.Decimal           `json:"min_margin_percent"`
	Summary            RepriceSummary            `json:"summary"`
	PrimaryItems       []RepricePrimaryItem      `json:"primary_items"`
	BackupMarginItems  []RepriceBackupMarginItem `json:"backup_margin_items"`
}

// RepriceApplyResult reports mutations committed in a single reprice transaction.
type RepriceApplyResult struct {
	ConnectionID       uint           `json:"connection_id"`
	ConnectionName     string         `json:"connection_name"`
	UpdatedSKUs        int            `json:"updated_skus"`
	UpdatedRenewPlans  int            `json:"updated_renew_plans"`
	PausedRoutes       int            `json:"paused_routes"`
	PausedRouteIDs     []uint         `json:"paused_route_ids"`
	MarginWarningCount int            `json:"margin_warning_count"`
	Summary            RepriceSummary `json:"summary"`
}

// RenewPlanSnapshot is the minimal static_ip_renew_plans row projection needed for batch repricing.
type RenewPlanSnapshot struct {
	ID             uint
	ConnectionID   uint
	LocalProductID uint
	LocalSKUID     uint
	SpecKey        string
	ProviderPlanID string
	Name           string
	DurationDays   int
	UpstreamPrice  money.Amount
	PriceAmount    money.Amount
	AutoPricing    bool
	IsActive       bool
}

// SKUPriceUpdate carries one primary-anchored SKU price mutation.
type SKUPriceUpdate struct {
	SKUID           uint
	PriceAmount     money.Amount
	CostPriceAmount money.Amount
}

// RenewPlanPriceUpdate carries one primary-connection renew plan price mutation.
type RenewPlanPriceUpdate struct {
	RenewPlanID uint
	PriceAmount money.Amount
}

// RepriceRepository defines batch read/write persistence operations implemented by gormstore.Store.
type RepriceRepository interface {
	ListRoutesByConnectionID(connectionID, productLineID uint) ([]domain.SKURoute, error)
	ListRoutesBySKUIDs(skuIDs []uint) ([]domain.SKURoute, error)
	ListRenewPlansByConnectionID(connectionID uint) ([]RenewPlanSnapshot, error)
	BatchUpdateSKUPrices(updates []SKUPriceUpdate, now time.Time) error
	BatchUpdateRenewPlanPrices(updates []RenewPlanPriceUpdate, now time.Time) error
	BatchPauseRoutes(routeIDs []uint, now time.Time) error
}

type staticIPPricingConfig struct {
	DurationMultipliers        map[int]decimal.Decimal
	BaseBandwidthMbps          int
	BandwidthStepMbps          int
	BandwidthStepUpstreamPrice decimal.Decimal
	MinMarginPercent           decimal.Decimal
}

type computedRepricePlan struct {
	preview          *RepricePreviewResult
	skuUpdates       []SKUPriceUpdate
	renewPlanUpdates []RenewPlanPriceUpdate
	pauseRouteIDs    []uint
}

// PreviewReprice computes primary-route price adjustments and backup/fixed-price margin impacts without mutating storage.
func (s *Service) PreviewReprice(input RepriceInput) (*RepricePreviewResult, error) {
	conn, pricingCfg, err := s.loadRepriceConnectionConfig(input)
	if err != nil {
		return nil, err
	}
	repriceRepo, ok := s.repo.(RepriceRepository)
	if !ok {
		return nil, fmt.Errorf("%w: repository does not support batch reprice", contract.ErrInvalidInput)
	}
	plan, err := loadAndBuildRepricePlan(s.repo, repriceRepo, s.geo, conn, pricingCfg, input.ProductLineID)
	if err != nil {
		return nil, err
	}
	return plan.preview, nil
}

// ApplyReprice commits primary-anchored SKU/RenewPlan price updates and pauses negative-margin backup routes in one transaction.
func (s *Service) ApplyReprice(input RepriceInput) (*RepriceApplyResult, error) {
	// Pre-read connection rates and static_ip_pricing outside the transaction to avoid SQLite MaxOpenConns=1 deadlocks.
	conn, pricingCfg, err := s.loadRepriceConnectionConfig(input)
	if err != nil {
		return nil, err
	}
	now := s.now()

	var plan *computedRepricePlan
	err = s.repo.WithinTransaction(func(tx contract.Repository) error {
		txReprice, ok := tx.(RepriceRepository)
		if !ok {
			return fmt.Errorf("%w: transaction repository does not support batch reprice", contract.ErrInvalidInput)
		}
		computed, err := loadAndBuildRepricePlan(tx, txReprice, s.geo, conn, pricingCfg, input.ProductLineID)
		if err != nil {
			return err
		}
		plan = computed
		if err := txReprice.BatchUpdateSKUPrices(plan.skuUpdates, now); err != nil {
			return err
		}
		if err := txReprice.BatchUpdateRenewPlanPrices(plan.renewPlanUpdates, now); err != nil {
			return err
		}
		if err := txReprice.BatchPauseRoutes(plan.pauseRouteIDs, now); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	if len(plan.pauseRouteIDs) > 0 || plan.preview.Summary.MarginWarningCount > 0 {
		sampleIDs := plan.pauseRouteIDs
		if len(sampleIDs) > 10 {
			sampleIDs = sampleIDs[:10]
		}
		logger.Warnw(
			"static_ip_reprice_margin_alert",
			"connection_id", conn.ID,
			"connection_name", conn.Name,
			"paused_routes", len(plan.pauseRouteIDs),
			"paused_route_id_sample", sampleIDs,
			"margin_warning_count", plan.preview.Summary.MarginWarningCount,
			"negative_margin_count", plan.preview.Summary.NegativeMarginCount,
		)
	}

	pausedIDs := plan.pauseRouteIDs
	if pausedIDs == nil {
		pausedIDs = []uint{}
	}
	return &RepriceApplyResult{
		ConnectionID:       conn.ID,
		ConnectionName:     conn.Name,
		UpdatedSKUs:        len(plan.skuUpdates),
		UpdatedRenewPlans:  len(plan.renewPlanUpdates),
		PausedRoutes:       len(pausedIDs),
		PausedRouteIDs:     pausedIDs,
		MarginWarningCount: plan.preview.Summary.MarginWarningCount,
		Summary:            plan.preview.Summary,
	}, nil
}

func (s *Service) loadRepriceConnectionConfig(input RepriceInput) (*contract.ConnectionSummary, staticIPPricingConfig, error) {
	if input.ConnectionID == 0 || s.providers == nil {
		return nil, staticIPPricingConfig{}, contract.ErrInvalidInput
	}
	conn, err := s.providers.GetConnectionSummary(input.ConnectionID)
	if err != nil {
		return nil, staticIPPricingConfig{}, err
	}
	if conn == nil {
		return nil, staticIPPricingConfig{}, contract.ErrConnectionNotFound
	}
	return conn, parseStaticIPPricingConfig(conn.ExtraConfig), nil
}

func loadAndBuildRepricePlan(
	repo contract.Repository,
	repriceRepo RepriceRepository,
	geo *domain.GeoCatalog,
	conn *contract.ConnectionSummary,
	pricingCfg staticIPPricingConfig,
	productLineID uint,
) (*computedRepricePlan, error) {
	if productLineID > 0 {
		line, err := repo.GetProductLineByID(productLineID)
		if err != nil {
			return nil, err
		}
		if line == nil {
			return nil, contract.ErrNotFound
		}
	}

	lines, err := repo.ListProductLines()
	if err != nil {
		return nil, err
	}
	connRoutes, err := repriceRepo.ListRoutesByConnectionID(conn.ID, productLineID)
	if err != nil {
		return nil, err
	}
	if len(connRoutes) == 0 {
		return &computedRepricePlan{
			preview: emptyRepricePreview(conn, pricingCfg),
		}, nil
	}

	skuIDs := make([]uint, 0, len(connRoutes))
	seenSKU := make(map[uint]struct{}, len(connRoutes))
	for _, r := range connRoutes {
		if _, ok := seenSKU[r.LocalSKUID]; !ok {
			seenSKU[r.LocalSKUID] = struct{}{}
			skuIDs = append(skuIDs, r.LocalSKUID)
		}
	}

	skus, err := repo.ListSKUsByIDs(skuIDs)
	if err != nil {
		return nil, err
	}
	allSiblingRoutes, err := repriceRepo.ListRoutesBySKUIDs(skuIDs)
	if err != nil {
		return nil, err
	}
	renewPlans, err := repriceRepo.ListRenewPlansByConnectionID(conn.ID)
	if err != nil {
		return nil, err
	}

	return buildRepricePlan(geo, conn, pricingCfg, lines, connRoutes, skus, allSiblingRoutes, renewPlans), nil
}

func emptyRepricePreview(conn *contract.ConnectionSummary, cfg staticIPPricingConfig) *RepricePreviewResult {
	return &RepricePreviewResult{
		ConnectionID:       conn.ID,
		ConnectionName:     conn.Name,
		ExchangeRate:       conn.ExchangeRate,
		PriceMarkupPercent: conn.PriceMarkupPercent,
		PriceRoundingMode:  conn.PriceRoundingMode,
		MinMarginPercent:   cfg.MinMarginPercent,
		PrimaryItems:       []RepricePrimaryItem{},
		BackupMarginItems:  []RepriceBackupMarginItem{},
	}
}

func buildRepricePlan(
	geo *domain.GeoCatalog,
	conn *contract.ConnectionSummary,
	cfg staticIPPricingConfig,
	lines []domain.ProductLine,
	connRoutes []domain.SKURoute,
	skus []productdomain.ProductSKU,
	allSiblingRoutes []domain.SKURoute,
	renewPlans []RenewPlanSnapshot,
) *computedRepricePlan {
	lineByProductID := make(map[uint]domain.ProductLine, len(lines))
	for _, line := range lines {
		lineByProductID[line.LocalProductID] = line
	}

	skuByID := make(map[uint]productdomain.ProductSKU, len(skus))
	for _, sku := range skus {
		skuByID[sku.ID] = sku
	}

	// Single primary anchor per SKU: highest-priority (priority ASC, id ASC) route with route_status == active.
	primaryRouteBySKU := make(map[uint]domain.SKURoute, len(skuByID))
	for _, r := range allSiblingRoutes {
		if r.RouteStatus != domain.RouteStatusActive {
			continue
		}
		if _, exists := primaryRouteBySKU[r.LocalSKUID]; !exists {
			primaryRouteBySKU[r.LocalSKUID] = r
		}
	}

	sort.Slice(connRoutes, func(i, j int) bool {
		if connRoutes[i].LocalSKUID != connRoutes[j].LocalSKUID {
			return connRoutes[i].LocalSKUID < connRoutes[j].LocalSKUID
		}
		if connRoutes[i].Priority != connRoutes[j].Priority {
			return connRoutes[i].Priority < connRoutes[j].Priority
		}
		return connRoutes[i].ID < connRoutes[j].ID
	})

	preview := emptyRepricePreview(conn, cfg)
	skuUpdates := make([]SKUPriceUpdate, 0, len(connRoutes))
	pauseRouteIDs := make([]uint, 0)

	type primaryLookupEntry struct {
		itemIdx       int
		route         domain.SKURoute
		sku           productdomain.ProductSKU
		upstreamPrice decimal.Decimal
	}
	primaryEntries := make([]primaryLookupEntry, 0, len(connRoutes))
	bySpecAndDuration := make(map[string]int, len(connRoutes))
	byLocalSKUID := make(map[uint]int, len(connRoutes))
	bySpecKey := make(map[string]int, len(connRoutes))

	for _, r := range connRoutes {
		sku, ok := skuByID[r.LocalSKUID]
		if !ok {
			continue
		}
		var line domain.ProductLine
		var linePtr *domain.ProductLine
		if foundLine, hasLine := lineByProductID[sku.ProductID]; hasLine {
			line = foundLine
			lineCopy := foundLine
			linePtr = &lineCopy
		}
		skuCopy := sku
		specDisplay, durationDays := buildSpecDisplay(geo, linePtr, &skuCopy, r.ProviderSpecJSON, r.RenewSpecKey)
		pricingMode := resolveSKUPricingMode(sku)
		primary, hasPrimary := primaryRouteBySKU[r.LocalSKUID]
		effectiveUpstream := computeEffectiveUpstreamPrice(r, sku, cfg)
		localCost := ConvertCostPrice(effectiveUpstream, conn.ExchangeRate)

		preview.Summary.TotalRoutes++

		isPrimaryAnchor := hasPrimary && primary.ID == r.ID && pricingMode == domain.PricingModeAuto
		if isPrimaryAnchor {
			newRetail := CalculateLocalPrice(effectiveUpstream, conn.ExchangeRate, conn.PriceMarkupPercent, conn.PriceRoundingMode)
			if newRetail.LessThanOrEqual(decimal.Zero) {
				newRetail = sku.PriceAmount.Decimal
			}
			oldRetail := sku.PriceAmount.Decimal
			priceChanged := !newRetail.Equal(oldRetail)
			costChanged := !localCost.Equal(sku.CostPriceAmount.Decimal)
			marginAmount, marginPercent, negMargin, marginWarn := computeMargin(newRetail, localCost, cfg.MinMarginPercent)

			item := RepricePrimaryItem{
				SpecDisplay:      specDisplay,
				RouteID:          r.ID,
				LocalSKUID:       sku.ID,
				LocalProductID:   sku.ProductID,
				ProductLineID:    line.ID,
				ProductLineCode:  line.Code,
				SKUCode:          sku.SKUCode,
				DurationDays:     durationDays,
				RenewSpecKey:     r.RenewSpecKey,
				Priority:         r.Priority,
				UpstreamPrice:    money.FromDecimal(effectiveUpstream),
				UpstreamCurrency: r.UpstreamCurrency,
				LocalCost:        money.FromDecimal(localCost),
				OldLocalPrice:    sku.PriceAmount,
				NewLocalPrice:    money.FromDecimal(newRetail),
				PriceChanged:     priceChanged,
				MarginAmount:     money.FromDecimal(marginAmount),
				MarginPercent:    marginPercent,
				MarginWarning:    marginWarn,
				RenewPlans:       []RepriceRenewPlanItem{},
			}
			idx := len(preview.PrimaryItems)
			preview.PrimaryItems = append(preview.PrimaryItems, item)
			preview.Summary.PrimaryItemCount++
			if priceChanged {
				preview.Summary.PrimaryPriceChanged++
			}
			if marginWarn {
				preview.Summary.MarginWarningCount++
			}
			if negMargin {
				preview.Summary.NegativeMarginCount++
			}
			if (priceChanged || costChanged) && newRetail.GreaterThan(decimal.Zero) {
				skuUpdates = append(skuUpdates, SKUPriceUpdate{
					SKUID:           sku.ID,
					PriceAmount:     money.FromDecimal(newRetail),
					CostPriceAmount: money.FromDecimal(localCost),
				})
			}

			primaryEntries = append(primaryEntries, primaryLookupEntry{
				itemIdx:       idx,
				route:         r,
				sku:           sku,
				upstreamPrice: effectiveUpstream,
			})
			byLocalSKUID[sku.ID] = idx
			specKey := strings.TrimSpace(r.RenewSpecKey)
			if specKey != "" {
				if _, exists := bySpecKey[specKey]; !exists {
					bySpecKey[specKey] = idx
				}
				if durDays, ok := readJSONInt(sku.SpecValuesJSON, "duration_days"); ok && durDays > 0 {
					specDurKey := specKey + ":" + strconv.Itoa(durDays)
					if _, exists := bySpecAndDuration[specDurKey]; !exists {
						bySpecAndDuration[specDurKey] = idx
					}
				}
			}
			continue
		}

		// Backup route or fixed-price SKU: audit margin only, never overwrite local retail price.
		impactType := RepriceImpactBackupRoute
		if pricingMode == domain.PricingModeFixed {
			impactType = RepriceImpactFixedPrice
		}
		var primaryConnID uint
		if hasPrimary {
			primaryConnID = primary.ConnectionID
		}
		retail := sku.PriceAmount.Decimal
		marginAmount, marginPercent, negMargin, marginWarn := computeMargin(retail, localCost, cfg.MinMarginPercent)
		willPause := negMargin && r.RouteStatus != domain.RouteStatusPaused

		preview.BackupMarginItems = append(preview.BackupMarginItems, RepriceBackupMarginItem{
			SpecDisplay:      specDisplay,
			RouteID:          r.ID,
			LocalSKUID:       sku.ID,
			LocalProductID:   sku.ProductID,
			ProductLineID:    line.ID,
			ProductLineCode:  line.Code,
			SKUCode:          sku.SKUCode,
			DurationDays:     durationDays,
			RenewSpecKey:     r.RenewSpecKey,
			Priority:         r.Priority,
			RouteStatus:      r.RouteStatus,
			PricingMode:      pricingMode,
			ImpactType:       impactType,
			PrimaryConnID:    primaryConnID,
			UpstreamPrice:    money.FromDecimal(effectiveUpstream),
			UpstreamCurrency: r.UpstreamCurrency,
			LocalCost:        money.FromDecimal(localCost),
			LocalRetailPrice: sku.PriceAmount,
			MarginAmount:     money.FromDecimal(marginAmount),
			MarginPercent:    marginPercent,
			MarginWarning:    marginWarn,
			NegativeMargin:   negMargin,
			WillPause:        willPause,
		})
		preview.Summary.BackupMarginItemCount++
		if marginWarn {
			preview.Summary.MarginWarningCount++
		}
		if negMargin {
			preview.Summary.NegativeMarginCount++
		}
		if willPause {
			preview.Summary.WillPauseCount++
			pauseRouteIDs = append(pauseRouteIDs, r.ID)
		}
	}

	renewPlanUpdates := make([]RenewPlanPriceUpdate, 0, len(renewPlans))
	for _, plan := range renewPlans {
		if !plan.IsActive || !plan.AutoPricing {
			continue
		}
		entryIdx := -1
		planSpec := strings.TrimSpace(plan.SpecKey)
		if planSpec != "" && plan.DurationDays > 0 {
			if idx, ok := bySpecAndDuration[planSpec+":"+strconv.Itoa(plan.DurationDays)]; ok {
				entryIdx = idx
			}
		}
		if entryIdx < 0 && plan.LocalSKUID > 0 {
			if idx, ok := byLocalSKUID[plan.LocalSKUID]; ok {
				entryIdx = idx
			}
		}
		if entryIdx < 0 && planSpec != "" {
			if idx, ok := bySpecKey[planSpec]; ok {
				entryIdx = idx
			}
		}
		if entryIdx < 0 {
			continue
		}

		entry := primaryEntries[entryIdx]
		planUpstream := computeRenewPlanUpstreamPrice(plan, entry.sku, entry.upstreamPrice, cfg)
		if planUpstream.LessThanOrEqual(decimal.Zero) {
			continue
		}
		newPlanPrice := CalculateLocalPrice(planUpstream, conn.ExchangeRate, conn.PriceMarkupPercent, conn.PriceRoundingMode)
		if newPlanPrice.LessThanOrEqual(decimal.Zero) {
			continue
		}
		changed := !newPlanPrice.Equal(plan.PriceAmount.Decimal)

		preview.PrimaryItems[entry.itemIdx].RenewPlans = append(preview.PrimaryItems[entry.itemIdx].RenewPlans, RepriceRenewPlanItem{
			RenewPlanID:    plan.ID,
			ProviderPlanID: plan.ProviderPlanID,
			Name:           plan.Name,
			DurationDays:   plan.DurationDays,
			UpstreamPrice:  money.FromDecimal(planUpstream),
			OldPrice:       plan.PriceAmount,
			NewPrice:       money.FromDecimal(newPlanPrice),
			PriceChanged:   changed,
		})
		preview.Summary.RenewPlanCount++
		if changed {
			preview.Summary.RenewPlanPriceChanged++
			renewPlanUpdates = append(renewPlanUpdates, RenewPlanPriceUpdate{
				RenewPlanID: plan.ID,
				PriceAmount: money.FromDecimal(newPlanPrice),
			})
		}
	}

	return &computedRepricePlan{
		preview:          preview,
		skuUpdates:       skuUpdates,
		renewPlanUpdates: renewPlanUpdates,
		pauseRouteIDs:    pauseRouteIDs,
	}
}

func resolveSKUPricingMode(sku productdomain.ProductSKU) string {
	mode := strings.ToLower(readJSONString(sku.SpecValuesJSON, "pricing_mode"))
	if mode == domain.PricingModeFixed {
		return domain.PricingModeFixed
	}
	return domain.PricingModeAuto
}

func parseStaticIPPricingConfig(extraConfig jsonmap.JSON) staticIPPricingConfig {
	cfg := staticIPPricingConfig{
		DurationMultipliers: make(map[int]decimal.Decimal),
		BaseBandwidthMbps:   10,
	}
	pricingMap := readNestedMap(extraConfig, "static_ip_pricing")
	if len(pricingMap) == 0 {
		return cfg
	}
	if mults := readNestedMap(pricingMap, "duration_multipliers"); len(mults) > 0 {
		for k, v := range mults {
			days, err := strconv.Atoi(strings.TrimSpace(k))
			if err != nil || days <= 0 {
				continue
			}
			if parsed, ok := parseDecimalAny(v); ok && parsed.GreaterThan(decimal.Zero) {
				cfg.DurationMultipliers[days] = parsed
			}
		}
	}
	if baseBW, ok := readJSONInt(pricingMap, "base_bandwidth_mbps"); ok && baseBW > 0 {
		cfg.BaseBandwidthMbps = baseBW
	}
	if stepBW, ok := readJSONInt(pricingMap, "bandwidth_step_mbps"); ok && stepBW > 0 {
		cfg.BandwidthStepMbps = stepBW
	}
	if stepPrice, ok := parseDecimalAny(pricingMap["bandwidth_step_upstream_price"]); ok && stepPrice.GreaterThan(decimal.Zero) {
		cfg.BandwidthStepUpstreamPrice = stepPrice
	}
	if minMargin, ok := parseDecimalAny(pricingMap["min_margin_percent"]); ok && minMargin.GreaterThan(decimal.Zero) {
		cfg.MinMarginPercent = minMargin.Round(roundScale)
	}
	return cfg
}

func readNestedMap(src map[string]any, key string) map[string]any {
	if len(src) == 0 {
		return nil
	}
	raw, ok := src[key]
	if !ok || raw == nil {
		return nil
	}
	switch m := raw.(type) {
	case map[string]any:
		return m
	case jsonmap.JSON:
		return map[string]any(m)
	default:
		return nil
	}
}

func computeEffectiveUpstreamPrice(route domain.SKURoute, sku productdomain.ProductSKU, cfg staticIPPricingConfig) decimal.Decimal {
	if baseRaw, exists := route.ProviderSpecJSON["base_upstream_price"]; exists {
		if baseMonthly, ok := parseDecimalAny(baseRaw); ok && baseMonthly.GreaterThan(decimal.Zero) {
			monthly := baseMonthly
			if cfg.BandwidthStepMbps > 0 && cfg.BandwidthStepUpstreamPrice.GreaterThan(decimal.Zero) {
				bw, hasBW := readJSONInt(sku.SpecValuesJSON, "bandwidth_mbps")
				if !hasBW {
					bw, _ = readJSONInt(route.ProviderSpecJSON, "mbps", "bandwidth_mbps")
				}
				if bw > cfg.BaseBandwidthMbps {
					steps := decimal.NewFromInt(int64(bw - cfg.BaseBandwidthMbps)).Div(decimal.NewFromInt(int64(cfg.BandwidthStepMbps)))
					monthly = monthly.Add(steps.Mul(cfg.BandwidthStepUpstreamPrice))
				}
			}
			days, hasDays := readJSONInt(sku.SpecValuesJSON, "duration_days")
			if !hasDays || days <= 0 {
				days, _ = readJSONInt(route.ProviderSpecJSON, "duration_days")
			}
			if days <= 0 {
				days = 30
			}
			if mult, ok := cfg.DurationMultipliers[days]; ok && mult.GreaterThan(decimal.Zero) {
				return monthly.Mul(mult).Round(roundScale)
			}
			if days != 30 {
				return monthly.Mul(decimal.NewFromInt(int64(days)).Div(decimal.NewFromInt(30))).Round(roundScale)
			}
			return monthly.Round(roundScale)
		}
	}
	return route.UpstreamPrice.Decimal.Round(roundScale)
}

func computeRenewPlanUpstreamPrice(
	plan RenewPlanSnapshot,
	primarySKU productdomain.ProductSKU,
	primaryUpstream decimal.Decimal,
	cfg staticIPPricingConfig,
) decimal.Decimal {
	if plan.UpstreamPrice.Decimal.GreaterThan(decimal.Zero) {
		return plan.UpstreamPrice.Decimal.Round(roundScale)
	}
	if primaryUpstream.LessThanOrEqual(decimal.Zero) {
		return decimal.Zero
	}
	skuDays, ok := readJSONInt(primarySKU.SpecValuesJSON, "duration_days")
	if !ok || skuDays <= 0 {
		skuDays = 30
	}
	if plan.DurationDays <= 0 || plan.DurationDays == skuDays {
		return primaryUpstream.Round(roundScale)
	}
	if skuDays == 30 {
		if mult, exists := cfg.DurationMultipliers[plan.DurationDays]; exists && mult.GreaterThan(decimal.Zero) {
			return primaryUpstream.Mul(mult).Round(roundScale)
		}
	}
	return primaryUpstream.Mul(decimal.NewFromInt(int64(plan.DurationDays))).Div(decimal.NewFromInt(int64(skuDays))).Round(roundScale)
}

func computeMargin(
	retailPrice, localCost, minMarginPercent decimal.Decimal,
) (marginAmount decimal.Decimal, marginPercent decimal.Decimal, negativeMargin bool, marginWarning bool) {
	marginAmount = retailPrice.Sub(localCost).Round(roundScale)
	if retailPrice.GreaterThan(decimal.Zero) {
		marginPercent = marginAmount.Div(retailPrice).Mul(hundred).Round(roundScale)
	}
	negativeMargin = localCost.GreaterThan(decimal.Zero) && localCost.GreaterThan(retailPrice)
	marginWarning = negativeMargin || (minMarginPercent.GreaterThan(decimal.Zero) && marginPercent.LessThan(minMarginPercent))
	return marginAmount, marginPercent, negativeMargin, marginWarning
}
