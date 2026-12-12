package upstream

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

func TestIPDeepImportOffersMatchProductTypesAndPreserveCatalogPrices(t *testing.T) {
	server := newMockIPDeepServer(t, "offer-key", "offer-secret", func(path string, _ ipdeepRequestEnvelope, plain string) (bool, string, string, any) {
		var request map[string]string
		if err := json.Unmarshal([]byte(plain), &request); err != nil || (request["ProxyType"] != ipdeepStaticResidential && request["ProxyType"] != ipdeepStaticDataCenter) {
			t.Fatalf("unexpected catalog request %s error=%v", plain, err)
		}
		switch path {
		case "/openApi/V2/StaticProxy/package":
			if request["ProxyType"] == ipdeepStaticDataCenter {
				return true, "", "", []map[string]any{{"Id": 30, "Day": 30}}
			}
			return true, "", "", []map[string]any{
				{"Id": 30, "Day": 30}, {"Id": 90, "Day": 90, "Type": ipdeepStaticResidential},
				{"Id": 0, "Day": 0},
			}
		case "/openApi/V2/StaticProxy/products":
			if request["ProxyType"] == ipdeepStaticDataCenter {
				return true, "", "", []map[string]any{{"Id": 3, "AreaCode": "NA", "CountryCode": "US", "CityCode": "NY", "Price": "2.00"}}
			}
			return true, "", "", []map[string]any{
				{"Id": 1, "AreaCode": "NA", "CountryCode": "US", "CityCode": "LA", "Price": "5.00"},
				{"Id": 2, "AreaCode": "NA", "CountryCode": "US"},
			}
		default:
			t.Fatalf("unexpected path %s", path)
			return false, "", "", nil
		}
	})
	defer server.Close()
	adapter := NewIPDeepAdapter(&siteconnectiondomain.Connection{BaseURL: server.URL, ApiKey: "offer-key", ApiSecret: "offer-secret"})
	offers, err := adapter.ListStaticOffers(context.Background())
	if err != nil || len(offers) != 3 {
		t.Fatalf("offers=%+v error=%v", offers, err)
	}
	for _, offer := range offers {
		if offer.Product.Price == "" || offer.QuoteBasis != "catalog" || offer.Mbps != 10 || offer.NativeType != 0 || offer.Package.Type != offer.Product.ProxyType {
			t.Fatalf("invalid offer %+v", offer)
		}
	}
}

func TestIPDeepCryptoAndSignMatchReference(t *testing.T) {
	apiKey := "demo_key_123"
	apiSecret := "demo_secret_456"
	plain := `{"page":1,"pageSize":10}`

	cipherText, err := ipdeepEncryptJSON(plain, apiKey, apiSecret)
	if err != nil {
		t.Fatalf("ipdeepEncryptJSON failed: %v", err)
	}
	decrypted, err := ipdeepDecryptJSON(cipherText, apiKey, apiSecret)
	if err != nil {
		t.Fatalf("ipdeepDecryptJSON failed: %v", err)
	}
	if decrypted != plain {
		t.Fatalf("decrypted mismatch: got %q, want %q", decrypted, plain)
	}

	// 验证 AES 密钥是 SHA256(key+secret) 的前 32 个 ASCII 十六进制字符，IV 为前 16 字节。
	aesKey, iv := ipdeepAESKeyAndIV(apiKey, apiSecret)
	if len(aesKey) != 32 || len(iv) != 16 {
		t.Fatalf("unexpected aes key/iv len: key=%d iv=%d", len(aesKey), len(iv))
	}
	if string(iv) != string(aesKey[:16]) {
		t.Fatalf("iv must equal first 16 bytes of aes key")
	}

	// 验证签名忽略空值、使用 apiKey 作为 HMAC-SHA256 密钥并输出 64 位小写 hex。
	sigWithEmpty := ipdeepSign(map[string]string{
		"key":       apiKey,
		"timestamp": "1710000000000",
		"nonce":     "abc123",
		"data":      "",
		"language":  "zh",
	}, apiKey)
	sigWithoutData := ipdeepSign(map[string]string{
		"key":       apiKey,
		"timestamp": "1710000000000",
		"nonce":     "abc123",
		"language":  "zh",
	}, apiKey)
	if sigWithEmpty != sigWithoutData {
		t.Fatalf("empty data must be omitted from signature: %q != %q", sigWithEmpty, sigWithoutData)
	}
	if len(sigWithEmpty) != 64 || sigWithEmpty != strings.ToLower(sigWithEmpty) {
		t.Fatalf("expected 64-char lowercase hex HMAC-SHA256 signature, got %q", sigWithEmpty)
	}
	sigWrongKey := ipdeepSign(map[string]string{
		"key":       apiKey,
		"timestamp": "1710000000000",
		"nonce":     "abc123",
		"language":  "zh",
	}, apiSecret)
	if sigWithEmpty == sigWrongKey {
		t.Fatalf("signature must depend on apiKey, not apiSecret")
	}
}

