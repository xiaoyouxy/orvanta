package procurement_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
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
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	siteconnectiongormstore "github.com/dujiao-next/internal/modules/siteconnection/infrastructure/gormstore"
	staticipapp "github.com/dujiao-next/internal/modules/staticip/application"
	staticipdomain "github.com/dujiao-next/internal/modules/staticip/domain"
	staticipgormstore "github.com/dujiao-next/internal/modules/staticip/infrastructure/gormstore"
	staticiporderreader "github.com/dujiao-next/internal/modules/staticip/infrastructure/orderreader"
	staticipprovider "github.com/dujiao-next/internal/modules/staticip/infrastructure/providergateway"
	staticipsupplycontract "github.com/dujiao-next/internal/modules/staticipsupply/contract"
	staticipsupplydomain "github.com/dujiao-next/internal/modules/staticipsupply/domain"
	staticipsupplygormstore "github.com/dujiao-next/internal/modules/staticipsupply/infrastructure/gormstore"
	walletapp "github.com/dujiao-next/internal/modules/wallet/application"
	walletdomain "github.com/dujiao-next/internal/modules/wallet/domain"
	walletgormstore "github.com/dujiao-next/internal/modules/wallet/infrastructure/gormstore"
	"github.com/dujiao-next/internal/platform/database/gormdb"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// ── CreateForOrder tests ──

func TestCreateForOrder_SkipsNonUpstreamItems(t *testing.T) {
	db := setupProcurementTestDB(t)

	order := createProcTestOrder(t, db, "PROC-SKIP-001", constants.OrderStatusPaid, constants.FulfillmentTypeAuto)

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	svc := newTestProcurementService(db, connSvc)

	if err := svc.CreateForOrder(order.ID); err != nil {
		t.Fatalf("CreateForOrder: %v", err)
	}

	// 验证没有创建采购单
	var count int64
	db.Model(&ProcurementOrder{}).Count(&count)
	if count != 0 {
		t.Errorf("expected no procurement orders for auto fulfillment, got %d", count)
	}
}

func TestCreateForOrder_IdempotentSkipsDuplicate(t *testing.T) {
	db := setupProcurementTestDB(t)

	order := createProcTestOrder(t, db, "PROC-DUP-001", constants.OrderStatusPaid, constants.FulfillmentTypeUpstream)
	pm := &mappingdomain.Mapping{ConnectionID: 1, LocalProductID: 1, UpstreamProductID: 101, IsActive: true}
	db.Create(pm)

	connSvc := newTestSiteConnectionService(db, "test-key", t.TempDir())
	svc := newTestProcurementService(db, connSvc)

	// 第一次创建成功
	if err := svc.CreateForOrder(order.ID); err != nil {
		t.Fatalf("first CreateForOrder: %v", err)
	}

	// 第二次应该返回 ErrExists
	err := svc.CreateForOrder(order.ID)
	if err != ErrExists {
		t.Errorf("expected ErrExists on duplicate, got: %v", err)
	}
}

type spyProductMappingReader struct {
	inner     procurementcontract.ProductMappingReader
	findCalls int
}

func (s *spyProductMappingReader) FindConnectionID(productID uint) (uint, bool, error) {
	s.findCalls++
	return s.inner.FindConnectionID(productID)
}

type spySKUMappingReader struct {
	inner     procurementcontract.SKUMappingReader
	findCalls int
}

func (s *spySKUMappingReader) FindUpstreamSKUID(skuID uint) (uint, bool, error) {
	s.findCalls++
	return s.inner.FindUpstreamSKUID(skuID)
}

func (s *spySKUMappingReader) FindUpstreamSKU(skuID uint) (procurementcontract.UpstreamSKURef, bool, error) {
	s.findCalls++
	return s.inner.FindUpstreamSKU(skuID)
}

type spyEnqueuer struct {
	submitIDs []uint
	pollIDs   []uint
}

func (s *spyEnqueuer) EnqueueSubmit(procurementOrderID uint, _ time.Duration) error {
	s.submitIDs = append(s.submitIDs, procurementOrderID)
	return nil
}

