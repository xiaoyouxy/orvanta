package integrationtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/dujiao-next/internal/constants"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	staticipdomain "github.com/dujiao-next/internal/modules/staticip/domain"
	staticipsupplyapp "github.com/dujiao-next/internal/modules/staticipsupply/application"
	staticipsupplycontract "github.com/dujiao-next/internal/modules/staticipsupply/contract"
	staticipsupplydomain "github.com/dujiao-next/internal/modules/staticipsupply/domain"
	staticipsupplyhttp "github.com/dujiao-next/internal/modules/staticipsupply/transport/http"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

func TestAdminListRoutesSpecDisplayAndCountryFilter(t *testing.T) {
	f := newSupplyFixture(t)
	connID := f.seedConnection(t, "RouteConn", constants.ConnectionProtocolIPDeep, 7.2, 50, true)

	line, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_disp",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "静态住宅展示", "zh-TW": "靜態住宅展示", "en-US": "Static Residential Display"},
	})
	if err != nil {
		t.Fatalf("create product line: %v", err)
	}

	usSKU := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "US-LAX-10M-30D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code":   "US",
			"city_code":      "LAX",
			"bandwidth_mbps": 10,
			"duration_days":  30,
			"renew_spec_key": "res_disp:US:LAX:10m",
			"pricing_mode":   "auto",
		},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("36.00")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("24.00")),
		IsActive:        true,
	}
	jpSKU := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "JP-TYO-20M-90D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code":   "JP",
			"city_code":      "TYO",
			"bandwidth_mbps": 20,
			"duration_days":  90,
			"renew_spec_key": "res_disp:JP:TYO:20m",
			"pricing_mode":   "fixed",
		},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("98.00")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("60.00")),
		IsActive:        true,
	}
	for _, sku := range []*productdomain.ProductSKU{usSKU, jpSKU} {
		if err := f.db.Create(sku).Error; err != nil {
			t.Fatalf("create sku %s: %v", sku.SKUCode, err)
		}
	}

	price := decimal.RequireFromString("4.00")
	if _, err := f.svc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       usSKU.ID,
		ConnectionID:     connID,
		ProviderOfferKey: "offer:us:lax:30",
		RenewSpecKey:     "res_disp:US:LAX:10m",
		ProviderSpec:     jsonmap.JSON{"setmeal_id": "30"},
		UpstreamPrice:    &price,
	}); err != nil {
		t.Fatalf("upsert US route: %v", err)
	}
	if _, err := f.svc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       jpSKU.ID,
		ConnectionID:     connID,
		ProviderOfferKey: "offer:jp:tyo:90",
		RenewSpecKey:     "res_disp:JP:TYO:20m",
		ProviderSpec:     jsonmap.JSON{"setmeal_id": "90"},
		UpstreamPrice:    &price,
	}); err != nil {
		t.Fatalf("upsert JP route: %v", err)
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	adminGroup := router.Group("/api/v1/admin")
	staticipsupplyhttp.RegisterAdminRoutes(adminGroup, staticipsupplyhttp.NewAdminHandler(f.svc))

	doGet := func(path string) []staticipsupplycontract.RouteAdminView {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d body=%s", path, rec.Code, rec.Body.String())
		}
		var env struct {
			Data []staticipsupplycontract.RouteAdminView `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return env.Data
	}

	all := doGet("/api/v1/admin/static-ips/routes")
	if len(all) != 2 {
		t.Fatalf("expected 2 routes, got %d", len(all))
	}

	byISO := doGet("/api/v1/admin/static-ips/routes?country_code=us")
	if len(byISO) != 1 {
		t.Fatalf("country_code=us returned %d routes, want 1", len(byISO))
	}
	us := byISO[0]
	if us.ProductLineName["zh-CN"] != "静态住宅展示" || us.ProductLineName["en-US"] != "Static Residential Display" {
		t.Fatalf("unexpected product_line_name: %+v", us.ProductLineName)
	}
	if us.CountryCode != "US" || us.CountryName["zh-CN"] != "美国" || us.CountryName["en-US"] != "United States" {
		t.Fatalf("unexpected country display: code=%s name=%+v", us.CountryCode, us.CountryName)
	}
	if us.CityCode != "LAX" || us.CityName["zh-CN"] != "洛杉矶" || us.CityName["en-US"] != "Los Angeles" {
		t.Fatalf("unexpected city display: code=%s name=%+v", us.CityCode, us.CityName)
	}
	if us.BandwidthMbps != 10 || us.DurationDays != 30 {
		t.Fatalf("unexpected bandwidth/duration: bw=%d days=%d", us.BandwidthMbps, us.DurationDays)
	}

	byLocalized := doGet("/api/v1/admin/static-ips/routes?country_code=" + url.QueryEscape("日本"))
	if len(byLocalized) != 1 || byLocalized[0].CountryCode != "JP" || byLocalized[0].CityCode != "TYO" || byLocalized[0].BandwidthMbps != 20 || byLocalized[0].DurationDays != 90 {
		t.Fatalf("country_code=日本 returned unexpected routes: %+v", byLocalized)
	}
	if byLocalized[0].CountryName["zh-CN"] != "日本" || byLocalized[0].CityName["zh-CN"] != "东京" {
		t.Fatalf("unexpected JP localized names: country=%+v city=%+v", byLocalized[0].CountryName, byLocalized[0].CityName)
	}

	byUnknown := doGet("/api/v1/admin/static-ips/routes?country_code=" + url.QueryEscape("不存在的国家"))
	if len(byUnknown) != 0 {
		t.Fatalf("unrecognized non-ASCII country_code should return 0 routes, got %d", len(byUnknown))
	}
}

func TestAdminListRoutesSpecDisplayFallbackOrder(t *testing.T) {
	f := newSupplyFixture(t)
	connID := f.seedConnection(t, "FallbackConn", constants.ConnectionProtocolIPDeep, 7.0, 50, true)

	line, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_fb",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "回退测试线", "zh-TW": "回退測試線", "en-US": "Fallback Line"},
	})
	if err != nil {
		t.Fatalf("create product line: %v", err)
	}

	sku := &productdomain.ProductSKU{
		ProductID:       line.LocalProductID,
		SKUCode:         "PT-OPO-15M-60D",
		SpecValuesJSON:  jsonmap.JSON{},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("55.00")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("35.00")),
		IsActive:        true,
	}
	if err := f.db.Create(sku).Error; err != nil {
		t.Fatalf("create sku: %v", err)
	}
	if err := f.db.Create(&staticipsupplydomain.SKURoute{
		LocalSKUID:       sku.ID,
		ConnectionID:     connID,
		ProviderOfferKey: "fb:pt:opo:60",
		RenewSpecKey:     "res_fb:PT:OPO:15m",
		ProviderSpecJSON: jsonmap.JSON{"country_name": "葡萄牙", "city_name": "波尔图"},
		UpstreamPrice:    money.FromDecimal(decimal.RequireFromString("5.00")),
		UpstreamCurrency: "USD",
		StockStatus:      staticipsupplydomain.StockStatusInStock,
		Priority:         100,
		RouteStatus:      staticipsupplydomain.RouteStatusActive,
	}).Error; err != nil {
		t.Fatalf("create route: %v", err)
	}

	views, total, err := f.svc.ListRoutes(staticipsupplycontract.RouteListFilter{ProductLineID: line.ID})
	if err != nil {
		t.Fatalf("ListRoutes: %v", err)
	}
	if total != 1 || len(views) != 1 {
		t.Fatalf("expected 1 route, got total=%d len=%d", total, len(views))
	}
	got := views[0]
	if got.CountryCode != "PT" || got.CountryName["zh-CN"] != "葡萄牙" || got.CityCode != "OPO" || got.CityName["zh-CN"] != "波尔图" || got.BandwidthMbps != 15 || got.DurationDays != 60 {
		t.Fatalf("unexpected fallback spec display: %+v", got)
	}
}

func TestAdminListRenewPlansSpecDisplayAndFilters(t *testing.T) {
	f := newRepriceFixture(t)
	connID := f.seedConnection(t, "RenewConn", constants.ConnectionProtocolIPDeep, 7.0, 50, true)

	line, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_renew",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "续费住宅线", "zh-TW": "續費住宅線", "en-US": "Renew Residential"},
	})
	if err != nil {
		t.Fatalf("create product line: %v", err)
	}

	plans := []*staticipdomain.RenewPlan{
		{
			ConnectionID:     connID,
			LocalProductID:   line.LocalProductID,
			LocalSKUID:       0,
			SpecKey:          "res_renew:AU:SYD:10m",
			ProviderPlanID:   "au-30",
			Name:             "AU 30d",
			DurationDays:     30,
			UpstreamPrice:    money.FromDecimal(decimal.RequireFromString("4.00")),
			UpstreamCurrency: "USD",
			PriceAmount:      money.FromDecimal(decimal.RequireFromString("42.00")),
			Currency:         "CNY",
			AutoPricing:      true,
			IsActive:         true,
		},
		{
			ConnectionID:     connID,
			LocalProductID:   line.LocalProductID,
			LocalSKUID:       0,
			SpecKey:          "staticresidential:NA:US:NYC:1:25",
			ProviderPlanID:   "us-legacy-30",
			Name:             "US Legacy 30d",
			DurationDays:     30,
			UpstreamPrice:    money.FromDecimal(decimal.RequireFromString("5.00")),
			UpstreamCurrency: "USD",
			PriceAmount:      money.FromDecimal(decimal.RequireFromString("52.50")),
			Currency:         "CNY",
			AutoPricing:      true,
			IsActive:         true,
		},
		{
			ConnectionID:     connID,
			LocalProductID:   line.LocalProductID,
			LocalSKUID:       0,
			SpecKey:          "res_renew:ZZ:QWE:15m",
			ProviderPlanID:   "zz-30",
			Name:             "ZZ 30d",
			DurationDays:     30,
			UpstreamPrice:    money.FromDecimal(decimal.RequireFromString("6.00")),
			UpstreamCurrency: "USD",
			PriceAmount:      money.FromDecimal(decimal.RequireFromString("63.00")),
			Currency:         "CNY",
			AutoPricing:      true,
			IsActive:         true,
		},
	}
	for _, p := range plans {
		if err := f.db.Create(p).Error; err != nil {
			t.Fatalf("seed renew plan %s: %v", p.SpecKey, err)
		}
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	adminGroup := router.Group("/api/v1/admin")
	staticipsupplyhttp.RegisterAdminRoutes(adminGroup, staticipsupplyhttp.NewAdminHandler(f.svc))

	doGet := func(path string) []staticipsupplycontract.SupplyRenewPlanAdminView {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d body=%s", path, rec.Code, rec.Body.String())
		}
		var env struct {
			Data []staticipsupplycontract.SupplyRenewPlanAdminView `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		return env.Data
	}

	all := doGet("/api/v1/admin/static-ips/supply/renew-plans")
	if len(all) != 3 {
		t.Fatalf("expected 3 renew plans, got %d", len(all))
	}
	bySpec := make(map[string]staticipsupplycontract.SupplyRenewPlanAdminView, len(all))
	for _, item := range all {
		bySpec[item.SpecKey] = item
	}

	au := bySpec["res_renew:AU:SYD:10m"]
	if au.ProductLineName["zh-CN"] != "续费住宅线" || au.CountryCode != "AU" || au.CountryName["zh-CN"] != "澳大利亚" || au.CityCode != "SYD" || au.CityName["zh-CN"] != "悉尼" || au.BandwidthMbps != 10 || au.DurationDays != 30 {
		t.Fatalf("unexpected 4-segment renew plan display: %+v", au)
	}

	legacy := bySpec["staticresidential:NA:US:NYC:1:25"]
	if legacy.CountryCode != "US" || legacy.CountryName["zh-CN"] != "美国" || legacy.CityCode != "NYC" || legacy.CityName["zh-CN"] != "纽约" || legacy.BandwidthMbps != 25 || legacy.DurationDays != 30 {
		t.Fatalf("unexpected legacy 6-segment renew plan display: %+v", legacy)
	}

	nonCatalog := bySpec["res_renew:ZZ:QWE:15m"]
	if nonCatalog.CountryCode != "ZZ" || nonCatalog.CountryName["zh-CN"] != "ZZ" || nonCatalog.CityCode != "QWE" || nonCatalog.CityName["zh-CN"] != "QWE" || nonCatalog.BandwidthMbps != 15 {
		t.Fatalf("unexpected non-catalog fallback display: %+v", nonCatalog)
	}

	byCountryCode := doGet("/api/v1/admin/static-ips/supply/renew-plans?country_code=US")
	if len(byCountryCode) != 1 || byCountryCode[0].SpecKey != "staticresidential:NA:US:NYC:1:25" {
		t.Fatalf("country_code=US returned %+v", byCountryCode)
	}

	byAreaCodeCollision := doGet("/api/v1/admin/static-ips/supply/renew-plans?country_code=NA")
	if len(byAreaCodeCollision) != 0 {
		t.Fatalf("country_code=NA must not match legacy area_code segment, got %+v", byAreaCodeCollision)
	}

	byLocalizedSpecKey := doGet("/api/v1/admin/static-ips/supply/renew-plans?spec_key=" + url.QueryEscape("澳大利亚"))
	if len(byLocalizedSpecKey) != 1 || byLocalizedSpecKey[0].SpecKey != "res_renew:AU:SYD:10m" {
		t.Fatalf("spec_key=澳大利亚 returned %+v", byLocalizedSpecKey)
	}

	byEnglishSpecKey := doGet("/api/v1/admin/static-ips/supply/renew-plans?spec_key=" + url.QueryEscape("United States"))
	if len(byEnglishSpecKey) != 1 || byEnglishSpecKey[0].SpecKey != "staticresidential:NA:US:NYC:1:25" {
		t.Fatalf("spec_key=United States returned %+v", byEnglishSpecKey)
	}

	byRawLinePrefix := doGet("/api/v1/admin/static-ips/supply/renew-plans?spec_key=res_renew")
	if len(byRawLinePrefix) != 2 {
		t.Fatalf("spec_key=res_renew should do raw substring match and return 2 plans, got %d", len(byRawLinePrefix))
	}

	byRawColonSubstr := doGet("/api/v1/admin/static-ips/supply/renew-plans?spec_key=US:NYC")
	if len(byRawColonSubstr) != 1 || byRawColonSubstr[0].SpecKey != "staticresidential:NA:US:NYC:1:25" {
		t.Fatalf("spec_key=US:NYC returned %+v", byRawColonSubstr)
	}
}

