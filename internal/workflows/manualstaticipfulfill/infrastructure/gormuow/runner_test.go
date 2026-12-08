package gormuow_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dujiao-next/internal/bootstrap/database/migrations"
	"github.com/dujiao-next/internal/constants"
	categorydomain "github.com/dujiao-next/internal/modules/catalog/category/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	productgormstore "github.com/dujiao-next/internal/modules/catalog/product/store/gormstore"
	fulfillmentapp "github.com/dujiao-next/internal/modules/fulfillment/application"
	fulfillmentgormstore "github.com/dujiao-next/internal/modules/fulfillment/infrastructure/gormstore"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	userstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	orderrefund "github.com/dujiao-next/internal/modules/order/application/refund"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordergormstore "github.com/dujiao-next/internal/modules/order/infrastructure/gormstore"
	paymentapp "github.com/dujiao-next/internal/modules/payment/application"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	paymentgormstore "github.com/dujiao-next/internal/modules/payment/infrastructure/gormstore"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsstore "github.com/dujiao-next/internal/modules/settings/infrastructure/gormstore"
	siteconnectionapp "github.com/dujiao-next/internal/modules/siteconnection/application"
	siteconnectiongormstore "github.com/dujiao-next/internal/modules/siteconnection/infrastructure/gormstore"
	staticipapp "github.com/dujiao-next/internal/modules/staticip/application"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	staticipdomain "github.com/dujiao-next/internal/modules/staticip/domain"
	staticipgormstore "github.com/dujiao-next/internal/modules/staticip/infrastructure/gormstore"
	staticiporderadapter "github.com/dujiao-next/internal/modules/staticip/infrastructure/orderadapter"
	staticiporderreader "github.com/dujiao-next/internal/modules/staticip/infrastructure/orderreader"
	staticipprovider "github.com/dujiao-next/internal/modules/staticip/infrastructure/providergateway"
	walletapp "github.com/dujiao-next/internal/modules/wallet/application"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	walletgormstore "github.com/dujiao-next/internal/modules/wallet/infrastructure/gormstore"
	"github.com/dujiao-next/internal/persistence/gormutil"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	manualfulfillapp "github.com/dujiao-next/internal/workflows/manualstaticipfulfill/application"
	manualfulfillgormuow "github.com/dujiao-next/internal/workflows/manualstaticipfulfill/infrastructure/gormuow"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type stubTimeoutQueue struct{}

func (stubTimeoutQueue) Enabled() bool { return true }
func (stubTimeoutQueue) EnqueueOrderTimeoutCancel(queue.OrderTimeoutCancelPayload, time.Duration) error {
	return nil
}

type testCutoffReader struct {
	hours atomic.Int64
}

func (r *testCutoffReader) GetManualRenewCutoffHours() int {
	return int(r.hours.Load())
}

type testPaymentHookAdapter struct {
	staticIP *staticipapp.Service
	refunds  *orderrefund.Service
}

func (a testPaymentHookAdapter) InspectManualRenewalOrder(orderID uint) (paymentapp.StaticIPManualRenewalMeta, error) {
	meta, err := a.staticIP.InspectManualRenewalOrder(orderID)
	if err != nil {
		return paymentapp.StaticIPManualRenewalMeta{}, err
	}
	return paymentapp.StaticIPManualRenewalMeta{
		IsManualRenewal:  meta.IsManualRenewal,
		OperationID:      meta.OperationID,
		OperationStatus:  meta.OperationStatus,
		EarliestCutoffAt: meta.EarliestCutoffAt,
	}, nil
}

func (a testPaymentHookAdapter) OnManualRenewalOrderPaid(orderID uint, paidAt time.Time, outOfWindow bool) (bool, error) {
	return a.staticIP.OnManualRenewalOrderPaid(orderID, paidAt, outOfWindow)
}

func (a testPaymentHookAdapter) AutoRefundConflictedManualRenewal(orderID uint, paymentID uint, amount decimal.Decimal) error {
	_, _, _, err := a.refunds.AdminRefundToWallet(orderrefund.AdminRefundToWalletInput{
		OrderID:                 orderID,
		Amount:                  money.FromDecimal(amount),
		Remark:                  "conflict auto refund",
		Reference:               fmt.Sprintf("order:%d:late_conflict_refund:%d", orderID, paymentID),
		SkipRefundWindowCheck:   true,
		SkipMemberSpendReversal: true,
	})
	return err
}

type testEnv struct {
	db             *gorm.DB
	cutoff         *testCutoffReader
	staticIPStore  *staticipgormstore.Store
	staticIPSvc    *staticipapp.Service
	orderStore     *ordergormstore.Store
	orderSvc       *orderapp.OrderService
	refundSvc      *orderrefund.Service
	fulfillSvc     *fulfillmentapp.Service
	paymentSvc     *paymentapp.PaymentService
	paymentStore   *paymentgormstore.Store
	channelStore   *paymentgormstore.ChannelStore
	walletSvc      *walletapp.Service
	walletStore    *walletgormstore.Store
	manualFulfill  *manualfulfillapp.Service
	productStore   *productgormstore.ProductStore
	skuStore       *productgormstore.SKUStore
	member         *userdomain.User
	onlineChannel  *paymentdomain.PaymentChannel
	soldOutProduct *productdomain.Product
	soldOutSKU     *productdomain.ProductSKU
}

