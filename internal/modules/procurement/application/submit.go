package application

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

// SubmitToUpstream Worker 调用：向上游站点提交采购单
func (s *Service) SubmitToUpstream(procurementOrderID uint) error {
	procOrder, err := s.procRepo.GetByID(procurementOrderID)
	if err != nil {
		return fmt.Errorf("load procurement order: %w", err)
	}
	if procOrder == nil {
		return procurementcontract.ErrNotFound
	}

	// 校验状态：支持 pending/failed 首次或失败重试提交，以及 submitted 超时后的先查单恢复
	if procOrder.Status != constants.ProcurementStatusPending &&
		procOrder.Status != constants.ProcurementStatusFailed &&
		procOrder.Status != constants.ProcurementStatusSubmitted {
		return procurementcontract.ErrStatusInvalid
	}

	// 获取连接和适配器
	connection, err := s.connections.Open(procOrder.ConnectionID)
	if err != nil {
		s.markProcurementError(procOrder, fmt.Sprintf("load connection failed: %v", err))
		return fmt.Errorf("load connection: %w", err)
	}
	if connection == nil {
		s.rejectProcurement(procOrder, fmt.Sprintf("connection %d not found", procOrder.ConnectionID))
		return nil // 永久性错误，不重试
	}

	// 加载本地订单获取 SKU 信息
	localOrder, err := s.orderRepo.GetByID(procOrder.LocalOrderID)
	if err != nil {
		s.markProcurementError(procOrder, fmt.Sprintf("load local order failed: %v", err))
		return fmt.Errorf("load local order: %w", err)
	}
	if localOrder == nil {
		s.rejectProcurement(procOrder, fmt.Sprintf("local order %d not found", procOrder.LocalOrderID))
		return nil // 永久性错误，不重试
	}

	reqNo := strings.TrimSpace(procOrder.ExternalReqNo)
	if reqNo == "" {
		reqNo = strings.TrimSpace(localOrder.OrderNo)
	}

	// submitted 状态表示上次请求可能已发往上游但结果不确定（超时/宕机）：必须先查单，绝不盲目重复扣款。
	// 若 submitted_at 仍在租约窗口（45s，大于 30s HTTP 超时）内且非延迟重试触发，说明另一 Worker 正在提交中，直接跳过。
	if procOrder.Status == constants.ProcurementStatusSubmitted {
		if procOrder.NextRetryAt == nil && procOrder.SubmittedAt != nil && time.Since(*procOrder.SubmittedAt) < 45*time.Second {
			return nil
		}
		probeCtx, probeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		existing, probeErr := connection.FindOrderByReqNo(probeCtx, procOrder.ActionType, reqNo, procOrder.SubmittedAt, procOrder.UpstreamSpec)
		probeCancel()
		if probeErr != nil {
			now := time.Now()
			if procOrder.RetryCount < connection.RetryMax() {
				intervals := parseRetryIntervals(connection.RetryIntervals())
				idx := procOrder.RetryCount
				if idx >= len(intervals) {
					idx = len(intervals) - 1
				}
				delay := intervals[idx]
				nextRetry := now.Add(delay)
				_, _ = s.procRepo.UpdateStatus(procOrder.ID, constants.ProcurementStatusSubmitted, constants.ProcurementStatusSubmitted, map[string]interface{}{
					"retry_count":   procOrder.RetryCount + 1,
					"next_retry_at": &nextRetry,
					"error_message": fmt.Sprintf("reconcile submitted order failed: %v", probeErr),
					"updated_at":    now,
				})
				if s.queue != nil {
					_ = s.queue.EnqueueSubmit(procOrder.ID, delay)
				}
				return nil
			}
			s.rejectProcurement(procOrder, fmt.Sprintf("reconcile submitted order exhausted retries: %v", probeErr))
			return fmt.Errorf("reconcile submitted order failed: %w", probeErr)
		}
		if existing != nil && (existing.OrderID > 0 || strings.TrimSpace(existing.OrderNo) != "") {
			now := time.Now()
			upstreamFields := map[string]interface{}{
				"upstream_order_id": existing.OrderID,
				"upstream_order_no": existing.OrderNo,
				"upstream_currency": existing.Currency,
				"updated_at":        now,
			}
			if strings.TrimSpace(existing.Amount) != "" {
				upstreamFields["upstream_amount"] = existing.Amount
			}
			updates := maps.Clone(upstreamFields)
			updates["error_message"] = ""
			updates["retry_count"] = 0
			accepted, err := s.procRepo.UpdateStatus(procOrder.ID, constants.ProcurementStatusSubmitted, constants.ProcurementStatusAccepted, updates)
			if err != nil {
				return fmt.Errorf("update reconciled procurement status: %w", err)
			}
			if !accepted {
				return s.recordUpstreamOrderAfterStatusChanged(procOrder.ID, existing.OrderNo, upstreamFields)
			}
			_ = s.orderRepo.UpdateStatus(localOrder.ID, constants.OrderStatusFulfilling, map[string]interface{}{"updated_at": now})
			if existing.Fulfillment != nil && mapProcurementUpstreamStatus(existing.Status) == "delivered" {
				if cbErr := s.HandleUpstreamCallback(procOrder.ID, "delivered", existing.Fulfillment); cbErr != nil {
					logger.Warnw("procurement_reconciled_sync_fulfillment_failed",
						"procurement_order_id", procOrder.ID,
						"upstream_order_no", existing.OrderNo,
						"error", cbErr,
					)
					if s.queue != nil {
						_ = s.queue.EnqueuePoll(procOrder.ID, 5*time.Second)
					}
				}
				return nil
			}
			if s.queue != nil {
				pollDelay := 30 * time.Second
				if !connection.SupportsWebhook() {
					pollDelay = 5 * time.Second
				}
				_ = s.queue.EnqueuePoll(procOrder.ID, pollDelay)
			}
			return nil
		}
		if !connection.IdempotentOnReqOrderNo() {
			s.rejectProcurement(procOrder, "upstream submission outcome uncertain and order not found by req_no; manual verification required")
			return nil
		}
	}

	// 本地订单已退款/取消等不再需要采购（如巡检补投的历史积压单），不能再去上游扣款
	if localOrder.Status != constants.OrderStatusPaid && localOrder.Status != constants.OrderStatusFulfilling {
		s.rejectProcurement(procOrder, fmt.Sprintf("local order %d status %s no longer needs procurement", localOrder.ID, localOrder.Status))
		return nil // 永久性错误，不重试
	}

	actionType := strings.TrimSpace(procOrder.ActionType)
	if actionType == "" {
		actionType = constants.ProcurementActionPurchase
	}
	if (actionType == constants.ProcurementActionRenew || actionType == constants.ProcurementActionChangeBandwidth) && s.operationResolver != nil {
		opSpec, resolved, resolveErr := s.operationResolver.ResolveForOrder(procOrder.LocalOrderID)
		if resolveErr != nil {
			s.markProcurementError(procOrder, fmt.Sprintf("resolve static ip operation failed: %v", resolveErr))
			return fmt.Errorf("resolve static ip operation: %w", resolveErr)
		}
		if resolved && opSpec != nil && len(opSpec.TargetSpec) > 0 {
			if procOrder.UpstreamSpec == nil {
				procOrder.UpstreamSpec = jsonmap.JSON{}
			}
			for _, key := range []string{
				"operation_conflict",
				"operation_conflict_reason",
				"already_satisfied",
				"already_satisfied_reason",
			} {
				if val, exists := opSpec.TargetSpec[key]; exists {
					procOrder.UpstreamSpec[key] = val
				}
			}
		}
	}

	if conflict, ok := procOrder.UpstreamSpec["operation_conflict"].(bool); ok && conflict {
		errMsg := "static ip instance already has another pending operation"
		if rawReason, ok := procOrder.UpstreamSpec["operation_conflict_reason"].(string); ok && strings.TrimSpace(rawReason) != "" {
			errMsg = strings.TrimSpace(rawReason)
		}
		return s.handleSubmitFailure(procOrder, connection, errMsg, false, "operation_conflict")
	}

	if satisfied, ok := procOrder.UpstreamSpec["already_satisfied"].(bool); ok && satisfied {
		errMsg := "static ip instance bandwidth already satisfies target"
		if rawReason, ok := procOrder.UpstreamSpec["already_satisfied_reason"].(string); ok && strings.TrimSpace(rawReason) != "" {
			errMsg = strings.TrimSpace(rawReason)
		}
		return s.handleSubmitFailure(procOrder, connection, errMsg, false, "already_satisfied")
	}

	if actionType == constants.ProcurementActionPurchase && !connection.AllowNewPurchase() {
		s.rejectProcurement(procOrder, fmt.Sprintf("connection %d disabled for new purchases", procOrder.ConnectionID))
		return nil
	}
	if actionType == constants.ProcurementActionRenew && !connection.AllowRenew() {
		s.rejectProcurement(procOrder, fmt.Sprintf("connection %d disabled for renewals", procOrder.ConnectionID))
		return nil
	}

	var req procurementcontract.CreateOrderRequest
	if actionType == constants.ProcurementActionRenew {
		if len(procOrder.UpstreamSpec) > 0 {
			var (
				earliestExpireAt     time.Time
				hasEarliestExpire    bool
				cutoffMinutes        int
				supportsExpiredRenew bool
			)
			if rawExpire, ok := procOrder.UpstreamSpec["earliest_expire_at"].(string); ok {
				trimmed := strings.TrimSpace(rawExpire)
				if parsed, parseErr := time.Parse(time.RFC3339Nano, trimmed); parseErr == nil {
					earliestExpireAt = parsed.UTC()
					hasEarliestExpire = true
				} else if parsed, parseErr := time.Parse(time.RFC3339, trimmed); parseErr == nil {
					earliestExpireAt = parsed.UTC()
					hasEarliestExpire = true
				}
			}
			switch v := procOrder.UpstreamSpec["renew_cutoff_minutes"].(type) {
			case int:
				cutoffMinutes = v
			case int64:
				cutoffMinutes = int(v)
			case uint:
				cutoffMinutes = int(v)
			case uint64:
				cutoffMinutes = int(v)
			case float64:
				cutoffMinutes = int(v)
			case string:
				if parsed, parseErr := strconv.Atoi(strings.TrimSpace(v)); parseErr == nil {
					cutoffMinutes = parsed
				}
			}
			if rawSupports, ok := procOrder.UpstreamSpec["supports_expired_renew"].(bool); ok {
				supportsExpiredRenew = rawSupports
			}

			if hasEarliestExpire {
				now := time.Now().UTC()
				pastExpired := !supportsExpiredRenew && !now.Before(earliestExpireAt)
				pastCutoff := cutoffMinutes > 0 && !now.Add(time.Duration(cutoffMinutes)*time.Minute).Before(earliestExpireAt)
				if pastExpired || pastCutoff {
					errMsg := "renew cutoff window closed"
					if pastExpired {
						errMsg = "instance expired and provider does not support expired renewal"
					}
					failed, updateErr := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusFailedDefinitive, map[string]interface{}{
						"error_message": errMsg,
						"updated_at":    now,
					})
					if updateErr != nil {
						return fmt.Errorf("update procurement status (failed_definitive): %w", updateErr)
					}
					if !failed {
						return nil
					}
					logger.Warnw("procurement_renew_precheck_blocked",
						"procurement_order_id", procOrder.ID,
						"local_order_id", procOrder.LocalOrderID,
						"earliest_expire_at", earliestExpireAt.Format(time.RFC3339),
						"renew_cutoff_minutes", cutoffMinutes,
						"supports_expired_renew", supportsExpiredRenew,
						"error", errMsg,
					)
					if s.OrderRefund != nil && localOrder.UserID > 0 {
						refundQty := procOrder.ExpectedQuantity
						if refundQty <= 0 {
							refundQty = 1
						}
						if refundErr := s.OrderRefund.RefundProcurementFailure(procurementcontract.AutoRefundInput{
							OrderID:     procOrder.LocalOrderID,
							FailedCount: refundQty,
							TotalCount:  refundQty,
							Reference:   fmt.Sprintf("proc_order_refund:%d", procOrder.ID),
							Remark:      errMsg,
						}); refundErr != nil {
							logger.Errorw("procurement_auto_refund_failed",
								"procurement_order_id", procOrder.ID,
								"local_order_id", procOrder.LocalOrderID,
								"error", refundErr,
							)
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
					return nil
				}
			}
		}
		qty := procOrder.ExpectedQuantity
		if qty <= 0 {
			qty = 1
		}
		req = procurementcontract.CreateOrderRequest{
			UpstreamSpec:      procOrder.UpstreamSpec,
			ActionType:        actionType,
			Quantity:          qty,
			DownstreamOrderNo: reqNo,
			TraceID:           procOrder.TraceID,
			CallbackURL:       connection.CallbackURL(),
		}
	} else if actionType == constants.ProcurementActionChangeBandwidth {
		qty := procOrder.ExpectedQuantity
		if qty <= 0 {
			qty = 1
		}
		req = procurementcontract.CreateOrderRequest{
			UpstreamSpec:      procOrder.UpstreamSpec,
			ActionType:        actionType,
			Quantity:          qty,
			DownstreamOrderNo: reqNo,
			TraceID:           procOrder.TraceID,
			CallbackURL:       connection.CallbackURL(),
		}
	} else if actionType == constants.ProcurementActionPurchase {
		if len(localOrder.Items) == 0 {
			s.rejectProcurement(procOrder, fmt.Sprintf("local order %d has no items", localOrder.ID))
			return nil // 永久性错误，不重试
		}
		item := localOrder.Items[0]

		var upstreamSKU procurementcontract.UpstreamSKURef
		if len(procOrder.UpstreamSpec) > 0 {
			upstreamSKU.Spec = procOrder.UpstreamSpec
		} else {
			foundSKU, found, err := s.skuMapRepo.FindUpstreamSKU(item.SKUID)
			if err != nil {
				s.markProcurementError(procOrder, fmt.Sprintf("lookup sku mapping failed: %v", err))
				return fmt.Errorf("lookup sku mapping: %w", err)
			}
			if !found || (foundSKU.SKUID == 0 && len(foundSKU.Spec) == 0) {
				s.rejectProcurement(procOrder, fmt.Sprintf("no sku mapping for local sku %d", item.SKUID))
				return nil
			}
			upstreamSKU = foundSKU
		}

		req = procurementcontract.CreateOrderRequest{
			SKUID:             upstreamSKU.SKUID,
			UpstreamSpec:      upstreamSKU.Spec,
			ActionType:        actionType,
			Quantity:          item.Quantity,
			DownstreamOrderNo: reqNo,
			TraceID:           procOrder.TraceID,
			CallbackURL:       connection.CallbackURL(),
		}
		if len(item.ManualFormSubmissionJSON) > 0 {
			req.ManualFormData = item.ManualFormSubmissionJSON
		}
	} else {
		return s.handleSubmitFailure(procOrder, connection, fmt.Sprintf("unsupported procurement action %q", actionType), false, "invalid_request")
	}

	// 发 HTTP 前先以 CAS 切入 submitted 租约态，消除并发 Worker 或巡检补投造成的双扣款窗口。
	claimNow := time.Now()
	if procOrder.Status != constants.ProcurementStatusSubmitted {
		claimUpdates := map[string]interface{}{
			"external_req_no": reqNo,
			"submitted_at":    &claimNow,
			"updated_at":      claimNow,
		}
		if procOrder.ExpectedQuantity == 0 && req.Quantity > 0 {
			claimUpdates["expected_quantity"] = req.Quantity
		}
		claimed, err := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusSubmitted, claimUpdates)
		if err != nil {
			return fmt.Errorf("claim procurement submission lease: %w", err)
		}
		if !claimed {
			return nil
		}
		procOrder.Status = constants.ProcurementStatusSubmitted
		procOrder.ExternalReqNo = reqNo
		procOrder.SubmittedAt = &claimNow
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	var resp *procurementcontract.CreateOrderResult
	switch actionType {
	case constants.ProcurementActionRenew:
		resp, err = connection.RenewOrder(ctx, req)
	case constants.ProcurementActionChangeBandwidth:
		resp, err = connection.ChangeBandwidthOrder(ctx, req)
	case constants.ProcurementActionPurchase:
		resp, err = connection.CreateOrder(ctx, req)
	default:
		return s.handleSubmitFailure(procOrder, connection, fmt.Sprintf("unsupported procurement action %q", actionType), false, "invalid_request")
	}
	if err != nil {
		if !connection.IdempotentOnReqOrderNo() {
			now := time.Now()
			errMsg := fmt.Sprintf("upstream request error (uncertain outcome): %v", err)
			if procOrder.RetryCount < connection.RetryMax() {
				intervals := parseRetryIntervals(connection.RetryIntervals())
				idx := procOrder.RetryCount
				if idx >= len(intervals) {
					idx = len(intervals) - 1
				}
				delay := intervals[idx]
				nextRetry := now.Add(delay)
				_, _ = s.procRepo.UpdateStatus(procOrder.ID, constants.ProcurementStatusSubmitted, constants.ProcurementStatusSubmitted, map[string]interface{}{
					"retry_count":   procOrder.RetryCount + 1,
					"next_retry_at": &nextRetry,
					"error_message": errMsg,
					"updated_at":    now,
				})
				if s.queue != nil {
					_ = s.queue.EnqueueSubmit(procOrder.ID, delay)
				}
				return nil
			}
			s.rejectProcurement(procOrder, errMsg)
			return fmt.Errorf("procurement rejected: %s", errMsg)
		}
		return s.handleSubmitFailure(procOrder, connection, fmt.Sprintf("upstream request error: %v", err), true, "")
	}

	if !resp.OK {
		retryable := isRetryableErrorCode(resp.ErrorCode)
		errMsg := resp.ErrorMessage
		if errMsg == "" {
			errMsg = resp.ErrorCode
		}
		return s.handleSubmitFailure(procOrder, connection, errMsg, retryable, resp.ErrorCode)
	}

	// 成功：更新状态，重置 retry_count 用于轮询阶段
	now := time.Now()
	upstreamFields := map[string]interface{}{
		"upstream_order_id": resp.OrderID,
		"upstream_order_no": resp.OrderNo,
		"upstream_currency": resp.Currency,
		"updated_at":        now,
	}
	if strings.TrimSpace(resp.Amount) != "" {
		upstreamFields["upstream_amount"] = resp.Amount
	}
	updates := maps.Clone(upstreamFields)
	updates["error_message"] = ""
	updates["retry_count"] = 0
	accepted, err := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusAccepted, updates)
	if err != nil {
		return fmt.Errorf("update procurement status: %w", err)
	}
	if !accepted {
		return s.recordUpstreamOrderAfterStatusChanged(procOrder.ID, resp.OrderNo, upstreamFields)
	}

	logger.Infow("procurement_order_accepted",
		"procurement_order_id", procOrder.ID,
		"upstream_order_id", resp.OrderID,
		"upstream_order_no", resp.OrderNo,
	)

	// 更新本地订单状态为 fulfilling。
	// shortcut: 本地订单写入不做比较后再写，回调恰好落在上一步与这一步之间时仍可能回退为 fulfilling；
	// 窗口仅两条语句，需要时给订单仓储加带前置状态的更新。
	_ = s.orderRepo.UpdateStatus(localOrder.ID, constants.OrderStatusFulfilling, map[string]interface{}{
		"updated_at": now,
	})

	if resp.Fulfillment != nil && mapProcurementUpstreamStatus(resp.Status) == "delivered" {
		if cbErr := s.HandleUpstreamCallback(procOrder.ID, "delivered", resp.Fulfillment); cbErr != nil {
			logger.Warnw("procurement_sync_fulfillment_callback_failed",
				"procurement_order_id", procOrder.ID,
				"upstream_order_no", resp.OrderNo,
				"error", cbErr,
			)
			if s.queue != nil {
				_ = s.queue.EnqueuePoll(procOrder.ID, 5*time.Second)
			}
		}
		return nil
	}

	// 入队轮询任务（无 Webhook 的代理协议采用 5s 快轮询起步，有回调协议 30s 兜底）
	if s.queue != nil {
		pollDelay := 30 * time.Second
		if !connection.SupportsWebhook() {
			pollDelay = 5 * time.Second
		}
		_ = s.queue.EnqueuePoll(procOrder.ID, pollDelay)
	}

	return nil
}

