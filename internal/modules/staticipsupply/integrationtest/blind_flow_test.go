package integrationtest

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	catalogproductbootstrap "github.com/dujiao-next/internal/bootstrap/catalogproduct"
	"github.com/dujiao-next/internal/bootstrap/database/migrations"
	orderwiring "github.com/dujiao-next/internal/bootstrap/order"
	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	affiliateapp "github.com/dujiao-next/internal/modules/affiliate/application"
	affiliategormstore "github.com/dujiao-next/internal/modules/affiliate/infrastructure/gormstore"
	cardsecretgormstore "github.com/dujiao-next/internal/modules/cardsecret/infrastructure/gormstore"
	cartgormstore "github.com/dujiao-next/internal/modules/cart/infrastructure/gormstore"
	categoryapp "github.com/dujiao-next/internal/modules/catalog/category/application"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	categorygormstore "github.com/dujiao-next/internal/modules/catalog/category/infrastructure/gormstore"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	mappinggormstore "github.com/dujiao-next/internal/modules/catalog/mapping/infrastructure/gormstore"
	productcontract "github.com/dujiao-next/internal/modules/catalog/product/contract"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	channeltransport "github.com/dujiao-next/internal/modules/channelapi/transport/http"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	usergormstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"
	memberlevelgormstore "github.com/dujiao-next/internal/modules/memberlevel/infrastructure/gormstore"
	orderrefund "github.com/dujiao-next/internal/modules/order/application/refund"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"
	procurementapp "github.com/dujiao-next/internal/modules/procurement/application"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	procurementgormstore "github.com/dujiao-next/internal/modules/procurement/infrastructure/gormstore"
	procurementmapping "github.com/dujiao-next/internal/modules/procurement/infrastructure/mappingreader"
	procurementorder "github.com/dujiao-next/internal/modules/procurement/infrastructure/orderreader"
	procurementupstream "github.com/dujiao-next/internal/modules/procurement/infrastructure/upstreamgateway"
	reconciliationdomain "github.com/dujiao-next/internal/modules/reconciliation/domain"
	resellercontract "github.com/dujiao-next/internal/modules/reseller/contract"
	resellerdomain "github.com/dujiao-next/internal/modules/reseller/domain"
	resellergormstore "github.com/dujiao-next/internal/modules/reseller/infrastructure/gormstore"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsgormstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	siteconnectiongormstore "github.com/dujiao-next/internal/modules/siteconnection/infrastructure/gormstore"
	sitemapapp "github.com/dujiao-next/internal/modules/sitemap/application"
	sitemapcontract "github.com/dujiao-next/internal/modules/sitemap/contract"
	sitemapcatalog "github.com/dujiao-next/internal/modules/sitemap/infrastructure/catalogreader"
	staticipapp "github.com/dujiao-next/internal/modules/staticip/application"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	staticipdomain "github.com/dujiao-next/internal/modules/staticip/domain"
	staticipgormstore "github.com/dujiao-next/internal/modules/staticip/infrastructure/gormstore"
	staticiporderadapter "github.com/dujiao-next/internal/modules/staticip/infrastructure/orderadapter"
	staticiporderreader "github.com/dujiao-next/internal/modules/staticip/infrastructure/orderreader"
	staticipprovider "github.com/dujiao-next/internal/modules/staticip/infrastructure/providergateway"
	staticipsupplyapp "github.com/dujiao-next/internal/modules/staticipsupply/application"
	staticipsupplycontract "github.com/dujiao-next/internal/modules/staticipsupply/contract"
	staticipsupplydomain "github.com/dujiao-next/internal/modules/staticipsupply/domain"
	staticipsupplygormstore "github.com/dujiao-next/internal/modules/staticipsupply/infrastructure/gormstore"
	staticipsupplyhttp "github.com/dujiao-next/internal/modules/staticipsupply/transport/http"
	walletapp "github.com/dujiao-next/internal/modules/wallet/application"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	walletgormstore "github.com/dujiao-next/internal/modules/wallet/infrastructure/gormstore"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	gormlogger "gorm.io/gorm/logger"
)

const (
	blindHeteroProtocol = "hetero_mock"
	blindGuestSecret    = "blind-flow-guest-credential-secret-32b"
)

type blindIPDeepMode string

const (
	blindIPDeepNormal      blindIPDeepMode = "normal"
	blindIPDeepOutOfStock  blindIPDeepMode = "out_of_stock"
	blindIPDeepTimeoutMiss blindIPDeepMode = "timeout_miss"
)

type blindIPDeepEnvelope struct {
	Key       string  `json:"key"`
	Timestamp int64   `json:"timestamp"`
	Nonce     string  `json:"nonce"`
	Data      *string `json:"data"`
	Language  string  `json:"language"`
	Sign      string  `json:"sign"`
}

type blindIPDeepServer struct {
	server     *httptest.Server
	mu         sync.Mutex
	mode       blindIPDeepMode
	orderSeq   int
	instSeq    int64
	ordersByNo map[string]map[string]any
	ordersByRq map[string]map[string]any
	buyCalls   atomic.Int32
	renewCalls atomic.Int32
	infoCalls  atomic.Int32
}

func newBlindIPDeepServer(t *testing.T, apiKey, apiSecret string) *blindIPDeepServer {
	t.Helper()
	stub := &blindIPDeepServer{
		mode:       blindIPDeepNormal,
		instSeq:    81000,
		ordersByNo: make(map[string]map[string]any),
		ordersByRq: make(map[string]map[string]any),
	}

	aesKeyAndIV := func() ([]byte, []byte) {
		sum := sha256.Sum256([]byte(apiKey + apiSecret))
		hexHash := hex.EncodeToString(sum[:])
		return []byte(hexHash[:32]), []byte(hexHash[:16])
	}
	encrypt := func(plain string) string {
		key, iv := aesKeyAndIV()
		block, _ := aes.NewCipher(key)
		pad := block.BlockSize() - len(plain)%block.BlockSize()
		padded := append([]byte(plain), bytes.Repeat([]byte{byte(pad)}, pad)...)
		out := make([]byte, len(padded))
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, padded)
		return base64.StdEncoding.EncodeToString(out)
	}
	decrypt := func(b64 string) string {
		key, iv := aesKeyAndIV()
		raw, _ := base64.StdEncoding.DecodeString(b64)
		block, _ := aes.NewCipher(key)
		out := make([]byte, len(raw))
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, raw)
		pad := int(out[len(out)-1])
		return string(out[:len(out)-pad])
	}
	signParams := func(params map[string]string) string {
		keys := make([]string, 0, len(params))
		for k, v := range params {
			if v != "" {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, k := range keys {
			parts = append(parts, k+"="+params[k])
		}
		mac := hmac.New(sha256.New, []byte(apiKey))
		_, _ = mac.Write([]byte(strings.Join(parts, "&")))
		return hex.EncodeToString(mac.Sum(nil))
	}

	stub.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var env blindIPDeepEnvelope
		if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		dataForSign := ""
		if env.Data != nil {
			dataForSign = *env.Data
		}
		expectedSign := signParams(map[string]string{
			"key":       env.Key,
			"timestamp": strconv.FormatInt(env.Timestamp, 10),
			"nonce":     env.Nonce,
			"data":      dataForSign,
			"language":  env.Language,
		})
		if env.Sign != expectedSign {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"Success": false, "ErrCode": "10006", "ErrMsg": "Invalid signature"})
			return
		}
		bizPlain := ""
		if env.Data != nil && *env.Data != "" {
			bizPlain = decrypt(*env.Data)
		}

		ok, errCode, errMsg, resObj := stub.handle(r.URL.Path, bizPlain)
		var resData any
		if ok && resObj != nil {
			raw, _ := json.Marshal(resObj)
			resData = encrypt(string(raw))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Success": ok,
			"ErrCode": errCode,
			"ErrMsg":  errMsg,
			"ResData": resData,
		})
	}))
	t.Cleanup(stub.server.Close)
	return stub
}

func (s *blindIPDeepServer) SetMode(mode blindIPDeepMode) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode = mode
}

func (s *blindIPDeepServer) handle(path, bizPlain string) (bool, string, string, any) {
	var req map[string]any
	if bizPlain != "" {
		_ = json.Unmarshal([]byte(bizPlain), &req)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	switch path {
	case "/openApi/V2/StaticProxy/products":
		pt, _ := req["ProxyType"].(string)
		if strings.EqualFold(pt, "staticDataCenter") {
			return true, "0", "Success", []map[string]any{
				{
					"Id": "ipd-dc-jp-tyo", "AreaCode": "AP", "AreaName": "Asia Pacific",
					"CountryCode": "JP", "CountryName": "Japan", "CityCode": "TYO", "CityName": "Tokyo",
					"Price": "2.00", "Name": "JP Tokyo Datacenter", "ProxyType": "staticDataCenter", "Protocol": "socks5",
				},
			}
		}
		return true, "0", "Success", []map[string]any{
			{
				"Id": "ipd-res-us-lax", "AreaCode": "NA", "AreaName": "North America",
				"CountryCode": "US", "CountryName": "United States", "CityCode": "LA", "CityName": "Los Angeles",
				"Price": "3.00", "Name": "US Los Angeles Residential", "ProxyType": "staticResidential", "Protocol": "socks5",
			},
		}

	case "/openApi/V2/StaticProxy/package":
		pt, _ := req["ProxyType"].(string)
		if strings.EqualFold(pt, "staticDataCenter") {
			return true, "0", "Success", []map[string]any{
				{"Id": "30", "Name": "30 Days", "Type": "staticDataCenter", "Day": 30},
			}
		}
		return true, "0", "Success", []map[string]any{
			{"Id": "30", "Name": "30 Days", "Type": "staticResidential", "Day": 30},
			{"Id": "180", "Name": "180 Days", "Type": "staticResidential", "Day": 180},
		}

	case "/openApi/V2/PayOrder/MoneyBuyStaticIp":
		s.buyCalls.Add(1)
		if s.mode == blindIPDeepOutOfStock {
			return false, "50012", "当前城市库存不足", nil
		}
		s.orderSeq++
		orderNo := fmt.Sprintf("IPD-ORD-%03d", s.orderSeq)
		reqNo, _ := req["ReqOrderNo"].(string)
		countryCode, _ := req["CountryCode"].(string)
		cityCode, _ := req["CityCode"].(string)
		areaCode, _ := req["AreaCode"].(string)
		setmealID, _ := req["SetmealId"].(string)
		days := 30
		if setmealID == "180" {
			days = 180
		}
		qty := 1
		if rawNum, ok := req["Num"].(float64); ok && int(rawNum) > 0 {
			qty = int(rawNum)
		}
		now := time.Now().UTC().Truncate(time.Second)
		expire := now.Add(time.Duration(days) * 24 * time.Hour)
		ips := make([]map[string]any, 0, qty)
		for i := 0; i < qty; i++ {
			s.instSeq++
			ips = append(ips, map[string]any{
				"InstanceId":  s.instSeq,
				"AreaCode":    areaCode,
				"CountryCode": countryCode,
				"CityCode":    cityCode,
				"Host":        fmt.Sprintf("ipd-%d.node.test", s.instSeq),
				"Ip":          fmt.Sprintf("203.0.113.%d", s.instSeq%200+1),
				"Port":        "1080",
				"UserName":    fmt.Sprintf("ipd_u_%d", s.instSeq),
				"Password":    fmt.Sprintf("ipd_p_%d", s.instSeq),
				"Protocol":    "socks5",
				"Status":      1,
				"Mbps":        10,
				"CreateTime":  now.Format("2006-01-02 15:04:05"),
				"ExpireTime":  expire.Format("2006-01-02 15:04:05"),
			})
		}
		payload := map[string]any{
			"OrderNo":      orderNo,
			"ReqOrderNo":   reqNo,
			"OrderStatus":  1,
			"OrderPrice":   "3.00",
			"SuccessCount": qty,
			"IpInfos":      ips,
		}
		s.ordersByNo[orderNo] = payload
		s.ordersByRq[reqNo] = payload
		return true, "0", "Success", map[string]any{
			"OrderNo":     orderNo,
			"ReqOrderNo":  reqNo,
			"OrderStatus": 0,
		}

	case "/openApi/V2/PayOrder/info":
		s.infoCalls.Add(1)
		if s.mode == blindIPDeepTimeoutMiss {
			return false, "60001", "Data not found", nil
		}
		orderNo, _ := req["OrderNo"].(string)
		reqNo, _ := req["ReqOrderNo"].(string)
		if payload, ok := s.ordersByNo[orderNo]; ok {
			return true, "0", "Success", payload
		}
		if payload, ok := s.ordersByRq[reqNo]; ok {
			return true, "0", "Success", payload
		}
		return false, "60001", "Data not found", nil

	case "/openApi/V2/PayOrder/MoneyRenewStaticIp":
		s.renewCalls.Add(1)
		s.orderSeq++
		orderNo := fmt.Sprintf("IPD-RENEW-%03d", s.orderSeq)
		reqNo, _ := req["ReqOrderNo"].(string)
		return true, "0", "Success", map[string]any{
			"OrderNo":    orderNo,
			"ReqOrderNo": reqNo,
			"Status":     1,
		}

	default:
		return false, "60001", "unsupported path", nil
	}
}

type blindHeteroMode string

const (
	blindHeteroNormal          blindHeteroMode = "normal"
	blindHeteroOutOfStock      blindHeteroMode = "out_of_stock"
	blindHeteroPartialDelivery blindHeteroMode = "partial_delivery"
	blindHeteroRenewClosed     blindHeteroMode = "renew_closed"
)

type blindHeteroMockAdapter struct {
	mu               sync.Mutex
	mode             blindHeteroMode
	orderSeq         int
	instSeq          int
	ordersByOrderNo  map[string]*upstream.UpstreamOrderDetail
	ordersByReqNo    map[string]*upstream.UpstreamOrderDetail
	instancesByExtID map[string]*upstream.StaticIPItem
	createCalls      atomic.Int32
	renewCalls       atomic.Int32
}

var (
	_ upstream.Adapter                  = (*blindHeteroMockAdapter)(nil)
	_ upstream.StaticProxyProvider      = (*blindHeteroMockAdapter)(nil)
	_ upstream.StaticProxyImportCatalog = (*blindHeteroMockAdapter)(nil)
)

func newBlindHeteroMockAdapter() *blindHeteroMockAdapter {
	return &blindHeteroMockAdapter{
		mode:             blindHeteroNormal,
		ordersByOrderNo:  make(map[string]*upstream.UpstreamOrderDetail),
		ordersByReqNo:    make(map[string]*upstream.UpstreamOrderDetail),
		instancesByExtID: make(map[string]*upstream.StaticIPItem),
	}
}

func (m *blindHeteroMockAdapter) SetMode(mode blindHeteroMode) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mode = mode
}

