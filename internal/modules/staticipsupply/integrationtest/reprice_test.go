package integrationtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dujiao-next/internal/authz"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	staticipdomain "github.com/dujiao-next/internal/modules/staticip/domain"
	staticipsupplyapp "github.com/dujiao-next/internal/modules/staticipsupply/application"
	staticipsupplycontract "github.com/dujiao-next/internal/modules/staticipsupply/contract"
	staticipsupplydomain "github.com/dujiao-next/internal/modules/staticipsupply/domain"
	staticipsupplyhttp "github.com/dujiao-next/internal/modules/staticipsupply/transport/http"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func newRepriceFixture(tb testing.TB) *supplyTestFixture {
	tb.Helper()
	f := newSupplyFixture(tb)
	if err := f.db.AutoMigrate(&staticipdomain.RenewPlan{}); err != nil {
		tb.Fatalf("migrate renew_plans: %v", err)
	}
	return f
}

func (f *supplyTestFixture) updateConnPricing(connID uint, rate, markup float64, rounding string, extra jsonmap.JSON) {
	conn := f.gateway.connections[connID]
	conn.ExchangeRate = decimal.NewFromFloat(rate)
	conn.PriceMarkupPercent = decimal.NewFromFloat(markup)
	if rounding != "" {
		conn.PriceRoundingMode = rounding
	}
	if extra != nil {
		conn.ExtraConfig = extra
	}
	f.gateway.connections[connID] = conn
}

func TestStaticIPRepricePrimaryRouteAnchorOnly(t *testing.T) {
	f := newRepriceFixture(t)
	connA := f.seedConnection(t, "PrimaryConnA", constants.ConnectionProtocolIPDeep, 7.0, 50, true)
	connB := f.seedConnection(t, "BackupConnB", "mock_provider", 7.0, 40, true)

	line, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_pro",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "静态住宅专业版", "zh-TW": "靜態住宅專業版", "en-US": "Static Residential Pro"},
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
			"renew_spec_key": "res_pro:US:LAX:10m",
			"pricing_mode":   "auto",
		},
		PriceAmount:     money.FromDecimal(decimal.NewFromFloat(31.50)),
		CostPriceAmount: money.FromDecimal(decimal.NewFromFloat(21.00)),
		IsActive:        true,
	}
	if err := f.db.Create(autoSKU).Error; err != nil {
		t.Fatalf("create auto sku: %v", err)
	}

	fixedSKU := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "US-NYC-10M-30D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code":   "US",
			"city_code":      "NYC",
			"bandwidth_mbps": 10,
			"duration_days":  30,
			"renew_spec_key": "res_pro:US:NYC:10m",
			"pricing_mode":   "fixed",
		},
		PriceAmount:     money.FromDecimal(decimal.NewFromFloat(88.00)),
		CostPriceAmount: money.FromDecimal(decimal.NewFromFloat(21.00)),
		IsActive:        true,
	}
	if err := f.db.Create(fixedSKU).Error; err != nil {
		t.Fatalf("create fixed sku: %v", err)
	}

	p10, p20 := 10, 20
	price3 := decimal.NewFromFloat(3.00)
	price32 := decimal.NewFromFloat(3.20)
	if _, err := f.svc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       autoSKU.ID,
		ConnectionID:     connA,
		ProviderOfferKey: "a:US:LAX:30d",
		RenewSpecKey:     "res_pro:US:LAX:10m",
		ProviderSpec:     jsonmap.JSON{"setmeal_id": "30d"},
		UpstreamPrice:    &price3,
		Priority:         &p10,
	}); err != nil {
		t.Fatalf("upsert primary route A: %v", err)
	}
	if _, err := f.svc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       autoSKU.ID,
		ConnectionID:     connB,
		ProviderOfferKey: "b:US:LAX:30d",
		RenewSpecKey:     "res_pro:US:LAX:10m",
		ProviderSpec:     jsonmap.JSON{"plan_id": "b30"},
		UpstreamPrice:    &price32,
		Priority:         &p20,
	}); err != nil {
		t.Fatalf("upsert backup route B: %v", err)
	}
	if _, err := f.svc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       fixedSKU.ID,
		ConnectionID:     connA,
		ProviderOfferKey: "a:US:NYC:30d",
		RenewSpecKey:     "res_pro:US:NYC:10m",
		ProviderSpec:     jsonmap.JSON{"setmeal_id": "30d"},
		UpstreamPrice:    &price3,
		Priority:         &p10,
	}); err != nil {
		t.Fatalf("upsert fixed SKU route A: %v", err)
	}

	planA := &staticipdomain.RenewPlan{
		ConnectionID:   connA,
		LocalProductID: line.LocalProductID,
		LocalSKUID:     autoSKU.ID,
		SpecKey:        "res_pro:US:LAX:10m",
		ProviderPlanID: "30",
		Name:           "A-30d",
		DurationDays:   30,
		UpstreamPrice:  money.FromDecimal(decimal.NewFromFloat(3.00)),
		PriceAmount:    money.FromDecimal(decimal.NewFromFloat(31.50)),
		AutoPricing:    true,
		IsActive:       true,
	}
	planB := &staticipdomain.RenewPlan{
		ConnectionID:   connB,
		LocalProductID: line.LocalProductID,
		LocalSKUID:     autoSKU.ID,
		SpecKey:        "res_pro:US:LAX:10m",
		ProviderPlanID: "b30",
		Name:           "B-30d",
		DurationDays:   30,
		UpstreamPrice:  money.FromDecimal(decimal.NewFromFloat(3.20)),
		PriceAmount:    money.FromDecimal(decimal.NewFromFloat(31.36)),
		AutoPricing:    true,
		IsActive:       true,
	}
	planFixed := &staticipdomain.RenewPlan{
		ConnectionID:   connA,
		LocalProductID: line.LocalProductID,
		LocalSKUID:     fixedSKU.ID,
		SpecKey:        "res_pro:US:NYC:10m",
		ProviderPlanID: "30",
		Name:           "Fixed-30d",
		DurationDays:   30,
		UpstreamPrice:  money.FromDecimal(decimal.NewFromFloat(3.00)),
		PriceAmount:    money.FromDecimal(decimal.NewFromFloat(88.00)),
		AutoPricing:    true,
		IsActive:       true,
	}
	for _, p := range []*staticipdomain.RenewPlan{planA, planB, planFixed} {
		if err := f.db.Create(p).Error; err != nil {
			t.Fatalf("create renew plan %s: %v", p.Name, err)
		}
	}

	// 1. Reprice backup connection B with a higher rate (still positive margin: 3.20 * 8.0 = 25.60 < 31.50, margin 18.73% < min_margin 25%).
	f.updateConnPricing(connB, 8.0, 60, "none", jsonmap.JSON{
		"static_ip_pricing": map[string]any{
			"min_margin_percent": 25,
		},
	})
	previewB, err := f.svc.PreviewReprice(staticipsupplyapp.RepriceInput{ConnectionID: connB})
	if err != nil {
		t.Fatalf("preview reprice B: %v", err)
	}
	if len(previewB.PrimaryItems) != 0 || len(previewB.BackupMarginItems) != 1 {
		t.Fatalf("expected 0 primary and 1 backup item for B, got primary=%d backup=%d", len(previewB.PrimaryItems), len(previewB.BackupMarginItems))
	}
	if previewB.BackupMarginItems[0].ImpactType != staticipsupplyapp.RepriceImpactBackupRoute ||
		!previewB.BackupMarginItems[0].MarginWarning ||
		previewB.BackupMarginItems[0].WillPause {
		t.Fatalf("unexpected backup margin item for B: %+v", previewB.BackupMarginItems[0])
	}

	applyB, err := f.svc.ApplyReprice(staticipsupplyapp.RepriceInput{ConnectionID: connB})
	if err != nil {
		t.Fatalf("apply reprice B: %v", err)
	}
	if applyB.UpdatedSKUs != 0 || applyB.UpdatedRenewPlans != 0 || applyB.PausedRoutes != 0 {
		t.Fatalf("repricing backup conn B must not overwrite SKU or renew plans: %+v", applyB)
	}
	reloadedAutoSKU, err := f.store.GetSKUByID(autoSKU.ID)
	if err != nil {
		t.Fatalf("reload auto sku: %v", err)
	}
	if !reloadedAutoSKU.PriceAmount.Decimal.Equal(decimal.NewFromFloat(31.50)) {
		t.Fatalf("backup conn B overwrote auto SKU price: got %s, want 31.50", reloadedAutoSKU.PriceAmount.String())
	}
	var reloadedPlanA staticipdomain.RenewPlan
	if err := f.db.First(&reloadedPlanA, planA.ID).Error; err != nil {
		t.Fatalf("reload plan A: %v", err)
	}
	if !reloadedPlanA.PriceAmount.Decimal.Equal(decimal.NewFromFloat(31.50)) {
		t.Fatalf("backup conn B overwrote plan A price: got %s, want 31.50", reloadedPlanA.PriceAmount.String())
	}

	// 2. Reprice primary connection A (rate 8.0, markup 50% -> 3.00 * 8.0 * 1.5 = 36.00).
	f.updateConnPricing(connA, 8.0, 50, "none", nil)
	previewA, err := f.svc.PreviewReprice(staticipsupplyapp.RepriceInput{ConnectionID: connA})
	if err != nil {
		t.Fatalf("preview reprice A: %v", err)
	}
	if len(previewA.PrimaryItems) != 1 || len(previewA.BackupMarginItems) != 1 {
		t.Fatalf("expected 1 primary (auto SKU) and 1 backup/fixed (fixed SKU) for A, got primary=%d backup=%d", len(previewA.PrimaryItems), len(previewA.BackupMarginItems))
	}
	if !previewA.PrimaryItems[0].NewLocalPrice.Decimal.Equal(decimal.NewFromFloat(36.00)) {
		t.Fatalf("expected primary preview new price 36.00, got %s", previewA.PrimaryItems[0].NewLocalPrice.String())
	}
	if len(previewA.PrimaryItems[0].RenewPlans) != 1 || !previewA.PrimaryItems[0].RenewPlans[0].NewPrice.Decimal.Equal(decimal.NewFromFloat(36.00)) {
		t.Fatalf("expected 1 renew plan preview at 36.00, got %+v", previewA.PrimaryItems[0].RenewPlans)
	}
	if previewA.BackupMarginItems[0].ImpactType != staticipsupplyapp.RepriceImpactFixedPrice || previewA.BackupMarginItems[0].LocalSKUID != fixedSKU.ID {
		t.Fatalf("expected fixed SKU in backup_margin_items, got %+v", previewA.BackupMarginItems[0])
	}

	applyA, err := f.svc.ApplyReprice(staticipsupplyapp.RepriceInput{ConnectionID: connA})
	if err != nil {
		t.Fatalf("apply reprice A: %v", err)
	}
	if applyA.UpdatedSKUs != 1 || applyA.UpdatedRenewPlans != 1 || applyA.PausedRoutes != 0 {
		t.Fatalf("unexpected apply A result: %+v", applyA)
	}

	reloadedAutoSKU, _ = f.store.GetSKUByID(autoSKU.ID)
	if !reloadedAutoSKU.PriceAmount.Decimal.Equal(decimal.NewFromFloat(36.00)) || !reloadedAutoSKU.CostPriceAmount.Decimal.Equal(decimal.NewFromFloat(24.00)) {
		t.Fatalf("auto SKU not updated properly: price=%s cost=%s", reloadedAutoSKU.PriceAmount.String(), reloadedAutoSKU.CostPriceAmount.String())
	}
	if err := f.db.First(&reloadedPlanA, planA.ID).Error; err != nil {
		t.Fatalf("reload plan A: %v", err)
	}
	if !reloadedPlanA.PriceAmount.Decimal.Equal(decimal.NewFromFloat(36.00)) {
		t.Fatalf("primary plan A not updated: got %s, want 36.00", reloadedPlanA.PriceAmount.String())
	}

	// Fixed SKU & its renew plan and backup conn B's renew plan must remain untouched.
	reloadedFixedSKU, _ := f.store.GetSKUByID(fixedSKU.ID)
	if !reloadedFixedSKU.PriceAmount.Decimal.Equal(decimal.NewFromFloat(88.00)) {
		t.Fatalf("fixed SKU price was overwritten: got %s, want 88.00", reloadedFixedSKU.PriceAmount.String())
	}
	var reloadedPlanFixed, reloadedPlanB staticipdomain.RenewPlan
	_ = f.db.First(&reloadedPlanFixed, planFixed.ID).Error
	_ = f.db.First(&reloadedPlanB, planB.ID).Error
	if !reloadedPlanFixed.PriceAmount.Decimal.Equal(decimal.NewFromFloat(88.00)) {
		t.Fatalf("fixed SKU renew plan was overwritten: got %s, want 88.00", reloadedPlanFixed.PriceAmount.String())
	}
	if !reloadedPlanB.PriceAmount.Decimal.Equal(decimal.NewFromFloat(31.36)) {
		t.Fatalf("backup plan B was overwritten: got %s, want 31.36", reloadedPlanB.PriceAmount.String())
	}
}

