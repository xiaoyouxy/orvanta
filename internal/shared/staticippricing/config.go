package staticippricing

import (
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/shopspring/decimal"
)

const defaultBaseBandwidthMbps = 10

// ErrInvalidConfig is returned when extra_config.static_ip_pricing fails validation.
var ErrInvalidConfig = errors.New("invalid static_ip_pricing config")

// Policy holds parsed static_ip_pricing rules from site_connections.extra_config.
type Policy struct {
	DurationMultipliers        map[int]decimal.Decimal `json:"duration_multipliers,omitempty"`
	DurationDiscounts          map[int]decimal.Decimal `json:"duration_discounts,omitempty"`
	BaseBandwidthMbps          int                     `json:"base_bandwidth_mbps"`
	BandwidthStepMbps          int                     `json:"bandwidth_step_mbps"`
	BandwidthStepUpstreamPrice decimal.Decimal         `json:"bandwidth_step_upstream_price"`
	MinMarginPercent           decimal.Decimal         `json:"min_margin_percent"`
	MinProfitPer30d            decimal.Decimal         `json:"min_profit_per_30d"`
}

// DurationDiscount returns the configured discount percentage for days when 0 < rate < 100.
func (p Policy) DurationDiscount(days int) (decimal.Decimal, bool) {
	if days <= 0 || len(p.DurationDiscounts) == 0 {
		return decimal.Zero, false
	}
	rate, ok := p.DurationDiscounts[days]
	if !ok || !rate.GreaterThan(decimal.Zero) || !rate.LessThan(hundred) {
		return decimal.Zero, false
	}
	return rate, true
}

// ParseExtraConfig parses static_ip_pricing from extra_config, applying safe defaults and ignoring invalid entries.
func ParseExtraConfig(extra jsonmap.JSON) Policy {
	policy := Policy{
		DurationMultipliers: make(map[int]decimal.Decimal),
		DurationDiscounts:   make(map[int]decimal.Decimal),
		BaseBandwidthMbps:   defaultBaseBandwidthMbps,
	}
	if len(extra) == 0 {
		return policy
	}
	rawPricing, exists := extra["static_ip_pricing"]
	if !exists || rawPricing == nil {
		return policy
	}
	pricingMap, ok := extractConfigMap(rawPricing)
	if !ok || len(pricingMap) == 0 {
		return policy
	}

	if mults, ok := extractConfigMap(pricingMap["duration_multipliers"]); ok {
		for k, v := range mults {
			days, validKey := parseCanonicalPositiveDays(k)
			if !validKey {
				continue
			}
			if parsed, ok := parsePricingDecimal(v); ok && parsed.GreaterThan(decimal.Zero) {
				policy.DurationMultipliers[days] = parsed
			}
		}
	}
	if discounts, ok := extractConfigMap(pricingMap["duration_discounts"]); ok {
		for k, v := range discounts {
			days, validKey := parseCanonicalPositiveDays(k)
			if !validKey {
				continue
			}
			if parsed, ok := parsePricingDecimal(v); ok && parsed.GreaterThan(decimal.Zero) && !parsed.GreaterThan(hundred) {
				policy.DurationDiscounts[days] = parsed
			}
		}
	}
	if baseBW, ok := parsePricingInt(pricingMap["base_bandwidth_mbps"]); ok && baseBW > 0 && baseBW <= math.MaxInt {
		policy.BaseBandwidthMbps = int(baseBW)
	}
	if stepBW, ok := parsePricingInt(pricingMap["bandwidth_step_mbps"]); ok && stepBW > 0 && stepBW <= math.MaxInt {
		policy.BandwidthStepMbps = int(stepBW)
	}
	if stepPrice, ok := parsePricingDecimal(pricingMap["bandwidth_step_upstream_price"]); ok && stepPrice.GreaterThan(decimal.Zero) {
		policy.BandwidthStepUpstreamPrice = stepPrice
	}
	if minMargin, ok := parsePricingDecimal(pricingMap["min_margin_percent"]); ok && minMargin.GreaterThan(decimal.Zero) {
		policy.MinMarginPercent = minMargin.Round(roundScale)
	}
	if minProfit, ok := parsePricingDecimal(pricingMap["min_profit_per_30d"]); ok && minProfit.GreaterThan(decimal.Zero) {
		policy.MinProfitPer30d = minProfit.Round(roundScale)
	}
	return policy
}

