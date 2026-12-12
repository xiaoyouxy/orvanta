package application

import (
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
)

// HandleUpstreamCallback 处理上游回调通知
func (s *Service) HandleUpstreamCallback(procurementOrderID uint, upstreamStatus string, fulfillment *procurementcontract.Fulfillment) error {
	procOrder, err := s.procRepo.GetByID(procurementOrderID)
	if err != nil {
		return fmt.Errorf("load procurement order: %w", err)
	}
	if procOrder == nil {
		return procurementcontract.ErrNotFound
	}

	now := time.Now()
	upstreamStatus = strings.ToLower(strings.TrimSpace(upstreamStatus))

	// 状态机守卫：已进入终态的采购单不再接受交付 / 取消回调
	if !isUpstreamTransitionAllowed(procOrder.Status, upstreamStatus) {
		logger.Warnw("procurement_callback_transition_rejected",
			"procurement_order_id", procOrder.ID,
			"current_status", procOrder.Status,
			"upstream_status", upstreamStatus,
		)
		return nil
	}

	switch upstreamStatus {
	case "delivered", "completed", "fulfilled":
		// 先在一个事务里复核本地订单、写交付记录并置为已交付（幂等），再推进采购单状态；
		// 写入失败时采购单保持非终态以便上游重试
		delivered := true
		if s.orderLifecycle != nil {
			var err error
			delivered, err = s.createUpstreamFulfillment(procOrder.LocalOrderID, fulfillment, now)
			if err != nil {
				logger.Warnw("procurement_create_fulfillment_failed",
					"procurement_order_id", procOrder.ID,
					"local_order_id", procOrder.LocalOrderID,
					"error", err,
				)
				return err
			}
		}

		// 更新采购单状态（同步回填轮询期才拿到的真实上游金额与已开通数量）
		updates := map[string]interface{}{
			"updated_at": now,
		}
		if fulfillment != nil {
			updates["upstream_payload"] = fulfillment.Payload
			if strings.TrimSpace(fulfillment.UpstreamAmount) != "" {
				updates["upstream_amount"] = strings.TrimSpace(fulfillment.UpstreamAmount)
			}
			if strings.TrimSpace(fulfillment.UpstreamCurrency) != "" {
				updates["upstream_currency"] = strings.TrimSpace(fulfillment.UpstreamCurrency)
			}
			if fulfillment.SuccessCount > 0 {
				updates["delivered_quantity"] = fulfillment.SuccessCount
			} else if procOrder.ExpectedQuantity > 0 {
				updates["delivered_quantity"] = procOrder.ExpectedQuantity
			}
		}
		// 资产落库钩子（幂等）：在推进采购单为 fulfilled 前执行，若落库瞬态失败可随轮询重试收敛。
		if delivered && s.fulfillmentHook != nil {
			if hookErr := s.fulfillmentHook.OnProcurementFulfilled(procOrder, fulfillment); hookErr != nil {
				logger.Warnw("procurement_fulfillment_hook_failed",
					"procurement_order_id", procOrder.ID,
					"local_order_id", procOrder.LocalOrderID,
					"error", hookErr,
				)
				return hookErr
			}
		}
		fulfilled, err := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusFulfilled, updates)
		if err != nil {
			return fmt.Errorf("update procurement status: %w", err)
		}
		if !fulfilled {
			// 回调与轮询/巡检并发：已由另一路径完成交付，避免重复通知
			return nil
		}

		if !delivered {
			// 本地订单已全额退款或取消：上游货已到但不能再发给买家。
			// 交付内容只留在采购单上，交给管理员人工处理（向上游申请退款等）。
			logger.Warnw("procurement_fulfilled_after_local_refund",
				"procurement_order_id", procOrder.ID,
				"local_order_id", procOrder.LocalOrderID,
			)
			s.notifyProcurementFailure(procOrder, "upstream delivered after local order was refunded or canceled")
			return nil
		}

		// 如果有父订单，同步父订单状态
		localOrder, _ := s.orderRepo.GetByID(procOrder.LocalOrderID)
		if localOrder != nil && localOrder.ParentID != nil && s.orderLifecycle != nil {
			if status, syncErr := s.orderLifecycle.SyncParentStatus(*localOrder.ParentID, now); syncErr != nil {
				logger.Warnw("procurement_sync_parent_status_failed",
					"procurement_order_id", procOrder.ID,
					"parent_order_id", *localOrder.ParentID,
					"error", syncErr,
				)
			} else {
				if status == "" {
					status = constants.OrderStatusDelivered
				}
				if status != constants.OrderStatusCanceled {
					_, _ = s.orderLifecycle.EnqueueStatusEmail(*localOrder.ParentID, status)
				}
			}
		} else if localOrder != nil && s.orderLifecycle != nil {
			_, _ = s.orderLifecycle.EnqueueStatusEmail(localOrder.ID, constants.OrderStatusDelivered)
		}

		// 触发下游回调（多级连跳：本站作为中间节点，通知下游交付完成）
		if s.downstreamCallback != nil {
			s.downstreamCallback.EnqueueCallback(procOrder.LocalOrderID)
			// 如果有父订单，也通知父订单的下游
			if localOrder != nil && localOrder.ParentID != nil {
				s.downstreamCallback.EnqueueCallback(*localOrder.ParentID)
			}
		}

		// 通知 Bot 订单已交付
		if s.botNotifier != nil && localOrder != nil {
			notifyOrderID := localOrder.ID
			if localOrder.ParentID != nil {
				notifyOrderID = *localOrder.ParentID
			}
			go s.botNotifier.NotifyBotOrderFulfilled(localOrder.UserID, notifyOrderID)
		}

		logger.Infow("procurement_order_fulfilled",
			"procurement_order_id", procOrder.ID,
			"local_order_id", procOrder.LocalOrderID,
		)

	case "canceled":
		updates := map[string]interface{}{
			"updated_at": now,
		}
		canceled, err := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusCanceled, updates)
		if err != nil {
			return fmt.Errorf("update procurement status: %w", err)
		}
		if !canceled {
			return nil
		}

		if s.operationTerminationHook != nil {
			if hookErr := s.operationTerminationHook.MarkOperationTerminatedByOrderID(procOrder.LocalOrderID, constants.StaticIPOperationStatusCanceled, "upstream canceled order"); hookErr != nil {
				logger.Warnw("procurement_operation_termination_hook_failed",
					"procurement_order_id", procOrder.ID,
					"local_order_id", procOrder.LocalOrderID,
					"status", constants.StaticIPOperationStatusCanceled,
					"error", hookErr,
				)
			}
		}

		// 回退本地订单状态并通知管理员
		s.rollbackLocalOrderOnProcurementFailure(procOrder, "upstream canceled order")

		logger.Infow("procurement_order_canceled_by_upstream",
			"procurement_order_id", procOrder.ID,
			"local_order_id", procOrder.LocalOrderID,
		)
	case "refunded", "partially_refunded":
		updates := map[string]interface{}{
			"updated_at": now,
		}
		if fulfillment != nil {
			updates["upstream_payload"] = fulfillment.Payload
		}
		targetStatus := constants.ProcurementStatusPartiallyRefunded
		if upstreamStatus == "refunded" {
			targetStatus = constants.ProcurementStatusRefunded
		}
		if _, err := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, targetStatus, updates); err != nil {
			return fmt.Errorf("update procurement status: %w", err)
		}
		logger.Infow("procurement_order_refunded",
			"procurement_order_id", procOrder.ID,
			"local_order_id", procOrder.LocalOrderID,
			"upstream_status", upstreamStatus,
			"local_status", targetStatus,
		)

	case "partial_failed":
		successCount := 0
		failedCount := 0
		hasDeliverablePayload := false
		if fulfillment != nil {
			successCount = fulfillment.SuccessCount
			failedCount = fulfillment.FailedCount
			hasDeliverablePayload = strings.TrimSpace(fulfillment.Payload) != "" || len(fulfillment.DeliveryData) > 0
		}
		expectedQty := procOrder.ExpectedQuantity
		if expectedQty <= 0 && successCount+failedCount > 0 {
			expectedQty = successCount + failedCount
		}
		if expectedQty > successCount {
			failedCount = expectedQty - successCount
		}
		errMsg := fmt.Sprintf("partial provisioning: %d/%d succeeded, %d failed", successCount, expectedQty, failedCount)
		updates := map[string]interface{}{
			"delivered_quantity": successCount,
			"error_message":      errMsg,
			"updated_at":         now,
		}
		if fulfillment != nil {
			if strings.TrimSpace(fulfillment.Payload) != "" {
				updates["upstream_payload"] = fulfillment.Payload
			}
			if strings.TrimSpace(fulfillment.UpstreamAmount) != "" {
				updates["upstream_amount"] = strings.TrimSpace(fulfillment.UpstreamAmount)
			}
			if strings.TrimSpace(fulfillment.UpstreamCurrency) != "" {
				updates["upstream_currency"] = strings.TrimSpace(fulfillment.UpstreamCurrency)
			}
		}
		if successCount > 0 && hasDeliverablePayload {
			delivered := true
			if s.orderLifecycle != nil {
				var err error
				delivered, err = s.createUpstreamFulfillment(procOrder.LocalOrderID, fulfillment, now)
				if err != nil {
					logger.Warnw("procurement_partial_create_fulfillment_failed",
						"procurement_order_id", procOrder.ID,
						"local_order_id", procOrder.LocalOrderID,
						"error", err,
					)
					return err
				}
			}
			if delivered && s.fulfillmentHook != nil {
				if hookErr := s.fulfillmentHook.OnProcurementFulfilled(procOrder, fulfillment); hookErr != nil {
					logger.Warnw("procurement_partial_fulfillment_hook_failed",
						"procurement_order_id", procOrder.ID,
						"local_order_id", procOrder.LocalOrderID,
						"error", hookErr,
					)
					return hookErr
				}
			}
			updated, err := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusPartiallyRefunded, updates)
			if err != nil {
				return fmt.Errorf("update procurement status (partial_failed): %w", err)
			}
			if !updated {
				return nil
			}
			if !delivered {
				logger.Warnw("procurement_partial_fulfilled_after_local_refund",
					"procurement_order_id", procOrder.ID,
					"local_order_id", procOrder.LocalOrderID,
				)
				s.notifyProcurementFailure(procOrder, "upstream partially delivered after local order was refunded or canceled")
				return nil
			}
			if s.OrderRefund != nil && failedCount > 0 && expectedQty > 0 {
				if refundErr := s.OrderRefund.RefundProcurementFailure(procurementcontract.AutoRefundInput{
					OrderID:     procOrder.LocalOrderID,
					FailedCount: failedCount,
					TotalCount:  expectedQty,
					Reference:   fmt.Sprintf("proc_order_partial_refund:%d", procOrder.ID),
					Remark:      errMsg,
				}); refundErr != nil {
					logger.Errorw("procurement_partial_refund_failed",
						"procurement_order_id", procOrder.ID,
						"local_order_id", procOrder.LocalOrderID,
						"failed_count", failedCount,
						"total_count", expectedQty,
						"error", refundErr,
					)
				}
			}
			localOrder, _ := s.orderRepo.GetByID(procOrder.LocalOrderID)
			if localOrder != nil && localOrder.ParentID != nil && s.orderLifecycle != nil {
				if _, syncErr := s.orderLifecycle.SyncParentStatus(*localOrder.ParentID, now); syncErr != nil {
					logger.Warnw("procurement_partial_sync_parent_status_failed",
						"procurement_order_id", procOrder.ID,
						"parent_order_id", *localOrder.ParentID,
						"error", syncErr,
					)
				}
			}
			if s.downstreamCallback != nil {
				s.downstreamCallback.EnqueueCallback(procOrder.LocalOrderID)
				if localOrder != nil && localOrder.ParentID != nil {
					s.downstreamCallback.EnqueueCallback(*localOrder.ParentID)
				}
			}
			logger.Warnw("procurement_partial_provisioning_delivered_and_refunded",
				"procurement_order_id", procOrder.ID,
				"local_order_id", procOrder.LocalOrderID,
				"delivered_quantity", successCount,
				"failed_quantity", failedCount,
				"expected_quantity", expectedQty,
			)
			s.notifyProcurementFailure(procOrder, errMsg)
			return nil
		}
		rejected, err := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusRejected, updates)
		if err != nil {
			return fmt.Errorf("update procurement status (partial_failed): %w", err)
		}
		if !rejected {
			return nil
		}
		if s.operationTerminationHook != nil {
			if hookErr := s.operationTerminationHook.MarkOperationTerminatedByOrderID(procOrder.LocalOrderID, constants.StaticIPOperationStatusFailed, errMsg); hookErr != nil {
				logger.Warnw("procurement_operation_termination_hook_failed",
					"procurement_order_id", procOrder.ID,
					"local_order_id", procOrder.LocalOrderID,
					"status", constants.StaticIPOperationStatusFailed,
					"error", hookErr,
				)
			}
		}
		logger.Warnw("procurement_partial_provisioning_suspended",
			"procurement_order_id", procOrder.ID,
			"local_order_id", procOrder.LocalOrderID,
			"delivered_quantity", successCount,
			"expected_quantity", expectedQty,
		)
		s.notifyProcurementFailure(procOrder, errMsg)

	case "provision_failed":
		errMsg := "upstream provisioning failed"
		updates := map[string]interface{}{
			"error_message": errMsg,
			"updated_at":    now,
		}
		var localOrder *procurementdomain.LocalOrder
		if s.orderRepo != nil && procOrder.LocalOrderID > 0 {
			var orderErr error
			localOrder, orderErr = s.orderRepo.GetByID(procOrder.LocalOrderID)
			if orderErr != nil {
				return fmt.Errorf("load local order (provision_failed): %w", orderErr)
			}
		}
		targetStatus := constants.ProcurementStatusRejected
		if localOrder != nil && localOrder.UserID > 0 && s.OrderRefund != nil {
			targetStatus = constants.ProcurementStatusFailedDefinitive
		}
		updated, err := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, targetStatus, updates)
		if err != nil {
			return fmt.Errorf("update procurement status (provision_failed): %w", err)
		}
		if !updated {
			return nil
		}
		if targetStatus == constants.ProcurementStatusFailedDefinitive && s.OrderRefund != nil {
			qty := procOrder.ExpectedQuantity
			if qty <= 0 {
				qty = 1
			}
			if refundErr := s.OrderRefund.RefundProcurementFailure(procurementcontract.AutoRefundInput{
				OrderID:     procOrder.LocalOrderID,
				FailedCount: qty,
				TotalCount:  qty,
				Reference:   fmt.Sprintf("proc_order_refund:%d", procOrder.ID),
				Remark:      errMsg,
			}); refundErr != nil {
				logger.Errorw("procurement_auto_refund_failed",
					"procurement_order_id", procOrder.ID,
					"local_order_id", procOrder.LocalOrderID,
					"error", refundErr,
				)
			}
			if localOrder != nil && localOrder.ParentID != nil && s.orderLifecycle != nil {
				if _, syncErr := s.orderLifecycle.SyncParentStatus(*localOrder.ParentID, now); syncErr != nil {
					logger.Warnw("procurement_provision_failed_sync_parent_status_failed",
						"procurement_order_id", procOrder.ID,
						"parent_order_id", *localOrder.ParentID,
						"error", syncErr,
					)
				}
			}
		}
		if s.operationTerminationHook != nil {
			if hookErr := s.operationTerminationHook.MarkOperationTerminatedByOrderID(procOrder.LocalOrderID, constants.StaticIPOperationStatusFailed, errMsg); hookErr != nil {
				logger.Warnw("procurement_operation_termination_hook_failed",
					"procurement_order_id", procOrder.ID,
					"local_order_id", procOrder.LocalOrderID,
					"status", constants.StaticIPOperationStatusFailed,
					"error", hookErr,
				)
			}
		}
		s.rollbackLocalOrderOnProcurementFailure(procOrder, errMsg)

	default:
		logger.Warnw("procurement_unknown_upstream_status",
			"procurement_order_id", procOrder.ID,
			"upstream_status", upstreamStatus,
		)
	}

	return nil
}

