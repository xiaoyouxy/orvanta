package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
)

const (
	ProductLineStatusActive   = "active"
	ProductLineStatusDisabled = "disabled"

	ProxyCategoryResidential = "residential"
	ProxyCategoryDatacenter  = "datacenter"
	ProxyCategoryMobile      = "mobile"

	RouteStatusActive      = "active"
	RouteStatusPaused      = "paused"
	RouteStatusCircuitOpen = "circuit_open"

	StockModeExact   = "exact"
	StockModeStatus  = "status"
	StockModeUnknown = "unknown"

	StockStatusInStock    = "in_stock"
	StockStatusLowStock   = "low_stock"
	StockStatusOutOfStock = "out_of_stock"
	StockStatusUnknown    = "unknown"

	PricingModeAuto  = "auto"
	PricingModeFixed = "fixed"

	CityCodeRandom = "RANDOM"

	SettingKeyHotCountries = "static_ip_hot_countries"

	DefaultCircuitFailureThreshold = 3
	DefaultCircuitCooldown         = 30 * time.Minute
	DefaultRoutePriority           = 100
)

// ProductLine represents a customer-facing static IP capability line backed by one dedicated hidden product.
type ProductLine struct {
	ID                 uint         `gorm:"primarykey" json:"id"`
	Code               string       `gorm:"type:varchar(64);uniqueIndex;not null" json:"code"`
	LocalProductID     uint         `gorm:"uniqueIndex;not null" json:"local_product_id"`
	ProxyCategory      string       `gorm:"type:varchar(32);index;not null" json:"proxy_category"`
	NameJSON           jsonmap.JSON `gorm:"type:json;not null" json:"name"`
	DescriptionJSON    jsonmap.JSON `gorm:"type:json" json:"description"`
	CapabilityContract jsonmap.JSON `gorm:"type:json;not null" json:"capability_contract"`
	Status             string       `gorm:"type:varchar(16);index;not null;default:'active'" json:"status"`
	SortOrder          int          `gorm:"not null;default:0" json:"sort_order"`
	CreatedAt          time.Time    `gorm:"index" json:"created_at"`
	UpdatedAt          time.Time    `gorm:"index" json:"updated_at"`
	DeletedAt          *time.Time   `gorm:"index" json:"-"`
}

func (ProductLine) TableName() string { return "static_ip_product_lines" }