func (m *blindHeteroMockAdapter) Capabilities() upstream.ProviderCapabilities {
	return upstream.ProviderCapabilities{
		SupportsCatalogSync:     false,
		SupportsRenew:           true,
		SupportsChangePassword:  true,
		SupportsChangeBandwidth: false,
		SupportsReplaceIP:       false,
		SupportsPerIPWhitelist:  true,
		SupportsCancelOrder:     false,
		SupportsWebhook:         false,
		IdempotentOnReqOrderNo:  true,
		SupportsLiveQuote:       true,
		SupportsLiveStock:       true,
		SupportsExpiredRenew:    false,
		RenewCutoffMinutes:      0,
		RenewScope:              "order",
		SupportsCustomPassword:  true,
	}
}

func (m *blindHeteroMockAdapter) Ping(_ context.Context) (*upstream.PingResult, error) {
	return &upstream.PingResult{SiteName: "HeteroSecondProvider", ProtocolVersion: "v1", Balance: "999.00", Currency: "USD"}, nil
}

func (m *blindHeteroMockAdapter) ListCategories(_ context.Context) (*upstream.CategoryListResult, error) {
	return &upstream.CategoryListResult{Supported: false}, nil
}

func (m *blindHeteroMockAdapter) ListProducts(_ context.Context, _ upstream.ListProductsOpts) (*upstream.ProductListResult, error) {
	return nil, upstream.ErrUpstreamCatalogSyncUnsupported
}

func (m *blindHeteroMockAdapter) GetProduct(_ context.Context, _ uint) (*upstream.UpstreamProduct, error) {
	return nil, upstream.ErrUpstreamCatalogSyncUnsupported
}

func (m *blindHeteroMockAdapter) DownloadImage(_ context.Context, _ string) (string, error) {
	return "", upstream.ErrUpstreamCatalogSyncUnsupported
}

func (m *blindHeteroMockAdapter) CancelOrder(_ context.Context, _ upstream.UpstreamOrderRef) error {
	return upstream.ErrUpstreamCancelNotAllowed
}

func (m *blindHeteroMockAdapter) ListStaticPackages(_ context.Context, _ string) ([]upstream.StaticProxyPackage, error) {
	return []upstream.StaticProxyPackage{
		{ID: "h-res-30", Name: "Res 30d", Type: "residential", DurationDays: 30},
		{ID: "h-res-180", Name: "Res 180d", Type: "residential", DurationDays: 180},
		{ID: "h-dc-30", Name: "DC 30d", Type: "datacenter", DurationDays: 30},
	}, nil
}

func (m *blindHeteroMockAdapter) ListStaticProducts(_ context.Context, _ string) ([]upstream.StaticProxyProduct, error) {
	return []upstream.StaticProxyProduct{
		{ID: "hp-us-lax", ProxyType: "residential", CountryCode: "US", CountryName: "United States", CityCode: "LAX", CityName: "Los Angeles", Protocol: "socks5", Price: "3.20", Currency: "USD"},
		{ID: "hp-uk-rand", ProxyType: "residential", CountryCode: "UK", CountryName: "United Kingdom", CityCode: "", CityName: "", Protocol: "socks5", Price: "3.50", Currency: "USD"},
		{ID: "hp-de-fra", ProxyType: "datacenter", CountryCode: "DE", CountryName: "Germany", CityCode: "FRA", CityName: "Frankfurt", Protocol: "http", Price: "2.20", Currency: "USD"},
	}, nil
}

func (m *blindHeteroMockAdapter) ListStaticAreas(_ context.Context, _ string) ([]upstream.StaticProxyAreaNode, error) {
	return []upstream.StaticProxyAreaNode{
		{Code: "US", Name: "United States", Level: 2, Children: []upstream.StaticProxyAreaNode{{Code: "LAX", Name: "Los Angeles", Level: 3}}},
		{Code: "DE", Name: "Germany", Level: 2, Children: []upstream.StaticProxyAreaNode{{Code: "FRA", Name: "Frankfurt", Level: 3}}},
	}, nil
}

func (m *blindHeteroMockAdapter) ListStaticOffers(_ context.Context) ([]upstream.StaticProxyOffer, error) {
	return []upstream.StaticProxyOffer{
		{
			Product: upstream.StaticProxyProduct{
				ID: "hp-us-lax", ProxyType: "residential", CountryCode: "US", CountryName: "United States",
				CityCode: "LAX", CityName: "Los Angeles", Protocol: "socks5", Price: "3.20", Currency: "USD",
				ProviderMeta: jsonmap.JSON{"offer_key": "hetero:US:LAX:30d", "plan_id": "h-res-30", "stock_status": "in_stock"},
			},
			Package:    upstream.StaticProxyPackage{ID: "h-res-30", Name: "Res 30d", Type: "residential", DurationDays: 30},
			Mbps:       0,
			QuoteBasis: "live",
		},
		{
			Product: upstream.StaticProxyProduct{
				ID: "hp-uk-rand", ProxyType: "residential", CountryCode: "UK", CountryName: "United Kingdom",
				CityCode: "", CityName: "", Protocol: "socks5", Price: "3.50", Currency: "USD",
				ProviderMeta: jsonmap.JSON{"offer_key": "hetero:UK:RANDOM:30d", "plan_id": "h-res-30", "stock_status": "in_stock"},
			},
			Package:    upstream.StaticProxyPackage{ID: "h-res-30", Name: "Res 30d", Type: "residential", DurationDays: 30},
			Mbps:       0,
			QuoteBasis: "live",
		},
		{
			Product: upstream.StaticProxyProduct{
				ID: "hp-de-fra", ProxyType: "datacenter", CountryCode: "DE", CountryName: "Germany",
				CityCode: "FRA", CityName: "Frankfurt", Protocol: "http", Price: "2.20", Currency: "USD",
				ProviderMeta: jsonmap.JSON{"offer_key": "hetero:DE:FRA:30d", "plan_id": "h-dc-30", "stock_status": "in_stock"},
			},
			Package:    upstream.StaticProxyPackage{ID: "h-dc-30", Name: "DC 30d", Type: "datacenter", DurationDays: 30},
			Mbps:       0,
			QuoteBasis: "live",
		},
	}, nil
}

