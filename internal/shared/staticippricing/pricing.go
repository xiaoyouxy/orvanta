package staticippricing

import (
	"strings"

	"github.com/shopspring/decimal"
)

const (
	defaultDurationDays = 30
	roundScale          = int32(2)
)

var (
	one        = decimal.NewFromInt(1)
	thirtyDays = decimal.NewFromInt(defaultDurationDays)
	hundred    = decimal.NewFromInt(100)
	pointOne   = decimal.NewFromFloat(0.1)
)

// PriceInput describes the inputs required to compute a static IP retail price.
type PriceInput struct {
	UpstreamPrice        decimal.Decimal
	Base30dUpstreamPrice decimal.Decimal
	ExchangeRate         decimal.Decimal
	MarkupPercent        decimal.Decimal
	RoundingMode         string
	DurationDays         int
	Policy               Policy
}

// PriceResult captures the calculated local cost, retail pricing, and margin metrics.
type PriceResult struct {
	LocalCost    decimal.Decimal
	BaseRetail   decimal.Decimal
	DiscountRate decimal.Decimal
	FinalPrice   decimal.Decimal
	MarginAmount decimal.Decimal
	ProfitPer30d decimal.Decimal
	FloorApplied bool
}

// ConvertCostPrice converts an upstream price into local currency rounded to 2 decimals.
func ConvertCostPrice(upstreamPrice, exchangeRate decimal.Decimal) decimal.Decimal {
	return upstreamPrice.Mul(normalizeExchangeRate(exchangeRate)).Round(roundScale)
}

// ApplyRounding applies the configured rounding mode ("none", "ceil_int", "ceil_tenth") to a price.
func ApplyRounding(value decimal.Decimal, roundingMode string) decimal.Decimal {
	if value.IsNegative() {
		return decimal.Zero
	}
	switch strings.TrimSpace(roundingMode) {
	case "ceil_int":
		if value.Equal(value.Floor()) {
			return value
		}
		return value.Ceil()
	case "ceil_tenth":
		scaled := value.Div(pointOne)
		if scaled.Equal(scaled.Floor()) {
			return value.Round(1)
		}
		return scaled.Ceil().Mul(pointOne)
	default:
		return value.Round(roundScale)
	}
}

// CalculateLocalPrice converts upstreamPrice by exchangeRate and applies markupPercent and roundingMode without policy floors or discounts.
func CalculateLocalPrice(upstreamPrice, exchangeRate, markupPercent decimal.Decimal, roundingMode string) decimal.Decimal {
	if upstreamPrice.LessThanOrEqual(decimal.Zero) {
		return decimal.Zero
	}
	localCostRaw := upstreamPrice.Mul(normalizeExchangeRate(exchangeRate))
	if markupPercent.IsZero() {
		return localCostRaw.Round(roundScale)
	}
	markupRaw := localCostRaw.Mul(one.Add(markupPercent.Div(hundred)))
	if markupRaw.IsNegative() {
		return decimal.Zero
	}
	return ApplyRounding(markupRaw, roundingMode)
}

// CalculateRetailPrice computes static IP retail pricing using Scheme 1B: 30-day profit floor plus non-compounding duration discounts with a local-cost floor.
func CalculateRetailPrice(in PriceInput) PriceResult {
	if !in.UpstreamPrice.GreaterThan(decimal.Zero) {
		return PriceResult{DiscountRate: hundred}
	}

	effectiveRate := normalizeExchangeRate(in.ExchangeRate)
	effectiveDays := in.DurationDays
	if effectiveDays <= 0 {
		effectiveDays = defaultDurationDays
	}
	daysDec := decimal.NewFromInt(int64(effectiveDays))

	localCostRaw := in.UpstreamPrice.Mul(effectiveRate)
	localCost := localCostRaw.Round(roundScale)
	minProfit30d := in.Policy.MinProfitPer30d
	if minProfit30d.IsNegative() {
		minProfit30d = decimal.Zero
	}

	markupMultiplier := one.Add(in.MarkupPercent.Div(hundred))
	discountRate, hasDiscount := in.Policy.DurationDiscount(effectiveDays)

	var (
		baseRetail   decimal.Decimal
		finalPrice   decimal.Decimal
		floorApplied bool
	)

	if !hasDiscount {
		markupRaw := clampNonNegative(localCostRaw.Mul(markupMultiplier))
		floorRaw := localCostRaw.Add(minProfit30d.Mul(daysDec).Div(thirtyDays))
		floorApplied = minProfit30d.GreaterThan(decimal.Zero) && floorRaw.GreaterThan(markupRaw)
		rawRetail := maxDecimal(markupRaw, floorRaw)
		if in.MarkupPercent.IsZero() && !floorApplied {
			finalPrice = localCost
		} else {
			finalPrice = ApplyRounding(rawRetail, in.RoundingMode)
		}
		baseRetail = finalPrice
		discountRate = hundred
	} else {
		anchor30dUpstream := in.Base30dUpstreamPrice
		if !anchor30dUpstream.GreaterThan(decimal.Zero) {
			anchor30dUpstream = in.UpstreamPrice.Mul(thirtyDays).Div(daysDec)
		}
		cost30dRaw := anchor30dUpstream.Mul(effectiveRate)
		markup30d := clampNonNegative(cost30dRaw.Mul(markupMultiplier))
		floor30d := cost30dRaw.Add(minProfit30d)
		floorApplied = minProfit30d.GreaterThan(decimal.Zero) && floor30d.GreaterThan(markup30d)
		p30Raw := maxDecimal(markup30d, floor30d)

		var p30 decimal.Decimal
		if in.MarkupPercent.IsZero() && !floorApplied {
			p30 = cost30dRaw.Round(roundScale)
		} else {
			p30 = ApplyRounding(p30Raw, in.RoundingMode)
		}

		pRef := p30.Mul(daysDec).Div(thirtyDays).Round(roundScale)
		pTarget := p30.Mul(daysDec).Mul(discountRate).Div(thirtyDays.Mul(hundred))
		rawRetail := maxDecimal(pTarget, localCostRaw)
		finalPrice = ApplyRounding(rawRetail, in.RoundingMode)
		baseRetail = pRef
	}

	marginAmount := finalPrice.Sub(localCost).Round(roundScale)
	profitPer30d := marginAmount.Mul(thirtyDays).Div(daysDec).Round(roundScale)

	return PriceResult{
		LocalCost:    localCost,
		BaseRetail:   baseRetail,
		DiscountRate: discountRate,
		FinalPrice:   finalPrice,
		MarginAmount: marginAmount,
		ProfitPer30d: profitPer30d,
		FloorApplied: floorApplied,
	}
}

func normalizeExchangeRate(exchangeRate decimal.Decimal) decimal.Decimal {
	if !exchangeRate.GreaterThan(decimal.Zero) {
		return one
	}
	return exchangeRate
}

func clampNonNegative(v decimal.Decimal) decimal.Decimal {
	if v.IsNegative() {
		return decimal.Zero
	}
	return v
}

func maxDecimal(a, b decimal.Decimal) decimal.Decimal {
	if b.GreaterThan(a) {
		return b
	}
	return a
}
