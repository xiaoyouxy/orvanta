package refund_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	orderwiring "github.com/dujiao-next/internal/bootstrap/order"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	. "github.com/dujiao-next/internal/modules/order/application/refund"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"

	affiliateapp "github.com/dujiao-next/internal/modules/affiliate/application"
	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"
	affiliategormstore "github.com/dujiao-next/internal/modules/affiliate/infrastructure/gormstore"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"

	userstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"

	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	walletapp "github.com/dujiao-next/internal/modules/wallet/application"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	walletgormstore "github.com/dujiao-next/internal/modules/wallet/infrastructure/gormstore"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func setupOrderRefundWalletTest(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	dsn := fmt.Sprintf("file:wallet_service_test_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite failed: %v", err)
	}
	if err := db.AutoMigrate(
		&userdomain.User{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&siteconnectiondomain.Connection{},
		&procurementdomain.Order{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
		&walletdomain.Account{},
		&walletdomain.Transaction{},
		&orderdomain.OrderRefundRecord{},
		&paymentdomain.Payment{},
		&settingsstore.SettingRecord{},
	); err != nil {
		t.Fatalf("auto migrate failed: %v", err)
	}
	gormdb.DB = db
	walletService := walletServiceForTest(db)
	orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	userRepo := userstore.New(db)
	affiliateSvc := affiliateapp.NewService(affiliategormstore.New(db), nil, nil, nil, nil, nil)
	settingSvc := settingsapp.NewService(settingsstore.New(db))
	return New(
		orderStore,
		userRepo,
		affiliateSvc,
		settingSvc,
		walletService,
		paymentgormstore.New(db, "test-guest-credential-secret-with-32-bytes"),
	), db
}

func walletServiceForTest(db *gorm.DB) *walletapp.Service {
	walletStore := walletgormstore.New(db)
	return walletapp.NewService(walletapp.Options{
		Repository:   walletStore,
		Transactions: walletStore,
	})
}

func createTestUser(t *testing.T, db *gorm.DB, id uint) {
	t.Helper()
	user := userdomain.User{
		ID:           id,
		Email:        fmt.Sprintf("wallet_user_%d@example.com", id),
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := db.Create(&user).Error; err != nil {
		t.Fatalf("create user failed: %v", err)
	}
}

func createTestOrder(t *testing.T, db *gorm.DB, userID uint, orderNo string, total decimal.Decimal) *orderdomain.Order {
	t.Helper()
	now := time.Now()
	order := &orderdomain.Order{
		OrderNo:          orderNo,
		UserID:           userID,
		Status:           constants.OrderStatusPendingPayment,
		Currency:         "CNY",
		OriginalAmount:   money.FromDecimal(total),
		DiscountAmount:   money.FromDecimal(decimal.Zero),
		TotalAmount:      money.FromDecimal(total),
		WalletPaidAmount: money.FromDecimal(decimal.Zero),
		OnlinePaidAmount: money.FromDecimal(total),
		RefundedAmount:   money.FromDecimal(decimal.Zero),
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := db.Create(order).Error; err != nil {
		t.Fatalf("create order failed: %v", err)
	}
	return order
}

func createTestSiteConnection(t *testing.T, db *gorm.DB, id uint) *siteconnectiondomain.Connection {
	t.Helper()
	conn := &siteconnectiondomain.Connection{
		ID:        id,
		Name:      fmt.Sprintf("conn-%d", id),
		BaseURL:   "https://upstream.example.com",
		ApiKey:    fmt.Sprintf("key-%d", id),
		ApiSecret: "secret",
		Protocol:  constants.ConnectionProtocolDujiaoNext,
		Status:    constants.ConnectionStatusActive,
		RetryMax:  3,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := db.Create(conn).Error; err != nil {
		t.Fatalf("create site connection failed: %v", err)
	}
	return conn
}

func createTestChildOrderWithFulfillmentType(
	t *testing.T,
	db *gorm.DB,
	parent *orderdomain.Order,
	orderNo string,
	status string,
	total decimal.Decimal,
	fulfillmentType string,
	withFulfillment bool,
) *orderdomain.Order {
	t.Helper()
	now := time.Now()
	child := &orderdomain.Order{
		OrderNo:          orderNo,
		ParentID:         &parent.ID,
		UserID:           parent.UserID,
		Status:           status,
		Currency:         parent.Currency,
		OriginalAmount:   money.FromDecimal(total),
		DiscountAmount:   money.FromDecimal(decimal.Zero),
		TotalAmount:      money.FromDecimal(total),
		WalletPaidAmount: money.FromDecimal(decimal.Zero),
		OnlinePaidAmount: money.FromDecimal(total),
		RefundedAmount:   money.FromDecimal(decimal.Zero),
		PaidAt:           parent.PaidAt,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if err := db.Create(child).Error; err != nil {
		t.Fatalf("create child order failed: %v", err)
	}
	item := &orderdomain.OrderItem{
		OrderID:         child.ID,
		ProductID:       child.ID + 1000,
		SKUID:           1,
		TitleJSON:       jsonmap.JSON{"zh-CN": orderNo},
		UnitPrice:       money.FromDecimal(total),
		CostPrice:       money.FromDecimal(decimal.Zero),
		Quantity:        1,
		TotalPrice:      money.FromDecimal(total),
		FulfillmentType: fulfillmentType,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.Create(item).Error; err != nil {
		t.Fatalf("create child order item failed: %v", err)
	}
	if withFulfillment {
		fulfillment := &fulfillmentdomain.Fulfillment{
			OrderID:     child.ID,
			Type:        fulfillmentType,
			Status:      constants.FulfillmentStatusDelivered,
			Payload:     "DELIVERED-CONTENT",
			DeliveredAt: &now,
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := db.Create(fulfillment).Error; err != nil {
			t.Fatalf("create child fulfillment failed: %v", err)
		}
	}
	return child
}

type walletMixedChildrenRefundFixture struct {
	userID               uint
	parentOrderNo        string
	refundAmount         decimal.Decimal
	remark               string
	expectedParentStatus string
	expectedChildStatus  string
}

func assertWalletMixedChildrenRefundStatus(t *testing.T, fixture walletMixedChildrenRefundFixture) {
	t.Helper()
	svc, db := setupOrderRefundWalletTest(t)
	createTestUser(t, db, fixture.userID)
	parent := createTestOrder(t, db, fixture.userID, fixture.parentOrderNo, decimal.NewFromInt(100))
	paidAt := time.Now()
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", parent.ID).Updates(map[string]interface{}{
		"status":  constants.OrderStatusCompleted,
		"paid_at": paidAt,
	}).Error; err != nil {
		t.Fatalf("update parent status failed: %v", err)
	}
	parent.PaidAt = &paidAt

	manualChild := createTestChildOrderWithFulfillmentType(
		t, db, parent, fixture.parentOrderNo+"-1", constants.OrderStatusPaid,
		decimal.NewFromInt(60), constants.FulfillmentTypeManual, false,
	)
	autoChild := createTestChildOrderWithFulfillmentType(
		t, db, parent, fixture.parentOrderNo+"-2", constants.OrderStatusCompleted,
		decimal.NewFromInt(40), constants.FulfillmentTypeAuto, true,
	)

	updatedOrder, _, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
		OrderID: parent.ID,
		Amount:  money.FromDecimal(fixture.refundAmount),
		Remark:  fixture.remark,
	})
	if err != nil {
		t.Fatalf("admin refund failed: %v", err)
	}
	if updatedOrder.Status != fixture.expectedParentStatus {
		t.Fatalf("expected parent status %s, got: %s", fixture.expectedParentStatus, updatedOrder.Status)
	}
	assertWalletOrderStatus(t, db, manualChild.ID, "manual child", fixture.expectedChildStatus)
	assertWalletOrderStatus(t, db, autoChild.ID, "auto child", fixture.expectedChildStatus)
}

func assertWalletOrderStatus(t *testing.T, db *gorm.DB, orderID uint, label, expected string) {
	t.Helper()
	var refreshed orderdomain.Order
	if err := db.First(&refreshed, orderID).Error; err != nil {
		t.Fatalf("reload %s failed: %v", label, err)
	}
	if refreshed.Status != expected {
		t.Fatalf("expected %s %s, got: %s", label, expected, refreshed.Status)
	}
}

func TestWalletServiceRecharge(t *testing.T) {
	_, db := setupOrderRefundWalletTest(t)
	createTestUser(t, db, 101)

	account, txn, err := walletServiceForTest(db).Recharge(walletcontract.RechargeInput{
		UserID: 101,
		Amount: money.FromDecimal(decimal.NewFromInt(120)),
		Remark: "测试充值",
	})
	if err != nil {
		t.Fatalf("recharge failed: %v", err)
	}
	if !account.Balance.Decimal.Equal(decimal.NewFromInt(120)) {
		t.Fatalf("unexpected balance: %s", account.Balance.String())
	}
	if txn == nil || txn.Type != constants.WalletTxnTypeRecharge || txn.Direction != constants.WalletTxnDirectionIn {
		t.Fatalf("unexpected transaction: %+v", txn)
	}
}

func TestWalletServiceAdminAdjustInsufficient(t *testing.T) {
	_, db := setupOrderRefundWalletTest(t)
	createTestUser(t, db, 102)

	if _, _, err := walletServiceForTest(db).Recharge(walletcontract.RechargeInput{
		UserID: 102,
		Amount: money.FromDecimal(decimal.NewFromInt(10)),
	}); err != nil {
		t.Fatalf("recharge failed: %v", err)
	}

	_, _, err := walletServiceForTest(db).AdminAdjustBalance(walletcontract.AdjustBalanceInput{
		UserID:          102,
		OperatorAdminID: 1,
		Delta:           money.FromDecimal(decimal.NewFromInt(-20)),
		Remark:          "测试扣减",
	})
	if !errors.Is(err, walletcontract.ErrInsufficientBalance) {
		t.Fatalf("expected insufficient balance, got: %v", err)
	}
}

func TestWalletServiceApplyAndReleaseOrderBalance(t *testing.T) {
	_, db := setupOrderRefundWalletTest(t)
	createTestUser(t, db, 103)
	order := createTestOrder(t, db, 103, "DJTESTAPPLY001", decimal.NewFromInt(30))

	if _, _, err := walletServiceForTest(db).Recharge(walletcontract.RechargeInput{
		UserID: 103,
		Amount: money.FromDecimal(decimal.NewFromInt(50)),
	}); err != nil {
		t.Fatalf("recharge failed: %v", err)
	}

	if err := db.Transaction(func(tx *gorm.DB) error {
		deducted, err := orderapp.ApplyWalletBalance(walletServiceForTest(db), ordergormstore.UseTransaction(tx, "test-guest-credential-secret-with-32-bytes"), order, true)
		if err != nil {
			return err
		}
		if !deducted.Equal(decimal.NewFromInt(30)) {
			t.Fatalf("expected deducted 30, got %s", deducted.String())
		}
		return nil
	}); err != nil {
		t.Fatalf("apply order balance failed: %v", err)
	}

	account, err := walletServiceForTest(db).GetAccount(103)
	if err != nil {
		t.Fatalf("get account failed: %v", err)
	}
	if !account.Balance.Decimal.Equal(decimal.NewFromInt(20)) {
		t.Fatalf("unexpected balance after apply: %s", account.Balance.String())
	}

	var refreshed orderdomain.Order
	if err := db.First(&refreshed, order.ID).Error; err != nil {
		t.Fatalf("reload order failed: %v", err)
	}
	order.WalletPaidAmount = refreshed.WalletPaidAmount
	order.OnlinePaidAmount = refreshed.OnlinePaidAmount

	if err := db.Transaction(func(tx *gorm.DB) error {
		refunded, err := orderapp.ReleaseWalletBalance(
			walletServiceForTest(db),
			ordergormstore.UseTransaction(tx, "test-guest-credential-secret-with-32-bytes"),
			order,
			constants.WalletTxnTypeOrderRefund,
			"测试回退",
		)
		if err != nil {
			return err
		}
		if !refunded.Equal(decimal.NewFromInt(30)) {
			t.Fatalf("expected refunded 30, got %s", refunded.String())
		}
		return nil
	}); err != nil {
		t.Fatalf("release order balance failed: %v", err)
	}

	account, err = walletServiceForTest(db).GetAccount(103)
	if err != nil {
		t.Fatalf("get account failed: %v", err)
	}
	if !account.Balance.Decimal.Equal(decimal.NewFromInt(50)) {
		t.Fatalf("unexpected balance after release: %s", account.Balance.String())
	}
}

func TestWalletServiceAdminRefundToWallet(t *testing.T) {
	svc, db := setupOrderRefundWalletTest(t)
	createTestUser(t, db, 104)
	createTestUser(t, db, 204)
	order := createTestOrder(t, db, 104, "DJTESTREFUND001", decimal.NewFromInt(40))
	paidAt := time.Now()
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", order.ID).Updates(map[string]interface{}{
		"status":  constants.OrderStatusPaid,
		"paid_at": paidAt,
	}).Error; err != nil {
		t.Fatalf("update order status failed: %v", err)
	}
	profile := affiliatedomain.Profile{
		UserID:        204,
		AffiliateCode: "AFFT104A",
		Status:        constants.AffiliateProfileStatusActive,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	if err := db.Create(&profile).Error; err != nil {
		t.Fatalf("create affiliate profile failed: %v", err)
	}
	commission := affiliatedomain.Commission{
		AffiliateProfileID: profile.ID,
		OrderID:            order.ID,
		CommissionType:     constants.AffiliateCommissionTypeOrder,
		BaseAmount:         money.FromDecimal(decimal.NewFromInt(40)),
		RatePercent:        money.FromDecimal(decimal.NewFromInt(50)),
		CommissionAmount:   money.FromDecimal(decimal.NewFromInt(20)),
		CommissionSnapshot: &affiliatedomain.CommissionSnapshot{
			InitialCommission: money.FromDecimal(decimal.NewFromInt(20)),
			UncappedTotal:     money.FromDecimal(decimal.NewFromInt(20)),
			Items: []affiliatedomain.CommissionSnapshotItem{
				{
					OrderID:     order.ID,
					OrderTotal:  money.FromDecimal(decimal.NewFromInt(40)),
					BaseAmount:  money.FromDecimal(decimal.NewFromInt(40)),
					RatePercent: money.FromDecimal(decimal.NewFromInt(50)),
					Commission:  money.FromDecimal(decimal.NewFromInt(20)),
				},
			},
		},
		Status:    constants.AffiliateCommissionStatusAvailable,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := db.Create(&commission).Error; err != nil {
		t.Fatalf("create affiliate commission failed: %v", err)
	}

	updatedOrder, txn, createdRecord, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
		OrderID: order.ID,
		Amount:  money.FromDecimal(decimal.NewFromInt(15)),
		Remark:  "测试退款",
	})
	if err != nil {
		t.Fatalf("admin refund failed: %v", err)
	}
	if txn == nil || txn.Type != constants.WalletTxnTypeAdminRefund {
		t.Fatalf("unexpected refund transaction: %+v", txn)
	}
	if createdRecord == nil || createdRecord.ID == 0 {
		t.Fatalf("expected created refund record, got %+v", createdRecord)
	}
	if !updatedOrder.RefundedAmount.Decimal.Equal(decimal.NewFromInt(15)) {
		t.Fatalf("unexpected refunded amount: %s", updatedOrder.RefundedAmount.String())
	}
	if updatedOrder.Status != constants.OrderStatusPartiallyRefunded {
		t.Fatalf("expected status partially_refunded, got: %s", updatedOrder.Status)
	}
	var refundRecord orderdomain.OrderRefundRecord
	if err := db.Where("order_id = ? AND type = ?", order.ID, constants.OrderRefundTypeWallet).
		Order("id desc").
		First(&refundRecord).Error; err != nil {
		t.Fatalf("query order refund record failed: %v", err)
	}
	if !refundRecord.Amount.Decimal.Equal(decimal.NewFromInt(15)) {
		t.Fatalf("unexpected refund record amount: %s", refundRecord.Amount.String())
	}
	var refreshedCommission affiliatedomain.Commission
	if err := db.First(&refreshedCommission, commission.ID).Error; err != nil {
		t.Fatalf("reload affiliate commission failed: %v", err)
	}
	if !refreshedCommission.CommissionAmount.Decimal.Equal(decimal.RequireFromString("12.50")) {
		t.Fatalf("unexpected commission amount after refund: %s", refreshedCommission.CommissionAmount.String())
	}
	if refreshedCommission.Status != constants.AffiliateCommissionStatusAvailable {
		t.Fatalf("unexpected commission status after partial refund: %s", refreshedCommission.Status)
	}

	_, _, _, err = svc.AdminRefundToWallet(AdminRefundToWalletInput{
		OrderID: order.ID,
		Amount:  money.FromDecimal(decimal.NewFromInt(30)),
		Remark:  "超额退款",
	})
	if !errors.Is(err, walletcontract.ErrRefundExceeded) {
		t.Fatalf("expected refund exceeded, got: %v", err)
	}
}

func TestWalletServiceAdminRefundToWalletRejectUnpaidOrder(t *testing.T) {
	svc, db := setupOrderRefundWalletTest(t)
	createTestUser(t, db, 105)
	order := createTestOrder(t, db, 105, "DJTESTREFUND002", decimal.NewFromInt(40))
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", order.ID).Update("status", constants.OrderStatusCanceled).Error; err != nil {
		t.Fatalf("update order status failed: %v", err)
	}

	_, _, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
		OrderID: order.ID,
		Amount:  money.FromDecimal(decimal.NewFromInt(15)),
		Remark:  "未支付退款",
	})
	if !errors.Is(err, ErrOrderStatusInvalid) {
		t.Fatalf("expected order status invalid, got: %v", err)
	}
}