func TestPreviewRepricePopulatesSpecDisplay(t *testing.T) {
	f := newRepriceFixture(t)
	connA := f.seedConnection(t, "RepricePrimary", constants.ConnectionProtocolIPDeep, 7.0, 50, true)

	line, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_reprice_disp",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "调价住宅线", "zh-TW": "調價住宅線", "en-US": "Reprice Residential"},
	})
	if err != nil {
		t.Fatalf("create product line: %v", err)
	}

	autoSKU := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "US-LAX-10M-30D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code":   "US",
			"city_code":      "LAX",
			"bandwidth_mbps": 10,
			"duration_days":  30,
			"renew_spec_key": "res_reprice_disp:US:LAX:10m",
			"pricing_mode":   "auto",
		},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("31.50")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("21.00")),
		IsActive:        true,
	}
	fixedSKU := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "JP-TYO-20M-90D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code":   "JP",
			"city_code":      "TYO",
			"bandwidth_mbps": 20,
			"duration_days":  90,
			"renew_spec_key": "res_reprice_disp:JP:TYO:20m",
			"pricing_mode":   "fixed",
		},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("120.00")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("60.00")),
		IsActive:        true,
	}
	for _, sku := range []*productdomain.ProductSKU{autoSKU, fixedSKU} {
		if err := f.db.Create(sku).Error; err != nil {
			t.Fatalf("create sku %s: %v", sku.SKUCode, err)
		}
	}

	p10 := 10
	up3 := decimal.RequireFromString("3.00")
	up9 := decimal.RequireFromString("9.00")
	if _, err := f.svc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       autoSKU.ID,
		ConnectionID:     connA,
		ProviderOfferKey: "a:us:lax:30",
		RenewSpecKey:     "res_reprice_disp:US:LAX:10m",
		ProviderSpec:     jsonmap.JSON{"setmeal_id": "30"},
		UpstreamPrice:    &up3,
		Priority:         &p10,
	}); err != nil {
		t.Fatalf("upsert auto route: %v", err)
	}
	if _, err := f.svc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       fixedSKU.ID,
		ConnectionID:     connA,
		ProviderOfferKey: "a:jp:tyo:90",
		RenewSpecKey:     "res_reprice_disp:JP:TYO:20m",
		ProviderSpec:     jsonmap.JSON{"setmeal_id": "90"},
		UpstreamPrice:    &up9,
		Priority:         &p10,
	}); err != nil {
		t.Fatalf("upsert fixed route: %v", err)
	}

	preview, err := f.svc.PreviewReprice(staticipsupplyapp.RepriceInput{ConnectionID: connA})
	if err != nil {
		t.Fatalf("PreviewReprice: %v", err)
	}
	if len(preview.PrimaryItems) != 1 || len(preview.BackupMarginItems) != 1 {
		t.Fatalf("expected 1 primary and 1 backup item, got primary=%d backup=%d", len(preview.PrimaryItems), len(preview.BackupMarginItems))
	}

	primary := preview.PrimaryItems[0]
	if primary.ProductLineName["zh-CN"] != "调价住宅线" || primary.CountryCode != "US" || primary.CountryName["zh-CN"] != "美国" || primary.CityCode != "LAX" || primary.CityName["zh-CN"] != "洛杉矶" || primary.BandwidthMbps != 10 || primary.DurationDays != 30 {
		t.Fatalf("unexpected primary spec display: %+v", primary)
	}

	backup := preview.BackupMarginItems[0]
	if backup.ProductLineName["zh-CN"] != "调价住宅线" || backup.CountryCode != "JP" || backup.CountryName["zh-CN"] != "日本" || backup.CityCode != "TYO" || backup.CityName["zh-CN"] != "东京" || backup.BandwidthMbps != 20 || backup.DurationDays != 90 {
		t.Fatalf("unexpected backup spec display: %+v", backup)
	}
}

