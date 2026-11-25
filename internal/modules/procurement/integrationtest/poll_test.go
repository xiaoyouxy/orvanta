package procurement_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	procurementapp "github.com/dujiao-next/internal/modules/procurement/application"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	procurementgormstore "github.com/dujiao-next/internal/modules/procurement/infrastructure/gormstore"
	procurementorder "github.com/dujiao-next/internal/modules/procurement/infrastructure/orderreader"
	procurementupstream "github.com/dujiao-next/internal/modules/procurement/infrastructure/upstreamgateway"
	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
)

// ── PollUpstreamStatus test ──

func TestPollUpstreamStatus_Delivered(t *testing.T) {
	db := setupProcurementTestDB(t)

	order := createProcTestOrder(t, db, "PROC-POLL-001", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		now := time.Now()
		json.NewEncoder(w).Encode(map[string]any{
			"order_id": 999,
			"order_no": "UP-999",
			"status":   "delivered",
			"amount":   "50.00",
			"currency": "CNY",
			"fulfillment": map[string]any{
				"type":         "auto",
				"status":       "delivered",
				"payload":      "KEY-001\nKEY-002",
				"delivered_at": now.Format(time.RFC3339),
			},
		})
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "poll-upstream", BaseURL: server.URL,
		ApiKey: "key", ApiSecret: "secret", Protocol: constants.ConnectionProtocolDujiaoNext,
	})

	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, "accepted")
	db.Model(proc).Updates(map[string]interface{}{
		"upstream_order_id": uint(999),
		"upstream_order_no": "UP-999",
	})

	svc := newTestProcurementService(db, connSvc)

	if err := svc.PollUpstreamStatus(proc.ID); err != nil {
		t.Fatalf("PollUpstreamStatus: %v", err)
	}

	// 验证采购单状态 = fulfilled
	var updatedProc ProcurementOrder
	db.First(&updatedProc, proc.ID)
	if updatedProc.Status != "fulfilled" {
		t.Errorf("expected procurement status 'fulfilled', got %q", updatedProc.Status)
	}

	// 验证本地订单状态 = delivered
	var updatedOrder orderdomain.Order
	db.First(&updatedOrder, order.ID)
	if updatedOrder.Status != constants.OrderStatusDelivered {
		t.Errorf("expected order status %q, got %q", constants.OrderStatusDelivered, updatedOrder.Status)
	}
}

func TestPollUpstreamStatus_FulfilledMappedToDelivered(t *testing.T) {
	db := setupProcurementTestDB(t)

	order := createProcTestOrder(t, db, "PROC-POLL-FULLFILLED-001", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		now := time.Now()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"order_id": 1001,
			"order_no": "UP-1001",
			"status":   "fulfilled",
			"amount":   "50.00",
			"currency": "CNY",
			"fulfillment": map[string]any{
				"type":         "auto",
				"status":       "delivered",
				"payload":      "KEY-003\nKEY-004",
				"delivered_at": now.Format(time.RFC3339),
			},
		})
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "poll-upstream-fulfilled", BaseURL: server.URL,
		ApiKey: "key", ApiSecret: "secret", Protocol: constants.ConnectionProtocolDujiaoNext,
	})

	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, "accepted")
	db.Model(proc).Updates(map[string]interface{}{
		"upstream_order_id": uint(1001),
		"upstream_order_no": "UP-1001",
	})

	svc := newTestProcurementService(db, connSvc)
	if err := svc.PollUpstreamStatus(proc.ID); err != nil {
		t.Fatalf("PollUpstreamStatus: %v", err)
	}

	var updatedProc ProcurementOrder
	db.First(&updatedProc, proc.ID)
	if updatedProc.Status != "fulfilled" {
		t.Errorf("expected procurement status 'fulfilled', got %q", updatedProc.Status)
	}

	var updatedOrder orderdomain.Order
	db.First(&updatedOrder, order.ID)
	if updatedOrder.Status != constants.OrderStatusDelivered {
		t.Errorf("expected order status %q, got %q", constants.OrderStatusDelivered, updatedOrder.Status)
	}
}

// 巡检必须覆盖全部 accepted 采购单，而不是只看最新的一页。
func TestSyncAcceptedOrders_WalksAllPages(t *testing.T) {
	db := setupProcurementTestDB(t)
	var calls atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "status": "processing"})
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
	const total = 250
	for i := 0; i < total; i++ {
		proc := createTestProcurementOrder(t, db, conn.ID, uint(i+1), fmt.Sprintf("PROC-SWEEP-%03d", i), constants.ProcurementStatusAccepted)
		db.Model(proc).Update("upstream_order_id", 1000+i)
	}

	newTestProcurementService(db, connSvc).SyncAcceptedOrders()
	if got := calls.Load(); got != total {
		t.Fatalf("expected %d upstream checks, got %d", total, got)
	}
}

type recordingEnqueuer struct{ submitted []uint }

