package procurement_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	orderwiring "github.com/dujiao-next/internal/bootstrap/order"
	staticipsupplybootstrap "github.com/dujiao-next/internal/bootstrap/staticipsupply"
	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	affiliateapp "github.com/dujiao-next/internal/modules/affiliate/application"
	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"
	affiliategormstore "github.com/dujiao-next/internal/modules/affiliate/infrastructure/gormstore"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	mappinggormstore "github.com/dujiao-next/internal/modules/catalog/mapping/infrastructure/gormstore"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	usergormstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"
	orderrefund "github.com/dujiao-next/internal/modules/order/application/refund"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"
	procurementapp "github.com/dujiao-next/internal/modules/procurement/application"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	procurementgormstore "github.com/dujiao-next/internal/modules/procurement/infrastructure/gormstore"
	procurementmapping "github.com/dujiao-next/internal/modules/procurement/infrastructure/mappingreader"
	procurementorder "github.com/dujiao-next/internal/modules/procurement/infrastructure/orderreader"
	procurementupstream "github.com/dujiao-next/internal/modules/procurement/infrastructure/upstreamgateway"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsgormstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
	siteconnectiongormstore "github.com/dujiao-next/internal/modules/siteconnection/infrastructure/gormstore"
	staticipapp "github.com/dujiao-next/internal/modules/staticip/application"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	staticipdomain "github.com/dujiao-next/internal/modules/staticip/domain"
	staticipgormstore "github.com/dujiao-next/internal/modules/staticip/infrastructure/gormstore"
	staticiporderadapter "github.com/dujiao-next/internal/modules/staticip/infrastructure/orderadapter"
	staticiporderreader "github.com/dujiao-next/internal/modules/staticip/infrastructure/orderreader"
	staticipprovider "github.com/dujiao-next/internal/modules/staticip/infrastructure/providergateway"
	staticipsupplycontract "github.com/dujiao-next/internal/modules/staticipsupply/contract"
	staticipsupplydomain "github.com/dujiao-next/internal/modules/staticipsupply/domain"
	staticipsupplygormstore "github.com/dujiao-next/internal/modules/staticipsupply/infrastructure/gormstore"
	walletapp "github.com/dujiao-next/internal/modules/wallet/application"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	walletgormstore "github.com/dujiao-next/internal/modules/wallet/infrastructure/gormstore"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// ── SubmitToUpstream tests ──

func TestSubmitToUpstream_Success(t *testing.T) {
	db := setupProcurementTestDB(t)

	order := createProcTestOrder(t, db, "PROC-SUBMIT-001", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
	// 创建 product mapping 和 sku mapping
	pm := &mappingdomain.Mapping{
		ConnectionID:      1,
		LocalProductID:    1,
		UpstreamProductID: 101,
		IsActive:          true,
	}
	db.Create(pm)
	sm := &mappingdomain.SKUMapping{
		ProductMappingID: pm.ID,
		LocalSKUID:       1,
		UpstreamSKUID:    201,
		UpstreamIsActive: true,
	}
	db.Create(sm)

	// mock upstream server
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"ok":       true,
			"order_id": 999,
			"order_no": "UP-999",
			"status":   "accepted",
			"amount":   "50.00",
			"currency": "CNY",
		})
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:      "test-upstream",
		BaseURL:   server.URL,
		ApiKey:    "key",
		ApiSecret: "secret",
		Protocol:  constants.ConnectionProtocolDujiaoNext,
	})
	if err != nil {
		t.Fatalf("create connection: %v", err)
	}

	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, "pending")

	svc := newTestProcurementService(db, connSvc)

	if err := svc.SubmitToUpstream(proc.ID); err != nil {
		t.Fatalf("SubmitToUpstream: %v", err)
	}

	// 验证采购单状态 = accepted
	var updatedProc ProcurementOrder
	db.First(&updatedProc, proc.ID)
	if updatedProc.Status != "accepted" {
		t.Errorf("expected procurement status 'accepted', got %q", updatedProc.Status)
	}
	if updatedProc.UpstreamOrderID != 999 {
		t.Errorf("expected upstream_order_id=999, got %d", updatedProc.UpstreamOrderID)
	}

	// 验证本地订单状态 = fulfilling
	var updatedOrder orderdomain.Order
	db.First(&updatedOrder, order.ID)
	if updatedOrder.Status != constants.OrderStatusFulfilling {
		t.Errorf("expected order status %q, got %q", constants.OrderStatusFulfilling, updatedOrder.Status)
	}
}

func TestSubmitToUpstream_NonRetryableError_Rejects(t *testing.T) {
	db := setupProcurementTestDB(t)

	order := createProcTestOrder(t, db, "PROC-NONRETRY-001", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)
	pm := &mappingdomain.Mapping{ConnectionID: 1, LocalProductID: 1, UpstreamProductID: 101, IsActive: true}
	db.Create(pm)
	sm := &mappingdomain.SKUMapping{ProductMappingID: pm.ID, LocalSKUID: 1, UpstreamSKUID: 201, UpstreamIsActive: true}
	db.Create(sm)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"ok":            false,
			"error_code":    "unauthorized",
			"error_message": "invalid upstream credentials",
		})
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "test-upstream", BaseURL: server.URL,
		ApiKey: "key", ApiSecret: "secret", Protocol: constants.ConnectionProtocolDujiaoNext,
	})

	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, "pending")
	svc := newTestProcurementService(db, connSvc)

	// 不可重试错误应返回 error
	_ = svc.SubmitToUpstream(proc.ID)

	// 验证采购单状态 = rejected
	var updatedProc ProcurementOrder
	db.First(&updatedProc, proc.ID)
	if updatedProc.Status != "rejected" {
		t.Errorf("expected procurement status 'rejected', got %q", updatedProc.Status)
	}

	// 验证本地订单状态回退到 paid
	var updatedOrder orderdomain.Order
	db.First(&updatedOrder, order.ID)
	if updatedOrder.Status != constants.OrderStatusPaid {
		t.Errorf("expected order status %q after rejection, got %q", constants.OrderStatusPaid, updatedOrder.Status)
	}
}

func TestSubmitToUpstream_RetryableError_Retries(t *testing.T) {
	db := setupProcurementTestDB(t)

	order := createProcTestOrder(t, db, "PROC-RETRY-001", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)
	pm := &mappingdomain.Mapping{ConnectionID: 1, LocalProductID: 1, UpstreamProductID: 101, IsActive: true}
	db.Create(pm)
	sm := &mappingdomain.SKUMapping{ProductMappingID: pm.ID, LocalSKUID: 1, UpstreamSKUID: 201, UpstreamIsActive: true}
	db.Create(sm)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"ok":            false,
			"error_code":    "server_error",
			"error_message": "temporary failure",
		})
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "test-upstream", BaseURL: server.URL,
		ApiKey: "key", ApiSecret: "secret", Protocol: constants.ConnectionProtocolDujiaoNext,
		RetryMax: 3,
	})

	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, "pending")
	svc := newTestProcurementService(db, connSvc)

	// 可重试错误不应返回 error（已入队重试）
	if err := svc.SubmitToUpstream(proc.ID); err != nil {
		t.Fatalf("expected no error for retryable failure, got: %v", err)
	}

	// 验证采购单状态 = failed（而非 rejected）
	var updatedProc ProcurementOrder
	db.First(&updatedProc, proc.ID)
	if updatedProc.Status != "failed" {
		t.Errorf("expected procurement status 'failed', got %q", updatedProc.Status)
	}
	if updatedProc.RetryCount != 1 {
		t.Errorf("expected retry_count=1, got %d", updatedProc.RetryCount)
	}
}

func TestHandleSubmitFailure_MaxRetriesExhausted(t *testing.T) {
	db := setupProcurementTestDB(t)

	order := createProcTestOrder(t, db, "PROC-MAXRETRY-001", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)
	productMapping := &mappingdomain.Mapping{ConnectionID: 1, LocalProductID: 1, UpstreamProductID: 101, IsActive: true}
	db.Create(productMapping)
	db.Create(&mappingdomain.SKUMapping{
		ProductMappingID: productMapping.ID,
		LocalSKUID:       1,
		UpstreamSKUID:    201,
		UpstreamIsActive: true,
	})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":            false,
			"error_code":    "server_error",
			"error_message": "timeout after retries",
		})
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "test-upstream", BaseURL: server.URL,
		ApiKey: "key", ApiSecret: "secret", Protocol: constants.ConnectionProtocolDujiaoNext,
		RetryMax: 2, RetryIntervals: "[30,60]",
	})
	if err != nil {
		t.Fatalf("create connection: %v", err)
	}

	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, "failed")
	// 设置 retry_count 已达上限
	db.Model(proc).Update("retry_count", 2)

	svc := newTestProcurementService(db, connSvc)

	// 通过公开提交入口验证：可重试错误在次数耗尽后仍必须转为 rejected。
	_ = svc.SubmitToUpstream(proc.ID)

	// 验证采购单状态 = rejected
	var updatedProc ProcurementOrder
	db.First(&updatedProc, proc.ID)
	if updatedProc.Status != "rejected" {
		t.Errorf("expected procurement status 'rejected', got %q", updatedProc.Status)
	}

	// 验证本地订单回退到 paid
	var updatedOrder orderdomain.Order
	db.First(&updatedOrder, order.ID)
	if updatedOrder.Status != constants.OrderStatusPaid {
		t.Errorf("expected order status %q, got %q", constants.OrderStatusPaid, updatedOrder.Status)
	}
}

func TestCancelManual_AcceptedKeepsStatusWhenUpstreamRefuses(t *testing.T) {
	db := setupProcurementTestDB(t)
	order := createProcTestOrder(t, db, "PROC-CANCEL-001", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)

	// 上游已支付的订单不允许取消
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": "cancel_not_allowed"})
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "test-upstream", BaseURL: server.URL, ApiKey: "key", ApiSecret: "secret",
		Protocol: constants.ConnectionProtocolDujiaoNext,
	})
	if err != nil {
		t.Fatalf("create connection: %v", err)
	}
	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, constants.ProcurementStatusAccepted)
	db.Model(proc).Update("upstream_order_id", 999)

	svc := newTestProcurementService(db, connSvc)
	if err := svc.CancelManual(proc.ID); !errors.Is(err, procurementcontract.ErrUpstreamCancelRefused) {
		t.Fatalf("expected ErrUpstreamCancelRefused, got %v", err)
	}
	var reloaded ProcurementOrder
	db.First(&reloaded, proc.ID)
	if reloaded.Status != constants.ProcurementStatusAccepted {
		t.Fatalf("expected procurement to stay accepted, got %q", reloaded.Status)
	}
}

// 上游以非 200 + 错误码拒单（如余额不足）时按错误码判断，不可重试的直接拒绝，不反复打上游。
func TestSubmitToUpstream_HTTPErrorWithNonRetryableCode_Rejects(t *testing.T) {
	db := setupProcurementTestDB(t)
	order := createProcTestOrder(t, db, "PROC-HTTP402-001", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)
	pm := &mappingdomain.Mapping{ConnectionID: 1, LocalProductID: 1, UpstreamProductID: 101, IsActive: true}
	db.Create(pm)
	db.Create(&mappingdomain.SKUMapping{ProductMappingID: pm.ID, LocalSKUID: 1, UpstreamSKUID: 201, UpstreamIsActive: true})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusPaymentRequired)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": "insufficient_balance", "error_message": "balance not enough"})
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "test-upstream", BaseURL: server.URL,
		ApiKey: "key", ApiSecret: "secret", Protocol: constants.ConnectionProtocolDujiaoNext,
	})
	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, "pending")
	_ = newTestProcurementService(db, connSvc).SubmitToUpstream(proc.ID)

	var updated ProcurementOrder
	db.First(&updated, proc.ID)
	if updated.Status != constants.ProcurementStatusRejected || updated.RetryCount != 0 {
		t.Fatalf("expected rejected without retries, got status=%q retry_count=%d", updated.Status, updated.RetryCount)
	}
}

// 本地订单已退款时（如巡检补投历史积压单），不能再去上游下单扣款。
func TestSubmitToUpstream_LocalOrderRefunded_RejectsWithoutCallingUpstream(t *testing.T) {
	db := setupProcurementTestDB(t)
	order := createProcTestOrder(t, db, "PROC-REFUNDED-001", constants.OrderStatusRefunded, constants.FulfillmentTypeUpstream)
	pm := &mappingdomain.Mapping{ConnectionID: 1, LocalProductID: 1, UpstreamProductID: 101, IsActive: true}
	db.Create(pm)
	db.Create(&mappingdomain.SKUMapping{ProductMappingID: pm.ID, LocalSKUID: 1, UpstreamSKUID: 201, UpstreamIsActive: true})

	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "order_id": 999, "order_no": "UP-999"})
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "test-upstream", BaseURL: server.URL,
		ApiKey: "key", ApiSecret: "secret", Protocol: constants.ConnectionProtocolDujiaoNext,
	})
	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, "failed")
	if err := newTestProcurementService(db, connSvc).SubmitToUpstream(proc.ID); err != nil {
		t.Fatalf("SubmitToUpstream: %v", err)
	}

	var updated ProcurementOrder
	db.First(&updated, proc.ID)
	if called || updated.Status != constants.ProcurementStatusRejected {
		t.Fatalf("expected rejected without upstream call, got called=%v status=%q", called, updated.Status)
	}
}

