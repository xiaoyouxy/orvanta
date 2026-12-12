package geodisplay

import (
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed countries.json
var countriesJSON []byte

const (
	LocaleZhCN = "zh-CN"
	LocaleZhTW = "zh-TW"
	LocaleEnUS = "en-US"
)

var countryAliasToCode = map[string]string{
	"UK": "GB",
}

var extraCountryNameAliases = map[string][]string{
	"US": {"USA", "UNITED STATES OF AMERICA"},
	"GB": {"UK", "GBR", "GREAT BRITAIN"},
	"KR": {"KOR", "KOREA", "REPUBLIC OF KOREA"},
	"AE": {"ARE", "UAE"},
	"CZ": {"CZE", "CZECH REPUBLIC"},
	"TR": {"TUR", "TÜRKIYE", "TURKIYE"},
	"HK": {"HKG", "HONGKONG", "HONG KONG SAR", "HONG KONG SAR CHINA", "中国香港特别行政区", "香港"},
	"TW": {"TWN", "台湾", "台灣"},
	"MO": {"MAC", "MACAU", "MACAO SAR", "MACAO SAR CHINA", "MACAU SAR CHINA", "中国澳门特别行政区", "澳门", "澳門"},
	"CN": {"CHN", "PRC"},
	"RU": {"RUS", "RUSSIAN FEDERATION"},
	"NL": {"NLD", "HOLLAND"},
	"CH": {"CHE"},
	"DE": {"DEU"},
	"FR": {"FRA"},
	"JP": {"JPN"},
	"SG": {"SGP"},
	"AU": {"AUS"},
	"CA": {"CAN"},
	"MY": {"MYS"},
	"TH": {"THA"},
	"VN": {"VNM"},
	"ID": {"IDN"},
	"PH": {"PHL"},
	"IN": {"IND"},
	"IT": {"ITA"},
	"ES": {"ESP"},
	"PL": {"POL"},
	"SE": {"SWE"},
	"BR": {"BRA"},
	"AR": {"ARG"},
	"ZA": {"ZAF"},
	"MX": {"MEX"},
}

var (
	countryTable    map[string]map[string]string
	untranslatedSet map[string]map[string]struct{}
)

func init() {
	var raw map[string]map[string]string
	if err := json.Unmarshal(countriesJSON, &raw); err != nil {
		panic("geodisplay: invalid embedded countries.json: " + err.Error())
	}
	countryTable = make(map[string]map[string]string, len(raw))
	untranslatedSet = make(map[string]map[string]struct{}, len(raw))
	for code, names := range raw {
		upper := strings.ToUpper(strings.TrimSpace(code))
		if len(upper) != 2 {
			continue
		}
		countryTable[upper] = names
		tokens := make(map[string]struct{}, 8)
		tokens[normalizeToken(upper)] = struct{}{}
		for _, v := range names {
			if tok := normalizeToken(v); tok != "" {
				tokens[tok] = struct{}{}
			}
		}
		for _, alias := range extraCountryNameAliases[upper] {
			if tok := normalizeToken(alias); tok != "" {
				tokens[tok] = struct{}{}
			}
		}
		untranslatedSet[upper] = tokens
	}
}

func normalizeToken(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	return strings.ToUpper(strings.Join(strings.Fields(trimmed), " "))
}

// NormalizeLocale maps arbitrary locale tags to one of zh-CN, zh-TW, or en-US.
func NormalizeLocale(locale string) string {
	normalized := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(locale, "_", "-")))
	switch {
	case normalized == "zh-tw" || normalized == "zh-hk" || normalized == "zh-mo":
		return LocaleZhTW
	case normalized == "en" || strings.HasPrefix(normalized, "en-"):
		return LocaleEnUS
	default:
		return LocaleZhCN
	}
}

// NormalizeCountryCode normalizes a 2-letter country code (including UK -> GB).
func NormalizeCountryCode(code string) string {
	upper := strings.ToUpper(strings.TrimSpace(code))
	if mapped, ok := countryAliasToCode[upper]; ok {
		return mapped
	}
	return upper
}

// LookupCountry returns a copy of the localized name map for a known ISO-3166 alpha-2 code.
func LookupCountry(code string) (map[string]string, bool) {
	upper := NormalizeCountryCode(code)
	names, ok := countryTable[upper]
	if !ok {
		return nil, false
	}
	out := make(map[string]string, len(names))
	for k, v := range names {
		out[k] = v
	}
	return out, true
}

// CountryName resolves a known ISO-3166 alpha-2 country code to its localized display name.
func CountryName(code, locale string) string {
	upper := NormalizeCountryCode(code)
	names, ok := countryTable[upper]
	if !ok {
		return ""
	}
	loc := NormalizeLocale(locale)
	if v := strings.TrimSpace(names[loc]); v != "" {
		return v
	}
	if v := strings.TrimSpace(names[LocaleEnUS]); v != "" {
		return v
	}
	return ""
}

// IsUntranslatedCountryName reports whether explicitName is empty, equals the country code,
// or matches a standard name/alias of that country rather than a custom operator label.
func IsUntranslatedCountryName(code, explicitName string) bool {
	tok := normalizeToken(explicitName)
	if tok == "" {
		return true
	}
	rawUpper := normalizeToken(code)
	if rawUpper != "" && tok == rawUpper {
		return true
	}
	upper := NormalizeCountryCode(code)
	if tokens, ok := untranslatedSet[upper]; ok {
		_, matched := tokens[tok]
		return matched
	}
	return false
}

// ResolveCountryName resolves a country display label, preserving custom operator labels
// while localizing bare ISO codes and standard English/alias names.
func ResolveCountryName(code, explicitName, locale string) string {
	trimmedName := strings.TrimSpace(explicitName)
	trimmedCode := strings.TrimSpace(code)
	if trimmedName != "" && !IsUntranslatedCountryName(trimmedCode, trimmedName) {
		return trimmedName
	}
	if resolved := CountryName(trimmedCode, locale); resolved != "" {
		return resolved
	}
	if trimmedName != "" {
		return trimmedName
	}
	return trimmedCode
}

// RandomCityName returns the localized label for RANDOM city selection.
func RandomCityName(locale string) string {
	switch NormalizeLocale(locale) {
	case LocaleEnUS:
		return "Random City"
	case LocaleZhTW:
		return "隨機城市"
	default:
		return "随机城市"
	}
}

// ResolveCityName resolves a city display label, localizing RANDOM across all supported locales.
func ResolveCityName(cityCode, cityName, locale string) string {
	trimmedName := strings.TrimSpace(cityName)
	trimmedCode := strings.TrimSpace(cityCode)
	if strings.EqualFold(trimmedName, "RANDOM") || (trimmedName == "" && strings.EqualFold(trimmedCode, "RANDOM")) {
		return RandomCityName(locale)
	}
	if trimmedName != "" {
		return trimmedName
	}
	return trimmedCode
}

// FormatRegion formats a country/city display string in the requested locale, deduplicating identical labels.
func FormatRegion(countryCode, countryName, cityCode, cityName, locale string) string {
	country := ResolveCountryName(countryCode, countryName, locale)
	city := ResolveCityName(cityCode, cityName, locale)
	parts := make([]string, 0, 2)
	if country != "" {
		parts = append(parts, country)
	}
	if city != "" && !strings.EqualFold(city, country) {
		parts = append(parts, city)
	}
	return strings.Join(parts, " / ")
}
