package application

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/dujiao-next/internal/constants"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

var (
	productLineCodePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	maxAffiliateRate       = decimal.NewFromInt(100)
)

func normalizeProductLineAffiliateRate(rate *money.Amount) (*money.Amount, error) {
	if rate == nil {
		return nil, nil
	}
	if rate.Decimal.LessThan(decimal.Zero) || rate.Decimal.GreaterThan(maxAffiliateRate) {
		return nil, fmt.Errorf("%w: affiliate_rate_percent must be between 0 and 100", contract.ErrInvalidInput)
	}
	normalized := money.FromDecimal(rate.Decimal)
	return &normalized, nil
}

// ListProductLines returns all configured static IP product lines.
func (s *Service) ListProductLines() ([]contract.ProductLineAdminView, error) {
	lines, err := s.repo.ListProductLineAdminViews()
	if err != nil {
		return nil, err
	}
	if lines == nil {
		return []contract.ProductLineAdminView{}, nil
	}
	return lines, nil
}

// GetProductLine returns a single product line by ID.
func (s *Service) GetProductLine(id uint) (*contract.ProductLineAdminView, error) {
	if id == 0 {
		return nil, contract.ErrInvalidInput
	}
	line, err := s.repo.GetProductLineAdminViewByID(id)
	if err != nil {
		return nil, err
	}
	if line == nil {
		return nil, contract.ErrNotFound
	}
	return line, nil
}