// markProcurementError 记录错误信息但不改变状态（用于瞬态错误，asynq 可重试）
func (s *Service) markProcurementError(procOrder *procurementdomain.Order, errMsg string) {
	now := time.Now()
	_, _ = s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, procOrder.Status, map[string]interface{}{
		"error_message": errMsg,
		"updated_at":    now,
	})
	logger.Warnw("procurement_prepare_error",
		"procurement_order_id", procOrder.ID,
		"error", errMsg,
	)
}

// rejectProcurement 将采购单标记为 rejected（用于永久性配置错误，不值得重试）
// 同时回退本地订单状态并通知管理员
func (s *Service) rejectProcurement(procOrder *procurementdomain.Order, errMsg string) {
	now := time.Now()
	rejected, _ := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusRejected, map[string]interface{}{
		"error_message": errMsg,
		"updated_at":    now,
	})
	if !rejected {
		return
	}
	logger.Warnw("procurement_rejected_config_error",
		"procurement_order_id", procOrder.ID,
		"error", errMsg,
	)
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
}

// recordUpstreamOrderAfterStatusChanged 上游已成单，但采购单在请求途中被回调推进（如秒发卡密）或被管理员取消：
// 不回退状态，只补记上游订单号，否则对账与上游退款同步会跳过这单；被取消的需告警人工处理。
func (s *Service) recordUpstreamOrderAfterStatusChanged(id uint, upstreamOrderNo string, fields map[string]interface{}) error {
	current, err := s.procRepo.GetByID(id)
	if err != nil {
		return fmt.Errorf("reload procurement order: %w", err)
	}
	if current == nil {
		return procurementcontract.ErrNotFound
	}
	if _, err := s.procRepo.UpdateStatus(id, current.Status, current.Status, fields); err != nil {
		return fmt.Errorf("record upstream order: %w", err)
	}
	if current.Status == constants.ProcurementStatusCanceled {
		logger.Errorw("procurement_canceled_but_upstream_created",
			"procurement_order_id", id,
			"upstream_order_no", upstreamOrderNo,
		)
		s.notifyProcurementFailure(current, fmt.Sprintf("procurement canceled locally but upstream order %s was created and paid", upstreamOrderNo))
		return nil
	}
	logger.Infow("procurement_accept_skipped_status_changed", "procurement_order_id", id, "status", current.Status)
	return nil
}