func newMockIPDeepServer(t *testing.T, apiKey, apiSecret string, handler func(path string, reqEnv ipdeepRequestEnvelope, bizPlain string) (bool, string, string, any)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var env ipdeepRequestEnvelope
		if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
			t.Errorf("decode envelope: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		dataForSign := ""
		if env.Data != nil {
			dataForSign = *env.Data
		}
		wantSign := ipdeepSign(map[string]string{
			"key":       env.Key,
			"timestamp": strings.TrimSpace(json.Number(int64ToString(env.Timestamp)).String()),
			"nonce":     env.Nonce,
			"data":      dataForSign,
			"language":  env.Language,
		}, apiKey)
		if env.Sign != wantSign {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Success": false,
				"ErrCode": "10006",
				"ErrMsg":  "Invalid signature",
				"ResData": nil,
			})
			return
		}
		var bizPlain string
		if env.Data != nil && *env.Data != "" {
			var err error
			bizPlain, err = ipdeepDecryptJSON(*env.Data, apiKey, apiSecret)
			if err != nil {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"Success": false,
					"ErrCode": "10008",
					"ErrMsg":  "Decryption failed",
					"ResData": nil,
				})
				return
			}
		}

		ok, errCode, errMsg, resObj := handler(r.URL.Path, env, bizPlain)
		var resData any
		if ok && resObj != nil {
			rawJSON, err := json.Marshal(resObj)
			if err != nil {
				t.Fatalf("marshal mock resObj: %v", err)
			}
			enc, err := ipdeepEncryptJSON(string(rawJSON), apiKey, apiSecret)
			if err != nil {
				t.Fatalf("encrypt mock resObj: %v", err)
			}
			resData = enc
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Success": ok,
			"ErrCode": errCode,
			"ErrMsg":  errMsg,
			"ResData": resData,
		})
	}))
}

func int64ToString(v int64) string {
	return json.Number(strings.TrimSpace(string(mustJSON(v)))).String()
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func TestIPDeepAdapterPingAndCapabilities(t *testing.T) {
	disableRequestPacing(t)
	apiKey, apiSecret := "ipdeep_key", "ipdeep_secret"

	server := newMockIPDeepServer(t, apiKey, apiSecret, func(path string, env ipdeepRequestEnvelope, bizPlain string) (bool, string, string, any) {
		if path != "/openApi/V2/Account/balance" {
			t.Fatalf("unexpected path: %s", path)
		}
		if env.Data != nil {
			t.Fatalf("expected nil data for Account/balance, got %q", *env.Data)
		}
		return true, "0", "Success", map[string]any{"USD": 123.45}
	})
	defer server.Close()

	adapter, err := NewAdapter(&siteconnectiondomain.Connection{
		BaseURL:   server.URL,
		ApiKey:    apiKey,
		ApiSecret: apiSecret,
		Protocol:  constants.ConnectionProtocolIPDeep,
	}, t.TempDir())
	if err != nil {
		t.Fatalf("NewAdapter failed: %v", err)
	}

	caps := adapter.Capabilities()
	if caps.SupportsCatalogSync || caps.SupportsWebhook || caps.SupportsCancelOrder || caps.IdempotentOnReqOrderNo {
		t.Fatalf("unexpected ipdeep capabilities: %+v", caps)
	}
	if !caps.SupportsRenew || !caps.SupportsChangePassword || !caps.SupportsChangeBandwidth {
		t.Fatalf("expected renew/password/bandwidth supported, got %+v", caps)
	}

	pingRes, err := adapter.Ping(context.Background())
	if err != nil {
		t.Fatalf("Ping failed: %v", err)
	}
	if pingRes.Balance != "123.45" || pingRes.Currency != "USD" || pingRes.SiteName != "IPDeep" {
		t.Fatalf("unexpected ping result: %+v", pingRes)
	}

	if _, err := adapter.ListProducts(context.Background(), ListProductsOpts{}); !errors.Is(err, ErrUpstreamCatalogSyncUnsupported) {
		t.Fatalf("expected ErrUpstreamCatalogSyncUnsupported, got %v", err)
	}
	if err := adapter.CancelOrder(context.Background(), UpstreamOrderRef{OrderNo: "ORD-1"}); !errors.Is(err, ErrUpstreamCancelNotAllowed) {
		t.Fatalf("expected ErrUpstreamCancelNotAllowed, got %v", err)
	}
}

func TestIPDeepAdapterCreateOrderForcesAutoRenewOffAndMapsErrors(t *testing.T) {
	disableRequestPacing(t)
	apiKey, apiSecret := "ipdeep_key", "ipdeep_secret"

	var captured ipdeepBuyStaticIPReq
	failBalance := false
	server := newMockIPDeepServer(t, apiKey, apiSecret, func(path string, _ ipdeepRequestEnvelope, bizPlain string) (bool, string, string, any) {
		if path != "/openApi/V2/PayOrder/MoneyBuyStaticIp" {
			t.Fatalf("unexpected path: %s", path)
		}
		if err := json.Unmarshal([]byte(bizPlain), &captured); err != nil {
			t.Fatalf("unmarshal buy req: %v", err)
		}
		if failBalance {
			return false, "20001", "Insufficient balance", nil
		}
		return true, "0", "Success", map[string]any{
			"OrderNo":     "IPD-20261125-001",
			"ReqOrderNo":  captured.ReqOrderNo,
			"OrderStatus": 0,
		}
	})
	defer server.Close()

	adapter := NewIPDeepAdapter(&siteconnectiondomain.Connection{
		BaseURL:   server.URL,
		ApiKey:    apiKey,
		ApiSecret: apiSecret,
		Protocol:  constants.ConnectionProtocolIPDeep,
	})

	resp, err := adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		Quantity:          2,
		DownstreamOrderNo: "DJ-ORDER-001",
		UpstreamSpec: jsonmap.JSON{
			"area_code":     "NA",
			"country_code":  "US",
			"city_code":     "LAX",
			"setmeal_id":    "101",
			"native_type":   1,
			"mbps":          10,
			"is_auto_renew": 1, // 即使规格误传 1，适配器也必须强制写死为 0
		},
	})
	if err != nil {
		t.Fatalf("CreateOrder failed: %v", err)
	}
	if !resp.OK || resp.OrderNo != "IPD-20261125-001" || resp.Currency != "USD" {
		t.Fatalf("unexpected CreateOrder resp: %+v", resp)
	}
	if captured.IsAutoRenew != 0 {
		t.Fatalf("expected IsAutoRenew forced to 0, got %d", captured.IsAutoRenew)
	}
	if captured.Num != 2 || captured.SetmealId != "101" || captured.CountryCode != "US" {
		t.Fatalf("unexpected buy payload: %+v", captured)
	}

	failBalance = true
	resp, err = adapter.CreateOrder(context.Background(), CreateUpstreamOrderReq{
		Quantity:          1,
		DownstreamOrderNo: "DJ-ORDER-002",
		UpstreamSpec: jsonmap.JSON{
			"area_code":    "NA",
			"country_code": "US",
			"city_code":    "LAX",
			"setmeal_id":   "101",
		},
	})
	if err != nil {
		t.Fatalf("expected business rejection without transport err, got %v", err)
	}
	if resp.OK || resp.ErrorCode != "insufficient_balance" {
		t.Fatalf("expected insufficient_balance rejection, got %+v", resp)
	}
}