// 下单响应回来前采购单已被回调推进或被管理员取消：不回退状态，但必须补记上游订单号供对账与退款同步。
func TestSubmitToUpstream_StatusChangedDuringRequest_KeepsStatusAndRecordsUpstreamOrder(t *testing.T) {
	for _, concurrent := range []string{constants.ProcurementStatusFulfilled, constants.ProcurementStatusCanceled} {
		t.Run(concurrent, func(t *testing.T) {
			db := setupProcurementTestDB(t)
			order := createProcTestOrder(t, db, "PROC-RACE-"+concurrent, constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
			pm := &mappingdomain.Mapping{ConnectionID: 1, LocalProductID: 1, UpstreamProductID: 101, IsActive: true}
			db.Create(pm)
			db.Create(&mappingdomain.SKUMapping{ProductMappingID: pm.ID, LocalSKUID: 1, UpstreamSKUID: 201, UpstreamIsActive: true})

			var procID uint
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				db.Model(&ProcurementOrder{}).Where("id = ?", procID).Update("status", concurrent)
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]any{"ok": true, "order_id": 999, "order_no": "UP-999", "amount": "50.00", "currency": "CNY"})
			}))
			defer server.Close()

			connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
			conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
				Name: "test-upstream", BaseURL: server.URL,
				ApiKey: "key", ApiSecret: "secret", Protocol: constants.ConnectionProtocolDujiaoNext,
			})
			procID = createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, "pending").ID
			if err := newTestProcurementService(db, connSvc).SubmitToUpstream(procID); err != nil {
				t.Fatalf("SubmitToUpstream: %v", err)
			}

			var updated ProcurementOrder
			db.First(&updated, procID)
			if updated.Status != concurrent || updated.UpstreamOrderID != 999 || updated.UpstreamOrderNo != "UP-999" {
				t.Fatalf("expected status=%q with upstream order recorded, got status=%q upstream_order_id=%d no=%q",
					concurrent, updated.Status, updated.UpstreamOrderID, updated.UpstreamOrderNo)
			}
		})
	}
}

type captureEnqueuer struct {
	mu           sync.Mutex
	submits      []uint
	pollDelays   []time.Duration
	submitDelays []time.Duration
}

func (c *captureEnqueuer) EnqueueSubmit(id uint, delay time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.submits = append(c.submits, id)
	c.submitDelays = append(c.submitDelays, delay)
	return nil
}

func (c *captureEnqueuer) EnqueuePoll(_ uint, delay time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pollDelays = append(c.pollDelays, delay)
	return nil
}

type captureNotifier struct {
	mu       sync.Mutex
	messages []string
}

func (n *captureNotifier) NotifyFailure(_ *procurementdomain.Order, msg string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.messages = append(n.messages, msg)
	return nil
}

type stubOperationResolver struct {
	spec *procurementcontract.OperationSpec
}

func (r *stubOperationResolver) ResolveForOrder(uint) (*procurementcontract.OperationSpec, bool, error) {
	if r.spec == nil {
		return nil, false, nil
	}
	return r.spec, true, nil
}

func TestSubmitToUpstream_IPDeepConcurrentLeasePreventsDoubleCharge(t *testing.T) {
	db := setupProcurementTestDB(t)
	order := createProcTestOrder(t, db, "IPD-CONC-001", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)

	var buyCalls atomic.Int32
	server := newMockIPDeepProcurementServer(t, "k1", "s1", func(path string, _ string) (bool, string, string, any) {
		if path == "/openApi/V2/PayOrder/MoneyBuyStaticIp" {
			buyCalls.Add(1)
			time.Sleep(50 * time.Millisecond)
			return true, "0", "Success", map[string]any{
				"OrderNo":     "IPD-ORD-100",
				"ReqOrderNo":  "IPD-CONC-001",
				"OrderStatus": 0,
			}
		}
		return false, "60001", "not found", nil
	})
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-conn", BaseURL: server.URL, ApiKey: "k1", ApiSecret: "s1",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2,
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	pm := &mappingdomain.Mapping{ConnectionID: conn.ID, LocalProductID: 1, UpstreamProductKey: "staticResidential:US:LAX", IsActive: true}
	db.Create(pm)
	db.Create(&mappingdomain.SKUMapping{
		ProductMappingID: pm.ID, LocalSKUID: 1, UpstreamIsActive: true, UpstreamStock: -1,
		UpstreamSpec: jsonmap.JSON{"area_code": "NA", "country_code": "US", "city_code": "LAX", "setmeal_id": "101", "native_type": 1, "mbps": 10},
	})

	queueCap := &captureEnqueuer{}
	orders := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	svc := procurementapp.NewService(procurementapp.Options{
		Repository:      procurementgormstore.New(db),
		Orders:          procurementorder.New(orders),
		ProductMappings: procurementmapping.NewProducts(mappinggormstore.NewMappingStore(db)),
		SKUMappings:     procurementmapping.NewSKUs(mappinggormstore.NewSKUMappingStore(db)),
		Connections:     procurementupstream.New(connSvc),
		Queue:           queueCap,
		OrderLifecycle:  procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
	})
	if err := svc.CreateForOrder(order.ID); err != nil {
		t.Fatalf("CreateForOrder: %v", err)
	}
	var proc ProcurementOrder
	db.Where("local_order_id = ?", order.ID).First(&proc)

	var wg sync.WaitGroup
	wg.Add(2)
	for i := 0; i < 2; i++ {
		go func() {
			defer wg.Done()
			_ = svc.SubmitToUpstream(proc.ID)
		}()
	}
	wg.Wait()

	if got := buyCalls.Load(); got != 1 {
		t.Fatalf("expected exactly 1 upstream buy call under concurrency, got %d", got)
	}
	db.First(&proc, proc.ID)
	if proc.Status != constants.ProcurementStatusAccepted || proc.UpstreamOrderNo != "IPD-ORD-100" || proc.ExternalReqNo != "IPD-CONC-001" {
		t.Fatalf("unexpected procurement state: %+v", proc)
	}
	if len(queueCap.pollDelays) != 1 || queueCap.pollDelays[0] != 5*time.Second {
		t.Fatalf("expected fast 5s initial poll for non-webhook protocol, got %v", queueCap.pollDelays)
	}
}

func TestSubmitToUpstream_IPDeepTimeoutReconcilesBeforeRetrying(t *testing.T) {
	db := setupProcurementTestDB(t)
	order := createProcTestOrder(t, db, "IPD-TIMEOUT-001", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)

	var buyCalls, infoCalls atomic.Int32
	server := newMockIPDeepProcurementServer(t, "k1", "s1", func(path string, _ string) (bool, string, string, any) {
		switch path {
		case "/openApi/V2/PayOrder/MoneyBuyStaticIp":
			buyCalls.Add(1)
			return false, "10001", "unexpected second buy", nil
		case "/openApi/V2/PayOrder/info":
			infoCalls.Add(1)
			return true, "0", "Success", map[string]any{
				"OrderNo":      "IPD-RECOVERED-1",
				"OrderStatus":  0,
				"OrderPrice":   "8.50",
				"SuccessCount": 0,
			}
		default:
			return false, "60001", "not found", nil
		}
	})
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-timeout", BaseURL: server.URL, ApiKey: "k1", ApiSecret: "s1",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2,
	})
	now := time.Now().Add(-3 * time.Minute)
	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, constants.ProcurementStatusSubmitted)
	db.Model(proc).Updates(map[string]any{"external_req_no": order.OrderNo, "submitted_at": &now})

	svc := newTestProcurementService(db, connSvc)
	if err := svc.SubmitToUpstream(proc.ID); err != nil {
		t.Fatalf("SubmitToUpstream reconcile failed: %v", err)
	}
	if buyCalls.Load() != 0 || infoCalls.Load() != 1 {
		t.Fatalf("expected reconcile probe without re-buy: buy=%d info=%d", buyCalls.Load(), infoCalls.Load())
	}
	var reloaded ProcurementOrder
	db.First(&reloaded, proc.ID)
	if reloaded.Status != constants.ProcurementStatusAccepted || reloaded.UpstreamOrderNo != "IPD-RECOVERED-1" {
		t.Fatalf("expected reconciled accepted order, got %+v", reloaded)
	}
}

func TestSubmitToUpstream_IPDeepTimeoutNotFoundRefusesBlindRebuy(t *testing.T) {
	db := setupProcurementTestDB(t)
	order := createProcTestOrder(t, db, "IPD-TIMEOUT-002", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)

	var buyCalls atomic.Int32
	server := newMockIPDeepProcurementServer(t, "k1", "s1", func(path string, _ string) (bool, string, string, any) {
		if path == "/openApi/V2/PayOrder/MoneyBuyStaticIp" {
			buyCalls.Add(1)
		}
		return false, "60001", "Data not found", nil
	})
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-timeout-notfound", BaseURL: server.URL, ApiKey: "k1", ApiSecret: "s1",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2,
	})
	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, constants.ProcurementStatusSubmitted)
	expiredLease := time.Now().Add(-3 * time.Minute)
	db.Model(proc).Updates(map[string]any{"external_req_no": order.OrderNo, "submitted_at": &expiredLease})
	notifier := &captureNotifier{}
	orders := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	svc := procurementapp.NewService(procurementapp.Options{
		Repository:     procurementgormstore.New(db),
		Orders:         procurementorder.New(orders),
		Connections:    procurementupstream.New(connSvc),
		OrderLifecycle: procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
		Notifications:  notifier,
	})

	if err := svc.SubmitToUpstream(proc.ID); err != nil {
		t.Fatalf("SubmitToUpstream: %v", err)
	}
	if buyCalls.Load() != 0 {
		t.Fatalf("non-idempotent provider must not blind-rebuy, got buyCalls=%d", buyCalls.Load())
	}
	var reloaded ProcurementOrder
	db.First(&reloaded, proc.ID)
	if reloaded.Status != constants.ProcurementStatusRejected || len(notifier.messages) != 1 {
		t.Fatalf("expected rejected + alert, got status=%q alerts=%v", reloaded.Status, notifier.messages)
	}
}