func TestStaticIPRepriceSkipsManualLockedRenewPlans(t *testing.T) {
	f := newRepriceFixture(t)
	connA := f.seedConnection(t, "PrimaryLockedPlanConn", constants.ConnectionProtocolIPDeep, 7.0, 50, true)

	line, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_lock_plan",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "锁价续费测试线", "zh-TW": "鎖價續費測試線", "en-US": "Locked Renew Plan Line"},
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
			"renew_spec_key": "res_lock_plan:US:LAX:10m",
			"pricing_mode":   "auto",
		},
		PriceAmount:     money.FromDecimal(decimal.NewFromFloat(31.50)),
		CostPriceAmount: money.FromDecimal(decimal.NewFromFloat(21.00)),
		IsActive:        true,
	}
	if err := f.db.Create(autoSKU).Error; err != nil {
		t.Fatalf("create auto sku: %v", err)
	}

	p10 := 10
	price3 := decimal.NewFromFloat(3.00)
	if _, err := f.svc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       autoSKU.ID,
		ConnectionID:     connA,
		ProviderOfferKey: "a:US:LAX:30d",
		RenewSpecKey:     "res_lock_plan:US:LAX:10m",
		ProviderSpec:     jsonmap.JSON{"setmeal_id": "30d"},
		UpstreamPrice:    &price3,
		Priority:         &p10,
	}); err != nil {
		t.Fatalf("upsert route: %v", err)
	}

	autoPlan := &staticipdomain.RenewPlan{
		ConnectionID:   connA,
		LocalProductID: line.LocalProductID,
		LocalSKUID:     autoSKU.ID,
		SpecKey:        "res_lock_plan:US:LAX:10m",
		ProviderPlanID: "30",
		Name:           "Auto-30d",
		DurationDays:   30,
		UpstreamPrice:  money.FromDecimal(decimal.NewFromFloat(3.00)),
		PriceAmount:    money.FromDecimal(decimal.NewFromFloat(31.50)),
		AutoPricing:    true,
		IsActive:       true,
	}
	lockedPlan := &staticipdomain.RenewPlan{
		ConnectionID:   connA,
		LocalProductID: line.LocalProductID,
		LocalSKUID:     autoSKU.ID,
		SpecKey:        "res_lock_plan:US:LAX:10m",
		ProviderPlanID: "60",
		Name:           "Locked-60d",
		DurationDays:   60,
		UpstreamPrice:  money.FromDecimal(decimal.NewFromFloat(6.00)),
		PriceAmount:    money.FromDecimal(decimal.NewFromFloat(66.66)),
		AutoPricing:    false,
		IsActive:       true,
	}
	for _, p := range []*staticipdomain.RenewPlan{autoPlan, lockedPlan} {
		if err := f.db.Create(p).Error; err != nil {
			t.Fatalf("create renew plan %s: %v", p.Name, err)
		}
	}

	f.updateConnPricing(connA, 8.0, 50, "none", nil)

	preview, err := f.svc.PreviewReprice(staticipsupplyapp.RepriceInput{ConnectionID: connA})
	if err != nil {
		t.Fatalf("PreviewReprice: %v", err)
	}
	if preview.Summary.RenewPlanCount != 1 || preview.Summary.RenewPlanPriceChanged != 1 {
		t.Fatalf("expected only 1 auto-priced renew plan in preview summary, got %+v", preview.Summary)
	}
	if len(preview.PrimaryItems) != 1 || len(preview.PrimaryItems[0].RenewPlans) != 1 || preview.PrimaryItems[0].RenewPlans[0].RenewPlanID != autoPlan.ID {
		t.Fatalf("expected preview renew plans to contain only autoPlan(%d), got %+v", autoPlan.ID, preview.PrimaryItems[0].RenewPlans)
	}

	applyRes, err := f.svc.ApplyReprice(staticipsupplyapp.RepriceInput{ConnectionID: connA})
	if err != nil {
		t.Fatalf("ApplyReprice: %v", err)
	}
	if applyRes.UpdatedSKUs != 1 || applyRes.UpdatedRenewPlans != 1 {
		t.Fatalf("expected 1 updated SKU and 1 updated renew plan, got %+v", applyRes)
	}

	var reloadedAuto, reloadedLocked staticipdomain.RenewPlan
	if err := f.db.First(&reloadedAuto, autoPlan.ID).Error; err != nil {
		t.Fatalf("reload autoPlan: %v", err)
	}
	if err := f.db.First(&reloadedLocked, lockedPlan.ID).Error; err != nil {
		t.Fatalf("reload lockedPlan: %v", err)
	}
	if !reloadedAuto.PriceAmount.Decimal.Equal(decimal.NewFromFloat(36.00)) {
		t.Fatalf("autoPlan price = %s, want 36.00", reloadedAuto.PriceAmount.String())
	}
	if !reloadedLocked.PriceAmount.Decimal.Equal(decimal.NewFromFloat(66.66)) {
		t.Fatalf("manual locked renew plan price overwritten: got %s, want 66.66", reloadedLocked.PriceAmount.String())
	}
}

