package application

import (
	"fmt"
	"strings"

	"github.com/dujiao-next/internal/constants"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/shared/staticippricing"
	"github.com/shopspring/decimal"
)

// ListRoutes lists configured SKU routes enriched with product line, SKU, and connection metadata.
func (s *Service) ListRoutes(filter contract.RouteListFilter) ([]contract.RouteAdminView, int64, error) {
	if rawCountry := strings.TrimSpace(filter.CountryCode); rawCountry != "" {
		normalized := s.geo.NormalizeCountryCode(rawCountry, "")
		if normalized == "" {
			return []contract.RouteAdminView{}, 0, nil
		}
		filter.CountryCode = normalized
	}
	routes, total, err := s.repo.ListRoutes(filter)
	if err != nil {
		return nil, 0, err
	}
	if len(routes) == 0 {
		return []contract.RouteAdminView{}, total, nil
	}

	skuIDs := make([]uint, 0, len(routes))
	connIDs := make([]uint, 0, len(routes))
	seenSKU := make(map[uint]struct{}, len(routes))
	seenConn := make(map[uint]struct{}, len(routes))
	for _, r := range routes {
		if _, ok := seenSKU[r.LocalSKUID]; !ok {
			seenSKU[r.LocalSKUID] = struct{}{}
			skuIDs = append(skuIDs, r.LocalSKUID)
		}
		if _, ok := seenConn[r.ConnectionID]; !ok {
			seenConn[r.ConnectionID] = struct{}{}
			connIDs = append(connIDs, r.ConnectionID)
		}
	}

	skus, err := s.repo.ListSKUsByIDs(skuIDs)
	if err != nil {
		return nil, 0, err
	}
	skuByID := make(map[uint]productdomain.ProductSKU, len(skus))
	for _, sku := range skus {
		skuByID[sku.ID] = sku
	}

	lines, err := s.repo.ListProductLines()
	if err != nil {
		return nil, 0, err
	}
	lineByProductID := make(map[uint]domain.ProductLine, len(lines))
	for _, line := range lines {
		lineByProductID[line.LocalProductID] = line
	}

	connByID := make(map[uint]contract.ConnectionSummary)
	if s.providers != nil && len(connIDs) > 0 {
		loaded, connErr := s.providers.ListConnectionSummariesByIDs(connIDs)
		if connErr != nil {
			return nil, 0, connErr
		}
		connByID = loaded
	}

	policyByConnID := make(map[uint]staticippricing.Policy, len(connByID))
	for connID, conn := range connByID {
		policyByConnID[connID] = staticippricing.ParseExtraConfig(conn.ExtraConfig)
	}

	views := make([]contract.RouteAdminView, 0, len(routes))
	for _, r := range routes {
		view := contract.RouteAdminView{SKURoute: r}
		var skuPtr *productdomain.ProductSKU
		var linePtr *domain.ProductLine
		if sku, ok := skuByID[r.LocalSKUID]; ok {
			skuCopy := sku
			skuPtr = &skuCopy
			view.LocalProductID = sku.ProductID
			view.SKUCode = sku.SKUCode
			view.LocalPrice = sku.PriceAmount
			view.PricingMode = resolveSKUPricingMode(sku)
			if line, hasLine := lineByProductID[sku.ProductID]; hasLine {
				lineCopy := line
				linePtr = &lineCopy
				view.ProductLineID = line.ID
				view.ProductLineCode = line.Code
			}
		}
		view.SpecDisplay, view.DurationDays = buildSpecDisplay(s.geo, linePtr, skuPtr, r.ProviderSpecJSON, r.RenewSpecKey)
		if conn, ok := connByID[r.ConnectionID]; ok {
			view.ConnectionName = conn.Name
			view.ProviderName = conn.Protocol
			if skuPtr != nil {
				policy := policyByConnID[r.ConnectionID]
				effectiveUpstream := computeEffectiveUpstreamPrice(r, *skuPtr, policy)
				if effectiveUpstream.GreaterThan(decimal.Zero) {
					localCost := ConvertCostPrice(effectiveUpstream, conn.ExchangeRate)
					effectiveDays := view.DurationDays
					if effectiveDays <= 0 {
						effectiveDays = resolveRouteDurationDays(r, *skuPtr)
					}
					marginAmount, marginPercent, profitPer30d, negMargin, marginWarn := computeMargin(
						skuPtr.PriceAmount.Decimal,
						localCost,
						effectiveDays,
						policy.MinMarginPercent,
						policy.MinProfitPer30d,
					)
					localCostVal := money.FromDecimal(localCost)
					marginAmountVal := money.FromDecimal(marginAmount)
					marginPercentVal := marginPercent
					profitPer30dVal := money.FromDecimal(profitPer30d)
					view.LocalCost = &localCostVal
					view.MarginAmount = &marginAmountVal
					view.MarginPercent = &marginPercentVal
					view.ProfitPer30d = &profitPer30dVal
					view.NegativeMargin = negMargin
					view.MarginWarning = marginWarn
				}
			}
		}
		views = append(views, view)
	}
	return views, total, nil
}

