package staticippricing

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/dujiao-next/internal/shared/jsonmap"
)

func TestParseProxyCheapConfigDefaultsAndNormalization(t *testing.T) {
	def := ParseProxyCheapConfig(nil)
	wantDefault := ProxyCheapConfig{
		Services: []ProxyCheapServiceSelection{
			{ServiceID: ProxyCheapServiceResidentialIPv4, PlanID: "standard"},
		},
		LocationGranularity: ProxyCheapGranularityCountry,
		PeriodsMonths:       []int{1, 2, 3},
	}
	if !reflect.DeepEqual(def, wantDefault) {
		t.Fatalf("ParseProxyCheapConfig(nil) = %+v, want %+v", def, wantDefault)
	}

	extra := jsonmap.JSON{
		"proxy_cheap": map[string]any{
			"services": []any{
				map[string]any{"service_id": "static-residential-ipv4", "plan_id": "premium"},
				map[string]any{"service_id": "dedicated-mobile", "plan_id": "dedicated"},
				map[string]any{"service_id": "dedicated-mobile", "plan_id": "premium"},
			},
			"countries":            []any{" us ", "de", "US"},
			"location_granularity": "city",
			"city_countries":       []any{"us"},
			"periods_months":       []any{float64(6), float64(1), float64(3), float64(1)},
			"coupon_code":          "  SAVE10  ",
		},
	}
	if err := ValidateProxyCheapConfig(extra); err != nil {
		t.Fatalf("ValidateProxyCheapConfig unexpected error: %v", err)
	}
	parsed := ParseProxyCheapConfig(extra)
	want := ProxyCheapConfig{
		Services: []ProxyCheapServiceSelection{
			{ServiceID: ProxyCheapServiceResidentialIPv4, PlanID: "premium"},
			{ServiceID: ProxyCheapServiceDedicatedMobile, PlanID: "dedicated"},
			{ServiceID: ProxyCheapServiceDedicatedMobile, PlanID: "premium"},
		},
		Countries:           []string{"US", "DE"},
		LocationGranularity: ProxyCheapGranularityCity,
		CityCountries:       []string{"US"},
		PeriodsMonths:       []int{1, 3, 6},
		CouponCode:          "SAVE10",
	}
	if !reflect.DeepEqual(parsed, want) {
		t.Fatalf("ParseProxyCheapConfig = %+v, want %+v", parsed, want)
	}
}

func TestValidateProxyCheapConfigRejectsInvalidInputs(t *testing.T) {
	cases := []struct {
		name  string
		extra jsonmap.JSON
	}{
		{
			name:  "non-map proxy_cheap",
			extra: jsonmap.JSON{"proxy_cheap": "bad"},
		},
		{
			name: "empty services",
			extra: jsonmap.JSON{
				"proxy_cheap": map[string]any{"services": []any{}},
			},
		},
		{
			name: "unsupported service ipv6",
			extra: jsonmap.JSON{
				"proxy_cheap": map[string]any{
					"services": []any{map[string]any{"service_id": "static-datacenter-ipv6", "plan_id": "standard"}},
				},
			},
		},
		{
			name: "invalid plan for dedicated-mobile",
			extra: jsonmap.JSON{
				"proxy_cheap": map[string]any{
					"services": []any{map[string]any{"service_id": "dedicated-mobile", "plan_id": "basic"}},
				},
			},
		},
		{
			name: "duplicate service plan pair",
			extra: jsonmap.JSON{
				"proxy_cheap": map[string]any{
					"services": []any{
						map[string]any{"service_id": "static-residential-ipv4", "plan_id": "standard"},
						map[string]any{"service_id": "static-residential-ipv4", "plan_id": "standard"},
					},
				},
			},
		},
		{
			name: "invalid granularity",
			extra: jsonmap.JSON{
				"proxy_cheap": map[string]any{"location_granularity": "region"},
			},
		},
		{
			name: "city granularity without city_countries",
			extra: jsonmap.JSON{
				"proxy_cheap": map[string]any{"location_granularity": "city"},
			},
		},
		{
			name: "city granularity with empty city_countries",
			extra: jsonmap.JSON{
				"proxy_cheap": map[string]any{
					"location_granularity": "city",
					"city_countries":       []any{},
				},
			},
		},
		{
			name: "invalid country code",
			extra: jsonmap.JSON{
				"proxy_cheap": map[string]any{"countries": []any{"USA"}},
			},
		},
		{
			name: "period zero",
			extra: jsonmap.JSON{
				"proxy_cheap": map[string]any{"periods_months": []any{0}},
			},
		},
		{
			name: "period over 12",
			extra: jsonmap.JSON{
				"proxy_cheap": map[string]any{"periods_months": []any{13}},
			},
		},
		{
			name: "period fractional",
			extra: jsonmap.JSON{
				"proxy_cheap": map[string]any{"periods_months": []any{1.5}},
			},
		},
		{
			name: "empty periods",
			extra: jsonmap.JSON{
				"proxy_cheap": map[string]any{"periods_months": []any{}},
			},
		},
		{
			name: "coupon too long",
			extra: jsonmap.JSON{
				"proxy_cheap": map[string]any{"coupon_code": strings.Repeat("A", 65)},
			},
		},
		{
			name: "coupon non-string",
			extra: jsonmap.JSON{
				"proxy_cheap": map[string]any{"coupon_code": 123},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateProxyCheapConfig(tc.extra)
			if !errors.Is(err, ErrInvalidProxyCheapConfig) {
				t.Fatalf("ValidateProxyCheapConfig(%s) = %v, want ErrInvalidProxyCheapConfig", tc.name, err)
			}
		})
	}
}

func TestProxyCheapServiceTier(t *testing.T) {
	if got := ProxyCheapServiceTier("basic"); got != "basic" {
		t.Fatalf("basic tier = %q", got)
	}
	if got := ProxyCheapServiceTier("standard"); got != "dedicated" {
		t.Fatalf("standard tier = %q", got)
	}
	if got := ProxyCheapServiceTier("dedicated"); got != "dedicated" {
		t.Fatalf("dedicated tier = %q", got)
	}
	if got := ProxyCheapServiceTier("premium"); got != "premium" {
		t.Fatalf("premium tier = %q", got)
	}
	if got := ProxyCheapServiceTier("unknown"); got != "" {
		t.Fatalf("unknown tier = %q", got)
	}
}