func openTestDB(t *testing.T, pgDSN string) *gorm.DB {
	t.Helper()
	var (
		db  *gorm.DB
		err error
	)
	if pgDSN != "" {
		baseDB, openErr := gorm.Open(postgres.Open(pgDSN), &gorm.Config{
			Logger: gormlogger.Default.LogMode(gormlogger.Silent),
		})
		if openErr != nil {
			t.Fatalf("open postgres: %v", openErr)
		}
		schema := fmt.Sprintf("test_manual_ip_%d", time.Now().UnixNano())
		if err := baseDB.Exec("CREATE SCHEMA " + schema).Error; err != nil {
			t.Fatalf("create schema: %v", err)
		}
		t.Cleanup(func() {
			_ = baseDB.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE").Error
			if baseSQL, sqlErr := baseDB.DB(); sqlErr == nil {
				_ = baseSQL.Close()
			}
		})
		dsnWithSchema := pgDSN
		if strings.Contains(dsnWithSchema, "?") {
			dsnWithSchema += "&search_path=" + schema
		} else {
			dsnWithSchema += "?search_path=" + schema
		}
		db, err = gorm.Open(postgres.Open(dsnWithSchema), &gorm.Config{
			Logger: gormlogger.Default.LogMode(gormlogger.Silent),
		})
		if err != nil {
			t.Fatalf("open postgres schema: %v", err)
		}
		sqlDB, _ := db.DB()
		sqlDB.SetMaxOpenConns(32)
		t.Cleanup(func() { _ = sqlDB.Close() })
	} else {
		dsn := fmt.Sprintf("file:%s?cache=shared", filepath.Join(t.TempDir(), "manual_pr3.db"))
		db, err = gorm.Open(sqlite.Open(dsn), &gorm.Config{
			Logger: gormlogger.Default.LogMode(gormlogger.Silent),
		})
		if err != nil {
			t.Fatalf("open sqlite: %v", err)
		}
		if err := gormutil.EnableSQLiteForeignKeys(db); err != nil {
			t.Fatalf("enable foreign keys: %v", err)
		}
		sqlDB, _ := db.DB()
		sqlDB.SetMaxOpenConns(1)
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	origDB := gormdb.DB
	gormdb.DB = db
	err = migrations.AutoMigrate()
	gormdb.DB = origDB
	if err != nil {
		t.Fatalf("AutoMigrate: %v", err)
	}
	return db
}

func setupManualPR3Env(t *testing.T, pgDSN string) *testEnv {
	t.Helper()
	db := openTestDB(t, pgDSN)
	settingSvc := settingsapp.NewService(settingsstore.New(db))
	cutoff := &testCutoffReader{}
	cutoff.hours.Store(12)

	uStore := userstore.New(db)
	oStore := ordergormstore.New(db, "test-secret")
	pStore := paymentgormstore.New(db, "test-secret")
	cStore := paymentgormstore.NewChannelStore(db)
	wStore := walletgormstore.New(db)
	fStore := fulfillmentgormstore.New(db)
	prodStore := productgormstore.NewProductStore(db)
	skuStore := productgormstore.NewSKUStore(db)
	sipStore := staticipgormstore.New(db)

	walletSvc := walletapp.NewService(walletapp.Options{
		Repository:   wStore,
		Transactions: wStore,
		RefundConfig: settingSvc,
	})
	refundSvc := orderrefund.New(oStore, uStore, nil, settingSvc, walletSvc, pStore)
	orderSvc := orderapp.NewOrderService(orderapp.OrderServiceOptions{
		OrderStore:      oStore,
		UserStore:       uStore,
		ProductStore:    prodStore,
		ProductSKUStore: skuStore,
		SettingService:  settingSvc,
		WalletService:   walletSvc,
		ExpireMinutes:   30,
	})
	fulfillSvc := fulfillmentapp.New(fulfillmentapp.Options{
		OrderStore:       oStore,
		FulfillmentStore: fStore,
		SettingService:   settingSvc,
	})
	paymentSvc := paymentapp.NewPaymentService(paymentapp.PaymentServiceOptions{
		OrderStore:     oStore,
		ProductRepo:    prodStore,
		ProductSKURepo: skuStore,
		PaymentStore:   pStore,
		ChannelStore:   cStore,
		WalletRepo:     wStore,
		UserStore:      uStore,
		WalletService:  walletSvc,
		SettingService: settingSvc,
		ExpireMinutes:  30,
	})

	connSvc := siteconnectionapp.NewService(siteconnectiongormstore.New(db), "test-secret", "")
	orderCreator := staticiporderadapter.New(sipStore, settingSvc, 30, stubTimeoutQueue{})
	staticIPSvc := staticipapp.NewService(staticipapp.Options{
		Instances:        sipStore,
		RenewPlans:       sipStore.RenewPlans(),
		Bindings:         sipStore,
		ProviderGateway:  staticipprovider.New(connSvc),
		OrderReader:      staticiporderreader.New(oStore),
		CurrencyProvider: settingSvc,
		ManualConfig:     cutoff,
		ManualTemplates:  sipStore,
		ManualInstances:  sipStore,
		Operations:       sipStore,
		OrderCreator:     orderCreator,
	})
	manualFulfillSvc := manualfulfillapp.New(manualfulfillapp.Options{
		Runner:         manualfulfillgormuow.New(db),
		OrderStore:     oStore,
		SettingService: settingSvc,
		ManualConfig:   cutoff,
	})

	orderSvc.SetOrderCancelHook(staticIPSvc)
	orderSvc.SetStaticIPManualRenewalChecker(staticIPSvc)
	fulfillSvc.SetStaticIPManualRenewalChecker(staticIPSvc)
	refundSvc.SetStaticIPRevoker(staticIPSvc)
	paymentSvc.SetStaticIPManualRenewalHook(testPaymentHookAdapter{
		staticIP: staticIPSvc,
		refunds:  refundSvc,
	})

	member := &userdomain.User{
		Email:         fmt.Sprintf("member-%d@example.com", time.Now().UnixNano()),
		PasswordHash:  "hash",
		DisplayName:   "VIP Member",
		Status:        constants.UserStatusActive,
		MemberLevelID: 7,
	}
	if err := db.Create(member).Error; err != nil {
		t.Fatalf("create member: %v", err)
	}
	if err := wStore.WithinTransaction(func(tx walletcontract.Transaction) error {
		_, _, creditErr := walletSvc.CreditInTransaction(tx, walletcontract.CreditInput{
			UserID:    member.ID,
			Amount:    money.FromDecimal(decimal.NewFromInt(500)),
			Currency:  "CNY",
			Type:      constants.WalletTxnTypeAdminAdjust,
			Reference: fmt.Sprintf("seed-wallet-%d", time.Now().UnixNano()),
			Remark:    "seed",
		})
		return creditErr
	}); err != nil {
		t.Fatalf("credit wallet: %v", err)
	}

	channel := &paymentdomain.PaymentChannel{
		Name:            "Test Online Gateway",
		ProviderType:    constants.PaymentProviderOfficial,
		ChannelType:     constants.PaymentChannelTypeAlipay,
		InteractionMode: constants.PaymentInteractionQR,
		IsActive:        true,
	}
	if err := db.Create(channel).Error; err != nil {
		t.Fatalf("create channel: %v", err)
	}

	cat := &categorydomain.Category{
		Slug:     fmt.Sprintf("cat-%d", time.Now().UnixNano()),
		NameJSON: jsonmap.JSON{"zh-CN": "静态IP"},
	}
	if err := db.Create(cat).Error; err != nil {
		t.Fatalf("create category: %v", err)
	}
	prod := &productdomain.Product{
		CategoryID:       cat.ID,
		Slug:             fmt.Sprintf("soldout-manual-%d", time.Now().UnixNano()),
		TitleJSON:        jsonmap.JSON{"zh-CN": "售罄自有静态IP"},
		PriceAmount:      money.FromDecimal(decimal.NewFromInt(30)),
		PurchaseType:     constants.ProductPurchaseMember,
		FulfillmentType:  constants.FulfillmentTypeManual,
		ManualStockTotal: 0,
		IsActive:         true,
	}
	if err := db.Create(prod).Error; err != nil {
		t.Fatalf("create product: %v", err)
	}
	sku := &productdomain.ProductSKU{
		ProductID:        prod.ID,
		SKUCode:          fmt.Sprintf("SKU-%d", time.Now().UnixNano()),
		PriceAmount:      money.FromDecimal(decimal.NewFromInt(30)),
		ManualStockTotal: 0,
		IsActive:         true,
	}
	if err := db.Create(sku).Error; err != nil {
		t.Fatalf("create sku: %v", err)
	}

	return &testEnv{
		db:             db,
		cutoff:         cutoff,
		staticIPStore:  sipStore,
		staticIPSvc:    staticIPSvc,
		orderStore:     oStore,
		orderSvc:       orderSvc,
		refundSvc:      refundSvc,
		fulfillSvc:     fulfillSvc,
		paymentSvc:     paymentSvc,
		paymentStore:   pStore,
		channelStore:   cStore,
		walletSvc:      walletSvc,
		walletStore:    wStore,
		manualFulfill:  manualFulfillSvc,
		productStore:   prodStore,
		skuStore:       skuStore,
		member:         member,
		onlineChannel:  channel,
		soldOutProduct: prod,
		soldOutSKU:     sku,
	}
}

func (e *testEnv) createTemplate(t *testing.T, name string, price int64) *staticipdomain.ManualRenewTemplate {
	t.Helper()
	active := true
	tpl, err := e.staticIPSvc.CreateManualTemplate(staticipcontract.SaveManualTemplateInput{
		Name:     name,
		Currency: "CNY",
		IsActive: &active,
		Plans: []staticipcontract.ManualTemplatePlanInput{
			{Name: "30天", DurationDays: 30, PriceAmount: decimal.NewFromInt(price), SortOrder: 1},
			{Name: "90天", DurationDays: 90, PriceAmount: decimal.NewFromInt(price * 3), SortOrder: 2},
		},
	})
	if err != nil {
		t.Fatalf("CreateManualTemplate: %v", err)
	}
	return tpl
}

func (e *testEnv) walletBalance(t *testing.T, userID uint) decimal.Decimal {
	t.Helper()
	acc, err := e.walletSvc.GetAccount(userID)
	if err != nil {
		t.Fatalf("GetAccount: %v", err)
	}
	return acc.Balance.Decimal.Round(2)
}

func (e *testEnv) createOnlinePayment(t *testing.T, orderID uint, amount decimal.Decimal) *paymentdomain.Payment {
	t.Helper()
	now := time.Now().UTC()
	p := &paymentdomain.Payment{
		OrderID:         orderID,
		ChannelID:       e.onlineChannel.ID,
		ProviderType:    e.onlineChannel.ProviderType,
		ChannelType:     e.onlineChannel.ChannelType,
		InteractionMode: e.onlineChannel.InteractionMode,
		Amount:          money.FromDecimal(amount),
		Currency:        "CNY",
		Status:          constants.PaymentStatusPending,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := e.db.Create(p).Error; err != nil {
		t.Fatalf("create online payment: %v", err)
	}
	return p
}

func TestManualStaticIPRenewalLifecycleAndGuards(t *testing.T) {
	env := setupManualPR3Env(t, strings.TrimSpace(os.Getenv("MANUAL_STATIC_IP_PG_DSN")))
	tplA := env.createTemplate(t, "美国住宅模板A", 35)
	tplB := env.createTemplate(t, "日本住宅模板B", 45)
	now := time.Now().UTC().Truncate(time.Second)

	instMain, err := env.staticIPSvc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:             "us-manual-1.example.com",
		ExitIP:           "198.51.100.11",
		Port:             "1080",
		Username:         "u1",
		Password:         "p1",
		Protocol:         "socks5",
		ExpireAt:         now.Add(12*time.Hour + 10*time.Minute),
		ManualTemplateID: tplA.ID,
		AllowRenew:       true,
		UserID:           env.member.ID,
	})
	if err != nil {
		t.Fatalf("create instMain: %v", err)
	}
	if err := env.db.Model(&staticipdomain.Instance{}).Where("id = ?", instMain.ID).Updates(map[string]any{
		"local_product_id": env.soldOutProduct.ID,
		"local_sku_id":     env.soldOutSKU.ID,
	}).Error; err != nil {
		t.Fatalf("bind soldout sku: %v", err)
	}

	instCutoff, err := env.staticIPSvc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:             "us-cutoff.example.com",
		Port:             "1080",
		Protocol:         "socks5",
		ExpireAt:         now.Add(11 * time.Hour),
		ManualTemplateID: tplA.ID,
		AllowRenew:       true,
		UserID:           env.member.ID,
	})
	if err != nil {
		t.Fatalf("create instCutoff: %v", err)
	}
	if _, err := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      env.member.ID,
		InstanceIDs: []uint{instCutoff.ID},
		RenewPlanID: tplA.Plans[0].ID,
	}); !errors.Is(err, staticipcontract.ErrManualRenewCutoffPassed) {
		t.Fatalf("cutoff instance want ErrManualRenewCutoffPassed, got %v", err)
	}

	instTplB, err := env.staticIPSvc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:             "jp-tplb.example.com",
		Port:             "1080",
		Protocol:         "socks5",
		ExpireAt:         now.Add(72 * time.Hour),
		ManualTemplateID: tplB.ID,
		AllowRenew:       true,
		UserID:           env.member.ID,
	})
	if err != nil {
		t.Fatalf("create instTplB: %v", err)
	}
	if _, err := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      env.member.ID,
		InstanceIDs: []uint{instMain.ID, instTplB.ID},
		RenewPlanID: tplA.Plans[0].ID,
	}); !errors.Is(err, staticipcontract.ErrManualRenewBatchMismatch) {
		t.Fatalf("different template batch want ErrManualRenewBatchMismatch, got %v", err)
	}

	instCustom, err := env.staticIPSvc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:             "custom-plan.example.com",
		Port:             "1080",
		Protocol:         "socks5",
		ExpireAt:         now.Add(72 * time.Hour),
		ManualTemplateID: tplA.ID,
		AllowRenew:       true,
		CustomRenewPlans: []staticipcontract.ManualRenewPlanOptionInput{
			{ID: 1, Name: "定制30天", DurationDays: 30, PriceAmount: decimal.NewFromInt(50), Currency: "CNY"},
		},
		UserID: env.member.ID,
	})
	if err != nil {
		t.Fatalf("create instCustom: %v", err)
	}
	if _, err := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      env.member.ID,
		InstanceIDs: []uint{instMain.ID, instCustom.ID},
		RenewPlanID: tplA.Plans[0].ID,
	}); !errors.Is(err, staticipcontract.ErrManualRenewBatchMismatch) {
		t.Fatalf("custom plan batch want ErrManualRenewBatchMismatch, got %v", err)
	}

	resellerID := uint(88)
	renewRes, err := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:         env.member.ID,
		InstanceIDs:    []uint{instMain.ID},
		RenewPlanID:    tplA.Plans[0].ID,
		ResellerID:     &resellerID,
		ResellerDomain: "shop.partner.example",
	})
	if err != nil {
		t.Fatalf("CreateRenewOrder manual: %v", err)
	}
	renewOrder, err := env.orderStore.GetByID(renewRes.OrderID)
	if err != nil || renewOrder == nil {
		t.Fatalf("fetch renew order: %v", err)
	}
	if renewOrder.ResellerID == nil || *renewOrder.ResellerID != resellerID || renewOrder.ResellerDomain != "shop.partner.example" {
		t.Fatalf("reseller tenant not preserved: id=%v domain=%s", renewOrder.ResellerID, renewOrder.ResellerDomain)
	}
	if renewOrder.MemberLevelID == nil || *renewOrder.MemberLevelID != env.member.MemberLevelID {
		t.Fatalf("member_level_id not preserved: %v", renewOrder.MemberLevelID)
	}
	if renewOrder.ExpiresAt == nil || renewOrder.ExpiresAt.UTC().After(instMain.ExpireAt.UTC().Add(-12*time.Hour).Add(time.Second)) {
		t.Fatalf("order expires_at was not clamped to cutoff: order=%v instExpire=%v", renewOrder.ExpiresAt, instMain.ExpireAt)
	}
	if len(renewOrder.Items) != 1 || renewOrder.Items[0].FulfillmentType != constants.FulfillmentTypeManual {
		t.Fatalf("renew order item want manual fulfillment_type, got %+v", renewOrder.Items)
	}

	payRes, err := env.paymentSvc.CreatePayment(paymentapp.CreatePaymentInput{
		OrderID:    renewOrder.ID,
		UseBalance: true,
	})
	if err != nil || !payRes.OrderPaid {
		t.Fatalf("wallet pay manual renewal: res=%+v err=%v", payRes, err)
	}
	paidOrder, _ := env.orderStore.GetByID(renewOrder.ID)
	if paidOrder.Status != constants.OrderStatusFulfilling {
		t.Fatalf("paid childless manual renewal order want fulfilling, got %s", paidOrder.Status)
	}
	_, handledUpstream, err := env.staticIPSvc.ResolveForOrder(renewOrder.ID)
	if err != nil || handledUpstream {
		t.Fatalf("ResolveForOrder must skip manual renewal, got handled=%v err=%v", handledUpstream, err)
	}
	op, err := env.staticIPSvc.GetManualRenewal(renewRes.OperationID)
	if err != nil || op.Status != constants.StaticIPOperationStatusPaid {
		t.Fatalf("manual renewal op want paid, got op=%+v err=%v", op, err)
	}

	if _, err := env.fulfillSvc.CreateManual(fulfillmentapp.CreateManualInput{
		OrderID: renewOrder.ID,
		AdminID: 1,
		Payload: "generic manual text",
	}); !errors.Is(err, fulfillmentapp.ErrStaticIPManualRenewalBlocked) {
		t.Fatalf("CreateManual on manual renewal want ErrStaticIPManualRenewalBlocked, got %v", err)
	}
	if _, err := env.orderSvc.UpdateOrderStatus(renewOrder.ID, constants.OrderStatusDelivered); !errors.Is(err, orderapp.ErrOrderStatusInvalid) {
		t.Fatalf("UpdateOrderStatus delivered on manual renewal want ErrOrderStatusInvalid, got %v", err)
	}
	if _, err := env.orderSvc.UpdateOrderStatus(renewOrder.ID, constants.OrderStatusCompleted); !errors.Is(err, orderapp.ErrOrderStatusInvalid) {
		t.Fatalf("UpdateOrderStatus completed on manual renewal want ErrOrderStatusInvalid, got %v", err)
	}

	overrideExpire := now.Add(45 * 24 * time.Hour)
	newPass := "rotated-pass-1"
	newPort := "2080"
	confirmed, err := env.staticIPSvc.ConfirmManualRenewal(staticipcontract.ConfirmManualRenewalInput{
		OperationID:  renewRes.OperationID,
		AdminID:      1,
		DeliveryNote: "已人工向供应商续期 45 天",
		Items: []staticipcontract.ConfirmManualRenewalItemInput{
			{
				InstanceID:  instMain.ID,
				NewExpireAt: &overrideExpire,
				Password:    &newPass,
				Port:        &newPort,
			},
		},
	})
	if err != nil {
		t.Fatalf("ConfirmManualRenewal: %v", err)
	}
	if confirmed.Status != constants.StaticIPOperationStatusCompleted {
		t.Fatalf("confirmed op want completed, got %s", confirmed.Status)
	}
	idempotentConfirmed, err := env.staticIPSvc.ConfirmManualRenewal(staticipcontract.ConfirmManualRenewalInput{
		OperationID: renewRes.OperationID,
		AdminID:     1,
	})
	if err != nil || idempotentConfirmed.Status != constants.StaticIPOperationStatusCompleted {
		t.Fatalf("repeat ConfirmManualRenewal want idempotent success, got op=%+v err=%v", idempotentConfirmed, err)
	}
	afterInst, _ := env.staticIPStore.GetByID(instMain.ID)
	if afterInst.PendingOperationID != 0 || afterInst.Password != "rotated-pass-1" || afterInst.Port != "2080" || afterInst.Status != constants.StaticIPStatusActive {
		t.Fatalf("confirmed instance state mismatch: %+v", afterInst)
	}
	if afterInst.ExpireAt == nil || !afterInst.ExpireAt.UTC().Equal(overrideExpire) {
		t.Fatalf("confirmed expire_at mismatch: got %v want %v", afterInst.ExpireAt, overrideExpire)
	}
	deliveredOrder, _ := env.orderStore.GetByID(renewOrder.ID)
	if deliveredOrder.Status != constants.OrderStatusDelivered || deliveredOrder.Fulfillment == nil {
		t.Fatalf("confirmed order want delivered with fulfillment, got status=%s fulfillment=%v", deliveredOrder.Status, deliveredOrder.Fulfillment)
	}
	if deliveredOrder.Fulfillment.Type != constants.FulfillmentTypeManual || deliveredOrder.Fulfillment.LogisticsJSON["schema"] != "static_ip_v1" {
		t.Fatalf("unexpected renewal fulfillment record: %+v", deliveredOrder.Fulfillment)
	}
	itemsRaw, _ := deliveredOrder.Fulfillment.LogisticsJSON["items"].([]any)
	if len(itemsRaw) != 1 {
		t.Fatalf("renewal fulfillment items want len=1, got %v", deliveredOrder.Fulfillment.LogisticsJSON["items"])
	}

	failOrderRes, err := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      env.member.ID,
		InstanceIDs: []uint{instMain.ID},
		RenewPlanID: tplA.Plans[0].ID,
	})
	if err != nil {
		t.Fatalf("create second renew order: %v", err)
	}
	if _, err := env.paymentSvc.CreatePayment(paymentapp.CreatePaymentInput{
		OrderID:    failOrderRes.OrderID,
		UseBalance: true,
	}); err != nil {
		t.Fatalf("pay second renew order: %v", err)
	}
	failedOp, err := env.staticIPSvc.FailManualRenewal(staticipcontract.FailManualRenewalInput{
		OperationID: failOrderRes.OperationID,
		AdminID:     1,
		Reason:      "上游机房下线无法续期",
	})
	if err != nil || failedOp.Status != constants.StaticIPOperationStatusFailed || failedOp.FailureReason != "上游机房下线无法续期" {
		t.Fatalf("FailManualRenewal mismatch: op=%+v err=%v", failedOp, err)
	}
	afterFailInst, _ := env.staticIPStore.GetByID(instMain.ID)
	if afterFailInst.PendingOperationID != 0 {
		t.Fatalf("FailManualRenewal must clear pending_operation_id, got %d", afterFailInst.PendingOperationID)
	}

	directRefundRes, err := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      env.member.ID,
		InstanceIDs: []uint{instMain.ID},
		RenewPlanID: tplA.Plans[0].ID,
	})
	if err != nil {
		t.Fatalf("create direct-refund renew order: %v", err)
	}
	if _, err := env.paymentSvc.CreatePayment(paymentapp.CreatePaymentInput{
		OrderID:    directRefundRes.OrderID,
		UseBalance: true,
	}); err != nil {
		t.Fatalf("pay direct-refund renew order: %v", err)
	}
	if _, _, _, err := env.refundSvc.AdminRefundToWallet(orderrefund.AdminRefundToWalletInput{
		OrderID:               directRefundRes.OrderID,
		Amount:                money.FromDecimal(decimal.NewFromInt(35)),
		Remark:                "财务直接全额退款",
		SkipRefundWindowCheck: true,
	}); err != nil {
		t.Fatalf("direct refund renewal order: %v", err)
	}
	afterDirectRefundInst, _ := env.staticIPStore.GetByID(instMain.ID)
	if afterDirectRefundInst.PendingOperationID != 0 {
		t.Fatalf("direct full refund of renewal order must clear pending_operation_id, got %d", afterDirectRefundInst.PendingOperationID)
	}

	lateOnlineRes, err := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      env.member.ID,
		InstanceIDs: []uint{instMain.ID},
		RenewPlanID: tplA.Plans[0].ID,
	})
	if err != nil {
		t.Fatalf("create late online renew order: %v", err)
	}
	latePayment := env.createOnlinePayment(t, lateOnlineRes.OrderID, decimal.NewFromInt(35))
	if _, err := env.orderSvc.CancelOrder(lateOnlineRes.OrderID, env.member.ID); err != nil {
		t.Fatalf("cancel late online renew order: %v", err)
	}
	if _, err := env.paymentSvc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID:   latePayment.ID,
		ChannelID:   latePayment.ChannelID,
		OrderNo:     lateOnlineRes.OrderNo,
		ProviderRef: "GW-LATE-1",
		Status:      constants.PaymentStatusSuccess,
		Amount:      money.FromDecimal(decimal.NewFromInt(35)),
		Currency:    "CNY",
	}); err != nil {
		t.Fatalf("late pure-online callback: %v", err)
	}
	lateOp, _ := env.staticIPSvc.GetManualRenewal(lateOnlineRes.OperationID)
	lateOrder, _ := env.orderStore.GetByID(lateOnlineRes.OrderID)
	if lateOrder.Status != constants.OrderStatusFulfilling || lateOp.Status != constants.StaticIPOperationStatusPaid || !lateOp.OutOfWindow {
		t.Fatalf("late pure-online recovery mismatch: order=%s op=%+v", lateOrder.Status, lateOp)
	}
	if _, err := env.staticIPSvc.FailManualRenewal(staticipcontract.FailManualRenewalInput{
		OperationID: lateOnlineRes.OperationID,
		AdminID:     1,
		Reason:      "cleanup late recovery",
	}); err != nil {
		t.Fatalf("cleanup late recovery: %v", err)
	}

	conflictResA, err := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      env.member.ID,
		InstanceIDs: []uint{instMain.ID},
		RenewPlanID: tplA.Plans[0].ID,
	})
	if err != nil {
		t.Fatalf("create conflict order A: %v", err)
	}
	conflictPayA := env.createOnlinePayment(t, conflictResA.OrderID, decimal.NewFromInt(35))
	if _, err := env.orderSvc.CancelOrder(conflictResA.OrderID, env.member.ID); err != nil {
		t.Fatalf("cancel conflict order A: %v", err)
	}
	conflictResB, err := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      env.member.ID,
		InstanceIDs: []uint{instMain.ID},
		RenewPlanID: tplA.Plans[0].ID,
	})
	if err != nil {
		t.Fatalf("create conflict order B: %v", err)
	}
	balBeforeConflict := env.walletBalance(t, env.member.ID)
	if _, err := env.paymentSvc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID:   conflictPayA.ID,
		ChannelID:   conflictPayA.ChannelID,
		OrderNo:     conflictResA.OrderNo,
		ProviderRef: "GW-CONFLICT-A",
		Status:      constants.PaymentStatusSuccess,
		Amount:      money.FromDecimal(decimal.NewFromInt(35)),
		Currency:    "CNY",
	}); err != nil {
		t.Fatalf("conflict late callback A: %v", err)
	}
	balAfterConflict := env.walletBalance(t, env.member.ID)
	if !balAfterConflict.Sub(balBeforeConflict).Equal(decimal.NewFromInt(35)) {
		t.Fatalf("conflict auto refund wallet delta want 35, got %s", balAfterConflict.Sub(balBeforeConflict))
	}
	instDuringConflict, _ := env.staticIPStore.GetByID(instMain.ID)
	if instDuringConflict.PendingOperationID != conflictResB.OperationID {
		t.Fatalf("conflict must preserve new op lock %d, got %d", conflictResB.OperationID, instDuringConflict.PendingOperationID)
	}
	if _, err := env.orderSvc.CancelOrder(conflictResB.OrderID, env.member.ID); err != nil {
		t.Fatalf("cancel conflict order B: %v", err)
	}

	hybridRes, err := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      env.member.ID,
		InstanceIDs: []uint{instMain.ID},
		RenewPlanID: tplA.Plans[0].ID,
	})
	if err != nil {
		t.Fatalf("create hybrid renew order: %v", err)
	}
	hybridOnlinePay := env.createOnlinePayment(t, hybridRes.OrderID, decimal.NewFromInt(20))
	if _, err := env.orderSvc.CancelOrder(hybridRes.OrderID, env.member.ID); err != nil {
		t.Fatalf("cancel hybrid renew order: %v", err)
	}
	balBeforeHybrid := env.walletBalance(t, env.member.ID)
	if _, err := env.paymentSvc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID:   hybridOnlinePay.ID,
		ChannelID:   hybridOnlinePay.ChannelID,
		OrderNo:     hybridRes.OrderNo,
		ProviderRef: "GW-HYBRID-LATE",
		Status:      constants.PaymentStatusSuccess,
		Amount:      money.FromDecimal(decimal.NewFromInt(20)),
		Currency:    "CNY",
	}); err != nil {
		t.Fatalf("late hybrid callback: %v", err)
	}
	balAfterHybrid := env.walletBalance(t, env.member.ID)
	if !balAfterHybrid.Sub(balBeforeHybrid).Equal(decimal.NewFromInt(20)) {
		t.Fatalf("late hybrid refund must credit only online difference 20, got %s", balAfterHybrid.Sub(balBeforeHybrid))
	}
	hybridOrderAfter, _ := env.orderStore.GetByID(hybridRes.OrderID)
	if hybridOrderAfter.Status != constants.OrderStatusCanceled {
		t.Fatalf("late hybrid order must remain canceled, got %s", hybridOrderAfter.Status)
	}

	poolInst, err := env.staticIPSvc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:             "pool-deliver.example.com",
		ExitIP:           "198.51.100.77",
		Port:             "1080",
		Username:         "pooluser",
		Password:         "poolpass",
		Protocol:         "socks5",
		ExpireAt:         now.Add(30 * 24 * time.Hour),
		ManualTemplateID: tplA.ID,
		AllowRenew:       true,
	})
	if err != nil {
		t.Fatalf("create pool instance: %v", err)
	}
	paidAt := now
	guestOrder := &orderdomain.Order{
		OrderNo:        fmt.Sprintf("DJ-GUEST-%d", time.Now().UnixNano()),
		GuestEmail:     "guest@example.com",
		Status:         constants.OrderStatusPaid,
		Currency:       "CNY",
		OriginalAmount: money.FromDecimal(decimal.NewFromInt(30)),
		TotalAmount:    money.FromDecimal(decimal.NewFromInt(30)),
		PaidAt:         &paidAt,
		Items: []orderdomain.OrderItem{
			{ProductID: env.soldOutProduct.ID, SKUID: env.soldOutSKU.ID, Quantity: 1, FulfillmentType: constants.FulfillmentTypeManual, TitleJSON: jsonmap.JSON{"zh-CN": "静态IP"}},
		},
	}
	if err := env.db.Create(guestOrder).Error; err != nil {
		t.Fatalf("create guest order: %v", err)
	}
	if _, err := env.manualFulfill.Execute(manualfulfillapp.FulfillOrderFromPoolInput{
		OrderID:     guestOrder.ID,
		AdminID:     1,
		InstanceIDs: []uint{poolInst.ID},
	}); !errors.Is(err, staticipcontract.ErrManualOrderNotMember) {
		t.Fatalf("guest order pool fulfill want ErrManualOrderNotMember, got %v", err)
	}

	memberOrder := &orderdomain.Order{
		OrderNo:        fmt.Sprintf("DJ-POOL-%d", time.Now().UnixNano()),
		UserID:         env.member.ID,
		Status:         constants.OrderStatusPaid,
		Currency:       "CNY",
		OriginalAmount: money.FromDecimal(decimal.NewFromInt(30)),
		TotalAmount:    money.FromDecimal(decimal.NewFromInt(30)),
		PaidAt:         &paidAt,
		Items: []orderdomain.OrderItem{
			{ProductID: env.soldOutProduct.ID, SKUID: env.soldOutSKU.ID, Quantity: 1, FulfillmentType: constants.FulfillmentTypeManual, TitleJSON: jsonmap.JSON{"zh-CN": "静态IP"}},
		},
	}
	if err := env.db.Create(memberOrder).Error; err != nil {
		t.Fatalf("create member order: %v", err)
	}
	poolRes, err := env.manualFulfill.Execute(manualfulfillapp.FulfillOrderFromPoolInput{
		OrderID:     memberOrder.ID,
		AdminID:     1,
		InstanceIDs: []uint{poolInst.ID},
		Note:        "池分配发货",
	})
	if err != nil {
		t.Fatalf("pool fulfill member order: %v", err)
	}
	if poolRes.Fulfillment == nil || poolRes.Fulfillment.LogisticsJSON["schema"] != "static_ip_v1" {
		t.Fatalf("pool fulfillment payload mismatch: %+v", poolRes.Fulfillment)
	}
	reloadedMemberOrder, _ := env.orderStore.GetByID(memberOrder.ID)
	if reloadedMemberOrder == nil || reloadedMemberOrder.Status != constants.OrderStatusDelivered || reloadedMemberOrder.Fulfillment == nil {
		t.Fatalf("reloaded pool order mismatch: %+v", reloadedMemberOrder)
	}
	poolItems, _ := reloadedMemberOrder.Fulfillment.LogisticsJSON["items"].([]any)
	if len(poolItems) != 1 {
		t.Fatalf("pool fulfillment items want 1, got %v", reloadedMemberOrder.Fulfillment.LogisticsJSON["items"])
	}

	pendingRenewOnPool, err := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      env.member.ID,
		InstanceIDs: []uint{poolInst.ID},
		RenewPlanID: tplA.Plans[0].ID,
	})
	if err != nil {
		t.Fatalf("create pending renew on pool inst: %v", err)
	}
	if _, _, _, err := env.refundSvc.AdminRefundToWallet(orderrefund.AdminRefundToWalletInput{
		OrderID:               memberOrder.ID,
		Amount:                money.FromDecimal(decimal.NewFromInt(30)),
		Remark:                "should be blocked",
		SkipRefundWindowCheck: true,
	}); !errors.Is(err, orderrefund.ErrStaticIPOperationPending) {
		t.Fatalf("initial order full refund with pending renewal want ErrStaticIPOperationPending, got %v", err)
	}
	if _, err := env.orderSvc.CancelOrder(pendingRenewOnPool.OrderID, env.member.ID); err != nil {
		t.Fatalf("cancel pending renew on pool inst: %v", err)
	}
	if _, _, _, err := env.refundSvc.AdminRefundToWallet(orderrefund.AdminRefundToWalletInput{
		OrderID:               memberOrder.ID,
		Amount:                money.FromDecimal(decimal.NewFromInt(30)),
		Remark:                "全额退款回收至库存池",
		SkipRefundWindowCheck: true,
	}); err != nil {
		t.Fatalf("initial order full refund after clearing renewal: %v", err)
	}
	reclaimedPoolInst, _ := env.staticIPStore.GetByID(poolInst.ID)
	if reclaimedPoolInst.Status != constants.StaticIPStatusInStock || reclaimedPoolInst.UserID != 0 {
		t.Fatalf("refunded initial pool instance want in_stock/user=0, got status=%s user=%d", reclaimedPoolInst.Status, reclaimedPoolInst.UserID)
	}
}

