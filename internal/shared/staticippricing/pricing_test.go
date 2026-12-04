package staticippricing

import (
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/shopspring/decimal"
)

func mustDec(s string) decimal.Decimal {
	return decimal.RequireFromString(s)
}

func assertDecEqual(t *testing.T, label string, got, want decimal.Decimal) {
	t.Helper()
	if !got.Equal(want) {
		t.Fatalf("%s = %s, want %s", label, got.String(), want.String())
	}
}

func TestConvertCostPrice(t *testing.T) {
	tests := []struct {
		name     string
		upstream string
		rate     string
		want     string
	}{
		{"usd to cny", "3.00", "7.2", "21.60"},
		{"zero rate defaults to 1", "10.00", "0", "10.00"},
		{"negative rate defaults to 1", "10.00", "-2", "10.00"},
		{"rounds half up to 2 decimals", "100.00", "0.138462", "13.85"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ConvertCostPrice(mustDec(tc.upstream), mustDec(tc.rate))
			assertDecEqual(t, "ConvertCostPrice", got, mustDec(tc.want))
		})
	}
}

func TestApplyRounding(t *testing.T) {
	tests := []struct {
		name  string
		value string
		mode  string
		want  string
	}{
		{"none rounds to 2 decimals", "12.345", "none", "12.35"},
		{"empty mode rounds to 2 decimals", "12.344", "", "12.34"},
		{"ceil_int rounds up", "12.01", "ceil_int", "13"},
		{"ceil_int exact integer", "20.00", "ceil_int", "20"},
		{"ceil_tenth rounds up", "12.34", "ceil_tenth", "12.40"},
		{"ceil_tenth exact tenth", "15.00", "ceil_tenth", "15.00"},
		{"trimmed mode", "12.01", " ceil_int ", "13"},
		{"negative clamps to zero", "-5.25", "ceil_int", "0"},
		{"zero stays zero", "0", "ceil_tenth", "0"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ApplyRounding(mustDec(tc.value), tc.mode)
			assertDecEqual(t, "ApplyRounding", got, mustDec(tc.want))
		})
	}
}

func TestCalculateLocalPriceAndLegacyEquivalence(t *testing.T) {
	tests := []struct {
		name        string
		upstream    string
		rate        string
		markup      string
		rounding    string
		want        string
		checkRetail bool
	}{
		{"usd to cny with markup", "1.00", "7.2", "50", "none", "10.80", true},
		{"rate 0 treated as 1", "10.00", "0", "50", "none", "15.00", true},
		{"negative rate treated as 1", "10.00", "-1", "50", "none", "15.00", true},
		{"ceil_int rounds up", "3.33", "7.2", "20", "ceil_int", "29.00", true},
		{"ceil_int exact integer", "5.00", "7.2", "25", "ceil_int", "45.00", true},
		{"ceil_tenth rounds up", "3.33", "7.2", "20", "ceil_tenth", "28.80", true},
		{"ceil_tenth exact tenth", "2.00", "7.2", "25", "ceil_tenth", "18.00", true},
		{"zero markup ignores ceil_int", "3.33", "7.2", "0", "ceil_int", "23.98", true},
		{"zero markup ignores ceil_tenth", "1.00", "7.35", "0", "ceil_tenth", "7.35", true},
		{"ceil_tenth fractional with 1% markup", "1.00", "7.34", "1", "ceil_tenth", "7.50", true},
		{"zero upstream returns zero", "0", "7.2", "20", "ceil_int", "0", true},
		{"negative upstream returns zero", "-5", "7.2", "20", "none", "0", true},
		{"legacy negative markup floors at zero", "5.00", "1", "-200", "none", "0", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			upstream := mustDec(tc.upstream)
			rate := mustDec(tc.rate)
			markup := mustDec(tc.markup)
			want := mustDec(tc.want)

			gotLocal := CalculateLocalPrice(upstream, rate, markup, tc.rounding)
			assertDecEqual(t, "CalculateLocalPrice", gotLocal, want)

			if tc.checkRetail {
				res := CalculateRetailPrice(PriceInput{
					UpstreamPrice: upstream,
					ExchangeRate:  rate,
					MarkupPercent: markup,
					RoundingMode:  tc.rounding,
				})
				assertDecEqual(t, "CalculateRetailPrice.FinalPrice", res.FinalPrice, want)
				assertDecEqual(t, "CalculateRetailPrice.BaseRetail", res.BaseRetail, want)
				assertDecEqual(t, "CalculateRetailPrice.DiscountRate", res.DiscountRate, mustDec("100"))
				if res.FloorApplied {
					t.Fatalf("expected FloorApplied=false when MinProfitPer30d is 0")
				}
			}
		})
	}
}