// CreateProductLine creates a product line and its paired dedicated_only hidden Product atomically.
func (s *Service) CreateProductLine(input contract.CreateProductLineInput) (*contract.ProductLineAdminView, error) {
	code := strings.ToLower(strings.TrimSpace(input.Code))
	if !productLineCodePattern.MatchString(code) {
		return nil, fmt.Errorf("%w: invalid product line code", contract.ErrInvalidInput)
	}
	category := domain.NormalizeProxyCategory(input.ProxyCategory)
	if category == "" {
		return nil, fmt.Errorf("%w: invalid proxy_category", contract.ErrInvalidInput)
	}
	if len(input.Name) == 0 {
		return nil, fmt.Errorf("%w: name is required", contract.ErrInvalidInput)
	}
	status := strings.ToLower(strings.TrimSpace(input.Status))
	if status == "" {
		status = domain.ProductLineStatusActive
	}
	if !domain.IsValidProductLineStatus(status) {
		return nil, fmt.Errorf("%w: invalid status", contract.ErrInvalidInput)
	}

	var affiliateRate *money.Amount
	if input.AffiliateRatePercentSet {
		var rateErr error
		affiliateRate, rateErr = normalizeProductLineAffiliateRate(input.AffiliateRatePercent)
		if rateErr != nil {
			return nil, rateErr
		}
	}

	existing, err := s.repo.GetProductLineByCode(code)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, contract.ErrProductLineCodeExists
	}

	capability := input.CapabilityContract
	if capability == nil {
		capability = jsonmap.JSON{}
	}
	description := input.Description
	if description == nil {
		description = jsonmap.JSON{}
	}

	var created *domain.ProductLine
	err = s.repo.WithinTransaction(func(tx contract.Repository) error {
		product := &productdomain.Product{
			CategoryID:           input.CategoryID,
			Slug:                 "static-ip-line-" + code,
			TitleJSON:            cloneJSONMap(input.Name),
			DescriptionJSON:      cloneJSONMap(description),
			PurchaseType:         constants.ProductPurchaseMember,
			FulfillmentType:      constants.FulfillmentTypeUpstream,
			CatalogVisibility:    constants.ProductCatalogVisibilityDedicatedOnly,
			StockDisplayMode:     constants.ProductStockDisplayStatus,
			ManualStockTotal:     constants.ManualStockUnlimited,
			AffiliateRatePercent: affiliateRate,
			IsActive:             status == domain.ProductLineStatusActive,
			SortOrder:            input.SortOrder,
		}
		if err := tx.CreateDedicatedProduct(product); err != nil {
			return err
		}
		line := &domain.ProductLine{
			Code:               code,
			LocalProductID:     product.ID,
			ProxyCategory:      category,
			NameJSON:           cloneJSONMap(input.Name),
			DescriptionJSON:    cloneJSONMap(description),
			CapabilityContract: cloneJSONMap(capability),
			Status:             status,
			SortOrder:          input.SortOrder,
		}
		if err := tx.CreateProductLine(line); err != nil {
			return err
		}
		created = line
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &contract.ProductLineAdminView{
		ProductLine:          *created,
		AffiliateRatePercent: affiliateRate,
	}, nil
}

// UpdateProductLine updates product line metadata and synchronizes its paired hidden Product.
func (s *Service) UpdateProductLine(input contract.UpdateProductLineInput) (*contract.ProductLineAdminView, error) {
	if input.ID == 0 {
		return nil, contract.ErrInvalidInput
	}
	var affiliateRate *money.Amount
	if input.AffiliateRatePercentSet {
		var rateErr error
		affiliateRate, rateErr = normalizeProductLineAffiliateRate(input.AffiliateRatePercent)
		if rateErr != nil {
			return nil, rateErr
		}
	}

	view, err := s.repo.GetProductLineAdminViewByID(input.ID)
	if err != nil {
		return nil, err
	}
	if view == nil {
		return nil, contract.ErrNotFound
	}
	line := view.ProductLine

	if input.ProxyCategory != nil {
		category := domain.NormalizeProxyCategory(*input.ProxyCategory)
		if category == "" {
			return nil, fmt.Errorf("%w: invalid proxy_category", contract.ErrInvalidInput)
		}
		line.ProxyCategory = category
	}
	if input.Name != nil {
		if len(input.Name) == 0 {
			return nil, fmt.Errorf("%w: name cannot be empty", contract.ErrInvalidInput)
		}
		line.NameJSON = cloneJSONMap(input.Name)
	}
	if input.Description != nil {
		line.DescriptionJSON = cloneJSONMap(input.Description)
	}
	if input.CapabilityContract != nil {
		line.CapabilityContract = cloneJSONMap(input.CapabilityContract)
	}
	if input.Status != nil {
		status := strings.ToLower(strings.TrimSpace(*input.Status))
		if !domain.IsValidProductLineStatus(status) {
			return nil, fmt.Errorf("%w: invalid status", contract.ErrInvalidInput)
		}
		line.Status = status
	}
	if input.SortOrder != nil {
		line.SortOrder = *input.SortOrder
	}

	err = s.repo.WithinTransaction(func(tx contract.Repository) error {
		if err := tx.UpdateProductLine(&line); err != nil {
			return err
		}
		return tx.UpdateDedicatedProduct(
			line.LocalProductID,
			line.NameJSON,
			line.DescriptionJSON,
			line.Status == domain.ProductLineStatusActive,
			input.AffiliateRatePercentSet,
			affiliateRate,
		)
	})
	if err != nil {
		return nil, err
	}
	resultRate := view.AffiliateRatePercent
	if input.AffiliateRatePercentSet {
		resultRate = affiliateRate
	}
	return &contract.ProductLineAdminView{
		ProductLine:          line,
		AffiliateRatePercent: resultRate,
	}, nil
}

// GetHotCountries loads the ordered hot country ISO-3166 codes from site settings.
func (s *Service) GetHotCountries() ([]string, error) {
	if s.settings == nil {
		return []string{}, nil
	}
	raw, found, err := s.settings.GetByKey(domain.SettingKeyHotCountries)
	if err != nil {
		return nil, err
	}
	if !found || len(raw) == 0 {
		return []string{}, nil
	}
	return extractCountryCodes(raw["countries"], s.geo), nil
}

// SaveHotCountries validates, normalizes, and persists the ordered hot country codes in site settings.
func (s *Service) SaveHotCountries(countries []string) ([]string, error) {
	if s.settings == nil {
		return nil, fmt.Errorf("%w: settings store unavailable", contract.ErrInvalidInput)
	}
	normalized := make([]string, 0, len(countries))
	seen := make(map[string]struct{}, len(countries))
	for _, rawCode := range countries {
		code := s.geo.NormalizeCountryCode(rawCode, "")
		if code == "" {
			continue
		}
		if _, exists := seen[code]; exists {
			continue
		}
		seen[code] = struct{}{}
		normalized = append(normalized, code)
	}
	payload := jsonmap.JSON{
		"countries": normalized,
	}
	if _, err := s.settings.Upsert(domain.SettingKeyHotCountries, payload); err != nil {
		return nil, err
	}
	return normalized, nil
}

func extractCountryCodes(raw any, geo *domain.GeoCatalog) []string {
	if raw == nil {
		return []string{}
	}
	out := make([]string, 0)
	seen := make(map[string]struct{})
	appendCode := func(val string) {
		code := geo.NormalizeCountryCode(val, "")
		if code == "" {
			return
		}
		if _, ok := seen[code]; ok {
			return
		}
		seen[code] = struct{}{}
		out = append(out, code)
	}
	switch typed := raw.(type) {
	case []string:
		for _, item := range typed {
			appendCode(item)
		}
	case []any:
		for _, item := range typed {
			if str, ok := item.(string); ok {
				appendCode(str)
			}
		}
	}
	return out
}