func (m *blindHeteroMockAdapter) CreateOrder(_ context.Context, req upstream.CreateUpstreamOrderReq) (*upstream.CreateUpstreamOrderResp, error) {
	m.createCalls.Add(1)
	reqNo := strings.TrimSpace(req.DownstreamOrderNo)
	if reqNo == "" {
		return &upstream.CreateUpstreamOrderResp{OK: false, ErrorCode: "invalid_request", ErrorMessage: "downstream_order_no required"}, nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, ok := m.ordersByReqNo[reqNo]; ok {
		return &upstream.CreateUpstreamOrderResp{
			OK: true, OrderNo: existing.OrderNo, Status: existing.Status, Amount: existing.Amount, Currency: existing.Currency,
		}, nil
	}

	if m.mode == blindHeteroOutOfStock {
		return &upstream.CreateUpstreamOrderResp{OK: false, ErrorCode: "product_out_of_stock", ErrorMessage: "heterogeneous pool exhausted"}, nil
	}

	countryCode := readBlindSpecString(req.UpstreamSpec, "country_code")
	cityCode := readBlindSpecString(req.UpstreamSpec, "city_code")
	proxyType := readBlindSpecString(req.UpstreamSpec, "proxy_type")
	if proxyType == "" {
		proxyType = "residential"
	}
	durationDays := readBlindSpecInt(req.UpstreamSpec, "duration_days")
	if durationDays <= 0 {
		durationDays = 30
	}
	qty := req.Quantity
	if qty <= 0 {
		qty = 1
	}

	m.orderSeq++
	orderNo := fmt.Sprintf("HETERO-ORD-%03d", m.orderSeq)
	now := time.Now().UTC().Truncate(time.Second)
	expire := now.Add(time.Duration(durationDays) * 24 * time.Hour)

	if m.mode == blindHeteroPartialDelivery {
		m.instSeq++
		activeID := fmt.Sprintf("hetero-inst-%d", m.instSeq)
		activeItem := upstream.StaticIPItem{
			ExternalInstanceID: activeID,
			ProxyType:          proxyType,
			AreaCode:           "",
			CountryCode:        countryCode,
			CityCode:           cityCode,
			Host:               fmt.Sprintf("het-%d.proxy.test", m.instSeq),
			ExitIP:             fmt.Sprintf("198.51.100.%d", m.instSeq),
			Port:               "1080",
			Username:           fmt.Sprintf("het_u_%d", m.instSeq),
			Password:           fmt.Sprintf("het_p_%d", m.instSeq),
			Protocol:           "socks5",
			Status:             "active",
			Mbps:               0,
			ActivatedAt:        &now,
			ExpireAt:           &expire,
		}
		itemCopy := activeItem
		m.instancesByExtID[activeID] = &itemCopy

		m.instSeq++
		failedItem := upstream.StaticIPItem{
			ExternalInstanceID: fmt.Sprintf("hetero-inst-%d", m.instSeq),
			ProxyType:          proxyType,
			AreaCode:           "",
			CountryCode:        countryCode,
			CityCode:           cityCode,
			Protocol:           "socks5",
			Status:             "failed",
			Mbps:               0,
		}
		detail := &upstream.UpstreamOrderDetail{
			OrderNo:       orderNo,
			Status:        "partial_failed",
			Amount:        "4.40",
			Currency:      "USD",
			ExpectedCount: qty,
			SuccessCount:  1,
			FailedCount:   qty - 1,
			StaticIPs:     []upstream.StaticIPItem{activeItem, failedItem},
		}
		m.ordersByOrderNo[orderNo] = detail
		m.ordersByReqNo[reqNo] = detail
		return &upstream.CreateUpstreamOrderResp{OK: true, OrderNo: orderNo, Status: "processing", Amount: detail.Amount, Currency: "USD"}, nil
	}

	items := make([]upstream.StaticIPItem, 0, qty)
	for i := 0; i < qty; i++ {
		m.instSeq++
		extID := fmt.Sprintf("hetero-inst-%d", m.instSeq)
		item := upstream.StaticIPItem{
			ExternalInstanceID: extID,
			ProxyType:          proxyType,
			AreaCode:           "",
			CountryCode:        countryCode,
			CityCode:           cityCode,
			Host:               fmt.Sprintf("het-%d.proxy.test", m.instSeq),
			ExitIP:             fmt.Sprintf("198.51.100.%d", m.instSeq),
			Port:               "1080",
			Username:           fmt.Sprintf("het_u_%d", m.instSeq),
			Password:           fmt.Sprintf("het_p_%d", m.instSeq),
			Protocol:           "socks5",
			Status:             "active",
			Mbps:               0,
			ActivatedAt:        &now,
			ExpireAt:           &expire,
		}
		itemCopy := item
		m.instancesByExtID[extID] = &itemCopy
		items = append(items, item)
	}
	detail := &upstream.UpstreamOrderDetail{
		OrderNo:       orderNo,
		Status:        "delivered",
		Amount:        "3.20",
		Currency:      "USD",
		ExpectedCount: qty,
		SuccessCount:  qty,
		FailedCount:   0,
		Fulfillment:   upstream.FormatStaticIPFulfillment(items, &now),
		StaticIPs:     items,
	}
	m.ordersByOrderNo[orderNo] = detail
	m.ordersByReqNo[reqNo] = detail
	return &upstream.CreateUpstreamOrderResp{OK: true, OrderNo: orderNo, Status: "completed", Amount: detail.Amount, Currency: "USD"}, nil
}

func (m *blindHeteroMockAdapter) GetOrder(_ context.Context, ref upstream.UpstreamOrderRef) (*upstream.UpstreamOrderDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var detail *upstream.UpstreamOrderDetail
	if orderNo := strings.TrimSpace(ref.OrderNo); orderNo != "" {
		detail = m.ordersByOrderNo[orderNo]
	}
	if detail == nil && strings.TrimSpace(ref.DownstreamOrderNo) != "" {
		detail = m.ordersByReqNo[strings.TrimSpace(ref.DownstreamOrderNo)]
	}
	if detail == nil {
		return nil, errors.New("hetero mock order not found")
	}
	cp := *detail
	cp.StaticIPs = slices.Clone(detail.StaticIPs)
	return &cp, nil
}

func (m *blindHeteroMockAdapter) FindOrderByReqNo(_ context.Context, req upstream.ReconcileOrderReq) (*upstream.UpstreamOrderDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	detail := m.ordersByReqNo[strings.TrimSpace(req.ReqOrderNo)]
	if detail == nil {
		return nil, nil
	}
	cp := *detail
	cp.StaticIPs = slices.Clone(detail.StaticIPs)
	return &cp, nil
}

func (m *blindHeteroMockAdapter) RenewStaticIPs(_ context.Context, req upstream.RenewStaticIPReq) (*upstream.CreateUpstreamOrderResp, error) {
	m.renewCalls.Add(1)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.mode == blindHeteroRenewClosed {
		return &upstream.CreateUpstreamOrderResp{OK: false, ErrorCode: "renew_window_closed", ErrorMessage: "renew window closed"}, nil
	}
	m.orderSeq++
	return &upstream.CreateUpstreamOrderResp{
		OK: true, OrderNo: fmt.Sprintf("HETERO-RENEW-%03d", m.orderSeq), Status: "completed", Amount: "3.20", Currency: "USD",
	}, nil
}

func (m *blindHeteroMockAdapter) GetStaticIP(_ context.Context, externalInstanceID string) (*upstream.StaticIPItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inst, ok := m.instancesByExtID[strings.TrimSpace(externalInstanceID)]
	if !ok {
		return nil, fmt.Errorf("instance %s not found", externalInstanceID)
	}
	cp := *inst
	return &cp, nil
}

func (m *blindHeteroMockAdapter) RegenerateStaticCredentials(_ context.Context, externalInstanceID string) (*upstream.StaticProxyCredentials, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inst, ok := m.instancesByExtID[strings.TrimSpace(externalInstanceID)]
	if !ok {
		return nil, fmt.Errorf("instance %s not found", externalInstanceID)
	}
	inst.Password = "rotated-hetero-pass"
	return &upstream.StaticProxyCredentials{Password: inst.Password}, nil
}

func (m *blindHeteroMockAdapter) ChangeBandwidth(_ context.Context, _ upstream.ChangeBandwidthReq) (*upstream.CreateUpstreamOrderResp, error) {
	return nil, errors.New("bandwidth change unsupported")
}

type blindProviderRouter struct {
	connSvc      *siteconnectionapp.Service
	heteroConnID uint
	heteroMock   *blindHeteroMockAdapter
}

func (r *blindProviderRouter) GetByID(id uint) (*siteconnectiondomain.Connection, error) {
	return r.connSvc.GetByID(id)
}

func (r *blindProviderRouter) GetAdapter(conn *siteconnectiondomain.Connection) (upstream.Adapter, error) {
	if conn != nil && conn.ID == r.heteroConnID {
		return r.heteroMock, nil
	}
	return r.connSvc.GetAdapter(conn)
}

func (r *blindProviderRouter) EnsureStaticProxyConnection(connectionID uint) (*staticipsupplycontract.ConnectionSummary, error) {
	conn, err := r.connSvc.GetByID(connectionID)
	if err != nil {
		return nil, err
	}
	if conn == nil {
		return nil, staticipsupplycontract.ErrConnectionNotFound
	}
	adapter, err := r.GetAdapter(conn)
	if err != nil {
		return nil, err
	}
	if _, ok := adapter.(upstream.StaticProxyProvider); !ok {
		return nil, staticipsupplycontract.ErrConnectionUnsupported
	}
	return toSupplyConnSummary(conn), nil
}

func (r *blindProviderRouter) GetConnectionSummary(connectionID uint) (*staticipsupplycontract.ConnectionSummary, error) {
	conn, err := r.connSvc.GetByID(connectionID)
	if err != nil || conn == nil {
		return nil, err
	}
	return toSupplyConnSummary(conn), nil
}

func (r *blindProviderRouter) ListConnectionSummariesByIDs(ids []uint) (map[uint]staticipsupplycontract.ConnectionSummary, error) {
	out := make(map[uint]staticipsupplycontract.ConnectionSummary, len(ids))
	for _, id := range ids {
		conn, err := r.connSvc.GetByID(id)
		if err != nil {
			return nil, err
		}
		if conn != nil {
			out[conn.ID] = *toSupplyConnSummary(conn)
		}
	}
	return out, nil
}

func (r *blindProviderRouter) ListStaticOffers(ctx context.Context, connectionID uint) ([]upstream.StaticProxyOffer, error) {
	conn, err := r.connSvc.GetByID(connectionID)
	if err != nil {
		return nil, err
	}
	if conn == nil {
		return nil, staticipsupplycontract.ErrConnectionNotFound
	}
	adapter, err := r.GetAdapter(conn)
	if err != nil {
		return nil, err
	}
	catalog, ok := adapter.(upstream.StaticProxyImportCatalog)
	if !ok {
		return nil, staticipsupplycontract.ErrConnectionUnsupported
	}
	return catalog.ListStaticOffers(ctx)
}

func toSupplyConnSummary(conn *siteconnectiondomain.Connection) *staticipsupplycontract.ConnectionSummary {
	return &staticipsupplycontract.ConnectionSummary{
		ID:                 conn.ID,
		Name:               conn.Name,
		Protocol:           conn.Protocol,
		Status:             conn.Status,
		ExchangeRate:       conn.ExchangeRate,
		PriceMarkupPercent: conn.PriceMarkupPercent,
		PriceRoundingMode:  conn.PriceRoundingMode,
		ExtraConfig:        conn.ExtraConfig,
		AllowNewPurchase:   conn.AllowNewPurchase,
		AllowRenew:         conn.AllowRenew,
	}
}

type blindRouteResolverAdapter struct {
	supply *staticipsupplyapp.Service
}

func (a blindRouteResolverAdapter) ResolvePurchaseRoute(localSKUID uint, excludeConnectionIDs []uint) (*procurementcontract.PurchaseRouteSpec, bool, error) {
	spec, owned, err := a.supply.ResolvePurchaseRoute(localSKUID, excludeConnectionIDs)
	if errors.Is(err, staticipsupplycontract.ErrNoHealthyStaticIPRoute) {
		err = procurementcontract.ErrNoHealthyStaticIPRoute
	}
	if spec == nil {
		return nil, owned, err
	}
	return &procurementcontract.PurchaseRouteSpec{
		RouteID:          spec.RouteID,
		LocalProductID:   spec.LocalProductID,
		LocalSKUID:       spec.LocalSKUID,
		ProductLineID:    spec.ProductLineID,
		ProductLineCode:  spec.ProductLineCode,
		ConnectionID:     spec.ConnectionID,
		ProviderOfferKey: spec.ProviderOfferKey,
		RenewSpecKey:     spec.RenewSpecKey,
		UpstreamSpec:     spec.UpstreamSpec,
	}, owned, err
}

func (a blindRouteResolverAdapter) RecordRouteFailure(routeID uint, failureCode string) error {
	return a.supply.RecordRouteFailure(routeID, failureCode)
}

type blindFlakyRefundPort struct {
	mu       sync.Mutex
	refunder *orderwiring.AutoRefunder
	failNext int
	calls    []procurementcontract.AutoRefundInput
}

func (p *blindFlakyRefundPort) SetFailNext(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.failNext = n
}

func (p *blindFlakyRefundPort) CallCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.calls)
}

func (p *blindFlakyRefundPort) RefundProcurementFailure(input procurementcontract.AutoRefundInput) error {
	p.mu.Lock()
	p.calls = append(p.calls, input)
	shouldFail := false
	if p.failNext > 0 {
		p.failNext--
		shouldFail = true
	}
	p.mu.Unlock()
	if shouldFail {
		return errors.New("simulated transient wallet refund failure")
	}
	_, err := p.refunder.RefundProcurementFailure(orderwiring.AutoRefundInput{
		OrderID:     input.OrderID,
		FailedCount: input.FailedCount,
		TotalCount:  input.TotalCount,
		Reference:   input.Reference,
		Remark:      input.Remark,
	})
	return err
}

type blindCaptureQueue struct {
	mu      sync.Mutex
	submits []uint
	polls   []uint
}

func (q *blindCaptureQueue) EnqueueSubmit(procurementOrderID uint, _ time.Duration) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.submits = append(q.submits, procurementOrderID)
	return nil
}

func (q *blindCaptureQueue) EnqueuePoll(procurementOrderID uint, _ time.Duration) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.polls = append(q.polls, procurementOrderID)
	return nil
}

type blindCaptureNotifier struct {
	mu       sync.Mutex
	messages []string
}

func (n *blindCaptureNotifier) NotifyFailure(_ *procurementdomain.Order, message string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.messages = append(n.messages, message)
	return nil
}

type blindNoopSitemapCache struct{}

