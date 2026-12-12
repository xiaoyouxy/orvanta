package staticip_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/casbin/casbin/v3/util"
	"github.com/dujiao-next/internal/authz"
	"github.com/dujiao-next/internal/cache"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/crypto"
	"github.com/dujiao-next/internal/logger"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	siteconnectiongormstore "github.com/dujiao-next/internal/modules/siteconnection/infrastructure/gormstore"
	staticipapp "github.com/dujiao-next/internal/modules/staticip/application"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	staticipdomain "github.com/dujiao-next/internal/modules/staticip/domain"
	staticipgormstore "github.com/dujiao-next/internal/modules/staticip/infrastructure/gormstore"
	staticiporderadapter "github.com/dujiao-next/internal/modules/staticip/infrastructure/orderadapter"
	staticiporderreader "github.com/dujiao-next/internal/modules/staticip/infrastructure/orderreader"
	staticipprovider "github.com/dujiao-next/internal/modules/staticip/infrastructure/providergateway"
	staticiphttp "github.com/dujiao-next/internal/modules/staticip/transport/http"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type sqlCounterLogger struct {
	queries atomic.Int64
	mu      sync.Mutex
	sqls    []string
}

func (l *sqlCounterLogger) LogMode(gormlogger.LogLevel) gormlogger.Interface { return l }
func (l *sqlCounterLogger) Info(context.Context, string, ...any)             {}
func (l *sqlCounterLogger) Warn(context.Context, string, ...any)             {}
func (l *sqlCounterLogger) Error(context.Context, string, ...any)            {}
func (l *sqlCounterLogger) Trace(_ context.Context, _ time.Time, fc func() (string, int64), _ error) {
	l.queries.Add(1)
	if fc != nil {
		sqlText, _ := fc()
		l.mu.Lock()
		l.sqls = append(l.sqls, sqlText)
		l.mu.Unlock()
	}
}
func (l *sqlCounterLogger) Reset() int64 {
	l.mu.Lock()
	l.sqls = nil
	l.mu.Unlock()
	return l.queries.Swap(0)
}
func (l *sqlCounterLogger) Count() int64 { return l.queries.Load() }
func (l *sqlCounterLogger) SQLs() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]string, len(l.sqls))
	copy(out, l.sqls)
	return out
}

type stubCurrencyProvider struct {
	currency string
}

func (s stubCurrencyProvider) GetSiteCurrency(defaultValue string) (string, error) {
	if s.currency != "" {
		return s.currency, nil
	}
	return defaultValue, nil
}

type fakeProviderGateway struct {
	offers           []upstream.StaticProxyOffer
	connections      map[uint]*staticipcontract.ConnectionSummary
	packages         []upstream.StaticProxyPackage
	products         []upstream.StaticProxyProduct
	areas            []upstream.StaticProxyAreaNode
	ipByExtID        map[string]*upstream.StaticIPItem
	syncCalls        int
	onGetStaticIP    func(ctx context.Context, connectionID uint, externalInstanceID string)
	updatePasswordFn func(ctx context.Context, connectionID uint, externalInstanceID string) (string, error)
	resetCalls       atomic.Int32
}

func (f *fakeProviderGateway) ListImportSpecs(_ context.Context, connectionID uint) ([]upstream.StaticProxyOffer, error) {
	if _, err := f.EnsureStaticProxyConnection(connectionID); err != nil {
		return nil, err
	}
	return f.offers, nil
}

func (f *fakeProviderGateway) EnsureStaticProxyConnection(connectionID uint) (*staticipcontract.ConnectionSummary, error) {
	conn, ok := f.connections[connectionID]
	if !ok {
		return nil, staticipcontract.ErrConnectionNotFound
	}
	spec, ok := upstream.LookupProtocolSpec(conn.Protocol)
	if !ok || !spec.IsStaticProxy {
		return nil, staticipcontract.ErrConnectionUnsupported
	}
	return conn, nil
}

func (f *fakeProviderGateway) ListStaticPackages(_ context.Context, connectionID uint, _ string) ([]upstream.StaticProxyPackage, error) {
	if _, err := f.EnsureStaticProxyConnection(connectionID); err != nil {
		return nil, err
	}
	return f.packages, nil
}

func (f *fakeProviderGateway) ListStaticProducts(_ context.Context, connectionID uint, _ string) ([]upstream.StaticProxyProduct, error) {
	if _, err := f.EnsureStaticProxyConnection(connectionID); err != nil {
		return nil, err
	}
	return f.products, nil
}

func (f *fakeProviderGateway) ListStaticAreas(_ context.Context, connectionID uint, _ string) ([]upstream.StaticProxyAreaNode, error) {
	if _, err := f.EnsureStaticProxyConnection(connectionID); err != nil {
		return nil, err
	}
	return f.areas, nil
}

func (f *fakeProviderGateway) GetStaticIP(ctx context.Context, connectionID uint, externalInstanceID string) (*upstream.StaticIPItem, error) {
	if _, err := f.EnsureStaticProxyConnection(connectionID); err != nil {
		return nil, err
	}
	f.syncCalls++
	if f.onGetStaticIP != nil {
		f.onGetStaticIP(ctx, connectionID, externalInstanceID)
	}
	item, ok := f.ipByExtID[externalInstanceID]
	if !ok {
		return nil, staticipcontract.ErrProviderUnavailable
	}
	return item, nil
}

func (f *fakeProviderGateway) RegenerateStaticCredentials(ctx context.Context, connectionID uint, externalInstanceID string) (*upstream.StaticProxyCredentials, error) {
	if _, err := f.EnsureStaticProxyConnection(connectionID); err != nil {
		return nil, err
	}
	f.resetCalls.Add(1)
	if f.updatePasswordFn != nil {
		pass, err := f.updatePasswordFn(ctx, connectionID, externalInstanceID)
		if err != nil {
			return nil, err
		}
		return &upstream.StaticProxyCredentials{Password: pass}, nil
	}
	return &upstream.StaticProxyCredentials{Password: "rand-pass-" + externalInstanceID}, nil
}