// rollbackLocalOrderOnProcurementFailure 采购单终态失败时回退本地订单状态并通知管理员
func (s *Service) rollbackLocalOrderOnProcurementFailure(procOrder *procurementdomain.Order, errMsg string) {
	localOrder, err := s.orderRepo.GetByID(procOrder.LocalOrderID)
	if err != nil || localOrder == nil {
		return
	}
	if localOrder.Status == constants.OrderStatusFulfilling {
		now := time.Now()
		_ = s.orderRepo.UpdateStatus(localOrder.ID, constants.OrderStatusPaid, map[string]interface{}{
			"updated_at": now,
		})
		// 如果是子订单，同步父订单状态
		if localOrder.ParentID != nil && s.orderLifecycle != nil {
			_, _ = s.orderLifecycle.SyncParentStatus(*localOrder.ParentID, now)
		}
		logger.Infow("procurement_failure_order_rolled_back",
			"procurement_order_id", procOrder.ID,
			"local_order_id", localOrder.ID,
			"from_status", constants.OrderStatusFulfilling,
			"to_status", constants.OrderStatusPaid,
		)
	}
	s.notifyProcurementFailure(procOrder, errMsg)
}

// notifyProcurementFailure 发送采购失败异常告警
func (s *Service) notifyProcurementFailure(procOrder *procurementdomain.Order, errMsg string) {
	if s.notifications == nil {
		return
	}
	_ = s.notifications.NotifyFailure(procOrder, errMsg)
}

