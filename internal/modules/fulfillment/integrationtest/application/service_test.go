package application_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	. "github.com/dujiao-next/internal/modules/fulfillment/application"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	fulfillmentgormstore "github.com/dujiao-next/internal/modules/fulfillment/infrastructure/gormstore"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	procurementgormstore "github.com/dujiao-next/internal/modules/procurement/infrastructure/gormstore"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"

	"github.com/dujiao-next/internal/constants"
	cardsecretdomain "github.com/dujiao-next/internal/modules/cardsecret/domain"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func setupFulfillmentServiceTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:fulfillment_service_test_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&cardsecretdomain.Secret{},
		&cardsecretdomain.Batch{},
		&procurementdomain.Order{},
		&siteconnectiondomain.Connection{},
	); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	gormdb.DB = db
	return db
}

func TestCreateAutoFulfillmentRespectsSKUBoundary(t *testing.T) {
	db := setupFulfillmentServiceTestDB(t)
	now := time.Now()

	order := &orderdomain.Order{
		OrderNo:                 "FULFILL-SKU-001",
		UserID:                  1,
		Status:                  constants.OrderStatusPaid,
		Currency:                "CNY",
		OriginalAmount:          money.FromDecimal(decimal.NewFromInt(10)),
		DiscountAmount:          money.FromDecimal(decimal.Zero),
		PromotionDiscountAmount: money.FromDecimal(decimal.Zero),
		TotalAmount:             money.FromDecimal(decimal.NewFromInt(10)),
		WalletPaidAmount:        money.FromDecimal(decimal.Zero),
		OnlinePaidAmount:        money.FromDecimal(decimal.NewFromInt(10)),
		RefundedAmount:          money.FromDecimal(decimal.Zero),
		CreatedAt:               now,
		UpdatedAt:               now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}

	orderItem := &orderdomain.OrderItem{
		OrderID:         order.ID,
		ProductID:       100,
		SKUID:           1001,
		TitleJSON:       jsonmap.JSON{"zh-CN": "测试商品"},
		UnitPrice:       money.FromDecimal(decimal.NewFromInt(10)),
		Quantity:        1,
		TotalPrice:      money.FromDecimal(decimal.NewFromInt(10)),
		FulfillmentType: constants.FulfillmentTypeAuto,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.Create(orderItem).Error; err != nil {
		t.Fatalf("create order item failed: %v", err)
	}

	secretTarget := &cardsecretdomain.Secret{
		ProductID: 100,
		SKUID:     1001,
		Secret:    "SECRET-SKU-1001",
		Status:    cardsecretdomain.StatusAvailable,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(secretTarget).Error; err != nil {
		t.Fatalf("create target secret failed: %v", err)
	}
	secretOther := &cardsecretdomain.Secret{
		ProductID: 100,
		SKUID:     1002,
		Secret:    "SECRET-SKU-1002",
		Status:    cardsecretdomain.StatusAvailable,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := db.Create(secretOther).Error; err != nil {
		t.Fatalf("create other secret failed: %v", err)
	}

	svc := New(Options{
		OrderStore:       ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes"),
		FulfillmentStore: fulfillmentgormstore.New(db),
	})

	result, err := svc.CreateAuto(order.ID)
	if err != nil {
		t.Fatalf("create auto fulfillment failed: %v", err)
	}
	if result == nil {
		t.Fatalf("fulfillment should not be nil")
	}
	if !strings.Contains(result.Payload, "SECRET-SKU-1001") {
		t.Fatalf("payload should contain target sku secret, got: %s", result.Payload)
	}
	if strings.Contains(result.Payload, "SECRET-SKU-1002") {
		t.Fatalf("payload should not contain other sku secret, got: %s", result.Payload)
	}

	var targetAfter cardsecretdomain.Secret
	if err := db.First(&targetAfter, secretTarget.ID).Error; err != nil {
		t.Fatalf("query target secret failed: %v", err)
	}
	if targetAfter.Status != cardsecretdomain.StatusUsed {
		t.Fatalf("target secret status want used got %s", targetAfter.Status)
	}

	var otherAfter cardsecretdomain.Secret
	if err := db.First(&otherAfter, secretOther.ID).Error; err != nil {
		t.Fatalf("query other secret failed: %v", err)
	}
	if otherAfter.Status != cardsecretdomain.StatusAvailable {
		t.Fatalf("other secret status should stay available got %s", otherAfter.Status)
	}

	var orderAfter orderdomain.Order
	if err := db.First(&orderAfter, order.ID).Error; err != nil {
		t.Fatalf("query order failed: %v", err)
	}
	if orderAfter.Status != constants.OrderStatusCompleted {
		t.Fatalf("order status want completed got %s", orderAfter.Status)
	}
}

// refundBeforeTxStore 在发货事务开始前把订单改成已全额退款，
// 模拟「事务外状态检查通过之后、发货事务之前退款先提交」的并发时序。
type refundBeforeTxStore struct {
	ordercontract.Store
	db      *gorm.DB
	orderID uint
}

func (s refundBeforeTxStore) WithinTransaction(fn func(ordercontract.Transaction) error) error {
	if err := s.db.Model(&orderdomain.Order{}).Where("id = ?", s.orderID).
		Update("status", constants.OrderStatusRefunded).Error; err != nil {
		return err
	}
	return s.Store.WithinTransaction(fn)
}

func TestFulfillmentRejectedWhenRefundCommitsBeforeDeliveryTransaction(t *testing.T) {
	for _, mode := range []string{"auto", "manual"} {
		t.Run(mode, func(t *testing.T) {
			db := setupFulfillmentServiceTestDB(t)
			now := time.Now()
			ten := money.FromDecimal(decimal.NewFromInt(10))
			order := &orderdomain.Order{
				OrderNo: "FULFILL-RACE-" + mode, UserID: 1, Status: constants.OrderStatusPaid, Currency: "CNY",
				OriginalAmount: ten, TotalAmount: ten, OnlinePaidAmount: ten, CreatedAt: now, UpdatedAt: now,
			}
			if err := db.Create(order).Error; err != nil {
				t.Fatalf("create order failed: %v", err)
			}
			if err := db.Create(&orderdomain.OrderItem{
				OrderID: order.ID, ProductID: 100, SKUID: 1001, TitleJSON: jsonmap.JSON{"zh-CN": "测试商品"},
				UnitPrice: ten, Quantity: 1, TotalPrice: ten, FulfillmentType: mode, CreatedAt: now, UpdatedAt: now,
			}).Error; err != nil {
				t.Fatalf("create order item failed: %v", err)
			}
			secret := &cardsecretdomain.Secret{
				ProductID: 100, SKUID: 1001, Secret: "SECRET-RACE", Status: cardsecretdomain.StatusAvailable,
				CreatedAt: now, UpdatedAt: now,
			}
			if err := db.Create(secret).Error; err != nil {
				t.Fatalf("create secret failed: %v", err)
			}

			svc := New(Options{
				OrderStore: refundBeforeTxStore{
					Store: ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes"), db: db, orderID: order.ID,
				},
				FulfillmentStore: fulfillmentgormstore.New(db),
			})

			var err error
			if mode == "auto" {
				_, err = svc.CreateAuto(order.ID)
			} else {
				_, err = svc.CreateManual(CreateManualInput{OrderID: order.ID, AdminID: 1, Payload: "manual content"})
			}
			if !errors.Is(err, ErrOrderStatusInvalid) {
				t.Fatalf("want ErrOrderStatusInvalid, got %v", err)
			}

			var after orderdomain.Order
			if err := db.First(&after, order.ID).Error; err != nil {
				t.Fatalf("query order failed: %v", err)
			}
			if after.Status != constants.OrderStatusRefunded {
				t.Fatalf("order status want refunded got %s", after.Status)
			}
			var count int64
			if err := db.Model(&fulfillmentdomain.Fulfillment{}).Where("order_id = ?", order.ID).Count(&count).Error; err != nil {
				t.Fatalf("count fulfillments failed: %v", err)
			}
			if count != 0 {
				t.Fatalf("expected no fulfillment, got %d", count)
			}
			var secretAfter cardsecretdomain.Secret
			if err := db.First(&secretAfter, secret.ID).Error; err != nil {
				t.Fatalf("query secret failed: %v", err)
			}
			if secretAfter.Status != cardsecretdomain.StatusAvailable {
				t.Fatalf("secret status want available got %s", secretAfter.Status)
			}
		})
	}
}

type gormProcurementFallback struct {
	repo procurementcontract.Repository
}

func (f gormProcurementFallback) CanManualFulfill(orderID uint) (bool, error) {
	procOrder, err := f.repo.GetByLocalOrderID(orderID)
	if err != nil || procOrder == nil {
		return false, err
	}
	return procurementcontract.AllowsManualFulfillment(procOrder.Status), nil
}

func (f gormProcurementFallback) SettleManualFulfillment(orderID uint, now time.Time) error {
	procOrder, err := f.repo.GetByLocalOrderID(orderID)
	if err != nil || procOrder == nil {
		return err
	}
	switch strings.ToLower(strings.TrimSpace(procOrder.Status)) {
	case constants.ProcurementStatusFailed,
		constants.ProcurementStatusRejected,
		constants.ProcurementStatusFailedDefinitive:
		msg := "manually fulfilled"
		if prev := strings.TrimSpace(procOrder.ErrorMessage); prev != "" {
			msg = "manually fulfilled: " + prev
		}
		_, err = f.repo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusCanceled, map[string]interface{}{
			"error_message": msg,
			"updated_at":    now,
		})
		return err
	default:
		return nil
	}
}

func TestCreateManualUpstreamOrderSucceedsAfterProcurementFailureAndSettles(t *testing.T) {
	cases := []struct {
		name              string
		procurementStatus string
		prevError         string
		wantErrorMessage  string
	}{
		{
			name:              "failed procurement settles to canceled",
			procurementStatus: constants.ProcurementStatusFailed,
			prevError:         "upstream timeout",
			wantErrorMessage:  "manually fulfilled: upstream timeout",
		},
		{
			name:              "rejected procurement settles to canceled",
			procurementStatus: constants.ProcurementStatusRejected,
			prevError:         "insufficient balance",
			wantErrorMessage:  "manually fulfilled: insufficient balance",
		},
		{
			name:              "failed_definitive procurement settles to canceled",
			procurementStatus: constants.ProcurementStatusFailedDefinitive,
			prevError:         "",
			wantErrorMessage:  "manually fulfilled",
		},
		{
			name:              "already canceled procurement stays canceled",
			procurementStatus: constants.ProcurementStatusCanceled,
			prevError:         "operator canceled",
			wantErrorMessage:  "operator canceled",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := setupFulfillmentServiceTestDB(t)
			now := time.Now()
			ten := money.FromDecimal(decimal.NewFromInt(10))

			parent := &orderdomain.Order{
				OrderNo: "UP-PARENT-" + tc.procurementStatus, UserID: 1, Status: constants.OrderStatusPaid, Currency: "CNY",
				OriginalAmount: ten, TotalAmount: ten, OnlinePaidAmount: ten, CreatedAt: now, UpdatedAt: now,
			}
			if err := db.Create(parent).Error; err != nil {
				t.Fatalf("create parent order: %v", err)
			}
			child := &orderdomain.Order{
				OrderNo: "UP-CHILD-" + tc.procurementStatus, ParentID: &parent.ID, UserID: 1, Status: constants.OrderStatusPaid, Currency: "CNY",
				OriginalAmount: ten, TotalAmount: ten, OnlinePaidAmount: ten, CreatedAt: now, UpdatedAt: now,
			}
			if err := db.Create(child).Error; err != nil {
				t.Fatalf("create child order: %v", err)
			}
			if err := db.Create(&orderdomain.OrderItem{
				OrderID: child.ID, ProductID: 200, SKUID: 2001, TitleJSON: jsonmap.JSON{"zh-CN": "上游商品"},
				UnitPrice: ten, Quantity: 1, TotalPrice: ten, FulfillmentType: constants.FulfillmentTypeUpstream, CreatedAt: now, UpdatedAt: now,
			}).Error; err != nil {
				t.Fatalf("create child order item: %v", err)
			}

			proc := &procurementdomain.Order{
				ConnectionID:    1,
				LocalOrderID:    child.ID,
				LocalOrderNo:    child.OrderNo,
				Status:          tc.procurementStatus,
				Currency:        "CNY",
				LocalSellAmount: ten,
				ErrorMessage:    tc.prevError,
				TraceID:         "trace-" + tc.procurementStatus,
				CreatedAt:       now,
				UpdatedAt:       now,
			}
			if err := db.Create(proc).Error; err != nil {
				t.Fatalf("create procurement order: %v", err)
			}

			fallback := gormProcurementFallback{repo: procurementgormstore.New(db)}
			svc := New(Options{
				OrderStore:       ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes"),
				FulfillmentStore: fulfillmentgormstore.New(db),
			})
			svc.SetProcurementFallback(fallback)

			created, err := svc.CreateManual(CreateManualInput{
				OrderID: child.ID,
				AdminID: 99,
				Payload: "manual fallback delivery",
			})
			if err != nil {
				t.Fatalf("CreateManual failed: %v", err)
			}
			if created == nil || created.Type != constants.FulfillmentTypeManual || created.Status != constants.FulfillmentStatusDelivered {
				t.Fatalf("unexpected fulfillment: %+v", created)
			}

			var childAfter, parentAfter orderdomain.Order
			if err := db.First(&childAfter, child.ID).Error; err != nil {
				t.Fatalf("reload child: %v", err)
			}
			if childAfter.Status != constants.OrderStatusDelivered {
				t.Fatalf("child status want %s got %s", constants.OrderStatusDelivered, childAfter.Status)
			}
			if err := db.First(&parentAfter, parent.ID).Error; err != nil {
				t.Fatalf("reload parent: %v", err)
			}
			if parentAfter.Status != constants.OrderStatusDelivered {
				t.Fatalf("parent status want %s got %s (SyncParentStatus must run even when OrderQueue is nil)", constants.OrderStatusDelivered, parentAfter.Status)
			}

			var procAfter procurementdomain.Order
			if err := db.First(&procAfter, proc.ID).Error; err != nil {
				t.Fatalf("reload procurement order: %v", err)
			}
			if procAfter.Status != constants.ProcurementStatusCanceled {
				t.Fatalf("procurement status want %s got %s", constants.ProcurementStatusCanceled, procAfter.Status)
			}
			if procAfter.ErrorMessage != tc.wantErrorMessage {
				t.Fatalf("procurement error_message want %q got %q", tc.wantErrorMessage, procAfter.ErrorMessage)
			}

			if err := fallback.SettleManualFulfillment(child.ID, now.Add(time.Minute)); err != nil {
				t.Fatalf("second SettleManualFulfillment should be idempotent, got: %v", err)
			}
			var procAfterRetry procurementdomain.Order
			if err := db.First(&procAfterRetry, proc.ID).Error; err != nil {
				t.Fatalf("reload procurement order after retry: %v", err)
			}
			if procAfterRetry.Status != constants.ProcurementStatusCanceled || procAfterRetry.ErrorMessage != tc.wantErrorMessage {
				t.Fatalf("settlement not idempotent: status=%s error_message=%q", procAfterRetry.Status, procAfterRetry.ErrorMessage)
			}
		})
	}
}

func TestCreateManualUpstreamOrderRejectedWhenProcurementInFlightOrMissing(t *testing.T) {
	cases := []struct {
		name              string
		wireFallback      bool
		createProcurement bool
		procurementStatus string
	}{
		{name: "pending", wireFallback: true, createProcurement: true, procurementStatus: constants.ProcurementStatusPending},
		{name: "submitted", wireFallback: true, createProcurement: true, procurementStatus: constants.ProcurementStatusSubmitted},
		{name: "accepted", wireFallback: true, createProcurement: true, procurementStatus: constants.ProcurementStatusAccepted},
		{name: "fulfilled", wireFallback: true, createProcurement: true, procurementStatus: constants.ProcurementStatusFulfilled},
		{name: "missing procurement row", wireFallback: true, createProcurement: false},
		{name: "nil procurement fallback", wireFallback: false, createProcurement: true, procurementStatus: constants.ProcurementStatusFailed},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := setupFulfillmentServiceTestDB(t)
			now := time.Now()
			ten := money.FromDecimal(decimal.NewFromInt(10))

			order := &orderdomain.Order{
				OrderNo: "UP-BLOCK-" + strings.ReplaceAll(tc.name, " ", "-"), UserID: 1, Status: constants.OrderStatusPaid, Currency: "CNY",
				OriginalAmount: ten, TotalAmount: ten, OnlinePaidAmount: ten, CreatedAt: now, UpdatedAt: now,
			}
			if err := db.Create(order).Error; err != nil {
				t.Fatalf("create order: %v", err)
			}
			if err := db.Create(&orderdomain.OrderItem{
				OrderID: order.ID, ProductID: 200, SKUID: 2001, TitleJSON: jsonmap.JSON{"zh-CN": "上游商品"},
				UnitPrice: ten, Quantity: 1, TotalPrice: ten, FulfillmentType: constants.FulfillmentTypeUpstream, CreatedAt: now, UpdatedAt: now,
			}).Error; err != nil {
				t.Fatalf("create order item: %v", err)
			}
			if tc.createProcurement {
				if err := db.Create(&procurementdomain.Order{
					ConnectionID:    1,
					LocalOrderID:    order.ID,
					LocalOrderNo:    order.OrderNo,
					Status:          tc.procurementStatus,
					Currency:        "CNY",
					LocalSellAmount: ten,
					TraceID:         "trace-block",
					CreatedAt:       now,
					UpdatedAt:       now,
				}).Error; err != nil {
					t.Fatalf("create procurement order: %v", err)
				}
			}

			svc := New(Options{
				OrderStore:       ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes"),
				FulfillmentStore: fulfillmentgormstore.New(db),
			})
			if tc.wireFallback {
				svc.SetProcurementFallback(gormProcurementFallback{repo: procurementgormstore.New(db)})
			}

			_, err := svc.CreateManual(CreateManualInput{
				OrderID: order.ID,
				AdminID: 99,
				Payload: "should be rejected",
			})
			if !errors.Is(err, ErrProcurementNotFailed) {
				t.Fatalf("want ErrProcurementNotFailed, got %v", err)
			}

			var orderAfter orderdomain.Order
			if err := db.First(&orderAfter, order.ID).Error; err != nil {
				t.Fatalf("reload order: %v", err)
			}
			if orderAfter.Status != constants.OrderStatusPaid {
				t.Fatalf("order status should remain paid, got %s", orderAfter.Status)
			}
			var count int64
			if err := db.Model(&fulfillmentdomain.Fulfillment{}).Where("order_id = ?", order.ID).Count(&count).Error; err != nil {
				t.Fatalf("count fulfillments: %v", err)
			}
			if count != 0 {
				t.Fatalf("expected no fulfillment created, got %d", count)
			}
		})
	}
}

