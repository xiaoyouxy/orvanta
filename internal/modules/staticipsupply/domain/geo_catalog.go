package domain

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
	"unicode"

	"github.com/dujiao-next/internal/shared/geodisplay"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

//go:embed geo_catalog.json
var embeddedGeoCatalogJSON []byte

// RegionInfo describes a standard geographic region entry.
type RegionInfo struct {
	Code      string       `json:"code"`
	SortOrder int          `json:"sort_order"`
	Name      jsonmap.JSON `json:"name"`
}

// CityInfo describes a standard city entry within a country.
type CityInfo struct {
	Code      string       `json:"code"`
	SortOrder int          `json:"sort_order"`
	Aliases   []string     `json:"aliases,omitempty"`
	Name      jsonmap.JSON `json:"name"`
}

// CountryInfo describes an ISO-3166 country entry and its standard cities.
type CountryInfo struct {
	Code       string       `json:"code"`
	RegionCode string       `json:"region_code"`
	SortOrder  int          `json:"sort_order"`
	Aliases    []string     `json:"aliases,omitempty"`
	Name       jsonmap.JSON `json:"name"`
	Cities     []CityInfo   `json:"cities"`
}

type rawGeoCatalog struct {
	Regions           []RegionInfo  `json:"regions"`
	DefaultRandomCity CityInfo      `json:"default_random_city"`
	Countries         []CountryInfo `json:"countries"`
}

// GeoCatalog provides indexed, read-only lookups over the embedded standard geographic catalog.
type GeoCatalog struct {
	regions           []RegionInfo
	regionByCode      map[string]RegionInfo
	countries         []CountryInfo
	countryByCode     map[string]CountryInfo
	countryAlias      map[string]string
	cityByCountryCode map[string]map[string]CityInfo
	cityAlias         map[string]map[string]string
	defaultRandomCity CityInfo
}

var (
	defaultGeoOnce    sync.Once
	defaultGeoCatalog *GeoCatalog
)

// DefaultGeoCatalog returns the singleton embedded geographic catalog.
func DefaultGeoCatalog() *GeoCatalog {
	defaultGeoOnce.Do(func() {
		var raw rawGeoCatalog
		if err := json.Unmarshal(embeddedGeoCatalogJSON, &raw); err != nil {
			panic("staticipsupply: invalid embedded geo_catalog.json: " + err.Error())
		}
		cat := &GeoCatalog{
			regions:           raw.Regions,
			regionByCode:      make(map[string]RegionInfo, len(raw.Regions)),
			countries:         raw.Countries,
			countryByCode:     make(map[string]CountryInfo, len(raw.Countries)),
			countryAlias:      make(map[string]string, len(raw.Countries)*2),
			cityByCountryCode: make(map[string]map[string]CityInfo, len(raw.Countries)),
			cityAlias:         make(map[string]map[string]string, len(raw.Countries)),
			defaultRandomCity: raw.DefaultRandomCity,
		}
		for _, r := range raw.Regions {
			code := strings.ToUpper(strings.TrimSpace(r.Code))
			r.Code = code
			cat.regionByCode[code] = r
		}
		for _, c := range raw.Countries {
			cCode := strings.ToUpper(strings.TrimSpace(c.Code))
			c.Code = cCode
			c.RegionCode = strings.ToUpper(strings.TrimSpace(c.RegionCode))
			cat.countryByCode[cCode] = c
			cat.countryAlias[normalizeGeoToken(cCode)] = cCode
			for _, alias := range c.Aliases {
				if tok := normalizeGeoToken(alias); tok != "" {
					cat.countryAlias[tok] = cCode
				}
			}
			for _, v := range c.Name {
				if nameStr, ok := v.(string); ok {
					if tok := normalizeGeoToken(nameStr); tok != "" {
						cat.countryAlias[tok] = cCode
					}
				}
			}
			cityMap := make(map[string]CityInfo, len(c.Cities))
			aliasMap := make(map[string]string, len(c.Cities)*3)
			for _, city := range c.Cities {
				cityCode := strings.ToUpper(strings.TrimSpace(city.Code))
				city.Code = cityCode
				cityMap[cityCode] = city
				aliasMap[normalizeGeoToken(cityCode)] = cityCode
				for _, alias := range city.Aliases {
					if tok := normalizeGeoToken(alias); tok != "" {
						aliasMap[tok] = cityCode
					}
				}
				for _, v := range city.Name {
					if nameStr, ok := v.(string); ok {
						if tok := normalizeGeoToken(nameStr); tok != "" {
							aliasMap[tok] = cityCode
						}
					}
				}
			}
			cat.cityByCountryCode[cCode] = cityMap
			cat.cityAlias[cCode] = aliasMap
		}
		defaultGeoCatalog = cat
	})
	return defaultGeoCatalog
}

