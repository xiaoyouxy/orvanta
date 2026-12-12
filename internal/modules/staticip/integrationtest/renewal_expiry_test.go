package staticip_test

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
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	staticipsupplybootstrap "github.com/dujiao-next/internal/bootstrap/staticipsupply"
	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	affiliateapp "github.com/dujiao-next/internal/modules/affiliate/application"
	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"
	affiliategormstore "github.com/dujiao-next/internal/modules/affiliate/infrastructure/gormstore"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	mappinggormstore "github.com/dujiao-next/internal/modules/catalog/mapping/infrastructure/gormstore"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	coupondomain "github.com/dujiao-next/internal/modules/coupon/domain"
	coupongormstore "github.com/dujiao-next/internal/modules/coupon/infrastructure/gormstore"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	externalidentitydomain "github.com/dujiao-next/internal/modules/identity/externalidentity/domain"
	externalidentitystore "github.com/dujiao-next/internal/modules/identity/externalidentity/infrastructure/gormstore"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	procurementapp "github.com/dujiao-next/internal/modules/procurement/application"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	procurementgormstore "github.com/dujiao-next/internal/modules/procurement/infrastructure/gormstore"
	procurementmapping "github.com/dujiao-next/internal/modules/procurement/infrastructure/mappingreader"
	procurementorder "github.com/dujiao-next/internal/modules/procurement/infrastructure/orderreader"
	procurementupstream "github.com/dujiao-next/internal/modules/procurement/infrastructure/upstreamgateway"
	reseller "github.com/dujiao-next/internal/modules/reseller/contract"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	settingsmessaging "github.com/dujiao-next/internal/modules/settings/schema/messaging"
	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	siteconnectiongormstore "github.com/dujiao-next/internal/modules/siteconnection/infrastructure/gormstore"
	staticipapp "github.com/dujiao-next/internal/modules/staticip/application"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	staticipdomain "github.com/dujiao-next/internal/modules/staticip/domain"
	staticipgormstore "github.com/dujiao-next/internal/modules/staticip/infrastructure/gormstore"
	staticipnotifier "github.com/dujiao-next/internal/modules/staticip/infrastructure/notifier"
	staticiporderadapter "github.com/dujiao-next/internal/modules/staticip/infrastructure/orderadapter"
	staticiporderreader "github.com/dujiao-next/internal/modules/staticip/infrastructure/orderreader"
	staticipprovider "github.com/dujiao-next/internal/modules/staticip/infrastructure/providergateway"
	staticiphttp "github.com/dujiao-next/internal/modules/staticip/transport/http"
	staticipsupplyapp "github.com/dujiao-next/internal/modules/staticipsupply/application"
	staticipsupplycontract "github.com/dujiao-next/internal/modules/staticipsupply/contract"
	staticipsupplydomain "github.com/dujiao-next/internal/modules/staticipsupply/domain"
	staticipsupplygormstore "github.com/dujiao-next/internal/modules/staticipsupply/infrastructure/gormstore"
	"github.com/dujiao-next/internal/persistence/gormutil"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/telegramidentity"
	"github.com/dujiao-next/internal/upstream"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestMain(m *testing.M) {
	restore := upstream.SetRequestPacing(0, 0)
	code := m.Run()
	restore()
	os.Exit(code)
}

type mockIPDeepReqEnvelope struct {
	Key       string  `json:"key"`
	Timestamp int64   `json:"timestamp"`
	Nonce     string  `json:"nonce"`
	Data      *string `json:"data"`
	Language  string  `json:"language"`
	Sign      string  `json:"sign"`
}

func newMockIPDeepServer(t *testing.T, apiKey, apiSecret string, handler func(path string, bizPlain string) (bool, string, string, any)) *httptest.Server {
	t.Helper()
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

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var env mockIPDeepReqEnvelope
		if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		dataForSign := ""
		if env.Data != nil {
			dataForSign = *env.Data
		}
		if env.Sign != signParams(map[string]string{
			"key":       env.Key,
			"timestamp": strconv.FormatInt(env.Timestamp, 10),
			"nonce":     env.Nonce,
			"data":      dataForSign,
			"language":  env.Language,
		}) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"Success": false, "ErrCode": "10006", "ErrMsg": "Invalid signature"})
			return
		}
		bizPlain := ""
		if env.Data != nil && *env.Data != "" {
			bizPlain = decrypt(*env.Data)
		}
		ok, errCode, errMsg, resObj := handler(r.URL.Path, bizPlain)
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
}

func setupP4TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s_%d?mode=memory&cache=shared", t.Name(), time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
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
		&externalidentitydomain.Identity{},
		&siteconnectiondomain.Connection{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&mappingdomain.Mapping{},
		&mappingdomain.SKUMapping{},
		&coupondomain.Coupon{},
		&coupondomain.CouponUsage{},
		&cardsecretdomain.Batch{},
		&cardsecretdomain.Secret{},
		&paymentdomain.Payment{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&procurementdomain.Order{},
		&staticipdomain.Instance{},
		&staticipdomain.RenewPlan{},
		&staticipdomain.Operation{},
	); err != nil {
		t.Fatalf("automigrate p4 tables: %v", err)
	}
	return db
}

type stubExpireMinutesReader struct {
	minutes int
}

func (s stubExpireMinutesReader) GetOrderPaymentExpireMinutes(defaultValue int) (int, error) {
	if s.minutes > 0 {
		return s.minutes, nil
	}
	return defaultValue, nil
}

type recordingTimeoutQueue struct {
	mu       sync.Mutex
	payloads []queue.OrderTimeoutCancelPayload
	delays   []time.Duration
}

func (q *recordingTimeoutQueue) EnqueueOrderTimeoutCancel(payload queue.OrderTimeoutCancelPayload, delay time.Duration) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.payloads = append(q.payloads, payload)
	q.delays = append(q.delays, delay)
	return nil
}

type recordedEmail struct {
	To      string
	Subject string
	Body    string
}

type recordingEmailSender struct {
	mu     sync.Mutex
	emails []recordedEmail
}

func (r *recordingEmailSender) SendCustomEmail(toEmail, subject, body string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.emails = append(r.emails, recordedEmail{To: toEmail, Subject: subject, Body: body})
	return nil
}

func (r *recordingEmailSender) snapshot() []recordedEmail {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := make([]recordedEmail, len(r.emails))
	copy(cp, r.emails)
	return cp
}

type recordedTelegram struct {
	ChatID  string
	Message string
}

type recordingTelegramSender struct {
	mu   sync.Mutex
	msgs []recordedTelegram
}

func (r *recordingTelegramSender) SendMessage(_ context.Context, chatID, message string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.msgs = append(r.msgs, recordedTelegram{ChatID: chatID, Message: message})
	return nil
}

func (r *recordingTelegramSender) snapshot() []recordedTelegram {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := make([]recordedTelegram, len(r.msgs))
	copy(cp, r.msgs)
	return cp
}

type stubSMTPSettingReader struct {
	enabled bool
}

func (s stubSMTPSettingReader) GetSMTPSetting(_ config.EmailConfig) (settingsmessaging.SMTPSetting, error) {
	return settingsmessaging.SMTPSetting{Enabled: s.enabled}, nil
}

type stubPeriodicLock struct {
	allow bool
	calls atomic.Int32
}

func (l *stubPeriodicLock) Claim(_ context.Context, _ string, _ time.Duration) (bool, error) {
	l.calls.Add(1)
	return l.allow, nil
}

func buildFullP4Services(
	t *testing.T,
	db *gorm.DB,
	connSvc *siteconnectionapp.Service,
	timeoutQueue *recordingTimeoutQueue,
	expiryNotifier staticipcontract.ExpiryNotifier,
	periodicLock staticipcontract.PeriodicLock,
	scanPageSize int,
) (*staticipapp.Service, *procurementapp.Service, *staticipgormstore.Store) {
	t.Helper()
	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key-32-bytes-minimum!!")
	var tq staticiporderadapter.TimeoutCancelEnqueuer = &recordingTimeoutQueue{}
	if timeoutQueue != nil {
		tq = timeoutQueue
	}
	staticIPSvc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  staticipprovider.New(connSvc),
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
		Operations:       store,
		OrderCreator: staticiporderadapter.New(
			store,
			stubExpireMinutesReader{minutes: 20},
			15,
			tq,
		),
		ExpiryNotifier:     expiryNotifier,
		PeriodicLock:       periodicLock,
		ExpiryScanPageSize: scanPageSize,
	})
	procSvc := procurementapp.NewService(procurementapp.Options{
		Repository:               procurementgormstore.New(db),
		Orders:                   procurementorder.New(orderStore),
		ProductMappings:          procurementmapping.NewProducts(mappinggormstore.NewMappingStore(db)),
		SKUMappings:              procurementmapping.NewSKUs(mappinggormstore.NewSKUMappingStore(db)),
		Connections:              procurementupstream.New(connSvc),
		OrderLifecycle:           procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
		OperationResolver:        staticIPSvc,
		FulfillmentHook:          staticIPSvc,
		OperationTerminationHook: staticIPSvc,
	})
	return staticIPSvc, procSvc, store
}

func TestRenewFullFlowSingleAndBatchAndReplayIdempotency(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	timeoutQueue := &recordingTimeoutQueue{}

	now := time.Now().UTC().Truncate(time.Second)
	expiringAt1 := now.Add(24 * time.Hour)
	expiringSoonAt := now.Add(36 * time.Hour)
	extendedExpire1 := expiringAt1.Add(30 * 24 * time.Hour)
	extendedExpire2 := expiringSoonAt.Add(30 * 24 * time.Hour)

	var (
		mu             sync.Mutex
		renewRequests  []map[string]any
		orderSeq       int
		orderPayloads  = map[string]map[string]any{}
		returnEmptyIPs bool
	)

	mockIPDeep := newMockIPDeepServer(t, "k-renew", "s-renew", func(path string, bizPlain string) (bool, string, string, any) {
		mu.Lock()
		defer mu.Unlock()
		switch path {
		case "/openApi/V2/PayOrder/MoneyRenewStaticIp":
			var req map[string]any
			_ = json.Unmarshal([]byte(bizPlain), &req)
			renewRequests = append(renewRequests, req)
			orderSeq++
			upOrderNo := fmt.Sprintf("IPD-RENEW-%d", orderSeq)
			orderPayloads[upOrderNo] = req
			return true, "0", "Success", map[string]any{
				"OrderNo":    upOrderNo,
				"ReqOrderNo": req["ReqOrderNo"],
				"Status":     0,
			}
		case "/openApi/V2/PayOrder/info":
			var req map[string]string
			_ = json.Unmarshal([]byte(bizPlain), &req)
			upNo := req["OrderNo"]
			orig := orderPayloads[upNo]
			if returnEmptyIPs {
				return true, "0", "Success", map[string]any{
					"OrderNo":      upNo,
					"OrderPrice":   "5.00",
					"SuccessCount": 1,
					"OrderStatus":  1,
					"IpInfos":      []any{},
				}
			}
			rawIDs, _ := orig["InstanceIdList"].([]any)
			ipInfos := make([]map[string]any, 0, len(rawIDs))
			for _, idVal := range rawIDs {
				idNum := int64(idVal.(float64))
				exp := extendedExpire1
				ipAddr := "198.51.100.10"
				if idNum == 20002 {
					exp = extendedExpire2
					ipAddr = "198.51.100.11"
				}
				ipInfos = append(ipInfos, map[string]any{
					"InstanceId":  idNum,
					"Host":        fmt.Sprintf("node-%d.proxy.example", idNum),
					"Ip":          ipAddr,
					"Port":        1080,
					"UserName":    "u-renew",
					"Password":    "p-renew",
					"Protocol":    "socks5",
					"Status":      1,
					"Mbps":        50,
					"ExpireTime":  exp.Format("2006-01-02 15:04:05"),
					"CountryCode": "US",
					"CountryName": "United States",
					"CityCode":    "LA",
					"CityName":    "Los Angeles",
				})
			}
			return true, "0", "Success", map[string]any{
				"OrderNo":      upNo,
				"OrderPrice":   fmt.Sprintf("%.2f", float64(len(rawIDs))*5.0),
				"SuccessCount": len(rawIDs),
				"OrderStatus":  1,
				"IpInfos":      ipInfos,
			}
		default:
			return false, "60001", "not found", nil
		}
	})
	defer mockIPDeep.Close()

	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:               "ipdeep-main",
		BaseURL:            mockIPDeep.URL,
		ApiKey:             "k-renew",
		ApiSecret:          "s-renew",
		Protocol:           constants.ConnectionProtocolIPDeep,
		ExchangeRate:       7.0,
		PriceMarkupPercent: 20,
		AllowNewPurchase:   &trueVal,
		AllowRenew:         &trueVal,
	})
	if err != nil {
		t.Fatalf("create site connection: %v", err)
	}

	staticIPSvc, procSvc, store := buildFullP4Services(t, db, connSvc, timeoutQueue, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "us-la-p4", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	planPrice := decimal.RequireFromString("42.00")
	planUp := decimal.RequireFromString("5.00")
	bindView, err := staticIPSvc.BindSKU(context.Background(), staticipcontract.BindSKUInput{
		ConnectionID:   conn.ID,
		LocalProductID: prod.ID,
		LocalSKUID:     sku.ID,
		Spec: staticipdomain.Spec{
			ProxyType:   "static_residential",
			AreaCode:    "NA",
			CountryCode: "US",
			CityCode:    "LA",
			SetmealID:   "30",
			NativeType:  1,
			Mbps:        50,
			Protocol:    "socks5",
		},
		RenewPlans: []staticipdomain.RenewPlanInput{
			{
				ProviderPlanID: "101",
				Name:           "30天续费",
				DurationDays:   30,
				UpstreamPrice:  &planUp,
				PriceAmount:    &planPrice,
				Currency:       "CNY",
			},
		},
	})
	if err != nil {
		t.Fatalf("BindSKU: %v", err)
	}
	planID := bindView.RenewPlans[0].ID

	remExp := expiringSoonAt.Truncate(time.Second)
	inst1 := &staticipdomain.Instance{
		UserID:             501,
		OrderID:            1,
		OrderNo:            "DJ-INIT-1",
		ProcurementOrderID: 1,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		SpecKey:            bindView.SpecKey,
		ExternalInstanceID: "20001",
		Host:               "node-20001.proxy.example",
		ExitIP:             "198.51.100.10",
		Port:               "1080",
		Status:             constants.StaticIPStatusExpiringSoon,
		ExpireAt:           &expiringAt1,
		RemindedTierDays:   1,
		RemindedExpireAt:   &remExp,
	}
	inst2 := &staticipdomain.Instance{
		UserID:             501,
		OrderID:            2,
		OrderNo:            "DJ-INIT-2",
		ProcurementOrderID: 2,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		SpecKey:            bindView.SpecKey,
		ExternalInstanceID: "20002",
		Host:               "node-20002.proxy.example",
		ExitIP:             "198.51.100.11",
		Port:               "1080",
		Status:             constants.StaticIPStatusExpiringSoon,
		ExpireAt:           &expiringSoonAt,
		RemindedTierDays:   3,
		RemindedExpireAt:   &remExp,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst1, inst2}); err != nil {
		t.Fatalf("seed instances: %v", err)
	}

	renewView, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      501,
		InstanceIDs: []uint{inst1.ID, inst2.ID, inst1.ID},
		RenewPlanID: planID,
		ClientIP:    "203.0.113.9",
	})
	if err != nil {
		t.Fatalf("CreateRenewOrder batch: %v", err)
	}
	if renewView.Quantity != 2 || renewView.TotalAmount.String() != "84.00" || renewView.UnitPrice.String() != "42.00" || renewView.Currency != "CNY" {
		t.Fatalf("unexpected batch renew view: %+v", renewView)
	}
	if renewView.Status != constants.OrderStatusPendingPayment || renewView.ExpiresAt == nil {
		t.Fatalf("expected pending_payment with expires_at, got %+v", renewView)
	}
	if len(timeoutQueue.payloads) != 1 || timeoutQueue.payloads[0].OrderID != renewView.OrderID || timeoutQueue.delays[0] != 20*time.Minute {
		t.Fatalf("timeout cancel not enqueued cleanly: payloads=%+v delays=%+v", timeoutQueue.payloads, timeoutQueue.delays)
	}

	spec, resolved, err := staticIPSvc.ResolveForOrder(renewView.OrderID)
	if err != nil || !resolved || spec == nil {
		t.Fatalf("ResolveForOrder failed: resolved=%v err=%v", resolved, err)
	}
	if spec.ConnectionID != conn.ID || spec.ActionType != constants.ProcurementActionRenew || spec.ExpectedQuantity != 2 {
		t.Fatalf("unexpected operation spec: %+v", spec)
	}

	if err := db.Model(&orderdomain.Order{}).Where("id = ?", renewView.OrderID).Update("status", constants.OrderStatusPaid).Error; err != nil {
		t.Fatalf("mark renew order paid: %v", err)
	}
	if err := procSvc.CreateForOrder(renewView.OrderID); err != nil {
		t.Fatalf("CreateForOrder: %v", err)
	}
	var procOrder procurementdomain.Order
	if err := db.Where("local_order_id = ?", renewView.OrderID).First(&procOrder).Error; err != nil {
		t.Fatalf("load procurement order: %v", err)
	}
	if procOrder.ActionType != constants.ProcurementActionRenew || procOrder.ConnectionID != conn.ID || procOrder.ExpectedQuantity != 2 {
		t.Fatalf("unexpected procurement order: %+v", procOrder)
	}
	if err := procSvc.SubmitToUpstream(procOrder.ID); err != nil {
		t.Fatalf("SubmitToUpstream: %v", err)
	}
	if err := procSvc.PollUpstreamStatus(procOrder.ID); err != nil {
		t.Fatalf("PollUpstreamStatus: %v", err)
	}

	mu.Lock()
	if len(renewRequests) != 1 || renewRequests[0]["StaticSetmealId"].(float64) != 101 {
		t.Fatalf("unexpected MoneyRenewStaticIp request: %+v", renewRequests)
	}
	idList := renewRequests[0]["InstanceIdList"].([]any)
	if len(idList) != 2 || int64(idList[0].(float64)) != 20001 || int64(idList[1].(float64)) != 20002 {
		t.Fatalf("unexpected InstanceIdList: %+v", idList)
	}
	mu.Unlock()

	reloaded1, _ := store.GetByID(inst1.ID)
	reloaded2, _ := store.GetByID(inst2.ID)
	if reloaded1.Status != constants.StaticIPStatusActive || reloaded1.ExpireAt == nil || !reloaded1.ExpireAt.Equal(extendedExpire1) {
		t.Fatalf("inst1 not properly renewed: %+v", reloaded1)
	}
	if reloaded1.RemindedTierDays != 0 || reloaded1.RemindedExpireAt != nil {
		t.Fatalf("inst1 reminder tracking not reset: tier=%d exp=%v", reloaded1.RemindedTierDays, reloaded1.RemindedExpireAt)
	}
	if reloaded2.Status != constants.StaticIPStatusActive || reloaded2.ExpireAt == nil || !reloaded2.ExpireAt.Equal(extendedExpire2) {
		t.Fatalf("inst2 not properly renewed: %+v", reloaded2)
	}
	if reloaded2.RemindedTierDays != 0 || reloaded2.RemindedExpireAt != nil {
		t.Fatalf("inst2 reminder tracking not reset: tier=%d exp=%v", reloaded2.RemindedTierDays, reloaded2.RemindedExpireAt)
	}

	op, err := store.GetByOrderID(renewView.OrderID)
	if err != nil || op == nil {
		t.Fatalf("reload operation: %v", err)
	}
	if op.Status != constants.StaticIPOperationStatusCompleted || op.CompletedAt == nil || op.ProcurementOrderID != procOrder.ID {
		t.Fatalf("unexpected completed operation: %+v", op)
	}
	if op.ResultMeta["upstream_order_no"] != "IPD-RENEW-1" {
		t.Fatalf("missing upstream_order_no in operation result_meta: %+v", op.ResultMeta)
	}

	var fulfillment fulfillmentdomain.Fulfillment
	if err := db.Where("order_id = ?", renewView.OrderID).First(&fulfillment).Error; err != nil {
		t.Fatalf("load renew order fulfillment: %v", err)
	}
	if fulfillment.LogisticsJSON["schema"] != "static_ip_v1" || fulfillment.LogisticsJSON["action"] != constants.ProcurementActionRenew {
		t.Fatalf("unexpected fulfillment logistics_json: %+v", fulfillment.LogisticsJSON)
	}
	if _, hasReceipt := fulfillment.LogisticsJSON["renew_receipt"]; !hasReceipt {
		t.Fatalf("missing renew_receipt in fulfillment logistics_json: %+v", fulfillment.LogisticsJSON)
	}
	if strings.TrimSpace(fulfillment.Payload) == "" {
		t.Fatalf("expected non-empty renew fulfillment payload")
	}

	db.First(&procOrder, procOrder.ID)
	if err := staticIPSvc.OnProcurementFulfilled(&procOrder, &procurementcontract.Fulfillment{}); err != nil {
		t.Fatalf("replay OnProcurementFulfilled failed: %v", err)
	}
	afterReplay1, _ := store.GetByID(inst1.ID)
	if !afterReplay1.ExpireAt.Equal(extendedExpire1) {
		t.Fatalf("replay modified inst1 expire_at: got %v, want %v", afterReplay1.ExpireAt, extendedExpire1)
	}

	mu.Lock()
	returnEmptyIPs = true
	mu.Unlock()

	singleView, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      501,
		InstanceIDs: []uint{inst1.ID},
		RenewPlanID: planID,
	})
	if err != nil {
		t.Fatalf("CreateRenewOrder single: %v", err)
	}
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", singleView.OrderID).Update("status", constants.OrderStatusPaid).Error; err != nil {
		t.Fatalf("mark single renew order paid: %v", err)
	}
	if err := procSvc.CreateForOrder(singleView.OrderID); err != nil {
		t.Fatalf("CreateForOrder single: %v", err)
	}
	var procSingle procurementdomain.Order
	db.Where("local_order_id = ?", singleView.OrderID).First(&procSingle)
	if err := procSvc.SubmitToUpstream(procSingle.ID); err != nil {
		t.Fatalf("SubmitToUpstream single: %v", err)
	}
	if err := procSvc.PollUpstreamStatus(procSingle.ID); err != nil {
		t.Fatalf("PollUpstreamStatus single: %v", err)
	}

	afterSingle1, _ := store.GetByID(inst1.ID)
	wantFallbackExpire := extendedExpire1.Add(30 * 24 * time.Hour)
	if afterSingle1.ExpireAt == nil || !afterSingle1.ExpireAt.Equal(wantFallbackExpire) {
		t.Fatalf("fallback expire_at mismatch: got %v, want %v", afterSingle1.ExpireAt, wantFallbackExpire)
	}
	var singleFulfillment fulfillmentdomain.Fulfillment
	if err := db.Where("order_id = ?", singleView.OrderID).First(&singleFulfillment).Error; err != nil {
		t.Fatalf("expected fulfillment inserted even when upstream IpInfos empty: %v", err)
	}
	if singleFulfillment.LogisticsJSON["action"] != constants.ProcurementActionRenew {
		t.Fatalf("unexpected fallback fulfillment logistics_json: %+v", singleFulfillment.LogisticsJSON)
	}
}

func TestRenewStrongRoutingSurvivesCrossVendorSKURebind(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())

	var callsA, callsB atomic.Int32
	serverA := newMockIPDeepServer(t, "k-a", "s-a", func(path string, _ string) (bool, string, string, any) {
		if path == "/openApi/V2/PayOrder/MoneyRenewStaticIp" {
			callsA.Add(1)
			return true, "0", "Success", map[string]any{"OrderNo": "A-REN-1", "Status": 0}
		}
		return false, "60001", "not found", nil
	})
	defer serverA.Close()

	serverB := newMockIPDeepServer(t, "k-b", "s-b", func(path string, _ string) (bool, string, string, any) {
		if path == "/openApi/V2/PayOrder/MoneyRenewStaticIp" {
			callsB.Add(1)
			return true, "0", "Success", map[string]any{"OrderNo": "B-REN-1", "Status": 0}
		}
		return false, "60001", "not found", nil
	})
	defer serverB.Close()

	trueVal := true
	connA, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "provider-A", BaseURL: serverA.URL, ApiKey: "k-a", ApiSecret: "s-a",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	connB, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "provider-B", BaseURL: serverB.URL, ApiKey: "k-b", ApiSecret: "s-b",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})

	staticIPSvc, procSvc, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "rebind-sku-p4", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	priceA := decimal.RequireFromString("38.00")
	bindA, err := staticIPSvc.BindSKU(context.Background(), staticipcontract.BindSKUInput{
		ConnectionID: connA.ID, LocalProductID: prod.ID, LocalSKUID: sku.ID,
		Spec:       staticipdomain.Spec{ProxyType: "static_residential", AreaCode: "NA", CountryCode: "US", CityCode: "LA", SetmealID: "30"},
		RenewPlans: []staticipdomain.RenewPlanInput{{ProviderPlanID: "30", Name: "A-30d", DurationDays: 30, PriceAmount: &priceA}},
	})
	if err != nil {
		t.Fatalf("bind connA: %v", err)
	}
	planAID := bindA.RenewPlans[0].ID

	expire := time.Now().UTC().Add(5 * 24 * time.Hour)
	instOnA := &staticipdomain.Instance{
		UserID: 601, OrderID: 10, OrderNo: "DJ-OLD-A", ProcurementOrderID: 10,
		ConnectionID: connA.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
		LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: bindA.SpecKey,
		ExternalInstanceID: "30001", Status: constants.StaticIPStatusActive, ExpireAt: &expire,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{instOnA}); err != nil {
		t.Fatalf("seed instOnA: %v", err)
	}

	priceB := decimal.RequireFromString("52.00")
	if _, err := staticIPSvc.BindSKU(context.Background(), staticipcontract.BindSKUInput{
		ConnectionID: connB.ID, LocalProductID: prod.ID, LocalSKUID: sku.ID,
		Spec:       staticipdomain.Spec{ProxyType: "static_residential", AreaCode: "EU", CountryCode: "DE", CityCode: "FRA", SetmealID: "30"},
		RenewPlans: []staticipdomain.RenewPlanInput{{ProviderPlanID: "99", Name: "B-30d", DurationDays: 30, PriceAmount: &priceB}},
	}); err != nil {
		t.Fatalf("rebind SKU to connB: %v", err)
	}

	renewView, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      601,
		InstanceIDs: []uint{instOnA.ID},
		RenewPlanID: planAID,
	})
	if err != nil {
		t.Fatalf("CreateRenewOrder on birth connA after SKU rebind: %v", err)
	}
	if renewView.ConnectionID != connA.ID {
		t.Fatalf("expected connection_id=%d (connA), got %d", connA.ID, renewView.ConnectionID)
	}

	db.Model(&orderdomain.Order{}).Where("id = ?", renewView.OrderID).Update("status", constants.OrderStatusPaid)
	if err := procSvc.CreateForOrder(renewView.OrderID); err != nil {
		t.Fatalf("CreateForOrder: %v", err)
	}
	var procOrder procurementdomain.Order
	db.Where("local_order_id = ?", renewView.OrderID).First(&procOrder)
	if procOrder.ConnectionID != connA.ID {
		t.Fatalf("procurement routed to wrong connection %d, want birth connA %d", procOrder.ConnectionID, connA.ID)
	}
	if err := procSvc.SubmitToUpstream(procOrder.ID); err != nil {
		t.Fatalf("SubmitToUpstream: %v", err)
	}
	if callsA.Load() != 1 || callsB.Load() != 0 {
		t.Fatalf("expected connA calls=1 connB calls=0, got A=%d B=%d", callsA.Load(), callsB.Load())
	}
}