func TestAdminHotCountriesIncludesCatalogCountries(t *testing.T) {
	f := newSupplyFixture(t)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	adminGroup := router.Group("/api/v1/admin")
	staticipsupplyhttp.RegisterAdminRoutes(adminGroup, staticipsupplyhttp.NewAdminHandler(f.svc))

	saveBody := []byte(`{"countries":["us","日本","AU"]}`)
	saveReq := httptest.NewRequest(http.MethodPut, "/api/v1/admin/static-ips/hot-countries", bytes.NewReader(saveBody))
	saveReq.Header.Set("Content-Type", "application/json")
	saveRec := httptest.NewRecorder()
	router.ServeHTTP(saveRec, saveReq)
	if saveRec.Code != http.StatusOK {
		t.Fatalf("PUT hot-countries status=%d body=%s", saveRec.Code, saveRec.Body.String())
	}

	var saveEnv struct {
		Data staticipsupplycontract.HotCountriesConfig `json:"data"`
	}
	if err := json.Unmarshal(saveRec.Body.Bytes(), &saveEnv); err != nil {
		t.Fatalf("decode save response: %v", err)
	}
	if fmt.Sprint(saveEnv.Data.Countries) != "[US JP AU]" {
		t.Fatalf("unexpected saved countries: %+v", saveEnv.Data.Countries)
	}
	if len(saveEnv.Data.CatalogCountries) != len(staticipsupplydomain.DefaultGeoCatalog().Countries()) {
		t.Fatalf("expected %d catalog_countries, got %d", len(staticipsupplydomain.DefaultGeoCatalog().Countries()), len(saveEnv.Data.CatalogCountries))
	}

	getReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/static-ips/hot-countries", nil)
	getRec := httptest.NewRecorder()
	router.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET hot-countries status=%d body=%s", getRec.Code, getRec.Body.String())
	}
	var getEnv struct {
		Data staticipsupplycontract.HotCountriesConfig `json:"data"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &getEnv); err != nil {
		t.Fatalf("decode get response: %v", err)
	}
	if fmt.Sprint(getEnv.Data.Countries) != "[US JP AU]" {
		t.Fatalf("unexpected loaded countries: %+v", getEnv.Data.Countries)
	}
	foundUS := false
	for _, c := range getEnv.Data.CatalogCountries {
		if c.Code == "US" {
			foundUS = true
			if c.RegionCode != "NA" || c.Name["zh-CN"] != "美国" || len(c.Cities) == 0 {
				t.Fatalf("unexpected US catalog country option: %+v", c)
			}
		}
	}
	if !foundUS {
		t.Fatalf("expected US in catalog_countries")
	}
}

func TestAdminListRoutesMarginMetrics(t *testing.T) {
	f := newRepriceFixture(t)
	connID := f.seedConnection(t, "MarginConn", constants.ConnectionProtocolIPDeep, 7.2, 50, true)
	f.updateConnPricing(connID, 7.2, 50, "none", jsonmap.JSON{
		"static_ip_pricing": map[string]any{
			"min_margin_percent": "20",
			"min_profit_per_30d": "10.00",
		},
	})

	line, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_margin",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "利润测试线", "zh-TW": "利潤測試線", "en-US": "Margin Line"},
	})
	if err != nil {
		t.Fatalf("create product line: %v", err)
	}

	healthySKU := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "US-LAX-10M-30D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code":   "US",
			"city_code":      "LAX",
			"bandwidth_mbps": 10,
			"duration_days":  30,
			"renew_spec_key": "res_margin:US:LAX:10m",
			"pricing_mode":   "auto",
		},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("40.00")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("21.60")),
		IsActive:        true,
	}
	multiMonthSKU := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "JP-TYO-10M-180D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code":   "JP",
			"city_code":      "TYO",
			"bandwidth_mbps": 10,
			"duration_days":  180,
			"renew_spec_key": "res_margin:JP:TYO:10m",
			"pricing_mode":   "fixed",
		},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("160.00")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("108.00")),
		IsActive:        true,
	}
	negativeSKU := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "GB-LON-10M-30D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code":   "GB",
			"city_code":      "LON",
			"bandwidth_mbps": 10,
			"duration_days":  30,
			"renew_spec_key": "res_margin:GB:LON:10m",
			"pricing_mode":   "fixed",
		},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("25.00")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("36.00")),
		IsActive:        true,
	}
	zeroCostSKU := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "SG-SIN-10M-30D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code":   "SG",
			"city_code":      "SIN",
			"bandwidth_mbps": 10,
			"duration_days":  30,
			"renew_spec_key": "res_margin:SG:SIN:10m",
			"pricing_mode":   "auto",
		},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("30.00")),
		CostPriceAmount: money.FromDecimal(decimal.Zero),
		IsActive:        true,
	}
	for _, sku := range []*productdomain.ProductSKU{healthySKU, multiMonthSKU, negativeSKU, zeroCostSKU} {
		if err := f.db.Create(sku).Error; err != nil {
			t.Fatalf("create sku %s: %v", sku.SKUCode, err)
		}
	}

	up3 := decimal.RequireFromString("3.00")
	up15 := decimal.RequireFromString("15.00")
	up5 := decimal.RequireFromString("5.00")
	up0 := decimal.Zero

	seedRoute := func(skuID uint, offerKey, renewKey string, upstream *decimal.Decimal) {
		t.Helper()
		if _, err := f.svc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
			LocalSKUID:       skuID,
			ConnectionID:     connID,
			ProviderOfferKey: offerKey,
			RenewSpecKey:     renewKey,
			ProviderSpec:     jsonmap.JSON{"setmeal_id": offerKey},
			UpstreamPrice:    upstream,
		}); err != nil {
			t.Fatalf("upsert route %s: %v", offerKey, err)
		}
	}
	seedRoute(healthySKU.ID, "offer:healthy:30", "res_margin:US:LAX:10m", &up3)
	seedRoute(multiMonthSKU.ID, "offer:multi:180", "res_margin:JP:TYO:10m", &up15)
	seedRoute(negativeSKU.ID, "offer:negative:30", "res_margin:GB:LON:10m", &up5)
	seedRoute(zeroCostSKU.ID, "offer:zero:30", "res_margin:SG:SIN:10m", &up0)

	assertDecimalPtr := func(source, offerKey, field string, got *decimal.Decimal, want string) {
		t.Helper()
		if got == nil {
			t.Fatalf("[%s] %s %s = nil, want %s", source, offerKey, field, want)
		}
		if !got.Equal(decimal.RequireFromString(want)) {
			t.Fatalf("[%s] %s %s = %s, want %s", source, offerKey, field, got.String(), want)
		}
	}
	assertAmountPtr := func(source, offerKey, field string, got *money.Amount, want string) {
		t.Helper()
		if got == nil {
			t.Fatalf("[%s] %s %s = nil, want %s", source, offerKey, field, want)
		}
		if !got.Decimal.Equal(decimal.RequireFromString(want)) {
			t.Fatalf("[%s] %s %s = %s, want %s", source, offerKey, field, got.String(), want)
		}
	}

	assertViews := func(source string, views []staticipsupplycontract.RouteAdminView) {
		t.Helper()
		if len(views) != 4 {
			t.Fatalf("[%s] expected 4 routes, got %d", source, len(views))
		}
		byOffer := make(map[string]staticipsupplycontract.RouteAdminView, len(views))
		for _, v := range views {
			byOffer[v.ProviderOfferKey] = v
		}

		healthy := byOffer["offer:healthy:30"]
		assertAmountPtr(source, "offer:healthy:30", "local_cost", healthy.LocalCost, "21.60")
		assertAmountPtr(source, "offer:healthy:30", "margin_amount", healthy.MarginAmount, "18.40")
		assertDecimalPtr(source, "offer:healthy:30", "margin_percent", healthy.MarginPercent, "46")
		assertAmountPtr(source, "offer:healthy:30", "profit_per_30d", healthy.ProfitPer30d, "18.40")
		if healthy.NegativeMargin || healthy.MarginWarning {
			t.Fatalf("[%s] healthy route flags: negative_margin=%v margin_warning=%v, want false/false", source, healthy.NegativeMargin, healthy.MarginWarning)
		}

		multi := byOffer["offer:multi:180"]
		assertAmountPtr(source, "offer:multi:180", "local_cost", multi.LocalCost, "108.00")
		assertAmountPtr(source, "offer:multi:180", "margin_amount", multi.MarginAmount, "52.00")
		assertDecimalPtr(source, "offer:multi:180", "margin_percent", multi.MarginPercent, "32.5")
		assertAmountPtr(source, "offer:multi:180", "profit_per_30d", multi.ProfitPer30d, "8.67")
		if multi.NegativeMargin || !multi.MarginWarning {
			t.Fatalf("[%s] multi-month route flags: negative_margin=%v margin_warning=%v, want false/true", source, multi.NegativeMargin, multi.MarginWarning)
		}

		neg := byOffer["offer:negative:30"]
		assertAmountPtr(source, "offer:negative:30", "local_cost", neg.LocalCost, "36.00")
		assertAmountPtr(source, "offer:negative:30", "margin_amount", neg.MarginAmount, "-11.00")
		assertDecimalPtr(source, "offer:negative:30", "margin_percent", neg.MarginPercent, "-44")
		assertAmountPtr(source, "offer:negative:30", "profit_per_30d", neg.ProfitPer30d, "-11.00")
		if !neg.NegativeMargin || !neg.MarginWarning {
			t.Fatalf("[%s] negative-margin route flags: negative_margin=%v margin_warning=%v, want true/true", source, neg.NegativeMargin, neg.MarginWarning)
		}

		zero := byOffer["offer:zero:30"]
		if zero.LocalCost != nil || zero.MarginAmount != nil || zero.MarginPercent != nil || zero.ProfitPer30d != nil {
			t.Fatalf("[%s] zero-upstream route should have nil margin pointers: cost=%v margin=%v pct=%v p30=%v", source, zero.LocalCost, zero.MarginAmount, zero.MarginPercent, zero.ProfitPer30d)
		}
		if zero.NegativeMargin || zero.MarginWarning {
			t.Fatalf("[%s] zero-upstream route flags: negative_margin=%v margin_warning=%v, want false/false", source, zero.NegativeMargin, zero.MarginWarning)
		}
	}

	svcViews, total, err := f.svc.ListRoutes(staticipsupplycontract.RouteListFilter{ProductLineID: line.ID})
	if err != nil {
		t.Fatalf("ListRoutes: %v", err)
	}
	if total != 4 {
		t.Fatalf("ListRoutes total = %d, want 4", total)
	}
	assertViews("service", svcViews)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	adminGroup := router.Group("/api/v1/admin")
	staticipsupplyhttp.RegisterAdminRoutes(adminGroup, staticipsupplyhttp.NewAdminHandler(f.svc))

	req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/admin/static-ips/routes?product_line_id=%d", line.ID), nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET routes status = %d body=%s", rec.Code, rec.Body.String())
	}

	var typedEnv struct {
		Data []staticipsupplycontract.RouteAdminView `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &typedEnv); err != nil {
		t.Fatalf("decode typed routes response: %v", err)
	}
	assertViews("http", typedEnv.Data)

	var rawEnv struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rawEnv); err != nil {
		t.Fatalf("decode raw routes response: %v", err)
	}
	var zeroRaw map[string]any
	for _, item := range rawEnv.Data {
		if item["provider_offer_key"] == "offer:zero:30" {
			zeroRaw = item
			break
		}
	}
	if zeroRaw == nil {
		t.Fatalf("missing offer:zero:30 in raw HTTP response")
	}
	for _, omittedKey := range []string{"local_cost", "margin_amount", "margin_percent", "profit_per_30d", "negative_margin", "margin_warning"} {
		if val, exists := zeroRaw[omittedKey]; exists {
			t.Fatalf("zero-upstream JSON should omit %q, got %v", omittedKey, val)
		}
	}
}
