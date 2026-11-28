package application

import (
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/modules/staticipsupply/contract"
	"github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/shopspring/decimal"
)

var (
	hundred    = decimal.NewFromInt(100)
	pointOne   = decimal.NewFromFloat(0.1)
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

func (s *Service) now() time.Time {
	return s.nowFn().UTC()
}

// ConvertCostPrice converts upstream price into local currency cost without markup.
func ConvertCostPrice(upstreamPrice, exchangeRate decimal.Decimal) decimal.Decimal {
	if exchangeRate.LessThanOrEqual(decimal.Zero) {
		exchangeRate = decimal.NewFromInt(1)
	}
	return upstreamPrice.Mul(exchangeRate).Round(roundScale)
}

// CalculateLocalPrice converts upstream price by exchange rate, then applies markup percent and rounding mode.
func CalculateLocalPrice(upstreamPrice, exchangeRate, markupPercent decimal.Decimal, roundingMode string) decimal.Decimal {
	if exchangeRate.LessThanOrEqual(decimal.Zero) {
		exchangeRate = decimal.NewFromInt(1)
	}
	basePrice := upstreamPrice.Mul(exchangeRate)
	if markupPercent.IsZero() {
		return basePrice.Round(roundScale)
	}
	multiplier := decimal.NewFromInt(1).Add(markupPercent.Div(hundred))
	result := basePrice.Mul(multiplier)
	if result.IsNegative() {
		return decimal.Zero
	}
	switch strings.TrimSpace(roundingMode) {
	case "ceil_int":
		if result.Equal(result.Floor()) {
			return result
		}
		return result.Ceil()
	case "ceil_tenth":
		scaled := result.Div(pointOne)
		if scaled.Equal(scaled.Floor()) {
			return result.Round(1)
		}
		return scaled.Ceil().Mul(pointOne)
	default:
		return result.Round(roundScale)
	}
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