// SKURoute binds one local static IP SKU to a supplier connection offer with priority and circuit-breaker state.
type SKURoute struct {
	ID                  uint         `gorm:"primarykey" json:"id"`
	LocalSKUID          uint         `gorm:"column:local_sku_id;index;not null;uniqueIndex:uniq_sku_conn_offer" json:"local_sku_id"`
	ConnectionID        uint         `gorm:"index;not null;uniqueIndex:uniq_sku_conn_offer" json:"connection_id"`
	ProviderOfferKey    string       `gorm:"type:varchar(160);not null;uniqueIndex:uniq_sku_conn_offer" json:"provider_offer_key"`
	RenewSpecKey        string       `gorm:"type:varchar(160);index;not null" json:"renew_spec_key"`
	ProviderSpecJSON    jsonmap.JSON `gorm:"type:json;not null" json:"provider_spec"`
	UpstreamPrice       money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"upstream_price"`
	UpstreamCurrency    string       `gorm:"type:varchar(16);not null;default:'USD'" json:"upstream_currency"`
	StockMode           string       `gorm:"type:varchar(16);not null;default:'unknown'" json:"stock_mode"`
	StockStatus         string       `gorm:"type:varchar(16);not null;default:'unknown'" json:"stock_status"`
	StockQuantity       int          `gorm:"not null;default:-1" json:"stock_quantity"`
	Priority            int          `gorm:"not null;default:100" json:"priority"`
	RouteStatus         string       `gorm:"type:varchar(16);index;not null;default:'active'" json:"route_status"`
	ConsecutiveFailures int          `gorm:"not null;default:0" json:"consecutive_failures"`
	CircuitOpenUntil    *time.Time   `gorm:"index" json:"circuit_open_until,omitempty"`
	LastFailureCode     string       `gorm:"type:varchar(32);not null;default:''" json:"last_failure_code"`
	LastSyncedAt        *time.Time   `json:"last_synced_at,omitempty"`
	ConnectionProtocol  string       `gorm:"-" json:"-"`
	CreatedAt           time.Time    `gorm:"index" json:"created_at"`
	UpdatedAt           time.Time    `gorm:"index" json:"updated_at"`
	DeletedAt           *time.Time   `gorm:"index" json:"-"`
}

func (SKURoute) TableName() string { return "static_ip_sku_routes" }

// IsValidProductLineStatus checks whether status is a supported ProductLine lifecycle state.
func IsValidProductLineStatus(status string) bool {
	return status == ProductLineStatusActive || status == ProductLineStatusDisabled
}

// IsValidRouteStatus checks whether status is a supported SKURoute operational state.
func IsValidRouteStatus(status string) bool {
	return status == RouteStatusActive || status == RouteStatusPaused || status == RouteStatusCircuitOpen
}

// IsValidPricingMode checks whether mode is a supported SKU pricing mode.
func IsValidPricingMode(mode string) bool {
	return mode == PricingModeAuto || mode == PricingModeFixed
}

// NormalizeProxyCategory maps provider-specific proxy type names to canonical product line categories.
func NormalizeProxyCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ProxyCategoryResidential, "staticresidential", "isp":
		return ProxyCategoryResidential
	case ProxyCategoryDatacenter, "staticdatacenter", "dc":
		return ProxyCategoryDatacenter
	case ProxyCategoryMobile, "staticmobile":
		return ProxyCategoryMobile
	default:
		return ""
	}
}

// NormalizeStockMode returns a valid stock mode, defaulting to unknown.
func NormalizeStockMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case StockModeExact:
		return StockModeExact
	case StockModeStatus:
		return StockModeStatus
	default:
		return StockModeUnknown
	}
}

// NormalizeStockStatus returns a valid stock status, defaulting to unknown.
func NormalizeStockStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case StockStatusInStock:
		return StockStatusInStock
	case StockStatusLowStock:
		return StockStatusLowStock
	case StockStatusOutOfStock:
		return StockStatusOutOfStock
	default:
		return StockStatusUnknown
	}
}

// IsRouteSelectable reports whether a route is eligible for new purchase or storefront availability at now.
func IsRouteSelectable(route *SKURoute, now time.Time) bool {
	if route == nil {
		return false
	}
	if route.StockStatus == StockStatusOutOfStock {
		return false
	}
	if route.StockMode == StockModeExact && route.StockQuantity == 0 {
		return false
	}
	switch route.RouteStatus {
	case RouteStatusActive:
		return true
	case RouteStatusCircuitOpen:
		return route.CircuitOpenUntil != nil && !now.Before(*route.CircuitOpenUntil)
	default:
		return false
	}
}

// BuildRenewSpecKey builds the duration-free renewal spec key: {line_code}:{country}:{city}:{bw}m.
func BuildRenewSpecKey(lineCode, countryCode, cityCode string, bandwidthMbps int) string {
	line := strings.ToLower(strings.TrimSpace(lineCode))
	country := strings.ToUpper(strings.TrimSpace(countryCode))
	city := strings.ToUpper(strings.TrimSpace(cityCode))
	if city == "" {
		city = CityCodeRandom
	}
	if bandwidthMbps < 0 {
		bandwidthMbps = 0
	}
	return fmt.Sprintf("%s:%s:%s:%dm", line, country, city, bandwidthMbps)
}

// BuildSKUCode builds a duration-bearing local SKU code unique within one product line.
func BuildSKUCode(countryCode, cityCode string, bandwidthMbps, durationDays int) string {
	country := strings.ToUpper(strings.TrimSpace(countryCode))
	city := strings.ToUpper(strings.TrimSpace(cityCode))
	if city == "" {
		city = CityCodeRandom
	}
	if bandwidthMbps > 0 {
		return fmt.Sprintf("%s-%s-%dM-%dD", country, city, bandwidthMbps, durationDays)
	}
	return fmt.Sprintf("%s-%s-%dD", country, city, durationDays)
}

// ParsedSpecKey holds structured fields extracted from a 4-segment supply spec key or legacy 6-segment spec key.
type ParsedSpecKey struct {
	LineCode      string
	CountryCode   string
	CityCode      string
	BandwidthMbps int
	Valid         bool
}

// ParseSpecKey parses 4-segment (`{line_code}:{country}:{city}:{bw}m`) and legacy 6-segment
// (`{proxy_type}:{area_code}:{country_code}:{city_code}:{native_type}:{mbps}`) renewal spec keys.
func ParseSpecKey(raw string) ParsedSpecKey {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedSpecKey{}
	}
	parts := strings.Split(trimmed, ":")
	switch len(parts) {
	case 4:
		lineCode := strings.ToLower(strings.TrimSpace(parts[0]))
		countryCode := strings.ToUpper(strings.TrimSpace(parts[1]))
		cityCode := strings.ToUpper(strings.TrimSpace(parts[2]))
		bw, ok := parseBandwidthToken(parts[3])
		if lineCode == "" || countryCode == "" || !ok {
			return ParsedSpecKey{}
		}
		return ParsedSpecKey{
			LineCode:      lineCode,
			CountryCode:   countryCode,
			CityCode:      cityCode,
			BandwidthMbps: bw,
			Valid:         true,
		}
	case 6:
		countryCode := strings.ToUpper(strings.TrimSpace(parts[2]))
		cityCode := strings.ToUpper(strings.TrimSpace(parts[3]))
		bw, ok := parseBandwidthToken(parts[5])
		if countryCode == "" || !ok {
			return ParsedSpecKey{}
		}
		return ParsedSpecKey{
			CountryCode:   countryCode,
			CityCode:      cityCode,
			BandwidthMbps: bw,
			Valid:         true,
		}
	default:
		return ParsedSpecKey{}
	}
}

// ParseSKUCode parses `{COUNTRY}-{CITY}-{BW}M-{DAYS}D` and `{COUNTRY}-{CITY}-{DAYS}D` local SKU codes.
func ParseSKUCode(raw string) (countryCode, cityCode string, bandwidthMbps, durationDays int, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", 0, 0, false
	}
	parts := strings.Split(trimmed, "-")
	switch len(parts) {
	case 4:
		country := strings.ToUpper(strings.TrimSpace(parts[0]))
		city := strings.ToUpper(strings.TrimSpace(parts[1]))
		bwToken := strings.ToUpper(strings.TrimSpace(parts[2]))
		daysToken := strings.ToUpper(strings.TrimSpace(parts[3]))
		if country == "" || city == "" || !strings.HasSuffix(bwToken, "M") || !strings.HasSuffix(daysToken, "D") {
			return "", "", 0, 0, false
		}
		bw, bwOK := parseNonNegativeDigits(strings.TrimSuffix(bwToken, "M"))
		days, daysOK := parseNonNegativeDigits(strings.TrimSuffix(daysToken, "D"))
		if !bwOK || !daysOK || days <= 0 {
			return "", "", 0, 0, false
		}
		return country, city, bw, days, true
	case 3:
		country := strings.ToUpper(strings.TrimSpace(parts[0]))
		city := strings.ToUpper(strings.TrimSpace(parts[1]))
		daysToken := strings.ToUpper(strings.TrimSpace(parts[2]))
		if country == "" || city == "" || !strings.HasSuffix(daysToken, "D") {
			return "", "", 0, 0, false
		}
		days, daysOK := parseNonNegativeDigits(strings.TrimSuffix(daysToken, "D"))
		if !daysOK || days <= 0 {
			return "", "", 0, 0, false
		}
		return country, city, 0, days, true
	default:
		return "", "", 0, 0, false
	}
}

func parseBandwidthToken(raw string) (int, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if last := s[len(s)-1]; last == 'm' || last == 'M' {
		s = s[:len(s)-1]
	}
	return parseNonNegativeDigits(s)
}

func parseNonNegativeDigits(raw string) (int, bool) {
	if raw == "" {
		return 0, false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, false
		}
	}
	val, err := strconv.Atoi(raw)
	if err != nil || val < 0 {
		return 0, false
	}
	return val, true
}
