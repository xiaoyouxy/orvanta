package integrationtest

import (
	"context"
	"fmt"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	staticipdomain "github.com/dujiao-next/internal/modules/staticip/domain"
	staticipsupplycontract "github.com/dujiao-next/internal/modules/staticipsupply/contract"
	staticipsupplydomain "github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/shopspring/decimal"
	gormlogger "gorm.io/gorm/logger"
)

type queryCounterLogger struct {
	gormlogger.Interface
	count atomic.Int64
}

func (l *queryCounterLogger) LogMode(level gormlogger.LogLevel) gormlogger.Interface {
	return l
}

func (l *queryCounterLogger) Info(context.Context, string, ...any)  {}
func (l *queryCounterLogger) Warn(context.Context, string, ...any)  {}
func (l *queryCounterLogger) Error(context.Context, string, ...any) {}

func (l *queryCounterLogger) Trace(_ context.Context, _ time.Time, _ func() (string, int64), _ error) {
	l.count.Add(1)
}

func seedCatalog560SKUs(tb testing.TB) (*supplyTestFixture, *queryCounterLogger) {
	tb.Helper()
	f := newSupplyFixture(tb)
	conn1 := f.seedConnection(tb, "ProviderPrimary", constants.ConnectionProtocolIPDeep, 7.2, 50, true)
	conn2 := f.seedConnection(tb, "ProviderBackup", "mock_provider", 7.2, 55, true)

	lineRes, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_std",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "静态住宅标准版", "zh-TW": "靜態住宅標準版", "en-US": "Static Residential"},
		SortOrder:     10,
	})
	if err != nil {
		tb.Fatalf("create res line: %v", err)
	}
	lineDC, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "dc_std",
		ProxyCategory: "datacenter",
		Name:          jsonmap.JSON{"zh-CN": "静态机房", "zh-TW": "靜態機房", "en-US": "Static Datacenter"},
		SortOrder:     20,
	})
	if err != nil {
		tb.Fatalf("create dc line: %v", err)
	}
	if _, err := f.svc.SaveHotCountries([]string{"US", "JP", "SG", "GB", "DE"}); err != nil {
		tb.Fatalf("save hot countries: %v", err)
	}

	// 2 lines * 14 countries * 5 cities * 4 durations = 560 SKUs, 2 routes each = 1120 routes.
	countries := []string{"US", "CA", "JP", "SG", "HK", "TW", "KR", "AU", "GB", "DE", "FR", "NL", "BR", "IN"}
	citiesByCountry := map[string][]string{
		"US": {"LAX", "NYC", "SJC", "IAD", "CHI"},
		"CA": {"TOR", "YVR", "YUL", "RANDOM", "OTT"},
		"JP": {"TYO", "OSA", "RANDOM", "NGO", "FUK"},
		"SG": {"SIN", "RANDOM", "SG1", "SG2", "SG3"},
		"HK": {"HKG", "RANDOM", "HK1", "HK2", "HK3"},
		"TW": {"TPE", "RANDOM", "KHH", "TXG", "TW1"},
		"KR": {"SEL", "RANDOM", "PUS", "ICN", "KR1"},
		"AU": {"SYD", "MEL", "RANDOM", "BNE", "PER"},
		"GB": {"LON", "MAN", "RANDOM", "BHX", "EDI"},
		"DE": {"FRA", "BER", "RANDOM", "MUC", "HAM"},
		"FR": {"PAR", "RANDOM", "MRS", "LYS", "NCE"},
		"NL": {"AMS", "RANDOM", "RTM", "EIN", "UTR"},
		"BR": {"SAO", "RANDOM", "RIO", "BSB", "FOR"},
		"IN": {"BOM", "DEL", "RANDOM", "BLR", "MAA"},
	}
	durations := []int{30, 60, 180, 360}
	lines := []*staticipsupplycontract.ProductLineAdminView{lineRes, lineDC}

	skus := make([]productdomain.ProductSKU, 0, 560)
	for _, line := range lines {
		for _, country := range countries {
			for _, city := range citiesByCountry[country] {
				for idx, days := range durations {
					renewKey := staticipsupplydomain.BuildRenewSpecKey(line.Code, country, city, 10)
					skuCode := staticipsupplydomain.BuildSKUCode(country, city, 10, days)
					price := decimal.NewFromInt(int64(25 * (idx + 1)))
					skus = append(skus, productdomain.ProductSKU{
						ProductID: line.LocalProductID,
						SKUCode:   skuCode,
						SpecValuesJSON: jsonmap.JSON{
							"country_code":   country,
							"city_code":      city,
							"bandwidth_mbps": 10,
							"duration_days":  days,
							"renew_spec_key": renewKey,
							"pricing_mode":   "auto",
						},
						PriceAmount:      money.FromDecimal(price),
						CostPriceAmount:  money.FromDecimal(decimal.NewFromInt(int64(15 * (idx + 1)))),
						ManualStockTotal: constants.ManualStockUnlimited,
						IsActive:         true,
					})
				}
			}
		}
	}
	if len(skus) != 560 {
		tb.Fatalf("expected 560 skus, got %d", len(skus))
	}
	if err := f.db.CreateInBatches(&skus, 100).Error; err != nil {
		tb.Fatalf("batch insert skus: %v", err)
	}

	routes := make([]staticipsupplydomain.SKURoute, 0, len(skus)*2)
	for _, sku := range skus {
		renewKey, _ := sku.SpecValuesJSON["renew_spec_key"].(string)
		routes = append(routes,
			staticipsupplydomain.SKURoute{
				LocalSKUID:       sku.ID,
				ConnectionID:     conn1,
				ProviderOfferKey: fmt.Sprintf("p1:%d", sku.ID),
				RenewSpecKey:     renewKey,
				ProviderSpecJSON: jsonmap.JSON{"setmeal_id": "m1"},
				UpstreamPrice:    money.FromDecimal(decimal.NewFromFloat(3.0)),
				UpstreamCurrency: "USD",
				StockMode:        staticipsupplydomain.StockModeUnknown,
				StockStatus:      staticipsupplydomain.StockStatusUnknown,
				StockQuantity:    -1,
				Priority:         10,
				RouteStatus:      staticipsupplydomain.RouteStatusActive,
			},
			staticipsupplydomain.SKURoute{
				LocalSKUID:       sku.ID,
				ConnectionID:     conn2,
				ProviderOfferKey: fmt.Sprintf("p2:%d", sku.ID),
				RenewSpecKey:     renewKey,
				ProviderSpecJSON: jsonmap.JSON{"plan_id": "b1"},
				UpstreamPrice:    money.FromDecimal(decimal.NewFromFloat(3.2)),
				UpstreamCurrency: "USD",
				StockMode:        staticipsupplydomain.StockModeStatus,
				StockStatus:      staticipsupplydomain.StockStatusInStock,
				StockQuantity:    -1,
				Priority:         20,
				RouteStatus:      staticipsupplydomain.RouteStatusActive,
			},
		)
	}
	if len(routes) != 1120 {
		tb.Fatalf("expected 1120 routes, got %d", len(routes))
	}
	if err := f.db.CreateInBatches(&routes, 200).Error; err != nil {
		tb.Fatalf("batch insert routes: %v", err)
	}

	counter := &queryCounterLogger{}
	f.db.Logger = counter
	return f, counter
}

