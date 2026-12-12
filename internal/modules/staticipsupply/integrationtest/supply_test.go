package integrationtest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dujiao-next/internal/authz"
	staticipsupplybootstrap "github.com/dujiao-next/internal/bootstrap/staticipsupply"
	"github.com/dujiao-next/internal/constants"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	memberleveldomain "github.com/dujiao-next/internal/modules/memberlevel/domain"
	memberlevelgormstore "github.com/dujiao-next/internal/modules/memberlevel/infrastructure/gormstore"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	staticipdomain "github.com/dujiao-next/internal/modules/staticip/domain"
	staticipsupplyapp "github.com/dujiao-next/internal/modules/staticipsupply/application"
	staticipsupplycontract "github.com/dujiao-next/internal/modules/staticipsupply/contract"
	staticipsupplydomain "github.com/dujiao-next/internal/modules/staticipsupply/domain"
	staticipsupplygormstore "github.com/dujiao-next/internal/modules/staticipsupply/infrastructure/gormstore"
	staticipsupplyhttp "github.com/dujiao-next/internal/modules/staticipsupply/transport/http"
	"github.com/dujiao-next/internal/persistence/gormutil"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type stubProviderGateway struct {
	connections map[uint]staticipsupplycontract.ConnectionSummary
	offers      map[uint][]upstream.StaticProxyOffer
}

func (g *stubProviderGateway) EnsureStaticProxyConnection(connectionID uint) (*staticipsupplycontract.ConnectionSummary, error) {
	conn, ok := g.connections[connectionID]
	if !ok {
		return nil, staticipsupplycontract.ErrConnectionNotFound
	}
	copyConn := conn
	return &copyConn, nil
}

func (g *stubProviderGateway) GetConnectionSummary(connectionID uint) (*staticipsupplycontract.ConnectionSummary, error) {
	conn, ok := g.connections[connectionID]
	if !ok {
		return nil, nil
	}
	copyConn := conn
	return &copyConn, nil
}

func (g *stubProviderGateway) ListConnectionSummariesByIDs(ids []uint) (map[uint]staticipsupplycontract.ConnectionSummary, error) {
	out := make(map[uint]staticipsupplycontract.ConnectionSummary, len(ids))
	for _, id := range ids {
		if conn, ok := g.connections[id]; ok {
			out[id] = conn
		}
	}
	return out, nil
}

func (g *stubProviderGateway) ListStaticOffers(_ context.Context, connectionID uint) ([]upstream.StaticProxyOffer, error) {
	return g.offers[connectionID], nil
}

type stubCurrencyProvider struct {
	currency string
}

func (c stubCurrencyProvider) GetSiteCurrency(defaultValue string) (string, error) {
	if c.currency != "" {
		return c.currency, nil
	}
	return defaultValue, nil
}

type supplyTestFixture struct {
	db      *gorm.DB
	store   *staticipsupplygormstore.Store
	gateway *stubProviderGateway
	svc     *staticipsupplyapp.Service
	now     time.Time
}

func newSupplyFixture(t testing.TB) *supplyTestFixture {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("db handle: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	if err := db.AutoMigrate(
		&categorydomain.Category{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&siteconnectiondomain.Connection{},
		&settingsstore.SettingRecord{},
		&staticipsupplydomain.ProductLine{},
		&staticipsupplydomain.SKURoute{},
		&staticipdomain.RenewPlan{},
		&userdomain.User{},
		&memberleveldomain.MemberLevel{},
		&memberleveldomain.MemberLevelPrice{},
		&memberleveldomain.UserProductPrice{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	if err := gormutil.EnableSQLiteForeignKeys(db); err != nil {
		t.Fatalf("enable sqlite foreign keys: %v", err)
	}

	fixture := &supplyTestFixture{
		db:    db,
		store: staticipsupplygormstore.New(db),
		gateway: &stubProviderGateway{
			connections: make(map[uint]staticipsupplycontract.ConnectionSummary),
			offers:      make(map[uint][]upstream.StaticProxyOffer),
		},
		now: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	}

	settingRepo := settingsstore.New(db)
	svc := staticipsupplyapp.NewService(staticipsupplyapp.Options{
		Repository:       fixture.store,
		Settings:         settingRepo,
		CurrencyProvider: settingsapp.NewService(settingRepo),
		ProviderGateway:  fixture.gateway,
		Now:              func() time.Time { return fixture.now },
	})
	fixture.svc = svc
	return fixture
}

func (f *supplyTestFixture) seedConnection(t testing.TB, name, protocol string, rate, markup float64, allowNew bool) uint {
	t.Helper()
	conn := &siteconnectiondomain.Connection{
		Name:               name,
		BaseURL:            "https://stub.invalid",
		ApiKey:             "key-" + name,
		ApiSecret:          "secret-" + name,
		Protocol:           protocol,
		Status:             constants.ConnectionStatusActive,
		ExchangeRate:       decimal.NewFromFloat(rate),
		PriceMarkupPercent: decimal.NewFromFloat(markup),
		PriceRoundingMode:  "none",
		AllowNewPurchase:   allowNew,
		AllowRenew:         true,
	}
	if err := f.db.Create(conn).Error; err != nil {
		t.Fatalf("create connection: %v", err)
	}
	if !allowNew {
		if err := f.db.Model(conn).Update("allow_new_purchase", false).Error; err != nil {
			t.Fatalf("disable allow_new_purchase: %v", err)
		}
		conn.AllowNewPurchase = false
	}
	f.gateway.connections[conn.ID] = staticipsupplycontract.ConnectionSummary{
		ID:                 conn.ID,
		Name:               conn.Name,
		Protocol:           conn.Protocol,
		Status:             conn.Status,
		ExchangeRate:       conn.ExchangeRate,
		PriceMarkupPercent: conn.PriceMarkupPercent,
		PriceRoundingMode:  conn.PriceRoundingMode,
		AllowNewPurchase:   conn.AllowNewPurchase,
		AllowRenew:         conn.AllowRenew,
	}
	return conn.ID
}

func TestStaticIPSupplyRouteResolutionThreeStates(t *testing.T) {
	f := newSupplyFixture(t)
	connPrimary := f.seedConnection(t, "ProviderAlpha", constants.ConnectionProtocolIPDeep, 7.2, 50, true)
	connBackup := f.seedConnection(t, "ProviderBeta", "mock_provider", 7.2, 40, true)

	regularCategory := &categorydomain.Category{
		Slug:     "regular-card-category",
		NameJSON: jsonmap.JSON{"zh-CN": "普通分类", "en-US": "Regular Category"},
		IsActive: true,
	}
	if err := f.db.Create(regularCategory).Error; err != nil {
		t.Fatalf("create regular category: %v", err)
	}
	regularProduct := &productdomain.Product{
		CategoryID:        regularCategory.ID,
		Slug:              "regular-card-product",
		TitleJSON:         jsonmap.JSON{"zh-CN": "普通商品", "en-US": "Regular"},
		PurchaseType:      constants.ProductPurchaseMember,
		FulfillmentType:   constants.FulfillmentTypeAuto,
		CatalogVisibility: constants.ProductCatalogVisibilityPublic,
		IsActive:          true,
	}
	if err := f.db.Create(regularProduct).Error; err != nil {
		t.Fatalf("create regular product: %v", err)
	}
	regularSKU := &productdomain.ProductSKU{
		ProductID:   regularProduct.ID,
		SKUCode:     "DEFAULT",
		PriceAmount: money.FromDecimal(decimal.NewFromInt(10)),
		IsActive:    true,
	}
	if err := f.db.Create(regularSKU).Error; err != nil {
		t.Fatalf("create regular sku: %v", err)
	}

	spec, owned, err := f.svc.ResolvePurchaseRoute(regularSKU.ID, nil)
	if err != nil || owned || spec != nil {
		t.Fatalf("expected non-static SKU -> (nil, false, nil), got (%+v, %v, %v)", spec, owned, err)
	}

	// Create a static IP product line and SKU with no routes yet: must still be owned=true + ErrNoHealthyStaticIPRoute.
	line, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_std",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "静态住宅标准版", "zh-TW": "靜態住宅標準版", "en-US": "Static Residential"},
	})
	if err != nil {
		t.Fatalf("create product line: %v", err)
	}
	sku := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   "US-LAX-10M-30D",
		SpecValuesJSON: jsonmap.JSON{
			"country_code":   "US",
			"city_code":      "LAX",
			"bandwidth_mbps": 10,
			"duration_days":  30,
			"renew_spec_key": "res_std:US:LAX:10m",
			"pricing_mode":   "auto",
		},
		PriceAmount: money.FromDecimal(decimal.NewFromInt(35)),
		IsActive:    true,
	}
	if err := f.db.Create(sku).Error; err != nil {
		t.Fatalf("create static ip sku: %v", err)
	}

	fallback, owned, err := f.svc.ResolvePurchaseRoute(sku.ID, nil)
	if !owned || !errors.Is(err, staticipsupplycontract.ErrNoHealthyStaticIPRoute) || fallback == nil {
		t.Fatalf("expected owned=true + ErrNoHealthyStaticIPRoute for routeless static IP SKU, got (%+v, %v, %v)", fallback, owned, err)
	}

	// Add primary (priority 10) and backup (priority 20) routes.
	p10, p20 := 10, 20
	price3 := decimal.NewFromFloat(3.0)
	price35 := decimal.NewFromFloat(3.5)
	route1, err := f.svc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       sku.ID,
		ConnectionID:     connPrimary,
		ProviderOfferKey: "ipdeep:NA:US:LAX:pkg30:0:10",
		ProviderSpec:     jsonmap.JSON{"area_code": "NA", "country_code": "US", "city_code": "LAX", "setmeal_id": "pkg30"},
		UpstreamPrice:    &price3,
		Priority:         &p10,
	})
	if err != nil {
		t.Fatalf("upsert primary route: %v", err)
	}
	route2, err := f.svc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       sku.ID,
		ConnectionID:     connBackup,
		ProviderOfferKey: "beta:US:LAX:30d",
		ProviderSpec:     jsonmap.JSON{"plan_id": "us_lax_30d"},
		UpstreamPrice:    &price35,
		Priority:         &p20,
	})
	if err != nil {
		t.Fatalf("upsert backup route: %v", err)
	}

	// State 2a: selects highest-priority healthy route.
	resolved, owned, err := f.svc.ResolvePurchaseRoute(sku.ID, nil)
	if err != nil || !owned || resolved == nil {
		t.Fatalf("expected healthy route, got (%+v, %v, %v)", resolved, owned, err)
	}
	if resolved.RouteID != route1.ID || resolved.ConnectionID != connPrimary {
		t.Fatalf("expected primary route %d/conn %d, got %d/%d", route1.ID, connPrimary, resolved.RouteID, resolved.ConnectionID)
	}
	if resolved.RenewSpecKey != "res_std:US:LAX:10m" {
		t.Fatalf("unexpected renew_spec_key: %s", resolved.RenewSpecKey)
	}
	if resolved.UpstreamSpec["renew_spec_key"] != "res_std:US:LAX:10m" {
		t.Fatalf("upstream_spec missing renew_spec_key: %+v", resolved.UpstreamSpec)
	}

	// State 2b: excluding primary switches cleanly to backup route.
	resolvedBackup, owned, err := f.svc.ResolvePurchaseRoute(sku.ID, []uint{connPrimary})
	if err != nil || !owned || resolvedBackup == nil {
		t.Fatalf("expected backup route, got (%+v, %v, %v)", resolvedBackup, owned, err)
	}
	if resolvedBackup.RouteID != route2.ID || resolvedBackup.ConnectionID != connBackup {
		t.Fatalf("expected backup route %d/conn %d, got %d/%d", route2.ID, connBackup, resolvedBackup.RouteID, resolvedBackup.ConnectionID)
	}

	// State 3: pausing all routes returns owned=true + ErrNoHealthyStaticIPRoute (never falls back).
	paused := staticipsupplydomain.RouteStatusPaused
	if _, err := f.svc.UpdateRoute(staticipsupplycontract.UpdateRouteInput{ID: route1.ID, RouteStatus: &paused}); err != nil {
		t.Fatalf("pause route1: %v", err)
	}
	if _, err := f.svc.UpdateRoute(staticipsupplycontract.UpdateRouteInput{ID: route2.ID, RouteStatus: &paused}); err != nil {
		t.Fatalf("pause route2: %v", err)
	}
	fallback, owned, err = f.svc.ResolvePurchaseRoute(sku.ID, nil)
	if !owned || !errors.Is(err, staticipsupplycontract.ErrNoHealthyStaticIPRoute) {
		t.Fatalf("expected owned=true + ErrNoHealthyStaticIPRoute when all paused, got (%+v, %v, %v)", fallback, owned, err)
	}
	if fallback == nil || fallback.ConnectionID != connPrimary {
		t.Fatalf("expected fallback connection_id=%d, got %+v", connPrimary, fallback)
	}
}

