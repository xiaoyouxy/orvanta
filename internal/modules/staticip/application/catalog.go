package application

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/shared/geodisplay"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/shopspring/decimal"
)

var importPricePattern = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,2})?$`)

func (s *Service) ListCatalogPackages(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyPackage, error) {
	if connectionID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	return s.providerGateway.ListStaticPackages(ctx, connectionID, strings.TrimSpace(proxyType))
}

func (s *Service) ListCatalogProducts(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyProduct, error) {
	if connectionID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	return s.providerGateway.ListStaticProducts(ctx, connectionID, strings.TrimSpace(proxyType))
}

func (s *Service) ListCatalogAreas(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyAreaNode, error) {
	if connectionID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	return s.providerGateway.ListStaticAreas(ctx, connectionID, strings.TrimSpace(proxyType))
}

func (s *Service) importCatalog(ctx context.Context, connectionID uint) (*staticipcontract.ConnectionSummary, []staticipcontract.ImportOffer, error) {
	if connectionID == 0 {
		return nil, nil, staticipcontract.ErrInvalidInput
	}
	provider, ok := s.providerGateway.(staticipcontract.ImportCatalogProvider)
	if !ok {
		return nil, nil, staticipcontract.ErrConnectionUnsupported
	}
	connection, err := s.providerGateway.EnsureStaticProxyConnection(connectionID)
	if err != nil {
		return nil, nil, err
	}
	if connection.Status != constants.ConnectionStatusActive || !connection.AllowNewPurchase {
		return nil, nil, staticipcontract.ErrImportConnection
	}
	if s.currencyProvider != nil {
		currency, err := s.currencyProvider.GetSiteCurrency(constants.SiteCurrencyDefault)
		if err != nil {
			return nil, nil, err
		}
		if currency != constants.SiteCurrencyDefault {
			return nil, nil, staticipcontract.ErrImportCurrency
		}
	}
	rows, err := provider.ListImportSpecs(ctx, connectionID)
	if err != nil {
		return nil, nil, err
	}
	offers := make([]staticipcontract.ImportOffer, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		product, pkg := row.Product, row.Package
		spec := (domain.Spec{
			ProxyType: product.ProxyType, AreaCode: product.AreaCode, AreaName: product.AreaName,
			CountryCode: product.CountryCode, CountryName: product.CountryName, CityCode: product.CityCode, CityName: product.CityName,
			UpstreamProductID: product.ID, Protocol: product.Protocol, SetmealID: pkg.ID, DurationDays: pkg.DurationDays,
			NativeType: row.NativeType, Mbps: row.Mbps,
		}).Normalize()
		if spec.AreaCode == "" || spec.CountryCode == "" || spec.CityCode == "" || spec.SetmealID == "" || spec.DurationDays <= 0 || len(domain.BuildSpecKey(spec)) > 128 {
			continue
		}
		id := domain.ImportOfferID(spec)
		if seen[id] {
			continue
		}
		seen[id] = true
		name := strings.TrimSpace(product.Name)
		if name == "" {
			name = geodisplay.FormatRegion(spec.CountryCode, spec.CountryName, spec.CityCode, spec.CityName, geodisplay.LocaleEnUS)
		}
		quote := ""
		if price, parseErr := decimal.NewFromString(product.Price); parseErr == nil && price.IsPositive() {
			quote = price.String()
		}
		offers = append(offers, staticipcontract.ImportOffer{ID: id, Spec: spec, Name: name, Quote: quote, QuoteCurrency: product.Currency, QuoteBasis: row.QuoteBasis})
	}
	return connection, offers, nil
}

func (s *Service) ListImportOffers(ctx context.Context, connectionID uint) ([]staticipcontract.ImportOffer, error) {
	_, offers, err := s.importCatalog(ctx, connectionID)
	if err != nil {
		return nil, err
	}
	bindings, err := s.bindings.ListImportBindings(connectionID)
	if err != nil {
		return nil, err
	}
	imported := make(map[string]bool, len(bindings))
	for _, spec := range bindings {
		imported[domain.ImportOfferID(spec)] = true
	}
	codes := make([]string, 0, len(offers))
	for _, offer := range offers {
		if !imported[offer.ID] {
			codes = append(codes, importCandidateCodes(offer.Spec)...)
		}
	}
	candidates, err := s.bindings.ListImportCandidates(codes)
	if err != nil {
		return nil, err
	}
	byCode := make(map[string][]staticipcontract.ImportCandidate)
	for _, candidate := range candidates {
		code := strings.ToUpper(candidate.SKUCode)
		byCode[code] = append(byCode[code], candidate)
	}
	for index := range offers {
		offer := &offers[index]
		offer.Imported = imported[offer.ID]
		if offer.Imported {
			continue
		}
		var matches []staticipcontract.ImportCandidate
		for _, code := range importCandidateCodes(offer.Spec) {
			matches = append(matches, byCode[code]...)
		}
		if len(matches) == 1 {
			offer.Existing = &matches[0]
		}
	}
	return offers, nil
}

func (s *Service) ImportOffers(ctx context.Context, req staticipcontract.ImportRequest) ([]staticipcontract.ImportResult, error) {
	if len(req.Items) == 0 || len(req.Items) > 50 {
		return nil, staticipcontract.ErrInvalidInput
	}
	connection, offers, err := s.importCatalog(ctx, req.ConnectionID)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]staticipcontract.ImportOffer, len(offers))
	for _, offer := range offers {
		byID[offer.ID] = offer
	}
	results := make([]staticipcontract.ImportResult, 0, len(req.Items))
	for _, item := range req.Items {
		if ctx.Err() != nil {
			return results, ctx.Err()
		}
		offer, exists := byID[item.OfferID]
		result := staticipcontract.ImportResult{OfferID: item.OfferID, Status: "failed"}
		switch {
		case !exists:
			result.ErrorKey = "error.static_ip_import_offer_changed"
		case !item.Price.IsPositive() || !importPricePattern.MatchString(item.Price.String()):
			result.ErrorKey = "error.static_ip_import_price"
		case (item.LocalProductID == 0) != (item.LocalSKUID == 0):
			result.ErrorKey = "error.static_ip_import_target"
		default:
			spec := offer.Spec.ToJSONMap()
			spec["import_price_mode"] = "fixed"
			binding := staticipcontract.SaveBindingCommand{
				ConnectionID: req.ConnectionID, LocalProductID: item.LocalProductID, LocalSKUID: item.LocalSKUID,
				SpecKey: domain.BuildSpecKey(offer.Spec), UpstreamSpec: spec,
				UpdateSKUPrice: true, LocalPriceAmount: money.FromDecimal(item.Price),
			}
			if quote, parseErr := decimal.NewFromString(offer.Quote); offer.QuoteBasis == "package" && parseErr == nil && quote.IsPositive() {
				binding.UpstreamPrice = money.FromDecimal(quote)
				binding.UpdateSKUCost = true
				binding.LocalCostAmount = money.FromDecimal(ConvertCostPrice(quote, connection.ExchangeRate))
			}
			persisted, storeErr := s.bindings.ImportOffer(staticipcontract.ImportCommand{
				Binding: binding, OfferID: offer.ID, CategoryID: req.CategoryID, Publish: req.Publish, Title: importOfferTitle(offer.Spec),
			})
			switch {
			case storeErr == nil:
				result = persisted
			case errors.Is(storeErr, staticipcontract.ErrImportCategoryInvalid):
				result.ErrorKey = "error.product_category_invalid"
			case errors.Is(storeErr, staticipcontract.ErrImportTargetUnavailable):
				result.ErrorKey = "error.static_ip_import_target"
			case errors.Is(storeErr, staticipcontract.ErrImportConnection):
				result.ErrorKey = "error.static_ip_import_connection"
			default:
				logger.Warnw("static_ip_import_failed", "connection_id", req.ConnectionID, "offer_id", offer.ID, "error", storeErr)
				result.ErrorKey = "error.static_ip_import_save"
			}
		}
		results = append(results, result)
	}
	return results, nil
}

func importOfferTitle(spec domain.Spec) jsonmap.JSON {
	return jsonmap.JSON{
		"zh-CN": fmt.Sprintf("%s 静态 IP（%d 天）", geodisplay.FormatRegion(spec.CountryCode, spec.CountryName, spec.CityCode, spec.CityName, geodisplay.LocaleZhCN), spec.DurationDays),
		"zh-TW": fmt.Sprintf("%s 靜態 IP（%d 天）", geodisplay.FormatRegion(spec.CountryCode, spec.CountryName, spec.CityCode, spec.CityName, geodisplay.LocaleZhTW), spec.DurationDays),
		"en-US": fmt.Sprintf("%s Static IP (%d days)", geodisplay.FormatRegion(spec.CountryCode, spec.CountryName, spec.CityCode, spec.CityName, geodisplay.LocaleEnUS), spec.DurationDays),
	}
}

func importCandidateCodes(spec domain.Spec) []string {
	if !strings.EqualFold(spec.ProxyType, "staticResidential") {
		return nil
	}
	city := strings.ToUpper(strings.TrimSpace(spec.CityCode))
	if strings.EqualFold(spec.CountryCode, "US") && (city == "LAX" || strings.EqualFold(spec.CityName, "Los Angeles") || strings.Contains(spec.CityName, "洛杉")) {
		if city != "LA" {
			return []string{fmt.Sprintf("US-LA-ISP-%dD", spec.DurationDays), fmt.Sprintf("US-%s-ISP-%dD", city, spec.DurationDays)}
		}
	}
	country := strings.ToUpper(spec.CountryCode)
	if city == "" || country == "" || strings.ContainsFunc(city+country, func(char rune) bool {
		return char > unicode.MaxASCII || (!unicode.IsLetter(char) && !unicode.IsDigit(char))
	}) {
		return nil
	}
	return []string{fmt.Sprintf("%s-%s-ISP-%dD", country, city, spec.DurationDays)}
}