func TestSubmitToUpstream_LifecycleSwitchesAndRenewRouting(t *testing.T) {
	db := setupProcurementTestDB(t)
	falseVal := false
	trueVal := true

	var renewCalls atomic.Int32
	server := newMockIPDeepProcurementServer(t, "k1", "s1", func(path string, _ string) (bool, string, string, any) {
		if path == "/openApi/V2/PayOrder/MoneyRenewStaticIp" {
			renewCalls.Add(1)
			return true, "0", "Success", map[string]any{"OrderNo": "IPD-RENEW-9", "ReqOrderNo": "RENEW-ORD-1", "Status": 0}
		}
		return false, "60001", "not found", nil
	})
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	// 停新购、保续费连接
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-sunset", BaseURL: server.URL, ApiKey: "k1", ApiSecret: "s1",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &falseVal, AllowRenew: &trueVal,
	})

	// 1. 新购必须被拒绝
	buyOrder := createProcTestOrder(t, db, "BUY-BLOCKED-1", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
	pm := &mappingdomain.Mapping{ConnectionID: conn.ID, LocalProductID: 1, IsActive: true}
	db.Create(pm)
	db.Create(&mappingdomain.SKUMapping{ProductMappingID: pm.ID, LocalSKUID: 1, UpstreamSpec: jsonmap.JSON{"area_code": "NA", "country_code": "US", "city_code": "LAX", "setmeal_id": "101"}})
	buyProc := createTestProcurementOrder(t, db, conn.ID, buyOrder.ID, buyOrder.OrderNo, constants.ProcurementStatusPending)
	svc := newTestProcurementService(db, connSvc)
	if err := svc.SubmitToUpstream(buyProc.ID); err != nil {
		t.Fatalf("SubmitToUpstream blocked buy: %v", err)
	}
	var reloadedBuy ProcurementOrder
	db.First(&reloadedBuy, buyProc.ID)
	if reloadedBuy.Status != constants.ProcurementStatusRejected {
		t.Fatalf("expected new purchase rejected when allow_new_purchase=false, got %q", reloadedBuy.Status)
	}

	// 2. 续费通过 OperationResolver 路由到原连接并成功执行 MoneyRenewStaticIp
	renewOrder := createProcTestOrder(t, db, "RENEW-ORD-1", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
	orders := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	renewSvc := procurementapp.NewService(procurementapp.Options{
		Repository:      procurementgormstore.New(db),
		Orders:          procurementorder.New(orders),
		ProductMappings: procurementmapping.NewProducts(mappinggormstore.NewMappingStore(db)),
		SKUMappings:     procurementmapping.NewSKUs(mappinggormstore.NewSKUMappingStore(db)),
		Connections:     procurementupstream.New(connSvc),
		OrderLifecycle:  procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
		OperationResolver: &stubOperationResolver{spec: &procurementcontract.OperationSpec{
			ConnectionID:     conn.ID,
			ActionType:       constants.ProcurementActionRenew,
			ExpectedQuantity: 1,
			TargetSpec: jsonmap.JSON{
				"external_instance_ids": []string{"10001"},
				"provider_plan_id":      "101",
				"duration_days":         30,
			},
		}},
	})
	if err := renewSvc.CreateForOrder(renewOrder.ID); err != nil {
		t.Fatalf("CreateForOrder renew: %v", err)
	}
	var renewProc ProcurementOrder
	db.Where("local_order_id = ?", renewOrder.ID).First(&renewProc)
	if renewProc.ActionType != constants.ProcurementActionRenew || renewProc.ConnectionID != conn.ID {
		t.Fatalf("unexpected renew procurement: %+v", renewProc)
	}
	if err := renewSvc.SubmitToUpstream(renewProc.ID); err != nil {
		t.Fatalf("SubmitToUpstream renew: %v", err)
	}
	db.First(&renewProc, renewProc.ID)
	if renewCalls.Load() != 1 || renewProc.Status != constants.ProcurementStatusAccepted || renewProc.UpstreamOrderNo != "IPD-RENEW-9" {
		t.Fatalf("expected renew accepted, calls=%d proc=%+v", renewCalls.Load(), renewProc)
	}
}

type stubRenewExpireMinutes struct{}

func (stubRenewExpireMinutes) GetOrderPaymentExpireMinutes(defaultValue int) (int, error) {
	return defaultValue, nil
}

type stubRenewTimeoutQueue struct{}

func (stubRenewTimeoutQueue) EnqueueOrderTimeoutCancel(_ queue.OrderTimeoutCancelPayload, _ time.Duration) error {
	return nil
}

func TestRenewSubmitPrecheckBlocksPastCutoffAndRefunds(t *testing.T) {
	db := setupProcurementTestDB(t)
	if err := db.AutoMigrate(
		&userdomain.User{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&staticipdomain.Instance{},
		&staticipdomain.RenewPlan{},
		&staticipdomain.Operation{},
		&walletdomain.Account{},
		&walletdomain.Transaction{},
		&paymentdomain.Payment{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
		&settingsgormstore.SettingRecord{},
	); err != nil {
		t.Fatalf("automigrate r4 tables: %v", err)
	}

	var renewCalls atomic.Int32
	mockIPDeep := newMockIPDeepProcurementServer(t, "k-r4", "s-r4", func(path string, _ string) (bool, string, string, any) {
		if path == "/openApi/V2/PayOrder/MoneyRenewStaticIp" {
			renewCalls.Add(1)
			return true, "0", "Success", map[string]any{"OrderNo": "IPD-UNEXPECTED-RENEW", "Status": 0}
		}
		return false, "60001", "not found", nil
	})
	defer mockIPDeep.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-r4", BaseURL: mockIPDeep.URL, ApiKey: "k-r4", ApiSecret: "s-r4",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}

	buyer := &userdomain.User{
		Email:        "r4-buyer@example.com",
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := db.Create(buyer).Error; err != nil {
		t.Fatalf("create buyer: %v", err)
	}
	prod := &productdomain.Product{
		Slug:            "r4-static-ip",
		TitleJSON:       jsonmap.JSON{"zh-CN": "R4 Static IP"},
		PurchaseType:    constants.ProductPurchaseMember,
		FulfillmentType: constants.FulfillmentTypeUpstream,
		IsActive:        true,
	}
	if err := db.Create(prod).Error; err != nil {
		t.Fatalf("create product: %v", err)
	}
	sku := &productdomain.ProductSKU{
		ProductID:        prod.ID,
		SKUCode:          "R4-SKU-30D",
		PriceAmount:      money.FromDecimal(decimal.RequireFromString("58.00")),
		ManualStockTotal: constants.ManualStockUnlimited,
		IsActive:         true,
	}
	if err := db.Create(sku).Error; err != nil {
		t.Fatalf("create sku: %v", err)
	}

	staticIPStore := staticipgormstore.New(db)
	orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	staticIPSvc := staticipapp.NewService(staticipapp.Options{
		Instances:        staticIPStore,
		RenewPlans:       staticIPStore.RenewPlans(),
		Bindings:         staticIPStore,
		ProviderGateway:  staticipprovider.New(connSvc),
		OrderReader:      staticiporderreader.New(orderStore),
		CurrencyProvider: stubSupplyCurrencyProvider{currency: "CNY"},
		Operations:       staticIPStore,
		OrderCreator:     staticiporderadapter.New(staticIPStore, stubRenewExpireMinutes{}, 15, stubRenewTimeoutQueue{}),
	})

	planPrice := decimal.RequireFromString("58.00")
	plans, err := staticIPSvc.SaveRenewPlans(context.Background(), staticipcontract.SaveRenewPlansInput{
		ConnectionID:   conn.ID,
		LocalProductID: prod.ID,
		LocalSKUID:     sku.ID,
		SpecKey:        "r4_line:US:LAX:10m",
		RenewPlans:     []staticipdomain.RenewPlanInput{{ProviderPlanID: "30", Name: "30天", DurationDays: 30, PriceAmount: &planPrice}},
	})
	if err != nil || len(plans) != 1 {
		t.Fatalf("save renew plans: %v", err)
	}

	expireJustOutsideCutoff := time.Now().UTC().Add(12*time.Hour + 1*time.Minute).Truncate(time.Second)
	inst := &staticipdomain.Instance{
		UserID:             buyer.ID,
		OrderID:            100,
		OrderNo:            "INIT-R4",
		ProcurementOrderID: 100,
		ConnectionID:       conn.ID,
		ProviderProtocol:   constants.ConnectionProtocolIPDeep,
		LocalProductID:     prod.ID,
		LocalSKUID:         sku.ID,
		SpecKey:            "r4_line:US:LAX:10m",
		ExternalInstanceID: "88001",
		Status:             constants.StaticIPStatusExpiringSoon,
		ExpireAt:           &expireJustOutsideCutoff,
	}
	if err := staticIPStore.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
		t.Fatalf("seed instance: %v", err)
	}

	renewView, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      buyer.ID,
		InstanceIDs: []uint{inst.ID},
		RenewPlanID: plans[0].ID,
	})
	if err != nil {
		t.Fatalf("CreateRenewOrder 1m outside cutoff should succeed, got %v", err)
	}

	paidAt := time.Now()
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", renewView.OrderID).Updates(map[string]any{
		"status":  constants.OrderStatusPaid,
		"paid_at": &paidAt,
	}).Error; err != nil {
		t.Fatalf("mark renew order paid: %v", err)
	}

	walletStore := walletgormstore.New(db)
	walletSvc := walletapp.NewService(walletapp.Options{
		Repository:   walletStore,
		Transactions: walletStore,
	})
	refundSvc := orderrefund.New(
		orderStore,
		usergormstore.New(db),
		affiliateapp.NewService(affiliategormstore.New(db), nil, nil, nil, nil, nil),
		settingsapp.NewService(settingsgormstore.New(db)),
		walletSvc,
		paymentgormstore.New(db, "test-guest-credential-secret-with-32-bytes"),
	)
	refundSpy := &spyAutoRefundPort{
		refunder: orderwiring.NewAutoRefunder(orderStore, refundSvc),
	}
	notifier := &captureNotifier{}

	procSvc := procurementapp.NewService(procurementapp.Options{
		Repository:        procurementgormstore.New(db),
		Orders:            procurementorder.New(orderStore),
		ProductMappings:   procurementmapping.NewProducts(mappinggormstore.NewMappingStore(db)),
		SKUMappings:       procurementmapping.NewSKUs(mappinggormstore.NewSKUMappingStore(db)),
		Connections:       procurementupstream.New(connSvc),
		OrderLifecycle:    procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
		OperationResolver: staticIPSvc,
		OrderRefund:       refundSpy,
		Notifications:     notifier,
	})

	if err := procSvc.CreateForOrder(renewView.OrderID); err != nil {
		t.Fatalf("CreateForOrder: %v", err)
	}

	var proc ProcurementOrder
	if err := db.Where("local_order_id = ?", renewView.OrderID).First(&proc).Error; err != nil {
		t.Fatalf("load renew procurement: %v", err)
	}
	if proc.UpstreamSpec["earliest_expire_at"] != expireJustOutsideCutoff.Format(time.RFC3339) {
		t.Fatalf("expected snapshot earliest_expire_at=%s, got %+v", expireJustOutsideCutoff.Format(time.RFC3339), proc.UpstreamSpec)
	}

	crossedExpire := time.Now().UTC().Add(11*time.Hour + 58*time.Minute).Truncate(time.Second)
	proc.UpstreamSpec["earliest_expire_at"] = crossedExpire.Format(time.RFC3339)
	if err := db.Model(&proc).Update("upstream_spec", proc.UpstreamSpec).Error; err != nil {
		t.Fatalf("advance snapshot inside cutoff: %v", err)
	}

	if err := procSvc.SubmitToUpstream(proc.ID); err != nil {
		t.Fatalf("SubmitToUpstream blocked by cutoff should return nil, got %v", err)
	}
	if renewCalls.Load() != 0 {
		t.Fatalf("expected 0 upstream renew calls when past cutoff, got %d", renewCalls.Load())
	}

	db.First(&proc, proc.ID)
	if proc.Status != constants.ProcurementStatusFailedDefinitive {
		t.Fatalf("expected procurement status=%q, got %q", constants.ProcurementStatusFailedDefinitive, proc.Status)
	}
	wantRef := fmt.Sprintf("proc_order_refund:%d", proc.ID)
	if len(refundSpy.inputs) != 1 || refundSpy.inputs[0].Reference != wantRef {
		t.Fatalf("expected 1 auto-refund with ref %s, got %+v", wantRef, refundSpy.inputs)
	}
	if len(notifier.messages) != 1 {
		t.Fatalf("expected 1 failure alert, got %v", notifier.messages)
	}

	var reloadedOrder orderdomain.Order
	db.First(&reloadedOrder, renewView.OrderID)
	if reloadedOrder.Status != constants.OrderStatusRefunded || !reloadedOrder.RefundedAmount.Decimal.Equal(planPrice) {
		t.Fatalf("expected renew order refunded 58.00, got status=%q refunded=%s", reloadedOrder.Status, reloadedOrder.RefundedAmount.String())
	}
	acct, err := walletStore.GetAccountByUserID(buyer.ID)
	if err != nil || acct == nil || !acct.Balance.Decimal.Equal(planPrice) {
		t.Fatalf("expected buyer wallet credited 58.00, got acct=%+v err=%v", acct, err)
	}
}

