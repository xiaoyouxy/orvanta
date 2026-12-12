package staticippricing

import (
	"errors"
	"sort"
	"strings"

	"github.com/dujiao-next/internal/shared/jsonmap"
)

const (
	ProxyCheapServiceResidentialIPv4 = "static-residential-ipv4"
	ProxyCheapServiceDatacenterIPv4  = "static-datacenter-ipv4"
	ProxyCheapServiceDedicatedMobile = "dedicated-mobile"

	ProxyCheapGranularityCountry = "country"
	ProxyCheapGranularityCity    = "city"

	maxProxyCheapCouponLen = 64
)

// ErrInvalidProxyCheapConfig is returned when extra_config.proxy_cheap fails validation.
var ErrInvalidProxyCheapConfig = errors.New("invalid proxy_cheap config")

// ProxyCheapServiceSelection identifies a Proxy-Cheap service and plan pair to sync.
type ProxyCheapServiceSelection struct {
	ServiceID string `json:"service_id"`
	PlanID    string `json:"plan_id"`
}

// ProxyCheapConfig holds parsed extra_config.proxy_cheap sync scope settings.
type ProxyCheapConfig struct {
	Services            []ProxyCheapServiceSelection `json:"services"`
	Countries           []string                     `json:"countries,omitempty"`
	LocationGranularity string                       `json:"location_granularity"`
	CityCountries       []string                     `json:"city_countries,omitempty"`
	PeriodsMonths       []int                        `json:"periods_months"`
	CouponCode          string                       `json:"coupon_code,omitempty"`
}

var allowedProxyCheapPlans = map[string]map[string]struct{}{
	ProxyCheapServiceResidentialIPv4: {
		"basic":    {},
		"standard": {},
		"premium":  {},
	},
	ProxyCheapServiceDatacenterIPv4: {
		"basic":    {},
		"standard": {},
		"premium":  {},
	},
	ProxyCheapServiceDedicatedMobile: {
		"dedicated": {},
		"premium":   {},
	},
}

// DefaultProxyCheapConfig returns the default Proxy-Cheap sync configuration.
func DefaultProxyCheapConfig() ProxyCheapConfig {
	return ProxyCheapConfig{
		Services: []ProxyCheapServiceSelection{
			{ServiceID: ProxyCheapServiceResidentialIPv4, PlanID: "standard"},
		},
		LocationGranularity: ProxyCheapGranularityCountry,
		PeriodsMonths:       []int{1, 2, 3},
	}
}

// ProxyCheapServiceTier maps a Proxy-Cheap plan_id to the internal service_tier matching key.
func ProxyCheapServiceTier(planID string) string {
	switch strings.ToLower(strings.TrimSpace(planID)) {
	case "basic":
		return "basic"
	case "standard", "dedicated":
		return "dedicated"
	case "premium":
		return "premium"
	default:
		return ""
	}
}

// ParseProxyCheapConfig parses extra_config.proxy_cheap with safe defaults for omitted fields.
func ParseProxyCheapConfig(extra jsonmap.JSON) ProxyCheapConfig {
	cfg := DefaultProxyCheapConfig()
	if len(extra) == 0 {
		return cfg
	}
	rawCfg, exists := extra["proxy_cheap"]
	if !exists || rawCfg == nil {
		return cfg
	}
	cfgMap, ok := extractConfigMap(rawCfg)
	if !ok || len(cfgMap) == 0 {
		return cfg
	}

	if rawServices, ok := cfgMap["services"]; ok && rawServices != nil {
		if services, valid := parseProxyCheapServices(rawServices); valid && len(services) > 0 {
			cfg.Services = services
		}
	}
	if rawCountries, ok := cfgMap["countries"]; ok && rawCountries != nil {
		if countries, valid := parseISO2CountryList(rawCountries); valid {
			cfg.Countries = countries
		}
	}
	if rawGranularity, ok := cfgMap["location_granularity"]; ok && rawGranularity != nil {
		if g, ok := rawGranularity.(string); ok {
			g = strings.ToLower(strings.TrimSpace(g))
			if g == ProxyCheapGranularityCountry || g == ProxyCheapGranularityCity {
				cfg.LocationGranularity = g
			}
		}
	}
	if rawCityCountries, ok := cfgMap["city_countries"]; ok && rawCityCountries != nil {
		if cityCountries, valid := parseISO2CountryList(rawCityCountries); valid {
			cfg.CityCountries = cityCountries
		}
	}
	if cfg.LocationGranularity == ProxyCheapGranularityCity && len(cfg.CityCountries) == 0 {
		cfg.LocationGranularity = ProxyCheapGranularityCountry
	}
	if rawPeriods, ok := cfgMap["periods_months"]; ok && rawPeriods != nil {
		if periods, valid := parseProxyCheapPeriods(rawPeriods); valid && len(periods) > 0 {
			cfg.PeriodsMonths = periods
		}
	}
	if rawCoupon, ok := cfgMap["coupon_code"]; ok && rawCoupon != nil {
		if coupon, ok := rawCoupon.(string); ok {
			coupon = strings.TrimSpace(coupon)
			if len(coupon) <= maxProxyCheapCouponLen {
				cfg.CouponCode = coupon
			}
		}
	}
	return cfg
}