func setupStaticIPTestDB(t *testing.T) (*gorm.DB, *sqlCounterLogger) {
	t.Helper()
	counter := &sqlCounterLogger{}
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{Logger: counter})
	if err != nil {
		t.Fatalf("open sqlite db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	if err := db.AutoMigrate(
		&userdomain.User{},
		&categorydomain.Category{},
		&siteconnectiondomain.Connection{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&mappingdomain.Mapping{},
		&mappingdomain.SKUMapping{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&staticipdomain.Instance{},
		&staticipdomain.RenewPlan{},
		&staticipdomain.Operation{},
		&staticipdomain.ManualRenewTemplate{},
		&staticipdomain.ManualRenewTemplatePlan{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db, counter
}

func seedConnection(t *testing.T, db *gorm.DB, name, protocol string, rate, markup float64, rounding string, allowRenew bool) *siteconnectiondomain.Connection {
	t.Helper()
	encrypted, err := crypto.Encrypt(crypto.DeriveKey("test-secret-key"), "api-secret-plain")
	if err != nil {
		t.Fatalf("encrypt api secret: %v", err)
	}
	conn := &siteconnectiondomain.Connection{
		Name:               name,
		BaseURL:            "https://mock.ipdeep.local",
		ApiKey:             "key-" + name,
		ApiSecret:          encrypted,
		Protocol:           protocol,
		Status:             constants.ConnectionStatusActive,
		ExchangeRate:       decimal.NewFromFloat(rate),
		PriceMarkupPercent: decimal.NewFromFloat(markup),
		PriceRoundingMode:  rounding,
		AllowNewPurchase:   true,
		AllowRenew:         allowRenew,
	}
	if err := siteconnectiongormstore.New(db).Create(conn); err != nil {
		t.Fatalf("create site connection: %v", err)
	}
	return conn
}

func seedProductAndSKU(t *testing.T, db *gorm.DB, slug string, purchaseType, fulfillmentType string) (*productdomain.Product, *productdomain.ProductSKU) {
	t.Helper()
	product := &productdomain.Product{
		CategoryID:      1,
		Slug:            slug,
		TitleJSON:       jsonmap.JSON{"zh-CN": "静态住宅 IP"},
		DescriptionJSON: jsonmap.JSON{"zh-CN": "desc"},
		ContentJSON:     jsonmap.JSON{"zh-CN": "content"},
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("10.00")),
		PurchaseType:    purchaseType,
		FulfillmentType: fulfillmentType,
		IsActive:        true,
	}
	if err := db.Create(product).Error; err != nil {
		t.Fatalf("create product: %v", err)
	}
	sku := &productdomain.ProductSKU{
		ProductID:       product.ID,
		SKUCode:         "SKU-" + slug,
		PriceAmount:     money.FromDecimal(decimal.RequireFromString("10.00")),
		CostPriceAmount: money.FromDecimal(decimal.RequireFromString("5.00")),
		IsActive:        true,
	}
	if err := db.Create(sku).Error; err != nil {
		t.Fatalf("create sku: %v", err)
	}
	return product, sku
}

func TestImportOffersDraftBindingRetryAndValidation(t *testing.T) {
	db, _ := setupStaticIPTestDB(t)
	conn := seedConnection(t, db, "import", constants.ConnectionProtocolIPDeep, 7, 20, "none", true)
	category := categorydomain.Category{Slug: "static-ip", NameJSON: jsonmap.JSON{"en-US": "Static IP"}, IsActive: true}
	if err := db.Create(&category).Error; err != nil {
		t.Fatal(err)
	}
	product, sku := seedProductAndSKU(t, db, "existing", constants.ProductPurchaseMember, constants.FulfillmentTypeManual)
	if err := db.Model(sku).Update("sku_code", "US-LA-ISP-30D").Error; err != nil {
		t.Fatal(err)
	}
	store := staticipgormstore.New(db)
	gateway := &fakeProviderGateway{
		connections: map[uint]*staticipcontract.ConnectionSummary{conn.ID: {
			ID: conn.ID, Protocol: conn.Protocol, Status: conn.Status, AllowNewPurchase: true, ExchangeRate: conn.ExchangeRate,
		}},
		offers: []upstream.StaticProxyOffer{
			{Product: upstream.StaticProxyProduct{ProxyType: "staticResidential", AreaCode: "NA", CountryCode: "US", CityCode: "LA", CityName: "Los Angeles", Price: "3.85", Currency: "USD"}, Package: upstream.StaticProxyPackage{ID: "30", DurationDays: 30}, Mbps: 10, QuoteBasis: "catalog"},
			{Product: upstream.StaticProxyProduct{ProxyType: "staticResidential", AreaCode: "NA", CountryCode: "US", CityCode: "NY"}, Package: upstream.StaticProxyPackage{ID: "30", DurationDays: 30}, Mbps: 10},
			{Product: upstream.StaticProxyProduct{ProxyType: "staticResidential", AreaCode: "NA", CountryCode: "US", CityCode: "SF"}, Package: upstream.StaticProxyPackage{ID: "30", DurationDays: 30}, Mbps: 10},
		},
	}
	svc := staticipapp.NewService(staticipapp.Options{Instances: store, RenewPlans: store.RenewPlans(), Bindings: store, ProviderGateway: gateway, OrderReader: staticiporderreader.New(ordergormstore.New(db, "test-secret-key")), CurrencyProvider: stubCurrencyProvider{currency: "CNY"}})
	offers, err := svc.ListImportOffers(context.Background(), conn.ID)
	if err != nil || len(offers) != 3 || offers[0].Existing == nil || offers[0].Existing.SKUID != sku.ID {
		t.Fatalf("offers=%+v error=%v", offers, err)
	}
	if offers[0].Quote != "3.85" || offers[0].QuoteCurrency != "USD" || offers[0].QuoteBasis != "catalog" {
		t.Fatalf("catalog quote=%+v", offers[0])
	}
	request := staticipcontract.ImportRequest{ConnectionID: conn.ID, CategoryID: category.ID, Items: []staticipcontract.ImportItem{
		{OfferID: offers[0].ID, Price: decimal.RequireFromString("40.50"), LocalProductID: product.ID, LocalSKUID: sku.ID},
		{OfferID: offers[1].ID, Price: decimal.RequireFromString("45")},
		{OfferID: offers[2].ID, Price: decimal.RequireFromString("0.001")},
		{OfferID: "stale", Price: decimal.RequireFromString("1")},
	}}
	results, err := svc.ImportOffers(context.Background(), request)
	if err != nil || len(results) != 4 || results[0].Status != "bound" || results[1].Status != "created" || results[2].Status != "failed" || results[3].Status != "failed" {
		t.Fatalf("results=%+v error=%v", results, err)
	}
	var bound, created productdomain.Product
	if err := db.First(&bound, product.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.First(&created, results[1].ProductID).Error; err != nil {
		t.Fatal(err)
	}
	if !bound.IsActive || created.IsActive || !bound.PriceAmount.Decimal.Equal(decimal.RequireFromString("40.50")) || created.StockDisplayMode != constants.ProductStockDisplayHidden {
		t.Fatalf("bound=%+v created=%+v", bound, created)
	}
	mapping, err := store.GetSKUMappingMeta(sku.ID)
	if err != nil || mapping.UpstreamSpec["import_price_mode"] != "fixed" {
		t.Fatalf("mapping=%+v error=%v", mapping, err)
	}
	var boundSKU productdomain.ProductSKU
	if err := db.First(&boundSKU, sku.ID).Error; err != nil {
		t.Fatal(err)
	}
	if !boundSKU.CostPriceAmount.Decimal.Equal(sku.CostPriceAmount.Decimal) {
		t.Fatalf("catalog reference changed package cost: got %s want %s", boundSKU.CostPriceAmount, sku.CostPriceAmount)
	}
	results, err = svc.ImportOffers(context.Background(), request)
	if err != nil || results[0].Status != "skipped" || results[1].Status != "skipped" {
		t.Fatalf("retry=%+v error=%v", results, err)
	}
	var count int64
	if err := db.Model(&productdomain.Product{}).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("products=%d error=%v", count, err)
	}
	request.Items = []staticipcontract.ImportItem{{OfferID: offers[2].ID, Price: decimal.NewFromInt(50)}}
	request.CategoryID = 0
	results, err = svc.ImportOffers(context.Background(), request)
	if err != nil || results[0].Status != "failed" {
		t.Fatalf("invalid category=%+v error=%v", results, err)
	}
	request.CategoryID, request.Publish = category.ID, true
	if err := db.Exec("CREATE TRIGGER fail_import_mapping BEFORE INSERT ON sku_mappings BEGIN SELECT RAISE(ABORT, 'forced mapping failure'); END").Error; err != nil {
		t.Fatal(err)
	}
	results, err = svc.ImportOffers(context.Background(), request)
	if err != nil || results[0].Status != "failed" {
		t.Fatalf("rollback=%+v error=%v", results, err)
	}
	if err := db.Model(&productdomain.Product{}).Count(&count).Error; err != nil || count != 2 {
		t.Fatalf("partial product persisted count=%d error=%v", count, err)
	}
	if err := db.Exec("DROP TRIGGER fail_import_mapping").Error; err != nil {
		t.Fatal(err)
	}
	results, err = svc.ImportOffers(context.Background(), request)
	if err != nil || results[0].Status != "created" {
		t.Fatalf("publish=%+v error=%v", results, err)
	}
	var published productdomain.Product
	if err := db.First(&published, results[0].ProductID).Error; err != nil || !published.IsActive {
		t.Fatalf("published=%+v error=%v", published, err)
	}
	svcUSD := staticipapp.NewService(staticipapp.Options{Instances: store, RenewPlans: store.RenewPlans(), Bindings: store, ProviderGateway: gateway, OrderReader: staticiporderreader.New(ordergormstore.New(db, "test-secret-key")), CurrencyProvider: stubCurrencyProvider{currency: "USD"}})
	if _, err := svcUSD.ImportOffers(context.Background(), request); !errors.Is(err, staticipcontract.ErrImportCurrency) {
		t.Fatalf("currency error=%v", err)
	}
	var group sync.WaitGroup
	for range 5 {
		group.Go(func() {
			retry, retryErr := svc.ImportOffers(context.Background(), request)
			if retryErr != nil || len(retry) != 1 || retry[0].Status != "skipped" {
				t.Errorf("concurrent retry=%+v error=%v", retry, retryErr)
			}
		})
	}
	group.Wait()
	if err := db.Model(&productdomain.Product{}).Count(&count).Error; err != nil || count != 3 {
		t.Fatalf("concurrent products=%d error=%v", count, err)
	}
}

func TestCalculateLocalPrice(t *testing.T) {
	tests := []struct {
		name     string
		upstream string
		rate     string
		markup   string
		rounding string
		want     string
	}{
		{"none rounding", "3.33", "7.2", "20", "none", "28.77"},
		{"ceil_int rounds up", "3.33", "7.2", "20", "ceil_int", "29.00"},
		{"ceil_int exact integer", "5.00", "7.2", "25", "ceil_int", "45.00"},
		{"ceil_tenth rounds up", "3.33", "7.2", "20", "ceil_tenth", "28.80"},
		{"ceil_tenth exact tenth", "2.00", "7.2", "25", "ceil_tenth", "18.00"},
		{"zero markup ignores rounding", "3.33", "7.2", "0", "ceil_int", "23.98"},
		{"non-positive rate falls back to 1", "10.00", "0", "15", "none", "11.50"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := staticipapp.CalculateLocalPrice(
				decimal.RequireFromString(tc.upstream),
				decimal.RequireFromString(tc.rate),
				decimal.RequireFromString(tc.markup),
				tc.rounding,
			)
			if got.StringFixed(2) != tc.want {
				t.Fatalf("CalculateLocalPrice() = %s, want %s", got.StringFixed(2), tc.want)
			}
		})
	}
}

func TestBindSKUAndRenewPlansScheme1BPricingNoDoubleDiscount(t *testing.T) {
	db, _ := setupStaticIPTestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")
	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  staticipprovider.New(connSvc),
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
	})

	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:               "ipdeep-scheme1b",
		BaseURL:            "https://mock.local",
		ApiKey:             "k-1b",
		ApiSecret:          "s-1b",
		Protocol:           constants.ConnectionProtocolIPDeep,
		ExchangeRate:       7.0,
		PriceMarkupPercent: 50,
		PriceRoundingMode:  "none",
		AllowNewPurchase:   &trueVal,
		AllowRenew:         &trueVal,
		ExtraConfig: jsonmap.JSON{
			"static_ip_pricing": map[string]any{
				"min_profit_per_30d": 20,
				"duration_discounts": map[string]any{
					"60":  95,
					"180": 90,
					"360": 85,
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	if err := connSvc.SetStatus(conn.ID, constants.ConnectionStatusActive); err != nil {
		t.Fatalf("activate conn: %v", err)
	}

	product, sku := seedProductAndSKU(t, db, "us-lax-360d-1b", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)
	up30 := decimal.RequireFromString("3.00")
	up60 := decimal.RequireFromString("5.70")
	up180 := decimal.RequireFromString("16.20")
	up360 := decimal.RequireFromString("29.88")

	view, err := svc.BindSKU(context.Background(), staticipcontract.BindSKUInput{
		ConnectionID:   conn.ID,
		LocalProductID: product.ID,
		LocalSKUID:     sku.ID,
		Spec: staticipdomain.Spec{
			ProxyType:    "static_residential",
			AreaCode:     "NA",
			CountryCode:  "US",
			CityCode:     "LAX",
			SetmealID:    "360",
			DurationDays: 360,
			NativeType:   1,
			Mbps:         10,
		},
		UpstreamPrice: &up360,
		AutoPricing:   true,
		RenewPlans: []staticipdomain.RenewPlanInput{
			{ProviderPlanID: "30", Name: "30天", DurationDays: 30, UpstreamPrice: &up30, AutoPricing: true, SortOrder: 1},
			{ProviderPlanID: "60", Name: "60天", DurationDays: 60, UpstreamPrice: &up60, AutoPricing: true, SortOrder: 2},
			{ProviderPlanID: "360", Name: "360天", DurationDays: 360, UpstreamPrice: &up360, AutoPricing: true, SortOrder: 3},
		},
	})
	if err != nil {
		t.Fatalf("BindSKU failed: %v", err)
	}
	if view.LocalPriceAmount.String() != "418.20" {
		t.Fatalf("BindSKU 360d LocalPriceAmount = %s, want 418.20 (no double discount)", view.LocalPriceAmount.String())
	}
	if view.LocalCostPriceAmount.String() != "209.16" {
		t.Fatalf("BindSKU 360d LocalCostPriceAmount = %s, want 209.16", view.LocalCostPriceAmount.String())
	}

	wantPlanPrices := map[int]string{30: "41.00", 60: "77.90", 360: "418.20"}
	if len(view.RenewPlans) != 3 {
		t.Fatalf("renew plans len = %d, want 3", len(view.RenewPlans))
	}
	for _, p := range view.RenewPlans {
		if p.PriceAmount.String() != wantPlanPrices[p.DurationDays] {
			t.Fatalf("BindSKU renew plan %dd price = %s, want %s", p.DurationDays, p.PriceAmount.String(), wantPlanPrices[p.DurationDays])
		}
	}

	savedPlans, err := svc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID:   conn.ID,
		LocalProductID: product.ID,
		LocalSKUID:     sku.ID,
		RenewPlans: []staticipdomain.RenewPlanInput{
			{ProviderPlanID: "30", Name: "30天", DurationDays: 30, UpstreamPrice: &up30, AutoPricing: true, SortOrder: 1},
			{ProviderPlanID: "180", Name: "180天", DurationDays: 180, UpstreamPrice: &up180, AutoPricing: true, SortOrder: 2},
		},
	})
	if err != nil {
		t.Fatalf("SaveRenewPlans failed: %v", err)
	}
	if len(savedPlans) != 2 || savedPlans[0].PriceAmount.String() != "41.00" || savedPlans[1].PriceAmount.String() != "221.40" {
		t.Fatalf("unexpected SaveRenewPlans prices: %+v", savedPlans)
	}
}

func TestBindSKUForcesMemberAndUnlimitedStockAndPreservesCrossConnectionRenewPlans(t *testing.T) {
	db, _ := setupStaticIPTestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")
	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  staticipprovider.New(connSvc),
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
	})

	connA := seedConnection(t, db, "ipdeep-a", constants.ConnectionProtocolIPDeep, 7.2, 25, "ceil_int", true)
	connB := seedConnection(t, db, "ipdeep-b", constants.ConnectionProtocolIPDeep, 7.0, 10, "none", true)
	dujiaoConn := seedConnection(t, db, "dujiao-x", constants.ConnectionProtocolDujiaoNext, 1.0, 0, "none", true)

	product, sku := seedProductAndSKU(t, db, "us-la-static", constants.ProductPurchaseGuest, constants.FulfillmentTypeManual)
	otherProduct, otherSKU := seedProductAndSKU(t, db, "other-prod", constants.ProductPurchaseMember, constants.FulfillmentTypeManual)
	_ = otherProduct

	upstreamPrice := decimal.RequireFromString("5.00")
	plan30Up := decimal.RequireFromString("5.00")
	plan60Manual := decimal.RequireFromString("88.00")
	inactiveFlag := false

	if _, err := svc.BindSKU(context.Background(), staticipcontract.BindSKUInput{
		ConnectionID:   dujiaoConn.ID,
		LocalProductID: product.ID,
		LocalSKUID:     sku.ID,
		Spec:           staticipdomain.Spec{AreaCode: "NA", CountryCode: "US", CityCode: "LA", SetmealID: "30"},
	}); !errors.Is(err, staticipcontract.ErrConnectionUnsupported) {
		t.Fatalf("expected ErrConnectionUnsupported for dujiao-next connection, got %v", err)
	}

	if _, err := svc.BindSKU(context.Background(), staticipcontract.BindSKUInput{
		ConnectionID:   connA.ID,
		LocalProductID: product.ID,
		LocalSKUID:     otherSKU.ID,
		Spec:           staticipdomain.Spec{AreaCode: "NA", CountryCode: "US", CityCode: "LA", SetmealID: "30"},
	}); !errors.Is(err, staticipcontract.ErrSKUMismatch) {
		t.Fatalf("expected ErrSKUMismatch, got %v", err)
	}

	if _, err := svc.BindSKU(context.Background(), staticipcontract.BindSKUInput{
		ConnectionID:   connA.ID,
		LocalProductID: product.ID,
		LocalSKUID:     sku.ID,
		Spec:           staticipdomain.Spec{AreaCode: "NA", CountryCode: "US", CityCode: "LA", SetmealID: "30"},
		RenewPlans: []staticipdomain.RenewPlanInput{
			{ProviderPlanID: "30", DurationDays: 30, PriceAmount: &plan60Manual},
			{ProviderPlanID: "30", DurationDays: 30, PriceAmount: &plan60Manual},
		},
	}); !errors.Is(err, staticipcontract.ErrInvalidRenewPlan) {
		t.Fatalf("expected ErrInvalidRenewPlan for duplicate plan, got %v", err)
	}

	view, err := svc.BindSKU(context.Background(), staticipcontract.BindSKUInput{
		ConnectionID:   connA.ID,
		LocalProductID: product.ID,
		LocalSKUID:     sku.ID,
		Spec: staticipdomain.Spec{
			ProxyType:      "static_residential",
			AreaCode:       "NA",
			AreaName:       "North America",
			CountryCode:    "US",
			CountryName:    "United States",
			CityCode:       "LA",
			CityName:       "Los Angeles",
			SetmealID:      "30",
			DurationDays:   30,
			NativeType:     1,
			Mbps:           50,
			IsSpecialOffer: false,
			Protocol:       "socks5",
		},
		UpstreamPrice: &upstreamPrice,
		AutoPricing:   true,
		RenewPlans: []staticipdomain.RenewPlanInput{
			{
				ProviderPlanID: "30",
				Name:           "30天续费",
				DurationDays:   30,
				UpstreamPrice:  &plan30Up,
				AutoPricing:    true,
				SortOrder:      1,
			},
			{
				ProviderPlanID: "60",
				Name:           "60天续费",
				DurationDays:   60,
				PriceAmount:    &plan60Manual,
				SortOrder:      2,
			},
			{
				ProviderPlanID: "90",
				Name:           "90天下架档位",
				DurationDays:   90,
				PriceAmount:    &plan60Manual,
				IsActive:       &inactiveFlag,
				SortOrder:      3,
			},
		},
	})
	if err != nil {
		t.Fatalf("BindSKU connA failed: %v", err)
	}

	var refreshedProduct productdomain.Product
	if err := db.First(&refreshedProduct, product.ID).Error; err != nil {
		t.Fatalf("reload product: %v", err)
	}
	if refreshedProduct.PurchaseType != constants.ProductPurchaseMember {
		t.Fatalf("product purchase_type = %q, want %q", refreshedProduct.PurchaseType, constants.ProductPurchaseMember)
	}
	if refreshedProduct.FulfillmentType != constants.FulfillmentTypeUpstream {
		t.Fatalf("product fulfillment_type = %q, want %q", refreshedProduct.FulfillmentType, constants.FulfillmentTypeUpstream)
	}
	if !refreshedProduct.IsMapped {
		t.Fatalf("product is_mapped = false, want true")
	}
	if refreshedProduct.PriceAmount.String() != "45.00" {
		t.Fatalf("product price_amount = %s, want 45.00", refreshedProduct.PriceAmount.String())
	}
	if refreshedProduct.CostPriceAmount.String() != "36.00" {
		t.Fatalf("product cost_price_amount = %s, want 36.00", refreshedProduct.CostPriceAmount.String())
	}

	var skuMap mappingdomain.SKUMapping
	if err := db.Where("local_sku_id = ?", sku.ID).First(&skuMap).Error; err != nil {
		t.Fatalf("load sku_mapping: %v", err)
	}
	if skuMap.UpstreamStock != constants.ManualStockUnlimited {
		t.Fatalf("sku_mapping upstream_stock = %d, want %d", skuMap.UpstreamStock, constants.ManualStockUnlimited)
	}
	if skuMap.UpstreamSpec["area_code"] != "NA" || skuMap.UpstreamSpec["setmeal_id"] != "30" {
		t.Fatalf("unexpected upstream_spec: %#v", skuMap.UpstreamSpec)
	}

	if len(view.RenewPlans) != 3 {
		t.Fatalf("renew plans len = %d, want 3", len(view.RenewPlans))
	}
	if view.RenewPlans[0].PriceAmount.String() != "45.00" || view.RenewPlans[0].Currency != "CNY" {
		t.Fatalf("plan[0] = %+v, want 45.00 CNY", view.RenewPlans[0])
	}
	if view.RenewPlans[1].PriceAmount.String() != "88.00" {
		t.Fatalf("plan[1] price = %s, want 88.00", view.RenewPlans[1].PriceAmount.String())
	}
	if view.RenewPlans[2].IsActive {
		t.Fatalf("plan[2] is_active = true, want false (GORM default:true must not overwrite explicit false)")
	}

	now := time.Now()
	if err := db.Model(&mappingdomain.Mapping{}).Where("local_product_id = ?", product.ID).Update("deleted_at", now).Error; err != nil {
		t.Fatalf("soft delete product_mapping: %v", err)
	}
	if err := db.Model(&mappingdomain.SKUMapping{}).Where("local_sku_id = ?", sku.ID).Update("deleted_at", now).Error; err != nil {
		t.Fatalf("soft delete sku_mapping: %v", err)
	}

	planBPrice := decimal.RequireFromString("55.00")
	if _, err := svc.BindSKU(context.Background(), staticipcontract.BindSKUInput{
		ConnectionID:   connB.ID,
		LocalProductID: product.ID,
		LocalSKUID:     sku.ID,
		Spec: staticipdomain.Spec{
			ProxyType:   "static_residential",
			AreaCode:    "EU",
			CountryCode: "DE",
			CityCode:    "FRA",
			SetmealID:   "30",
			NativeType:  1,
			Mbps:        100,
		},
		RenewPlans: []staticipdomain.RenewPlanInput{
			{ProviderPlanID: "B30", Name: "B 30天", DurationDays: 30, PriceAmount: &planBPrice},
		},
	}); err != nil {
		t.Fatalf("rebind SKU to connB after soft-delete failed: %v", err)
	}

	plansConnA, err := svc.ListRenewPlans(connA.ID, sku.ID)
	if err != nil {
		t.Fatalf("list connA renew plans: %v", err)
	}
	if len(plansConnA) != 3 {
		t.Fatalf("connA renew plans len = %d after rebinding SKU to connB, want 3 preserved", len(plansConnA))
	}
	plansConnB, err := svc.ListRenewPlans(connB.ID, sku.ID)
	if err != nil {
		t.Fatalf("list connB renew plans: %v", err)
	}
	if len(plansConnB) != 1 || plansConnB[0].ProviderPlanID != "B30" {
		t.Fatalf("unexpected connB renew plans: %+v", plansConnB)
	}
}

func TestOnProcurementFulfilledIdempotentAndMemberGuard(t *testing.T) {
	db, _ := setupStaticIPTestDB(t)
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")
	connA := seedConnection(t, db, "ipdeep-fulfill", constants.ConnectionProtocolIPDeep, 7.2, 20, "none", true)
	product, sku := seedProductAndSKU(t, db, "jp-tyo-static", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	gw := &fakeProviderGateway{
		connections: map[uint]*staticipcontract.ConnectionSummary{
			connA.ID: {
				ID:                 connA.ID,
				Name:               connA.Name,
				Protocol:           connA.Protocol,
				ExchangeRate:       connA.ExchangeRate,
				PriceMarkupPercent: connA.PriceMarkupPercent,
				PriceRoundingMode:  connA.PriceRoundingMode,
				AllowNewPurchase:   true,
				AllowRenew:         true,
			},
		},
	}
	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  gw,
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
	})

	if _, err := svc.BindSKU(context.Background(), staticipcontract.BindSKUInput{
		ConnectionID:   connA.ID,
		LocalProductID: product.ID,
		LocalSKUID:     sku.ID,
		Spec: staticipdomain.Spec{
			ProxyType:      "static_residential",
			AreaCode:       "AS",
			AreaName:       "Asia",
			CountryCode:    "JP",
			CountryName:    "Japan",
			CityCode:       "TYO",
			CityName:       "Tokyo",
			SetmealID:      "30",
			NativeType:     1,
			Mbps:           20,
			IsSpecialOffer: true,
			Protocol:       "socks5",
		},
	}); err != nil {
		t.Fatalf("bind sku: %v", err)
	}

	memberOrder := &orderdomain.Order{
		OrderNo:     "DJ-MEMBER-001",
		UserID:      101,
		Status:      constants.OrderStatusPaid,
		Currency:    "CNY",
		TotalAmount: money.FromDecimal(decimal.RequireFromString("90.00")),
	}
	if err := orderStore.Create(memberOrder, []orderdomain.OrderItem{{
		ProductID:       product.ID,
		SKUID:           sku.ID,
		TitleJSON:       jsonmap.JSON{"zh-CN": "日本静态 IP"},
		UnitPrice:       money.FromDecimal(decimal.RequireFromString("45.00")),
		Quantity:        2,
		TotalPrice:      money.FromDecimal(decimal.RequireFromString("90.00")),
		FulfillmentType: constants.FulfillmentTypeUpstream,
	}}); err != nil {
		t.Fatalf("create member order: %v", err)
	}

	guestOrder := &orderdomain.Order{
		OrderNo:     "DJ-GUEST-001",
		UserID:      0,
		GuestEmail:  "guest@example.com",
		Status:      constants.OrderStatusPaid,
		Currency:    "CNY",
		TotalAmount: money.FromDecimal(decimal.RequireFromString("45.00")),
	}
	if err := orderStore.Create(guestOrder, []orderdomain.OrderItem{{
		ProductID:       product.ID,
		SKUID:           sku.ID,
		TitleJSON:       jsonmap.JSON{"zh-CN": "日本静态 IP"},
		UnitPrice:       money.FromDecimal(decimal.RequireFromString("45.00")),
		Quantity:        1,
		TotalPrice:      money.FromDecimal(decimal.RequireFromString("45.00")),
		FulfillmentType: constants.FulfillmentTypeUpstream,
	}}); err != nil {
		t.Fatalf("create guest order: %v", err)
	}

	activated := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
	expire1 := activated.Add(30 * 24 * time.Hour)
	upstreamFulfillment := upstream.FormatStaticIPFulfillment([]upstream.StaticIPItem{
		{
			ExternalInstanceID: "10001",
			ProxyType:          "static_residential",
			AreaCode:           "AS",
			CountryCode:        "JP",
			CountryName:        "Japan",
			CityCode:           "TYO",
			CityName:           "Tokyo",
			Host:               "jp1.proxy.example",
			ExitIP:             "203.0.113.10",
			Port:               "1080",
			Username:           "u1",
			Password:           "p1",
			Protocol:           "socks5",
			Status:             "active",
			Mbps:               20,
			ActivatedAt:        &activated,
			ExpireAt:           &expire1,
		},
		{
			ExternalInstanceID: "10002",
			ProxyType:          "static_residential",
			AreaCode:           "AS",
			CountryCode:        "JP",
			CountryName:        "Japan",
			CityCode:           "TYO",
			CityName:           "Tokyo",
			Host:               "jp2.proxy.example",
			ExitIP:             "203.0.113.11",
			Port:               "1080",
			Username:           "u2",
			Password:           "p2",
			Protocol:           "socks5",
			Status:             "active",
			Mbps:               20,
			ActivatedAt:        &activated,
			ExpireAt:           &expire1,
		},
	}, &activated)

	procOrder := &procurementdomain.Order{
		ID:           501,
		ConnectionID: connA.ID,
		LocalOrderID: memberOrder.ID,
		LocalOrderNo: memberOrder.OrderNo,
		ActionType:   constants.ProcurementActionPurchase,
	}
	hookFulfillment := &procurementcontract.Fulfillment{
		Type:         upstreamFulfillment.Type,
		Status:       upstreamFulfillment.Status,
		Payload:      upstreamFulfillment.Payload,
		DeliveryData: upstreamFulfillment.DeliveryData,
		DeliveredAt:  upstreamFulfillment.DeliveredAt,
	}

	if err := svc.OnProcurementFulfilled(procOrder, &procurementcontract.Fulfillment{
		DeliveryData: jsonmap.JSON{"schema": "other_v1"},
	}); err != nil {
		t.Fatalf("non-static-ip schema should be ignored, got %v", err)
	}

	renewProc := *procOrder
	renewProc.ActionType = constants.ProcurementActionRenew
	if err := svc.OnProcurementFulfilled(&renewProc, hookFulfillment); err != nil {
		t.Fatalf("renew action without operation should be ignored, got %v", err)
	}

	guestProc := *procOrder
	guestProc.LocalOrderID = guestOrder.ID
	guestProc.LocalOrderNo = guestOrder.OrderNo
	if err := svc.OnProcurementFulfilled(&guestProc, hookFulfillment); !errors.Is(err, staticipcontract.ErrMemberOrderRequired) {
		t.Fatalf("expected ErrMemberOrderRequired for guest order, got %v", err)
	}

	if err := svc.OnProcurementFulfilled(procOrder, hookFulfillment); err != nil {
		t.Fatalf("first OnProcurementFulfilled failed: %v", err)
	}
	var count int64
	if err := db.Model(&staticipdomain.Instance{}).Count(&count).Error; err != nil {
		t.Fatalf("count instances: %v", err)
	}
	if count != 2 {
		t.Fatalf("instance count = %d, want 2", count)
	}

	firstInst, err := store.GetByConnectionAndExternalID(connA.ID, "10001")
	if err != nil || firstInst == nil {
		t.Fatalf("load instance 10001: %v", err)
	}
	if firstInst.UserID != 101 || firstInst.AreaName != "Asia" || firstInst.NativeType != 1 || !firstInst.IsSpecialOffer {
		t.Fatalf("unexpected instance fallback fields: %+v", firstInst)
	}

	expire2 := activated.Add(60 * 24 * time.Hour)
	replayFulfillment := upstream.FormatStaticIPFulfillment([]upstream.StaticIPItem{
		{
			ExternalInstanceID: "10001",
			Host:               "jp1.proxy.example",
			ExitIP:             "203.0.113.10",
			Port:               "1080",
			Username:           "u1",
			Password:           "p1-rotated",
			Protocol:           "socks5",
			Status:             "active",
			Mbps:               50,
			ActivatedAt:        &activated,
			ExpireAt:           &expire2,
		},
		{
			ExternalInstanceID: "10002",
			Host:               "jp2.proxy.example",
			ExitIP:             "203.0.113.11",
			Port:               "1080",
			Username:           "u2",
			Password:           "p2",
			Protocol:           "socks5",
			Status:             "active",
			Mbps:               20,
			ActivatedAt:        &activated,
			ExpireAt:           &expire1,
		},
	}, &activated)

	if err := svc.OnProcurementFulfilled(procOrder, &procurementcontract.Fulfillment{
		DeliveryData: replayFulfillment.DeliveryData,
	}); err != nil {
		t.Fatalf("replay OnProcurementFulfilled failed: %v", err)
	}
	if err := db.Model(&staticipdomain.Instance{}).Count(&count).Error; err != nil {
		t.Fatalf("recount instances: %v", err)
	}
	if count != 2 {
		t.Fatalf("instance count after replay = %d, want 2 (idempotent)", count)
	}
	replayed, err := store.GetByConnectionAndExternalID(connA.ID, "10001")
	if err != nil || replayed == nil {
		t.Fatalf("reload instance 10001: %v", err)
	}
	if replayed.Password != "p1-rotated" || replayed.Mbps != 50 || replayed.ExpireAt == nil || !replayed.ExpireAt.Equal(expire2) {
		t.Fatalf("replay did not update instance fields: %+v", replayed)
	}
}