func TestStaticIPSupplyAtomicCircuitOpen(t *testing.T) {
	f := newSupplyFixture(t)
	connID := f.seedConnection(t, "IPDeepPrimary", constants.ConnectionProtocolIPDeep, 7.2, 50, true)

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
		},
		PriceAmount: money.FromDecimal(decimal.NewFromInt(20)),
		IsActive:    true,
	}
	if err := f.db.Create(sku).Error; err != nil {
		t.Fatalf("create sku: %v", err)
	}
	route, err := f.svc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       sku.ID,
		ConnectionID:     connID,
		ProviderOfferKey: "ipdeep:AP:JP:TYO:pkg30:0:10",
		ProviderSpec:     jsonmap.JSON{"area_code": "AP", "country_code": "JP", "city_code": "TYO", "setmeal_id": "pkg30"},
	})
	if err != nil {
		t.Fatalf("upsert route: %v", err)
	}

	// Failure 1 and 2 keep route active.
	for i := 1; i <= 2; i++ {
		if err := f.svc.RecordRouteFailure(route.ID, "product_out_of_stock"); err != nil {
			t.Fatalf("failure %d: %v", i, err)
		}
		loaded, err := f.store.GetRouteByID(route.ID)
		if err != nil {
			t.Fatalf("reload route: %v", err)
		}
		if loaded.ConsecutiveFailures != i || loaded.RouteStatus != staticipsupplydomain.RouteStatusActive || loaded.CircuitOpenUntil != nil {
			t.Fatalf("after failure %d expected active/count=%d, got status=%s count=%d openUntil=%v", i, i, loaded.RouteStatus, loaded.ConsecutiveFailures, loaded.CircuitOpenUntil)
		}
	}

	// Failure 3 atomically flips route to circuit_open with cooldown.
	if err := f.svc.RecordRouteFailure(route.ID, "product_out_of_stock"); err != nil {
		t.Fatalf("failure 3: %v", err)
	}
	loaded, err := f.store.GetRouteByID(route.ID)
	if err != nil {
		t.Fatalf("reload route: %v", err)
	}
	if loaded.ConsecutiveFailures != 3 || loaded.RouteStatus != staticipsupplydomain.RouteStatusCircuitOpen || loaded.CircuitOpenUntil == nil {
		t.Fatalf("expected circuit_open after 3 failures, got status=%s count=%d openUntil=%v", loaded.RouteStatus, loaded.ConsecutiveFailures, loaded.CircuitOpenUntil)
	}
	if loaded.LastFailureCode != "product_out_of_stock" {
		t.Fatalf("expected last_failure_code=product_out_of_stock, got %q", loaded.LastFailureCode)
	}

	// During cooldown, route is skipped by resolver and marked out_of_stock in public catalog.
	f.now = f.now.Add(10 * time.Minute)
	if _, owned, err := f.svc.ResolvePurchaseRoute(sku.ID, nil); !owned || !errors.Is(err, staticipsupplycontract.ErrNoHealthyStaticIPRoute) {
		t.Fatalf("expected ErrNoHealthyStaticIPRoute during cooldown, got owned=%v err=%v", owned, err)
	}
	cat, err := f.svc.GetPublicCatalog(context.Background(), staticipsupplycontract.CatalogQueryOptions{})
	if err != nil {
		t.Fatalf("get public catalog: %v", err)
	}
	if len(cat.ProductLines) != 1 || len(cat.ProductLines[0].Countries) != 1 || cat.ProductLines[0].Countries[0].Cities[0].SKUs[0].Available {
		t.Fatalf("expected SKU unavailable during circuit cooldown: %+v", cat.ProductLines)
	}

	// After cooldown expires, route automatically recovers as a selectable candidate.
	f.now = f.now.Add(25 * time.Minute)
	resolved, owned, err := f.svc.ResolvePurchaseRoute(sku.ID, nil)
	if err != nil || !owned || resolved == nil || resolved.RouteID != route.ID {
		t.Fatalf("expected route recovery after cooldown, got (%+v, %v, %v)", resolved, owned, err)
	}

	// Manual reset clears consecutive failures and circuit_open_until.
	reset, err := f.svc.ResetRouteCircuit(route.ID)
	if err != nil {
		t.Fatalf("reset circuit: %v", err)
	}
	if reset.RouteStatus != staticipsupplydomain.RouteStatusActive || reset.ConsecutiveFailures != 0 || reset.CircuitOpenUntil != nil || reset.LastFailureCode != "" {
		t.Fatalf("expected clean reset route, got %+v", reset)
	}
}