func TestRenewConnectionSwitchesAndValidationGuards(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())

	var sunsetRenewCalls atomic.Int32
	sunsetServer := newMockIPDeepServer(t, "k-sun", "s-sun", func(path string, _ string) (bool, string, string, any) {
		if path == "/openApi/V2/PayOrder/MoneyRenewStaticIp" {
			sunsetRenewCalls.Add(1)
			return true, "0", "Success", map[string]any{"OrderNo": "SUN-1", "Status": 0}
		}
		return false, "60001", "not found", nil
	})
	defer sunsetServer.Close()

	falseVal := false
	trueVal := true
	connSunset, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-sunset", BaseURL: sunsetServer.URL, ApiKey: "k-sun", ApiSecret: "s-sun",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &falseVal, AllowRenew: &trueVal,
	})
	connNoRenew, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-no-renew", BaseURL: sunsetServer.URL, ApiKey: "k-nr", ApiSecret: "s-nr",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &falseVal,
	})

	staticIPSvc, procSvc, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod1, sku1 := seedProductAndSKU(t, db, "guard-sku-1", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)
	prod2, sku2 := seedProductAndSKU(t, db, "guard-sku-2", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	price := decimal.RequireFromString("30.00")
	plansSunset, err := staticIPSvc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID: connSunset.ID, LocalProductID: prod1.ID, LocalSKUID: sku1.ID, SpecKey: "spec-1",
		RenewPlans: []staticipdomain.RenewPlanInput{{ProviderPlanID: "30", Name: "30d", DurationDays: 30, PriceAmount: &price}},
	})
	if err != nil {
		t.Fatalf("save plansSunset: %v", err)
	}
	plansOtherSKU, err := staticIPSvc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID: connSunset.ID, LocalProductID: prod2.ID, LocalSKUID: sku2.ID, SpecKey: "spec-2",
		RenewPlans: []staticipdomain.RenewPlanInput{{ProviderPlanID: "30", Name: "30d", DurationDays: 30, PriceAmount: &price}},
	})
	if err != nil {
		t.Fatalf("save plansOtherSKU: %v", err)
	}
	plansNoRenew, err := staticIPSvc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID: connNoRenew.ID, LocalProductID: prod1.ID, LocalSKUID: sku1.ID, SpecKey: "spec-1",
		RenewPlans: []staticipdomain.RenewPlanInput{{ProviderPlanID: "30", Name: "30d", DurationDays: 30, PriceAmount: &price}},
	})
	if err != nil {
		t.Fatalf("save plansNoRenew: %v", err)
	}

	instSunset := &staticipdomain.Instance{
		UserID: 701, OrderID: 1, OrderNo: "O1", ProcurementOrderID: 1, ConnectionID: connSunset.ID,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod1.ID, LocalSKUID: sku1.ID,
		SpecKey: "spec-1", ExternalInstanceID: "40001", Status: constants.StaticIPStatusActive,
	}
	instNoRenew := &staticipdomain.Instance{
		UserID: 701, OrderID: 2, OrderNo: "O2", ProcurementOrderID: 2, ConnectionID: connNoRenew.ID,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod1.ID, LocalSKUID: sku1.ID,
		SpecKey: "spec-1", ExternalInstanceID: "40002", Status: constants.StaticIPStatusActive,
	}
	instFailed := &staticipdomain.Instance{
		UserID: 701, OrderID: 3, OrderNo: "O3", ProcurementOrderID: 3, ConnectionID: connSunset.ID,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod1.ID, LocalSKUID: sku1.ID,
		SpecKey: "spec-1", ExternalInstanceID: "40003", Status: constants.StaticIPStatusFailed,
	}
	instReleased := &staticipdomain.Instance{
		UserID: 701, OrderID: 4, OrderNo: "O4", ProcurementOrderID: 4, ConnectionID: connSunset.ID,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod1.ID, LocalSKUID: sku1.ID,
		SpecKey: "spec-1", ExternalInstanceID: "40004", Status: constants.StaticIPStatusReleased,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{instSunset, instNoRenew, instFailed, instReleased}); err != nil {
		t.Fatalf("seed guard instances: %v", err)
	}

	view, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID: 701, InstanceIDs: []uint{instSunset.ID}, RenewPlanID: plansSunset[0].ID,
	})
	if err != nil {
		t.Fatalf("expected allow_new_purchase=false && allow_renew=true to succeed, got %v", err)
	}
	db.Model(&orderdomain.Order{}).Where("id = ?", view.OrderID).Update("status", constants.OrderStatusPaid)
	if err := procSvc.CreateForOrder(view.OrderID); err != nil {
		t.Fatalf("CreateForOrder sunset: %v", err)
	}
	var sunsetProc procurementdomain.Order
	db.Where("local_order_id = ?", view.OrderID).First(&sunsetProc)
	if err := procSvc.SubmitToUpstream(sunsetProc.ID); err != nil {
		t.Fatalf("SubmitToUpstream sunset: %v", err)
	}
	if sunsetRenewCalls.Load() != 1 {
		t.Fatalf("expected sunset renew upstream call=1, got %d", sunsetRenewCalls.Load())
	}

	if _, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID: 701, InstanceIDs: []uint{instNoRenew.ID}, RenewPlanID: plansNoRenew[0].ID,
	}); !errors.Is(err, staticipcontract.ErrRenewNotAllowed) {
		t.Fatalf("expected ErrRenewNotAllowed, got %v", err)
	}

	if _, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID: 701, InstanceIDs: []uint{instSunset.ID, instNoRenew.ID}, RenewPlanID: plansSunset[0].ID,
	}); !errors.Is(err, staticipcontract.ErrRenewCrossConnection) {
		t.Fatalf("expected ErrRenewCrossConnection, got %v", err)
	}

	if _, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID: 701, InstanceIDs: []uint{instSunset.ID}, RenewPlanID: plansOtherSKU[0].ID,
	}); !errors.Is(err, staticipcontract.ErrRenewPlanMismatch) {
		t.Fatalf("expected ErrRenewPlanMismatch for other SKU plan, got %v", err)
	}
	if _, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID: 701, InstanceIDs: []uint{instSunset.ID}, RenewPlanID: plansNoRenew[0].ID,
	}); !errors.Is(err, staticipcontract.ErrRenewPlanMismatch) {
		t.Fatalf("expected ErrRenewPlanMismatch for other connection plan, got %v", err)
	}

	if _, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID: 701, InstanceIDs: []uint{instFailed.ID}, RenewPlanID: plansSunset[0].ID,
	}); !errors.Is(err, staticipcontract.ErrInstanceNotRenewable) {
		t.Fatalf("expected ErrInstanceNotRenewable for failed instance, got %v", err)
	}
	if _, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID: 701, InstanceIDs: []uint{instReleased.ID}, RenewPlanID: plansSunset[0].ID,
	}); !errors.Is(err, staticipcontract.ErrInstanceNotRenewable) {
		t.Fatalf("expected ErrInstanceNotRenewable for released instance, got %v", err)
	}

	if _, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID: 999, InstanceIDs: []uint{instSunset.ID}, RenewPlanID: plansSunset[0].ID,
	}); !errors.Is(err, staticipcontract.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for non-owner, got %v", err)
	}
}

func TestExpiryScanPaginationDedupeEscalationCycleResetAndLock(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())

	user1 := &userdomain.User{
		Email:        "alice@example.com",
		PasswordHash: "hash",
		DisplayName:  "Alice",
		Locale:       constants.LocaleZhCN,
		Status:       constants.UserStatusActive,
	}
	user2 := &userdomain.User{
		Email:        telegramidentity.BuildPlaceholderEmail("tg-chat-2"),
		PasswordHash: "hash",
		DisplayName:  "Bob",
		Locale:       constants.LocaleEnUS,
		Status:       constants.UserStatusActive,
	}
	if err := db.Create(user1).Error; err != nil {
		t.Fatalf("create user1: %v", err)
	}
	if err := db.Create(user2).Error; err != nil {
		t.Fatalf("create user2: %v", err)
	}
	if err := db.Create(&externalidentitydomain.Identity{
		UserID:         user1.ID,
		Provider:       constants.UserOAuthProviderTelegram,
		ProviderUserID: "tg-chat-1",
	}).Error; err != nil {
		t.Fatalf("create tg identity user1: %v", err)
	}
	if err := db.Create(&externalidentitydomain.Identity{
		UserID:         user2.ID,
		Provider:       constants.UserOAuthProviderTelegram,
		ProviderUserID: "tg-chat-2",
	}).Error; err != nil {
		t.Fatalf("create tg identity user2: %v", err)
	}

	emailRecorder := &recordingEmailSender{}
	tgRecorder := &recordingTelegramSender{}
	expNotifier := staticipnotifier.New(staticipnotifier.Options{
		Users:              userstore.New(db),
		TelegramIdentities: externalidentitystore.New(db),
		EmailSender:        emailRecorder,
		TelegramSender:     tgRecorder,
		SMTPSettings:       stubSMTPSettingReader{enabled: true},
	})
	lock := &stubPeriodicLock{allow: false}

	staticIPSvc, _, store := buildFullP4Services(t, db, connSvc, nil, expNotifier, lock, 2)

	baseNow := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	tExpired := baseNow.Add(-2 * time.Hour)
	t6d := baseNow.Add(6 * 24 * time.Hour)
	t2d := baseNow.Add(48 * time.Hour)
	t12h := baseNow.Add(12 * time.Hour)
	t15d := baseNow.Add(15 * 24 * time.Hour)

	instances := []*staticipdomain.Instance{
		{
			UserID: user1.ID, OrderID: 1, OrderNo: "E1", ProcurementOrderID: 1, ConnectionID: 1,
			ProviderProtocol: constants.ConnectionProtocolIPDeep, ExternalInstanceID: "exp-1",
			ExitIP: "198.51.100.1", CountryName: "Japan", CityName: "Tokyo",
			Status: constants.StaticIPStatusActive, ExpireAt: &tExpired,
		},
		{
			UserID: user1.ID, OrderID: 2, OrderNo: "E2", ProcurementOrderID: 2, ConnectionID: 1,
			ProviderProtocol: constants.ConnectionProtocolIPDeep, ExternalInstanceID: "exp-2",
			ExitIP: "198.51.100.2", CountryName: "United States", CityName: "Los Angeles",
			Status: constants.StaticIPStatusActive, ExpireAt: &t6d,
		},
		{
			UserID: user2.ID, OrderID: 3, OrderNo: "E3", ProcurementOrderID: 3, ConnectionID: 1,
			ProviderProtocol: constants.ConnectionProtocolIPDeep, ExternalInstanceID: "exp-3",
			ExitIP: "198.51.100.3", CountryCode: "DE", CityCode: "FRA",
			Status: constants.StaticIPStatusActive, ExpireAt: &t2d,
		},
		{
			UserID: user1.ID, OrderID: 4, OrderNo: "E4", ProcurementOrderID: 4, ConnectionID: 1,
			ProviderProtocol: constants.ConnectionProtocolIPDeep, ExternalInstanceID: "exp-4",
			ExitIP: "198.51.100.4", CountryName: "Singapore", CityName: "Singapore",
			Status: constants.StaticIPStatusActive, ExpireAt: &t12h,
		},
		{
			UserID: user1.ID, OrderID: 5, OrderNo: "E5", ProcurementOrderID: 5, ConnectionID: 1,
			ProviderProtocol: constants.ConnectionProtocolIPDeep, ExternalInstanceID: "exp-5",
			ExitIP: "198.51.100.5", Status: constants.StaticIPStatusActive, ExpireAt: &t15d,
		},
	}
	if err := store.UpsertBatch(instances); err != nil {
		t.Fatalf("seed expiry instances: %v", err)
	}

	lockedRes, err := staticIPSvc.RunScheduledExpiryScan(context.Background())
	if err != nil {
		t.Fatalf("RunScheduledExpiryScan locked: %v", err)
	}
	if !lockedRes.SkippedByLock || lockedRes.ScannedCount != 0 {
		t.Fatalf("expected SkippedByLock=true ScannedCount=0, got %+v", lockedRes)
	}

	res1, err := staticIPSvc.ScanExpiringInstances(context.Background(), baseNow)
	if err != nil {
		t.Fatalf("ScanExpiringInstances #1: %v", err)
	}
	if res1.ScannedCount != 4 || res1.MarkedExpiredCount != 1 || res1.MarkedExpiringSoonCount != 3 || res1.RemindersSentCount != 3 {
		t.Fatalf("unexpected scan #1 result: %+v", res1)
	}

	emails := emailRecorder.snapshot()
	tgs := tgRecorder.snapshot()
	if len(emails) != 2 {
		t.Fatalf("expected 2 emails (placeholder skipped), got %d: %+v", len(emails), emails)
	}
	if len(tgs) != 3 {
		t.Fatalf("expected 3 telegram messages, got %d: %+v", len(tgs), tgs)
	}
	var sawUser2EN bool
	for _, m := range tgs {
		if m.ChatID == "tg-chat-2" && strings.Contains(m.Message, "3 Day(s) Left") {
			sawUser2EN = true
			if !strings.Contains(m.Message, "2026-12-03 20:00:00 (Beijing Time UTC+8)") {
				t.Fatalf("expected Beijing time in user2 en-US telegram reminder, got:\n%s", m.Message)
			}
			if !strings.Contains(m.Message, "2026-12-03 08:00:00 (Beijing Time UTC+8)") || !strings.Contains(m.Message, "12 hour(s) before expiry") {
				t.Fatalf("expected 12h renewal cutoff notice in user2 en-US telegram reminder, got:\n%s", m.Message)
			}
		}
	}
	if !sawUser2EN {
		t.Fatalf("expected localized en-US 3-day reminder for user2, got %+v", tgs)
	}
	for _, e := range emails {
		if !strings.Contains(e.Body, "(北京时间 UTC+8)") || !strings.Contains(e.Body, "到期前 12 小时停止续费，过期后不可续费") {
			t.Fatalf("expected Beijing time and 12h cutoff notice in zh-CN email, got:\n%s", e.Body)
		}
	}

	reExp1, _ := store.GetByID(instances[0].ID)
	reExp2, _ := store.GetByID(instances[1].ID)
	if reExp1.Status != constants.StaticIPStatusExpired {
		t.Fatalf("exp-1 status = %q, want expired", reExp1.Status)
	}
	if reExp2.Status != constants.StaticIPStatusExpiringSoon || reExp2.RemindedTierDays != 7 {
		t.Fatalf("exp-2 state unexpected: status=%q tier=%d", reExp2.Status, reExp2.RemindedTierDays)
	}

	res2, err := staticIPSvc.ScanExpiringInstances(context.Background(), baseNow.Add(12*time.Hour))
	if err != nil {
		t.Fatalf("ScanExpiringInstances #2: %v", err)
	}
	if res2.RemindersSentCount != 0 || res2.MarkedExpiredCount != 1 {
		t.Fatalf("same-tier re-scan should send 0 duplicates and mark exp-4 expired, got %+v", res2)
	}

	res3, err := staticIPSvc.ScanExpiringInstances(context.Background(), baseNow.Add(84*time.Hour))
	if err != nil {
		t.Fatalf("ScanExpiringInstances #3: %v", err)
	}
	if res3.RemindersSentCount != 1 || res3.MarkedExpiredCount != 1 {
		t.Fatalf("expected 1 reminder (exp-2 3d) + 1 expired (exp-3), got %+v", res3)
	}
	reExp2, _ = store.GetByID(instances[1].ID)
	if reExp2.RemindedTierDays != 3 {
		t.Fatalf("exp-2 reminded_tier_days = %d, want 3", reExp2.RemindedTierDays)
	}

	res3Dup, err := staticIPSvc.ScanExpiringInstances(context.Background(), baseNow.Add(96*time.Hour))
	if err != nil {
		t.Fatalf("ScanExpiringInstances #3 dup: %v", err)
	}
	if res3Dup.RemindersSentCount != 0 {
		t.Fatalf("expected 0 duplicate reminders in 3d tier, got %+v", res3Dup)
	}

	res4, err := staticIPSvc.ScanExpiringInstances(context.Background(), baseNow.Add(132*time.Hour))
	if err != nil {
		t.Fatalf("ScanExpiringInstances #4: %v", err)
	}
	if res4.RemindersSentCount != 1 {
		t.Fatalf("expected 1 reminder (exp-2 1d), got %+v", res4)
	}
	reExp2, _ = store.GetByID(instances[1].ID)
	if reExp2.RemindedTierDays != 1 {
		t.Fatalf("exp-2 reminded_tier_days = %d, want 1", reExp2.RemindedTierDays)
	}

	newCycleExpire := t6d.Add(30 * 24 * time.Hour)
	renewOp := &staticipdomain.Operation{
		UserID:            user1.ID,
		LocalOrderID:      9001,
		LocalOrderNo:      "DJ-CYCLE-9001",
		ConnectionID:      1,
		ActionType:        constants.ProcurementActionRenew,
		DurationDays:      30,
		TargetInstanceIDs: staticipdomain.UintSlice{instances[1].ID},
		Quantity:          1,
		Status:            constants.StaticIPOperationStatusPending,
	}
	if err := db.Create(renewOp).Error; err != nil {
		t.Fatalf("create cycle renew op: %v", err)
	}
	if _, err := store.ApplyRenewFulfillment(staticipcontract.ApplyRenewFulfillmentCommand{
		OperationID:             renewOp.ID,
		LocalOrderID:            9001,
		ProcurementOrderID:      9001,
		CompletedAt:             baseNow.Add(133 * time.Hour),
		Updates:                 []staticipcontract.RenewInstanceUpdate{{InstanceID: instances[1].ID, ExpireAt: newCycleExpire}},
		Receipt:                 jsonmap.JSON{"action": "renew"},
		FulfillmentPayload:      "renewed",
		FulfillmentDeliveryData: jsonmap.JSON{"schema": "static_ip_v1", "action": "renew"},
	}); err != nil {
		t.Fatalf("ApplyRenewFulfillment cycle reset: %v", err)
	}

	nextCycleScanTime := newCycleExpire.Add(-5 * 24 * time.Hour)
	resNextCycle, err := staticIPSvc.ScanExpiringInstances(context.Background(), nextCycleScanTime)
	if err != nil {
		t.Fatalf("ScanExpiringInstances next cycle: %v", err)
	}
	if resNextCycle.RemindersSentCount != 1 || resNextCycle.MarkedExpiringSoonCount != 1 {
		t.Fatalf("expected next cycle 7d reminder after renew reset, got %+v", resNextCycle)
	}
	reExp2, _ = store.GetByID(instances[1].ID)
	if reExp2.RemindedTierDays != 7 {
		t.Fatalf("exp-2 next cycle reminded_tier_days = %d, want 7", reExp2.RemindedTierDays)
	}
}

func TestExpiryReminderBeijingTimeAndCutoffNotice(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())

	users := []*userdomain.User{
		{Email: "cn@example.com", PasswordHash: "h", DisplayName: "CN", Locale: constants.LocaleZhCN, Status: constants.UserStatusActive},
		{Email: "tw@example.com", PasswordHash: "h", DisplayName: "TW", Locale: constants.LocaleZhTW, Status: constants.UserStatusActive},
		{Email: "en@example.com", PasswordHash: "h", DisplayName: "EN", Locale: constants.LocaleEnUS, Status: constants.UserStatusActive},
	}
	for i, u := range users {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("create user %d: %v", i, err)
		}
		if err := db.Create(&externalidentitydomain.Identity{
			UserID:         u.ID,
			Provider:       constants.UserOAuthProviderTelegram,
			ProviderUserID: fmt.Sprintf("tg-tz-%d", i+1),
		}).Error; err != nil {
			t.Fatalf("create tg identity %d: %v", i, err)
		}
	}

	emailRecorder := &recordingEmailSender{}
	tgRecorder := &recordingTelegramSender{}
	expNotifier := staticipnotifier.New(staticipnotifier.Options{
		Users:              userstore.New(db),
		TelegramIdentities: externalidentitystore.New(db),
		EmailSender:        emailRecorder,
		TelegramSender:     tgRecorder,
		SMTPSettings:       stubSMTPSettingReader{enabled: true},
	})
	staticIPSvc, _, store := buildFullP4Services(t, db, connSvc, nil, expNotifier, nil, 10)

	scanNow := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	expireCrossDayUTC := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	explicitCutoffUTC := expireCrossDayUTC.Add(-12 * time.Hour)

	seeded := []*staticipdomain.Instance{
		{
			UserID: users[0].ID, OrderID: 101, OrderNo: "TZ-CN", ProcurementOrderID: 101, ConnectionID: 1,
			ProviderProtocol: constants.ConnectionProtocolIPDeep, ExternalInstanceID: "tz-cn",
			ExitIP: "203.0.113.10", CountryName: "日本", CityName: "东京",
			Status: constants.StaticIPStatusActive, ExpireAt: &expireCrossDayUTC, RenewCutoffAt: &explicitCutoffUTC,
		},
		{
			UserID: users[1].ID, OrderID: 102, OrderNo: "TZ-TW", ProcurementOrderID: 102, ConnectionID: 1,
			ProviderProtocol: constants.ConnectionProtocolIPDeep, ExternalInstanceID: "tz-tw",
			ExitIP: "203.0.113.11", CountryName: "日本", CityName: "東京",
			Status: constants.StaticIPStatusActive, ExpireAt: &expireCrossDayUTC,
		},
		{
			UserID: users[2].ID, OrderID: 103, OrderNo: "TZ-EN", ProcurementOrderID: 103, ConnectionID: 1,
			ProviderProtocol: constants.ConnectionProtocolIPDeep, ExternalInstanceID: "tz-en",
			ExitIP: "203.0.113.12", CountryName: "Japan", CityName: "Tokyo",
			Status: constants.StaticIPStatusActive, ExpireAt: &expireCrossDayUTC,
		},
		{
			UserID: users[0].ID, OrderID: 104, OrderNo: "TZ-NOCUTOFF", ProcurementOrderID: 104, ConnectionID: 2,
			ProviderProtocol: constants.ConnectionProtocolDujiaoNext, ExternalInstanceID: "tz-nocutoff",
			ExitIP: "203.0.113.13", CountryName: "美国", CityName: "洛杉矶",
			Status: constants.StaticIPStatusActive, ExpireAt: &expireCrossDayUTC,
		},
	}
	if err := store.UpsertBatch(seeded); err != nil {
		t.Fatalf("seed tz instances: %v", err)
	}

	res, err := staticIPSvc.ScanExpiringInstances(context.Background(), scanNow)
	if err != nil {
		t.Fatalf("ScanExpiringInstances: %v", err)
	}
	if res.RemindersSentCount != 4 {
		t.Fatalf("RemindersSentCount = %d, want 4", res.RemindersSentCount)
	}

	emailsBySubject := map[string]string{}
	for _, e := range emailRecorder.snapshot() {
		emailsBySubject[e.Subject] = e.Body
	}
	tgsByText := tgRecorder.snapshot()

	checkMessage := func(channel, text, wantExpire, wantCutoff, forbidText string) {
		t.Helper()
		if !strings.Contains(text, wantExpire) {
			t.Fatalf("%s missing expire %q:\n%s", channel, wantExpire, text)
		}
		if wantCutoff != "" && !strings.Contains(text, wantCutoff) {
			t.Fatalf("%s missing cutoff %q:\n%s", channel, wantCutoff, text)
		}
		if forbidText != "" && strings.Contains(text, forbidText) {
			t.Fatalf("%s unexpectedly contains %q:\n%s", channel, forbidText, text)
		}
	}

	var checkedEmailCN, checkedEmailTW, checkedEmailEN, checkedEmailNoCutoff bool
	for subj, body := range emailsBySubject {
		switch {
		case strings.Contains(subj, "203.0.113.10"):
			checkedEmailCN = true
			checkMessage("email zh-CN", body, "2026-12-03 02:00:00 (北京时间 UTC+8)", "续费截止：2026-12-02 14:00:00 (北京时间 UTC+8)（到期前 12 小时停止续费，过期后不可续费）", "")
		case strings.Contains(subj, "203.0.113.11"):
			checkedEmailTW = true
			checkMessage("email zh-TW", body, "2026-12-03 02:00:00 (北京時間 UTC+8)", "續費截止：2026-12-02 14:00:00 (北京時間 UTC+8)（到期前 12 小時停止續費，過期後不可續費）", "")
		case strings.Contains(subj, "203.0.113.12"):
			checkedEmailEN = true
			checkMessage("email en-US", body, "2026-12-03 02:00:00 (Beijing Time UTC+8)", "Renewal Cutoff: 2026-12-02 14:00:00 (Beijing Time UTC+8) (renewal stops 12 hour(s) before expiry; expired instances cannot be renewed)", "")
		case strings.Contains(subj, "203.0.113.13"):
			checkedEmailNoCutoff = true
			checkMessage("email no-cutoff", body, "2026-12-03 02:00:00 (北京时间 UTC+8)", "", "续费截止")
		}
	}
	if !checkedEmailCN || !checkedEmailTW || !checkedEmailEN || !checkedEmailNoCutoff {
		t.Fatalf("missing expected emails: cn=%v tw=%v en=%v nocutoff=%v", checkedEmailCN, checkedEmailTW, checkedEmailEN, checkedEmailNoCutoff)
	}

	var checkedTgCN, checkedTgTW, checkedTgEN, checkedTgNoCutoff bool
	for _, m := range tgsByText {
		switch {
		case strings.Contains(m.Message, "203.0.113.10"):
			checkedTgCN = true
			checkMessage("tg zh-CN", m.Message, "2026-12-03 02:00:00 (北京时间 UTC+8)", "2026-12-02 14:00:00 (北京时间 UTC+8)", "")
		case strings.Contains(m.Message, "203.0.113.11"):
			checkedTgTW = true
			checkMessage("tg zh-TW", m.Message, "2026-12-03 02:00:00 (北京時間 UTC+8)", "2026-12-02 14:00:00 (北京時間 UTC+8)", "")
		case strings.Contains(m.Message, "203.0.113.12"):
			checkedTgEN = true
			checkMessage("tg en-US", m.Message, "2026-12-03 02:00:00 (Beijing Time UTC+8)", "2026-12-02 14:00:00 (Beijing Time UTC+8)", "")
		case strings.Contains(m.Message, "203.0.113.13"):
			checkedTgNoCutoff = true
			checkMessage("tg no-cutoff", m.Message, "2026-12-03 02:00:00 (北京时间 UTC+8)", "", "续费截止")
		}
	}
	if !checkedTgCN || !checkedTgTW || !checkedTgEN || !checkedTgNoCutoff {
		t.Fatalf("missing expected telegram messages: cn=%v tw=%v en=%v nocutoff=%v", checkedTgCN, checkedTgTW, checkedTgEN, checkedTgNoCutoff)
	}
}

func TestHTTPHandlersRenewOrdersAndAdminExpiryScan(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())

	trueVal := true
	falseVal := false
	connOK, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "http-ipdeep-ok", BaseURL: "https://mock.local", ApiKey: "k", ApiSecret: "s",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	connBlocked, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "http-ipdeep-no", BaseURL: "https://mock.local", ApiKey: "k2", ApiSecret: "s2",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &falseVal,
	})

	staticIPSvc, _, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "http-renew-prod", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)
	p30 := decimal.RequireFromString("45.00")
	plansOK, _ := staticIPSvc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID: connOK.ID, LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "http-spec",
		RenewPlans: []staticipdomain.RenewPlanInput{{ProviderPlanID: "30", Name: "30天", DurationDays: 30, PriceAmount: &p30}},
	})
	plansBlocked, _ := staticIPSvc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID: connBlocked.ID, LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "http-spec",
		RenewPlans: []staticipdomain.RenewPlanInput{{ProviderPlanID: "30", Name: "30天", DurationDays: 30, PriceAmount: &p30}},
	})

	future := time.Now().UTC().Add(48 * time.Hour)
	past := time.Now().UTC().Add(-1 * time.Hour)
	instOK := &staticipdomain.Instance{
		UserID: 801, OrderID: 1, OrderNo: "H1", ProcurementOrderID: 1, ConnectionID: connOK.ID,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod.ID, LocalSKUID: sku.ID,
		SpecKey: "http-spec", ExternalInstanceID: "50001", Status: constants.StaticIPStatusActive, ExpireAt: &future,
	}
	instBlocked := &staticipdomain.Instance{
		UserID: 801, OrderID: 2, OrderNo: "H2", ProcurementOrderID: 2, ConnectionID: connBlocked.ID,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod.ID, LocalSKUID: sku.ID,
		SpecKey: "http-spec", ExternalInstanceID: "50002", Status: constants.StaticIPStatusActive,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{instOK, instBlocked}); err != nil {
		t.Fatalf("seed http p4 instances: %v", err)
	}

	router := gin.New()
	adminGroup := router.Group("/api/v1/admin")
	staticiphttp.RegisterAdminRoutes(adminGroup, staticiphttp.NewAdminHandler(staticIPSvc))

	userGroup := router.Group("/api/v1")
	userGroup.Use(func(c *gin.Context) {
		if c.GetHeader("X-Test-User") == "801" {
			c.Set("user_id", uint(801))
		} else {
			c.Set("user_id", uint(999))
		}
		c.Next()
	})
	staticiphttp.RegisterUserRoutes(userGroup, staticiphttp.NewUserHandler(staticIPSvc))

	doJSON := func(method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		req.RemoteAddr = "198.51.100.42:12345"
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	w := doJSON(http.MethodPost, "/api/v1/static-ips/renew-orders", map[string]any{
		"instance_ids":  []uint{instOK.ID},
		"renew_plan_id": plansOK[0].ID,
	}, map[string]string{"X-Test-User": "801"})
	if w.Code != http.StatusOK {
		t.Fatalf("POST renew-orders status=%d body=%s", w.Code, w.Body.String())
	}
	var createEnv struct {
		StatusCode int                           `json:"status_code"`
		Data       staticipdomain.RenewOrderView `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &createEnv); err != nil || createEnv.StatusCode != 0 || createEnv.Data.OrderID == 0 || createEnv.Data.OperationID == 0 {
		t.Fatalf("unexpected renew-orders response: %s", w.Body.String())
	}
	var createdOrder orderdomain.Order
	db.First(&createdOrder, createEnv.Data.OrderID)
	if createdOrder.ClientIP != "198.51.100.42" {
		t.Fatalf("expected client_ip captured from request, got %q", createdOrder.ClientIP)
	}

	w = doJSON(http.MethodPost, "/api/v1/static-ips/renew-orders", map[string]any{
		"instance_ids":  []uint{instBlocked.ID},
		"renew_plan_id": plansBlocked[0].ID,
	}, map[string]string{"X-Test-User": "801"})
	var errEnv struct {
		StatusCode int `json:"status_code"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &errEnv); err != nil || errEnv.StatusCode != 400 {
		t.Fatalf("expected status_code=400 for allow_renew=false, got %s", w.Body.String())
	}

	if err := db.Model(&staticipdomain.Instance{}).Where("id = ?", instOK.ID).Update("expire_at", past).Error; err != nil {
		t.Fatalf("backdate instOK expire_at for expiry scan: %v", err)
	}

	w = doJSON(http.MethodPost, "/api/v1/admin/static-ips/expiry-scan", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("POST expiry-scan status=%d body=%s", w.Code, w.Body.String())
	}
	var scanEnv struct {
		StatusCode int                             `json:"status_code"`
		Data       staticipdomain.ExpiryScanResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &scanEnv); err != nil || scanEnv.StatusCode != 0 {
		t.Fatalf("unexpected expiry-scan response: %s", w.Body.String())
	}
	if scanEnv.Data.ScannedCount != 1 || scanEnv.Data.MarkedExpiredCount != 1 {
		t.Fatalf("expected 1 scanned and 1 marked expired, got %+v", scanEnv.Data)
	}
}