func (r *recordingEnqueuer) EnqueueSubmit(id uint, _ time.Duration) error {
	r.submitted = append(r.submitted, id)
	return nil
}
func (r *recordingEnqueuer) EnqueuePoll(uint, time.Duration) error { return nil }

// 入队失败（如 Redis 重启）留下的 pending 采购单必须被巡检补投，否则订单永远不发货。
func TestSyncAcceptedOrders_RequeuesStalledSubmissions(t *testing.T) {
	db := setupProcurementTestDB(t)
	order := createProcTestOrder(t, db, "PROC-STALLED-001", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
	stalled := createTestProcurementOrder(t, db, 1, order.ID, order.OrderNo, constants.ProcurementStatusPending)
	db.Model(stalled).UpdateColumn("updated_at", time.Now().Add(-time.Hour))
	fresh := createTestProcurementOrder(t, db, 1, order.ID+1, "PROC-STALLED-002", constants.ProcurementStatusPending)

	queue := &recordingEnqueuer{}
	svc := procurementapp.NewService(procurementapp.Options{
		Repository:  procurementgormstore.New(db),
		Orders:      procurementorder.New(ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")),
		Connections: procurementupstream.New(newTestSiteConnectionService(db, "test-key", t.TempDir())),
		Queue:       queue,
	})
	svc.SyncAcceptedOrders()
	if len(queue.submitted) != 1 || queue.submitted[0] != stalled.ID {
		t.Fatalf("expected only stalled procurement %d requeued (fresh %d skipped), got %v", stalled.ID, fresh.ID, queue.submitted)
	}
}

type captureFulfillmentHook struct {
	called int
	order  *procurementdomain.Order
}

func (h *captureFulfillmentHook) OnProcurementFulfilled(order *procurementdomain.Order, _ *procurementcontract.Fulfillment) error {
	h.called++
	h.order = order
	return nil
}

func TestPollUpstreamStatus_IPDeepDeliveredBackfillsAmountAndInvokesHook(t *testing.T) {
	db := setupProcurementTestDB(t)
	order := createProcTestOrder(t, db, "IPD-POLL-DEL-1", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)

	server := newMockIPDeepProcurementServer(t, "k1", "s1", func(path string, _ string) (bool, string, string, any) {
		if path != "/openApi/V2/PayOrder/info" {
			return false, "60001", "not found", nil
		}
		return true, "0", "Success", map[string]any{
			"OrderNo":      "IPD-DEL-1",
			"OrderStatus":  1,
			"OrderPrice":   "12.50",
			"SuccessCount": 2,
			"IpInfos": []map[string]any{
				{"InstanceId": 20001, "Host": "h1.test", "Ip": "1.1.1.1", "Port": "1080", "UserName": "u1", "Password": "p1", "Protocol": "socks5", "Status": 1},
				{"InstanceId": 20002, "Host": "h2.test", "Ip": "1.1.1.2", "Port": "1080", "UserName": "u2", "Password": "p2", "Protocol": "socks5", "Status": 1},
			},
		}
	})
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-poll", BaseURL: server.URL, ApiKey: "k1", ApiSecret: "s1",
		Protocol: constants.ConnectionProtocolIPDeep,
	})
	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, constants.ProcurementStatusAccepted)
	db.Model(proc).Updates(map[string]any{
		"upstream_order_no": "IPD-DEL-1",
		"external_req_no":   order.OrderNo,
		"expected_quantity": 2,
	})

	hook := &captureFulfillmentHook{}
	orders := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	svc := procurementapp.NewService(procurementapp.Options{
		Repository:      procurementgormstore.New(db),
		Orders:          procurementorder.New(orders),
		Connections:     procurementupstream.New(connSvc),
		OrderLifecycle:  procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
		FulfillmentHook: hook,
	})

	if err := svc.PollUpstreamStatus(proc.ID); err != nil {
		t.Fatalf("PollUpstreamStatus: %v", err)
	}
	var updatedProc ProcurementOrder
	db.First(&updatedProc, proc.ID)
	if updatedProc.Status != constants.ProcurementStatusFulfilled || updatedProc.UpstreamAmount.String() != "12.50" || updatedProc.DeliveredQuantity != 2 {
		t.Fatalf("unexpected fulfilled procurement: status=%q amount=%s delivered=%d", updatedProc.Status, updatedProc.UpstreamAmount.String(), updatedProc.DeliveredQuantity)
	}
	if hook.called != 1 {
		t.Fatalf("expected fulfillment hook called once, got %d", hook.called)
	}
	var f fulfillmentdomain.Fulfillment
	if err := db.Where("order_id = ?", order.ID).First(&f).Error; err != nil {
		t.Fatalf("expected fulfillment persisted: %v", err)
	}
	if f.LogisticsJSON["schema"] != "static_ip_v1" {
		t.Fatalf("expected static_ip_v1 schema, got %+v", f.LogisticsJSON)
	}
}