func TestIPDeepAdapterGetOrderNormalizesStatusesAndFulfillment(t *testing.T) {
	disableRequestPacing(t)
	apiKey, apiSecret := "ipdeep_key", "ipdeep_secret"

	var currentResp map[string]any
	server := newMockIPDeepServer(t, apiKey, apiSecret, func(path string, _ ipdeepRequestEnvelope, bizPlain string) (bool, string, string, any) {
		if path != "/openApi/V2/PayOrder/info" {
			t.Fatalf("unexpected path: %s", path)
		}
		return true, "0", "Success", currentResp
	})
	defer server.Close()

	adapter := NewIPDeepAdapter(&siteconnectiondomain.Connection{
		BaseURL:   server.URL,
		ApiKey:    apiKey,
		ApiSecret: apiSecret,
		Protocol:  constants.ConnectionProtocolIPDeep,
	})

	// 1. 执行中
	currentResp = map[string]any{
		"OrderNo":      "IPD-1",
		"OrderStatus":  0,
		"SuccessCount": 0,
		"OrderPrice":   "12.50",
		"IpInfos":      []any{},
	}
	detail, err := adapter.GetOrder(context.Background(), UpstreamOrderRef{OrderNo: "IPD-1", DownstreamOrderNo: "DJ-1"})
	if err != nil || detail.Status != "processing" {
		t.Fatalf("expected processing, got detail=%+v err=%v", detail, err)
	}

	// 2. 全部开通成功
	expireMillis := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC).UnixMilli()
	currentResp = map[string]any{
		"OrderNo":      "IPD-1",
		"OrderStatus":  1,
		"SuccessCount": 2,
		"OrderPrice":   12.5,
		"IpInfos": []map[string]any{
			{
				"InstanceId":  10001,
				"AreaCode":    "NA",
				"CountryCode": "US",
				"CountryName": "United States",
				"CityCode":    "LAX",
				"CityName":    "Los Angeles",
				"Host":        "proxy1.ipdeep.test",
				"Ip":          "1.2.3.4",
				"Port":        "1080",
				"UserName":    "u1",
				"Password":    "p1",
				"Protocol":    "socks5",
				"Status":      1,
				"ProxyType":   "staticResidential",
				"Mbps":        10,
				"CreateTime":  "2026-11-25 00:00:00",
				"ExpireTime":  expireMillis,
			},
			{
				"InstanceId":  10002,
				"AreaCode":    "NA",
				"CountryCode": "US",
				"CountryName": "United States",
				"CityCode":    "LAX",
				"CityName":    "Los Angeles",
				"Host":        "proxy2.ipdeep.test",
				"Ip":          "1.2.3.5",
				"Port":        1081,
				"UserName":    "u2",
				"Password":    "p2",
				"Protocol":    "socks5",
				"Status":      1,
				"ProxyType":   "staticResidential",
				"Mbps":        10,
				"ExpireTime":  expireMillis,
			},
		},
	}
	detail, err = adapter.GetOrder(context.Background(), UpstreamOrderRef{OrderNo: "IPD-1", DownstreamOrderNo: "DJ-1"})
	if err != nil {
		t.Fatalf("GetOrder delivered failed: %v", err)
	}
	if detail.Status != "delivered" || detail.Amount != "12.5" || detail.SuccessCount != 2 || len(detail.StaticIPs) != 2 {
		t.Fatalf("unexpected delivered detail: %+v", detail)
	}
	if detail.Fulfillment == nil || !strings.Contains(detail.Fulfillment.Payload, "proxy1.ipdeep.test:1080:u1:p1") {
		t.Fatalf("unexpected fulfillment payload: %+v", detail.Fulfillment)
	}
	if detail.Fulfillment.DeliveryData["schema"] != "static_ip_v1" {
		t.Fatalf("expected static_ip_v1 delivery schema, got %+v", detail.Fulfillment.DeliveryData)
	}

	currentResp["SuccessCount"] = 1
	currentResp["IpInfos"].([]map[string]any)[1]["Status"] = 3
	detail, err = adapter.GetOrder(context.Background(), UpstreamOrderRef{OrderNo: "IPD-1", DownstreamOrderNo: "DJ-1"})
	if err != nil {
		t.Fatalf("GetOrder partial_failed failed: %v", err)
	}
	if detail.Status != "partial_failed" || detail.SuccessCount != 1 || detail.FailedCount != 1 || detail.Fulfillment == nil {
		t.Fatalf("expected partial_failed with active fulfillment, got %+v", detail)
	}
	if !strings.Contains(detail.Fulfillment.Payload, "proxy1.ipdeep.test:1080:u1:p1") || strings.Contains(detail.Fulfillment.Payload, "proxy2.ipdeep.test") {
		t.Fatalf("expected partial_failed fulfillment to include only active IP, got %q", detail.Fulfillment.Payload)
	}

	// 4. 全部开通失败
	currentResp["SuccessCount"] = 0
	currentResp["IpInfos"].([]map[string]any)[0]["Status"] = 3
	detail, err = adapter.GetOrder(context.Background(), UpstreamOrderRef{OrderNo: "IPD-1", DownstreamOrderNo: "DJ-1"})
	if err != nil {
		t.Fatalf("GetOrder provision_failed failed: %v", err)
	}
	if detail.Status != "provision_failed" || detail.Fulfillment != nil {
		t.Fatalf("expected provision_failed without fulfillment, got %+v", detail)
	}
}