func countCatalogSKUs(cat *staticipsupplycontract.PublicCatalog) int {
	total := 0
	for _, line := range cat.ProductLines {
		for _, country := range line.Countries {
			for _, city := range country.Cities {
				total += len(city.SKUs)
			}
		}
	}
	return total
}

func TestStaticIPSupplyPublicCatalog560SKUsPerfAndQueryCount(t *testing.T) {
	f, counter := seedCatalog560SKUs(t)
	ctx := context.Background()

	// Single measured call to verify exact SQL query count <= 6 and full 560 SKU coverage.
	counter.count.Store(0)
	cat, err := f.svc.GetPublicCatalog(ctx, staticipsupplycontract.CatalogQueryOptions{})
	if err != nil {
		t.Fatalf("get public catalog: %v", err)
	}
	sqlCount := counter.count.Load()
	if gotSKUs := countCatalogSKUs(cat); gotSKUs != 560 {
		t.Fatalf("expected 560 SKUs in catalog, got %d", gotSKUs)
	}
	if sqlCount > 6 {
		t.Fatalf("SQL query count %d exceeds limit 6 (possible N+1)", sqlCount)
	}

	// Measure P95 across 100 consecutive calls.
	const runs = 100
	durations := make([]time.Duration, runs)
	for i := 0; i < runs; i++ {
		start := time.Now()
		res, err := f.svc.GetPublicCatalog(ctx, staticipsupplycontract.CatalogQueryOptions{})
		if err != nil {
			t.Fatalf("run %d failed: %v", i, err)
		}
		if countCatalogSKUs(res) != 560 {
			t.Fatalf("run %d returned unexpected sku count", i)
		}
		durations[i] = time.Since(start)
	}
	sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
	p50 := durations[runs/2]
	p95 := durations[(runs*95)/100]
	t.Logf("560 SKUs / 1120 routes: sql_queries=%d p50=%s p95=%s", sqlCount, p50, p95)
	if raceDetectorEnabled {
		t.Logf("skipping 80ms P95 wall-clock budget under -race (p95=%s)", p95)
		return
	}
	if p95 > 80*time.Millisecond {
		t.Fatalf("P95 latency %s exceeds 80ms budget", p95)
	}
}

