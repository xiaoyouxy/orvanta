package application

import (
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

func buildSpecDisplay(
	geo *domain.GeoCatalog,
	line *domain.ProductLine,
	sku *productdomain.ProductSKU,
	providerSpec jsonmap.JSON,
	specKey string,
) (contract.SpecDisplay, int) {
	if geo == nil {
		geo = domain.DefaultGeoCatalog()
	}

	var display contract.SpecDisplay
	if line != nil && len(line.NameJSON) > 0 {
		display.ProductLineName = cloneJSONMap(line.NameJSON)
	}

	var (
		rawCountry          string
		rawCity             string
		bandwidthMbps       int
		durationDays        int
		fallbackCountryName string
		fallbackCityName    string
	)

	if sku != nil {
		rawCountry = readJSONString(sku.SpecValuesJSON, "country_code")
		rawCity = readJSONString(sku.SpecValuesJSON, "city_code")
		if bw, ok := readJSONInt(sku.SpecValuesJSON, "bandwidth_mbps"); ok && bw > 0 {
			bandwidthMbps = bw
		}
		if d, ok := readJSONInt(sku.SpecValuesJSON, "duration_days"); ok && d > 0 {
			durationDays = d
		}
		fallbackCountryName = readJSONString(sku.SpecValuesJSON, "country_name")
		fallbackCityName = readJSONString(sku.SpecValuesJSON, "city_name")
	}

	if parsed := domain.ParseSpecKey(specKey); parsed.Valid {
		if rawCountry == "" {
			rawCountry = parsed.CountryCode
		}
		if rawCity == "" {
			rawCity = parsed.CityCode
		}
		if bandwidthMbps <= 0 && parsed.BandwidthMbps > 0 {
			bandwidthMbps = parsed.BandwidthMbps
		}
	}

	if len(providerSpec) > 0 {
		if rawCountry == "" {
			rawCountry = readJSONString(providerSpec, "country_code")
		}
		if rawCity == "" {
			rawCity = readJSONString(providerSpec, "city_code")
		}
		if bandwidthMbps <= 0 {
			if bw, ok := readJSONInt(providerSpec, "bandwidth_mbps", "mbps"); ok && bw > 0 {
				bandwidthMbps = bw
			}
		}
		if durationDays <= 0 {
			if d, ok := readJSONInt(providerSpec, "duration_days"); ok && d > 0 {
				durationDays = d
			}
		}
		if fallbackCountryName == "" {
			fallbackCountryName = readJSONString(providerSpec, "country_name")
		}
		if fallbackCityName == "" {
			fallbackCityName = readJSONString(providerSpec, "city_name")
		}
	}

	if sku != nil && (rawCountry == "" || rawCity == "" || bandwidthMbps <= 0 || durationDays <= 0) {
		if skuCountry, skuCity, skuBW, skuDays, ok := domain.ParseSKUCode(sku.SKUCode); ok {
			if rawCountry == "" {
				rawCountry = skuCountry
			}
			if rawCity == "" {
				rawCity = skuCity
			}
			if bandwidthMbps <= 0 && skuBW > 0 {
				bandwidthMbps = skuBW
			}
			if durationDays <= 0 && skuDays > 0 {
				durationDays = skuDays
			}
		}
	}

	countryCode := geo.NormalizeCountryCode(rawCountry, fallbackCountryName)
	if countryCode != "" {
		display.CountryCode = countryCode
		_, countryName, _ := geo.ResolveCountryMeta(countryCode, fallbackCountryName)
		display.CountryName = countryName

		if rawCity != "" || fallbackCityName != "" {
			cityCode := geo.NormalizeCityCode(countryCode, rawCity, fallbackCityName)
			display.CityCode = cityCode
			cityName, _ := geo.ResolveCityMeta(countryCode, cityCode, fallbackCityName)
			display.CityName = cityName
		}
	}

	if bandwidthMbps > 0 {
		display.BandwidthMbps = bandwidthMbps
	}

	return display, durationDays
}

func buildCatalogCountryOptions(geo *domain.GeoCatalog) []contract.CatalogCountryOption {
	if geo == nil {
		geo = domain.DefaultGeoCatalog()
	}
	countries := geo.Countries()
	options := make([]contract.CatalogCountryOption, 0, len(countries))
	for _, c := range countries {
		cities := make([]contract.CatalogCityOption, 0, len(c.Cities))
		for _, city := range c.Cities {
			cities = append(cities, contract.CatalogCityOption{
				Code: city.Code,
				Name: cloneJSONMap(city.Name),
			})
		}
		options = append(options, contract.CatalogCountryOption{
			Code:       c.Code,
			RegionCode: c.RegionCode,
			Name:       cloneJSONMap(c.Name),
			Cities:     cities,
		})
	}
	return options
}