func TestWalletServiceAdminRefundToWalletExpiredWindow(t *testing.T) {
	svc, db := setupOrderRefundWalletTest(t)
	createTestUser(t, db, 111)
	order := createTestOrder(t, db, 111, "DJTESTREFUND-EXPIRED", decimal.NewFromInt(40))
	paidAt := time.Now().AddDate(0, 0, -31)
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", order.ID).Updates(map[string]interface{}{
		"status":  constants.OrderStatusCompleted,
		"paid_at": paidAt,
	}).Error; err != nil {
		t.Fatalf("update order status failed: %v", err)
	}

	_, _, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
		OrderID: order.ID,
		Amount:  money.FromDecimal(decimal.NewFromInt(15)),
		Remark:  "超时退款",
	})
	if !errors.Is(err, ErrOrderRefundExpired) {
		t.Fatalf("expected order refund expired, got: %v", err)
	}
}

func TestWalletServiceAdminRefundToWalletNoLimitWhenZero(t *testing.T) {
	svc, db := setupOrderRefundWalletTest(t)
	createTestUser(t, db, 116)
	order := createTestOrder(t, db, 116, "DJTESTREFUND-NOLIMIT", decimal.NewFromInt(40))
	paidAt := time.Now().AddDate(0, 0, -90)
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", order.ID).Updates(map[string]interface{}{
		"status":  constants.OrderStatusCompleted,
		"paid_at": paidAt,
	}).Error; err != nil {
		t.Fatalf("update order status failed: %v", err)
	}

	if _, err := settingsapp.NewService(settingsstore.New(db)).Update(constants.SettingKeyOrderConfig, map[string]interface{}{
		settingsapp.OrderConfigFieldMaxRefundDays: 0,
	}); err != nil {
		t.Fatalf("update order refund config failed: %v", err)
	}

	updatedOrder, txn, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
		OrderID: order.ID,
		Amount:  money.FromDecimal(decimal.NewFromInt(15)),
		Remark:  "0天不限制",
	})
	if err != nil {
		t.Fatalf("expected no-limit refund success, got: %v", err)
	}
	if txn == nil {
		t.Fatalf("expected transaction, got nil")
	}
	if updatedOrder == nil || updatedOrder.Status != constants.OrderStatusPartiallyRefunded {
		t.Fatalf("expected partially_refunded order, got %+v", updatedOrder)
	}
}