func TestCalculateRetailPriceProfitFloor(t *testing.T) {
	tests := []struct {
		name             string
		in               PriceInput
		wantLocalCost    string
		wantBaseRetail   string
		wantDiscountRate string
		wantFinalPrice   string
		wantMargin       string
		wantProfitPer30d string
		wantFloorApplied bool
	}{
		{
			name: "low-cost 30d node lifted by min profit floor",
			in: PriceInput{
				UpstreamPrice: mustDec("3.00"),
				ExchangeRate:  mustDec("7.2"),
				MarkupPercent: mustDec("20"),
				RoundingMode:  "none",
				DurationDays:  30,
				Policy:        Policy{MinProfitPer30d: mustDec("20")},
			},
			wantLocalCost:    "21.60",
			wantBaseRetail:   "41.60",
			wantDiscountRate: "100",
			wantFinalPrice:   "41.60",
			wantMargin:       "20.00",
			wantProfitPer30d: "20.00",
			wantFloorApplied: true,
		},
		{
			name: "high-cost high-markup 30d node stays on percentage markup",
			in: PriceInput{
				UpstreamPrice: mustDec("20.00"),
				ExchangeRate:  mustDec("7.2"),
				MarkupPercent: mustDec("25"),
				RoundingMode:  "none",
				DurationDays:  30,
				Policy:        Policy{MinProfitPer30d: mustDec("20")},
			},
			wantLocalCost:    "144.00",
			wantBaseRetail:   "180.00",
			wantDiscountRate: "100",
			wantFinalPrice:   "180.00",
			wantMargin:       "36.00",
			wantProfitPer30d: "36.00",
			wantFloorApplied: false,
		},
		{
			name: "markup equals floor does not mark FloorApplied",
			in: PriceInput{
				UpstreamPrice: mustDec("100.00"),
				ExchangeRate:  mustDec("1"),
				MarkupPercent: mustDec("20"),
				RoundingMode:  "none",
				DurationDays:  30,
				Policy:        Policy{MinProfitPer30d: mustDec("20")},
			},
			wantLocalCost:    "100.00",
			wantBaseRetail:   "120.00",
			wantDiscountRate: "100",
			wantFinalPrice:   "120.00",
			wantMargin:       "20.00",
			wantProfitPer30d: "20.00",
			wantFloorApplied: false,
		},
		{
			name: "zero markup with profit floor applies rounding mode",
			in: PriceInput{
				UpstreamPrice: mustDec("3.00"),
				ExchangeRate:  mustDec("7.2"),
				MarkupPercent: decimal.Zero,
				RoundingMode:  "ceil_int",
				DurationDays:  0,
				Policy:        Policy{MinProfitPer30d: mustDec("20")},
			},
			wantLocalCost:    "21.60",
			wantBaseRetail:   "42.00",
			wantDiscountRate: "100",
			wantFinalPrice:   "42.00",
			wantMargin:       "20.40",
			wantProfitPer30d: "20.40",
			wantFloorApplied: true,
		},
		{
			name: "negative policy MinProfitPer30d clamped to zero",
			in: PriceInput{
				UpstreamPrice: mustDec("3.00"),
				ExchangeRate:  mustDec("7.2"),
				MarkupPercent: mustDec("20"),
				RoundingMode:  "none",
				DurationDays:  30,
				Policy:        Policy{MinProfitPer30d: mustDec("-50")},
			},
			wantLocalCost:    "21.60",
			wantBaseRetail:   "25.92",
			wantDiscountRate: "100",
			wantFinalPrice:   "25.92",
			wantMargin:       "4.32",
			wantProfitPer30d: "4.32",
			wantFloorApplied: false,
		},
		{
			name: "non-multiple-of-30 duration avoids division rounding drift under ceil_int",
			in: PriceInput{
				UpstreamPrice: mustDec("10.00"),
				ExchangeRate:  mustDec("1"),
				MarkupPercent: mustDec("10"),
				RoundingMode:  "ceil_int",
				DurationDays:  20,
				Policy:        Policy{MinProfitPer30d: mustDec("30")},
			},
			wantLocalCost:    "10.00",
			wantBaseRetail:   "30.00",
			wantDiscountRate: "100",
			wantFinalPrice:   "30.00",
			wantMargin:       "20.00",
			wantProfitPer30d: "30.00",
			wantFloorApplied: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CalculateRetailPrice(tc.in)
			assertDecEqual(t, "LocalCost", got.LocalCost, mustDec(tc.wantLocalCost))
			assertDecEqual(t, "BaseRetail", got.BaseRetail, mustDec(tc.wantBaseRetail))
			assertDecEqual(t, "DiscountRate", got.DiscountRate, mustDec(tc.wantDiscountRate))
			assertDecEqual(t, "FinalPrice", got.FinalPrice, mustDec(tc.wantFinalPrice))
			assertDecEqual(t, "MarginAmount", got.MarginAmount, mustDec(tc.wantMargin))
			assertDecEqual(t, "ProfitPer30d", got.ProfitPer30d, mustDec(tc.wantProfitPer30d))
			if got.FloorApplied != tc.wantFloorApplied {
				t.Fatalf("FloorApplied = %v, want %v", got.FloorApplied, tc.wantFloorApplied)
			}
		})
	}
}

