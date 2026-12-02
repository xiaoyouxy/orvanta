package procurement_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	"github.com/dujiao-next/internal/constants"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	procurementgormstore "github.com/dujiao-next/internal/modules/procurement/infrastructure/gormstore"
	procurementhttp "github.com/dujiao-next/internal/modules/procurement/transport/http"
	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

func TestProcurementStoreExcludesSoftDeletedRows(t *testing.T) {
	db := setupProcurementTestDB(t)
	order := createProcTestOrder(t, db, "PROC-SOFT-DELETED", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
	proc := createTestProcurementOrder(t, db, 1, order.ID, order.OrderNo, constants.ProcurementStatusAccepted)

	deletedAt := time.Now()
	if err := db.Model(&procurementdomain.Order{}).
		Where("id = ?", proc.ID).
		Update("deleted_at", deletedAt).Error; err != nil {
		t.Fatalf("soft delete procurement order: %v", err)
	}

	svc := newTestProcurementService(db, newTestSiteConnectionService(db, "test-key", t.TempDir()))
	if _, err := svc.GetByID(proc.ID); !errors.Is(err, procurementcontract.ErrNotFound) {
		t.Fatalf("GetByID error = %v, want ErrNotFound", err)
	}
	orders, total, err := svc.List(ListFilter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 0 || len(orders) != 0 {
		t.Fatalf("List returned soft-deleted row: total=%d len=%d", total, len(orders))
	}
	stats, err := svc.StatsByStatus(ListFilter{})
	if err != nil {
		t.Fatalf("StatsByStatus: %v", err)
	}
	if stats[constants.ProcurementStatusAccepted] != 0 {
		t.Fatalf("StatsByStatus counted soft-deleted row: %v", stats)
	}
}

func TestProcurement_GetByID_DoesNotIncludeLocalRefundRecords(t *testing.T) {
	db := setupProcurementTestDB(t)

	parent := createProcTestOrder(t, db, "PROC-PARENT-001", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
	child := createProcTestOrder(t, db, "PROC-CHILD-001", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
	if err := db.Model(&child).Update("parent_id", parent.ID).Error; err != nil {
		t.Fatalf("set child parent: %v", err)
	}

	proc := createTestProcurementOrder(t, db, 1, child.ID, child.OrderNo, constants.ProcurementStatusAccepted)

	localRecord := &orderdomain.OrderRefundRecord{
		OrderID:    child.ID,
		Type:       constants.OrderRefundTypeManual,
		Amount:     money.FromDecimal(decimal.NewFromFloat(10.5)),
		Currency:   "CNY",
		Remark:     "local refund",
		GuestEmail: "guest-local@example.com",
	}
	if err := db.Create(localRecord).Error; err != nil {
		t.Fatalf("create local refund record: %v", err)
	}

	parentRecord := &orderdomain.OrderRefundRecord{
		OrderID:    parent.ID,
		Type:       constants.OrderRefundTypeWallet,
		Amount:     money.FromDecimal(decimal.NewFromFloat(7.25)),
		Currency:   "CNY",
		Remark:     "parent refund",
		GuestEmail: "guest-parent@example.com",
	}
	if err := db.Create(parentRecord).Error; err != nil {
		t.Fatalf("create parent refund record: %v", err)
	}

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	svc := newTestProcurementService(db, connSvc)

	got, err := svc.GetByID(proc.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got == nil {
		t.Fatal("expected procurement order")
	}
	if got.UpstreamRefundedAmount != "" || len(got.UpstreamRefundRecords) != 0 {
		t.Fatalf("expected no upstream refund fields, got refunded_amount=%q records=%d", got.UpstreamRefundedAmount, len(got.UpstreamRefundRecords))
	}
}

func TestProcurement_FillParentOrderNo_BackfillsLocalRefundedAmountFromParent(t *testing.T) {
	db := setupProcurementTestDB(t)

	parent := createProcTestOrder(t, db, "PROC-PARENT-REFUND-001", constants.OrderStatusPartiallyRefunded, constants.FulfillmentTypeUpstream)
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", parent.ID).Updates(map[string]interface{}{
		"refunded_amount": money.FromDecimal(decimal.NewFromFloat(12.34)),
	}).Error; err != nil {
		t.Fatalf("set parent refunded_amount: %v", err)
	}

	child := createProcTestOrder(t, db, "PROC-CHILD-REFUND-001", constants.OrderStatusPartiallyRefunded, constants.FulfillmentTypeUpstream)
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", child.ID).Update("parent_id", parent.ID).Error; err != nil {
		t.Fatalf("set child parent: %v", err)
	}

	proc := createTestProcurementOrder(t, db, 1, child.ID, child.OrderNo, constants.ProcurementStatusAccepted)
	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	svc := newTestProcurementService(db, connSvc)

	got, err := svc.GetByID(proc.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got == nil || got.LocalOrder == nil {
		t.Fatalf("expected procurement with local_order, got %+v", got)
	}

	svc.FillParentOrderNo(got)

	if got.ParentOrderNo != parent.OrderNo {
		t.Fatalf("expected parent_order_no %q, got %q", parent.OrderNo, got.ParentOrderNo)
	}
	if got.LocalOrder.RefundedAmount.String() != "12.34" {
		t.Fatalf("expected local_order.refunded_amount 12.34, got %s", got.LocalOrder.RefundedAmount.String())
	}
}

func TestProcurement_List_BackfillsChildLocalRefundedAmountFromParent(t *testing.T) {
	db := setupProcurementTestDB(t)

	parent := createProcTestOrder(t, db, "PROC-LIST-PARENT-REFUND-001", constants.OrderStatusPartiallyRefunded, constants.FulfillmentTypeUpstream)
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", parent.ID).Updates(map[string]interface{}{
		"refunded_amount": money.FromDecimal(decimal.NewFromFloat(8.88)),
	}).Error; err != nil {
		t.Fatalf("set parent refunded_amount: %v", err)
	}

	child := createProcTestOrder(t, db, "PROC-LIST-CHILD-REFUND-001", constants.OrderStatusPartiallyRefunded, constants.FulfillmentTypeUpstream)
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", child.ID).Update("parent_id", parent.ID).Error; err != nil {
		t.Fatalf("set child parent: %v", err)
	}

	proc := createTestProcurementOrder(t, db, 1, child.ID, child.OrderNo, constants.ProcurementStatusAccepted)
	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	svc := newTestProcurementService(db, connSvc)

	orders, total, err := svc.List(ListFilter{
		LocalOrderNo: child.OrderNo,
		Page:         1,
		PageSize:     20,
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 1 || len(orders) != 1 || orders[0].ID != proc.ID {
		t.Fatalf("unexpected procurement list result: total=%d len=%d orders=%+v", total, len(orders), orders)
	}
	if orders[0].ParentOrderNo != parent.OrderNo {
		t.Fatalf("expected parent_order_no %q, got %q", parent.OrderNo, orders[0].ParentOrderNo)
	}
	if orders[0].LocalOrder == nil {
		t.Fatalf("expected local_order in list result")
	}
	if orders[0].LocalOrder.RefundedAmount.String() != "8.88" {
		t.Fatalf("expected local_order.refunded_amount 8.88, got %s", orders[0].LocalOrder.RefundedAmount.String())
	}
}

func TestProcurement_List_DoesNotIncludeLocalRefundRecords(t *testing.T) {
	db := setupProcurementTestDB(t)

	order := createProcTestOrder(t, db, "PROC-LIST-REFUND-001", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
	proc := createTestProcurementOrder(t, db, 1, order.ID, order.OrderNo, constants.ProcurementStatusAccepted)

	record := &orderdomain.OrderRefundRecord{
		OrderID:  order.ID,
		Type:     constants.OrderRefundTypeManual,
		Amount:   money.FromDecimal(decimal.NewFromInt(12)),
		Currency: "CNY",
		Remark:   "list refund",
		UserID:   1,
	}
	if err := db.Create(record).Error; err != nil {
		t.Fatalf("create refund record: %v", err)
	}

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	svc := newTestProcurementService(db, connSvc)

	orders, total, err := svc.List(ListFilter{
		LocalOrderNo: order.OrderNo,
		Page:         1,
		PageSize:     20,
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 1 {
		t.Fatalf("expected total 1, got %d", total)
	}
	if len(orders) != 1 || orders[0].ID != proc.ID {
		t.Fatalf("unexpected procurement list result: %+v", orders)
	}
	if orders[0].UpstreamRefundedAmount != "" || len(orders[0].UpstreamRefundRecords) != 0 {
		t.Fatalf("expected no upstream refund fields in list result, got refunded_amount=%q records=%d", orders[0].UpstreamRefundedAmount, len(orders[0].UpstreamRefundRecords))
	}
}

func TestProcurement_GetByID_SyncsUpstreamRefundStatusAndRecords(t *testing.T) {
	db := setupProcurementTestDB(t)
	order := createProcTestOrder(t, db, "PROC-UPSTREAM-REFUND-001", constants.OrderStatusDelivered, constants.FulfillmentTypeUpstream)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"order_id":        999,
			"order_no":        "UP-999",
			"status":          "partially_refunded",
			"amount":          "50.00",
			"refunded_amount": "10.00",
			"currency":        "CNY",
			"refund_records": []map[string]any{
				{
					"id":         101,
					"type":       "manual",
					"amount":     "10.00",
					"currency":   "CNY",
					"remark":     "upstream partial refund",
					"created_at": time.Now().Format(time.RFC3339),
				},
			},
		})
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:      "upstream-refund",
		BaseURL:   server.URL,
		ApiKey:    "key",
		ApiSecret: "secret",
		Protocol:  constants.ConnectionProtocolDujiaoNext,
	})
	if err != nil {
		t.Fatalf("create connection: %v", err)
	}

	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, constants.ProcurementStatusFulfilled)
	if err := db.Model(&ProcurementOrder{}).Where("id = ?", proc.ID).Updates(map[string]interface{}{
		"upstream_order_id": uint(999),
		"upstream_order_no": "UP-999",
	}).Error; err != nil {
		t.Fatalf("set upstream order info: %v", err)
	}

	svc := newTestProcurementService(db, connSvc)
	got, err := svc.GetByID(proc.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got == nil {
		t.Fatal("expected procurement order")
	}
	if got.Status != constants.ProcurementStatusPartiallyRefunded {
		t.Fatalf("expected status %s, got %s", constants.ProcurementStatusPartiallyRefunded, got.Status)
	}
	if len(got.UpstreamRefundRecords) != 1 {
		t.Fatalf("expected 1 upstream_refund_records, got %d", len(got.UpstreamRefundRecords))
	}
	if id, ok := got.UpstreamRefundRecords[0]["id"].(int); !ok || id != 1 {
		t.Fatalf("expected upstream_refund_records[0].id = 1, got %#v", got.UpstreamRefundRecords[0]["id"])
	}
	if got.UpstreamRefundedAmount != "10.00" {
		t.Fatalf("expected upstream_refunded_amount 10.00, got %q", got.UpstreamRefundedAmount)
	}

	var refreshed ProcurementOrder
	if err := db.First(&refreshed, proc.ID).Error; err != nil {
		t.Fatalf("reload procurement order: %v", err)
	}
	if refreshed.Status != constants.ProcurementStatusPartiallyRefunded {
		t.Fatalf("expected persisted status %s, got %s", constants.ProcurementStatusPartiallyRefunded, refreshed.Status)
	}
}

func TestProcurement_List_SyncsUpstreamRefundStatusAndRecords(t *testing.T) {
	db := setupProcurementTestDB(t)
	order := createProcTestOrder(t, db, "PROC-UPSTREAM-REFUND-LIST-001", constants.OrderStatusDelivered, constants.FulfillmentTypeUpstream)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"order_id":        888,
			"order_no":        "UP-888",
			"status":          "partially_refunded",
			"amount":          "80.00",
			"refunded_amount": "8.00",
			"currency":        "CNY",
			"refund_records": []map[string]any{
				{"id": 201, "type": "wallet", "amount": "8.00", "currency": "CNY", "remark": "list upstream refund"},
			},
		})
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:      "upstream-refund-list",
		BaseURL:   server.URL,
		ApiKey:    "key",
		ApiSecret: "secret",
		Protocol:  constants.ConnectionProtocolDujiaoNext,
	})
	if err != nil {
		t.Fatalf("create connection: %v", err)
	}

	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, constants.ProcurementStatusFulfilled)
	if err := db.Model(&ProcurementOrder{}).Where("id = ?", proc.ID).Updates(map[string]interface{}{
		"upstream_order_id": uint(888),
		"upstream_order_no": "UP-888",
	}).Error; err != nil {
		t.Fatalf("set upstream order info: %v", err)
	}

	svc := newTestProcurementService(db, connSvc)
	orders, total, err := svc.List(ListFilter{
		LocalOrderNo: order.OrderNo,
		Page:         1,
		PageSize:     20,
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if total != 1 || len(orders) != 1 {
		t.Fatalf("unexpected list result: total=%d len=%d", total, len(orders))
	}
	if orders[0].Status != constants.ProcurementStatusPartiallyRefunded {
		t.Fatalf("expected list status %s, got %s", constants.ProcurementStatusPartiallyRefunded, orders[0].Status)
	}
	if len(orders[0].UpstreamRefundRecords) != 1 {
		t.Fatalf("expected 1 upstream_refund_records, got %d", len(orders[0].UpstreamRefundRecords))
	}
	if id, ok := orders[0].UpstreamRefundRecords[0]["id"].(int); !ok || id != 1 {
		t.Fatalf("expected upstream_refund_records[0].id = 1, got %#v", orders[0].UpstreamRefundRecords[0]["id"])
	}
	if orders[0].UpstreamRefundedAmount != "8.00" {
		t.Fatalf("expected upstream_refunded_amount 8.00, got %q", orders[0].UpstreamRefundedAmount)
	}
}

func TestProcurement_GetByID_WithoutUpstreamRefundOmitsRefundFields(t *testing.T) {
	db := setupProcurementTestDB(t)
	order := createProcTestOrder(t, db, "PROC-UPSTREAM-NO-REFUND-001", constants.OrderStatusDelivered, constants.FulfillmentTypeUpstream)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"order_id":        777,
			"order_no":        "UP-777",
			"status":          "fulfilled",
			"amount":          "66.00",
			"refunded_amount": "0.00",
			"currency":        "CNY",
			"refund_records":  []map[string]any{},
		})
	}))
	defer server.Close()

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:      "upstream-no-refund",
		BaseURL:   server.URL,
		ApiKey:    "key",
		ApiSecret: "secret",
		Protocol:  constants.ConnectionProtocolDujiaoNext,
	})
	if err != nil {
		t.Fatalf("create connection: %v", err)
	}

	proc := createTestProcurementOrder(t, db, conn.ID, order.ID, order.OrderNo, constants.ProcurementStatusFulfilled)
	if err := db.Model(&ProcurementOrder{}).Where("id = ?", proc.ID).Updates(map[string]interface{}{
		"upstream_order_id": uint(777),
		"upstream_order_no": "UP-777",
	}).Error; err != nil {
		t.Fatalf("set upstream order info: %v", err)
	}

	svc := newTestProcurementService(db, connSvc)
	got, err := svc.GetByID(proc.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got == nil {
		t.Fatal("expected procurement order")
	}
	if got.Status != constants.ProcurementStatusFulfilled {
		t.Fatalf("expected status %s, got %s", constants.ProcurementStatusFulfilled, got.Status)
	}
	if got.UpstreamRefundedAmount != "" {
		t.Fatalf("expected empty upstream_refunded_amount, got %q", got.UpstreamRefundedAmount)
	}
	if len(got.UpstreamRefundRecords) != 0 {
		t.Fatalf("expected empty upstream_refund_records, got %d", len(got.UpstreamRefundRecords))
	}

	payload, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal procurement order failed: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatalf("unmarshal procurement order payload failed: %v", err)
	}
	if _, ok := decoded["upstream_refunded_amount"]; ok {
		t.Fatalf("expected upstream_refunded_amount to be omitted when no upstream refund, payload=%s", string(payload))
	}
	if _, ok := decoded["upstream_refund_records"]; ok {
		t.Fatalf("expected upstream_refund_records to be omitted when no upstream refund, payload=%s", string(payload))
	}
	if _, ok := decoded["upstream_order_id"]; ok {
		t.Fatalf("expected upstream_order_id to be omitted from procurement payload, payload=%s", string(payload))
	}
}