type supplyRouteAdapter struct {
	supply staticipsupplycontract.PurchaseRouteResolver
}

func (a supplyRouteAdapter) ResolvePurchaseRoute(localSKUID uint, excludeConnectionIDs []uint) (*procurementcontract.PurchaseRouteSpec, bool, error) {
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

func (a supplyRouteAdapter) RecordRouteFailure(routeID uint, failureCode string) error {
	return a.supply.RecordRouteFailure(routeID, failureCode)
}

func TestV2RenewSpecKeyMismatch(t *testing.T) {
	db := setupP4TestDB(t)
	if err := db.AutoMigrate(&staticipsupplydomain.ProductLine{}, &staticipsupplydomain.SKURoute{}); err != nil {
		t.Fatalf("automigrate staticipsupply tables: %v", err)
	}
	connRepo := siteconnectiongormstore.New(db)
	connSvc := siteconnectionapp.NewService(connRepo, "test-secret-key", t.TempDir())

	expireAt := time.Now().UTC().Add(180 * 24 * time.Hour).Truncate(time.Second)
	var buyReq map[string]any
	mockIPDeep := newMockIPDeepServer(t, "k-r1", "s-r1", func(path string, bizPlain string) (bool, string, string, any) {
		switch path {
		case "/openApi/V2/PayOrder/MoneyBuyStaticIp":
			_ = json.Unmarshal([]byte(bizPlain), &buyReq)
			return true, "0", "Success", map[string]any{
				"OrderNo":     "IPD-BUY-180D",
				"ReqOrderNo":  buyReq["ReqOrderNo"],
				"OrderStatus": 0,
			}
		case "/openApi/V2/PayOrder/info":
			return true, "0", "Success", map[string]any{
				"OrderNo":      "IPD-BUY-180D",
				"OrderPrice":   "48.00",
				"SuccessCount": 1,
				"OrderStatus":  1,
				"IpInfos": []map[string]any{
					{
						"InstanceId":  99001,
						"Host":        "lax-99001.proxy.example",
						"Ip":          "198.51.100.88",
						"Port":        1080,
						"UserName":    "user180",
						"Password":    "pass180",
						"Protocol":    "socks5",
						"Status":      1,
						"NativeType":  1,
						"Mbps":        20,
						"ExpireTime":  expireAt.Format("2006-01-02 15:04:05"),
						"AreaCode":    "NA",
						"CountryCode": "US",
						"CountryName": "United States",
						"CityCode":    "LAX",
						"CityName":    "Los Angeles",
					},
				},
			}
		default:
			return false, "60001", "not found", nil
		}
	})
	defer mockIPDeep.Close()

	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:               "ipdeep-r1",
		BaseURL:            mockIPDeep.URL,
		ApiKey:             "k-r1",
		ApiSecret:          "s-r1",
		Protocol:           constants.ConnectionProtocolIPDeep,
		ExchangeRate:       7.0,
		PriceMarkupPercent: 20,
		AllowNewPurchase:   &trueVal,
		AllowRenew:         &trueVal,
	})
	if err != nil {
		t.Fatalf("create connection: %v", err)
	}
	if err := connSvc.SetStatus(conn.ID, constants.ConnectionStatusActive); err != nil {
		t.Fatalf("activate connection: %v", err)
	}

	supplySvc, err := staticipsupplybootstrap.New(staticipsupplybootstrap.Dependencies{
		Repository:       staticipsupplygormstore.New(db),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
		Connections:      connSvc,
		ConnectionRepo:   connRepo,
	})
	if err != nil {
		t.Fatalf("init staticipsupply: %v", err)
	}

	line, err := supplySvc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_pro_bw",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "静态住宅宽带", "zh-TW": "靜態住宅寬帶", "en-US": "Residential Pro BW"},
		Status:        staticipsupplydomain.ProductLineStatusActive,
	})
	if err != nil {
		t.Fatalf("create product line: %v", err)
	}

	const wantRenewSpecKey = "res_pro_bw:US:LAX:20m"
	sku30 := &productdomain.ProductSKU{
		ProductID:        line.LocalProductID,
		SKUCode:          "US-LAX-20M-30D",
		SpecValuesJSON:   jsonmap.JSON{"country_code": "US", "city_code": "LAX", "bandwidth_mbps": 20, "duration_days": 30, "renew_spec_key": wantRenewSpecKey},
		PriceAmount:      money.FromDecimal(decimal.RequireFromString("68.00")),
		CostPriceAmount:  money.FromDecimal(decimal.RequireFromString("56.00")),
		ManualStockTotal: constants.ManualStockUnlimited,
		IsActive:         true,
	}
	sku180 := &productdomain.ProductSKU{
		ProductID:        line.LocalProductID,
		SKUCode:          "US-LAX-20M-180D",
		SpecValuesJSON:   jsonmap.JSON{"country_code": "US", "city_code": "LAX", "bandwidth_mbps": 20, "duration_days": 180, "renew_spec_key": wantRenewSpecKey},
		PriceAmount:      money.FromDecimal(decimal.RequireFromString("360.00")),
		CostPriceAmount:  money.FromDecimal(decimal.RequireFromString("300.00")),
		ManualStockTotal: constants.ManualStockUnlimited,
		IsActive:         true,
	}
	if err := db.Create(sku30).Error; err != nil {
		t.Fatalf("create 30d sku: %v", err)
	}
	if err := db.Create(sku180).Error; err != nil {
		t.Fatalf("create 180d sku: %v", err)
	}

	upPrice := decimal.RequireFromString("48.00")
	if _, err := supplySvc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       sku180.ID,
		ConnectionID:     conn.ID,
		ProviderOfferKey: "ipdeep:NA:US:LAX:180:1:20",
		RenewSpecKey:     wantRenewSpecKey,
		ProviderSpec: jsonmap.JSON{
			"proxy_type":    "static_residential",
			"area_code":     "NA",
			"country_code":  "US",
			"city_code":     "LAX",
			"setmeal_id":    "180",
			"duration_days": 180,
			"native_type":   1,
			"mbps":          20,
			"protocol":      "socks5",
		},
		UpstreamPrice:    &upPrice,
		UpstreamCurrency: "USD",
		RouteStatus:      staticipsupplydomain.RouteStatusActive,
	}); err != nil {
		t.Fatalf("upsert 180d route: %v", err)
	}

	staticIPSvc, procSvc, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	procSvc.PurchaseRouteResolver = supplyRouteAdapter{supply: supplySvc}

	plan30Price := decimal.RequireFromString("68.00")
	plan30Up := decimal.RequireFromString("8.00")
	savedPlans, err := staticIPSvc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID:   conn.ID,
		LocalProductID: line.LocalProductID,
		LocalSKUID:     sku30.ID,
		SpecKey:        wantRenewSpecKey,
		RenewPlans: []staticipdomain.RenewPlanInput{
			{
				ProviderPlanID: "30",
				Name:           "30天续费",
				DurationDays:   30,
				UpstreamPrice:  &plan30Up,
				PriceAmount:    &plan30Price,
				Currency:       "CNY",
			},
		},
	})
	if err != nil || len(savedPlans) != 1 {
		t.Fatalf("save 30d renew plan: plans=%v err=%v", savedPlans, err)
	}

	const buyerUserID uint = 777
	order := &orderdomain.Order{
		OrderNo:        "DJ-R1-180D-001",
		UserID:         buyerUserID,
		Status:         constants.OrderStatusPaid,
		Currency:       "CNY",
		OriginalAmount: money.FromDecimal(decimal.RequireFromString("360.00")),
		TotalAmount:    money.FromDecimal(decimal.RequireFromString("360.00")),
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}
	if err := db.Create(&orderdomain.OrderItem{
		OrderID:         order.ID,
		ProductID:       line.LocalProductID,
		SKUID:           sku180.ID,
		Quantity:        1,
		FulfillmentType: constants.FulfillmentTypeUpstream,
		TitleJSON:       jsonmap.JSON{"zh-CN": "静态住宅宽带 180天"},
		UnitPrice:       money.FromDecimal(decimal.RequireFromString("360.00")),
		TotalPrice:      money.FromDecimal(decimal.RequireFromString("360.00")),
	}).Error; err != nil {
		t.Fatalf("create order item: %v", err)
	}

	if err := procSvc.CreateForOrder(order.ID); err != nil {
		t.Fatalf("CreateForOrder: %v", err)
	}
	var procOrder procurementdomain.Order
	if err := db.Where("local_order_id = ?", order.ID).First(&procOrder).Error; err != nil {
		t.Fatalf("load procurement order: %v", err)
	}
	if err := procSvc.SubmitToUpstream(procOrder.ID); err != nil {
		t.Fatalf("SubmitToUpstream: %v", err)
	}
	if err := procSvc.PollUpstreamStatus(procOrder.ID); err != nil {
		t.Fatalf("PollUpstreamStatus: %v", err)
	}

	inst, err := store.GetByConnectionAndExternalID(conn.ID, "99001")
	if err != nil || inst == nil {
		t.Fatalf("expected delivered instance 99001, got inst=%v err=%v", inst, err)
	}
	if inst.SpecKey != wantRenewSpecKey {
		t.Fatalf("inst.SpecKey = %q, want %q", inst.SpecKey, wantRenewSpecKey)
	}
	if inst.ProductLineID != line.ID {
		t.Fatalf("inst.ProductLineID = %d, want %d", inst.ProductLineID, line.ID)
	}
	if inst.UpstreamOrderNo != "IPD-BUY-180D" {
		t.Fatalf("inst.UpstreamOrderNo = %q, want IPD-BUY-180D", inst.UpstreamOrderNo)
	}
	if inst.AuthMode != "userpass" {
		t.Fatalf("inst.AuthMode = %q, want userpass", inst.AuthMode)
	}
	wantCutoff := expireAt.Add(-720 * time.Minute)
	if inst.RenewCutoffAt == nil || !inst.RenewCutoffAt.UTC().Equal(wantCutoff) {
		t.Fatalf("inst.RenewCutoffAt = %v, want %v", inst.RenewCutoffAt, wantCutoff)
	}

	userView, err := staticIPSvc.GetUserInstance(buyerUserID, inst.ID)
	if err != nil {
		t.Fatalf("GetUserInstance: %v", err)
	}
	if !userView.CanRenew || len(userView.RenewPlans) != 1 || userView.RenewPlans[0].ID != savedPlans[0].ID {
		t.Fatalf("expected 180d instance to match 30d renew plan, got can_renew=%v plans=%+v", userView.CanRenew, userView.RenewPlans)
	}

	renewView, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      buyerUserID,
		InstanceIDs: []uint{inst.ID},
		RenewPlanID: savedPlans[0].ID,
	})
	if err != nil {
		t.Fatalf("CreateRenewOrder with matched 30d plan: %v", err)
	}
	if renewView.OrderID == 0 || renewView.DurationDays != 30 || renewView.ConnectionID != conn.ID {
		t.Fatalf("unexpected renew order view: %+v", renewView)
	}
}

func TestRenewCreateCutoffCheckAndResolveSnapshot(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())

	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-r4-cutoff", BaseURL: "https://mock.local", ApiKey: "k-r4", ApiSecret: "s-r4",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}

	staticIPSvc, _, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "r4-cutoff-sku", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)
	p30 := decimal.RequireFromString("50.00")
	plans, err := staticIPSvc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID: conn.ID, LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "r4-spec",
		RenewPlans: []staticipdomain.RenewPlanInput{{ProviderPlanID: "30", Name: "30天", DurationDays: 30, PriceAmount: &p30}},
	})
	if err != nil || len(plans) != 1 {
		t.Fatalf("save renew plans: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	insideCutoff := now.Add(2 * time.Hour)
	alreadyExpired := now.Add(-1 * time.Hour)
	safeEarlier := now.Add(14 * time.Hour)
	safeLater := now.Add(48 * time.Hour)

	instInsideCutoff := &staticipdomain.Instance{
		UserID: 901, OrderID: 1, OrderNo: "R4-1", ProcurementOrderID: 1, ConnectionID: conn.ID,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod.ID, LocalSKUID: sku.ID,
		SpecKey: "r4-spec", ExternalInstanceID: "70001", Status: constants.StaticIPStatusExpiringSoon, ExpireAt: &insideCutoff,
	}
	instExpired := &staticipdomain.Instance{
		UserID: 901, OrderID: 2, OrderNo: "R4-2", ProcurementOrderID: 2, ConnectionID: conn.ID,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod.ID, LocalSKUID: sku.ID,
		SpecKey: "r4-spec", ExternalInstanceID: "70002", Status: constants.StaticIPStatusExpired, ExpireAt: &alreadyExpired,
	}
	instSafeA := &staticipdomain.Instance{
		UserID: 901, OrderID: 3, OrderNo: "R4-3", ProcurementOrderID: 3, ConnectionID: conn.ID,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod.ID, LocalSKUID: sku.ID,
		SpecKey: "r4-spec", ExternalInstanceID: "70003", Status: constants.StaticIPStatusActive, ExpireAt: &safeEarlier,
	}
	instSafeB := &staticipdomain.Instance{
		UserID: 901, OrderID: 4, OrderNo: "R4-4", ProcurementOrderID: 4, ConnectionID: conn.ID,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod.ID, LocalSKUID: sku.ID,
		SpecKey: "r4-spec", ExternalInstanceID: "70004", Status: constants.StaticIPStatusActive, ExpireAt: &safeLater,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{instInsideCutoff, instExpired, instSafeA, instSafeB}); err != nil {
		t.Fatalf("seed instances: %v", err)
	}

	if _, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID: 901, InstanceIDs: []uint{instInsideCutoff.ID}, RenewPlanID: plans[0].ID,
	}); !errors.Is(err, staticipcontract.ErrInstanceNotRenewable) {
		t.Fatalf("expected ErrInstanceNotRenewable inside 12h cutoff, got %v", err)
	}

	if _, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID: 901, InstanceIDs: []uint{instExpired.ID}, RenewPlanID: plans[0].ID,
	}); !errors.Is(err, staticipcontract.ErrInstanceNotRenewable) {
		t.Fatalf("expected ErrInstanceNotRenewable for expired ipdeep instance, got %v", err)
	}

	view, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID: 901, InstanceIDs: []uint{instSafeB.ID, instSafeA.ID}, RenewPlanID: plans[0].ID,
	})
	if err != nil {
		t.Fatalf("CreateRenewOrder outside cutoff: %v", err)
	}

	spec, resolved, err := staticIPSvc.ResolveForOrder(view.OrderID)
	if err != nil || !resolved || spec == nil {
		t.Fatalf("ResolveForOrder: resolved=%v err=%v", resolved, err)
	}
	if got := spec.TargetSpec["earliest_expire_at"]; got != safeEarlier.Format(time.RFC3339) {
		t.Fatalf("earliest_expire_at = %v, want %s", got, safeEarlier.Format(time.RFC3339))
	}
	if got := spec.TargetSpec["renew_cutoff_minutes"]; got != 720 {
		t.Fatalf("renew_cutoff_minutes = %v, want 720", got)
	}
	if got := spec.TargetSpec["supports_expired_renew"]; got != false {
		t.Fatalf("supports_expired_renew = %v, want false", got)
	}
}

func TestUpsertBatchDuplicateDeliveryUpdatesNewColumnsAndUserViewSerializesCutoffAndCapabilities(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())

	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-dto-upsert", BaseURL: "https://mock.local", ApiKey: "k-dto", ApiSecret: "s-dto",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}

	staticIPSvc, _, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "dto-upsert-sku", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	const userID uint = 888
	initialExpire := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	initialCutoff := initialExpire.Add(-720 * time.Minute)
	initial := &staticipdomain.Instance{
		UserID:             userID,
		OrderID:            101,
		OrderNo:            "DJ-DTO-1",
		ProcurementOrderID: 201,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		ProductLineID:      11,
		UpstreamOrderNo:    "IPD-INIT-001",
		SpecKey:            "static_residential:NA:US:LAX:1:20",
		ExternalInstanceID: "ext-dto-1",
		Host:               "dto1.example",
		ExitIP:             "198.51.100.11",
		Port:               "1080",
		Username:           "u-init",
		Password:           "p-init",
		AuthMode:           "userpass",
		Protocol:           "socks5",
		Status:             constants.StaticIPStatusActive,
		ExpireAt:           &initialExpire,
		RenewCutoffAt:      &initialCutoff,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{initial}); err != nil {
		t.Fatalf("initial UpsertBatch: %v", err)
	}
	origID := initial.ID

	updatedExpire := time.Date(2027, 2, 15, 18, 30, 0, 0, time.FixedZone("UTC+8", 8*3600))
	updatedCutoff := updatedExpire.Add(-720 * time.Minute)
	duplicate := &staticipdomain.Instance{
		UserID:             userID,
		OrderID:            101,
		OrderNo:            "DJ-DTO-1",
		ProcurementOrderID: 201,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		ProductLineID:      42,
		UpstreamOrderNo:    "IPD-REPLAY-002",
		SpecKey:            "static_residential:NA:US:LAX:1:20",
		ExternalInstanceID: "ext-dto-1",
		Host:               "dto1.example",
		ExitIP:             "198.51.100.11",
		Port:               "1080",
		Username:           "u-replay",
		Password:           "p-replay",
		AuthMode:           "whitelist",
		Protocol:           "socks5",
		Status:             constants.StaticIPStatusActive,
		ExpireAt:           &updatedExpire,
		RenewCutoffAt:      &updatedCutoff,
	}
	noCutoffInst := &staticipdomain.Instance{
		UserID:             userID,
		OrderID:            102,
		OrderNo:            "DJ-DTO-2",
		ProcurementOrderID: 202,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		SpecKey:            "static_residential:NA:US:LAX:1:20",
		ExternalInstanceID: "ext-dto-2",
		Host:               "dto2.example",
		ExitIP:             "198.51.100.12",
		Port:               "1080",
		Status:             constants.StaticIPStatusActive,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{duplicate, noCutoffInst}); err != nil {
		t.Fatalf("duplicate UpsertBatch: %v", err)
	}
	if duplicate.ID != origID {
		t.Fatalf("duplicate.ID = %d, want preserved %d", duplicate.ID, origID)
	}

	var count int64
	if err := db.Model(&staticipdomain.Instance{}).Where("connection_id = ?", conn.ID).Count(&count).Error; err != nil {
		t.Fatalf("count instances: %v", err)
	}
	if count != 2 {
		t.Fatalf("instance count = %d, want 2", count)
	}

	reloaded, err := store.GetByConnectionAndExternalID(conn.ID, "ext-dto-1")
	if err != nil || reloaded == nil {
		t.Fatalf("reload ext-dto-1: inst=%v err=%v", reloaded, err)
	}
	if reloaded.ProductLineID != 42 {
		t.Fatalf("ProductLineID = %d, want 42", reloaded.ProductLineID)
	}
	if reloaded.UpstreamOrderNo != "IPD-REPLAY-002" {
		t.Fatalf("UpstreamOrderNo = %q, want IPD-REPLAY-002", reloaded.UpstreamOrderNo)
	}
	if reloaded.AuthMode != "whitelist" {
		t.Fatalf("AuthMode = %q, want whitelist", reloaded.AuthMode)
	}
	wantCutoffUTC := updatedCutoff.UTC()
	if reloaded.RenewCutoffAt == nil || !reloaded.RenewCutoffAt.UTC().Equal(wantCutoffUTC) {
		t.Fatalf("RenewCutoffAt = %v, want %v", reloaded.RenewCutoffAt, wantCutoffUTC)
	}

	assertCapabilitiesStruct := func(t *testing.T, caps staticipdomain.Capabilities) {
		t.Helper()
		if caps.SupportsLiveQuote {
			t.Fatalf("SupportsLiveQuote = true, want false")
		}
		if caps.SupportsLiveStock {
			t.Fatalf("SupportsLiveStock = true, want false")
		}
		if caps.SupportsExpiredRenew {
			t.Fatalf("SupportsExpiredRenew = true, want false")
		}
		if caps.RenewCutoffMinutes != 720 {
			t.Fatalf("RenewCutoffMinutes = %d, want 720", caps.RenewCutoffMinutes)
		}
		if caps.RenewScope != "instance" {
			t.Fatalf("RenewScope = %q, want instance", caps.RenewScope)
		}
		if caps.SupportsCustomPassword {
			t.Fatalf("SupportsCustomPassword = true, want false")
		}
	}

	detailView, err := staticIPSvc.GetUserInstance(userID, reloaded.ID)
	if err != nil || detailView == nil {
		t.Fatalf("GetUserInstance: view=%v err=%v", detailView, err)
	}
	if detailView.RenewCutoffAt == nil || !detailView.RenewCutoffAt.UTC().Equal(wantCutoffUTC) {
		t.Fatalf("GetUserInstance RenewCutoffAt = %v, want %v", detailView.RenewCutoffAt, wantCutoffUTC)
	}
	assertCapabilitiesStruct(t, detailView.Capabilities)

	listViews, total, err := staticIPSvc.ListUserInstances(userID, staticipcontract.InstanceListFilter{Page: 1, PageSize: 20})
	if err != nil || total != 2 || len(listViews) != 2 {
		t.Fatalf("ListUserInstances: total=%d len=%d err=%v", total, len(listViews), err)
	}
	var foundReplayed bool
	for _, v := range listViews {
		assertCapabilitiesStruct(t, v.Capabilities)
		if v.ID == reloaded.ID {
			foundReplayed = true
			if v.RenewCutoffAt == nil || !v.RenewCutoffAt.UTC().Equal(wantCutoffUTC) {
				t.Fatalf("ListUserInstances RenewCutoffAt = %v, want %v", v.RenewCutoffAt, wantCutoffUTC)
			}
		}
	}
	if !foundReplayed {
		t.Fatalf("ListUserInstances missing replayed instance id=%d", reloaded.ID)
	}

	router := gin.New()
	userGroup := router.Group("/api/v1")
	userGroup.Use(func(c *gin.Context) {
		c.Set("user_id", userID)
		c.Next()
	})
	staticiphttp.RegisterUserRoutes(userGroup, staticiphttp.NewUserHandler(staticIPSvc))

	assertItemJSON := func(t *testing.T, item map[string]any, expectCutoff bool) {
		t.Helper()
		rawCutoff, hasCutoff := item["renew_cutoff_at"]
		if expectCutoff {
			if !hasCutoff {
				t.Fatalf("missing renew_cutoff_at in JSON: %#v", item)
			}
			gotCutoff, ok := rawCutoff.(string)
			if !ok {
				t.Fatalf("renew_cutoff_at type = %T, want string", rawCutoff)
			}
			parsed, parseErr := time.Parse(time.RFC3339, gotCutoff)
			if parseErr != nil || !parsed.UTC().Equal(wantCutoffUTC) {
				t.Fatalf("renew_cutoff_at = %q, want %s", gotCutoff, wantCutoffUTC.Format(time.RFC3339))
			}
		} else if hasCutoff {
			t.Fatalf("expected renew_cutoff_at omitted when nil, got %v", rawCutoff)
		}

		caps, ok := item["capabilities"].(map[string]any)
		if !ok {
			t.Fatalf("missing capabilities object in JSON: %#v", item)
		}
		wantCapsJSON := map[string]any{
			"supports_live_quote":      false,
			"supports_live_stock":      false,
			"supports_expired_renew":   false,
			"renew_cutoff_minutes":     float64(720),
			"renew_scope":              "instance",
			"supports_custom_password": false,
		}
		for key, want := range wantCapsJSON {
			got, exists := caps[key]
			if !exists {
				t.Fatalf("capabilities missing JSON key %q: %#v", key, caps)
			}
			if got != want {
				t.Fatalf("capabilities[%q] = %#v (%T), want %#v (%T)", key, got, got, want, want)
			}
		}
	}

	detailReq := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/static-ips/%d", reloaded.ID), nil)
	detailRec := httptest.NewRecorder()
	router.ServeHTTP(detailRec, detailReq)
	if detailRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/static-ips/%d status=%d body=%s", reloaded.ID, detailRec.Code, detailRec.Body.String())
	}
	var detailEnv struct {
		StatusCode int            `json:"status_code"`
		Data       map[string]any `json:"data"`
	}
	if err := json.Unmarshal(detailRec.Body.Bytes(), &detailEnv); err != nil || detailEnv.StatusCode != 0 {
		t.Fatalf("decode detail response: err=%v body=%s", err, detailRec.Body.String())
	}
	assertItemJSON(t, detailEnv.Data, true)

	listReq := httptest.NewRequest(http.MethodGet, "/api/v1/static-ips?page=1&page_size=20", nil)
	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/static-ips status=%d body=%s", listRec.Code, listRec.Body.String())
	}
	var listEnv struct {
		StatusCode int              `json:"status_code"`
		Data       []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listEnv); err != nil || listEnv.StatusCode != 0 {
		t.Fatalf("decode list response: err=%v body=%s", err, listRec.Body.String())
	}
	if len(listEnv.Data) != 2 {
		t.Fatalf("list len = %d, want 2", len(listEnv.Data))
	}
	for _, item := range listEnv.Data {
		extID, _ := item["external_instance_id"].(string)
		switch extID {
		case "ext-dto-1":
			assertItemJSON(t, item, true)
		case "ext-dto-2":
			assertItemJSON(t, item, false)
		default:
			t.Fatalf("unexpected external_instance_id %q", extID)
		}
	}
}

func TestApplyRenewFulfillmentUpdatesAndClearsRenewCutoffAt(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())

	trueVal := true
	connIPDeep, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-cutoff-fulfill", BaseURL: "https://mock.local", ApiKey: "k-cf", ApiSecret: "s-cf",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create ipdeep conn: %v", err)
	}
	connNoCutoff, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "dujiao-no-cutoff-fulfill", BaseURL: "https://mock.local", ApiKey: "k-nc", ApiSecret: "s-nc",
		Protocol: constants.ConnectionProtocolDujiaoNext, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create no-cutoff conn: %v", err)
	}

	_, _, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "renew-cutoff-fulfill", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	now := time.Now().UTC().Truncate(time.Second)
	oldExpire := now.Add(24 * time.Hour)
	oldCutoff := oldExpire.Add(-720 * time.Minute)
	newExpireIPDeep := oldExpire.Add(30 * 24 * time.Hour)
	newExpireNoCutoff := oldExpire.Add(60 * 24 * time.Hour)

	instIPDeep := &staticipdomain.Instance{
		UserID: 910, OrderID: 11, OrderNo: "DJ-CF-1", ProcurementOrderID: 11,
		ConnectionID: connIPDeep.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
		LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "cf-spec",
		ExternalInstanceID: "81001", Status: constants.StaticIPStatusExpiringSoon,
		ExpireAt: &oldExpire, RenewCutoffAt: &oldCutoff,
	}
	instNoCutoff := &staticipdomain.Instance{
		UserID: 910, OrderID: 12, OrderNo: "DJ-CF-2", ProcurementOrderID: 12,
		ConnectionID: connNoCutoff.ID, ProviderProtocol: constants.ConnectionProtocolDujiaoNext,
		LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "cf-spec-2",
		ExternalInstanceID: "81002", Status: constants.StaticIPStatusExpiringSoon,
		ExpireAt: &oldExpire, RenewCutoffAt: &oldCutoff,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{instIPDeep, instNoCutoff}); err != nil {
		t.Fatalf("seed instances: %v", err)
	}

	opIPDeep := &staticipdomain.Operation{
		UserID: 910, LocalOrderID: 9101, LocalOrderNo: "DJ-REN-CF-1", ConnectionID: connIPDeep.ID,
		ActionType: constants.ProcurementActionRenew, DurationDays: 30,
		TargetInstanceIDs: staticipdomain.UintSlice{instIPDeep.ID},
		Status:            constants.StaticIPOperationStatusPending,
	}
	opNoCutoff := &staticipdomain.Operation{
		UserID: 910, LocalOrderID: 9102, LocalOrderNo: "DJ-REN-CF-2", ConnectionID: connNoCutoff.ID,
		ActionType: constants.ProcurementActionRenew, DurationDays: 60,
		TargetInstanceIDs: staticipdomain.UintSlice{instNoCutoff.ID},
		Status:            constants.StaticIPOperationStatusPending,
	}
	if err := db.Create(opIPDeep).Error; err != nil {
		t.Fatalf("create ipdeep op: %v", err)
	}
	if err := db.Create(opNoCutoff).Error; err != nil {
		t.Fatalf("create no-cutoff op: %v", err)
	}

	if _, err := store.ApplyRenewFulfillment(staticipcontract.ApplyRenewFulfillmentCommand{
		OperationID:        opIPDeep.ID,
		LocalOrderID:       opIPDeep.LocalOrderID,
		ProcurementOrderID: 501,
		CompletedAt:        now,
		Updates: []staticipcontract.RenewInstanceUpdate{
			{InstanceID: instIPDeep.ID, ExpireAt: newExpireIPDeep},
		},
	}); err != nil {
		t.Fatalf("ApplyRenewFulfillment ipdeep: %v", err)
	}

	reloadedIPDeep, err := store.GetByID(instIPDeep.ID)
	if err != nil || reloadedIPDeep == nil {
		t.Fatalf("reload ipdeep instance: inst=%v err=%v", reloadedIPDeep, err)
	}
	wantCutoff := newExpireIPDeep.Add(-720 * time.Minute)
	if reloadedIPDeep.RenewCutoffAt == nil || !reloadedIPDeep.RenewCutoffAt.UTC().Equal(wantCutoff) {
		t.Fatalf("ipdeep RenewCutoffAt = %v, want %v", reloadedIPDeep.RenewCutoffAt, wantCutoff)
	}

	if _, err := store.ApplyRenewFulfillment(staticipcontract.ApplyRenewFulfillmentCommand{
		OperationID:        opNoCutoff.ID,
		LocalOrderID:       opNoCutoff.LocalOrderID,
		ProcurementOrderID: 502,
		CompletedAt:        now,
		Updates: []staticipcontract.RenewInstanceUpdate{
			{InstanceID: instNoCutoff.ID, ExpireAt: newExpireNoCutoff},
		},
	}); err != nil {
		t.Fatalf("ApplyRenewFulfillment no-cutoff: %v", err)
	}

	reloadedNoCutoff, err := store.GetByID(instNoCutoff.ID)
	if err != nil || reloadedNoCutoff == nil {
		t.Fatalf("reload no-cutoff instance: inst=%v err=%v", reloadedNoCutoff, err)
	}
	if reloadedNoCutoff.RenewCutoffAt != nil {
		t.Fatalf("no-cutoff protocol RenewCutoffAt = %v, want nil", reloadedNoCutoff.RenewCutoffAt)
	}
}