// UpsertRoute creates or updates a route binding by ID or unique (local_sku_id, connection_id, provider_offer_key).
func (s *Service) UpsertRoute(input contract.UpsertRouteInput) (*domain.SKURoute, error) {
	if input.ID > 0 {
		return s.UpdateRoute(contract.UpdateRouteInput{
			ID:               input.ID,
			Priority:         input.Priority,
			RouteStatus:      nonEmptyPtr(input.RouteStatus),
			UpstreamPrice:    input.UpstreamPrice,
			UpstreamCurrency: nonEmptyPtr(input.UpstreamCurrency),
			StockMode:        nonEmptyPtr(input.StockMode),
			StockStatus:      nonEmptyPtr(input.StockStatus),
			StockQuantity:    input.StockQuantity,
			ProviderSpec:     input.ProviderSpec,
			RenewSpecKey:     nonEmptyPtr(input.RenewSpecKey),
		})
	}

	offerKey := strings.TrimSpace(input.ProviderOfferKey)
	if input.LocalSKUID == 0 || input.ConnectionID == 0 || offerKey == "" {
		return nil, fmt.Errorf("%w: local_sku_id, connection_id, and provider_offer_key are required", contract.ErrInvalidInput)
	}

	sku, err := s.repo.GetSKUByID(input.LocalSKUID)
	if err != nil {
		return nil, err
	}
	if sku == nil {
		return nil, contract.ErrNotFound
	}
	line, err := s.repo.GetProductLineByLocalProductID(sku.ProductID)
	if err != nil {
		return nil, err
	}
	if line == nil {
		return nil, contract.ErrSKUHasNoProductLine
	}

	if s.providers != nil {
		if _, err := s.providers.EnsureStaticProxyConnection(input.ConnectionID); err != nil {
			return nil, err
		}
	}

	renewSpecKey := strings.TrimSpace(input.RenewSpecKey)
	if renewSpecKey == "" {
		renewSpecKey = readJSONString(sku.SpecValuesJSON, "renew_spec_key")
	}
	if renewSpecKey == "" {
		country := readJSONString(sku.SpecValuesJSON, "country_code")
		city := readJSONString(sku.SpecValuesJSON, "city_code")
		bw, _ := readJSONInt(sku.SpecValuesJSON, "bandwidth_mbps")
		renewSpecKey = domain.BuildRenewSpecKey(line.Code, country, city, bw)
	}

	priority := domain.DefaultRoutePriority
	if input.Priority != nil {
		priority = *input.Priority
	}
	routeStatus := strings.ToLower(strings.TrimSpace(input.RouteStatus))
	if routeStatus == "" {
		routeStatus = domain.RouteStatusActive
	}
	if !domain.IsValidRouteStatus(routeStatus) {
		return nil, fmt.Errorf("%w: invalid route_status", contract.ErrInvalidInput)
	}
	upstreamCurrency := strings.ToUpper(strings.TrimSpace(input.UpstreamCurrency))
	if upstreamCurrency == "" {
		upstreamCurrency = "USD"
	}
	upstreamPrice := decimal.Zero
	if input.UpstreamPrice != nil {
		if input.UpstreamPrice.IsNegative() {
			return nil, fmt.Errorf("%w: upstream_price cannot be negative", contract.ErrInvalidInput)
		}
		upstreamPrice = *input.UpstreamPrice
	}
	stockQty := -1
	if input.StockQuantity != nil {
		stockQty = *input.StockQuantity
	}

	existing, err := s.repo.GetRouteByUniqueKey(input.LocalSKUID, input.ConnectionID, offerKey)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		existing.RenewSpecKey = renewSpecKey
		if input.ProviderSpec != nil {
			existing.ProviderSpecJSON = cloneJSONMap(input.ProviderSpec)
		}
		if input.UpstreamPrice != nil {
			existing.UpstreamPrice = money.FromDecimal(upstreamPrice)
		}
		if input.UpstreamCurrency != "" {
			existing.UpstreamCurrency = upstreamCurrency
		}
		if input.StockMode != "" {
			existing.StockMode = domain.NormalizeStockMode(input.StockMode)
		}
		if input.StockStatus != "" {
			existing.StockStatus = domain.NormalizeStockStatus(input.StockStatus)
		}
		if input.StockQuantity != nil {
			existing.StockQuantity = stockQty
		}
		if input.Priority != nil {
			existing.Priority = priority
		}
		if input.RouteStatus != "" {
			existing.RouteStatus = routeStatus
		}
		if err := s.repo.UpdateRoute(existing); err != nil {
			return nil, err
		}
		return existing, nil
	}

	route := &domain.SKURoute{
		LocalSKUID:       input.LocalSKUID,
		ConnectionID:     input.ConnectionID,
		ProviderOfferKey: offerKey,
		RenewSpecKey:     renewSpecKey,
		ProviderSpecJSON: cloneJSONMap(input.ProviderSpec),
		UpstreamPrice:    money.FromDecimal(upstreamPrice),
		UpstreamCurrency: upstreamCurrency,
		StockMode:        domain.NormalizeStockMode(input.StockMode),
		StockStatus:      domain.NormalizeStockStatus(input.StockStatus),
		StockQuantity:    stockQty,
		Priority:         priority,
		RouteStatus:      routeStatus,
	}
	if err := s.repo.CreateRoute(route); err != nil {
		return nil, err
	}
	return route, nil
}

