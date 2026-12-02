package orderadapter

import (
	"errors"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/queue"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

type stubRenewStore struct {
	called bool
	lastOp *domain.Operation
	err    error
}

func (s *stubRenewStore) CreateRenewOrderRecord(order *orderdomain.Order, _ *orderdomain.OrderItem, op *domain.Operation) error {
	s.called = true
	s.lastOp = op
	if s.err != nil {
		return s.err
	}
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
	if !errors.Is(err, staticipcontract.ErrQueueUnavailable) {
		t.Fatalf("expected ErrQueueUnavailable when queue is nil, got res=%#v err=%v", res, err)
	}
	if store.called {
		t.Fatal("expected store not to be called when timeoutQueue is nil")
	}

	var typedNilClient *queue.Client
	adapterWithNilClient := New(store, nil, 15, typedNilClient)
	if adapterWithNilClient.timeoutQueue != nil {
		t.Fatal("expected typed-nil *queue.Client to be normalized to nil")
	}
	if _, err := adapterWithNilClient.CreateRenewOrder(staticipcontract.CreateRenewOrderCommand{
		UserID: 1, ConnectionID: 2, InstanceIDs: []uint{10}, Quantity: 1,
	}); !errors.Is(err, staticipcontract.ErrQueueUnavailable) {
		t.Fatalf("expected ErrQueueUnavailable for typed-nil *queue.Client, got %v", err)
	}
}

func TestAdapterParameterizesActionTypeResultMetaAndPreservesPendingError(t *testing.T) {
	store := &stubRenewStore{}
	q := &panicOnNilQueue{}
	adapter := New(store, nil, 15, q)

	res, err := adapter.CreateRenewOrder(staticipcontract.CreateRenewOrderCommand{
		UserID:              7,
		ConnectionID:        3,
		ActionType:          constants.ProcurementActionChangeBandwidth,
		ResultMeta:          jsonmap.JSON{"previous_mbps": 10, "target_mbps": 20, "next_spec_key": "res:US:LAX:20m"},
		InstanceIDs:         []uint{55},
		ExternalInstanceIDs: []string{"ext-55"},
		Quantity:            1,
		UnitPrice:           money.FromDecimal(decimal.RequireFromString("25.00")),
		UnitCost:            money.FromDecimal(decimal.RequireFromString("15.00")),
		TotalAmount:         money.FromDecimal(decimal.RequireFromString("25.00")),
		Currency:            "CNY",
	})
	if err != nil {
		t.Fatalf("CreateRenewOrder(change_bandwidth) failed: %v", err)
	}
	if res.OrderID != 101 || res.OperationID != 202 || q.called != 1 {
		t.Fatalf("unexpected result=%+v queueCalls=%d", res, q.called)
	}
	if store.lastOp == nil || store.lastOp.ActionType != constants.ProcurementActionChangeBandwidth {
		t.Fatalf("expected action_type=%q, got %+v", constants.ProcurementActionChangeBandwidth, store.lastOp)
	}
	if store.lastOp.ResultMeta["target_mbps"] != 20 || store.lastOp.ResultMeta["previous_mbps"] != 10 {
		t.Fatalf("expected result_meta persisted on operation, got %+v", store.lastOp.ResultMeta)
	}

	pendingStore := &stubRenewStore{err: staticipcontract.ErrInstanceOperationPending}
	pendingAdapter := New(pendingStore, nil, 15, q)
	_, err = pendingAdapter.CreateRenewOrder(staticipcontract.CreateRenewOrderCommand{
		UserID:              7,
		ConnectionID:        3,
		ActionType:          constants.ProcurementActionChangeBandwidth,
		InstanceIDs:         []uint{55},
		ExternalInstanceIDs: []string{"ext-55"},
		Quantity:            1,
		UnitPrice:           money.FromDecimal(decimal.RequireFromString("25.00")),
		TotalAmount:         money.FromDecimal(decimal.RequireFromString("25.00")),
		Currency:            "CNY",
	})
	if !errors.Is(err, staticipcontract.ErrInstanceOperationPending) {
		t.Fatalf("expected errors.Is(err, ErrInstanceOperationPending), got %v", err)
	}
}
