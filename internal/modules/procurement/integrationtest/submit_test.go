package procurement_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	mappinggormstore "github.com/dujiao-next/internal/modules/catalog/mapping/infrastructure/gormstore"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	procurementapp "github.com/dujiao-next/internal/modules/procurement/application"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	procurementgormstore "github.com/dujiao-next/internal/modules/procurement/infrastructure/gormstore"
	procurementmapping "github.com/dujiao-next/internal/modules/procurement/infrastructure/mappingreader"
	procurementorder "github.com/dujiao-next/internal/modules/procurement/infrastructure/orderreader"
	procurementupstream "github.com/dujiao-next/internal/modules/procurement/infrastructure/upstreamgateway"
	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
	"github.com/dujiao-next/internal/shared/jsonmap"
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
			"error_code":    "product_out_of_stock",
			"error_message": "product out of stock",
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
		Protocol: constants.ConnectionProtocolIPDeep,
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
		Protocol: constants.ConnectionProtocolIPDeep,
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
		Protocol: constants.ConnectionProtocolIPDeep,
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
		Protocol: constants.ConnectionProtocolIPDeep, AllowNewPurchase: &falseVal, AllowRenew: &trueVal,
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