func TestWalletServiceAdminRefundToWalletCompletedOrderPartialSetsPartiallyRefunded(t *testing.T) {
	svc, db := setupOrderRefundWalletTest(t)
	createTestUser(t, db, 112)
	order := createTestOrder(t, db, 112, "DJTESTREFUND003", decimal.NewFromInt(40))
	conn := createTestSiteConnection(t, db, 1)
	paidAt := time.Now()
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", order.ID).Updates(map[string]interface{}{
		"status":  constants.OrderStatusCompleted,
		"paid_at": paidAt,
	}).Error; err != nil {
		t.Fatalf("update order status failed: %v", err)
	}
	proc := &procurementdomain.Order{
		ConnectionID:    conn.ID,
		LocalOrderID:    order.ID,
		LocalOrderNo:    order.OrderNo,
		Status:          constants.ProcurementStatusFulfilled,
		LocalSellAmount: money.FromDecimal(order.TotalAmount.Decimal),
		Currency:        order.Currency,
		TraceID:         "wallet-refund-proc-sync",
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}
	if err := db.Create(proc).Error; err != nil {
		t.Fatalf("create procurement order failed: %v", err)
	}

	updatedOrder, txn, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
		OrderID: order.ID,
		Amount:  money.FromDecimal(decimal.NewFromInt(10)),
		Remark:  "已完成订单部分退款",
	})
	if err != nil {
		t.Fatalf("admin refund failed: %v", err)
	}
	if txn == nil {
		t.Fatalf("expected transaction, got nil")
	}
	if !updatedOrder.RefundedAmount.Decimal.Equal(decimal.NewFromInt(10)) {
		t.Fatalf("unexpected refunded amount: %s", updatedOrder.RefundedAmount.String())
	}
	if updatedOrder.Status != constants.OrderStatusPartiallyRefunded {
		t.Fatalf("expected status partially_refunded, got: %s", updatedOrder.Status)
	}
	var refreshedProc procurementdomain.Order
	if err := db.First(&refreshedProc, proc.ID).Error; err != nil {
		t.Fatalf("reload procurement order failed: %v", err)
	}
	if refreshedProc.Status != constants.ProcurementStatusFulfilled {
		t.Fatalf("expected procurement status fulfilled, got: %s", refreshedProc.Status)
	}
}

