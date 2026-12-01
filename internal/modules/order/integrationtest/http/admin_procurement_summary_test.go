package orderhttptest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/dujiao-next/internal/constants"
	coupondomain "github.com/dujiao-next/internal/modules/coupon/domain"
	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	ordertransport "github.com/dujiao-next/internal/modules/order/transport/http"
	paymentdomain "github.com/dujiao-next/internal/modules/payment/domain"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	promotiondomain "github.com/dujiao-next/internal/modules/promotion/domain"

	"github.com/gin-gonic/gin"
)

type stubOrderQuery struct {
	listOrders []orderdomain.Order
	byID       map[uint]*orderdomain.Order
}

func (s stubOrderQuery) ListOrdersForAdmin(ordertransport.OrderListFilter) ([]orderdomain.Order, int64, error) {
	return s.listOrders, int64(len(s.listOrders)), nil
}

func (s stubOrderQuery) GetOrderForAdmin(orderID uint) (*orderdomain.Order, error) {
	order, ok := s.byID[orderID]
	if !ok {
		return nil, ordertransport.ErrOrderNotFound
	}
	copyOrder := *order
	return &copyOrder, nil
}

func (s stubOrderQuery) UpdateOrderStatus(uint, string) (*orderdomain.Order, error) {
	return nil, nil
}

type stubUserDirectory struct{}

func (stubUserDirectory) ListByIDs([]uint) ([]userdomain.User, error) { return nil, nil }
func (stubUserDirectory) GetByID(uint) (*userdomain.User, error)      { return nil, nil }

type stubCouponLookup struct{}

func (stubCouponLookup) GetByID(uint) (*coupondomain.Coupon, error) { return nil, nil }

type stubPromotionLookup struct{}

func (stubPromotionLookup) GetByID(uint) (*promotiondomain.Promotion, error) { return nil, nil }

type stubPaymentDirectory struct{}

func (stubPaymentDirectory) ListByOrderID(uint) ([]paymentdomain.Payment, error) { return nil, nil }

type stubPaymentChannelDirectory struct{}

func (stubPaymentChannelDirectory) ListByIDs([]uint) ([]paymentdomain.PaymentChannel, error) {
	return nil, nil
}

type stubAccountingPolicy struct{}

func (stubAccountingPolicy) RefundReversesCost() bool { return false }

type recordingProcurementDirectory struct {
	summaries map[uint]ordertransport.AdminOrderProcurementSummary
	calls     [][]uint
}

func (r *recordingProcurementDirectory) ListSummariesByLocalOrderIDs(orderIDs []uint) (map[uint]ordertransport.AdminOrderProcurementSummary, error) {
	copied := append([]uint(nil), orderIDs...)
	r.calls = append(r.calls, copied)
	out := make(map[uint]ordertransport.AdminOrderProcurementSummary, len(orderIDs))
	for _, id := range orderIDs {
		if summary, ok := r.summaries[id]; ok {
			out[id] = summary
		}
	}
	return out, nil
}