func TestIPDeepAdapterCatalogRenewAndRateLimitRetry(t *testing.T) {
	disableRequestPacing(t)
	apiKey, apiSecret := "ipdeep_key", "ipdeep_secret"

	var mu sync.Mutex
	seenNonces := make(map[string]bool)
	rateLimitOnce := true

	server := newMockIPDeepServer(t, apiKey, apiSecret, func(path string, env ipdeepRequestEnvelope, bizPlain string) (bool, string, string, any) {
		mu.Lock()
		if seenNonces[env.Nonce] {
			mu.Unlock()
			return false, "10005", "Duplicate request", nil
		}
		seenNonces[env.Nonce] = true
		shouldLimit := path == "/openApi/V2/StaticProxy/package" && rateLimitOnce
		if shouldLimit {
			rateLimitOnce = false
		}
		mu.Unlock()

		if shouldLimit {
			return false, "10007", "Request rate limit exceeded", nil
		}
		var request map[string]json.RawMessage
		if err := json.Unmarshal([]byte(bizPlain), &request); err != nil {
			t.Errorf("decode %s payload: %v", path, err)
			return false, "10001", "Bad request", nil
		}
		var expectedPayload string
		switch path {
		case "/openApi/V2/StaticProxy/package", "/openApi/V2/StaticProxy/products", "/openApi/V2/StaticProxy/area":
			expectedPayload = `{"ProxyType":"staticResidential"}`
		case "/openApi/V2/PayOrder/MoneyRenewStaticIp":
			expectedPayload = `{"InstanceIdList":[10001],"ReqOrderNo":"DJ-RENEW-1","StaticSetmealId":101}`
		case "/openApi/V2/PayOrder/GetStaticIpInfo", "/openApi/V2/StaticProxy/updateStaticPassword":
			expectedPayload = `{"InstanceId":10001}`
		case "/openApi/V2/PayOrder/MoneyChangeBandWidth":
			expectedPayload = `{"ChangeBandWidthPriceList":[{"InstanceId":10001,"Mbps":20}],"ReqOrderNo":"DJ-BW-1"}`
		}
		if expectedPayload != "" && string(mustJSON(request)) != expectedPayload {
			t.Errorf("unexpected %s payload: %s, want %s", path, bizPlain, expectedPayload)
		}
		switch path {
		case "/openApi/V2/StaticProxy/package":
			return true, "0", "Success", []map[string]any{
				{"Id": 101, "Name": "30天套餐", "Type": "staticResidential", "Day": 30},
			}
		case "/openApi/V2/StaticProxy/products":
			return true, "0", "Success", []map[string]any{
				{"Id": "prod-us-lax", "AreaCode": "NA", "CountryCode": "US", "CountryName": "US", "CityCode": "LAX", "CityName": "LA", "Price": 3.5, "Name": "US LA", "ProxyType": "staticResidential", "Protocol": "socks5"},
			}
		case "/openApi/V2/StaticProxy/area":
			return true, "0", "Success", []map[string]any{
				{"Code": "NA", "Name": "North America", "Level": 1, "Children": []map[string]any{{"Code": "US", "Name": "United States", "Level": 2}}},
			}
		case "/openApi/V2/PayOrder/MoneyRenewStaticIp":
			return true, "0", "Success", map[string]any{"OrderNo": "RENEW-001", "ReqOrderNo": "DJ-RENEW-1", "Status": 0}
		case "/openApi/V2/PayOrder/GetStaticIpInfo":
			return true, "0", "Success", map[string]any{"InstanceId": 10001, "Host": "h1", "Ip": "192.0.2.1", "Port": "1080", "Status": 1, "Password": "new-password"}
		case "/openApi/V2/StaticProxy/updateStaticPassword":
			return true, "0", "Success", nil
		case "/openApi/V2/PayOrder/MoneyChangeBandWidth":
			return true, "0", "Success", map[string]any{"OrderNo": "BW-001", "ReqOrderNo": "DJ-BW-1", "Status": 1}
		default:
			return false, "60001", "Not found", nil
		}
	})
	defer server.Close()

	adapter := NewIPDeepAdapter(&siteconnectiondomain.Connection{
		BaseURL:   server.URL,
		ApiKey:    apiKey,
		ApiSecret: apiSecret,
		Protocol:  constants.ConnectionProtocolIPDeep,
	})

	// 10007 限流重试应换用全新 nonce 并成功
	pkgs, err := adapter.ListStaticPackages(context.Background(), "isp")
	if err != nil || len(pkgs) != 1 || pkgs[0].ID != "101" || pkgs[0].DurationDays != 30 {
		t.Fatalf("ListStaticPackages failed: pkgs=%+v err=%v", pkgs, err)
	}
	products, err := adapter.ListStaticProducts(context.Background(), " ISP ")
	if err != nil || len(products) != 1 || products[0].ID != "prod-us-lax" || products[0].Price != "3.5" {
		t.Fatalf("ListStaticProducts failed: products=%+v err=%v", products, err)
	}
	areas, err := adapter.ListStaticAreas(context.Background(), "staticResidential")
	if err != nil || len(areas) != 1 || len(areas[0].Children) != 1 {
		t.Fatalf("ListStaticAreas failed: areas=%+v err=%v", areas, err)
	}
	renewResp, err := adapter.RenewStaticIPs(context.Background(), RenewStaticIPReq{
		DownstreamOrderNo:   "DJ-RENEW-1",
		ExternalInstanceIDs: []string{"10001"},
		ProviderPlanID:      "101",
	})
	if err != nil || !renewResp.OK || renewResp.OrderNo != "RENEW-001" {
		t.Fatalf("RenewStaticIPs failed: resp=%+v err=%v", renewResp, err)
	}
	ipInfo, err := adapter.GetStaticIP(context.Background(), "10001")
	if err != nil || ipInfo.ExternalInstanceID != "10001" || ipInfo.Status != "active" {
		t.Fatalf("GetStaticIP failed: info=%+v err=%v", ipInfo, err)
	}
	creds, err := adapter.RegenerateStaticCredentials(context.Background(), "10001")
	if err != nil || creds == nil || creds.Password != "new-password" {
		t.Fatalf("RegenerateStaticCredentials failed: creds=%+v err=%v", creds, err)
	}
	bwResp, err := adapter.ChangeBandwidth(context.Background(), ChangeBandwidthReq{
		DownstreamOrderNo: "DJ-BW-1",
		Items:             []ChangeBandwidthItem{{ExternalInstanceID: "10001", Mbps: 20}},
	})
	if err != nil || !bwResp.OK || bwResp.OrderNo != "BW-001" || bwResp.Status != "completed" {
		t.Fatalf("ChangeBandwidth failed: resp=%+v err=%v", bwResp, err)
	}
}