// Regions returns a copy of all standard regions ordered by sort order.
func (g *GeoCatalog) Regions() []RegionInfo {
	out := make([]RegionInfo, len(g.regions))
	copy(out, g.regions)
	return out
}

// Countries returns a defensive copy of all standard countries ordered by sort order.
func (g *GeoCatalog) Countries() []CountryInfo {
	if g == nil {
		return []CountryInfo{}
	}
	out := make([]CountryInfo, 0, len(g.countries))
	for _, c := range g.countries {
		copied := CountryInfo{
			Code:       strings.ToUpper(strings.TrimSpace(c.Code)),
			RegionCode: strings.ToUpper(strings.TrimSpace(c.RegionCode)),
			SortOrder:  c.SortOrder,
			Name:       cloneJSONMap(c.Name),
			Cities:     make([]CityInfo, 0, len(c.Cities)),
		}
		if len(c.Aliases) > 0 {
			copied.Aliases = make([]string, len(c.Aliases))
			copy(copied.Aliases, c.Aliases)
		}
		for _, city := range c.Cities {
			cityCopy := CityInfo{
				Code:      strings.ToUpper(strings.TrimSpace(city.Code)),
				SortOrder: city.SortOrder,
				Name:      cloneJSONMap(city.Name),
			}
			if len(city.Aliases) > 0 {
				cityCopy.Aliases = make([]string, len(city.Aliases))
				copy(cityCopy.Aliases, city.Aliases)
			}
			copied.Cities = append(copied.Cities, cityCopy)
		}
		out = append(out, copied)
	}
	return out
}

// LookupCountryCode resolves an exact country code, alias, or localized name to its canonical ISO-3166 alpha-2 code.
func (g *GeoCatalog) LookupCountryCode(raw string) (string, bool) {
	if g == nil {
		return "", false
	}
	tok := normalizeGeoToken(raw)
	if tok == "" {
		return "", false
	}
	canonical, ok := g.countryAlias[tok]
	return canonical, ok
}

// Region looks up a region by canonical code.
func (g *GeoCatalog) Region(code string) (RegionInfo, bool) {
	r, ok := g.regionByCode[strings.ToUpper(strings.TrimSpace(code))]
	return r, ok
}

// Country looks up a country by canonical ISO-3166 code.
func (g *GeoCatalog) Country(code string) (CountryInfo, bool) {
	c, ok := g.countryByCode[strings.ToUpper(strings.TrimSpace(code))]
	return c, ok
}

// City looks up a city within a country, falling back to the standard RANDOM city definition.
func (g *GeoCatalog) City(countryCode, cityCode string) (CityInfo, bool) {
	cCode := strings.ToUpper(strings.TrimSpace(countryCode))
	cityUpper := strings.ToUpper(strings.TrimSpace(cityCode))
	if m, ok := g.cityByCountryCode[cCode]; ok {
		if city, found := m[cityUpper]; found {
			return city, true
		}
	}
	if cityUpper == CityCodeRandom {
		return g.defaultRandomCity, true
	}
	return CityInfo{}, false
}

