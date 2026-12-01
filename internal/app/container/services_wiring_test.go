package container

import (
	"fmt"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	procurementgormstore "github.com/dujiao-next/internal/modules/procurement/infrastructure/gormstore"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	staticipapp "github.com/dujiao-next/internal/modules/staticip/application"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	staticipdomain "github.com/dujiao-next/internal/modules/staticip/domain"
	staticipgormstore "github.com/dujiao-next/internal/modules/staticip/infrastructure/gormstore"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

func setupProcurementFallbackWiringTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:container_wiring_test_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&orderdomain.Order{},
		&orderdomain.OrderItem{},
		&procurementdomain.Order{},
		&siteconnectiondomain.Connection{},
		&staticipdomain.Instance{},
		&staticipdomain.Operation{},
	); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	return db
}

func TestFulfillmentProcurementFallbackAdapterSettlesIdempotentlyAndTerminatesStaticIPOperation(t *testing.T) {
	db := setupProcurementFallbackWiringTestDB(t)
	now := time.Now().UTC()

	instance := &staticipdomain.Instance{
		UserID:             1,
		ConnectionID:       1,
		OrderID:            501,
		OrderNo:            "SIP-501",
		ProviderProtocol:   "test",
		ExternalInstanceID: "ext-501",
		Status:             "active",
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := db.Create(instance).Error; err != nil {
		t.Fatalf("create static ip instance: %v", err)
	}

	op := &staticipdomain.Operation{
		UserID:            1,
		ConnectionID:      1,
		LocalOrderID:      501,
		LocalOrderNo:      "SIP-501",
		ActionType:        "renew",
		TargetInstanceIDs: staticipdomain.UintSlice{instance.ID},
		Quantity:          1,
		Status:            constants.StaticIPOperationStatusPending,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if err := db.Create(op).Error; err != nil {
		t.Fatalf("create static ip operation: %v", err)
	}
	if err := db.Model(&staticipdomain.Instance{}).
		Where("id = ?", instance.ID).
		Update("pending_operation_id", op.ID).Error; err != nil {
		t.Fatalf("bind pending operation: %v", err)
	}

	proc := &procurementdomain.Order{
		ConnectionID:    1,
		LocalOrderID:    501,
		LocalOrderNo:    "SIP-501",
		Status:          constants.ProcurementStatusFailedDefinitive,
		Currency:        "CNY",
		LocalSellAmount: money.FromDecimal(decimal.NewFromInt(20)),
		ErrorMessage:    "upstream out of stock",
		TraceID:         "trace-sip-501",
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := db.Create(proc).Error; err != nil {
		t.Fatalf("create procurement order: %v", err)
	}

	type unusedRenewPlans struct {
		staticipcontract.RenewPlanRepository
	}
	type unusedBindings struct{ staticipcontract.BindingStore }
	type unusedGateway struct {
		staticipcontract.ProviderGateway
	}
	type unusedOrderReader struct{ staticipcontract.OrderReader }

	staticIPStore := staticipgormstore.New(db)
	staticIPSvc := staticipapp.NewService(staticipapp.Options{
		Instances:       staticIPStore,
		RenewPlans:      unusedRenewPlans{},
		Bindings:        unusedBindings{},
		ProviderGateway: unusedGateway{},
		OrderReader:     unusedOrderReader{},
		Operations:      staticIPStore,
	})
	adapter := fulfillmentProcurementFallbackAdapter{
		procurements: procurementgormstore.New(db),
		staticIP:     staticIPSvc,
	}

	allowed, err := adapter.CanManualFulfill(501)
	if err != nil {
		t.Fatalf("CanManualFulfill: %v", err)
	}
	if !allowed {
		t.Fatalf("CanManualFulfill(501) = false, want true")
	}

	missingAllowed, err := adapter.CanManualFulfill(999)
	if err != nil {
		t.Fatalf("CanManualFulfill(missing): %v", err)
	}
	if missingAllowed {
		t.Fatalf("CanManualFulfill(999) = true, want false")
	}

	if err := adapter.SettleManualFulfillment(501, now); err != nil {
		t.Fatalf("first SettleManualFulfillment: %v", err)
	}
	if err := adapter.SettleManualFulfillment(501, now.Add(time.Minute)); err != nil {
		t.Fatalf("second SettleManualFulfillment: %v", err)
	}

	var procAfter procurementdomain.Order
	if err := db.First(&procAfter, proc.ID).Error; err != nil {
		t.Fatalf("reload procurement order: %v", err)
	}
	if procAfter.Status != constants.ProcurementStatusCanceled {
		t.Fatalf("procurement status want %s got %s", constants.ProcurementStatusCanceled, procAfter.Status)
	}
	wantMsg := "manually fulfilled: upstream out of stock"
	if procAfter.ErrorMessage != wantMsg {
		t.Fatalf("procurement error_message want %q got %q", wantMsg, procAfter.ErrorMessage)
	}

	var opAfter staticipdomain.Operation
	if err := db.First(&opAfter, op.ID).Error; err != nil {
		t.Fatalf("reload static ip operation: %v", err)
	}
	if opAfter.Status != constants.StaticIPOperationStatusCanceled {
		t.Fatalf("static ip operation status want %s got %s", constants.StaticIPOperationStatusCanceled, opAfter.Status)
	}

	var instanceAfter staticipdomain.Instance
	if err := db.First(&instanceAfter, instance.ID).Error; err != nil {
		t.Fatalf("reload static ip instance: %v", err)
	}
	if instanceAfter.PendingOperationID != 0 {
		t.Fatalf("expected pending_operation_id to be released, got %d", instanceAfter.PendingOperationID)
	}
}