func TestCalculateRetailPriceScheme1B(t *testing.T) {
	discount85 := map[int]decimal.Decimal{360: mustDec("85")}

	tests := []struct {
		name             string
		in               PriceInput
		wantLocalCost    string
		wantBaseRetail   string
		wantDiscountRate string
		wantFinalPrice   string
		wantMargin       string
		wantProfitPer30d string
		wantFloorApplied bool
	}{
		{
			name: "360d upstream no discount with 85% site discount",
			in: PriceInput{
				UpstreamPrice:        mustDec("36.00"),
				Base30dUpstreamPrice: mustDec("3.00"),
				ExchangeRate:         mustDec("7.2"),
				MarkupPercent:        mustDec("20"),
				RoundingMode:         "none",
				DurationDays:         360,
				Policy: Policy{
					MinProfitPer30d:   mustDec("20"),
					DurationDiscounts: discount85,
				},
			},
			wantLocalCost:    "259.20",
			wantBaseRetail:   "499.20",
			wantDiscountRate: "85",
			wantFinalPrice:   "424.32",
			wantMargin:       "165.12",
			wantProfitPer30d: "13.76",
			wantFloorApplied: true,
		},
		{
			name: "360d upstream 83% off anchored to 30d prevents double discount",
			in: PriceInput{
				UpstreamPrice:        mustDec("30.00"),
				Base30dUpstreamPrice: mustDec("3.00"),
				ExchangeRate:         mustDec("7.2"),
				MarkupPercent:        mustDec("20"),
				RoundingMode:         "none",
				DurationDays:         360,
				Policy: Policy{
					MinProfitPer30d:   mustDec("20"),
					DurationDiscounts: discount85,
				},
			},
			wantLocalCost:    "216.00",
			wantBaseRetail:   "499.20",
			wantDiscountRate: "85",
			wantFinalPrice:   "424.32",
			wantMargin:       "208.32",
			wantProfitPer30d: "17.36",
			wantFloorApplied: true,
		},
		{
			name: "360d upstream 70% off anchored to 30d keeps same retail price",
			in: PriceInput{
				UpstreamPrice:        mustDec("25.20"),
				Base30dUpstreamPrice: mustDec("3.00"),
				ExchangeRate:         mustDec("7.2"),
				MarkupPercent:        mustDec("20"),
				RoundingMode:         "none",
				DurationDays:         360,
				Policy: Policy{
					MinProfitPer30d:   mustDec("20"),
					DurationDiscounts: discount85,
				},
			},
			wantLocalCost:    "181.44",
			wantBaseRetail:   "499.20",
			wantDiscountRate: "85",
			wantFinalPrice:   "424.32",
			wantMargin:       "242.88",
			wantProfitPer30d: "20.24",
			wantFloorApplied: true,
		},
		{
			name: "aggressive discount floored at actual local cost",
			in: PriceInput{
				UpstreamPrice:        mustDec("36.00"),
				Base30dUpstreamPrice: mustDec("3.00"),
				ExchangeRate:         mustDec("7.2"),
				MarkupPercent:        mustDec("20"),
				RoundingMode:         "none",
				DurationDays:         360,
				Policy: Policy{
					MinProfitPer30d:   mustDec("20"),
					DurationDiscounts: map[int]decimal.Decimal{360: mustDec("40")},
				},
			},
			wantLocalCost:    "259.20",
			wantBaseRetail:   "499.20",
			wantDiscountRate: "40",
			wantFinalPrice:   "259.20",
			wantMargin:       "0.00",
			wantProfitPer30d: "0.00",
			wantFloorApplied: true,
		},
		{
			name: "missing Base30dUpstreamPrice falls back to prorated upstream price",
			in: PriceInput{
				UpstreamPrice: mustDec("30.00"),
				ExchangeRate:  mustDec("7.2"),
				MarkupPercent: mustDec("20"),
				RoundingMode:  "none",
				DurationDays:  360,
				Policy: Policy{
					MinProfitPer30d:   mustDec("20"),
					DurationDiscounts: discount85,
				},
			},
			wantLocalCost:    "216.00",
			wantBaseRetail:   "456.00",
			wantDiscountRate: "85",
			wantFinalPrice:   "387.60",
			wantMargin:       "171.60",
			wantProfitPer30d: "14.30",
			wantFloorApplied: true,
		},
		{
			name: "no discount configured for 360d with upstream 83% off uses pure profit floor",
			in: PriceInput{
				UpstreamPrice:        mustDec("30.00"),
				Base30dUpstreamPrice: mustDec("3.00"),
				ExchangeRate:         mustDec("7.2"),
				MarkupPercent:        mustDec("20"),
				RoundingMode:         "none",
				DurationDays:         360,
				Policy: Policy{
					MinProfitPer30d: mustDec("20"),
				},
			},
			wantLocalCost:    "216.00",
			wantBaseRetail:   "456.00",
			wantDiscountRate: "100",
			wantFinalPrice:   "456.00",
			wantMargin:       "240.00",
			wantProfitPer30d: "20.00",
			wantFloorApplied: true,
		},
		{
			name: "discount rate 100 behaves as no discount",
			in: PriceInput{
				UpstreamPrice:        mustDec("30.00"),
				Base30dUpstreamPrice: mustDec("3.00"),
				ExchangeRate:         mustDec("7.2"),
				MarkupPercent:        mustDec("20"),
				RoundingMode:         "none",
				DurationDays:         360,
				Policy: Policy{
					MinProfitPer30d:   mustDec("20"),
					DurationDiscounts: map[int]decimal.Decimal{360: mustDec("100")},
				},
			},
			wantLocalCost:    "216.00",
			wantBaseRetail:   "456.00",
			wantDiscountRate: "100",
			wantFinalPrice:   "456.00",
			wantMargin:       "240.00",
			wantProfitPer30d: "20.00",
			wantFloorApplied: true,
		},
		{
			name: "ceil_int applied to P_30 and FinalPrice",
			in: PriceInput{
				UpstreamPrice:        mustDec("30.00"),
				Base30dUpstreamPrice: mustDec("3.00"),
				ExchangeRate:         mustDec("7.2"),
				MarkupPercent:        mustDec("20"),
				RoundingMode:         "ceil_int",
				DurationDays:         360,
				Policy: Policy{
					MinProfitPer30d:   mustDec("20"),
					DurationDiscounts: discount85,
				},
			},
			wantLocalCost:    "216.00",
			wantBaseRetail:   "504.00",
			wantDiscountRate: "85",
			wantFinalPrice:   "429.00",
			wantMargin:       "213.00",
			wantProfitPer30d: "17.75",
			wantFloorApplied: true,
		},
		{
			name: "ceil_tenth applied to P_30 and FinalPrice",
			in: PriceInput{
				UpstreamPrice:        mustDec("30.00"),
				Base30dUpstreamPrice: mustDec("3.004"),
				ExchangeRate:         mustDec("7.2"),
				MarkupPercent:        mustDec("20"),
				RoundingMode:         "ceil_tenth",
				DurationDays:         360,
				Policy: Policy{
					MinProfitPer30d:   mustDec("20"),
					DurationDiscounts: discount85,
				},
			},
			wantLocalCost:    "216.00",
			wantBaseRetail:   "500.40",
			wantDiscountRate: "85",
			wantFinalPrice:   "425.40",
			wantMargin:       "209.40",
			wantProfitPer30d: "17.45",
			wantFloorApplied: true,
		},
		{
			name: "zero markup with no floor and discount keeps cost30d rounded to 2 decimals",
			in: PriceInput{
				UpstreamPrice:        mustDec("36.00"),
				Base30dUpstreamPrice: mustDec("3.33"),
				ExchangeRate:         mustDec("7.2"),
				MarkupPercent:        decimal.Zero,
				RoundingMode:         "ceil_int",
				DurationDays:         360,
				Policy: Policy{
					DurationDiscounts: map[int]decimal.Decimal{360: mustDec("90")},
				},
			},
			wantLocalCost:    "259.20",
			wantBaseRetail:   "287.76",
			wantDiscountRate: "90",
			wantFinalPrice:   "260.00",
			wantMargin:       "0.80",
			wantProfitPer30d: "0.07",
			wantFloorApplied: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := CalculateRetailPrice(tc.in)
			assertDecEqual(t, "LocalCost", got.LocalCost, mustDec(tc.wantLocalCost))
			assertDecEqual(t, "BaseRetail", got.BaseRetail, mustDec(tc.wantBaseRetail))
			assertDecEqual(t, "DiscountRate", got.DiscountRate, mustDec(tc.wantDiscountRate))
			assertDecEqual(t, "FinalPrice", got.FinalPrice, mustDec(tc.wantFinalPrice))
			assertDecEqual(t, "MarginAmount", got.MarginAmount, mustDec(tc.wantMargin))
			assertDecEqual(t, "ProfitPer30d", got.ProfitPer30d, mustDec(tc.wantProfitPer30d))
			if got.FloorApplied != tc.wantFloorApplied {
				t.Fatalf("FloorApplied = %v, want %v", got.FloorApplied, tc.wantFloorApplied)
			}
		})
	}
}

