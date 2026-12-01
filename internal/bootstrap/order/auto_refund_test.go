package orderwiring

import (
	"errors"
	"testing"

	"github.com/dujiao-next/internal/constants"
	orderrefund "github.com/dujiao-next/internal/modules/order/application/refund"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	walletcontract "github.com/dujiao-next/internal/modules/wallet/contract"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

func TestComputeAutoRefundAmount(t *testing.T) {
	tests := []struct {
		name        string
		total       string
		refunded    string
		failedCount int
		totalCount  int
		want        string
		wantErr     error
	}{
		{
			name:        "zero total rejected",
			total:       "0",
			refunded:    "0",
			failedCount: 1,
			totalCount:  1,
			wantErr:     orderrefund.ErrOrderStatusInvalid,
		},
		{
			name:        "negative total rejected",
			total:       "-5.00",
			refunded:    "0",
			failedCount: 1,
			totalCount:  1,
			wantErr:     orderrefund.ErrOrderStatusInvalid,
		},
		{
			name:        "already fully refunded converges to zero",
			total:       "62.33",
			refunded:    "62.33",
			failedCount: 1,
			totalCount:  1,
			want:        "0",
		},
		{
			name:        "over refunded converges to zero",
			total:       "62.33",
			refunded:    "70.00",
			failedCount: 1,
			totalCount:  2,
			want:        "0",
		},
		{
			name:        "full refund when failedCount is zero",
			total:       "62.33",
			refunded:    "10.00",
			failedCount: 0,
			totalCount:  3,
			want:        "52.33",
		},
		{
			name:        "full refund when totalCount is zero",
			total:       "10.00",
			refunded:    "6.66",
			failedCount: 0,
			totalCount:  0,
			want:        "3.34",
		},
		{
			name:        "full refund when failedCount equals totalCount",
			total:       "62.33",
			refunded:    "0",
			failedCount: 3,
			totalCount:  3,
			want:        "62.33",
		},
		{
			name:        "full refund when failedCount exceeds totalCount",
			total:       "62.33",
			refunded:    "12.33",
			failedCount: 5,
			totalCount:  3,
			want:        "50",
		},
		{
			name:        "partial split 10.00 by 3 rounds to 3.33",
			total:       "10.00",
			refunded:    "0",
			failedCount: 1,
			totalCount:  3,
			want:        "3.33",
		},
		{
			name:        "partial split 10.01 by 3 first call rounds to 3.34",
			total:       "10.01",
			refunded:    "0",
			failedCount: 1,
			totalCount:  3,
			want:        "3.34",
		},
		{
			name:        "partial split 10.01 by 3 tail capped at remaining 3.33",
			total:       "10.01",
			refunded:    "6.68",
			failedCount: 1,
			totalCount:  3,
			want:        "3.33",
		},
		{
			name:        "partial split rounding down to zero rejected",
			total:       "0.01",
			refunded:    "0",
			failedCount: 1,
			totalCount:  3,
			wantErr:     walletcontract.ErrInvalidAmount,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ComputeAutoRefundAmount(
				money.FromDecimal(decimal.RequireFromString(tc.total)),
				money.FromDecimal(decimal.RequireFromString(tc.refunded)),
				tc.failedCount,
				tc.totalCount,
			)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("expected error %v, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			want := decimal.RequireFromString(tc.want)
			if !got.Decimal.Equal(want) {
				t.Fatalf("expected amount %s, got %s", want.String(), got.Decimal.String())
			}
		})
	}
}

type stubAutoRefundOrderStore struct {
	ordercontract.Store
	order *orderdomain.Order
	err   error
}

func (s *stubAutoRefundOrderStore) GetByID(uint) (*orderdomain.Order, error) {
	return s.order, s.err
}

func TestAutoRefunderValidation(t *testing.T) {
	refundSvc := &orderrefund.Service{}

	var nilRefunder *AutoRefunder
	if _, err := nilRefunder.RefundProcurementFailure(AutoRefundInput{OrderID: 1}); !errors.Is(err, orderrefund.ErrOrderFetchFailed) {
		t.Fatalf("expected ErrOrderFetchFailed for nil refunder, got %v", err)
	}

	if _, err := NewAutoRefunder(nil, refundSvc).RefundProcurementFailure(AutoRefundInput{OrderID: 1}); !errors.Is(err, orderrefund.ErrOrderFetchFailed) {
		t.Fatalf("expected ErrOrderFetchFailed for nil order store, got %v", err)
	}

	store := &stubAutoRefundOrderStore{}
	if _, err := NewAutoRefunder(store, nil).RefundProcurementFailure(AutoRefundInput{OrderID: 1}); !errors.Is(err, orderrefund.ErrOrderFetchFailed) {
		t.Fatalf("expected ErrOrderFetchFailed for nil refund service, got %v", err)
	}

	if _, err := NewAutoRefunder(store, refundSvc).RefundProcurementFailure(AutoRefundInput{OrderID: 0}); !errors.Is(err, orderrefund.ErrOrderNotFound) {
		t.Fatalf("expected ErrOrderNotFound for zero order ID, got %v", err)
	}

	if _, err := NewAutoRefunder(store, refundSvc).RefundProcurementFailure(AutoRefundInput{OrderID: 42}); !errors.Is(err, orderrefund.ErrOrderNotFound) {
		t.Fatalf("expected ErrOrderNotFound when order missing, got %v", err)
	}

	store.err = errors.New("db unavailable")
	if _, err := NewAutoRefunder(store, refundSvc).RefundProcurementFailure(AutoRefundInput{OrderID: 42}); !errors.Is(err, orderrefund.ErrOrderFetchFailed) {
		t.Fatalf("expected ErrOrderFetchFailed on store error, got %v", err)
	}

	store.err = nil
	store.order = &orderdomain.Order{
		ID:             42,
		TotalAmount:    money.FromDecimal(decimal.RequireFromString("50.00")),
		RefundedAmount: money.FromDecimal(decimal.RequireFromString("50.00")),
	}
	res, err := NewAutoRefunder(store, refundSvc).RefundProcurementFailure(AutoRefundInput{
		OrderID:     42,
		FailedCount: 1,
		TotalCount:  1,
		Reference:   "proc_order_refund:42",
	})
	if err != nil {
		t.Fatalf("expected idempotent convergence on fully refunded order, got %v", err)
	}
	if res == nil || res.Order != store.order || !res.RefundAmount.Decimal.IsZero() {
		t.Fatalf("unexpected converged result: %+v", res)
	}
}

type stubProcurementRepo struct {
	procurementcontract.Repository
	rows []procurementdomain.Order
}

func (s stubProcurementRepo) ListByLocalOrderIDs([]uint) ([]procurementdomain.Order, error) {
	return s.rows, nil
}

func TestOrderAdminProcurementAdapterKeepsNewestRowAndComputesEligibility(t *testing.T) {
	adapter := orderAdminProcurementAdapter{
		procurements: stubProcurementRepo{
			rows: []procurementdomain.Order{
				{ID: 20, LocalOrderID: 1, Status: constants.ProcurementStatusRejected, ActionType: "purchase", ErrorMessage: "latest error"},
				{ID: 10, LocalOrderID: 1, Status: constants.ProcurementStatusAccepted, ActionType: "purchase"},
				{ID: 30, LocalOrderID: 2, Status: constants.ProcurementStatusSubmitted, ActionType: "renew"},
			},
		},
	}

	got, err := adapter.ListSummariesByLocalOrderIDs([]uint{1, 2})
	if err != nil {
		t.Fatalf("ListSummariesByLocalOrderIDs: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 summaries, got %d", len(got))
	}
	if s := got[1]; s.ID != 20 || s.Status != constants.ProcurementStatusRejected || !s.CanManualFulfill || s.ErrorMessage != "latest error" {
		t.Fatalf("unexpected summary for order 1: %+v", s)
	}
	if s := got[2]; s.ID != 30 || s.Status != constants.ProcurementStatusSubmitted || s.CanManualFulfill || s.ActionType != "renew" {
		t.Fatalf("unexpected summary for order 2: %+v", s)
	}
}
