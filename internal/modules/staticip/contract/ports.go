package contract

import (
	"context"

	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/upstream"
)

// InstanceRepository 负责静态 IP 实例表的持久化。
type InstanceRepository interface {
	GetByID(id uint) (*domain.Instance, error)
	GetByConnectionAndExternalID(connectionID uint, externalInstanceID string) (*domain.Instance, error)
	List(filter InstanceListFilter) ([]domain.Instance, int64, error)
	UpsertBatch(instances []*domain.Instance) error
	Update(instance *domain.Instance) error
}

// RenewPlanRepository 负责方案 2A 续费周期定价表的持久化。
type RenewPlanRepository interface {
	ListByConnectionAndSKU(connectionID, localSKUID uint, activeOnly bool) ([]domain.RenewPlan, error)
	ListActiveByConnectionIDs(connectionIDs []uint) ([]domain.RenewPlan, error)
	ReplaceForConnectionSKU(connectionID, localSKUID uint, plans []domain.RenewPlan) error
}

// BindingStore 负责 SKU 绑定事务、映射读取以及站点连接摘要批查。
type BindingStore interface {
	GetProductSKUMeta(productID, skuID uint) (*ProductSKUMeta, error)
	GetSKUMappingMeta(localSKUID uint) (*SKUMappingMeta, error)
	SaveBinding(cmd SaveBindingCommand) (*SKUMappingMeta, error)
	GetConnectionSummary(id uint) (*ConnectionSummary, error)
	ListConnectionSummariesByIDs(ids []uint) (map[uint]ConnectionSummary, error)
}

// ProviderGateway 隔离 siteconnection 与具体代理协议适配器。
type ProviderGateway interface {
	EnsureStaticProxyConnection(connectionID uint) (*ConnectionSummary, error)
	ListStaticPackages(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyPackage, error)
	ListStaticProducts(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyProduct, error)
	ListStaticAreas(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyAreaNode, error)
	GetStaticIP(ctx context.Context, connectionID uint, externalInstanceID string) (*upstream.StaticIPItem, error)
}

// OrderReader 读取本地订单归属与商品/SKU 元数据。
type OrderReader interface {
	GetOrderMeta(orderID uint) (*OrderMeta, error)
}

// CurrencyProvider 读取站点默认币种配置（在事务外调用）。
type CurrencyProvider interface {
	GetSiteCurrency(defaultValue string) (string, error)
}