func TestConcurrentManualRenewOrderSingleWinner(t *testing.T) {
	pgDSN := strings.TrimSpace(os.Getenv("MANUAL_STATIC_IP_PG_DSN"))
	env := setupManualPR3Env(t, pgDSN)
	tpl := env.createTemplate(t, "并发续费模板", 30)
	inst, err := env.staticIPSvc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:             "concurrent-ip.example.com",
		Port:             "1080",
		Protocol:         "socks5",
		ExpireAt:         time.Now().UTC().Add(15 * 24 * time.Hour),
		ManualTemplateID: tpl.ID,
		AllowRenew:       true,
		UserID:           env.member.ID,
	})
	if err != nil {
		t.Fatalf("create concurrent instance: %v", err)
	}

	const workers = 20
	start := make(chan struct{})
	var (
		wg       sync.WaitGroup
		winners  atomic.Int64
		pending  atomic.Int64
		otherErr atomic.Int64
		errMu    sync.Mutex
		errList  []string
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, callErr := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
				UserID:      env.member.ID,
				InstanceIDs: []uint{inst.ID},
				RenewPlanID: tpl.Plans[0].ID,
			})
			switch {
			case callErr == nil:
				winners.Add(1)
			case errors.Is(callErr, staticipcontract.ErrInstanceOperationPending):
				pending.Add(1)
			default:
				otherErr.Add(1)
				errMu.Lock()
				errList = append(errList, callErr.Error())
				errMu.Unlock()
			}
		}()
	}
	close(start)
	wg.Wait()

	if winners.Load() != 1 || pending.Load() != workers-1 || otherErr.Load() != 0 {
		t.Fatalf("20-way contention want winners=1 pending=%d other=0; got winners=%d pending=%d other=%d errs=%v",
			workers-1, winners.Load(), pending.Load(), otherErr.Load(), errList)
	}
	t.Logf("20-way concurrency passed (postgres=%v): winners=%d pending=%d", pgDSN != "", winners.Load(), pending.Load())
}

