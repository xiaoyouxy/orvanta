package application

import (
	"context"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	reconciliationcontract "github.com/dujiao-next/internal/modules/reconciliation/contract"
	reconciliationdomain "github.com/dujiao-next/internal/modules/reconciliation/domain"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
)

type jobRepositoryStub struct {
	job     *reconciliationdomain.Job
	updates []string
}

func (s *jobRepositoryStub) Create(job *reconciliationdomain.Job) error {
	job.ID = 99
	s.job = job
	return nil
}
func (s *jobRepositoryStub) GetByID(uint) (*reconciliationdomain.Job, error) { return s.job, nil }
func (s *jobRepositoryStub) Update(job *reconciliationdomain.Job) error {
	s.updates = append(s.updates, job.Status)
	return nil
}
func (s *jobRepositoryStub) List(reconciliationcontract.JobListFilter) ([]reconciliationdomain.Job, int64, error) {
	return nil, 0, nil
}

type itemRepositoryStub struct {
	created []reconciliationdomain.Item
}

func (s *itemRepositoryStub) BatchCreate(items []reconciliationdomain.Item) error {
	s.created = append(s.created, items...)
	return nil
}
func (s *itemRepositoryStub) GetByID(uint) (*reconciliationdomain.Item, error) { return nil, nil }
func (s *itemRepositoryStub) Update(*reconciliationdomain.Item) error          { return nil }
func (s *itemRepositoryStub) ListByJobID(uint, int, int) ([]reconciliationdomain.Item, int64, error) {
	return nil, 0, nil
}

type procurementReaderStub struct {
	orders []reconciliationcontract.ProcurementOrder
}

func (s procurementReaderStub) ListByConnectionAndTimeRange(uint, time.Time, time.Time) ([]reconciliationcontract.ProcurementOrder, error) {
	return s.orders, nil
}

type upstreamProviderStub struct {
	openCalls int
	reader    *upstreamReaderStub
}

func (s *upstreamProviderStub) Open(uint) (reconciliationcontract.UpstreamOrderReader, error) {
	s.openCalls++
	return s.reader, nil
}

type upstreamReaderStub struct {
	calls     int
	details   map[uint]reconciliationcontract.UpstreamOrder
	byOrderNo map[string]reconciliationcontract.UpstreamOrder
}

func (s *upstreamReaderStub) Get(_ context.Context, ref reconciliationcontract.UpstreamOrderRef) (*reconciliationcontract.UpstreamOrder, error) {
	s.calls++
	if ref.OrderID > 0 {
		detail := s.details[ref.OrderID]
		return &detail, nil
	}
	if detail, ok := s.byOrderNo[ref.OrderNo]; ok {
		return &detail, nil
	}
	return &reconciliationcontract.UpstreamOrder{}, nil
}

type enqueuerStub struct{ jobIDs []uint }

func (s *enqueuerStub) Enqueue(jobID uint) error {
	s.jobIDs = append(s.jobIDs, jobID)
	return nil
}

type notifierStub struct{ calls int }

func (s *notifierStub) NotifyMismatch(*reconciliationdomain.Job) error {
	s.calls++
	return nil
}

func TestCreateAndEnqueueUsesCreatedJobIdentity(t *testing.T) {
	jobs := &jobRepositoryStub{}
	queue := &enqueuerStub{}
	svc := NewService(Options{
		Jobs: jobs, Items: &itemRepositoryStub{}, Procurements: procurementReaderStub{},
		Upstream: &upstreamProviderStub{reader: &upstreamReaderStub{}}, Queue: queue,
	})

	job, err := svc.CreateAndEnqueue(reconciliationcontract.RunInput{ConnectionID: 7, Type: constants.ReconciliationTypeFull})
	if err != nil {
		t.Fatalf("create and enqueue: %v", err)
	}
	if job.ID != 99 || len(queue.jobIDs) != 1 || queue.jobIDs[0] != 99 {
		t.Fatalf("expected persisted job id to be queued, job=%+v queued=%v", job, queue.jobIDs)
	}
}