// handleSubmitFailure 处理提交失败
func (s *Service) handleSubmitFailure(procOrder *procurementdomain.Order, connection procurementcontract.UpstreamConnection, errMsg string, retryable bool, errorCode string) error {
	now := time.Now()
	code := strings.ToLower(strings.TrimSpace(errorCode))
	actionType := strings.TrimSpace(procOrder.ActionType)
	if actionType == "" {
		actionType = constants.ProcurementActionPurchase
	}

	readUint := func(raw any) uint {
		switch v := raw.(type) {
		case uint:
			return v
		case uint64:
			return uint(v)
		case int:
			if v > 0 {
				return uint(v)
			}
		case int64:
			if v > 0 {
				return uint(v)
			}
		case float64:
			if v > 0 {
				return uint(v)
			}
		case string:
			if parsed, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64); err == nil {
				return uint(parsed)
			}
		}
		return 0
	}

	var (
		localOrder           *procurementdomain.LocalOrder
		failoverLookupFailed bool
	)
	loadLocalOrder := func() *procurementdomain.LocalOrder {
		if localOrder != nil {
			return localOrder
		}
		if procOrder.LocalOrder != nil && (len(procOrder.LocalOrder.Items) > 0 || procOrder.LocalOrder.UserID > 0) {
			localOrder = procOrder.LocalOrder
			return localOrder
		}
		if s.orderRepo != nil {
			if loaded, err := s.orderRepo.GetByID(procOrder.LocalOrderID); err == nil && loaded != nil {
				localOrder = loaded
			}
		}
		return localOrder
	}

	if actionType == constants.ProcurementActionPurchase && code == "product_out_of_stock" && s.PurchaseRouteResolver != nil {
		if routeID := readUint(procOrder.UpstreamSpec["route_id"]); routeID > 0 {
			if recErr := s.PurchaseRouteResolver.RecordRouteFailure(routeID, code); recErr != nil {
				logger.Warnw("procurement_record_route_failure_failed",
					"procurement_order_id", procOrder.ID,
					"route_id", routeID,
					"error_code", code,
					"error", recErr,
				)
			}
		}

		triedSet := make(map[uint]struct{})
		triedIDs := make([]uint, 0, 4)
		appendTried := func(id uint) {
			if id == 0 {
				return
			}
			if _, exists := triedSet[id]; exists {
				return
			}
			triedSet[id] = struct{}{}
			triedIDs = append(triedIDs, id)
		}
		switch rawTried := procOrder.UpstreamSpec["tried_connection_ids"].(type) {
		case []uint:
			for _, id := range rawTried {
				appendTried(id)
			}
		case []int:
			for _, id := range rawTried {
				if id > 0 {
					appendTried(uint(id))
				}
			}
		case []int64:
			for _, id := range rawTried {
				if id > 0 {
					appendTried(uint(id))
				}
			}
		case []float64:
			for _, id := range rawTried {
				if id > 0 {
					appendTried(uint(id))
				}
			}
		case []interface{}:
			for _, item := range rawTried {
				appendTried(readUint(item))
			}
		}
		appendTried(procOrder.ConnectionID)

		orderSnapshot := loadLocalOrder()
		if orderSnapshot != nil && len(orderSnapshot.Items) > 0 && orderSnapshot.Items[0].SKUID > 0 {
			nextRoute, owned, routeErr := s.PurchaseRouteResolver.ResolvePurchaseRoute(orderSnapshot.Items[0].SKUID, triedIDs)
			if owned {
				if routeErr == nil && nextRoute != nil && nextRoute.ConnectionID > 0 {
					nextSpec := make(jsonmap.JSON, len(nextRoute.UpstreamSpec)+5)
					for k, v := range nextRoute.UpstreamSpec {
						nextSpec[k] = v
					}
					if nextRoute.RouteID > 0 {
						nextSpec["route_id"] = nextRoute.RouteID
					}
					if offerKey := strings.TrimSpace(nextRoute.ProviderOfferKey); offerKey != "" {
						nextSpec["offer_key"] = offerKey
					}
					if renewKey := strings.TrimSpace(nextRoute.RenewSpecKey); renewKey != "" {
						nextSpec["renew_spec_key"] = renewKey
					}
					if nextRoute.ProductLineID > 0 {
						nextSpec["product_line_id"] = nextRoute.ProductLineID
					}
					nextTried := make([]uint, len(triedIDs), len(triedIDs)+1)
					copy(nextTried, triedIDs)
					if _, exists := triedSet[nextRoute.ConnectionID]; !exists {
						nextTried = append(nextTried, nextRoute.ConnectionID)
					}
					nextSpec["tried_connection_ids"] = nextTried

					baseOrderNo := strings.TrimSpace(procOrder.LocalOrderNo)
					if baseOrderNo == "" {
						baseOrderNo = strings.TrimSpace(orderSnapshot.OrderNo)
					}
					nextReqNo := fmt.Sprintf("%s-r%d", baseOrderNo, len(triedIDs))

					swapped, swapErr := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusPending, map[string]interface{}{
						"connection_id":   nextRoute.ConnectionID,
						"external_req_no": nextReqNo,
						"upstream_spec":   nextSpec,
						"submitted_at":    nil,
						"next_retry_at":   nil,
						"retry_count":     0,
						"error_message":   "",
						"updated_at":      now,
					})
					if swapErr != nil {
						return fmt.Errorf("update procurement failover route: %w", swapErr)
					}
					if !swapped {
						return nil
					}

					logger.Infow("procurement_out_of_stock_failover",
						"procurement_order_id", procOrder.ID,
						"from_connection_id", procOrder.ConnectionID,
						"to_connection_id", nextRoute.ConnectionID,
						"next_req_no", nextReqNo,
					)
					if s.queue != nil {
						if enqueueErr := s.queue.EnqueueSubmit(procOrder.ID, 0); enqueueErr != nil {
							logger.Warnw("procurement_enqueue_failover_failed", "procurement_order_id", procOrder.ID, "error", enqueueErr)
						}
					}
					return nil
				}
				if routeErr != nil && !errors.Is(routeErr, procurementcontract.ErrNoHealthyStaticIPRoute) {
					failoverLookupFailed = true
					logger.Warnw("procurement_failover_resolve_failed",
						"procurement_order_id", procOrder.ID,
						"local_sku_id", orderSnapshot.Items[0].SKUID,
						"error", routeErr,
					)
				}
			}
		}
	}

	if retryable && procOrder.RetryCount < connection.RetryMax() {
		intervals := parseRetryIntervals(connection.RetryIntervals())
		idx := procOrder.RetryCount
		if idx >= len(intervals) {
			idx = len(intervals) - 1
		}
		delay := intervals[idx]
		nextRetry := now.Add(delay)

		updates := map[string]interface{}{
			"retry_count":   procOrder.RetryCount + 1,
			"next_retry_at": &nextRetry,
			"error_message": errMsg,
			"updated_at":    now,
		}
		failed, err := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusFailed, updates)
		if err != nil {
			return fmt.Errorf("update procurement status (failed): %w", err)
		}
		if !failed {
			return nil
		}

		logger.Warnw("procurement_submit_failed_retryable",
			"procurement_order_id", procOrder.ID,
			"retry_count", procOrder.RetryCount+1,
			"next_retry_at", nextRetry,
			"error", errMsg,
		)

		// 按配置间隔延迟重试：上游超时可能仍在处理首个请求，立即重试会与之并发
		if s.queue != nil {
			if err := s.queue.EnqueueSubmit(procOrder.ID, delay); err != nil {
				logger.Warnw("procurement_enqueue_retry_failed", "procurement_order_id", procOrder.ID, "error", err)
			}
		}

		return nil
	}

	if !retryable && !failoverLookupFailed {
		switch code {
		case "product_out_of_stock", "renew_window_closed", "invalid_request", "product_unavailable", "sku_unavailable", "operation_conflict", "already_satisfied":
			if orderSnapshot := loadLocalOrder(); orderSnapshot != nil && orderSnapshot.UserID > 0 {
				failedDefinitive, err := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusFailedDefinitive, map[string]interface{}{
					"error_message": errMsg,
					"updated_at":    now,
				})
				if err != nil {
					return fmt.Errorf("update procurement status (failed_definitive): %w", err)
				}
				if !failedDefinitive {
					return nil
				}

				logger.Warnw("procurement_submit_failed_definitive",
					"procurement_order_id", procOrder.ID,
					"local_order_id", procOrder.LocalOrderID,
					"error_code", code,
					"error", errMsg,
				)

				if s.OrderRefund != nil {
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
				return nil
			}
		}
	}

	// 不可重试或已达上限：拒绝
	updates := map[string]interface{}{
		"error_message": errMsg,
		"updated_at":    now,
	}
	rejected, err := s.procRepo.UpdateStatus(procOrder.ID, procOrder.Status, constants.ProcurementStatusRejected, updates)
	if err != nil {
		return fmt.Errorf("update procurement status (rejected): %w", err)
	}
	if !rejected {
		return nil
	}

	logger.Warnw("procurement_submit_rejected",
		"procurement_order_id", procOrder.ID,
		"error", errMsg,
	)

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

	// 回退本地订单状态并通知管理员
	s.rollbackLocalOrderOnProcurementFailure(procOrder, errMsg)

	return fmt.Errorf("procurement rejected: %s", errMsg)
}