func TestIPDeepAdapterCatalogAllTypes(t *testing.T) {
	disableRequestPacing(t)
	apiKey, apiSecret := "ipdeep_key", "ipdeep_secret"
	server := newMockIPDeepServer(t, apiKey, apiSecret, func(path string, _ ipdeepRequestEnvelope, bizPlain string) (bool, string, string, any) {
		var request struct{ ProxyType string }
		if err := json.Unmarshal([]byte(bizPlain), &request); err != nil {
			t.Errorf("decode catalog payload: %v", err)
			return false, "10001", "Bad request", nil
		}
		var city string
		switch request.ProxyType {
		case "staticResidential":
			city = "LAX"
		case "staticDataCenter":
			city = "NYC"
		default:
			t.Errorf("unexpected ProxyType: %q", request.ProxyType)
			return false, "10001", "Bad ProxyType", nil
		}
		switch path {
		case "/openApi/V2/StaticProxy/package":
			rows := []map[string]any{{"Id": 101, "Day": 30}, {"Id": 102, "Day": 60}}
			if city == "NYC" {
				rows = []map[string]any{{"Id": "101", "Day": 30}, {"Id": 103, "Day": 90}}
			}
			return true, "0", "Success", rows
		case "/openApi/V2/StaticProxy/products":
			return true, "0", "Success", []map[string]any{{"Id": city, "CityCode": city, "Price": "3.5"}}
		case "/openApi/V2/StaticProxy/area":
			return true, "0", "Success", []ipdeepAreaNode{{
				Code: "NA", Level: 1, Children: []ipdeepAreaNode{{
					Code: "US", Level: 2, Children: []ipdeepAreaNode{{Code: city, Level: 3}},
				}},
			}}
		default:
			t.Errorf("unexpected path: %s", path)
			return false, "60001", "Not found", nil
		}
	})
	t.Cleanup(server.Close)
	adapter := NewIPDeepAdapter(&siteconnectiondomain.Connection{BaseURL: server.URL, ApiKey: apiKey, ApiSecret: apiSecret})
	ctx := context.Background()

	packages, err := adapter.ListStaticPackages(ctx, "")
	if err != nil || len(packages) != 4 || packages[0].ID != "101" || packages[1].ID != "102" || packages[2].ID != "101" || packages[2].Type != ipdeepStaticDataCenter || packages[3].ID != "103" {
		t.Fatalf("all packages: %+v, err=%v", packages, err)
	}
	products, err := adapter.ListStaticProducts(ctx, "")
	if err != nil || len(products) != 2 || products[0].ProxyType != "staticResidential" || products[1].ProxyType != "staticDataCenter" {
		t.Fatalf("all products: %+v, err=%v", products, err)
	}
	areas, err := adapter.ListStaticAreas(ctx, "")
	if err != nil || len(areas) != 1 || len(areas[0].Children) != 1 || len(areas[0].Children[0].Children) != 2 {
		t.Fatalf("all areas: %+v, err=%v", areas, err)
	}
	for _, filter := range []string{"dc", " STATICDATACENTER "} {
		products, err := adapter.ListStaticProducts(ctx, filter)
		if err != nil || len(products) != 1 || products[0].CityCode != "NYC" {
			t.Fatalf("%s products: %+v, err=%v", filter, products, err)
		}
	}
	if _, err := adapter.ListStaticAreas(ctx, "unknown"); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("invalid filter error = %v", err)
	}
}