func TestStaticIPRepriceBackupNegativeMarginAutoPaused(t *testing.T) {
	f := newRepriceFixture(t)
	connA := f.seedConnection(t, "PrimaryLowCost", constants.ConnectionProtocolIPDeep, 7.2, 50, true)
	connB := f.seedConnection(t, "BackupExpensive", "mock_provider", 9.0, 50, true)

	line, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "dc_std",
		ProxyCategory: "datacenter",
		Name:          jsonmap.JSON{"zh-CN": "静态机房", "zh-TW": "靜態機房", "en-US": "Static Datacenter"},
	})
	if err != nil {
		t.Fatalf("create line: %v", err)
	}

	sku := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "JP-TYO-10M-30D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code":   "JP",
			"city_code":      "TYO",
			"bandwidth_mbps": 10,
			"duration_days":  30,
			"renew_spec_key": "dc_std:JP:TYO:10m",
			"pricing_mode":   "auto",
		},
		PriceAmount:     money.FromDecimal(decimal.NewFromFloat(32.40)),
		CostPriceAmount: money.FromDecimal(decimal.NewFromFloat(21.60)),
		IsActive:        true,
	}
	if err := f.db.Create(sku).Error; err != nil {
		t.Fatalf("create sku: %v", err)
	}

	p10, p20 := 10, 20
	priceA := decimal.NewFromFloat(3.00)
	priceB := decimal.NewFromFloat(4.50) // 4.50 * 9.0 = 40.50 > 32.40 local retail -> negative margin!
	routeA, err := f.svc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       sku.ID,
		ConnectionID:     connA,
		ProviderOfferKey: "a:JP:TYO:30d",
		RenewSpecKey:     "dc_std:JP:TYO:10m",
		ProviderSpec:     jsonmap.JSON{"setmeal_id": "30d"},
		UpstreamPrice:    &priceA,
		Priority:         &p10,
	})
	if err != nil {
		t.Fatalf("upsert route A: %v", err)
	}
	routeB, err := f.svc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       sku.ID,
		ConnectionID:     connB,
		ProviderOfferKey: "b:JP:TYO:30d",
		RenewSpecKey:     "dc_std:JP:TYO:10m",
		ProviderSpec:     jsonmap.JSON{"plan_id": "jp30"},
		UpstreamPrice:    &priceB,
		Priority:         &p20,
	})
	if err != nil {
		t.Fatalf("upsert route B: %v", err)
	}

	preview, err := f.svc.PreviewReprice(staticipsupplyapp.RepriceInput{ConnectionID: connB})
	if err != nil {
		t.Fatalf("preview B: %v", err)
	}
	if len(preview.PrimaryItems) != 0 || len(preview.BackupMarginItems) != 1 {
		t.Fatalf("expected 0 primary, 1 backup item, got %d/%d", len(preview.PrimaryItems), len(preview.BackupMarginItems))
	}
	item := preview.BackupMarginItems[0]
	if !item.NegativeMargin || !item.MarginWarning || !item.WillPause || item.PrimaryConnID != connA {
		t.Fatalf("expected negative margin auto-pause item, got %+v", item)
	}
	if preview.Summary.WillPauseCount != 1 || preview.Summary.NegativeMarginCount != 1 {
		t.Fatalf("unexpected preview summary: %+v", preview.Summary)
	}

	applyRes, err := f.svc.ApplyReprice(staticipsupplyapp.RepriceInput{ConnectionID: connB})
	if err != nil {
		t.Fatalf("apply B: %v", err)
	}
	if applyRes.UpdatedSKUs != 0 || applyRes.PausedRoutes != 1 || len(applyRes.PausedRouteIDs) != 1 || applyRes.PausedRouteIDs[0] != routeB.ID {
		t.Fatalf("expected routeB paused without SKU price update, got %+v", applyRes)
	}

	reloadedSKU, _ := f.store.GetSKUByID(sku.ID)
	if !reloadedSKU.PriceAmount.Decimal.Equal(decimal.NewFromFloat(32.40)) {
		t.Fatalf("local retail price must remain 32.40, got %s", reloadedSKU.PriceAmount.String())
	}
	reloadedA, _ := f.store.GetRouteByID(routeA.ID)
	reloadedB, _ := f.store.GetRouteByID(routeB.ID)
	if reloadedA.RouteStatus != staticipsupplydomain.RouteStatusActive {
		t.Fatalf("primary route A must stay active, got %s", reloadedA.RouteStatus)
	}
	if reloadedB.RouteStatus != staticipsupplydomain.RouteStatusPaused {
		t.Fatalf("negative-margin backup route B must be paused, got %s", reloadedB.RouteStatus)
	}

	// Second apply is idempotent: already paused route is not re-counted as will_pause.
	secondApply, err := f.svc.ApplyReprice(staticipsupplyapp.RepriceInput{ConnectionID: connB})
	if err != nil {
		t.Fatalf("second apply B: %v", err)
	}
	if secondApply.PausedRoutes != 0 {
		t.Fatalf("expected 0 newly paused routes on second apply, got %d", secondApply.PausedRoutes)
	}
}