func TestAllowsManualFulfillment(t *testing.T) {
	allowed := []string{
		constants.ProcurementStatusFailed,
		constants.ProcurementStatusRejected,
		constants.ProcurementStatusFailedDefinitive,
		constants.ProcurementStatusCanceled,
		"  FAILED ",
		"Rejected",
	}
	for _, status := range allowed {
		if !procurementcontract.AllowsManualFulfillment(status) {
			t.Errorf("AllowsManualFulfillment(%q) = false, want true", status)
		}
	}

	denied := []string{
		"",
		"  ",
		constants.ProcurementStatusPending,
		constants.ProcurementStatusSubmitted,
		constants.ProcurementStatusAccepted,
		constants.ProcurementStatusFulfilled,
		constants.ProcurementStatusCompleted,
		constants.ProcurementStatusPartiallyRefunded,
		constants.ProcurementStatusRefunded,
		"unknown",
	}
	for _, status := range denied {
		if procurementcontract.AllowsManualFulfillment(status) {
			t.Errorf("AllowsManualFulfillment(%q) = true, want false", status)
		}
	}
}

func TestProcurementStoreListByLocalOrderIDs(t *testing.T) {
	db := setupProcurementTestDB(t)
	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:      "list-by-local-ids",
		BaseURL:   "https://upstream.example.com",
		ApiKey:    "k",
		ApiSecret: "s",
		Protocol:  constants.ConnectionProtocolDujiaoNext,
	})
	if err != nil {
		t.Fatalf("create connection: %v", err)
	}

	orderA := createProcTestOrder(t, db, "PROC-BATCH-A", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
	orderB := createProcTestOrder(t, db, "PROC-BATCH-B", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
	orderC := createProcTestOrder(t, db, "PROC-BATCH-C", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)

	procA1 := createTestProcurementOrder(t, db, conn.ID, orderA.ID, orderA.OrderNo, constants.ProcurementStatusFailed)
	procA2 := createTestProcurementOrder(t, db, conn.ID, orderA.ID, orderA.OrderNo, constants.ProcurementStatusRejected)
	procBDeleted := createTestProcurementOrder(t, db, conn.ID, orderB.ID, orderB.OrderNo, constants.ProcurementStatusFailed)
	createTestProcurementOrder(t, db, conn.ID, orderC.ID, orderC.OrderNo, constants.ProcurementStatusAccepted)

	deletedAt := time.Now()
	if err := db.Model(&procurementdomain.Order{}).
		Where("id = ?", procBDeleted.ID).
		Update("deleted_at", deletedAt).Error; err != nil {
		t.Fatalf("soft delete procB: %v", err)
	}

	store := procurementgormstore.New(db)

	empty, err := store.ListByLocalOrderIDs(nil)
	if err != nil {
		t.Fatalf("ListByLocalOrderIDs(nil): %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("expected empty result for empty IDs, got %d", len(empty))
	}

	got, err := store.ListByLocalOrderIDs([]uint{orderA.ID, orderB.ID})
	if err != nil {
		t.Fatalf("ListByLocalOrderIDs: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 active rows for orderA (excluding soft-deleted orderB and unmatched orderC), got %d", len(got))
	}
	if got[0].ID != procA2.ID || got[1].ID != procA1.ID {
		t.Fatalf("expected descending ID order [%d, %d], got [%d, %d]", procA2.ID, procA1.ID, got[0].ID, got[1].ID)
	}
	for _, row := range got {
		if row.Connection != nil {
			t.Fatalf("expected Connection not to be preloaded, got %+v", row.Connection)
		}
		if row.LocalOrder != nil {
			t.Fatalf("expected LocalOrder not to be attached, got %+v", row.LocalOrder)
		}
	}
}

func TestProcurementAdminHTTP_SupportsCancelOrderAndFilters(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupProcurementTestDB(t)
	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())

	dujiaoConn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:      "dujiao-upstream",
		BaseURL:   "https://dujiao.example.com",
		ApiKey:    "dj-key",
		ApiSecret: "dj-secret",
		Protocol:  constants.ConnectionProtocolDujiaoNext,
	})
	if err != nil {
		t.Fatalf("create dujiao connection: %v", err)
	}
	ipdeepConn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:         "ipdeep-upstream",
		BaseURL:      "https://openapi.ipdeep.com",
		ApiKey:       "ipd-key",
		ApiSecret:    "ipd-secret",
		Protocol:     constants.ConnectionProtocolIPDeep,
		ExchangeRate: 7.2,
	})
	if err != nil {
		t.Fatalf("create ipdeep connection: %v", err)
	}

	djLocal := createProcTestOrder(t, db, "ORD-DJ-001", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
	ipdLocal := createProcTestOrder(t, db, "ORD-IPD-001", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)

	djProc := createTestProcurementOrder(t, db, dujiaoConn.ID, djLocal.ID, djLocal.OrderNo, constants.ProcurementStatusAccepted)
	if err := db.Model(&procurementdomain.Order{}).Where("id = ?", djProc.ID).Update("upstream_order_no", "DJ-UP-202601").Error; err != nil {
		t.Fatalf("update djProc upstream_order_no: %v", err)
	}
	ipdProc := createTestProcurementOrder(t, db, ipdeepConn.ID, ipdLocal.ID, ipdLocal.OrderNo, constants.ProcurementStatusAccepted)
	if err := db.Model(&procurementdomain.Order{}).Where("id = ?", ipdProc.ID).Update("upstream_order_no", "IPD-UP-998877").Error; err != nil {
		t.Fatalf("update ipdProc upstream_order_no: %v", err)
	}

	svc := newTestProcurementService(db, connSvc)
	handler := procurementhttp.NewAdminHandler(svc)
	router := gin.New()
	procurementhttp.RegisterAdminRoutes(router.Group("/api/v1/admin"), handler)

	doGet := func(target string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, target, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status=%d body=%s", target, rec.Code, rec.Body.String())
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode %s body: %v", target, err)
		}
		return body
	}

	listResp := doGet("/api/v1/admin/procurement-orders?page=1&page_size=20")
	rawItems, ok := listResp["data"].([]any)
	if !ok || len(rawItems) != 2 {
		t.Fatalf("expected 2 items from list, got %#v", listResp["data"])
	}
	byID := make(map[uint]map[string]any, len(rawItems))
	for _, raw := range rawItems {
		item := raw.(map[string]any)
		byID[uint(item["id"].(float64))] = item
	}

	djVal, djHas := byID[djProc.ID]["supports_cancel_order"]
	if !djHas || djVal != true {
		t.Fatalf("list dujiao-next supports_cancel_order = (%v, exists=%v), want true", djVal, djHas)
	}
	ipdVal, ipdHas := byID[ipdProc.ID]["supports_cancel_order"]
	if !ipdHas || ipdVal != false {
		t.Fatalf("list ipdeep supports_cancel_order = (%v, exists=%v), want false", ipdVal, ipdHas)
	}

	djDetail := doGet(fmt.Sprintf("/api/v1/admin/procurement-orders/%d", djProc.ID))["data"].(map[string]any)
	if val, exists := djDetail["supports_cancel_order"]; !exists || val != true {
		t.Fatalf("detail dujiao-next supports_cancel_order = (%v, exists=%v), want true", val, exists)
	}
	ipdDetail := doGet(fmt.Sprintf("/api/v1/admin/procurement-orders/%d", ipdProc.ID))["data"].(map[string]any)
	if val, exists := ipdDetail["supports_cancel_order"]; !exists || val != false {
		t.Fatalf("detail ipdeep supports_cancel_order = (%v, exists=%v), want false", val, exists)
	}

	byIDResp := doGet(fmt.Sprintf("/api/v1/admin/procurement-orders?id=%d", ipdProc.ID))["data"].([]any)
	if len(byIDResp) != 1 || uint(byIDResp[0].(map[string]any)["id"].(float64)) != ipdProc.ID {
		t.Fatalf("filter by id=%d returned %#v", ipdProc.ID, byIDResp)
	}

	byUpResp := doGet("/api/v1/admin/procurement-orders?upstream_order_no=ipd-up-9988")
	byUpItems := byUpResp["data"].([]any)
	if len(byUpItems) != 1 || uint(byUpItems[0].(map[string]any)["id"].(float64)) != ipdProc.ID {
		t.Fatalf("filter by case-insensitive partial upstream_order_no returned %#v", byUpItems)
	}

	byOrderResp := doGet("/api/v1/admin/procurement-orders?order_no=ORD-DJ-001")["data"].([]any)
	if len(byOrderResp) != 1 || uint(byOrderResp[0].(map[string]any)["id"].(float64)) != djProc.ID {
		t.Fatalf("filter by order_no returned %#v", byOrderResp)
	}

	byConnStatus := doGet(fmt.Sprintf("/api/v1/admin/procurement-orders?connection_id=%d&status=accepted", ipdeepConn.ID))["data"].([]any)
	if len(byConnStatus) != 1 || uint(byConnStatus[0].(map[string]any)["id"].(float64)) != ipdProc.ID {
		t.Fatalf("filter by connection_id+status returned %#v", byConnStatus)
	}

	statsResp := doGet(fmt.Sprintf("/api/v1/admin/procurement-orders/stats?id=%d", ipdProc.ID))["data"].(map[string]any)
	if int(statsResp["total"].(float64)) != 1 {
		t.Fatalf("stats filtered by id=%d total=%v, want 1", ipdProc.ID, statsResp["total"])
	}
}
