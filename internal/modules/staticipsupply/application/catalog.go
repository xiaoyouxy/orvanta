package application

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/shopspring/decimal"
)

// GetPublicCatalog aggregates active product lines, countries, cities, and leaf SKUs for the storefront.
// All database reads are batched (<= 5 SQL queries for anonymous requests) and omit all provider secrets.
func (s *Service) GetPublicCatalog(_ context.Context, opts contract.CatalogQueryOptions) (*contract.PublicCatalog, error) {
	now := opts.Now
	if now.IsZero() {
		now = s.now()
	}

	lineEntries, err := s.repo.ListActiveLinesWithProducts()
	if err != nil {
		return nil, err
	}
	hotCountries, err := s.GetHotCountries()
	if err != nil {
		return nil, err
	}
	currency := constants.SiteCurrencyDefault
	if s.currencyProvider != nil {
		if resolved, currErr := s.currencyProvider.GetSiteCurrency(constants.SiteCurrencyDefault); currErr == nil && resolved != "" {
			currency = resolved
		}
	}

	catalog := &contract.PublicCatalog{
		Currency:     currency,
		HotCountries: hotCountries,
		Regions:      []contract.PublicRegion{},
		ProductLines: make([]contract.PublicProductLine, 0, len(lineEntries)),
	}
	if len(lineEntries) == 0 {
		return catalog, nil
	}

	productIDs := make([]uint, 0, len(lineEntries))
	for _, entry := range lineEntries {
		productIDs = append(productIDs, entry.Line.LocalProductID)
	}

	allSKUs, err := s.repo.ListActiveSKUsByProductIDs(productIDs)
	if err != nil {
		return nil, err
	}
	allRoutes, err := s.repo.ListActiveConnectionRoutesByProductIDs(productIDs)
	if err != nil {
		return nil, err
	}

	var memberResolver contract.MemberPriceResolver
	if opts.UserID > 0 && s.memberPricing != nil {
		memberResolver, err = s.memberPricing.LoadBatch(opts.UserID, opts.MemberLevelID, productIDs)
		if err != nil {
			return nil, err
		}
	}

	skusByProduct := make(map[uint][]productdomain.ProductSKU, len(lineEntries))
	for _, sku := range allSKUs {
		skusByProduct[sku.ProductID] = append(skusByProduct[sku.ProductID], sku)
	}
	routesBySKU := make(map[uint][]domain.SKURoute, len(allSKUs))
	for _, route := range allRoutes {
		routesBySKU[route.LocalSKUID] = append(routesBySKU[route.LocalSKUID], route)
	}

	hotRank := make(map[string]int, len(hotCountries))
	for idx, code := range hotCountries {
		hotRank[code] = idx
	}
	usedRegions := make(map[string]struct{}, 8)

	for _, entry := range lineEntries {
		productSKUs := skusByProduct[entry.Line.LocalProductID]
		countries := s.aggregateLineCountries(
			entry.Product,
			productSKUs,
			routesBySKU,
			hotRank,
			memberResolver,
			now,
			usedRegions,
		)
		purchaseType := strings.TrimSpace(entry.Product.PurchaseType)
		if purchaseType == "" {
			purchaseType = constants.ProductPurchaseMember
		}
		capabilityContract := cloneJSONMap(entry.Line.CapabilityContract)
		delete(capabilityContract, "service_tier")
		renewCutoffMinutes := aggregateLineRenewCutoffMinutes(productSKUs, routesBySKU, now)
		catalog.ProductLines = append(catalog.ProductLines, contract.PublicProductLine{
			ID:                  entry.Line.ID,
			Code:                entry.Line.Code,
			LocalProductID:      entry.Line.LocalProductID,
			ProxyCategory:       entry.Line.ProxyCategory,
			Name:                cloneJSONMap(entry.Line.NameJSON),
			Description:         cloneJSONMap(entry.Line.DescriptionJSON),
			CapabilityContract:  capabilityContract,
			RenewCutoffMinutes:  renewCutoffMinutes,
			PurchaseType:        purchaseType,
			MinPurchaseQuantity: entry.Product.MinPurchaseQuantity,
			MaxPurchaseQuantity: entry.Product.MaxPurchaseQuantity,
			SortOrder:           entry.Line.SortOrder,
			Countries:           countries,
		})
	}

	for regionCode := range usedRegions {
		info, ok := s.geo.Region(regionCode)
		if !ok {
			info = domain.RegionInfo{
				Code:      regionCode,
				SortOrder: 999,
				Name:      map[string]any{"zh-CN": regionCode, "zh-TW": regionCode, "en-US": regionCode},
			}
		}
		catalog.Regions = append(catalog.Regions, contract.PublicRegion{
			Code:      info.Code,
			Name:      cloneJSONMap(info.Name),
			SortOrder: info.SortOrder,
		})
	}
	sort.Slice(catalog.Regions, func(i, j int) bool {
		if catalog.Regions[i].SortOrder != catalog.Regions[j].SortOrder {
			return catalog.Regions[i].SortOrder < catalog.Regions[j].SortOrder
		}
		return catalog.Regions[i].Code < catalog.Regions[j].Code
	})
	return catalog, nil
}