func TestStaticIPSupplyUpdateRouteLocalPriceAndPricingMode(t *testing.T) {
	f := newRepriceFixture(t)
	connID := f.seedConnection(t, "PrimaryPricingConn", constants.ConnectionProtocolIPDeep, 7.0, 50, true)

	_, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_edit_pricing",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "调价测试线", "zh-TW": "調價測試線", "en-US": "Pricing Edit Line"},
	})
	if err != nil {
		t.Fatalf("create product line: %v", err)
	}

	f.gateway.offers[connID] = []upstream.StaticProxyOffer{
		{
			Product: upstream.StaticProxyProduct{
				ID: "offer-1", ProxyType: "staticResidential", AreaCode: "NA", CountryCode: "US", CityCode: "LAX", Price: "3.00", Currency: "USD",
			},
			Package:    upstream.StaticProxyPackage{ID: "30d", Type: "staticResidential", DurationDays: 30},
			Mbps:       10,
			QuoteBasis: "catalog",
		},
	}
	if _, err := f.svc.SyncOffers(context.Background(), staticipsupplycontract.SyncOffersInput{
		ConnectionID:    connID,
		DefaultPriority: 10,
	}); err != nil {
		t.Fatalf("initial sync offers: %v", err)
	}

	views, total, err := f.svc.ListRoutes(staticipsupplycontract.RouteListFilter{ConnectionID: connID, Page: 1, PageSize: 20})
	if err != nil || total != 1 || len(views) != 1 {
		t.Fatalf("list initial routes: total=%d len=%d err=%v", total, len(views), err)
	}
	routeID := views[0].ID
	if views[0].PricingMode != staticipsupplydomain.PricingModeAuto {
		t.Fatalf("expected initial pricing_mode=auto, got %q", views[0].PricingMode)
	}
	if !views[0].LocalPrice.Decimal.Equal(decimal.NewFromFloat(31.50)) {
		t.Fatalf("expected initial local_price=31.50, got %s", views[0].LocalPrice.String())
	}

	customPrice := decimal.NewFromFloat(49.90)
	newPriority := 5
	if _, err := f.svc.UpdateRoute(staticipsupplycontract.UpdateRouteInput{
		ID:         routeID,
		Priority:   &newPriority,
		LocalPrice: &customPrice,
	}); err != nil {
		t.Fatalf("update route local_price: %v", err)
	}

	views, _, err = f.svc.ListRoutes(staticipsupplycontract.RouteListFilter{ConnectionID: connID, Page: 1, PageSize: 20})
	if err != nil || len(views) != 1 {
		t.Fatalf("list routes after local_price edit: len=%d err=%v", len(views), err)
	}
	if views[0].PricingMode != staticipsupplydomain.PricingModeFixed {
		t.Fatalf("expected pricing_mode=fixed after local_price edit, got %q", views[0].PricingMode)
	}
	if !views[0].LocalPrice.Decimal.Equal(decimal.NewFromFloat(49.90)) || views[0].Priority != 5 {
		t.Fatalf("expected local_price=49.90 priority=5, got price=%s priority=%d", views[0].LocalPrice.String(), views[0].Priority)
	}

	f.updateConnPricing(connID, 8.0, 50, "none", nil)
	previewFixed, err := f.svc.PreviewReprice(staticipsupplyapp.RepriceInput{ConnectionID: connID})
	if err != nil {
		t.Fatalf("preview reprice on fixed SKU: %v", err)
	}
	if len(previewFixed.PrimaryItems) != 0 || len(previewFixed.BackupMarginItems) != 1 {
		t.Fatalf("expected 0 primary and 1 fixed_price audit item, got primary=%d backup=%d", len(previewFixed.PrimaryItems), len(previewFixed.BackupMarginItems))
	}
	if previewFixed.BackupMarginItems[0].ImpactType != staticipsupplyapp.RepriceImpactFixedPrice ||
		previewFixed.BackupMarginItems[0].PricingMode != staticipsupplydomain.PricingModeFixed ||
		!previewFixed.BackupMarginItems[0].LocalRetailPrice.Decimal.Equal(decimal.NewFromFloat(49.90)) {
		t.Fatalf("unexpected fixed_price preview item: %+v", previewFixed.BackupMarginItems[0])
	}

	applyFixed, err := f.svc.ApplyReprice(staticipsupplyapp.RepriceInput{ConnectionID: connID})
	if err != nil {
		t.Fatalf("apply reprice on fixed SKU: %v", err)
	}
	if applyFixed.UpdatedSKUs != 0 || applyFixed.PausedRoutes != 0 {
		t.Fatalf("fixed SKU must not be repriced or paused, got %+v", applyFixed)
	}

	f.gateway.offers[connID][0].Product.Price = "3.50"
	syncRes, err := f.svc.SyncOffers(context.Background(), staticipsupplycontract.SyncOffersInput{
		ConnectionID:    connID,
		DefaultPriority: 10,
	})
	if err != nil {
		t.Fatalf("resync offers on fixed SKU: %v", err)
	}
	if syncRes.UpdatedSKUs != 0 {
		t.Fatalf("sync offers must not overwrite fixed SKU retail price, got %+v", syncRes)
	}
	views, _, err = f.svc.ListRoutes(staticipsupplycontract.RouteListFilter{ConnectionID: connID, Page: 1, PageSize: 20})
	if err != nil || len(views) != 1 {
		t.Fatalf("list routes after resync: len=%d err=%v", len(views), err)
	}
	if !views[0].LocalPrice.Decimal.Equal(decimal.NewFromFloat(49.90)) || views[0].PricingMode != staticipsupplydomain.PricingModeFixed {
		t.Fatalf("fixed SKU mutated by sync: price=%s mode=%s", views[0].LocalPrice.String(), views[0].PricingMode)
	}
	if !views[0].UpstreamPrice.Decimal.Equal(decimal.NewFromFloat(3.50)) {
		t.Fatalf("expected synced upstream_price=3.50, got %s", views[0].UpstreamPrice.String())
	}

	autoMode := staticipsupplydomain.PricingModeAuto
	if _, err := f.svc.UpdateRoute(staticipsupplycontract.UpdateRouteInput{
		ID:          routeID,
		PricingMode: &autoMode,
	}); err != nil {
		t.Fatalf("switch pricing_mode back to auto: %v", err)
	}
	views, _, err = f.svc.ListRoutes(staticipsupplycontract.RouteListFilter{ConnectionID: connID, Page: 1, PageSize: 20})
	if err != nil || len(views) != 1 || views[0].PricingMode != staticipsupplydomain.PricingModeAuto {
		t.Fatalf("expected pricing_mode=auto after switch, got views=%+v err=%v", views, err)
	}

	previewAuto, err := f.svc.PreviewReprice(staticipsupplyapp.RepriceInput{ConnectionID: connID})
	if err != nil {
		t.Fatalf("preview reprice after switching to auto: %v", err)
	}
	if len(previewAuto.PrimaryItems) != 1 || len(previewAuto.BackupMarginItems) != 0 {
		t.Fatalf("expected 1 primary item after switch to auto, got primary=%d backup=%d", len(previewAuto.PrimaryItems), len(previewAuto.BackupMarginItems))
	}
	if !previewAuto.PrimaryItems[0].NewLocalPrice.Decimal.Equal(decimal.NewFromFloat(42.00)) {
		t.Fatalf("expected recalculated price 42.00 (3.50 * 8.0 * 1.5), got %s", previewAuto.PrimaryItems[0].NewLocalPrice.String())
	}
	applyAuto, err := f.svc.ApplyReprice(staticipsupplyapp.RepriceInput{ConnectionID: connID})
	if err != nil {
		t.Fatalf("apply reprice after switching to auto: %v", err)
	}
	if applyAuto.UpdatedSKUs != 1 {
		t.Fatalf("expected 1 updated SKU, got %+v", applyAuto)
	}
	views, _, err = f.svc.ListRoutes(staticipsupplycontract.RouteListFilter{ConnectionID: connID, Page: 1, PageSize: 20})
	if err != nil || len(views) != 1 || !views[0].LocalPrice.Decimal.Equal(decimal.NewFromFloat(42.00)) {
		t.Fatalf("expected local_price=42.00 after auto reprice, got views=%+v err=%v", views, err)
	}

	zeroPrice := decimal.Zero
	negativePrice := decimal.NewFromFloat(-1.50)
	invalidMode := "manual"
	emptyMode := "   "
	for _, tc := range []struct {
		name  string
		input staticipsupplycontract.UpdateRouteInput
	}{
		{name: "zero local_price", input: staticipsupplycontract.UpdateRouteInput{ID: routeID, LocalPrice: &zeroPrice}},
		{name: "negative local_price", input: staticipsupplycontract.UpdateRouteInput{ID: routeID, LocalPrice: &negativePrice}},
		{name: "unknown pricing_mode", input: staticipsupplycontract.UpdateRouteInput{ID: routeID, PricingMode: &invalidMode}},
		{name: "empty pricing_mode", input: staticipsupplycontract.UpdateRouteInput{ID: routeID, PricingMode: &emptyMode}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := f.svc.UpdateRoute(tc.input); !errors.Is(err, staticipsupplycontract.ErrInvalidInput) {
				t.Fatalf("expected ErrInvalidInput for %s, got %v", tc.name, err)
			}
		})
	}

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	adminGroup := engine.Group("/api/v1/admin")
	staticipsupplyhttp.RegisterAdminRoutes(adminGroup, staticipsupplyhttp.NewAdminHandler(f.svc))

	putReq := httptest.NewRequest(
		http.MethodPut,
		fmt.Sprintf("/api/v1/admin/static-ips/routes/%d", routeID),
		bytes.NewBufferString(`{"local_price":"55.50"}`),
	)
	putReq.Header.Set("Content-Type", "application/json")
	putRec := httptest.NewRecorder()
	engine.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT route local_price failed: status=%d body=%s", putRec.Code, putRec.Body.String())
	}

	getReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/admin/static-ips/routes?connection_id=%d", connID), nil)
	getRec := httptest.NewRecorder()
	engine.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET routes failed: status=%d body=%s", getRec.Code, getRec.Body.String())
	}
	var listResp struct {
		StatusCode int                                     `json:"status_code"`
		Data       []staticipsupplycontract.RouteAdminView `json:"data"`
	}
	if err := json.Unmarshal(getRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal routes response: %v", err)
	}
	if listResp.StatusCode != 0 || len(listResp.Data) != 1 {
		t.Fatalf("unexpected routes response: %+v", listResp)
	}
	if listResp.Data[0].PricingMode != staticipsupplydomain.PricingModeFixed || !listResp.Data[0].LocalPrice.Decimal.Equal(decimal.NewFromFloat(55.50)) {
		t.Fatalf("expected HTTP route view pricing_mode=fixed local_price=55.50, got %+v", listResp.Data[0])
	}
}