func TestWalletServiceAdminRefundToWalletFullRefundUpdatesChildrenStatus(t *testing.T) {
	svc, db := setupOrderRefundWalletTest(t)
	createTestUser(t, db, 107)
	parent := createTestOrder(t, db, 107, "DJTESTREFUNDCHILD001", decimal.NewFromInt(30))
	paidAt := time.Now()
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", parent.ID).Updates(map[string]interface{}{
		"status":  constants.OrderStatusDelivered,
		"paid_at": paidAt,
	}).Error; err != nil {
		t.Fatalf("update parent status failed: %v", err)
	}
	child := &orderdomain.Order{
		OrderNo:          "DJTESTREFUNDCHILD001-1",
		ParentID:         &parent.ID,
		UserID:           parent.UserID,
		Status:           constants.OrderStatusFulfilling,
		Currency:         parent.Currency,
		OriginalAmount:   money.FromDecimal(decimal.NewFromInt(30)),
		DiscountAmount:   money.FromDecimal(decimal.Zero),
		TotalAmount:      money.FromDecimal(decimal.NewFromInt(30)),
		WalletPaidAmount: money.FromDecimal(decimal.Zero),
		OnlinePaidAmount: money.FromDecimal(decimal.NewFromInt(30)),
		RefundedAmount:   money.FromDecimal(decimal.Zero),
		PaidAt:           &paidAt,
		CreatedAt:        time.Now(),
		UpdatedAt:        time.Now(),
	}
	if err := db.Create(child).Error; err != nil {
		t.Fatalf("create child order failed: %v", err)
	}

	_, _, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
		OrderID: parent.ID,
		Amount:  money.FromDecimal(decimal.NewFromInt(30)),
		Remark:  "全额退款",
	})
	if err != nil {
		t.Fatalf("admin refund failed: %v", err)
	}

	var refreshedChild orderdomain.Order
	if err := db.First(&refreshedChild, child.ID).Error; err != nil {
		t.Fatalf("reload child order failed: %v", err)
	}
	if refreshedChild.Status != constants.OrderStatusRefunded {
		t.Fatalf("expected child status refunded, got: %s", refreshedChild.Status)
	}
}

func TestWalletServiceAdminRefundToWalletParentPartialMixedChildrenStatus(t *testing.T) {
	assertWalletMixedChildrenRefundStatus(t, walletMixedChildrenRefundFixture{
		userID:               207,
		parentOrderNo:        "DJTESTREFUNDMIXED-PARTIAL",
		refundAmount:         decimal.NewFromInt(20),
		remark:               "混合子订单部分退款",
		expectedParentStatus: constants.OrderStatusPartiallyRefunded,
		expectedChildStatus:  constants.OrderStatusPartiallyRefunded,
	})
}

func TestWalletServiceAdminRefundToWalletParentFullMixedChildrenStatus(t *testing.T) {
	assertWalletMixedChildrenRefundStatus(t, walletMixedChildrenRefundFixture{
		userID:               208,
		parentOrderNo:        "DJTESTREFUNDMIXED-FULL",
		refundAmount:         decimal.NewFromInt(100),
		remark:               "混合子订单全额退款",
		expectedParentStatus: constants.OrderStatusRefunded,
		expectedChildStatus:  constants.OrderStatusRefunded,
	})
}

// 退到钱包同样要让子订单退款计入父订单：先全额退子单，再退父单不能把同一笔钱退两次。
func TestWalletServiceAdminRefundToWalletChildCountsAgainstParent(t *testing.T) {
	svc, db := setupOrderRefundWalletTest(t)
	createTestUser(t, db, 105)
	parent := createTestOrder(t, db, 105, "DJTESTREFUNDPARENT", decimal.NewFromInt(40))
	child := createTestOrder(t, db, 105, "DJTESTREFUNDCHILD", decimal.NewFromInt(40))
	paidAt := time.Now()
	for _, id := range []uint{parent.ID, child.ID} {
		updates := map[string]interface{}{"status": constants.OrderStatusPaid, "paid_at": paidAt}
		if id == child.ID {
			updates["parent_id"] = parent.ID
		}
		if err := db.Model(&orderdomain.Order{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			t.Fatalf("update order failed: %v", err)
		}
	}

	forty := money.FromDecimal(decimal.NewFromInt(40))
	if _, _, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{OrderID: child.ID, Amount: forty}); err != nil {
		t.Fatalf("child refund failed: %v", err)
	}
	if _, _, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{OrderID: parent.ID, Amount: forty}); !errors.Is(err, walletcontract.ErrRefundExceeded) {
		t.Fatalf("parent refund after full child refund must be rejected, got %v", err)
	}
}

