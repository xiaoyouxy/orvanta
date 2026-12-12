package domain

import (
	"testing"

	"github.com/dujiao-next/internal/shared/geodisplay"
)

func TestParseSpecKey(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want ParsedSpecKey
	}{
		{
			name: "4-segment lowercase m",
			raw:  "res_pro:us:lax:10m",
			want: ParsedSpecKey{LineCode: "res_pro", CountryCode: "US", CityCode: "LAX", BandwidthMbps: 10, Valid: true},
		},
		{
			name: "4-segment uppercase M with spaces",
			raw:  "  DC_STD : jp : tyo : 100M ",
			want: ParsedSpecKey{LineCode: "dc_std", CountryCode: "JP", CityCode: "TYO", BandwidthMbps: 100, Valid: true},
		},
		{
			name: "4-segment optional m omitted and zero bandwidth",
			raw:  "res_basic:AU:RANDOM:0",
			want: ParsedSpecKey{LineCode: "res_basic", CountryCode: "AU", CityCode: "RANDOM", BandwidthMbps: 0, Valid: true},
		},
		{
			name: "legacy 6-segment without trailing m",
			raw:  "staticresidential:NA:US:NYC:1:10",
			want: ParsedSpecKey{CountryCode: "US", CityCode: "NYC", BandwidthMbps: 10, Valid: true},
		},
		{
			name: "legacy 6-segment with trailing M and lowercase geo",
			raw:  "staticdatacenter:AP:jp:osa:0:50M",
			want: ParsedSpecKey{CountryCode: "JP", CityCode: "OSA", BandwidthMbps: 50, Valid: true},
		},
		{
			name: "legacy 6-segment with empty city",
			raw:  "staticresidential:NA:AU::1:0",
			want: ParsedSpecKey{CountryCode: "AU", CityCode: "", BandwidthMbps: 0, Valid: true},
		},
		{
			name: "malformed empty",
			raw:  "   ",
			want: ParsedSpecKey{},
		},
		{
			name: "malformed too few segments",
			raw:  "res_pro:US:LAX",
			want: ParsedSpecKey{},
		},
		{
			name: "malformed five segments",
			raw:  "a:b:c:d:e",
			want: ParsedSpecKey{},
		},
		{
			name: "malformed missing line code in 4-segment",
			raw:  ":US:LAX:10m",
			want: ParsedSpecKey{},
		},
		{
			name: "malformed missing country in 4-segment",
			raw:  "res_pro::LAX:10m",
			want: ParsedSpecKey{},
		},
		{
			name: "malformed missing country in 6-segment",
			raw:  "staticresidential:NA::LAX:1:10",
			want: ParsedSpecKey{},
		},
		{
			name: "malformed negative bandwidth",
			raw:  "res_pro:US:LAX:-10m",
			want: ParsedSpecKey{},
		},
		{
			name: "malformed non-numeric bandwidth",
			raw:  "res_pro:US:LAX:abcm",
			want: ParsedSpecKey{},
		},
		{
			name: "malformed bare m bandwidth",
			raw:  "res_pro:US:LAX:m",
			want: ParsedSpecKey{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseSpecKey(tc.raw)
			if got != tc.want {
				t.Fatalf("ParseSpecKey(%q) = %+v, want %+v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestParseSKUCode(t *testing.T) {
	tests := []struct {
		name        string
		raw         string
		wantCountry string
		wantCity    string
		wantBW      int
		wantDays    int
		wantOK      bool
	}{
		{
			name:        "with bandwidth",
			raw:         "US-LAX-10M-30D",
			wantCountry: "US",
			wantCity:    "LAX",
			wantBW:      10,
			wantDays:    30,
			wantOK:      true,
		},
		{
			name:        "lowercase with bandwidth",
			raw:         " jp-tyo-100m-90d ",
			wantCountry: "JP",
			wantCity:    "TYO",
			wantBW:      100,
			wantDays:    90,
			wantOK:      true,
		},
		{
			name:        "without bandwidth",
			raw:         "JP-RANDOM-90D",
			wantCountry: "JP",
			wantCity:    "RANDOM",
			wantBW:      0,
			wantDays:    90,
			wantOK:      true,
		},
		{
			name:   "missing D suffix",
			raw:    "US-LAX-10M-30",
			wantOK: false,
		},
		{
			name:   "missing M suffix",
			raw:    "US-LAX-10-30D",
			wantOK: false,
		},
		{
			name:   "zero duration days",
			raw:    "US-LAX-10M-0D",
			wantOK: false,
		},
		{
			name:   "empty country",
			raw:    "-LAX-30D",
			wantOK: false,
		},
		{
			name:   "empty string",
			raw:    "",
			wantOK: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			country, city, bw, days, ok := ParseSKUCode(tc.raw)
			if ok != tc.wantOK || country != tc.wantCountry || city != tc.wantCity || bw != tc.wantBW || days != tc.wantDays {
				t.Fatalf(
					"ParseSKUCode(%q) = (%q, %q, %d, %d, %v), want (%q, %q, %d, %d, %v)",
					tc.raw, country, city, bw, days, ok, tc.wantCountry, tc.wantCity, tc.wantBW, tc.wantDays, tc.wantOK,
				)
			}
		})
	}
}

func TestGeoCatalogLookupCountryCode(t *testing.T) {
	geo := DefaultGeoCatalog()

	hitCases := map[string]string{
		"US":            "US",
		"us":            "US",
		"USA":           "US",
		"United States": "US",
		"美国":            "US",
		"美國":            "US",
		"Australia":     "AU",
		"澳大利亚":          "AU",
		"日本":            "JP",
		"Japan":         "JP",
	}
	for input, want := range hitCases {
		got, ok := geo.LookupCountryCode(input)
		if !ok || got != want {
			t.Fatalf("LookupCountryCode(%q) = (%q, %v), want (%q, true)", input, got, ok, want)
		}
	}

	missCases := []string{"", "   ", "res_test", "US:LAX", "ZZ", "NotACountry", "AustraliaX"}
	for _, input := range missCases {
		got, ok := geo.LookupCountryCode(input)
		if ok || got != "" {
			t.Fatalf("LookupCountryCode(%q) = (%q, %v), want (\"\", false)", input, got, ok)
		}
	}
}

func TestGeoCatalogCountriesDefensiveCopy(t *testing.T) {
	geo := DefaultGeoCatalog()
	first := geo.Countries()
	if len(first) == 0 {
		t.Fatalf("expected non-empty catalog countries")
	}

	usIdx := -1
	for i, c := range first {
		if c.Code == "US" {
			usIdx = i
			break
		}
	}
	if usIdx < 0 {
		t.Fatalf("expected US in catalog countries")
	}
	if len(first[usIdx].Cities) == 0 {
		t.Fatalf("expected US cities in catalog")
	}

	first[usIdx].Code = "MUTATED"
	first[usIdx].Name["zh-CN"] = "MUTATED"
	if len(first[usIdx].Aliases) > 0 {
		first[usIdx].Aliases[0] = "MUTATED"
	}
	first[usIdx].Cities[0].Code = "MUTATED"
	first[usIdx].Cities[0].Name["zh-CN"] = "MUTATED"

	second := geo.Countries()
	if second[usIdx].Code != "US" {
		t.Fatalf("catalog country code mutated: %s", second[usIdx].Code)
	}
	if second[usIdx].Name["zh-CN"] != "美国" {
		t.Fatalf("catalog country name mutated: %v", second[usIdx].Name["zh-CN"])
	}
	if len(second[usIdx].Aliases) > 0 && second[usIdx].Aliases[0] == "MUTATED" {
		t.Fatalf("catalog country aliases mutated")
	}
	if second[usIdx].Cities[0].Code == "MUTATED" || second[usIdx].Cities[0].Name["zh-CN"] == "MUTATED" {
		t.Fatalf("catalog city mutated: %+v", second[usIdx].Cities[0])
	}
}

func TestGeoCatalogAndGeoDisplayParityAndNonCatalogFallback(t *testing.T) {
	geo := DefaultGeoCatalog()
	for _, c := range geo.Countries() {
		displayNames, ok := geodisplay.LookupCountry(c.Code)
		if !ok {
			t.Fatalf("catalog country %q missing from geodisplay", c.Code)
		}
		for _, loc := range []string{"zh-CN", "zh-TW", "en-US"} {
			want, _ := c.Name[loc].(string)
			if displayNames[loc] != want {
				t.Errorf("parity mismatch for %s[%s]: geodisplay=%q catalog=%q", c.Code, loc, displayNames[loc], want)
			}
		}
	}

	_, czName, _ := geo.ResolveCountryMeta("CZ", "Czechia")
	if czName["zh-CN"] != "捷克" || czName["zh-TW"] != "捷克" || czName["en-US"] != "Czechia" {
		t.Fatalf("expected trilingual ISO fallback for CZ even with English fallbackName, got %+v", czName)
	}
	if !geo.HasKnownCountryName("CZ") {
		t.Fatal("expected HasKnownCountryName(CZ) to be true")
	}

	_, moName, _ := geo.ResolveCountryMeta("MO", "")
	if moName["zh-CN"] != "中国澳门" || moName["zh-TW"] != "中國澳門" || moName["en-US"] != "Macao" {
		t.Fatalf("expected canonical MO names, got %+v", moName)
	}

	_, zzName, _ := geo.ResolveCountryMeta("ZZ", "")
	if zzName["zh-CN"] != "ZZ" || zzName["en-US"] != "ZZ" {
		t.Fatalf("expected unknown code ZZ to remain ZZ, got %+v", zzName)
	}
	if geo.HasKnownCountryName("ZZ") {
		t.Fatal("expected HasKnownCountryName(ZZ) to be false")
	}
}