func TestManualRenewOrderLatencyPG(t *testing.T) {
	pgDSN := strings.TrimSpace(os.Getenv("MANUAL_STATIC_IP_PG_DSN"))
	if pgDSN == "" {
		t.Skip("set MANUAL_STATIC_IP_PG_DSN to run PostgreSQL latency measurement")
	}
	env := setupManualPR3Env(t, pgDSN)
	tpl := env.createTemplate(t, "基准续费模板", 30)
	now := time.Now().UTC()

	const (
		warmupRuns  = 5
		measureRuns = 20
	)
	instanceIDs := make([]uint, 0, warmupRuns+measureRuns)
	for i := 0; i < warmupRuns+measureRuns; i++ {
		inst, err := env.staticIPSvc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
			Host:             fmt.Sprintf("bench-manual-%d.example.com", i),
			Port:             "1080",
			Protocol:         "socks5",
			ExpireAt:         now.Add(15 * 24 * time.Hour),
			ManualTemplateID: tpl.ID,
			AllowRenew:       true,
			UserID:           env.member.ID,
		})
		if err != nil {
			t.Fatalf("seed bench instance %d: %v", i, err)
		}
		instanceIDs = append(instanceIDs, inst.ID)
	}

	durations := make([]time.Duration, 0, measureRuns)
	for i, instID := range instanceIDs {
		t0 := time.Now()
		_, err := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
			UserID:      env.member.ID,
			InstanceIDs: []uint{instID},
			RenewPlanID: tpl.Plans[0].ID,
		})
		elapsed := time.Since(t0)
		if err != nil {
			t.Fatalf("CreateRenewOrder bench run %d: %v", i, err)
		}
		if i >= warmupRuns {
			durations = append(durations, elapsed)
		}
	}
	slices.Sort(durations)
	p50 := durations[len(durations)/2]
	p95Idx := (len(durations)*95 + 99) / 100
	if p95Idx >= len(durations) {
		p95Idx = len(durations) - 1
	}
	p95 := durations[p95Idx]
	t.Logf("PG CreateRenewOrder manual (n=%d, warmup=%d): min=%v p50=%v p95=%v max=%v",
		len(durations), warmupRuns, durations[0], p50, p95, durations[len(durations)-1])
}