func TestProcurementOutOfStockFailoverAndAtomicCircuitOpen(t *testing.T) {
	db := setupProcurementTestDB(t)
	if err := db.AutoMigrate(
		&userdomain.User{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&staticipdomain.Operation{},
		&staticipsupplydomain.ProductLine{},
		&staticipsupplydomain.SKURoute{},
		&walletdomain.Account{},
		&walletdomain.Transaction{},
		&paymentdomain.Payment{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
		&settingsgormstore.SettingRecord{},
	); err != nil {
		t.Fatalf("automigrate r6 tables: %v", err)
	}

	var (
		primaryCalls   atomic.Int32
		backupCalls    atomic.Int32
		backupOOS      atomic.Bool
		backupReqNosMu sync.Mutex
		backupReqNos   []string
	)
	primaryServer := newMockIPDeepProcurementServer(t, "k-pri", "s-pri", func(path string, _ string) (bool, string, string, any) {
		if path == "/openApi/V2/PayOrder/MoneyBuyStaticIp" {
			primaryCalls.Add(1)
			return false, "50012", "当前城市库存不足", nil
		}
		return false, "60001", "not found", nil
	})
	defer primaryServer.Close()

	backupServer := newMockIPDeepProcurementServer(t, "k-bak", "s-bak", func(path string, bizPlain string) (bool, string, string, any) {
		if path == "/openApi/V2/PayOrder/MoneyBuyStaticIp" {
			seq := backupCalls.Add(1)
			var req map[string]any
			_ = json.Unmarshal([]byte(bizPlain), &req)
			reqNo, _ := req["ReqOrderNo"].(string)
			backupReqNosMu.Lock()
			backupReqNos = append(backupReqNos, reqNo)
			backupReqNosMu.Unlock()
			if backupOOS.Load() {
				return false, "50012", "Selected city is Out of Stock", nil
			}
			return true, "0", "Success", map[string]any{
				"OrderNo":     fmt.Sprintf("IPD-BAK-%d", seq),
				"ReqOrderNo":  reqNo,
				"OrderStatus": 0,
			}
		}
		return false, "60001", "not found", nil
	})
	defer backupServer.Close()

	connRepo := siteconnectiongormstore.New(db)
	connSvc := siteconnectionapp.NewService(connRepo, "test-key", t.TempDir())
	trueVal := true
	connPrimary, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-primary", BaseURL: primaryServer.URL, ApiKey: "k-pri", ApiSecret: "s-pri",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.0, PriceMarkupPercent: 20,
		AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create primary conn: %v", err)
	}
	_ = connSvc.SetStatus(connPrimary.ID, constants.ConnectionStatusActive)

	connBackup, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-backup", BaseURL: backupServer.URL, ApiKey: "k-bak", ApiSecret: "s-bak",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.0, PriceMarkupPercent: 20,
		AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create backup conn: %v", err)
	}
	_ = connSvc.SetStatus(connBackup.ID, constants.ConnectionStatusActive)

	supplySvc, err := staticipsupplybootstrap.New(staticipsupplybootstrap.Dependencies{
		Repository:       staticipsupplygormstore.New(db),
		CurrencyProvider: stubSupplyCurrencyProvider{currency: "CNY"},
		Connections:      connSvc,
		ConnectionRepo:   connRepo,
	})
	if err != nil {
		t.Fatalf("init staticipsupply: %v", err)
	}

	line, err := supplySvc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_r6",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "静态住宅切流测试", "zh-TW": "靜態住宅切流測試", "en-US": "Failover Line"},
		Status:        staticipsupplydomain.ProductLineStatusActive,
	})
	if err != nil {
		t.Fatalf("create line: %v", err)
	}
	sku := &productdomain.ProductSKU{
		ProductID:        line.LocalProductID,
		SKUCode:          "US-LAX-10M-30D-R6",
		SpecValuesJSON:   jsonmap.JSON{"country_code": "US", "city_code": "LAX", "bandwidth_mbps": 10, "duration_days": 30, "renew_spec_key": "res_r6:US:LAX:10m"},
		PriceAmount:      money.FromDecimal(decimal.RequireFromString("68.00")),
		ManualStockTotal: constants.ManualStockUnlimited,
		IsActive:         true,
	}
	if err := db.Create(sku).Error; err != nil {
		t.Fatalf("create sku: %v", err)
	}

	priPrio := 10
	bakPrio := 20
	upPrice := decimal.RequireFromString("8.00")
	providerSpec := jsonmap.JSON{
		"proxy_type": "static_residential", "area_code": "NA", "country_code": "US",
		"city_code": "LAX", "setmeal_id": "30", "duration_days": 30, "native_type": 1, "mbps": 10, "protocol": "socks5",
	}
	primaryRoute, err := supplySvc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID: sku.ID, ConnectionID: connPrimary.ID, ProviderOfferKey: "ipdeep:pri:US:LAX:30",
		RenewSpecKey: "res_r6:US:LAX:10m", ProviderSpec: providerSpec,
		UpstreamPrice: &upPrice, UpstreamCurrency: "USD", Priority: &priPrio, RouteStatus: staticipsupplydomain.RouteStatusActive,
	})
	if err != nil {
		t.Fatalf("upsert primary route: %v", err)
	}
	if _, err := supplySvc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID: sku.ID, ConnectionID: connBackup.ID, ProviderOfferKey: "ipdeep:bak:US:LAX:30",
		RenewSpecKey: "res_r6:US:LAX:10m", ProviderSpec: providerSpec,
		UpstreamPrice: &upPrice, UpstreamCurrency: "USD", Priority: &bakPrio, RouteStatus: staticipsupplydomain.RouteStatusActive,
	}); err != nil {
		t.Fatalf("upsert backup route: %v", err)
	}

	buyer := &userdomain.User{
		Email:        "r6-buyer@example.com",
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := db.Create(buyer).Error; err != nil {
		t.Fatalf("create buyer: %v", err)
	}

	walletStore := walletgormstore.New(db)
	walletSvc := walletapp.NewService(walletapp.Options{
		Repository:   walletStore,
		Transactions: walletStore,
	})
	orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	refundSvc := orderrefund.New(
		orderStore,
		usergormstore.New(db),
		affiliateapp.NewService(affiliategormstore.New(db), nil, nil, nil, nil, nil),
		settingsapp.NewService(settingsgormstore.New(db)),
		walletSvc,
		paymentgormstore.New(db, "test-guest-credential-secret-with-32-bytes"),
	)
	refundSpy := &spyAutoRefundPort{
		refunder: orderwiring.NewAutoRefunder(orderStore, refundSvc),
	}
	queueCap := &captureEnqueuer{}
	notifier := &captureNotifier{}

	svc := procurementapp.NewService(procurementapp.Options{
		Repository:            procurementgormstore.New(db),
		Orders:                procurementorder.New(orderStore),
		ProductMappings:       procurementmapping.NewProducts(mappinggormstore.NewMappingStore(db)),
		SKUMappings:           procurementmapping.NewSKUs(mappinggormstore.NewSKUMappingStore(db)),
		Connections:           procurementupstream.New(connSvc),
		Queue:                 queueCap,
		OrderLifecycle:        procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
		PurchaseRouteResolver: testSupplyRouteAdapter{supply: supplySvc},
		OrderRefund:           refundSpy,
		Notifications:         notifier,
	})

	createOrder := func(orderNo string) *orderdomain.Order {
		t.Helper()
		paidAt := time.Now()
		amt := money.FromDecimal(decimal.RequireFromString("68.00"))
		ord := &orderdomain.Order{
			OrderNo: orderNo, UserID: buyer.ID, Status: constants.OrderStatusPaid,
			Currency: "CNY", OriginalAmount: amt, TotalAmount: amt, PaidAt: &paidAt,
		}
		if err := db.Create(ord).Error; err != nil {
			t.Fatalf("create order %s: %v", orderNo, err)
		}
		if err := db.Create(&orderdomain.OrderItem{
			OrderID: ord.ID, ProductID: line.LocalProductID, SKUID: sku.ID, Quantity: 1,
			FulfillmentType: constants.FulfillmentTypeUpstream,
			TitleJSON:       jsonmap.JSON{"zh-CN": "Failover IP"},
			UnitPrice:       amt, TotalPrice: amt,
		}).Error; err != nil {
			t.Fatalf("create order item %s: %v", orderNo, err)
		}
		return ord
	}

	for i := 1; i <= 3; i++ {
		ord := createOrder(fmt.Sprintf("DJ-R6-FAILOVER-%d", i))
		if err := svc.CreateForOrder(ord.ID); err != nil {
			t.Fatalf("CreateForOrder #%d: %v", i, err)
		}
		var proc ProcurementOrder
		if err := db.Where("local_order_id = ?", ord.ID).First(&proc).Error; err != nil {
			t.Fatalf("load proc #%d: %v", i, err)
		}
		if proc.ConnectionID != connPrimary.ID {
			t.Fatalf("order #%d expected initial primary conn=%d, got %d", i, connPrimary.ID, proc.ConnectionID)
		}
		if err := svc.SubmitToUpstream(proc.ID); err != nil {
			t.Fatalf("1st SubmitToUpstream #%d: %v", i, err)
		}
		db.First(&proc, proc.ID)
		wantReqNo := fmt.Sprintf("%s-r1", ord.OrderNo)
		if proc.Status != constants.ProcurementStatusPending || proc.ConnectionID != connBackup.ID ||
			proc.ExternalReqNo != wantReqNo || proc.SubmittedAt != nil || proc.RetryCount != 0 || proc.ErrorMessage != "" {
			t.Fatalf("order #%d unexpected post-failover proc state: %+v", i, proc)
		}

		if err := svc.SubmitToUpstream(proc.ID); err != nil {
			t.Fatalf("2nd SubmitToUpstream #%d: %v", i, err)
		}
		db.First(&proc, proc.ID)
		if proc.Status != constants.ProcurementStatusAccepted || proc.UpstreamOrderNo != fmt.Sprintf("IPD-BAK-%d", i) {
			t.Fatalf("order #%d expected accepted on backup, got status=%q up_no=%q", i, proc.Status, proc.UpstreamOrderNo)
		}
	}

	if primaryCalls.Load() != 3 || backupCalls.Load() != 3 {
		t.Fatalf("expected 3 primary calls and 3 backup calls, got pri=%d bak=%d", primaryCalls.Load(), backupCalls.Load())
	}
	if len(refundSpy.inputs) != 0 {
		t.Fatalf("expected 0 refunds when failover succeeded, got %+v", refundSpy.inputs)
	}
	backupReqNosMu.Lock()
	if len(backupReqNos) != 3 || backupReqNos[0] != "DJ-R6-FAILOVER-1-r1" {
		t.Fatalf("unexpected backup ReqOrderNos: %v", backupReqNos)
	}
	backupReqNosMu.Unlock()

	var reloadedPrimary staticipsupplydomain.SKURoute
	if err := db.First(&reloadedPrimary, primaryRoute.ID).Error; err != nil {
		t.Fatalf("reload primary route: %v", err)
	}
	if reloadedPrimary.ConsecutiveFailures != 3 || reloadedPrimary.RouteStatus != staticipsupplydomain.RouteStatusCircuitOpen || reloadedPrimary.CircuitOpenUntil == nil {
		t.Fatalf("expected primary route atomically circuit_open after 3 OOS failures, got %+v", reloadedPrimary)
	}

	backupOOS.Store(true)
	ord4 := createOrder("DJ-R6-ALL-OOS-4")
	if err := svc.CreateForOrder(ord4.ID); err != nil {
		t.Fatalf("CreateForOrder #4: %v", err)
	}
	var proc4 ProcurementOrder
	if err := db.Where("local_order_id = ?", ord4.ID).First(&proc4).Error; err != nil {
		t.Fatalf("load proc4: %v", err)
	}
	if proc4.ConnectionID != connBackup.ID {
		t.Fatalf("expected order #4 routed directly to backup %d while primary is circuit_open, got %d", connBackup.ID, proc4.ConnectionID)
	}

	if err := svc.SubmitToUpstream(proc4.ID); err != nil {
		t.Fatalf("SubmitToUpstream #4: %v", err)
	}
	db.First(&proc4, proc4.ID)
	if proc4.Status != constants.ProcurementStatusFailedDefinitive {
		t.Fatalf("expected proc4 status=%q when all routes OOS, got %q", constants.ProcurementStatusFailedDefinitive, proc4.Status)
	}
	wantRef4 := fmt.Sprintf("proc_order_refund:%d", proc4.ID)
	if len(refundSpy.inputs) != 1 || refundSpy.inputs[0].Reference != wantRef4 {
		t.Fatalf("expected 1 auto-refund for proc4 with ref %s, got %+v", wantRef4, refundSpy.inputs)
	}
	var reloadedOrd4 orderdomain.Order
	db.First(&reloadedOrd4, ord4.ID)
	if reloadedOrd4.Status != constants.OrderStatusRefunded || !reloadedOrd4.RefundedAmount.Decimal.Equal(decimal.RequireFromString("68.00")) {
		t.Fatalf("expected ord4 refunded 68.00, got status=%q refunded=%s", reloadedOrd4.Status, reloadedOrd4.RefundedAmount.String())
	}
	acct, err := walletStore.GetAccountByUserID(buyer.ID)
	if err != nil || acct == nil || !acct.Balance.Decimal.Equal(decimal.RequireFromString("68.00")) {
		t.Fatalf("expected buyer wallet balance 68.00, got acct=%+v err=%v", acct, err)
	}
}