func (blindNoopSitemapCache) GetString(context.Context, string) (string, error) { return "", nil }
func (blindNoopSitemapCache) SetString(context.Context, string, string, time.Duration) error {
	return nil
}

type blindExpireMinutesReader struct{ minutes int }

func (r blindExpireMinutesReader) GetOrderPaymentExpireMinutes(defaultValue int) (int, error) {
	if r.minutes > 0 {
		return r.minutes, nil
	}
	return defaultValue, nil
}

type blindTimeoutQueue struct{}

func (blindTimeoutQueue) EnqueueOrderTimeoutCancel(_ queue.OrderTimeoutCancelPayload, _ time.Duration) error {
	return nil
}

func readBlindSpecString(spec jsonmap.JSON, key string) string {
	if raw, ok := spec[key]; ok {
		if s, ok := raw.(string); ok {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func readBlindSpecInt(spec jsonmap.JSON, key string) int {
	if raw, ok := spec[key]; ok {
		switch v := raw.(type) {
		case int:
			return v
		case int64:
			return int(v)
		case float64:
			return int(v)
		}
	}
	return 0
}

func TestHeterogeneousSecondProviderBlindFlow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Cleanup(upstream.SetRequestPacing(0, 0))

	origLogger := logger.L
	logger.L = zap.NewNop()
	t.Cleanup(func() { logger.L = origLogger })

	prevDB := gormdb.DB
	dbPath := filepath.Join(t.TempDir(), "blind_flow.db")
	if err := gormdb.InitDB("sqlite", dbPath, gormdb.DBPoolConfig{
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	}, "release"); err != nil {
		t.Fatalf("gormdb.InitDB sqlite: %v", err)
	}
	db := gormdb.DB
	db.Logger = gormlogger.Default.LogMode(gormlogger.Silent)
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		gormdb.DB = prevDB
	})

	if err := migrations.AutoMigrate(); err != nil {
		t.Fatalf("migrations.AutoMigrate: %v", err)
	}

	ipdeepStub := newBlindIPDeepServer(t, "blind-ipd-key", "blind-ipd-secret")
	heteroMock := newBlindHeteroMockAdapter()

	connRepo := siteconnectiongormstore.New(db)
	connSvc := siteconnectionapp.NewService(connRepo, "blind-flow-app-secret-key", t.TempDir())
	trueVal := true
	connIPDeep, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:               "IPDeepPrimary",
		BaseURL:            ipdeepStub.server.URL,
		ApiKey:             "blind-ipd-key",
		ApiSecret:          "blind-ipd-secret",
		Protocol:           constants.ConnectionProtocolIPDeep,
		ExchangeRate:       7.0,
		PriceMarkupPercent: 50,
		PriceRoundingMode:  "none",
		AllowNewPurchase:   &trueVal,
		AllowRenew:         &trueVal,
	})
	if err != nil {
		t.Fatalf("create IPDEEP connection: %v", err)
	}
	if err := connSvc.SetStatus(connIPDeep.ID, constants.ConnectionStatusActive); err != nil {
		t.Fatalf("activate IPDEEP connection: %v", err)
	}

	connHetero := &siteconnectiondomain.Connection{
		Name:               "HeteroSecondProvider",
		BaseURL:            "https://hetero.mock.invalid",
		ApiKey:             "hetero-key",
		ApiSecret:          "hetero-secret",
		Protocol:           blindHeteroProtocol,
		Status:             constants.ConnectionStatusActive,
		RetryMax:           3,
		RetryIntervals:     "[1,2,5]",
		ExchangeRate:       decimal.NewFromFloat(7.0),
		PriceMarkupPercent: decimal.NewFromFloat(40),
		PriceRoundingMode:  "none",
		AllowNewPurchase:   true,
		AllowRenew:         true,
	}
	if err := db.Create(connHetero).Error; err != nil {
		t.Fatalf("create heterogeneous connection: %v", err)
	}

	providerRouter := &blindProviderRouter{
		connSvc:      connSvc,
		heteroConnID: connHetero.ID,
		heteroMock:   heteroMock,
	}

	settingRepo := settingsgormstore.New(db)
	settingSvc := settingsapp.NewService(settingRepo)

	supplyStore := staticipsupplygormstore.New(db)
	supplySvc := staticipsupplyapp.NewService(staticipsupplyapp.Options{
		Repository:       supplyStore,
		Settings:         settingRepo,
		CurrencyProvider: settingSvc,
		ProviderGateway:  providerRouter,
	})

	orderStore := ordergormstore.New(db, blindGuestSecret)
	walletStore := walletgormstore.New(db)
	walletSvc := walletapp.NewService(walletapp.Options{
		Repository:   walletStore,
		Transactions: walletStore,
	})
	userStore := usergormstore.New(db)
	refundSvc := orderrefund.New(
		orderStore,
		userStore,
		affiliateapp.NewService(affiliategormstore.New(db), nil, nil, nil, nil, nil),
		settingSvc,
		walletSvc,
		paymentgormstore.New(db, blindGuestSecret),
	)
	refundPort := &blindFlakyRefundPort{
		refunder: orderwiring.NewAutoRefunder(orderStore, refundSvc),
	}

	staticIPStore := staticipgormstore.New(db)
	staticIPSvc := staticipapp.NewService(staticipapp.Options{
		Instances:        staticIPStore,
		RenewPlans:       staticIPStore.RenewPlans(),
		Bindings:         staticIPStore,
		ProviderGateway:  staticipprovider.New(providerRouter),
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: settingSvc,
		Operations:       staticIPStore,
		OrderCreator: staticiporderadapter.New(
			staticIPStore,
			blindExpireMinutesReader{minutes: 20},
			15,
			blindTimeoutQueue{},
		),
	})

	queueCap := &blindCaptureQueue{}
	notifier := &blindCaptureNotifier{}
	procSvc := procurementapp.NewService(procurementapp.Options{
		Repository:            procurementgormstore.New(db),
		Orders:                procurementorder.New(orderStore),
		ProductMappings:       procurementmapping.NewProducts(mappinggormstore.NewMappingStore(db)),
		SKUMappings:           procurementmapping.NewSKUs(mappinggormstore.NewSKUMappingStore(db)),
		Connections:           procurementupstream.New(providerRouter),
		Queue:                 queueCap,
		OrderLifecycle:        procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
		OperationResolver:     staticIPSvc,
		PurchaseRouteResolver: blindRouteResolverAdapter{supply: supplySvc},
		OrderRefund:           refundPort,
		FulfillmentHook:       staticIPSvc,
		Notifications:         notifier,
	})

	productStore := productgormstore.NewProductStore(db)
	categoryStore := categorygormstore.NewCategoryStore(db)
	productServices := catalogproductbootstrap.New(catalogproductbootstrap.Dependencies{
		Products:          productStore,
		SKUs:              productgormstore.NewSKUStore(db),
		CardSecrets:       cardsecretgormstore.New(db),
		CardSecretBatches: cardsecretgormstore.NewBatch(db),
		Categories:        categoryStore,
		MemberLevelPrices: memberlevelgormstore.NewPriceStore(db),
		UserPrices:        memberlevelgormstore.NewUserPriceStore(db),
		Carts:             cartgormstore.New(db),
		ProductMappings:   mappinggormstore.NewMappingStore(db),
		Orders:            orderStore,
		PaymentChannels:   paymentgormstore.NewChannelStore(db),
	})
	resellerRepo := resellergormstore.New(db)
	sitemapSvc, err := sitemapapp.NewService(
		sitemapcatalog.New(productStore, categoryStore),
		sitemapcontract.PublishedPostReaderFunc(func(context.Context, int) ([]sitemapcontract.PublishedPost, error) {
			return nil, nil
		}),
		blindNoopSitemapCache{},
	)
	if err != nil {
		t.Fatalf("init sitemap service: %v", err)
	}

	buyer := &userdomain.User{
		Email:        "blind-flow-buyer@example.test",
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    time.Now().UTC(),
		UpdatedAt:    time.Now().UTC(),
	}
	if err := db.Create(buyer).Error; err != nil {
		t.Fatalf("create buyer: %v", err)
	}

	createPaidOrder := func(t *testing.T, orderNo string, productID, skuID uint, qty int, unitPrice string) *orderdomain.Order {
		t.Helper()
		paidAt := time.Now().UTC()
		unit := decimal.RequireFromString(unitPrice)
		total := unit.Mul(decimal.NewFromInt(int64(qty))).Round(2)
		ord := &orderdomain.Order{
			OrderNo:        orderNo,
			UserID:         buyer.ID,
			Status:         constants.OrderStatusPaid,
			Currency:       "CNY",
			OriginalAmount: money.FromDecimal(total),
			TotalAmount:    money.FromDecimal(total),
			PaidAt:         &paidAt,
		}
		if err := db.Create(ord).Error; err != nil {
			t.Fatalf("create order %s: %v", orderNo, err)
		}
		if err := db.Create(&orderdomain.OrderItem{
			OrderID:         ord.ID,
			ProductID:       productID,
			SKUID:           skuID,
			Quantity:        qty,
			FulfillmentType: constants.FulfillmentTypeUpstream,
			TitleJSON:       jsonmap.JSON{"zh-CN": "静态 IP " + orderNo},
			UnitPrice:       money.FromDecimal(unit),
			TotalPrice:      money.FromDecimal(total),
		}).Error; err != nil {
			t.Fatalf("create order item %s: %v", orderNo, err)
		}
		return ord
	}

	walletBalance := func(t *testing.T) decimal.Decimal {
		t.Helper()
		acct, err := walletStore.GetAccountByUserID(buyer.ID)
		if err != nil {
			t.Fatalf("get wallet account: %v", err)
		}
		if acct == nil {
			return decimal.Zero
		}
		return acct.Balance.Decimal
	}

	var (
		resSharedLine  *staticipsupplycontract.ProductLineAdminView
		dcIPDeepLine   *staticipsupplycontract.ProductLineAdminView
		dcHeteroLine   *staticipsupplycontract.ProductLineAdminView
		skuRes30       *productdomain.ProductSKU
		skuRes180      *productdomain.ProductSKU
		skuDCIPDeep30  *productdomain.ProductSKU
		skuDCHetero30  *productdomain.ProductSKU
		routeIPDeep180 *staticipsupplydomain.SKURoute
		routeIPDeep30  *staticipsupplydomain.SKURoute
		routeHetero30  *staticipsupplydomain.SKURoute
		instHetero     *staticipdomain.Instance
		instIPDeep     *staticipdomain.Instance
		planIPDeep30   staticipdomain.RenewPlan
	)

	if !t.Run("phase1_dual_provider_mount_and_public_catalog_secret_isolation", func(t *testing.T) {
		gotCaps := heteroMock.Capabilities()
		if gotCaps.RenewScope != "order" ||
			!gotCaps.SupportsPerIPWhitelist ||
			!gotCaps.SupportsCustomPassword ||
			!gotCaps.SupportsLiveQuote ||
			!gotCaps.SupportsLiveStock ||
			gotCaps.RenewCutoffMinutes != 0 ||
			gotCaps.SupportsExpiredRenew {
			t.Fatalf("heterogeneous mock capabilities mismatch: %+v", gotCaps)
		}
		if prodCaps := upstream.ProtocolCapabilities(blindHeteroProtocol); prodCaps != (upstream.ProviderCapabilities{}) {
			t.Fatalf("production ProtocolCapabilities must not register mock protocol, got %+v", prodCaps)
		}

		var err error
		resSharedLine, err = supplySvc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
			Code:          "res_shared",
			ProxyCategory: "residential",
			Name:          jsonmap.JSON{"zh-CN": "静态住宅专线", "zh-TW": "靜態住宅專線", "en-US": "Static Residential"},
			SortOrder:     10,
		})
		if err != nil {
			t.Fatalf("create res_shared line: %v", err)
		}
		dcIPDeepLine, err = supplySvc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
			Code:          "dc_std",
			ProxyCategory: "datacenter",
			Name:          jsonmap.JSON{"zh-CN": "静态机房标准线", "zh-TW": "靜態機房標準線", "en-US": "Static Datacenter A"},
			SortOrder:     20,
		})
		if err != nil {
			t.Fatalf("create dc_std line: %v", err)
		}
		dcHeteroLine, err = supplySvc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
			Code:          "dc_shield",
			ProxyCategory: "datacenter",
			Name:          jsonmap.JSON{"zh-CN": "静态机房高防线", "zh-TW": "靜態機房高防線", "en-US": "Static Datacenter B"},
			SortOrder:     30,
		})
		if err != nil {
			t.Fatalf("create dc_shield line: %v", err)
		}
		if _, err := supplySvc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
			Code:          "disabled_line",
			ProxyCategory: "mobile",
			Name:          jsonmap.JSON{"zh-CN": "停用线路", "zh-TW": "停用線路", "en-US": "Disabled Line"},
			Status:        staticipsupplydomain.ProductLineStatusDisabled,
			SortOrder:     99,
		}); err != nil {
			t.Fatalf("create disabled line: %v", err)
		}

		ctx := context.Background()
		syncIPDRes, err := supplySvc.SyncOffers(ctx, staticipsupplycontract.SyncOffersInput{
			ConnectionID:    connIPDeep.ID,
			ProductLineID:   resSharedLine.ID,
			DefaultPriority: 10,
		})
		if err != nil || syncIPDRes.CreatedSKUs != 2 || syncIPDRes.CreatedRoutes != 2 {
			t.Fatalf("sync IPDEEP residential offers: res=%+v err=%v", syncIPDRes, err)
		}
		syncIPDDC, err := supplySvc.SyncOffers(ctx, staticipsupplycontract.SyncOffersInput{
			ConnectionID:    connIPDeep.ID,
			ProductLineID:   dcIPDeepLine.ID,
			DefaultPriority: 10,
		})
		if err != nil || syncIPDDC.CreatedSKUs != 1 || syncIPDDC.CreatedRoutes != 1 {
			t.Fatalf("sync IPDEEP datacenter offers: res=%+v err=%v", syncIPDDC, err)
		}

		syncHetRes, err := supplySvc.SyncOffers(ctx, staticipsupplycontract.SyncOffersInput{
			ConnectionID:    connHetero.ID,
			ProductLineID:   resSharedLine.ID,
			DefaultPriority: 20,
		})
		if err != nil || syncHetRes.CreatedSKUs != 2 || syncHetRes.CreatedRoutes != 2 {
			t.Fatalf("sync hetero residential offers: res=%+v err=%v", syncHetRes, err)
		}
		syncHetDC, err := supplySvc.SyncOffers(ctx, staticipsupplycontract.SyncOffersInput{
			ConnectionID:    connHetero.ID,
			ProductLineID:   dcHeteroLine.ID,
			DefaultPriority: 10,
		})
		if err != nil || syncHetDC.CreatedSKUs != 1 || syncHetDC.CreatedRoutes != 1 {
			t.Fatalf("sync hetero datacenter offers: res=%+v err=%v", syncHetDC, err)
		}

		skuRes30, err = supplyStore.GetSKUByProductAndCode(resSharedLine.LocalProductID, "US-LAX-10M-30D")
		if err != nil || skuRes30 == nil {
			t.Fatalf("load US-LAX-10M-30D sku: sku=%v err=%v", skuRes30, err)
		}
		skuRes180, err = supplyStore.GetSKUByProductAndCode(resSharedLine.LocalProductID, "US-LAX-10M-180D")
		if err != nil || skuRes180 == nil {
			t.Fatalf("load US-LAX-10M-180D sku: sku=%v err=%v", skuRes180, err)
		}
		skuDCIPDeep30, err = supplyStore.GetSKUByProductAndCode(dcIPDeepLine.LocalProductID, "JP-TYO-10M-30D")
		if err != nil || skuDCIPDeep30 == nil {
			t.Fatalf("load JP-TYO-10M-30D sku: sku=%v err=%v", skuDCIPDeep30, err)
		}
		skuDCHetero30, err = supplyStore.GetSKUByProductAndCode(dcHeteroLine.LocalProductID, "DE-FRA-30D")
		if err != nil || skuDCHetero30 == nil {
			t.Fatalf("load DE-FRA-30D sku: sku=%v err=%v", skuDCHetero30, err)
		}

		bakPrio := 20
		bakPrice30 := decimal.RequireFromString("3.20")
		bakPrice180 := decimal.RequireFromString("19.20")
		routeHetero30, err = supplySvc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
			LocalSKUID:       skuRes30.ID,
			ConnectionID:     connHetero.ID,
			ProviderOfferKey: "hetero:backup:US:LAX:30d",
			RenewSpecKey:     "res_shared:US:LAX:10m",
			ProviderSpec: jsonmap.JSON{
				"proxy_type":    "residential",
				"country_code":  "US",
				"city_code":     "LAX",
				"plan_id":       "h-res-30",
				"duration_days": 30,
			},
			UpstreamPrice:    &bakPrice30,
			UpstreamCurrency: "USD",
			Priority:         &bakPrio,
			RouteStatus:      staticipsupplydomain.RouteStatusActive,
		})
		if err != nil {
			t.Fatalf("mount hetero backup route on 30d SKU: %v", err)
		}
		if _, err := supplySvc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
			LocalSKUID:       skuRes180.ID,
			ConnectionID:     connHetero.ID,
			ProviderOfferKey: "hetero:backup:US:LAX:180d",
			RenewSpecKey:     "res_shared:US:LAX:10m",
			ProviderSpec: jsonmap.JSON{
				"proxy_type":    "residential",
				"country_code":  "US",
				"city_code":     "LAX",
				"plan_id":       "h-res-180",
				"duration_days": 180,
			},
			UpstreamPrice:    &bakPrice180,
			UpstreamCurrency: "USD",
			Priority:         &bakPrio,
			RouteStatus:      staticipsupplydomain.RouteStatusActive,
		}); err != nil {
			t.Fatalf("mount hetero backup route on 180d SKU: %v", err)
		}

		routes30, err := supplyStore.ListRoutesBySKUID(skuRes30.ID)
		if err != nil || len(routes30) != 2 {
			t.Fatalf("expected 2 routes on skuRes30, got %d err=%v", len(routes30), err)
		}
		routeIPDeep30 = &routes30[0]
		routes180, err := supplyStore.ListRoutesBySKUID(skuRes180.ID)
		if err != nil || len(routes180) != 2 {
			t.Fatalf("expected 2 routes on skuRes180, got %d err=%v", len(routes180), err)
		}
		routeIPDeep180 = &routes180[0]

		router := gin.New()
		pubGroup := router.Group("/api/v1/public")
		staticipsupplyhttp.RegisterPublicRoutes(pubGroup, staticipsupplyhttp.NewPublicHandler(supplySvc, nil))

		req := httptest.NewRequest(http.MethodGet, "/api/v1/public/static-ips/catalog", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/v1/public/static-ips/catalog status=%d body=%s", rec.Code, rec.Body.String())
		}

		rawJSON := rec.Body.String()
		for _, secret := range []string{
			"connection_id",
			"upstream_price",
			"upstream_currency",
			"provider_offer_key",
			"provider_spec",
			"IPDeepPrimary",
			"HeteroSecondProvider",
			"ipdeep",
			blindHeteroProtocol,
			"disabled_line",
		} {
			if strings.Contains(strings.ToLower(rawJSON), strings.ToLower(secret)) {
				t.Fatalf("public catalog leaked forbidden secret %q: %s", secret, rawJSON)
			}
		}

		var env struct {
			StatusCode int                                  `json:"status_code"`
			Data       staticipsupplycontract.PublicCatalog `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env.StatusCode != 0 {
			t.Fatalf("unmarshal public catalog: err=%v status=%d", err, env.StatusCode)
		}
		if len(env.Data.ProductLines) != 3 {
			t.Fatalf("expected 3 active product lines, got %d", len(env.Data.ProductLines))
		}
		foundGBRandom := false
		for _, c := range env.Data.ProductLines[0].Countries {
			if c.Code == "GB" && len(c.Cities) == 1 && c.Cities[0].Code == staticipsupplydomain.CityCodeRandom {
				foundGBRandom = true
			}
		}
		if !foundGBRandom {
			t.Fatalf("expected heterogeneous UK/empty-city offer normalized to GB/RANDOM, got %+v", env.Data.ProductLines[0].Countries)
		}
	}) {
		t.FailNow()
	}

	if !t.Run("phase2_hidden_product_zero_leak_across_six_exports", func(t *testing.T) {
		cat := categorydomain.Category{
			Slug:     "public-regular-cat",
			NameJSON: jsonmap.JSON{"zh-CN": "普通商品分类", "en-US": "Regular"},
			IsActive: true,
		}
		if err := db.Create(&cat).Error; err != nil {
			t.Fatalf("create category: %v", err)
		}
		regularProd := productdomain.Product{
			CategoryID:        cat.ID,
			Slug:              "public-regular-item",
			TitleJSON:         jsonmap.JSON{"zh-CN": "普通公开商品", "en-US": "Public Regular Item"},
			PriceAmount:       money.FromDecimal(decimal.RequireFromString("19.90")),
			PurchaseType:      constants.ProductPurchaseMember,
			FulfillmentType:   constants.FulfillmentTypeManual,
			CatalogVisibility: constants.ProductCatalogVisibilityPublic,
			ManualStockTotal:  10,
			IsActive:          true,
		}
		if err := db.Create(&regularProd).Error; err != nil {
			t.Fatalf("create regular product: %v", err)
		}

		dedicatedIDs := map[uint]bool{
			resSharedLine.LocalProductID: true,
			dcIPDeepLine.LocalProductID:  true,
			dcHeteroLine.LocalProductID:  true,
		}
		dedicatedSlugs := make([]string, 0, 3)
		for id := range dedicatedIDs {
			p, err := productStore.GetByID(strconv.FormatUint(uint64(id), 10))
			if err != nil || p == nil || p.CatalogVisibility != constants.ProductCatalogVisibilityDedicatedOnly {
				t.Fatalf("load dedicated product %d: prod=%+v err=%v", id, p, err)
			}
			dedicatedSlugs = append(dedicatedSlugs, p.Slug)
		}

		pubRows, pubTotal, err := productServices.Read.ListPublic("", "", 1, 50)
		if err != nil || pubTotal != 1 || len(pubRows) != 1 || pubRows[0].ID != regularProd.ID {
			t.Fatalf("export 1 (ListPublic) leaked or missed: total=%d rows=%+v err=%v", pubTotal, pubRows, err)
		}

		if got, err := productServices.Read.GetPublicBySlug(regularProd.Slug); err != nil || got == nil || got.ID != regularProd.ID {
			t.Fatalf("export 2 (GetPublicBySlug regular): got=%+v err=%v", got, err)
		}
		for _, slug := range dedicatedSlugs {
			if got, err := productServices.Read.GetPublicBySlug(slug); !errors.Is(err, productcontract.ErrNotFound) || got != nil {
				t.Fatalf("export 2 (GetPublicBySlug %s) leaked: got=%+v err=%v", slug, got, err)
			}
		}

		channelHandler := &channeltransport.Handler{
			Dependencies: channeltransport.Dependencies{
				CategoryService:    categoryapp.NewService(categoryStore),
				CategoryRepo:       categoryStore,
				ProductService:     productServices.Read,
				ProductRepo:        productStore,
				ProductMappingRepo: mappinggormstore.NewMappingStore(db),
				SKUMappingRepo:     mappinggormstore.NewSKUMappingStore(db),
				SettingService:     settingSvc,
			},
		}
		chRouter := gin.New()
		chRouter.GET("/api/v1/channel/catalog/products", channelHandler.GetProducts)
		chReq := httptest.NewRequest(http.MethodGet, "/api/v1/channel/catalog/products?locale=zh-CN", nil)
		chRec := httptest.NewRecorder()
		chRouter.ServeHTTP(chRec, chReq)
		if chRec.Code != http.StatusOK {
			t.Fatalf("export 3 (channel catalog) status=%d body=%s", chRec.Code, chRec.Body.String())
		}
		var chEnv struct {
			StatusCode int `json:"status_code"`
			Data       struct {
				Total int64 `json:"total"`
				Items []struct {
					ID uint `json:"id"`
				} `json:"items"`
			} `json:"data"`
		}
		if err := json.Unmarshal(chRec.Body.Bytes(), &chEnv); err != nil || chEnv.StatusCode != 0 {
			t.Fatalf("export 3 decode failed: err=%v body=%s", err, chRec.Body.String())
		}
		if chEnv.Data.Total != 1 || len(chEnv.Data.Items) != 1 || chEnv.Data.Items[0].ID != regularProd.ID {
			t.Fatalf("export 3 (channel catalog) leaked dedicated products: %+v", chEnv.Data)
		}

		xmlDoc, err := sitemapSvc.Generate(context.Background(), "https://blind.example.test")
		if err != nil {
			t.Fatalf("export 4 (sitemap): %v", err)
		}
		if !strings.Contains(xmlDoc, "/products/"+regularProd.Slug) {
			t.Fatalf("export 4 (sitemap) missing regular product: %s", xmlDoc)
		}
		for _, slug := range dedicatedSlugs {
			if strings.Contains(xmlDoc, slug) {
				t.Fatalf("export 4 (sitemap) leaked dedicated slug %q: %s", slug, xmlDoc)
			}
		}

		syncActive, totalActive, err := productServices.Read.ListForUpstreamSync(nil, false, 1, 50)
		if err != nil || totalActive != 1 || len(syncActive) != 1 || syncActive[0].ID != regularProd.ID {
			t.Fatalf("export 5a (ListForUpstreamSync active) leaked: total=%d rows=%+v err=%v", totalActive, syncActive, err)
		}
		syncAll, totalAll, err := productServices.Read.ListForUpstreamSync(nil, true, 1, 50)
		if err != nil || totalAll != 1 || len(syncAll) != 1 || syncAll[0].ID != regularProd.ID {
			t.Fatalf("export 5b (ListForUpstreamSync includeInactive=true) leaked: total=%d rows=%+v err=%v", totalAll, syncAll, err)
		}

		resellerProfile := resellerdomain.Profile{
			UserID:               buyer.ID,
			Status:               resellerdomain.ProfileStatusActive,
			DefaultMarkupPercent: money.FromDecimal(decimal.RequireFromString("10.00")),
			MaxMarkupPercent:     money.FromDecimal(decimal.RequireFromString("50.00")),
			SettlementStatus:     resellerdomain.SettlementStatusNormal,
		}
		if err := db.Create(&resellerProfile).Error; err != nil {
			t.Fatalf("create reseller profile: %v", err)
		}
		for _, onlyActive := range []bool{true, false} {
			rows, total, err := resellerRepo.ListProductsWithSettings(resellercontract.ProductSettingListFilter{
				Page: 1, PageSize: 50, ResellerID: resellerProfile.ID, OnlyActive: onlyActive,
			})
			if err != nil || total != 1 || len(rows) != 1 || rows[0].Product.ID != regularProd.ID {
				t.Fatalf("export 6 (reseller list onlyActive=%v) leaked: total=%d rows=%+v err=%v", onlyActive, total, rows, err)
			}
		}
		for id := range dedicatedIDs {
			got, err := resellerRepo.GetProductWithSettings(resellerProfile.ID, id)
			if err != nil || got != nil {
				t.Fatalf("export 6 (reseller detail product=%d) leaked: got=%+v err=%v", id, got, err)
			}
		}

		adminGot, err := productServices.Read.GetAdminByID(strconv.FormatUint(uint64(resSharedLine.LocalProductID), 10))
		if err != nil || adminGot == nil || adminGot.ID != resSharedLine.LocalProductID {
			t.Fatalf("admin detail must still access dedicated product: got=%+v err=%v", adminGot, err)
		}
	}) {
		t.FailNow()
	}

	if !t.Run("phase3_primary_oos_failover_to_hetero_backup_and_atomic_circuit_open", func(t *testing.T) {
		decoyMapping := &mappingdomain.Mapping{
			ConnectionID:      connIPDeep.ID,
			LocalProductID:    dcIPDeepLine.LocalProductID,
			UpstreamProductID: 9999,
			IsActive:          true,
		}
		if err := db.Create(decoyMapping).Error; err != nil {
			t.Fatalf("create decoy product mapping: %v", err)
		}
		dcRoutes, err := supplyStore.ListRoutesBySKUID(skuDCIPDeep30.ID)
		if err != nil || len(dcRoutes) != 1 {
			t.Fatalf("load dc_ipdeep route: len=%d err=%v", len(dcRoutes), err)
		}
		paused := staticipsupplydomain.RouteStatusPaused
		active := staticipsupplydomain.RouteStatusActive
		if _, err := supplySvc.UpdateRoute(staticipsupplycontract.UpdateRouteInput{ID: dcRoutes[0].ID, RouteStatus: &paused}); err != nil {
			t.Fatalf("pause dc_ipdeep route: %v", err)
		}
		balBeforeR2 := walletBalance(t)
		ordR2 := createPaidOrder(t, "DJ-BLIND-R2-NO-ROUTE", dcIPDeepLine.LocalProductID, skuDCIPDeep30.ID, 1, "21.00")
		if err := procSvc.CreateForOrder(ordR2.ID); err != nil {
			t.Fatalf("CreateForOrder R2: %v", err)
		}
		var procR2 procurementdomain.Order
		if err := db.Where("local_order_id = ?", ordR2.ID).First(&procR2).Error; err != nil {
			t.Fatalf("load procR2: %v", err)
		}
		if procR2.Status != constants.ProcurementStatusFailedDefinitive {
			t.Fatalf("R2 expected failed_definitive without legacy fallback, got %q", procR2.Status)
		}
		if !walletBalance(t).Equal(balBeforeR2.Add(decimal.RequireFromString("21.00"))) {
			t.Fatalf("R2 expected wallet credited +21.00, got %s", walletBalance(t).String())
		}
		if _, err := supplySvc.UpdateRoute(staticipsupplycontract.UpdateRouteInput{ID: dcRoutes[0].ID, RouteStatus: &active}); err != nil {
			t.Fatalf("reactivate dc_ipdeep route: %v", err)
		}
		if err := db.Delete(decoyMapping).Error; err != nil {
			t.Fatalf("delete decoy mapping: %v", err)
		}

		ipdeepStub.SetMode(blindIPDeepOutOfStock)
		heteroMock.SetMode(blindHeteroNormal)
		refundCallsBefore := refundPort.CallCount()
		ipdBuysBefore := ipdeepStub.buyCalls.Load()
		hetCreatesBefore := heteroMock.createCalls.Load()

		var lastProcID uint
		for i := 1; i <= 3; i++ {
			ord := createPaidOrder(t, fmt.Sprintf("DJ-BLIND-FAILOVER-%d", i), resSharedLine.LocalProductID, skuRes180.ID, 1, "189.00")
			if err := procSvc.CreateForOrder(ord.ID); err != nil {
				t.Fatalf("CreateForOrder failover #%d: %v", i, err)
			}
			var proc procurementdomain.Order
			if err := db.Where("local_order_id = ?", ord.ID).First(&proc).Error; err != nil {
				t.Fatalf("load proc #%d: %v", i, err)
			}
			if proc.ConnectionID != connIPDeep.ID {
				t.Fatalf("order #%d expected primary IPDEEP conn=%d, got %d", i, connIPDeep.ID, proc.ConnectionID)
			}

			if err := procSvc.SubmitToUpstream(proc.ID); err != nil {
				t.Fatalf("1st SubmitToUpstream #%d: %v", i, err)
			}
			if err := db.First(&proc, proc.ID).Error; err != nil {
				t.Fatalf("reload proc #%d after failover: %v", i, err)
			}
			wantReqNo := fmt.Sprintf("%s-r1", ord.OrderNo)
			if proc.Status != constants.ProcurementStatusPending || proc.ConnectionID != connHetero.ID || proc.ExternalReqNo != wantReqNo {
				t.Fatalf("order #%d expected synchronous failover to hetero conn=%d req=%s, got status=%q conn=%d req=%q",
					i, connHetero.ID, wantReqNo, proc.Status, proc.ConnectionID, proc.ExternalReqNo)
			}

			if err := procSvc.SubmitToUpstream(proc.ID); err != nil {
				t.Fatalf("2nd SubmitToUpstream #%d: %v", i, err)
			}
			if err := procSvc.PollUpstreamStatus(proc.ID); err != nil {
				t.Fatalf("PollUpstreamStatus #%d: %v", i, err)
			}
			if err := db.First(&proc, proc.ID).Error; err != nil {
				t.Fatalf("reload proc #%d after poll: %v", i, err)
			}
			if proc.Status != constants.ProcurementStatusFulfilled {
				t.Fatalf("order #%d expected fulfilled after backup delivery, got %q", i, proc.Status)
			}
			lastProcID = proc.ID
		}

		if ipdeepStub.buyCalls.Load()-ipdBuysBefore != 3 || heteroMock.createCalls.Load()-hetCreatesBefore != 3 {
			t.Fatalf("expected 3 primary OOS + 3 backup submits, got pri=%d bak=%d",
				ipdeepStub.buyCalls.Load()-ipdBuysBefore, heteroMock.createCalls.Load()-hetCreatesBefore)
		}
		if refundPort.CallCount() != refundCallsBefore {
			t.Fatalf("successful failover must trigger 0 refunds, got %d extra", refundPort.CallCount()-refundCallsBefore)
		}

		reloadedPri180, err := supplyStore.GetRouteByID(routeIPDeep180.ID)
		if err != nil {
			t.Fatalf("reload primary 180d route: %v", err)
		}
		if reloadedPri180.ConsecutiveFailures != 3 ||
			reloadedPri180.RouteStatus != staticipsupplydomain.RouteStatusCircuitOpen ||
			reloadedPri180.CircuitOpenUntil == nil {
			t.Fatalf("expected primary route atomically circuit_open after 3 OOS hits, got %+v", reloadedPri180)
		}

		var delivered []staticipdomain.Instance
		if err := db.Where("procurement_order_id = ?", lastProcID).Find(&delivered).Error; err != nil || len(delivered) != 1 {
			t.Fatalf("expected 1 delivered instance for proc %d, got len=%d err=%v", lastProcID, len(delivered), err)
		}
		instHetero = &delivered[0]
		if instHetero.ConnectionID != connHetero.ID ||
			instHetero.ProviderProtocol != blindHeteroProtocol ||
			instHetero.SpecKey != "res_shared:US:LAX:10m" ||
			instHetero.ProductLineID != resSharedLine.ID ||
			instHetero.AreaCode != "" ||
			instHetero.Mbps != 0 {
			t.Fatalf("unexpected heterogeneous failover instance: %+v", instHetero)
		}

		ord4 := createPaidOrder(t, "DJ-BLIND-CIRCUIT-BYPASS-4", resSharedLine.LocalProductID, skuRes180.ID, 1, "189.00")
		if err := procSvc.CreateForOrder(ord4.ID); err != nil {
			t.Fatalf("CreateForOrder #4: %v", err)
		}
		var proc4 procurementdomain.Order
		if err := db.Where("local_order_id = ?", ord4.ID).First(&proc4).Error; err != nil {
			t.Fatalf("load proc4: %v", err)
		}
		if proc4.ConnectionID != connHetero.ID {
			t.Fatalf("expected order #4 routed directly to backup while primary is circuit_open, got conn=%d", proc4.ConnectionID)
		}
	}) {
		t.FailNow()
	}

	if !t.Run("phase4_cross_duration_renew_birth_lock_and_cutoff_interception_refund", func(t *testing.T) {
		if _, err := supplySvc.ResetRouteCircuit(routeIPDeep180.ID); err != nil {
			t.Fatalf("reset primary 180d route circuit: %v", err)
		}
		ipdeepStub.SetMode(blindIPDeepNormal)

		ordIPD := createPaidOrder(t, "DJ-BLIND-IPD-180D", resSharedLine.LocalProductID, skuRes180.ID, 1, "189.00")
		if err := procSvc.CreateForOrder(ordIPD.ID); err != nil {
			t.Fatalf("CreateForOrder IPDEEP 180d: %v", err)
		}
		var procIPD procurementdomain.Order
		if err := db.Where("local_order_id = ?", ordIPD.ID).First(&procIPD).Error; err != nil {
			t.Fatalf("load procIPD: %v", err)
		}
		if err := procSvc.SubmitToUpstream(procIPD.ID); err != nil {
			t.Fatalf("SubmitToUpstream IPDEEP 180d: %v", err)
		}
		if err := procSvc.PollUpstreamStatus(procIPD.ID); err != nil {
			t.Fatalf("PollUpstreamStatus IPDEEP 180d: %v", err)
		}
		var ipdInstances []staticipdomain.Instance
		if err := db.Where("procurement_order_id = ?", procIPD.ID).Find(&ipdInstances).Error; err != nil || len(ipdInstances) != 1 {
			t.Fatalf("expected 1 IPDEEP instance, got len=%d err=%v", len(ipdInstances), err)
		}
		instIPDeep = &ipdInstances[0]
		if instIPDeep.ConnectionID != connIPDeep.ID || instIPDeep.SpecKey != "res_shared:US:LAX:10m" || instIPDeep.ExpireAt == nil {
			t.Fatalf("unexpected IPDEEP 180d instance: %+v", instIPDeep)
		}
		wantCutoff := instIPDeep.ExpireAt.UTC().Add(-720 * time.Minute)
		if instIPDeep.RenewCutoffAt == nil || !instIPDeep.RenewCutoffAt.UTC().Equal(wantCutoff) {
			t.Fatalf("instIPDeep.RenewCutoffAt=%v, want %v", instIPDeep.RenewCutoffAt, wantCutoff)
		}

		var syncedIPDPlans []staticipdomain.RenewPlan
		if err := db.Where("deleted_at IS NULL AND connection_id = ? AND local_sku_id = 0 AND spec_key = ?", connIPDeep.ID, "res_shared:US:LAX:10m").
			Order("duration_days ASC, id ASC").Find(&syncedIPDPlans).Error; err != nil {
			t.Fatalf("query synced IPDEEP renew plans: %v", err)
		}
		if len(syncedIPDPlans) != 2 || syncedIPDPlans[0].DurationDays != 30 || syncedIPDPlans[1].DurationDays != 180 {
			t.Fatalf("expected SyncOffers to auto-initialize 30d and 180d renew plans for connIPDeep, got %+v", syncedIPDPlans)
		}
		planIPDeep30 = syncedIPDPlans[0]
		pIPD := planIPDeep30.PriceAmount.Decimal
		if !pIPD.Equal(decimal.RequireFromString("31.50")) {
			t.Fatalf("expected auto-synced 30d IPDEEP plan price 31.50, got %s", pIPD.String())
		}

		pHet := decimal.RequireFromString("33.60")
		upHet := decimal.RequireFromString("3.20")
		hetPlans, err := staticIPSvc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
			ConnectionID:   connHetero.ID,
			LocalProductID: resSharedLine.LocalProductID,
			LocalSKUID:     skuRes30.ID,
			SpecKey:        "res_shared:US:LAX:10m",
			RenewPlans: []staticipdomain.RenewPlanInput{{
				ProviderPlanID: "h-res-30",
				Name:           "30天续费-B",
				DurationDays:   30,
				UpstreamPrice:  &upHet,
				PriceAmount:    &pHet,
				AutoPricing:    true,
			}},
		})
		if err != nil || len(hetPlans) != 1 {
			t.Fatalf("save hetero renew plan: plans=%+v err=%v", hetPlans, err)
		}

		userView, err := staticIPSvc.GetUserInstance(buyer.ID, instIPDeep.ID)
		if err != nil {
			t.Fatalf("GetUserInstance: %v", err)
		}
		if !userView.CanRenew || len(userView.RenewPlans) != 2 ||
			userView.RenewPlans[0].ID != syncedIPDPlans[0].ID ||
			userView.RenewPlans[1].ID != syncedIPDPlans[1].ID {
			t.Fatalf("expected 180d IPDEEP instance to match auto-synced birth-connection plans (%d, %d), got can_renew=%v plans=%+v",
				syncedIPDPlans[0].ID, syncedIPDPlans[1].ID, userView.CanRenew, userView.RenewPlans)
		}
		if userView.RenewCutoffAt == nil || !userView.RenewCutoffAt.UTC().Equal(wantCutoff) {
			t.Fatalf("UserInstanceView.RenewCutoffAt=%v, want %v", userView.RenewCutoffAt, wantCutoff)
		}
		if userView.Capabilities.RenewCutoffMinutes != 720 ||
			userView.Capabilities.RenewScope != "instance" ||
			userView.Capabilities.SupportsExpiredRenew ||
			userView.Capabilities.SupportsLiveQuote ||
			userView.Capabilities.SupportsLiveStock ||
			userView.Capabilities.SupportsCustomPassword {
			t.Fatalf("UserInstanceView.Capabilities mismatch: %+v", userView.Capabilities)
		}

		if _, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
			UserID:      buyer.ID,
			InstanceIDs: []uint{instIPDeep.ID},
			RenewPlanID: hetPlans[0].ID,
		}); !errors.Is(err, staticipcontract.ErrRenewPlanMismatch) {
			t.Fatalf("expected birth-connection lock ErrRenewPlanMismatch, got %v", err)
		}
		if _, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
			UserID:      buyer.ID,
			InstanceIDs: []uint{instIPDeep.ID, instHetero.ID},
			RenewPlanID: planIPDeep30.ID,
		}); !errors.Is(err, staticipcontract.ErrRenewCrossConnection) {
			t.Fatalf("expected ErrRenewCrossConnection across providers, got %v", err)
		}

		justOutsideCutoff := time.Now().UTC().Add(12*time.Hour + 2*time.Minute).Truncate(time.Second)
		if err := db.Model(&staticipdomain.Instance{}).Where("id = ?", instIPDeep.ID).Update("expire_at", &justOutsideCutoff).Error; err != nil {
			t.Fatalf("set expire_at just outside cutoff: %v", err)
		}
		renewView, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
			UserID:      buyer.ID,
			InstanceIDs: []uint{instIPDeep.ID},
			RenewPlanID: planIPDeep30.ID,
		})
		if err != nil {
			t.Fatalf("CreateRenewOrder just outside cutoff: %v", err)
		}
		paidAt := time.Now().UTC()
		if err := db.Model(&orderdomain.Order{}).Where("id = ?", renewView.OrderID).Updates(map[string]any{
			"status":  constants.OrderStatusPaid,
			"paid_at": &paidAt,
		}).Error; err != nil {
			t.Fatalf("mark renew order paid: %v", err)
		}

		if err := procSvc.CreateForOrder(renewView.OrderID); err != nil {
			t.Fatalf("CreateForOrder renew: %v", err)
		}
		var renewProc procurementdomain.Order
		if err := db.Where("local_order_id = ?", renewView.OrderID).First(&renewProc).Error; err != nil {
			t.Fatalf("load renewProc: %v", err)
		}
		if renewProc.ConnectionID != connIPDeep.ID ||
			renewProc.UpstreamSpec["earliest_expire_at"] != justOutsideCutoff.Format(time.RFC3339) {
			t.Fatalf("unexpected renewProc snapshot: conn=%d spec=%+v", renewProc.ConnectionID, renewProc.UpstreamSpec)
		}

		crossedExpire := time.Now().UTC().Add(11*time.Hour + 55*time.Minute).Truncate(time.Second)
		renewProc.UpstreamSpec["earliest_expire_at"] = crossedExpire.Format(time.RFC3339)
		if err := db.Model(&renewProc).Update("upstream_spec", renewProc.UpstreamSpec).Error; err != nil {
			t.Fatalf("advance renew snapshot inside cutoff: %v", err)
		}

		balBefore := walletBalance(t)
		renewCallsBefore := ipdeepStub.renewCalls.Load()
		if err := procSvc.SubmitToUpstream(renewProc.ID); err != nil {
			t.Fatalf("SubmitToUpstream past cutoff: %v", err)
		}
		if ipdeepStub.renewCalls.Load() != renewCallsBefore {
			t.Fatalf("expected 0 upstream renew calls when past cutoff, got %d", ipdeepStub.renewCalls.Load()-renewCallsBefore)
		}
		if err := db.First(&renewProc, renewProc.ID).Error; err != nil {
			t.Fatalf("reload renewProc: %v", err)
		}
		if renewProc.Status != constants.ProcurementStatusFailedDefinitive {
			t.Fatalf("expected renewProc failed_definitive, got %q", renewProc.Status)
		}
		var reloadedRenewOrder orderdomain.Order
		if err := db.First(&reloadedRenewOrder, renewView.OrderID).Error; err != nil {
			t.Fatalf("reload renew order: %v", err)
		}
		if reloadedRenewOrder.Status != constants.OrderStatusRefunded || !reloadedRenewOrder.RefundedAmount.Decimal.Equal(pIPD) {
			t.Fatalf("expected renew order refunded 31.50, got status=%q refunded=%s", reloadedRenewOrder.Status, reloadedRenewOrder.RefundedAmount.String())
		}
		wantBalAfter := balBefore.Add(pIPD)
		if !walletBalance(t).Equal(wantBalAfter) {
			t.Fatalf("expected wallet balance %s, got %s", wantBalAfter.String(), walletBalance(t).String())
		}

		refKey := fmt.Sprintf("proc_order_refund:%d", renewProc.ID)
		if err := refundPort.RefundProcurementFailure(procurementcontract.AutoRefundInput{
			OrderID:     renewView.OrderID,
			FailedCount: 1,
			TotalCount:  1,
			Reference:   refKey,
			Remark:      "duplicate replay",
		}); err != nil {
			t.Fatalf("idempotent replay failed: %v", err)
		}
		if !walletBalance(t).Equal(wantBalAfter) {
			t.Fatalf("idempotent replay mutated wallet balance: got %s want %s", walletBalance(t).String(), wantBalAfter.String())
		}
		var txnCount int64
		if err := db.Model(&walletdomain.Transaction{}).Where("reference = ?", refKey).Count(&txnCount).Error; err != nil || txnCount != 1 {
			t.Fatalf("expected exactly 1 wallet txn for %s, got %d err=%v", refKey, txnCount, err)
		}

		insideCutoff := time.Now().UTC().Add(2 * time.Hour)
		if err := db.Model(&staticipdomain.Instance{}).Where("id = ?", instIPDeep.ID).Update("expire_at", &insideCutoff).Error; err != nil {
			t.Fatalf("set expire_at inside cutoff: %v", err)
		}
		if _, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
			UserID:      buyer.ID,
			InstanceIDs: []uint{instIPDeep.ID},
			RenewPlanID: planIPDeep30.ID,
		}); !errors.Is(err, staticipcontract.ErrInstanceNotRenewable) {
			t.Fatalf("expected ErrInstanceNotRenewable inside cutoff, got %v", err)
		}
	}) {
		t.FailNow()
	}

	if !t.Run("phase5_transient_refund_failure_recovery_and_reconciliation_consistency", func(t *testing.T) {
		ipdeepStub.SetMode(blindIPDeepOutOfStock)
		heteroMock.SetMode(blindHeteroOutOfStock)
		refundPort.SetFailNext(1)

		balBefore := walletBalance(t)
		ord := createPaidOrder(t, "DJ-BLIND-R3-RECOVER", resSharedLine.LocalProductID, skuRes30.ID, 1, "58.00")
		if err := procSvc.CreateForOrder(ord.ID); err != nil {
			t.Fatalf("CreateForOrder R3: %v", err)
		}
		var proc procurementdomain.Order
		if err := db.Where("local_order_id = ?", ord.ID).First(&proc).Error; err != nil {
			t.Fatalf("load R3 proc: %v", err)
		}

		if err := procSvc.SubmitToUpstream(proc.ID); err != nil {
			t.Fatalf("R3 submit 1 (primary OOS): %v", err)
		}
		if err := procSvc.SubmitToUpstream(proc.ID); err != nil {
			t.Fatalf("R3 submit 2 (backup OOS): %v", err)
		}
		if err := db.First(&proc, proc.ID).Error; err != nil {
			t.Fatalf("reload R3 proc: %v", err)
		}
		if proc.Status != constants.ProcurementStatusFailedDefinitive {
			t.Fatalf("expected R3 proc failed_definitive, got %q", proc.Status)
		}
		var ordAfterFail orderdomain.Order
		if err := db.First(&ordAfterFail, ord.ID).Error; err != nil {
			t.Fatalf("reload R3 order: %v", err)
		}
		if ordAfterFail.Status != constants.OrderStatusPaid || !walletBalance(t).Equal(balBefore) {
			t.Fatalf("expected order still paid and wallet unchanged after transient refund error, status=%q bal=%s",
				ordAfterFail.Status, walletBalance(t).String())
		}

		backdated := time.Now().Add(-5 * time.Minute)
		if err := db.Model(&proc).UpdateColumn("updated_at", backdated).Error; err != nil {
			t.Fatalf("backdate R3 proc updated_at: %v", err)
		}

		callsBeforeRecovery := refundPort.CallCount()
		procSvc.SyncAcceptedOrders()
		callsAfterFirstSync := refundPort.CallCount()
		if callsAfterFirstSync != callsBeforeRecovery+1 {
			t.Fatalf("expected exactly 1 recovery refund call, before=%d after=%d", callsBeforeRecovery, callsAfterFirstSync)
		}

		if err := db.First(&ordAfterFail, ord.ID).Error; err != nil {
			t.Fatalf("reload recovered order: %v", err)
		}
		wantBal := balBefore.Add(decimal.RequireFromString("58.00"))
		if ordAfterFail.Status != constants.OrderStatusRefunded || !walletBalance(t).Equal(wantBal) {
			t.Fatalf("expected recovered order refunded and wallet %s, got status=%q bal=%s",
				wantBal.String(), ordAfterFail.Status, walletBalance(t).String())
		}

		procSvc.SyncAcceptedOrders()
		if refundPort.CallCount() != callsAfterFirstSync {
			t.Fatalf("expected second SyncAcceptedOrders to skip with 0 extra refund calls, got %d",
				refundPort.CallCount()-callsAfterFirstSync)
		}
		if !walletBalance(t).Equal(wantBal) {
			t.Fatalf("second SyncAcceptedOrders mutated wallet balance: got %s want %s", walletBalance(t).String(), wantBal.String())
		}

		for _, upstreamStatus := range []string{"failed", "rejected", "provision_failed"} {
			if !reconciliationdomain.IsStatusConsistent(constants.ProcurementStatusFailedDefinitive, upstreamStatus) {
				t.Fatalf("R5 expected IsStatusConsistent(failed_definitive, %q) == true", upstreamStatus)
			}
		}
		for _, mismatch := range []string{"completed", "delivered", "paid"} {
			if reconciliationdomain.IsStatusConsistent(constants.ProcurementStatusFailedDefinitive, mismatch) {
				t.Fatalf("R5 expected IsStatusConsistent(failed_definitive, %q) == false", mismatch)
			}
		}
	}) {
		t.FailNow()
	}

	if !t.Run("phase6_backup_cost_inversion_preserves_primary_price_and_pauses_backup", func(t *testing.T) {
		if _, err := supplySvc.ResetRouteCircuit(routeIPDeep30.ID); err != nil {
			t.Fatalf("reset primary 30d route: %v", err)
		}
		if _, err := supplySvc.ResetRouteCircuit(routeHetero30.ID); err != nil {
			t.Fatalf("reset backup 30d route: %v", err)
		}

		beforeSKU30, err := supplyStore.GetSKUByID(skuRes30.ID)
		if err != nil {
			t.Fatalf("load skuRes30 before reprice: %v", err)
		}
		origRetail := beforeSKU30.PriceAmount.Decimal
		if !origRetail.Equal(decimal.RequireFromString("31.50")) {
			t.Fatalf("expected primary-anchored retail 31.50, got %s", origRetail.String())
		}

		if err := db.Model(&siteconnectiondomain.Connection{}).
			Where("id = ?", connHetero.ID).
			Update("exchange_rate", decimal.NewFromFloat(12.0)).Error; err != nil {
			t.Fatalf("raise hetero exchange_rate: %v", err)
		}

		preview, err := supplySvc.PreviewReprice(staticipsupplyapp.RepriceInput{ConnectionID: connHetero.ID})
		if err != nil {
			t.Fatalf("PreviewReprice hetero: %v", err)
		}
		var foundInvertedBackup bool
		for _, item := range preview.BackupMarginItems {
			if item.RouteID == routeHetero30.ID {
				foundInvertedBackup = true
				if !item.NegativeMargin || !item.WillPause || item.PrimaryConnID != connIPDeep.ID {
					t.Fatalf("unexpected inverted backup preview item: %+v", item)
				}
			}
		}
		if !foundInvertedBackup {
			t.Fatalf("expected routeHetero30 (%d) in BackupMarginItems, got %+v", routeHetero30.ID, preview.BackupMarginItems)
		}
		for _, primaryItem := range preview.PrimaryItems {
			if primaryItem.LocalSKUID == skuRes30.ID {
				t.Fatalf("backup connection must never appear in PrimaryItems for skuRes30: %+v", primaryItem)
			}
		}

		applied, err := supplySvc.ApplyReprice(staticipsupplyapp.RepriceInput{ConnectionID: connHetero.ID})
		if err != nil {
			t.Fatalf("ApplyReprice hetero: %v", err)
		}
		if applied.PausedRoutes < 1 || !slices.Contains(applied.PausedRouteIDs, routeHetero30.ID) {
			t.Fatalf("expected routeHetero30 paused by ApplyReprice, got %+v", applied)
		}

		afterSKU30, err := supplyStore.GetSKUByID(skuRes30.ID)
		if err != nil {
			t.Fatalf("reload skuRes30: %v", err)
		}
		if !afterSKU30.PriceAmount.Decimal.Equal(origRetail) {
			t.Fatalf("backup cost inversion overwrote primary-anchored retail price: got %s want %s",
				afterSKU30.PriceAmount.String(), origRetail.String())
		}
		var afterPlanIPD staticipdomain.RenewPlan
		if err := db.First(&afterPlanIPD, planIPDeep30.ID).Error; err != nil {
			t.Fatalf("reload primary renew plan: %v", err)
		}
		if !afterPlanIPD.PriceAmount.Decimal.Equal(origRetail) {
			t.Fatalf("backup cost inversion overwrote primary renew plan price: got %s want %s",
				afterPlanIPD.PriceAmount.String(), origRetail.String())
		}

		reloadedPri30, _ := supplyStore.GetRouteByID(routeIPDeep30.ID)
		reloadedBak30, _ := supplyStore.GetRouteByID(routeHetero30.ID)
		if reloadedPri30.RouteStatus != staticipsupplydomain.RouteStatusActive {
			t.Fatalf("primary route must remain active, got %s", reloadedPri30.RouteStatus)
		}
		if reloadedBak30.RouteStatus != staticipsupplydomain.RouteStatusPaused {
			t.Fatalf("inverted backup route must be auto-paused, got %s", reloadedBak30.RouteStatus)
		}

		afterDCHetSKU, err := supplyStore.GetSKUByID(skuDCHetero30.ID)
		if err != nil {
			t.Fatalf("reload skuDCHetero30: %v", err)
		}
		if !afterDCHetSKU.PriceAmount.Decimal.Equal(decimal.RequireFromString("36.96")) {
			t.Fatalf("expected dc_hetero primary SKU repriced to 36.96, got %s", afterDCHetSKU.PriceAmount.String())
		}
	}) {
		t.FailNow()
	}

	if !t.Run("phase7_partial_delivery_and_uncertain_timeout_stay_rejected_with_zero_refund", func(t *testing.T) {
		balBefore := walletBalance(t)
		refundCallsBefore := refundPort.CallCount()

		heteroMock.SetMode(blindHeteroPartialDelivery)
		ordPartial := createPaidOrder(t, "DJ-BLIND-N2-PARTIAL", dcHeteroLine.LocalProductID, skuDCHetero30.ID, 2, "36.96")
		if err := procSvc.CreateForOrder(ordPartial.ID); err != nil {
			t.Fatalf("CreateForOrder N2 partial: %v", err)
		}
		var procPartial procurementdomain.Order
		if err := db.Where("local_order_id = ?", ordPartial.ID).First(&procPartial).Error; err != nil {
			t.Fatalf("load procPartial: %v", err)
		}
		if err := procSvc.SubmitToUpstream(procPartial.ID); err != nil {
			t.Fatalf("SubmitToUpstream N2 partial: %v", err)
		}
		if err := procSvc.PollUpstreamStatus(procPartial.ID); err != nil {
			t.Fatalf("PollUpstreamStatus N2 partial: %v", err)
		}
		if err := db.First(&procPartial, procPartial.ID).Error; err != nil {
			t.Fatalf("reload procPartial: %v", err)
		}
		if procPartial.Status != constants.ProcurementStatusRejected || procPartial.DeliveredQuantity != 1 {
			t.Fatalf("N2 Option 1 expected rejected with delivered_quantity=1, got status=%q delivered=%d",
				procPartial.Status, procPartial.DeliveredQuantity)
		}
		var partialFulfillments int64
		if err := db.Model(&fulfillmentdomain.Fulfillment{}).Where("order_id = ?", ordPartial.ID).Count(&partialFulfillments).Error; err != nil || partialFulfillments != 0 {
			t.Fatalf("N2 partial delivery must not auto-deliver, count=%d err=%v", partialFulfillments, err)
		}

		ipdeepStub.SetMode(blindIPDeepTimeoutMiss)
		ordTimeout := createPaidOrder(t, "DJ-BLIND-B5-TIMEOUT", dcIPDeepLine.LocalProductID, skuDCIPDeep30.ID, 1, "21.00")
		if err := procSvc.CreateForOrder(ordTimeout.ID); err != nil {
			t.Fatalf("CreateForOrder B5 timeout: %v", err)
		}
		var procTimeout procurementdomain.Order
		if err := db.Where("local_order_id = ?", ordTimeout.ID).First(&procTimeout).Error; err != nil {
			t.Fatalf("load procTimeout: %v", err)
		}
		expiredLease := time.Now().Add(-3 * time.Minute)
		if err := db.Model(&procTimeout).Updates(map[string]any{
			"status":          constants.ProcurementStatusSubmitted,
			"external_req_no": ordTimeout.OrderNo,
			"submitted_at":    &expiredLease,
		}).Error; err != nil {
			t.Fatalf("mark procTimeout submitted with expired lease: %v", err)
		}
		if err := procSvc.SubmitToUpstream(procTimeout.ID); err != nil {
			t.Fatalf("SubmitToUpstream B5 timeout probe: %v", err)
		}
		if err := db.First(&procTimeout, procTimeout.ID).Error; err != nil {
			t.Fatalf("reload procTimeout: %v", err)
		}
		if procTimeout.Status != constants.ProcurementStatusRejected {
			t.Fatalf("B5 timeout query miss expected rejected, got %q", procTimeout.Status)
		}

		if refundPort.CallCount() != refundCallsBefore {
			t.Fatalf("B5/N2 violation: triggered %d automatic refund calls", refundPort.CallCount()-refundCallsBefore)
		}
		if !walletBalance(t).Equal(balBefore) {
			t.Fatalf("B5/N2 violation: buyer wallet changed from %s to %s", balBefore.String(), walletBalance(t).String())
		}
	}) {
		t.FailNow()
	}
}