func (s *Service) aggregateLineCountries(
	product contract.ProductSnapshot,
	skus []productdomain.ProductSKU,
	routesBySKU map[uint][]domain.SKURoute,
	hotRank map[string]int,
	memberResolver contract.MemberPriceResolver,
	now time.Time,
	usedRegions map[string]struct{},
) []contract.PublicCountry {
	if len(skus) == 0 {
		return []contract.PublicCountry{}
	}

	type cityBucket struct {
		code             string
		sortOrder        int
		name             map[string]any
		usedCodeFallback bool
		skus             []contract.PublicSKUOption
	}
	type countryBucket struct {
		code             string
		regionCode       string
		sortOrder        int
		isHot            bool
		hotIdx           int
		name             map[string]any
		usedCodeFallback bool
		cities           map[string]*cityBucket
	}

	countriesMap := make(map[string]*countryBucket)
	for i := range skus {
		sku := &skus[i]
		countryCode := s.geo.NormalizeCountryCode(readJSONString(sku.SpecValuesJSON, "country_code"), "")
		if countryCode == "" {
			continue
		}
		durationDays, ok := readJSONInt(sku.SpecValuesJSON, "duration_days")
		if !ok || durationDays <= 0 {
			continue
		}
		cityCode := s.geo.NormalizeCityCode(countryCode, readJSONString(sku.SpecValuesJSON, "city_code"), "")
		bandwidthMbps, _ := readJSONInt(sku.SpecValuesJSON, "bandwidth_mbps")

		available, stockStatus := aggregateSKUHealth(routesBySKU[sku.ID], now)
		basePrice := sku.PriceAmount.Decimal.Round(roundScale)
		unitPrice := basePrice
		var originalPricePtr, memberPricePtr *money.Amount
		if memberResolver != nil && basePrice.GreaterThan(decimal.Zero) {
			if mp, hit := memberResolver.Resolve(product.ID, sku.ID, basePrice); hit && mp.LessThan(basePrice) {
				origAmt := money.FromDecimal(basePrice)
				memAmt := money.FromDecimal(mp.Round(roundScale))
				originalPricePtr = &origAmt
				memberPricePtr = &memAmt
				unitPrice = memAmt.Decimal
			}
		}
		monthlyAvg := unitPrice.Mul(decimal.NewFromInt(30)).Div(decimal.NewFromInt(int64(durationDays))).Round(roundScale)

		option := contract.PublicSKUOption{
			LocalProductID:  product.ID,
			LocalSKUID:      sku.ID,
			SKUCode:         sku.SKUCode,
			BandwidthMbps:   bandwidthMbps,
			DurationDays:    durationDays,
			UnitPrice:       money.FromDecimal(unitPrice),
			OriginalPrice:   originalPricePtr,
			MemberPrice:     memberPricePtr,
			MonthlyAvgPrice: money.FromDecimal(monthlyAvg),
			Available:       available,
			StockStatus:     stockStatus,
			WholesaleTiers:  extractWholesaleTiersForSKU(product.WholesalePrices, sku.ID, sku.SKUCode),
		}

		skuRoutes := routesBySKU[sku.ID]
		fallbackCountryName := resolveGeoFallbackName(sku.SpecValuesJSON, skuRoutes, "country_name")
		fallbackCityName := resolveGeoFallbackName(sku.SpecValuesJSON, skuRoutes, "city_name")

		cBucket, exists := countriesMap[countryCode]
		if !exists {
			regionCode, cName, cSort := s.geo.ResolveCountryMeta(countryCode, fallbackCountryName)
			_, inCatalog := s.geo.Country(countryCode)
			usedRegions[regionCode] = struct{}{}
			hotIdx, isHot := hotRank[countryCode]
			cBucket = &countryBucket{
				code:             countryCode,
				regionCode:       regionCode,
				sortOrder:        cSort,
				isHot:            isHot,
				hotIdx:           hotIdx,
				name:             cName,
				usedCodeFallback: !inCatalog && fallbackCountryName == "",
				cities:           make(map[string]*cityBucket),
			}
			countriesMap[countryCode] = cBucket
		} else if cBucket.usedCodeFallback && fallbackCountryName != "" {
			_, cName, _ := s.geo.ResolveCountryMeta(countryCode, fallbackCountryName)
			cBucket.name = cName
			cBucket.usedCodeFallback = false
		}
		cityB, exists := cBucket.cities[cityCode]
		if !exists {
			cityName, citySort := s.geo.ResolveCityMeta(countryCode, cityCode, fallbackCityName)
			_, inCatalog := s.geo.City(countryCode, cityCode)
			cityB = &cityBucket{
				code:             cityCode,
				sortOrder:        citySort,
				name:             cityName,
				usedCodeFallback: !inCatalog && fallbackCityName == "",
			}
			cBucket.cities[cityCode] = cityB
		} else if cityB.usedCodeFallback && fallbackCityName != "" {
			cityName, _ := s.geo.ResolveCityMeta(countryCode, cityCode, fallbackCityName)
			cityB.name = cityName
			cityB.usedCodeFallback = false
		}
		cityB.skus = append(cityB.skus, option)
	}

	countries := make([]contract.PublicCountry, 0, len(countriesMap))
	for _, cb := range countriesMap {
		cities := make([]contract.PublicCity, 0, len(cb.cities))
		countryAvailable := false
		var countryMinAvail, countryMinAll *decimal.Decimal

		for _, cityB := range cb.cities {
			sort.Slice(cityB.skus, func(i, j int) bool {
				if cityB.skus[i].BandwidthMbps != cityB.skus[j].BandwidthMbps {
					return cityB.skus[i].BandwidthMbps < cityB.skus[j].BandwidthMbps
				}
				if cityB.skus[i].DurationDays != cityB.skus[j].DurationDays {
					return cityB.skus[i].DurationDays < cityB.skus[j].DurationDays
				}
				return cityB.skus[i].LocalSKUID < cityB.skus[j].LocalSKUID
			})
			applyCityDurationDiscounts(cityB.skus)
			cityAvailable := false
			cityStockStatus := domain.StockStatusOutOfStock
			var cityMinAvail, cityMinAll *decimal.Decimal
			for _, skuOpt := range cityB.skus {
				price := skuOpt.MonthlyAvgPrice.Decimal
				if price.GreaterThan(decimal.Zero) {
					cityMinAll = minDecimalPtr(cityMinAll, price)
					countryMinAll = minDecimalPtr(countryMinAll, price)
				}
				if skuOpt.Available {
					cityAvailable = true
					countryAvailable = true
					cityStockStatus = mergeHealthyStockStatus(cityStockStatus, skuOpt.StockStatus)
					if price.GreaterThan(decimal.Zero) {
						cityMinAvail = minDecimalPtr(cityMinAvail, price)
						countryMinAvail = minDecimalPtr(countryMinAvail, price)
					}
				}
			}
			cityMin := chooseDisplayMin(cityMinAvail, cityMinAll)
			cities = append(cities, contract.PublicCity{
				Code:            cityB.code,
				Name:            cityB.name,
				Available:       cityAvailable,
				StockStatus:     cityStockStatus,
				MinMonthlyPrice: cityMin,
				SortOrder:       cityB.sortOrder,
				SKUs:            cityB.skus,
			})
		}

		sort.Slice(cities, func(i, j int) bool {
			if cities[i].SortOrder != cities[j].SortOrder {
				return cities[i].SortOrder < cities[j].SortOrder
			}
			return cities[i].Code < cities[j].Code
		})

		countries = append(countries, contract.PublicCountry{
			Code:            cb.code,
			RegionCode:      cb.regionCode,
			Name:            cb.name,
			IsHot:           cb.isHot,
			Available:       countryAvailable,
			MinMonthlyPrice: chooseDisplayMin(countryMinAvail, countryMinAll),
			SortOrder:       cb.sortOrder,
			Cities:          cities,
		})
	}

	sort.Slice(countries, func(i, j int) bool {
		if countries[i].IsHot != countries[j].IsHot {
			return countries[i].IsHot
		}
		if countries[i].IsHot && countries[j].IsHot {
			return hotRank[countries[i].Code] < hotRank[countries[j].Code]
		}
		if countries[i].SortOrder != countries[j].SortOrder {
			return countries[i].SortOrder < countries[j].SortOrder
		}
		return countries[i].Code < countries[j].Code
	})
	return countries
}