func TestSyncInstanceUpdatesAndPersistsRenewCutoffAt(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())

	now := time.Now().UTC().Truncate(time.Second)
	oldExpire := now.Add(48 * time.Hour)
	oldCutoff := oldExpire.Add(-720 * time.Minute)
	remoteExpire := now.Add(45 * 24 * time.Hour)

	mockIPDeep := newMockIPDeepServer(t, "k-sync-cf", "s-sync-cf", func(path string, _ string) (bool, string, string, any) {
		if path == "/openApi/V2/PayOrder/GetStaticIpInfo" {
			return true, "0", "Success", map[string]any{
				"InstanceId":  82001,
				"Host":        "sync-82001.proxy.example",
				"Ip":          "198.51.100.82",
				"Port":        1080,
				"UserName":    "u-sync",
				"Password":    "p-sync",
				"Protocol":    "socks5",
				"Status":      1,
				"Mbps":        20,
				"ExpireTime":  remoteExpire.Format("2006-01-02 15:04:05"),
				"CountryCode": "US",
				"CountryName": "United States",
				"CityCode":    "LA",
				"CityName":    "Los Angeles",
			}
		}
		return false, "60001", "not found", nil
	})
	defer mockIPDeep.Close()

	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-sync-cutoff", BaseURL: mockIPDeep.URL, ApiKey: "k-sync-cf", ApiSecret: "s-sync-cf",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	if err := connSvc.SetStatus(conn.ID, constants.ConnectionStatusActive); err != nil {
		t.Fatalf("activate conn: %v", err)
	}

	staticIPSvc, _, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "sync-cutoff-sku", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	inst := &staticipdomain.Instance{
		UserID: 920, OrderID: 21, OrderNo: "DJ-SYNC-CF-1", ProcurementOrderID: 21,
		ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
		LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "sync-cf-spec",
		ExternalInstanceID: "82001", Status: constants.StaticIPStatusActive,
		ExpireAt: &oldExpire, RenewCutoffAt: &oldCutoff,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
		t.Fatalf("seed instance: %v", err)
	}

	syncedView, err := staticIPSvc.SyncUserInstance(context.Background(), 920, inst.ID)
	if err != nil {
		t.Fatalf("SyncUserInstance: %v", err)
	}
	wantCutoff := remoteExpire.Add(-720 * time.Minute)
	if syncedView.RenewCutoffAt == nil || !syncedView.RenewCutoffAt.UTC().Equal(wantCutoff) {
		t.Fatalf("synced view RenewCutoffAt = %v, want %v", syncedView.RenewCutoffAt, wantCutoff)
	}

	reloaded, err := store.GetByID(inst.ID)
	if err != nil || reloaded == nil {
		t.Fatalf("reload instance after sync: inst=%v err=%v", reloaded, err)
	}
	if reloaded.RenewCutoffAt == nil || !reloaded.RenewCutoffAt.UTC().Equal(wantCutoff) {
		t.Fatalf("persisted DB RenewCutoffAt after sync = %v, want %v", reloaded.RenewCutoffAt, wantCutoff)
	}

	updated, err := store.UpdateExpireAtIfUnchanged(inst.ID, reloaded.ExpireAt, reloaded.ExpireAt, nil, "", time.Now().UTC())
	if err != nil || !updated {
		t.Fatalf("UpdateExpireAtIfUnchanged clear RenewCutoffAt: updated=%v err=%v", updated, err)
	}
	cleared, err := store.GetByID(inst.ID)
	if err != nil || cleared == nil {
		t.Fatalf("reload cleared instance: inst=%v err=%v", cleared, err)
	}
	if cleared.RenewCutoffAt != nil {
		t.Fatalf("persisted DB RenewCutoffAt after nil update = %v, want nil", cleared.RenewCutoffAt)
	}
}

func TestCanRenewInstanceAlignsWithCreateRenewOrder(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())

	trueVal := true
	connActive, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-cr-active", BaseURL: "https://mock.local", ApiKey: "k-cra", ApiSecret: "s-cra",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create active conn: %v", err)
	}
	if err := connSvc.SetStatus(connActive.ID, constants.ConnectionStatusActive); err != nil {
		t.Fatalf("activate connActive: %v", err)
	}

	connDisabled, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-cr-disabled", BaseURL: "https://mock.local", ApiKey: "k-crd", ApiSecret: "s-crd",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create disabled conn: %v", err)
	}
	if err := connSvc.SetStatus(connDisabled.ID, constants.ConnectionStatusDisabled); err != nil {
		t.Fatalf("disable connDisabled: %v", err)
	}

	connPending, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-cr-pending", BaseURL: "https://mock.local", ApiKey: "k-crp", ApiSecret: "s-crp",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create pending conn: %v", err)
	}

	staticIPSvc, _, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "can-renew-align-sku", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)
	p30 := decimal.RequireFromString("50.00")
	for _, cid := range []uint{connActive.ID, connDisabled.ID, connPending.ID} {
		if _, err := staticIPSvc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
			ConnectionID: cid, LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "cr-spec",
			RenewPlans: []staticipdomain.RenewPlanInput{{ProviderPlanID: "30", Name: "30天", DurationDays: 30, PriceAmount: &p30}},
		}); err != nil {
			t.Fatalf("save renew plans conn=%d: %v", cid, err)
		}
	}

	now := time.Now().UTC().Truncate(time.Second)
	futureExpire := now.Add(48 * time.Hour)
	futureCutoff := futureExpire.Add(-720 * time.Minute)
	pastExpire := now.Add(-1 * time.Hour)
	pastCutoff := now.Add(-10 * time.Minute)
	insideCutoffExpire := now.Add(2 * time.Hour)
	insideCutoffAt := insideCutoffExpire.Add(-720 * time.Minute)

	cases := []struct {
		name      string
		inst      *staticipdomain.Instance
		wantRenew bool
	}{
		{
			name: "active connection outside cutoff",
			inst: &staticipdomain.Instance{
				UserID: 930, OrderID: 31, OrderNo: "CR-1", ProcurementOrderID: 31,
				ConnectionID: connActive.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
				LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "cr-spec",
				ExternalInstanceID: "83001", Status: constants.StaticIPStatusActive,
				ExpireAt: &futureExpire, RenewCutoffAt: &futureCutoff,
			},
			wantRenew: true,
		},
		{
			name: "disabled connection denies renew",
			inst: &staticipdomain.Instance{
				UserID: 930, OrderID: 32, OrderNo: "CR-2", ProcurementOrderID: 32,
				ConnectionID: connDisabled.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
				LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "cr-spec",
				ExternalInstanceID: "83002", Status: constants.StaticIPStatusActive,
				ExpireAt: &futureExpire, RenewCutoffAt: &futureCutoff,
			},
			wantRenew: false,
		},
		{
			name: "pending connection denies renew",
			inst: &staticipdomain.Instance{
				UserID: 930, OrderID: 33, OrderNo: "CR-3", ProcurementOrderID: 33,
				ConnectionID: connPending.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
				LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "cr-spec",
				ExternalInstanceID: "83003", Status: constants.StaticIPStatusActive,
				ExpireAt: &futureExpire, RenewCutoffAt: &futureCutoff,
			},
			wantRenew: false,
		},
		{
			name: "expired status on ipdeep denies renew",
			inst: &staticipdomain.Instance{
				UserID: 930, OrderID: 34, OrderNo: "CR-4", ProcurementOrderID: 34,
				ConnectionID: connActive.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
				LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "cr-spec",
				ExternalInstanceID: "83004", Status: constants.StaticIPStatusExpired,
				ExpireAt: &pastExpire, RenewCutoffAt: &pastCutoff,
			},
			wantRenew: false,
		},
		{
			name: "active status but clock expired denies renew",
			inst: &staticipdomain.Instance{
				UserID: 930, OrderID: 35, OrderNo: "CR-5", ProcurementOrderID: 35,
				ConnectionID: connActive.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
				LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "cr-spec",
				ExternalInstanceID: "83005", Status: constants.StaticIPStatusActive,
				ExpireAt: &pastExpire,
			},
			wantRenew: false,
		},
		{
			name: "inside renew_cutoff_at window denies renew",
			inst: &staticipdomain.Instance{
				UserID: 930, OrderID: 36, OrderNo: "CR-6", ProcurementOrderID: 36,
				ConnectionID: connActive.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
				LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "cr-spec",
				ExternalInstanceID: "83006", Status: constants.StaticIPStatusExpiringSoon,
				ExpireAt: &insideCutoffExpire, RenewCutoffAt: &insideCutoffAt,
			},
			wantRenew: false,
		},
		{
			name: "inside cutoff window without persisted renew_cutoff_at denies renew",
			inst: &staticipdomain.Instance{
				UserID: 930, OrderID: 37, OrderNo: "CR-7", ProcurementOrderID: 37,
				ConnectionID: connActive.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
				LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "cr-spec",
				ExternalInstanceID: "83007", Status: constants.StaticIPStatusExpiringSoon,
				ExpireAt: &insideCutoffExpire,
			},
			wantRenew: false,
		},
		{
			name: "explicit past renew_cutoff_at denies renew",
			inst: &staticipdomain.Instance{
				UserID: 930, OrderID: 38, OrderNo: "CR-8", ProcurementOrderID: 38,
				ConnectionID: connActive.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
				LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "cr-spec",
				ExternalInstanceID: "83008", Status: constants.StaticIPStatusActive,
				RenewCutoffAt: &pastCutoff,
			},
			wantRenew: false,
		},
	}

	batch := make([]*staticipdomain.Instance, 0, len(cases))
	for _, tc := range cases {
		batch = append(batch, tc.inst)
	}
	if err := store.UpsertBatch(batch); err != nil {
		t.Fatalf("seed can-renew instances: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			userView, err := staticIPSvc.GetUserInstance(930, tc.inst.ID)
			if err != nil {
				t.Fatalf("GetUserInstance: %v", err)
			}
			if userView.CanRenew != tc.wantRenew {
				t.Fatalf("userView.CanRenew = %v, want %v", userView.CanRenew, tc.wantRenew)
			}
			adminView, err := staticIPSvc.GetAdminInstance(tc.inst.ID)
			if err != nil {
				t.Fatalf("GetAdminInstance: %v", err)
			}
			if adminView.CanRenew != tc.wantRenew {
				t.Fatalf("adminView.CanRenew = %v, want %v", adminView.CanRenew, tc.wantRenew)
			}
		})
	}
}

func TestApplyRenewFulfillmentClearsPendingOperationIDOnlyForCurrentOp(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-pending-op-clear", BaseURL: "https://mock.local", ApiKey: "k-poc", ApiSecret: "s-poc",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	_, _, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "pending-op-clear", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	now := time.Now().UTC().Truncate(time.Second)
	oldExp := now.Add(48 * time.Hour)
	newExp := oldExp.Add(30 * 24 * time.Hour)

	inst1 := &staticipdomain.Instance{
		UserID: 940, OrderID: 41, OrderNo: "PO-1", ProcurementOrderID: 41,
		ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
		LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "po-spec",
		ExternalInstanceID: "84001", Status: constants.StaticIPStatusActive, ExpireAt: &oldExp,
	}
	instOther := &staticipdomain.Instance{
		UserID: 940, OrderID: 42, OrderNo: "PO-2", ProcurementOrderID: 42,
		ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
		LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "po-spec",
		ExternalInstanceID: "84002", Status: constants.StaticIPStatusActive, ExpireAt: &oldExp,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst1, instOther}); err != nil {
		t.Fatalf("seed instances: %v", err)
	}

	op1 := &staticipdomain.Operation{
		UserID: 940, LocalOrderID: 9401, LocalOrderNo: "DJ-PO-1", ConnectionID: conn.ID,
		ActionType: constants.ProcurementActionRenew, DurationDays: 30,
		TargetInstanceIDs: staticipdomain.UintSlice{inst1.ID},
		Status:            constants.StaticIPOperationStatusPending,
	}
	opOther := &staticipdomain.Operation{
		UserID: 940, LocalOrderID: 9402, LocalOrderNo: "DJ-PO-2", ConnectionID: conn.ID,
		ActionType: constants.ProcurementActionRenew, DurationDays: 30,
		TargetInstanceIDs: staticipdomain.UintSlice{instOther.ID},
		Status:            constants.StaticIPOperationStatusPending,
	}
	if err := db.Create(op1).Error; err != nil {
		t.Fatalf("create op1: %v", err)
	}
	if err := db.Create(opOther).Error; err != nil {
		t.Fatalf("create opOther: %v", err)
	}
	if err := db.Model(&staticipdomain.Instance{}).Where("id = ?", inst1.ID).Update("pending_operation_id", op1.ID).Error; err != nil {
		t.Fatalf("set inst1 pending_operation_id: %v", err)
	}
	if err := db.Model(&staticipdomain.Instance{}).Where("id = ?", instOther.ID).Update("pending_operation_id", opOther.ID).Error; err != nil {
		t.Fatalf("set instOther pending_operation_id: %v", err)
	}

	if _, err := store.ApplyRenewFulfillment(staticipcontract.ApplyRenewFulfillmentCommand{
		OperationID:        op1.ID,
		LocalOrderID:       op1.LocalOrderID,
		ProcurementOrderID: 601,
		CompletedAt:        now,
		Updates:            []staticipcontract.RenewInstanceUpdate{{InstanceID: inst1.ID, ExpireAt: newExp}},
	}); err != nil {
		t.Fatalf("ApplyRenewFulfillment: %v", err)
	}

	reloaded1, _ := store.GetByID(inst1.ID)
	reloadedOther, _ := store.GetByID(instOther.ID)
	if reloaded1.PendingOperationID != 0 {
		t.Fatalf("inst1.PendingOperationID = %d, want 0", reloaded1.PendingOperationID)
	}
	if reloadedOther.PendingOperationID != opOther.ID {
		t.Fatalf("instOther.PendingOperationID = %d, want %d", reloadedOther.PendingOperationID, opOther.ID)
	}
}

func TestMarkOperationTerminatedByOrderIDTransitionsPendingOnlyAndReleasesPendingOpID(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	staticIPSvc, _, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "term-op-sku", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	now := time.Now().UTC().Truncate(time.Second)
	exp := now.Add(48 * time.Hour)
	inst1 := &staticipdomain.Instance{
		UserID: 950, OrderID: 51, OrderNo: "TO-1", ProcurementOrderID: 51, ConnectionID: 1,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod.ID, LocalSKUID: sku.ID,
		SpecKey: "to-spec", ExternalInstanceID: "85001", Status: constants.StaticIPStatusActive, ExpireAt: &exp,
	}
	inst2 := &staticipdomain.Instance{
		UserID: 950, OrderID: 52, OrderNo: "TO-2", ProcurementOrderID: 52, ConnectionID: 1,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod.ID, LocalSKUID: sku.ID,
		SpecKey: "to-spec", ExternalInstanceID: "85002", Status: constants.StaticIPStatusActive, ExpireAt: &exp,
	}
	instCompleted := &staticipdomain.Instance{
		UserID: 950, OrderID: 53, OrderNo: "TO-3", ProcurementOrderID: 53, ConnectionID: 1,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod.ID, LocalSKUID: sku.ID,
		SpecKey: "to-spec", ExternalInstanceID: "85003", Status: constants.StaticIPStatusActive, ExpireAt: &exp,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst1, inst2, instCompleted}); err != nil {
		t.Fatalf("seed instances: %v", err)
	}

	opCancel := &staticipdomain.Operation{
		UserID: 950, LocalOrderID: 9501, LocalOrderNo: "DJ-TO-1", ConnectionID: 1,
		ActionType: constants.ProcurementActionRenew, DurationDays: 30,
		TargetInstanceIDs: staticipdomain.UintSlice{inst1.ID},
		Status:            constants.StaticIPOperationStatusPending,
	}
	opFail := &staticipdomain.Operation{
		UserID: 950, LocalOrderID: 9502, LocalOrderNo: "DJ-TO-2", ConnectionID: 1,
		ActionType: constants.ProcurementActionRenew, DurationDays: 30,
		TargetInstanceIDs: staticipdomain.UintSlice{inst2.ID},
		Status:            constants.StaticIPOperationStatusPending,
	}
	opCompleted := &staticipdomain.Operation{
		UserID: 950, LocalOrderID: 9503, LocalOrderNo: "DJ-TO-3", ConnectionID: 1,
		ActionType: constants.ProcurementActionRenew, DurationDays: 30,
		TargetInstanceIDs: staticipdomain.UintSlice{instCompleted.ID},
		Status:            constants.StaticIPOperationStatusCompleted,
		CompletedAt:       &now,
	}
	for _, op := range []*staticipdomain.Operation{opCancel, opFail, opCompleted} {
		if err := db.Create(op).Error; err != nil {
			t.Fatalf("create op %s: %v", op.LocalOrderNo, err)
		}
	}
	db.Model(&staticipdomain.Instance{}).Where("id = ?", inst1.ID).Update("pending_operation_id", opCancel.ID)
	db.Model(&staticipdomain.Instance{}).Where("id = ?", inst2.ID).Update("pending_operation_id", opFail.ID)

	if err := staticIPSvc.MarkOperationTerminatedByOrderID(opCancel.LocalOrderID, constants.StaticIPOperationStatusCanceled, "order_canceled"); err != nil {
		t.Fatalf("terminate canceled: %v", err)
	}
	if err := staticIPSvc.MarkOperationTerminatedByOrderID(opFail.LocalOrderID, constants.StaticIPOperationStatusFailed, "cutoff_closed"); err != nil {
		t.Fatalf("terminate failed: %v", err)
	}
	if err := staticIPSvc.MarkOperationTerminatedByOrderID(opCompleted.LocalOrderID, constants.StaticIPOperationStatusFailed, "late_fail"); err != nil {
		t.Fatalf("terminate completed should no-op: %v", err)
	}
	if err := staticIPSvc.MarkOperationTerminatedByOrderID(999999, constants.StaticIPOperationStatusCanceled, "no_op"); err != nil {
		t.Fatalf("terminate non-existent should return nil: %v", err)
	}

	gotCancel, _ := store.GetByOrderID(opCancel.LocalOrderID)
	gotFail, _ := store.GetByOrderID(opFail.LocalOrderID)
	gotCompleted, _ := store.GetByOrderID(opCompleted.LocalOrderID)
	if gotCancel.Status != constants.StaticIPOperationStatusCanceled {
		t.Fatalf("opCancel.Status = %q, want canceled", gotCancel.Status)
	}
	if gotFail.Status != constants.StaticIPOperationStatusFailed {
		t.Fatalf("opFail.Status = %q, want failed", gotFail.Status)
	}
	if gotCompleted.Status != constants.StaticIPOperationStatusCompleted {
		t.Fatalf("opCompleted.Status = %q, want completed untouched", gotCompleted.Status)
	}

	r1, _ := store.GetByID(inst1.ID)
	r2, _ := store.GetByID(inst2.ID)
	if r1.PendingOperationID != 0 || r2.PendingOperationID != 0 {
		t.Fatalf("expected pending_operation_id cleared to 0, got r1=%d r2=%d", r1.PendingOperationID, r2.PendingOperationID)
	}
}

func TestResolveForOrderReopensCanceledOpAndDetectsConflict(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-reopen", BaseURL: "https://mock.local", ApiKey: "k-reopen", ApiSecret: "s-reopen",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	staticIPSvc, _, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "reopen-sku", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	now := time.Now().UTC().Truncate(time.Second)
	exp := now.Add(72 * time.Hour)
	instFreeA := &staticipdomain.Instance{
		UserID: 960, OrderID: 61, OrderNo: "RO-1", ProcurementOrderID: 61, ConnectionID: conn.ID,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod.ID, LocalSKUID: sku.ID,
		SpecKey: "ro-spec", ExternalInstanceID: "86001", Status: constants.StaticIPStatusActive, ExpireAt: &exp,
	}
	instFreeB := &staticipdomain.Instance{
		UserID: 960, OrderID: 62, OrderNo: "RO-2", ProcurementOrderID: 62, ConnectionID: conn.ID,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod.ID, LocalSKUID: sku.ID,
		SpecKey: "ro-spec", ExternalInstanceID: "86002", Status: constants.StaticIPStatusActive, ExpireAt: &exp,
	}
	instBusy := &staticipdomain.Instance{
		UserID: 960, OrderID: 63, OrderNo: "RO-3", ProcurementOrderID: 63, ConnectionID: conn.ID,
		ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: prod.ID, LocalSKUID: sku.ID,
		SpecKey: "ro-spec", ExternalInstanceID: "86003", Status: constants.StaticIPStatusActive, ExpireAt: &exp,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{instFreeA, instFreeB, instBusy}); err != nil {
		t.Fatalf("seed instances: %v", err)
	}

	t.Run("reopen_unoccupied_canceled_op_succeeds_and_claims_instances", func(t *testing.T) {
		op := &staticipdomain.Operation{
			UserID: 960, LocalOrderID: 9601, LocalOrderNo: "DJ-RO-OK", ConnectionID: conn.ID,
			ActionType: constants.ProcurementActionRenew, DurationDays: 30, Quantity: 1,
			TargetInstanceIDs:   staticipdomain.UintSlice{instFreeA.ID},
			ExternalInstanceIDs: []string{instFreeA.ExternalInstanceID},
			Status:              constants.StaticIPOperationStatusCanceled,
		}
		if err := db.Create(op).Error; err != nil {
			t.Fatalf("create canceled op: %v", err)
		}

		spec, resolved, err := staticIPSvc.ResolveForOrder(op.LocalOrderID)
		if err != nil || !resolved || spec == nil {
			t.Fatalf("ResolveForOrder reopen failed: resolved=%v spec=%+v err=%v", resolved, spec, err)
		}
		if conflict, _ := spec.TargetSpec["operation_conflict"].(bool); conflict {
			t.Fatalf("expected no operation_conflict, got spec=%+v", spec.TargetSpec)
		}

		reloadedOp, _ := store.GetByOrderID(op.LocalOrderID)
		if reloadedOp.Status != constants.StaticIPOperationStatusPending {
			t.Fatalf("reopened op.Status = %q, want pending", reloadedOp.Status)
		}
		reloadedInst, _ := store.GetByID(instFreeA.ID)
		if reloadedInst.PendingOperationID != op.ID {
			t.Fatalf("reopened inst.PendingOperationID = %d, want %d", reloadedInst.PendingOperationID, op.ID)
		}
	})

	t.Run("reopen_conflicted_batch_rolls_back_partial_claim_marks_failed_and_sets_conflict", func(t *testing.T) {
		occupyingOp := &staticipdomain.Operation{
			UserID: 960, LocalOrderID: 9602, LocalOrderNo: "DJ-RO-OCC", ConnectionID: conn.ID,
			ActionType: constants.ProcurementActionRenew, DurationDays: 30, Quantity: 1,
			TargetInstanceIDs:   staticipdomain.UintSlice{instBusy.ID},
			ExternalInstanceIDs: []string{instBusy.ExternalInstanceID},
			Status:              constants.StaticIPOperationStatusPending,
		}
		if err := db.Create(occupyingOp).Error; err != nil {
			t.Fatalf("create occupying op: %v", err)
		}
		db.Model(&staticipdomain.Instance{}).Where("id = ?", instBusy.ID).Update("pending_operation_id", occupyingOp.ID)

		conflictedOp := &staticipdomain.Operation{
			UserID: 960, LocalOrderID: 9603, LocalOrderNo: "DJ-RO-CONFLICT", ConnectionID: conn.ID,
			ActionType: constants.ProcurementActionRenew, DurationDays: 30, Quantity: 2,
			TargetInstanceIDs:   staticipdomain.UintSlice{instFreeB.ID, instBusy.ID},
			ExternalInstanceIDs: []string{instFreeB.ExternalInstanceID, instBusy.ExternalInstanceID},
			Status:              constants.StaticIPOperationStatusCanceled,
		}
		if err := db.Create(conflictedOp).Error; err != nil {
			t.Fatalf("create conflicted op: %v", err)
		}

		spec, resolved, err := staticIPSvc.ResolveForOrder(conflictedOp.LocalOrderID)
		if err != nil || !resolved || spec == nil {
			t.Fatalf("ResolveForOrder conflict failed: resolved=%v spec=%+v err=%v", resolved, spec, err)
		}
		if conflict, _ := spec.TargetSpec["operation_conflict"].(bool); !conflict {
			t.Fatalf("expected operation_conflict=true, got %+v", spec.TargetSpec)
		}

		reloadedOp, _ := store.GetByOrderID(conflictedOp.LocalOrderID)
		if reloadedOp.Status != constants.StaticIPOperationStatusFailed {
			t.Fatalf("conflicted op.Status = %q, want failed", reloadedOp.Status)
		}
		reloadedFreeB, _ := store.GetByID(instFreeB.ID)
		if reloadedFreeB.PendingOperationID != 0 {
			t.Fatalf("partial claim on instFreeB must be rolled back to 0, got %d", reloadedFreeB.PendingOperationID)
		}
		reloadedBusy, _ := store.GetByID(instBusy.ID)
		if reloadedBusy.PendingOperationID != occupyingOp.ID {
			t.Fatalf("instBusy must stay occupied by %d, got %d", occupyingOp.ID, reloadedBusy.PendingOperationID)
		}

		specReplay, resolvedReplay, errReplay := staticIPSvc.ResolveForOrder(conflictedOp.LocalOrderID)
		if errReplay != nil || !resolvedReplay || specReplay == nil {
			t.Fatalf("ResolveForOrder replay failed: resolved=%v err=%v", resolvedReplay, errReplay)
		}
		if conflict, _ := specReplay.TargetSpec["operation_conflict"].(bool); !conflict {
			t.Fatalf("expected operation_conflict=true on replay, got %+v", specReplay.TargetSpec)
		}
	})
}

