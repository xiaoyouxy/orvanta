package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/shopspring/decimal"
)

type memoryProxyCheapPriceCache struct {
	mu    sync.RWMutex
	store map[string]proxyCheapPriceResult
}

func newMemoryProxyCheapPriceCache() *memoryProxyCheapPriceCache {
	return &memoryProxyCheapPriceCache{store: make(map[string]proxyCheapPriceResult)}
}

func (m *memoryProxyCheapPriceCache) Get(_ context.Context, key string) (*proxyCheapPriceResult, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	val, ok := m.store[key]
	if !ok {
		return nil, false
	}
	cp := val
	return &cp, true
}

func (m *memoryProxyCheapPriceCache) Set(_ context.Context, key string, val proxyCheapPriceResult, _ time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store[key] = val
}

func TestProxyCheapPingAndUnsupportedMethods(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != proxyCheapUserAgent {
			t.Errorf("User-Agent = %q, want %q", got, proxyCheapUserAgent)
		}
		if r.Header.Get("X-Api-Key") != "test-key" || r.Header.Get("X-Api-Secret") != "test-secret" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"forbidden"}`))
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/account/balance" {
			_, _ = w.Write([]byte(`{"balance":42.75}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	conn := &siteconnectiondomain.Connection{
		ID:        7,
		Protocol:  constants.ConnectionProtocolProxyCheap,
		BaseURL:   server.URL,
		ApiKey:    "test-key",
		ApiSecret: "test-secret",
	}
	adapter, err := NewAdapter(conn, t.TempDir())
	if err != nil {
		t.Fatalf("NewAdapter failed: %v", err)
	}
	pc, ok := adapter.(*ProxyCheapAdapter)
	if !ok {
		t.Fatalf("expected *ProxyCheapAdapter, got %T", adapter)
	}

	ping, err := pc.Ping(context.Background())
	if err != nil {
		t.Fatalf("Ping failed: %v", err)
	}
	if ping.SiteName != "Proxy-Cheap" || ping.Currency != "USD" || ping.Balance != "42.75" {
		t.Fatalf("unexpected ping result: %+v", ping)
	}

	cats, err := pc.ListCategories(context.Background())
	if err != nil || cats == nil || cats.Supported {
		t.Fatalf("ListCategories = %+v, err=%v", cats, err)
	}
	if _, err := pc.ListProducts(context.Background(), ListProductsOpts{}); !errors.Is(err, ErrUpstreamCatalogSyncUnsupported) {
		t.Fatalf("ListProducts err = %v", err)
	}
	if _, err := pc.GetProduct(context.Background(), 1); !errors.Is(err, ErrUpstreamCatalogSyncUnsupported) {
		t.Fatalf("GetProduct err = %v", err)
	}
	if _, err := pc.DownloadImage(context.Background(), "https://example.com/a.png"); !errors.Is(err, ErrUpstreamCatalogSyncUnsupported) {
		t.Fatalf("DownloadImage err = %v", err)
	}
	if err := pc.CancelOrder(context.Background(), UpstreamOrderRef{OrderNo: "ord-1"}); !errors.Is(err, ErrUpstreamCancelNotAllowed) {
		t.Fatalf("CancelOrder err = %v", err)
	}
	if _, err := pc.ListStaticPackages(context.Background(), ""); !errors.Is(err, ErrUpstreamCatalogSyncUnsupported) {
		t.Fatalf("ListStaticPackages err = %v", err)
	}
	if _, err := pc.ListStaticProducts(context.Background(), ""); !errors.Is(err, ErrUpstreamCatalogSyncUnsupported) {
		t.Fatalf("ListStaticProducts err = %v", err)
	}
	if _, err := pc.ListStaticAreas(context.Background(), ""); !errors.Is(err, ErrUpstreamCatalogSyncUnsupported) {
		t.Fatalf("ListStaticAreas err = %v", err)
	}
	bwResp, err := pc.ChangeBandwidth(context.Background(), ChangeBandwidthReq{DownstreamOrderNo: "bw-1"})
	if err != nil || bwResp == nil || bwResp.OK || bwResp.ErrorCode != "unsupported_operation" {
		t.Fatalf("ChangeBandwidth = %+v, err=%v", bwResp, err)
	}
}

