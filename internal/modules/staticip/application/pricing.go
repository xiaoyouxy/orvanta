package application

import (
	"fmt"
	"strings"
	"time"

	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/shared/staticippricing"
	"github.com/shopspring/decimal"
)

var (
	thirtyDays = decimal.NewFromInt(30)
	roundScale = int32(2)
)

// ConvertCostPrice 仅按汇率折算本地币种成本价（不叠加加价）。
func ConvertCostPrice(upstreamPrice, exchangeRate decimal.Decimal) decimal.Decimal {
	return staticippricing.ConvertCostPrice(upstreamPrice, exchangeRate)
}

// CalculateLocalPrice 先按汇率换算，再按加价百分比和取整策略计算本地售价。
// 规则与 catalog/mapping/application/pricing.go 保持完全一致。
func CalculateLocalPrice(upstreamPrice, exchangeRate, markupPercent decimal.Decimal, roundingMode string) decimal.Decimal {
	return staticippricing.CalculateLocalPrice(upstreamPrice, exchangeRate, markupPercent, roundingMode)
}

// CalculateMarkedUpPrice 根据加价百分比与取整模式（none / ceil_int / ceil_tenth）计算目标价格。
func CalculateMarkedUpPrice(basePrice, markupPercent decimal.Decimal, roundingMode string) decimal.Decimal {
	return staticippricing.CalculateLocalPrice(basePrice, decimal.NewFromInt(1), markupPercent, roundingMode)
}

func CalculateBandwidthUpgradeQuote(
	currentMbps, targetMbps, stepMbps int,
	stepUpstreamPrice decimal.Decimal,
	expireAt, now time.Time,
	exchangeRate, markupPercent decimal.Decimal,
	roundingMode string,
) (steps int, remainingDays int, upstreamPrice decimal.Decimal, localPrice decimal.Decimal) {
	steps = (targetMbps - currentMbps) / stepMbps
	remaining := expireAt.UTC().Sub(now.UTC())
	remainingDays = 1
	if remaining > 0 {
		const day = 24 * time.Hour
		remainingDays = int((remaining + day - 1) / day)
		if remainingDays < 1 {
			remainingDays = 1
		}
	}
	upstreamRaw := decimal.NewFromInt(int64(steps)).
		Mul(stepUpstreamPrice).
		Mul(decimal.NewFromInt(int64(remainingDays))).
		Div(thirtyDays)
	upstreamPrice = upstreamRaw.Round(roundScale)
	localPrice = CalculateLocalPrice(upstreamRaw, exchangeRate, markupPercent, roundingMode)
	return steps, remainingDays, upstreamPrice, localPrice
}

func resolveRenewPlans(
	conn *staticipcontract.ConnectionSummary,
	localProductID, localSKUID uint,
	specKey, siteCurrency string,
	inputs []domain.RenewPlanInput,
) ([]domain.RenewPlan, error) {
	if len(inputs) == 0 {
		return []domain.RenewPlan{}, nil
	}
	var base30dUpstream decimal.Decimal
	for _, in := range inputs {
		if in.DurationDays == 30 && in.UpstreamPrice != nil && in.UpstreamPrice.GreaterThan(decimal.Zero) {
			base30dUpstream = *in.UpstreamPrice
			break
		}
	}
	seen := make(map[string]struct{}, len(inputs))
	plans := make([]domain.RenewPlan, 0, len(inputs))
	for idx, in := range inputs {
		providerPlanID := strings.TrimSpace(in.ProviderPlanID)
		if providerPlanID == "" || in.DurationDays <= 0 {
			return nil, fmt.Errorf("%w: plan #%d requires provider_plan_id and positive duration_days", staticipcontract.ErrInvalidRenewPlan, idx+1)
		}
		dupKey := fmt.Sprintf("%s:%d", providerPlanID, in.DurationDays)
		if _, exists := seen[dupKey]; exists {
			return nil, fmt.Errorf("%w: duplicate renew plan (%s, %d days)", staticipcontract.ErrInvalidRenewPlan, providerPlanID, in.DurationDays)
		}
		seen[dupKey] = struct{}{}

		upstreamPrice := decimal.Zero
		if in.UpstreamPrice != nil {
			if in.UpstreamPrice.IsNegative() {
				return nil, fmt.Errorf("%w: plan #%d upstream_price cannot be negative", staticipcontract.ErrInvalidRenewPlan, idx+1)
			}
			upstreamPrice = *in.UpstreamPrice
		}

		var resolvedPrice decimal.Decimal
		switch {
		case in.AutoPricing:
			if upstreamPrice.LessThanOrEqual(decimal.Zero) {
				return nil, fmt.Errorf("%w: plan #%d auto_pricing requires positive upstream_price", staticipcontract.ErrInvalidRenewPlan, idx+1)
			}
			resolvedPrice = staticippricing.CalculateRetailPrice(staticippricing.PriceInput{
				UpstreamPrice:        upstreamPrice,
				Base30dUpstreamPrice: base30dUpstream,
				ExchangeRate:         conn.ExchangeRate,
				MarkupPercent:        conn.PriceMarkupPercent,
				RoundingMode:         conn.PriceRoundingMode,
				DurationDays:         in.DurationDays,
				Policy:               conn.PricingConfig.Policy,
			}).FinalPrice
		case in.PriceAmount != nil:
			resolvedPrice = *in.PriceAmount
		case upstreamPrice.GreaterThan(decimal.Zero):
			resolvedPrice = staticippricing.CalculateRetailPrice(staticippricing.PriceInput{
				UpstreamPrice:        upstreamPrice,
				Base30dUpstreamPrice: base30dUpstream,
				ExchangeRate:         conn.ExchangeRate,
				MarkupPercent:        conn.PriceMarkupPercent,
				RoundingMode:         conn.PriceRoundingMode,
				DurationDays:         in.DurationDays,
				Policy:               conn.PricingConfig.Policy,
			}).FinalPrice
		default:
			return nil, fmt.Errorf("%w: plan #%d requires price_amount or upstream_price", staticipcontract.ErrInvalidRenewPlan, idx+1)
		}
		if resolvedPrice.LessThanOrEqual(decimal.Zero) {
			return nil, fmt.Errorf("%w: plan #%d resolved price_amount must be positive", staticipcontract.ErrInvalidRenewPlan, idx+1)
		}

		name := strings.TrimSpace(in.Name)
		if name == "" {
			name = fmt.Sprintf("%d Days", in.DurationDays)
		}
		upstreamCurrency := strings.ToUpper(strings.TrimSpace(in.UpstreamCurrency))
		if upstreamCurrency == "" {
			upstreamCurrency = "USD"
		}
		currency := strings.ToUpper(strings.TrimSpace(in.Currency))
		if currency == "" {
			currency = siteCurrency
		}
		isActive := true
		if in.IsActive != nil {
			isActive = *in.IsActive
		}

		plans = append(plans, domain.RenewPlan{
			ConnectionID:     conn.ID,
			LocalProductID:   localProductID,
			LocalSKUID:       localSKUID,
			SpecKey:          specKey,
			ProviderPlanID:   providerPlanID,
			Name:             name,
			DurationDays:     in.DurationDays,
			UpstreamPrice:    money.FromDecimal(upstreamPrice),
			UpstreamCurrency: upstreamCurrency,
			PriceAmount:      money.FromDecimal(resolvedPrice),
			Currency:         currency,
			AutoPricing:      in.AutoPricing,
			IsActive:         isActive,
			SortOrder:        in.SortOrder,
		})
	}
	return plans, nil
}