// ValidateExtraConfig validates extra_config.static_ip_pricing and returns ErrInvalidConfig on malformed input.
func ValidateExtraConfig(extra jsonmap.JSON) error {
	if len(extra) == 0 {
		return nil
	}
	rawPricing, exists := extra["static_ip_pricing"]
	if !exists || rawPricing == nil {
		return nil
	}
	pricingMap, ok := extractConfigMap(rawPricing)
	if !ok {
		return ErrInvalidConfig
	}

	if raw, ok := pricingMap["min_margin_percent"]; ok && raw != nil {
		val, parsed := parsePricingDecimal(raw)
		if !parsed || val.LessThan(decimal.Zero) {
			return ErrInvalidConfig
		}
	}
	if raw, ok := pricingMap["min_profit_per_30d"]; ok && raw != nil {
		val, parsed := parsePricingDecimal(raw)
		if !parsed || val.LessThan(decimal.Zero) {
			return ErrInvalidConfig
		}
	}
	if raw, ok := pricingMap["base_bandwidth_mbps"]; ok && raw != nil {
		val, parsed := parsePricingInt(raw)
		if !parsed || val <= 0 || val > math.MaxInt {
			return ErrInvalidConfig
		}
	}
	if raw, ok := pricingMap["bandwidth_step_mbps"]; ok && raw != nil {
		val, parsed := parsePricingInt(raw)
		if !parsed || val < 0 || val > math.MaxInt {
			return ErrInvalidConfig
		}
	}
	if raw, ok := pricingMap["bandwidth_step_upstream_price"]; ok && raw != nil {
		val, parsed := parsePricingDecimal(raw)
		if !parsed || val.LessThan(decimal.Zero) {
			return ErrInvalidConfig
		}
	}
	if raw, ok := pricingMap["duration_multipliers"]; ok && raw != nil {
		mults, parsedMap := extractConfigMap(raw)
		if !parsedMap {
			return ErrInvalidConfig
		}
		for k, v := range mults {
			if _, validKey := parseCanonicalPositiveDays(k); !validKey {
				return ErrInvalidConfig
			}
			mult, parsedVal := parsePricingDecimal(v)
			if !parsedVal || !mult.GreaterThan(decimal.Zero) {
				return ErrInvalidConfig
			}
		}
	}
	if raw, ok := pricingMap["duration_discounts"]; ok && raw != nil {
		discounts, parsedMap := extractConfigMap(raw)
		if !parsedMap {
			return ErrInvalidConfig
		}
		for k, v := range discounts {
			if _, validKey := parseCanonicalPositiveDays(k); !validKey {
				return ErrInvalidConfig
			}
			rate, parsedVal := parsePricingDecimal(v)
			if !parsedVal || !rate.GreaterThan(decimal.Zero) || rate.GreaterThan(hundred) {
				return ErrInvalidConfig
			}
		}
	}
	return nil
}

func parseCanonicalPositiveDays(rawKey string) (int, bool) {
	trimmedKey := strings.TrimSpace(rawKey)
	days, err := strconv.Atoi(trimmedKey)
	if err != nil || days <= 0 || strconv.Itoa(days) != trimmedKey {
		return 0, false
	}
	return days, true
}

func extractConfigMap(raw any) (map[string]any, bool) {
	if raw == nil {
		return nil, false
	}
	switch v := raw.(type) {
	case map[string]any:
		return v, true
	case jsonmap.JSON:
		return map[string]any(v), true
	case map[string]float64:
		out := make(map[string]any, len(v))
		for k, val := range v {
			out[k] = val
		}
		return out, true
	case map[string]decimal.Decimal:
		out := make(map[string]any, len(v))
		for k, val := range v {
			out[k] = val
		}
		return out, true
	default:
		return nil, false
	}
}

func parsePricingDecimal(raw any) (decimal.Decimal, bool) {
	switch v := raw.(type) {
	case decimal.Decimal:
		return v, true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return decimal.Zero, false
		}
		return decimal.NewFromFloat(v), true
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return decimal.Zero, false
		}
		return decimal.NewFromFloat(f), true
	case int:
		return decimal.NewFromInt(int64(v)), true
	case int64:
		return decimal.NewFromInt(v), true
	case int32:
		return decimal.NewFromInt(int64(v)), true
	case uint:
		return decimal.NewFromUint64(uint64(v)), true
	case uint64:
		return decimal.NewFromUint64(v), true
	case uint32:
		return decimal.NewFromUint64(uint64(v)), true
	case json.Number:
		d, err := decimal.NewFromString(strings.TrimSpace(v.String()))
		return d, err == nil
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return decimal.Zero, false
		}
		d, err := decimal.NewFromString(trimmed)
		return d, err == nil
	default:
		return decimal.Zero, false
	}
}

func parsePricingInt(raw any) (int64, bool) {
	switch v := raw.(type) {
	case int:
		return int64(v), true
	case int64:
		return v, true
	case int32:
		return int64(v), true
	case uint:
		if uint64(v) > math.MaxInt64 {
			return 0, false
		}
		return int64(v), true
	case uint64:
		if v > math.MaxInt64 {
			return 0, false
		}
		return int64(v), true
	case uint32:
		return int64(v), true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || v < math.MinInt64 || v >= 9223372036854775808.0 {
			return 0, false
		}
		return int64(v), true
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f || f < math.MinInt64 || f >= 9223372036854775808.0 {
			return 0, false
		}
		return int64(f), true
	case json.Number:
		n, err := strconv.ParseInt(strings.TrimSpace(v.String()), 10, 64)
		return n, err == nil
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return 0, false
		}
		n, err := strconv.ParseInt(trimmed, 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}