func TestIPDeepAdapterRejectsUntrackableOrders(t *testing.T) {
	disableRequestPacing(t)
	apiKey, apiSecret := "ipdeep_key", "ipdeep_secret"
	server := newMockIPDeepServer(t, apiKey, apiSecret, func(path string, _ ipdeepRequestEnvelope, _ string) (bool, string, string, any) {
		if path != "/openApi/V2/PayOrder/MoneyChangeBandWidth" {
			t.Errorf("unexpected upstream call: %s", path)
			return false, "10001", "Bad request", nil
		}
		return true, "0", "Success", map[string]any{"Status": 1}
	})
	t.Cleanup(server.Close)
	adapter := NewIPDeepAdapter(&siteconnectiondomain.Connection{BaseURL: server.URL, ApiKey: apiKey, ApiSecret: apiSecret})
	ctx := context.Background()
	bandwidth := ChangeBandwidthReq{Items: []ChangeBandwidthItem{{ExternalInstanceID: "10001", Mbps: 20}}}
	checkInvalid := func(operation string, result *CreateUpstreamOrderResp, err error) {
		t.Helper()
		if err != nil || result == nil || result.OK || result.ErrorCode != "invalid_request" {
			t.Fatalf("%s without a business order number: result=%+v err=%v", operation, result, err)
		}
	}
	result, err := adapter.CreateOrder(ctx, CreateUpstreamOrderReq{
		UpstreamSpec: jsonmap.JSON{"area_code": "NA", "country_code": "US", "city_code": "LAX", "setmeal_id": "101"},
	})
	checkInvalid("purchase", result, err)
	result, err = adapter.RenewStaticIPs(ctx, RenewStaticIPReq{ExternalInstanceIDs: []string{"10001"}, ProviderPlanID: "101"})
	checkInvalid("renewal", result, err)
	result, err = adapter.ChangeBandwidth(ctx, bandwidth)
	checkInvalid("bandwidth", result, err)

	bandwidth.DownstreamOrderNo = "DJ-BW-1"
	result, err = adapter.ChangeBandwidth(ctx, bandwidth)
	if err == nil || result != nil || !strings.Contains(err.Error(), "without OrderNo") {
		t.Fatalf("bandwidth response without an upstream order number: result=%+v err=%v", result, err)
	}
}

func TestIPDeepErrorCodeOutOfStockNormalization(t *testing.T) {
	disableRequestPacing(t)

	codeCases := []struct {
		code string
		want string
	}{
		{code: "20001", want: "insufficient_balance"},
		{code: "40007", want: "invalid_request"},
		{code: "10001", want: "invalid_request"},
		{code: "401", want: "unauthorized"},
		{code: "10006", want: "unauthorized"},
		{code: "10008", want: "unauthorized"},
		{code: "1", want: "duplicate_order"},
		{code: "2", want: "duplicate_order"},
		{code: "60001", want: "not_found"},
		{code: "10007", want: "rate_limited"},
		{code: "10004", want: "timestamp_expired"},
		{code: "10005", want: "nonce_conflict"},
		{code: "product_out_of_stock", want: "product_out_of_stock"},
		{code: "OUT_OF_STOCK", want: "product_out_of_stock"},
		{code: " Stock_Insufficient ", want: "product_out_of_stock"},
		{code: "Insufficient_Stock", want: "product_out_of_stock"},
		{code: "", want: "upstream_error"},
		{code: "   ", want: "upstream_error"},
		{code: "50099", want: "ipdeep_50099"},
	}
	for _, tc := range codeCases {
		if got := normalizeIPDeepErrorCode(tc.code); got != tc.want {
			t.Errorf("normalizeIPDeepErrorCode(%q) = %q, want %q", tc.code, got, tc.want)
		}
	}

	bizCases := []struct {
		code    string
		message string
		want    string
	}{
		{code: "20001", message: "库存不足", want: "insufficient_balance"},
		{code: "20001", message: "out of stock", want: "insufficient_balance"},
		{code: "10001", message: "sold out", want: "invalid_request"},
		{code: "50012", message: "当前地区库存不足", want: "product_out_of_stock"},
		{code: "50012", message: "地区缺货", want: "product_out_of_stock"},
		{code: "50012", message: "暂无可用IP", want: "product_out_of_stock"},
		{code: "50012", message: "Selected city is Out of Stock", want: "product_out_of_stock"},
		{code: "50012", message: "Inventory insufficient for region", want: "product_out_of_stock"},
		{code: "", message: "余量不足", want: "product_out_of_stock"},
		{code: "50099", message: "upstream busy", want: "ipdeep_50099"},
	}
	for _, tc := range bizCases {
		if got := normalizeIPDeepBizError(tc.code, tc.message); got != tc.want {
			t.Errorf("normalizeIPDeepBizError(%q, %q) = %q, want %q", tc.code, tc.message, got, tc.want)
		}
	}

	var respCode, respMsg string
	server := newMockIPDeepServer(t, "oos-key", "oos-secret", func(path string, _ ipdeepRequestEnvelope, _ string) (bool, string, string, any) {
		if path != "/openApi/V2/PayOrder/MoneyBuyStaticIp" {
			t.Fatalf("unexpected path: %s", path)
		}
		return false, respCode, respMsg, nil
	})
	defer server.Close()

	adapter := NewIPDeepAdapter(&siteconnectiondomain.Connection{
		BaseURL:   server.URL,
		ApiKey:    "oos-key",
		ApiSecret: "oos-secret",
		Protocol:  constants.ConnectionProtocolIPDeep,
	})
	req := CreateUpstreamOrderReq{
		Quantity:          1,
		DownstreamOrderNo: "DJ-OOS-1",
		UpstreamSpec: jsonmap.JSON{
			"area_code":    "NA",
			"country_code": "US",
			"city_code":    "LAX",
			"setmeal_id":   "101",
		},
	}

	serverCases := []struct {
		name     string
		errCode  string
		errMsg   string
		wantCode string
	}{
		{name: "chinese_oos", errCode: "50012", errMsg: "当前城市库存不足，请更换地区", wantCode: "product_out_of_stock"},
		{name: "english_oos", errCode: "50013", errMsg: "No available IP in selected city", wantCode: "product_out_of_stock"},
		{name: "balance_wins_over_stock_msg", errCode: "20001", errMsg: "余额不足且库存不足", wantCode: "insufficient_balance"},
		{name: "unrelated_numeric", errCode: "50099", errMsg: "Temporary gateway error", wantCode: "ipdeep_50099"},
	}
	for _, tc := range serverCases {
		t.Run(tc.name, func(t *testing.T) {
			respCode = tc.errCode
			respMsg = tc.errMsg
			resp, err := adapter.CreateOrder(context.Background(), req)
			if err != nil {
				t.Fatalf("CreateOrder returned transport error: %v", err)
			}
			if resp == nil || resp.OK || resp.ErrorCode != tc.wantCode {
				t.Fatalf("CreateOrder got resp=%+v, want OK=false ErrorCode=%q", resp, tc.wantCode)
			}
		})
	}
}