func TestListInstancesConstantSQLQueryCountAndAllowRenewVisibility(t *testing.T) {
	db, sqlCounter := setupStaticIPTestDB(t)
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")

	connAllow := seedConnection(t, db, "ipdeep-allow", constants.ConnectionProtocolIPDeep, 7.0, 20, "none", true)
	connBlocked := seedConnection(t, db, "ipdeep-no-renew", constants.ConnectionProtocolIPDeep, 7.0, 20, "none", false)
	prod, sku := seedProductAndSKU(t, db, "multi-ip", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	gw := &fakeProviderGateway{
		connections: map[uint]*staticipcontract.ConnectionSummary{
			connAllow.ID:   {ID: connAllow.ID, Name: connAllow.Name, Protocol: connAllow.Protocol, ExchangeRate: connAllow.ExchangeRate, PriceMarkupPercent: connAllow.PriceMarkupPercent, AllowNewPurchase: true, AllowRenew: true},
			connBlocked.ID: {ID: connBlocked.ID, Name: connBlocked.Name, Protocol: connBlocked.Protocol, ExchangeRate: connBlocked.ExchangeRate, PriceMarkupPercent: connBlocked.PriceMarkupPercent, AllowNewPurchase: true, AllowRenew: false},
		},
	}
	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  gw,
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
	})

	p30 := decimal.RequireFromString("39.00")
	specKey := "static_residential:NA:US:LA:1:20"
	if _, err := svc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID:   connAllow.ID,
		LocalProductID: prod.ID,
		LocalSKUID:     sku.ID,
		SpecKey:        specKey,
		RenewPlans:     []staticipdomain.RenewPlanInput{{ProviderPlanID: "30", Name: "30天", DurationDays: 30, PriceAmount: &p30}},
	}); err != nil {
		t.Fatalf("save plans connAllow: %v", err)
	}
	if _, err := svc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID:   connBlocked.ID,
		LocalProductID: prod.ID,
		LocalSKUID:     sku.ID,
		SpecKey:        specKey,
		RenewPlans:     []staticipdomain.RenewPlanInput{{ProviderPlanID: "30", Name: "30天", DurationDays: 30, PriceAmount: &p30}},
	}); err != nil {
		t.Fatalf("save plans connBlocked: %v", err)
	}

	if err := store.UpsertBatch([]*staticipdomain.Instance{{
		UserID:             200,
		OrderID:            1,
		OrderNo:            "DJ-N1-0",
		ProcurementOrderID: 1,
		ConnectionID:       connAllow.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		SpecKey:            specKey,
		ExternalInstanceID: "ext-0",
		Host:               "h0.example",
		ExitIP:             "198.51.100.1",
		Port:               "1080",
		Status:             constants.StaticIPStatusActive,
	}}); err != nil {
		t.Fatalf("insert 1 instance: %v", err)
	}

	sqlCounter.Reset()
	views1, total1, err := svc.ListUserInstances(200, staticipcontract.InstanceListFilter{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListUserInstances(1) failed: %v", err)
	}
	queriesUser1 := sqlCounter.Count()
	if total1 != 1 || len(views1) != 1 || !views1[0].CanRenew || len(views1[0].RenewPlans) != 1 {
		t.Fatalf("unexpected 1-instance view: total=%d views=%+v", total1, views1)
	}

	sqlCounter.Reset()
	admin1, _, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListAdminInstances(1) failed: %v", err)
	}
	queriesAdmin1 := sqlCounter.Count()
	if len(admin1) != 1 {
		t.Fatalf("unexpected admin1 len: %d", len(admin1))
	}

	extra := make([]*staticipdomain.Instance, 0, 9)
	for i := 1; i <= 9; i++ {
		connID := connAllow.ID
		localSKU := sku.ID
		if i%2 == 0 {
			connID = connBlocked.ID
		}
		if i == 9 {
			localSKU = 999999
		}
		extra = append(extra, &staticipdomain.Instance{
			UserID:             200,
			OrderID:            uint(i + 1),
			OrderNo:            fmt.Sprintf("DJ-N1-%d", i),
			ProcurementOrderID: uint(i + 1),
			ConnectionID:       connID,
			ProviderProtocol:   constants.ConnectionProtocolIPDeep,
			LocalProductID:     prod.ID,
			LocalSKUID:         localSKU,
			SpecKey:            specKey,
			ExternalInstanceID: fmt.Sprintf("ext-%d", i),
			Host:               fmt.Sprintf("h%d.example", i),
			ExitIP:             fmt.Sprintf("198.51.100.%d", i+1),
			Port:               "1080",
			Status:             constants.StaticIPStatusActive,
		})
	}
	if err := store.UpsertBatch(extra); err != nil {
		t.Fatalf("insert 9 extra instances: %v", err)
	}

	sqlCounter.Reset()
	views10, total10, err := svc.ListUserInstances(200, staticipcontract.InstanceListFilter{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListUserInstances(10) failed: %v", err)
	}
	queriesUser10 := sqlCounter.Count()

	sqlCounter.Reset()
	admin10, _, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListAdminInstances(10) failed: %v", err)
	}
	queriesAdmin10 := sqlCounter.Count()

	if total10 != 10 || len(views10) != 10 || len(admin10) != 10 {
		t.Fatalf("expected 10 instances, got total=%d userLen=%d adminLen=%d", total10, len(views10), len(admin10))
	}
	if queriesUser1 != queriesUser10 || queriesUser10 != 4 {
		t.Fatalf("N+1 detected on ListUserInstances: 1 instance=%d SQLs, 10 instances=%d SQLs (want constant 4)", queriesUser1, queriesUser10)
	}
	if queriesAdmin1 != queriesAdmin10 || queriesAdmin10 != 5 {
		t.Fatalf("N+1 detected on ListAdminInstances: 1 instance=%d SQLs, 10 instances=%d SQLs (want constant 5)", queriesAdmin1, queriesAdmin10)
	}

	var foundBlocked, foundSpecFallback bool
	for _, v := range views10 {
		if v.ConnectionID == connBlocked.ID {
			foundBlocked = true
			if v.CanRenew || len(v.RenewPlans) != 0 {
				t.Fatalf("connection with allow_renew=false leaked renew plans to user: %+v", v)
			}
		}
		if v.ExternalInstanceID == "ext-9" {
			foundSpecFallback = true
			if !v.CanRenew || len(v.RenewPlans) != 1 {
				t.Fatalf("expected spec_key fallback renew plan on ext-9, got %+v", v)
			}
		}
	}
	if !foundBlocked || !foundSpecFallback {
		t.Fatalf("missing test assertions: foundBlocked=%v foundSpecFallback=%v", foundBlocked, foundSpecFallback)
	}
}

func TestSyncUserAndAdminInstance(t *testing.T) {
	db, _ := setupStaticIPTestDB(t)
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")
	conn := seedConnection(t, db, "ipdeep-sync", constants.ConnectionProtocolIPDeep, 7.0, 20, "none", true)

	newExpire := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	gw := &fakeProviderGateway{
		connections: map[uint]*staticipcontract.ConnectionSummary{
			conn.ID: {ID: conn.ID, Name: conn.Name, Protocol: conn.Protocol, AllowRenew: true},
		},
		ipByExtID: map[string]*upstream.StaticIPItem{
			"sync-100": {
				ExternalInstanceID: "sync-100",
				Host:               "new-host.example",
				ExitIP:             "198.51.100.88",
				Port:               "2080",
				Username:           "user-new",
				Password:           "pass-new",
				Protocol:           "http",
				Status:             constants.StaticIPStatusExpiringSoon,
				Mbps:               100,
				ExpireAt:           &newExpire,
			},
		},
	}
	svc := staticipapp.NewService(staticipapp.Options{
		Instances:       store,
		RenewPlans:      store.RenewPlans(),
		Bindings:        store,
		ProviderGateway: gw,
		OrderReader:     staticiporderreader.New(orderStore),
	})

	inst := &staticipdomain.Instance{
		UserID:             301,
		OrderID:            11,
		OrderNo:            "DJ-SYNC-1",
		ProcurementOrderID: 21,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     1,
		LocalSKUID:         1,
		ExternalInstanceID: "sync-100",
		Host:               "old-host.example",
		ExitIP:             "198.51.100.1",
		Port:               "1080",
		Username:           "user-old",
		Password:           "pass-old",
		Protocol:           "socks5",
		Status:             constants.StaticIPStatusActive,
		Mbps:               20,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
		t.Fatalf("seed instance: %v", err)
	}

	if _, err := svc.SyncUserInstance(context.Background(), 999, inst.ID); !errors.Is(err, staticipcontract.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for wrong user, got %v", err)
	}
	if gw.syncCalls != 0 {
		t.Fatalf("expected 0 provider calls for wrong user, got %d", gw.syncCalls)
	}

	userView, err := svc.SyncUserInstance(context.Background(), 301, inst.ID)
	if err != nil {
		t.Fatalf("SyncUserInstance failed: %v", err)
	}
	if userView.Host != "new-host.example" || userView.Password != "pass-new" || userView.Mbps != 100 || userView.Status != constants.StaticIPStatusExpiringSoon || userView.LastSyncedAt == nil {
		t.Fatalf("unexpected synced user view: %+v", userView)
	}

	adminView, err := svc.SyncAdminInstance(context.Background(), inst.ID)
	if err != nil {
		t.Fatalf("SyncAdminInstance failed: %v", err)
	}
	if adminView.ExitIP != "198.51.100.88" || adminView.ExpireAt == nil || !adminView.ExpireAt.Equal(newExpire) {
		t.Fatalf("unexpected synced admin view: %+v", adminView)
	}
	if gw.syncCalls != 2 {
		t.Fatalf("expected 2 provider calls, got %d", gw.syncCalls)
	}
}