func setupOrderRefundWalletSingleWriter(tb testing.TB, silent bool) (*Service, *ordergormstore.Store, *gorm.DB) {
	tb.Helper()
	dsn := fmt.Sprintf("file:wallet_single_writer_%d?mode=memory&cache=shared", time.Now().UnixNano())
	cfg := &gorm.Config{}
	if silent {
		cfg.Logger = gormlogger.Discard
	}
	db, err := gorm.Open(sqlite.Open(dsn), cfg)
	if err != nil {
		tb.Fatalf("open sqlite failed: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		tb.Fatalf("resolve sql db failed: %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	tb.Cleanup(func() {
		_ = sqlDB.Close()
	})
	if err := db.Exec("PRAGMA busy_timeout=5000").Error; err != nil {
		tb.Fatalf("set sqlite busy_timeout failed: %v", err)
	}
	if err := db.AutoMigrate(
		&userdomain.User{},
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&fulfillmentdomain.Fulfillment{},
		&siteconnectiondomain.Connection{},
		&procurementdomain.Order{},
		&affiliatedomain.Profile{},
		&affiliatedomain.Commission{},
		&affiliatedomain.WithdrawRequest{},
		&walletdomain.Account{},
		&walletdomain.Transaction{},
		&orderdomain.OrderRefundRecord{},
		&paymentdomain.Payment{},
		&settingsstore.SettingRecord{},
	); err != nil {
		tb.Fatalf("auto migrate failed: %v", err)
	}
	gormdb.DB = db
	walletService := walletServiceForTest(db)
	orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
	userRepo := userstore.New(db)
	affiliateSvc := affiliateapp.NewService(affiliategormstore.New(db), nil, nil, nil, nil, nil)
	settingSvc := settingsapp.NewService(settingsstore.New(db))
	svc := New(
		orderStore,
		userRepo,
		affiliateSvc,
		settingSvc,
		walletService,
		paymentgormstore.New(db, "test-guest-credential-secret-with-32-bytes"),
	)
	return svc, orderStore, db
}

func TestOrderWalletAutoRefundIdempotentByReference(t *testing.T) {
	svc, _, db := setupOrderRefundWalletSingleWriter(t, false)
	createTestUser(t, db, 901)
	createTestUser(t, db, 902)

	order := createTestOrder(t, db, 901, "DJTESTAUTOREFUND9001", decimal.RequireFromString("60.00"))
	paidAt := time.Now().AddDate(0, 0, -45)
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", order.ID).Updates(map[string]interface{}{
		"status":  constants.OrderStatusPaid,
		"paid_at": paidAt,
	}).Error; err != nil {
		t.Fatalf("update paid order failed: %v", err)
	}

	profile := affiliatedomain.Profile{
		UserID:        902,
		AffiliateCode: "AFFT901A",
		Status:        constants.AffiliateProfileStatusActive,
		CreatedAt:     time.Now(),
		UpdatedAt:     time.Now(),
	}
	if err := db.Create(&profile).Error; err != nil {
		t.Fatalf("create affiliate profile failed: %v", err)
	}
	commission := affiliatedomain.Commission{
		AffiliateProfileID: profile.ID,
		OrderID:            order.ID,
		CommissionType:     constants.AffiliateCommissionTypeOrder,
		BaseAmount:         money.FromDecimal(decimal.RequireFromString("60.00")),
		RatePercent:        money.FromDecimal(decimal.NewFromInt(50)),
		CommissionAmount:   money.FromDecimal(decimal.RequireFromString("30.00")),
		CommissionSnapshot: &affiliatedomain.CommissionSnapshot{
			InitialCommission: money.FromDecimal(decimal.RequireFromString("30.00")),
			UncappedTotal:     money.FromDecimal(decimal.RequireFromString("30.00")),
			Items: []affiliatedomain.CommissionSnapshotItem{
				{
					OrderID:     order.ID,
					OrderTotal:  money.FromDecimal(decimal.RequireFromString("60.00")),
					BaseAmount:  money.FromDecimal(decimal.RequireFromString("60.00")),
					RatePercent: money.FromDecimal(decimal.NewFromInt(50)),
					Commission:  money.FromDecimal(decimal.RequireFromString("30.00")),
				},
			},
		},
		Status:    constants.AffiliateCommissionStatusAvailable,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if err := db.Create(&commission).Error; err != nil {
		t.Fatalf("create affiliate commission failed: %v", err)
	}

	const (
		workers = 10
		refKey  = "proc_order_refund:9001"
	)
	type callResult struct {
		txn *walletdomain.Transaction
		err error
	}
	results := make([]callResult, workers)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-start
			_, txn, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
				OrderID:               order.ID,
				Amount:                money.FromDecimal(decimal.RequireFromString("60.00")),
				Remark:                "采购失败自动退款到余额",
				Reference:             refKey,
				SkipRefundWindowCheck: true,
			})
			results[idx] = callResult{txn: txn, err: err}
		}(i)
	}
	close(start)
	wg.Wait()

	var canonicalTxnID uint
	for i, res := range results {
		if res.err != nil {
			t.Fatalf("goroutine %d failed: %v", i, res.err)
		}
		if res.txn == nil || res.txn.ID == 0 {
			t.Fatalf("goroutine %d returned nil/zero transaction", i)
		}
		if res.txn.Reference != refKey {
			t.Fatalf("goroutine %d expected reference %q, got %q", i, refKey, res.txn.Reference)
		}
		if canonicalTxnID == 0 {
			canonicalTxnID = res.txn.ID
		} else if res.txn.ID != canonicalTxnID {
			t.Fatalf("goroutine %d expected txn ID %d, got %d", i, canonicalTxnID, res.txn.ID)
		}
	}

	replayedOrder, replayedTxn, replayedRecord, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
		OrderID:               order.ID,
		Amount:                money.FromDecimal(decimal.RequireFromString("60.00")),
		Remark:                "采购失败自动退款到余额",
		Reference:             refKey,
		SkipRefundWindowCheck: true,
	})
	if err != nil {
		t.Fatalf("sequential replay failed: %v", err)
	}
	if replayedTxn == nil || replayedTxn.ID != canonicalTxnID || replayedTxn.Reference != refKey {
		t.Fatalf("sequential replay returned unexpected txn: %+v", replayedTxn)
	}
	if replayedRecord != nil {
		t.Fatalf("sequential replay must not create a new refund record, got %+v", replayedRecord)
	}
	if replayedOrder == nil || !replayedOrder.RefundedAmount.Decimal.Equal(decimal.RequireFromString("60.00")) || replayedOrder.Status != constants.OrderStatusRefunded {
		t.Fatalf("unexpected order state after replay: %+v", replayedOrder)
	}

	account, err := walletServiceForTest(db).GetAccount(901)
	if err != nil {
		t.Fatalf("get wallet account failed: %v", err)
	}
	if !account.Balance.Decimal.Equal(decimal.RequireFromString("60.00")) {
		t.Fatalf("expected wallet balance 60.00, got %s", account.Balance.String())
	}

	var txnCount int64
	if err := db.Model(&walletdomain.Transaction{}).Where("reference = ?", refKey).Count(&txnCount).Error; err != nil {
		t.Fatalf("count wallet transactions failed: %v", err)
	}
	if txnCount != 1 {
		t.Fatalf("expected exactly 1 wallet transaction for %q, got %d", refKey, txnCount)
	}

	var refundRecordCount int64
	if err := db.Model(&orderdomain.OrderRefundRecord{}).Where("order_id = ?", order.ID).Count(&refundRecordCount).Error; err != nil {
		t.Fatalf("count refund records failed: %v", err)
	}
	if refundRecordCount != 1 {
		t.Fatalf("expected exactly 1 order refund record, got %d", refundRecordCount)
	}

	var refreshedCommission affiliatedomain.Commission
	if err := db.First(&refreshedCommission, commission.ID).Error; err != nil {
		t.Fatalf("reload affiliate commission failed: %v", err)
	}
	if !refreshedCommission.CommissionAmount.Decimal.Equal(decimal.Zero) {
		t.Fatalf("expected affiliate commission reversed to 0, got %s", refreshedCommission.CommissionAmount.String())
	}
	if refreshedCommission.Status != constants.AffiliateCommissionStatusRejected {
		t.Fatalf("expected affiliate commission status %s, got %s", constants.AffiliateCommissionStatusRejected, refreshedCommission.Status)
	}

	guestOrder := createTestOrder(t, db, 0, "DJTESTAUTOREFUND-GUEST", decimal.RequireFromString("25.00"))
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", guestOrder.ID).Updates(map[string]interface{}{
		"status":      constants.OrderStatusPaid,
		"paid_at":     paidAt,
		"guest_email": "guest@example.com",
	}).Error; err != nil {
		t.Fatalf("update guest order failed: %v", err)
	}
	if _, _, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
		OrderID:               guestOrder.ID,
		Amount:                money.FromDecimal(decimal.RequireFromString("25.00")),
		Reference:             "proc_order_refund:guest",
		SkipRefundWindowCheck: true,
	}); !errors.Is(err, walletcontract.ErrNotSupportedForGuest) {
		t.Fatalf("expected ErrNotSupportedForGuest for guest order, got %v", err)
	}

	unpaidOrder := createTestOrder(t, db, 901, "DJTESTAUTOREFUND-UNPAID", decimal.RequireFromString("25.00"))
	if _, _, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
		OrderID:               unpaidOrder.ID,
		Amount:                money.FromDecimal(decimal.RequireFromString("25.00")),
		Reference:             "proc_order_refund:unpaid",
		SkipRefundWindowCheck: true,
	}); !errors.Is(err, ErrOrderStatusInvalid) {
		t.Fatalf("expected ErrOrderStatusInvalid for unpaid order, got %v", err)
	}

	if _, _, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
		OrderID:               order.ID,
		Amount:                money.FromDecimal(decimal.RequireFromString("1.00")),
		Reference:             "proc_order_refund:9001:extra",
		SkipRefundWindowCheck: true,
	}); !errors.Is(err, walletcontract.ErrRefundExceeded) {
		t.Fatalf("expected ErrRefundExceeded on already-refunded order with fresh reference, got %v", err)
	}
}