func (s *spyEnqueuer) EnqueuePoll(procurementOrderID uint, _ time.Duration) error {
	s.pollIDs = append(s.pollIDs, procurementOrderID)
	return nil
}

type spyAutoRefundPort struct {
	refunder *orderwiring.AutoRefunder
	inputs   []procurementcontract.AutoRefundInput
}

func (s *spyAutoRefundPort) RefundProcurementFailure(input procurementcontract.AutoRefundInput) error {
	s.inputs = append(s.inputs, input)
	_, err := s.refunder.RefundProcurementFailure(orderwiring.AutoRefundInput{
		OrderID:     input.OrderID,
		FailedCount: input.FailedCount,
		TotalCount:  input.TotalCount,
		Reference:   input.Reference,
		Remark:      input.Remark,
	})
	return err
}

type testSupplyRouteAdapter struct {
	supply staticipsupplycontract.PurchaseRouteResolver
}

func (a testSupplyRouteAdapter) ResolvePurchaseRoute(localSKUID uint, excludeConnectionIDs []uint) (*procurementcontract.PurchaseRouteSpec, bool, error) {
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

func (a testSupplyRouteAdapter) RecordRouteFailure(routeID uint, failureCode string) error {
	return a.supply.RecordRouteFailure(routeID, failureCode)
}

type stubSupplyCurrencyProvider struct {
	currency string
}

func (s stubSupplyCurrencyProvider) GetSiteCurrency(defaultValue string) (string, error) {
	if s.currency != "" {
		return s.currency, nil
	}
	return defaultValue, nil
}

func TestProcurementPurchaseViaRouteAndNoHealthyRouteFallbackBlocked(t *testing.T) {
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
		t.Fatalf("automigrate extra tables: %v", err)
	}

	var buyReq map[string]any
	mockIPDeep := newMockIPDeepProcurementServer(t, "k-pr05", "s-pr05", func(path string, bizPlain string) (bool, string, string, any) {
		if path == "/openApi/V2/PayOrder/MoneyBuyStaticIp" {
			_ = json.Unmarshal([]byte(bizPlain), &buyReq)
			return true, "0", "Success", map[string]any{
				"OrderNo":     "IPD-ROUTE-001",
				"ReqOrderNo":  buyReq["ReqOrderNo"],
				"OrderStatus": 0,
			}
		}
		return false, "60001", "not found", nil
	})
	defer mockIPDeep.Close()

	connRepo := siteconnectiongormstore.New(db)
	connSvc := siteconnectionapp.NewService(connRepo, "test-key", t.TempDir())
	trueVal := true
	conn, err := connSvc.Create(siteconnectionapp.CreateInput{
		Name:               "ipdeep-route-primary",
		BaseURL:            mockIPDeep.URL,
		ApiKey:             "k-pr05",
		ApiSecret:          "s-pr05",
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
		CurrencyProvider: stubSupplyCurrencyProvider{currency: "CNY"},
		Connections:      connSvc,
		ConnectionRepo:   connRepo,
	})
	if err != nil {
		t.Fatalf("init staticipsupply: %v", err)
	}

	line, err := supplySvc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
		Code:          "res_route_b1",
		ProxyCategory: "residential",
		Name:          jsonmap.JSON{"zh-CN": "静态住宅专线", "zh-TW": "靜態住宅專線", "en-US": "Residential Route"},
		Status:        staticipsupplydomain.ProductLineStatusActive,
	})
	if err != nil {
		t.Fatalf("create product line: %v", err)
	}

	const renewSpecKey = "res_route_b1:US:LAX:10m"
	routedSKU := &productdomain.ProductSKU{
		ProductID:        line.LocalProductID,
		SKUCode:          "US-LAX-10M-30D",
		SpecValuesJSON:   jsonmap.JSON{"country_code": "US", "city_code": "LAX", "bandwidth_mbps": 10, "duration_days": 30, "renew_spec_key": renewSpecKey},
		PriceAmount:      money.FromDecimal(decimal.RequireFromString("88.00")),
		CostPriceAmount:  money.FromDecimal(decimal.RequireFromString("56.00")),
		ManualStockTotal: constants.ManualStockUnlimited,
		IsActive:         true,
	}
	if err := db.Create(routedSKU).Error; err != nil {
		t.Fatalf("create routed sku: %v", err)
	}

	upPrice := decimal.RequireFromString("8.00")
	route, err := supplySvc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       routedSKU.ID,
		ConnectionID:     conn.ID,
		ProviderOfferKey: "ipdeep:NA:US:LAX:30:1:10",
		RenewSpecKey:     renewSpecKey,
		ProviderSpec: jsonmap.JSON{
			"proxy_type":    "static_residential",
			"area_code":     "NA",
			"country_code":  "US",
			"city_code":     "LAX",
			"setmeal_id":    "30",
			"duration_days": 30,
			"native_type":   1,
			"mbps":          10,
			"protocol":      "socks5",
		},
		UpstreamPrice:    &upPrice,
		UpstreamCurrency: "USD",
		RouteStatus:      staticipsupplydomain.RouteStatusActive,
	})
	if err != nil {
		t.Fatalf("upsert active route: %v", err)
	}

	// Insert a trap product_mappings row for the same local product so any unintended
	// fallback to FindConnectionID would both increment the spy and point to a bogus connection.
	if err := db.Create(&mappingdomain.Mapping{
		ConnectionID:      9999,
		LocalProductID:    line.LocalProductID,
		UpstreamProductID: 9999,
		IsActive:          true,
	}).Error; err != nil {
		t.Fatalf("create trap mapping: %v", err)
	}

	buyer := &userdomain.User{
		Email:        "pr05-buyer@example.com",
		PasswordHash: "hash",
		Status:       constants.UserStatusActive,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}
	if err := db.Create(buyer).Error; err != nil {
		t.Fatalf("create buyer user: %v", err)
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
	mappingSpy := &spyProductMappingReader{
		inner: procurementmapping.NewProducts(mappinggormstore.NewMappingStore(db)),
	}
	skuMapSpy := &spySKUMappingReader{
		inner: procurementmapping.NewSKUs(mappinggormstore.NewSKUMappingStore(db)),
	}
	enqueueSpy := &spyEnqueuer{}

	svc := procurementapp.NewService(procurementapp.Options{
		Repository:            procurementgormstore.New(db),
		Orders:                procurementorder.New(orderStore),
		ProductMappings:       mappingSpy,
		SKUMappings:           skuMapSpy,
		Connections:           procurementupstream.New(connSvc),
		Queue:                 enqueueSpy,
		OrderLifecycle:        procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
		PurchaseRouteResolver: testSupplyRouteAdapter{supply: supplySvc},
		OrderRefund:           refundSpy,
	})

	createMemberOrder := func(orderNo string, productID, skuID uint, amount string) *orderdomain.Order {
		t.Helper()
		dec := decimal.RequireFromString(amount)
		now := time.Now()
		order := &orderdomain.Order{
			OrderNo:        orderNo,
			UserID:         buyer.ID,
			Status:         constants.OrderStatusPaid,
			Currency:       "CNY",
			OriginalAmount: money.FromDecimal(dec),
			TotalAmount:    money.FromDecimal(dec),
			PaidAt:         &now,
		}
		if err := db.Create(order).Error; err != nil {
			t.Fatalf("create order %s: %v", orderNo, err)
		}
		item := &orderdomain.OrderItem{
			OrderID:         order.ID,
			ProductID:       productID,
			SKUID:           skuID,
			Quantity:        1,
			FulfillmentType: constants.FulfillmentTypeUpstream,
			TitleJSON:       jsonmap.JSON{"zh-CN": "Static IP"},
			UnitPrice:       money.FromDecimal(dec),
			TotalPrice:      money.FromDecimal(dec),
		}
		if err := db.Create(item).Error; err != nil {
			t.Fatalf("create order item %s: %v", orderNo, err)
		}
		return order
	}

	order1 := createMemberOrder("DJ-PR05-ROUTE-OK-1", line.LocalProductID, routedSKU.ID, "88.00")
	if err := svc.CreateForOrder(order1.ID); err != nil {
		t.Fatalf("CreateForOrder healthy route: %v", err)
	}
	if mappingSpy.findCalls != 0 {
		t.Fatalf("expected FindConnectionID not called for routed SKU, got %d", mappingSpy.findCalls)
	}
	var proc1 ProcurementOrder
	if err := db.Where("local_order_id = ?", order1.ID).First(&proc1).Error; err != nil {
		t.Fatalf("load proc1: %v", err)
	}
	if proc1.Status != constants.ProcurementStatusPending || proc1.ConnectionID != conn.ID {
		t.Fatalf("unexpected proc1 state: status=%q conn=%d", proc1.Status, proc1.ConnectionID)
	}
	if proc1.UpstreamSpec["renew_spec_key"] != renewSpecKey || proc1.UpstreamSpec["offer_key"] != route.ProviderOfferKey {
		t.Fatalf("proc1 upstream_spec missing route metadata: %+v", proc1.UpstreamSpec)
	}
	if len(enqueueSpy.submitIDs) != 1 || enqueueSpy.submitIDs[0] != proc1.ID {
		t.Fatalf("expected proc1 enqueued once, got %v", enqueueSpy.submitIDs)
	}
	if err := svc.SubmitToUpstream(proc1.ID); err != nil {
		t.Fatalf("SubmitToUpstream routed order: %v", err)
	}
	if skuMapSpy.findCalls != 0 {
		t.Fatalf("expected FindUpstreamSKU not called when procOrder.UpstreamSpec is populated, got %d", skuMapSpy.findCalls)
	}
	if err := db.First(&proc1, proc1.ID).Error; err != nil {
		t.Fatalf("reload proc1: %v", err)
	}
	if proc1.Status != constants.ProcurementStatusAccepted || proc1.UpstreamOrderNo != "IPD-ROUTE-001" {
		t.Fatalf("expected proc1 accepted with IPD-ROUTE-001, got status=%q upstream_no=%q", proc1.Status, proc1.UpstreamOrderNo)
	}

	if _, err := supplySvc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
		LocalSKUID:       routedSKU.ID,
		ConnectionID:     conn.ID,
		ProviderOfferKey: route.ProviderOfferKey,
		RenewSpecKey:     renewSpecKey,
		ProviderSpec:     route.ProviderSpecJSON,
		UpstreamPrice:    &upPrice,
		UpstreamCurrency: "USD",
		RouteStatus:      staticipsupplydomain.RouteStatusPaused,
	}); err != nil {
		t.Fatalf("pause route: %v", err)
	}

	order2 := createMemberOrder("DJ-PR05-ROUTE-PAUSED-2", line.LocalProductID, routedSKU.ID, "88.00")
	if err := svc.CreateForOrder(order2.ID); err != nil {
		t.Fatalf("CreateForOrder paused route: %v", err)
	}
	if mappingSpy.findCalls != 0 {
		t.Fatalf("R2 violation: paused static IP route fell back to FindConnectionID (%d calls)", mappingSpy.findCalls)
	}
	if len(enqueueSpy.submitIDs) != 1 {
		t.Fatalf("paused route must not enqueue submission, got submitIDs=%v", enqueueSpy.submitIDs)
	}
	var proc2 ProcurementOrder
	if err := db.Where("local_order_id = ?", order2.ID).First(&proc2).Error; err != nil {
		t.Fatalf("load proc2: %v", err)
	}
	if proc2.Status != constants.ProcurementStatusFailedDefinitive {
		t.Fatalf("expected proc2 status=%q, got %q", constants.ProcurementStatusFailedDefinitive, proc2.Status)
	}
	wantRef2 := fmt.Sprintf("proc_order_refund:%d", proc2.ID)
	if len(refundSpy.inputs) != 1 || refundSpy.inputs[0].Reference != wantRef2 || refundSpy.inputs[0].OrderID != order2.ID {
		t.Fatalf("unexpected auto-refund call for proc2: %+v", refundSpy.inputs)
	}

	var updatedOrder2 orderdomain.Order
	if err := db.First(&updatedOrder2, order2.ID).Error; err != nil {
		t.Fatalf("reload order2: %v", err)
	}
	if updatedOrder2.Status != constants.OrderStatusRefunded || !updatedOrder2.RefundedAmount.Decimal.Equal(decimal.RequireFromString("88.00")) {
		t.Fatalf("expected order2 refunded 88.00, got status=%q refunded=%s", updatedOrder2.Status, updatedOrder2.RefundedAmount.String())
	}
	acct, err := walletStore.GetAccountByUserID(buyer.ID)
	if err != nil || acct == nil || !acct.Balance.Decimal.Equal(decimal.RequireFromString("88.00")) {
		t.Fatalf("expected buyer wallet balance 88.00 after paused-route refund, got acct=%+v err=%v", acct, err)
	}
	if err := refundSpy.RefundProcurementFailure(refundSpy.inputs[0]); err != nil {
		t.Fatalf("idempotent retry RefundProcurementFailure: %v", err)
	}
	acctAfterRetry, err := walletStore.GetAccountByUserID(buyer.ID)
	if err != nil || !acctAfterRetry.Balance.Decimal.Equal(decimal.RequireFromString("88.00")) {
		t.Fatalf("wallet balance changed after idempotent refund retry: %+v err=%v", acctAfterRetry, err)
	}
	var txnCount int64
	if err := db.Model(&walletdomain.Transaction{}).Where("reference = ?", wantRef2).Count(&txnCount).Error; err != nil || txnCount != 1 {
		t.Fatalf("expected exactly 1 wallet txn for %s, got count=%d err=%v", wantRef2, txnCount, err)
	}

	if _, err := supplySvc.ResetRouteCircuit(route.ID); err != nil {
		t.Fatalf("reset route circuit: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := svc.PurchaseRouteResolver.RecordRouteFailure(route.ID, "product_out_of_stock"); err != nil {
			t.Fatalf("record route failure %d: %v", i+1, err)
		}
	}
	order3 := createMemberOrder("DJ-PR05-ROUTE-CIRCUIT-3", line.LocalProductID, routedSKU.ID, "66.00")
	if err := svc.CreateForOrder(order3.ID); err != nil {
		t.Fatalf("CreateForOrder circuit_open route: %v", err)
	}
	if mappingSpy.findCalls != 0 {
		t.Fatalf("R2 violation: circuit_open route fell back to FindConnectionID (%d calls)", mappingSpy.findCalls)
	}
	if len(enqueueSpy.submitIDs) != 1 {
		t.Fatalf("circuit_open route must not enqueue submission, got submitIDs=%v", enqueueSpy.submitIDs)
	}
	var proc3 ProcurementOrder
	if err := db.Where("local_order_id = ?", order3.ID).First(&proc3).Error; err != nil {
		t.Fatalf("load proc3: %v", err)
	}
	if proc3.Status != constants.ProcurementStatusFailedDefinitive {
		t.Fatalf("expected proc3 status=%q, got %q", constants.ProcurementStatusFailedDefinitive, proc3.Status)
	}
	acctAfterCircuit, err := walletStore.GetAccountByUserID(buyer.ID)
	if err != nil || !acctAfterCircuit.Balance.Decimal.Equal(decimal.RequireFromString("154.00")) {
		t.Fatalf("expected buyer wallet balance 154.00 after circuit-open refund, got acct=%+v err=%v", acctAfterCircuit, err)
	}

	regularProduct := &productdomain.Product{
		Slug:              "regular-upstream-prod",
		TitleJSON:         jsonmap.JSON{"zh-CN": "Regular Upstream"},
		FulfillmentType:   constants.FulfillmentTypeUpstream,
		CatalogVisibility: constants.ProductCatalogVisibilityPublic,
		IsActive:          true,
	}
	if err := db.Create(regularProduct).Error; err != nil {
		t.Fatalf("create regular product: %v", err)
	}
	regularSKU := &productdomain.ProductSKU{
		ProductID:        regularProduct.ID,
		SKUCode:          "REG-001",
		PriceAmount:      money.FromDecimal(decimal.RequireFromString("25.00")),
		ManualStockTotal: constants.ManualStockUnlimited,
		IsActive:         true,
	}
	if err := db.Create(regularSKU).Error; err != nil {
		t.Fatalf("create regular sku: %v", err)
	}
	if err := db.Create(&mappingdomain.Mapping{
		ConnectionID:      conn.ID,
		LocalProductID:    regularProduct.ID,
		UpstreamProductID: 5001,
		IsActive:          true,
	}).Error; err != nil {
		t.Fatalf("create regular mapping: %v", err)
	}

	order4 := createMemberOrder("DJ-PR05-REGULAR-4", regularProduct.ID, regularSKU.ID, "25.00")
	if err := svc.CreateForOrder(order4.ID); err != nil {
		t.Fatalf("CreateForOrder regular SKU: %v", err)
	}
	if mappingSpy.findCalls != 1 {
		t.Fatalf("expected FindConnectionID called once for regular SKU, got %d", mappingSpy.findCalls)
	}
	var proc4 ProcurementOrder
	if err := db.Where("local_order_id = ?", order4.ID).First(&proc4).Error; err != nil {
		t.Fatalf("load proc4: %v", err)
	}
	if proc4.Status != constants.ProcurementStatusPending || proc4.ConnectionID != conn.ID || len(proc4.UpstreamSpec) != 0 {
		t.Fatalf("unexpected regular proc4 state: status=%q conn=%d spec=%+v", proc4.Status, proc4.ConnectionID, proc4.UpstreamSpec)
	}
	if len(enqueueSpy.submitIDs) != 2 || enqueueSpy.submitIDs[1] != proc4.ID {
		t.Fatalf("expected regular proc4 enqueued, got submitIDs=%v", enqueueSpy.submitIDs)
	}
}