func TestProcurementUncertainRejectedNeverAutoRefunds(t *testing.T) {
	db := setupProcurementTestDB(t)
	if err := db.AutoMigrate(
		&userdomain.User{},
		&walletdomain.Account{},
		&walletdomain.Transaction{},
		&paymentdomain.Payment{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
		&settingsgormstore.SettingRecord{},
	); err != nil {
		t.Fatalf("automigrate b5 tables: %v", err)
	}

	buyer := &userdomain.User{
		Email:        "b5-buyer@example.com",
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := db.Create(buyer).Error; err != nil {
		t.Fatalf("create buyer: %v", err)
	}

	walletStore := walletgormstore.New(db)
	walletSvc := walletapp.NewService(walletapp.Options{
		Repository:   walletStore,
		Transactions: walletStore,
	})
	orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	refundSvc := orderrefund.New(
		orderStore,
		usergormstore.New(db),
		affiliateapp.NewService(affiliategormstore.New(db), nil, nil, nil, nil, nil),
		settingsapp.NewService(settingsgormstore.New(db)),
		walletSvc,
		paymentgormstore.New(db, "test-guest-credential-secret-with-32-bytes"),
	)
	refundSpy := &spyAutoRefundPort{
		refunder: orderwiring.NewAutoRefunder(orderStore, refundSvc),
	}

	createPaidMemberOrder := func(orderNo string) *orderdomain.Order {
		t.Helper()
		paidAt := time.Now()
		amt := money.FromDecimal(decimal.RequireFromString("100.00"))
		ord := &orderdomain.Order{
			OrderNo: orderNo, UserID: buyer.ID, Status: constants.OrderStatusPaid,
			Currency: "CNY", OriginalAmount: amt, TotalAmount: amt, PaidAt: &paidAt,
		}
		if err := db.Create(ord).Error; err != nil {
			t.Fatalf("create order %s: %v", orderNo, err)
		}
		if err := db.Create(&orderdomain.OrderItem{
			OrderID: ord.ID, ProductID: 1, SKUID: 1, Quantity: 1,
			FulfillmentType: constants.FulfillmentTypeUpstream,
			TitleJSON:       jsonmap.JSON{"zh-CN": "B5 Item"},
			UnitPrice:       amt, TotalPrice: amt,
		}).Error; err != nil {
			t.Fatalf("create item %s: %v", orderNo, err)
		}
		return ord
	}

	ipdeepNotFoundServer := newMockIPDeepProcurementServer(t, "k-b5", "s-b5", func(_ string, _ string) (bool, string, string, any) {
		return false, "60001", "Data not found", nil
	})
	defer ipdeepNotFoundServer.Close()

	var nextErrCode atomic.Value
	nextErrCode.Store("insufficient_balance")
	dujiaoServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		code := nextErrCode.Load().(string)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":            false,
			"error_code":    code,
			"error_message": code,
		})
	}))
	defer dujiaoServer.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	connIPDeep, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "b5-ipdeep", BaseURL: ipdeepNotFoundServer.URL, ApiKey: "k-b5", ApiSecret: "s-b5",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2,
	})
	connDujiao, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "b5-dujiao", BaseURL: dujiaoServer.URL, ApiKey: "k", ApiSecret: "s",
		Protocol: constants.ConnectionProtocolDujiaoNext, RetryMax: 2,
	})
	pm := &mappingdomain.Mapping{ConnectionID: connDujiao.ID, LocalProductID: 1, UpstreamProductID: 101, IsActive: true}
	db.Create(pm)
	db.Create(&mappingdomain.SKUMapping{ProductMappingID: pm.ID, LocalSKUID: 1, UpstreamSKUID: 201, UpstreamIsActive: true})

	svc := procurementapp.NewService(procurementapp.Options{
		Repository:      procurementgormstore.New(db),
		Orders:          procurementorder.New(orderStore),
		ProductMappings: procurementmapping.NewProducts(mappinggormstore.NewMappingStore(db)),
		SKUMappings:     procurementmapping.NewSKUs(mappinggormstore.NewSKUMappingStore(db)),
		Connections:     procurementupstream.New(connSvc),
		OrderLifecycle:  procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
		OrderRefund:     refundSpy,
		Notifications:   &captureNotifier{},
	})

	ord1 := createPaidMemberOrder("DJ-B5-TIMEOUT-1")
	proc1 := createTestProcurementOrder(t, db, connIPDeep.ID, ord1.ID, ord1.OrderNo, constants.ProcurementStatusSubmitted)
	expiredLease := time.Now().Add(-3 * time.Minute)
	db.Model(proc1).Updates(map[string]any{"external_req_no": ord1.OrderNo, "submitted_at": &expiredLease})
	if err := svc.SubmitToUpstream(proc1.ID); err != nil {
		t.Fatalf("SubmitToUpstream timeout miss: %v", err)
	}
	db.First(proc1, proc1.ID)
	if proc1.Status != constants.ProcurementStatusRejected {
		t.Fatalf("case 1 expected rejected, got %q", proc1.Status)
	}

	ord2 := createPaidMemberOrder("DJ-B5-BALANCE-2")
	proc2 := createTestProcurementOrder(t, db, connDujiao.ID, ord2.ID, ord2.OrderNo, constants.ProcurementStatusPending)
	_ = svc.SubmitToUpstream(proc2.ID)
	db.First(proc2, proc2.ID)
	if proc2.Status != constants.ProcurementStatusRejected {
		t.Fatalf("case 2 insufficient_balance expected rejected, got %q", proc2.Status)
	}

	nextErrCode.Store("server_error")
	ord3 := createPaidMemberOrder("DJ-B5-EXHAUST-3")
	proc3 := createTestProcurementOrder(t, db, connDujiao.ID, ord3.ID, ord3.OrderNo, constants.ProcurementStatusFailed)
	db.Model(proc3).Update("retry_count", 2)
	_ = svc.SubmitToUpstream(proc3.ID)
	db.First(proc3, proc3.ID)
	if proc3.Status != constants.ProcurementStatusRejected {
		t.Fatalf("case 3 retry exhaustion expected rejected, got %q", proc3.Status)
	}

	if len(refundSpy.inputs) != 0 {
		t.Fatalf("B5 violation: uncertain/rejected orders triggered %d refund calls: %+v", len(refundSpy.inputs), refundSpy.inputs)
	}
	if acct, _ := walletStore.GetAccountByUserID(buyer.ID); acct != nil && !acct.Balance.Decimal.IsZero() {
		t.Fatalf("B5 violation: buyer wallet was unexpectedly credited %s", acct.Balance.String())
	}
}

func TestProcurementPartialDeliveryStaysRejectedPerN2Option1(t *testing.T) {
	db := setupProcurementTestDB(t)
	if err := db.AutoMigrate(
		&userdomain.User{},
		&walletdomain.Account{},
		&walletdomain.Transaction{},
		&paymentdomain.Payment{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
		&settingsgormstore.SettingRecord{},
	); err != nil {
		t.Fatalf("automigrate n2 tables: %v", err)
	}

	buyer := &userdomain.User{
		Email:        "n2-buyer@example.com",
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := db.Create(buyer).Error; err != nil {
		t.Fatalf("create buyer: %v", err)
	}
	paidAt := time.Now()
	amt := money.FromDecimal(decimal.RequireFromString("120.00"))
	ord := &orderdomain.Order{
		OrderNo: "DJ-N2-PARTIAL-1", UserID: buyer.ID, Status: constants.OrderStatusFulfilling,
		Currency: "CNY", OriginalAmount: amt, TotalAmount: amt, PaidAt: &paidAt,
	}
	if err := db.Create(ord).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}

	server := newMockIPDeepProcurementServer(t, "k-n2", "s-n2", func(_ string, _ string) (bool, string, string, any) {
		return true, "0", "Success", map[string]any{
			"OrderNo":      "IPD-N2-PARTIAL-1",
			"OrderStatus":  1,
			"OrderPrice":   "8.00",
			"SuccessCount": 1,
			"IpInfos": []map[string]any{
				{"InstanceId": 61001, "Host": "h1.test", "Ip": "198.51.100.1", "Port": "1080", "UserName": "u1", "Password": "p1", "Protocol": "socks5", "Status": 1},
				{"InstanceId": 61002, "Status": 3},
			},
		}
	})
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-n2", BaseURL: server.URL, ApiKey: "k-n2", ApiSecret: "s-n2",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2,
	})
	proc := createTestProcurementOrder(t, db, conn.ID, ord.ID, ord.OrderNo, constants.ProcurementStatusAccepted)
	db.Model(proc).Updates(map[string]any{
		"upstream_order_no": "IPD-N2-PARTIAL-1",
		"external_req_no":   ord.OrderNo,
		"expected_quantity": 2,
	})

	walletStore := walletgormstore.New(db)
	walletSvc := walletapp.NewService(walletapp.Options{
		Repository:   walletStore,
		Transactions: walletStore,
	})
	orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	refundSvc := orderrefund.New(
		orderStore,
		usergormstore.New(db),
		affiliateapp.NewService(affiliategormstore.New(db), nil, nil, nil, nil, nil),
		settingsapp.NewService(settingsgormstore.New(db)),
		walletSvc,
		paymentgormstore.New(db, "test-guest-credential-secret-with-32-bytes"),
	)
	refundSpy := &spyAutoRefundPort{
		refunder: orderwiring.NewAutoRefunder(orderStore, refundSvc),
	}
	notifier := &captureNotifier{}

	svc := procurementapp.NewService(procurementapp.Options{
		Repository:     procurementgormstore.New(db),
		Orders:         procurementorder.New(orderStore),
		Connections:    procurementupstream.New(connSvc),
		OrderLifecycle: procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
		OrderRefund:    refundSpy,
		Notifications:  notifier,
	})

	if err := svc.PollUpstreamStatus(proc.ID); err != nil {
		t.Fatalf("PollUpstreamStatus partial: %v", err)
	}

	var updatedProc ProcurementOrder
	db.First(&updatedProc, proc.ID)
	if updatedProc.Status != constants.ProcurementStatusPartiallyRefunded || updatedProc.DeliveredQuantity != 1 {
		t.Fatalf("expected partially_refunded with delivered_quantity=1, got status=%q delivered=%d", updatedProc.Status, updatedProc.DeliveredQuantity)
	}
	if len(refundSpy.inputs) != 1 || refundSpy.inputs[0].FailedCount != 1 || refundSpy.inputs[0].TotalCount != 2 {
		t.Fatalf("expected 1 proportional auto-refund for 1/2 failed, got %+v", refundSpy.inputs)
	}
	if len(notifier.messages) != 1 {
		t.Fatalf("expected 1 partial provisioning alert, got %v", notifier.messages)
	}
	var fulfillmentRecord fulfillmentdomain.Fulfillment
	if err := db.Where("order_id = ?", ord.ID).First(&fulfillmentRecord).Error; err != nil {
		t.Fatalf("expected partial delivery to persist succeeded IP fulfillment, err=%v", err)
	}
	var updatedOrder orderdomain.Order
	if err := db.First(&updatedOrder, ord.ID).Error; err != nil {
		t.Fatalf("reload order: %v", err)
	}
	if updatedOrder.Status != constants.OrderStatusPartiallyRefunded || !updatedOrder.RefundedAmount.Decimal.Equal(decimal.RequireFromString("60.00")) {
		t.Fatalf("expected local order partially_refunded with refunded_amount=60.00, got status=%q refunded=%s", updatedOrder.Status, updatedOrder.RefundedAmount.String())
	}
	account, err := walletSvc.GetAccount(buyer.ID)
	if err != nil {
		t.Fatalf("load buyer wallet: %v", err)
	}
	if !account.Balance.Decimal.Equal(decimal.RequireFromString("60.00")) {
		t.Fatalf("expected buyer wallet credited 60.00, got %s", account.Balance.String())
	}
}

type recordedOperationTermination struct {
	LocalOrderID uint
	Status       string
	Reason       string
}

type recordingOperationTerminationHook struct {
	mu      sync.Mutex
	records []recordedOperationTermination
}

func (h *recordingOperationTerminationHook) MarkOperationTerminatedByOrderID(localOrderID uint, status, reason string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = append(h.records, recordedOperationTermination{
		LocalOrderID: localOrderID,
		Status:       status,
		Reason:       reason,
	})
	return nil
}

func (h *recordingOperationTerminationHook) snapshot() []recordedOperationTermination {
	h.mu.Lock()
	defer h.mu.Unlock()
	cp := make([]recordedOperationTermination, len(h.records))
	copy(cp, h.records)
	return cp
}

func TestSubmitToUpstream_OperationConflict_FailsDefinitiveRefundsWithoutCallingUpstream(t *testing.T) {
	db := setupProcurementTestDB(t)
	if err := db.AutoMigrate(
		&userdomain.User{},
		&walletdomain.Account{},
		&walletdomain.Transaction{},
		&paymentdomain.Payment{},
		&orderdomain.OrderRefundRecord{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
		&settingsgormstore.SettingRecord{},
	); err != nil {
		t.Fatalf("automigrate conflict tables: %v", err)
	}

	buyer := &userdomain.User{
		Email:        "conflict-buyer@example.com",
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := db.Create(buyer).Error; err != nil {
		t.Fatalf("create buyer: %v", err)
	}
	paidAt := time.Now()
	amt := money.FromDecimal(decimal.RequireFromString("58.00"))
	ord := &orderdomain.Order{
		OrderNo: "DJ-OP-CONFLICT-1", UserID: buyer.ID, Status: constants.OrderStatusPaid,
		Currency: "CNY", OriginalAmount: amt, TotalAmount: amt, PaidAt: &paidAt,
	}
	if err := db.Create(ord).Error; err != nil {
		t.Fatalf("create order: %v", err)
	}

	var upstreamCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-conflict", BaseURL: server.URL, ApiKey: "k-cf", ApiSecret: "s-cf",
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
	})
	if err != nil {
		t.Fatalf("create conn: %v", err)
	}
	proc := &ProcurementOrder{
		ConnectionID:     conn.ID,
		LocalOrderID:     ord.ID,
		LocalOrderNo:     ord.OrderNo,
		ExternalReqNo:    ord.OrderNo,
		ActionType:       constants.ProcurementActionRenew,
		ExpectedQuantity: 1,
		UpstreamSpec: jsonmap.JSON{
			"operation_conflict":        true,
			"operation_conflict_reason": "target static ip already occupied by another pending operation",
		},
		Status:          constants.ProcurementStatusPending,
		LocalSellAmount: amt,
		Currency:        "CNY",
		TraceID:         "trace-conflict-1",
	}
	if err := db.Create(proc).Error; err != nil {
		t.Fatalf("create proc: %v", err)
	}

	walletStore := walletgormstore.New(db)
	walletSvc := walletapp.NewService(walletapp.Options{
		Repository:   walletStore,
		Transactions: walletStore,
	})
	orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	refundSvc := orderrefund.New(
		orderStore,
		usergormstore.New(db),
		affiliateapp.NewService(affiliategormstore.New(db), nil, nil, nil, nil, nil),
		settingsapp.NewService(settingsgormstore.New(db)),
		walletSvc,
		paymentgormstore.New(db, "test-guest-credential-secret-with-32-bytes"),
	)
	termHook := &recordingOperationTerminationHook{}
	svc := procurementapp.NewService(procurementapp.Options{
		Repository:               procurementgormstore.New(db),
		Orders:                   procurementorder.New(orderStore),
		Connections:              procurementupstream.New(connSvc),
		OrderLifecycle:           procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
		OrderRefund:              &spyAutoRefundPort{refunder: orderwiring.NewAutoRefunder(orderStore, refundSvc)},
		OperationTerminationHook: termHook,
	})

	if err := svc.SubmitToUpstream(proc.ID); err != nil {
		t.Fatalf("SubmitToUpstream conflict returned error: %v", err)
	}
	if upstreamCalls.Load() != 0 {
		t.Fatalf("operation_conflict must never call upstream, got %d calls", upstreamCalls.Load())
	}

	var updatedProc ProcurementOrder
	if err := db.First(&updatedProc, proc.ID).Error; err != nil {
		t.Fatalf("reload proc: %v", err)
	}
	if updatedProc.Status != constants.ProcurementStatusFailedDefinitive {
		t.Fatalf("expected procurement status %q, got %q", constants.ProcurementStatusFailedDefinitive, updatedProc.Status)
	}

	acc, err := walletSvc.GetAccount(buyer.ID)
	if err != nil {
		t.Fatalf("load wallet account: %v", err)
	}
	if !acc.Balance.Decimal.Equal(decimal.RequireFromString("58.00")) {
		t.Fatalf("expected wallet refund 58.00, got %s", acc.Balance.String())
	}

	hooks := termHook.snapshot()
	if len(hooks) != 1 || hooks[0].LocalOrderID != ord.ID || hooks[0].Status != constants.StaticIPOperationStatusFailed {
		t.Fatalf("expected termination hook failed for order %d, got %+v", ord.ID, hooks)
	}
}

