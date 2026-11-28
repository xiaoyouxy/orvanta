package integrationtest

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	staticipsupplybootstrap "github.com/dujiao-next/internal/bootstrap/staticipsupply"
	"github.com/dujiao-next/internal/constants"
	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	memberleveldomain "github.com/dujiao-next/internal/modules/memberlevel/domain"
	memberlevelgormstore "github.com/dujiao-next/internal/modules/memberlevel/infrastructure/gormstore"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	staticipsupplyapp "github.com/dujiao-next/internal/modules/staticipsupply/application"
	staticipsupplycontract "github.com/dujiao-next/internal/modules/staticipsupply/contract"
	staticipsupplydomain "github.com/dujiao-next/internal/modules/staticipsupply/domain"
	staticipsupplygormstore "github.com/dujiao-next/internal/modules/staticipsupply/infrastructure/gormstore"
	staticipsupplyhttp "github.com/dujiao-next/internal/modules/staticipsupply/transport/http"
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
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&siteconnectiondomain.Connection{},
		&settingsstore.SettingRecord{},
		&staticipsupplydomain.ProductLine{},
		&staticipsupplydomain.SKURoute{},
		&userdomain.User{},
		&memberleveldomain.MemberLevel{},
		&memberleveldomain.MemberLevelPrice{},
		&memberleveldomain.UserProductPrice{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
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

	// State 1: non-static-IP SKU returns owned=false, nil error.
	regularProduct := &productdomain.Product{
		CategoryID:        0,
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