// NormalizeCountryCode resolves raw provider country codes or names to canonical ISO-3166 alpha-2 codes.
func (g *GeoCatalog) NormalizeCountryCode(rawCode, rawName string) string {
	for _, candidate := range []string{rawCode, rawName} {
		tok := normalizeGeoToken(candidate)
		if tok == "" {
			continue
		}
		if canonical, ok := g.countryAlias[tok]; ok {
			return canonical
		}
	}
	fallback := sanitizeCodeToken(rawCode)
	if fallback != "" {
		return fallback
	}
	return sanitizeCodeToken(rawName)
}

// NormalizeCityCode resolves raw provider city codes or names to standard city codes, defaulting to RANDOM.
func (g *GeoCatalog) NormalizeCityCode(countryCode, rawCityCode, rawCityName string) string {
	cCode := g.NormalizeCountryCode(countryCode, "")
	if aliases, ok := g.cityAlias[cCode]; ok {
		for _, candidate := range []string{rawCityCode, rawCityName} {
			tok := normalizeGeoToken(candidate)
			if tok == "" {
				continue
			}
			if canonical, found := aliases[tok]; found {
				return canonical
			}
		}
	}
	if strings.TrimSpace(rawCityCode) == "" && strings.TrimSpace(rawCityName) == "" {
		return CityCodeRandom
	}
	if tok := sanitizeCodeToken(rawCityCode); tok != "" {
		return tok
	}
	if tok := sanitizeCodeToken(rawCityName); tok != "" {
		return tok
	}
	return CityCodeRandom
}

// HasKnownCountryName reports whether a country code has a canonical localized name in the catalog or ISO table.
func (g *GeoCatalog) HasKnownCountryName(countryCode string) bool {
	cCode := strings.ToUpper(strings.TrimSpace(countryCode))
	if _, ok := g.countryByCode[cCode]; ok {
		return true
	}
	_, ok := geodisplay.LookupCountry(cCode)
	return ok
}

// ResolveCountryMeta returns region code, localized names, and sort order for a country code.
func (g *GeoCatalog) ResolveCountryMeta(countryCode string, fallbackName ...string) (regionCode string, name jsonmap.JSON, sortOrder int) {
	cCode := strings.ToUpper(strings.TrimSpace(countryCode))
	if info, ok := g.countryByCode[cCode]; ok {
		return info.RegionCode, cloneJSONMap(info.Name), info.SortOrder
	}
	if localized, ok := geodisplay.LookupCountry(cCode); ok {
		resolved := make(jsonmap.JSON, len(localized))
		for k, v := range localized {
			resolved[k] = v
		}
		return "OTHER", resolved, 999
	}
	label := ""
	for _, candidate := range fallbackName {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			label = trimmed
			break
		}
	}
	if label == "" {
		label = cCode
	}
	return "OTHER", fallbackLocalizedName(label), 999
}

// ResolveCityMeta returns localized names and sort order for a city code within a country.
func (g *GeoCatalog) ResolveCityMeta(countryCode, cityCode, fallbackName string) (name jsonmap.JSON, sortOrder int) {
	if info, ok := g.City(countryCode, cityCode); ok {
		return cloneJSONMap(info.Name), info.SortOrder
	}
	label := strings.TrimSpace(fallbackName)
	if label == "" {
		label = strings.ToUpper(strings.TrimSpace(cityCode))
	}
	return fallbackLocalizedName(label), 999
}

func normalizeGeoToken(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		if unicode.IsSpace(r) || r == '-' || r == '_' {
			continue
		}
		b.WriteRune(unicode.ToUpper(r))
	}
	return b.String()
}

func sanitizeCodeToken(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range trimmed {
		if r <= unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	return b.String()
}

func fallbackLocalizedName(label string) jsonmap.JSON {
	return jsonmap.JSON{
		"zh-CN": label,
		"zh-TW": label,
		"en-US": label,
	}
}

func cloneJSONMap(src jsonmap.JSON) jsonmap.JSON {
	if src == nil {
		return jsonmap.JSON{}
	}
	dst := make(jsonmap.JSON, len(src))
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