func TestExecuteOpensUpstreamOnceAndPersistsMismatch(t *testing.T) {
	jobs := &jobRepositoryStub{job: &reconciliationdomain.Job{
		ID: 1, ConnectionID: 7, Type: constants.ReconciliationTypeFull,
		Status: constants.ReconciliationJobStatusPending,
	}}
	items := &itemRepositoryStub{}
	upstreamOrders := &upstreamReaderStub{details: map[uint]reconciliationcontract.UpstreamOrder{
		11: {Status: "completed", Amount: "10.00"},
		12: {Status: "failed", Amount: "12.00"},
	}}
	upstreamProvider := &upstreamProviderStub{reader: upstreamOrders}
	notifier := &notifierStub{}
	svc := NewService(Options{
		Jobs:  jobs,
		Items: items,
		Procurements: procurementReaderStub{orders: []reconciliationcontract.ProcurementOrder{
			{ID: 21, UpstreamOrderID: 11, Status: constants.ProcurementStatusCompleted, UpstreamAmount: money.FromDecimal(decimal.NewFromInt(10))},
			{ID: 22, UpstreamOrderID: 12, Status: constants.ProcurementStatusCompleted, UpstreamAmount: money.FromDecimal(decimal.NewFromInt(10))},
		}},
		Upstream: upstreamProvider, Notifications: notifier,
	})

	if err := svc.Execute(context.Background(), 1); err != nil {
		t.Fatalf("execute: %v", err)
	}
	if upstreamProvider.openCalls != 1 || upstreamOrders.calls != 2 {
		t.Fatalf("expected one upstream session and two reads, open=%d get=%d", upstreamProvider.openCalls, upstreamOrders.calls)
	}
	if len(items.created) != 1 || items.created[0].ProcurementOrderID != 22 || items.created[0].MismatchType != constants.MismatchTypeBoth {
		t.Fatalf("unexpected mismatches: %+v", items.created)
	}
	if jobs.job.Status != constants.ReconciliationJobStatusCompleted || jobs.job.TotalCount != 2 || jobs.job.MatchedCount != 1 || jobs.job.MismatchedCount != 1 {
		t.Fatalf("unexpected completed job: %+v", jobs.job)
	}
	if len(jobs.updates) != 2 || jobs.updates[0] != constants.ReconciliationJobStatusRunning || jobs.updates[1] != constants.ReconciliationJobStatusCompleted {
		t.Fatalf("unexpected status transitions: %v", jobs.updates)
	}
	if notifier.calls != 1 {
		t.Fatalf("expected one mismatch notification, got %d", notifier.calls)
	}
}

func TestExecuteReconcilesStringUpstreamOrderNoWithoutNumericID(t *testing.T) {
	jobs := &jobRepositoryStub{job: &reconciliationdomain.Job{
		ID: 2, ConnectionID: 8, Type: constants.ReconciliationTypeFull,
		Status: constants.ReconciliationJobStatusPending,
	}}
	items := &itemRepositoryStub{}
	upstreamOrders := &upstreamReaderStub{byOrderNo: map[string]reconciliationcontract.UpstreamOrder{
		"IPD-20261125-001": {Status: "delivered", Amount: "12.50"},
		"IPD-20261125-002": {Status: "delivered", Amount: "15.00"},
	}}
	upstreamProvider := &upstreamProviderStub{reader: upstreamOrders}
	notifier := &notifierStub{}
	svc := NewService(Options{
		Jobs:  jobs,
		Items: items,
		Procurements: procurementReaderStub{orders: []reconciliationcontract.ProcurementOrder{
			{ID: 31, UpstreamOrderID: 0, LocalOrderNo: "DJ-1", ExternalReqNo: "DJ-1", UpstreamOrderNo: "IPD-20261125-001", Status: constants.ProcurementStatusFulfilled, UpstreamAmount: money.FromDecimal(decimal.RequireFromString("12.50"))},
			{ID: 32, UpstreamOrderID: 0, LocalOrderNo: "DJ-2", ExternalReqNo: "DJ-2", UpstreamOrderNo: "IPD-20261125-002", Status: constants.ProcurementStatusFulfilled, UpstreamAmount: money.FromDecimal(decimal.RequireFromString("12.50"))},
			{ID: 33, UpstreamOrderID: 0, LocalOrderNo: "DJ-3", UpstreamOrderNo: "", Status: constants.ProcurementStatusPending},
		}},
		Upstream: upstreamProvider, Notifications: notifier,
	})

	if err := svc.Execute(context.Background(), 2); err != nil {
		t.Fatalf("execute string-order reconciliation: %v", err)
	}
	if upstreamOrders.calls != 2 {
		t.Fatalf("expected 2 string-order upstream checks (1 skipped), got %d", upstreamOrders.calls)
	}
	if jobs.job.TotalCount != 2 || jobs.job.MatchedCount != 1 || jobs.job.MismatchedCount != 1 {
		t.Fatalf("unexpected job summary: %+v", jobs.job)
	}
	if len(items.created) != 1 || items.created[0].UpstreamOrderNo != "IPD-20261125-002" || items.created[0].MismatchType != constants.MismatchTypeAmount {
		t.Fatalf("unexpected mismatch item: %+v", items.created)
	}
}