// isRetryableErrorCode 判断上游错误码是否可重试
func isRetryableErrorCode(code string) bool {
	nonRetryable := map[string]bool{
		"insufficient_balance": true,
		"payment_failed":       true,
		"product_unavailable":  true,
		"sku_unavailable":      true,
		"invalid_request":      true,
		"unauthorized":         true,
		"forbidden":            true,
		"duplicate_order":      true,
		"product_out_of_stock": true,
		"not_found":            true,
		"renew_window_closed":  true,
	}
	return !nonRetryable[strings.ToLower(strings.TrimSpace(code))]
}

// parseRetryIntervals 解析重试间隔配置（JSON 数组格式如 "[30,60,300]"）
func parseRetryIntervals(raw string) []time.Duration {
	raw = strings.TrimSpace(raw)
	// 移除方括号
	raw = strings.TrimPrefix(raw, "[")
	raw = strings.TrimSuffix(raw, "]")

	if raw == "" {
		return []time.Duration{30 * time.Second, 60 * time.Second, 300 * time.Second}
	}

	parts := strings.Split(raw, ",")
	intervals := make([]time.Duration, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		seconds, err := strconv.Atoi(part)
		if err != nil || seconds <= 0 {
			continue
		}
		intervals = append(intervals, time.Duration(seconds)*time.Second)
	}

	if len(intervals) == 0 {
		return []time.Duration{30 * time.Second, 60 * time.Second, 300 * time.Second}
	}
	return intervals
}
