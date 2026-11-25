package orderadapter

import (
	"testing"
	"time"

	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

type stubRenewStore struct {
	called bool
}

func (s *stubRenewStore) CreateRenewOrderRecord(order *orderdomain.Order, _ *orderdomain.OrderItem, op *domain.Operation) error {
	s.called = true
	order.ID = 101
	op.ID = 202
	return nil
}

type panicOnNilQueue struct {
	called int
}

func (q *panicOnNilQueue) EnqueueOrderTimeoutCancel(_ queue.OrderTimeoutCancelPayload, _ time.Duration) error {
	q.called++
	return nil
}

type panicOnNilExpireReader struct {
	minutes int
}

func (r *panicOnNilExpireReader) GetOrderPaymentExpireMinutes(_ int) (int, error) {
	return r.minutes, nil
}

func TestAdapterNormalizesTypedNilDependenciesWithoutPanic(t *testing.T) {
	store := &stubRenewStore{}
	var typedNilQueue *panicOnNilQueue
	var typedNilExpireReader *panicOnNilExpireReader

	adapter := New(store, typedNilExpireReader, 15, typedNilQueue)
	if adapter.expireReader != nil {
		t.Fatal("expected typed-nil expireReader to be normalized to nil")
	}
	if adapter.timeoutQueue != nil {
		t.Fatal("expected typed-nil timeoutQueue to be normalized to nil")
	}

	res, err := adapter.CreateRenewOrder(staticipcontract.CreateRenewOrderCommand{
		UserID:              1,
		ConnectionID:        2,
		RenewPlanID:         3,
		ProviderPlanID:      "30",
		DurationDays:        30,
		InstanceIDs:         []uint{10},
		ExternalInstanceIDs: []string{"ext-10"},
		Quantity:            1,
		UnitPrice:           money.FromDecimal(decimal.RequireFromString("10.00")),
		UnitCost:            money.FromDecimal(decimal.RequireFromString("5.00")),
		TotalAmount:         money.FromDecimal(decimal.RequireFromString("10.00")),
		Currency:            "CNY",
	})
	if err != nil {
		t.Fatalf("CreateRenewOrder with typed-nil optional deps failed: %v", err)
	}
	if !store.called || res.OrderID != 101 || res.OperationID != 202 {
		t.Fatalf("unexpected CreateRenewOrder result: %#v (store.called=%v)", res, store.called)
	}

	var typedNilClient *queue.Client
	adapterWithNilClient := New(store, nil, 15, typedNilClient)
	if adapterWithNilClient.timeoutQueue != nil {
		t.Fatal("expected typed-nil *queue.Client to be normalized to nil")
	}
}