func TestPolicyDurationDiscount(t *testing.T) {
	policy := Policy{
		DurationDiscounts: map[int]decimal.Decimal{
			60:  mustDec("95.5"),
			180: mustDec("100"),
			360: mustDec("0"),
			365: mustDec("-10"),
			720: mustDec("105"),
		},
	}

	if rate, ok := policy.DurationDiscount(60); !ok || !rate.Equal(mustDec("95.5")) {
		t.Fatalf("DurationDiscount(60) = (%s, %v), want (95.5, true)", rate, ok)
	}
	for _, days := range []int{0, -30, 30, 180, 360, 365, 720} {
		if rate, ok := policy.DurationDiscount(days); ok || !rate.IsZero() {
			t.Fatalf("DurationDiscount(%d) = (%s, %v), want (0, false)", days, rate, ok)
		}
	}
}

func TestValidateExtraConfig(t *testing.T) {
	validCases := []struct {
		name  string
		extra jsonmap.JSON
	}{
		{
			name:  "nil extra",
			extra: nil,
		},
		{
			name:  "unrelated extra only",
			extra: jsonmap.JSON{"language": "en"},
		},
		{
			name:  "nil static_ip_pricing",
			extra: jsonmap.JSON{"static_ip_pricing": nil},
		},
		{
			name: "full valid config with multipliers and discounts",
			extra: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"min_margin_percent":            15.5,
					"min_profit_per_30d":            20,
					"base_bandwidth_mbps":           10,
					"bandwidth_step_mbps":           5,
					"bandwidth_step_upstream_price": json.Number("2.5"),
					"duration_multipliers": map[string]any{
						"30":  1,
						"90":  2.85,
						"180": "5.4",
					},
					"duration_discounts": map[string]any{
						"60":  95,
						"180": "90.5",
						"360": json.Number("85"),
						"365": 100,
					},
				},
			},
		},
		{
			name: "zero optional thresholds and empty maps",
			extra: jsonmap.JSON{
				"static_ip_pricing": map[string]any{
					"min_margin_percent":            0,
					"min_profit_per_30d":            0,
					"base_bandwidth_mbps":           10,
					"bandwidth_step_mbps":           0,
					"bandwidth_step_upstream_price": 0,
					"duration_multipliers":          map[string]any{},
					"duration_discounts":            map[string]any{},
				},
			},
		},
	}

	for _, tc := range validCases {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			if err := ValidateExtraConfig(tc.extra); err != nil {
				t.Fatalf("ValidateExtraConfig() = %v, want nil", err)
			}
		})
	}

	invalidCases := []struct {
		name  string
		extra jsonmap.JSON
	}{
		{"static_ip_pricing not object", jsonmap.JSON{"static_ip_pricing": "bad"}},
		{"negative min_margin_percent", jsonmap.JSON{"static_ip_pricing": map[string]any{"min_margin_percent": -0.1}}},
		{"nan min_margin_percent", jsonmap.JSON{"static_ip_pricing": map[string]any{"min_margin_percent": math.NaN()}}},
		{"inf min_margin_percent", jsonmap.JSON{"static_ip_pricing": map[string]any{"min_margin_percent": math.Inf(1)}}},
		{"negative min_profit_per_30d", jsonmap.JSON{"static_ip_pricing": map[string]any{"min_profit_per_30d": -1}}},
		{"non-numeric min_profit_per_30d", jsonmap.JSON{"static_ip_pricing": map[string]any{"min_profit_per_30d": "abc"}}},
		{"nan min_profit_per_30d", jsonmap.JSON{"static_ip_pricing": map[string]any{"min_profit_per_30d": math.NaN()}}},
		{"inf min_profit_per_30d", jsonmap.JSON{"static_ip_pricing": map[string]any{"min_profit_per_30d": math.Inf(-1)}}},
		{"zero base_bandwidth_mbps", jsonmap.JSON{"static_ip_pricing": map[string]any{"base_bandwidth_mbps": 0}}},
		{"negative base_bandwidth_mbps", jsonmap.JSON{"static_ip_pricing": map[string]any{"base_bandwidth_mbps": -10}}},
		{"fractional base_bandwidth_mbps", jsonmap.JSON{"static_ip_pricing": map[string]any{"base_bandwidth_mbps": 10.5}}},
		{"nan base_bandwidth_mbps", jsonmap.JSON{"static_ip_pricing": map[string]any{"base_bandwidth_mbps": math.NaN()}}},
		{"negative bandwidth_step_mbps", jsonmap.JSON{"static_ip_pricing": map[string]any{"bandwidth_step_mbps": -5}}},
		{"fractional bandwidth_step_mbps", jsonmap.JSON{"static_ip_pricing": map[string]any{"bandwidth_step_mbps": 2.5}}},
		{"negative bandwidth_step_upstream_price", jsonmap.JSON{"static_ip_pricing": map[string]any{"bandwidth_step_upstream_price": -1}}},
		{"duration_multipliers not object", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_multipliers": []int{1, 2}}}},
		{"duration_multipliers zero key", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_multipliers": map[string]any{"0": 1}}}},
		{"duration_multipliers negative key", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_multipliers": map[string]any{"-30": 1}}}},
		{"duration_multipliers non-canonical key", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_multipliers": map[string]any{"030": 1}}}},
		{"duration_multipliers zero value", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_multipliers": map[string]any{"30": 0}}}},
		{"duration_discounts not object", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_discounts": []int{85}}}},
		{"duration_discounts zero key", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_discounts": map[string]any{"0": 90}}}},
		{"duration_discounts negative key", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_discounts": map[string]any{"-60": 90}}}},
		{"duration_discounts non-int key", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_discounts": map[string]any{"60d": 90}}}},
		{"duration_discounts non-canonical key", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_discounts": map[string]any{"060": 90}}}},
		{"duration_discounts zero value", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_discounts": map[string]any{"60": 0}}}},
		{"duration_discounts negative value", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_discounts": map[string]any{"60": -10}}}},
		{"duration_discounts over 100", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_discounts": map[string]any{"60": 100.01}}}},
		{"duration_discounts nan value", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_discounts": map[string]any{"60": math.NaN()}}}},
		{"duration_discounts inf value", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_discounts": map[string]any{"60": math.Inf(1)}}}},
		{"duration_discounts string non-numeric", jsonmap.JSON{"static_ip_pricing": map[string]any{"duration_discounts": map[string]any{"60": "bad"}}}},
	}

	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			err := ValidateExtraConfig(tc.extra)
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("ValidateExtraConfig() = %v, want ErrInvalidConfig", err)
			}
		})
	}
}

func TestParseExtraConfig(t *testing.T) {
	t.Run("defaults when empty", func(t *testing.T) {
		got := ParseExtraConfig(nil)
		if got.BaseBandwidthMbps != 10 {
			t.Fatalf("BaseBandwidthMbps = %d, want 10", got.BaseBandwidthMbps)
		}
		if got.DurationMultipliers == nil || got.DurationDiscounts == nil {
			t.Fatalf("expected non-nil maps in default Policy")
		}
		assertDecEqual(t, "MinProfitPer30d", got.MinProfitPer30d, decimal.Zero)
		assertDecEqual(t, "MinMarginPercent", got.MinMarginPercent, decimal.Zero)
	})

	t.Run("parses valid values and rounds thresholds", func(t *testing.T) {
		extra := jsonmap.JSON{
			"static_ip_pricing": map[string]any{
				"min_margin_percent":            "12.346",
				"min_profit_per_30d":            20.126,
				"base_bandwidth_mbps":           20,
				"bandwidth_step_mbps":           10,
				"bandwidth_step_upstream_price": "1.75",
				"duration_multipliers": map[string]any{
					"30":  1,
					"90":  "2.85",
					"090": 9,
					"180": -1,
				},
				"duration_discounts": map[string]any{
					"60":  95,
					"180": "90.5",
					"360": 85,
					"365": 100,
					"060": 50,
					"720": 101,
					"900": 0,
					"999": math.NaN(),
				},
			},
		}

		got := ParseExtraConfig(extra)
		if got.BaseBandwidthMbps != 20 {
			t.Fatalf("BaseBandwidthMbps = %d, want 20", got.BaseBandwidthMbps)
		}
		if got.BandwidthStepMbps != 10 {
			t.Fatalf("BandwidthStepMbps = %d, want 10", got.BandwidthStepMbps)
		}
		assertDecEqual(t, "BandwidthStepUpstreamPrice", got.BandwidthStepUpstreamPrice, mustDec("1.75"))
		assertDecEqual(t, "MinMarginPercent", got.MinMarginPercent, mustDec("12.35"))
		assertDecEqual(t, "MinProfitPer30d", got.MinProfitPer30d, mustDec("20.13"))

		if len(got.DurationMultipliers) != 2 {
			t.Fatalf("DurationMultipliers len = %d, want 2 (%v)", len(got.DurationMultipliers), got.DurationMultipliers)
		}
		assertDecEqual(t, "DurationMultipliers[90]", got.DurationMultipliers[90], mustDec("2.85"))

		if len(got.DurationDiscounts) != 4 {
			t.Fatalf("DurationDiscounts len = %d, want 4 (%v)", len(got.DurationDiscounts), got.DurationDiscounts)
		}
		assertDecEqual(t, "DurationDiscounts[60]", got.DurationDiscounts[60], mustDec("95"))
		assertDecEqual(t, "DurationDiscounts[180]", got.DurationDiscounts[180], mustDec("90.5"))
		assertDecEqual(t, "DurationDiscounts[360]", got.DurationDiscounts[360], mustDec("85"))
		assertDecEqual(t, "DurationDiscounts[365]", got.DurationDiscounts[365], mustDec("100"))
		if _, ok := got.DurationDiscount(365); ok {
			t.Fatalf("expected DurationDiscount(365) to be false for rate=100")
		}
	})
}