func setupProcurementBenchDB(b *testing.B) *gorm.DB {
	b.Helper()
	prevDB := gormdb.DB
	dsn := filepath.Join(b.TempDir(), "procurement_bench.db")
	if err := gormdb.InitDB("sqlite", dsn, gormdb.DBPoolConfig{MaxOpenConns: 1, MaxIdleConns: 1}, "release"); err != nil {
		b.Fatalf("init sqlite wal db failed: %v", err)
	}
	db := gormdb.DB
	b.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil && sqlDB != nil {
			_ = sqlDB.Close()
		}
		gormdb.DB = prevDB
	})
	if err := db.AutoMigrate(
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&orderdomain.OrderRefundRecord{},
		&fulfillmentdomain.Fulfillment{},
		&procurementdomain.Order{},
		&siteconnectiondomain.Connection{},
		&mappingdomain.Mapping{},
		&mappingdomain.SKUMapping{},
		&productdomain.Product{},
		&productdomain.ProductSKU{},
		&staticipdomain.Operation{},
		&staticipsupplydomain.ProductLine{},
		&staticipsupplydomain.SKURoute{},
	); err != nil {
		b.Fatalf("auto migrate failed: %v", err)
	}
	return db
}

func BenchmarkProcurementCreate(b *testing.B) {
	b.Run("LegacyProductMapping", func(b *testing.B) {
		db := setupProcurementBenchDB(b)
		connRepo := siteconnectiongormstore.New(db)
		connSvc := siteconnectionapp.NewService(connRepo, "bench-key", b.TempDir())
		conn, err := connSvc.Create(siteconnectionapp.CreateInput{
			Name:      "legacy-bench-conn",
			BaseURL:   "https://upstream.example.invalid",
			ApiKey:    "k",
			ApiSecret: "s",
			Protocol:  constants.ConnectionProtocolDujiaoNext,
		})
		if err != nil {
			b.Fatalf("create conn: %v", err)
		}
		if err := db.Create(&mappingdomain.Mapping{
			ConnectionID:      conn.ID,
			LocalProductID:    100,
			UpstreamProductID: 200,
			IsActive:          true,
		}).Error; err != nil {
			b.Fatalf("create mapping: %v", err)
		}

		orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
		staticIPStore := staticipgormstore.New(db)
		opResolver := staticipapp.NewService(staticipapp.Options{
			Instances:       staticIPStore,
			RenewPlans:      staticIPStore.RenewPlans(),
			Bindings:        staticIPStore,
			ProviderGateway: staticipprovider.New(connSvc),
			OrderReader:     staticiporderreader.New(orderStore),
			Operations:      staticIPStore,
		})
		svc := procurementapp.NewService(procurementapp.Options{
			Repository:        procurementgormstore.New(db),
			Orders:            procurementorder.New(orderStore),
			ProductMappings:   procurementmapping.NewProducts(mappinggormstore.NewMappingStore(db)),
			SKUMappings:       procurementmapping.NewSKUs(mappinggormstore.NewSKUMappingStore(db)),
			Connections:       procurementupstream.New(connSvc),
			OrderLifecycle:    procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
			OperationResolver: opResolver,
		})

		orderIDs := make([]uint, b.N)
		for i := 0; i < b.N; i++ {
			order := &orderdomain.Order{
				OrderNo:        fmt.Sprintf("BENCH-LEGACY-%d", i),
				UserID:         1,
				Status:         constants.OrderStatusPaid,
				Currency:       "CNY",
				OriginalAmount: money.FromDecimal(decimal.NewFromInt(100)),
				TotalAmount:    money.FromDecimal(decimal.NewFromInt(100)),
			}
			if err := db.Create(order).Error; err != nil {
				b.Fatalf("create order: %v", err)
			}
			if err := db.Create(&orderdomain.OrderItem{
				OrderID:         order.ID,
				ProductID:       100,
				SKUID:           1001,
				Quantity:        1,
				FulfillmentType: constants.FulfillmentTypeUpstream,
				TitleJSON:       jsonmap.JSON{"zh-CN": "Legacy Bench"},
				UnitPrice:       money.FromDecimal(decimal.NewFromInt(100)),
				TotalPrice:      money.FromDecimal(decimal.NewFromInt(100)),
			}).Error; err != nil {
				b.Fatalf("create item: %v", err)
			}
			orderIDs[i] = order.ID
		}

		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := svc.CreateForOrder(orderIDs[i]); err != nil {
				b.Fatalf("CreateForOrder legacy[%d]: %v", i, err)
			}
		}
		b.StopTimer()

		var created int64
		if err := db.Model(&ProcurementOrder{}).Count(&created).Error; err != nil || created != int64(b.N) {
			b.Fatalf("expected %d legacy procurement orders, got %d (err=%v)", b.N, created, err)
		}
	})

	b.Run("StaticIPSKURoute", func(b *testing.B) {
		db := setupProcurementBenchDB(b)
		connRepo := siteconnectiongormstore.New(db)
		connSvc := siteconnectionapp.NewService(connRepo, "bench-key", b.TempDir())
		trueVal := true
		conn, err := connSvc.Create(siteconnectionapp.CreateInput{
			Name:               "route-bench-conn",
			BaseURL:            "https://upstream.example.invalid",
			ApiKey:             "k",
			ApiSecret:          "s",
			Protocol:           constants.ConnectionProtocolIPDeep,
			ExchangeRate:       7.0,
			PriceMarkupPercent: 20,
			AllowNewPurchase:   &trueVal,
			AllowRenew:         &trueVal,
		})
		if err != nil {
			b.Fatalf("create conn: %v", err)
		}
		if err := connSvc.SetStatus(conn.ID, constants.ConnectionStatusActive); err != nil {
			b.Fatalf("activate conn: %v", err)
		}

		supplySvc, err := staticipsupplybootstrap.New(staticipsupplybootstrap.Dependencies{
			Repository:       staticipsupplygormstore.New(db),
			CurrencyProvider: stubSupplyCurrencyProvider{currency: "CNY"},
			Connections:      connSvc,
			ConnectionRepo:   connRepo,
		})
		if err != nil {
			b.Fatalf("init staticipsupply: %v", err)
		}
		line, err := supplySvc.CreateProductLine(staticipsupplycontract.CreateProductLineInput{
			Code:          "bench_res",
			ProxyCategory: "residential",
			Name:          jsonmap.JSON{"zh-CN": "压测住宅", "zh-TW": "壓測住宅", "en-US": "Bench Res"},
			Status:        staticipsupplydomain.ProductLineStatusActive,
		})
		if err != nil {
			b.Fatalf("create line: %v", err)
		}
		sku := &productdomain.ProductSKU{
			ProductID:        line.LocalProductID,
			SKUCode:          "US-LAX-10M-30D",
			SpecValuesJSON:   jsonmap.JSON{"country_code": "US", "city_code": "LAX", "bandwidth_mbps": 10, "duration_days": 30, "renew_spec_key": "bench_res:US:LAX:10m"},
			PriceAmount:      money.FromDecimal(decimal.NewFromInt(88)),
			ManualStockTotal: constants.ManualStockUnlimited,
			IsActive:         true,
		}
		if err := db.Create(sku).Error; err != nil {
			b.Fatalf("create sku: %v", err)
		}
		upPrice := decimal.NewFromInt(8)
		if _, err := supplySvc.UpsertRoute(staticipsupplycontract.UpsertRouteInput{
			LocalSKUID:       sku.ID,
			ConnectionID:     conn.ID,
			ProviderOfferKey: "ipdeep:NA:US:LAX:30:1:10",
			RenewSpecKey:     "bench_res:US:LAX:10m",
			ProviderSpec: jsonmap.JSON{
				"proxy_type":    "static_residential",
				"area_code":     "NA",
				"country_code":  "US",
				"city_code":     "LAX",
				"setmeal_id":    "30",
				"duration_days": 30,
				"native_type":   1,
				"mbps":          10,
				"protocol":      "socks5",
			},
			UpstreamPrice:    &upPrice,
			UpstreamCurrency: "USD",
			RouteStatus:      staticipsupplydomain.RouteStatusActive,
		}); err != nil {
			b.Fatalf("upsert route: %v", err)
		}

		orderStore := ordergormstore.New(db, "test-guest-credential-secret-with-32-bytes")
		staticIPStore := staticipgormstore.New(db)
		opResolver := staticipapp.NewService(staticipapp.Options{
			Instances:       staticIPStore,
			RenewPlans:      staticIPStore.RenewPlans(),
			Bindings:        staticIPStore,
			ProviderGateway: staticipprovider.New(connSvc),
			OrderReader:     staticiporderreader.New(orderStore),
			Operations:      staticIPStore,
		})
		svc := procurementapp.NewService(procurementapp.Options{
			Repository:            procurementgormstore.New(db),
			Orders:                procurementorder.New(orderStore),
			ProductMappings:       procurementmapping.NewProducts(mappinggormstore.NewMappingStore(db)),
			SKUMappings:           procurementmapping.NewSKUs(mappinggormstore.NewSKUMappingStore(db)),
			Connections:           procurementupstream.New(connSvc),
			OrderLifecycle:        procurementgormstore.NewLifecycle(db, nil, nil, config.EmailConfig{}),
			OperationResolver:     opResolver,
			PurchaseRouteResolver: testSupplyRouteAdapter{supply: supplySvc},
		})

		orderIDs := make([]uint, b.N)
		for i := 0; i < b.N; i++ {
			order := &orderdomain.Order{
				OrderNo:        fmt.Sprintf("BENCH-ROUTE-%d", i),
				UserID:         1,
				Status:         constants.OrderStatusPaid,
				Currency:       "CNY",
				OriginalAmount: money.FromDecimal(decimal.NewFromInt(88)),
				TotalAmount:    money.FromDecimal(decimal.NewFromInt(88)),
			}
			if err := db.Create(order).Error; err != nil {
				b.Fatalf("create order: %v", err)
			}
			if err := db.Create(&orderdomain.OrderItem{
				OrderID:         order.ID,
				ProductID:       line.LocalProductID,
				SKUID:           sku.ID,
				Quantity:        1,
				FulfillmentType: constants.FulfillmentTypeUpstream,
				TitleJSON:       jsonmap.JSON{"zh-CN": "Route Bench"},
				UnitPrice:       money.FromDecimal(decimal.NewFromInt(88)),
				TotalPrice:      money.FromDecimal(decimal.NewFromInt(88)),
			}).Error; err != nil {
				b.Fatalf("create item: %v", err)
			}
			orderIDs[i] = order.ID
		}

		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := svc.CreateForOrder(orderIDs[i]); err != nil {
				b.Fatalf("CreateForOrder routed[%d]: %v", i, err)
			}
		}
		b.StopTimer()

		var created int64
		if err := db.Model(&ProcurementOrder{}).Count(&created).Error; err != nil || created != int64(b.N) {
			b.Fatalf("expected %d routed procurement orders, got %d (err=%v)", b.N, created, err)
		}
	})
}
