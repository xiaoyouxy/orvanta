package geodisplay

import "testing"

func TestCountryNameAndCanonicalOverrides(t *testing.T) {
	cases := []struct {
		code   string
		locale string
		want   string
	}{
		{"US", LocaleZhCN, "美国"},
		{"us", LocaleZhTW, "美國"},
		{"US", LocaleEnUS, "United States"},
		{"UK", LocaleZhCN, "英国"},
		{"GB", LocaleEnUS, "United Kingdom"},
		{"HK", LocaleZhCN, "中国香港"},
		{"HK", LocaleZhTW, "中國香港"},
		{"HK", LocaleEnUS, "Hong Kong"},
		{"TW", LocaleZhCN, "中国台湾"},
		{"TW", LocaleZhTW, "中國台灣"},
		{"TW", LocaleEnUS, "Taiwan"},
		{"MO", LocaleZhCN, "中国澳门"},
		{"MO", LocaleZhTW, "中國澳門"},
		{"MO", LocaleEnUS, "Macao"},
		{"KR", LocaleZhTW, "韓國"},
		{"AE", LocaleZhTW, "阿聯酋"},
		{"AU", LocaleZhTW, "澳洲"},
		{"CZ", LocaleZhCN, "捷克"},
		{"RO", LocaleZhCN, "罗马尼亚"},
		{"PT", LocaleEnUS, "Portugal"},
	}

	for _, tc := range cases {
		if got := CountryName(tc.code, tc.locale); got != tc.want {
			t.Errorf("CountryName(%q, %q) = %q, want %q", tc.code, tc.locale, got, tc.want)
		}
	}
}

func TestInvalidAndNonCountryCodesReturnEmpty(t *testing.T) {
	for _, code := range []string{"", "ZZ", "QO", "EU", "EN", "OT", "A1", "CUSTOM", "XX", "AA"} {
		if _, ok := LookupCountry(code); ok {
			t.Errorf("LookupCountry(%q) expected false", code)
		}
		if got := CountryName(code, LocaleZhCN); got != "" {
			t.Errorf("CountryName(%q) = %q, want empty", code, got)
		}
	}
}

func TestResolveCountryNamePreservesCustomAndLocalizesStandard(t *testing.T) {
	if got := ResolveCountryName("US", "美国（原生住宅）", LocaleZhCN); got != "美国（原生住宅）" {
		t.Fatalf("custom operator label overwritten: got %q", got)
	}
	if got := ResolveCountryName("US", "United States", LocaleZhCN); got != "美国" {
		t.Fatalf("standard English name should localize in zh-CN: got %q", got)
	}
	if got := ResolveCountryName("US", "USA", LocaleZhTW); got != "美國" {
		t.Fatalf("standard alias should localize in zh-TW: got %q", got)
	}
	if got := ResolveCountryName("CZ", "Czechia", LocaleZhCN); got != "捷克" {
		t.Fatalf("non-catalog English name should localize in zh-CN: got %q", got)
	}
	if got := ResolveCountryName("US", "US", LocaleZhCN); got != "美国" {
		t.Fatalf("bare code name should localize in zh-CN: got %q", got)
	}
	if got := ResolveCountryName("ZZ", "", LocaleZhCN); got != "ZZ" {
		t.Fatalf("unknown code should fall back to ZZ: got %q", got)
	}
	if got := ResolveCountryName("CUSTOM", "美西专线", LocaleZhCN); got != "美西专线" {
		t.Fatalf("custom non-ISO code should preserve explicit name: got %q", got)
	}
}

func TestFormatRegionAndRandomCity(t *testing.T) {
	if got := FormatRegion("US", "", "RANDOM", "", LocaleZhCN); got != "美国 / 随机城市" {
		t.Fatalf("got %q", got)
	}
	if got := FormatRegion("US", "United States", "RANDOM", "RANDOM", LocaleZhTW); got != "美國 / 隨機城市" {
		t.Fatalf("got %q", got)
	}
	if got := FormatRegion("GB", "", "RANDOM", "", LocaleEnUS); got != "United Kingdom / Random City" {
		t.Fatalf("got %q", got)
	}
	if got := FormatRegion("SG", "", "SIN", "新加坡", LocaleZhCN); got != "新加坡" {
		t.Fatalf("expected deduplicated Singapore, got %q", got)
	}
	if got := FormatRegion("US", "", "", "", LocaleZhCN); got != "美国" {
		t.Fatalf("got %q", got)
	}
}