func TestProcurementPartialOrFullRefundAmountExactRounding(t *testing.T) {
	svc, orderStore, db := setupOrderRefundWalletSingleWriter(t, false)
	refunder := orderwiring.NewAutoRefunder(orderStore, svc)
	walletSvc := walletServiceForTest(db)
	expiredPaidAt := time.Now().AddDate(0, 0, -45)

	t.Run("expired_discounted_full_refund", func(t *testing.T) {
		createTestUser(t, db, 911)
		discounted := createTestOrder(t, db, 911, "DJTESTROUND-DISCOUNT", decimal.RequireFromString("62.33"))
		if err := db.Model(&orderdomain.Order{}).Where("id = ?", discounted.ID).Updates(map[string]interface{}{
			"original_amount": money.FromDecimal(decimal.RequireFromString("100.00")),
			"discount_amount": money.FromDecimal(decimal.RequireFromString("37.67")),
			"total_amount":    money.FromDecimal(decimal.RequireFromString("62.33")),
			"status":          constants.OrderStatusCompleted,
			"paid_at":         expiredPaidAt,
		}).Error; err != nil {
			t.Fatalf("update discounted order failed: %v", err)
		}

		fullRes, err := refunder.RefundProcurementFailure(orderwiring.AutoRefundInput{
			OrderID:     discounted.ID,
			FailedCount: 1,
			TotalCount:  1,
			Reference:   "proc_order_refund:discount-1",
		})
		if err != nil {
			t.Fatalf("expired discounted full auto-refund failed: %v", err)
		}
		if !fullRes.RefundAmount.Decimal.Equal(decimal.RequireFromString("62.33")) {
			t.Fatalf("expected refund amount 62.33, got %s", fullRes.RefundAmount.String())
		}
		if fullRes.Order == nil || fullRes.Order.Status != constants.OrderStatusRefunded || !fullRes.Order.RefundedAmount.Decimal.Equal(decimal.RequireFromString("62.33")) {
			t.Fatalf("unexpected discounted order after refund: %+v", fullRes.Order)
		}
		if fullRes.Transaction == nil || fullRes.Transaction.Reference != "proc_order_refund:discount-1" {
			t.Fatalf("unexpected transaction after discounted refund: %+v", fullRes.Transaction)
		}

		acc911, err := walletSvc.GetAccount(911)
		if err != nil {
			t.Fatalf("get account 911 failed: %v", err)
		}
		if !acc911.Balance.Decimal.Equal(decimal.RequireFromString("62.33")) {
			t.Fatalf("expected wallet balance 62.33, got %s", acc911.Balance.String())
		}

		replayRes, err := refunder.RefundProcurementFailure(orderwiring.AutoRefundInput{
			OrderID:     discounted.ID,
			FailedCount: 1,
			TotalCount:  1,
			Reference:   "proc_order_refund:discount-1",
		})
		if err != nil {
			t.Fatalf("auto-refunder replay failed: %v", err)
		}
		if !replayRes.RefundAmount.Decimal.IsZero() || replayRes.Order.Status != constants.OrderStatusRefunded {
			t.Fatalf("unexpected auto-refunder replay result: %+v", replayRes)
		}
		_, replayTxn, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
			OrderID:               discounted.ID,
			Amount:                money.FromDecimal(decimal.RequireFromString("62.33")),
			Reference:             "proc_order_refund:discount-1",
			SkipRefundWindowCheck: true,
		})
		if err != nil {
			t.Fatalf("direct reference replay failed: %v", err)
		}
		if replayTxn == nil || replayTxn.ID != fullRes.Transaction.ID {
			t.Fatalf("expected same txn ID %d on replay, got %+v", fullRes.Transaction.ID, replayTxn)
		}
		acc911After, err := walletSvc.GetAccount(911)
		if err != nil {
			t.Fatalf("reload account 911 failed: %v", err)
		}
		if !acc911After.Balance.Decimal.Equal(decimal.RequireFromString("62.33")) {
			t.Fatalf("expected wallet balance to stay 62.33 after replay, got %s", acc911After.Balance.String())
		}
	})

	t.Run("split_10_01_tail_capped", func(t *testing.T) {
		createTestUser(t, db, 912)
		split1001 := createTestOrder(t, db, 912, "DJTESTROUND-1001", decimal.RequireFromString("10.01"))
		if err := db.Model(&orderdomain.Order{}).Where("id = ?", split1001.ID).Updates(map[string]interface{}{
			"status":  constants.OrderStatusPaid,
			"paid_at": expiredPaidAt,
		}).Error; err != nil {
			t.Fatalf("update 10.01 order failed: %v", err)
		}
		expected1001 := []struct {
			ref    string
			amount string
			status string
		}{
			{"proc_order_refund:1001:1", "3.34", constants.OrderStatusPartiallyRefunded},
			{"proc_order_refund:1001:2", "3.34", constants.OrderStatusPartiallyRefunded},
			{"proc_order_refund:1001:3", "3.33", constants.OrderStatusRefunded},
		}
		for i, step := range expected1001 {
			res, err := refunder.RefundProcurementFailure(orderwiring.AutoRefundInput{
				OrderID:     split1001.ID,
				FailedCount: 1,
				TotalCount:  3,
				Reference:   step.ref,
			})
			if err != nil {
				t.Fatalf("10.01 split step %d failed: %v", i+1, err)
			}
			if !res.RefundAmount.Decimal.Equal(decimal.RequireFromString(step.amount)) {
				t.Fatalf("10.01 split step %d expected %s, got %s", i+1, step.amount, res.RefundAmount.String())
			}
			if res.Order.Status != step.status {
				t.Fatalf("10.01 split step %d expected status %s, got %s", i+1, step.status, res.Order.Status)
			}
			if i == 0 {
				dupRes, dupErr := refunder.RefundProcurementFailure(orderwiring.AutoRefundInput{
					OrderID:     split1001.ID,
					FailedCount: 1,
					TotalCount:  3,
					Reference:   step.ref,
				})
				if dupErr != nil {
					t.Fatalf("10.01 split step 1 duplicate reference failed: %v", dupErr)
				}
				if dupRes.Transaction == nil || dupRes.Transaction.ID != res.Transaction.ID {
					t.Fatalf("10.01 split step 1 duplicate returned different txn: %+v vs %+v", dupRes.Transaction, res.Transaction)
				}
			}
		}
		acc912, err := walletSvc.GetAccount(912)
		if err != nil {
			t.Fatalf("get account 912 failed: %v", err)
		}
		if !acc912.Balance.Decimal.Equal(decimal.RequireFromString("10.01")) {
			t.Fatalf("expected wallet balance 10.01, got %s", acc912.Balance.String())
		}
		var records1001 int64
		if err := db.Model(&orderdomain.OrderRefundRecord{}).Where("order_id = ?", split1001.ID).Count(&records1001).Error; err != nil {
			t.Fatalf("count 10.01 refund records failed: %v", err)
		}
		if records1001 != 3 {
			t.Fatalf("expected 3 refund records for 10.01 order, got %d", records1001)
		}
	})

	t.Run("split_10_00_full_closeout", func(t *testing.T) {
		createTestUser(t, db, 913)
		split1000 := createTestOrder(t, db, 913, "DJTESTROUND-1000", decimal.RequireFromString("10.00"))
		if err := db.Model(&orderdomain.Order{}).Where("id = ?", split1000.ID).Updates(map[string]interface{}{
			"status":  constants.OrderStatusPaid,
			"paid_at": expiredPaidAt,
		}).Error; err != nil {
			t.Fatalf("update 10.00 order failed: %v", err)
		}
		steps1000 := []struct {
			failed int
			total  int
			ref    string
			amount string
			status string
		}{
			{1, 3, "proc_order_refund:1000:1", "3.33", constants.OrderStatusPartiallyRefunded},
			{1, 3, "proc_order_refund:1000:2", "3.33", constants.OrderStatusPartiallyRefunded},
			{0, 0, "proc_order_refund:1000:3", "3.34", constants.OrderStatusRefunded},
		}
		for i, step := range steps1000 {
			res, err := refunder.RefundProcurementFailure(orderwiring.AutoRefundInput{
				OrderID:     split1000.ID,
				FailedCount: step.failed,
				TotalCount:  step.total,
				Reference:   step.ref,
			})
			if err != nil {
				t.Fatalf("10.00 split step %d failed: %v", i+1, err)
			}
			if !res.RefundAmount.Decimal.Equal(decimal.RequireFromString(step.amount)) {
				t.Fatalf("10.00 split step %d expected %s, got %s", i+1, step.amount, res.RefundAmount.String())
			}
			if res.Order.Status != step.status {
				t.Fatalf("10.00 split step %d expected status %s, got %s", i+1, step.status, res.Order.Status)
			}
		}
		acc913, err := walletSvc.GetAccount(913)
		if err != nil {
			t.Fatalf("get account 913 failed: %v", err)
		}
		if !acc913.Balance.Decimal.Equal(decimal.RequireFromString("10.00")) {
			t.Fatalf("expected wallet balance 10.00, got %s", acc913.Balance.String())
		}
	})
}

