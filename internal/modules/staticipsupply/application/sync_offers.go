package application

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/shared/staticippricing"
	"github.com/dujiao-next/internal/upstream"
	"github.com/shopspring/decimal"
)

type preparedOfferSync struct {
	line             domain.ProductLine
	countryCode      string
	countryName      string
	cityCode         string
	cityName         string
	bandwidthMbps    int
	durationDays     int
	packageName      string
	skuCode          string
	renewSpecKey     string
	providerOfferKey string
	providerSpec     jsonmap.JSON
	upstreamPrice    decimal.Decimal
	upstreamCurrency string
	stockMode        string
	stockStatus      string
	stockQuantity    int
	localCost        decimal.Decimal
	localRetail      decimal.Decimal
}

type supplyRenewPlanKey struct {
	specKey      string
	durationDays int
}

// SyncOffers pulls standardized offers from a supplier connection and synchronizes local SKUs and routes.
// External supplier HTTP calls run strictly outside database transactions.
func (s *Service) SyncOffers(ctx context.Context, input contract.SyncOffersInput) (*contract.SyncOffersResult, error) {
	if input.ConnectionID == 0 || s.providers == nil {
		return nil, contract.ErrInvalidInput
	}
	conn, err := s.providers.EnsureStaticProxyConnection(input.ConnectionID)
	if err != nil {
		return nil, err
	}
	if conn.Status != constants.ConnectionStatusActive || !conn.AllowNewPurchase {
		return nil, contract.ErrConnectionInactive
	}

	lines, err := s.resolveSyncTargetLines(input)
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, contract.ErrProductLineNotAvailable
	}

	rawOffers, err := s.providers.ListStaticOffers(ctx, input.ConnectionID)
	if err != nil {
		return nil, err
	}

	defaultPriority := input.DefaultPriority
	if defaultPriority <= 0 {
		defaultPriority = domain.DefaultRoutePriority
	}
	pricingMode := strings.ToLower(strings.TrimSpace(input.PricingMode))
	if pricingMode != domain.PricingModeFixed {
		pricingMode = domain.PricingModeAuto
	}

	policy := staticippricing.ParseExtraConfig(conn.ExtraConfig)
	result := &contract.SyncOffersResult{
		ConnectionID: input.ConnectionID,
		TotalOffers:  len(rawOffers),
	}
	prepared := make([]preparedOfferSync, 0, len(rawOffers))
	seen := make(map[string]struct{}, len(rawOffers))
	explicitBase30d := make(map[string]decimal.Decimal)
	fallbackBase30d := make(map[string]decimal.Decimal)
	for _, offer := range rawOffers {
		line, matched := matchOfferProductLine(lines, offer)
		if !matched {
			result.SkippedOffers++
			continue
		}
		if offer.Package.DurationDays <= 0 {
			result.SkippedOffers++
			continue
		}
		countryCode := s.geo.NormalizeCountryCode(offer.Product.CountryCode, offer.Product.CountryName)
		if countryCode == "" {
			result.SkippedOffers++
			continue
		}
		cityCode := s.geo.NormalizeCityCode(countryCode, offer.Product.CityCode, offer.Product.CityName)
		bw := offer.Mbps
		if bw < 0 {
			bw = 0
		}
		renewSpecKey := domain.BuildRenewSpecKey(line.Code, countryCode, cityCode, bw)
		skuCode := domain.BuildSKUCode(countryCode, cityCode, bw, offer.Package.DurationDays)
		offerKey := buildProviderOfferKey(offer, countryCode, cityCode)
		dedupKey := fmt.Sprintf("%d:%s:%s", line.ID, skuCode, offerKey)
		if _, dup := seen[dedupKey]; dup {
			continue
		}
		seen[dedupKey] = struct{}{}

		upstreamPrice := resolveOfferUpstreamPrice(offer, policy)
		if offer.Package.DurationDays == 30 && upstreamPrice.GreaterThan(decimal.Zero) {
			if _, exists := explicitBase30d[renewSpecKey]; !exists {
				explicitBase30d[renewSpecKey] = upstreamPrice
			}
		} else if !strings.EqualFold(strings.TrimSpace(offer.QuoteBasis), "package") {
			if base, parseErr := decimal.NewFromString(strings.TrimSpace(offer.Product.Price)); parseErr == nil && base.GreaterThan(decimal.Zero) {
				if _, exists := fallbackBase30d[renewSpecKey]; !exists {
					fallbackBase30d[renewSpecKey] = base.Round(roundScale)
				}
			}
		}

		upstreamCurrency := strings.ToUpper(strings.TrimSpace(offer.Product.Currency))
		if upstreamCurrency == "" {
			upstreamCurrency = "USD"
		}
		stockMode, stockStatus, stockQty := extractOfferStock(offer.Product.ProviderMeta)

		prepared = append(prepared, preparedOfferSync{
			line:             line,
			countryCode:      countryCode,
			countryName:      strings.TrimSpace(offer.Product.CountryName),
			cityCode:         cityCode,
			cityName:         strings.TrimSpace(offer.Product.CityName),
			bandwidthMbps:    bw,
			durationDays:     offer.Package.DurationDays,
			packageName:      strings.TrimSpace(offer.Package.Name),
			skuCode:          skuCode,
			renewSpecKey:     renewSpecKey,
			providerOfferKey: offerKey,
			providerSpec:     buildProviderSpec(offer, countryCode, cityCode),
			upstreamPrice:    upstreamPrice,
			upstreamCurrency: upstreamCurrency,
			stockMode:        stockMode,
			stockStatus:      stockStatus,
			stockQuantity:    stockQty,
		})
	}
	for i := range prepared {
		base30d := explicitBase30d[prepared[i].renewSpecKey]
		if !base30d.GreaterThan(decimal.Zero) {
			base30d = fallbackBase30d[prepared[i].renewSpecKey]
		}
		priced := staticippricing.CalculateRetailPrice(staticippricing.PriceInput{
			UpstreamPrice:        prepared[i].upstreamPrice,
			Base30dUpstreamPrice: base30d,
			ExchangeRate:         conn.ExchangeRate,
			MarkupPercent:        conn.PriceMarkupPercent,
			RoundingMode:         conn.PriceRoundingMode,
			DurationDays:         prepared[i].durationDays,
			Policy:               policy,
		})
		prepared[i].localCost = priced.LocalCost
		prepared[i].localRetail = priced.FinalPrice
	}
	result.MatchedOffers = len(prepared)
	if len(prepared) == 0 {
		return result, nil
	}

	// Pre-read site currency outside the transaction to avoid SQLite MaxOpenConns=1 deadlocks.
	siteCurrency := s.resolveSiteCurrency()
	syncedAt := s.now()
	err = s.repo.WithinTransaction(func(tx contract.Repository) error {
		if err := tx.LockConnectionForUpdate(input.ConnectionID); err != nil {
			return err
		}
		existingPlans, err := tx.ListSupplyRenewPlansByConnectionID(input.ConnectionID)
		if err != nil {
			return err
		}
		planByKey := make(map[supplyRenewPlanKey]*contract.SupplyRenewPlan, len(existingPlans))
		for i := range existingPlans {
			plan := existingPlans[i]
			key := supplyRenewPlanKey{
				specKey:      strings.TrimSpace(plan.SpecKey),
				durationDays: plan.DurationDays,
			}
			planByKey[key] = &plan
		}

		for _, item := range prepared {
			sku, err := tx.GetSKUByProductAndCode(item.line.LocalProductID, item.skuCode)
			if err != nil {
				return err
			}
			isNewSKU := false
			if sku == nil {
				isNewSKU = true
				specValues := jsonmap.JSON{
					"country_code":   item.countryCode,
					"city_code":      item.cityCode,
					"bandwidth_mbps": item.bandwidthMbps,
					"duration_days":  item.durationDays,
					"renew_spec_key": item.renewSpecKey,
					"pricing_mode":   pricingMode,
				}
				if item.countryName != "" {
					specValues["country_name"] = item.countryName
				}
				if item.cityName != "" {
					specValues["city_name"] = item.cityName
				}
				sku = &productdomain.ProductSKU{
					ProductID:        item.line.LocalProductID,
					SKUCode:          item.skuCode,
					SpecValuesJSON:   specValues,
					PriceAmount:      money.FromDecimal(item.localRetail),
					CostPriceAmount:  money.FromDecimal(item.localCost),
					ManualStockTotal: constants.ManualStockUnlimited,
					IsActive:         true,
				}
				if err := tx.CreateSKU(sku); err != nil {
					return err
				}
				result.CreatedSKUs++
			}

			route, err := tx.GetRouteByUniqueKey(sku.ID, input.ConnectionID, item.providerOfferKey)
			if err != nil {
				return err
			}
			if route == nil {
				route = &domain.SKURoute{
					LocalSKUID:       sku.ID,
					ConnectionID:     input.ConnectionID,
					ProviderOfferKey: item.providerOfferKey,
					RenewSpecKey:     item.renewSpecKey,
					ProviderSpecJSON: item.providerSpec,
					UpstreamPrice:    money.FromDecimal(item.upstreamPrice),
					UpstreamCurrency: item.upstreamCurrency,
					StockMode:        item.stockMode,
					StockStatus:      item.stockStatus,
					StockQuantity:    item.stockQuantity,
					Priority:         defaultPriority,
					RouteStatus:      domain.RouteStatusActive,
					LastSyncedAt:     &syncedAt,
				}
				if err := tx.CreateRoute(route); err != nil {
					return err
				}
				result.CreatedRoutes++
			} else {
				route.RenewSpecKey = item.renewSpecKey
				route.ProviderSpecJSON = item.providerSpec
				route.UpstreamPrice = money.FromDecimal(item.upstreamPrice)
				route.UpstreamCurrency = item.upstreamCurrency
				route.StockMode = item.stockMode
				route.StockStatus = item.stockStatus
				route.StockQuantity = item.stockQuantity
				route.LastSyncedAt = &syncedAt
				if err := tx.UpdateRoute(route); err != nil {
					return err
				}
				result.UpdatedRoutes++
			}

			// Single primary anchor pricing rule (R7):
			// Only the highest-priority active route updates an auto-priced SKU;
			// backup routes and fixed-price SKUs never overwrite retail price and pause on negative margin.
			var primaryActiveID uint
			if isNewSKU {
				if route.RouteStatus == domain.RouteStatusActive {
					primaryActiveID = route.ID
				}
			} else {
				routesForSKU, err := tx.ListRoutesBySKUID(sku.ID)
				if err != nil {
					return err
				}
				for _, candidate := range routesForSKU {
					if candidate.RouteStatus == domain.RouteStatusActive {
						primaryActiveID = candidate.ID
						break
					}
				}
			}
			skuPricingMode := strings.ToLower(readJSONString(sku.SpecValuesJSON, "pricing_mode"))
			if skuPricingMode == "" {
				skuPricingMode = domain.PricingModeAuto
			}

			if !isNewSKU && route.ID == primaryActiveID && skuPricingMode == domain.PricingModeAuto && item.localRetail.GreaterThan(decimal.Zero) {
				sku.PriceAmount = money.FromDecimal(item.localRetail)
				sku.CostPriceAmount = money.FromDecimal(item.localCost)
				if sku.SpecValuesJSON == nil {
					sku.SpecValuesJSON = jsonmap.JSON{}
				}
				sku.SpecValuesJSON["renew_spec_key"] = item.renewSpecKey
				if item.countryName != "" {
					sku.SpecValuesJSON["country_name"] = item.countryName
				}
				if item.cityName != "" {
					sku.SpecValuesJSON["city_name"] = item.cityName
				}
				if err := tx.UpdateSKU(sku); err != nil {
					return err
				}
				result.UpdatedSKUs++
			} else {
				if !isNewSKU && backfillSKUGeoNames(sku, item.countryName, item.cityName) {
					if err := tx.UpdateSKU(sku); err != nil {
						return err
					}
					result.UpdatedSKUs++
				}
				if route.ID != primaryActiveID || skuPricingMode == domain.PricingModeFixed {
					if sku.PriceAmount.Decimal.GreaterThan(decimal.Zero) && item.localCost.GreaterThan(sku.PriceAmount.Decimal) && route.RouteStatus == domain.RouteStatusActive {
						route.RouteStatus = domain.RouteStatusPaused
						if err := tx.UpdateRoute(route); err != nil {
							return err
						}
						result.PausedNegativeMargin++
					}
				}
			}

			if err := upsertSyncedRenewPlan(tx, planByKey, input.ConnectionID, item, route, siteCurrency, syncedAt, result); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func backfillSKUGeoNames(sku *productdomain.ProductSKU, countryName, cityName string) bool {
	if sku == nil {
		return false
	}
	changed := false
	if countryName != "" && readJSONString(sku.SpecValuesJSON, "country_name") == "" {
		if sku.SpecValuesJSON == nil {
			sku.SpecValuesJSON = jsonmap.JSON{}
		}
		sku.SpecValuesJSON["country_name"] = countryName
		changed = true
	}
	if cityName != "" && readJSONString(sku.SpecValuesJSON, "city_name") == "" {
		if sku.SpecValuesJSON == nil {
			sku.SpecValuesJSON = jsonmap.JSON{}
		}
		sku.SpecValuesJSON["city_name"] = cityName
		changed = true
	}
	return changed
}

func upsertSyncedRenewPlan(
	tx contract.Repository,
	planByKey map[supplyRenewPlanKey]*contract.SupplyRenewPlan,
	connectionID uint,
	item preparedOfferSync,
	route *domain.SKURoute,
	siteCurrency string,
	syncedAt time.Time,
	result *contract.SyncOffersResult,
) error {
	specKey := strings.TrimSpace(route.RenewSpecKey)
	providerPlanID := readJSONString(route.ProviderSpecJSON, "setmeal_id")
	if specKey == "" || providerPlanID == "" || item.durationDays <= 0 {
		logger.Warnw(
			"static_ip_sync_renew_plan_skipped",
			"connection_id", connectionID,
			"route_id", route.ID,
			"spec_key", specKey,
			"duration_days", item.durationDays,
			"reason", "missing_provider_plan_id",
		)
		result.SkippedRenewPlans++
		return nil
	}
	if !item.localRetail.GreaterThan(decimal.Zero) {
		logger.Warnw(
			"static_ip_sync_renew_plan_skipped",
			"connection_id", connectionID,
			"route_id", route.ID,
			"spec_key", specKey,
			"duration_days", item.durationDays,
			"reason", "non_positive_price",
		)
		result.SkippedRenewPlans++
		return nil
	}

	planName := item.packageName
	if planName == "" {
		planName = fmt.Sprintf("%d Days", item.durationDays)
	}
	key := supplyRenewPlanKey{
		specKey:      specKey,
		durationDays: item.durationDays,
	}

	existing, found := planByKey[key]
	if !found {
		plan := &contract.SupplyRenewPlan{
			ConnectionID:     connectionID,
			LocalProductID:   item.line.LocalProductID,
			LocalSKUID:       0,
			SpecKey:          specKey,
			ProviderPlanID:   providerPlanID,
			Name:             planName,
			DurationDays:     item.durationDays,
			UpstreamPrice:    money.FromDecimal(item.upstreamPrice),
			UpstreamCurrency: item.upstreamCurrency,
			PriceAmount:      money.FromDecimal(item.localRetail),
			Currency:         siteCurrency,
			AutoPricing:      true,
			IsActive:         true,
			SortOrder:        item.durationDays,
			CreatedAt:        syncedAt,
			UpdatedAt:        syncedAt,
		}
		if err := tx.CreateSupplyRenewPlan(plan); err != nil {
			return err
		}
		planByKey[key] = plan
		result.CreatedRenewPlans++
		return nil
	}

	if !existing.AutoPricing {
		result.SkippedRenewPlans++
		return nil
	}

	changed := existing.LocalProductID != item.line.LocalProductID ||
		existing.ProviderPlanID != providerPlanID ||
		!existing.UpstreamPrice.Decimal.Equal(item.upstreamPrice) ||
		existing.UpstreamCurrency != item.upstreamCurrency ||
		!existing.PriceAmount.Decimal.Equal(item.localRetail) ||
		existing.Currency != siteCurrency ||
		strings.TrimSpace(existing.Name) == ""
	if !changed {
		return nil
	}

	existing.LocalProductID = item.line.LocalProductID
	existing.ProviderPlanID = providerPlanID
	if strings.TrimSpace(existing.Name) == "" {
		existing.Name = planName
	}
	existing.UpstreamPrice = money.FromDecimal(item.upstreamPrice)
	existing.UpstreamCurrency = item.upstreamCurrency
	existing.PriceAmount = money.FromDecimal(item.localRetail)
	existing.Currency = siteCurrency
	existing.UpdatedAt = syncedAt
	if err := tx.UpdateSupplyRenewPlan(existing); err != nil {
		return err
	}
	result.UpdatedRenewPlans++
	return nil
}

func (s *Service) resolveSyncTargetLines(input contract.SyncOffersInput) ([]domain.ProductLine, error) {
	if input.ProductLineID > 0 {
		line, err := s.repo.GetProductLineByID(input.ProductLineID)
		if err != nil {
			return nil, err
		}
		if line == nil {
			return nil, contract.ErrNotFound
		}
		return []domain.ProductLine{*line}, nil
	}
	if code := strings.ToLower(strings.TrimSpace(input.ProductLineCode)); code != "" {
		line, err := s.repo.GetProductLineByCode(code)
		if err != nil {
			return nil, err
		}
		if line == nil {
			return nil, contract.ErrNotFound
		}
		return []domain.ProductLine{*line}, nil
	}
	all, err := s.repo.ListProductLines()
	if err != nil {
		return nil, err
	}
	active := make([]domain.ProductLine, 0, len(all))
	for _, line := range all {
		if line.Status == domain.ProductLineStatusActive {
			active = append(active, line)
		}
	}
	return active, nil
}

func matchOfferProductLine(lines []domain.ProductLine, offer upstream.StaticProxyOffer) (domain.ProductLine, bool) {
	offerCategory := domain.NormalizeProxyCategory(offer.Product.ProxyType)
	if offerCategory == "" {
		offerCategory = domain.NormalizeProxyCategory(offer.Package.Type)
	}
	offerTier := strings.ToLower(strings.TrimSpace(readJSONString(offer.Product.ProviderMeta, "service_tier")))
	var (
		nativeMatch *domain.ProductLine
		fallback    *domain.ProductLine
	)
	betterCandidate := func(cur, cand *domain.ProductLine) bool {
		if cur == nil {
			return true
		}
		if cand.SortOrder != cur.SortOrder {
			return cand.SortOrder < cur.SortOrder
		}
		return cand.ID < cur.ID
	}
	for i := range lines {
		line := &lines[i]
		if offerCategory != "" && line.ProxyCategory != offerCategory {
			continue
		}
		lineTier := strings.ToLower(strings.TrimSpace(readJSONString(line.CapabilityContract, "service_tier")))
		if offerTier != lineTier {
			continue
		}
		if nativeFilter, hasNative := readJSONInt(line.CapabilityContract, "native_type"); hasNative {
			if nativeFilter != offer.NativeType {
				continue
			}
			if betterCandidate(nativeMatch, line) {
				nativeMatch = line
			}
			continue
		}
		if betterCandidate(fallback, line) {
			fallback = line
		}
	}
	if nativeMatch != nil {
		return *nativeMatch, true
	}
	if fallback != nil {
		return *fallback, true
	}
	return domain.ProductLine{}, false
}

func buildProviderOfferKey(offer upstream.StaticProxyOffer, countryCode, cityCode string) string {
	if explicit := readJSONString(offer.Product.ProviderMeta, "offer_key", "provider_offer_key"); explicit != "" {
		return explicit
	}
	proxyType := strings.ToLower(strings.TrimSpace(offer.Product.ProxyType))
	if proxyType == "" {
		proxyType = strings.ToLower(strings.TrimSpace(offer.Package.Type))
	}
	parts := []string{
		proxyType,
		strings.ToUpper(strings.TrimSpace(offer.Product.AreaCode)),
		countryCode,
		cityCode,
		strings.TrimSpace(offer.Package.ID),
		strconv.Itoa(offer.NativeType),
		strconv.Itoa(offer.Mbps),
	}
	return strings.Join(parts, ":")
}

func buildProviderSpec(offer upstream.StaticProxyOffer, countryCode, cityCode string) jsonmap.JSON {
	spec := cloneJSONMap(offer.Product.ProviderMeta)
	if offer.Product.ProxyType != "" {
		spec["proxy_type"] = offer.Product.ProxyType
	}
	if offer.Product.AreaCode != "" {
		spec["area_code"] = offer.Product.AreaCode
	}
	if offer.Product.AreaName != "" {
		spec["area_name"] = offer.Product.AreaName
	}
	if offer.Product.CountryCode != "" {
		spec["country_code"] = offer.Product.CountryCode
	} else {
		spec["country_code"] = countryCode
	}
	if offer.Product.CountryName != "" {
		spec["country_name"] = offer.Product.CountryName
	}
	if offer.Product.CityCode != "" {
		spec["city_code"] = offer.Product.CityCode
	} else {
		spec["city_code"] = cityCode
	}
	if offer.Product.CityName != "" {
		spec["city_name"] = offer.Product.CityName
	}
	if offer.Product.ID != "" {
		spec["upstream_product_id"] = offer.Product.ID
	}
	if offer.Product.Protocol != "" {
		spec["protocol"] = offer.Product.Protocol
	}
	if offer.Package.ID != "" {
		spec["setmeal_id"] = offer.Package.ID
	}
	spec["duration_days"] = offer.Package.DurationDays
	spec["native_type"] = offer.NativeType
	spec["mbps"] = offer.Mbps
	return spec
}

func resolveOfferUpstreamPrice(offer upstream.StaticProxyOffer, policy staticippricing.Policy) decimal.Decimal {
	base, err := decimal.NewFromString(strings.TrimSpace(offer.Product.Price))
	if err != nil || base.LessThanOrEqual(decimal.Zero) {
		return decimal.Zero
	}
	if strings.EqualFold(strings.TrimSpace(offer.QuoteBasis), "package") {
		return base.Round(roundScale)
	}
	if offer.Package.DurationDays <= 0 || offer.Package.DurationDays == 30 {
		return base.Round(roundScale)
	}
	multiplier := decimal.NewFromInt(int64(offer.Package.DurationDays)).Div(decimal.NewFromInt(30))
	if mult, exists := policy.DurationMultipliers[offer.Package.DurationDays]; exists && mult.GreaterThan(decimal.Zero) {
		multiplier = mult
	}
	return base.Mul(multiplier).Round(roundScale)
}

func extractOfferStock(meta jsonmap.JSON) (mode string, status string, quantity int) {
	mode = domain.NormalizeStockMode(readJSONString(meta, "stock_mode"))
	status = domain.NormalizeStockStatus(readJSONString(meta, "stock_status"))
	quantity = -1
	if qty, ok := readJSONInt(meta, "stock_quantity"); ok {
		quantity = qty
		if mode == domain.StockModeUnknown {
			mode = domain.StockModeExact
		}
		if status == domain.StockStatusUnknown {
			switch {
			case qty == 0:
				status = domain.StockStatusOutOfStock
			case qty > 0 && qty <= 5:
				status = domain.StockStatusLowStock
			case qty > 5:
				status = domain.StockStatusInStock
			}
		}
	}
	return mode, status, quantity
}

func parseDecimalAny(raw any) (decimal.Decimal, bool) {
	switch v := raw.(type) {
	case float64:
		return decimal.NewFromFloat(v), true
	case int:
		return decimal.NewFromInt(int64(v)), true
	case int64:
		return decimal.NewFromInt(v), true
	case string:
		d, err := decimal.NewFromString(strings.TrimSpace(v))
		if err == nil {
			return d, true
		}
	}
	return decimal.Zero, false
}