func TestIPDeepCapabilitiesAndResidentialDatacenterOffers(t *testing.T) {
	disableRequestPacing(t)

	wantCaps := ProviderCapabilities{
		SupportsCatalogSync:     false,
		SupportsRenew:           true,
		SupportsChangePassword:  true,
		SupportsChangeBandwidth: true,
		SupportsReplaceIP:       false,
		SupportsPerIPWhitelist:  false,
		SupportsCancelOrder:     false,
		SupportsWebhook:         false,
		IdempotentOnReqOrderNo:  false,
		SupportsLiveQuote:       false,
		SupportsLiveStock:       false,
		SupportsExpiredRenew:    false,
		RenewCutoffMinutes:      720,
		RenewScope:              "instance",
		SupportsCustomPassword:  false,
	}
	if got := ProtocolCapabilities(constants.ConnectionProtocolIPDeep); got != wantCaps {
		t.Fatalf("ProtocolCapabilities(ipdeep) mismatch:\n got: %+v\nwant: %+v", got, wantCaps)
	}

	var mu sync.Mutex
	requestedTypes := make(map[string]int)
	server := newMockIPDeepServer(t, "cap-key", "cap-secret", func(path string, _ ipdeepRequestEnvelope, plain string) (bool, string, string, any) {
		var req struct {
			ProxyType string `json:"ProxyType"`
		}
		if err := json.Unmarshal([]byte(plain), &req); err != nil {
			t.Fatalf("decode catalog req: %v", err)
		}
		mu.Lock()
		requestedTypes[req.ProxyType]++
		mu.Unlock()

		switch path {
		case "/openApi/V2/StaticProxy/products":
			if req.ProxyType == ipdeepStaticDataCenter {
				return true, "0", "Success", []map[string]any{
					{"Id": "dc-de-fra", "AreaCode": "EU", "CountryCode": "DE", "CityCode": "FRA", "Price": "2.20", "ProxyType": ipdeepStaticDataCenter},
					{"Id": "dc-incomplete", "AreaCode": "", "CountryCode": "DE", "CityCode": "BER", "Price": "2.20", "ProxyType": ipdeepStaticDataCenter},
				}
			}
			return true, "0", "Success", []map[string]any{
				{"Id": "res-us-lax", "AreaCode": "NA", "CountryCode": "US", "CityCode": "LAX", "Price": "5.00", "ProxyType": ipdeepStaticResidential},
				{"Id": "res-incomplete", "AreaCode": "NA", "CountryCode": "US", "CityCode": "", "Price": "5.00", "ProxyType": ipdeepStaticResidential},
				{"Id": "special-subnet-24", "AreaCode": "NA", "CountryCode": "US", "CityCode": "SJC", "Price": "199.00", "ProxyType": "specialOffer24"},
			}
		case "/openApi/V2/StaticProxy/package":
			if req.ProxyType == ipdeepStaticDataCenter {
				return true, "0", "Success", []map[string]any{
					{"Id": 201, "Name": "30d DC", "Type": ipdeepStaticDataCenter, "Day": 30},
					{"Id": 202, "Name": "60d DC", "Type": ipdeepStaticDataCenter, "Day": 60},
				}
			}
			return true, "0", "Success", []map[string]any{
				{"Id": 101, "Name": "30d Res", "Type": ipdeepStaticResidential, "Day": 30},
				{"Id": 102, "Name": "90d Res", "Type": ipdeepStaticResidential, "Day": 90},
				{"Id": 103, "Name": "invalid", "Type": ipdeepStaticResidential, "Day": 0},
				{"Id": 104, "Name": "special /24", "Type": "specialOffer24", "Day": 30},
			}
		default:
			t.Fatalf("unexpected path: %s", path)
			return false, "", "", nil
		}
	})
	defer server.Close()

	adapter := NewIPDeepAdapter(&siteconnectiondomain.Connection{
		BaseURL:   server.URL,
		ApiKey:    "cap-key",
		ApiSecret: "cap-secret",
		Protocol:  constants.ConnectionProtocolIPDeep,
	})
	if got := adapter.Capabilities(); got != wantCaps {
		t.Fatalf("IPDeepAdapter.Capabilities() mismatch:\n got: %+v\nwant: %+v", got, wantCaps)
	}

	offers, err := adapter.ListStaticOffers(context.Background())
	if err != nil {
		t.Fatalf("ListStaticOffers failed: %v", err)
	}
	if len(requestedTypes) != 2 || requestedTypes[ipdeepStaticResidential] != 2 || requestedTypes[ipdeepStaticDataCenter] != 2 {
		t.Fatalf("expected only residential and datacenter catalog queries, got %+v", requestedTypes)
	}
	if len(offers) != 4 {
		t.Fatalf("expected 4 offers (2 residential + 2 datacenter), got %d: %+v", len(offers), offers)
	}

	type offerKey struct {
		productID    string
		proxyType    string
		price        string
		packageID    string
		durationDays int
	}
	seen := make(map[offerKey]bool, len(offers))
	for _, offer := range offers {
		if offer.Mbps != 10 || offer.QuoteBasis != "catalog" || !strings.EqualFold(offer.Product.ProxyType, offer.Package.Type) {
			t.Fatalf("invalid offer metadata/pairing: %+v", offer)
		}
		seen[offerKey{
			productID:    offer.Product.ID,
			proxyType:    offer.Product.ProxyType,
			price:        offer.Product.Price,
			packageID:    offer.Package.ID,
			durationDays: offer.Package.DurationDays,
		}] = true
	}
	expected := []offerKey{
		{productID: "res-us-lax", proxyType: ipdeepStaticResidential, price: "5.00", packageID: "101", durationDays: 30},
		{productID: "res-us-lax", proxyType: ipdeepStaticResidential, price: "5.00", packageID: "102", durationDays: 90},
		{productID: "dc-de-fra", proxyType: ipdeepStaticDataCenter, price: "2.20", packageID: "201", durationDays: 30},
		{productID: "dc-de-fra", proxyType: ipdeepStaticDataCenter, price: "2.20", packageID: "202", durationDays: 60},
	}
	for _, want := range expected {
		if !seen[want] {
			t.Errorf("missing expected offer %+v in %+v", want, offers)
		}
	}
}

