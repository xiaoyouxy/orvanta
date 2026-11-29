package staticip_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/crypto"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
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
	staticiporderreader "github.com/dujiao-next/internal/modules/staticip/infrastructure/orderreader"
	staticipprovider "github.com/dujiao-next/internal/modules/staticip/infrastructure/providergateway"
	staticiphttp "github.com/dujiao-next/internal/modules/staticip/transport/http"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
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
	offers      []upstream.StaticProxyOffer
	connections map[uint]*staticipcontract.ConnectionSummary
	packages    []upstream.StaticProxyPackage
	products    []upstream.StaticProxyProduct
	areas       []upstream.StaticProxyAreaNode
	ipByExtID   map[string]*upstream.StaticIPItem
	syncCalls   int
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
	if conn.Protocol != constants.ConnectionProtocolIPDeep {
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

func (f *fakeProviderGateway) GetStaticIP(_ context.Context, connectionID uint, externalInstanceID string) (*upstream.StaticIPItem, error) {
	if _, err := f.EnsureStaticProxyConnection(connectionID); err != nil {
		return nil, err
	}
	f.syncCalls++
	item, ok := f.ipByExtID[externalInstanceID]
	if !ok {
		return nil, staticipcontract.ErrProviderUnavailable
	}
	return item, nil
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
	if queriesAdmin1 != queriesAdmin10 || queriesAdmin10 != 4 {
		t.Fatalf("N+1 detected on ListAdminInstances: 1 instance=%d SQLs, 10 instances=%d SQLs (want constant 4)", queriesAdmin1, queriesAdmin10)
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