// createUpstreamFulfillment 复核本地订单后写入上游交付记录并置为已交付；订单已退款/取消时返回 false
func (s *Service) createUpstreamFulfillment(orderID uint, uf *procurementcontract.Fulfillment, now time.Time) (bool, error) {
	return s.orderLifecycle.DeliverUpstreamOrder(orderID, uf, now)
}

// isUpstreamTransitionAllowed 上游回调允许的采购单状态转换：
// 已交付、已全额退款、已取消的采购单不再接受 delivered / canceled；
// 退款类回调基本不受限（部分退款可能先于交付到达），但全额退款是终态，
// 迟到的部分退款通知不能把它降级，否则采购单又能接收交付。
func isUpstreamTransitionAllowed(current, upstreamStatus string) bool {
	switch upstreamStatus {
	case "partially_refunded":
		return current != constants.ProcurementStatusRefunded
	case "partial_failed":
		if current == constants.ProcurementStatusPartiallyRefunded {
			return false
		}
		fallthrough
	case "delivered", "completed", "fulfilled", "canceled", "provision_failed":
		switch current {
		case constants.ProcurementStatusFulfilled, constants.ProcurementStatusCompleted,
			constants.ProcurementStatusRefunded, constants.ProcurementStatusCanceled,
			constants.ProcurementStatusRejected, constants.ProcurementStatusFailedDefinitive:
			return false
		}
	}
	return true
}