func BenchmarkStaticIPSupplyPublicCatalog560SKUs(b *testing.B) {
	f, counter := seedCatalog560SKUs(b)
	ctx := context.Background()

	// Warmup & verify SQL query count before timing.
	counter.count.Store(0)
	warm, err := f.svc.GetPublicCatalog(ctx, staticipsupplycontract.CatalogQueryOptions{})
	if err != nil {
		b.Fatalf("warmup failed: %v", err)
	}
	if got := countCatalogSKUs(warm); got != 560 {
		b.Fatalf("expected 560 SKUs, got %d", got)
	}
	sqlPerCall := counter.count.Load()
	if sqlPerCall > 6 {
		b.Fatalf("SQL count %d exceeds limit 6", sqlPerCall)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := f.svc.GetPublicCatalog(ctx, staticipsupplycontract.CatalogQueryOptions{})
		if err != nil {
			b.Fatalf("catalog query failed: %v", err)
		}
		if len(res.ProductLines) != 2 {
			b.Fatalf("unexpected product lines: %d", len(res.ProductLines))
		}
	}
	b.ReportMetric(float64(sqlPerCall), "sql/op")
}

func buildSyncOffers100Cities3Durations() []upstream.StaticProxyOffer {
	countries := []string{"US", "CA", "JP", "SG", "GB", "DE", "FR", "NL", "AU", "KR"}
	durations := []struct {
		id   string
		days int
		name string
	}{
		{id: "30", days: 30, name: "30 Days"},
		{id: "90", days: 90, name: "90 Days"},
		{id: "180", days: 180, name: "180 Days"},
	}

	offers := make([]upstream.StaticProxyOffer, 0, len(countries)*10*len(durations))
	for _, country := range countries {
		for cityIdx := 1; cityIdx <= 10; cityIdx++ {
			cityCode := fmt.Sprintf("C%02d", cityIdx)
			for _, dur := range durations {
				offers = append(offers, upstream.StaticProxyOffer{
					Product: upstream.StaticProxyProduct{
						ID:          fmt.Sprintf("prod-%s-%s", country, cityCode),
						ProxyType:   "staticResidential",
						AreaCode:    "GLOBAL",
						CountryCode: country,
						CityCode:    cityCode,
						Price:       "3.00",
						Currency:    "USD",
						Protocol:    "socks5",
					},
					Package: upstream.StaticProxyPackage{
						ID:           dur.id,
						Name:         dur.name,
						Type:         "staticResidential",
						DurationDays: dur.days,
					},
					Mbps:       10,
					QuoteBasis: "catalog",
				})
			}
		}
	}
	return offers
}

