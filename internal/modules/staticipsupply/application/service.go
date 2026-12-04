package application

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/shared/staticippricing"
	"github.com/shopspring/decimal"
)

var (
	hundred    = decimal.NewFromInt(100)
	roundScale = int32(2)
)

// Options configures a staticipsupply application Service.
type Options struct {
	Repository              contract.Repository
	Settings                contract.SettingsStore
	CurrencyProvider        contract.CurrencyProvider
	ProviderGateway         contract.ProviderGateway
	MemberPricing           contract.MemberPricingLoader
	GeoCatalog              *domain.GeoCatalog
	CircuitFailureThreshold int
	CircuitCooldown         time.Duration
	Now                     func() time.Time
}

// Service owns product line lifecycle, multi-provider SKU routing, offer sync, and storefront catalog aggregation.
type Service struct {
	repo                    contract.Repository
	settings                contract.SettingsStore
	currencyProvider        contract.CurrencyProvider
	providers               contract.ProviderGateway
	memberPricing           contract.MemberPricingLoader
	geo                     *domain.GeoCatalog
	circuitFailureThreshold int
	circuitCooldown         time.Duration
	nowFn                   func() time.Time
}

var _ contract.PurchaseRouteResolver = (*Service)(nil)

// NewService constructs a staticipsupply application service.
func NewService(opts Options) *Service {
	if opts.Repository == nil {
		panic("staticipsupply application: repository is nil")
	}
	geo := opts.GeoCatalog
	if geo == nil {
		geo = domain.DefaultGeoCatalog()
	}
	threshold := opts.CircuitFailureThreshold
	if threshold <= 0 {
		threshold = domain.DefaultCircuitFailureThreshold
	}
	cooldown := opts.CircuitCooldown
	if cooldown <= 0 {
		cooldown = domain.DefaultCircuitCooldown
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	return &Service{
		repo:                    opts.Repository,
		settings:                opts.Settings,
		currencyProvider:        opts.CurrencyProvider,
		providers:               opts.ProviderGateway,
		memberPricing:           opts.MemberPricing,
		geo:                     geo,
		circuitFailureThreshold: threshold,
		circuitCooldown:         cooldown,
		nowFn:                   nowFn,
	}
}

// GeoCatalog returns the embedded standard geographic catalog.
func (s *Service) GeoCatalog() *domain.GeoCatalog {
	return s.geo
}

// ListCatalogCountries returns all standard geographic catalog countries and cities for admin selectors.
func (s *Service) ListCatalogCountries() []contract.CatalogCountryOption {
	return buildCatalogCountryOptions(s.geo)
}

func (s *Service) now() time.Time {
	return s.nowFn().UTC()
}

func (s *Service) resolveSiteCurrency() string {
	currency := constants.SiteCurrencyDefault
	if s.currencyProvider != nil {
		if resolved, err := s.currencyProvider.GetSiteCurrency(constants.SiteCurrencyDefault); err == nil && strings.TrimSpace(resolved) != "" {
			currency = strings.ToUpper(strings.TrimSpace(resolved))
		}
	}
	return currency
}

// ListSupplyRenewPlans lists supply-managed renew plans (local_sku_id = 0) enriched with product line and connection metadata.
func (s *Service) ListSupplyRenewPlans(filter contract.SupplyRenewPlanListFilter) ([]contract.SupplyRenewPlanAdminView, int64, error) {
	if rawCountry := strings.TrimSpace(filter.CountryCode); rawCountry != "" {
		normalized := s.geo.NormalizeCountryCode(rawCountry, "")
		if normalized == "" {
			return []contract.SupplyRenewPlanAdminView{}, 0, nil
		}
		filter.CountryCode = normalized
	}
	if filter.CountryCode == "" {
		if rawSpec := strings.TrimSpace(filter.SpecKey); rawSpec != "" && !strings.Contains(rawSpec, ":") {
			if cc, ok := s.geo.LookupCountryCode(rawSpec); ok {
				filter.CountryCode = cc
				filter.SpecKey = ""
			}
		}
	}
	plans, total, err := s.repo.ListSupplyRenewPlans(filter)
	if err != nil {
		return nil, 0, err
	}
	if len(plans) == 0 {
		return []contract.SupplyRenewPlanAdminView{}, total, nil
	}
	views, err := s.enrichSupplyRenewPlanViews(plans)
	if err != nil {
		return nil, 0, err
	}
	return views, total, nil
}

// CreateSupplyRenewPlan creates one supply-managed renew plan (local_sku_id = 0) keyed by (connection_id, spec_key, duration_days).
func (s *Service) CreateSupplyRenewPlan(input contract.CreateSupplyRenewPlanInput) (*contract.SupplyRenewPlanAdminView, error) {
	specKey := strings.TrimSpace(input.SpecKey)
	providerPlanID := strings.TrimSpace(input.ProviderPlanID)
	if input.ConnectionID == 0 || specKey == "" || providerPlanID == "" || input.DurationDays <= 0 {
		return nil, fmt.Errorf("%w: connection_id, spec_key, provider_plan_id, and positive duration_days are required", contract.ErrInvalidInput)
	}

	var conn *contract.ConnectionSummary
	if s.providers != nil {
		loaded, err := s.providers.EnsureStaticProxyConnection(input.ConnectionID)
		if err != nil {
			return nil, err
		}
		conn = loaded
	}

	localProductID := input.LocalProductID
	if localProductID == 0 && input.ProductLineID > 0 {
		line, err := s.repo.GetProductLineByID(input.ProductLineID)
		if err != nil {
			return nil, err
		}
		if line == nil {
			return nil, contract.ErrNotFound
		}
		localProductID = line.LocalProductID
	}
	if localProductID == 0 {
		if idx := strings.IndexByte(specKey, ':'); idx > 0 {
			if line, err := s.repo.GetProductLineByCode(strings.ToLower(strings.TrimSpace(specKey[:idx]))); err == nil && line != nil {
				localProductID = line.LocalProductID
			}
		}
	}

	upstreamPrice := decimal.Zero
	if input.UpstreamPrice != nil {
		if input.UpstreamPrice.IsNegative() {
			return nil, fmt.Errorf("%w: upstream_price cannot be negative", contract.ErrInvalidInput)
		}
		upstreamPrice = input.UpstreamPrice.Round(roundScale)
	}
	upstreamCurrency := strings.ToUpper(strings.TrimSpace(input.UpstreamCurrency))
	if upstreamCurrency == "" {
		upstreamCurrency = "USD"
	}

	autoPricing := true
	if input.AutoPricing != nil {
		autoPricing = *input.AutoPricing
	}
	isActive := true
	if input.IsActive != nil {
		isActive = *input.IsActive
	}

	siteCurrency := s.resolveSiteCurrency()
	currency := strings.ToUpper(strings.TrimSpace(input.Currency))
	if currency == "" {
		currency = siteCurrency
	}

	var priceAmount decimal.Decimal
	autoComputePrice := false
	if input.PriceAmount != nil {
		priceAmount = input.PriceAmount.Round(roundScale)
		if !priceAmount.GreaterThan(decimal.Zero) {
			return nil, fmt.Errorf("%w: price_amount must be positive", contract.ErrInvalidInput)
		}
	} else if autoPricing && conn != nil && upstreamPrice.GreaterThan(decimal.Zero) {
		autoComputePrice = true
	} else {
		return nil, fmt.Errorf("%w: price_amount must be positive", contract.ErrInvalidInput)
	}

	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = fmt.Sprintf("%d Days", input.DurationDays)
	}
	sortOrder := input.SortOrder
	if sortOrder == 0 {
		sortOrder = input.DurationDays
	}

	now := s.now()
	plan := &contract.SupplyRenewPlan{
		ConnectionID:     input.ConnectionID,
		LocalProductID:   localProductID,
		LocalSKUID:       0,
		SpecKey:          specKey,
		ProviderPlanID:   providerPlanID,
		Name:             name,
		DurationDays:     input.DurationDays,
		UpstreamPrice:    money.FromDecimal(upstreamPrice),
		UpstreamCurrency: upstreamCurrency,
		PriceAmount:      money.FromDecimal(priceAmount),
		Currency:         currency,
		AutoPricing:      autoPricing,
		IsActive:         isActive,
		SortOrder:        sortOrder,
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	if err := s.repo.WithinTransaction(func(tx contract.Repository) error {
		if err := tx.LockConnectionForUpdate(input.ConnectionID); err != nil {
			return err
		}
		existing, err := tx.GetSupplyRenewPlanByKey(input.ConnectionID, specKey, input.DurationDays)
		if err != nil {
			return err
		}
		if existing != nil {
			return fmt.Errorf("%w: renew plan already exists for (%d, %s, %d)", contract.ErrInvalidInput, input.ConnectionID, specKey, input.DurationDays)
		}
		if autoComputePrice {
			policy := staticippricing.ParseExtraConfig(conn.ExtraConfig)
			base30d, baseErr := resolveBase30dUpstreamPrice(tx, input.ConnectionID, specKey, input.DurationDays, policy)
			if baseErr != nil {
				return baseErr
			}
			priced := staticippricing.CalculateRetailPrice(staticippricing.PriceInput{
				UpstreamPrice:        upstreamPrice,
				Base30dUpstreamPrice: base30d,
				ExchangeRate:         conn.ExchangeRate,
				MarkupPercent:        conn.PriceMarkupPercent,
				RoundingMode:         conn.PriceRoundingMode,
				DurationDays:         input.DurationDays,
				Policy:               policy,
			})
			if !priced.FinalPrice.GreaterThan(decimal.Zero) {
				return fmt.Errorf("%w: price_amount must be positive", contract.ErrInvalidInput)
			}
			plan.PriceAmount = money.FromDecimal(priced.FinalPrice)
		}
		return tx.CreateSupplyRenewPlan(plan)
	}); err != nil {
		return nil, err
	}

	views, err := s.enrichSupplyRenewPlanViews([]contract.SupplyRenewPlan{*plan})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// UpdateSupplyRenewPlan updates a single supply renew plan (local_sku_id = 0) in place while preserving its ID.
func (s *Service) UpdateSupplyRenewPlan(input contract.UpdateSupplyRenewPlanInput) (*contract.SupplyRenewPlanAdminView, error) {
	if input.ID == 0 {
		return nil, contract.ErrInvalidInput
	}
	if input.ProviderPlanID != nil && strings.TrimSpace(*input.ProviderPlanID) == "" {
		return nil, fmt.Errorf("%w: provider_plan_id cannot be empty", contract.ErrInvalidInput)
	}
	if input.DurationDays != nil && *input.DurationDays <= 0 {
		return nil, fmt.Errorf("%w: duration_days must be positive", contract.ErrInvalidInput)
	}
	if input.UpstreamPrice != nil && input.UpstreamPrice.IsNegative() {
		return nil, fmt.Errorf("%w: upstream_price cannot be negative", contract.ErrInvalidInput)
	}
	if input.PriceAmount != nil && !input.PriceAmount.GreaterThan(decimal.Zero) {
		return nil, fmt.Errorf("%w: price_amount must be positive", contract.ErrInvalidInput)
	}

	// Pre-read connection summary and site currency outside the transaction to avoid SQLite MaxOpenConns=1 deadlocks.
	initial, err := s.repo.GetSupplyRenewPlanByID(input.ID)
	if err != nil {
		return nil, err
	}
	if initial == nil {
		return nil, contract.ErrNotFound
	}
	var conn *contract.ConnectionSummary
	if s.providers != nil {
		loaded, connErr := s.providers.GetConnectionSummary(initial.ConnectionID)
		if connErr != nil {
			return nil, connErr
		}
		conn = loaded
	}
	siteCurrency := s.resolveSiteCurrency()
	now := s.now()

	var updated *contract.SupplyRenewPlan
	if err := s.repo.WithinTransaction(func(tx contract.Repository) error {
		if err := tx.LockConnectionForUpdate(initial.ConnectionID); err != nil {
			return err
		}
		plan, err := tx.GetSupplyRenewPlanByID(input.ID)
		if err != nil {
			return err
		}
		if plan == nil {
			return contract.ErrNotFound
		}

		if input.ProviderPlanID != nil {
			plan.ProviderPlanID = strings.TrimSpace(*input.ProviderPlanID)
		}
		if input.Name != nil {
			trimmedName := strings.TrimSpace(*input.Name)
			if trimmedName != "" {
				plan.Name = trimmedName
			}
		}
		if input.DurationDays != nil && *input.DurationDays != plan.DurationDays {
			dup, dupErr := tx.GetSupplyRenewPlanByKey(plan.ConnectionID, plan.SpecKey, *input.DurationDays)
			if dupErr != nil {
				return dupErr
			}
			if dup != nil && dup.ID != plan.ID {
				return fmt.Errorf("%w: renew plan already exists for duration %d", contract.ErrInvalidInput, *input.DurationDays)
			}
			plan.DurationDays = *input.DurationDays
		}
		if input.UpstreamPrice != nil {
			plan.UpstreamPrice = money.FromDecimal(input.UpstreamPrice.Round(roundScale))
		}
		if input.UpstreamCurrency != nil && strings.TrimSpace(*input.UpstreamCurrency) != "" {
			plan.UpstreamCurrency = strings.ToUpper(strings.TrimSpace(*input.UpstreamCurrency))
		}
		if input.Currency != nil && strings.TrimSpace(*input.Currency) != "" {
			plan.Currency = strings.ToUpper(strings.TrimSpace(*input.Currency))
		}
		if plan.Currency == "" {
			plan.Currency = siteCurrency
		}
		if input.AutoPricing != nil {
			plan.AutoPricing = *input.AutoPricing
		}
		if input.IsActive != nil {
			plan.IsActive = *input.IsActive
		}
		if input.SortOrder != nil {
			plan.SortOrder = *input.SortOrder
		}
		if input.PriceAmount != nil {
			plan.PriceAmount = money.FromDecimal(input.PriceAmount.Round(roundScale))
		} else if plan.AutoPricing && conn != nil && plan.UpstreamPrice.Decimal.GreaterThan(decimal.Zero) && (input.UpstreamPrice != nil || input.DurationDays != nil || (input.AutoPricing != nil && *input.AutoPricing)) {
			policy := staticippricing.ParseExtraConfig(conn.ExtraConfig)
			base30d, baseErr := resolveBase30dUpstreamPrice(tx, plan.ConnectionID, plan.SpecKey, plan.DurationDays, policy)
			if baseErr != nil {
				return baseErr
			}
			priced := staticippricing.CalculateRetailPrice(staticippricing.PriceInput{
				UpstreamPrice:        plan.UpstreamPrice.Decimal,
				Base30dUpstreamPrice: base30d,
				ExchangeRate:         conn.ExchangeRate,
				MarkupPercent:        conn.PriceMarkupPercent,
				RoundingMode:         conn.PriceRoundingMode,
				DurationDays:         plan.DurationDays,
				Policy:               policy,
			})
			if priced.FinalPrice.GreaterThan(decimal.Zero) {
				plan.PriceAmount = money.FromDecimal(priced.FinalPrice)
			}
		}
		if !plan.PriceAmount.Decimal.GreaterThan(decimal.Zero) {
			return fmt.Errorf("%w: price_amount must be positive", contract.ErrInvalidInput)
		}
		plan.UpdatedAt = now
		if err := tx.UpdateSupplyRenewPlan(plan); err != nil {
			return err
		}
		updated = plan
		return nil
	}); err != nil {
		return nil, err
	}

	views, err := s.enrichSupplyRenewPlanViews([]contract.SupplyRenewPlan{*updated})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

func (s *Service) enrichSupplyRenewPlanViews(plans []contract.SupplyRenewPlan) ([]contract.SupplyRenewPlanAdminView, error) {
	lines, err := s.repo.ListProductLines()
	if err != nil {
		return nil, err
	}
	lineByProductID := make(map[uint]domain.ProductLine, len(lines))
	lineByCode := make(map[string]domain.ProductLine, len(lines))
	for _, line := range lines {
		lineByProductID[line.LocalProductID] = line
		lineByCode[strings.ToLower(strings.TrimSpace(line.Code))] = line
	}

	connIDs := make([]uint, 0, len(plans))
	seenConn := make(map[uint]struct{}, len(plans))
	for _, p := range plans {
		if p.ConnectionID == 0 {
			continue
		}
		if _, ok := seenConn[p.ConnectionID]; !ok {
			seenConn[p.ConnectionID] = struct{}{}
			connIDs = append(connIDs, p.ConnectionID)
		}
	}

	connByID := make(map[uint]contract.ConnectionSummary)
	if s.providers != nil && len(connIDs) > 0 {
		loaded, connErr := s.providers.ListConnectionSummariesByIDs(connIDs)
		if connErr != nil {
			return nil, connErr
		}
		connByID = loaded
	}

	views := make([]contract.SupplyRenewPlanAdminView, 0, len(plans))
	for _, p := range plans {
		view := contract.SupplyRenewPlanAdminView{SupplyRenewPlan: p}
		var linePtr *domain.ProductLine
		if line, ok := lineByProductID[p.LocalProductID]; ok {
			lineCopy := line
			linePtr = &lineCopy
			view.ProductLineID = line.ID
			view.ProductLineCode = line.Code
		} else if idx := strings.IndexByte(p.SpecKey, ':'); idx > 0 {
			if line, ok := lineByCode[strings.ToLower(strings.TrimSpace(p.SpecKey[:idx]))]; ok {
				lineCopy := line
				linePtr = &lineCopy
				view.ProductLineID = line.ID
				view.ProductLineCode = line.Code
			}
		}
		view.SpecDisplay, _ = buildSpecDisplay(s.geo, linePtr, nil, nil, p.SpecKey)
		if conn, ok := connByID[p.ConnectionID]; ok {
			view.ConnectionName = conn.Name
			view.ProviderName = conn.Protocol
		}
		views = append(views, view)
	}
	return views, nil
}

func resolveBase30dUpstreamPrice(
	repo contract.Repository,
	connectionID uint,
	specKey string,
	durationDays int,
	policy staticippricing.Policy,
) (decimal.Decimal, error) {
	if durationDays == 30 {
		return decimal.Zero, nil
	}
	if _, hasDiscount := policy.DurationDiscount(durationDays); !hasDiscount {
		return decimal.Zero, nil
	}
	basePlan, err := repo.GetSupplyRenewPlanByKey(connectionID, specKey, 30)
	if err != nil {
		return decimal.Zero, err
	}
	if basePlan != nil && basePlan.UpstreamPrice.Decimal.GreaterThan(decimal.Zero) {
		return basePlan.UpstreamPrice.Decimal, nil
	}
	return decimal.Zero, nil
}

// ConvertCostPrice converts upstream price into local currency cost without markup.
func ConvertCostPrice(upstreamPrice, exchangeRate decimal.Decimal) decimal.Decimal {
	return staticippricing.ConvertCostPrice(upstreamPrice, exchangeRate)
}

// CalculateLocalPrice converts upstream price by exchange rate, then applies markup percent and rounding mode.
func CalculateLocalPrice(upstreamPrice, exchangeRate, markupPercent decimal.Decimal, roundingMode string) decimal.Decimal {
	return staticippricing.CalculateLocalPrice(upstreamPrice, exchangeRate, markupPercent, roundingMode)
}

func cloneJSONMap(src jsonmap.JSON) jsonmap.JSON {
	if len(src) == 0 {
		return jsonmap.JSON{}
	}
	dst := make(jsonmap.JSON, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}

func readJSONString(m jsonmap.JSON, keys ...string) string {
	for _, key := range keys {
		raw, ok := m[key]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				return s
			}
		case float64:
			return strconv.FormatInt(int64(v), 10)
		case int:
			return strconv.Itoa(v)
		case int64:
			return strconv.FormatInt(v, 10)
		}
	}
	return ""
}

func readJSONInt(m jsonmap.JSON, keys ...string) (int, bool) {
	for _, key := range keys {
		raw, ok := m[key]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case int:
			return v, true
		case int64:
			return int(v), true
		case float64:
			return int(v), true
		case string:
			if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				return parsed, true
			}
		}
	}
	return 0, false
}