func BenchmarkIPDeepListStaticOffers(b *testing.B) {
	restore := SetRequestPacing(0, 0)
	b.Cleanup(restore)

	const (
		apiKey    = "bench-key"
		apiSecret = "bench-secret"
	)

	makePackages := func(proxyType string, baseID int) []map[string]any {
		return []map[string]any{
			{"Id": baseID + 1, "Name": "30d", "Type": proxyType, "Day": 30},
			{"Id": baseID + 2, "Name": "60d", "Type": proxyType, "Day": 60},
			{"Id": baseID + 3, "Name": "90d", "Type": proxyType, "Day": 90},
			{"Id": baseID + 4, "Name": "180d", "Type": proxyType, "Day": 180},
		}
	}
	makeProducts := func(proxyType string, count int) []map[string]any {
		rows := make([]map[string]any, 0, count)
		for i := 0; i < count; i++ {
			code := int64ToString(int64(i + 1))
			rows = append(rows, map[string]any{
				"Id":          proxyType + "-" + code,
				"AreaCode":    "NA",
				"AreaName":    "North America",
				"CountryCode": "US",
				"CountryName": "United States",
				"CityCode":    "C" + code,
				"CityName":    "City " + code,
				"Price":       "3.50",
				"Name":        "US City " + code,
				"ProxyType":   proxyType,
				"Protocol":    "socks5",
			})
		}
		return rows
	}

	encryptPayload := func(v any) string {
		raw, err := json.Marshal(v)
		if err != nil {
			b.Fatalf("marshal bench payload: %v", err)
		}
		enc, err := ipdeepEncryptJSON(string(raw), apiKey, apiSecret)
		if err != nil {
			b.Fatalf("encrypt bench payload: %v", err)
		}
		return enc
	}

	resProductsEnc := encryptPayload(makeProducts(ipdeepStaticResidential, 25))
	dcProductsEnc := encryptPayload(makeProducts(ipdeepStaticDataCenter, 25))
	resPackagesEnc := encryptPayload(makePackages(ipdeepStaticResidential, 100))
	dcPackagesEnc := encryptPayload(makePackages(ipdeepStaticDataCenter, 200))

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var env ipdeepRequestEnvelope
		if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		bizPlain, err := ipdeepDecryptJSON(*env.Data, apiKey, apiSecret)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var req struct {
			ProxyType string `json:"ProxyType"`
		}
		if err := json.Unmarshal([]byte(bizPlain), &req); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var resData string
		switch r.URL.Path {
		case "/openApi/V2/StaticProxy/products":
			if req.ProxyType == ipdeepStaticDataCenter {
				resData = dcProductsEnc
			} else {
				resData = resProductsEnc
			}
		case "/openApi/V2/StaticProxy/package":
			if req.ProxyType == ipdeepStaticDataCenter {
				resData = dcPackagesEnc
			} else {
				resData = resPackagesEnc
			}
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"Success": true,
			"ErrCode": "0",
			"ErrMsg":  "Success",
			"ResData": resData,
		})
	}))
	defer server.Close()

	adapter := NewIPDeepAdapter(&siteconnectiondomain.Connection{
		BaseURL:   server.URL,
		ApiKey:    apiKey,
		ApiSecret: apiSecret,
		Protocol:  constants.ConnectionProtocolIPDeep,
	})
	ctx := context.Background()

	offers, err := adapter.ListStaticOffers(ctx)
	if err != nil {
		b.Fatalf("warmup ListStaticOffers failed: %v", err)
	}
	if len(offers) != 200 {
		b.Fatalf("expected 200 offers, got %d", len(offers))
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := adapter.ListStaticOffers(ctx)
		if err != nil {
			b.Fatalf("ListStaticOffers failed: %v", err)
		}
		if len(got) != 200 {
			b.Fatalf("expected 200 offers, got %d", len(got))
		}
	}
}
