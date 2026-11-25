package contract

import (
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

// ConnectionSummary 是 staticip 模块读取 site_connections 所需的最小字段集。
type ConnectionSummary struct {
	ID                 uint
	Name               string
	Protocol           string
	Status             string
	ExchangeRate       decimal.Decimal
	PriceMarkupPercent decimal.Decimal
	PriceRoundingMode  string
	AllowNewPurchase   bool
	AllowRenew         bool
}

// OrderMeta 是首购交付落库时从订单读取的归属与商品元数据。
type OrderMeta struct {
	OrderID        uint
	OrderNo        string
	UserID         uint
	LocalProductID uint
	LocalSKUID     uint
}

// ProductSKUMeta 是绑定校验和视图拼装所需的本地商品/SKU 快照。
type ProductSKUMeta struct {
	ProductID          uint
	SKUID              uint
	PurchaseType       string
	FulfillmentType    string
	SKUPriceAmount     money.Amount
	SKUCostPriceAmount money.Amount
	IsActive           bool
}

// SKUMappingMeta 是已绑定的本地 SKU 上游映射快照。
type SKUMappingMeta struct {
	ProductMappingID   uint
	SKUMappingID       uint
	ConnectionID       uint
	LocalProductID     uint
	LocalSKUID         uint
	UpstreamProductKey string
	UpstreamSpec       jsonmap.JSON
	UpstreamPrice      money.Amount
}

// InstanceListFilter 静态 IP 实例分页筛选条件。
type InstanceListFilter struct {
	UserID       uint
	ConnectionID uint
	OrderID      uint
	OrderNo      string
	Status       string
	ExitIP       string
	Keyword      string
	Page         int
	PageSize     int
}

// BindSKUInput 绑定本地 SKU 到静态代理规格与方案 2A 续费定价。
type BindSKUInput struct {
	ConnectionID         uint
	LocalProductID       uint
	LocalSKUID           uint
	Spec                 domain.Spec
	UpstreamPrice        *decimal.Decimal
	LocalPriceAmount     *decimal.Decimal
	LocalCostPriceAmount *decimal.Decimal
	AutoPricing          bool
	ReplaceRenewPlans    bool
	RenewPlans           []domain.RenewPlanInput
}

// SaveRenewPlansInput 独立保存某个 (connection_id, local_sku_id) 的方案 2A 续费周期价。
type SaveRenewPlansInput struct {
	ConnectionID   uint
	LocalProductID uint
	LocalSKUID     uint
	SpecKey        string
	RenewPlans     []domain.RenewPlanInput
}

// SaveBindingCommand 是经应用层校验后的单事务写入命令。
type SaveBindingCommand struct {
	ConnectionID      uint
	LocalProductID    uint
	LocalSKUID        uint
	SpecKey           string
	UpstreamSpec      jsonmap.JSON
	UpstreamPrice     money.Amount
	UpdateSKUPrice    bool
	LocalPriceAmount  money.Amount
	UpdateSKUCost     bool
	LocalCostAmount   money.Amount
	ReplaceRenewPlans bool
	RenewPlans        []domain.RenewPlan
}