func applyCityDurationDiscounts(skus []contract.PublicSKUOption) {
	if len(skus) == 0 {
		return
	}
	base30ByBW := make(map[int]decimal.Decimal)
	base30AvailByBW := make(map[int]bool)
	for i := range skus {
		sku := &skus[i]
		if sku.DurationDays != 30 || !sku.UnitPrice.Decimal.GreaterThan(decimal.Zero) {
			continue
		}
		_, exists := base30ByBW[sku.BandwidthMbps]
		if !exists || (sku.Available && !base30AvailByBW[sku.BandwidthMbps]) {
			base30ByBW[sku.BandwidthMbps] = sku.UnitPrice.Decimal
			base30AvailByBW[sku.BandwidthMbps] = sku.Available
		}
	}
	if len(base30ByBW) == 0 {
		return
	}
	thirty := decimal.NewFromInt(30)
	onePercent := decimal.NewFromInt(1)
	for i := range skus {
		sku := &skus[i]
		if sku.DurationDays <= 30 || !sku.UnitPrice.Decimal.GreaterThan(decimal.Zero) {
			continue
		}
		base30, ok := base30ByBW[sku.BandwidthMbps]
		if !ok || !base30.GreaterThan(decimal.Zero) {
			continue
		}
		refPrice := base30.Mul(decimal.NewFromInt(int64(sku.DurationDays))).Div(thirty).Round(roundScale)
		if !refPrice.GreaterThan(sku.UnitPrice.Decimal) {
			continue
		}
		ratioPct := sku.UnitPrice.Decimal.Mul(hundred).Div(refPrice).Round(1)
		if hundred.Sub(ratioPct).GreaterThanOrEqual(onePercent) {
			refAmt := money.FromDecimal(refPrice)
			rateVal := ratioPct
			sku.DurationReferencePrice = &refAmt
			sku.DurationDiscountRate = &rateVal
		}
	}
}