func TestStaticIPRepriceRBAC(t *testing.T) {
	f := newRepriceFixture(t)
	connID := f.seedConnection(t, "RBACConn", constants.ConnectionProtocolIPDeep, 7.2, 50, true)

	authzSvc, err := authz.NewService(f.db)
	if err != nil {
		t.Fatalf("init authz service: %v", err)
	}
	if err := authzSvc.BootstrapBuiltinRoles(); err != nil {
		t.Fatalf("bootstrap builtin roles: %v", err)
	}
	if err := authzSvc.SetAdminRoles(101, []string{"operations"}); err != nil {
		t.Fatalf("assign operations role: %v", err)
	}
	if err := authzSvc.SetAdminRoles(102, []string{"readonly_auditor"}); err != nil {
		t.Fatalf("assign readonly_auditor role: %v", err)
	}
	if err := authzSvc.SetAdminRoles(103, []string{"integration"}); err != nil {
		t.Fatalf("assign integration role: %v", err)
	}

	roleAdminIDs := map[string]uint{
		"operations":       101,
		"readonly_auditor": 102,
		"integration":      103,
	}

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	adminGroup := engine.Group("/api/v1/admin")
	adminGroup.Use(func(c *gin.Context) {
		adminID, ok := roleAdminIDs[c.GetHeader("X-Test-Role")]
		if !ok {
			adminID = 102
		}
		obj := strings.TrimPrefix(c.FullPath(), "/api/v1")
		allowed, enforceErr := authzSvc.EnforceAdmin(adminID, obj, c.Request.Method)
		if enforceErr != nil || !allowed {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"status_code": 403, "msg": "forbidden"})
			return
		}
		c.Next()
	})
	staticipsupplyhttp.RegisterAdminRoutes(adminGroup, staticipsupplyhttp.NewAdminHandler(f.svc))

	payload, _ := json.Marshal(staticipsupplyapp.RepriceInput{ConnectionID: connID})
	createLinePayload, _ := json.Marshal(map[string]any{
		"code":           "rbac_test_line",
		"proxy_category": "residential",
		"name":           map[string]string{"zh-CN": "测试线", "zh-TW": "測試線", "en-US": "Test Line"},
	})

	cases := []struct {
		name     string
		role     string
		method   string
		endpoint string
		body     []byte
		wantCode int
	}{
		{
			name:     "operations can preview reprice",
			role:     "operations",
			method:   http.MethodPost,
			endpoint: "/api/v1/admin/static-ips/reprice/preview",
			body:     payload,
			wantCode: http.StatusOK,
		},
		{
			name:     "operations can apply reprice",
			role:     "operations",
			method:   http.MethodPost,
			endpoint: "/api/v1/admin/static-ips/reprice/apply",
			body:     payload,
			wantCode: http.StatusOK,
		},
		{
			name:     "integration can read product lines",
			role:     "integration",
			method:   http.MethodGet,
			endpoint: "/api/v1/admin/static-ips/lines",
			wantCode: http.StatusOK,
		},
		{
			name:     "integration cannot create product lines",
			role:     "integration",
			method:   http.MethodPost,
			endpoint: "/api/v1/admin/static-ips/lines",
			body:     createLinePayload,
			wantCode: http.StatusForbidden,
		},
		{
			name:     "integration cannot preview reprice",
			role:     "integration",
			method:   http.MethodPost,
			endpoint: "/api/v1/admin/static-ips/reprice/preview",
			body:     payload,
			wantCode: http.StatusForbidden,
		},
		{
			name:     "integration cannot apply reprice",
			role:     "integration",
			method:   http.MethodPost,
			endpoint: "/api/v1/admin/static-ips/reprice/apply",
			body:     payload,
			wantCode: http.StatusForbidden,
		},
		{
			name:     "readonly_auditor cannot preview reprice",
			role:     "readonly_auditor",
			method:   http.MethodPost,
			endpoint: "/api/v1/admin/static-ips/reprice/preview",
			body:     payload,
			wantCode: http.StatusForbidden,
		},
		{
			name:     "readonly_auditor cannot apply reprice",
			role:     "readonly_auditor",
			method:   http.MethodPost,
			endpoint: "/api/v1/admin/static-ips/reprice/apply",
			body:     payload,
			wantCode: http.StatusForbidden,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.endpoint, bytes.NewReader(tc.body))
			if len(tc.body) > 0 {
				req.Header.Set("Content-Type", "application/json")
			}
			req.Header.Set("X-Test-Role", tc.role)
			rec := httptest.NewRecorder()
			engine.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode {
				t.Fatalf("role=%s %s %s: got %d want %d body=%s", tc.role, tc.method, tc.endpoint, rec.Code, tc.wantCode, rec.Body.String())
			}
		})
	}
}

type reprice560Fixture struct {
	*supplyTestFixture
	connTarget     uint
	connOther      uint
	primarySKUIDs  []uint
	backupRouteIDs []uint
}

func seedReprice560SKUs(tb testing.TB) *reprice560Fixture {
	tb.Helper()
	f := newRepriceFixture(tb)
	connTarget := f.seedConnection(tb, "TargetConn", constants.ConnectionProtocolIPDeep, 7.2, 50, true)
	connOther := f.seedConnection(tb, "OtherPrimaryConn", "mock_provider", 7.0, 40, true)

	linePrimary, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_reprice_primary",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "重算主路由线", "en-US": "Reprice Primary"},
	})
	if err != nil {
		tb.Fatalf("create primary line: %v", err)
	}
	lineBackup, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "dc_reprice_backup",
		ProxyCategory: "datacenter",
		Name:          jsonmap.JSON{"zh-CN": "重算备路由线", "en-US": "Reprice Backup"},
	})
	if err != nil {
		tb.Fatalf("create backup line: %v", err)
	}

	countries := []string{"US", "CA", "JP", "SG", "HK", "TW", "KR", "AU", "GB", "DE", "FR", "NL", "BR", "IN"}
	cities := []string{"C1", "C2", "C3", "C4", "C5", "C6", "C7", "C8", "C9", "C10"}
	durations := []int{30, 60, 180, 360}
	// 14 * 10 * 4 = 560 SKUs per line.
	primarySKUs := make([]productdomain.ProductSKU, 0, 560)
	backupSKUs := make([]productdomain.ProductSKU, 0, 560)
	for _, country := range countries {
		for _, city := range cities {
			for idx, days := range durations {
				skuCode := staticipsupplydomain.BuildSKUCode(country, city, 10, days)
				primarySKUs = append(primarySKUs, productdomain.ProductSKU{
					ProductID: linePrimary.LocalProductID,
					SKUCode:   skuCode,
					SpecValuesJSON: jsonmap.JSON{
						"country_code":   country,
						"city_code":      city,
						"bandwidth_mbps": 10,
						"duration_days":  days,
						"renew_spec_key": staticipsupplydomain.BuildRenewSpecKey(linePrimary.Code, country, city, 10),
						"pricing_mode":   "auto",
					},
					PriceAmount:      money.FromDecimal(decimal.NewFromInt(int64(25 * (idx + 1)))),
					CostPriceAmount:  money.FromDecimal(decimal.NewFromInt(int64(15 * (idx + 1)))),
					ManualStockTotal: constants.ManualStockUnlimited,
					IsActive:         true,
				})
				backupSKUs = append(backupSKUs, productdomain.ProductSKU{
					ProductID: lineBackup.LocalProductID,
					SKUCode:   skuCode,
					SpecValuesJSON: jsonmap.JSON{
						"country_code":   country,
						"city_code":      city,
						"bandwidth_mbps": 10,
						"duration_days":  days,
						"renew_spec_key": staticipsupplydomain.BuildRenewSpecKey(lineBackup.Code, country, city, 10),
						"pricing_mode":   "auto",
					},
					PriceAmount:      money.FromDecimal(decimal.NewFromFloat(20.00)),
					CostPriceAmount:  money.FromDecimal(decimal.NewFromFloat(14.00)),
					ManualStockTotal: constants.ManualStockUnlimited,
					IsActive:         true,
				})
			}
		}
	}
	if err := f.db.CreateInBatches(&primarySKUs, 100).Error; err != nil {
		tb.Fatalf("insert primary skus: %v", err)
	}
	if err := f.db.CreateInBatches(&backupSKUs, 100).Error; err != nil {
		tb.Fatalf("insert backup skus: %v", err)
	}

	routes := make([]staticipsupplydomain.SKURoute, 0, 560*3)
	renewPlans := make([]staticipdomain.RenewPlan, 0, 560)
	primarySKUIDs := make([]uint, 0, 560)
	for _, sku := range primarySKUs {
		primarySKUIDs = append(primarySKUIDs, sku.ID)
		renewKey, _ := sku.SpecValuesJSON["renew_spec_key"].(string)
		days, _ := sku.SpecValuesJSON["duration_days"].(int)
		routes = append(routes, staticipsupplydomain.SKURoute{
			LocalSKUID:       sku.ID,
			ConnectionID:     connTarget,
			ProviderOfferKey: fmt.Sprintf("p1:%d", sku.ID),
			RenewSpecKey:     renewKey,
			ProviderSpecJSON: jsonmap.JSON{"setmeal_id": fmt.Sprintf("%dd", days)},
			UpstreamPrice:    money.FromDecimal(decimal.NewFromFloat(3.00)),
			UpstreamCurrency: "USD",
			Priority:         10,
			RouteStatus:      staticipsupplydomain.RouteStatusActive,
		})
		renewPlans = append(renewPlans, staticipdomain.RenewPlan{
			ConnectionID:   connTarget,
			LocalProductID: linePrimary.LocalProductID,
			LocalSKUID:     sku.ID,
			SpecKey:        renewKey,
			ProviderPlanID: fmt.Sprintf("plan-%d", sku.ID),
			Name:           fmt.Sprintf("%dd", days),
			DurationDays:   days,
			UpstreamPrice:  money.FromDecimal(decimal.NewFromFloat(3.00)),
			PriceAmount:    money.FromDecimal(decimal.NewFromFloat(25.00)),
			AutoPricing:    true,
			IsActive:       true,
		})
	}
	for _, sku := range backupSKUs {
		renewKey, _ := sku.SpecValuesJSON["renew_spec_key"].(string)
		routes = append(routes,
			staticipsupplydomain.SKURoute{
				LocalSKUID:       sku.ID,
				ConnectionID:     connOther,
				ProviderOfferKey: fmt.Sprintf("other:%d", sku.ID),
				RenewSpecKey:     renewKey,
				ProviderSpecJSON: jsonmap.JSON{"plan_id": "other"},
				UpstreamPrice:    money.FromDecimal(decimal.NewFromFloat(2.00)),
				UpstreamCurrency: "USD",
				Priority:         5,
				RouteStatus:      staticipsupplydomain.RouteStatusActive,
			},
			staticipsupplydomain.SKURoute{
				LocalSKUID:       sku.ID,
				ConnectionID:     connTarget,
				ProviderOfferKey: fmt.Sprintf("bak:%d", sku.ID),
				RenewSpecKey:     renewKey,
				ProviderSpecJSON: jsonmap.JSON{"plan_id": "bak"},
				UpstreamPrice:    money.FromDecimal(decimal.NewFromFloat(4.00)), // 4.00 * 7.2 = 28.80 > 20.00 -> negative margin
				UpstreamCurrency: "USD",
				Priority:         20,
				RouteStatus:      staticipsupplydomain.RouteStatusActive,
			},
		)
	}
	if err := f.db.CreateInBatches(&routes, 200).Error; err != nil {
		tb.Fatalf("insert routes: %v", err)
	}
	if err := f.db.CreateInBatches(&renewPlans, 200).Error; err != nil {
		tb.Fatalf("insert renew plans: %v", err)
	}

	var backupRouteIDs []uint
	if err := f.db.Model(&staticipsupplydomain.SKURoute{}).
		Where("connection_id = ? AND priority = 20", connTarget).
		Pluck("id", &backupRouteIDs).Error; err != nil {
		tb.Fatalf("pluck backup route ids: %v", err)
	}
	f.db.Logger = gormlogger.Default.LogMode(gormlogger.Silent)
	return &reprice560Fixture{
		supplyTestFixture: f,
		connTarget:        connTarget,
		connOther:         connOther,
		primarySKUIDs:     primarySKUIDs,
		backupRouteIDs:    backupRouteIDs,
	}
}