func TestCreateManualNormalOrderSucceedsWithOrWithoutProcurementFallback(t *testing.T) {
	for _, withFallback := range []bool{false, true} {
		name := "without_fallback"
		if withFallback {
			name = "with_fallback"
		}
		t.Run(name, func(t *testing.T) {
			db := setupFulfillmentServiceTestDB(t)
			now := time.Now()
			ten := money.FromDecimal(decimal.NewFromInt(10))

			order := &orderdomain.Order{
				OrderNo: "MANUAL-OK-" + name, UserID: 1, Status: constants.OrderStatusPaid, Currency: "CNY",
				OriginalAmount: ten, TotalAmount: ten, OnlinePaidAmount: ten, CreatedAt: now, UpdatedAt: now,
			}
			if err := db.Create(order).Error; err != nil {
				t.Fatalf("create order: %v", err)
			}
			if err := db.Create(&orderdomain.OrderItem{
				OrderID: order.ID, ProductID: 300, SKUID: 3001, TitleJSON: jsonmap.JSON{"zh-CN": "人工商品"},
				UnitPrice: ten, Quantity: 1, TotalPrice: ten, FulfillmentType: constants.FulfillmentTypeManual, CreatedAt: now, UpdatedAt: now,
			}).Error; err != nil {
				t.Fatalf("create order item: %v", err)
			}

			svc := New(Options{
				OrderStore:       ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes"),
				FulfillmentStore: fulfillmentgormstore.New(db),
			})
			if withFallback {
				svc.SetProcurementFallback(gormProcurementFallback{repo: procurementgormstore.New(db)})
			}

			created, err := svc.CreateManual(CreateManualInput{
				OrderID: order.ID,
				AdminID: 99,
				Payload: "manual ok",
			})
			if err != nil {
				t.Fatalf("CreateManual failed: %v", err)
			}
			if created == nil || created.Payload != "manual ok" {
				t.Fatalf("unexpected fulfillment: %+v", created)
			}
		})
	}
}