func resolveGeoFallbackName(spec jsonmap.JSON, routes []domain.SKURoute, key string) string {
	if name := readJSONString(spec, key); name != "" {
		return name
	}
	var fallback string
	for i := range routes {
		candidate := readJSONString(routes[i].ProviderSpecJSON, key)
		if candidate == "" {
			continue
		}
		if routes[i].RouteStatus == domain.RouteStatusActive {
			return candidate
		}
		if fallback == "" {
			fallback = candidate
		}
	}
	return fallback
}

func aggregateLineRenewCutoffMinutes(
	skus []productdomain.ProductSKU,
	routesBySKU map[uint][]domain.SKURoute,
	now time.Time,
) int {
	maxSelectable := 0
	maxAny := 0
	for i := range skus {
		routes := routesBySKU[skus[i].ID]
		for j := range routes {
			protocol := strings.TrimSpace(routes[j].ConnectionProtocol)
			if protocol == "" {
				continue
			}
			cutoff := upstream.ProtocolCapabilities(protocol).RenewCutoffMinutes
			if cutoff <= 0 {
				continue
			}
			if cutoff > maxAny {
				maxAny = cutoff
			}
			if domain.IsRouteSelectable(&routes[j], now) && cutoff > maxSelectable {
				maxSelectable = cutoff
			}
		}
	}
	if maxSelectable > 0 {
		return maxSelectable
	}
	return maxAny
}