func TestProxyCheapListStaticOffersLinearVsNonLinearAndCity(t *testing.T) {
	var resPriceCalls atomic.Int32
	var mobilePriceCalls atomic.Int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/order/static-residential-ipv4":
			_, _ = w.Write([]byte(`{
				"serviceId":"static-residential-ipv4",
				"countries":["US","DE","GB"],
				"cities":{
					"US":[
						{"id":"New York","label":"New York","region":"New York"},
						{"id":"Mesa","label":"Mesa","region":"Arizona"}
					]
				},
				"periods":{"months":[1,2,3,6,12]},
				"metadata":{"availability":{"countries":{"US":585,"DE":120,"GB":40}}}
			}`))
		case "/v2/order/dedicated-mobile":
			_, _ = w.Write([]byte(`{
				"serviceId":"dedicated-mobile",
				"countries":["US","GB"],
				"periods":{"days":[1,7],"months":[1,3,12]}
			}`))
		case "/v2/order/static-residential-ipv4/price":
			resPriceCalls.Add(1)
			var req struct {
				Country string `json:"country"`
				Region  string `json:"region"`
				City    string `json:"city"`
				Period  struct {
					Value int `json:"value"`
				} `json:"period"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Country == "US" && req.City == "Mesa" && req.Region != "Arizona" {
				t.Errorf("expected region=Arizona for US/Mesa, got %q", req.Region)
			}
			base := 3.59
			if req.Country == "DE" {
				base = 3.99
			}
			total := base * float64(req.Period.Value)
			_, _ = fmt.Fprintf(w, `{"finalPrice":%.2f,"discount":0}`, total)
		case "/v2/order/dedicated-mobile/price":
			mobilePriceCalls.Add(1)
			var req struct {
				Country string `json:"country"`
				Period  struct {
					Value int `json:"value"`
				} `json:"period"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			base := 139.0
			if req.Country == "GB" {
				base = 97.0
			}
			if req.Period.Value == 3 {
				_, _ = fmt.Fprintf(w, `{"finalPrice":%.2f,"discount":10}`, base*3*0.9)
				return
			}
			_, _ = fmt.Fprintf(w, `{"finalPrice":%.2f,"discount":0}`, base*float64(req.Period.Value))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	conn := &siteconnectiondomain.Connection{
		ID:       10,
		Protocol: constants.ConnectionProtocolProxyCheap,
		BaseURL:  server.URL,
		ExtraConfig: jsonmap.JSON{
			"proxy_cheap": map[string]any{
				"services": []any{
					map[string]any{"service_id": "static-residential-ipv4", "plan_id": "standard"},
					map[string]any{"service_id": "dedicated-mobile", "plan_id": "dedicated"},
				},
				"countries":            []any{"US", "DE", "GB"},
				"location_granularity": "city",
				"city_countries":       []any{"US"},
				"periods_months":       []any{1, 3},
			},
		},
	}
	pc := NewProxyCheapAdapter(conn)
	pc.priceCache = newMemoryProxyCheapPriceCache()

	offers, err := pc.ListStaticOffers(context.Background())
	if err != nil {
		t.Fatalf("ListStaticOffers failed: %v", err)
	}

	// Residential: 4 locations (US/New York, US/Mesa, DE, GB) * 2 months = 8 offers
	// Mobile: 2 countries (US, GB) * 2 months = 4 offers
	if len(offers) != 12 {
		t.Fatalf("len(offers) = %d, want 12", len(offers))
	}
	// Linear residential: sample US/New York queried for [1,3] (2 calls) + remaining 3 locations queried for [1] (3 calls) = 5 calls
	if got := resPriceCalls.Load(); got != 5 {
		t.Fatalf("linear residential price calls = %d, want 5", got)
	}
	// Nonlinear mobile (10% discount on 3m): all 2*2 = 4 calls
	if got := mobilePriceCalls.Load(); got != 4 {
		t.Fatalf("nonlinear mobile price calls = %d, want 4", got)
	}

	foundMesa3m := false
	foundMobileGB3m := false
	for _, o := range offers {
		if o.Product.CountryCode == "US" && o.Product.CityCode == "Mesa" && o.Package.DurationDays == 90 {
			foundMesa3m = true
			if o.Product.ProviderMeta["region"] != "Arizona" || o.Product.ProviderMeta["service_tier"] != "dedicated" {
				t.Fatalf("unexpected US/Mesa meta: %#v", o.Product.ProviderMeta)
			}
			if o.Product.ProviderMeta["stock_mode"] != "exact" || o.Product.ProviderMeta["stock_quantity"] != 585 {
				t.Fatalf("unexpected exact stock meta: %#v", o.Product.ProviderMeta)
			}
			if o.Product.Price != "10.77" {
				t.Fatalf("derived 3m price = %q, want 10.77", o.Product.Price)
			}
		}
		if o.Product.ProxyType == "mobile" && o.Product.CountryCode == "GB" && o.Package.DurationDays == 90 {
			foundMobileGB3m = true
			if o.Product.ProviderMeta["stock_mode"] != "status" || o.Product.ProviderMeta["stock_status"] != "in_stock" {
				t.Fatalf("expected status/in_stock for dedicated-mobile, got %#v", o.Product.ProviderMeta)
			}
			if o.Product.Price != "261.90" {
				t.Fatalf("mobile GB 3m price = %q, want 261.90", o.Product.Price)
			}
		}
	}
	if !foundMesa3m || !foundMobileGB3m {
		t.Fatalf("missing expected offers: foundMesa3m=%v foundMobileGB3m=%v", foundMesa3m, foundMobileGB3m)
	}
}

func TestProxyCheapListStaticOffersCombinationLimitRetryAndCouponErrors(t *testing.T) {
	t.Run("rejects over 100 combinations", func(t *testing.T) {
		countries := make([]string, 105)
		for i := range countries {
			countries[i] = fmt.Sprintf("%c%c", 'A'+(i/26), 'A'+(i%26))
		}
		var priceHits atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/price") {
				priceHits.Add(1)
				_, _ = w.Write([]byte(`{"finalPrice":3.59,"discount":0}`))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"countries": countries,
				"periods":   map[string]any{"months": []int{1}},
			})
		}))
		defer server.Close()

		pc := NewProxyCheapAdapter(&siteconnectiondomain.Connection{
			Protocol: constants.ConnectionProtocolProxyCheap,
			BaseURL:  server.URL,
		})
		if _, err := pc.ListStaticOffers(context.Background()); err == nil || !strings.Contains(err.Error(), "exceeding limit") {
			t.Fatalf("expected limit error, got %v", err)
		}
		if priceHits.Load() != 0 {
			t.Fatalf("expected 0 price hits when over limit, got %d", priceHits.Load())
		}
	})

	t.Run("429 backoff retry succeeds", func(t *testing.T) {
		var attempts atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/price") {
				if attempts.Add(1) == 1 {
					w.Header().Set("Retry-After", "1")
					w.WriteHeader(http.StatusTooManyRequests)
					_, _ = w.Write([]byte(`{"message":"slow down"}`))
					return
				}
				_, _ = w.Write([]byte(`{"finalPrice":3.59,"discount":0}`))
				return
			}
			_, _ = w.Write([]byte(`{"countries":["US"],"periods":{"months":[1]}}`))
		}))
		defer server.Close()

		pc := NewProxyCheapAdapter(&siteconnectiondomain.Connection{
			Protocol: constants.ConnectionProtocolProxyCheap,
			BaseURL:  server.URL,
			ExtraConfig: jsonmap.JSON{
				"proxy_cheap": map[string]any{"countries": []any{"US"}, "periods_months": []any{1}},
			},
		})
		pc.priceCache = newMemoryProxyCheapPriceCache()
		offers, err := pc.ListStaticOffers(context.Background())
		if err != nil || len(offers) != 1 {
			t.Fatalf("expected 1 offer after 429 retry, got offers=%d err=%v", len(offers), err)
		}
		if attempts.Load() != 2 {
			t.Fatalf("attempts = %d, want 2", attempts.Load())
		}
	})

	for _, status := range []int{http.StatusOK, http.StatusUnprocessableEntity} {
		t.Run(fmt.Sprintf("invalid coupon status %d aborts immediately", status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/price") {
					w.WriteHeader(status)
					_, _ = w.Write([]byte(`{"errors":{"couponCode":[{"code":"INVALID_COUPON_CODE","message":"Invalid coupon"}]}}`))
					return
				}
				_, _ = w.Write([]byte(`{"countries":["US","DE"],"periods":{"months":[1,3]}}`))
			}))
			defer server.Close()

			pc := NewProxyCheapAdapter(&siteconnectiondomain.Connection{
				Protocol: constants.ConnectionProtocolProxyCheap,
				BaseURL:  server.URL,
				ExtraConfig: jsonmap.JSON{
					"proxy_cheap": map[string]any{
						"countries":      []any{"US", "DE"},
						"periods_months": []any{1, 3},
						"coupon_code":    "BADCODE",
					},
				},
			})
			pc.priceCache = newMemoryProxyCheapPriceCache()
			if _, err := pc.ListStaticOffers(context.Background()); err == nil || !isProxyCheapInvalidCoupon(err) {
				t.Fatalf("expected INVALID_COUPON_CODE error, got %v", err)
			}
		})
	}
}

