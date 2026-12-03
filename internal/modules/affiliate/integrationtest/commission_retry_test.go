package integrationtest

import (
	"testing"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"

	affiliateapp "github.com/dujiao-next/internal/modules/affiliate/application"
	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"
	affiliategormstore "github.com/dujiao-next/internal/modules/affiliate/infrastructure/gormstore"
	userstore "github.com/dujiao-next/internal/modules/identity/user/infrastructure/gormstore"

	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	settingsintegration "github.com/dujiao-next/internal/modules/settings/schema/integration"
	"github.com/dujiao-next/internal/testkit/memorysettings"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

type staticOrderReader struct{ order *orderdomain.Order }

func (r staticOrderReader) GetByID(uint) (*orderdomain.Order, error) { return r.order, nil }

type staticProductReader struct{}

func (staticProductReader) ListByIDs([]uint) ([]productdomain.Product, error) {
	return []productdomain.Product{{ID: 1}}, nil
}

// 佣金重试任务晚于退款执行时，退款流程已找不到佣金可冲销，重试不能再生成佣金。
func TestHandleOrderPaidSkipsRefundedOrder(t *testing.T) {
	for _, tc := range []struct {
		status string
		want   bool
	}{
		{constants.OrderStatusPaid, true},
		{constants.OrderStatusRefunded, false},
	} {
		t.Run(tc.status, func(t *testing.T) {
			_, db, _ := setupAffiliateServiceTest(t)
			if err := db.AutoMigrate(&affiliatedomain.Commission{}); err != nil {
				t.Fatalf("migrate commission: %v", err)
			}
			promoter := createAffiliateTestUser(t, db, "promoter@example.com")
			profile := createAffiliateTestProfile(t, db, promoter.ID, "PROMO1", constants.AffiliateProfileStatusActive)

			order := &orderdomain.Order{
				ID: 10, UserID: promoter.ID + 1, Status: tc.status, AffiliateProfileID: &profile.ID,
				TotalAmount: money.FromDecimal(decimal.NewFromInt(100)),
				Items:       []orderdomain.OrderItem{{ProductID: 1, TotalPrice: money.FromDecimal(decimal.NewFromInt(100))}},
			}
			store := affiliategormstore.New(db)
			settings := settingsapp.NewService(memorysettings.New())
			if _, err := settings.UpdateAffiliateSetting(settingsintegration.AffiliateSetting{Enabled: true, CommissionRate: 20}); err != nil {
				t.Fatalf("init affiliate setting: %v", err)
			}
			svc := affiliateapp.NewService(store, userstore.New(db), staticOrderReader{order}, staticProductReader{}, nil, settings)
			if err := svc.HandleOrderPaid(order.ID); err != nil {
				t.Fatalf("HandleOrderPaid: %v", err)
			}
			got, err := store.GetCommissionByOrderAndProfile(order.ID, profile.ID, constants.AffiliateCommissionTypeOrder)
			if err != nil {
				t.Fatalf("load commission: %v", err)
			}
			if (got != nil) != tc.want {
				t.Fatalf("status %s: commission created=%v, want %v", tc.status, got != nil, tc.want)
			}
		})
	}
}

func TestHandleOrderPaidPartiallyRefundedComputesScaledAmountInOneStep(t *testing.T) {
	_, db, _ := setupAffiliateServiceTest(t)
	if err := db.AutoMigrate(&affiliatedomain.Commission{}); err != nil {
		t.Fatalf("migrate commission: %v", err)
	}
	promoter := createAffiliateTestUser(t, db, "partial-promoter@example.com")
	profile := createAffiliateTestProfile(t, db, promoter.ID, "PARTIAL1", constants.AffiliateProfileStatusActive)

	order := &orderdomain.Order{
		ID:                 20,
		UserID:             promoter.ID + 1,
		Status:             constants.OrderStatusPartiallyRefunded,
		TotalAmount:        money.FromDecimal(decimal.NewFromInt(100)),
		RefundedAmount:     money.FromDecimal(decimal.NewFromInt(40)),
		AffiliateProfileID: &profile.ID,
		Items:              []orderdomain.OrderItem{{ProductID: 1, TotalPrice: money.FromDecimal(decimal.NewFromInt(100))}},
	}
	store := affiliategormstore.New(db)
	settings := settingsapp.NewService(memorysettings.New())
	if _, err := settings.UpdateAffiliateSetting(settingsintegration.AffiliateSetting{Enabled: true, CommissionRate: 20}); err != nil {
		t.Fatalf("init affiliate setting: %v", err)
	}
	svc := affiliateapp.NewService(store, userstore.New(db), staticOrderReader{order}, staticProductReader{}, nil, settings)
	if err := svc.HandleOrderPaid(order.ID); err != nil {
		t.Fatalf("HandleOrderPaid: %v", err)
	}
	got, err := store.GetCommissionByOrderAndProfile(order.ID, profile.ID, constants.AffiliateCommissionTypeOrder)
	if err != nil || got == nil {
		t.Fatalf("expected commission, got=%+v err=%v", got, err)
	}
	if got.CommissionAmount.String() != "12.00" {
		t.Fatalf("CommissionAmount=%s, want 12.00", got.CommissionAmount.String())
	}
	if got.BaseAmount.String() != "60.00" {
		t.Fatalf("BaseAmount=%s, want 60.00", got.BaseAmount.String())
	}
	if got.CommissionSnapshot == nil || got.CommissionSnapshot.InitialCommission.String() != "20.00" {
		t.Fatalf("expected immutable initial snapshot 20.00, got %+v", got.CommissionSnapshot)
	}
}