func TestPollUpstreamStatus_IPDeepPartialFailedSuspendsAlertsAndBlocksManualRetry(t *testing.T) {
	db := setupProcurementTestDB(t)
	order := createProcTestOrder(t, db, "IPD-POLL-PARTIAL-1", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)

	server := newMockIPDeepProcurementServer(t, "k1", "s1", func(path string, _ string) (bool, string, string, any) {
		return true, "0", "Success", map[string]any{
			"OrderNo":      "IPD-PARTIAL-1",
			"OrderStatus":  1,
			"OrderPrice":   "6.25",
			"SuccessCount": 1,
			"IpInfos": []map[string]any{
				{"InstanceId": 30001, "Host": "h1.test", "Ip": "1.1.1.1", "Port": "1080", "UserName": "u1", "Password": "p1", "Protocol": "socks5", "Status": 1},
				{"InstanceId": 30002, "Status": 3},
			},
		}
	})
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-partial", BaseURL: server.URL, ApiKey: "k1", ApiSecret: "s1",
		Protocol: constants.ConnectionProtocolIPDeep,
	})
	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, constants.ProcurementStatusAccepted)
	db.Model(proc).Updates(map[string]any{
		"upstream_order_no": "IPD-PARTIAL-1",
		"external_req_no":   order.OrderNo,
		"expected_quantity": 2,
	})

	notifier := &captureNotifier{}
	orders := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	svc := procurementapp.NewService(procurementapp.Options{
		Repository:     procurementgormstore.New(db),
		Orders:         procurementorder.New(orders),
		Connections:    procurementupstream.New(connSvc),
		OrderLifecycle: procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
		Notifications:  notifier,
	})

	if err := svc.PollUpstreamStatus(proc.ID); err != nil {
		t.Fatalf("PollUpstreamStatus partial: %v", err)
	}
	var updatedProc ProcurementOrder
	db.First(&updatedProc, proc.ID)
	if updatedProc.Status != constants.ProcurementStatusRejected || updatedProc.DeliveredQuantity != 1 {
		t.Fatalf("expected partial_failed suspended as rejected with delivered_quantity=1, got %+v", updatedProc)
	}
	if len(notifier.messages) != 1 {
		t.Fatalf("expected 1 admin alert, got %v", notifier.messages)
	}
	var fulfillmentCount int64
	db.Model(&fulfillmentdomain.Fulfillment{}).Where("order_id = ?", order.ID).Count(&fulfillmentCount)
	if fulfillmentCount != 0 {
		t.Fatalf("partial_failed must not auto-deliver to buyer, found %d fulfillments", fulfillmentCount)
	}
	// 上游已生成单号，手动重试必须被拦截防止重复下单
	if err := svc.RetryManual(proc.ID); err != procurementcontract.ErrStatusInvalid {
		t.Fatalf("expected RetryManual blocked when upstream_order_no exists, got %v", err)
	}
}

func TestSyncAcceptedOrders_SweepsSubmittedTimeoutAndStringOrderNo(t *testing.T) {
	db := setupProcurementTestDB(t)
	var polled atomic.Int32
	server := newMockIPDeepProcurementServer(t, "k1", "s1", func(path string, _ string) (bool, string, string, any) {
		if path == "/openApi/V2/PayOrder/info" {
			polled.Add(1)
			return true, "0", "Success", map[string]any{"OrderNo": "IPD-SWEEP-1", "OrderStatus": 0}
		}
		return false, "60001", "not found", nil
	})
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
		Name: "ipdeep-sweep", BaseURL: server.URL, ApiKey: "k1", ApiSecret: "s1",
		Protocol: constants.ConnectionProtocolIPDeep,
	})
	order1 := createProcTestOrder(t, db, "IPD-SWEEP-SUB-1", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
	stalledSub := createTestProcurementOrder(t, db, conn.ID, order1.ID, order1.OrderNo, constants.ProcurementStatusSubmitted)
	oldTime := time.Now().Add(-5 * time.Minute)
	db.Model(stalledSub).UpdateColumns(map[string]any{"submitted_at": &oldTime, "updated_at": oldTime})

	order2 := createProcTestOrder(t, db, "IPD-SWEEP-ACC-1", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)
	accepted := createTestProcurementOrder(t, db, conn.ID, order2.ID, order2.OrderNo, constants.ProcurementStatusAccepted)
	db.Model(accepted).Update("upstream_order_no", "IPD-SWEEP-1")

	queue := &recordingEnqueuer{}
	svc := procurementapp.NewService(procurementapp.Options{
		Repository:  procurementgormstore.New(db),
		Orders:      procurementorder.New(ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")),
		Connections: procurementupstream.New(connSvc),
		Queue:       queue,
	})
	svc.SyncAcceptedOrders()
	if len(queue.submitted) != 1 || queue.submitted[0] != stalledSub.ID {
		t.Fatalf("expected stalled submitted procurement %d requeued, got %v", stalledSub.ID, queue.submitted)
	}
	if polled.Load() != 1 {
		t.Fatalf("expected string-order-no accepted procurement polled once, got %d", polled.Load())
	}
}