func TestProxyCheapCreateOrderAndErrorSemantics(t *testing.T) {
	var mode atomic.Value
	mode.Store("ok")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/order/static-residential-ipv4/execute" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		autoExtend, ok := body["autoExtend"].(map[string]any)
		if !ok || autoExtend["isEnabled"] != false {
			t.Errorf("autoExtend.isEnabled must be explicitly false, got %#v", body["autoExtend"])
		}

		switch mode.Load().(string) {
		case "ok":
			_, _ = w.Write([]byte(`{"id":"ord-uuid-123","periodInMonths":"1","totalPrice":"3.59"}`))
		case "500":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"internal error"}`))
		case "429":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"message":"rate limit"}`))
		case "422_region":
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"errors":{"region":[{"code":"NO_SUCH_REGION","message":"unknown region"}]}}`))
		case "200_coupon":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"errors":{"couponCode":[{"code":"INVALID_COUPON_CODE"}]}}`))
		case "402":
			w.WriteHeader(http.StatusPaymentRequired)
			_, _ = w.Write([]byte(`{"message":"insufficient balance"}`))
		case "403":
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"message":"bad api key"}`))
		}
	}))
	defer server.Close()

	pc := NewProxyCheapAdapter(&siteconnectiondomain.Connection{
		Protocol: constants.ConnectionProtocolProxyCheap,
		BaseURL:  server.URL,
	})
	req := CreateUpstreamOrderReq{
		Quantity: 1,
		UpstreamSpec: jsonmap.JSON{
			"service_id":    "static-residential-ipv4",
			"plan_id":       "standard",
			"country_code":  "US",
			"period_months": 1,
		},
	}

	resp, err := pc.CreateOrder(context.Background(), req)
	if err != nil || !resp.OK || resp.OrderNo != "ord-uuid-123" || resp.Amount != "3.59" || resp.Status != "processing" {
		t.Fatalf("CreateOrder ok failed: resp=%+v err=%v", resp, err)
	}

	mode.Store("500")
	if resp, err := pc.CreateOrder(context.Background(), req); err == nil || resp != nil {
		t.Fatalf("HTTP 500 must return Go error (never retryable ErrorCode), got resp=%+v err=%v", resp, err)
	}

	mode.Store("429")
	if resp, err := pc.CreateOrder(context.Background(), req); err != nil || resp == nil || resp.OK || resp.ErrorCode != "rate_limited" {
		t.Fatalf("HTTP 429 mismatch: resp=%+v err=%v", resp, err)
	}

	mode.Store("422_region")
	if resp, err := pc.CreateOrder(context.Background(), req); err != nil || resp == nil || resp.OK || resp.ErrorCode != "product_out_of_stock" {
		t.Fatalf("HTTP 422 mismatch: resp=%+v err=%v", resp, err)
	}

	mode.Store("200_coupon")
	if resp, err := pc.CreateOrder(context.Background(), req); err != nil || resp == nil || resp.OK || resp.ErrorCode != "invalid_coupon_code" {
		t.Fatalf("HTTP 200 coupon error mismatch: resp=%+v err=%v", resp, err)
	}

	mode.Store("402")
	if resp, err := pc.CreateOrder(context.Background(), req); err != nil || resp == nil || resp.OK || resp.ErrorCode != "insufficient_balance" {
		t.Fatalf("HTTP 402 mismatch: resp=%+v err=%v", resp, err)
	}

	mode.Store("403")
	if resp, err := pc.CreateOrder(context.Background(), req); err != nil || resp == nil || resp.OK || resp.ErrorCode != "unauthorized" {
		t.Fatalf("HTTP 403 mismatch: resp=%+v err=%v", resp, err)
	}
}

func TestProxyCheapGetOrderDualDecodeAndStatusAggregation(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	exp := now.AddDate(0, 1, 0)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/orders/ord-bare-active/proxies":
			_, _ = fmt.Fprintf(w, `[{
				"id":"px-1","status":"ACTIVE","networkType":"RESIDENTIAL_STATIC","proxyType":"HTTP",
				"countryCode":"US","createdAt":"%s","expiresAt":"%s",
				"authentication":{"username":"u1","password":"p1"},
				"connection":{"connectIp":"203.0.113.1","publicIp":"198.51.100.1","httpPort":31112,"httpsPort":0,"socks5Port":31114},
				"metadata":{"ispName":"AT&T"}
			}]`, now.Format(time.RFC3339), exp.Format(time.RFC3339))
		case "/orders/ord-wrapped-partial/proxies":
			_, _ = fmt.Fprintf(w, `{"proxies":[
				{"id":"px-2","status":"ACTIVE","networkType":"RESIDENTIAL_STATIC","proxyType":"SOCKS5","countryCode":"US","expiresAt":"%s","authentication":{"username":"u2","password":"p2"},"connection":{"connectIp":"203.0.113.2","publicIp":"198.51.100.2","httpPort":31112,"socks5Port":31114}},
				{"id":"px-3","status":"CANCELED","networkType":"RESIDENTIAL_STATIC","proxyType":"HTTP","countryCode":"US"}
			]}`, exp.Format(time.RFC3339))
		case "/orders/ord-all-canceled/proxies":
			_, _ = w.Write([]byte(`{"proxies":[{"id":"px-4","status":"CANCELED"}]}`))
		case "/orders/ord-pending/proxies":
			_, _ = w.Write([]byte(`[{"id":"px-5","status":"INITIATING"}]`))
		case "/proxies/px-renew-1":
			_, _ = fmt.Fprintf(w, `{"id":"px-renew-1","status":"ACTIVE","networkType":"RESIDENTIAL_STATIC","proxyType":"HTTP","countryCode":"US","expiresAt":"%s","authentication":{"username":"ur","password":"pr"},"connection":{"connectIp":"203.0.113.9","publicIp":"198.51.100.9","httpPort":31112}}`, exp.Format(time.RFC3339))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	pc := NewProxyCheapAdapter(&siteconnectiondomain.Connection{
		Protocol: constants.ConnectionProtocolProxyCheap,
		BaseURL:  server.URL,
	})

	active, err := pc.GetOrder(context.Background(), UpstreamOrderRef{OrderNo: "ord-bare-active"})
	if err != nil || active.Status != "completed" || active.SuccessCount != 1 || active.Fulfillment == nil {
		t.Fatalf("bare active mismatch: %+v err=%v", active, err)
	}
	items := active.Fulfillment.DeliveryData["items"].([]jsonmap.JSON)
	if items[0]["isp_name"] != "AT&T" || items[0]["auth_mode"] != "userpass" {
		t.Fatalf("unexpected delivery item: %#v", items[0])
	}
	if _, leaked := items[0]["network_type"]; leaked {
		t.Fatalf("network_type must not leak into delivery items: %#v", items[0])
	}

	partial, err := pc.GetOrder(context.Background(), UpstreamOrderRef{OrderNo: "ord-wrapped-partial"})
	if err != nil || partial.Status != "completed" || partial.SuccessCount != 1 || partial.FailedCount != 1 || partial.Fulfillment == nil {
		t.Fatalf("wrapped partial mismatch: %+v err=%v", partial, err)
	}
	partialItems := partial.Fulfillment.DeliveryData["items"].([]jsonmap.JSON)
	if len(partialItems) != 1 || partialItems[0]["external_instance_id"] != "px-2" || partialItems[0]["port"] != "31114" {
		t.Fatalf("partial fulfillment should contain only ACTIVE item with socks5 port: %#v", partialItems)
	}

	canceled, err := pc.GetOrder(context.Background(), UpstreamOrderRef{OrderNo: "ord-all-canceled"})
	if err != nil || canceled.Status != "provision_failed" || canceled.FailedCount != 1 {
		t.Fatalf("all canceled MUST return provision_failed, got %+v err=%v", canceled, err)
	}

	pending, err := pc.GetOrder(context.Background(), UpstreamOrderRef{OrderNo: "ord-pending"})
	if err != nil || pending.Status != "processing" {
		t.Fatalf("pending mismatch: %+v err=%v", pending, err)
	}

	renewDone, err := pc.GetOrder(context.Background(), UpstreamOrderRef{
		OrderNo: fmt.Sprintf("proxy-renew:px-renew-1:%d", exp.Add(-time.Hour).Unix()),
	})
	if err != nil || renewDone.Status != "completed" || renewDone.Fulfillment == nil {
		t.Fatalf("renew prefix completed mismatch: %+v err=%v", renewDone, err)
	}

	renewPending, err := pc.GetOrder(context.Background(), UpstreamOrderRef{
		OrderNo: fmt.Sprintf("proxy-renew:px-renew-1:%d", exp.Add(24*time.Hour).Unix()),
	})
	if err != nil || renewPending.Status != "processing" {
		t.Fatalf("renew prefix processing mismatch: %+v err=%v", renewPending, err)
	}
}

func TestProxyCheapRenewFindOrderAndRegenerateCredentials(t *testing.T) {
	baseExpire := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	renewedExpire := baseExpire.AddDate(0, 1, 0)
	var omitExtendExpire atomic.Bool
	var rotated atomic.Bool

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/proxies/px-100/extend-period":
			if omitExtendExpire.Load() {
				_, _ = w.Write([]byte(`{"id":"px-100","status":"ACTIVE"}`))
				return
			}
			_, _ = fmt.Fprintf(w, `{"id":"px-100","status":"ACTIVE","proxyType":"HTTP","expiresAt":"%s","authentication":{"username":"u1","password":"p1"},"connection":{"connectIp":"203.0.113.10","httpPort":31112}}`, renewedExpire.Format(time.RFC3339))
		case "/proxies/px-100/regenerate-credentials":
			rotated.Store(true)
			_, _ = w.Write([]byte(`{}`))
		case "/proxies/px-100":
			user, pass := "u1", "p1"
			if rotated.Load() {
				user, pass = "u1_rotated", "p1_rotated"
			}
			_, _ = fmt.Fprintf(w, `{"id":"px-100","status":"ACTIVE","proxyType":"HTTP","expiresAt":"%s","authentication":{"username":"%s","password":"%s"},"connection":{"connectIp":"203.0.113.10","httpPort":31112}}`, renewedExpire.Format(time.RFC3339), user, pass)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	pc := NewProxyCheapAdapter(&siteconnectiondomain.Connection{
		Protocol: constants.ConnectionProtocolProxyCheap,
		BaseURL:  server.URL,
	})

	multiResp, err := pc.RenewStaticIPs(context.Background(), RenewStaticIPReq{
		ExternalInstanceIDs: []string{"px-100", "px-101"},
		ProviderPlanID:      "months:1",
	})
	if err != nil || multiResp == nil || multiResp.OK || multiResp.ErrorCode != "invalid_request" {
		t.Fatalf("multi-instance renew must fail with invalid_request: %+v err=%v", multiResp, err)
	}

	syncResp, err := pc.RenewStaticIPs(context.Background(), RenewStaticIPReq{
		ExternalInstanceIDs: []string{"px-100"},
		ProviderPlanID:      "months:1",
	})
	wantOrderNo := fmt.Sprintf("proxy-renew:px-100:%d", renewedExpire.Unix())
	if err != nil || !syncResp.OK || syncResp.Status != "completed" || syncResp.OrderNo != wantOrderNo || syncResp.Fulfillment == nil {
		t.Fatalf("sync renew mismatch: %+v err=%v", syncResp, err)
	}

	omitExtendExpire.Store(true)
	fallbackResp, err := pc.RenewStaticIPs(context.Background(), RenewStaticIPReq{
		ExternalInstanceIDs: []string{"px-100"},
		ProviderPlanID:      "months:1",
	})
	if err != nil || !fallbackResp.OK || fallbackResp.OrderNo != wantOrderNo || fallbackResp.Fulfillment == nil {
		t.Fatalf("fallback GetStaticIP on missing expiresAt failed: %+v err=%v", fallbackResp, err)
	}

	reconciled, err := pc.FindOrderByReqNo(context.Background(), ReconcileOrderReq{
		ActionType: constants.ProcurementActionRenew,
		ReqOrderNo: "RENEW-REQ-1",
		UpstreamSpec: jsonmap.JSON{
			"external_instance_ids": []any{"px-100"},
			"earliest_expire_at":    baseExpire.Format(time.RFC3339),
			"provider_plan_id":      "months:1",
		},
	})
	if err != nil || reconciled == nil || reconciled.Status != "completed" || reconciled.OrderNo != wantOrderNo || reconciled.Fulfillment == nil {
		t.Fatalf("FindOrderByReqNo renew reconcile failed: %+v err=%v", reconciled, err)
	}

	unreconciledPurchase, err := pc.FindOrderByReqNo(context.Background(), ReconcileOrderReq{
		ActionType: constants.ProcurementActionPurchase,
		ReqOrderNo: "BUY-REQ-1",
	})
	if err != nil || unreconciledPurchase != nil {
		t.Fatalf("purchase FindOrderByReqNo must return (nil, nil), got %+v err=%v", unreconciledPurchase, err)
	}

	creds, err := pc.RegenerateStaticCredentials(context.Background(), "px-100")
	if err != nil || creds == nil || creds.Username != "u1_rotated" || creds.Password != "p1_rotated" {
		t.Fatalf("RegenerateStaticCredentials mismatch: %+v err=%v", creds, err)
	}
}

func TestProxyCheapPerf77CountriesLinearAndCacheHit(t *testing.T) {
	countries := make([]string, 77)
	avail := make(map[string]int, 77)
	for i := range countries {
		cc := fmt.Sprintf("%c%c", 'A'+(i/26), 'A'+(i%26))
		countries[i] = cc
		avail[cc] = 100 + i
	}

	var priceCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/price") {
			time.Sleep(50 * time.Millisecond)
			priceCalls.Add(1)
			var req struct {
				Period struct {
					Value int `json:"value"`
				} `json:"period"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			_, _ = fmt.Fprintf(w, `{"finalPrice":%.2f,"discount":0}`, 3.59*float64(req.Period.Value))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"serviceId": "static-residential-ipv4",
			"countries": countries,
			"periods":   map[string]any{"months": []int{1, 2, 3, 6, 12}},
			"metadata":  map[string]any{"availability": map[string]any{"countries": avail}},
		})
	}))
	defer server.Close()

	pc := NewProxyCheapAdapter(&siteconnectiondomain.Connection{
		ID:       77,
		Protocol: constants.ConnectionProtocolProxyCheap,
		BaseURL:  server.URL,
		ExtraConfig: jsonmap.JSON{
			"proxy_cheap": map[string]any{
				"services":       []any{map[string]any{"service_id": "static-residential-ipv4", "plan_id": "standard"}},
				"periods_months": []any{1, 2, 3},
			},
		},
	})
	pc.priceCache = newMemoryProxyCheapPriceCache()

	startFirst := time.Now()
	offers1, err := pc.ListStaticOffers(context.Background())
	elapsedFirst := time.Since(startFirst)
	if err != nil {
		t.Fatalf("cold ListStaticOffers failed: %v", err)
	}
	if len(offers1) != 77*3 {
		t.Fatalf("len(offers1) = %d, want %d", len(offers1), 77*3)
	}
	firstCalls := priceCalls.Load()
	if firstCalls > 85 {
		t.Fatalf("linear mode /price HTTP calls = %d, exceeds threshold 85", firstCalls)
	}

	priceCalls.Store(0)
	startCached := time.Now()
	offers2, err := pc.ListStaticOffers(context.Background())
	elapsedCached := time.Since(startCached)
	if err != nil {
		t.Fatalf("warm ListStaticOffers failed: %v", err)
	}
	if len(offers2) != 77*3 {
		t.Fatalf("len(offers2) = %d, want %d", len(offers2), 77*3)
	}
	if cachedCalls := priceCalls.Load(); cachedCalls != 0 {
		t.Fatalf("warm cache /price HTTP calls = %d, want 0", cachedCalls)
	}
	if elapsedCached >= 100*time.Millisecond {
		t.Fatalf("warm cache sync took %v, exceeds 100ms threshold", elapsedCached)
	}
	t.Logf("77 countries x 3 months: cold=%v (%d /price calls), warm=%v (0 /price calls)", elapsedFirst, firstCalls, elapsedCached)
}