func TestAdminOrdersAttachProcurementSummariesOnParentAndChildren(t *testing.T) {
	gin.SetMode(gin.TestMode)

	parentID := uint(10)
	childFailed := orderdomain.Order{
		ID:       11,
		ParentID: &parentID,
		OrderNo:  "ORD-CHILD-FAILED",
		Status:   constants.OrderStatusPaid,
		Currency: "CNY",
	}
	childAccepted := orderdomain.Order{
		ID:       12,
		ParentID: &parentID,
		OrderNo:  "ORD-CHILD-ACCEPTED",
		Status:   constants.OrderStatusPaid,
		Currency: "CNY",
	}
	parent := orderdomain.Order{
		ID:       parentID,
		OrderNo:  "ORD-PARENT",
		Status:   constants.OrderStatusPaid,
		Currency: "CNY",
		Children: []orderdomain.Order{childFailed, childAccepted},
	}
	standalone := orderdomain.Order{
		ID:       20,
		OrderNo:  "ORD-STANDALONE",
		Status:   constants.OrderStatusPaid,
		Currency: "CNY",
	}

	procDir := &recordingProcurementDirectory{
		summaries: map[uint]ordertransport.AdminOrderProcurementSummary{
			childFailed.ID: {
				ID:               101,
				Status:           constants.ProcurementStatusRejected,
				ActionType:       "purchase",
				ErrorMessage:     "upstream rejected",
				CanManualFulfill: procurementcontract.AllowsManualFulfillment(constants.ProcurementStatusRejected),
			},
			childAccepted.ID: {
				ID:               102,
				Status:           constants.ProcurementStatusAccepted,
				ActionType:       "purchase",
				CanManualFulfill: procurementcontract.AllowsManualFulfillment(constants.ProcurementStatusAccepted),
			},
			standalone.ID: {
				ID:               103,
				Status:           constants.ProcurementStatusFailed,
				ActionType:       "renew",
				ErrorMessage:     "timeout",
				CanManualFulfill: procurementcontract.AllowsManualFulfillment(constants.ProcurementStatusFailed),
			},
		},
	}

	handler := ordertransport.NewAdminHandler(
		stubOrderQuery{
			listOrders: []orderdomain.Order{parent, standalone},
			byID: map[uint]*orderdomain.Order{
				parent.ID:      &parent,
				childFailed.ID: &childFailed,
			},
		},
		stubUserDirectory{},
		stubCouponLookup{},
		stubPromotionLookup{},
		stubPaymentDirectory{},
		stubPaymentChannelDirectory{},
		stubAccountingPolicy{},
		procDir,
	)

	router := gin.New()
	router.GET("/orders", handler.AdminListOrders)
	router.GET("/orders/:id", handler.AdminGetOrder)

	listRec := httptest.NewRecorder()
	router.ServeHTTP(listRec, httptest.NewRequest(http.MethodGet, "/orders?page=1&page_size=20", nil))
	if listRec.Code != http.StatusOK {
		t.Fatalf("AdminListOrders HTTP status = %d body=%s", listRec.Code, listRec.Body.String())
	}
	if len(procDir.calls) != 1 {
		t.Fatalf("expected 1 batched procurement lookup for AdminListOrders, got %d", len(procDir.calls))
	}

	var listResp struct {
		StatusCode int                                 `json:"status_code"`
		Data       []ordertransport.AdminOrderListItem `json:"data"`
	}
	if err := json.Unmarshal(listRec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode AdminListOrders response: %v", err)
	}
	if len(listResp.Data) != 2 {
		t.Fatalf("expected 2 orders, got %d", len(listResp.Data))
	}
	if listResp.Data[0].Procurement != nil {
		t.Fatalf("parent order should not have procurement summary, got %+v", listResp.Data[0].Procurement)
	}
	if len(listResp.Data[0].Children) != 2 {
		t.Fatalf("expected 2 children on parent order, got %d", len(listResp.Data[0].Children))
	}
	gotChild0 := listResp.Data[0].Children[0].Procurement
	if gotChild0 == nil || gotChild0.ID != 101 || !gotChild0.CanManualFulfill || gotChild0.ErrorMessage != "upstream rejected" {
		t.Fatalf("unexpected child[0] procurement summary: %+v", gotChild0)
	}
	gotChild1 := listResp.Data[0].Children[1].Procurement
	if gotChild1 == nil || gotChild1.ID != 102 || gotChild1.CanManualFulfill {
		t.Fatalf("unexpected child[1] procurement summary: %+v", gotChild1)
	}
	gotStandalone := listResp.Data[1].Procurement
	if gotStandalone == nil || gotStandalone.ID != 103 || !gotStandalone.CanManualFulfill || gotStandalone.ActionType != "renew" {
		t.Fatalf("unexpected standalone procurement summary: %+v", gotStandalone)
	}

	parentRec := httptest.NewRecorder()
	router.ServeHTTP(parentRec, httptest.NewRequest(http.MethodGet, "/orders/10", nil))
	if parentRec.Code != http.StatusOK {
		t.Fatalf("AdminGetOrder(parent) HTTP status = %d body=%s", parentRec.Code, parentRec.Body.String())
	}
	if len(procDir.calls) != 2 {
		t.Fatalf("expected 1 batched lookup for AdminGetOrder(parent), total calls = %d", len(procDir.calls))
	}

	var parentDetailResp struct {
		StatusCode int                             `json:"status_code"`
		Data       ordertransport.AdminOrderDetail `json:"data"`
	}
	if err := json.Unmarshal(parentRec.Body.Bytes(), &parentDetailResp); err != nil {
		t.Fatalf("decode AdminGetOrder(parent) response: %v", err)
	}
	if len(parentDetailResp.Data.Children) != 2 || parentDetailResp.Data.Children[0].Procurement == nil || !parentDetailResp.Data.Children[0].Procurement.CanManualFulfill {
		t.Fatalf("parent detail missing expected child procurement summary: %+v", parentDetailResp.Data.Children)
	}

	childRec := httptest.NewRecorder()
	router.ServeHTTP(childRec, httptest.NewRequest(http.MethodGet, "/orders/11", nil))
	if childRec.Code != http.StatusOK {
		t.Fatalf("AdminGetOrder(child) HTTP status = %d body=%s", childRec.Code, childRec.Body.String())
	}
	var childDetailResp struct {
		StatusCode int                             `json:"status_code"`
		Data       ordertransport.AdminOrderDetail `json:"data"`
	}
	if err := json.Unmarshal(childRec.Body.Bytes(), &childDetailResp); err != nil {
		t.Fatalf("decode AdminGetOrder(child) response: %v", err)
	}
	if childDetailResp.Data.Procurement == nil || childDetailResp.Data.Procurement.ID != 101 || !childDetailResp.Data.Procurement.CanManualFulfill {
		t.Fatalf("direct child detail missing procurement summary: %+v", childDetailResp.Data.Procurement)
	}
}
