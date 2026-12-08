package application

import (
	"strings"
	"time"

	"github.com/dujiao-next/internal/config"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderapp "github.com/dujiao-next/internal/modules/order/application"
	ordercontract "github.com/dujiao-next/internal/modules/order/contract"
	settingsapp "github.com/dujiao-next/internal/modules/settings/application"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	staticipdomain "github.com/dujiao-next/internal/modules/staticip/domain"
	workflowcontract "github.com/dujiao-next/internal/workflows/manualstaticipfulfill/contract"
)

// BotFulfillmentNotifier 触发交付完成后的用户端 Telegram 通知。
type BotFulfillmentNotifier interface {
	NotifyBotOrderFulfilled(userID, orderID uint)
}

// DownstreamCallbackEnqueuer 触发 B 侧下游回调。
type DownstreamCallbackEnqueuer interface {
	EnqueueCallback(orderID uint)
}

// Options 声明订单池分配发货工作流的依赖端口。
type Options struct {
	Runner             workflowcontract.Runner
	OrderStore         ordercontract.Store
	OrderQueue         ordercontract.Queue
	SettingService     *settingsapp.Service
	DefaultEmailConfig config.EmailConfig
	ManualConfig       staticipcontract.ManualConfigReader
	BotNotifier        BotFulfillmentNotifier
	DownstreamCallback DownstreamCallbackEnqueuer
}

// Service 编排后台人工发货订单弹窗从自有静态 IP 库存池选择分配的原子交付与后置通知。
type Service struct {
	runner             workflowcontract.Runner
	orderStore         ordercontract.Store
	orderQueue         ordercontract.Queue
	settingService     *settingsapp.Service
	defaultEmailConfig config.EmailConfig
	manualConfig       staticipcontract.ManualConfigReader
	botNotifier        BotFulfillmentNotifier
	downstreamCallback DownstreamCallbackEnqueuer
}

// New 创建订单池分配发货工作流服务。
func New(opts Options) *Service {
	if opts.Runner == nil {
		panic("manualstaticipfulfill service: runner is nil")
	}
	return &Service{
		runner:             opts.Runner,
		orderStore:         opts.OrderStore,
		orderQueue:         opts.OrderQueue,
		settingService:     opts.SettingService,
		defaultEmailConfig: opts.DefaultEmailConfig,
		manualConfig:       opts.ManualConfig,
		botNotifier:        opts.BotNotifier,
		downstreamCallback: opts.DownstreamCallback,
	}
}

// FulfillOrderFromPoolInput 描述订单人工发货弹窗从自有静态 IP 池分配发货的输入。
type FulfillOrderFromPoolInput struct {
	OrderID     uint
	AdminID     uint
	InstanceIDs []uint
	Note        string
}

// FulfillOrderFromPoolResult 描述池分配发货结果。
type FulfillOrderFromPoolResult struct {
	Fulfillment *fulfillmentdomain.Fulfillment `json:"fulfillment"`
	Instances   []staticipdomain.Instance      `json:"instances"`
}

// FulfillOrderFromPool 执行单事务池分配发货并在事务提交后同步父单状态与发送客户交付通知。
func (s *Service) FulfillOrderFromPool(orderID, adminID uint, instanceIDs []uint, note string) (any, error) {
	return s.Execute(FulfillOrderFromPoolInput{
		OrderID:     orderID,
		AdminID:     adminID,
		InstanceIDs: instanceIDs,
		Note:        note,
	})
}

// Execute 执行单事务池分配发货并在事务提交后同步父单状态与发送客户交付通知。
func (s *Service) Execute(input FulfillOrderFromPoolInput) (*FulfillOrderFromPoolResult, error) {
	cutoffHours := 12
	if s.manualConfig != nil {
		cutoffHours = s.manualConfig.GetManualRenewCutoffHours()
	}
	now := time.Now().UTC()
	res, err := s.runner.Execute(workflowcontract.ExecuteInput{
		OrderID:     input.OrderID,
		AdminID:     input.AdminID,
		InstanceIDs: input.InstanceIDs,
		Note:        strings.TrimSpace(input.Note),
		CutoffHours: cutoffHours,
		Now:         now,
	})
	if err != nil {
		return nil, err
	}

	s.dispatchOrderDeliveredEffects(res.Order.ID, res.Order.ParentID, res.Order.UserID, now)

	return &FulfillOrderFromPoolResult{
		Fulfillment: res.Fulfillment,
		Instances:   res.Instances,
	}, nil
}

// NotifyManualRenewalDelivered 复用标准交付通知链路向客户发送人工续费交付邮件与 Bot 通知。
func (s *Service) NotifyManualRenewalDelivered(orderID uint, userID uint) {
	if s == nil || orderID == 0 {
		return
	}
	s.dispatchOrderDeliveredEffects(orderID, nil, userID, time.Now().UTC())
}

func (s *Service) dispatchOrderDeliveredEffects(orderID uint, parentID *uint, userID uint, now time.Time) {
	if parentID != nil && s.orderStore != nil {
		status, syncErr := orderapp.SyncParentStatus(s.orderStore, *parentID, now)
		if syncErr != nil {
			logger.Warnw("manual_static_ip_fulfill_sync_parent_failed",
				"order_id", orderID,
				"parent_order_id", *parentID,
				"error", syncErr,
			)
		} else if s.orderQueue != nil {
			if status == "" {
				status = constants.OrderStatusDelivered
			}
			if status != constants.OrderStatusCanceled {
				if _, err := orderapp.EnqueueStatusEmailTaskIfEligible(s.orderStore, s.orderQueue, s.settingService, s.defaultEmailConfig, *parentID, status); err != nil {
					logger.Warnw("manual_static_ip_fulfill_enqueue_email_failed",
						"order_id", orderID,
						"target_order_id", *parentID,
						"error", err,
					)
				}
			}
		}
	} else if s.orderStore != nil && s.orderQueue != nil {
		if _, err := orderapp.EnqueueStatusEmailTaskIfEligible(s.orderStore, s.orderQueue, s.settingService, s.defaultEmailConfig, orderID, constants.OrderStatusDelivered); err != nil {
			logger.Warnw("manual_static_ip_fulfill_enqueue_email_failed",
				"order_id", orderID,
				"target_order_id", orderID,
				"error", err,
			)
		}
	}

	notifyOrderID := orderID
	if parentID != nil {
		notifyOrderID = *parentID
	}
	if s.botNotifier != nil && userID > 0 {
		go s.botNotifier.NotifyBotOrderFulfilled(userID, notifyOrderID)
	}
	if s.downstreamCallback != nil {
		s.downstreamCallback.EnqueueCallback(orderID)
	}
}