func seedSyncOffers100x3Fixture(tb testing.TB) (*supplyTestFixture, uint, *queryCounterLogger) {
	tb.Helper()
	f := newSupplyFixture(tb)
	if err := f.db.AutoMigrate(&staticipdomain.RenewPlan{}); err != nil {
		tb.Fatalf("migrate renew_plans: %v", err)
	}
	connID := f.seedConnection(tb, "IPDeepPerf100x3", constants.ConnectionProtocolIPDeep, 7.2, 50, true)
	if _, err := f.svc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_perf",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "性能测试住宅", "zh-TW": "性能測試住宅", "en-US": "Perf Residential"},
		SortOrder:     10,
	}); err != nil {
		tb.Fatalf("create product line: %v", err)
	}
	f.gateway.offers[connID] = buildSyncOffers100Cities3Durations()
	counter := &queryCounterLogger{}
	f.db.Logger = counter
	return f, connID, counter
}

func TestStaticIPSupplySyncOffers100Cities3DurationsPerf(t *testing.T) {
	f, connID, counter := seedSyncOffers100x3Fixture(t)
	ctx := context.Background()

	counter.count.Store(0)
	start := time.Now()
	res, err := f.svc.SyncOffers(ctx, staticipsupplycontract.SyncOffersInput{
		ConnectionID:    connID,
		DefaultPriority: 10,
	})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("SyncOffers 100x3 failed: %v", err)
	}
	if res.MatchedOffers != 300 || res.CreatedSKUs != 300 || res.CreatedRoutes != 300 || res.CreatedRenewPlans != 300 {
		t.Fatalf("unexpected sync result: %+v", res)
	}
	var renewPlanCount int64
	if err := f.db.Model(&staticipdomain.RenewPlan{}).Where("deleted_at IS NULL AND connection_id = ? AND local_sku_id = 0", connID).Count(&renewPlanCount).Error; err != nil {
		t.Fatalf("count renew plans: %v", err)
	}
	if renewPlanCount != 300 {
		t.Fatalf("expected 300 renew plans persisted, got %d", renewPlanCount)
	}
	sqlCount := counter.count.Load()
	t.Logf("SyncOffers 100 cities x 3 durations (with 300 renew plans): elapsed=%s (%.2fms) sql_queries=%d", elapsed, float64(elapsed.Microseconds())/1000.0, sqlCount)
	if raceDetectorEnabled {
		t.Logf("skipping 2s SyncOffers wall-clock budget under -race (elapsed=%s)", elapsed)
		return
	}
	if elapsed > 2*time.Second {
		t.Fatalf("SyncOffers 100x3 elapsed %s exceeds 2s budget", elapsed)
	}
}

func BenchmarkStaticIPSupplySyncOffers100Cities3Durations(b *testing.B) {
	ctx := context.Background()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		f, connID, counter := seedSyncOffers100x3Fixture(b)
		counter.count.Store(0)
		b.StartTimer()

		res, err := f.svc.SyncOffers(ctx, staticipsupplycontract.SyncOffersInput{
			ConnectionID:    connID,
			DefaultPriority: 10,
		})

		b.StopTimer()
		if err != nil {
			b.Fatalf("SyncOffers failed: %v", err)
		}
		if res.MatchedOffers != 300 || res.CreatedSKUs != 300 || res.CreatedRoutes != 300 {
			b.Fatalf("unexpected sync result: %+v", res)
		}
		b.ReportMetric(float64(counter.count.Load()), "sql/op")
	}
}