func TestProxyCheapLiveReadOnly(t *testing.T) {
	apiKey := strings.TrimSpace(os.Getenv("PROXY_CHEAP_TEST_API_KEY"))
	apiSecret := strings.TrimSpace(os.Getenv("PROXY_CHEAP_TEST_API_SECRET"))
	if apiKey == "" || apiSecret == "" {
		t.Skip("PROXY_CHEAP_TEST_API_KEY / PROXY_CHEAP_TEST_API_SECRET not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()

	pc := NewProxyCheapAdapter(&siteconnectiondomain.Connection{
		ID:        999,
		Protocol:  constants.ConnectionProtocolProxyCheap,
		ApiKey:    apiKey,
		ApiSecret: apiSecret,
		ExtraConfig: jsonmap.JSON{
			"proxy_cheap": map[string]any{
				"services": []any{
					map[string]any{"service_id": "static-residential-ipv4", "plan_id": "standard"},
					map[string]any{"service_id": "dedicated-mobile", "plan_id": "dedicated"},
				},
				"countries":      []any{"US", "DE"},
				"periods_months": []any{1, 3},
			},
		},
	})
	pc.priceCache = newMemoryProxyCheapPriceCache()

	ping, err := pc.Ping(ctx)
	if err != nil {
		t.Fatalf("live Ping failed: %v", err)
	}
	if ping.Currency != "USD" {
		t.Fatalf("live Ping currency = %q, want USD", ping.Currency)
	}
	t.Logf("live Ping ok: site=%s balance=%s %s", ping.SiteName, ping.Balance, ping.Currency)

	offers, err := pc.ListStaticOffers(ctx)
	if err != nil {
		t.Fatalf("live ListStaticOffers failed: %v", err)
	}

	resCount := 0
	var mobileUS1m, mobileUS3m decimal.Decimal
	for _, o := range offers {
		if o.Product.ProviderMeta["service_id"] == "static-residential-ipv4" {
			resCount++
			qty, ok := o.Product.ProviderMeta["stock_quantity"].(int)
			if !ok || qty <= 0 {
				t.Fatalf("expected positive exact stock_quantity for residential offer %+v", o.Product.ProviderMeta)
			}
		}
		if o.Product.ProviderMeta["service_id"] == "dedicated-mobile" && o.Product.CountryCode == "US" {
			p, _ := decimal.NewFromString(o.Product.Price)
			if o.Package.DurationDays == 30 {
				mobileUS1m = p
			}
			if o.Package.DurationDays == 90 {
				mobileUS3m = p
			}
		}
	}
	if resCount != 4 {
		t.Fatalf("residential US/DE 1m+3m offers = %d, want 4", resCount)
	}
	if !mobileUS1m.GreaterThan(decimal.Zero) || !mobileUS3m.GreaterThan(decimal.Zero) {
		t.Fatalf("expected dedicated-mobile US 1m and 3m prices, got 1m=%s 3m=%s", mobileUS1m, mobileUS3m)
	}
	if !mobileUS3m.LessThan(mobileUS1m.Mul(decimal.NewFromInt(3))) {
		t.Fatalf("expected dedicated-mobile US 3m discount (< 3x 1m), got 1m=%s 3m=%s", mobileUS1m, mobileUS3m)
	}
	t.Logf("live offers verified: total=%d res=%d mobileUS1m=%s mobileUS3m=%s", len(offers), resCount, mobileUS1m, mobileUS3m)
}
