package upstreamgateway

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/upstream"
)

type Provider interface {
	GetByID(id uint) (*siteconnectiondomain.Connection, error)
	GetAdapter(connection *siteconnectiondomain.Connection) (upstream.Adapter, error)
}

type Gateway struct {
	provider Provider
}

var _ procurementcontract.ConnectionProvider = (*Gateway)(nil)

func New(provider Provider) *Gateway {
	if provider == nil {
		panic("procurement upstream gateway: provider is nil")
	}
	return &Gateway{provider: provider}
}

func (g *Gateway) Open(connectionID uint) (procurementcontract.UpstreamConnection, error) {
	connection, err := g.provider.GetByID(connectionID)
	if err != nil || connection == nil {
		return nil, err
	}
	adapter, err := g.provider.GetAdapter(connection)
	if err != nil {
		return nil, err
	}
	return &session{connection: connection, adapter: adapter}, nil
}

type session struct {
	connection *siteconnectiondomain.Connection
	adapter    upstream.Adapter
}

var _ procurementcontract.UpstreamConnection = (*session)(nil)

func (s *session) Protocol() string       { return s.connection.Protocol }
func (s *session) CallbackURL() string    { return s.connection.CallbackURL }
func (s *session) RetryMax() int          { return s.connection.RetryMax }
func (s *session) RetryIntervals() string { return s.connection.RetryIntervals }
func (s *session) AllowNewPurchase() bool { return s.connection.AllowNewPurchase }
func (s *session) AllowRenew() bool       { return s.connection.AllowRenew }
func (s *session) SupportsWebhook() bool  { return s.adapter.Capabilities().SupportsWebhook }
func (s *session) SupportsUpstreamRefund() bool {
	return s.adapter.Capabilities().SupportsUpstreamRefund
}
func (s *session) IdempotentOnReqOrderNo() bool {
	return s.adapter.Capabilities().IdempotentOnReqOrderNo
}

func (s *session) CreateOrder(ctx context.Context, request procurementcontract.CreateOrderRequest) (*procurementcontract.CreateOrderResult, error) {
	result, err := s.adapter.CreateOrder(ctx, upstream.CreateUpstreamOrderReq{
		SKUID:             request.SKUID,
		UpstreamSpec:      request.UpstreamSpec,
		Quantity:          request.Quantity,
		ManualFormData:    request.ManualFormData,
		DownstreamOrderNo: request.DownstreamOrderNo,
		TraceID:           request.TraceID,
		CallbackURL:       request.CallbackURL,
	})
	if err != nil {
		return nil, err
	}
	return fromCreateOrderResult(result, request.Quantity), nil
}

func (s *session) RenewOrder(ctx context.Context, request procurementcontract.CreateOrderRequest) (*procurementcontract.CreateOrderResult, error) {
	provider, ok := s.adapter.(upstream.StaticProxyProvider)
	if !ok || !s.adapter.Capabilities().SupportsRenew {
		return &procurementcontract.CreateOrderResult{
			OK:           false,
			ErrorCode:    "invalid_request",
			ErrorMessage: fmt.Sprintf("protocol %s does not support renewals", s.connection.Protocol),
		}, nil
	}
	instanceIDs := extractStringSlice(request.UpstreamSpec, "external_instance_ids")
	planID := extractSpecString(request.UpstreamSpec, "provider_plan_id")
	durationDays := extractSpecInt(request.UpstreamSpec, "duration_days")
	result, err := provider.RenewStaticIPs(ctx, upstream.RenewStaticIPReq{
		DownstreamOrderNo:   request.DownstreamOrderNo,
		ExternalInstanceIDs: instanceIDs,
		ProviderPlanID:      planID,
		DurationDays:        durationDays,
		ExtraSpec:           request.UpstreamSpec,
	})
	if err != nil {
		return nil, err
	}
	return fromCreateOrderResult(result, request.Quantity), nil
}

func (s *session) ChangeBandwidthOrder(ctx context.Context, request procurementcontract.CreateOrderRequest) (*procurementcontract.CreateOrderResult, error) {
	provider, ok := s.adapter.(upstream.StaticProxyProvider)
	if !ok || !s.adapter.Capabilities().SupportsChangeBandwidth {
		return &procurementcontract.CreateOrderResult{
			OK:           false,
			ErrorCode:    "invalid_request",
			ErrorMessage: fmt.Sprintf("protocol %s does not support bandwidth change", s.connection.Protocol),
		}, nil
	}
	instanceIDs := extractStringSlice(request.UpstreamSpec, "external_instance_ids")
	targetMbps := extractSpecInt(request.UpstreamSpec, "target_mbps")
	if len(instanceIDs) == 0 || targetMbps <= 0 {
		return &procurementcontract.CreateOrderResult{
			OK:           false,
			ErrorCode:    "invalid_request",
			ErrorMessage: "bandwidth change order requires external_instance_ids and target_mbps",
		}, nil
	}
	items := make([]upstream.ChangeBandwidthItem, 0, len(instanceIDs))
	for _, extID := range instanceIDs {
		items = append(items, upstream.ChangeBandwidthItem{
			ExternalInstanceID: extID,
			Mbps:               targetMbps,
		})
	}
	result, err := provider.ChangeBandwidth(ctx, upstream.ChangeBandwidthReq{
		DownstreamOrderNo: request.DownstreamOrderNo,
		Items:             items,
	})
	if err != nil {
		return nil, err
	}
	return fromCreateOrderResult(result, request.Quantity), nil
}