func TestSubmitToUpstream_TerminalFailuresAndManualCancelNotifyOperationTerminationHook(t *testing.T) {
	t.Run("renew_cutoff_failed_definitive_notifies_failed", func(t *testing.T) {
		db := setupProcurementTestDB(t)
		ord := createProcTestOrder(t, db, "PROC-HOOK-CUTOFF", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
		db.Model(ord).Update("user_id", uint(88))

		connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
		trueVal := true
		conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
			Name: "cutoff-conn", BaseURL: "http://127.0.0.1:1", ApiKey: "k", ApiSecret: "s",
			Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
		})
		expSoon := time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
		proc := &ProcurementOrder{
			ConnectionID:     conn.ID,
			LocalOrderID:     ord.ID,
			LocalOrderNo:     ord.OrderNo,
			ExternalReqNo:    ord.OrderNo,
			ActionType:       constants.ProcurementActionRenew,
			ExpectedQuantity: 1,
			UpstreamSpec: jsonmap.JSON{
				"earliest_expire_at":     expSoon,
				"renew_cutoff_minutes":   720,
				"supports_expired_renew": false,
			},
			Status:  constants.ProcurementStatusPending,
			TraceID: "trace-cutoff-hook",
		}
		db.Create(proc)

		termHook := &recordingOperationTerminationHook{}
		orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
		svc := procurementapp.NewService(procurementapp.Options{
			Repository:               procurementgormstore.New(db),
			Orders:                   procurementorder.New(orderStore),
			Connections:              procurementupstream.New(connSvc),
			OperationTerminationHook: termHook,
		})
		if err := svc.SubmitToUpstream(proc.ID); err != nil {
			t.Fatalf("SubmitToUpstream cutoff: %v", err)
		}
		hooks := termHook.snapshot()
		if len(hooks) != 1 || hooks[0].LocalOrderID != ord.ID || hooks[0].Status != constants.StaticIPOperationStatusFailed {
			t.Fatalf("expected failed termination hook, got %+v", hooks)
		}
	})

	t.Run("non_retryable_rejected_notifies_failed", func(t *testing.T) {
		db := setupProcurementTestDB(t)
		ord := createProcTestOrder(t, db, "PROC-HOOK-REJECT", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
		pm := &mappingdomain.Mapping{ConnectionID: 1, LocalProductID: 1, UpstreamProductID: 101, IsActive: true}
		db.Create(pm)
		sm := &mappingdomain.SKUMapping{ProductMappingID: pm.ID, LocalSKUID: 1, UpstreamSKUID: 201, UpstreamIsActive: true}
		db.Create(sm)

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":            false,
				"error_code":    "unauthorized",
				"error_message": "bad token",
			})
		}))
		defer server.Close()

		connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
		conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
			Name: "reject-conn", BaseURL: server.URL, ApiKey: "k", ApiSecret: "s",
			Protocol: constants.ConnectionProtocolDujiaoNext,
		})
		proc := createTestProcurementOrder(t, db, conn.ID, ord.ID, ord.OrderNo, constants.ProcurementStatusPending)
		termHook := &recordingOperationTerminationHook{}
		orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
		svc := procurementapp.NewService(procurementapp.Options{
			Repository:               procurementgormstore.New(db),
			Orders:                   procurementorder.New(orderStore),
			ProductMappings:          procurementmapping.NewProducts(mappinggormstore.NewMappingStore(db)),
			SKUMappings:              procurementmapping.NewSKUs(mappinggormstore.NewSKUMappingStore(db)),
			Connections:              procurementupstream.New(connSvc),
			OperationTerminationHook: termHook,
		})
		_ = svc.SubmitToUpstream(proc.ID)
		hooks := termHook.snapshot()
		if len(hooks) != 1 || hooks[0].LocalOrderID != ord.ID || hooks[0].Status != constants.StaticIPOperationStatusFailed {
			t.Fatalf("expected failed termination hook on reject, got %+v", hooks)
		}
	})

	t.Run("manual_cancel_notifies_canceled", func(t *testing.T) {
		db := setupProcurementTestDB(t)
		ord := createProcTestOrder(t, db, "PROC-HOOK-MCANCEL", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
		proc := createTestProcurementOrder(t, db, 1, ord.ID, ord.OrderNo, constants.ProcurementStatusPending)
		termHook := &recordingOperationTerminationHook{}
		orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
		svc := procurementapp.NewService(procurementapp.Options{
			Repository:               procurementgormstore.New(db),
			Orders:                   procurementorder.New(orderStore),
			OperationTerminationHook: termHook,
		})
		if err := svc.CancelManual(proc.ID); err != nil {
			t.Fatalf("CancelManual: %v", err)
		}
		hooks := termHook.snapshot()
		if len(hooks) != 1 || hooks[0].LocalOrderID != ord.ID || hooks[0].Status != constants.StaticIPOperationStatusCanceled {
			t.Fatalf("expected canceled termination hook on CancelManual, got %+v", hooks)
		}
	})
}

