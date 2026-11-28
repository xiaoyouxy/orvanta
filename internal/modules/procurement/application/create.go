package application

import (
	"errors"
	"fmt"
	"strings"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"

	"github.com/google/uuid"
)

// CreateForOrder 为已支付订单创建采购单（上游交付类型）
func (s *Service) CreateForOrder(orderID uint) error {
	order, err := s.orderRepo.GetByID(orderID)
	if err != nil {
		return fmt.Errorf("load order: %w", err)
	}
	if order == nil {
		return procurementcontract.ErrOrderNotFound
	}

	// 父订单有子订单：遍历子订单。单个子订单失败不能挡住其余子订单的采购。
	if order.ParentID == nil && len(order.Children) > 0 {
		var errs []error
		for i := range order.Children {
			child := &order.Children[i]
			if !s.hasUpstreamItems(child) {
				continue
			}
			if err := s.createProcurementForSingleOrder(child); err != nil && !errors.Is(err, procurementcontract.ErrExists) {
				logger.Warnw("procurement_create_child_failed",
					"parent_order_id", orderID,
					"child_order_id", child.ID,
					"error", err,
				)
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	}

	// 单订单
	if !s.hasUpstreamItems(order) {
		return nil
	}
	return s.createProcurementForSingleOrder(order)
}

// createProcurementForSingleOrder 为单个订单创建采购单
func (s *Service) createProcurementForSingleOrder(order *procurementdomain.LocalOrder) error {
	// 检查是否已存在
	existing, err := s.procRepo.GetByLocalOrderID(order.ID)
	if err != nil {
		return fmt.Errorf("check existing procurement: %w", err)
	}
	if existing != nil {
		return procurementcontract.ErrExists
	}

	var (
		connectionID     uint
		actionType       = constants.ProcurementActionPurchase
		expectedQuantity int
		upstreamSpec     jsonmap.JSON
	)

	// 优先检查是否为静态 IP 续费等关联操作订单（强路由到实例出生连接，不受商品新购路由切换影响）。
	if s.operationResolver != nil {
		opSpec, resolved, err := s.operationResolver.ResolveForOrder(order.ID)
		if err != nil {
			return fmt.Errorf("resolve procurement operation: %w", err)
		}
		if resolved && opSpec != nil {
			connectionID = opSpec.ConnectionID
			if strings.TrimSpace(opSpec.ActionType) != "" {
				actionType = strings.TrimSpace(opSpec.ActionType)
			}
			expectedQuantity = opSpec.ExpectedQuantity
			upstreamSpec = opSpec.TargetSpec
		}
	}

	if connectionID == 0 {
		if len(order.Items) == 0 {
			return fmt.Errorf("order %d has no items", order.ID)
		}
		item := order.Items[0]
		expectedQuantity = item.Quantity

		routeOwned := false
		if s.PurchaseRouteResolver != nil && item.SKUID > 0 {
			routeSpec, owned, routeErr := s.PurchaseRouteResolver.ResolvePurchaseRoute(item.SKUID, nil)
			if owned {
				routeOwned = true
				if routeErr != nil {
					if errors.Is(routeErr, procurementcontract.ErrNoHealthyStaticIPRoute) {
						fallbackConnID := uint(0)
						if routeSpec != nil {
							fallbackConnID = routeSpec.ConnectionID
						}
						errMsg := procurementcontract.ErrNoHealthyStaticIPRoute.Error()
						procOrder := &procurementdomain.Order{
							ConnectionID:     fallbackConnID,
							LocalOrderID:     order.ID,
							LocalOrderNo:     order.OrderNo,
							ExternalReqNo:    order.OrderNo,
							ActionType:       actionType,
							ExpectedQuantity: expectedQuantity,
							UpstreamSpec:     upstreamSpec,
							Status:           constants.ProcurementStatusFailedDefinitive,
							LocalSellAmount:  order.TotalAmount,
							Currency:         order.Currency,
							ErrorMessage:     errMsg,
							TraceID:          uuid.NewString(),
						}
						if createErr := s.procRepo.Create(procOrder); createErr != nil {
							return fmt.Errorf("create definitive failed procurement order: %w", createErr)
						}
						logger.Warnw("procurement_no_healthy_static_ip_route",
							"procurement_order_id", procOrder.ID,
							"local_order_id", order.ID,
							"local_sku_id", item.SKUID,
							"connection_id", fallbackConnID,
						)
						if s.OrderRefund != nil {
							if refundErr := s.OrderRefund.RefundProcurementFailure(procurementcontract.AutoRefundInput{
								OrderID:     order.ID,
								FailedCount: expectedQuantity,
								TotalCount:  expectedQuantity,
								Reference:   fmt.Sprintf("proc_order_refund:%d", procOrder.ID),
								Remark:      errMsg,
							}); refundErr != nil {
								logger.Errorw("procurement_auto_refund_failed",
									"procurement_order_id", procOrder.ID,
									"local_order_id", order.ID,
									"error", refundErr,
								)
							}
						}
						s.notifyProcurementFailure(procOrder, errMsg)
						return nil
					}
					return fmt.Errorf("resolve static ip purchase route: %w", routeErr)
				}
				if routeSpec == nil || routeSpec.ConnectionID == 0 {
					return fmt.Errorf("resolve static ip purchase route: empty route spec for sku %d", item.SKUID)
				}
				connectionID = routeSpec.ConnectionID
				spec := make(jsonmap.JSON, len(routeSpec.UpstreamSpec)+5)
				for k, v := range routeSpec.UpstreamSpec {
					spec[k] = v
				}
				if routeSpec.RouteID > 0 {
					if _, exists := spec["route_id"]; !exists {
						spec["route_id"] = routeSpec.RouteID
					}
				}
				if offerKey := strings.TrimSpace(routeSpec.ProviderOfferKey); offerKey != "" {
					if _, exists := spec["offer_key"]; !exists {
						spec["offer_key"] = offerKey
					}
				}
				if renewKey := strings.TrimSpace(routeSpec.RenewSpecKey); renewKey != "" {
					if _, exists := spec["renew_spec_key"]; !exists {
						spec["renew_spec_key"] = renewKey
					}
				}
				if _, exists := spec["tried_connection_ids"]; !exists {
					spec["tried_connection_ids"] = []uint{routeSpec.ConnectionID}
				}
				if routeSpec.ProductLineID > 0 {
					if _, exists := spec["product_line_id"]; !exists {
						spec["product_line_id"] = routeSpec.ProductLineID
					}
				}
				upstreamSpec = spec
			} else if routeErr != nil {
				return fmt.Errorf("resolve static ip purchase route: %w", routeErr)
			}
		}

		if !routeOwned {
			foundConnID, found, err := s.mappingRepo.FindConnectionID(item.ProductID)
			if err != nil {
				return fmt.Errorf("lookup product mapping: %w", err)
			}
			if !found {
				return fmt.Errorf("no product mapping for product %d", item.ProductID)
			}
			connectionID = foundConnID
		}
	}

	procOrder := &procurementdomain.Order{
		ConnectionID:     connectionID,
		LocalOrderID:     order.ID,
		LocalOrderNo:     order.OrderNo,
		ExternalReqNo:    order.OrderNo,
		ActionType:       actionType,
		ExpectedQuantity: expectedQuantity,
		UpstreamSpec:     upstreamSpec,
		Status:           "pending",
		LocalSellAmount:  order.TotalAmount,
		Currency:         order.Currency,
		TraceID:          uuid.NewString(),
	}

	if err := s.procRepo.Create(procOrder); err != nil {
		return fmt.Errorf("create procurement order: %w", err)
	}

	logger.Infow("procurement_order_created",
		"procurement_order_id", procOrder.ID,
		"local_order_id", order.ID,
		"connection_id", connectionID,
	)

	// 入队提交任务
	if s.queue != nil {
		if err := s.queue.EnqueueSubmit(procOrder.ID, 0); err != nil {
			logger.Warnw("procurement_enqueue_submit_failed",
				"procurement_order_id", procOrder.ID,
				"error", err,
			)
		}
	}

	return nil
}

// hasUpstreamItems 检查订单是否包含上游交付类型的商品
func (s *Service) hasUpstreamItems(order *procurementdomain.LocalOrder) bool {
	for _, item := range order.Items {
		if strings.TrimSpace(item.FulfillmentType) == constants.FulfillmentTypeUpstream {
			return true
		}
	}
	return false
}