func TestMidInterrogateRegressions(t *testing.T) {
	env := setupManualPR3Env(t, strings.TrimSpace(os.Getenv("MANUAL_STATIC_IP_PG_DSN")))
	tpl := env.createTemplate(t, "对抗回归模板", 35)
	now := time.Now().UTC().Truncate(time.Second)

	active := true
	if _, err := env.staticIPSvc.CreateManualTemplate(staticipcontract.SaveManualTemplateInput{
		Name:     "零元四舍五入模板",
		Currency: "CNY",
		IsActive: &active,
		Plans: []staticipcontract.ManualTemplatePlanInput{
			{Name: "非法低价", DurationDays: 30, PriceAmount: decimal.RequireFromString("0.004")},
		},
	}); !errors.Is(err, staticipcontract.ErrInvalidRenewPlan) {
		t.Fatalf("sub-cent price want ErrInvalidRenewPlan, got %v", err)
	}
	if _, err := env.staticIPSvc.UpdateManualTemplate(tpl.ID, staticipcontract.SaveManualTemplateInput{
		Name:     tpl.Name,
		Currency: "CNY",
		IsActive: &active,
		Plans: []staticipcontract.ManualTemplatePlanInput{
			{ID: tpl.Plans[0].ID, Name: "A", DurationDays: 30, PriceAmount: decimal.NewFromInt(30)},
			{ID: tpl.Plans[0].ID, Name: "B", DurationDays: 60, PriceAmount: decimal.NewFromInt(60)},
		},
	}); !errors.Is(err, staticipcontract.ErrInvalidRenewPlan) {
		t.Fatalf("duplicate plan ID want ErrInvalidRenewPlan, got %v", err)
	}

	if _, err := env.staticIPSvc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:     "port-norm.example.com",
		Port:     "08080",
		Protocol: "socks5",
		ExpireAt: now.Add(20 * 24 * time.Hour),
	}); !errors.Is(err, staticipcontract.ErrInvalidInput) {
		t.Fatalf("leading zero port want ErrInvalidInput, got %v", err)
	}
	if _, err := env.staticIPSvc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:     "port-plus.example.com",
		Port:     "+8080",
		Protocol: "socks5",
		ExpireAt: now.Add(20 * 24 * time.Hour),
	}); !errors.Is(err, staticipcontract.ErrInvalidInput) {
		t.Fatalf("signed port want ErrInvalidInput, got %v", err)
	}

	userB := &userdomain.User{
		Email:        fmt.Sprintf("user-b-%d@example.com", time.Now().UnixNano()),
		PasswordHash: "hash",
		DisplayName:  "User B",
		Status:       constants.UserStatusActive,
	}
	if err := env.db.Create(userB).Error; err != nil {
		t.Fatalf("create userB: %v", err)
	}
	inst, err := env.staticIPSvc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:             "hijack-guard.example.com",
		Port:             "1080",
		Username:         "u-a",
		Password:         "pass-a",
		Protocol:         "socks5",
		ExpireAt:         now.Add(20 * 24 * time.Hour),
		ManualTemplateID: tpl.ID,
		AllowRenew:       true,
		UserID:           env.member.ID,
	})
	if err != nil {
		t.Fatalf("create hijack inst: %v", err)
	}
	staleRenew, err := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      env.member.ID,
		InstanceIDs: []uint{inst.ID},
		RenewPlanID: tpl.Plans[0].ID,
	})
	if err != nil {
		t.Fatalf("create stale renew: %v", err)
	}
	stalePay := env.createOnlinePayment(t, staleRenew.OrderID, decimal.NewFromInt(35))
	if _, err := env.orderSvc.CancelOrder(staleRenew.OrderID, env.member.ID); err != nil {
		t.Fatalf("cancel stale renew: %v", err)
	}
	if _, err := env.staticIPSvc.ReclaimManualInstance(inst.ID); err != nil {
		t.Fatalf("reclaim inst: %v", err)
	}
	if _, err := env.staticIPSvc.AssignManualInstances(staticipcontract.AssignManualInstancesInput{
		InstanceIDs: []uint{inst.ID},
		UserID:      userB.ID,
	}); err != nil {
		t.Fatalf("assign inst to userB: %v", err)
	}
	if _, err := env.paymentSvc.HandleCallback(paymentapp.PaymentCallbackInput{
		PaymentID:   stalePay.ID,
		ChannelID:   stalePay.ChannelID,
		OrderNo:     staleRenew.OrderNo,
		ProviderRef: "GW-STALE-HIJACK",
		Status:      constants.PaymentStatusSuccess,
		Amount:      money.FromDecimal(decimal.NewFromInt(35)),
		Currency:    "CNY",
	}); err != nil {
		t.Fatalf("stale callback: %v", err)
	}
	instAfterHijack, _ := env.staticIPStore.GetByID(inst.ID)
	if instAfterHijack.UserID != userB.ID || instAfterHijack.PendingOperationID != 0 {
		t.Fatalf("reassigned instance must not be hijacked: user=%d pending=%d", instAfterHijack.UserID, instAfterHijack.PendingOperationID)
	}

	inst2, err := env.staticIPSvc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:             "failed-guards.example.com",
		Port:             "1080",
		Protocol:         "socks5",
		ExpireAt:         now.Add(20 * 24 * time.Hour),
		ManualTemplateID: tpl.ID,
		AllowRenew:       true,
		UserID:           env.member.ID,
	})
	if err != nil {
		t.Fatalf("create inst2: %v", err)
	}
	poolSpare, err := env.staticIPSvc.CreateManualInstance(staticipcontract.CreateManualInstanceInput{
		Host:             "pool-spare.example.com",
		Port:             "1080",
		Protocol:         "socks5",
		ExpireAt:         now.Add(20 * 24 * time.Hour),
		ManualTemplateID: tpl.ID,
		AllowRenew:       true,
	})
	if err != nil {
		t.Fatalf("create poolSpare: %v", err)
	}
	renewFail, err := env.staticIPSvc.CreateRenewOrder(context.Background(), staticipcontract.CreateRenewOrderInput{
		UserID:      env.member.ID,
		InstanceIDs: []uint{inst2.ID},
		RenewPlanID: tpl.Plans[0].ID,
	})
	if err != nil {
		t.Fatalf("create renewFail: %v", err)
	}
	if _, err := env.paymentSvc.CreatePayment(paymentapp.CreatePaymentInput{
		OrderID:    renewFail.OrderID,
		UseBalance: true,
	}); err != nil {
		t.Fatalf("pay renewFail: %v", err)
	}
	badPort := "not-a-port"
	if _, err := env.staticIPSvc.ConfirmManualRenewal(staticipcontract.ConfirmManualRenewalInput{
		OperationID: renewFail.OperationID,
		AdminID:     1,
		Items:       []staticipcontract.ConfirmManualRenewalItemInput{{InstanceID: 999999}},
	}); !errors.Is(err, staticipcontract.ErrInvalidInput) {
		t.Fatalf("unknown instance ID on confirm want ErrInvalidInput, got %v", err)
	}
	if _, err := env.staticIPSvc.ConfirmManualRenewal(staticipcontract.ConfirmManualRenewalInput{
		OperationID: renewFail.OperationID,
		AdminID:     1,
		Items:       []staticipcontract.ConfirmManualRenewalItemInput{{InstanceID: inst2.ID, Port: &badPort}},
	}); !errors.Is(err, staticipcontract.ErrInvalidInput) {
		t.Fatalf("invalid port on confirm want ErrInvalidInput, got %v", err)
	}
	if _, err := env.staticIPSvc.FailManualRenewal(staticipcontract.FailManualRenewalInput{
		OperationID: renewFail.OperationID,
		AdminID:     1,
		Reason:      "upstream offline",
	}); err != nil {
		t.Fatalf("fail renewFail: %v", err)
	}
	if _, err := env.fulfillSvc.CreateManual(fulfillmentapp.CreateManualInput{
		OrderID: renewFail.OrderID,
		AdminID: 1,
		Payload: "bypass",
	}); !errors.Is(err, fulfillmentapp.ErrStaticIPManualRenewalBlocked) {
		t.Fatalf("CreateManual on failed renewal want ErrStaticIPManualRenewalBlocked, got %v", err)
	}
	if _, err := env.orderSvc.UpdateOrderStatus(renewFail.OrderID, constants.OrderStatusDelivered); !errors.Is(err, orderapp.ErrOrderStatusInvalid) {
		t.Fatalf("UpdateOrderStatus on failed renewal want ErrOrderStatusInvalid, got %v", err)
	}
	if _, err := env.manualFulfill.Execute(manualfulfillapp.FulfillOrderFromPoolInput{
		OrderID:     renewFail.OrderID,
		AdminID:     1,
		InstanceIDs: []uint{poolSpare.ID},
	}); !errors.Is(err, staticipcontract.ErrManualFulfillmentBlocked) {
		t.Fatalf("FulfillOrderFromPool on failed renewal want ErrManualFulfillmentBlocked, got %v", err)
	}

	paidAt := now
	mixedOrder := &orderdomain.Order{
		OrderNo:        fmt.Sprintf("DJ-MIXED-%d", time.Now().UnixNano()),
		UserID:         env.member.ID,
		Status:         constants.OrderStatusPaid,
		Currency:       "CNY",
		OriginalAmount: money.FromDecimal(decimal.NewFromInt(50)),
		TotalAmount:    money.FromDecimal(decimal.NewFromInt(50)),
		PaidAt:         &paidAt,
		Items: []orderdomain.OrderItem{
			{ProductID: env.soldOutProduct.ID, SKUID: env.soldOutSKU.ID, Quantity: 1, FulfillmentType: constants.FulfillmentTypeManual, TitleJSON: jsonmap.JSON{"zh-CN": "人工"}},
			{ProductID: env.soldOutProduct.ID, SKUID: env.soldOutSKU.ID, Quantity: 1, FulfillmentType: constants.FulfillmentTypeAuto, TitleJSON: jsonmap.JSON{"zh-CN": "自动"}},
		},
	}
	if err := env.db.Create(mixedOrder).Error; err != nil {
		t.Fatalf("create mixed order: %v", err)
	}
	if _, err := env.manualFulfill.Execute(manualfulfillapp.FulfillOrderFromPoolInput{
		OrderID:     mixedOrder.ID,
		AdminID:     1,
		InstanceIDs: []uint{poolSpare.ID},
	}); !errors.Is(err, staticipcontract.ErrInvalidInput) {
		t.Fatalf("mixed auto+manual order pool fulfill want ErrInvalidInput, got %v", err)
	}
}