func TestOrderCancelAndLazyCancelWithoutRedisTerminateStaticIPOperation(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-order-cancel", BaseURL: "https://mock.local", ApiKey: "k-oc", ApiSecret: "s-oc",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	if err := connSvc.SetStatus(conn.ID, constants.ConnectionStatusActive); err != nil {
		t.Fatalf("activate conn: %v", err)
	}
	staticIPSvc, _, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "oc-sku", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)
	planPrice := decimal.RequireFromString("35.00")
	plans, err := staticIPSvc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID: conn.ID, LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "oc-spec",
		RenewPlans: []staticipdomain.RenewPlanInput{{
			ProviderPlanID: "101", Name: "30D", DurationDays: 30, PriceAmount: &planPrice, Currency: "CNY",
		}},
	})
	if err != nil || len(plans) != 1 {
		t.Fatalf("SaveRenewPlans: len=%d err=%v", len(plans), err)
	}

	orderStore := ordergormstore.New(db, "test-secret-key-32-bytes-minimum!!")
	orderSvc := orderapp.NewOrderService(orderapp.OrderServiceOptions{
		OrderStore:       orderStore,
		ProductStore:     productgormstore.NewProductStore(db),
		ProductSKUStore:  productgormstore.NewSKUStore(db),
		CouponStore:      coupongormstore.New(db),
		CouponUsageStore: coupongormstore.NewUsageStore(db),
		Queue:            nil,
	})
	orderSvc.SetOrderCancelHook(staticIPSvc)

	now := time.Now().UTC().Truncate(time.Second)
	exp := now.Add(72 * time.Hour)
	createRenewForCase := func(extID string) (*staticipdomain.Instance, *staticipdomain.RenewOrderView) {
		t.Helper()
		inst := &staticipdomain.Instance{
			UserID: 970, OrderID: 71, OrderNo: "OC-" + extID, ProcurementOrderID: 71,
			ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
			LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "oc-spec",
			ExternalInstanceID: extID, Status: constants.StaticIPStatusActive, ExpireAt: &exp,
		}
		if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
			t.Fatalf("seed inst %s: %v", extID, err)
		}
		view, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
			UserID: 970, InstanceIDs: []uint{inst.ID}, RenewPlanID: plans[0].ID,
		})
		if err != nil {
			t.Fatalf("CreateRenewOrder %s: %v", extID, err)
		}
		reloaded, _ := store.GetByID(inst.ID)
		if reloaded.PendingOperationID != view.OperationID {
			t.Fatalf("expected inst %s pending_operation_id=%d after create, got %d", extID, view.OperationID, reloaded.PendingOperationID)
		}
		return inst, view
	}

	assertTerminated := func(t *testing.T, instID, orderID uint) {
		t.Helper()
		op, err := store.GetByOrderID(orderID)
		if err != nil || op == nil {
			t.Fatalf("load op for order %d: %v", orderID, err)
		}
		if op.Status != constants.StaticIPOperationStatusCanceled {
			t.Fatalf("op.Status = %q, want canceled", op.Status)
		}
		inst, _ := store.GetByID(instID)
		if inst.PendingOperationID != 0 {
			t.Fatalf("inst.PendingOperationID = %d, want 0", inst.PendingOperationID)
		}
	}

	t.Run("user_cancel_order", func(t *testing.T) {
		inst, view := createRenewForCase("87001")
		if _, err := orderSvc.CancelOrder(view.OrderID, 970); err != nil {
			t.Fatalf("CancelOrder: %v", err)
		}
		assertTerminated(t, inst.ID, view.OrderID)
	})

	t.Run("timeout_cancel_expired_order", func(t *testing.T) {
		inst, view := createRenewForCase("87002")
		past := time.Now().Add(-5 * time.Minute)
		db.Model(&orderdomain.Order{}).Where("id = ?", view.OrderID).Update("expires_at", &past)
		if _, err := orderSvc.CancelExpiredOrder(view.OrderID); err != nil {
			t.Fatalf("CancelExpiredOrder: %v", err)
		}
		assertTerminated(t, inst.ID, view.OrderID)
	})

	t.Run("admin_update_order_status_cancel", func(t *testing.T) {
		inst, view := createRenewForCase("87003")
		if _, err := orderSvc.UpdateOrderStatus(view.OrderID, constants.OrderStatusCanceled); err != nil {
			t.Fatalf("UpdateOrderStatus cancel: %v", err)
		}
		assertTerminated(t, inst.ID, view.OrderID)
	})

	t.Run("lazy_cancel_on_read_without_redis", func(t *testing.T) {
		inst, view := createRenewForCase("87004")
		past := time.Now().Add(-5 * time.Minute)
		db.Model(&orderdomain.Order{}).Where("id = ?", view.OrderID).Update("expires_at", &past)
		ord, err := orderSvc.GetOrderByUser(view.OrderID, 970)
		if err != nil {
			t.Fatalf("GetOrderByUser lazy cancel: %v", err)
		}
		if ord == nil || ord.Status != constants.OrderStatusCanceled {
			t.Fatalf("expected lazy canceled order, got %+v", ord)
		}
		assertTerminated(t, inst.ID, view.OrderID)
	})
}

func TestOrdinaryNonStaticIPOrderCancelOverhead(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	staticIPSvc, _, _ := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	orderStore := ordergormstore.New(db, "test-secret-key-32-bytes-minimum!!")

	orderSvcNoHook := orderapp.NewOrderService(orderapp.OrderServiceOptions{
		OrderStore:       orderStore,
		ProductStore:     productgormstore.NewProductStore(db),
		ProductSKUStore:  productgormstore.NewSKUStore(db),
		CouponStore:      coupongormstore.New(db),
		CouponUsageStore: coupongormstore.NewUsageStore(db),
	})
	orderSvcWithHook := orderapp.NewOrderService(orderapp.OrderServiceOptions{
		OrderStore:       orderStore,
		ProductStore:     productgormstore.NewProductStore(db),
		ProductSKUStore:  productgormstore.NewSKUStore(db),
		CouponStore:      coupongormstore.New(db),
		CouponUsageStore: coupongormstore.NewUsageStore(db),
	})
	orderSvcWithHook.SetOrderCancelHook(staticIPSvc)

	var staticIPOpReads atomic.Int64
	var staticIPOpWrites atomic.Int64
	if err := db.Callback().Query().Before("gorm:query").Register("count_static_ip_op_reads", func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "static_ip_operations" {
			staticIPOpReads.Add(1)
		}
	}); err != nil {
		t.Fatalf("register query callback: %v", err)
	}
	if err := db.Callback().Update().Before("gorm:update").Register("count_static_ip_op_writes", func(tx *gorm.DB) {
		if tx.Statement != nil && tx.Statement.Table == "static_ip_operations" {
			staticIPOpWrites.Add(1)
		}
	}); err != nil {
		t.Fatalf("register update callback: %v", err)
	}

	const runs = 5
	baseDurations := make([]time.Duration, 0, runs)
	hookDurations := make([]time.Duration, 0, runs)
	hookOnlyDurations := make([]time.Duration, 0, runs)
	for i := 0; i < runs; i++ {
		now := time.Now()
		ordBase := &orderdomain.Order{
			OrderNo: fmt.Sprintf("ORD-PERF-BASE-%d", i), UserID: 980, Status: constants.OrderStatusPendingPayment,
			Currency: "CNY", OriginalAmount: money.FromDecimal(decimal.NewFromInt(10)), TotalAmount: money.FromDecimal(decimal.NewFromInt(10)),
			CreatedAt: now, UpdatedAt: now,
		}
		if err := db.Create(ordBase).Error; err != nil {
			t.Fatalf("create base order: %v", err)
		}
		t0 := time.Now()
		if _, err := orderSvcNoHook.CancelOrder(ordBase.ID, 980); err != nil {
			t.Fatalf("cancel base order: %v", err)
		}
		baseDurations = append(baseDurations, time.Since(t0))

		ordHook := &orderdomain.Order{
			OrderNo: fmt.Sprintf("ORD-PERF-HOOK-%d", i), UserID: 980, Status: constants.OrderStatusPendingPayment,
			Currency: "CNY", OriginalAmount: money.FromDecimal(decimal.NewFromInt(10)), TotalAmount: money.FromDecimal(decimal.NewFromInt(10)),
			CreatedAt: now, UpdatedAt: now,
		}
		if err := db.Create(ordHook).Error; err != nil {
			t.Fatalf("create hook order: %v", err)
		}
		readsBefore := staticIPOpReads.Load()
		writesBefore := staticIPOpWrites.Load()
		t1 := time.Now()
		if _, err := orderSvcWithHook.CancelOrder(ordHook.ID, 980); err != nil {
			t.Fatalf("cancel hook order: %v", err)
		}
		hookDurations = append(hookDurations, time.Since(t1))
		if gotReads := staticIPOpReads.Load() - readsBefore; gotReads != 1 {
			t.Fatalf("run %d: expected exactly 1 indexed lookup on static_ip_operations, got %d", i, gotReads)
		}
		if gotWrites := staticIPOpWrites.Load() - writesBefore; gotWrites != 0 {
			t.Fatalf("run %d: expected 0 writes on static_ip_operations, got %d", i, gotWrites)
		}

		t2 := time.Now()
		if err := staticIPSvc.OnOrderCanceled(ordHook.ID, "order_canceled"); err != nil {
			t.Fatalf("direct OnOrderCanceled: %v", err)
		}
		hookOnlyDurations = append(hookOnlyDurations, time.Since(t2))
	}

	sort.Slice(baseDurations, func(i, j int) bool { return baseDurations[i] < baseDurations[j] })
	sort.Slice(hookDurations, func(i, j int) bool { return hookDurations[i] < hookDurations[j] })
	sort.Slice(hookOnlyDurations, func(i, j int) bool { return hookOnlyDurations[i] < hookOnlyDurations[j] })

	medianBase := baseDurations[runs/2]
	medianHook := hookDurations[runs/2]
	medianHookOnly := hookOnlyDurations[runs/2]
	maxHookOnly := hookOnlyDurations[runs-1]
	t.Logf("ordinary order cancel perf (5 runs): no_hook_median=%s with_hook_median=%s hook_only_median=%s hook_only_max=%s",
		medianBase, medianHook, medianHookOnly, maxHookOnly)

	if medianHookOnly > 2*time.Millisecond {
		t.Fatalf("hook overhead median %s exceeds 2ms target", medianHookOnly)
	}
	if maxHookOnly > 5*time.Millisecond {
		t.Fatalf("hook overhead max %s exceeds 5ms fail threshold", maxHookOnly)
	}
}

func setupFileSQLiteTestDB(t *testing.T, name string) *gorm.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), name+".db")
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
		&externalidentitydomain.Identity{},
		&siteconnectiondomain.Connection{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&mappingdomain.Mapping{},
		&mappingdomain.SKUMapping{},
		&coupondomain.Coupon{},
		&coupondomain.CouponUsage{},
		&cardsecretdomain.Batch{},
		&cardsecretdomain.Secret{},
		&paymentdomain.Payment{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&procurementdomain.Order{},
		&staticipdomain.Instance{},
		&staticipdomain.RenewPlan{},
		&staticipdomain.Operation{},
	); err != nil {
		t.Fatalf("automigrate file sqlite tables: %v", err)
	}
	return db
}

func TestBuildMigratedSpecKeyAndDualProducerPricingConfig(t *testing.T) {
	cases := []struct {
		specKey    string
		targetMbps int
		want       string
	}{
		{specKey: "staticresidential:NA:US:LAX:1:10", targetMbps: 20, want: "staticresidential:NA:US:LAX:1:20"},
		{specKey: "staticdatacenter:AP:JP:TYO:0:5", targetMbps: 15, want: "staticdatacenter:AP:JP:TYO:0:15"},
		{specKey: "res_pro_bw:US:LAX:10m", targetMbps: 20, want: "res_pro_bw:US:LAX:20m"},
		{specKey: "res_pro_bw:US:LAX:10M", targetMbps: 30, want: "res_pro_bw:US:LAX:30M"},
		{specKey: "  res_pro_bw:US:NYC:10m  ", targetMbps: 25, want: "res_pro_bw:US:NYC:25m"},
		{specKey: "", targetMbps: 20, want: ""},
		{specKey: "res_pro_bw:US:LAX:10m", targetMbps: 0, want: "res_pro_bw:US:LAX:10m"},
	}
	for _, tc := range cases {
		if got := staticipdomain.BuildMigratedSpecKey(tc.specKey, tc.targetMbps); got != tc.want {
			t.Fatalf("BuildMigratedSpecKey(%q, %d) = %q, want %q", tc.specKey, tc.targetMbps, got, tc.want)
		}
	}

	db := setupFileSQLiteTestDB(t, "pricing_projection")
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:               "ipdeep-pricing-dual",
		BaseURL:            "https://mock.local",
		ApiKey:             "k-pricing",
		ApiSecret:          "s-pricing",
		Protocol:           constants.ConnectionProtocolIPDeep,
		ExchangeRate:       7.2,
		PriceMarkupPercent: 20,
		PriceRoundingMode:  "ceil_int",
		AllowNewPurchase:   &trueVal,
		AllowRenew:         &trueVal,
		ExtraConfig: jsonmap.JSON{
			"static_ip_pricing": map[string]any{
				"base_bandwidth_mbps":           10,
				"bandwidth_step_mbps":           5,
				"bandwidth_step_upstream_price": 2.5,
				"min_margin_percent":            15.5,
				"min_profit_per_30d":            20,
				"duration_multipliers": map[string]any{
					"30": 1.0,
					"90": 2.7,
				},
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

	gw := staticipprovider.New(connSvc)
	store := staticipgormstore.New(db)

	fromGateway, err := gw.EnsureStaticProxyConnection(conn.ID)
	if err != nil {
		t.Fatalf("EnsureStaticProxyConnection: %v", err)
	}
	fromStore, err := store.GetConnectionSummary(conn.ID)
	if err != nil {
		t.Fatalf("GetConnectionSummary: %v", err)
	}
	batchMap, err := store.ListConnectionSummariesByIDs([]uint{conn.ID})
	if err != nil {
		t.Fatalf("ListConnectionSummariesByIDs: %v", err)
	}
	fromBatch := batchMap[conn.ID]

	assertPricing := func(label string, cfg staticipdomain.PricingConfig) {
		t.Helper()
		if cfg.BaseBandwidthMbps != 10 {
			t.Fatalf("%s BaseBandwidthMbps = %d, want 10", label, cfg.BaseBandwidthMbps)
		}
		if cfg.BandwidthStepMbps != 5 {
			t.Fatalf("%s BandwidthStepMbps = %d, want 5", label, cfg.BandwidthStepMbps)
		}
		if !cfg.BandwidthStepUpstreamPrice.Equal(decimal.RequireFromString("2.5")) {
			t.Fatalf("%s BandwidthStepUpstreamPrice = %s, want 2.5", label, cfg.BandwidthStepUpstreamPrice)
		}
		if !cfg.MinMarginPercent.Equal(decimal.RequireFromString("15.5")) {
			t.Fatalf("%s MinMarginPercent = %s, want 15.5", label, cfg.MinMarginPercent)
		}
		if !cfg.MinProfitPer30d.Equal(decimal.RequireFromString("20")) {
			t.Fatalf("%s MinProfitPer30d = %s, want 20", label, cfg.MinProfitPer30d)
		}
		if !cfg.DurationMultipliers[30].Equal(decimal.RequireFromString("1")) ||
			!cfg.DurationMultipliers[90].Equal(decimal.RequireFromString("2.7")) {
			t.Fatalf("%s DurationMultipliers = %+v, want {30:1, 90:2.7}", label, cfg.DurationMultipliers)
		}
		if !cfg.DurationDiscounts[60].Equal(decimal.RequireFromString("95")) ||
			!cfg.DurationDiscounts[180].Equal(decimal.RequireFromString("90")) ||
			!cfg.DurationDiscounts[360].Equal(decimal.RequireFromString("85")) {
			t.Fatalf("%s DurationDiscounts = %+v, want {60:95, 180:90, 360:85}", label, cfg.DurationDiscounts)
		}
	}

	assertPricing("providergateway.EnsureStaticProxyConnection", fromGateway.PricingConfig)
	assertPricing("gormstore.GetConnectionSummary", fromStore.PricingConfig)
	assertPricing("gormstore.ListConnectionSummariesByIDs", fromBatch.PricingConfig)
}

type countingProviderGateway struct {
	inner staticipcontract.ProviderGateway
	calls atomic.Int64
}

func (g *countingProviderGateway) EnsureStaticProxyConnection(connectionID uint) (*staticipcontract.ConnectionSummary, error) {
	g.calls.Add(1)
	return g.inner.EnsureStaticProxyConnection(connectionID)
}

func (g *countingProviderGateway) ListStaticPackages(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyPackage, error) {
	g.calls.Add(1)
	return g.inner.ListStaticPackages(ctx, connectionID, proxyType)
}

func (g *countingProviderGateway) ListStaticProducts(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyProduct, error) {
	g.calls.Add(1)
	return g.inner.ListStaticProducts(ctx, connectionID, proxyType)
}

func (g *countingProviderGateway) ListStaticAreas(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyAreaNode, error) {
	g.calls.Add(1)
	return g.inner.ListStaticAreas(ctx, connectionID, proxyType)
}

func (g *countingProviderGateway) GetStaticIP(ctx context.Context, connectionID uint, externalInstanceID string) (*upstream.StaticIPItem, error) {
	g.calls.Add(1)
	return g.inner.GetStaticIP(ctx, connectionID, externalInstanceID)
}

func (g *countingProviderGateway) RegenerateStaticCredentials(ctx context.Context, connectionID uint, externalInstanceID string) (*upstream.StaticProxyCredentials, error) {
	g.calls.Add(1)
	return g.inner.RegenerateStaticCredentials(ctx, connectionID, externalInstanceID)
}

func TestQuoteBandwidthChangeGuardsPricingAndPerf(t *testing.T) {
	db := setupFileSQLiteTestDB(t, "quote_bw")
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	trueVal := true

	createConn := func(name, protocol string, extra jsonmap.JSON, activate bool) *siteconnectiondomain.Connection {
		t.Helper()
		c, err := connSvc.Create(siteconnectionapp.CreateInput{
			Name:               name,
			BaseURL:            "https://mock.local",
			ApiKey:             "k-" + name,
			ApiSecret:          "s-" + name,
			Protocol:           protocol,
			ExchangeRate:       7.2,
			PriceMarkupPercent: 20,
			PriceRoundingMode:  "ceil_int",
			AllowNewPurchase:   &trueVal,
			AllowRenew:         &trueVal,
			ExtraConfig:        extra,
		})
		if err != nil {
			t.Fatalf("create conn %s: %v", name, err)
		}
		if activate {
			if err := connSvc.SetStatus(c.ID, constants.ConnectionStatusActive); err != nil {
				t.Fatalf("activate conn %s: %v", name, err)
			}
		} else {
			if err := connSvc.SetStatus(c.ID, constants.ConnectionStatusDisabled); err != nil {
				t.Fatalf("disable conn %s: %v", name, err)
			}
		}
		return c
	}

	connReady := createConn("ipdeep-bw-ready", constants.ConnectionProtocolIPDeep, jsonmap.JSON{
		"static_ip_pricing": map[string]any{
			"base_bandwidth_mbps":           10,
			"bandwidth_step_mbps":           5,
			"bandwidth_step_upstream_price": 2.0,
		},
	}, true)
	connNoStepPrice := createConn("ipdeep-bw-noprice", constants.ConnectionProtocolIPDeep, jsonmap.JSON{
		"static_ip_pricing": map[string]any{
			"base_bandwidth_mbps":           10,
			"bandwidth_step_mbps":           5,
			"bandwidth_step_upstream_price": 0,
		},
	}, true)
	connDisabled := createConn("ipdeep-bw-disabled", constants.ConnectionProtocolIPDeep, jsonmap.JSON{
		"static_ip_pricing": map[string]any{
			"base_bandwidth_mbps":           10,
			"bandwidth_step_mbps":           5,
			"bandwidth_step_upstream_price": 2.0,
		},
	}, false)
	connUnsupported := createConn("dujiao-bw-unsupported", constants.ConnectionProtocolDujiaoNext, jsonmap.JSON{
		"static_ip_pricing": map[string]any{
			"base_bandwidth_mbps":           10,
			"bandwidth_step_mbps":           5,
			"bandwidth_step_upstream_price": 2.0,
		},
	}, true)

	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")
	countingGW := &countingProviderGateway{inner: staticipprovider.New(connSvc)}
	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  countingGW,
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
		Operations:       store,
		OrderCreator:     staticiporderadapter.New(store, stubExpireMinutesReader{minutes: 15}, 15, &recordingTimeoutQueue{}),
	})

	if err := db.Create(&staticipdomain.RenewPlan{
		ConnectionID:     connReady.ID,
		LocalSKUID:       0,
		SpecKey:          "res_pro_bw:US:LAX:20m",
		ProviderPlanID:   "201",
		Name:             "30D-20M",
		DurationDays:     30,
		UpstreamPrice:    money.FromDecimal(decimal.RequireFromString("10.00")),
		UpstreamCurrency: "USD",
		PriceAmount:      money.FromDecimal(decimal.RequireFromString("90.00")),
		Currency:         "CNY",
		IsActive:         true,
	}).Error; err != nil {
		t.Fatalf("seed 20m plan: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	exp15d := now.Add(15*24*time.Hour - 30*time.Minute)
	exp1h := now.Add(1 * time.Hour)
	expPast := now.Add(-1 * time.Hour)

	seedInst := func(extID string, connID uint, protocol, status string, mbps int, expireAt *time.Time) *staticipdomain.Instance {
		t.Helper()
		inst := &staticipdomain.Instance{
			UserID: 501, OrderID: 1, OrderNo: "Q-" + extID, ProcurementOrderID: 1,
			ConnectionID: connID, ProviderProtocol: protocol,
			LocalProductID: 1, LocalSKUID: 10, SpecKey: "res_pro_bw:US:LAX:10m",
			ExternalInstanceID: extID, Status: status, Mbps: mbps, ExpireAt: expireAt,
		}
		if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
			t.Fatalf("seed inst %s: %v", extID, err)
		}
		return inst
	}

	instReady := seedInst("bw-ready", connReady.ID, constants.ConnectionProtocolIPDeep, constants.StaticIPStatusActive, 10, &exp15d)
	instShort := seedInst("bw-short", connReady.ID, constants.ConnectionProtocolIPDeep, constants.StaticIPStatusExpiringSoon, 10, &exp1h)
	instExpiredClock := seedInst("bw-expclock", connReady.ID, constants.ConnectionProtocolIPDeep, constants.StaticIPStatusActive, 10, &expPast)
	instExpiredStatus := seedInst("bw-expstatus", connReady.ID, constants.ConnectionProtocolIPDeep, constants.StaticIPStatusExpired, 10, &exp15d)
	instNoPrice := seedInst("bw-noprice", connNoStepPrice.ID, constants.ConnectionProtocolIPDeep, constants.StaticIPStatusActive, 10, &exp15d)
	instDisabled := seedInst("bw-disabled", connDisabled.ID, constants.ConnectionProtocolIPDeep, constants.StaticIPStatusActive, 10, &exp15d)
	instUnsupported := seedInst("bw-unsup", connUnsupported.ID, constants.ConnectionProtocolDujiaoNext, constants.StaticIPStatusActive, 10, &exp15d)

	if _, err := svc.QuoteBandwidthChange(999, instReady.ID, 20); !errors.Is(err, staticipcontract.ErrNotFound) {
		t.Fatalf("wrong owner: got %v, want ErrNotFound", err)
	}
	if _, err := svc.QuoteBandwidthChange(501, instExpiredClock.ID, 20); !errors.Is(err, staticipcontract.ErrBandwidthChangeNotAllowed) {
		t.Fatalf("expired clock: got %v, want ErrBandwidthChangeNotAllowed", err)
	}
	if _, err := svc.QuoteBandwidthChange(501, instExpiredStatus.ID, 20); !errors.Is(err, staticipcontract.ErrBandwidthChangeNotAllowed) {
		t.Fatalf("expired status: got %v, want ErrBandwidthChangeNotAllowed", err)
	}
	if _, err := svc.QuoteBandwidthChange(501, instDisabled.ID, 20); !errors.Is(err, staticipcontract.ErrBandwidthChangeNotAllowed) {
		t.Fatalf("disabled conn: got %v, want ErrBandwidthChangeNotAllowed", err)
	}
	if _, err := svc.QuoteBandwidthChange(501, instUnsupported.ID, 20); !errors.Is(err, staticipcontract.ErrBandwidthChangeUnsupported) {
		t.Fatalf("unsupported protocol: got %v, want ErrBandwidthChangeUnsupported", err)
	}
	if _, err := svc.QuoteBandwidthChange(501, instNoPrice.ID, 20); !errors.Is(err, staticipcontract.ErrBandwidthStepNotConfigured) {
		t.Fatalf("zero step price: got %v, want ErrBandwidthStepNotConfigured", err)
	}
	if _, err := svc.QuoteBandwidthChange(501, instReady.ID, 10); !errors.Is(err, staticipcontract.ErrBandwidthTargetInvalid) {
		t.Fatalf("equal target mbps: got %v, want ErrBandwidthTargetInvalid", err)
	}
	if _, err := svc.QuoteBandwidthChange(501, instReady.ID, 13); !errors.Is(err, staticipcontract.ErrBandwidthTargetInvalid) {
		t.Fatalf("misaligned target mbps: got %v, want ErrBandwidthTargetInvalid", err)
	}
	if _, err := svc.QuoteBandwidthChange(501, instReady.ID, 30); !errors.Is(err, staticipcontract.ErrBandwidthTargetPlanMissing) {
		t.Fatalf("missing target plan: got %v, want ErrBandwidthTargetPlanMissing", err)
	}

	quote, err := svc.QuoteBandwidthChange(501, instReady.ID, 20)
	if err != nil {
		t.Fatalf("QuoteBandwidthChange valid: %v", err)
	}
	if quote.InstanceID != instReady.ID || quote.CurrentMbps != 10 || quote.TargetMbps != 20 || quote.Steps != 2 || quote.RemainingDays != 15 {
		t.Fatalf("unexpected quote fields: %+v", quote)
	}
	if quote.NextSpecKey != "res_pro_bw:US:LAX:20m" {
		t.Fatalf("NextSpecKey = %q, want res_pro_bw:US:LAX:20m", quote.NextSpecKey)
	}
	if !quote.UpstreamPrice.Decimal.Equal(decimal.RequireFromString("2.00")) || quote.UpstreamCurrency != "USD" {
		t.Fatalf("unexpected upstream price: %s %s", quote.UpstreamPrice.Decimal, quote.UpstreamCurrency)
	}
	if !quote.PriceAmount.Decimal.Equal(decimal.RequireFromString("18.00")) || quote.Currency != "CNY" {
		t.Fatalf("unexpected local price: %s %s, want 18.00 CNY", quote.PriceAmount.Decimal, quote.Currency)
	}

	shortQuote, err := svc.QuoteBandwidthChange(501, instShort.ID, 20)
	if err != nil {
		t.Fatalf("QuoteBandwidthChange short remaining: %v", err)
	}
	if shortQuote.RemainingDays != 1 {
		t.Fatalf("short remaining days = %d, want 1", shortQuote.RemainingDays)
	}

	var sqlQueries atomic.Int64
	if err := db.Callback().Query().Before("gorm:query").Register("count_quote_bw_sql", func(_ *gorm.DB) {
		sqlQueries.Add(1)
	}); err != nil {
		t.Fatalf("register query counter: %v", err)
	}

	const perfRuns = 5
	durations := make([]time.Duration, 0, perfRuns)
	for i := 0; i < perfRuns; i++ {
		sqlBefore := sqlQueries.Load()
		httpBefore := countingGW.calls.Load()
		t0 := time.Now()
		q, qErr := svc.QuoteBandwidthChange(501, instReady.ID, 20)
		elapsed := time.Since(t0)
		if qErr != nil || q == nil || !q.PriceAmount.Decimal.Equal(decimal.RequireFromString("18.00")) {
			t.Fatalf("perf run %d failed: q=%+v err=%v", i, q, qErr)
		}
		if gotHTTP := countingGW.calls.Load() - httpBefore; gotHTTP != 0 {
			t.Fatalf("perf run %d triggered %d upstream provider calls, want 0", i, gotHTTP)
		}
		gotSQL := sqlQueries.Load() - sqlBefore
		if gotSQL > 4 {
			t.Fatalf("perf run %d ran %d SQL queries, want <= 4", i, gotSQL)
		}
		durations = append(durations, elapsed)
		t.Logf("quote_bw_run[%d]: elapsed=%s sql_queries=%d upstream_http=0 price=%s %s", i+1, elapsed, gotSQL, q.PriceAmount.Decimal, q.Currency)
	}

	if countingGW.calls.Load() != 0 {
		t.Fatalf("expected 0 total provider calls across all QuoteBandwidthChange calls, got %d", countingGW.calls.Load())
	}

	sorted := append([]time.Duration(nil), durations...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	median := sorted[perfRuns/2]
	minDur := sorted[0]
	maxDur := sorted[perfRuns-1]
	t.Logf("quote_bw_perf_summary: runs=%d median=%s min=%s max=%s upstream_http=0", perfRuns, median, minDur, maxDur)
	if median >= 15*time.Millisecond || maxDur >= 15*time.Millisecond {
		t.Fatalf("QuoteBandwidthChange latency exceeded 15ms: median=%s max=%s", median, maxDur)
	}
}

func TestBandwidthChangeFulfillmentSpecMigrationAndSubsequentRenew(t *testing.T) {
	db := setupFileSQLiteTestDB(t, "bw_fulfillment")
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-bw-fulfill", BaseURL: "https://mock.local", ApiKey: "k-bf", ApiSecret: "s-bf",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	if err := connSvc.SetStatus(conn.ID, constants.ConnectionStatusActive); err != nil {
		t.Fatalf("activate conn: %v", err)
	}

	staticIPSvc, _, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku10 := seedProductAndSKU(t, db, "bw-10m-sku", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	price10 := decimal.RequireFromString("50.00")
	plans10, err := staticIPSvc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID: conn.ID, LocalProductID: prod.ID, LocalSKUID: sku10.ID, SpecKey: "res_pro_bw:US:LAX:10m",
		RenewPlans: []staticipdomain.RenewPlanInput{{
			ProviderPlanID: "101", Name: "30D-10M", DurationDays: 30, PriceAmount: &price10, Currency: "CNY",
		}},
	})
	if err != nil || len(plans10) != 1 {
		t.Fatalf("SaveRenewPlans 10M: len=%d err=%v", len(plans10), err)
	}

	plan20 := &staticipdomain.RenewPlan{
		ConnectionID:     conn.ID,
		LocalProductID:   prod.ID,
		LocalSKUID:       0,
		SpecKey:          "res_pro_bw:US:LAX:20m",
		ProviderPlanID:   "201",
		Name:             "30D-20M",
		DurationDays:     30,
		UpstreamPrice:    money.FromDecimal(decimal.RequireFromString("10.00")),
		UpstreamCurrency: "USD",
		PriceAmount:      money.FromDecimal(decimal.RequireFromString("90.00")),
		Currency:         "CNY",
		IsActive:         true,
	}
	if err := db.Create(plan20).Error; err != nil {
		t.Fatalf("seed 20M renew plan: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	exp := now.Add(20 * 24 * time.Hour)
	inst := &staticipdomain.Instance{
		UserID: 601, OrderID: 11, OrderNo: "BW-F-1", ProcurementOrderID: 11,
		ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
		LocalProductID: prod.ID, LocalSKUID: sku10.ID, SpecKey: "res_pro_bw:US:LAX:10m",
		ExternalInstanceID: "bw-ext-1", Status: constants.StaticIPStatusActive,
		Mbps: 10, ExpireAt: &exp,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
		t.Fatalf("seed inst: %v", err)
	}

	op := &staticipdomain.Operation{
		UserID: 601, LocalOrderID: 7001, LocalOrderNo: "DJ-BW-7001", ConnectionID: conn.ID,
		ActionType: constants.ProcurementActionChangeBandwidth, Quantity: 1,
		TargetInstanceIDs:   staticipdomain.UintSlice{inst.ID},
		ExternalInstanceIDs: []string{inst.ExternalInstanceID},
		Status:              constants.StaticIPOperationStatusPending,
	}
	if err := db.Create(op).Error; err != nil {
		t.Fatalf("create bw op: %v", err)
	}
	if err := db.Model(&staticipdomain.Instance{}).Where("id = ?", inst.ID).Update("pending_operation_id", op.ID).Error; err != nil {
		t.Fatalf("occupy instance: %v", err)
	}

	completedAt := now.Add(2 * time.Minute)
	cmd := staticipcontract.ApplyBandwidthChangeFulfillmentCommand{
		OperationID:        op.ID,
		LocalOrderID:       op.LocalOrderID,
		ProcurementOrderID: 8801,
		InstanceID:         inst.ID,
		TargetMbps:         20,
		NextSpecKey:        staticipdomain.BuildMigratedSpecKey(inst.SpecKey, 20),
		CompletedAt:        completedAt,
		Receipt: jsonmap.JSON{
			"previous_mbps": 10,
			"target_mbps":   20,
			"next_spec_key": "res_pro_bw:US:LAX:20m",
		},
		FulfillmentPayload: "Bandwidth upgraded 10 -> 20 Mbps",
		FulfillmentDeliveryData: jsonmap.JSON{
			"schema": "static_ip_v1",
			"action": constants.ProcurementActionChangeBandwidth,
			"change_bandwidth_receipt": jsonmap.JSON{
				"previous_mbps": 10,
				"target_mbps":   20,
			},
		},
	}

	applied, err := store.ApplyBandwidthChangeFulfillment(cmd)
	if err != nil {
		t.Fatalf("ApplyBandwidthChangeFulfillment: %v", err)
	}
	if applied.Status != constants.StaticIPOperationStatusCompleted || applied.CompletedAt == nil {
		t.Fatalf("unexpected applied op: %+v", applied)
	}

	replayed, err := store.ApplyBandwidthChangeFulfillment(cmd)
	if err != nil {
		t.Fatalf("ApplyBandwidthChangeFulfillment replay: %v", err)
	}
	if replayed.Status != constants.StaticIPOperationStatusCompleted {
		t.Fatalf("unexpected replayed op status: %q", replayed.Status)
	}

	reloaded, err := store.GetByID(inst.ID)
	if err != nil || reloaded == nil {
		t.Fatalf("reload inst: %v", err)
	}
	if reloaded.Mbps != 20 || reloaded.SpecKey != "res_pro_bw:US:LAX:20m" || reloaded.LocalSKUID != 0 || reloaded.PendingOperationID != 0 {
		t.Fatalf("unexpected inst after fulfillment: mbps=%d spec=%q sku=%d pending=%d",
			reloaded.Mbps, reloaded.SpecKey, reloaded.LocalSKUID, reloaded.PendingOperationID)
	}

	view, err := staticIPSvc.GetUserInstance(601, inst.ID)
	if err != nil {
		t.Fatalf("GetUserInstance: %v", err)
	}
	if len(view.RenewPlans) != 1 || view.RenewPlans[0].ID != plan20.ID || !view.RenewPlans[0].PriceAmount.Decimal.Equal(decimal.RequireFromString("90.00")) {
		t.Fatalf("expected 20M renew plan after upgrade, got %+v", view.RenewPlans)
	}
	if _, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID: 601, InstanceIDs: []uint{inst.ID}, RenewPlanID: plans10[0].ID,
	}); !errors.Is(err, staticipcontract.ErrRenewPlanMismatch) {
		t.Fatalf("expected old 10M plan rejected after upgrade, got %v", err)
	}
	renewView, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID: 601, InstanceIDs: []uint{inst.ID}, RenewPlanID: plan20.ID,
	})
	if err != nil {
		t.Fatalf("CreateRenewOrder with new 20M plan: %v", err)
	}
	if !renewView.TotalAmount.Decimal.Equal(decimal.RequireFromString("90.00")) {
		t.Fatalf("renew total = %s, want 90.00", renewView.TotalAmount.Decimal)
	}

	instLegacy := &staticipdomain.Instance{
		UserID: 601, OrderID: 12, OrderNo: "BW-F-2", ProcurementOrderID: 12,
		ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
		LocalProductID: prod.ID, LocalSKUID: sku10.ID, SpecKey: "staticresidential:NA:US:LAX:1:10",
		ExternalInstanceID: "bw-ext-legacy", Status: constants.StaticIPStatusActive,
		Mbps: 10, ExpireAt: &exp,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{instLegacy}); err != nil {
		t.Fatalf("seed legacy inst: %v", err)
	}
	opLegacy := &staticipdomain.Operation{
		UserID: 601, LocalOrderID: 7002, LocalOrderNo: "DJ-BW-7002", ConnectionID: conn.ID,
		ActionType: constants.ProcurementActionChangeBandwidth, Quantity: 1,
		TargetInstanceIDs:   staticipdomain.UintSlice{instLegacy.ID},
		ExternalInstanceIDs: []string{instLegacy.ExternalInstanceID},
		Status:              constants.StaticIPOperationStatusPending,
	}
	if err := db.Create(opLegacy).Error; err != nil {
		t.Fatalf("create legacy bw op: %v", err)
	}
	if err := db.Model(&staticipdomain.Instance{}).Where("id = ?", instLegacy.ID).Update("pending_operation_id", opLegacy.ID).Error; err != nil {
		t.Fatalf("occupy legacy instance: %v", err)
	}
	if _, err := store.ApplyBandwidthChangeFulfillment(staticipcontract.ApplyBandwidthChangeFulfillmentCommand{
		OperationID: opLegacy.ID, LocalOrderID: opLegacy.LocalOrderID, ProcurementOrderID: 8802,
		InstanceID: instLegacy.ID, TargetMbps: 20, CompletedAt: completedAt,
	}); err != nil {
		t.Fatalf("ApplyBandwidthChangeFulfillment legacy: %v", err)
	}
	reloadedLegacy, _ := store.GetByID(instLegacy.ID)
	if reloadedLegacy.SpecKey != "staticresidential:NA:US:LAX:1:20" || reloadedLegacy.Mbps != 20 || reloadedLegacy.LocalSKUID != 0 || reloadedLegacy.PendingOperationID != 0 {
		t.Fatalf("unexpected legacy inst after fulfillment: %+v", reloadedLegacy)
	}
}