func TestStaticIPSupplyPublicCatalogHidesProviderSecrets(t *testing.T) {
	f := newSupplyFixture(t)
	connIPDeep := f.seedConnection(t, "SecretSupplierIPDeep", constants.ConnectionProtocolIPDeep, 7.0, 50, true)
	connExpensive := f.seedConnection(t, "ExpensiveBackupProvider", "mock_provider", 7.0, 20, true)

	// Wire member pricing adapter via bootstrap package.
	levelRepo := memberlevelgormstore.NewLevelStore(f.db)
	levelPriceRepo := memberlevelgormstore.NewPriceStore(f.db)
	userPriceRepo := memberlevelgormstore.NewUserPriceStore(f.db)
	vip := &memberleveldomain.MemberLevel{
		Slug:         "vip",
		NameJSON:     jsonmap.JSON{"zh-CN": "VIP", "en-US": "VIP"},
		DiscountRate: money.FromDecimal(decimal.NewFromInt(80)),
		IsActive:     true,
		SortOrder:    10,
	}
	if err := levelRepo.Create(vip); err != nil {
		t.Fatalf("create vip level: %v", err)
	}

	svcWithPricing, err := staticipsupplybootstrap.New(staticipsupplybootstrap.Dependencies{
		Repository:       f.store,
		Settings:         settingsstore.New(f.db),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
		MemberLevels:     levelRepo,
		LevelPrices:      levelPriceRepo,
		UserPrices:       userPriceRepo,
	})
	if err != nil {
		t.Fatalf("bootstrap service: %v", err)
	}

	resLine, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_std",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "静态住宅", "zh-TW": "靜態住宅", "en-US": "Static Residential"},
		SortOrder:     10,
	})
	if err != nil {
		t.Fatalf("create residential line: %v", err)
	}
	dcLine, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "dc_std",
		ProxyCategory: "datacenter",
		Name:          jsonmap.JSON{"zh-CN": "静态机房", "zh-TW": "靜態機房", "en-US": "Static Datacenter"},
		SortOrder:     20,
	})
	if err != nil {
		t.Fatalf("create datacenter line: %v", err)
	}
	// Disabled line must not appear in public catalog.
	if _, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "disabled_line",
		ProxyCategory: "mobile",
		Name:          jsonmap.JSON{"zh-CN": "禁用线路", "en-US": "Disabled"},
		Status:        staticipsupplydomain.ProductLineStatusDisabled,
	}); err != nil {
		t.Fatalf("create disabled line: %v", err)
	}

	// Add wholesale tiers to residential dedicated product.
	tiers := productdomain.WholesalePriceTiers{
		{MinQuantity: 5, UnitPrice: money.FromDecimal(decimal.NewFromInt(28))},
		{MinQuantity: 10, UnitPrice: money.FromDecimal(decimal.NewFromInt(25))},
	}
	if err := f.db.Model(&productdomain.Product{}).Where("id = ?", resLine.LocalProductID).Update("wholesale_prices", tiers).Error; err != nil {
		t.Fatalf("set wholesale tiers: %v", err)
	}

	// Sync offers from IPDEEP (residential + datacenter) and heterogeneous backup (negative margin -> auto-paused).
	f.gateway.offers[connIPDeep] = []upstream.StaticProxyOffer{
		{
			Product: upstream.StaticProxyProduct{
				ID: "p1", ProxyType: "staticResidential", AreaCode: "NA", CountryCode: "US", CityCode: "LA", Price: "3.00", Currency: "USD",
			},
			Package:    upstream.StaticProxyPackage{ID: "30d", Type: "staticResidential", DurationDays: 30},
			Mbps:       10,
			QuoteBasis: "catalog",
		},
		{
			Product: upstream.StaticProxyProduct{
				ID: "p2", ProxyType: "staticDataCenter", AreaCode: "AP", CountryCode: "JP", CityCode: "TYO", Price: "2.00", Currency: "USD",
			},
			Package:    upstream.StaticProxyPackage{ID: "dc30", Type: "staticDataCenter", DurationDays: 30},
			Mbps:       10,
			QuoteBasis: "catalog",
		},
	}
	syncRes, err := f.svc.SyncOffers(context.Background(), staticipsupplycontract.SyncOffersInput{
		ConnectionID:    connIPDeep,
		DefaultPriority: 10,
	})
	if err != nil {
		t.Fatalf("sync ipdeep offers: %v", err)
	}
	if syncRes.CreatedSKUs != 2 || syncRes.CreatedRoutes != 2 {
		t.Fatalf("unexpected sync result: %+v", syncRes)
	}

	// Expensive backup with cost 7 * 10 = 70 > retail 31.50 must auto-pause and leave retail price intact (R7).
	// Also include a heterogeneous provider offer with alias country "UK" and empty city/bandwidth -> GB/RANDOM/0m.
	f.gateway.offers[connExpensive] = []upstream.StaticProxyOffer{
		{
			Product: upstream.StaticProxyProduct{
				ID: "b1", ProxyType: "residential", CountryCode: "US", CityCode: "LAX", Price: "10.00", Currency: "USD",
				ProviderMeta: jsonmap.JSON{"offer_key": "expensive:US:LAX:30d", "stock_status": "in_stock"},
			},
			Package:    upstream.StaticProxyPackage{ID: "m1", Type: "residential", DurationDays: 30},
			Mbps:       10,
			QuoteBasis: "package",
		},
		{
			Product: upstream.StaticProxyProduct{
				ID: "b2", ProxyType: "residential", CountryCode: "UK", CityCode: "", Price: "4.00", Currency: "USD",
				ProviderMeta: jsonmap.JSON{"offer_key": "het:UK:random:30d", "stock_status": "in_stock"},
			},
			Package:    upstream.StaticProxyPackage{ID: "m2", Type: "residential", DurationDays: 30},
			Mbps:       0,
			QuoteBasis: "package",
		},
	}
	backupRes, err := f.svc.SyncOffers(context.Background(), staticipsupplycontract.SyncOffersInput{
		ConnectionID:    connExpensive,
		DefaultPriority: 50,
	})
	if err != nil {
		t.Fatalf("sync backup offers: %v", err)
	}
	if backupRes.PausedNegativeMargin != 1 || backupRes.CreatedSKUs != 1 {
		t.Fatalf("expected 1 negative-margin backup paused and 1 GB-RANDOM SKU created, got %+v", backupRes)
	}

	if _, err := f.svc.SaveHotCountries([]string{"JP", "us"}); err != nil {
		t.Fatalf("save hot countries: %v", err)
	}

	// Verify dedicated products do NOT leak into general public product listing.
	prodStore := productgormstore.NewProductStore(f.db)
	publicProducts, total, err := prodStore.List(productcontract.ListFilter{OnlyActive: true, Page: 1, PageSize: 50})
	if err != nil {
		t.Fatalf("list public products: %v", err)
	}
	if total != 0 || len(publicProducts) != 0 {
		t.Fatalf("dedicated static IP products leaked into public products list: total=%d items=%+v", total, publicProducts)
	}

	// Serve via real HTTP handler and verify serialized JSON hides all provider secrets.
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	public := engine.Group("/api/v1/public")
	staticipsupplyhttp.RegisterPublicRoutes(public, staticipsupplyhttp.NewPublicHandler(
		svcWithPricing,
		func(_ *gin.Context) (uint, uint) { return 77, vip.ID },
	))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/public/static-ips/catalog", nil)
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected HTTP 200, got %d body=%s", rec.Code, rec.Body.String())
	}

	rawBody := rec.Body.String()
	for _, forbidden := range []string{
		"connection_id",
		"upstream_price",
		"upstream_currency",
		"provider_offer_key",
		"provider_spec",
		"SecretSupplierIPDeep",
		"ExpensiveBackupProvider",
		"ipdeep",
		"disabled_line",
	} {
		if strings.Contains(strings.ToLower(rawBody), strings.ToLower(forbidden)) {
			t.Fatalf("public catalog JSON leaked forbidden secret %q: %s", forbidden, rawBody)
		}
	}

	var envelope struct {
		StatusCode int                                  `json:"status_code"`
		Data       staticipsupplycontract.PublicCatalog `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if envelope.StatusCode != 0 {
		t.Fatalf("expected status_code=0, got %d", envelope.StatusCode)
	}
	if len(envelope.Data.ProductLines) != 2 {
		t.Fatalf("expected 2 active product lines, got %d", len(envelope.Data.ProductLines))
	}
	if envelope.Data.ProductLines[0].LocalProductID != resLine.LocalProductID || envelope.Data.ProductLines[1].LocalProductID != dcLine.LocalProductID {
		t.Fatalf("unexpected product line order/ids: %+v", envelope.Data.ProductLines)
	}
	if envelope.Data.ProductLines[0].Name["zh-CN"] != "静态住宅" {
		t.Fatalf("expected scanned product line name, got %+v", envelope.Data.ProductLines[0].Name)
	}
	// Verify heterogeneous UK/empty-city offer normalized to GB/RANDOM.
	foundGBRandom := false
	for _, c := range envelope.Data.ProductLines[0].Countries {
		if c.Code == "GB" && len(c.Cities) == 1 && c.Cities[0].Code == staticipsupplydomain.CityCodeRandom {
			foundGBRandom = true
		}
	}
	if !foundGBRandom {
		t.Fatalf("expected normalized GB/RANDOM city in residential line, got %+v", envelope.Data.ProductLines[0].Countries)
	}
	skuOpt := envelope.Data.ProductLines[0].Countries[0].Cities[0].SKUs[0]
	if skuOpt.LocalProductID != resLine.LocalProductID || skuOpt.LocalSKUID == 0 {
		t.Fatalf("missing local product/sku ids: %+v", skuOpt)
	}
	// Base price = 3 * 7 * 1.5 = 31.50; VIP 80% = 25.20.
	if !skuOpt.UnitPrice.Decimal.Equal(decimal.NewFromFloat(25.20)) || skuOpt.MemberPrice == nil || skuOpt.OriginalPrice == nil {
		t.Fatalf("expected VIP discounted price 25.20 (from 31.50), got %+v", skuOpt)
	}
	if len(skuOpt.WholesaleTiers) != 2 {
		t.Fatalf("expected 2 wholesale tiers, got %+v", skuOpt.WholesaleTiers)
	}
}

func TestStaticIPSupplyLayoutGuard(t *testing.T) {
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve caller filename")
	}
	moduleRoot := filepath.Clean(filepath.Join(filepath.Dir(filename), ".."))
	repoRoot := filepath.Clean(filepath.Join(moduleRoot, "..", "..", ".."))

	// Module root must have 0 Go files.
	rootEntries, err := os.ReadDir(moduleRoot)
	if err != nil {
		t.Fatalf("read module root: %v", err)
	}
	for _, entry := range rootEntries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".go") {
			t.Fatalf("staticipsupply module root must not contain Go files: %s", entry.Name())
		}
	}

	// Count prod Go files per subpackage and total across module.
	totalProd := 0
	subpkgProd := make(map[string]int)
	if err := filepath.WalkDir(moduleRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			return walkErr
		}
		lower := strings.ToLower(entry.Name())
		if strings.Contains(lower, "compat") || strings.Contains(lower, "legacy") || strings.Contains(lower, "facade") {
			t.Errorf("forbidden prod filename in staticipsupply: %s", path)
		}
		dir := filepath.Dir(path)
		subpkgProd[dir]++
		totalProd++
		return nil
	}); err != nil {
		t.Fatalf("walk module root: %v", err)
	}
	if totalProd > 20 {
		t.Fatalf("staticipsupply total prod Go files %d exceeds budget 20", totalProd)
	}
	for dir, count := range subpkgProd {
		if count > 12 {
			t.Fatalf("subpackage %s has %d prod Go files (budget 12)", dir, count)
		}
	}

	// Bootstrap package budget <= 4 Go files.
	bootstrapDir := filepath.Join(repoRoot, "internal", "bootstrap", "staticipsupply")
	bsEntries, err := os.ReadDir(bootstrapDir)
	if err != nil {
		t.Fatalf("read bootstrap dir: %v", err)
	}
	bsGoCount := 0
	for _, entry := range bsEntries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".go") {
			bsGoCount++
		}
	}
	if bsGoCount > 4 {
		t.Fatalf("internal/bootstrap/staticipsupply has %d Go files (budget 4)", bsGoCount)
	}
}

func TestStaticIPSupplySyncOffersInitializesRenewPlansAndProtectsManualLock(t *testing.T) {
	f := newSupplyFixture(t)
	connID := f.seedConnection(t, "IPDeepRenewInit", constants.ConnectionProtocolIPDeep, 7.0, 50, true)

	line, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_std",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "静态住宅", "zh-TW": "靜態住宅", "en-US": "Static Residential"},
	})
	if err != nil {
		t.Fatalf("create product line: %v", err)
	}

	f.gateway.offers[connID] = []upstream.StaticProxyOffer{
		{
			Product: upstream.StaticProxyProduct{
				ID: "p-us-la", ProxyType: "staticResidential", AreaCode: "NA", CountryCode: "US", CityCode: "LA", Price: "3.00", Currency: "USD",
			},
			Package:    upstream.StaticProxyPackage{ID: "30", Name: "30 Days", Type: "staticResidential", DurationDays: 30},
			Mbps:       10,
			QuoteBasis: "catalog",
		},
		{
			Product: upstream.StaticProxyProduct{
				ID: "p-us-la", ProxyType: "staticResidential", AreaCode: "NA", CountryCode: "US", CityCode: "LA", Price: "3.00", Currency: "USD",
			},
			Package:    upstream.StaticProxyPackage{ID: "180", Name: "180 Days", Type: "staticResidential", DurationDays: 180},
			Mbps:       10,
			QuoteBasis: "catalog",
		},
		{
			Product: upstream.StaticProxyProduct{
				ID: "p-us-ny", ProxyType: "staticResidential", AreaCode: "NA", CountryCode: "US", CityCode: "NYC", Price: "4.00", Currency: "USD",
			},
			Package:    upstream.StaticProxyPackage{ID: "", Name: "30 Days", Type: "staticResidential", DurationDays: 30},
			Mbps:       10,
			QuoteBasis: "catalog",
		},
	}

	if _, err := f.svc.SyncOffers(context.Background(), staticipsupplycontract.SyncOffersInput{
		ConnectionID: connID,
	}); err != nil {
		t.Fatalf("SyncOffers first run: %v", err)
	}

	var plans []staticipdomain.RenewPlan
	if err := f.db.Where("deleted_at IS NULL AND connection_id = ?", connID).Order("duration_days ASC, id ASC").Find(&plans).Error; err != nil {
		t.Fatalf("query renew plans: %v", err)
	}
	if len(plans) != 2 {
		t.Fatalf("expected 2 auto-initialized renew plans (30d & 180d, skipping empty setmeal_id), got %d: %+v", len(plans), plans)
	}
	if plans[0].LocalSKUID != 0 || plans[0].SpecKey != "res_std:US:LAX:10m" || plans[0].ProviderPlanID != "30" || plans[0].DurationDays != 30 {
		t.Fatalf("unexpected 30d plan: %+v", plans[0])
	}
	if plans[0].LocalProductID != line.LocalProductID || !plans[0].AutoPricing || !plans[0].IsActive {
		t.Fatalf("unexpected 30d plan flags/product: %+v", plans[0])
	}
	if !plans[0].PriceAmount.Decimal.Equal(decimal.RequireFromString("31.50")) {
		t.Fatalf("expected 30d price 31.50, got %s", plans[0].PriceAmount.String())
	}
	if plans[1].LocalSKUID != 0 || plans[1].SpecKey != "res_std:US:LAX:10m" || plans[1].ProviderPlanID != "180" || plans[1].DurationDays != 180 {
		t.Fatalf("unexpected 180d plan: %+v", plans[1])
	}
	if !plans[1].PriceAmount.Decimal.Equal(decimal.RequireFromString("189.00")) {
		t.Fatalf("expected 180d price 189.00, got %s", plans[1].PriceAmount.String())
	}

	if err := f.db.Model(&staticipdomain.RenewPlan{}).Where("id = ?", plans[0].ID).Updates(map[string]any{
		"price_amount": money.FromDecimal(decimal.RequireFromString("88.88")),
		"auto_pricing": false,
	}).Error; err != nil {
		t.Fatalf("lock 30d plan: %v", err)
	}
	f.gateway.offers[connID][0].Product.Price = "5.00"
	f.gateway.offers[connID][1].Product.Price = "5.00"

	if _, err := f.svc.SyncOffers(context.Background(), staticipsupplycontract.SyncOffersInput{
		ConnectionID: connID,
	}); err != nil {
		t.Fatalf("SyncOffers second run: %v", err)
	}

	var reloaded []staticipdomain.RenewPlan
	if err := f.db.Where("deleted_at IS NULL AND connection_id = ?", connID).Order("duration_days ASC, id ASC").Find(&reloaded).Error; err != nil {
		t.Fatalf("reload renew plans: %v", err)
	}
	if len(reloaded) != 2 {
		t.Fatalf("expected 2 renew plans after re-sync (no duplicates), got %d", len(reloaded))
	}
	if reloaded[0].ID != plans[0].ID || reloaded[0].AutoPricing || !reloaded[0].PriceAmount.Decimal.Equal(decimal.RequireFromString("88.88")) {
		t.Fatalf("expected locked 30d plan preserved at 88.88 (id=%d), got %+v", plans[0].ID, reloaded[0])
	}
	if reloaded[1].ID != plans[1].ID || !reloaded[1].AutoPricing || !reloaded[1].PriceAmount.Decimal.Equal(decimal.RequireFromString("315.00")) {
		t.Fatalf("expected auto 180d plan updated to 315.00 (id=%d), got %+v", plans[1].ID, reloaded[1])
	}
}

func TestStaticIPSupplySyncOffersConcurrentNoDuplicateRenewPlans(t *testing.T) {
	f := newSupplyFixture(t)
	connID := f.seedConnection(t, "IPDeepConcurrent", constants.ConnectionProtocolIPDeep, 7.2, 50, true)

	if _, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_conc",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "并发测试", "zh-TW": "併發測試", "en-US": "Concurrent Test"},
	}); err != nil {
		t.Fatalf("create product line: %v", err)
	}

	f.gateway.offers[connID] = []upstream.StaticProxyOffer{
		{
			Product: upstream.StaticProxyProduct{
				ID: "p-us-la", ProxyType: "staticResidential", AreaCode: "NA", CountryCode: "US", CityCode: "LAX", Price: "3.00", Currency: "USD",
			},
			Package:    upstream.StaticProxyPackage{ID: "30", Name: "30 Days", Type: "staticResidential", DurationDays: 30},
			Mbps:       10,
			QuoteBasis: "catalog",
		},
		{
			Product: upstream.StaticProxyProduct{
				ID: "p-us-la", ProxyType: "staticResidential", AreaCode: "NA", CountryCode: "US", CityCode: "LAX", Price: "3.00", Currency: "USD",
			},
			Package:    upstream.StaticProxyPackage{ID: "90", Name: "90 Days", Type: "staticResidential", DurationDays: 90},
			Mbps:       10,
			QuoteBasis: "catalog",
		},
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.svc.SyncOffers(context.Background(), staticipsupplycontract.SyncOffersInput{
				ConnectionID: connID,
			})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent SyncOffers returned error: %v", err)
		}
	}

	var count int64
	if err := f.db.Model(&staticipdomain.RenewPlan{}).Where("deleted_at IS NULL AND connection_id = ? AND local_sku_id = 0", connID).Count(&count).Error; err != nil {
		t.Fatalf("count renew plans: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected exactly 2 renew plans after concurrent SyncOffers, got %d", count)
	}
}

func TestStaticIPSupplyRenewPlansAdminEndpointsAndRBAC(t *testing.T) {
	f := newSupplyFixture(t)
	connID := f.seedConnection(t, "IPDeepRenewAdmin", constants.ConnectionProtocolIPDeep, 7.0, 50, true)

	line, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_adm",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "后台管理线", "zh-TW": "後台管理線", "en-US": "Admin Line"},
	})
	if err != nil {
		t.Fatalf("create product line: %v", err)
	}

	legacyPlan := &staticipdomain.RenewPlan{
		ConnectionID:   connID,
		LocalProductID: line.LocalProductID,
		LocalSKUID:     999,
		SpecKey:        "res_adm:US:LAX:10m",
		ProviderPlanID: "legacy-30",
		Name:           "Legacy 30d",
		DurationDays:   30,
		UpstreamPrice:  money.FromDecimal(decimal.RequireFromString("3.00")),
		PriceAmount:    money.FromDecimal(decimal.RequireFromString("40.00")),
		Currency:       "CNY",
		AutoPricing:    false,
		IsActive:       true,
	}
	if err := f.db.Create(legacyPlan).Error; err != nil {
		t.Fatalf("seed legacy renew plan: %v", err)
	}

	authzSvc, err := authz.NewService(f.db)
	if err != nil {
		t.Fatalf("init authz: %v", err)
	}
	if err := authzSvc.BootstrapBuiltinRoles(); err != nil {
		t.Fatalf("bootstrap roles: %v", err)
	}
	roleAdminIDs := map[string]uint{
		"integration":      201,
		"operations":       202,
		"support":          203,
		"readonly_auditor": 204,
	}
	for role, id := range roleAdminIDs {
		if err := authzSvc.SetAdminRoles(id, []string{role}); err != nil {
			t.Fatalf("assign role %s: %v", role, err)
		}
	}

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	adminGroup := engine.Group("/api/v1/admin")
	adminGroup.Use(func(c *gin.Context) {
		adminID, ok := roleAdminIDs[c.GetHeader("X-Test-Role")]
		if !ok {
			adminID = 204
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

	doReq := func(role, method, path string, body any) *httptest.ResponseRecorder {
		var reader *bytes.Reader
		if body != nil {
			raw, _ := json.Marshal(body)
			reader = bytes.NewReader(raw)
		} else {
			reader = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, reader)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-Role", role)
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		return rec
	}

	createPayload := map[string]any{
		"connection_id":     connID,
		"product_line_id":   line.ID,
		"spec_key":          "res_adm:US:LAX:10m",
		"provider_plan_id":  "30",
		"name":              "30 Days Manual",
		"duration_days":     30,
		"upstream_price":    "3.00",
		"upstream_currency": "USD",
		"price_amount":      "55.00",
		"currency":          "CNY",
		"auto_pricing":      false,
		"is_active":         false,
		"sort_order":        30,
	}
	createRec := doReq("integration", http.MethodPost, "/api/v1/admin/static-ips/supply/renew-plans", createPayload)
	if createRec.Code != http.StatusOK {
		t.Fatalf("integration POST create expected 200, got %d body=%s", createRec.Code, createRec.Body.String())
	}
	var createResp struct {
		StatusCode int                                             `json:"status_code"`
		Data       staticipsupplycontract.SupplyRenewPlanAdminView `json:"data"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &createResp); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	createdID := createResp.Data.ID
	if createdID == 0 || createResp.Data.LocalSKUID != 0 || createResp.Data.IsActive || createResp.Data.AutoPricing {
		t.Fatalf("expected created supply plan with local_sku_id=0, is_active=false, auto_pricing=false, got %+v", createResp.Data)
	}

	var dbPlan staticipdomain.RenewPlan
	if err := f.db.First(&dbPlan, createdID).Error; err != nil {
		t.Fatalf("load created plan from DB: %v", err)
	}
	if dbPlan.IsActive || dbPlan.AutoPricing || dbPlan.LocalSKUID != 0 {
		t.Fatalf("expected DB is_active=false, auto_pricing=false, local_sku_id=0, got %+v", dbPlan)
	}

	listRec := doReq("operations", http.MethodGet, fmt.Sprintf("/api/v1/admin/static-ips/supply/renew-plans?connection_id=%d&spec_key=US:LAX", connID), nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("operations GET list expected 200, got %d body=%s", listRec.Code, listRec.Body.String())
	}
	var listResp struct {
		StatusCode int                                               `json:"status_code"`
		Data       []staticipsupplycontract.SupplyRenewPlanAdminView `json:"data"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode list response: %v", err)
	}
	if len(listResp.Data) != 1 || listResp.Data[0].ID != createdID {
		t.Fatalf("expected only supply renew plan id=%d (excluding legacy local_sku_id=999), got %+v", createdID, listResp.Data)
	}

	updateRec := doReq("operations", http.MethodPut, fmt.Sprintf("/api/v1/admin/static-ips/supply/renew-plans/%d", createdID), map[string]any{
		"price_amount": "66.66",
		"is_active":    true,
		"auto_pricing": false,
	})
	if updateRec.Code != http.StatusOK {
		t.Fatalf("operations PUT update expected 200, got %d body=%s", updateRec.Code, updateRec.Body.String())
	}
	var updateResp struct {
		StatusCode int                                             `json:"status_code"`
		Data       staticipsupplycontract.SupplyRenewPlanAdminView `json:"data"`
	}
	if err := json.Unmarshal(updateRec.Body.Bytes(), &updateResp); err != nil {
		t.Fatalf("decode update response: %v", err)
	}
	if updateResp.Data.ID != createdID || !updateResp.Data.PriceAmount.Decimal.Equal(decimal.RequireFromString("66.66")) || !updateResp.Data.IsActive || updateResp.Data.AutoPricing {
		t.Fatalf("unexpected updated plan: %+v", updateResp.Data)
	}
	legacyUpdateRec := doReq("integration", http.MethodPut, fmt.Sprintf("/api/v1/admin/static-ips/supply/renew-plans/%d", legacyPlan.ID), map[string]any{
		"price_amount": "12.34",
	})
	if legacyUpdateRec.Code == http.StatusOK {
		var env struct {
			StatusCode int `json:"status_code"`
		}
		_ = json.Unmarshal(legacyUpdateRec.Body.Bytes(), &env)
		if env.StatusCode == 0 {
			t.Fatalf("supply PUT must not modify legacy local_sku_id!=0 plan %d", legacyPlan.ID)
		}
	}

	for _, deniedRole := range []string{"support", "readonly_auditor"} {
		for _, tc := range []struct {
			method string
			path   string
			body   any
		}{
			{http.MethodGet, "/api/v1/admin/static-ips/supply/renew-plans", nil},
			{http.MethodPost, "/api/v1/admin/static-ips/supply/renew-plans", createPayload},
			{http.MethodPut, fmt.Sprintf("/api/v1/admin/static-ips/supply/renew-plans/%d", createdID), map[string]any{"price_amount": "77.00"}},
		} {
			rec := doReq(deniedRole, tc.method, tc.path, tc.body)
			if rec.Code != http.StatusForbidden {
				t.Fatalf("role %s on %s %s expected 403 Forbidden, got %d body=%s", deniedRole, tc.method, tc.path, rec.Code, rec.Body.String())
			}
		}
	}
}

func TestPublicCatalogNon81CityAndCountryFallbackNames(t *testing.T) {
	f := newSupplyFixture(t)
	connID := f.seedConnection(t, "secret-ipdeep-provider", constants.ConnectionProtocolIPDeep, 7, 20, true)

	line, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_geo_fallback",
		ProxyCategory: staticipsupplydomain.ProxyCategoryResidential,
		Name:          jsonmap.JSON{"zh-CN": "静态住宅", "zh-TW": "靜態住宅", "en-US": "Residential"},
		Status:        staticipsupplydomain.ProductLineStatusActive,
	})
	if err != nil {
		t.Fatalf("CreateProductLine: %v", err)
	}

	f.gateway.offers[connID] = []upstream.StaticProxyOffer{
		{
			Product: upstream.StaticProxyProduct{
				ID:          "offer-lax",
				ProxyType:   "static_residential",
				CountryCode: "US",
				CountryName: "美国",
				CityCode:    "LAX",
				CityName:    "自定义洛杉矶",
				Price:       "5.00",
				Currency:    "USD",
				ProviderMeta: jsonmap.JSON{
					"stock_status": staticipsupplydomain.StockStatusInStock,
				},
			},
			Package:    upstream.StaticProxyPackage{ID: "pkg-30", Name: "30天", DurationDays: 30, Type: "static_residential"},
			Mbps:       10,
			QuoteBasis: "package",
		},
		{
			Product: upstream.StaticProxyProduct{
				ID:          "offer-aus",
				ProxyType:   "static_residential",
				CountryCode: "US",
				CountryName: "美国",
				CityCode:    "AUS",
				CityName:    "奥斯汀",
				Price:       "5.50",
				Currency:    "USD",
				ProviderMeta: jsonmap.JSON{
					"stock_status": staticipsupplydomain.StockStatusInStock,
				},
			},
			Package:    upstream.StaticProxyPackage{ID: "pkg-30", Name: "30天", DurationDays: 30, Type: "static_residential"},
			Mbps:       10,
			QuoteBasis: "package",
		},
		{
			Product: upstream.StaticProxyProduct{
				ID:          "offer-noname",
				ProxyType:   "static_residential",
				CountryCode: "US",
				CountryName: "美国",
				CityCode:    "ZZZ",
				CityName:    "",
				Price:       "6.00",
				Currency:    "USD",
				ProviderMeta: jsonmap.JSON{
					"stock_status": staticipsupplydomain.StockStatusInStock,
				},
			},
			Package:    upstream.StaticProxyPackage{ID: "pkg-30", Name: "30天", DurationDays: 30, Type: "static_residential"},
			Mbps:       10,
			QuoteBasis: "package",
		},
		{
			Product: upstream.StaticProxyProduct{
				ID:          "offer-other-country",
				ProxyType:   "static_residential",
				CountryCode: "IS",
				CountryName: "冰岛",
				CityCode:    "REK",
				CityName:    "雷克雅未克",
				Price:       "8.00",
				Currency:    "USD",
				ProviderMeta: jsonmap.JSON{
					"stock_status": staticipsupplydomain.StockStatusInStock,
				},
			},
			Package:    upstream.StaticProxyPackage{ID: "pkg-30", Name: "30天", DurationDays: 30, Type: "static_residential"},
			Mbps:       10,
			QuoteBasis: "package",
		},
	}

	if _, err := f.svc.SyncOffers(context.Background(), staticipsupplycontract.SyncOffersInput{
		ConnectionID:  connID,
		ProductLineID: line.ID,
	}); err != nil {
		t.Fatalf("SyncOffers: %v", err)
	}

	legacyUSCitySKU := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   staticipsupplydomain.BuildSKUCode("US", "SLC", 10, 30),
		SpecValuesJSON: jsonmap.JSON{
			"country_code":   "US",
			"city_code":      "SLC",
			"bandwidth_mbps": 10,
			"duration_days":  30,
			"renew_spec_key": staticipsupplydomain.BuildRenewSpecKey(line.Code, "US", "SLC", 10),
		},
		PriceAmount:      money.FromDecimal(decimal.RequireFromString("45.00")),
		CostPriceAmount:  money.FromDecimal(decimal.RequireFromString("35.00")),
		ManualStockTotal: constants.ManualStockUnlimited,
		IsActive:         true,
	}
	if err := f.db.Create(legacyUSCitySKU).Error; err != nil {
		t.Fatalf("seed legacy US/SLC sku: %v", err)
	}
	if err := f.db.Create(&staticipsupplydomain.SKURoute{
		LocalSKUID:       legacyUSCitySKU.ID,
		ConnectionID:     connID,
		ProviderOfferKey: "legacy:us:slc:30",
		RenewSpecKey:     staticipsupplydomain.BuildRenewSpecKey(line.Code, "US", "SLC", 10),
		ProviderSpecJSON: jsonmap.JSON{"country_code": "US", "city_code": "SLC", "city_name": "盐湖城"},
		UpstreamPrice:    money.FromDecimal(decimal.RequireFromString("5.00")),
		UpstreamCurrency: "USD",
		StockStatus:      staticipsupplydomain.StockStatusInStock,
		Priority:         100,
		RouteStatus:      staticipsupplydomain.RouteStatusActive,
	}).Error; err != nil {
		t.Fatalf("seed legacy US/SLC route: %v", err)
	}

	legacyPTCountrySKU := &productdomain.ProductSKU{
		ProductID: line.LocalProductID,
		SKUCode:   staticipsupplydomain.BuildSKUCode("PT", "OPO", 10, 30),
		SpecValuesJSON: jsonmap.JSON{
			"country_code":   "PT",
			"city_code":      "OPO",
			"bandwidth_mbps": 10,
			"duration_days":  30,
			"renew_spec_key": staticipsupplydomain.BuildRenewSpecKey(line.Code, "PT", "OPO", 10),
		},
		PriceAmount:      money.FromDecimal(decimal.RequireFromString("50.00")),
		CostPriceAmount:  money.FromDecimal(decimal.RequireFromString("38.00")),
		ManualStockTotal: constants.ManualStockUnlimited,
		IsActive:         true,
	}
	if err := f.db.Create(legacyPTCountrySKU).Error; err != nil {
		t.Fatalf("seed legacy PT/OPO sku: %v", err)
	}
	if err := f.db.Create(&staticipsupplydomain.SKURoute{
		LocalSKUID:       legacyPTCountrySKU.ID,
		ConnectionID:     connID,
		ProviderOfferKey: "legacy:pt:opo:30",
		RenewSpecKey:     staticipsupplydomain.BuildRenewSpecKey(line.Code, "PT", "OPO", 10),
		ProviderSpecJSON: jsonmap.JSON{"country_code": "PT", "country_name": "葡萄牙", "city_code": "OPO", "city_name": "波尔图"},
		UpstreamPrice:    money.FromDecimal(decimal.RequireFromString("5.50")),
		UpstreamCurrency: "USD",
		StockStatus:      staticipsupplydomain.StockStatusInStock,
		Priority:         100,
		RouteStatus:      staticipsupplydomain.RouteStatusActive,
	}).Error; err != nil {
		t.Fatalf("seed legacy PT/OPO route: %v", err)
	}

	catalog, err := f.svc.GetPublicCatalog(context.Background(), staticipsupplycontract.CatalogQueryOptions{Now: f.now})
	if err != nil {
		t.Fatalf("GetPublicCatalog: %v", err)
	}
	rawJSON, err := json.Marshal(catalog)
	if err != nil {
		t.Fatalf("marshal catalog: %v", err)
	}
	payload := string(rawJSON)
	for _, forbidden := range []string{"connection_id", "secret-ipdeep-provider", "ipdeep", "upstream_price", "provider_spec"} {
		if strings.Contains(strings.ToLower(payload), strings.ToLower(forbidden)) {
			t.Fatalf("public catalog leaked %q: %s", forbidden, payload)
		}
	}

	if len(catalog.ProductLines) != 1 {
		t.Fatalf("expected 1 product line, got %d", len(catalog.ProductLines))
	}
	countriesByCode := map[string]staticipsupplycontract.PublicCountry{}
	for _, c := range catalog.ProductLines[0].Countries {
		countriesByCode[c.Code] = c
	}

	us, ok := countriesByCode["US"]
	if !ok {
		t.Fatalf("missing US country in catalog")
	}
	citiesByCode := map[string]staticipsupplycontract.PublicCity{}
	for _, city := range us.Cities {
		citiesByCode[city.Code] = city
	}
	if got := citiesByCode["LAX"].Name["zh-CN"]; got != "洛杉矶" {
		t.Fatalf("81-city LAX zh-CN = %v, want standard 洛杉矶", got)
	}
	if got := citiesByCode["LAX"].Name["en-US"]; got != "Los Angeles" {
		t.Fatalf("81-city LAX en-US = %v, want Los Angeles", got)
	}
	if got := citiesByCode["AUS"].Name["zh-CN"]; got != "奥斯汀" {
		t.Fatalf("non-81 AUS zh-CN = %v, want 奥斯汀", got)
	}
	if got := citiesByCode["SLC"].Name["zh-CN"]; got != "盐湖城" {
		t.Fatalf("legacy route fallback SLC zh-CN = %v, want 盐湖城", got)
	}
	if got := citiesByCode["ZZZ"].Name["zh-CN"]; got != "ZZZ" {
		t.Fatalf("empty fallback ZZZ zh-CN = %v, want ZZZ", got)
	}

	isCountry, ok := countriesByCode["IS"]
	if !ok {
		t.Fatalf("missing IS country in catalog")
	}
	if got := isCountry.Name["zh-CN"]; got != "冰岛" {
		t.Fatalf("non-29 country IS zh-CN = %v, want 冰岛", got)
	}
	if len(isCountry.Cities) != 1 || isCountry.Cities[0].Name["zh-CN"] != "雷克雅未克" {
		t.Fatalf("non-81 city REK unexpected: %+v", isCountry.Cities)
	}

	ptCountry, ok := countriesByCode["PT"]
	if !ok {
		t.Fatalf("missing PT country in catalog")
	}
	if got := ptCountry.Name["zh-CN"]; got != "葡萄牙" {
		t.Fatalf("legacy route fallback PT zh-CN = %v, want 葡萄牙", got)
	}
	if len(ptCountry.Cities) != 1 || ptCountry.Cities[0].Code != "OPO" || ptCountry.Cities[0].Name["zh-CN"] != "波尔图" {
		t.Fatalf("legacy route fallback PT/OPO unexpected: %+v", ptCountry.Cities)
	}
}

type percentMemberPricingLoader struct {
	factor decimal.Decimal
}

type percentMemberPriceResolver struct {
	factor decimal.Decimal
}

func (l percentMemberPricingLoader) LoadBatch(_ uint, _ uint, _ []uint) (staticipsupplycontract.MemberPriceResolver, error) {
	return percentMemberPriceResolver{factor: l.factor}, nil
}

func (r percentMemberPriceResolver) Resolve(_ uint, _ uint, basePrice decimal.Decimal) (decimal.Decimal, bool) {
	return basePrice.Mul(r.factor).Round(2), true
}

func TestStaticIPSupplyPublicCatalogDurationDiscounts(t *testing.T) {
	f := newSupplyFixture(t)
	settingRepo := settingsstore.New(f.db)
	svcWithMember := staticipsupplyapp.NewService(staticipsupplyapp.Options{
		Repository:       f.store,
		Settings:         settingRepo,
		CurrencyProvider: settingsapp.NewService(settingRepo),
		ProviderGateway:  f.gateway,
		MemberPricing:    percentMemberPricingLoader{factor: decimal.RequireFromString("0.9")},
		Now:              func() time.Time { return f.now },
	})

	connID := f.seedConnection(t, "CatalogDiscountConn", constants.ConnectionProtocolIPDeep, 7.0, 50, true)
	line, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_pub_disc",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "时长折扣展示线", "en-US": "Duration Discount Line"},
	})
	if err != nil {
		t.Fatalf("create product line: %v", err)
	}

	type skuSeed struct {
		bw    int
		days  int
		price string
	}
	seeds := []skuSeed{
		{bw: 10, days: 30, price: "41.00"},
		{bw: 10, days: 60, price: "77.90"},
		{bw: 10, days: 90, price: "122.50"},
		{bw: 10, days: 180, price: "221.40"},
		{bw: 10, days: 360, price: "418.20"},
		{bw: 20, days: 30, price: "60.00"},
		{bw: 20, days: 60, price: "120.00"},
	}
	for _, s := range seeds {
		sku := &productdomain.ProductSKU{
			ProductID: line.LocalProductID,
			SKUCode:   staticipsupplydomain.BuildSKUCode("US", "LAX", s.bw, s.days),
			SpecValuesJSON: jsonmap.JSON{
				"country_code":   "US",
				"city_code":      "LAX",
				"bandwidth_mbps": s.bw,
				"duration_days":  s.days,
				"renew_spec_key": staticipsupplydomain.BuildRenewSpecKey(line.Code, "US", "LAX", s.bw),
			},
			PriceAmount:      money.FromDecimal(decimal.RequireFromString(s.price)),
			CostPriceAmount:  money.FromDecimal(decimal.RequireFromString("10.00")),
			ManualStockTotal: constants.ManualStockUnlimited,
			IsActive:         true,
		}
		if err := f.db.Create(sku).Error; err != nil {
			t.Fatalf("create sku %s: %v", sku.SKUCode, err)
		}
		if err := f.db.Create(&staticipsupplydomain.SKURoute{
			LocalSKUID:       sku.ID,
			ConnectionID:     connID,
			ProviderOfferKey: fmt.Sprintf("disc:%d:%d", s.bw, s.days),
			RenewSpecKey:     staticipsupplydomain.BuildRenewSpecKey(line.Code, "US", "LAX", s.bw),
			ProviderSpecJSON: jsonmap.JSON{"setmeal_id": fmt.Sprintf("%d", s.days)},
			UpstreamPrice:    money.FromDecimal(decimal.RequireFromString("3.00")),
			UpstreamCurrency: "USD",
			StockStatus:      staticipsupplydomain.StockStatusInStock,
			Priority:         10,
			RouteStatus:      staticipsupplydomain.RouteStatusActive,
		}).Error; err != nil {
			t.Fatalf("create route for %s: %v", sku.SKUCode, err)
		}
	}

	indexSKUs := func(cat *staticipsupplycontract.PublicCatalog) map[string]staticipsupplycontract.PublicSKUOption {
		out := make(map[string]staticipsupplycontract.PublicSKUOption)
		for _, sku := range cat.ProductLines[0].Countries[0].Cities[0].SKUs {
			out[sku.SKUCode] = sku
		}
		return out
	}

	anonCat, err := svcWithMember.GetPublicCatalog(context.Background(), staticipsupplycontract.CatalogQueryOptions{Now: f.now})
	if err != nil {
		t.Fatalf("anonymous GetPublicCatalog: %v", err)
	}
	anonSKUs := indexSKUs(anonCat)

	if anonSKUs["US-LAX-10M-30D"].DurationReferencePrice != nil || anonSKUs["US-LAX-10M-30D"].DurationDiscountRate != nil {
		t.Fatalf("30d SKU must omit duration discount fields, got %+v", anonSKUs["US-LAX-10M-30D"])
	}
	if anonSKUs["US-LAX-10M-90D"].DurationReferencePrice != nil || anonSKUs["US-LAX-10M-90D"].DurationDiscountRate != nil {
		t.Fatalf("<1%% savings 90d SKU must omit duration discount fields, got %+v", anonSKUs["US-LAX-10M-90D"])
	}
	if anonSKUs["US-LAX-20M-60D"].DurationReferencePrice != nil || anonSKUs["US-LAX-20M-60D"].DurationDiscountRate != nil {
		t.Fatalf("zero-discount 20M 60d SKU must omit duration discount fields, got %+v", anonSKUs["US-LAX-20M-60D"])
	}

	for code, want := range map[string]struct {
		ref  string
		rate string
	}{
		"US-LAX-10M-60D":  {ref: "82.00", rate: "95"},
		"US-LAX-10M-180D": {ref: "246.00", rate: "90"},
		"US-LAX-10M-360D": {ref: "492.00", rate: "85"},
	} {
		opt := anonSKUs[code]
		if opt.DurationReferencePrice == nil || opt.DurationDiscountRate == nil {
			t.Fatalf("anonymous %s missing duration discount metadata: %+v", code, opt)
		}
		if opt.DurationReferencePrice.String() != want.ref || !opt.DurationDiscountRate.Equal(decimal.RequireFromString(want.rate)) {
			t.Fatalf("anonymous %s got ref=%s rate=%s, want ref=%s rate=%s", code, opt.DurationReferencePrice.String(), opt.DurationDiscountRate.String(), want.ref, want.rate)
		}
	}

	memberCat, err := svcWithMember.GetPublicCatalog(context.Background(), staticipsupplycontract.CatalogQueryOptions{
		UserID:        99,
		MemberLevelID: 2,
		Now:           f.now,
	})
	if err != nil {
		t.Fatalf("member GetPublicCatalog: %v", err)
	}
	memberSKUs := indexSKUs(memberCat)
	opt360 := memberSKUs["US-LAX-10M-360D"]
	if opt360.UnitPrice.String() != "376.38" || opt360.DurationReferencePrice == nil || opt360.DurationDiscountRate == nil {
		t.Fatalf("member 360d SKU missing expected member/duration pricing: %+v", opt360)
	}
	if opt360.DurationReferencePrice.String() != "442.80" || !opt360.DurationDiscountRate.Equal(decimal.RequireFromString("85")) {
		t.Fatalf("member 360d got ref=%s rate=%s, want ref=442.80 rate=85", opt360.DurationReferencePrice.String(), opt360.DurationDiscountRate.String())
	}
}

func TestCreateProductLineAutoEnsuresInactiveDedicatedCategoryWithForeignKeys(t *testing.T) {
	f := newSupplyFixture(t)
	if err := f.db.Exec("PRAGMA foreign_keys = ON").Error; err != nil {
		t.Fatalf("enable sqlite foreign_keys: %v", err)
	}

	line1, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_fk_1",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "静态住宅 1", "en-US": "Residential 1"},
	})
	if err != nil {
		t.Fatalf("CreateProductLine #1 without category_id failed: %v", err)
	}
	line2, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "dc_fk_2",
		ProxyCategory: "datacenter",
		Name:          jsonmap.JSON{"zh-CN": "静态机房 2", "en-US": "Datacenter 2"},
	})
	if err != nil {
		t.Fatalf("CreateProductLine #2 without category_id failed: %v", err)
	}

	var p1, p2 productdomain.Product
	if err := f.db.First(&p1, line1.LocalProductID).Error; err != nil {
		t.Fatalf("load product #1: %v", err)
	}
	if err := f.db.First(&p2, line2.LocalProductID).Error; err != nil {
		t.Fatalf("load product #2: %v", err)
	}
	if p1.CategoryID == 0 || p1.CategoryID != p2.CategoryID {
		t.Fatalf("expected both dedicated products to share non-zero reserved category, got %d and %d", p1.CategoryID, p2.CategoryID)
	}

	var cat categorydomain.Category
	if err := f.db.First(&cat, p1.CategoryID).Error; err != nil {
		t.Fatalf("load reserved category: %v", err)
	}
	if cat.IsActive {
		t.Fatalf("reserved dedicated category must remain inactive so storefront hides it, got is_active=true")
	}

	_, err = f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_bad_cat",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "无效分类", "en-US": "Invalid Category"},
		CategoryID:    999999,
	})
	if !errors.Is(err, staticipsupplycontract.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for nonexistent explicit category_id, got %v", err)
	}
}

func TestProxyCheapServiceTierStrictIsolationAndPublicCatalogCutoff(t *testing.T) {
	f := newSupplyFixture(t)

	ipdeepConn := &siteconnectiondomain.Connection{
		Name:               "ipdeep-std",
		BaseURL:            "https://openapi.ipdeep.com",
		ApiKey:             "k1",
		ApiSecret:          "s1",
		Protocol:           constants.ConnectionProtocolIPDeep,
		Status:             constants.ConnectionStatusActive,
		ExchangeRate:       decimal.NewFromFloat(7.2),
		PriceMarkupPercent: decimal.NewFromInt(20),
		AllowNewPurchase:   true,
		AllowRenew:         true,
	}
	pcConn := &siteconnectiondomain.Connection{
		Name:               "pc-highspeed",
		BaseURL:            "https://api.proxy-cheap.com",
		ApiKey:             "k2",
		ApiSecret:          "s2",
		Protocol:           constants.ConnectionProtocolProxyCheap,
		Status:             constants.ConnectionStatusActive,
		ExchangeRate:       decimal.NewFromFloat(7.2),
		PriceMarkupPercent: decimal.NewFromInt(20),
		AllowNewPurchase:   true,
		AllowRenew:         true,
	}
	if err := f.db.Create(ipdeepConn).Error; err != nil {
		t.Fatalf("create ipdeep conn: %v", err)
	}
	if err := f.db.Create(pcConn).Error; err != nil {
		t.Fatalf("create proxy-cheap conn: %v", err)
	}
	f.gateway.connections[ipdeepConn.ID] = staticipsupplycontract.ConnectionSummary{
		ID: ipdeepConn.ID, Name: ipdeepConn.Name, Protocol: ipdeepConn.Protocol, Status: ipdeepConn.Status,
		ExchangeRate: ipdeepConn.ExchangeRate, PriceMarkupPercent: ipdeepConn.PriceMarkupPercent,
		PriceRoundingMode: "none", AllowNewPurchase: true, AllowRenew: true,
	}
	f.gateway.connections[pcConn.ID] = staticipsupplycontract.ConnectionSummary{
		ID: pcConn.ID, Name: pcConn.Name, Protocol: pcConn.Protocol, Status: pcConn.Status,
		ExchangeRate: pcConn.ExchangeRate, PriceMarkupPercent: pcConn.PriceMarkupPercent,
		PriceRoundingMode: "none", AllowNewPurchase: true, AllowRenew: true,
	}

	legacyLine, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:               "res_std",
		ProxyCategory:      "residential",
		Name:               jsonmap.JSON{"zh-CN": "标准静态住宅", "en-US": "Standard Residential"},
		CapabilityContract: jsonmap.JSON{"supports_change_password": true},
		SortOrder:          1,
	})
	if err != nil {
		t.Fatalf("create legacy line: %v", err)
	}
	dedicatedLine, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_fast",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "高速静态住宅", "en-US": "High-Speed Residential"},
		CapabilityContract: jsonmap.JSON{
			"service_tier":             "dedicated",
			"high_bandwidth":           true,
			"supports_change_password": true,
		},
		SortOrder: 2,
	})
	if err != nil {
		t.Fatalf("create dedicated line: %v", err)
	}

	f.gateway.offers[ipdeepConn.ID] = []upstream.StaticProxyOffer{
		{
			Product: upstream.StaticProxyProduct{
				ID: "ipd-us", ProxyType: "residential", CountryCode: "US", Protocol: "http", Price: "4.00", Currency: "USD",
			},
			Package:    upstream.StaticProxyPackage{ID: "pkg-30d", Name: "30 Days", Type: "residential", DurationDays: 30},
			Mbps:       10,
			QuoteBasis: "package",
		},
	}
	f.gateway.offers[pcConn.ID] = []upstream.StaticProxyOffer{
		{
			Product: upstream.StaticProxyProduct{
				ID: "pc-basic-us", ProxyType: "residential", CountryCode: "US", Protocol: "http", Price: "3.39", Currency: "USD",
				ProviderMeta: jsonmap.JSON{"offer_key": "pc:res:basic:US::1m", "service_tier": "basic", "stock_mode": "exact", "stock_quantity": 200},
			},
			Package:    upstream.StaticProxyPackage{ID: "months:1", Name: "1 Month", Type: "residential", DurationDays: 30},
			Mbps:       0,
			QuoteBasis: "package",
		},
		{
			Product: upstream.StaticProxyProduct{
				ID: "pc-std-us", ProxyType: "residential", CountryCode: "US", Protocol: "http", Price: "3.59", Currency: "USD",
				ProviderMeta: jsonmap.JSON{"offer_key": "pc:res:standard:US::1m", "service_tier": "dedicated", "stock_mode": "exact", "stock_quantity": 585},
			},
			Package:    upstream.StaticProxyPackage{ID: "months:1", Name: "1 Month", Type: "residential", DurationDays: 30},
			Mbps:       0,
			QuoteBasis: "package",
		},
		{
			Product: upstream.StaticProxyProduct{
				ID: "pc-prem-us", ProxyType: "residential", CountryCode: "US", Protocol: "http", Price: "9.99", Currency: "USD",
				ProviderMeta: jsonmap.JSON{"offer_key": "pc:res:premium:US::1m", "service_tier": "premium", "stock_mode": "exact", "stock_quantity": 50},
			},
			Package:    upstream.StaticProxyPackage{ID: "months:1", Name: "1 Month", Type: "residential", DurationDays: 30},
			Mbps:       0,
			QuoteBasis: "package",
		},
	}

	if _, err := f.svc.SyncOffers(context.Background(), staticipsupplycontract.SyncOffersInput{ConnectionID: ipdeepConn.ID}); err != nil {
		t.Fatalf("sync ipdeep: %v", err)
	}
	pcRes, err := f.svc.SyncOffers(context.Background(), staticipsupplycontract.SyncOffersInput{ConnectionID: pcConn.ID})
	if err != nil {
		t.Fatalf("sync proxy-cheap: %v", err)
	}
	if pcRes.MatchedOffers != 1 || pcRes.SkippedOffers != 2 {
		t.Fatalf("expected only dedicated tier matched (1) and basic/premium skipped (2), got %+v", pcRes)
	}

	cat, err := f.svc.GetPublicCatalog(context.Background(), staticipsupplycontract.CatalogQueryOptions{Now: f.now})
	if err != nil {
		t.Fatalf("GetPublicCatalog: %v", err)
	}
	linesByCode := make(map[string]staticipsupplycontract.PublicProductLine, len(cat.ProductLines))
	for _, l := range cat.ProductLines {
		linesByCode[l.Code] = l
	}
	if got := linesByCode[legacyLine.Code].RenewCutoffMinutes; got != 720 {
		t.Fatalf("legacy IPDeep line renew_cutoff_minutes = %d, want 720", got)
	}
	fastLine := linesByCode[dedicatedLine.Code]
	if fastLine.RenewCutoffMinutes != 60 {
		t.Fatalf("Proxy-Cheap line renew_cutoff_minutes = %d, want 60", fastLine.RenewCutoffMinutes)
	}
	if _, leaked := fastLine.CapabilityContract["service_tier"]; leaked {
		t.Fatalf("service_tier must be stripped from public catalog capability_contract: %#v", fastLine.CapabilityContract)
	}
}
