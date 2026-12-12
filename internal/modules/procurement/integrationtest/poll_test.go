package procurement_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	orderwiring "github.com/dujiao-next/internal/bootstrap/order"
	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	affiliateapp "github.com/dujiao-next/internal/modules/affiliate/application"
	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"
	affiliategormstore "github.com/dujiao-next/internal/modules/affiliate/infrastructure/gormstore"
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
	procurementorder "github.com/dujiao-next/internal/modules/procurement/infrastructure/orderreader"
	procurementupstream "github.com/dujiao-next/internal/modules/procurement/infrastructure/upstreamgateway"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsgormstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
	walletapp "github.com/dujiao-next/internal/modules/wallet/application"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	walletgormstore "github.com/dujiao-next/internal/modules/wallet/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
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

type recordingAutoRefundPort struct {
	inputs []procurementcontract.AutoRefundInput
}

func (r *recordingAutoRefundPort) RefundProcurementFailure(input procurementcontract.AutoRefundInput) error {
	r.inputs = append(r.inputs, input)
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
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2,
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
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2,
	})
	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, constants.ProcurementStatusAccepted)
	db.Model(proc).Updates(map[string]any{
		"upstream_order_no": "IPD-PARTIAL-1",
		"external_req_no":   order.OrderNo,
		"expected_quantity": 2,
	})

	notifier := &captureNotifier{}
	refundStub := &recordingAutoRefundPort{}
	fulfillmentHook := &captureFulfillmentHook{}
	orders := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	svc := procurementapp.NewService(procurementapp.Options{
		Repository:      procurementgormstore.New(db),
		Orders:          procurementorder.New(orders),
		Connections:     procurementupstream.New(connSvc),
		OrderLifecycle:  procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
		Notifications:   notifier,
		FulfillmentHook: fulfillmentHook,
		OrderRefund:     refundStub,
	})

	if err := svc.PollUpstreamStatus(proc.ID); err != nil {
		t.Fatalf("PollUpstreamStatus partial: %v", err)
	}
	var updatedProc ProcurementOrder
	db.First(&updatedProc, proc.ID)
	if updatedProc.Status != constants.ProcurementStatusPartiallyRefunded || updatedProc.DeliveredQuantity != 1 {
		t.Fatalf("expected partial_failed delivered and partially_refunded with delivered_quantity=1, got %+v", updatedProc)
	}
	if !strings.Contains(updatedProc.UpstreamPayload, "h1.test:1080:u1:p1") {
		t.Fatalf("expected succeeded IP persisted in upstream_payload, got %q", updatedProc.UpstreamPayload)
	}
	if len(notifier.messages) != 1 {
		t.Fatalf("expected 1 admin alert, got %v", notifier.messages)
	}
	var fulfillmentRecord fulfillmentdomain.Fulfillment
	if err := db.Where("order_id = ?", order.ID).First(&fulfillmentRecord).Error; err != nil {
		t.Fatalf("expected partial_failed to deliver succeeded IP to buyer, err=%v", err)
	}
	if !strings.Contains(fulfillmentRecord.Payload, "h1.test:1080:u1:p1") {
		t.Fatalf("unexpected partial fulfillment payload: %q", fulfillmentRecord.Payload)
	}
	if fulfillmentHook.called != 1 {
		t.Fatalf("expected fulfillmentHook called once for partial delivery, got %d", fulfillmentHook.called)
	}
	if len(refundStub.inputs) != 1 || refundStub.inputs[0].FailedCount != 1 || refundStub.inputs[0].TotalCount != 2 || refundStub.inputs[0].OrderID != order.ID {
		t.Fatalf("expected proportional auto-refund for 1/2 failed, got %+v", refundStub.inputs)
	}
	if err := svc.RetryManual(proc.ID); err != procurementcontract.ErrStatusInvalid {
		t.Fatalf("expected RetryManual blocked when partial_failed already settled, got %v", err)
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
		Protocol: constants.ConnectionProtocolIPDeep, ExchangeRate: 7.2,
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

type flakyAutoRefundPort struct {
	refunder     *orderwiring.AutoRefunder
	failNext     int
	totalCalls   int
	refundedIDs  map[uint]struct{}
	redundantCnt int
}

func (p *flakyAutoRefundPort) RefundProcurementFailure(input procurementcontract.AutoRefundInput) error {
	p.totalCalls++
	if _, already := p.refundedIDs[input.OrderID]; already {
		p.redundantCnt++
	}
	if p.failNext > 0 {
		p.failNext--
		return errors.New("transient wallet db error")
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

func TestProcurementFailedDefinitiveRefundRecovery(t *testing.T) {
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
		t.Fatalf("automigrate extra tables: %v", err)
	}

	buyer := &userdomain.User{
		Email:        "r3-buyer@example.com",
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := db.Create(buyer).Error; err != nil {
		t.Fatalf("create buyer: %v", err)
	}

	now := time.Now()
	paidAt := now.Add(-15 * time.Minute)
	amount := money.FromDecimal(decimal.RequireFromString("75.00"))

	createOrder := func(orderNo, status string, refunded money.Amount) *orderdomain.Order {
		t.Helper()
		ord := &orderdomain.Order{
			OrderNo:        orderNo,
			UserID:         buyer.ID,
			Status:         status,
			Currency:       "CNY",
			OriginalAmount: amount,
			TotalAmount:    amount,
			RefundedAmount: refunded,
			PaidAt:         &paidAt,
		}
		if err := db.Create(ord).Error; err != nil {
			t.Fatalf("create order %s: %v", orderNo, err)
		}
		return ord
	}

	pendingOrder := createOrder("DJ-R3-RECOVER-1", constants.OrderStatusPaid, money.FromDecimal(decimal.Zero))
	alreadyRefundedOrder := createOrder("DJ-R3-REFUNDED-2", constants.OrderStatusRefunded, amount)
	freshOrder := createOrder("DJ-R3-FRESH-3", constants.OrderStatusPaid, money.FromDecimal(decimal.Zero))

	pendingProc := createTestProcurementOrder(t, db, 1, pendingOrder.ID, pendingOrder.OrderNo, constants.ProcurementStatusFailedDefinitive)
	db.Model(pendingProc).UpdateColumns(map[string]any{
		"expected_quantity": 1,
		"error_message":     "product_out_of_stock",
		"updated_at":        now.Add(-5 * time.Minute),
	})

	alreadyProc := createTestProcurementOrder(t, db, 1, alreadyRefundedOrder.ID, alreadyRefundedOrder.OrderNo, constants.ProcurementStatusFailedDefinitive)
	db.Model(alreadyProc).UpdateColumns(map[string]any{
		"expected_quantity": 1,
		"error_message":     "product_out_of_stock",
		"updated_at":        now.Add(-10 * time.Minute),
	})

	freshProc := createTestProcurementOrder(t, db, 1, freshOrder.ID, freshOrder.OrderNo, constants.ProcurementStatusFailedDefinitive)
	db.Model(freshProc).UpdateColumns(map[string]any{
		"expected_quantity": 1,
		"error_message":     "product_out_of_stock",
		"updated_at":        now.Add(-30 * time.Second),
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
	refundSpy := &flakyAutoRefundPort{
		refunder:    orderwiring.NewAutoRefunder(orderStore, refundSvc),
		failNext:    1,
		refundedIDs: map[uint]struct{}{alreadyRefundedOrder.ID: {}},
	}

	svc := procurementapp.NewService(procurementapp.Options{
		Repository:  procurementgormstore.New(db),
		Orders:      procurementorder.New(orderStore),
		Connections: procurementupstream.New(newTestSiteConnectionService(db, "test-key", t.TempDir())),
		Queue:       &recordingEnqueuer{},
		OrderRefund: refundSpy,
	})

	if err := refundSpy.RefundProcurementFailure(procurementcontract.AutoRefundInput{
		OrderID:     pendingOrder.ID,
		FailedCount: 1,
		TotalCount:  1,
		Reference:   fmt.Sprintf("proc_order_refund:%d", pendingProc.ID),
		Remark:      "product_out_of_stock",
	}); err == nil {
		t.Fatalf("expected initial refund attempt to fail transiently")
	}
	refundSpy.totalCalls = 0

	svc.SyncAcceptedOrders()

	if refundSpy.totalCalls != 1 {
		t.Fatalf("expected exactly 1 recovery refund call on first poll, got %d", refundSpy.totalCalls)
	}
	if refundSpy.redundantCnt != 0 {
		t.Fatalf("expected 0 redundant refund calls on already-refunded order, got %d", refundSpy.redundantCnt)
	}

	var reloadedPending orderdomain.Order
	if err := db.First(&reloadedPending, pendingOrder.ID).Error; err != nil {
		t.Fatalf("reload pending order: %v", err)
	}
	if reloadedPending.Status != constants.OrderStatusRefunded || !reloadedPending.RefundedAmount.Decimal.Equal(amount.Decimal) {
		t.Fatalf("expected pending order refunded 75.00, got status=%q refunded=%s", reloadedPending.Status, reloadedPending.RefundedAmount.String())
	}

	var reloadedFresh orderdomain.Order
	if err := db.First(&reloadedFresh, freshOrder.ID).Error; err != nil {
		t.Fatalf("reload fresh order: %v", err)
	}
	if reloadedFresh.Status != constants.OrderStatusPaid {
		t.Fatalf("expected fresh (<2min) failed_definitive order untouched, got status=%q", reloadedFresh.Status)
	}

	acct, err := walletStore.GetAccountByUserID(buyer.ID)
	if err != nil || acct == nil || !acct.Balance.Decimal.Equal(amount.Decimal) {
		t.Fatalf("expected buyer wallet balance 75.00, got acct=%+v err=%v", acct, err)
	}

	var txnCount int64
	wantRef := fmt.Sprintf("proc_order_refund:%d", pendingProc.ID)
	if err := db.Model(&walletdomain.Transaction{}).Where("reference = ?", wantRef).Count(&txnCount).Error; err != nil || txnCount != 1 {
		t.Fatalf("expected 1 wallet txn with ref %s, got count=%d err=%v", wantRef, txnCount, err)
	}

	svc.SyncAcceptedOrders()
	if refundSpy.totalCalls != 1 {
		t.Fatalf("expected second poll to skip already-recovered order, totalCalls=%d", refundSpy.totalCalls)
	}
	acctAfterSecond, err := walletStore.GetAccountByUserID(buyer.ID)
	if err != nil || !acctAfterSecond.Balance.Decimal.Equal(amount.Decimal) {
		t.Fatalf("expected buyer wallet unchanged at 75.00 after second poll, got %+v err=%v", acctAfterSecond, err)
	}
}

func BenchmarkRequeueStalledSubmissions(b *testing.B) {
	db := setupProcurementBenchDB(b)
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
		b.Fatalf("automigrate extra bench tables: %v", err)
	}

	buyer := &userdomain.User{
		Email:        "bench-r3@example.com",
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := db.Create(buyer).Error; err != nil {
		b.Fatalf("create buyer: %v", err)
	}

	now := time.Now()
	histUpdated := now.Add(-1 * time.Hour)
	pendingUpdated := now.Add(-10 * time.Minute)
	paidAt := now.Add(-2 * time.Hour)
	amount := money.FromDecimal(decimal.RequireFromString("50.00"))

	refundedIDs := make(map[uint]struct{}, 500)
	for i := 0; i < 500; i++ {
		ord := &orderdomain.Order{
			OrderNo:        fmt.Sprintf("BENCH-R3-HIST-%04d", i),
			UserID:         buyer.ID,
			Status:         constants.OrderStatusRefunded,
			Currency:       "CNY",
			OriginalAmount: amount,
			TotalAmount:    amount,
			RefundedAmount: amount,
			PaidAt:         &paidAt,
		}
		if err := db.Create(ord).Error; err != nil {
			b.Fatalf("create hist order %d: %v", i, err)
		}
		refundedIDs[ord.ID] = struct{}{}
		proc := &ProcurementOrder{
			ConnectionID:     1,
			LocalOrderID:     ord.ID,
			LocalOrderNo:     ord.OrderNo,
			ExternalReqNo:    ord.OrderNo,
			ExpectedQuantity: 1,
			Status:           constants.ProcurementStatusFailedDefinitive,
			LocalSellAmount:  amount,
			Currency:         "CNY",
			ErrorMessage:     "product_out_of_stock",
			TraceID:          fmt.Sprintf("bench-hist-%d", i),
		}
		if err := db.Create(proc).Error; err != nil {
			b.Fatalf("create hist proc %d: %v", i, err)
		}
		if err := db.Model(proc).UpdateColumn("updated_at", histUpdated).Error; err != nil {
			b.Fatalf("backdate hist proc %d: %v", i, err)
		}
	}

	pendingOrderIDs := make([]uint, 0, 10)
	pendingRefs := make([]string, 0, 10)
	for i := 0; i < 10; i++ {
		ord := &orderdomain.Order{
			OrderNo:        fmt.Sprintf("BENCH-R3-PEND-%02d", i),
			UserID:         buyer.ID,
			Status:         constants.OrderStatusPaid,
			Currency:       "CNY",
			OriginalAmount: amount,
			TotalAmount:    amount,
			PaidAt:         &paidAt,
		}
		if err := db.Create(ord).Error; err != nil {
			b.Fatalf("create pending order %d: %v", i, err)
		}
		pendingOrderIDs = append(pendingOrderIDs, ord.ID)
		proc := &ProcurementOrder{
			ConnectionID:     1,
			LocalOrderID:     ord.ID,
			LocalOrderNo:     ord.OrderNo,
			ExternalReqNo:    ord.OrderNo,
			ExpectedQuantity: 1,
			Status:           constants.ProcurementStatusFailedDefinitive,
			LocalSellAmount:  amount,
			Currency:         "CNY",
			ErrorMessage:     "product_out_of_stock",
			TraceID:          fmt.Sprintf("bench-pend-%d", i),
		}
		if err := db.Create(proc).Error; err != nil {
			b.Fatalf("create pending proc %d: %v", i, err)
		}
		if err := db.Model(proc).UpdateColumn("updated_at", pendingUpdated).Error; err != nil {
			b.Fatalf("backdate pending proc %d: %v", i, err)
		}
		pendingRefs = append(pendingRefs, fmt.Sprintf("proc_order_refund:%d", proc.ID))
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
	refundSpy := &flakyAutoRefundPort{
		refunder:    orderwiring.NewAutoRefunder(orderStore, refundSvc),
		refundedIDs: refundedIDs,
	}

	svc := procurementapp.NewService(procurementapp.Options{
		Repository:  procurementgormstore.New(db),
		Orders:      procurementorder.New(orderStore),
		Connections: procurementupstream.New(newTestSiteConnectionService(db, "bench-key", b.TempDir())),
		Queue:       &recordingEnqueuer{},
		OrderRefund: refundSpy,
	})

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i > 0 {
			b.StopTimer()
			if err := db.Model(&orderdomain.Order{}).
				Where("id IN ?", pendingOrderIDs).
				Updates(map[string]any{"status": constants.OrderStatusPaid, "refunded_amount": money.FromDecimal(decimal.Zero)}).Error; err != nil {
				b.Fatalf("reset pending orders: %v", err)
			}
			if err := db.Where("reference IN ?", pendingRefs).Delete(&walletdomain.Transaction{}).Error; err != nil {
				b.Fatalf("reset wallet txns: %v", err)
			}
			if err := db.Where("order_id IN ?", pendingOrderIDs).Delete(&orderdomain.OrderRefundRecord{}).Error; err != nil {
				b.Fatalf("reset refund records: %v", err)
			}
			refundSpy.totalCalls = 0
			refundSpy.redundantCnt = 0
			b.StartTimer()
		}
		svc.SyncAcceptedOrders()
		b.StopTimer()
		if refundSpy.totalCalls != 10 {
			b.Fatalf("expected 10 recovery refund calls per scan, got %d", refundSpy.totalCalls)
		}
		if refundSpy.redundantCnt != 0 {
			b.Fatalf("redundant refund calls on already-refunded orders: %d", refundSpy.redundantCnt)
		}
		b.StartTimer()
	}
	b.StopTimer()
}

func TestPollAndCallback_TerminalStatesNotifyOperationTerminationHook(t *testing.T) {
	t.Run("poll_provision_failed_notifies_failed", func(t *testing.T) {
		db := setupProcurementTestDB(t)
		ord := createProcTestOrder(t, db, "POLL-HOOK-FAIL", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"order_id": 5001,
				"order_no": "UP-5001",
				"status":   "provision_failed",
			})
		}))
		defer server.Close()

		connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
		conn, _ := connSvc.Create(siteconnectionapp.CreateInput{
			Name: "poll-fail-conn", BaseURL: server.URL,
			ApiKey: "k", ApiSecret: "s", Protocol: constants.ConnectionProtocolDujiaoNext,
		})
		proc := createTestProcurementOrder(t, db, conn.ID, ord.ID, ord.OrderNo, constants.ProcurementStatusAccepted)
		db.Model(proc).Updates(map[string]any{"upstream_order_id": uint(5001), "upstream_order_no": "UP-5001"})

		termHook := &recordingOperationTerminationHook{}
		orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
		svc := procurementapp.NewService(procurementapp.Options{
			Repository:               procurementgormstore.New(db),
			Orders:                   procurementorder.New(orderStore),
			Connections:              procurementupstream.New(connSvc),
			OperationTerminationHook: termHook,
		})
		if err := svc.PollUpstreamStatus(proc.ID); err != nil {
			t.Fatalf("PollUpstreamStatus: %v", err)
		}
		hooks := termHook.snapshot()
		if len(hooks) != 1 || hooks[0].LocalOrderID != ord.ID || hooks[0].Status != constants.StaticIPOperationStatusFailed {
			t.Fatalf("expected failed termination hook on provision_failed, got %+v", hooks)
		}
	})

	t.Run("callback_partial_failed_notifies_failed", func(t *testing.T) {
		db := setupProcurementTestDB(t)
		ord := createProcTestOrder(t, db, "CB-HOOK-PARTIAL", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)
		proc := createTestProcurementOrder(t, db, 1, ord.ID, ord.OrderNo, constants.ProcurementStatusAccepted)
		db.Model(proc).Update("expected_quantity", 2)

		termHook := &recordingOperationTerminationHook{}
		orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
		svc := procurementapp.NewService(procurementapp.Options{
			Repository:               procurementgormstore.New(db),
			Orders:                   procurementorder.New(orderStore),
			OperationTerminationHook: termHook,
		})
		if err := svc.HandleUpstreamCallback(proc.ID, "partial_failed", &procurementcontract.Fulfillment{SuccessCount: 1}); err != nil {
			t.Fatalf("HandleUpstreamCallback partial_failed: %v", err)
		}
		hooks := termHook.snapshot()
		if len(hooks) != 1 || hooks[0].LocalOrderID != ord.ID || hooks[0].Status != constants.StaticIPOperationStatusFailed {
			t.Fatalf("expected failed termination hook on partial_failed, got %+v", hooks)
		}
	})

	t.Run("callback_canceled_notifies_canceled", func(t *testing.T) {
		db := setupProcurementTestDB(t)
		ord := createProcTestOrder(t, db, "CB-HOOK-CANCELED", constants.OrderStatusFulfilling, constants.FulfillmentTypeUpstream)
		proc := createTestProcurementOrder(t, db, 1, ord.ID, ord.OrderNo, constants.ProcurementStatusAccepted)

		termHook := &recordingOperationTerminationHook{}
		orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
		svc := procurementapp.NewService(procurementapp.Options{
			Repository:               procurementgormstore.New(db),
			Orders:                   procurementorder.New(orderStore),
			OperationTerminationHook: termHook,
		})
		if err := svc.HandleUpstreamCallback(proc.ID, "canceled", nil); err != nil {
			t.Fatalf("HandleUpstreamCallback canceled: %v", err)
		}
		hooks := termHook.snapshot()
		if len(hooks) != 1 || hooks[0].LocalOrderID != ord.ID || hooks[0].Status != constants.StaticIPOperationStatusCanceled {
			t.Fatalf("expected canceled termination hook on upstream canceled, got %+v", hooks)
		}
	})
}

func TestPollUpstreamStatus_ProvisionFailedAutoRefundsMemberOrder(t *testing.T) {
	t.Run("member_order_refunds_wallet_and_syncs_parent_idempotently", func(t *testing.T) {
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
			t.Fatalf("automigrate extra tables: %v", err)
		}

		now := time.Now()
		paidAt := now.Add(-10 * time.Minute)
		amount := money.FromDecimal(decimal.RequireFromString("75.00"))

		buyer := &userdomain.User{
			Email:        "provision-failed-buyer@example.com",
			PasswordHash: "hash",
			Status:       constants.UserStatusActive,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := db.Create(buyer).Error; err != nil {
			t.Fatalf("create buyer: %v", err)
		}

		parentOrder := &orderdomain.Order{
			OrderNo:        "PF-PARENT-001",
			UserID:         buyer.ID,
			Status:         constants.OrderStatusFulfilling,
			Currency:       "CNY",
			OriginalAmount: amount,
			TotalAmount:    amount,
			PaidAt:         &paidAt,
		}
		if err := db.Create(parentOrder).Error; err != nil {
			t.Fatalf("create parent order: %v", err)
		}

		childOrder := &orderdomain.Order{
			ParentID:       &parentOrder.ID,
			OrderNo:        "PF-CHILD-001",
			UserID:         buyer.ID,
			Status:         constants.OrderStatusFulfilling,
			Currency:       "CNY",
			OriginalAmount: amount,
			TotalAmount:    amount,
			PaidAt:         &paidAt,
		}
		if err := db.Create(childOrder).Error; err != nil {
			t.Fatalf("create child order: %v", err)
		}

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"order_id": 6001,
				"order_no": "UP-PF-6001",
				"status":   "provision_failed",
			})
		}))
		defer server.Close()

		connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
		conn, err := connSvc.Create(siteconnectionapp.CreateInput{
			Name:      "poll-provision-failed-member",
			BaseURL:   server.URL,
			ApiKey:    "k",
			ApiSecret: "s",
			Protocol:  constants.ConnectionProtocolDujiaoNext,
		})
		if err != nil {
			t.Fatalf("create connection: %v", err)
		}

		proc := createTestProcurementOrder(t, db, conn.ID, childOrder.ID, childOrder.OrderNo, constants.ProcurementStatusAccepted)
		if err := db.Model(proc).Updates(map[string]any{
			"upstream_order_id": uint(6001),
			"upstream_order_no": "UP-PF-6001",
			"expected_quantity": 2,
		}).Error; err != nil {
			t.Fatalf("update procurement order: %v", err)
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
		refundPort := &flakyAutoRefundPort{
			refunder: orderwiring.NewAutoRefunder(orderStore, refundSvc),
		}
		termHook := &recordingOperationTerminationHook{}

		svc := procurementapp.NewService(procurementapp.Options{
			Repository:               procurementgormstore.New(db),
			Orders:                   procurementorder.New(orderStore),
			Connections:              procurementupstream.New(connSvc),
			OrderLifecycle:           procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
			OrderRefund:              refundPort,
			OperationTerminationHook: termHook,
		})

		if err := svc.PollUpstreamStatus(proc.ID); err != nil {
			t.Fatalf("PollUpstreamStatus: %v", err)
		}

		var updatedProc ProcurementOrder
		if err := db.First(&updatedProc, proc.ID).Error; err != nil {
			t.Fatalf("reload procurement order: %v", err)
		}
		if updatedProc.Status != constants.ProcurementStatusFailedDefinitive {
			t.Fatalf("expected procurement status %q, got %q", constants.ProcurementStatusFailedDefinitive, updatedProc.Status)
		}

		var updatedChild orderdomain.Order
		if err := db.First(&updatedChild, childOrder.ID).Error; err != nil {
			t.Fatalf("reload child order: %v", err)
		}
		if updatedChild.Status != constants.OrderStatusRefunded || !updatedChild.RefundedAmount.Decimal.Equal(amount.Decimal) {
			t.Fatalf("expected child order refunded 75.00, got status=%q refunded=%s", updatedChild.Status, updatedChild.RefundedAmount.String())
		}

		var updatedParent orderdomain.Order
		if err := db.First(&updatedParent, parentOrder.ID).Error; err != nil {
			t.Fatalf("reload parent order: %v", err)
		}
		if updatedParent.Status != constants.OrderStatusRefunded || !updatedParent.RefundedAmount.Decimal.Equal(amount.Decimal) {
			t.Fatalf("expected parent order refunded 75.00, got status=%q refunded=%s", updatedParent.Status, updatedParent.RefundedAmount.String())
		}

		acct, err := walletStore.GetAccountByUserID(buyer.ID)
		if err != nil || acct == nil || !acct.Balance.Decimal.Equal(amount.Decimal) {
			t.Fatalf("expected buyer wallet balance 75.00, got acct=%+v err=%v", acct, err)
		}

		wantRef := fmt.Sprintf("proc_order_refund:%d", proc.ID)
		var txnCount int64
		if err := db.Model(&walletdomain.Transaction{}).Where("reference = ?", wantRef).Count(&txnCount).Error; err != nil || txnCount != 1 {
			t.Fatalf("expected 1 wallet refund txn with ref %s, got count=%d err=%v", wantRef, txnCount, err)
		}

		hooks := termHook.snapshot()
		if len(hooks) != 1 || hooks[0].LocalOrderID != childOrder.ID || hooks[0].Status != constants.StaticIPOperationStatusFailed {
			t.Fatalf("expected 1 failed termination hook for child order %d, got %+v", childOrder.ID, hooks)
		}
		if refundPort.totalCalls != 1 {
			t.Fatalf("expected 1 auto-refund call, got %d", refundPort.totalCalls)
		}

		if err := svc.HandleUpstreamCallback(proc.ID, "provision_failed", nil); err != nil {
			t.Fatalf("replay HandleUpstreamCallback: %v", err)
		}
		if refundPort.totalCalls != 1 {
			t.Fatalf("expected replay callback to skip auto-refund, totalCalls=%d", refundPort.totalCalls)
		}
		if len(termHook.snapshot()) != 1 {
			t.Fatalf("expected replay callback not to duplicate termination hook, got %+v", termHook.snapshot())
		}
		acctAfterReplay, err := walletStore.GetAccountByUserID(buyer.ID)
		if err != nil || acctAfterReplay == nil || !acctAfterReplay.Balance.Decimal.Equal(amount.Decimal) {
			t.Fatalf("expected buyer wallet balance unchanged at 75.00 after replay, got acct=%+v err=%v", acctAfterReplay, err)
		}
		var txnCountAfterReplay int64
		if err := db.Model(&walletdomain.Transaction{}).Where("reference = ?", wantRef).Count(&txnCountAfterReplay).Error; err != nil || txnCountAfterReplay != 1 {
			t.Fatalf("expected wallet txn count unchanged at 1 after replay, got count=%d err=%v", txnCountAfterReplay, err)
		}
	})

	t.Run("guest_order_stays_rejected_without_wallet_refund", func(t *testing.T) {
		db := setupProcurementTestDB(t)
		now := time.Now()
		paidAt := now.Add(-10 * time.Minute)
		amount := money.FromDecimal(decimal.RequireFromString("50.00"))

		guestOrder := &orderdomain.Order{
			OrderNo:        "PF-GUEST-001",
			UserID:         0,
			GuestEmail:     "guest-pf@example.com",
			Status:         constants.OrderStatusFulfilling,
			Currency:       "CNY",
			OriginalAmount: amount,
			TotalAmount:    amount,
			PaidAt:         &paidAt,
		}
		if err := db.Create(guestOrder).Error; err != nil {
			t.Fatalf("create guest order: %v", err)
		}

		proc := createTestProcurementOrder(t, db, 1, guestOrder.ID, guestOrder.OrderNo, constants.ProcurementStatusAccepted)
		refundStub := &recordingAutoRefundPort{}
		termHook := &recordingOperationTerminationHook{}
		orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")

		svc := procurementapp.NewService(procurementapp.Options{
			Repository:               procurementgormstore.New(db),
			Orders:                   procurementorder.New(orderStore),
			OrderRefund:              refundStub,
			OperationTerminationHook: termHook,
		})

		if err := svc.HandleUpstreamCallback(proc.ID, "provision_failed", nil); err != nil {
			t.Fatalf("HandleUpstreamCallback guest provision_failed: %v", err)
		}

		var updatedProc ProcurementOrder
		if err := db.First(&updatedProc, proc.ID).Error; err != nil {
			t.Fatalf("reload procurement order: %v", err)
		}
		if updatedProc.Status != constants.ProcurementStatusRejected {
			t.Fatalf("expected guest procurement status %q, got %q", constants.ProcurementStatusRejected, updatedProc.Status)
		}
		if len(refundStub.inputs) != 0 {
			t.Fatalf("expected no wallet refund for guest order, got %+v", refundStub.inputs)
		}
		var updatedGuest orderdomain.Order
		if err := db.First(&updatedGuest, guestOrder.ID).Error; err != nil {
			t.Fatalf("reload guest order: %v", err)
		}
		if updatedGuest.Status != constants.OrderStatusPaid {
			t.Fatalf("expected guest order rolled back to %q, got %q", constants.OrderStatusPaid, updatedGuest.Status)
		}
		hooks := termHook.snapshot()
		if len(hooks) != 1 || hooks[0].LocalOrderID != guestOrder.ID || hooks[0].Status != constants.StaticIPOperationStatusFailed {
			t.Fatalf("expected 1 failed termination hook for guest order, got %+v", hooks)
		}
	})

	t.Run("transient_refund_failure_recovered_by_stalled_sweep", func(t *testing.T) {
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
			t.Fatalf("automigrate extra tables: %v", err)
		}

		now := time.Now()
		paidAt := now.Add(-10 * time.Minute)
		amount := money.FromDecimal(decimal.RequireFromString("75.00"))

		buyer := &userdomain.User{
			Email:        "provision-failed-sweep-buyer@example.com",
			PasswordHash: "hash",
			Status:       constants.UserStatusActive,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := db.Create(buyer).Error; err != nil {
			t.Fatalf("create buyer: %v", err)
		}

		memberOrder := &orderdomain.Order{
			OrderNo:        "PF-SWEEP-001",
			UserID:         buyer.ID,
			Status:         constants.OrderStatusFulfilling,
			Currency:       "CNY",
			OriginalAmount: amount,
			TotalAmount:    amount,
			PaidAt:         &paidAt,
		}
		if err := db.Create(memberOrder).Error; err != nil {
			t.Fatalf("create member order: %v", err)
		}

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"order_id": 6002,
				"order_no": "UP-PF-6002",
				"status":   "provision_failed",
			})
		}))
		defer server.Close()

		connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
		conn, err := connSvc.Create(siteconnectionapp.CreateInput{
			Name:      "poll-provision-failed-sweep",
			BaseURL:   server.URL,
			ApiKey:    "k",
			ApiSecret: "s",
			Protocol:  constants.ConnectionProtocolDujiaoNext,
		})
		if err != nil {
			t.Fatalf("create connection: %v", err)
		}

		proc := createTestProcurementOrder(t, db, conn.ID, memberOrder.ID, memberOrder.OrderNo, constants.ProcurementStatusAccepted)
		if err := db.Model(proc).Updates(map[string]any{
			"upstream_order_id": uint(6002),
			"upstream_order_no": "UP-PF-6002",
			"expected_quantity": 2,
		}).Error; err != nil {
			t.Fatalf("update procurement order: %v", err)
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
		refundPort := &flakyAutoRefundPort{
			refunder: orderwiring.NewAutoRefunder(orderStore, refundSvc),
			failNext: 1,
		}

		svc := procurementapp.NewService(procurementapp.Options{
			Repository:  procurementgormstore.New(db),
			Orders:      procurementorder.New(orderStore),
			Connections: procurementupstream.New(connSvc),
			OrderRefund: refundPort,
		})

		if err := svc.PollUpstreamStatus(proc.ID); err != nil {
			t.Fatalf("PollUpstreamStatus: %v", err)
		}

		var updatedProc ProcurementOrder
		if err := db.First(&updatedProc, proc.ID).Error; err != nil {
			t.Fatalf("reload procurement order: %v", err)
		}
		if updatedProc.Status != constants.ProcurementStatusFailedDefinitive {
			t.Fatalf("expected procurement status %q, got %q", constants.ProcurementStatusFailedDefinitive, updatedProc.Status)
		}
		if refundPort.totalCalls != 1 {
			t.Fatalf("expected 1 failed inline refund call, got %d", refundPort.totalCalls)
		}

		var orderBeforeSweep orderdomain.Order
		if err := db.First(&orderBeforeSweep, memberOrder.ID).Error; err != nil {
			t.Fatalf("reload member order before sweep: %v", err)
		}
		if orderBeforeSweep.Status != constants.OrderStatusPaid || !orderBeforeSweep.RefundedAmount.Decimal.IsZero() {
			t.Fatalf("expected member order rolled back to paid before sweep, got status=%q refunded=%s", orderBeforeSweep.Status, orderBeforeSweep.RefundedAmount.String())
		}

		if err := db.Model(proc).UpdateColumn("updated_at", time.Now().Add(-3*time.Minute)).Error; err != nil {
			t.Fatalf("backdate procurement updated_at: %v", err)
		}

		svc.SyncAcceptedOrders()

		if refundPort.totalCalls != 2 {
			t.Fatalf("expected stalled sweep to retry refund once (totalCalls=2), got %d", refundPort.totalCalls)
		}

		var recoveredOrder orderdomain.Order
		if err := db.First(&recoveredOrder, memberOrder.ID).Error; err != nil {
			t.Fatalf("reload member order after sweep: %v", err)
		}
		if recoveredOrder.Status != constants.OrderStatusRefunded || !recoveredOrder.RefundedAmount.Decimal.Equal(amount.Decimal) {
			t.Fatalf("expected member order refunded 75.00 after sweep, got status=%q refunded=%s", recoveredOrder.Status, recoveredOrder.RefundedAmount.String())
		}

		acct, err := walletStore.GetAccountByUserID(buyer.ID)
		if err != nil || acct == nil || !acct.Balance.Decimal.Equal(amount.Decimal) {
			t.Fatalf("expected buyer wallet balance 75.00 after sweep, got acct=%+v err=%v", acct, err)
		}

		wantRef := fmt.Sprintf("proc_order_refund:%d", proc.ID)
		var txnCount int64
		if err := db.Model(&walletdomain.Transaction{}).Where("reference = ?", wantRef).Count(&txnCount).Error; err != nil || txnCount != 1 {
			t.Fatalf("expected 1 wallet refund txn with ref %s, got count=%d err=%v", wantRef, txnCount, err)
		}

		svc.SyncAcceptedOrders()
		if refundPort.totalCalls != 2 {
			t.Fatalf("expected second sweep to skip already-refunded order, totalCalls=%d", refundPort.totalCalls)
		}
	})

	t.Run("missing_order_refund_wiring_falls_back_to_rejected", func(t *testing.T) {
		db := setupProcurementTestDB(t)
		now := time.Now()
		paidAt := now.Add(-10 * time.Minute)
		amount := money.FromDecimal(decimal.RequireFromString("75.00"))

		memberOrder := &orderdomain.Order{
			OrderNo:        "PF-NO-REFUND-WIRE-001",
			UserID:         42,
			Status:         constants.OrderStatusFulfilling,
			Currency:       "CNY",
			OriginalAmount: amount,
			TotalAmount:    amount,
			PaidAt:         &paidAt,
		}
		if err := db.Create(memberOrder).Error; err != nil {
			t.Fatalf("create member order: %v", err)
		}

		proc := createTestProcurementOrder(t, db, 1, memberOrder.ID, memberOrder.OrderNo, constants.ProcurementStatusAccepted)
		termHook := &recordingOperationTerminationHook{}
		orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")

		svc := procurementapp.NewService(procurementapp.Options{
			Repository:               procurementgormstore.New(db),
			Orders:                   procurementorder.New(orderStore),
			OperationTerminationHook: termHook,
		})

		if err := svc.HandleUpstreamCallback(proc.ID, "provision_failed", nil); err != nil {
			t.Fatalf("HandleUpstreamCallback without OrderRefund: %v", err)
		}

		var updatedProc ProcurementOrder
		if err := db.First(&updatedProc, proc.ID).Error; err != nil {
			t.Fatalf("reload procurement order: %v", err)
		}
		if updatedProc.Status != constants.ProcurementStatusRejected {
			t.Fatalf("expected procurement status %q when OrderRefund is nil, got %q", constants.ProcurementStatusRejected, updatedProc.Status)
		}

		var updatedOrder orderdomain.Order
		if err := db.First(&updatedOrder, memberOrder.ID).Error; err != nil {
			t.Fatalf("reload member order: %v", err)
		}
		if updatedOrder.Status != constants.OrderStatusPaid {
			t.Fatalf("expected member order rolled back to %q, got %q", constants.OrderStatusPaid, updatedOrder.Status)
		}

		hooks := termHook.snapshot()
		if len(hooks) != 1 || hooks[0].LocalOrderID != memberOrder.ID || hooks[0].Status != constants.StaticIPOperationStatusFailed {
			t.Fatalf("expected 1 failed termination hook for member order, got %+v", hooks)
		}
	})
}