type hookableSyncGateway struct {
	inner   staticipcontract.ProviderGateway
	onGetIP func(extID string) (*upstream.StaticIPItem, error)
}

func (g *hookableSyncGateway) EnsureStaticProxyConnection(connectionID uint) (*staticipcontract.ConnectionSummary, error) {
	return g.inner.EnsureStaticProxyConnection(connectionID)
}
func (g *hookableSyncGateway) ListStaticPackages(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyPackage, error) {
	return g.inner.ListStaticPackages(ctx, connectionID, proxyType)
}
func (g *hookableSyncGateway) ListStaticProducts(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyProduct, error) {
	return g.inner.ListStaticProducts(ctx, connectionID, proxyType)
}
func (g *hookableSyncGateway) ListStaticAreas(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyAreaNode, error) {
	return g.inner.ListStaticAreas(ctx, connectionID, proxyType)
}
func (g *hookableSyncGateway) GetStaticIP(_ context.Context, _ uint, externalInstanceID string) (*upstream.StaticIPItem, error) {
	return g.onGetIP(externalInstanceID)
}
func (g *hookableSyncGateway) RegenerateStaticCredentials(ctx context.Context, connectionID uint, externalInstanceID string) (*upstream.StaticProxyCredentials, error) {
	return g.inner.RegenerateStaticCredentials(ctx, connectionID, externalInstanceID)
}

func TestRemoteSyncBandwidthMigrationAndStaleRollbackGuard(t *testing.T) {
	db := setupFileSQLiteTestDB(t, "sync_bw_guard")
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-sync-bw", BaseURL: "https://mock.local", ApiKey: "k-sb", ApiSecret: "s-sb",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	if err := connSvc.SetStatus(conn.ID, constants.ConnectionStatusActive); err != nil {
		t.Fatalf("activate conn: %v", err)
	}

	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")
	gw := &hookableSyncGateway{inner: staticipprovider.New(connSvc)}
	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  gw,
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
		Operations:       store,
	})

	now := time.Now().UTC().Truncate(time.Second)
	exp := now.Add(20 * 24 * time.Hour)

	t.Run("out_of_band_remote_sync_migrates_spec_key_and_clears_local_sku_id", func(t *testing.T) {
		instV2 := &staticipdomain.Instance{
			UserID: 610, OrderID: 21, OrderNo: "SB-1", ProcurementOrderID: 21,
			ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
			LocalProductID: 1, LocalSKUID: 55, SpecKey: "res_pro_bw:US:LAX:10m",
			ExternalInstanceID: "sb-v2", Status: constants.StaticIPStatusActive,
			Mbps: 10, ExpireAt: &exp,
		}
		instLegacy := &staticipdomain.Instance{
			UserID: 610, OrderID: 22, OrderNo: "SB-2", ProcurementOrderID: 22,
			ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
			LocalProductID: 1, LocalSKUID: 56, SpecKey: "staticresidential:NA:US:LAX:1:10",
			ExternalInstanceID: "sb-legacy", Status: constants.StaticIPStatusActive,
			Mbps: 10, ExpireAt: &exp,
		}
		if err := store.UpsertBatch([]*staticipdomain.Instance{instV2, instLegacy}); err != nil {
			t.Fatalf("seed out-of-band instances: %v", err)
		}

		gw.onGetIP = func(extID string) (*upstream.StaticIPItem, error) {
			return &upstream.StaticIPItem{
				ExternalInstanceID: extID,
				Host:               "synced.example",
				Mbps:               20,
				Status:             constants.StaticIPStatusActive,
				ExpireAt:           &exp,
			}, nil
		}

		v2View, err := svc.SyncUserInstance(context.Background(), 610, instV2.ID)
		if err != nil {
			t.Fatalf("SyncUserInstance v2: %v", err)
		}
		if v2View.Mbps != 20 || v2View.SpecKey != "res_pro_bw:US:LAX:20m" || v2View.LocalSKUID != 0 {
			t.Fatalf("unexpected v2 synced view: mbps=%d spec=%q sku=%d", v2View.Mbps, v2View.SpecKey, v2View.LocalSKUID)
		}
		reloadedV2, _ := store.GetByID(instV2.ID)
		if reloadedV2.Mbps != 20 || reloadedV2.SpecKey != "res_pro_bw:US:LAX:20m" || reloadedV2.LocalSKUID != 0 {
			t.Fatalf("unexpected v2 DB after sync: mbps=%d spec=%q sku=%d", reloadedV2.Mbps, reloadedV2.SpecKey, reloadedV2.LocalSKUID)
		}

		legacyView, err := svc.SyncUserInstance(context.Background(), 610, instLegacy.ID)
		if err != nil {
			t.Fatalf("SyncUserInstance legacy: %v", err)
		}
		if legacyView.Mbps != 20 || legacyView.SpecKey != "staticresidential:NA:US:LAX:1:20" || legacyView.LocalSKUID != 0 {
			t.Fatalf("unexpected legacy synced view: mbps=%d spec=%q sku=%d", legacyView.Mbps, legacyView.SpecKey, legacyView.LocalSKUID)
		}
	})

	t.Run("stale_sync_returning_old_mbps_does_not_rollback_completed_upgrade", func(t *testing.T) {
		inst := &staticipdomain.Instance{
			UserID: 611, OrderID: 23, OrderNo: "SB-3", ProcurementOrderID: 23,
			ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
			LocalProductID: 1, LocalSKUID: 57, SpecKey: "res_pro_bw:US:LAX:10m",
			ExternalInstanceID: "sb-stale-same", Status: constants.StaticIPStatusActive,
			Host: "old-host.example", Mbps: 10, ExpireAt: &exp,
		}
		if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
			t.Fatalf("seed inst: %v", err)
		}
		op := &staticipdomain.Operation{
			UserID: 611, LocalOrderID: 7101, LocalOrderNo: "DJ-STALE-1", ConnectionID: conn.ID,
			ActionType: constants.ProcurementActionChangeBandwidth, Quantity: 1,
			TargetInstanceIDs:   staticipdomain.UintSlice{inst.ID},
			ExternalInstanceIDs: []string{inst.ExternalInstanceID},
			Status:              constants.StaticIPOperationStatusPending,
		}
		if err := db.Create(op).Error; err != nil {
			t.Fatalf("create op: %v", err)
		}
		db.Model(&staticipdomain.Instance{}).Where("id = ?", inst.ID).Update("pending_operation_id", op.ID)

		gw.onGetIP = func(extID string) (*upstream.StaticIPItem, error) {
			if _, fErr := store.ApplyBandwidthChangeFulfillment(staticipcontract.ApplyBandwidthChangeFulfillmentCommand{
				OperationID: op.ID, LocalOrderID: op.LocalOrderID, ProcurementOrderID: 9101,
				InstanceID: inst.ID, TargetMbps: 20, NextSpecKey: "res_pro_bw:US:LAX:20m", CompletedAt: now,
			}); fErr != nil {
				return nil, fErr
			}
			return &upstream.StaticIPItem{
				ExternalInstanceID: extID,
				Host:               "fresh-host.example",
				Mbps:               10,
				Status:             constants.StaticIPStatusActive,
				ExpireAt:           &exp,
			}, nil
		}

		synced, err := svc.SyncUserInstance(context.Background(), 611, inst.ID)
		if err != nil {
			t.Fatalf("SyncUserInstance stale same: %v", err)
		}
		if synced.Host != "fresh-host.example" {
			t.Fatalf("non-bandwidth column Host = %q, want fresh-host.example", synced.Host)
		}
		if synced.Mbps != 20 || synced.SpecKey != "res_pro_bw:US:LAX:20m" || synced.LocalSKUID != 0 {
			t.Fatalf("stale sync view rolled back upgrade: mbps=%d spec=%q sku=%d", synced.Mbps, synced.SpecKey, synced.LocalSKUID)
		}
		reloaded, _ := store.GetByID(inst.ID)
		if reloaded.Mbps != 20 || reloaded.SpecKey != "res_pro_bw:US:LAX:20m" || reloaded.LocalSKUID != 0 {
			t.Fatalf("stale sync DB rolled back upgrade: mbps=%d spec=%q sku=%d", reloaded.Mbps, reloaded.SpecKey, reloaded.LocalSKUID)
		}
	})

	t.Run("stale_sync_returning_different_intermediate_mbps_loses_conditional_cas", func(t *testing.T) {
		inst := &staticipdomain.Instance{
			UserID: 612, OrderID: 24, OrderNo: "SB-4", ProcurementOrderID: 24,
			ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
			LocalProductID: 1, LocalSKUID: 58, SpecKey: "res_pro_bw:US:LAX:10m",
			ExternalInstanceID: "sb-stale-diff", Status: constants.StaticIPStatusActive,
			Mbps: 10, ExpireAt: &exp,
		}
		if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
			t.Fatalf("seed inst: %v", err)
		}
		op := &staticipdomain.Operation{
			UserID: 612, LocalOrderID: 7102, LocalOrderNo: "DJ-STALE-2", ConnectionID: conn.ID,
			ActionType: constants.ProcurementActionChangeBandwidth, Quantity: 1,
			TargetInstanceIDs:   staticipdomain.UintSlice{inst.ID},
			ExternalInstanceIDs: []string{inst.ExternalInstanceID},
			Status:              constants.StaticIPOperationStatusPending,
		}
		if err := db.Create(op).Error; err != nil {
			t.Fatalf("create op: %v", err)
		}
		db.Model(&staticipdomain.Instance{}).Where("id = ?", inst.ID).Update("pending_operation_id", op.ID)

		gw.onGetIP = func(extID string) (*upstream.StaticIPItem, error) {
			if _, fErr := store.ApplyBandwidthChangeFulfillment(staticipcontract.ApplyBandwidthChangeFulfillmentCommand{
				OperationID: op.ID, LocalOrderID: op.LocalOrderID, ProcurementOrderID: 9102,
				InstanceID: inst.ID, TargetMbps: 20, NextSpecKey: "res_pro_bw:US:LAX:20m", CompletedAt: now,
			}); fErr != nil {
				return nil, fErr
			}
			return &upstream.StaticIPItem{
				ExternalInstanceID: extID,
				Mbps:               15,
				Status:             constants.StaticIPStatusActive,
				ExpireAt:           &exp,
			}, nil
		}

		synced, err := svc.SyncUserInstance(context.Background(), 612, inst.ID)
		if err != nil {
			t.Fatalf("SyncUserInstance stale diff: %v", err)
		}
		if synced.Mbps != 20 || synced.SpecKey != "res_pro_bw:US:LAX:20m" || synced.LocalSKUID != 0 {
			t.Fatalf("stale diff sync view rolled back upgrade: mbps=%d spec=%q sku=%d", synced.Mbps, synced.SpecKey, synced.LocalSKUID)
		}
		reloaded, _ := store.GetByID(inst.ID)
		if reloaded.Mbps != 20 || reloaded.SpecKey != "res_pro_bw:US:LAX:20m" || reloaded.LocalSKUID != 0 {
			t.Fatalf("stale diff sync DB rolled back upgrade: mbps=%d spec=%q sku=%d", reloaded.Mbps, reloaded.SpecKey, reloaded.LocalSKUID)
		}
	})
}

func TestConcurrentOrderCreationRowLevelCASMutex(t *testing.T) {
	db := setupFileSQLiteTestDB(t, "cas_mutex")
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-cas", BaseURL: "https://mock.local", ApiKey: "k-cas", ApiSecret: "s-cas",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	if err := connSvc.SetStatus(conn.ID, constants.ConnectionStatusActive); err != nil {
		t.Fatalf("activate conn: %v", err)
	}

	staticIPSvc, _, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "cas-sku", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)
	p30 := decimal.RequireFromString("35.00")
	plans, err := staticIPSvc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID: conn.ID, LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "res_pro_bw:US:LAX:10m",
		RenewPlans: []staticipdomain.RenewPlanInput{{
			ProviderPlanID: "301", Name: "30D", DurationDays: 30, PriceAmount: &p30, Currency: "CNY",
		}},
	})
	if err != nil || len(plans) != 1 {
		t.Fatalf("SaveRenewPlans: len=%d err=%v", len(plans), err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	exp := now.Add(20 * 24 * time.Hour)
	inst := &staticipdomain.Instance{
		UserID: 700, OrderID: 31, OrderNo: "CAS-1", ProcurementOrderID: 31,
		ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
		LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "res_pro_bw:US:LAX:10m",
		ExternalInstanceID: "cas-ext-1", Status: constants.StaticIPStatusActive,
		Mbps: 10, ExpireAt: &exp,
	}
	instFree := &staticipdomain.Instance{
		UserID: 700, OrderID: 32, OrderNo: "CAS-2", ProcurementOrderID: 32,
		ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
		LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "res_pro_bw:US:LAX:10m",
		ExternalInstanceID: "cas-ext-2", Status: constants.StaticIPStatusActive,
		Mbps: 10, ExpireAt: &exp,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst, instFree}); err != nil {
		t.Fatalf("seed cas instances: %v", err)
	}

	const workers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	var successCount atomic.Int64
	var pendingCount atomic.Int64
	var otherErrors []error
	var winnerOpID atomic.Uint64
	var mu sync.Mutex

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			view, callErr := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
				UserID:      700,
				InstanceIDs: []uint{inst.ID},
				RenewPlanID: plans[0].ID,
			})
			if callErr == nil {
				successCount.Add(1)
				winnerOpID.Store(uint64(view.OperationID))
				return
			}
			if errors.Is(callErr, staticipcontract.ErrInstanceOperationPending) {
				pendingCount.Add(1)
				return
			}
			mu.Lock()
			otherErrors = append(otherErrors, callErr)
			mu.Unlock()
		}()
	}
	close(start)
	wg.Wait()

	if len(otherErrors) > 0 {
		t.Fatalf("unexpected non-CAS errors: %v", otherErrors)
	}
	if successCount.Load() != 1 || pendingCount.Load() != workers-1 {
		t.Fatalf("concurrency result: success=%d pending=%d, want 1 and %d", successCount.Load(), pendingCount.Load(), workers-1)
	}

	var orderCount, itemCount, opCount int64
	db.Model(&orderdomain.Order{}).Count(&orderCount)
	db.Model(&orderdomain.OrderItem{}).Count(&itemCount)
	db.Model(&staticipdomain.Operation{}).Count(&opCount)
	if orderCount != 1 || itemCount != 1 || opCount != 1 {
		t.Fatalf("expected strictly 1 row each after rollback, got orders=%d items=%d ops=%d", orderCount, itemCount, opCount)
	}
	reloadedInst, _ := store.GetByID(inst.ID)
	if reloadedInst.PendingOperationID == 0 || uint64(reloadedInst.PendingOperationID) != winnerOpID.Load() {
		t.Fatalf("inst.PendingOperationID = %d, want winner %d", reloadedInst.PendingOperationID, winnerOpID.Load())
	}

	if _, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      700,
		InstanceIDs: []uint{instFree.ID, inst.ID},
		RenewPlanID: plans[0].ID,
	}); !errors.Is(err, staticipcontract.ErrInstanceOperationPending) {
		t.Fatalf("batch conflict: got %v, want ErrInstanceOperationPending", err)
	}
	reloadedFree, _ := store.GetByID(instFree.ID)
	if reloadedFree.PendingOperationID != 0 {
		t.Fatalf("partial batch claim leaked on instFree: pending_operation_id=%d, want 0", reloadedFree.PendingOperationID)
	}
	db.Model(&orderdomain.Order{}).Count(&orderCount)
	db.Model(&staticipdomain.Operation{}).Count(&opCount)
	if orderCount != 1 || opCount != 1 {
		t.Fatalf("failed batch leaked rows: orders=%d ops=%d, want 1 and 1", orderCount, opCount)
	}
}