func TestSubmitToUpstream_ChangeBandwidthFlowConcurrencyGuardAndRefunds(t *testing.T) {
	setupEnv := func(t *testing.T, handler func(path string, bizPlain string) (bool, string, string, any)) (
		*gorm.DB,
		*staticipapp.Service,
		*procurementapp.Service,
		*walletgormstore.Store,
		*userdomain.User,
		*staticipdomain.Instance,
		*httptest.Server,
	) {
		t.Helper()
		db := setupProcurementTestDB(t)
		if err := db.AutoMigrate(
			&userdomain.User{},
			&productdomain.Product{},
			&productdomain.ProductSKU{},
			&staticipdomain.Instance{},
			&staticipdomain.RenewPlan{},
			&staticipdomain.Operation{},
			&walletdomain.Account{},
			&walletdomain.Transaction{},
			&paymentdomain.Payment{},
			&affiliatedomain.Profile{},
			&affiliatedomain.Commission{},
			&affiliatedomain.WithdrawRequest{},
			&settingsgormstore.SettingRecord{},
		); err != nil {
			t.Fatalf("automigrate change_bandwidth tables: %v", err)
		}

		mockServer := newMockIPDeepProcurementServer(t, "k-bw", "s-bw", handler)
		connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
		trueVal := true
		conn, err := connSvc.Create(siteconnectionapp.CreateInput{
			Name: "ipdeep-bw-test", BaseURL: mockServer.URL, ApiKey: "k-bw", ApiSecret: "s-bw",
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

		buyer := &userdomain.User{
			Email: fmt.Sprintf("bw-buyer-%d@example.com", time.Now().UnixNano()), PasswordHash: "hash",
			Status: constants.UserStatusActive, CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}
		if err := db.Create(buyer).Error; err != nil {
			t.Fatalf("create buyer: %v", err)
		}
		prod := &productdomain.Product{
			Slug: fmt.Sprintf("bw-prod-%d", time.Now().UnixNano()), TitleJSON: jsonmap.JSON{"zh-CN": "Static IP"},
			PurchaseType: constants.ProductPurchaseMember, FulfillmentType: constants.FulfillmentTypeUpstream, IsActive: true,
		}
		db.Create(prod)
		sku := &productdomain.ProductSKU{
			ProductID: prod.ID, SKUCode: "BW-10M-30D", PriceAmount: money.FromDecimal(decimal.RequireFromString("40.00")),
			ManualStockTotal: constants.ManualStockUnlimited, IsActive: true,
		}
		db.Create(sku)
		db.Create(&staticipdomain.RenewPlan{
			ConnectionID: conn.ID, LocalProductID: prod.ID, LocalSKUID: 0,
			SpecKey: "bw_line:US:LAX:20m", ProviderPlanID: "30", Name: "30天 20M",
			DurationDays: 30, PriceAmount: money.FromDecimal(decimal.RequireFromString("75.00")), Currency: "CNY", IsActive: true,
		})

		exp := time.Now().UTC().Add(15 * 24 * time.Hour)
		inst := &staticipdomain.Instance{
			UserID: buyer.ID, OrderID: 1, OrderNo: "INIT-BW", ProcurementOrderID: 1,
			ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
			LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "bw_line:US:LAX:10m",
			ExternalInstanceID: "88100", Status: constants.StaticIPStatusActive, Mbps: 10, ExpireAt: &exp,
		}
		staticIPStore := staticipgormstore.New(db)
		if err := staticIPStore.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
			t.Fatalf("seed inst: %v", err)
		}

		orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
		staticIPSvc := staticipapp.NewService(staticipapp.Options{
			Instances:        staticIPStore,
			RenewPlans:       staticIPStore.RenewPlans(),
			Bindings:         staticIPStore,
			ProviderGateway:  staticipprovider.New(connSvc),
			OrderReader:      staticiporderreader.New(orderStore),
			CurrencyProvider: stubSupplyCurrencyProvider{currency: "CNY"},
			Operations:       staticIPStore,
			OrderCreator:     staticiporderadapter.New(staticIPStore, stubRenewExpireMinutes{}, 15, stubRenewTimeoutQueue{}),
		})

		walletStore := walletgormstore.New(db)
		walletSvc := walletapp.NewService(walletapp.Options{Repository: walletStore, Transactions: walletStore})
		refundSvc := orderrefund.New(
			orderStore,
			usergormstore.New(db),
			affiliateapp.NewService(affiliategormstore.New(db), nil, nil, nil, nil, nil),
			settingsapp.NewService(settingsgormstore.New(db)),
			walletSvc,
			paymentgormstore.New(db, "test-guest-credential-secret-with-32-bytes"),
		)
		procSvc := procurementapp.NewService(procurementapp.Options{
			Repository:               procurementgormstore.New(db),
			Orders:                   procurementorder.New(orderStore),
			ProductMappings:          procurementmapping.NewProducts(mappinggormstore.NewMappingStore(db)),
			SKUMappings:              procurementmapping.NewSKUs(mappinggormstore.NewSKUMappingStore(db)),
			Connections:              procurementupstream.New(connSvc),
			OrderLifecycle:           procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
			FulfillmentHook:          staticIPSvc,
			OperationResolver:        staticIPSvc,
			OperationTerminationHook: staticIPSvc,
			OrderRefund:              &spyAutoRefundPort{refunder: orderwiring.NewAutoRefunder(orderStore, refundSvc)},
			Notifications:            &captureNotifier{},
		})
		return db, staticIPSvc, procSvc, walletStore, buyer, inst, mockServer
	}

	t.Run("change_bandwidth_calls_upstream_without_create_order_or_sqlite_lock", func(t *testing.T) {
		var buyCalls, bwCalls atomic.Int32
		inHTTP := make(chan struct{})
		db, staticIPSvc, procSvc, _, buyer, inst, server := setupEnv(t, func(path string, bizPlain string) (bool, string, string, any) {
			switch path {
			case "/openApi/V2/PayOrder/MoneyBuyStaticIp":
				buyCalls.Add(1)
				return false, "40007", "must not call CreateOrder", nil
			case "/openApi/V2/PayOrder/MoneyChangeBandWidth":
				bwCalls.Add(1)
				close(inHTTP)
				time.Sleep(100 * time.Millisecond)
				var req map[string]any
				_ = json.Unmarshal([]byte(bizPlain), &req)
				return true, "0", "Success", map[string]any{
					"OrderNo":    "IPD-BW-OK-1",
					"ReqOrderNo": req["ReqOrderNo"],
					"Status":     0,
				}
			default:
				return false, "60001", "not found", nil
			}
		})
		defer server.Close()

		created, err := staticIPSvc.CreateBandwidthChangeOrder(context.Background(), staticipcontract.CreateBandwidthChangeOrderInput{
			UserID: buyer.ID, InstanceID: inst.ID, TargetMbps: 20,
		})
		if err != nil {
			t.Fatalf("CreateBandwidthChangeOrder: %v", err)
		}
		paidAt := time.Now().UTC()
		db.Model(&orderdomain.Order{}).Where("id = ?", created.OrderID).Updates(map[string]any{"status": constants.OrderStatusPaid, "paid_at": &paidAt})
		if err := procSvc.CreateForOrder(created.OrderID); err != nil {
			t.Fatalf("CreateForOrder: %v", err)
		}
		var proc ProcurementOrder
		db.Where("local_order_id = ?", created.OrderID).First(&proc)

		var concurrentWriteErr error
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-inHTTP
			concurrentWriteErr = db.Model(&userdomain.User{}).Where("id = ?", buyer.ID).Update("updated_at", time.Now().UTC()).Error
		}()

		if err := procSvc.SubmitToUpstream(proc.ID); err != nil {
			t.Fatalf("SubmitToUpstream: %v", err)
		}
		wg.Wait()
		if concurrentWriteErr != nil {
			t.Fatalf("concurrent SQLite write during 100ms upstream HTTP failed: %v", concurrentWriteErr)
		}
		if buyCalls.Load() != 0 || bwCalls.Load() != 1 {
			t.Fatalf("expected buyCalls=0 bwCalls=1, got buy=%d bw=%d", buyCalls.Load(), bwCalls.Load())
		}
		db.First(&proc, proc.ID)
		if proc.Status != constants.ProcurementStatusAccepted || proc.UpstreamOrderNo != "IPD-BW-OK-1" {
			t.Fatalf("expected accepted IPD-BW-OK-1, got status=%q upstream=%q", proc.Status, proc.UpstreamOrderNo)
		}
	})

	t.Run("already_satisfied_interception_refunds_wallet_and_clears_pending_lock", func(t *testing.T) {
		var upstreamCalls atomic.Int32
		db, staticIPSvc, procSvc, walletStore, buyer, inst, server := setupEnv(t, func(path string, _ string) (bool, string, string, any) {
			upstreamCalls.Add(1)
			return false, "40007", "must not call upstream when already satisfied", nil
		})
		defer server.Close()

		created, err := staticIPSvc.CreateBandwidthChangeOrder(context.Background(), staticipcontract.CreateBandwidthChangeOrderInput{
			UserID: buyer.ID, InstanceID: inst.ID, TargetMbps: 20,
		})
		if err != nil {
			t.Fatalf("CreateBandwidthChangeOrder: %v", err)
		}
		db.Model(&staticipdomain.Instance{}).Where("id = ?", inst.ID).Update("mbps", 20)
		paidAt := time.Now().UTC()
		db.Model(&orderdomain.Order{}).Where("id = ?", created.OrderID).Updates(map[string]any{"status": constants.OrderStatusPaid, "paid_at": &paidAt})

		if err := procSvc.CreateForOrder(created.OrderID); err != nil {
			t.Fatalf("CreateForOrder: %v", err)
		}
		var proc ProcurementOrder
		db.Where("local_order_id = ?", created.OrderID).First(&proc)

		if err := procSvc.SubmitToUpstream(proc.ID); err != nil {
			t.Fatalf("SubmitToUpstream(already_satisfied): %v", err)
		}
		if upstreamCalls.Load() != 0 {
			t.Fatalf("expected 0 upstream calls when already_satisfied, got %d", upstreamCalls.Load())
		}

		db.First(&proc, proc.ID)
		if proc.Status != constants.ProcurementStatusFailedDefinitive {
			t.Fatalf("expected failed_definitive, got %q", proc.Status)
		}
		var reloadedInst staticipdomain.Instance
		db.First(&reloadedInst, inst.ID)
		if reloadedInst.PendingOperationID != 0 {
			t.Fatalf("expected pending_operation_id=0, got %d", reloadedInst.PendingOperationID)
		}
		var op staticipdomain.Operation
		db.First(&op, created.OperationID)
		if op.Status != constants.StaticIPOperationStatusFailed {
			t.Fatalf("expected op.Status=failed, got %q", op.Status)
		}
		acct, err := walletStore.GetAccountByUserID(buyer.ID)
		if err != nil || acct == nil || !acct.Balance.Decimal.Equal(created.TotalAmount.Decimal) {
			t.Fatalf("expected wallet refunded %s, got acct=%+v err=%v", created.TotalAmount.String(), acct, err)
		}
		var txCount int64
		db.Model(&walletdomain.Transaction{}).Where("reference = ?", fmt.Sprintf("proc_order_refund:%d", proc.ID)).Count(&txCount)
		if txCount != 1 {
			t.Fatalf("expected strictly 1 wallet refund tx with proc_order_refund:%d, got %d", proc.ID, txCount)
		}
	})

	t.Run("deterministic_upstream_failure_refunds_once_and_releases_pending_lock", func(t *testing.T) {
		db, staticIPSvc, procSvc, walletStore, buyer, inst, server := setupEnv(t, func(path string, _ string) (bool, string, string, any) {
			if path == "/openApi/V2/PayOrder/MoneyChangeBandWidth" {
				return false, "40007", "target bandwidth tier unavailable", nil
			}
			return false, "60001", "not found", nil
		})
		defer server.Close()

		created, err := staticIPSvc.CreateBandwidthChangeOrder(context.Background(), staticipcontract.CreateBandwidthChangeOrderInput{
			UserID: buyer.ID, InstanceID: inst.ID, TargetMbps: 20,
		})
		if err != nil {
			t.Fatalf("CreateBandwidthChangeOrder: %v", err)
		}
		paidAt := time.Now().UTC()
		db.Model(&orderdomain.Order{}).Where("id = ?", created.OrderID).Updates(map[string]any{"status": constants.OrderStatusPaid, "paid_at": &paidAt})
		if err := procSvc.CreateForOrder(created.OrderID); err != nil {
			t.Fatalf("CreateForOrder: %v", err)
		}
		var proc ProcurementOrder
		db.Where("local_order_id = ?", created.OrderID).First(&proc)

		if err := procSvc.SubmitToUpstream(proc.ID); err != nil {
			t.Fatalf("SubmitToUpstream(deterministic failure): %v", err)
		}
		_ = procSvc.SubmitToUpstream(proc.ID)

		db.First(&proc, proc.ID)
		if proc.Status != constants.ProcurementStatusFailedDefinitive {
			t.Fatalf("expected failed_definitive, got %q", proc.Status)
		}
		var reloadedInst staticipdomain.Instance
		db.First(&reloadedInst, inst.ID)
		if reloadedInst.PendingOperationID != 0 {
			t.Fatalf("expected pending_operation_id=0, got %d", reloadedInst.PendingOperationID)
		}
		var op staticipdomain.Operation
		db.First(&op, created.OperationID)
		if op.Status != constants.StaticIPOperationStatusFailed {
			t.Fatalf("expected op.Status=failed, got %q", op.Status)
		}
		acct, err := walletStore.GetAccountByUserID(buyer.ID)
		if err != nil || acct == nil || !acct.Balance.Decimal.Equal(created.TotalAmount.Decimal) {
			t.Fatalf("expected wallet refunded once (%s), got acct=%+v err=%v", created.TotalAmount.String(), acct, err)
		}
		var txCount int64
		db.Model(&walletdomain.Transaction{}).Where("reference = ?", fmt.Sprintf("proc_order_refund:%d", proc.ID)).Count(&txCount)
		if txCount != 1 {
			t.Fatalf("expected strictly 1 refund tx, got %d", txCount)
		}
	})
}