func TestStaticIPSupplyReprice560SKUsSingleTxGate(t *testing.T) {
	rf := seedReprice560SKUs(t)
	start := time.Now()
	res, err := rf.svc.ApplyReprice(staticipsupplyapp.RepriceInput{ConnectionID: rf.connTarget})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("apply reprice 560 SKUs failed: %v", err)
	}
	if res.UpdatedSKUs != 560 || res.UpdatedRenewPlans != 560 || res.PausedRoutes != 560 {
		t.Fatalf("expected 560 SKUs, 560 renew plans, 560 paused backup routes, got %+v", res)
	}
	t.Logf("560 SKU + 560 RenewPlan + 560 backup pause single tx elapsed=%s", elapsed)
	if raceDetectorEnabled {
		t.Logf("skipping 500ms wall-clock gate under -race (elapsed=%s)", elapsed)
		return
	}
	if elapsed > 500*time.Millisecond {
		t.Fatalf("single 560-SKU reprice transaction took %s (> 500ms gate)", elapsed)
	}
}

func BenchmarkStaticIPSupplyRaw560SKUUpdateBaseline(b *testing.B) {
	rf := seedReprice560SKUs(b)
	now := time.Now().UTC()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		price := money.FromDecimal(decimal.NewFromFloat(30.0 + float64(i%5)))
		cost := money.FromDecimal(decimal.NewFromFloat(20.0 + float64(i%5)))
		if err := rf.db.Transaction(func(tx *gorm.DB) error {
			for _, id := range rf.primarySKUIDs {
				if err := tx.Model(&productdomain.ProductSKU{}).
					Where("id = ? AND deleted_at IS NULL", id).
					Updates(map[string]any{
						"price_amount":      price,
						"cost_price_amount": cost,
						"updated_at":        now,
					}).Error; err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			b.Fatalf("baseline batch update failed: %v", err)
		}
	}
}

func BenchmarkStaticIPSupplyReprice560SKUs(b *testing.B) {
	origLogger := logger.L
	logger.L = zap.NewNop()
	b.Cleanup(func() { logger.L = origLogger })

	rf := seedReprice560SKUs(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		rate := 7.20
		if i%2 == 1 {
			rate = 7.30
		}
		rf.updateConnPricing(rf.connTarget, rate, 50, "none", nil)
		if err := rf.db.Model(&staticipsupplydomain.SKURoute{}).
			Where("id IN ?", rf.backupRouteIDs[:400]).
			Update("route_status", staticipsupplydomain.RouteStatusActive).Error; err != nil {
			b.Fatalf("reset backup routes part 1: %v", err)
		}
		if err := rf.db.Model(&staticipsupplydomain.SKURoute{}).
			Where("id IN ?", rf.backupRouteIDs[400:]).
			Update("route_status", staticipsupplydomain.RouteStatusActive).Error; err != nil {
			b.Fatalf("reset backup routes part 2: %v", err)
		}
		b.StartTimer()

		res, err := rf.svc.ApplyReprice(staticipsupplyapp.RepriceInput{ConnectionID: rf.connTarget})
		if err != nil {
			b.Fatalf("apply reprice failed (sqlite busy?): %v", err)
		}
		if res.UpdatedSKUs != 560 || res.UpdatedRenewPlans != 560 || res.PausedRoutes != 560 {
			b.Fatalf("unexpected counts on iter %d: %+v", i, res)
		}
	}
}

func TestStaticIPSupplySyncOffersScheme1BAndRenewPlanPricing(t *testing.T) {
	f := newRepriceFixture(t)
	policyExtra := jsonmap.JSON{
		"static_ip_pricing": map[string]any{
			"min_profit_per_30d": 20,
			"duration_discounts": map[string]any{
				"60":  95,
				"180": 90,
				"360": 85,
			},
		},
	}

	connCatalog := f.seedConnection(t, "CatalogScheme1B", constants.ConnectionProtocolIPDeep, 7.0, 50, true)
	f.updateConnPricing(connCatalog, 7.0, 50, "none", policyExtra)

	connPackage := f.seedConnection(t, "PackageScheme1B", constants.ConnectionProtocolIPDeep, 7.0, 50, true)
	f.updateConnPricing(connPackage, 7.0, 50, "none", policyExtra)

	lineCatalog, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_1b_cat",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "目录定价线", "en-US": "Catalog 1B"},
	})
	if err != nil {
		t.Fatalf("create catalog line: %v", err)
	}
	linePackage, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "dc_1b_pkg",
		ProxyCategory: "datacenter",
		Name:          jsonmap.JSON{"zh-CN": "套餐定价线", "en-US": "Package 1B"},
	})
	if err != nil {
		t.Fatalf("create package line: %v", err)
	}

	f.gateway.offers[connCatalog] = []upstream.StaticProxyOffer{
		{
			Product:    upstream.StaticProxyProduct{ID: "c30", ProxyType: "staticResidential", AreaCode: "NA", CountryCode: "US", CityCode: "LAX", Price: "3.00", Currency: "USD"},
			Package:    upstream.StaticProxyPackage{ID: "p30", Name: "30d", Type: "staticResidential", DurationDays: 30},
			Mbps:       10,
			QuoteBasis: "catalog",
		},
		{
			Product:    upstream.StaticProxyProduct{ID: "c60", ProxyType: "staticResidential", AreaCode: "NA", CountryCode: "US", CityCode: "LAX", Price: "3.00", Currency: "USD"},
			Package:    upstream.StaticProxyPackage{ID: "p60", Name: "60d", Type: "staticResidential", DurationDays: 60},
			Mbps:       10,
			QuoteBasis: "catalog",
		},
		{
			Product:    upstream.StaticProxyProduct{ID: "c180", ProxyType: "staticResidential", AreaCode: "NA", CountryCode: "US", CityCode: "LAX", Price: "3.00", Currency: "USD"},
			Package:    upstream.StaticProxyPackage{ID: "p180", Name: "180d", Type: "staticResidential", DurationDays: 180},
			Mbps:       10,
			QuoteBasis: "catalog",
		},
		{
			Product:    upstream.StaticProxyProduct{ID: "c360", ProxyType: "staticResidential", AreaCode: "NA", CountryCode: "US", CityCode: "LAX", Price: "3.00", Currency: "USD"},
			Package:    upstream.StaticProxyPackage{ID: "p360", Name: "360d", Type: "staticResidential", DurationDays: 360},
			Mbps:       10,
			QuoteBasis: "catalog",
		},
	}

	f.gateway.offers[connPackage] = []upstream.StaticProxyOffer{
		{
			Product:    upstream.StaticProxyProduct{ID: "k30", ProxyType: "staticDatacenter", AreaCode: "NA", CountryCode: "US", CityCode: "NYC", Price: "3.00", Currency: "USD"},
			Package:    upstream.StaticProxyPackage{ID: "k30", Name: "30d", Type: "staticDatacenter", DurationDays: 30},
			Mbps:       10,
			QuoteBasis: "package",
		},
		{
			Product:    upstream.StaticProxyProduct{ID: "k60", ProxyType: "staticDatacenter", AreaCode: "NA", CountryCode: "US", CityCode: "NYC", Price: "5.70", Currency: "USD"},
			Package:    upstream.StaticProxyPackage{ID: "k60", Name: "60d", Type: "staticDatacenter", DurationDays: 60},
			Mbps:       10,
			QuoteBasis: "package",
		},
		{
			Product:    upstream.StaticProxyProduct{ID: "k180", ProxyType: "staticDatacenter", AreaCode: "NA", CountryCode: "US", CityCode: "NYC", Price: "16.20", Currency: "USD"},
			Package:    upstream.StaticProxyPackage{ID: "k180", Name: "180d", Type: "staticDatacenter", DurationDays: 180},
			Mbps:       10,
			QuoteBasis: "package",
		},
		{
			Product:    upstream.StaticProxyProduct{ID: "k360", ProxyType: "staticDatacenter", AreaCode: "NA", CountryCode: "US", CityCode: "NYC", Price: "29.88", Currency: "USD"},
			Package:    upstream.StaticProxyPackage{ID: "k360", Name: "360d", Type: "staticDatacenter", DurationDays: 360},
			Mbps:       10,
			QuoteBasis: "package",
		},
	}

	if _, err := f.svc.SyncOffers(context.Background(), staticipsupplycontract.SyncOffersInput{
		ConnectionID:  connCatalog,
		ProductLineID: lineCatalog.ID,
	}); err != nil {
		t.Fatalf("sync catalog offers: %v", err)
	}
	if _, err := f.svc.SyncOffers(context.Background(), staticipsupplycontract.SyncOffersInput{
		ConnectionID:  connPackage,
		ProductLineID: linePackage.ID,
	}); err != nil {
		t.Fatalf("sync package offers: %v", err)
	}

	wantRetailByDays := map[int]string{
		30:  "41.00",
		60:  "77.90",
		180: "221.40",
		360: "418.20",
	}
	wantCatalogCostByDays := map[int]string{
		30:  "21.00",
		60:  "42.00",
		180: "126.00",
		360: "252.00",
	}
	wantPackageCostByDays := map[int]string{
		30:  "21.00",
		60:  "39.90",
		180: "113.40",
		360: "209.16",
	}

	assertLinePricing := func(label string, productID uint, city string, wantCosts map[int]string) {
		t.Helper()
		for days, wantRetail := range wantRetailByDays {
			skuCode := staticipsupplydomain.BuildSKUCode("US", city, 10, days)
			sku, err := f.store.GetSKUByProductAndCode(productID, skuCode)
			if err != nil || sku == nil {
				t.Fatalf("%s missing sku %s: err=%v", label, skuCode, err)
			}
			if sku.PriceAmount.String() != wantRetail {
				t.Fatalf("%s sku %s price = %s, want %s", label, skuCode, sku.PriceAmount.String(), wantRetail)
			}
			if sku.CostPriceAmount.String() != wantCosts[days] {
				t.Fatalf("%s sku %s cost = %s, want %s", label, skuCode, sku.CostPriceAmount.String(), wantCosts[days])
			}
		}
	}

	assertLinePricing("catalog", lineCatalog.LocalProductID, "LAX", wantCatalogCostByDays)
	assertLinePricing("package-no-double-discount", linePackage.LocalProductID, "NYC", wantPackageCostByDays)

	pkgPlans, err := f.store.ListSupplyRenewPlansByConnectionID(connPackage)
	if err != nil || len(pkgPlans) != 4 {
		t.Fatalf("expected 4 package renew plans, got len=%d err=%v", len(pkgPlans), err)
	}
	for _, p := range pkgPlans {
		if p.PriceAmount.String() != wantRetailByDays[p.DurationDays] {
			t.Fatalf("package renew plan %dd price = %s, want %s", p.DurationDays, p.PriceAmount.String(), wantRetailByDays[p.DurationDays])
		}
	}

	specManual := "dc_1b_pkg:US:SJC:10m"
	up30 := decimal.RequireFromString("3.00")
	up360 := decimal.RequireFromString("29.88")
	up180 := decimal.RequireFromString("16.20")
	autoTrue := true
	p30, err := f.svc.CreateSupplyRenewPlan(staticipsupplycontract.CreateSupplyRenewPlanInput{
		ConnectionID:   connPackage,
		ProductLineID:  linePackage.ID,
		SpecKey:        specManual,
		ProviderPlanID: "m30",
		DurationDays:   30,
		UpstreamPrice:  &up30,
		AutoPricing:    &autoTrue,
	})
	if err != nil {
		t.Fatalf("CreateSupplyRenewPlan 30d: %v", err)
	}
	if p30.PriceAmount.String() != "41.00" {
		t.Fatalf("manual 30d renew plan price = %s, want 41.00", p30.PriceAmount.String())
	}
	p360, err := f.svc.CreateSupplyRenewPlan(staticipsupplycontract.CreateSupplyRenewPlanInput{
		ConnectionID:   connPackage,
		ProductLineID:  linePackage.ID,
		SpecKey:        specManual,
		ProviderPlanID: "m360",
		DurationDays:   360,
		UpstreamPrice:  &up360,
		AutoPricing:    &autoTrue,
	})
	if err != nil {
		t.Fatalf("CreateSupplyRenewPlan 360d: %v", err)
	}
	if p360.PriceAmount.String() != "418.20" {
		t.Fatalf("manual 360d renew plan price = %s, want 418.20 (no double discount)", p360.PriceAmount.String())
	}
	days180 := 180
	updatedPlan, err := f.svc.UpdateSupplyRenewPlan(staticipsupplycontract.UpdateSupplyRenewPlanInput{
		ID:            p360.ID,
		DurationDays:  &days180,
		UpstreamPrice: &up180,
	})
	if err != nil {
		t.Fatalf("UpdateSupplyRenewPlan to 180d: %v", err)
	}
	if updatedPlan.PriceAmount.String() != "221.40" {
		t.Fatalf("updated 180d renew plan price = %s, want 221.40", updatedPlan.PriceAmount.String())
	}
}