// UpdateRoute modifies priority, operational status, pricing, stock, SKU retail price/pricing mode, or resets circuit state for an existing route.
func (s *Service) UpdateRoute(input contract.UpdateRouteInput) (*domain.SKURoute, error) {
	if input.ID == 0 {
		return nil, contract.ErrInvalidInput
	}
	if input.ResetCircuit {
		return s.ResetRouteCircuit(input.ID)
	}

	var routeStatus string
	if input.RouteStatus != nil {
		routeStatus = strings.ToLower(strings.TrimSpace(*input.RouteStatus))
		if !domain.IsValidRouteStatus(routeStatus) {
			return nil, fmt.Errorf("%w: invalid route_status", contract.ErrInvalidInput)
		}
	}
	if input.UpstreamPrice != nil && input.UpstreamPrice.IsNegative() {
		return nil, fmt.Errorf("%w: upstream_price cannot be negative", contract.ErrInvalidInput)
	}
	if input.LocalPrice != nil && !input.LocalPrice.GreaterThan(decimal.Zero) {
		return nil, fmt.Errorf("%w: local_price must be positive", contract.ErrInvalidInput)
	}
	var pricingMode string
	if input.PricingMode != nil {
		pricingMode = strings.ToLower(strings.TrimSpace(*input.PricingMode))
		if !domain.IsValidPricingMode(pricingMode) {
			return nil, fmt.Errorf("%w: invalid pricing_mode", contract.ErrInvalidInput)
		}
	}

	updateSKU := input.LocalPrice != nil || input.PricingMode != nil
	if !updateSKU {
		route, err := s.repo.GetRouteByID(input.ID)
		if err != nil {
			return nil, err
		}
		if route == nil {
			return nil, contract.ErrNotFound
		}
		applyRouteUpdates(route, input, routeStatus)
		if err := s.repo.UpdateRoute(route); err != nil {
			return nil, err
		}
		return route, nil
	}

	var updatedRoute *domain.SKURoute
	err := s.repo.WithinTransaction(func(tx contract.Repository) error {
		route, err := tx.GetRouteByID(input.ID)
		if err != nil {
			return err
		}
		if route == nil {
			return contract.ErrNotFound
		}
		applyRouteUpdates(route, input, routeStatus)
		if err := tx.UpdateRoute(route); err != nil {
			return err
		}

		sku, err := tx.GetSKUByID(route.LocalSKUID)
		if err != nil {
			return err
		}
		if sku == nil {
			return contract.ErrNotFound
		}
		sku.SpecValuesJSON = cloneJSONMap(sku.SpecValuesJSON)
		if input.LocalPrice != nil {
			sku.PriceAmount = money.FromDecimal(input.LocalPrice.Round(roundScale))
		}
		if input.PricingMode != nil {
			sku.SpecValuesJSON["pricing_mode"] = pricingMode
		} else {
			sku.SpecValuesJSON["pricing_mode"] = domain.PricingModeFixed
		}
		if err := tx.UpdateSKU(sku); err != nil {
			return err
		}
		updatedRoute = route
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updatedRoute, nil
}

func applyRouteUpdates(route *domain.SKURoute, input contract.UpdateRouteInput, normalizedStatus string) {
	if input.Priority != nil {
		route.Priority = *input.Priority
	}
	if input.RouteStatus != nil {
		route.RouteStatus = normalizedStatus
		if normalizedStatus == domain.RouteStatusActive {
			route.ConsecutiveFailures = 0
			route.CircuitOpenUntil = nil
			route.LastFailureCode = ""
		}
	}
	if input.UpstreamPrice != nil {
		route.UpstreamPrice = money.FromDecimal(*input.UpstreamPrice)
	}
	if input.UpstreamCurrency != nil && strings.TrimSpace(*input.UpstreamCurrency) != "" {
		route.UpstreamCurrency = strings.ToUpper(strings.TrimSpace(*input.UpstreamCurrency))
	}
	if input.StockMode != nil {
		route.StockMode = domain.NormalizeStockMode(*input.StockMode)
	}
	if input.StockStatus != nil {
		route.StockStatus = domain.NormalizeStockStatus(*input.StockStatus)
	}
	if input.StockQuantity != nil {
		route.StockQuantity = *input.StockQuantity
	}
	if input.ProviderSpec != nil {
		route.ProviderSpecJSON = cloneJSONMap(input.ProviderSpec)
	}
	if input.RenewSpecKey != nil && strings.TrimSpace(*input.RenewSpecKey) != "" {
		route.RenewSpecKey = strings.TrimSpace(*input.RenewSpecKey)
	}
}

// ResetRouteCircuit manually restores a circuit-open or paused route to active with zero consecutive failures.
func (s *Service) ResetRouteCircuit(routeID uint) (*domain.SKURoute, error) {
	if routeID == 0 {
		return nil, contract.ErrInvalidInput
	}
	return s.repo.ResetRouteCircuit(routeID, s.now())
}

// ResolvePurchaseRoute implements three-state route resolution:
//   - (nil, false, nil): SKU is not owned by staticipsupply; caller may fall back to product_mappings.
//   - (spec, true, nil): healthy primary or backup route selected.
//   - (fallbackMeta, true, ErrNoHealthyStaticIPRoute): owned static IP SKU with no healthy route; caller must not fall back.
func (s *Service) ResolvePurchaseRoute(localSKUID uint, excludeConnectionIDs []uint) (*contract.PurchaseRouteSpec, bool, error) {
	if localSKUID == 0 {
		return nil, false, nil
	}
	routes, err := s.repo.ListRoutesBySKUID(localSKUID)
	if err != nil {
		return nil, false, err
	}
	sku, err := s.repo.GetSKUByID(localSKUID)
	if err != nil {
		return nil, false, err
	}
	var line *domain.ProductLine
	if sku != nil {
		line, err = s.repo.GetProductLineByLocalProductID(sku.ProductID)
		if err != nil {
			return nil, false, err
		}
	}
	if len(routes) == 0 && line == nil {
		return nil, false, nil
	}

	var localProductID, lineID uint
	var lineCode string
	if sku != nil {
		localProductID = sku.ProductID
	}
	if line != nil {
		lineID = line.ID
		lineCode = line.Code
	}
	if len(routes) == 0 {
		return &contract.PurchaseRouteSpec{
			LocalProductID:  localProductID,
			LocalSKUID:      localSKUID,
			ProductLineID:   lineID,
			ProductLineCode: lineCode,
		}, true, contract.ErrNoHealthyStaticIPRoute
	}

	excluded := make(map[uint]struct{}, len(excludeConnectionIDs))
	for _, cid := range excludeConnectionIDs {
		if cid > 0 {
			excluded[cid] = struct{}{}
		}
	}

	var connByID map[uint]contract.ConnectionSummary
	if s.providers != nil {
		connIDs := make([]uint, 0, len(routes))
		seen := make(map[uint]struct{}, len(routes))
		for _, r := range routes {
			if _, ok := seen[r.ConnectionID]; !ok {
				seen[r.ConnectionID] = struct{}{}
				connIDs = append(connIDs, r.ConnectionID)
			}
		}
		loaded, connErr := s.providers.ListConnectionSummariesByIDs(connIDs)
		if connErr != nil {
			return nil, true, connErr
		}
		connByID = loaded
	}

	now := s.now()
	fallbackConnID := routes[0].ConnectionID
	for i := range routes {
		r := &routes[i]
		if _, skip := excluded[r.ConnectionID]; skip {
			continue
		}
		if s.providers != nil {
			conn, ok := connByID[r.ConnectionID]
			if !ok || conn.Status != constants.ConnectionStatusActive || !conn.AllowNewPurchase {
				continue
			}
		}
		if !domain.IsRouteSelectable(r, now) {
			continue
		}

		tried := make([]uint, 0, len(excludeConnectionIDs)+1)
		tried = append(tried, excludeConnectionIDs...)
		tried = append(tried, r.ConnectionID)

		upstreamSpec := cloneJSONMap(r.ProviderSpecJSON)
		upstreamSpec["route_id"] = r.ID
		upstreamSpec["offer_key"] = r.ProviderOfferKey
		upstreamSpec["renew_spec_key"] = r.RenewSpecKey
		upstreamSpec["tried_connection_ids"] = tried
		if lineID > 0 {
			upstreamSpec["product_line_id"] = lineID
		}
		return &contract.PurchaseRouteSpec{
			RouteID:          r.ID,
			LocalProductID:   localProductID,
			LocalSKUID:       localSKUID,
			ProductLineID:    lineID,
			ProductLineCode:  lineCode,
			ConnectionID:     r.ConnectionID,
			ProviderOfferKey: r.ProviderOfferKey,
			RenewSpecKey:     r.RenewSpecKey,
			UpstreamSpec:     upstreamSpec,
		}, true, nil
	}

	return &contract.PurchaseRouteSpec{
		LocalProductID:  localProductID,
		LocalSKUID:      localSKUID,
		ProductLineID:   lineID,
		ProductLineCode: lineCode,
		ConnectionID:    fallbackConnID,
	}, true, contract.ErrNoHealthyStaticIPRoute
}

// RecordRouteFailure atomically increments a route's failure counter and trips circuit_open at threshold.
func (s *Service) RecordRouteFailure(routeID uint, failureCode string) error {
	_, err := s.repo.RecordRouteFailureAtomic(
		routeID,
		failureCode,
		s.circuitFailureThreshold,
		s.circuitCooldown,
		s.now(),
	)
	return err
}

func nonEmptyPtr(val string) *string {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}
