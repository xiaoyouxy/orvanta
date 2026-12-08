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
	called    bool
	lastOrder *orderdomain.Order
	lastOp    *domain.Operation
	onCall    func()
	err       error
}

func (s *stubRenewStore) CreateRenewOrderRecord(order *orderdomain.Order, _ *orderdomain.OrderItem, op *domain.Operation) error {
	if s.onCall != nil {
		s.onCall()
	}
	s.called = true
	s.lastOrder = order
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

type stubAffiliateResolver struct {
	called        int
	lastUserID    uint
	lastCode      string
	lastVisitor   string
	lastGuestMail string
	profileID     *uint
	code          string
	err           error
	onCall        func()
}

func (r *stubAffiliateResolver) ResolveOrderAffiliateSnapshot(userID uint, rawCode, rawVisitorKey, guestEmail string) (*uint, string, error) {
	if r.onCall != nil {
		r.onCall()
	}
	r.called++
	r.lastUserID = userID
	r.lastCode = rawCode
	r.lastVisitor = rawVisitorKey
	r.lastGuestMail = guestEmail
	if r.err != nil {
		return nil, "", r.err
	}
	return r.profileID, r.code, nil
}

func TestAdapterAffiliateSnapshotResolution(t *testing.T) {
	t.Run("resolves_before_store_tx_and_populates_order", func(t *testing.T) {
		var orderOfCalls []string
		profileID := uint(88)
		resolver := &stubAffiliateResolver{
			profileID: &profileID,
			code:      "PROMO88",
			onCall:    func() { orderOfCalls = append(orderOfCalls, "resolve") },
		}
		store := &stubRenewStore{
			onCall: func() { orderOfCalls = append(orderOfCalls, "store") },
		}
		adapter := New(store, nil, 15, &panicOnNilQueue{}).WithAffiliateResolver(resolver)

		_, err := adapter.CreateRenewOrder(staticipcontract.CreateRenewOrderCommand{
			UserID:              12,
			ConnectionID:        3,
			InstanceIDs:         []uint{55},
			ExternalInstanceIDs: []string{"ext-55"},
			Quantity:            1,
			UnitPrice:           money.FromDecimal(decimal.RequireFromString("25.00")),
			TotalAmount:         money.FromDecimal(decimal.RequireFromString("25.00")),
			Currency:            "CNY",
			AffiliateCode:       " promo88 ",
			AffiliateVisitorKey: " vk-123 ",
		})
		if err != nil {
			t.Fatalf("CreateRenewOrder failed: %v", err)
		}
		if len(orderOfCalls) != 2 || orderOfCalls[0] != "resolve" || orderOfCalls[1] != "store" {
			t.Fatalf("expected resolve before store, got %v", orderOfCalls)
		}
		if resolver.lastUserID != 12 || resolver.lastCode != "promo88" || resolver.lastVisitor != "vk-123" || resolver.lastGuestMail != "" {
			t.Fatalf("unexpected resolver args: %+v", resolver)
		}
		if store.lastOrder == nil || store.lastOrder.AffiliateProfileID == nil || *store.lastOrder.AffiliateProfileID != 88 || store.lastOrder.AffiliateCode != "PROMO88" {
			t.Fatalf("expected affiliate snapshot on order, got %+v", store.lastOrder)
		}
	})

	t.Run("skip_affiliate_bypasses_resolver", func(t *testing.T) {
		profileID := uint(88)
		resolver := &stubAffiliateResolver{profileID: &profileID, code: "PROMO88"}
		store := &stubRenewStore{}
		adapter := New(store, nil, 15, &panicOnNilQueue{}).WithAffiliateResolver(resolver)

		_, err := adapter.CreateRenewOrder(staticipcontract.CreateRenewOrderCommand{
			UserID:              12,
			ConnectionID:        3,
			InstanceIDs:         []uint{55},
			ExternalInstanceIDs: []string{"ext-55"},
			Quantity:            1,
			UnitPrice:           money.FromDecimal(decimal.RequireFromString("25.00")),
			TotalAmount:         money.FromDecimal(decimal.RequireFromString("25.00")),
			Currency:            "CNY",
			AffiliateCode:       "PROMO88",
			SkipAffiliate:       true,
		})
		if err != nil {
			t.Fatalf("CreateRenewOrder with SkipAffiliate failed: %v", err)
		}
		if resolver.called != 0 {
			t.Fatalf("expected resolver not called when SkipAffiliate=true, called=%d", resolver.called)
		}
		if store.lastOrder.AffiliateProfileID != nil || store.lastOrder.AffiliateCode != "" {
			t.Fatalf("expected empty affiliate fields when SkipAffiliate=true, got id=%v code=%q", store.lastOrder.AffiliateProfileID, store.lastOrder.AffiliateCode)
		}
	})

	t.Run("resolver_error_aborts_before_store", func(t *testing.T) {
		boom := errors.New("affiliate db unavailable")
		resolver := &stubAffiliateResolver{err: boom}
		store := &stubRenewStore{}
		adapter := New(store, nil, 15, &panicOnNilQueue{}).WithAffiliateResolver(resolver)

		_, err := adapter.CreateRenewOrder(staticipcontract.CreateRenewOrderCommand{
			UserID:              12,
			ConnectionID:        3,
			InstanceIDs:         []uint{55},
			ExternalInstanceIDs: []string{"ext-55"},
			Quantity:            1,
			UnitPrice:           money.FromDecimal(decimal.RequireFromString("25.00")),
			TotalAmount:         money.FromDecimal(decimal.RequireFromString("25.00")),
			Currency:            "CNY",
		})
		if !errors.Is(err, boom) {
			t.Fatalf("expected resolver error %v, got %v", boom, err)
		}
		if store.called {
			t.Fatal("expected store not called when affiliate resolver fails")
		}
	})

	t.Run("typed_nil_resolver_is_normalized", func(t *testing.T) {
		var typedNilResolver *stubAffiliateResolver
		store := &stubRenewStore{}
		adapter := New(store, nil, 15, &panicOnNilQueue{}).WithAffiliateResolver(typedNilResolver)
		if adapter.affiliateResolver != nil {
			t.Fatal("expected typed-nil affiliateResolver normalized to nil")
		}
	})
}