func TestStaticIPRepriceScheme1BAndMinProfitPer30dWarning(t *testing.T) {
	f := newRepriceFixture(t)
	connA := f.seedConnection(t, "Scheme1BPrimary", constants.ConnectionProtocolIPDeep, 7.0, 50, true)
	connB := f.seedConnection(t, "Scheme1BBackup", "mock_provider", 7.0, 50, true)

	line, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_reprice_1b",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "方案1B重算线", "en-US": "Scheme 1B Reprice"},
	})
	if err != nil {
		t.Fatalf("create product line: %v", err)
	}

	sku30 := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "US-LAX-10M-30D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code": "US", "city_code": "LAX", "bandwidth_mbps": 10, "duration_days": 30,
			"renew_spec_key": "res_reprice_1b:US:LAX:10m", "pricing_mode": "auto",
		},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("31.50")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("21.00")),
		IsActive:        true,
	}
	sku360 := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "US-LAX-10M-360D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code": "US", "city_code": "LAX", "bandwidth_mbps": 10, "duration_days": 360,
			"renew_spec_key": "res_reprice_1b:US:LAX:10m", "pricing_mode": "auto",
		},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("313.74")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("209.16")),
		IsActive:        true,
	}
	skuFixed := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "US-NYC-10M-30D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code": "US", "city_code": "NYC", "bandwidth_mbps": 10, "duration_days": 30,
			"renew_spec_key": "res_reprice_1b:US:NYC:10m", "pricing_mode": "fixed",
		},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("35.00")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("21.00")),
		IsActive:        true,
	}
	skuNegBackup := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "US-SEA-10M-30D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code": "US", "city_code": "SEA", "bandwidth_mbps": 10, "duration_days": 30,
			"renew_spec_key": "res_reprice_1b:US:SEA:10m", "pricing_mode": "auto",
		},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("41.00")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("21.00")),
		IsActive:        true,
	}
	for _, s := range []*productdomain.ProductSKU{sku30, sku360, skuFixed, skuNegBackup} {
		if err := f.db.Create(s).Error; err != nil {
			t.Fatalf("create sku %s: %v", s.SKUCode, err)
		}
	}

	p10, p20 := 10, 20
	up3 := decimal.RequireFromString("3.00")
	up2988 := decimal.RequireFromString("29.88")
	up4 := decimal.RequireFromString("4.00")
	up65 := decimal.RequireFromString("6.50")

	mustUpsert := func(in staticipsupplycontract.UpsertRouteInput) *staticipsupplydomain.SKURoute {
		t.Helper()
		r, err := f.svc.UpsertRoute(in)
		if err != nil {
			t.Fatalf("upsert route %s: %v", in.ProviderOfferKey, err)
		}
		return r
	}
	mustUpsert(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID: sku30.ID, ConnectionID: connA, ProviderOfferKey: "a:lax:30",
		RenewSpecKey: "res_reprice_1b:US:LAX:10m", ProviderSpec: jsonmap.JSON{"setmeal_id": "30"}, UpstreamPrice: &up3, Priority: &p10,
	})
	mustUpsert(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID: sku360.ID, ConnectionID: connA, ProviderOfferKey: "a:lax:360",
		RenewSpecKey: "res_reprice_1b:US:LAX:10m", ProviderSpec: jsonmap.JSON{"setmeal_id": "360"}, UpstreamPrice: &up2988, Priority: &p10,
	})
	mustUpsert(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID: skuFixed.ID, ConnectionID: connA, ProviderOfferKey: "a:nyc:30",
		RenewSpecKey: "res_reprice_1b:US:NYC:10m", ProviderSpec: jsonmap.JSON{"setmeal_id": "30"}, UpstreamPrice: &up3, Priority: &p10,
	})
	mustUpsert(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID: skuNegBackup.ID, ConnectionID: connA, ProviderOfferKey: "a:sea:30",
		RenewSpecKey: "res_reprice_1b:US:SEA:10m", ProviderSpec: jsonmap.JSON{"setmeal_id": "30"}, UpstreamPrice: &up3, Priority: &p10,
	})
	routeBLowProfit := mustUpsert(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID: sku30.ID, ConnectionID: connB, ProviderOfferKey: "b:lax:30",
		RenewSpecKey: "res_reprice_1b:US:LAX:10m", ProviderSpec: jsonmap.JSON{"setmeal_id": "30"}, UpstreamPrice: &up4, Priority: &p20,
	})
	routeBNegative := mustUpsert(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID: skuNegBackup.ID, ConnectionID: connB, ProviderOfferKey: "b:sea:30",
		RenewSpecKey: "res_reprice_1b:US:SEA:10m", ProviderSpec: jsonmap.JSON{"setmeal_id": "30"}, UpstreamPrice: &up65, Priority: &p20,
	})

	plan30 := &staticipdomain.RenewPlan{
		ConnectionID: connA, LocalProductID: line.LocalProductID, LocalSKUID: 0,
		SpecKey: "res_reprice_1b:US:LAX:10m", ProviderPlanID: "30", Name: "30d", DurationDays: 30,
		UpstreamPrice: money.FromDecimal(up3), PriceAmount: money.FromDecimal(decimal.RequireFromString("31.50")),
		AutoPricing: true, IsActive: true,
	}
	plan360 := &staticipdomain.RenewPlan{
		ConnectionID: connA, LocalProductID: line.LocalProductID, LocalSKUID: 0,
		SpecKey: "res_reprice_1b:US:LAX:10m", ProviderPlanID: "360", Name: "360d", DurationDays: 360,
		UpstreamPrice: money.FromDecimal(up2988), PriceAmount: money.FromDecimal(decimal.RequireFromString("313.74")),
		AutoPricing: true, IsActive: true,
	}
	for _, p := range []*staticipdomain.RenewPlan{plan30, plan360} {
		if err := f.db.Create(p).Error; err != nil {
			t.Fatalf("create renew plan %s: %v", p.Name, err)
		}
	}

	policyExtra := jsonmap.JSON{
		"static_ip_pricing": map[string]any{
			"min_profit_per_30d": 20,
			"duration_discounts": map[string]any{
				"60":  95,
				"180": 90,
				"360": 85,
			},
		},
	}
	f.updateConnPricing(connA, 7.0, 50, "none", policyExtra)
	f.updateConnPricing(connB, 7.0, 50, "none", jsonmap.JSON{
		"static_ip_pricing": map[string]any{
			"min_profit_per_30d": 20,
		},
	})

	previewA, err := f.svc.PreviewReprice(staticipsupplyapp.RepriceInput{ConnectionID: connA})
	if err != nil {
		t.Fatalf("preview reprice A: %v", err)
	}
	if !previewA.MinProfitPer30d.Equal(decimal.NewFromInt(20)) {
		t.Fatalf("previewA.MinProfitPer30d = %s, want 20", previewA.MinProfitPer30d)
	}
	if len(previewA.DurationDiscounts) != 3 || !previewA.DurationDiscounts[360].Equal(decimal.NewFromInt(85)) {
		t.Fatalf("unexpected previewA.DurationDiscounts: %+v", previewA.DurationDiscounts)
	}

	primaryBySKU := make(map[uint]staticipsupplyapp.RepricePrimaryItem, len(previewA.PrimaryItems))
	for _, item := range previewA.PrimaryItems {
		primaryBySKU[item.LocalSKUID] = item
	}
	item30 := primaryBySKU[sku30.ID]
	if item30.NewLocalPrice.String() != "41.00" || item30.ProfitPer30d.String() != "20.00" || !item30.DiscountRate.Equal(decimal.NewFromInt(100)) || item30.MarginWarning {
		t.Fatalf("unexpected 30d primary item: %+v", item30)
	}
	item360 := primaryBySKU[sku360.ID]
	if item360.NewLocalPrice.String() != "418.20" || item360.ProfitPer30d.String() != "17.42" || !item360.DiscountRate.Equal(decimal.NewFromInt(85)) || !item360.MarginWarning {
		t.Fatalf("unexpected 360d primary item: %+v", item360)
	}
	if len(item360.RenewPlans) != 1 || item360.RenewPlans[0].NewPrice.String() != "418.20" {
		t.Fatalf("expected 360d renew plan repriced to 418.20, got %+v", item360.RenewPlans)
	}

	if len(previewA.BackupMarginItems) != 1 {
		t.Fatalf("expected 1 fixed-price item for A, got %d", len(previewA.BackupMarginItems))
	}
	fixedAudit := previewA.BackupMarginItems[0]
	if fixedAudit.ImpactType != staticipsupplyapp.RepriceImpactFixedPrice ||
		fixedAudit.ProfitPer30d.String() != "14.00" ||
		!fixedAudit.MarginWarning ||
		fixedAudit.NegativeMargin ||
		fixedAudit.WillPause {
		t.Fatalf("unexpected fixed-price audit item: %+v", fixedAudit)
	}

	if _, err := f.svc.ApplyReprice(staticipsupplyapp.RepriceInput{ConnectionID: connA}); err != nil {
		t.Fatalf("apply reprice A: %v", err)
	}
	reloaded360, _ := f.store.GetSKUByID(sku360.ID)
	if reloaded360.PriceAmount.String() != "418.20" {
		t.Fatalf("applied 360d SKU price = %s, want 418.20", reloaded360.PriceAmount.String())
	}
	var reloadedPlan360 staticipdomain.RenewPlan
	if err := f.db.First(&reloadedPlan360, plan360.ID).Error; err != nil {
		t.Fatalf("reload plan360: %v", err)
	}
	if reloadedPlan360.PriceAmount.String() != "418.20" {
		t.Fatalf("applied 360d renew plan price = %s, want 418.20", reloadedPlan360.PriceAmount.String())
	}

	previewB, err := f.svc.PreviewReprice(staticipsupplyapp.RepriceInput{ConnectionID: connB})
	if err != nil {
		t.Fatalf("preview reprice B: %v", err)
	}
	if len(previewB.BackupMarginItems) != 2 {
		t.Fatalf("expected 2 backup items for B, got %d", len(previewB.BackupMarginItems))
	}
	backupByRoute := make(map[uint]staticipsupplyapp.RepriceBackupMarginItem, 2)
	for _, item := range previewB.BackupMarginItems {
		backupByRoute[item.RouteID] = item
	}
	lowProfitItem := backupByRoute[routeBLowProfit.ID]
	if lowProfitItem.ProfitPer30d.String() != "13.00" || !lowProfitItem.MarginWarning || lowProfitItem.NegativeMargin || lowProfitItem.WillPause {
		t.Fatalf("low-profit backup route should warn without pausing, got %+v", lowProfitItem)
	}
	negItem := backupByRoute[routeBNegative.ID]
	if negItem.ProfitPer30d.String() != "-4.50" || !negItem.MarginWarning || !negItem.NegativeMargin || !negItem.WillPause {
		t.Fatalf("negative-margin backup route should pause, got %+v", negItem)
	}

	applyB, err := f.svc.ApplyReprice(staticipsupplyapp.RepriceInput{ConnectionID: connB})
	if err != nil {
		t.Fatalf("apply reprice B: %v", err)
	}
	if applyB.PausedRoutes != 1 || len(applyB.PausedRouteIDs) != 1 || applyB.PausedRouteIDs[0] != routeBNegative.ID {
		t.Fatalf("expected only negative-margin route paused, got %+v", applyB)
	}
	reloadedLowProfit, _ := f.store.GetRouteByID(routeBLowProfit.ID)
	reloadedNeg, _ := f.store.GetRouteByID(routeBNegative.ID)
	if reloadedLowProfit.RouteStatus != staticipsupplydomain.RouteStatusActive {
		t.Fatalf("low-profit route must stay active, got %s", reloadedLowProfit.RouteStatus)
	}
	if reloadedNeg.RouteStatus != staticipsupplydomain.RouteStatusPaused {
		t.Fatalf("negative-margin route must be paused, got %s", reloadedNeg.RouteStatus)
	}
}
