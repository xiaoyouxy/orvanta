package contract

import (
	"context"
	"time"

	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/upstream"
)

// InstanceRepository 负责静态 IP 实例表的持久化。
type InstanceRepository interface {
	GetByID(id uint) (*domain.Instance, error)
	ListByIDs(ids []uint) ([]domain.Instance, error)
	GetByConnectionAndExternalID(connectionID uint, externalInstanceID string) (*domain.Instance, error)
	List(filter InstanceListFilter) ([]domain.Instance, int64, error)
	ListUserBriefsByIDs(userIDs []uint) (map[uint]UserBrief, error)
	SummarizeByUser(userID uint) (UserInstanceSummary, error)
	ListForExpiryScan(afterID uint, expiringBefore time.Time, limit int) ([]domain.Instance, error)
	UpsertBatch(instances []*domain.Instance) error
	UpdateSyncedFields(instance *domain.Instance) error
	UpdateCredentialsColumn(id uint, newUsername, newPassword string, now time.Time) error
	UpdateUserNote(id uint, note string, updatedAt time.Time) error
	UpdateCredentialsIfUnchanged(id uint, expectedUsername, expectedPassword, newUsername, newPassword string, now time.Time) (bool, error)
	UpdateBandwidthIfUnchanged(id uint, expectedMbps, newMbps int, nextSpecKey string, now time.Time) (bool, error)
	UpdateExpireAtIfUnchanged(id uint, expectedExpireAt, newExpireAt, newRenewCutoffAt *time.Time, newStatus string, now time.Time) (bool, error)
	UpdateStatusIfCurrent(id uint, fromStatus, toStatus string, now time.Time) (bool, error)
	ClaimExpiryReminder(id uint, expireAt time.Time, tierDays int, now time.Time) (bool, error)
	ReleaseByOrderID(orderID uint, reason string, now time.Time) (int64, error)
	ReleaseByID(id uint, reason string, now time.Time) (*domain.Instance, error)
}

// RenewPlanRepository 负责方案 2A 续费周期定价表的持久化。
type RenewPlanRepository interface {
	GetByID(id uint) (*domain.RenewPlan, error)
	ListByConnectionAndSKU(connectionID, localSKUID uint, activeOnly bool) ([]domain.RenewPlan, error)
	ListActiveByConnectionIDs(connectionIDs []uint) ([]domain.RenewPlan, error)
	ListActiveByConnectionAndSpecKey(connectionID uint, specKey string) ([]domain.RenewPlan, error)
	ReplaceForConnectionSKU(connectionID, localSKUID uint, plans []domain.RenewPlan) error
}

// OperationRepository 负责静态 IP 续费等操作单与原子履约落库。
type OperationRepository interface {
	GetByOrderID(orderID uint) (*domain.Operation, error)
	ListOperationsByIDs(ids []uint) (map[uint]domain.Operation, error)
	ApplyRenewFulfillment(cmd ApplyRenewFulfillmentCommand) (*domain.Operation, error)
	ApplyBandwidthChangeFulfillment(cmd ApplyBandwidthChangeFulfillmentCommand) (*domain.Operation, error)
	MarkTerminatedByOrderID(localOrderID uint, status, reason string, now time.Time) error
	ReopenCanceledForOrder(orderID uint, now time.Time) (*domain.Operation, bool, error)
}

// RenewOrderCreator 负责创建复用于标准支付链路的续费本地订单及操作单。
type RenewOrderCreator interface {
	CreateRenewOrder(cmd CreateRenewOrderCommand) (*CreatedRenewOrder, error)
}

// ExpiryNotifier 负责按批次发送静态 IP 到期提醒（Email + Telegram）。
type ExpiryNotifier interface {
	NotifyExpiringBatch(ctx context.Context, messages []ExpiryReminderMessage) (int, error)
}