func TestSubmitToUpstream_AndRetryManual_BlockTerminatedStaticIPOperation(t *testing.T) {
	setupStaticIPSubmitEnv := func(t *testing.T, handler func(path string, bizPlain string) (bool, string, string, any)) (
		*gorm.DB,
		*staticipapp.Service,
		*procurementapp.Service,
		*walletgormstore.Store,
		*userdomain.User,
		*staticipdomain.Instance,
		*httptest.Server,
	) {
		t.Helper()
		db := setupProcurementTestDB(t)
		if err := db.AutoMigrate(
			&userdomain.User{},
			&productdomain.Product{},
			&productdomain.ProductSKU{},
			&staticipdomain.Instance{},
			&staticipdomain.RenewPlan{},
			&staticipdomain.Operation{},
			&walletdomain.Account{},
			&walletdomain.Transaction{},
			&paymentdomain.Payment{},
			&affiliatedomain.Profile{},
			&affiliatedomain.Commission{},
			&affiliatedomain.WithdrawRequest{},
			&settingsgormstore.SettingRecord{},
		); err != nil {
			t.Fatalf("automigrate static ip tables: %v", err)
		}

		mockServer := newMockIPDeepProcurementServer(t, "k-term", "s-term", handler)
		connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
		trueVal := true
		conn, err := connSvc.Create(siteconnectionapp.CreateInput{
			Name: "ipdeep-term-test", BaseURL: mockServer.URL, ApiKey: "k-term", ApiSecret: "s-term",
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

		buyer := &userdomain.User{
			Email: fmt.Sprintf("term-buyer-%d@example.com", time.Now().UnixNano()), PasswordHash: "hash",
			Status: constants.UserStatusActive, CreatedAt: time.Now(), UpdatedAt: time.Now(),
		}
		if err := db.Create(buyer).Error; err != nil {
			t.Fatalf("create buyer: %v", err)
		}
		prod := &productdomain.Product{
			Slug: fmt.Sprintf("term-prod-%d", time.Now().UnixNano()), TitleJSON: jsonmap.JSON{"zh-CN": "Static IP"},
			PurchaseType: constants.ProductPurchaseMember, FulfillmentType: constants.FulfillmentTypeUpstream, IsActive: true,
		}
		db.Create(prod)
		sku := &productdomain.ProductSKU{
			ProductID: prod.ID, SKUCode: "TERM-10M-30D", PriceAmount: money.FromDecimal(decimal.RequireFromString("40.00")),
			ManualStockTotal: constants.ManualStockUnlimited, IsActive: true,
		}
		db.Create(sku)
		db.Create(&staticipdomain.RenewPlan{
			ConnectionID: conn.ID, LocalProductID: prod.ID, LocalSKUID: sku.ID,
			SpecKey: "term_line:US:LAX:10m", ProviderPlanID: "30", Name: "30天 10M",
			DurationDays: 30, PriceAmount: money.FromDecimal(decimal.RequireFromString("50.00")), Currency: "CNY", IsActive: true,
		})
		db.Create(&staticipdomain.RenewPlan{
			ConnectionID: conn.ID, LocalProductID: prod.ID, LocalSKUID: 0,
			SpecKey: "term_line:US:LAX:20m", ProviderPlanID: "30", Name: "30天 20M",
			DurationDays: 30, PriceAmount: money.FromDecimal(decimal.RequireFromString("75.00")), Currency: "CNY", IsActive: true,
		})

		exp := time.Now().UTC().Add(15 * 24 * time.Hour)
		inst := &staticipdomain.Instance{
			UserID: buyer.ID, OrderID: 1, OrderNo: "INIT-TERM", ProcurementOrderID: 1,
			ConnectionID: conn.ID, ProviderProtocol: constants.ConnectionProtocolIPDeep,
			LocalProductID: prod.ID, LocalSKUID: sku.ID, SpecKey: "term_line:US:LAX:10m",
			ExternalInstanceID: "88900", Status: constants.StaticIPStatusActive, Mbps: 10, ExpireAt: &exp,
		}
		staticIPStore := staticipgormstore.New(db)
		if err := staticIPStore.UpsertBatch([]*staticipdomain.Instance{inst}); err != nil {
			t.Fatalf("seed inst: %v", err)
		}

		orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
		staticIPSvc := staticipapp.NewService(staticipapp.Options{
			Instances:        staticIPStore,
			RenewPlans:       staticIPStore.RenewPlans(),
			Bindings:         staticIPStore,
			ProviderGateway:  staticipprovider.New(connSvc),
			OrderReader:      staticiporderreader.New(orderStore),
			CurrencyProvider: stubSupplyCurrencyProvider{currency: "CNY"},
			Operations:       staticIPStore,
			OrderCreator:     staticiporderadapter.New(staticIPStore, stubRenewExpireMinutes{}, 15, stubRenewTimeoutQueue{}),
		})

		walletStore := walletgormstore.New(db)
		walletSvc := walletapp.NewService(walletapp.Options{Repository: walletStore, Transactions: walletStore})
		refundSvc := orderrefund.New(
			orderStore,
			usergormstore.New(db),
			affiliateapp.NewService(affiliategormstore.New(db), nil, nil, nil, nil, nil),
			settingsapp.NewService(settingsgormstore.New(db)),
			walletSvc,
			paymentgormstore.New(db, "test-guest-credential-secret-with-32-bytes"),
		)
		procSvc := procurementapp.NewService(procurementapp.Options{
			Repository:               procurementgormstore.New(db),
			Orders:                   procurementorder.New(orderStore),
			ProductMappings:          procurementmapping.NewProducts(mappinggormstore.NewMappingStore(db)),
			SKUMappings:              procurementmapping.NewSKUs(mappinggormstore.NewSKUMappingStore(db)),
			Connections:              procurementupstream.New(connSvc),
			OrderLifecycle:           procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
			FulfillmentHook:          staticIPSvc,
			OperationResolver:        staticIPSvc,
			OperationTerminationHook: staticIPSvc,
			OrderRefund:              &spyAutoRefundPort{refunder: orderwiring.NewAutoRefunder(orderStore, refundSvc)},
			Notifications:            &captureNotifier{},
		})
		return db, staticIPSvc, procSvc, walletStore, buyer, inst, mockServer
	}

	t.Run("terminated_failed_op_blocks_retry_manual_and_submit", func(t *testing.T) {
		var upstreamCalls atomic.Int32
		db, staticIPSvc, procSvc, _, buyer, inst, server := setupStaticIPSubmitEnv(t, func(path string, _ string) (bool, string, string, any) {
			upstreamCalls.Add(1)
			return false, "40007", "must not be called for terminated op", nil
		})
		defer server.Close()

		var plan staticipdomain.RenewPlan
		if err := db.Where("local_sku_id = ?", inst.LocalSKUID).First(&plan).Error; err != nil {
			t.Fatalf("load renew plan: %v", err)
		}
		renewView, err := staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
			UserID: buyer.ID, InstanceIDs: []uint{inst.ID}, RenewPlanID: plan.ID,
		})
		if err != nil {
			t.Fatalf("CreateRenewOrder: %v", err)
		}
		paidAt := time.Now().UTC()
		db.Model(&orderdomain.Order{}).Where("id = ?", renewView.OrderID).Updates(map[string]any{"status": constants.OrderStatusPaid, "paid_at": &paidAt})
		if err := procSvc.CreateForOrder(renewView.OrderID); err != nil {
			t.Fatalf("CreateForOrder: %v", err)
		}
		var proc ProcurementOrder
		db.Where("local_order_id = ?", renewView.OrderID).First(&proc)

		if err := staticIPSvc.MarkOperationTerminatedByOrderID(renewView.OrderID, constants.StaticIPOperationStatusFailed, "rejected by upstream"); err != nil {
			t.Fatalf("MarkOperationTerminatedByOrderID: %v", err)
		}
		db.Model(&proc).Update("status", constants.ProcurementStatusRejected)

		if err := procSvc.RetryManual(proc.ID); err == nil {
			t.Fatalf("expected RetryManual on terminated rejected operation to fail")
		}
		db.First(&proc, proc.ID)
		if proc.Status != constants.ProcurementStatusRejected {
			t.Fatalf("expected proc status to remain rejected, got %q", proc.Status)
		}

		db.Model(&proc).Update("status", constants.ProcurementStatusPending)
		if err := procSvc.SubmitToUpstream(proc.ID); err != nil {
			t.Fatalf("SubmitToUpstream on terminated op returned err: %v", err)
		}
		if upstreamCalls.Load() != 0 {
			t.Fatalf("expected 0 upstream calls for terminated static ip op, got %d", upstreamCalls.Load())
		}
		db.First(&proc, proc.ID)
		if proc.Status != constants.ProcurementStatusFailedDefinitive {
			t.Fatalf("expected failed_definitive after re-resolve, got %q", proc.Status)
		}
	})

	t.Run("change_bandwidth_satisfied_after_create_blocks_submit_and_retry_manual", func(t *testing.T) {
		var upstreamCalls atomic.Int32
		db, staticIPSvc, procSvc, _, buyer, inst, server := setupStaticIPSubmitEnv(t, func(path string, _ string) (bool, string, string, any) {
			upstreamCalls.Add(1)
			return false, "40007", "must not call upstream when already satisfied", nil
		})
		defer server.Close()

		created, err := staticIPSvc.CreateBandwidthChangeOrder(context.Background(), staticipcontract.CreateBandwidthChangeOrderInput{
			UserID: buyer.ID, InstanceID: inst.ID, TargetMbps: 20,
		})
		if err != nil {
			t.Fatalf("CreateBandwidthChangeOrder: %v", err)
		}
		paidAt := time.Now().UTC()
		db.Model(&orderdomain.Order{}).Where("id = ?", created.OrderID).Updates(map[string]any{"status": constants.OrderStatusPaid, "paid_at": &paidAt})
		if err := procSvc.CreateForOrder(created.OrderID); err != nil {
			t.Fatalf("CreateForOrder: %v", err)
		}
		var proc ProcurementOrder
		db.Where("local_order_id = ?", created.OrderID).First(&proc)

		db.Model(&staticipdomain.Instance{}).Where("id = ?", inst.ID).Update("mbps", 20)

		db.Model(&proc).Update("status", constants.ProcurementStatusRejected)
		if err := procSvc.RetryManual(proc.ID); err == nil {
			t.Fatalf("expected RetryManual to fail when bandwidth is already satisfied")
		}

		db.Model(&proc).Update("status", constants.ProcurementStatusPending)
		if err := procSvc.SubmitToUpstream(proc.ID); err != nil {
			t.Fatalf("SubmitToUpstream: %v", err)
		}
		if upstreamCalls.Load() != 0 {
			t.Fatalf("expected 0 upstream calls when already satisfied post-create, got %d", upstreamCalls.Load())
		}
		db.First(&proc, proc.ID)
		if proc.Status != constants.ProcurementStatusFailedDefinitive {
			t.Fatalf("expected failed_definitive, got %q", proc.Status)
		}
	})
}

func TestHandleUpstreamCallback_RejectsDeliveredOnTerminalRejectedAndFailedDefinitive(t *testing.T) {
	for _, terminalStatus := range []string{
		constants.ProcurementStatusRejected,
		constants.ProcurementStatusFailedDefinitive,
	} {
		t.Run(terminalStatus, func(t *testing.T) {
			db := setupProcurementTestDB(t)
			ord := createProcTestOrder(t, db, "PROC-TERM-"+terminalStatus, constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
			proc := createTestProcurementOrder(t, db, 1, ord.ID, ord.OrderNo, terminalStatus)
			svc := newTestProcurementService(db, newTestSiteConnectionService(db, "test-key", t.TempDir()))

			fulfillment := &procurementcontract.Fulfillment{
				Type:    constants.FulfillmentTypeUpstream,
				Status:  constants.FulfillmentStatusDelivered,
				Payload: "CDK-SHOULD-NOT-DELIVER",
			}
			if err := svc.HandleUpstreamCallback(proc.ID, "delivered", fulfillment); err != nil {
				t.Fatalf("HandleUpstreamCallback: %v", err)
			}

			var updatedProc ProcurementOrder
			if err := db.First(&updatedProc, proc.ID).Error; err != nil {
				t.Fatalf("load proc: %v", err)
			}
			if updatedProc.Status != terminalStatus {
				t.Fatalf("expected proc status to remain %q, got %q", terminalStatus, updatedProc.Status)
			}
			var updatedOrder orderdomain.Order
			if err := db.First(&updatedOrder, ord.ID).Error; err != nil {
				t.Fatalf("load order: %v", err)
			}
			if updatedOrder.Status != constants.OrderStatusPaid {
				t.Fatalf("expected order status to remain paid, got %q", updatedOrder.Status)
			}
			var ffCount int64
			if err := db.Model(&fulfillmentdomain.Fulfillment{}).Where("order_id = ?", ord.ID).Count(&ffCount).Error; err != nil {
				t.Fatalf("count fulfillments: %v", err)
			}
			if ffCount != 0 {
				t.Fatalf("expected 0 fulfillments for %s procurement order, got %d", terminalStatus, ffCount)
			}
		})
	}
}

func TestProxyCheapSyncRenewAndTimeoutReconciliation(t *testing.T) {
	baseExpire := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	renewedExpire := baseExpire.AddDate(0, 1, 0)

	t.Run("sync_renew_delivers_inline_without_polling", func(t *testing.T) {
		db := setupProcurementTestDB(t)
		ord := createProcTestOrder(t, db, "PROC-PC-SYNC-RENEW", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/proxies/px-sync-1/extend-period" {
				_, _ = fmt.Fprintf(w, `{"id":"px-sync-1","status":"ACTIVE","proxyType":"HTTP","expiresAt":"%s","authentication":{"username":"u1","password":"p1"},"connection":{"connectIp":"203.0.113.5","httpPort":31112}}`, renewedExpire.Format(time.RFC3339))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()

		connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
		trueVal := true
		conn, err := connSvc.Create(siteconnectionapp.CreateInput{
			Name: "pc-sync", BaseURL: server.URL, ApiKey: "k", ApiSecret: "s",
			Protocol: constants.ConnectionProtocolProxyCheap, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
		})
		if err != nil {
			t.Fatalf("create conn: %v", err)
		}
		proc := &ProcurementOrder{
			ConnectionID:     conn.ID,
			LocalOrderID:     ord.ID,
			LocalOrderNo:     ord.OrderNo,
			ExternalReqNo:    ord.OrderNo,
			ActionType:       constants.ProcurementActionRenew,
			ExpectedQuantity: 1,
			UpstreamSpec: jsonmap.JSON{
				"external_instance_ids": []any{"px-sync-1"},
				"provider_plan_id":      "months:1",
				"duration_days":         30,
				"earliest_expire_at":    baseExpire.Format(time.RFC3339),
			},
			Status:  constants.ProcurementStatusPending,
			TraceID: "trace-pc-sync",
		}
		db.Create(proc)

		q := &captureEnqueuer{}
		orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
		svc := procurementapp.NewService(procurementapp.Options{
			Repository:  procurementgormstore.New(db),
			Orders:      procurementorder.New(orderStore),
			Connections: procurementupstream.New(connSvc),
			Queue:       q,
		})
		if err := svc.SubmitToUpstream(proc.ID); err != nil {
			t.Fatalf("SubmitToUpstream sync renew: %v", err)
		}

		var updated ProcurementOrder
		if err := db.First(&updated, proc.ID).Error; err != nil {
			t.Fatalf("reload proc: %v", err)
		}
		if updated.Status != constants.ProcurementStatusFulfilled {
			t.Fatalf("sync renew proc status = %q, want %q", updated.Status, constants.ProcurementStatusFulfilled)
		}
		if len(q.pollDelays) != 0 {
			t.Fatalf("sync renew should deliver inline without enqueuing poll, got pollDelays=%v", q.pollDelays)
		}
	})

	t.Run("submitted_renew_reconciles_via_upstream_spec", func(t *testing.T) {
		db := setupProcurementTestDB(t)
		ord := createProcTestOrder(t, db, "PROC-PC-RECON-RENEW", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/proxies/px-recon-1" {
				_, _ = fmt.Fprintf(w, `{"id":"px-recon-1","status":"ACTIVE","proxyType":"HTTP","expiresAt":"%s","authentication":{"username":"u2","password":"p2"},"connection":{"connectIp":"203.0.113.6","httpPort":31112}}`, renewedExpire.Format(time.RFC3339))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}))
		defer server.Close()

		connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
		trueVal := true
		conn, err := connSvc.Create(siteconnectionapp.CreateInput{
			Name: "pc-recon", BaseURL: server.URL, ApiKey: "k", ApiSecret: "s",
			Protocol: constants.ConnectionProtocolProxyCheap, ExchangeRate: 7.2, AllowNewPurchase: &trueVal, AllowRenew: &trueVal,
		})
		if err != nil {
			t.Fatalf("create conn: %v", err)
		}
		submittedAt := time.Now().Add(-2 * time.Minute)
		proc := &ProcurementOrder{
			ConnectionID:     conn.ID,
			LocalOrderID:     ord.ID,
			LocalOrderNo:     ord.OrderNo,
			ExternalReqNo:    ord.OrderNo,
			ActionType:       constants.ProcurementActionRenew,
			ExpectedQuantity: 1,
			UpstreamSpec: jsonmap.JSON{
				"external_instance_ids": []any{"px-recon-1"},
				"provider_plan_id":      "months:1",
				"duration_days":         30,
				"earliest_expire_at":    baseExpire.Format(time.RFC3339),
			},
			Status:      constants.ProcurementStatusSubmitted,
			SubmittedAt: &submittedAt,
			TraceID:     "trace-pc-recon",
		}
		db.Create(proc)

		orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
		svc := procurementapp.NewService(procurementapp.Options{
			Repository:  procurementgormstore.New(db),
			Orders:      procurementorder.New(orderStore),
			Connections: procurementupstream.New(connSvc),
		})
		if err := svc.SubmitToUpstream(proc.ID); err != nil {
			t.Fatalf("SubmitToUpstream reconcile renew: %v", err)
		}

		var updated ProcurementOrder
		if err := db.First(&updated, proc.ID).Error; err != nil {
			t.Fatalf("reload proc: %v", err)
		}
		if updated.Status != constants.ProcurementStatusFulfilled {
			t.Fatalf("reconciled renew proc status = %q, want %q", updated.Status, constants.ProcurementStatusFulfilled)
		}
	})
}