func TestChangeBandwidthHTTPQuoteOrderFulfillmentAndLatency(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())

	var (
		buyCalls atomic.Int32
		bwCalls  atomic.Int32
		bwReq    map[string]any
		bwReqMu  sync.Mutex
	)
	expireAt := time.Now().UTC().Add(15 * 24 * time.Hour).Truncate(time.Second)
	mockIPDeep := newMockIPDeepServer(t, "k-c6b", "s-c6b", func(path string, bizPlain string) (bool, string, string, any) {
		switch path {
		case "/openApi/V2/PayOrder/MoneyBuyStaticIp":
			buyCalls.Add(1)
			return false, "40007", "must not call MoneyBuyStaticIp for bandwidth change", nil
		case "/openApi/V2/PayOrder/MoneyChangeBandWidth":
			bwCalls.Add(1)
			var parsed map[string]any
			_ = json.Unmarshal([]byte(bizPlain), &parsed)
			bwReqMu.Lock()
			bwReq = parsed
			bwReqMu.Unlock()
			return true, "0", "Success", map[string]any{
				"OrderNo":    "IPD-BW-90010",
				"ReqOrderNo": parsed["ReqOrderNo"],
				"Status":     0,
			}
		case "/openApi/V2/PayOrder/info":
			return true, "0", "Success", map[string]any{
				"OrderNo":      "IPD-BW-90010",
				"OrderPrice":   "2.00",
				"SuccessCount": 1,
				"OrderStatus":  1,
				"IpInfos": []map[string]any{
					{
						"InstanceId":  90010,
						"Host":        "lax-90010.proxy.example",
						"Ip":          "198.51.100.90",
						"Port":        1080,
						"UserName":    "bwuser",
						"Password":    "bwpass",
						"Protocol":    "socks5",
						"Status":      1,
						"NativeType":  1,
						"Mbps":        20,
						"ExpireTime":  expireAt.Format("2006-01-02 15:04:05"),
						"AreaCode":    "NA",
						"CountryCode": "US",
						"CountryName": "United States",
						"CityCode":    "LAX",
						"CityName":    "Los Angeles",
					},
				},
			}
		default:
			return false, "60001", "not found", nil
		}
	})
	defer mockIPDeep.Close()

	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:               "ipdeep-c6b",
		BaseURL:            mockIPDeep.URL,
		ApiKey:             "k-c6b",
		ApiSecret:          "s-c6b",
		Protocol:           constants.ConnectionProtocolIPDeep,
		ExchangeRate:       7.0,
		PriceMarkupPercent: 20,
		AllowNewPurchase:   &trueVal,
		AllowRenew:         &trueVal,
		ExtraConfig: jsonmap.JSON{
			"static_ip_pricing": map[string]any{
				"base_bandwidth_mbps":           10,
				"bandwidth_step_mbps":           5,
				"bandwidth_step_upstream_price": 2.0,
			},
		},
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	if err := connSvc.SetStatus(conn.ID, constants.ConnectionStatusActive); err != nil {
		t.Fatalf("activate conn: %v", err)
	}

	staticIPSvc, procSvc, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku10 := seedProductAndSKU(t, db, "c6b-10m-sku", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)

	p10 := decimal.RequireFromString("40.00")
	p20 := decimal.RequireFromString("75.00")
	if _, err := staticIPSvc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID:   conn.ID,
		LocalProductID: prod.ID,
		LocalSKUID:     sku10.ID,
		SpecKey:        "res_pro_bw:US:LAX:10m",
		RenewPlans:     []staticipdomain.RenewPlanInput{{ProviderPlanID: "30", Name: "30天(10M)", DurationDays: 30, PriceAmount: &p10, Currency: "CNY"}},
	}); err != nil {
		t.Fatalf("save 10m plan: %v", err)
	}
	if err := db.Create(&staticipdomain.RenewPlan{
		ConnectionID:     conn.ID,
		LocalProductID:   prod.ID,
		LocalSKUID:       0,
		SpecKey:          "res_pro_bw:US:LAX:20m",
		ProviderPlanID:   "30",
		Name:             "30天(20M)",
		DurationDays:     30,
		UpstreamPrice:    money.FromDecimal(decimal.RequireFromString("9.00")),
		UpstreamCurrency: "USD",
		PriceAmount:      money.FromDecimal(p20),
		Currency:         "CNY",
		IsActive:         true,
	}).Error; err != nil {
		t.Fatalf("seed 20m renew plan: %v", err)
	}

	const userID uint = 8801
	inst := &staticipdomain.Instance{
		UserID:             userID,
		OrderID:            501,
		OrderNo:            "INIT-C6B-1",
		ProcurementOrderID: 501,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku10.ID,
		SpecKey:            "res_pro_bw:US:LAX:10m",
		ExternalInstanceID: "90010",
		Host:               "lax-90010.proxy.example",
		ExitIP:             "198.51.100.90",
		Port:               "1080",
		Username:           "bwuser",
		Password:           "bwpass",
		Protocol:           "socks5",
		CountryCode:        "US",
		CountryName:        "United States",
		CityCode:           "LAX",
		CityName:           "Los Angeles",
		Status:             constants.StaticIPStatusActive,
		Mbps:               10,
		ExpireAt:           &expireAt,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
		t.Fatalf("seed instance: %v", err)
	}

	router := gin.New()
	userGroup := router.Group("/api/v1", func(c *gin.Context) {
		if raw := c.GetHeader("X-Test-User"); raw != "" {
			if uid, parseErr := strconv.ParseUint(raw, 10, 64); parseErr == nil {
				c.Set("user_id", uint(uid))
			}
		}
		c.Next()
	})
	staticiphttp.RegisterUserRoutes(userGroup, staticiphttp.NewUserHandler(staticIPSvc))

	doJSON := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-User", strconv.FormatUint(uint64(userID), 10))
		req.RemoteAddr = "198.51.100.99:45678"
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		return w
	}

	listW := doJSON(http.MethodGet, "/api/v1/static-ips", nil)
	if listW.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/static-ips status=%d body=%s", listW.Code, listW.Body.String())
	}
	var listEnv struct {
		StatusCode int                               `json:"status_code"`
		Data       []staticipdomain.UserInstanceView `json:"data"`
	}
	if err := json.Unmarshal(listW.Body.Bytes(), &listEnv); err != nil || listEnv.StatusCode != 0 || len(listEnv.Data) != 1 {
		t.Fatalf("unexpected list response: %s", listW.Body.String())
	}
	if !listEnv.Data[0].CanChangeBandwidth || listEnv.Data[0].BandwidthStepMbps != 5 || len(listEnv.Data[0].BandwidthOptions) != 1 || listEnv.Data[0].BandwidthOptions[0] != 20 {
		t.Fatalf("expected can_change_bandwidth=true step=5 options=[20], got %+v", listEnv.Data[0])
	}

	quotePath := fmt.Sprintf("/api/v1/static-ips/%d/change-bandwidth-quote", inst.ID)
	var quoteResp staticipdomain.BandwidthChangeQuoteView
	var quoteDurations []time.Duration
	for i := 0; i < 5; i++ {
		start := time.Now()
		w := doJSON(http.MethodPost, quotePath, map[string]any{"target_mbps": 20})
		elapsed := time.Since(start)
		quoteDurations = append(quoteDurations, elapsed)
		if w.Code != http.StatusOK {
			t.Fatalf("quote run %d status=%d body=%s", i, w.Code, w.Body.String())
		}
		var env struct {
			StatusCode int                                     `json:"status_code"`
			Data       staticipdomain.BandwidthChangeQuoteView `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil || env.StatusCode != 0 {
			t.Fatalf("quote run %d parse failed: %s", i, w.Body.String())
		}
		quoteResp = env.Data
	}
	if buyCalls.Load() != 0 || bwCalls.Load() != 0 {
		t.Fatalf("quote must not call upstream HTTP, got buy=%d bw=%d", buyCalls.Load(), bwCalls.Load())
	}
	if quoteResp.CurrentMbps != 10 || quoteResp.TargetMbps != 20 || quoteResp.NextSpecKey != "res_pro_bw:US:LAX:20m" || !quoteResp.PriceAmount.Decimal.GreaterThan(decimal.Zero) {
		t.Fatalf("unexpected quote response: %+v", quoteResp)
	}
	sort.Slice(quoteDurations, func(i, j int) bool { return quoteDurations[i] < quoteDurations[j] })
	medianQuote := quoteDurations[len(quoteDurations)/2]
	if medianQuote >= 20*time.Millisecond {
		t.Fatalf("quote HTTP median latency %v exceeded 20ms budget (runs=%v)", medianQuote, quoteDurations)
	}
	t.Logf("change-bandwidth-quote HTTP 5 runs: median=%v min=%v max=%v", medianQuote, quoteDurations[0], quoteDurations[len(quoteDurations)-1])

	orderPath := fmt.Sprintf("/api/v1/static-ips/%d/change-bandwidth-orders", inst.ID)
	createW := doJSON(http.MethodPost, orderPath, map[string]any{"target_mbps": 20})
	if createW.Code != http.StatusOK {
		t.Fatalf("POST change-bandwidth-orders status=%d body=%s", createW.Code, createW.Body.String())
	}
	var orderEnv struct {
		StatusCode int                                       `json:"status_code"`
		Data       staticipcontract.BandwidthChangeOrderView `json:"data"`
	}
	if err := json.Unmarshal(createW.Body.Bytes(), &orderEnv); err != nil || orderEnv.StatusCode != 0 || orderEnv.Data.OrderID == 0 || orderEnv.Data.OperationID == 0 {
		t.Fatalf("unexpected create bandwidth order response: %s", createW.Body.String())
	}

	dupW := doJSON(http.MethodPost, orderPath, map[string]any{"target_mbps": 20})
	var dupEnv struct {
		StatusCode int `json:"status_code"`
	}
	if err := json.Unmarshal(dupW.Body.Bytes(), &dupEnv); err != nil || dupEnv.StatusCode == 0 {
		t.Fatalf("expected CAS rejection on second order, got %s", dupW.Body.String())
	}

	var op staticipdomain.Operation
	if err := db.First(&op, orderEnv.Data.OperationID).Error; err != nil {
		t.Fatalf("load op: %v", err)
	}
	if op.ActionType != constants.ProcurementActionChangeBandwidth {
		t.Fatalf("op.ActionType = %q, want %q", op.ActionType, constants.ProcurementActionChangeBandwidth)
	}

	paidAt := time.Now().UTC()
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", orderEnv.Data.OrderID).Updates(map[string]any{
		"status":  constants.OrderStatusPaid,
		"paid_at": &paidAt,
	}).Error; err != nil {
		t.Fatalf("mark order paid: %v", err)
	}
	if err := procSvc.CreateForOrder(orderEnv.Data.OrderID); err != nil {
		t.Fatalf("CreateForOrder: %v", err)
	}
	var procOrder procurementdomain.Order
	if err := db.Where("local_order_id = ?", orderEnv.Data.OrderID).First(&procOrder).Error; err != nil {
		t.Fatalf("load procurement order: %v", err)
	}
	if procOrder.ActionType != constants.ProcurementActionChangeBandwidth {
		t.Fatalf("procOrder.ActionType = %q, want %q", procOrder.ActionType, constants.ProcurementActionChangeBandwidth)
	}
	if err := procSvc.SubmitToUpstream(procOrder.ID); err != nil {
		t.Fatalf("SubmitToUpstream: %v", err)
	}
	if buyCalls.Load() != 0 || bwCalls.Load() != 1 {
		t.Fatalf("expected buyCalls=0 bwCalls=1, got buy=%d bw=%d", buyCalls.Load(), bwCalls.Load())
	}
	bwReqMu.Lock()
	gotBWReq := bwReq
	bwReqMu.Unlock()
	if items, _ := gotBWReq["ChangeBandWidthPriceList"].([]any); len(items) != 1 {
		t.Fatalf("expected ChangeBandWidthPriceList with 1 item, got %+v", gotBWReq)
	}
	if err := procSvc.PollUpstreamStatus(procOrder.ID); err != nil {
		t.Fatalf("PollUpstreamStatus: %v", err)
	}

	reloadedInst, err := store.GetByID(inst.ID)
	if err != nil || reloadedInst == nil {
		t.Fatalf("reload inst: %v", err)
	}
	if reloadedInst.Mbps != 20 || reloadedInst.SpecKey != "res_pro_bw:US:LAX:20m" || reloadedInst.LocalSKUID != 0 || reloadedInst.PendingOperationID != 0 {
		t.Fatalf("expected migrated 20m instance with cleared lock, got %+v", reloadedInst)
	}
	db.First(&op, op.ID)
	if op.Status != constants.StaticIPOperationStatusCompleted {
		t.Fatalf("expected op completed, got %q", op.Status)
	}

	var ful fulfillmentdomain.Fulfillment
	if err := db.Where("order_id = ?", orderEnv.Data.OrderID).First(&ful).Error; err != nil {
		t.Fatalf("load fulfillment: %v", err)
	}
	if ful.LogisticsJSON["action"] != constants.ProcurementActionChangeBandwidth {
		t.Fatalf("expected fulfillment action=change_bandwidth, got %+v", ful.LogisticsJSON)
	}
	receipt, _ := ful.LogisticsJSON["change_bandwidth_receipt"].(map[string]any)
	if receipt == nil || receipt["previous_mbps"] != float64(10) || receipt["target_mbps"] != float64(20) {
		t.Fatalf("unexpected change_bandwidth_receipt: %+v", ful.LogisticsJSON["change_bandwidth_receipt"])
	}

	userView, err := staticIPSvc.GetUserInstance(userID, inst.ID)
	if err != nil {
		t.Fatalf("GetUserInstance after upgrade: %v", err)
	}
	if len(userView.RenewPlans) != 1 || !userView.RenewPlans[0].PriceAmount.Decimal.Equal(p20) {
		t.Fatalf("expected 20M renew plan (75.00) after upgrade, got %+v", userView.RenewPlans)
	}
}

func TestResolveForOrderChangeBandwidthAlreadySatisfied(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-r4-bw", BaseURL: "https://mock.local", ApiKey: "k-r4-bw", ApiSecret: "s-r4-bw",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.0, PriceMarkupPercent: 20,
		AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
		ExtraConfig: jsonmap.JSON{
			"static_ip_pricing": map[string]any{
				"base_bandwidth_mbps":           10,
				"bandwidth_step_mbps":           5,
				"bandwidth_step_upstream_price": 2.0,
			},
		},
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	_ = connSvc.SetStatus(conn.ID, constants.ConnectionStatusActive)

	staticIPSvc, _, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "r4-bw-sku", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)
	if err := db.Create(&staticipdomain.RenewPlan{
		ConnectionID: conn.ID, LocalProductID: prod.ID, LocalSKUID: 0,
		SpecKey: "res_r4:US:LAX:20m", ProviderPlanID: "30", Name: "30D-20M",
		DurationDays: 30, PriceAmount: money.FromDecimal(decimal.RequireFromString("75.00")), Currency: "CNY", IsActive: true,
	}).Error; err != nil {
		t.Fatalf("seed 20m plan: %v", err)
	}

	exp := time.Now().UTC().Add(15 * 24 * time.Hour)
	inst := &staticipdomain.Instance{
		UserID: 7701, OrderID: 1, OrderNo: "INIT-R4-BW", ProcurementOrderID: 1,
		ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
		LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "res_r4:US:LAX:10m",
		ExternalInstanceID: "90020", Status: constants.StaticIPStatusActive, Mbps: 10, ExpireAt: &exp,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
		t.Fatalf("seed inst: %v", err)
	}

	created, err := staticIPSvc.CreateBandwidthChangeOrder(context.Background(), staticipcontract.CreateBandwidthChangeOrderInput{
		UserID:     7701,
		InstanceID: inst.ID,
		TargetMbps: 20,
	})
	if err != nil {
		t.Fatalf("CreateBandwidthChangeOrder: %v", err)
	}

	if err := db.Model(&staticipdomain.Instance{}).Where("id = ?", inst.ID).Update("mbps", 20).Error; err != nil {
		t.Fatalf("bump mbps: %v", err)
	}

	spec, resolved, err := staticIPSvc.ResolveForOrder(created.OrderID)
	if err != nil || !resolved || spec == nil {
		t.Fatalf("ResolveForOrder: resolved=%v err=%v", resolved, err)
	}
	if spec.ActionType != constants.ProcurementActionChangeBandwidth {
		t.Fatalf("spec.ActionType = %q, want %q", spec.ActionType, constants.ProcurementActionChangeBandwidth)
	}
	if satisfied, _ := spec.TargetSpec["already_satisfied"].(bool); !satisfied {
		t.Fatalf("expected already_satisfied=true in targetSpec, got %+v", spec.TargetSpec)
	}
}

func TestApplyFulfillmentRejectsFailedAndCanceledOperations(t *testing.T) {
	db := setupP4TestDB(t)
	store := staticipgormstore.New(db)
	now := time.Now().UTC().Truncate(time.Second)
	oldExpire := now.Add(48 * time.Hour)
	newExpire := now.Add(32 * 24 * time.Hour)

	for _, opStatus := range []string{constants.StaticIPOperationStatusFailed, constants.StaticIPOperationStatusCanceled} {
		t.Run("renew_"+opStatus, func(t *testing.T) {
			inst := &staticipdomain.Instance{
				UserID: 7801, OrderID: 1, OrderNo: "INIT-R-" + opStatus, ProcurementOrderID: 1,
				ConnectionID: 1, ProviderProtocol: constants.ConnectionProtocolIPDeep,
				LocalProductID: 1, LocalSKUID: 1, SpecKey: "term:US:LAX:10m",
				ExternalInstanceID: "term-r-" + opStatus, Status: constants.StaticIPStatusExpiringSoon,
				Mbps: 10, ExpireAt: &oldExpire,
			}
			if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
				t.Fatalf("seed inst: %v", err)
			}
			ord := &orderdomain.Order{
				OrderNo: "DJ-TERM-R-" + opStatus, UserID: 7801, Status: constants.OrderStatusPaid, Currency: "CNY",
			}
			if err := db.Create(ord).Error; err != nil {
				t.Fatalf("create order: %v", err)
			}
			op := &staticipdomain.Operation{
				UserID: 7801, LocalOrderID: ord.ID, LocalOrderNo: ord.OrderNo, ConnectionID: 1,
				ActionType: constants.ProcurementActionRenew, DurationDays: 30, Quantity: 1,
				TargetInstanceIDs: staticipdomain.UintSlice{inst.ID}, ExternalInstanceIDs: []string{inst.ExternalInstanceID},
				Status: opStatus,
			}
			if err := db.Create(op).Error; err != nil {
				t.Fatalf("create op: %v", err)
			}

			_, err := store.ApplyRenewFulfillment(staticipcontract.ApplyRenewFulfillmentCommand{
				OperationID: op.ID, LocalOrderID: ord.ID, ProcurementOrderID: 501,
				CompletedAt: now,
				Updates:     []staticipcontract.RenewInstanceUpdate{{InstanceID: inst.ID, ExpireAt: newExpire}},
			})
			if err == nil {
				t.Fatalf("expected ApplyRenewFulfillment to reject %s operation", opStatus)
			}

			reloadedOp, _ := store.GetByOrderID(ord.ID)
			if reloadedOp.Status != opStatus {
				t.Fatalf("expected op.Status to stay %q, got %q", opStatus, reloadedOp.Status)
			}
			reloadedInst, _ := store.GetByID(inst.ID)
			if reloadedInst.ExpireAt == nil || !reloadedInst.ExpireAt.UTC().Equal(oldExpire) || reloadedInst.Status != constants.StaticIPStatusExpiringSoon {
				t.Fatalf("expected inst not mutated, got expire=%v status=%q", reloadedInst.ExpireAt, reloadedInst.Status)
			}
		})

		t.Run("change_bandwidth_"+opStatus, func(t *testing.T) {
			inst := &staticipdomain.Instance{
				UserID: 7802, OrderID: 2, OrderNo: "INIT-BW-" + opStatus, ProcurementOrderID: 2,
				ConnectionID: 1, ProviderProtocol: constants.ConnectionProtocolIPDeep,
				LocalProductID: 1, LocalSKUID: 1, SpecKey: "term:US:LAX:10m",
				ExternalInstanceID: "term-bw-" + opStatus, Status: constants.StaticIPStatusActive,
				Mbps: 10, ExpireAt: &oldExpire,
			}
			if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
				t.Fatalf("seed inst: %v", err)
			}
			ord := &orderdomain.Order{
				OrderNo: "DJ-TERM-BW-" + opStatus, UserID: 7802, Status: constants.OrderStatusPaid, Currency: "CNY",
			}
			if err := db.Create(ord).Error; err != nil {
				t.Fatalf("create order: %v", err)
			}
			op := &staticipdomain.Operation{
				UserID: 7802, LocalOrderID: ord.ID, LocalOrderNo: ord.OrderNo, ConnectionID: 1,
				ActionType: constants.ProcurementActionChangeBandwidth, Quantity: 1,
				TargetInstanceIDs: staticipdomain.UintSlice{inst.ID}, ExternalInstanceIDs: []string{inst.ExternalInstanceID},
				Status: opStatus,
			}
			if err := db.Create(op).Error; err != nil {
				t.Fatalf("create op: %v", err)
			}

			_, err := store.ApplyBandwidthChangeFulfillment(staticipcontract.ApplyBandwidthChangeFulfillmentCommand{
				OperationID: op.ID, LocalOrderID: ord.ID, ProcurementOrderID: 502,
				InstanceID: inst.ID, TargetMbps: 20, NextSpecKey: "term:US:LAX:20m", CompletedAt: now,
			})
			if err == nil {
				t.Fatalf("expected ApplyBandwidthChangeFulfillment to reject %s operation", opStatus)
			}

			reloadedOp, _ := store.GetByOrderID(ord.ID)
			if reloadedOp.Status != opStatus {
				t.Fatalf("expected op.Status to stay %q, got %q", opStatus, reloadedOp.Status)
			}
			reloadedInst, _ := store.GetByID(inst.ID)
			if reloadedInst.Mbps != 10 || reloadedInst.SpecKey != "term:US:LAX:10m" {
				t.Fatalf("expected inst not mutated, got mbps=%d spec=%q", reloadedInst.Mbps, reloadedInst.SpecKey)
			}
		})
	}
}

func TestQuoteAndCreateBandwidthChangeOrderUseSiteCurrency(t *testing.T) {
	db := setupP4TestDB(t)
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-curr", BaseURL: "https://mock.local", ApiKey: "k-curr", ApiSecret: "s-curr",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.0, PriceMarkupPercent: 20,
		AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
		ExtraConfig: jsonmap.JSON{
			"static_ip_pricing": map[string]any{
				"base_bandwidth_mbps":           10,
				"bandwidth_step_mbps":           5,
				"bandwidth_step_upstream_price": 2.0,
			},
		},
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	_ = connSvc.SetStatus(conn.ID, constants.ConnectionStatusActive)

	staticIPSvc, _, store := buildFullP4Services(t, db, connSvc, nil, nil, nil, 0)
	prod, sku := seedProductAndSKU(t, db, "curr-bw-sku", constants.ProductPurchaseMember, constants.FulfillmentTypeUpstream)
	if err := db.Create(&staticipdomain.RenewPlan{
		ConnectionID: conn.ID, LocalProductID: prod.ID, LocalSKUID: 0,
		SpecKey: "curr:US:LAX:20m", ProviderPlanID: "30", Name: "30D-20M",
		DurationDays: 30, PriceAmount: money.FromDecimal(decimal.RequireFromString("12.00")),
		Currency: "USD", UpstreamCurrency: "USD", IsActive: true,
	}).Error; err != nil {
		t.Fatalf("seed 20m plan with USD currency: %v", err)
	}

	exp := time.Now().UTC().Add(15 * 24 * time.Hour)
	inst := &staticipdomain.Instance{
		UserID: 7810, OrderID: 1, OrderNo: "INIT-CURR-BW", ProcurementOrderID: 1,
		ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
		LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "curr:US:LAX:10m",
		ExternalInstanceID: "90120", Status: constants.StaticIPStatusActive, Mbps: 10, ExpireAt: &exp,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
		t.Fatalf("seed inst: %v", err)
	}

	quote, err := staticIPSvc.QuoteBandwidthChange(7810, inst.ID, 20)
	if err != nil {
		t.Fatalf("QuoteBandwidthChange: %v", err)
	}
	if quote.Currency != "CNY" {
		t.Fatalf("expected quote.Currency=CNY (site currency), got %q (upstream=%q)", quote.Currency, quote.UpstreamCurrency)
	}

	created, err := staticIPSvc.CreateBandwidthChangeOrder(context.Background(), staticipcontract.CreateBandwidthChangeOrderInput{
		UserID: 7810, InstanceID: inst.ID, TargetMbps: 20,
	})
	if err != nil {
		t.Fatalf("CreateBandwidthChangeOrder: %v", err)
	}
	if created.Currency != "CNY" {
		t.Fatalf("expected order view Currency=CNY, got %q", created.Currency)
	}
	var ord orderdomain.Order
	if err := db.First(&ord, created.OrderID).Error; err != nil {
		t.Fatalf("load order: %v", err)
	}
	if ord.Currency != "CNY" {
		t.Fatalf("expected persisted order Currency=CNY, got %q", ord.Currency)
	}
}

func TestSyncInstanceDoesNotOverwriteConcurrentlyRenewedExpireAt(t *testing.T) {
	db := setupFileSQLiteTestDB(t, "sync_expire_guard")
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret-key", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-sync-race", BaseURL: "https://mock.local", ApiKey: "k-sr", ApiSecret: "s-sr",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	_ = connSvc.SetStatus(conn.ID, constants.ConnectionStatusActive)

	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key")
	gw := &hookableSyncGateway{inner: staticipprovider.New(connSvc)}
	staticIPSvc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  gw,
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
		Operations:       store,
	})

	now := time.Now().UTC().Truncate(time.Second)
	oldExpire := now.Add(2 * time.Hour)
	oldCutoff := oldExpire.Add(-720 * time.Minute)
	newExpire := now.Add(32 * 24 * time.Hour)
	wantNewCutoff := newExpire.Add(-720 * time.Minute)

	inst := &staticipdomain.Instance{
		UserID: 7820, OrderID: 1, OrderNo: "INIT-SYNC-RACE", ProcurementOrderID: 1,
		ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
		LocalProductID: 1, LocalSKUID: 1, SpecKey: "sr:US:LAX:10m",
		ExternalInstanceID: "sr-901", Status: constants.StaticIPStatusExpiringSoon,
		Host: "old-host.example", Mbps: 10, ExpireAt: &oldExpire, RenewCutoffAt: &oldCutoff,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
		t.Fatalf("seed inst: %v", err)
	}
	ord := &orderdomain.Order{
		OrderNo: "DJ-SYNC-RACE-1", UserID: 7820, Status: constants.OrderStatusPaid, Currency: "CNY",
	}
	if err := db.Create(ord).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}
	op := &staticipdomain.Operation{
		UserID: 7820, LocalOrderID: ord.ID, LocalOrderNo: ord.OrderNo, ConnectionID: conn.ID,
		ActionType: constants.ProcurementActionRenew, DurationDays: 30, Quantity: 1,
		TargetInstanceIDs: staticipdomain.UintSlice{inst.ID}, ExternalInstanceIDs: []string{inst.ExternalInstanceID},
		Status: constants.StaticIPOperationStatusPending,
	}
	if err := db.Create(op).Error; err != nil {
		t.Fatalf("create op: %v", err)
	}
	db.Model(&staticipdomain.Instance{}).Where("id = ?", inst.ID).Update("pending_operation_id", op.ID)

	gw.onGetIP = func(extID string) (*upstream.StaticIPItem, error) {
		if _, fErr := store.ApplyRenewFulfillment(staticipcontract.ApplyRenewFulfillmentCommand{
			OperationID: op.ID, LocalOrderID: ord.ID, ProcurementOrderID: 9901,
			CompletedAt: now,
			Updates:     []staticipcontract.RenewInstanceUpdate{{InstanceID: inst.ID, ExpireAt: newExpire}},
		}); fErr != nil {
			return nil, fErr
		}
		return &upstream.StaticIPItem{
			ExternalInstanceID: extID,
			Host:               "fresh-host.example",
			Mbps:               10,
			Status:             constants.StaticIPStatusExpiringSoon,
			ExpireAt:           &oldExpire,
		}, nil
	}

	synced, err := staticIPSvc.SyncUserInstance(context.Background(), 7820, inst.ID)
	if err != nil {
		t.Fatalf("SyncUserInstance: %v", err)
	}
	if synced.Host != "fresh-host.example" {
		t.Fatalf("expected non-lifecycle Host updated to fresh-host.example, got %q", synced.Host)
	}
	if synced.ExpireAt == nil || !synced.ExpireAt.UTC().Equal(newExpire) {
		t.Fatalf("stale sync overwrote view ExpireAt: got %v, want %v", synced.ExpireAt, newExpire)
	}
	if synced.RenewCutoffAt == nil || !synced.RenewCutoffAt.UTC().Equal(wantNewCutoff) {
		t.Fatalf("stale sync overwrote view RenewCutoffAt: got %v, want %v", synced.RenewCutoffAt, wantNewCutoff)
	}
	if synced.Status != constants.StaticIPStatusActive {
		t.Fatalf("stale sync overwrote view Status: got %q, want %q", synced.Status, constants.StaticIPStatusActive)
	}

	reloaded, err := store.GetByID(inst.ID)
	if err != nil || reloaded == nil {
		t.Fatalf("reload inst: %v", err)
	}
	if reloaded.ExpireAt == nil || !reloaded.ExpireAt.UTC().Equal(newExpire) {
		t.Fatalf("stale sync overwrote DB ExpireAt: got %v, want %v", reloaded.ExpireAt, newExpire)
	}
	if reloaded.RenewCutoffAt == nil || !reloaded.RenewCutoffAt.UTC().Equal(wantNewCutoff) {
		t.Fatalf("stale sync overwrote DB RenewCutoffAt: got %v, want %v", reloaded.RenewCutoffAt, wantNewCutoff)
	}
	if reloaded.Status != constants.StaticIPStatusActive {
		t.Fatalf("stale sync overwrote DB Status: got %q, want %q", reloaded.Status, constants.StaticIPStatusActive)
	}
}

func TestStaticIPReleaseRedactsUserCredentialsBlocksSyncAndAdminEndpoint(t *testing.T) {
	db := setupFileSQLiteTestDB(t, "static_ip_release")
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-release", BaseURL: "https://mock.local", ApiKey: "k-rel", ApiSecret: "s-rel",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	_ = connSvc.SetStatus(conn.ID, constants.ConnectionStatusActive)

	store := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-secret-key-32-bytes-minimum!!")
	var providerSyncCalls atomic.Int32
	providerStub := &hookableSyncGateway{
		inner: staticipprovider.New(connSvc),
		onGetIP: func(_ string) (*upstream.StaticIPItem, error) {
			providerSyncCalls.Add(1)
			return &upstream.StaticIPItem{Status: constants.StaticIPStatusActive}, nil
		},
	}
	svc := staticipapp.NewService(staticipapp.Options{
		Instances:        store,
		RenewPlans:       store.RenewPlans(),
		Bindings:         store,
		ProviderGateway:  providerStub,
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubCurrencyProvider{currency: "CNY"},
		Operations:       store,
		OrderCreator:     staticiporderadapter.New(store, stubExpireMinutesReader{minutes: 15}, 15, &recordingTimeoutQueue{}),
	})

	expire := time.Now().UTC().Add(15 * 24 * time.Hour)
	inst1 := &staticipdomain.Instance{
		UserID: 9101, OrderID: 501, OrderNo: "DJ-REL-501", ProcurementOrderID: 501, PendingOperationID: 99,
		ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: 1, LocalSKUID: 1,
		SpecKey: "static_residential:NA:US:LA:1:10", ExternalInstanceID: "rel-ext-1",
		Host: "proxy1.secret.net", ExitIP: "198.51.100.11", Port: "1080", Username: "u_secret", Password: "p_secret",
		Protocol: "socks5", Status: constants.StaticIPStatusActive, ExpireAt: &expire,
	}
	inst2 := &staticipdomain.Instance{
		UserID: 9101, OrderID: 502, OrderNo: "DJ-REL-502", ProcurementOrderID: 502, PendingOperationID: 88,
		ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep, LocalProductID: 1, LocalSKUID: 1,
		SpecKey: "static_residential:NA:US:LA:1:10", ExternalInstanceID: "rel-ext-2",
		Host: "proxy2.secret.net", ExitIP: "198.51.100.12", Port: "1081", Username: "u_secret2", Password: "p_secret2",
		Protocol: "socks5", Status: constants.StaticIPStatusActive, ExpireAt: &expire,
	}
	if err := store.UpsertBatch([]*staticipdomain.Instance{inst1, inst2}); err != nil {
		t.Fatalf("seed instances: %v", err)
	}

	releasedCount, err := svc.RevokeInstancesByOrderID(501, "full refund")
	if err != nil || releasedCount != 1 {
		t.Fatalf("expected 1 released instance for order 501, got count=%d err=%v", releasedCount, err)
	}
	releasedAgain, err := svc.RevokeInstancesByOrderID(501, "full refund")
	if err != nil || releasedAgain != 0 {
		t.Fatalf("expected idempotent second revoke to release 0 rows, got count=%d err=%v", releasedAgain, err)
	}

	userView, err := svc.GetUserInstance(9101, inst1.ID)
	if err != nil {
		t.Fatalf("GetUserInstance: %v", err)
	}
	if userView.Status != constants.StaticIPStatusReleased {
		t.Fatalf("expected released status, got %q", userView.Status)
	}
	if userView.Host != "" || userView.Port != "" || userView.Username != "" || userView.Password != "" {
		t.Fatalf("expected released user credentials redacted, got host=%q port=%q user=%q pass=%q",
			userView.Host, userView.Port, userView.Username, userView.Password)
	}
	if userView.CanRenew || len(userView.RenewPlans) != 0 {
		t.Fatalf("expected released instance non-renewable with empty plans, got canRenew=%v plans=%d", userView.CanRenew, len(userView.RenewPlans))
	}

	adminView, err := svc.GetAdminInstance(inst1.ID)
	if err != nil {
		t.Fatalf("GetAdminInstance: %v", err)
	}
	if adminView.Host != "proxy1.secret.net" || adminView.Password != "p_secret" || adminView.PendingOperationID != 0 {
		t.Fatalf("expected admin audit view to retain credentials and clear pending_operation_id, got %+v", adminView)
	}
	if adminView.ProviderMeta["release_reason"] != "full refund" || adminView.ProviderMeta["released_at"] == nil {
		t.Fatalf("expected release metadata recorded in provider_meta, got %+v", adminView.ProviderMeta)
	}

	if _, err := svc.SyncUserInstance(context.Background(), 9101, inst1.ID); !errors.Is(err, staticipcontract.ErrInstanceReleased) {
		t.Fatalf("expected SyncUserInstance to return ErrInstanceReleased, got %v", err)
	}
	if _, err := svc.SyncAdminInstance(context.Background(), inst1.ID); !errors.Is(err, staticipcontract.ErrInstanceReleased) {
		t.Fatalf("expected SyncAdminInstance to return ErrInstanceReleased, got %v", err)
	}
	if providerSyncCalls.Load() != 0 {
		t.Fatalf("released instance must never trigger upstream sync, got %d calls", providerSyncCalls.Load())
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	staticiphttp.RegisterAdminRoutes(router.Group("/api/v1/admin"), staticiphttp.NewAdminHandler(svc))
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/admin/static-ips/%d/release", inst2.ID), strings.NewReader(`{"reason":"chargeback"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from admin release endpoint, got %d body=%s", rec.Code, rec.Body.String())
	}
	reloaded2, err := store.GetByID(inst2.ID)
	if err != nil || reloaded2 == nil || reloaded2.Status != constants.StaticIPStatusReleased || reloaded2.PendingOperationID != 0 {
		t.Fatalf("expected inst2 released via admin endpoint, got %+v err=%v", reloaded2, err)
	}
	if reloaded2.ProviderMeta["release_reason"] != "chargeback" {
		t.Fatalf("expected release_reason=chargeback, got %+v", reloaded2.ProviderMeta)
	}
}

func setupStaticIPAffiliateTestEnv(t *testing.T) (
	*gorm.DB,
	*staticipsupplyapp.Service,
	*affiliateapp.Service,
	*staticipgormstore.Store,
	affiliatedomain.Profile,
	userdomain.User,
) {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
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
		&staticipdomain.Instance{},
		&staticipdomain.RenewPlan{},
		&staticipdomain.Operation{},
		&userdomain.User{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Click{},
		&affiliatedomain.Referral{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	if err := gormutil.EnableSQLiteForeignKeys(db); err != nil {
		t.Fatalf("enable sqlite foreign keys: %v", err)
	}

	settingRepo := settingsstore.New(db)
	settingSvc := settingsapp.NewService(settingRepo)
	if _, err := settingSvc.UpdateAffiliateSetting(settingsintegration.AffiliateSetting{
		Enabled:        true,
		CommissionRate: 10,
	}); err != nil {
		t.Fatalf("update affiliate setting: %v", err)
	}

	supplyStore := staticipsupplygormstore.New(db)
	supplySvc := staticipsupplyapp.NewService(staticipsupplyapp.Options{
		Repository:       supplyStore,
		Settings:         settingRepo,
		CurrencyProvider: settingSvc,
	})

	affiliateSvc := affiliateapp.NewService(
		affiliategormstore.New(db),
		userstore.New(db),
		ordergormstore.New(db, "test-guest-secret"),
		productgormstore.NewProductStore(db),
		productgormstore.NewSKUStore(db),
		settingSvc,
	)

	now := time.Now().UTC()
	promoter := userdomain.User{
		Email:        "promoter@example.com",
		PasswordHash: "hash",
		DisplayName:  "Promoter",
		Status:       constants.UserStatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := db.Create(&promoter).Error; err != nil {
		t.Fatalf("create promoter: %v", err)
	}
	buyer := userdomain.User{
		Email:        "buyer@example.com",
		PasswordHash: "hash",
		DisplayName:  "Buyer",
		Status:       constants.UserStatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := db.Create(&buyer).Error; err != nil {
		t.Fatalf("create buyer: %v", err)
	}
	profile := affiliatedomain.Profile{
		UserID:        promoter.ID,
		AffiliateCode: "STATICIP10",
		Status:        constants.AffiliateProfileStatusActive,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := db.Create(&profile).Error; err != nil {
		t.Fatalf("create affiliate profile: %v", err)
	}
	referral := affiliatedomain.Referral{
		AffiliateProfileID: profile.ID,
		ReferredUserID:     buyer.ID,
		AffiliateCode:      profile.AffiliateCode,
		Source:             affiliatedomain.ReferralSourceRegister,
		CreatedAt:          now,
	}
	if err := db.Create(&referral).Error; err != nil {
		t.Fatalf("create referral: %v", err)
	}

	return db, supplySvc, affiliateSvc, staticipgormstore.New(db), profile, buyer
}

func TestStaticIPAffiliateRepro(t *testing.T) {
	t.Run("product_line_defaults_to_inherit_and_generates_commission", func(t *testing.T) {
		db, supplySvc, affiliateSvc, _, profile, buyer := setupStaticIPAffiliateTestEnv(t)

		line, err := supplySvc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
			Code:          "res_repro",
			ProxyCategory: "residential",
			Name:          jsonmap.JSON{"en-US": "Residential Repro"},
		})
		if err != nil {
			t.Fatalf("CreateProductLine: %v", err)
		}

		var dedicated productdomain.Product
		if err := db.First(&dedicated, line.LocalProductID).Error; err != nil {
			t.Fatalf("load dedicated product: %v", err)
		}
		if dedicated.AffiliateRatePercent != nil {
			t.Errorf("expected dedicated product AffiliateRatePercent to be nil (inherit global), got %s", dedicated.AffiliateRatePercent.String())
		}

		profileID := profile.ID
		now := time.Now().UTC()
		order := orderdomain.Order{
			OrderNo:            "DJ-REPRO-INIT-1",
			UserID:             buyer.ID,
			Status:             constants.OrderStatusPaid,
			Currency:           "CNY",
			OriginalAmount:     money.FromDecimal(decimal.RequireFromString("100.00")),
			TotalAmount:        money.FromDecimal(decimal.RequireFromString("100.00")),
			AffiliateProfileID: &profileID,
			AffiliateCode:      profile.AffiliateCode,
			PaidAt:             &now,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		if err := db.Create(&order).Error; err != nil {
			t.Fatalf("create paid order: %v", err)
		}
		item := orderdomain.OrderItem{
			OrderID:            order.ID,
			ProductID:          line.LocalProductID,
			TitleJSON:          jsonmap.JSON{"en-US": "Residential Repro"},
			OriginalUnitPrice:  money.FromDecimal(decimal.RequireFromString("100.00")),
			UnitPrice:          money.FromDecimal(decimal.RequireFromString("100.00")),
			Quantity:           1,
			OriginalTotalPrice: money.FromDecimal(decimal.RequireFromString("100.00")),
			TotalPrice:         money.FromDecimal(decimal.RequireFromString("100.00")),
			FulfillmentType:    constants.FulfillmentTypeUpstream,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		if err := db.Create(&item).Error; err != nil {
			t.Fatalf("create order item: %v", err)
		}

		if err := affiliateSvc.HandleOrderPaid(order.ID); err != nil {
			t.Fatalf("HandleOrderPaid: %v", err)
		}

		var commCount int64
		if err := db.Model(&affiliatedomain.Commission{}).Where("order_id = ?", order.ID).Count(&commCount).Error; err != nil {
			t.Fatalf("count commissions: %v", err)
		}
		if commCount != 1 {
			t.Errorf("expected 1 affiliate commission for paid static IP order, got %d", commCount)
		}

		referrals, _, err := affiliateSvc.ListAdminProfileReferrals(profile.ID, 1, 20, "")
		if err != nil {
			t.Fatalf("ListAdminProfileReferrals: %v", err)
		}
		if len(referrals) != 1 || !referrals[0].Converted || referrals[0].ValidOrderCount != 1 || !referrals[0].TotalCommission.Decimal.Equal(decimal.RequireFromString("10.00")) {
			t.Errorf("expected referral Converted=true ValidOrderCount=1 TotalCommission=10.00, got %+v", referrals)
		}
	})

	t.Run("renew_order_adapter_populates_affiliate_snapshot", func(t *testing.T) {
		db, supplySvc, affiliateSvc, staticIPStore, profile, buyer := setupStaticIPAffiliateTestEnv(t)

		line, err := supplySvc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
			Code:          "res_renew_repro",
			ProxyCategory: "residential",
			Name:          jsonmap.JSON{"en-US": "Residential Renew Repro"},
		})
		if err != nil {
			t.Fatalf("CreateProductLine: %v", err)
		}

		conn := siteconnectiondomain.Connection{
			Name:             "conn-repro",
			Protocol:         constants.ConnectionProtocolIPDeep,
			BaseURL:          "https://upstream.example.com",
			Status:           constants.ConnectionStatusActive,
			AllowNewPurchase: true,
			AllowRenew:       true,
			ExchangeRate:     decimal.NewFromInt(1),
		}
		if err := db.Create(&conn).Error; err != nil {
			t.Fatalf("create connection: %v", err)
		}
		inst := staticipdomain.Instance{
			UserID:             buyer.ID,
			ConnectionID:       conn.ID,
			LocalProductID:     line.LocalProductID,
			ExternalInstanceID: "ext-repro-1",
			Status:             constants.StaticIPStatusActive,
		}
		if err := db.Create(&inst).Error; err != nil {
			t.Fatalf("create instance: %v", err)
		}

		adapter := staticiporderadapter.New(staticIPStore, stubExpireMinutesReader{minutes: 15}, 15, &recordingTimeoutQueue{}).
			WithAffiliateResolver(affiliateSvc)
		created, err := adapter.CreateRenewOrder(staticipcontract.CreateRenewOrderCommand{
			UserID:              buyer.ID,
			ConnectionID:        conn.ID,
			LocalProductID:      line.LocalProductID,
			InstanceIDs:         []uint{inst.ID},
			ExternalInstanceIDs: []string{inst.ExternalInstanceID},
			Quantity:            1,
			UnitPrice:           money.FromDecimal(decimal.RequireFromString("50.00")),
			UnitCost:            money.FromDecimal(decimal.RequireFromString("25.00")),
			TotalAmount:         money.FromDecimal(decimal.RequireFromString("50.00")),
			Currency:            "CNY",
			TitleJSON:           jsonmap.JSON{"en-US": "Static IP Renewal"},
		})
		if err != nil {
			t.Fatalf("CreateRenewOrder: %v", err)
		}

		var persisted orderdomain.Order
		if err := db.First(&persisted, created.OrderID).Error; err != nil {
			t.Fatalf("load persisted renew order: %v", err)
		}
		if persisted.AffiliateProfileID == nil || *persisted.AffiliateProfileID != profile.ID || persisted.AffiliateCode != profile.AffiliateCode {
			t.Errorf("expected renew order AffiliateProfileID=%d AffiliateCode=%q, got AffiliateProfileID=%v AffiliateCode=%q",
				profile.ID, profile.AffiliateCode, persisted.AffiliateProfileID, persisted.AffiliateCode)
		}
	})
}

func TestStaticIPOrdersAffiliateEndToEnd(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, supplySvc, affiliateSvc, staticIPStore, profile, buyer := setupStaticIPAffiliateTestEnv(t)

	settingSvc := settingsapp.NewService(settingsstore.New(db))
	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret", "")
	staticIPSvc := staticipapp.NewService(staticipapp.Options{
		Instances:        staticIPStore,
		RenewPlans:       staticIPStore.RenewPlans(),
		Bindings:         staticIPStore,
		ProviderGateway:  staticipprovider.New(connSvc),
		OrderReader:      staticiporderreader.New(ordergormstore.New(db, "test-guest-secret")),
		Operations:       staticIPStore,
		CurrencyProvider: settingSvc,
		OrderCreator: staticiporderadapter.New(
			staticIPStore,
			stubExpireMinutesReader{minutes: 15},
			15,
			&recordingTimeoutQueue{},
		).WithAffiliateResolver(affiliateSvc),
	})

	engine := gin.New()
	userGroup := engine.Group("/api/v1")
	userGroup.Use(func(c *gin.Context) {
		if rawUID := c.GetHeader("X-Test-User-ID"); rawUID != "" {
			var uid uint
			_, _ = fmt.Sscanf(rawUID, "%d", &uid)
			c.Set("user_id", uid)
		}
		if c.GetHeader("X-Test-Reseller") == "1" {
			ctx := reseller.WithTenantContext(c.Request.Context(), reseller.ResellerTenantContext("shop.example.com", 9, 99, "shop.example.com"))
			c.Request = c.Request.WithContext(ctx)
		}
		c.Next()
	})
	staticiphttp.RegisterUserRoutes(userGroup, staticiphttp.NewUserHandler(staticIPSvc))

	doUserPost := func(t *testing.T, userID uint, isReseller bool, path string, body map[string]any) uint {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Test-User-ID", fmt.Sprintf("%d", userID))
		if isReseller {
			req.Header.Set("X-Test-Reseller", "1")
		}
		rec := httptest.NewRecorder()
		engine.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("POST %s status=%d body=%s", path, rec.Code, rec.Body.String())
		}
		var env struct {
			StatusCode int `json:"status_code"`
			Data       struct {
				OrderID uint `json:"order_id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal %s response: %v body=%s", path, err, rec.Body.String())
		}
		if env.StatusCode != 0 || env.Data.OrderID == 0 {
			t.Fatalf("POST %s unexpected payload=%s", path, rec.Body.String())
		}
		return env.Data.OrderID
	}

	markOrderPaidAndProcess := func(t *testing.T, orderID uint) orderdomain.Order {
		t.Helper()
		now := time.Now().UTC()
		if err := db.Model(&orderdomain.Order{}).Where("id = ?", orderID).Updates(map[string]any{
			"status":     constants.OrderStatusPaid,
			"paid_at":    now,
			"updated_at": now,
		}).Error; err != nil {
			t.Fatalf("mark order %d paid: %v", orderID, err)
		}
		if err := affiliateSvc.HandleOrderPaid(orderID); err != nil {
			t.Fatalf("HandleOrderPaid(%d): %v", orderID, err)
		}
		var ord orderdomain.Order
		if err := db.First(&ord, orderID).Error; err != nil {
			t.Fatalf("load order %d: %v", orderID, err)
		}
		return ord
	}

	conn := siteconnectiondomain.Connection{
		Name:             "ipdeep-e2e",
		Protocol:         constants.ConnectionProtocolIPDeep,
		BaseURL:          "https://upstream.example.com",
		Status:           constants.ConnectionStatusActive,
		AllowNewPurchase: true,
		AllowRenew:       true,
		ExchangeRate:     decimal.NewFromInt(1),
		ExtraConfig: jsonmap.JSON{
			"static_ip_pricing": map[string]any{
				"base_bandwidth_mbps":           10,
				"bandwidth_step_mbps":           5,
				"bandwidth_step_upstream_price": 2.0,
			},
		},
	}
	if err := db.Create(&conn).Error; err != nil {
		t.Fatalf("create connection: %v", err)
	}

	lineGlobal, err := supplySvc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_global",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"en-US": "Global Rate Line"},
	})
	if err != nil {
		t.Fatalf("create lineGlobal: %v", err)
	}
	customRate25 := money.FromDecimal(decimal.RequireFromString("25"))
	lineCustom, err := supplySvc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:                    "res_custom",
		ProxyCategory:           "residential",
		Name:                    jsonmap.JSON{"en-US": "Custom 25% Line"},
		AffiliateRatePercent:    &customRate25,
		AffiliateRatePercentSet: true,
	})
	if err != nil {
		t.Fatalf("create lineCustom: %v", err)
	}
	zeroRate := money.FromDecimal(decimal.Zero)
	lineZero, err := supplySvc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:                    "res_zero",
		ProxyCategory:           "residential",
		Name:                    jsonmap.JSON{"en-US": "Zero Rate Line"},
		AffiliateRatePercent:    &zeroRate,
		AffiliateRatePercentSet: true,
	})
	if err != nil {
		t.Fatalf("create lineZero: %v", err)
	}

	expireAt := time.Now().UTC().Add(30 * 24 * time.Hour)
	createInstAndPlan := func(t *testing.T, ownerID uint, line *staticipsupplycontract.ProductLineAdminView, suffix string, price string) (staticipdomain.Instance, staticipdomain.RenewPlan) {
		t.Helper()
		spec10 := fmt.Sprintf("%s:US:LAX:10m", line.Code)
		spec15 := fmt.Sprintf("%s:US:LAX:15m", line.Code)
		inst := staticipdomain.Instance{
			UserID:             ownerID,
			ConnectionID:       conn.ID,
			ProviderProtocol:   constants.ConnectionProtocolIPDeep,
			LocalProductID:     line.LocalProductID,
			ExternalInstanceID: "ext-" + suffix,
			SpecKey:            spec10,
			Mbps:               10,
			Status:             constants.StaticIPStatusActive,
			ExpireAt:           &expireAt,
		}
		if err := db.Create(&inst).Error; err != nil {
			t.Fatalf("create instance %s: %v", suffix, err)
		}
		plan10 := staticipdomain.RenewPlan{
			ConnectionID:   conn.ID,
			LocalProductID: line.LocalProductID,
			SpecKey:        spec10,
			ProviderPlanID: "30",
			Name:           "30 Days",
			DurationDays:   30,
			UpstreamPrice:  money.FromDecimal(decimal.RequireFromString("10.00")),
			PriceAmount:    money.FromDecimal(decimal.RequireFromString(price)),
			Currency:       "CNY",
			IsActive:       true,
		}
		if err := db.Create(&plan10).Error; err != nil {
			t.Fatalf("create plan10 %s: %v", suffix, err)
		}
		plan15 := staticipdomain.RenewPlan{
			ConnectionID:   conn.ID,
			LocalProductID: line.LocalProductID,
			SpecKey:        spec15,
			ProviderPlanID: "30",
			Name:           "30 Days 15M",
			DurationDays:   30,
			UpstreamPrice:  money.FromDecimal(decimal.RequireFromString("12.00")),
			PriceAmount:    money.FromDecimal(decimal.RequireFromString("60.00")),
			Currency:       "CNY",
			IsActive:       true,
		}
		if err := db.Create(&plan15).Error; err != nil {
			t.Fatalf("create plan15 %s: %v", suffix, err)
		}
		return inst, plan10
	}

	instGlobalRenew, planGlobal := createInstAndPlan(t, buyer.ID, lineGlobal, "global-renew", "50.00")
	instGlobalBW, _ := createInstAndPlan(t, buyer.ID, lineGlobal, "global-bw", "50.00")
	instGlobalResellerRenew, _ := createInstAndPlan(t, buyer.ID, lineGlobal, "reseller-renew", "50.00")
	instGlobalResellerBW, _ := createInstAndPlan(t, buyer.ID, lineGlobal, "reseller-bw", "50.00")
	instCustom, planCustom := createInstAndPlan(t, buyer.ID, lineCustom, "custom-renew", "40.00")
	instZero, planZero := createInstAndPlan(t, buyer.ID, lineZero, "zero-renew", "80.00")

	initProfileID, initCode, err := affiliateSvc.ResolveOrderAffiliateSnapshot(buyer.ID, "", "", "")
	if err != nil || initProfileID == nil || *initProfileID != profile.ID || initCode != profile.AffiliateCode {
		t.Fatalf("ResolveOrderAffiliateSnapshot initial purchase failed: id=%v code=%q err=%v", initProfileID, initCode, err)
	}
	now := time.Now().UTC()
	initOrder := orderdomain.Order{
		OrderNo:            "DJ-E2E-INIT-1",
		UserID:             buyer.ID,
		Status:             constants.OrderStatusPaid,
		Currency:           "CNY",
		OriginalAmount:     money.FromDecimal(decimal.RequireFromString("100.00")),
		TotalAmount:        money.FromDecimal(decimal.RequireFromString("100.00")),
		AffiliateProfileID: initProfileID,
		AffiliateCode:      initCode,
		PaidAt:             &now,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := db.Create(&initOrder).Error; err != nil {
		t.Fatalf("create init order: %v", err)
	}
	if err := db.Create(&orderdomain.OrderItem{
		OrderID:            initOrder.ID,
		ProductID:          lineGlobal.LocalProductID,
		TitleJSON:          jsonmap.JSON{"en-US": "Initial Static IP"},
		OriginalUnitPrice:  money.FromDecimal(decimal.RequireFromString("100.00")),
		UnitPrice:          money.FromDecimal(decimal.RequireFromString("100.00")),
		Quantity:           1,
		OriginalTotalPrice: money.FromDecimal(decimal.RequireFromString("100.00")),
		TotalPrice:         money.FromDecimal(decimal.RequireFromString("100.00")),
		FulfillmentType:    constants.FulfillmentTypeUpstream,
		CreatedAt:          now,
		UpdatedAt:          now,
	}).Error; err != nil {
		t.Fatalf("create init order item: %v", err)
	}
	if err := affiliateSvc.HandleOrderPaid(initOrder.ID); err != nil {
		t.Fatalf("HandleOrderPaid initial order: %v", err)
	}

	renewOrderID := doUserPost(t, buyer.ID, false, "/api/v1/static-ips/renew-orders", map[string]any{
		"instance_ids":  []uint{instGlobalRenew.ID},
		"renew_plan_id": planGlobal.ID,
	})
	renewOrder := markOrderPaidAndProcess(t, renewOrderID)
	if renewOrder.AffiliateProfileID == nil || *renewOrder.AffiliateProfileID != profile.ID || renewOrder.AffiliateCode != profile.AffiliateCode {
		t.Fatalf("expected renew order attributed to profile %d, got id=%v code=%q", profile.ID, renewOrder.AffiliateProfileID, renewOrder.AffiliateCode)
	}

	bwOrderID := doUserPost(t, buyer.ID, false, fmt.Sprintf("/api/v1/static-ips/%d/change-bandwidth-orders", instGlobalBW.ID), map[string]any{
		"target_mbps": 15,
	})
	bwOrder := markOrderPaidAndProcess(t, bwOrderID)
	if bwOrder.AffiliateProfileID == nil || *bwOrder.AffiliateProfileID != profile.ID || bwOrder.AffiliateCode != profile.AffiliateCode {
		t.Fatalf("expected bandwidth order attributed to profile %d, got id=%v code=%q", profile.ID, bwOrder.AffiliateProfileID, bwOrder.AffiliateCode)
	}

	customRenewOrderID := doUserPost(t, buyer.ID, false, "/api/v1/static-ips/renew-orders", map[string]any{
		"instance_ids":  []uint{instCustom.ID},
		"renew_plan_id": planCustom.ID,
	})
	_ = markOrderPaidAndProcess(t, customRenewOrderID)

	zeroRenewOrderID := doUserPost(t, buyer.ID, false, "/api/v1/static-ips/renew-orders", map[string]any{
		"instance_ids":  []uint{instZero.ID},
		"renew_plan_id": planZero.ID,
	})
	_ = markOrderPaidAndProcess(t, zeroRenewOrderID)

	resellerRenewID := doUserPost(t, buyer.ID, true, "/api/v1/static-ips/renew-orders", map[string]any{
		"instance_ids":          []uint{instGlobalResellerRenew.ID},
		"renew_plan_id":         planGlobal.ID,
		"affiliate_code":        profile.AffiliateCode,
		"affiliate_visitor_key": "vk-reseller-ignored",
	})
	resellerRenew := markOrderPaidAndProcess(t, resellerRenewID)
	if resellerRenew.AffiliateProfileID != nil || resellerRenew.AffiliateCode != "" {
		t.Fatalf("expected reseller renew order to skip affiliate attribution, got id=%v code=%q", resellerRenew.AffiliateProfileID, resellerRenew.AffiliateCode)
	}

	resellerBWID := doUserPost(t, buyer.ID, true, fmt.Sprintf("/api/v1/static-ips/%d/change-bandwidth-orders", instGlobalResellerBW.ID), map[string]any{
		"target_mbps":    15,
		"affiliate_code": profile.AffiliateCode,
	})
	resellerBW := markOrderPaidAndProcess(t, resellerBWID)
	if resellerBW.AffiliateProfileID != nil || resellerBW.AffiliateCode != "" {
		t.Fatalf("expected reseller bandwidth order to skip affiliate attribution, got id=%v code=%q", resellerBW.AffiliateProfileID, resellerBW.AffiliateCode)
	}

	assertCommissionAmount := func(orderID uint, want string) {
		t.Helper()
		var comms []affiliatedomain.Commission
		if err := db.Where("order_id = ?", orderID).Find(&comms).Error; err != nil {
			t.Fatalf("query commissions for order %d: %v", orderID, err)
		}
		if want == "" {
			if len(comms) != 0 {
				t.Fatalf("expected 0 commissions for order %d, got %+v", orderID, comms)
			}
			return
		}
		if len(comms) != 1 || !comms[0].CommissionAmount.Decimal.Equal(decimal.RequireFromString(want)) {
			t.Fatalf("expected order %d commission=%s, got %+v", orderID, want, comms)
		}
	}

	bwExpectedComm := bwOrder.TotalAmount.Decimal.Mul(decimal.RequireFromString("0.10")).Round(2)
	assertCommissionAmount(initOrder.ID, "10.00")
	assertCommissionAmount(renewOrder.ID, "5.00")
	assertCommissionAmount(bwOrder.ID, bwExpectedComm.StringFixed(2))
	assertCommissionAmount(customRenewOrderID, "10.00")
	assertCommissionAmount(zeroRenewOrderID, "")
	assertCommissionAmount(resellerRenew.ID, "")
	assertCommissionAmount(resellerBW.ID, "")

	expectedTotal := decimal.RequireFromString("10.00").
		Add(decimal.RequireFromString("5.00")).
		Add(bwExpectedComm).
		Add(decimal.RequireFromString("10.00")).
		Round(2)

	referrals, total, err := affiliateSvc.ListAdminProfileReferrals(profile.ID, 1, 20, "")
	if err != nil {
		t.Fatalf("ListAdminProfileReferrals: %v", err)
	}
	if total != 1 || len(referrals) != 1 {
		t.Fatalf("expected 1 referral row, got total=%d rows=%+v", total, referrals)
	}
	refRow := referrals[0]
	if !refRow.Converted || refRow.ValidOrderCount != 4 || !refRow.TotalCommission.Decimal.Equal(expectedTotal) {
		t.Fatalf("expected referral Converted=true ValidOrderCount=4 TotalCommission=%s, got %+v", expectedTotal.StringFixed(2), refRow)
	}

	unboundBuyer := userdomain.User{
		Email:        "unbound@example.com",
		PasswordHash: "hash",
		DisplayName:  "Unbound",
		Status:       constants.UserStatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := db.Create(&unboundBuyer).Error; err != nil {
		t.Fatalf("create unbound buyer: %v", err)
	}
	if err := db.Create(&affiliatedomain.Click{
		AffiliateProfileID: profile.ID,
		VisitorKey:         "channel:tg:spoofed",
		CreatedAt:          now,
	}).Error; err != nil {
		t.Fatalf("create reserved-prefix click: %v", err)
	}
	instSpoof, _ := createInstAndPlan(t, unboundBuyer.ID, lineGlobal, "spoof-vk", "50.00")
	spoofOrderID := doUserPost(t, unboundBuyer.ID, false, "/api/v1/static-ips/renew-orders", map[string]any{
		"instance_ids":          []uint{instSpoof.ID},
		"renew_plan_id":         planGlobal.ID,
		"affiliate_visitor_key": "channel:tg:spoofed",
	})
	var spoofOrder orderdomain.Order
	if err := db.First(&spoofOrder, spoofOrderID).Error; err != nil {
		t.Fatalf("load spoof order: %v", err)
	}
	if spoofOrder.AffiliateProfileID != nil || spoofOrder.AffiliateCode != "" {
		t.Fatalf("expected reserved visitor key prefix sanitized out, got id=%v code=%q", spoofOrder.AffiliateProfileID, spoofOrder.AffiliateCode)
	}
}

func TestExpiryReminderLocalizesRegionAndRandomCity(t *testing.T) {
	db := setupP4TestDB(t)
	users := []*userdomain.User{
		{Email: "geo-cn@example.com", PasswordHash: "h", DisplayName: "CN", Locale: constants.LocaleZhCN, Status: constants.UserStatusActive},
		{Email: "geo-tw@example.com", PasswordHash: "h", DisplayName: "TW", Locale: constants.LocaleZhTW, Status: constants.UserStatusActive},
		{Email: "geo-en@example.com", PasswordHash: "h", DisplayName: "EN", Locale: constants.LocaleEnUS, Status: constants.UserStatusActive},
	}
	for i, u := range users {
		if err := db.Create(u).Error; err != nil {
			t.Fatalf("create user %d: %v", i, err)
		}
	}

	emailRecorder := &recordingEmailSender{}
	expNotifier := staticipnotifier.New(staticipnotifier.Options{
		Users:        userstore.New(db),
		EmailSender:  emailRecorder,
		SMTPSettings: stubSMTPSettingReader{enabled: true},
	})
	exp := time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC)

	sent, err := expNotifier.NotifyExpiringBatch(context.Background(), []staticipcontract.ExpiryReminderMessage{
		{UserID: users[0].ID, TierDays: 3, ExitIP: "198.51.100.10", CountryCode: "US", CityCode: "RANDOM", ExpireAt: exp},
		{UserID: users[1].ID, TierDays: 3, ExitIP: "198.51.100.11", CountryCode: "HK", CountryName: "Hong Kong", CityCode: "RANDOM", ExpireAt: exp},
		{UserID: users[2].ID, TierDays: 3, ExitIP: "198.51.100.12", CountryCode: "CZ", CityCode: "RANDOM", ExpireAt: exp},
		{UserID: users[0].ID, TierDays: 3, ExitIP: "198.51.100.13", CountryCode: "US", CountryName: "美国（原生住宅）", CityName: "洛杉矶", ExpireAt: exp},
	})
	if err != nil {
		t.Fatalf("NotifyExpiringBatch: %v", err)
	}
	if sent != 4 || len(emailRecorder.emails) != 4 {
		t.Fatalf("expected 4 sent emails, got sent=%d len=%d", sent, len(emailRecorder.emails))
	}

	wants := []string{
		"所属地区：美国 / 随机城市",
		"所屬地區：中國香港 / 隨機城市",
		"Location: Czechia / Random City",
		"所属地区：美国（原生住宅） / 洛杉矶",
	}
	for i, want := range wants {
		if !strings.Contains(emailRecorder.emails[i].Body, want) {
			t.Errorf("email[%d] expected %q in body:\n%s", i, want, emailRecorder.emails[i].Body)
		}
	}
}