// PeriodicLock 负责多实例周期任务与短期去重抢锁。
type PeriodicLock interface {
	Claim(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

// BindingStore 负责 SKU 绑定事务、映射读取以及站点连接摘要批查。
type BindingStore interface {
	GetProductSKUMeta(productID, skuID uint) (*ProductSKUMeta, error)
	GetSKUMappingMeta(localSKUID uint) (*SKUMappingMeta, error)
	SaveBinding(cmd SaveBindingCommand) (*SKUMappingMeta, error)
	ListImportBindings(connectionID uint) ([]domain.Spec, error)
	ListImportCandidates(codes []string) ([]ImportCandidate, error)
	ImportOffer(cmd ImportCommand) (ImportResult, error)
	GetConnectionSummary(id uint) (*ConnectionSummary, error)
	ListConnectionSummariesByIDs(ids []uint) (map[uint]ConnectionSummary, error)
}

type ImportCatalogProvider interface {
	ListImportSpecs(ctx context.Context, connectionID uint) ([]upstream.StaticProxyOffer, error)
}

// ProviderGateway 隔离 siteconnection 与具体代理协议适配器。
type ProviderGateway interface {
	EnsureStaticProxyConnection(connectionID uint) (*ConnectionSummary, error)
	ListStaticPackages(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyPackage, error)
	ListStaticProducts(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyProduct, error)
	ListStaticAreas(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyAreaNode, error)
	GetStaticIP(ctx context.Context, connectionID uint, externalInstanceID string) (*upstream.StaticIPItem, error)
	RegenerateStaticCredentials(ctx context.Context, connectionID uint, externalInstanceID string) (*upstream.StaticProxyCredentials, error)
}

// OrderReader 读取本地订单归属与商品/SKU 元数据。
type OrderReader interface {
	GetOrderMeta(orderID uint) (*OrderMeta, error)
}

// CurrencyProvider 读取站点默认币种配置（在事务外调用）。
type CurrencyProvider interface {
	GetSiteCurrency(defaultValue string) (string, error)
}

// ManualConfigReader 读取自有静态 IP 托管系统配置（在开启事务前调用）。
type ManualConfigReader interface {
	GetManualRenewCutoffHours() int
}

// ManualTemplateRepository 负责自有静态 IP 续费模板与周期方案的持久化。
type ManualTemplateRepository interface {
	ListManualTemplates(activeOnly bool) ([]domain.ManualRenewTemplate, error)
	GetManualTemplateByID(id uint) (*domain.ManualRenewTemplate, error)
	ListManualTemplatesByIDs(ids []uint) (map[uint]domain.ManualRenewTemplate, error)
	CreateManualTemplate(tpl *domain.ManualRenewTemplate) error
	UpdateManualTemplate(tpl *domain.ManualRenewTemplate) error
	DeleteManualTemplate(id uint, now time.Time) error
}

// ManualInstanceRepository 负责自有静态 IP 实例录入、批量导入、编辑、分配与回收持久化。
type ManualInstanceRepository interface {
	CreateManualInstance(inst *domain.Instance) error
	CreateManualInstancesBatch(instances []*domain.Instance) error
	FindActiveManualCredentials(creds []ManualCredentialKey) (map[ManualCredentialKey]uint, error)
	UpdateManualInstance(id uint, updates map[string]any) (*domain.Instance, error)
	AssignManualInstances(ids []uint, userID uint, now time.Time, cutoffHours int) ([]domain.Instance, error)
	ReclaimManualInstance(id uint, now time.Time) (*domain.Instance, error)
	UserExists(userID uint) (bool, error)
}

// ManualRenewalRepository 负责自有静态 IP 人工续费待办查询、支付联动与确认/失败事务持久化。
type ManualRenewalRepository interface {
	GetOperationByID(id uint) (*domain.Operation, error)
	ListManualRenewalOperations(filter ManualRenewalListFilter) ([]domain.Operation, int64, error)
	GetOrderPaidMetaByIDs(orderIDs []uint) (map[uint]OrderPaidMeta, error)
	MarkManualOperationPaid(orderID uint, paidAt time.Time, outOfWindow bool) (*domain.Operation, bool, error)
	ConfirmManualRenewalTx(cmd ConfirmManualRenewalCommand) (*domain.Operation, bool, error)
	FailManualRenewalTx(opID uint, adminID uint, reason string, now time.Time) (*domain.Operation, error)
	HasPendingManualRenewalForOrderInstances(orderID uint) (bool, error)
}

// ManualRenewalDeliveryNotifier 在管理员确认人工续费完成后发送标准订单交付通知（邮件与 Bot）。
type ManualRenewalDeliveryNotifier interface {
	NotifyManualRenewalDelivered(orderID uint, userID uint)
}