func TestHTTPHandlersAdminAndUser(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, _ := setupStaticIPTestDB(t)
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")
	conn := seedConnection(t, db, "ipdeep-http", constants.ConnectionProtocolIPDeep, 7.2, 20, "ceil_int", true)
	prod, sku := seedProductAndSKU(t, db, "http-prod", constants.ProductPurchaseGuest, constants.FulfillmentTypeManual)

	gw := &fakeProviderGateway{
		connections: map[uint]*staticipcontract.ConnectionSummary{
			conn.ID: {
				ID:                 conn.ID,
				Name:               conn.Name,
				Protocol:           conn.Protocol,
				ExchangeRate:       conn.ExchangeRate,
				PriceMarkupPercent: conn.PriceMarkupPercent,
				PriceRoundingMode:  conn.PriceRoundingMode,
				AllowNewPurchase:   true,
				AllowRenew:         true,
			},
		},
		packages: []upstream.StaticProxyPackage{{ID: "30", Name: "30天", Type: "static", DurationDays: 30}},
		products: []upstream.StaticProxyProduct{{ID: "1", AreaCode: "NA", CountryCode: "US", CityCode: "LA", Price: "5.00", Currency: "USD"}},
		areas:    []upstream.StaticProxyAreaNode{{Code: "NA", Name: "North America", Level: 1}},
		ipByExtID: map[string]*upstream.StaticIPItem{
			"http-ext-1": {
				ExternalInstanceID: "http-ext-1",
				Host:               "synced.example",
				ExitIP:             "203.0.113.55",
				Port:               "1080",
				Username:           "u",
				Password:           "p-synced",
				Protocol:           "socks5",
				Status:             constants.StaticIPStatusActive,
			},
		},
	}

	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  gw,
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
	})

	router := gin.New()
	adminGroup := router.Group("/api/v1/admin")
	staticiphttp.RegisterAdminRoutes(adminGroup, staticiphttp.NewAdminHandler(svc))

	userGroup := router.Group("/api/v1")
	userGroup.Use(func(c *gin.Context) {
		if raw := c.GetHeader("X-Test-User"); raw == "42" {
			c.Set("user_id", uint(42))
		} else {
			c.Set("user_id", uint(99))
		}
		c.Next()
	})
	staticiphttp.RegisterUserRoutes(userGroup, staticiphttp.NewUserHandler(svc))

	doJSON := func(method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			if err := json.NewEncoder(&buf).Encode(body); err != nil {
				t.Fatalf("encode body: %v", err)
			}
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	for _, ep := range []string{"packages", "products", "areas"} {
		w := doJSON(http.MethodGet, fmt.Sprintf("/api/v1/admin/static-ips/catalog/%s?connection_id=%d", ep, conn.ID), nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("catalog %s status=%d body=%s", ep, w.Code, w.Body.String())
		}
		var env struct {
			StatusCode int `json:"status_code"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.StatusCode != 0 {
			t.Fatalf("catalog %s response=%s", ep, w.Body.String())
		}
	}

	bindBody := map[string]any{
		"connection_id":    conn.ID,
		"local_product_id": prod.ID,
		"local_sku_id":     sku.ID,
		"upstream_price":   "5.00",
		"auto_pricing":     true,
		"spec": map[string]any{
			"proxy_type":   "static_residential",
			"area_code":    "NA",
			"country_code": "US",
			"city_code":    "LA",
			"setmeal_id":   "30",
			"native_type":  1,
			"mbps":         20,
		},
		"renew_plans": []map[string]any{
			{"provider_plan_id": "30", "name": "30天", "duration_days": 30, "upstream_price": "5.00", "auto_pricing": true},
		},
	}
	w := doJSON(http.MethodPost, "/api/v1/admin/static-ips/bindings", bindBody, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("bind sku status=%d body=%s", w.Code, w.Body.String())
	}

	w = doJSON(http.MethodGet, fmt.Sprintf("/api/v1/admin/static-ips/bindings/%d", sku.ID), nil, nil)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`"purchase_type":"member"`)) {
		t.Fatalf("get binding status=%d body=%s", w.Code, w.Body.String())
	}

	w = doJSON(http.MethodPut, "/api/v1/admin/static-ips/renew-plans", map[string]any{
		"connection_id": conn.ID,
		"local_sku_id":  sku.ID,
		"renew_plans": []map[string]any{
			{"provider_plan_id": "30", "name": "30天特惠", "duration_days": 30, "price_amount": "42.00"},
			{"provider_plan_id": "60", "name": "60天特惠", "duration_days": 60, "price_amount": "80.00"},
		},
	}, nil)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`"80.00"`)) {
		t.Fatalf("put renew plans status=%d body=%s", w.Code, w.Body.String())
	}

	inst := &staticipdomain.Instance{
		UserID:             42,
		OrderID:            77,
		OrderNo:            "DJ-HTTP-77",
		ProcurementOrderID: 88,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		ExternalInstanceID: "http-ext-1",
		Host:               "initial.example",
		ExitIP:             "203.0.113.55",
		Port:               "1080",
		Status:             constants.StaticIPStatusActive,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
		t.Fatalf("seed http instance: %v", err)
	}

	w = doJSON(http.MethodGet, "/api/v1/static-ips", nil, map[string]string{"X-Test-User": "42"})
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`"can_renew":true`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"42.00"`)) {
		t.Fatalf("user list static-ips status=%d body=%s", w.Code, w.Body.String())
	}

	w = doJSON(http.MethodGet, fmt.Sprintf("/api/v1/static-ips/%d", inst.ID), nil, map[string]string{"X-Test-User": "99"})
	var errEnv struct {
		StatusCode int `json:"status_code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &errEnv); err != nil || errEnv.StatusCode != 404 {
		t.Fatalf("expected status_code=404 for other user, got body=%s", w.Body.String())
	}

	w = doJSON(http.MethodPost, fmt.Sprintf("/api/v1/static-ips/%d/sync", inst.ID), nil, map[string]string{"X-Test-User": "42"})
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`"p-synced"`)) {
		t.Fatalf("user sync static-ip status=%d body=%s", w.Code, w.Body.String())
	}

	w = doJSON(http.MethodGet, fmt.Sprintf("/api/v1/admin/static-ips/%d", inst.ID), nil, nil)
	if w.Code != http.StatusOK || !bytes.Contains(w.Body.Bytes(), []byte(`"connection_name":"ipdeep-http"`)) {
		t.Fatalf("admin get static-ip status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestUserInstanceSummarySingleGroupByQueryAndLatency(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, sqlCounter := setupStaticIPTestDB(t)
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")
	conn := seedConnection(t, db, "ipdeep-summary", constants.ConnectionProtocolIPDeep, 7.0, 20, "none", true)
	prod, sku := seedProductAndSKU(t, db, "summary-prod", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	gw := &fakeProviderGateway{
		connections: map[uint]*staticipcontract.ConnectionSummary{
			conn.ID: {
				ID:               conn.ID,
				Name:             conn.Name,
				Protocol:         conn.Protocol,
				Status:           constants.ConnectionStatusActive,
				AllowNewPurchase: true,
				AllowRenew:       true,
			},
		},
	}
	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  gw,
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
	})

	statusPlan := []struct {
		status string
		count  int
	}{
		{constants.StaticIPStatusActive, 110},
		{constants.StaticIPStatusExpiringSoon, 35},
		{constants.StaticIPStatusExpired, 25},
		{constants.StaticIPStatusProvisioning, 12},
		{constants.StaticIPStatusFailed, 10},
		{constants.StaticIPStatusReleased, 8},
	}

	batch := make([]*staticipdomain.Instance, 0, 220)
	seq := 0
	for _, entry := range statusPlan {
		for range entry.count {
			seq++
			batch = append(batch, &staticipdomain.Instance{
				UserID:             701,
				OrderID:            uint(seq),
				OrderNo:            fmt.Sprintf("DJ-SUM-%03d", seq),
				ProcurementOrderID: uint(seq),
				ConnectionID:       conn.ID,
				ProviderProtocol:   constants.ConnectionProtocolIPDeep,
				LocalProductID:     prod.ID,
				LocalSKUID:         sku.ID,
				ExternalInstanceID: fmt.Sprintf("sum-u701-%03d", seq),
				Host:               fmt.Sprintf("node-%03d.example", seq),
				ExitIP:             fmt.Sprintf("198.51.100.%d", (seq%250)+1),
				Port:               "1080",
				Status:             entry.status,
			})
		}
	}
	for i := 1; i <= 15; i++ {
		batch = append(batch, &staticipdomain.Instance{
			UserID:             702,
			OrderID:            uint(1000 + i),
			OrderNo:            fmt.Sprintf("DJ-OTHER-%02d", i),
			ProcurementOrderID: uint(1000 + i),
			ConnectionID:       conn.ID,
			ProviderProtocol:   constants.ConnectionProtocolIPDeep,
			LocalProductID:     prod.ID,
			LocalSKUID:         sku.ID,
			ExternalInstanceID: fmt.Sprintf("sum-u702-%02d", i),
			Status:             constants.StaticIPStatusActive,
		})
	}
	if err := store.UpsertBatch(batch); err != nil {
		t.Fatalf("seed 215 instances: %v", err)
	}

	deletedAt := time.Now().UTC()
	for i := 1; i <= 5; i++ {
		if err := db.Create(&staticipdomain.Instance{
			UserID:             701,
			OrderID:            uint(2000 + i),
			OrderNo:            fmt.Sprintf("DJ-DEL-%02d", i),
			ProcurementOrderID: uint(2000 + i),
			ConnectionID:       conn.ID,
			ProviderProtocol:   constants.ConnectionProtocolIPDeep,
			LocalProductID:     prod.ID,
			LocalSKUID:         sku.ID,
			ExternalInstanceID: fmt.Sprintf("sum-u701-del-%02d", i),
			Status:             constants.StaticIPStatusActive,
			DeletedAt:          &deletedAt,
		}).Error; err != nil {
			t.Fatalf("seed soft-deleted instance: %v", err)
		}
	}

	router := gin.New()
	userGroup := router.Group("/api/v1")
	userGroup.Use(func(c *gin.Context) {
		switch c.GetHeader("X-Test-User") {
		case "701":
			c.Set("user_id", uint(701))
		case "703":
			c.Set("user_id", uint(703))
		default:
			c.Set("user_id", uint(702))
		}
		c.Next()
	})
	staticiphttp.RegisterUserRoutes(userGroup, staticiphttp.NewUserHandler(svc))

	type summaryEnvelope struct {
		StatusCode int                                  `json:"status_code"`
		Data       staticipcontract.UserInstanceSummary `json:"data"`
	}

	const runs = 5
	durations := make([]time.Duration, 0, runs)
	for run := 0; run < runs; run++ {
		sqlCounter.Reset()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/static-ips/summary", nil)
		req.Header.Set("X-Test-User", "701")
		w := httptest.NewRecorder()
		start := time.Now()
		router.ServeHTTP(w, req)
		elapsed := time.Since(start)
		durations = append(durations, elapsed)

		if w.Code != http.StatusOK {
			t.Fatalf("run %d status=%d body=%s", run+1, w.Code, w.Body.String())
		}
		var env summaryEnvelope
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatalf("run %d unmarshal summary: %v body=%s", run+1, err, w.Body.String())
		}
		if env.StatusCode != 0 {
			t.Fatalf("run %d status_code=%d body=%s", run+1, env.StatusCode, w.Body.String())
		}
		got := env.Data
		if got.Total != 200 || got.Active != 110 || got.ExpiringSoon != 35 || got.Expired != 25 || got.Provisioning != 12 || got.Failed != 10 || got.Released != 8 {
			t.Fatalf("run %d unexpected summary: %+v", run+1, got)
		}

		if qCount := sqlCounter.Count(); qCount != 1 {
			t.Fatalf("run %d expected strictly 1 SQL query, got %d (sqls=%v)", run+1, qCount, sqlCounter.SQLs())
		}
		sqlUpper := strings.ToUpper(sqlCounter.SQLs()[0])
		if !strings.Contains(sqlUpper, "GROUP BY") || !strings.Contains(sqlUpper, "STATUS") {
			t.Fatalf("run %d expected GROUP BY status SQL, got %q", run+1, sqlCounter.SQLs()[0])
		}
	}

	sorted := slices.Clone(durations)
	slices.Sort(sorted)
	median := sorted[len(sorted)/2]
	t.Logf("static-ips/summary 200-instance 5-run latency: runs=%v median=%v range=[%v, %v]", durations, median, sorted[0], sorted[len(sorted)-1])
	if median >= 20*time.Millisecond {
		t.Fatalf("summary median latency %v >= 20ms threshold (runs=%v)", median, durations)
	}

	sqlCounter.Reset()
	emptyReq := httptest.NewRequest(http.MethodGet, "/api/v1/static-ips/summary", nil)
	emptyReq.Header.Set("X-Test-User", "703")
	emptyResp := httptest.NewRecorder()
	router.ServeHTTP(emptyResp, emptyReq)
	if emptyResp.Code != http.StatusOK {
		t.Fatalf("empty user summary status=%d body=%s", emptyResp.Code, emptyResp.Body.String())
	}
	var emptyEnv summaryEnvelope
	if err := json.Unmarshal(emptyResp.Body.Bytes(), &emptyEnv); err != nil || emptyEnv.StatusCode != 0 || emptyEnv.Data.Total != 0 {
		t.Fatalf("unexpected empty user summary: %s", emptyResp.Body.String())
	}
	if sqlCounter.Count() != 1 {
		t.Fatalf("empty user summary expected 1 SQL, got %d", sqlCounter.Count())
	}

	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/static-ips?page=1&page_size=20", nil)
	listReq.Header.Set("X-Test-User", "701")
	listResp := httptest.NewRecorder()
	router.ServeHTTP(listResp, listReq)
	if listResp.Code != http.StatusOK {
		t.Fatalf("list static-ips status=%d body=%s", listResp.Code, listResp.Body.String())
	}
	var listEnv struct {
		StatusCode int                               `json:"status_code"`
		Data       []staticipdomain.UserInstanceView `json:"data"`
		Pagination struct {
			Page      int   `json:"page"`
			PageSize  int   `json:"page_size"`
			Total     int64 `json:"total"`
			TotalPage int64 `json:"total_page"`
		} `json:"pagination"`
	}
	if err := json.Unmarshal(listResp.Body.Bytes(), &listEnv); err != nil {
		t.Fatalf("unmarshal list response: %v", err)
	}
	if listEnv.StatusCode != 0 || len(listEnv.Data) != 20 || listEnv.Pagination.Total != 200 || listEnv.Pagination.TotalPage != 10 {
		t.Fatalf("unexpected list envelope: status_code=%d len=%d pagination=%+v", listEnv.StatusCode, len(listEnv.Data), listEnv.Pagination)
	}
}

func TestResetPasswordFlowValidationCooldownAndRBAC(t *testing.T) {
	gin.SetMode(gin.TestMode)
	if cache.Enabled() {
		t.Fatalf("expected redis cache disabled in unit test so sync.Map fallback is exercised")
	}

	origLogger := logger.L
	obsCore, obsLogs := observer.New(zapcore.InfoLevel)
	logger.L = zap.New(obsCore)
	t.Cleanup(func() { logger.L = origLogger })

	db, _ := setupStaticIPTestDB(t)
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")
	connActive := seedConnection(t, db, "ipdeep-reset-ok", constants.ConnectionProtocolIPDeep, 7.0, 20, "none", true)
	connDisabled := seedConnection(t, db, "ipdeep-reset-off", constants.ConnectionProtocolIPDeep, 7.0, 20, "none", true)
	if err := db.Model(&siteconnectiondomain.Connection{}).Where("id = ?", connDisabled.ID).Update("status", constants.ConnectionStatusDisabled).Error; err != nil {
		t.Fatalf("disable connection: %v", err)
	}
	connUnsupported := seedConnection(t, db, "dujiao-reset-no", constants.ConnectionProtocolDujiaoNext, 7.0, 20, "none", false)
	prod, sku := seedProductAndSKU(t, db, "reset-prod", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	futureExpire := time.Now().UTC().Add(7 * 24 * time.Hour).Truncate(time.Second)
	pastExpire := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)

	instActive := &staticipdomain.Instance{
		UserID:             42,
		OrderID:            501,
		OrderNo:            "DJ-RST-501",
		ProcurementOrderID: 601,
		ConnectionID:       connActive.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		ExternalInstanceID: "100101",
		Host:               "node-101.example",
		ExitIP:             "198.51.100.101",
		Port:               "1080",
		Username:           "user101",
		Password:           "old-pass-101",
		Protocol:           "socks5",
		Status:             constants.StaticIPStatusActive,
		ExpireAt:           &futureExpire,
	}
	instExpiringSoon := &staticipdomain.Instance{
		UserID:             42,
		OrderID:            502,
		OrderNo:            "DJ-RST-502",
		ProcurementOrderID: 602,
		ConnectionID:       connActive.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		ExternalInstanceID: "100102",
		Host:               "node-102.example",
		ExitIP:             "198.51.100.102",
		Port:               "1080",
		Username:           "user102",
		Password:           "old-pass-102",
		Protocol:           "socks5",
		Status:             constants.StaticIPStatusExpiringSoon,
		ExpireAt:           &futureExpire,
	}
	instExpired := &staticipdomain.Instance{
		UserID:             42,
		OrderID:            503,
		OrderNo:            "DJ-RST-503",
		ProcurementOrderID: 603,
		ConnectionID:       connActive.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		ExternalInstanceID: "100103",
		Status:             constants.StaticIPStatusExpired,
		Password:           "old-pass-103",
		ExpireAt:           &pastExpire,
	}
	instDisabledConn := &staticipdomain.Instance{
		UserID:             42,
		OrderID:            504,
		OrderNo:            "DJ-RST-504",
		ProcurementOrderID: 604,
		ConnectionID:       connDisabled.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		ExternalInstanceID: "100104",
		Status:             constants.StaticIPStatusActive,
		Password:           "old-pass-104",
		ExpireAt:           &futureExpire,
	}
	instUnsupported := &staticipdomain.Instance{
		UserID:             42,
		OrderID:            505,
		OrderNo:            "DJ-RST-505",
		ProcurementOrderID: 605,
		ConnectionID:       connUnsupported.ID,
		ProviderProtocol:   constants.ConnectionProtocolDujiaoNext,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		ExternalInstanceID: "100105",
		Status:             constants.StaticIPStatusActive,
		Password:           "old-pass-105",
		ExpireAt:           &futureExpire,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{
		instActive, instExpiringSoon, instExpired, instDisabledConn, instUnsupported,
	}); err != nil {
		t.Fatalf("seed reset instances: %v", err)
	}

	gw := &fakeProviderGateway{
		connections: map[uint]*staticipcontract.ConnectionSummary{
			connActive.ID: {
				ID:               connActive.ID,
				Name:             connActive.Name,
				Protocol:         constants.ConnectionProtocolIPDeep,
				Status:           constants.ConnectionStatusActive,
				AllowNewPurchase: true,
				AllowRenew:       true,
			},
			connDisabled.ID: {
				ID:       connDisabled.ID,
				Name:     connDisabled.Name,
				Protocol: constants.ConnectionProtocolIPDeep,
				Status:   constants.ConnectionStatusDisabled,
			},
			connUnsupported.ID: {
				ID:       connUnsupported.ID,
				Name:     connUnsupported.Name,
				Protocol: constants.ConnectionProtocolDujiaoNext,
				Status:   constants.ConnectionStatusActive,
			},
		},
		updatePasswordFn: func(_ context.Context, _ uint, extID string) (string, error) {
			return "reset-new-" + extID, nil
		},
	}

	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  gw,
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
	})

	router := gin.New()
	adminGroup := router.Group("/api/v1/admin")
	adminGroup.Use(func(c *gin.Context) {
		c.Set("admin_id", uint(7))
		c.Next()
	})
	staticiphttp.RegisterAdminRoutes(adminGroup, staticiphttp.NewAdminHandler(svc))

	userGroup := router.Group("/api/v1")
	userGroup.Use(func(c *gin.Context) {
		switch c.GetHeader("X-Test-User") {
		case "99":
			c.Set("user_id", uint(99))
		default:
			c.Set("user_id", uint(42))
		}
		c.Next()
	})
	staticiphttp.RegisterUserRoutes(userGroup, staticiphttp.NewUserHandler(svc))

	doPost := func(path string, userHeader string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, path, nil)
		if userHeader != "" {
			req.Header.Set("X-Test-User", userHeader)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	w := doPost(fmt.Sprintf("/api/v1/static-ips/%d/reset-password", instActive.ID), "99")
	var env struct {
		StatusCode int                             `json:"status_code"`
		Data       staticipdomain.UserInstanceView `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.StatusCode != 404 {
		t.Fatalf("cross-user reset want status_code=404, got body=%s", w.Body.String())
	}

	w = doPost(fmt.Sprintf("/api/v1/static-ips/%d/reset-password", instUnsupported.ID), "42")
	env.StatusCode = 0
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.StatusCode != 400 {
		t.Fatalf("unsupported provider reset want status_code=400, got body=%s", w.Body.String())
	}

	w = doPost(fmt.Sprintf("/api/v1/static-ips/%d/reset-password", instExpired.ID), "42")
	env.StatusCode = 0
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.StatusCode != 400 {
		t.Fatalf("expired instance reset want status_code=400, got body=%s", w.Body.String())
	}

	w = doPost(fmt.Sprintf("/api/v1/static-ips/%d/reset-password", instDisabledConn.ID), "42")
	env.StatusCode = 0
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.StatusCode != 400 {
		t.Fatalf("disabled connection reset want status_code=400, got body=%s", w.Body.String())
	}

	if gw.resetCalls.Load() != 0 {
		t.Fatalf("rejected requests must not call upstream, got %d calls", gw.resetCalls.Load())
	}

	w = doPost(fmt.Sprintf("/api/v1/static-ips/%d/reset-password", instActive.ID), "42")
	env = struct {
		StatusCode int                             `json:"status_code"`
		Data       staticipdomain.UserInstanceView `json:"data"`
	}{}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.StatusCode != 0 || env.Data.Password != "reset-new-100101" {
		t.Fatalf("owner reset failed: body=%s", w.Body.String())
	}
	reloaded, err := store.GetByID(instActive.ID)
	if err != nil || reloaded == nil || reloaded.Password != "reset-new-100101" || reloaded.LastSyncedAt == nil || reloaded.Host != "node-101.example" {
		t.Fatalf("reloaded instance after reset unexpected: %+v err=%v", reloaded, err)
	}

	w = doPost(fmt.Sprintf("/api/v1/static-ips/%d/reset-password", instActive.ID), "42")
	env.StatusCode = 0
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.StatusCode != 429 {
		t.Fatalf("cooldown repeat want status_code=429, got body=%s", w.Body.String())
	}
	if gw.resetCalls.Load() != 1 {
		t.Fatalf("cooldown must block upstream call, got %d calls", gw.resetCalls.Load())
	}

	w = doPost(fmt.Sprintf("/api/v1/admin/static-ips/%d/reset-password", instExpiringSoon.ID), "")
	var adminEnv struct {
		StatusCode int                              `json:"status_code"`
		Data       staticipdomain.AdminInstanceView `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &adminEnv); err != nil || adminEnv.StatusCode != 0 || adminEnv.Data.Password != "reset-new-100102" {
		t.Fatalf("admin reset failed: body=%s", w.Body.String())
	}

	resetLogs := obsLogs.FilterMessage("static_ip_password_reset").All()
	if len(resetLogs) != 2 {
		t.Fatalf("expected 2 static_ip_password_reset logs, got %d", len(resetLogs))
	}
	firstFields := resetLogs[0].ContextMap()
	if firstFields["actor_type"] != "user" || firstFields["external_instance_id"] != "100101" {
		t.Fatalf("unexpected user reset log fields: %+v", firstFields)
	}
	if _, leaked := firstFields["password"]; leaked {
		t.Fatalf("audit log must not leak password: %+v", firstFields)
	}
	secondFields := resetLogs[1].ContextMap()
	if secondFields["actor_type"] != "admin" || secondFields["external_instance_id"] != "100102" {
		t.Fatalf("unexpected admin reset log fields: %+v", secondFields)
	}

	roleAllows := func(roleName string) bool {
		for _, seed := range authz.BuiltinRoleSeeds() {
			if seed.Role != roleName {
				continue
			}
			for _, p := range seed.Policies {
				act := authz.NormalizeAction(p.Action)
				if act != "*" && act != http.MethodPost {
					continue
				}
				if util.KeyMatch2("/admin/static-ips/:id/reset-password", authz.NormalizeObject(p.Object)) {
					return true
				}
			}
		}
		return false
	}
	if !roleAllows("support") || !roleAllows("integration") {
		t.Fatalf("expected both support and integration roles to allow POST /admin/static-ips/:id/reset-password (support=%v integration=%v)", roleAllows("support"), roleAllows("integration"))
	}
	if roleAllows("operations") || roleAllows("readonly_auditor") || roleAllows("finance") {
		t.Fatalf("unexpected role granted reset-password: operations=%v readonly=%v finance=%v", roleAllows("operations"), roleAllows("readonly_auditor"), roleAllows("finance"))
	}
}

func TestResetPasswordStaleSyncDoesNotOverwriteNewPassword(t *testing.T) {
	db, _ := setupStaticIPTestDB(t)
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")
	conn := seedConnection(t, db, "ipdeep-race-sync", constants.ConnectionProtocolIPDeep, 7.0, 20, "none", true)
	prod, sku := seedProductAndSKU(t, db, "race-sync-prod", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	futureExpire := time.Now().UTC().Add(15 * 24 * time.Hour).Truncate(time.Second)
	inst := &staticipdomain.Instance{
		UserID:             88,
		OrderID:            701,
		OrderNo:            "DJ-RACE-701",
		ProcurementOrderID: 801,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		ExternalInstanceID: "ext-race-1",
		Host:               "host-v1.example",
		ExitIP:             "198.51.100.201",
		Port:               "1080",
		Username:           "user-race",
		Password:           "pass-v1",
		Protocol:           "socks5",
		Status:             constants.StaticIPStatusActive,
		ExpireAt:           &futureExpire,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
		t.Fatalf("seed race instance: %v", err)
	}

	var svc *staticipapp.Service
	resetTriggered := false
	gw := &fakeProviderGateway{
		connections: map[uint]*staticipcontract.ConnectionSummary{
			conn.ID: {
				ID:               conn.ID,
				Name:             conn.Name,
				Protocol:         constants.ConnectionProtocolIPDeep,
				Status:           constants.ConnectionStatusActive,
				AllowNewPurchase: true,
				AllowRenew:       true,
			},
		},
		ipByExtID: map[string]*upstream.StaticIPItem{
			"ext-race-1": {
				ExternalInstanceID: "ext-race-1",
				Host:               "host-v2.example",
				ExitIP:             "198.51.100.201",
				Port:               "1080",
				Username:           "user-race",
				Password:           "pass-v1-stale",
				Protocol:           "socks5",
				Status:             constants.StaticIPStatusActive,
				Mbps:               20,
			},
		},
		updatePasswordFn: func(_ context.Context, _ uint, _ string) (string, error) {
			return "pass-reset-v2", nil
		},
	}
	gw.onGetStaticIP = func(ctx context.Context, _ uint, _ string) {
		if resetTriggered {
			return
		}
		resetTriggered = true
		view, err := svc.ResetAdminInstancePassword(ctx, 1, inst.ID)
		if err != nil {
			t.Errorf("concurrent ResetAdminInstancePassword failed: %v", err)
			return
		}
		if view.Password != "pass-reset-v2" {
			t.Errorf("concurrent reset returned %q, want pass-reset-v2", view.Password)
		}
	}

	svc = staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  gw,
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
	})

	synced, err := svc.SyncUserInstance(context.Background(), 88, inst.ID)
	if err != nil {
		t.Fatalf("SyncUserInstance failed: %v", err)
	}
	if synced.Host != "host-v2.example" {
		t.Fatalf("non-password column Host not updated: got %q", synced.Host)
	}
	if synced.Password != "pass-reset-v2" {
		t.Fatalf("stale sync view returned password=%q, want pass-reset-v2", synced.Password)
	}

	reloaded, err := store.GetByID(inst.ID)
	if err != nil || reloaded == nil {
		t.Fatalf("reload instance: %v", err)
	}
	if reloaded.Password != "pass-reset-v2" {
		t.Fatalf("stale sync overwrote DB password: got %q, want pass-reset-v2", reloaded.Password)
	}

	gw.ipByExtID["ext-race-1"].Password = "pass-remote-v3"
	synced2, err := svc.SyncUserInstance(context.Background(), 88, inst.ID)
	if err != nil {
		t.Fatalf("second SyncUserInstance failed: %v", err)
	}
	if synced2.Password != "pass-remote-v3" {
		t.Fatalf("uncontended sync password=%q, want pass-remote-v3", synced2.Password)
	}
	reloaded2, err := store.GetByID(inst.ID)
	if err != nil || reloaded2 == nil || reloaded2.Password != "pass-remote-v3" {
		t.Fatalf("uncontended sync DB password=%+v err=%v", reloaded2, err)
	}
}

func TestResetPasswordConcurrentSQLiteWriteAndLatency(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "reset_concurrent.db")
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)", dbPath)
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open file sqlite db: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("get sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	if err := db.AutoMigrate(
		&userdomain.User{},
		&categorydomain.Category{},
		&siteconnectiondomain.Connection{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&mappingdomain.Mapping{},
		&mappingdomain.SKUMapping{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&staticipdomain.Instance{},
		&staticipdomain.RenewPlan{},
		&staticipdomain.Operation{},
		&staticipdomain.ManualRenewTemplate{},
		&staticipdomain.ManualRenewTemplatePlan{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}

	const stubDelay = 100 * time.Millisecond
	const runs = 5

	var inStubCh chan struct{}
	var chMu sync.Mutex
	var stubDoneAt atomic.Int64

	mockIPDeep := newMockIPDeepServer(t, "k-perf-rst", "s-perf-rst", func(path string, plain string) (bool, string, string, any) {
		if path != "/openApi/V2/StaticProxy/updateStaticPassword" {
			return false, "60001", "not found", nil
		}
		var payload struct {
			InstanceID int64 `json:"InstanceId"`
		}
		_ = json.Unmarshal([]byte(plain), &payload)
		chMu.Lock()
		ch := inStubCh
		chMu.Unlock()
		if ch != nil {
			close(ch)
		}
		time.Sleep(stubDelay)
		stubDoneAt.Store(time.Now().UnixNano())
		return true, "0", "Success", map[string]any{
			"InstanceId": payload.InstanceID,
			"Password":   fmt.Sprintf("perf-pwd-%d", payload.InstanceID),
		}
	})
	defer mockIPDeep.Close()

	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-perf-reset", BaseURL: mockIPDeep.URL, ApiKey: "k-perf-rst", ApiSecret: "s-perf-rst",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create ipdeep conn: %v", err)
	}
	if err := db.Model(&siteconnectiondomain.Connection{}).Where("id = ?", conn.ID).Update("status", constants.ConnectionStatusActive).Error; err != nil {
		t.Fatalf("activate ipdeep conn: %v", err)
	}
	prod, sku := seedProductAndSKU(t, db, "perf-reset-prod", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")
	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  staticipprovider.New(connSvc),
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
	})

	futureExpire := time.Now().UTC().Add(20 * 24 * time.Hour).Truncate(time.Second)
	targetInstances := make([]*staticipdomain.Instance, 0, runs)
	for i := 0; i < runs; i++ {
		targetInstances = append(targetInstances, &staticipdomain.Instance{
			UserID:             901,
			OrderID:            uint(9000 + i),
			OrderNo:            fmt.Sprintf("DJ-PERF-%d", i),
			ProcurementOrderID: uint(9500 + i),
			ConnectionID:       conn.ID,
			ProviderProtocol:   constants.ConnectionProtocolIPDeep,
			LocalProductID:     prod.ID,
			LocalSKUID:         sku.ID,
			ExternalInstanceID: fmt.Sprintf("%d", 91000+i),
			Host:               fmt.Sprintf("perf-%d.example", i),
			ExitIP:             fmt.Sprintf("198.51.100.%d", 10+i),
			Port:               "1080",
			Username:           "u-perf",
			Password:           fmt.Sprintf("old-%d", i),
			Protocol:           "socks5",
			Status:             constants.StaticIPStatusActive,
			ExpireAt:           &futureExpire,
		})
	}
	otherInst := &staticipdomain.Instance{
		UserID:             902,
		OrderID:            9999,
		OrderNo:            "DJ-PERF-OTHER",
		ProcurementOrderID: 9999,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		ExternalInstanceID: "99999",
		Host:               "other.example",
		ExitIP:             "198.51.100.99",
		Port:               "1080",
		Username:           "u-other",
		Password:           "other-old",
		Protocol:           "socks5",
		Status:             constants.StaticIPStatusActive,
		ExpireAt:           &futureExpire,
	}
	allSeed := append(slices.Clone(targetInstances), otherInst)
	if err := store.UpsertBatch(allSeed); err != nil {
		t.Fatalf("seed perf instances: %v", err)
	}

	concurrentWriteDurations := make([]time.Duration, 0, runs)
	postStubWriteDurations := make([]time.Duration, 0, runs)

	for run := 0; run < runs; run++ {
		ch := make(chan struct{})
		chMu.Lock()
		inStubCh = ch
		chMu.Unlock()

		done := make(chan struct{})
		var resetErr error
		var resetView *staticipdomain.UserInstanceView
		var resetDoneAt time.Time
		go func(instID uint) {
			defer close(done)
			resetView, resetErr = svc.ResetUserInstancePassword(context.Background(), 901, instID)
			resetDoneAt = time.Now()
		}(targetInstances[run].ID)

		select {
		case <-ch:
		case <-done:
			t.Fatalf("run %d exited before reaching upstream stub: err=%v", run+1, resetErr)
		}

		wStart := time.Now()
		wErr := db.Transaction(func(tx *gorm.DB) error {
			return tx.Model(&staticipdomain.Instance{}).
				Where("id = ?", otherInst.ID).
				Update("host", fmt.Sprintf("other-run-%d.example", run)).Error
		})
		wElapsed := time.Since(wStart)
		if wErr != nil {
			t.Fatalf("run %d concurrent SQLite write failed (possible lock held across HTTP): %v", run+1, wErr)
		}
		concurrentWriteDurations = append(concurrentWriteDurations, wElapsed)

		<-done
		if resetErr != nil {
			t.Fatalf("run %d ResetUserInstancePassword failed: %v", run+1, resetErr)
		}
		wantPwd := fmt.Sprintf("perf-pwd-%d", 91000+run)
		if resetView == nil || resetView.Password != wantPwd {
			t.Fatalf("run %d unexpected password: %+v", run+1, resetView)
		}
		postStub := resetDoneAt.Sub(time.Unix(0, stubDoneAt.Load()))
		postStubWriteDurations = append(postStubWriteDurations, postStub)
		if wElapsed >= 30*time.Millisecond {
			t.Fatalf("run %d concurrent SQLite write took %v >= 30ms", run+1, wElapsed)
		}
		if postStub >= 30*time.Millisecond {
			t.Fatalf("run %d post-stub local write + view took %v >= 30ms", run+1, postStub)
		}
	}

	sortedConc := slices.Clone(concurrentWriteDurations)
	slices.Sort(sortedConc)
	sortedPost := slices.Clone(postStubWriteDurations)
	slices.Sort(sortedPost)
	t.Logf("concurrent SQLite write during 100ms upstream stub (5 runs): runs=%v median=%v range=[%v, %v]",
		concurrentWriteDurations, sortedConc[runs/2], sortedConc[0], sortedConc[runs-1])
	t.Logf("post-stub local UpdatePasswordColumn + view (5 runs): runs=%v median=%v range=[%v, %v]",
		postStubWriteDurations, sortedPost[runs/2], sortedPost[0], sortedPost[runs-1])
}

func TestStaticIPUserNote(t *testing.T) {
	db, _ := setupStaticIPTestDB(t)
	conn := seedConnection(t, db, "ipdeep-note", constants.ConnectionProtocolIPDeep, 7.2, 10, "none", true)
	prod, sku := seedProductAndSKU(t, db, "note-prod", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")

	now := time.Now().UTC().Truncate(time.Second)
	expireAt := now.Add(30 * 24 * time.Hour)
	newExpireAt := now.Add(60 * 24 * time.Hour)

	gw := &fakeProviderGateway{
		connections: map[uint]*staticipcontract.ConnectionSummary{
			conn.ID: {
				ID:       conn.ID,
				Name:     conn.Name,
				Protocol: constants.ConnectionProtocolIPDeep,
				Status:   constants.ConnectionStatusActive,
			},
		},
		ipByExtID: map[string]*upstream.StaticIPItem{
			"ext-note-1": {
				ExternalInstanceID: "ext-note-1",
				Host:               "synced-host.example",
				ExitIP:             "198.51.100.77",
				Port:               "2080",
				Username:           "user-synced",
				Password:           "pass-synced",
				Protocol:           "socks5",
				Status:             constants.StaticIPStatusActive,
				ExpireAt:           &expireAt,
			},
		},
	}

	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  gw,
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
	})

	inst1 := &staticipdomain.Instance{
		UserID:             501,
		OrderID:            5101,
		OrderNo:            "DJ-NOTE-1",
		ProcurementOrderID: 5201,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		SpecKey:            "staticresidential:NA:US:NYC:1:10",
		ExternalInstanceID: "ext-note-1",
		Host:               "initial-host.example",
		ExitIP:             "198.51.100.71",
		Port:               "1080",
		Username:           "u1",
		Password:           "p1",
		Protocol:           "socks5",
		Status:             constants.StaticIPStatusActive,
		Mbps:               10,
		ExpireAt:           &expireAt,
	}
	inst2 := &staticipdomain.Instance{
		UserID:             501,
		OrderID:            5102,
		OrderNo:            "DJ-NOTE-2",
		ProcurementOrderID: 5202,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		SpecKey:            "staticresidential:NA:US:LAX:1:10",
		ExternalInstanceID: "ext-note-2",
		Host:               "other-host.example",
		ExitIP:             "198.51.100.72",
		Port:               "1080",
		Username:           "u2",
		Password:           "p2",
		Protocol:           "socks5",
		Status:             constants.StaticIPStatusActive,
		Mbps:               10,
		ExpireAt:           &expireAt,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst1, inst2}); err != nil {
		t.Fatalf("seed instances: %v", err)
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	userGroup := router.Group("/api/v1")
	userGroup.Use(func(c *gin.Context) {
		switch c.GetHeader("X-Test-User") {
		case "999":
			c.Set("user_id", uint(999))
		default:
			c.Set("user_id", uint(501))
		}
		c.Next()
	})
	staticiphttp.RegisterUserRoutes(userGroup, staticiphttp.NewUserHandler(svc))

	doPatchNote := func(id uint, userHeader string, note string) (int, staticipdomain.UserInstanceView, string) {
		bodyBytes, err := json.Marshal(map[string]string{"user_note": note})
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		req := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/v1/static-ips/%d/note", id), bytes.NewReader(bodyBytes))
		req.Header.Set("Content-Type", "application/json")
		if userHeader != "" {
			req.Header.Set("X-Test-User", userHeader)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		var env struct {
			StatusCode int                             `json:"status_code"`
			Data       staticipdomain.UserInstanceView `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode response: %v body=%s", err, w.Body.String())
		}
		return env.StatusCode, env.Data, w.Body.String()
	}

	view, err := svc.UpdateUserNote(501, inst1.ID, "  US-Shop-Alpha 主账号 🚀  ")
	if err != nil {
		t.Fatalf("UpdateUserNote set failed: %v", err)
	}
	if view.UserNote != "US-Shop-Alpha 主账号 🚀" {
		t.Fatalf("view.UserNote=%q, want trimmed value", view.UserNote)
	}
	reloaded, err := store.GetByID(inst1.ID)
	if err != nil || reloaded == nil || reloaded.UserNote != "US-Shop-Alpha 主账号 🚀" {
		t.Fatalf("DB user_note after set=%+v err=%v", reloaded, err)
	}
	adminView, err := svc.GetAdminInstance(inst1.ID)
	if err != nil || adminView == nil || adminView.UserNote != "US-Shop-Alpha 主账号 🚀" {
		t.Fatalf("admin view missing user_note: %+v err=%v", adminView, err)
	}

	exactMax := strings.Repeat("备", 254) + "🚀"
	code, httpView, body := doPatchNote(inst1.ID, "501", "  "+exactMax+"  ")
	if code != 0 || httpView.UserNote != exactMax {
		t.Fatalf("PATCH 255 runes failed: code=%d body=%s", code, body)
	}

	tooLong := strings.Repeat("备", 254) + "🚀🔥"
	if _, err := svc.UpdateUserNote(501, inst1.ID, tooLong); !errors.Is(err, staticipcontract.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for 256 runes, got %v", err)
	}
	code, _, body = doPatchNote(inst1.ID, "501", tooLong)
	if code != 400 {
		t.Fatalf("PATCH 256 runes want status_code=400, got code=%d body=%s", code, body)
	}

	if _, err := svc.UpdateUserNote(999, inst1.ID, "hijack"); !errors.Is(err, staticipcontract.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-owner, got %v", err)
	}
	code, _, body = doPatchNote(inst1.ID, "999", "hijack")
	if code != 403 {
		t.Fatalf("PATCH non-owner want status_code=403, got code=%d body=%s", code, body)
	}

	if _, err := svc.UpdateUserNote(501, 999999, "missing"); !errors.Is(err, staticipcontract.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing instance, got %v", err)
	}
	code, _, body = doPatchNote(999999, "501", "missing")
	if code != 404 {
		t.Fatalf("PATCH missing instance want status_code=404, got code=%d body=%s", code, body)
	}

	const preservedNote = "Shop-Beta 店铺主力节点"
	if _, err := svc.UpdateUserNote(501, inst1.ID, preservedNote); err != nil {
		t.Fatalf("set preserved note: %v", err)
	}

	listByNote, total, err := svc.ListUserInstances(501, staticipcontract.InstanceListFilter{Keyword: "shop-beta"})
	if err != nil {
		t.Fatalf("ListUserInstances by ASCII note keyword: %v", err)
	}
	if total != 1 || len(listByNote) != 1 || listByNote[0].ID != inst1.ID || listByNote[0].UserNote != preservedNote {
		t.Fatalf("ListUserInstances ASCII keyword mismatch: total=%d items=%+v", total, listByNote)
	}

	listByCJKNote, totalCJK, err := svc.ListUserInstances(501, staticipcontract.InstanceListFilter{Keyword: "主力节点"})
	if err != nil {
		t.Fatalf("ListUserInstances by CJK note keyword: %v", err)
	}
	if totalCJK != 1 || len(listByCJKNote) != 1 || listByCJKNote[0].ID != inst1.ID {
		t.Fatalf("ListUserInstances CJK keyword mismatch: total=%d items=%+v", totalCJK, listByCJKNote)
	}

	syncedView, err := svc.SyncUserInstance(context.Background(), 501, inst1.ID)
	if err != nil {
		t.Fatalf("SyncUserInstance failed: %v", err)
	}
	if syncedView.UserNote != preservedNote || syncedView.Host != "synced-host.example" {
		t.Fatalf("SyncUserInstance clobbered note or skipped sync: %+v", syncedView)
	}
	reloadedAfterSync, err := store.GetByID(inst1.ID)
	if err != nil || reloadedAfterSync == nil || reloadedAfterSync.UserNote != preservedNote {
		t.Fatalf("DB user_note clobbered after sync: %+v err=%v", reloadedAfterSync, err)
	}

	upsertCopy := *reloadedAfterSync
	upsertCopy.UserNote = ""
	upsertCopy.Host = "upserted-host.example"
	if err := store.UpsertBatch([]*staticipdomain.Instance{&upsertCopy}); err != nil {
		t.Fatalf("UpsertBatch existing instance failed: %v", err)
	}
	reloadedAfterUpsert, err := store.GetByID(inst1.ID)
	if err != nil || reloadedAfterUpsert == nil || reloadedAfterUpsert.UserNote != preservedNote || reloadedAfterUpsert.Host != "upserted-host.example" {
		t.Fatalf("UpsertBatch clobbered user_note: %+v err=%v", reloadedAfterUpsert, err)
	}

	renewOp := &staticipdomain.Operation{
		UserID:            501,
		LocalOrderID:      5301,
		LocalOrderNo:      "DJ-NOTE-REN-1",
		ConnectionID:      conn.ID,
		ActionType:        constants.ProcurementActionRenew,
		DurationDays:      30,
		TargetInstanceIDs: staticipdomain.UintSlice{inst1.ID},
		Status:            constants.StaticIPOperationStatusPending,
	}
	if err := db.Create(renewOp).Error; err != nil {
		t.Fatalf("create renew operation: %v", err)
	}
	if _, err := store.ApplyRenewFulfillment(staticipcontract.ApplyRenewFulfillmentCommand{
		OperationID:        renewOp.ID,
		LocalOrderID:       renewOp.LocalOrderID,
		ProcurementOrderID: 5401,
		CompletedAt:        now,
		Updates: []staticipcontract.RenewInstanceUpdate{
			{
				InstanceID: inst1.ID,
				ExpireAt:   newExpireAt,
				Host:       "renewed-host.example",
			},
		},
	}); err != nil {
		t.Fatalf("ApplyRenewFulfillment failed: %v", err)
	}
	reloadedAfterRenew, err := store.GetByID(inst1.ID)
	if err != nil || reloadedAfterRenew == nil || reloadedAfterRenew.UserNote != preservedNote || reloadedAfterRenew.Host != "renewed-host.example" {
		t.Fatalf("ApplyRenewFulfillment clobbered user_note: %+v err=%v", reloadedAfterRenew, err)
	}

	code, clearedView, body := doPatchNote(inst1.ID, "501", "   ")
	if code != 0 || clearedView.UserNote != "" {
		t.Fatalf("PATCH clear note failed: code=%d body=%s", code, body)
	}
	reloadedAfterClear, err := store.GetByID(inst1.ID)
	if err != nil || reloadedAfterClear == nil || reloadedAfterClear.UserNote != "" {
		t.Fatalf("DB user_note not cleared: %+v err=%v", reloadedAfterClear, err)
	}
}