// ValidateProxyCheapConfig strictly validates extra_config.proxy_cheap and returns ErrInvalidProxyCheapConfig on invalid input.
func ValidateProxyCheapConfig(extra jsonmap.JSON) error {
	if len(extra) == 0 {
		return nil
	}
	rawCfg, exists := extra["proxy_cheap"]
	if !exists || rawCfg == nil {
		return nil
	}
	cfgMap, ok := extractConfigMap(rawCfg)
	if !ok {
		return ErrInvalidProxyCheapConfig
	}

	if rawServices, ok := cfgMap["services"]; ok && rawServices != nil {
		services, valid := parseProxyCheapServices(rawServices)
		if !valid || len(services) == 0 {
			return ErrInvalidProxyCheapConfig
		}
	}

	if rawCountries, ok := cfgMap["countries"]; ok && rawCountries != nil {
		if _, valid := parseISO2CountryList(rawCountries); !valid {
			return ErrInvalidProxyCheapConfig
		}
	}

	granularity := ProxyCheapGranularityCountry
	if rawGranularity, ok := cfgMap["location_granularity"]; ok && rawGranularity != nil {
		g, ok := rawGranularity.(string)
		if !ok {
			return ErrInvalidProxyCheapConfig
		}
		g = strings.ToLower(strings.TrimSpace(g))
		if g != "" {
			if g != ProxyCheapGranularityCountry && g != ProxyCheapGranularityCity {
				return ErrInvalidProxyCheapConfig
			}
			granularity = g
		}
	}

	var cityCountries []string
	if rawCityCountries, ok := cfgMap["city_countries"]; ok && rawCityCountries != nil {
		var valid bool
		cityCountries, valid = parseISO2CountryList(rawCityCountries)
		if !valid {
			return ErrInvalidProxyCheapConfig
		}
	}
	if granularity == ProxyCheapGranularityCity && len(cityCountries) == 0 {
		return ErrInvalidProxyCheapConfig
	}

	if rawPeriods, ok := cfgMap["periods_months"]; ok && rawPeriods != nil {
		periods, valid := parseProxyCheapPeriods(rawPeriods)
		if !valid || len(periods) == 0 {
			return ErrInvalidProxyCheapConfig
		}
	}

	if rawCoupon, ok := cfgMap["coupon_code"]; ok && rawCoupon != nil {
		coupon, ok := rawCoupon.(string)
		if !ok || len(strings.TrimSpace(coupon)) > maxProxyCheapCouponLen {
			return ErrInvalidProxyCheapConfig
		}
	}

	return nil
}

func isAllowedProxyCheapServicePlan(serviceID, planID string) bool {
	plans, ok := allowedProxyCheapPlans[serviceID]
	if !ok {
		return false
	}
	_, ok = plans[planID]
	return ok
}

func parseProxyCheapServices(raw any) ([]ProxyCheapServiceSelection, bool) {
	var out []ProxyCheapServiceSelection
	seen := make(map[string]struct{})
	appendPair := func(serviceID, planID string) bool {
		serviceID = strings.ToLower(strings.TrimSpace(serviceID))
		planID = strings.ToLower(strings.TrimSpace(planID))
		if !isAllowedProxyCheapServicePlan(serviceID, planID) {
			return false
		}
		key := serviceID + ":" + planID
		if _, dup := seen[key]; dup {
			return false
		}
		seen[key] = struct{}{}
		out = append(out, ProxyCheapServiceSelection{ServiceID: serviceID, PlanID: planID})
		return true
	}

	switch typed := raw.(type) {
	case []ProxyCheapServiceSelection:
		for _, item := range typed {
			if !appendPair(item.ServiceID, item.PlanID) {
				return nil, false
			}
		}
		return out, true
	case []map[string]any:
		for _, item := range typed {
			sid, ok1 := item["service_id"].(string)
			pid, ok2 := item["plan_id"].(string)
			if !ok1 || !ok2 || !appendPair(sid, pid) {
				return nil, false
			}
		}
		return out, true
	case []any:
		for _, elem := range typed {
			m, ok := extractConfigMap(elem)
			if !ok {
				return nil, false
			}
			sid, ok1 := m["service_id"].(string)
			pid, ok2 := m["plan_id"].(string)
			if !ok1 || !ok2 || !appendPair(sid, pid) {
				return nil, false
			}
		}
		return out, true
	default:
		return nil, false
	}
}

func parseISO2CountryList(raw any) ([]string, bool) {
	var rawList []string
	switch typed := raw.(type) {
	case []string:
		rawList = typed
	case []any:
		rawList = make([]string, 0, len(typed))
		for _, item := range typed {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			rawList = append(rawList, s)
		}
	default:
		return nil, false
	}

	if len(rawList) == 0 {
		return nil, true
	}
	out := make([]string, 0, len(rawList))
	seen := make(map[string]struct{}, len(rawList))
	for _, entry := range rawList {
		code := strings.ToUpper(strings.TrimSpace(entry))
		if !isValidISO2Code(code) {
			return nil, false
		}
		if _, dup := seen[code]; dup {
			continue
		}
		seen[code] = struct{}{}
		out = append(out, code)
	}
	return out, true
}

func isValidISO2Code(code string) bool {
	if len(code) != 2 {
		return false
	}
	return code[0] >= 'A' && code[0] <= 'Z' && code[1] >= 'A' && code[1] <= 'Z'
}

func parseProxyCheapPeriods(raw any) ([]int, bool) {
	var ints []int
	seen := make(map[int]struct{})
	addPeriod := func(v int64, ok bool) bool {
		if !ok || v < 1 || v > 12 {
			return false
		}
		m := int(v)
		if _, dup := seen[m]; dup {
			return true
		}
		seen[m] = struct{}{}
		ints = append(ints, m)
		return true
	}

	switch typed := raw.(type) {
	case []int:
		for _, item := range typed {
			if !addPeriod(int64(item), true) {
				return nil, false
			}
		}
	case []any:
		for _, item := range typed {
			v, ok := parsePricingInt(item)
			if !addPeriod(v, ok) {
				return nil, false
			}
		}
	default:
		return nil, false
	}

	sort.Ints(ints)
	return ints, true
}