func aggregateSKUHealth(routes []domain.SKURoute, now time.Time) (available bool, stockStatus string) {
	status := domain.StockStatusOutOfStock
	for i := range routes {
		if !domain.IsRouteSelectable(&routes[i], now) {
			continue
		}
		available = true
		status = mergeHealthyStockStatus(status, routes[i].StockStatus)
	}
	return available, status
}

func mergeHealthyStockStatus(current, next string) string {
	rank := func(s string) int {
		switch s {
		case domain.StockStatusInStock:
			return 3
		case domain.StockStatusLowStock:
			return 2
		case domain.StockStatusUnknown:
			return 1
		default:
			return 0
		}
	}
	if next == "" || next == domain.StockStatusOutOfStock {
		next = domain.StockStatusUnknown
	}
	if rank(next) > rank(current) {
		return next
	}
	if current == domain.StockStatusOutOfStock {
		return domain.StockStatusUnknown
	}
	return current
}

func extractWholesaleTiersForSKU(tiers productdomain.WholesalePriceTiers, skuID uint, skuCode string) []contract.WholesaleTierView {
	if len(tiers) == 0 {
		return nil
	}
	matched := make([]contract.WholesaleTierView, 0)
	for _, tier := range tiers {
		if tier.MinQuantity <= 0 || tier.UnitPrice.Decimal.LessThanOrEqual(decimal.Zero) {
			continue
		}
		isGeneral := tier.SKUID == 0 && strings.TrimSpace(tier.SKUCode) == ""
		isSKU := (tier.SKUID > 0 && tier.SKUID == skuID) ||
			(tier.SKUID == 0 && strings.TrimSpace(tier.SKUCode) != "" && strings.EqualFold(strings.TrimSpace(tier.SKUCode), skuCode))
		if isGeneral || isSKU {
			matched = append(matched, contract.WholesaleTierView{
				MinQuantity: tier.MinQuantity,
				UnitPrice:   tier.UnitPrice,
			})
		}
	}
	if len(matched) == 0 {
		return nil
	}
	sort.Slice(matched, func(i, j int) bool {
		return matched[i].MinQuantity < matched[j].MinQuantity
	})
	return matched
}

func minDecimalPtr(current *decimal.Decimal, candidate decimal.Decimal) *decimal.Decimal {
	if current == nil || candidate.LessThan(*current) {
		v := candidate
		return &v
	}
	return current
}

func chooseDisplayMin(availMin, allMin *decimal.Decimal) *money.Amount {
	chosen := availMin
	if chosen == nil {
		chosen = allMin
	}
	if chosen == nil {
		return nil
	}
	amt := money.FromDecimal(chosen.Round(roundScale))
	return &amt
}