func seedPaidOrdersForRefundBench(b *testing.B, db *gorm.DB, userID uint, count int) []uint {
	b.Helper()
	now := time.Now()
	user := userdomain.User{
		ID:           userID,
		Email:        fmt.Sprintf("bench_refund_%d@example.com", userID),
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := db.Create(&user).Error; err != nil {
		b.Fatalf("create benchmark user failed: %v", err)
	}

	total := money.FromDecimal(decimal.RequireFromString("50.00"))
	zero := money.FromDecimal(decimal.Zero)
	orders := make([]orderdomain.Order, count)
	for i := 0; i < count; i++ {
		paidAt := now
		orders[i] = orderdomain.Order{
			OrderNo:          fmt.Sprintf("DJBENCH-%d-%d", userID, i+1),
			UserID:           userID,
			Status:           constants.OrderStatusPaid,
			Currency:         "CNY",
			OriginalAmount:   total,
			DiscountAmount:   zero,
			TotalAmount:      total,
			WalletPaidAmount: zero,
			OnlinePaidAmount: total,
			RefundedAmount:   zero,
			PaidAt:           &paidAt,
			CreatedAt:        now,
			UpdatedAt:        now,
		}
	}
	if err := db.CreateInBatches(&orders, 200).Error; err != nil {
		b.Fatalf("seed benchmark orders failed: %v", err)
	}
	ids := make([]uint, count)
	for i := range orders {
		ids[i] = orders[i].ID
	}
	return ids
}

func BenchmarkAdminRefundToWallet(b *testing.B) {
	svc, _, db := setupOrderRefundWalletSingleWriter(b, true)
	orderIDs := seedPaidOrdersForRefundBench(b, db, 10001, b.N)
	refundAmount := money.FromDecimal(decimal.RequireFromString("50.00"))

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
			OrderID: orderIDs[i],
			Amount:  refundAmount,
			Remark:  "benchmark refund",
		}); err != nil {
			b.Fatalf("iteration %d failed: %v", i, err)
		}
	}
	b.StopTimer()

	var txnCount int64
	if err := db.Model(&walletdomain.Transaction{}).Count(&txnCount).Error; err != nil {
		b.Fatalf("count wallet transactions failed: %v", err)
	}
	if txnCount != int64(b.N) {
		b.Fatalf("expected %d wallet transactions, got %d", b.N, txnCount)
	}
}

func BenchmarkAdminRefundToWalletIdempotentConcurrent(b *testing.B) {
	const workers = 10
	svc, _, db := setupOrderRefundWalletSingleWriter(b, true)
	orderIDs := seedPaidOrdersForRefundBench(b, db, 10002, b.N)
	refundAmount := money.FromDecimal(decimal.RequireFromString("50.00"))

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		orderID := orderIDs[i]
		ref := fmt.Sprintf("bench_proc_refund:%d", orderID)
		errs := make([]error, workers)
		txnIDs := make([]uint, workers)
		var wg sync.WaitGroup
		wg.Add(workers)
		for w := 0; w < workers; w++ {
			go func(idx int) {
				defer wg.Done()
				_, txn, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
					OrderID:               orderID,
					Amount:                refundAmount,
					Remark:                "benchmark concurrent auto refund",
					Reference:             ref,
					SkipRefundWindowCheck: true,
				})
				errs[idx] = err
				if txn != nil {
					txnIDs[idx] = txn.ID
				}
			}(w)
		}
		wg.Wait()
		for w := 0; w < workers; w++ {
			if errs[w] != nil {
				b.Fatalf("iteration %d worker %d failed: %v", i, w, errs[w])
			}
			if txnIDs[w] == 0 || txnIDs[w] != txnIDs[0] {
				b.Fatalf("iteration %d worker %d expected txn ID %d, got %d", i, w, txnIDs[0], txnIDs[w])
			}
		}
	}
	b.StopTimer()

	var txnCount int64
	if err := db.Model(&walletdomain.Transaction{}).Count(&txnCount).Error; err != nil {
		b.Fatalf("count wallet transactions failed: %v", err)
	}
	if txnCount != int64(b.N) {
		b.Fatalf("expected %d wallet transactions, got %d", b.N, txnCount)
	}
}

type recordingStaticIPRevoker struct {
	calls []struct {
		orderID uint
		reason  string
	}
	onRevoke func(orderID uint) error
}

func (r *recordingStaticIPRevoker) RevokeInstancesByOrderID(orderID uint, reason string) (int64, error) {
	r.calls = append(r.calls, struct {
		orderID uint
		reason  string
	}{orderID: orderID, reason: reason})
	if r.onRevoke != nil {
		if err := r.onRevoke(orderID); err != nil {
			return 0, err
		}
	}
	return 1, nil
}

