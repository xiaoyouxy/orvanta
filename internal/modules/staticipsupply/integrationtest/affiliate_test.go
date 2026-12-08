package integrationtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	staticipsupplycontract "github.com/dujiao-next/internal/modules/staticipsupply/contract"
	staticipsupplyhttp "github.com/dujiao-next/internal/modules/staticipsupply/transport/http"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

func TestProductLineAffiliateRateTriStateServiceAndHTTP(t *testing.T) {
	t.Run("service_tri_state_and_validation", func(t *testing.T) {
		f := newSupplyFixture(t)

		loadDedicatedRate := func(productID uint) *money.Amount {
			t.Helper()
			var p productdomain.Product
			if err := f.db.First(&p, productID).Error; err != nil {
				t.Fatalf("load product %d: %v", productID, err)
			}
			return p.AffiliateRatePercent
		}

		lineDefault, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
			Code:          "line_default",
			ProxyCategory: "residential",
			Name:          jsonmap.JSON{"en-US": "Default Inherit"},
		})
		if err != nil {
			t.Fatalf("CreateProductLine default: %v", err)
		}
		if lineDefault.AffiliateRatePercent != nil {
			t.Fatalf("expected nil affiliate rate on default create, got %s", lineDefault.AffiliateRatePercent.String())
		}
		if dbRate := loadDedicatedRate(lineDefault.LocalProductID); dbRate != nil {
			t.Fatalf("expected DB products.affiliate_rate_percent NULL, got %s", dbRate.String())
		}

		zeroRate := money.FromDecimal(decimal.Zero)
		lineZero, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
			Code:                    "line_zero",
			ProxyCategory:           "residential",
			Name:                    jsonmap.JSON{"en-US": "Explicit Zero"},
			AffiliateRatePercent:    &zeroRate,
			AffiliateRatePercentSet: true,
		})
		if err != nil {
			t.Fatalf("CreateProductLine zero: %v", err)
		}
		if lineZero.AffiliateRatePercent == nil || !lineZero.AffiliateRatePercent.Decimal.IsZero() {
			t.Fatalf("expected 0.00 affiliate rate, got %v", lineZero.AffiliateRatePercent)
		}
		if dbRate := loadDedicatedRate(lineZero.LocalProductID); dbRate == nil || !dbRate.Decimal.IsZero() {
			t.Fatalf("expected DB products.affiliate_rate_percent 0.00, got %v", dbRate)
		}

		customRate := money.FromDecimal(decimal.RequireFromString("12.5"))
		lineCustom, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
			Code:                    "line_custom",
			ProxyCategory:           "datacenter",
			Name:                    jsonmap.JSON{"en-US": "Custom Rate"},
			AffiliateRatePercent:    &customRate,
			AffiliateRatePercentSet: true,
		})
		if err != nil {
			t.Fatalf("CreateProductLine custom: %v", err)
		}
		if lineCustom.AffiliateRatePercent == nil || !lineCustom.AffiliateRatePercent.Decimal.Equal(decimal.RequireFromString("12.50")) {
			t.Fatalf("expected 12.50 affiliate rate, got %v", lineCustom.AffiliateRatePercent)
		}

		negRate := money.FromDecimal(decimal.RequireFromString("-0.01"))
		if _, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
			Code:                    "line_neg",
			ProxyCategory:           "residential",
			Name:                    jsonmap.JSON{"en-US": "Negative"},
			AffiliateRatePercent:    &negRate,
			AffiliateRatePercentSet: true,
		}); !errors.Is(err, staticipsupplycontract.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput for negative rate, got %v", err)
		}

		overRate := money.FromDecimal(decimal.RequireFromString("100.01"))
		if _, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
			Code:                    "line_over",
			ProxyCategory:           "residential",
			Name:                    jsonmap.JSON{"en-US": "Over 100"},
			AffiliateRatePercent:    &overRate,
			AffiliateRatePercentSet: true,
		}); !errors.Is(err, staticipsupplycontract.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput for >100 rate, got %v", err)
		}

		updatedZero, err := f.svc.UpdateProductLine(staticipsupplycontract.UpdateProductLineInput{
			ID:                      lineCustom.ID,
			AffiliateRatePercent:    &zeroRate,
			AffiliateRatePercentSet: true,
		})
		if err != nil {
			t.Fatalf("UpdateProductLine custom->0: %v", err)
		}
		if updatedZero.AffiliateRatePercent == nil || !updatedZero.AffiliateRatePercent.Decimal.IsZero() {
			t.Fatalf("expected 0.00 after custom->0 update, got %v", updatedZero.AffiliateRatePercent)
		}
		if dbRate := loadDedicatedRate(lineCustom.LocalProductID); dbRate == nil || !dbRate.Decimal.IsZero() {
			t.Fatalf("expected DB 0.00 after custom->0 update, got %v", dbRate)
		}

		updatedNull, err := f.svc.UpdateProductLine(staticipsupplycontract.UpdateProductLineInput{
			ID:                      lineCustom.ID,
			AffiliateRatePercent:    nil,
			AffiliateRatePercentSet: true,
		})
		if err != nil {
			t.Fatalf("UpdateProductLine 0->null: %v", err)
		}
		if updatedNull.AffiliateRatePercent != nil {
			t.Fatalf("expected nil after 0->null update, got %v", updatedNull.AffiliateRatePercent)
		}
		if dbRate := loadDedicatedRate(lineCustom.LocalProductID); dbRate != nil {
			t.Fatalf("expected DB NULL after 0->null update, got %v", dbRate)
		}

		rate25 := money.FromDecimal(decimal.RequireFromString("25"))
		if _, err := f.svc.UpdateProductLine(staticipsupplycontract.UpdateProductLineInput{
			ID:                      lineCustom.ID,
			AffiliateRatePercent:    &rate25,
			AffiliateRatePercentSet: true,
		}); err != nil {
			t.Fatalf("UpdateProductLine null->25: %v", err)
		}

		newSort := 99
		updatedOmitted, err := f.svc.UpdateProductLine(staticipsupplycontract.UpdateProductLineInput{
			ID:        lineCustom.ID,
			SortOrder: &newSort,
		})
		if err != nil {
			t.Fatalf("UpdateProductLine omitted rate: %v", err)
		}
		if updatedOmitted.AffiliateRatePercent == nil || !updatedOmitted.AffiliateRatePercent.Decimal.Equal(decimal.RequireFromString("25.00")) {
			t.Fatalf("expected omitted rate update to preserve 25.00, got %v", updatedOmitted.AffiliateRatePercent)
		}
		if dbRate := loadDedicatedRate(lineCustom.LocalProductID); dbRate == nil || !dbRate.Decimal.Equal(decimal.RequireFromString("25.00")) {
			t.Fatalf("expected DB 25.00 preserved when omitted, got %v", dbRate)
		}

		if _, err := f.svc.UpdateProductLine(staticipsupplycontract.UpdateProductLineInput{
			ID:                      lineCustom.ID,
			AffiliateRatePercent:    &overRate,
			AffiliateRatePercentSet: true,
		}); !errors.Is(err, staticipsupplycontract.ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput on invalid update rate, got %v", err)
		}

		got, err := f.svc.GetProductLine(lineCustom.ID)
		if err != nil {
			t.Fatalf("GetProductLine: %v", err)
		}
		if got.AffiliateRatePercent == nil || !got.AffiliateRatePercent.Decimal.Equal(decimal.RequireFromString("25.00")) {
			t.Fatalf("expected GetProductLine rate 25.00, got %v", got.AffiliateRatePercent)
		}

		all, err := f.svc.ListProductLines()
		if err != nil {
			t.Fatalf("ListProductLines: %v", err)
		}
		if len(all) != 3 {
			t.Fatalf("expected 3 product lines, got %d", len(all))
		}
		byCode := make(map[string]*money.Amount, len(all))
		for _, item := range all {
			byCode[item.Code] = item.AffiliateRatePercent
		}
		if byCode["line_default"] != nil {
			t.Fatalf("expected line_default nil in list, got %v", byCode["line_default"])
		}
		if byCode["line_zero"] == nil || !byCode["line_zero"].Decimal.IsZero() {
			t.Fatalf("expected line_zero 0.00 in list, got %v", byCode["line_zero"])
		}
		if byCode["line_custom"] == nil || !byCode["line_custom"].Decimal.Equal(decimal.RequireFromString("25.00")) {
			t.Fatalf("expected line_custom 25.00 in list, got %v", byCode["line_custom"])
		}
	})

	t.Run("http_json_round_trip", func(t *testing.T) {
		gin.SetMode(gin.TestMode)
		f := newSupplyFixture(t)
		engine := gin.New()
		adminGroup := engine.Group("/api/v1/admin")
		staticipsupplyhttp.RegisterAdminRoutes(adminGroup, staticipsupplyhttp.NewAdminHandler(f.svc))

		doRaw := func(method, path, rawJSON string) *httptest.ResponseRecorder {
			req := httptest.NewRequest(method, path, bytes.NewBufferString(rawJSON))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			return rec
		}

		parseRespData := func(t *testing.T, rec *httptest.ResponseRecorder) map[string]json.RawMessage {
			t.Helper()
			if rec.Code != http.StatusOK {
				t.Fatalf("expected HTTP 200, got %d body=%s", rec.Code, rec.Body.String())
			}
			var env struct {
				StatusCode int                        `json:"status_code"`
				Data       map[string]json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("unmarshal response: %v body=%s", err, rec.Body.String())
			}
			if env.StatusCode != 0 {
				t.Fatalf("expected status_code=0, got %d body=%s", env.StatusCode, rec.Body.String())
			}
			return env.Data
		}

		recDefault := doRaw(http.MethodPost, "/api/v1/admin/static-ips/lines",
			`{"code":"http_default","proxy_category":"residential","name":{"en-US":"HTTP Default"}}`)
		dataDefault := parseRespData(t, recDefault)
		rawRate, hasKey := dataDefault["affiliate_rate_percent"]
		if !hasKey || string(rawRate) != "null" {
			t.Fatalf("expected explicit JSON null for omitted affiliate_rate_percent, hasKey=%v raw=%s", hasKey, string(rawRate))
		}

		recZero := doRaw(http.MethodPost, "/api/v1/admin/static-ips/lines",
			`{"code":"http_zero","proxy_category":"residential","name":{"en-US":"HTTP Zero"},"affiliate_rate_percent":0}`)
		dataZero := parseRespData(t, recZero)
		if string(dataZero["affiliate_rate_percent"]) != `"0.00"` {
			t.Fatalf("expected \"0.00\" for explicit 0, got %s", string(dataZero["affiliate_rate_percent"]))
		}

		recCustom := doRaw(http.MethodPost, "/api/v1/admin/static-ips/lines",
			`{"code":"http_custom","proxy_category":"datacenter","name":{"en-US":"HTTP Custom"},"affiliate_rate_percent":18.5}`)
		dataCustom := parseRespData(t, recCustom)
		if string(dataCustom["affiliate_rate_percent"]) != `"18.50"` {
			t.Fatalf("expected \"18.50\" for explicit 18.5, got %s", string(dataCustom["affiliate_rate_percent"]))
		}
		var customID uint
		if err := json.Unmarshal(dataCustom["id"], &customID); err != nil || customID == 0 {
			t.Fatalf("parse created line id: %v raw=%s", err, string(dataCustom["id"]))
		}

		for _, invalidBody := range []string{
			`{"code":"http_bad_neg","proxy_category":"residential","name":{"en-US":"Bad"},"affiliate_rate_percent":-1}`,
			`{"code":"http_bad_high","proxy_category":"residential","name":{"en-US":"Bad"},"affiliate_rate_percent":100.01}`,
			`{"code":"http_bad_str","proxy_category":"residential","name":{"en-US":"Bad"},"affiliate_rate_percent":"abc"}`,
			`{"code":"http_bad_empty","proxy_category":"residential","name":{"en-US":"Bad"},"affiliate_rate_percent":""}`,
		} {
			recBad := doRaw(http.MethodPost, "/api/v1/admin/static-ips/lines", invalidBody)
			if recBad.Code != http.StatusOK {
				continue
			}
			var env struct {
				StatusCode int `json:"status_code"`
			}
			_ = json.Unmarshal(recBad.Body.Bytes(), &env)
			if env.StatusCode == 0 {
				t.Fatalf("expected invalid rate rejected for %s, got success body=%s", invalidBody, recBad.Body.String())
			}
		}

		updateURL := fmt.Sprintf("/api/v1/admin/static-ips/lines/%d", customID)
		recOmit := doRaw(http.MethodPut, updateURL, `{"sort_order":7}`)
		if string(parseRespData(t, recOmit)["affiliate_rate_percent"]) != `"18.50"` {
			t.Fatalf("expected omitted update to preserve \"18.50\", body=%s", recOmit.Body.String())
		}

		recToZero := doRaw(http.MethodPut, updateURL, `{"affiliate_rate_percent":0}`)
		if string(parseRespData(t, recToZero)["affiliate_rate_percent"]) != `"0.00"` {
			t.Fatalf("expected update to 0 -> \"0.00\", body=%s", recToZero.Body.String())
		}

		recToNull := doRaw(http.MethodPut, updateURL, `{"affiliate_rate_percent":null}`)
		if string(parseRespData(t, recToNull)["affiliate_rate_percent"]) != "null" {
			t.Fatalf("expected update to null -> null, body=%s", recToNull.Body.String())
		}

		recToStr := doRaw(http.MethodPut, updateURL, `{"affiliate_rate_percent":"22.25"}`)
		if string(parseRespData(t, recToStr)["affiliate_rate_percent"]) != `"22.25"` {
			t.Fatalf("expected update to \"22.25\", body=%s", recToStr.Body.String())
		}

		recGet := doRaw(http.MethodGet, updateURL, "")
		if string(parseRespData(t, recGet)["affiliate_rate_percent"]) != `"22.25"` {
			t.Fatalf("expected GET single line rate \"22.25\", body=%s", recGet.Body.String())
		}

		recList := doRaw(http.MethodGet, "/api/v1/admin/static-ips/lines", "")
		if recList.Code != http.StatusOK {
			t.Fatalf("GET list status=%d body=%s", recList.Code, recList.Body.String())
		}
		var listEnv struct {
			StatusCode int                          `json:"status_code"`
			Data       []map[string]json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(recList.Body.Bytes(), &listEnv); err != nil {
			t.Fatalf("unmarshal list: %v", err)
		}
		if listEnv.StatusCode != 0 || len(listEnv.Data) != 3 {
			t.Fatalf("expected 3 items in list, got status=%d len=%d", listEnv.StatusCode, len(listEnv.Data))
		}
		gotByCode := make(map[string]string, len(listEnv.Data))
		for _, item := range listEnv.Data {
			var code string
			_ = json.Unmarshal(item["code"], &code)
			gotByCode[code] = string(item["affiliate_rate_percent"])
		}
		if gotByCode["http_default"] != "null" || gotByCode["http_zero"] != `"0.00"` || gotByCode["http_custom"] != `"22.25"` {
			t.Fatalf("unexpected list affiliate_rate_percent values: %+v", gotByCode)
		}
	})
}