func TestAdminStaticIPFiltersUserEmailEnrichmentAndQueryBudget(t *testing.T) {
	db, sqlCounter := setupStaticIPTestDB(t)
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")

	conn := seedConnection(t, db, "ipdeep-admin-filter", constants.ConnectionProtocolIPDeep, 7.2, 10, "none", true)
	prod, sku := seedProductAndSKU(t, db, "admin-filter-ip", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	gw := &fakeProviderGateway{
		connections: map[uint]*staticipcontract.ConnectionSummary{
			conn.ID: {
				ID:                 conn.ID,
				Name:               conn.Name,
				Protocol:           conn.Protocol,
				Status:             constants.ConnectionStatusActive,
				ExchangeRate:       conn.ExchangeRate,
				PriceMarkupPercent: conn.PriceMarkupPercent,
				AllowNewPurchase:   true,
				AllowRenew:         true,
			},
		},
	}
	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  gw,
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
	})

	deletedAt := time.Now().UTC().Add(-time.Hour)
	userAlice := &userdomain.User{
		Email:        "Alice.Proxy@Example.COM",
		PasswordHash: "hash",
		DisplayName:  "Alice Ops",
		Status:       "active",
	}
	userBob := &userdomain.User{
		Email:        "bob.buyer@example.org",
		PasswordHash: "hash",
		DisplayName:  "Bob Buyer",
		Status:       "active",
	}
	userDeleted := &userdomain.User{
		Email:        "ghost.deleted@example.com",
		PasswordHash: "hash",
		DisplayName:  "Deleted User",
		Status:       "active",
		DeletedAt:    &deletedAt,
	}
	for _, u := range []*userdomain.User{userAlice, userBob, userDeleted} {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("create user %s: %v", u.Email, err)
		}
	}

	instAliceUS := &staticipdomain.Instance{
		UserID:             userAlice.ID,
		OrderID:            7101,
		OrderNo:            "DJ-AF-001",
		ProcurementOrderID: 8101,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		UpstreamOrderNo:    "IPD-UP-ALPHA-01",
		ExternalInstanceID: "ext-af-1",
		CountryCode:        "US",
		CountryName:        "United States",
		Host:               "us1.example.net",
		ExitIP:             "198.51.100.11",
		Port:               "1080",
		Status:             constants.StaticIPStatusActive,
	}
	instBobJP := &staticipdomain.Instance{
		UserID:             userBob.ID,
		OrderID:            7102,
		OrderNo:            "DJ-AF-002",
		ProcurementOrderID: 8102,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		UpstreamOrderNo:    "IPD-UP-BETA-02",
		ExternalInstanceID: "ext-af-2",
		CountryCode:        "jp",
		CountryName:        "Japan",
		Host:               "jp1.example.net",
		ExitIP:             "198.51.100.12",
		Port:               "1080",
		Status:             constants.StaticIPStatusActive,
	}
	instDeletedSG := &staticipdomain.Instance{
		UserID:             userDeleted.ID,
		OrderID:            7103,
		OrderNo:            "DJ-AF-003",
		ProcurementOrderID: 8103,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		UpstreamOrderNo:    "IPD-UP-GAMMA-03",
		ExternalInstanceID: "ext-af-3",
		CountryCode:        "SG",
		CountryName:        "Singapore",
		Host:               "sg1.example.net",
		ExitIP:             "198.51.100.13",
		Port:               "1080",
		Status:             constants.StaticIPStatusActive,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{instAliceUS, instBobJP, instDeletedSG}); err != nil {
		t.Fatalf("seed instances: %v", err)
	}

	byEmail, total, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{UserEmail: "alice.proxy"})
	if err != nil {
		t.Fatalf("ListAdminInstances by user_email: %v", err)
	}
	if total != 1 || len(byEmail) != 1 || byEmail[0].ID != instAliceUS.ID ||
		byEmail[0].UserEmail != userAlice.Email || byEmail[0].UserDisplayName != userAlice.DisplayName {
		t.Fatalf("unexpected user_email filter result: total=%d items=%+v", total, byEmail)
	}

	byUpstreamOrder, total, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{UpstreamOrderNo: "beta-02"})
	if err != nil {
		t.Fatalf("ListAdminInstances by upstream_order_no: %v", err)
	}
	if total != 1 || len(byUpstreamOrder) != 1 || byUpstreamOrder[0].ID != instBobJP.ID {
		t.Fatalf("unexpected upstream_order_no filter result: total=%d items=%+v", total, byUpstreamOrder)
	}

	byCountry, total, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{CountryCode: "JP"})
	if err != nil {
		t.Fatalf("ListAdminInstances by country_code: %v", err)
	}
	if total != 1 || len(byCountry) != 1 || byCountry[0].ID != instBobJP.ID {
		t.Fatalf("unexpected country_code filter result: total=%d items=%+v", total, byCountry)
	}

	byProcurement, total, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{ProcurementOrderID: 8101})
	if err != nil {
		t.Fatalf("ListAdminInstances by procurement_order_id: %v", err)
	}
	if total != 1 || len(byProcurement) != 1 || byProcurement[0].ID != instAliceUS.ID {
		t.Fatalf("unexpected procurement_order_id filter result: total=%d items=%+v", total, byProcurement)
	}

	byKeywordUpstream, total, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{Keyword: "alpha-01"})
	if err != nil {
		t.Fatalf("ListAdminInstances keyword upstream_order_no: %v", err)
	}
	if total != 1 || len(byKeywordUpstream) != 1 || byKeywordUpstream[0].ID != instAliceUS.ID {
		t.Fatalf("unexpected keyword upstream_order_no result: total=%d items=%+v", total, byKeywordUpstream)
	}

	byKeywordCountry, total, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{Keyword: "sg"})
	if err != nil {
		t.Fatalf("ListAdminInstances keyword country_code: %v", err)
	}
	if total != 1 || len(byKeywordCountry) != 1 || byKeywordCountry[0].ID != instDeletedSG.ID {
		t.Fatalf("unexpected keyword country_code result: total=%d items=%+v", total, byKeywordCountry)
	}

	combined, total, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{
		UserEmail:          "EXAMPLE.COM",
		UpstreamOrderNo:    "alpha",
		CountryCode:        "us",
		ProcurementOrderID: 8101,
	})
	if err != nil {
		t.Fatalf("ListAdminInstances combined filters: %v", err)
	}
	if total != 1 || len(combined) != 1 || combined[0].ID != instAliceUS.ID {
		t.Fatalf("unexpected combined filter result: total=%d items=%+v", total, combined)
	}

	deletedByEmail, total, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{UserEmail: "ghost.deleted"})
	if err != nil {
		t.Fatalf("ListAdminInstances soft-deleted user_email: %v", err)
	}
	if total != 0 || len(deletedByEmail) != 0 {
		t.Fatalf("soft-deleted user must not match user_email filter: total=%d items=%+v", total, deletedByEmail)
	}

	unfiltered, total, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("ListAdminInstances unfiltered: %v", err)
	}
	if total != 3 || len(unfiltered) != 3 {
		t.Fatalf("expected all 3 instances in unfiltered list, got total=%d len=%d", total, len(unfiltered))
	}
	var foundDeletedInst bool
	for _, item := range unfiltered {
		if item.ID == instDeletedSG.ID {
			foundDeletedInst = true
			if item.UserEmail != "" || item.UserDisplayName != "" {
				t.Fatalf("soft-deleted user email/display_name should remain empty, got %+v", item)
			}
		}
	}
	if !foundDeletedInst {
		t.Fatalf("existing instance of soft-deleted user missing from unfiltered list")
	}

	detailAlice, err := svc.GetAdminInstance(instAliceUS.ID)
	if err != nil {
		t.Fatalf("GetAdminInstance: %v", err)
	}
	if detailAlice.UserEmail != userAlice.Email || detailAlice.UserDisplayName != userAlice.DisplayName {
		t.Fatalf("GetAdminInstance missing user enrichment: %+v", detailAlice)
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	adminGroup := r.Group("/api/v1/admin")
	staticiphttp.RegisterAdminRoutes(adminGroup, staticiphttp.NewAdminHandler(svc))

	doAdminGet := func(target string) (int, int, json.RawMessage, string) {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var env struct {
			StatusCode int             `json:"status_code"`
			Data       json.RawMessage `json:"data"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &env)
		return w.Code, env.StatusCode, env.Data, w.Body.String()
	}

	httpStatus, appCode, rawData, body := doAdminGet("/api/v1/admin/static-ips?user_email=alice.proxy&upstream_order_no=ALPHA&country_code=us&procurement_order_id=8101")
	if httpStatus != http.StatusOK || appCode != 0 {
		t.Fatalf("GET /api/v1/admin/static-ips combined failed: http=%d code=%d body=%s", httpStatus, appCode, body)
	}
	var httpList []staticipdomain.AdminInstanceView
	if err := json.Unmarshal(rawData, &httpList); err != nil {
		t.Fatalf("unmarshal http list: %v body=%s", err, body)
	}
	if len(httpList) != 1 || httpList[0].ID != instAliceUS.ID ||
		httpList[0].UserEmail != userAlice.Email || httpList[0].UserDisplayName != userAlice.DisplayName {
		t.Fatalf("unexpected http list response: %+v", httpList)
	}

	_, appCode, rawDetail, body := doAdminGet(fmt.Sprintf("/api/v1/admin/static-ips/%d", instBobJP.ID))
	if appCode != 0 {
		t.Fatalf("GET /api/v1/admin/static-ips/:id failed: code=%d body=%s", appCode, body)
	}
	var httpDetail staticipdomain.AdminInstanceView
	if err := json.Unmarshal(rawDetail, &httpDetail); err != nil {
		t.Fatalf("unmarshal http detail: %v body=%s", err, body)
	}
	if httpDetail.UserEmail != userBob.Email || httpDetail.UserDisplayName != userBob.DisplayName {
		t.Fatalf("unexpected http detail user enrichment: %+v", httpDetail)
	}

	_, badCode, _, badBody := doAdminGet("/api/v1/admin/static-ips?procurement_order_id=not-a-number")
	if badCode != 400 {
		t.Fatalf("expected status_code=400 for invalid procurement_order_id, got %d body=%s", badCode, badBody)
	}
	_, zeroCode, _, zeroBody := doAdminGet("/api/v1/admin/static-ips?procurement_order_id=0")
	if zeroCode != 400 {
		t.Fatalf("expected status_code=400 for zero procurement_order_id, got %d body=%s", zeroCode, zeroBody)
	}

	batchUsers := make([]*userdomain.User, 0, 20)
	for i := 0; i < 20; i++ {
		u := &userdomain.User{
			Email:        fmt.Sprintf("batch-user-%02d@example.com", i),
			PasswordHash: "hash",
			DisplayName:  fmt.Sprintf("Batch User %02d", i),
			Status:       "active",
		}
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("create batch user %d: %v", i, err)
		}
		batchUsers = append(batchUsers, u)
	}
	batchInstances := make([]*staticipdomain.Instance, 0, 50)
	for i := 0; i < 50; i++ {
		owner := batchUsers[i%len(batchUsers)]
		batchInstances = append(batchInstances, &staticipdomain.Instance{
			UserID:             owner.ID,
			OrderID:            uint(9000 + i),
			OrderNo:            fmt.Sprintf("DJ-BATCH-%03d", i),
			ProcurementOrderID: uint(9500 + i),
			ConnectionID:       conn.ID,
			ProviderProtocol:   constants.ConnectionProtocolIPDeep,
			LocalProductID:     prod.ID,
			LocalSKUID:         sku.ID,
			UpstreamOrderNo:    fmt.Sprintf("UP-BATCH-%03d", i),
			ExternalInstanceID: fmt.Sprintf("ext-batch-%03d", i),
			CountryCode:        "DE",
			CountryName:        "Germany",
			Host:               fmt.Sprintf("de-%03d.example.net", i),
			ExitIP:             fmt.Sprintf("203.0.113.%d", i+1),
			Port:               "1080",
			Status:             constants.StaticIPStatusActive,
		})
	}
	if err := store.UpsertBatch(batchInstances); err != nil {
		t.Fatalf("seed 50 batch instances: %v", err)
	}

	sqlCounter.Reset()
	batchViews, batchTotal, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{
		CountryCode: "DE",
		Page:        1,
		PageSize:    50,
	})
	if err != nil {
		t.Fatalf("ListAdminInstances 50-row batch: %v", err)
	}
	batchSQLCount := sqlCounter.Count()
	t.Logf("ListAdminInstances 50 instances / 20 distinct users executed %d SQL queries: %v", batchSQLCount, sqlCounter.SQLs())
	if batchTotal != 50 || len(batchViews) != 50 {
		t.Fatalf("expected 50 batch views, got total=%d len=%d", batchTotal, len(batchViews))
	}
	if batchSQLCount > 6 {
		t.Fatalf("N+1 detected on 50-instance admin list: executed %d SQL queries (want <= 6): %v", batchSQLCount, sqlCounter.SQLs())
	}
	expectedEmailByUserID := make(map[uint]string, len(batchUsers))
	expectedNameByUserID := make(map[uint]string, len(batchUsers))
	for _, u := range batchUsers {
		expectedEmailByUserID[u.ID] = u.Email
		expectedNameByUserID[u.ID] = u.DisplayName
	}
	for _, v := range batchViews {
		if v.UserEmail != expectedEmailByUserID[v.UserID] || v.UserDisplayName != expectedNameByUserID[v.UserID] {
			t.Fatalf("batch enrichment mismatch on instance %d (user %d): got email=%q name=%q", v.ID, v.UserID, v.UserEmail, v.UserDisplayName)
		}
	}
}

func TestUserInstanceViewPendingOperationIDAndAdminOperationFilters(t *testing.T) {
	db, _ := setupStaticIPTestDB(t)
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")
	conn := seedConnection(t, db, "ipdeep-op-filter", constants.ConnectionProtocolIPDeep, 7.2, 10, "none", true)
	prod, sku := seedProductAndSKU(t, db, "op-filter-ip", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	gw := &fakeProviderGateway{
		connections: map[uint]*staticipcontract.ConnectionSummary{
			conn.ID: {
				ID:               conn.ID,
				Name:             conn.Name,
				Protocol:         conn.Protocol,
				Status:           constants.ConnectionStatusActive,
				AllowNewPurchase: true,
				AllowRenew:       true,
			},
		},
	}
	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  gw,
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
	})

	inst1 := &staticipdomain.Instance{
		UserID:             601,
		OrderID:            6101,
		OrderNo:            "DJ-OP-BUY-01",
		ProcurementOrderID: 6201,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		ExternalInstanceID: "ext-op-1",
		Host:               "op1.example.net",
		ExitIP:             "198.51.100.211",
		Port:               "1080",
		Status:             constants.StaticIPStatusActive,
		PendingOperationID: 77,
	}
	inst2 := &staticipdomain.Instance{
		UserID:             601,
		OrderID:            6102,
		OrderNo:            "DJ-OP-BUY-02",
		ProcurementOrderID: 6202,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		ExternalInstanceID: "ext-op-2",
		Host:               "op2.example.net",
		ExitIP:             "198.51.100.212",
		Port:               "1080",
		Status:             constants.StaticIPStatusActive,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst1, inst2}); err != nil {
		t.Fatalf("seed instances: %v", err)
	}
	if err := db.Model(&staticipdomain.Instance{}).Where("id = ?", inst1.ID).Update("pending_operation_id", 77).Error; err != nil {
		t.Fatalf("set pending_operation_id: %v", err)
	}

	userList, total, err := svc.ListUserInstances(601, staticipcontract.InstanceListFilter{Page: 1, PageSize: 20})
	if err != nil || total != 2 {
		t.Fatalf("ListUserInstances failed: total=%d err=%v", total, err)
	}
	var seenPending uint
	for _, v := range userList {
		if v.ID == inst1.ID {
			seenPending = v.PendingOperationID
		}
	}
	if seenPending != 77 {
		t.Fatalf("ListUserInstances PendingOperationID=%d, want 77", seenPending)
	}
	userDetail, err := svc.GetUserInstance(601, inst1.ID)
	if err != nil || userDetail == nil || userDetail.PendingOperationID != 77 {
		t.Fatalf("GetUserInstance PendingOperationID=%+v err=%v", userDetail, err)
	}

	rawJSON, err := json.Marshal(userDetail)
	if err != nil || !strings.Contains(string(rawJSON), `"pending_operation_id":77`) {
		t.Fatalf("UserInstanceView JSON missing pending_operation_id: %s err=%v", string(rawJSON), err)
	}

	renewOp := &staticipdomain.Operation{
		UserID:             601,
		LocalOrderID:       6301,
		LocalOrderNo:       "DJ-OP-RENEW-BATCH",
		ProcurementOrderID: 6401,
		ConnectionID:       conn.ID,
		ActionType:         constants.ProcurementActionRenew,
		DurationDays:       30,
		TargetInstanceIDs:  staticipdomain.UintSlice{inst1.ID, inst2.ID},
		Status:             constants.StaticIPOperationStatusCompleted,
	}
	bwOp := &staticipdomain.Operation{
		UserID:             601,
		LocalOrderID:       6302,
		LocalOrderNo:       "DJ-OP-BW-01",
		ProcurementOrderID: 6402,
		ConnectionID:       conn.ID,
		ActionType:         constants.ProcurementActionChangeBandwidth,
		TargetInstanceIDs:  staticipdomain.UintSlice{inst1.ID},
		Status:             constants.StaticIPOperationStatusCompleted,
	}
	for _, op := range []*staticipdomain.Operation{renewOp, bwOp} {
		if err := db.Create(op).Error; err != nil {
			t.Fatalf("create operation %s: %v", op.LocalOrderNo, err)
		}
	}

	byRenewOrder, total, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{OrderNo: "DJ-OP-RENEW-BATCH"})
	if err != nil || total != 2 || len(byRenewOrder) != 2 {
		t.Fatalf("filter by renew order_no want 2 instances, got total=%d len=%d err=%v", total, len(byRenewOrder), err)
	}
	byRenewProc, total, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{ProcurementOrderID: 6401})
	if err != nil || total != 2 || len(byRenewProc) != 2 {
		t.Fatalf("filter by renew procurement_order_id want 2 instances, got total=%d len=%d err=%v", total, len(byRenewProc), err)
	}
	byBwOrder, total, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{OrderNo: "DJ-OP-BW-01"})
	if err != nil || total != 1 || len(byBwOrder) != 1 || byBwOrder[0].ID != inst1.ID {
		t.Fatalf("filter by change_bandwidth order_no want inst1, got total=%d items=%+v err=%v", total, byBwOrder, err)
	}
	byBwProc, total, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{ProcurementOrderID: 6402})
	if err != nil || total != 1 || len(byBwProc) != 1 || byBwProc[0].ID != inst1.ID {
		t.Fatalf("filter by change_bandwidth procurement_order_id want inst1, got total=%d items=%+v err=%v", total, byBwProc, err)
	}
	byBuyOrder, total, err := svc.ListAdminInstances(staticipcontract.InstanceListFilter{OrderNo: "DJ-OP-BUY-01"})
	if err != nil || total != 1 || len(byBuyOrder) != 1 || byBuyOrder[0].ID != inst1.ID {
		t.Fatalf("filter by initial buy order_no want inst1, got total=%d items=%+v err=%v", total, byBuyOrder, err)
	}
}

func TestManualRenewPlanOptionListAndCapabilities(t *testing.T) {
	list := staticipdomain.ManualRenewPlanOptionList{
		{
			ID:           1,
			Name:         "30天",
			DurationDays: 30,
			PriceAmount:  money.FromDecimal(decimal.RequireFromString("25.50")),
			Currency:     "CNY",
			IsActive:     true,
			SortOrder:    1,
		},
	}

	raw, err := list.Value()
	if err != nil {
		t.Fatalf("Value() failed: %v", err)
	}

	var fromString staticipdomain.ManualRenewPlanOptionList
	if err := fromString.Scan(raw); err != nil {
		t.Fatalf("Scan(string) failed: %v", err)
	}
	if len(fromString) != 1 || fromString[0].DurationDays != 30 || fromString[0].PriceAmount.String() != "25.50" {
		t.Fatalf("unexpected decoded list from string: %#v", fromString)
	}

	var fromBytes staticipdomain.ManualRenewPlanOptionList
	if err := fromBytes.Scan([]byte(raw.(string))); err != nil {
		t.Fatalf("Scan([]byte) failed: %v", err)
	}
	if len(fromBytes) != 1 || fromBytes[0].Currency != "CNY" {
		t.Fatalf("unexpected decoded list from bytes: %#v", fromBytes)
	}

	var invalid staticipdomain.ManualRenewPlanOptionList
	if err := invalid.Scan(12345); err == nil {
		t.Fatal("expected error scanning unsupported int type")
	}

	caps := staticipdomain.ManualCapabilities(12)
	if !caps.SupportsRenew || caps.SupportsExpiredRenew || caps.SupportsCatalogSync || caps.SupportsChangePassword || caps.SupportsChangeBandwidth {
		t.Fatalf("unexpected manual capabilities: %#v", caps)
	}
	if caps.RenewCutoffMinutes != 720 {
		t.Fatalf("RenewCutoffMinutes want 720 got %d", caps.RenewCutoffMinutes)
	}
	if zero := staticipdomain.ManualCapabilities(-3); zero.RenewCutoffMinutes != 0 {
		t.Fatalf("negative cutoff hours should clamp to 0 minutes, got %d", zero.RenewCutoffMinutes)
	}
	if (staticipdomain.Instance{SourceType: ""}).EffectiveSourceType() != constants.StaticIPSourceUpstream {
		t.Fatal("empty source_type must resolve to upstream")
	}
	if !(staticipdomain.Instance{SourceType: constants.StaticIPSourceManual}).IsManual() {
		t.Fatal("manual source_type must report IsManual() == true")
	}
}

type mutableManualConfig struct {
	hours atomic.Int32
}

func (m *mutableManualConfig) GetManualRenewCutoffHours() int {
	return int(m.hours.Load())
}

type recordingExpiryNotifier struct {
	messages []staticipcontract.ExpiryReminderMessage
}

func (r *recordingExpiryNotifier) NotifyExpiringBatch(_ context.Context, messages []staticipcontract.ExpiryReminderMessage) (int, error) {
	r.messages = append(r.messages, messages...)
	return len(messages), nil
}

func TestManualStaticIPTemplatesInventoryAssignReclaimAndDynamicCutoff(t *testing.T) {
	db, sqlCounter := setupStaticIPTestDB(t)
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")

	member := &userdomain.User{
		Email:       "manual-member@example.com",
		DisplayName: "Manual Member",
		Status:      constants.UserStatusActive,
	}
	if err := db.Create(member).Error; err != nil {
		t.Fatalf("seed member: %v", err)
	}

	cfg := &mutableManualConfig{}
	cfg.hours.Store(12)
	notifier := &recordingExpiryNotifier{}
	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  &fakeProviderGateway{},
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
		ManualConfig:     cfg,
		ManualTemplates:  store,
		ManualInstances:  store,
		Operations:       store,
		ExpiryNotifier:   notifier,
	})

	tpl, err := svc.CreateManualTemplate(staticipcontract.SaveManualTemplateInput{
		Name:     "美国家宽月付模板",
		Currency: "CNY",
		Plans: []staticipcontract.ManualTemplatePlanInput{
			{Name: "30天", DurationDays: 30, PriceAmount: decimal.RequireFromString("25.00"), SortOrder: 1},
			{Name: "90天", DurationDays: 90, PriceAmount: decimal.RequireFromString("68.00"), SortOrder: 2},
		},
	})
	if err != nil {
		t.Fatalf("CreateManualTemplate: %v", err)
	}
	if len(tpl.Plans) != 2 || !tpl.IsActive {
		t.Fatalf("unexpected template created: %+v", tpl)
	}

	expireFuture := time.Now().UTC().Add(30 * 24 * time.Hour)
	created, err := svc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:             "US1.Example.COM",
		Port:             "1080",
		Username:         "user1",
		Password:         "pass1",
		Protocol:         "socks5",
		CountryCode:      "us",
		CountryName:      "United States",
		ExpireAt:         expireFuture,
		ManualTemplateID: tpl.ID,
		AllowRenew:       true,
		AdminNote:        "internal rack A",
	})
	if err != nil {
		t.Fatalf("CreateManualInstance: %v", err)
	}
	if created.Status != constants.StaticIPStatusInStock || created.SourceType != constants.StaticIPSourceManual || created.Host != "us1.example.com" {
		t.Fatalf("unexpected created manual instance: %+v", created)
	}

	if _, err := svc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:     "us1.example.com",
		Port:     "1080",
		Username: "user1",
		Password: "other",
		Protocol: "socks5",
		ExpireAt: expireFuture,
	}); !errors.Is(err, staticipcontract.ErrManualInstanceDuplicate) {
		t.Fatalf("duplicate manual credential want ErrManualInstanceDuplicate, got %v", err)
	}

	if err := svc.DeleteManualTemplate(tpl.ID); !errors.Is(err, staticipcontract.ErrManualTemplateInUse) {
		t.Fatalf("delete referenced template want ErrManualTemplateInUse, got %v", err)
	}

	rawBatch := strings.Join([]string{
		"",
		"10.0.0.1:1080:u1:p1",
		"10.0.0.2:1080",
		"10.0.0.1:1080:u1:p2",
		"us1.example.com:1080:user1:p3",
		"badline-no-port",
		"10.0.0.3:99999:u:p",
	}, "\n")
	preview, err := svc.BatchImportManualInstances(staticipcontract.BatchImportManualInstancesInput{
		Protocol:         "socks5",
		ExpireAt:         expireFuture,
		ManualTemplateID: tpl.ID,
		AllowRenew:       true,
		RawLines:         rawBatch,
		PreviewOnly:      true,
	})
	if err != nil {
		t.Fatalf("BatchImport preview: %v", err)
	}
	if preview.TotalLines != 6 || preview.ValidCount != 2 || preview.CreatedCount != 0 || preview.DuplicateCount != 2 || preview.InvalidCount != 2 {
		t.Fatalf("unexpected preview summary: %+v", preview)
	}
	validItems := 0
	for _, item := range preview.Items {
		if item.Status == "valid" {
			validItems++
		}
	}
	if validItems != 2 {
		t.Fatalf("preview valid line status count want 2, got %d items=%+v", validItems, preview.Items)
	}

	imported, err := svc.BatchImportManualInstances(staticipcontract.BatchImportManualInstancesInput{
		Protocol:         "socks5",
		ExpireAt:         expireFuture,
		ManualTemplateID: tpl.ID,
		AllowRenew:       true,
		RawLines:         rawBatch,
		PreviewOnly:      false,
	})
	if err != nil {
		t.Fatalf("BatchImport commit: %v", err)
	}
	if imported.CreatedCount != 2 || imported.DuplicateCount != 2 || imported.InvalidCount != 2 {
		t.Fatalf("unexpected commit summary: %+v", imported)
	}

	assigned, err := svc.AssignManualInstances(staticipcontract.AssignManualInstancesInput{
		InstanceIDs: []uint{created.ID},
		UserID:      member.ID,
	})
	if err != nil {
		t.Fatalf("AssignManualInstances: %v", err)
	}
	if len(assigned) != 1 || assigned[0].Status != constants.StaticIPStatusActive || assigned[0].UserID != member.ID {
		t.Fatalf("unexpected assigned view: %+v", assigned)
	}

	sqlCounter.Reset()
	userViews, total, err := svc.ListUserInstances(member.ID, staticipcontract.InstanceListFilter{Page: 1, PageSize: 20})
	if err != nil || total != 1 || len(userViews) != 1 {
		t.Fatalf("ListUserInstances: total=%d len=%d err=%v", total, len(userViews), err)
	}
	queriesFor1 := sqlCounter.Count()
	v := userViews[0]
	if v.SourceType != constants.StaticIPSourceManual || !v.CanRenew || len(v.RenewPlans) != 2 {
		t.Fatalf("unexpected user manual instance view: %+v", v)
	}
	if v.Capabilities.SupportsCatalogSync || v.Capabilities.SupportsChangePassword || v.Capabilities.SupportsChangeBandwidth || !v.Capabilities.SupportsRenew {
		t.Fatalf("unexpected manual capabilities in user view: %+v", v.Capabilities)
	}
	if v.Capabilities.RenewCutoffMinutes != 720 || v.RenewCutoffAt == nil {
		t.Fatalf("expected 12h cutoff in user view, got caps=%+v cutoff=%v", v.Capabilities, v.RenewCutoffAt)
	}
	cutoff12 := *v.RenewCutoffAt

	cfg.hours.Store(6)
	userViews6, _, err := svc.ListUserInstances(member.ID, staticipcontract.InstanceListFilter{Page: 1, PageSize: 20})
	if err != nil || len(userViews6) != 1 {
		t.Fatalf("ListUserInstances after cutoff update: %v", err)
	}
	if userViews6[0].Capabilities.RenewCutoffMinutes != 360 || userViews6[0].RenewCutoffAt == nil || !userViews6[0].RenewCutoffAt.Equal(cutoff12.Add(6*time.Hour)) {
		t.Fatalf("dynamic cutoff did not update: got=%+v cutoff=%v want=%v", userViews6[0].Capabilities, userViews6[0].RenewCutoffAt, cutoff12.Add(6*time.Hour))
	}

	if _, err := svc.SyncUserInstance(context.Background(), member.ID, created.ID); !errors.Is(err, staticipcontract.ErrConnectionUnsupported) {
		t.Fatalf("sync manual instance want ErrConnectionUnsupported, got %v", err)
	}
	if _, err := svc.ResetUserInstancePassword(context.Background(), member.ID, created.ID); !errors.Is(err, staticipcontract.ErrPasswordResetUnsupported) {
		t.Fatalf("reset manual password want ErrPasswordResetUnsupported, got %v", err)
	}

	if err := db.Model(&staticipdomain.Instance{}).Where("id = ?", created.ID).Update("pending_operation_id", 77).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ReclaimManualInstance(created.ID); !errors.Is(err, staticipcontract.ErrInstanceOperationPending) {
		t.Fatalf("reclaim with pending op want ErrInstanceOperationPending, got %v", err)
	}
	if _, err := svc.AdminReleaseInstance(created.ID, "test"); !errors.Is(err, staticipcontract.ErrInstanceOperationPending) {
		t.Fatalf("release manual with pending op want ErrInstanceOperationPending, got %v", err)
	}
	if err := db.Model(&staticipdomain.Instance{}).Where("id = ?", created.ID).Update("pending_operation_id", 0).Error; err != nil {
		t.Fatal(err)
	}

	reclaimed, err := svc.ReclaimManualInstance(created.ID)
	if err != nil {
		t.Fatalf("ReclaimManualInstance: %v", err)
	}
	if reclaimed.Status != constants.StaticIPStatusInStock || reclaimed.UserID != 0 {
		t.Fatalf("reclaimed instance want in_stock/user=0, got %+v", reclaimed)
	}

	now := time.Now().UTC()
	expiredStock, err := svc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:     "expired-stock.example.com",
		Port:     "1080",
		Protocol: "socks5",
		ExpireAt: now.Add(-2 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create expired stock: %v", err)
	}
	if err := db.Model(&staticipdomain.Instance{}).Where("id = ?", expiredStock.ID).Update("status", constants.StaticIPStatusInStock).Error; err != nil {
		t.Fatal(err)
	}
	nearExpireStock, err := svc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:     "near-stock.example.com",
		Port:     "1080",
		Protocol: "socks5",
		ExpireAt: now.Add(48 * time.Hour),
	})
	if err != nil {
		t.Fatalf("create near-expire stock: %v", err)
	}
	nearExpireAssigned, err := svc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:             "near-assigned.example.com",
		Port:             "1080",
		Protocol:         "socks5",
		ExpireAt:         now.Add(48 * time.Hour),
		ManualTemplateID: tpl.ID,
		AllowRenew:       true,
		UserID:           member.ID,
	})
	if err != nil {
		t.Fatalf("create near-expire assigned: %v", err)
	}

	scanRes, err := svc.ScanExpiringInstances(context.Background(), now)
	if err != nil {
		t.Fatalf("ScanExpiringInstances: %v", err)
	}
	if scanRes.MarkedExpiredCount != 1 {
		t.Fatalf("MarkedExpiredCount want 1 got %d", scanRes.MarkedExpiredCount)
	}
	gotExpiredStock, _ := store.GetByID(expiredStock.ID)
	gotNearStock, _ := store.GetByID(nearExpireStock.ID)
	if gotExpiredStock.Status != constants.StaticIPStatusExpired {
		t.Fatalf("expired in_stock want expired got %s", gotExpiredStock.Status)
	}
	if gotNearStock.Status != constants.StaticIPStatusInStock {
		t.Fatalf("unexpired in_stock must stay in_stock, got %s", gotNearStock.Status)
	}
	if len(notifier.messages) != 1 || notifier.messages[0].InstanceID != nearExpireAssigned.ID || notifier.messages[0].RenewCutoffMinutes != 360 || notifier.messages[0].RenewCutoffAt == nil {
		t.Fatalf("unexpected expiry reminder messages: %+v", notifier.messages)
	}

	for i := 0; i < 15; i++ {
		if _, err := svc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
			Host:             fmt.Sprintf("scale-%d.example.com", i),
			Port:             "1080",
			Protocol:         "socks5",
			ExpireAt:         expireFuture,
			ManualTemplateID: tpl.ID,
			AllowRenew:       true,
			UserID:           member.ID,
		}); err != nil {
			t.Fatalf("seed scale instance %d: %v", i, err)
		}
	}
	sqlCounter.Reset()
	scaleViews, scaleTotal, err := svc.ListUserInstances(member.ID, staticipcontract.InstanceListFilter{Page: 1, PageSize: 20})
	if err != nil || scaleTotal < 16 || len(scaleViews) < 16 {
		t.Fatalf("scale ListUserInstances: total=%d len=%d err=%v", scaleTotal, len(scaleViews), err)
	}
	queriesFor16 := sqlCounter.Count()
	if queriesFor16 > queriesFor1+2 {
		t.Fatalf("ListUserInstances SQL query count grew with N (1 item=%d, 16 items=%d): %v", queriesFor1, queriesFor16, sqlCounter.SQLs())
	}
}

func TestProxyCheapBatchRenewLimitAtomicCredentialsAndBlindUserView(t *testing.T) {
	db, _ := setupStaticIPTestDB(t)
	store := staticipgormstore.New(db)
	planStore := store.RenewPlans()
	orderStore := ordergormstore.New(db, "test-secret-key")
	orderAdapter := staticiporderadapter.New(store, stubExpireMinutesReader{minutes: 15}, 15, &recordingTimeoutQueue{})
	orderReader := staticiporderreader.New(orderStore)

	conn := &siteconnectiondomain.Connection{
		Name:               "pc-conn-1",
		BaseURL:            "https://api.proxy-cheap.com",
		ApiKey:             "k",
		ApiSecret:          "s",
		Protocol:           constants.ConnectionProtocolProxyCheap,
		Status:             constants.ConnectionStatusActive,
		ExchangeRate:       decimal.NewFromFloat(7.2),
		PriceMarkupPercent: decimal.NewFromInt(20),
		AllowNewPurchase:   true,
		AllowRenew:         true,
	}
	if err := db.Create(conn).Error; err != nil {
		t.Fatalf("create conn: %v", err)
	}
	member := &userdomain.User{Email: "pc-buyer@example.com", PasswordHash: "x", Status: constants.UserStatusActive}
	if err := db.Create(member).Error; err != nil {
		t.Fatalf("create user: %v", err)
	}
	ord := &orderdomain.Order{
		OrderNo:        "ORD-PC-FULFILL-1",
		UserID:         member.ID,
		Status:         constants.OrderStatusPaid,
		Currency:       "CNY",
		OriginalAmount: money.FromDecimal(decimal.NewFromInt(30)),
		TotalAmount:    money.FromDecimal(decimal.NewFromInt(30)),
	}
	if err := db.Create(ord).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}
	ordItem := &orderdomain.OrderItem{
		OrderID:         ord.ID,
		ProductID:       101,
		SKUID:           201,
		TitleJSON:       jsonmap.JSON{"zh-CN": "高速静态住宅"},
		Quantity:        2,
		UnitPrice:       money.FromDecimal(decimal.NewFromInt(15)),
		TotalPrice:      money.FromDecimal(decimal.NewFromInt(30)),
		FulfillmentType: constants.FulfillmentTypeUpstream,
	}
	if err := db.Create(ordItem).Error; err != nil {
		t.Fatalf("create order item: %v", err)
	}

	var rotated atomic.Bool
	gw := &fakeProviderGateway{
		connections: map[uint]*staticipcontract.ConnectionSummary{
			conn.ID: {
				ID: conn.ID, Name: conn.Name, Protocol: conn.Protocol, Status: conn.Status,
				ExchangeRate: conn.ExchangeRate, AllowNewPurchase: true, AllowRenew: true,
			},
		},
		ipByExtID: make(map[string]*upstream.StaticIPItem),
	}
	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       planStore,
		Operations:       store,
		OrderCreator:     orderAdapter,
		Bindings:         store,
		ProviderGateway:  gw,
		OrderReader:      orderReader,
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
	})

	exp := time.Now().UTC().Add(30 * 24 * time.Hour).Truncate(time.Second)
	procOrder := &procurementdomain.Order{
		ID:              501,
		ConnectionID:    conn.ID,
		LocalOrderID:    ord.ID,
		LocalOrderNo:    ord.OrderNo,
		UpstreamOrderNo: "pc-ord-501",
		ActionType:      constants.ProcurementActionPurchase,
		UpstreamSpec: jsonmap.JSON{
			"service_id":     "static-residential-ipv4",
			"plan_id":        "standard",
			"region":         "Arizona",
			"city":           "Mesa",
			"period_months":  1,
			"renew_spec_key": "res_fast:US:MESA:0m",
		},
	}
	delivery := &procurementcontract.Fulfillment{
		Type:   constants.FulfillmentTypeUpstream,
		Status: constants.FulfillmentStatusDelivered,
		DeliveryData: jsonmap.JSON{
			"schema": "static_ip_v1",
			"items": []jsonmap.JSON{
				{
					"external_instance_id": "pc-px-1",
					"proxy_type":           "residential",
					"country_code":         "US",
					"host":                 "203.0.113.10",
					"exit_ip":              "198.51.100.10",
					"port":                 "31112",
					"ports":                map[string]string{"http": "31112", "socks5": "31114"},
					"username":             "user_old_1",
					"password":             "pass_old_1",
					"auth_mode":            "userpass",
					"isp_name":             "AT&T",
					"protocol":             "http",
					"status":               "active",
					"expire_at":            exp.Format(time.RFC3339),
				},
				{
					"external_instance_id": "pc-px-2",
					"proxy_type":           "residential",
					"country_code":         "US",
					"host":                 "203.0.113.11",
					"exit_ip":              "198.51.100.11",
					"port":                 "31112",
					"ports":                map[string]string{"http": "31112", "socks5": "31114"},
					"username":             "user_old_2",
					"password":             "pass_old_2",
					"auth_mode":            "userpass",
					"isp_name":             "Verizon",
					"protocol":             "http",
					"status":               "active",
					"expire_at":            exp.Format(time.RFC3339),
				},
			},
		},
	}
	if err := svc.OnProcurementFulfilled(procOrder, delivery); err != nil {
		t.Fatalf("OnProcurementFulfilled: %v", err)
	}

	views, total, err := svc.ListUserInstances(member.ID, staticipcontract.InstanceListFilter{Page: 1, PageSize: 10})
	if err != nil || total != 2 || len(views) != 2 {
		t.Fatalf("ListUserInstances: total=%d len=%d err=%v", total, len(views), err)
	}
	viewsByExt := make(map[string]staticipdomain.UserInstanceView, len(views))
	for _, v := range views {
		viewsByExt[v.ExternalInstanceID] = v
	}
	v1, ok1 := viewsByExt["pc-px-1"]
	v2, ok2 := viewsByExt["pc-px-2"]
	if !ok1 || !ok2 {
		t.Fatalf("missing expected instances in user views: %+v", views)
	}
	if v1.ProviderProtocol != "" || v2.ProviderProtocol != "" {
		t.Fatalf("UserInstanceView.ProviderProtocol must be empty for blind routing, got %q / %q", v1.ProviderProtocol, v2.ProviderProtocol)
	}
	if v1.Ports == nil || v1.Ports.HTTP != "31112" || v1.Ports.SOCKS5 != "31114" || v1.ISPName != "AT&T" || v1.AuthMode != "userpass" {
		t.Fatalf("unexpected user view ports/isp/auth: %+v", v1)
	}
	if v1.Capabilities.MaxRenewBatchSize != 1 {
		t.Fatalf("expected MaxRenewBatchSize=1, got %d", v1.Capabilities.MaxRenewBatchSize)
	}

	adminView, err := svc.GetAdminInstance(v1.ID)
	if err != nil {
		t.Fatalf("GetAdminInstance: %v", err)
	}
	if adminView.ProviderMeta["service_id"] != "static-residential-ipv4" || adminView.ProviderMeta["plan_id"] != "standard" {
		t.Fatalf("expected upstream internal keys merged into ProviderMeta, got %#v", adminView.ProviderMeta)
	}

	plan := &staticipdomain.RenewPlan{
		ConnectionID:   conn.ID,
		LocalProductID: 101,
		LocalSKUID:     0,
		SpecKey:        "res_fast:US:MESA:0m",
		ProviderPlanID: "months:1",
		Name:           "1 Month",
		DurationDays:   30,
		UpstreamPrice:  money.FromDecimal(decimal.RequireFromString("3.59")),
		PriceAmount:    money.FromDecimal(decimal.RequireFromString("30.00")),
		Currency:       "CNY",
		IsActive:       true,
	}
	if err := db.Create(plan).Error; err != nil {
		t.Fatalf("create renew plan: %v", err)
	}

	if _, err := svc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      member.ID,
		InstanceIDs: []uint{v1.ID, v2.ID},
		RenewPlanID: plan.ID,
	}); !errors.Is(err, staticipcontract.ErrRenewBatchLimitExceeded) {
		t.Fatalf("batch renew 2 proxy-cheap instances must return ErrRenewBatchLimitExceeded, got %v", err)
	}

	inst1, err := store.GetByID(v1.ID)
	if err != nil {
		t.Fatalf("reload inst1: %v", err)
	}
	if err := store.UpdateCredentialsColumn(inst1.ID, "user_rotated_1", "pass_rotated_1", time.Now().UTC()); err != nil {
		t.Fatalf("UpdateCredentialsColumn: %v", err)
	}
	rotated.Store(true)

	gw.ipByExtID["pc-px-1"] = &upstream.StaticIPItem{
		ExternalInstanceID: "pc-px-1",
		Host:               "203.0.113.10",
		ExitIP:             "198.51.100.10",
		Port:               "31112",
		Username:           "user_old_1",
		Password:           "pass_old_1",
		AuthMode:           "userpass",
		Protocol:           "http",
		Status:             constants.StaticIPStatusActive,
		ExpireAt:           &exp,
	}
	staleChanged, err := store.UpdateCredentialsIfUnchanged(inst1.ID, "user_old_1", "pass_old_1", "user_stale", "pass_stale", time.Now().UTC())
	if err != nil || staleChanged {
		t.Fatalf("stale UpdateCredentialsIfUnchanged must not overwrite rotated creds: changed=%v err=%v", staleChanged, err)
	}

	renewOrder, err := svc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      member.ID,
		InstanceIDs: []uint{inst1.ID},
		RenewPlanID: plan.ID,
	})
	if err != nil {
		t.Fatalf("single renew CreateRenewOrder: %v", err)
	}
	newExp := exp.AddDate(0, 1, 0)
	renewProc := &procurementdomain.Order{
		ID:              502,
		ConnectionID:    conn.ID,
		LocalOrderID:    renewOrder.OrderID,
		LocalOrderNo:    renewOrder.OrderNo,
		UpstreamOrderNo: fmt.Sprintf("proxy-renew:pc-px-1:%d", newExp.Unix()),
		ActionType:      constants.ProcurementActionRenew,
	}
	renewFulfillment := &procurementcontract.Fulfillment{
		Type:   constants.FulfillmentTypeUpstream,
		Status: constants.FulfillmentStatusDelivered,
		DeliveryData: jsonmap.JSON{
			"schema": "static_ip_v1",
			"items": []jsonmap.JSON{
				{
					"external_instance_id": "pc-px-1",
					"host":                 "203.0.113.10",
					"port":                 "31112",
					"username":             "user_old_1",
					"password":             "pass_old_1",
					"expire_at":            newExp.Format(time.RFC3339),
				},
			},
		},
	}
	if err := svc.OnProcurementFulfilled(renewProc, renewFulfillment); err != nil {
		t.Fatalf("renew OnProcurementFulfilled: %v", err)
	}

	afterRenew, err := store.GetByID(inst1.ID)
	if err != nil {
		t.Fatalf("reload after renew: %v", err)
	}
	if afterRenew.Username != "user_rotated_1" || afterRenew.Password != "pass_rotated_1" {
		t.Fatalf("ApplyRenewFulfillment must not overwrite credentials: got %s:%s", afterRenew.Username, afterRenew.Password)
	}
	if afterRenew.ExpireAt == nil || !afterRenew.ExpireAt.UTC().Equal(newExp) {
		t.Fatalf("expected renewed expire_at=%s, got %v", newExp, afterRenew.ExpireAt)
	}
	_ = rotated.Load()
}