func TestOrderFullRefundRevokesStaticIPsPostCommitForParentAndChildren(t *testing.T) {
	t.Run("wallet refund revokes on full refund only and runs post-commit without sqlite deadlock", func(t *testing.T) {
		svc, db := setupOrderRefundWalletTest(t)
		revoker := &recordingStaticIPRevoker{
			onRevoke: func(orderID uint) error {
				return db.Model(&orderdomain.Order{}).Where("id = ?", orderID).Update("updated_at", time.Now()).Error
			},
		}
		svc.SetStaticIPRevoker(revoker)

		createTestUser(t, db, 8801)
		parent := createTestOrder(t, db, 8801, "DJ-REV-WALLET", decimal.NewFromInt(100))
		paidAt := time.Now()
		_ = db.Model(&orderdomain.Order{}).Where("id = ?", parent.ID).Updates(map[string]any{
			"status": constants.OrderStatusDelivered, "paid_at": paidAt,
		}).Error
		parent.PaidAt = &paidAt
		child := createTestChildOrderWithFulfillmentType(
			t, db, parent, "DJ-REV-WALLET-1", constants.OrderStatusDelivered,
			decimal.NewFromInt(100), constants.FulfillmentTypeUpstream, true,
		)

		if _, _, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
			OrderID: parent.ID,
			Amount:  money.FromDecimal(decimal.NewFromInt(40)),
			Remark:  "partial wallet refund",
		}); err != nil {
			t.Fatalf("partial wallet refund failed: %v", err)
		}
		if len(revoker.calls) != 0 {
			t.Fatalf("partial refund must not revoke static IPs, got %+v", revoker.calls)
		}

		if _, _, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
			OrderID: parent.ID,
			Amount:  money.FromDecimal(decimal.NewFromInt(60)),
			Remark:  "remaining wallet refund",
		}); err != nil {
			t.Fatalf("final wallet refund failed: %v", err)
		}
		if len(revoker.calls) != 2 || revoker.calls[0].orderID != parent.ID || revoker.calls[1].orderID != child.ID {
			t.Fatalf("expected parent (%d) and child (%d) revoked on full wallet refund, got %+v", parent.ID, child.ID, revoker.calls)
		}
	})

	t.Run("manual refund revokes on full refund only", func(t *testing.T) {
		svc, db := setupOrderRefundWalletTest(t)
		revoker := &recordingStaticIPRevoker{
			onRevoke: func(orderID uint) error {
				return db.Model(&orderdomain.Order{}).Where("id = ?", orderID).Update("updated_at", time.Now()).Error
			},
		}
		svc.SetStaticIPRevoker(revoker)

		createTestUser(t, db, 8802)
		parent := createTestOrder(t, db, 8802, "DJ-REV-MANUAL", decimal.NewFromInt(80))
		paidAt := time.Now()
		_ = db.Model(&orderdomain.Order{}).Where("id = ?", parent.ID).Updates(map[string]any{
			"status": constants.OrderStatusDelivered, "paid_at": paidAt,
		}).Error
		parent.PaidAt = &paidAt
		child := createTestChildOrderWithFulfillmentType(
			t, db, parent, "DJ-REV-MANUAL-1", constants.OrderStatusDelivered,
			decimal.NewFromInt(80), constants.FulfillmentTypeUpstream, true,
		)

		if _, _, err := svc.AdminManualRefund(AdminManualRefundInput{
			OrderID: parent.ID,
			Amount:  money.FromDecimal(decimal.NewFromInt(30)),
			Remark:  "partial manual",
		}); err != nil {
			t.Fatalf("partial manual refund failed: %v", err)
		}
		if len(revoker.calls) != 0 {
			t.Fatalf("partial manual refund must not revoke static IPs, got %+v", revoker.calls)
		}

		if _, _, err := svc.AdminManualRefund(AdminManualRefundInput{
			OrderID: parent.ID,
			Amount:  money.FromDecimal(decimal.NewFromInt(50)),
			Remark:  "full manual",
		}); err != nil {
			t.Fatalf("full manual refund failed: %v", err)
		}
		if len(revoker.calls) != 2 || revoker.calls[0].orderID != parent.ID || revoker.calls[1].orderID != child.ID {
			t.Fatalf("expected parent (%d) and child (%d) revoked on full manual refund, got %+v", parent.ID, child.ID, revoker.calls)
		}
	})
}

func TestPR02ChildOrderWalletRefundDeductsRootCommission(t *testing.T) {
	svc, db := setupOrderRefundWalletTest(t)
	createTestUser(t, db, 9901)
	createTestUser(t, db, 9902)
	parent := createTestOrder(t, db, 9901, "DJ-CHILD-WALLET-P", decimal.NewFromInt(200))
	paidAt := time.Now()
	if err := db.Model(&orderdomain.Order{}).Where("id = ?", parent.ID).Updates(map[string]any{
		"status": constants.OrderStatusDelivered, "paid_at": paidAt,
	}).Error; err != nil {
		t.Fatalf("update parent: %v", err)
	}
	parent.PaidAt = &paidAt
	childA := createTestChildOrderWithFulfillmentType(t, db, parent, "DJ-CHILD-WALLET-A", constants.OrderStatusDelivered, decimal.NewFromInt(100), constants.FulfillmentTypeManual, false)
	childB := createTestChildOrderWithFulfillmentType(t, db, parent, "DJ-CHILD-WALLET-B", constants.OrderStatusDelivered, decimal.NewFromInt(100), constants.FulfillmentTypeManual, false)

	profile := affiliatedomain.Profile{UserID: 9902, AffiliateCode: "CHLDWAL1", Status: constants.AffiliateProfileStatusActive}
	if err := db.Create(&profile).Error; err != nil {
		t.Fatalf("create profile: %v", err)
	}
	commission := affiliatedomain.Commission{
		AffiliateProfileID: profile.ID,
		OrderID:            parent.ID,
		CommissionType:     constants.AffiliateCommissionTypeOrder,
		BaseAmount:         money.FromDecimal(decimal.NewFromInt(100)),
		RatePercent:        money.FromDecimal(decimal.NewFromInt(10)),
		CommissionAmount:   money.FromDecimal(decimal.NewFromInt(10)),
		CommissionSnapshot: &affiliatedomain.CommissionSnapshot{
			InitialCommission: money.FromDecimal(decimal.NewFromInt(10)),
			UncappedTotal:     money.FromDecimal(decimal.NewFromInt(10)),
			Items: []affiliatedomain.CommissionSnapshotItem{
				{
					OrderID:     childA.ID,
					OrderTotal:  money.FromDecimal(decimal.NewFromInt(100)),
					BaseAmount:  money.FromDecimal(decimal.NewFromInt(100)),
					RatePercent: money.FromDecimal(decimal.NewFromInt(10)),
					Commission:  money.FromDecimal(decimal.NewFromInt(10)),
				},
			},
		},
		Status: constants.AffiliateCommissionStatusAvailable,
	}
	if err := db.Create(&commission).Error; err != nil {
		t.Fatalf("create commission: %v", err)
	}

	if _, _, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
		OrderID: childB.ID,
		Amount:  money.FromDecimal(decimal.NewFromInt(100)),
		Remark:  "refund 0% childB",
	}); err != nil {
		t.Fatalf("refund childB failed: %v", err)
	}
	var afterB affiliatedomain.Commission
	if err := db.First(&afterB, commission.ID).Error; err != nil {
		t.Fatalf("reload after childB: %v", err)
	}
	if afterB.CommissionAmount.String() != "10.00" {
		t.Fatalf("refunding 0%% childB must keep commission 10.00, got %s", afterB.CommissionAmount.String())
	}

	if _, _, _, err := svc.AdminRefundToWallet(AdminRefundToWalletInput{
		OrderID: childA.ID,
		Amount:  money.FromDecimal(decimal.NewFromInt(100)),
		Remark:  "refund 10% childA",
	}); err != nil {
		t.Fatalf("refund childA failed: %v", err)
	}
	var afterA affiliatedomain.Commission
	if err := db.First(&afterA, commission.ID).Error; err != nil {
		t.Fatalf("reload after childA: %v", err)
	}
	if afterA.CommissionAmount.String() != "0.00" || afterA.Status != constants.AffiliateCommissionStatusRejected {
		t.Fatalf("refunding 10%% childA must zero & reject commission, got amount=%s status=%s", afterA.CommissionAmount.String(), afterA.Status)
	}
}