func (s *session) GetOrder(ctx context.Context, ref procurementcontract.UpstreamOrderRef) (*procurementcontract.UpstreamOrder, error) {
	detail, err := s.adapter.GetOrder(ctx, upstream.UpstreamOrderRef{
		OrderID:           ref.OrderID,
		OrderNo:           ref.OrderNo,
		DownstreamOrderNo: ref.DownstreamOrderNo,
	})
	if err != nil {
		return nil, err
	}
	return fromUpstreamOrderDetail(detail), nil
}

func (s *session) FindOrderByReqNo(ctx context.Context, actionType string, reqOrderNo string, submittedAt *time.Time, upstreamSpec jsonmap.JSON) (*procurementcontract.UpstreamOrder, error) {
	provider, ok := s.adapter.(upstream.StaticProxyProvider)
	if !ok {
		return nil, nil
	}
	detail, err := provider.FindOrderByReqNo(ctx, upstream.ReconcileOrderReq{
		ActionType:   actionType,
		ReqOrderNo:   reqOrderNo,
		SubmittedAt:  submittedAt,
		UpstreamSpec: upstreamSpec,
	})
	if err != nil || detail == nil {
		return nil, err
	}
	return fromUpstreamOrderDetail(detail), nil
}

func (s *session) CancelOrder(ctx context.Context, ref procurementcontract.UpstreamOrderRef) error {
	err := s.adapter.CancelOrder(ctx, upstream.UpstreamOrderRef{
		OrderID:           ref.OrderID,
		OrderNo:           ref.OrderNo,
		DownstreamOrderNo: ref.DownstreamOrderNo,
	})
	if errors.Is(err, upstream.ErrUpstreamCancelNotAllowed) {
		return fmt.Errorf("%w: %v", procurementcontract.ErrUpstreamCancelRefused, err)
	}
	return err
}

func fromCreateOrderResult(result *upstream.CreateUpstreamOrderResp, expectedQty int) *procurementcontract.CreateOrderResult {
	if result == nil {
		return nil
	}
	out := &procurementcontract.CreateOrderResult{
		OK: result.OK, OrderID: result.OrderID, OrderNo: result.OrderNo,
		Status: result.Status, Amount: result.Amount, Currency: result.Currency,
		ErrorCode: result.ErrorCode, ErrorMessage: result.ErrorMessage,
	}
	if result.Fulfillment != nil {
		fulfillment := fromUpstreamFulfillment(result.Fulfillment)
		fulfillment.UpstreamAmount = result.Amount
		fulfillment.UpstreamCurrency = result.Currency
		successCount := countFulfillmentItems(result.Fulfillment.DeliveryData)
		if successCount <= 0 {
			successCount = expectedQty
		}
		if successCount <= 0 {
			successCount = 1
		}
		fulfillment.SuccessCount = successCount
		out.Fulfillment = fulfillment
	}
	return out
}

func countFulfillmentItems(data jsonmap.JSON) int {
	if len(data) == 0 {
		return 0
	}
	switch items := data["items"].(type) {
	case []jsonmap.JSON:
		return len(items)
	case []map[string]any:
		return len(items)
	case []any:
		return len(items)
	default:
		return 0
	}
}

func fromUpstreamOrderDetail(detail *upstream.UpstreamOrderDetail) *procurementcontract.UpstreamOrder {
	if detail == nil {
		return nil
	}
	result := &procurementcontract.UpstreamOrder{
		OrderID:        detail.OrderID,
		OrderNo:        detail.OrderNo,
		Status:         detail.Status,
		Amount:         detail.Amount,
		RefundedAmount: detail.RefundedAmount,
		Currency:       detail.Currency,
		ExpectedCount:  detail.ExpectedCount,
		SuccessCount:   detail.SuccessCount,
		FailedCount:    detail.FailedCount,
		RefundRecords:  detail.RefundRecords,
	}
	if detail.Fulfillment != nil {
		fulfillment := fromUpstreamFulfillment(detail.Fulfillment)
		fulfillment.UpstreamAmount = detail.Amount
		fulfillment.UpstreamCurrency = detail.Currency
		fulfillment.SuccessCount = detail.SuccessCount
		fulfillment.FailedCount = detail.FailedCount
		result.Fulfillment = fulfillment
	}
	return result
}

func fromUpstreamFulfillment(value *upstream.UpstreamFulfillment) *procurementcontract.Fulfillment {
	if value == nil {
		return nil
	}
	return &procurementcontract.Fulfillment{
		Type: value.Type, Status: value.Status, Payload: value.Payload,
		DeliveryData: value.DeliveryData, DeliveredAt: value.DeliveredAt,
	}
}

func extractStringSlice(spec jsonmap.JSON, key string) []string {
	if len(spec) == 0 {
		return nil
	}
	raw, ok := spec[key]
	if !ok || raw == nil {
		return nil
	}
	switch typed := raw.(type) {
	case []string:
		return typed
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	default:
		return nil
	}
}

func extractSpecString(spec jsonmap.JSON, key string) string {
	if len(spec) == 0 {
		return ""
	}
	if s, ok := spec[key].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func extractSpecInt(spec jsonmap.JSON, key string) int {
	if len(spec) == 0 {
		return 0
	}
	switch v := spec[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	default:
		return 0
	}
}
