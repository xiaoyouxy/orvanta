package contract

import (
	"errors"
	"time"

	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

var (
	ErrPasswordResetUnsupported = errors.New("static ip provider does not support password reset")
	ErrPasswordResetNotAllowed  = errors.New("static ip instance or connection does not allow password reset")
	ErrPasswordResetCooldown    = errors.New("static ip password reset cooldown active")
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
	PricingConfig      domain.PricingConfig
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
	SourceType         string
	ManualTemplateID   uint
	LocalProductID     uint
	Protocol           string
	UserID             uint
	UserEmail          string
	ConnectionID       uint
	OrderID            uint
	OrderNo            string
	ProcurementOrderID uint
	UpstreamOrderNo    string
	CountryCode        string
	Status             string
	ExitIP             string
	Keyword            string
	ExcludeExpired     bool
	Page               int
	PageSize           int
}

// UserBrief 是后台实例视图批量补全所需的最小用户摘要。
type UserBrief struct {
	ID          uint
	Email       string
	DisplayName string
}

// UserInstanceSummary 表示会员名下静态 IP 实例的全量状态汇总计数。
type UserInstanceSummary struct {
	Total        int64 `json:"total"`
	Active       int64 `json:"active"`
	ExpiringSoon int64 `json:"expiring_soon"`
	Expired      int64 `json:"expired"`
	Provisioning int64 `json:"provisioning"`
	Failed       int64 `json:"failed"`
	Released     int64 `json:"released"`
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

type ImportOffer struct {
	ID            string           `json:"id"`
	Spec          domain.Spec      `json:"spec"`
	Name          string           `json:"name"`
	Quote         string           `json:"quote,omitempty"`
	QuoteCurrency string           `json:"quote_currency,omitempty"`
	QuoteBasis    string           `json:"quote_basis,omitempty"`
	Imported      bool             `json:"imported"`
	Existing      *ImportCandidate `json:"existing,omitempty"`
}

type ImportCandidate struct {
	ProductID uint         `json:"product_id"`
	SKUID     uint         `json:"sku_id"`
	Title     jsonmap.JSON `json:"title"`
	SKUCode   string       `json:"sku_code"`
	Price     money.Amount `json:"price"`
	Published bool         `json:"published"`
}

type ImportItem struct {
	OfferID        string          `json:"offer_id" binding:"required"`
	Price          decimal.Decimal `json:"price"`
	LocalProductID uint            `json:"local_product_id,omitempty"`
	LocalSKUID     uint            `json:"local_sku_id,omitempty"`
}

type ImportRequest struct {
	ConnectionID uint         `json:"connection_id" binding:"required"`
	CategoryID   uint         `json:"category_id"`
	Publish      bool         `json:"publish"`
	Items        []ImportItem `json:"items" binding:"required,min=1,max=50,dive"`
}

type ImportCommand struct {
	Binding    SaveBindingCommand
	OfferID    string
	CategoryID uint
	Publish    bool
	Title      jsonmap.JSON
}

type ImportResult struct {
	OfferID   string `json:"offer_id"`
	ProductID uint   `json:"product_id,omitempty"`
	SKUID     uint   `json:"sku_id,omitempty"`
	Status    string `json:"status"`
	ErrorKey  string `json:"-"`
	Message   string `json:"message,omitempty"`
}

// CreateRenewOrderInput 是会员发起单个或同连接批量续费下单的请求参数。
type CreateRenewOrderInput struct {
	UserID              uint
	InstanceIDs         []uint
	RenewPlanID         uint
	ClientIP            string
	ResellerID          *uint
	ResellerDomain      string
	AffiliateCode       string
	AffiliateVisitorKey string
	SkipAffiliate       bool
}

// CreateRenewOrderCommand 是经应用层校验与计价后的续费/升配操作订单落库命令。
type CreateRenewOrderCommand struct {
	SourceType          string
	FulfillmentType     string
	UserID              uint
	ConnectionID        uint
	ActionType          string
	LocalProductID      uint
	LocalSKUID          uint
	RenewPlanID         uint
	RenewPlanName       string
	ProviderPlanID      string
	DurationDays        int
	InstanceIDs         []uint
	ExternalInstanceIDs []string
	Quantity            int
	UnitPrice           money.Amount
	UnitCost            money.Amount
	TotalAmount         money.Amount
	Currency            string
	ClientIP            string
	ResellerID          *uint
	ResellerDomain      string
	MaxExpiresAt        *time.Time
	AffiliateCode       string
	AffiliateVisitorKey string
	SkipAffiliate       bool
	TitleJSON           jsonmap.JSON
	SKUSnapshotJSON     jsonmap.JSON
	ResultMeta          jsonmap.JSON
}

// CreateBandwidthChangeOrderInput 是会员发起单条静态 IP 升配带宽下单的请求参数。
type CreateBandwidthChangeOrderInput struct {
	UserID              uint
	InstanceID          uint
	TargetMbps          int
	ClientIP            string
	AffiliateCode       string
	AffiliateVisitorKey string
	SkipAffiliate       bool
}

// BandwidthChangeOrderView 是创建静态 IP 升配带宽订单接口的响应视图。
type BandwidthChangeOrderView struct {
	OrderID       uint         `json:"order_id"`
	OrderNo       string       `json:"order_no"`
	OperationID   uint         `json:"operation_id"`
	InstanceID    uint         `json:"instance_id"`
	ConnectionID  uint         `json:"connection_id"`
	CurrentMbps   int          `json:"current_mbps"`
	TargetMbps    int          `json:"target_mbps"`
	StepMbps      int          `json:"step_mbps"`
	Steps         int          `json:"steps"`
	NextSpecKey   string       `json:"next_spec_key"`
	RemainingDays int          `json:"remaining_days"`
	TotalAmount   money.Amount `json:"total_amount"`
	Currency      string       `json:"currency"`
	Status        string       `json:"status"`
	ExpiresAt     *time.Time   `json:"expires_at,omitempty"`
}

// CreatedRenewOrder 是续费订单落库后的返回结果。
type CreatedRenewOrder struct {
	OrderID     uint
	OrderNo     string
	OperationID uint
	Status      string
	ExpiresAt   *time.Time
}

// RenewInstanceUpdate 描述续费履约后单条实例需要收敛更新的字段。
type RenewInstanceUpdate struct {
	InstanceID   uint
	ExpireAt     time.Time
	Host         string
	ExitIP       string
	Port         string
	Username     string
	Password     string
	Protocol     string
	Mbps         int
	ProviderMeta jsonmap.JSON
}

// ApplyRenewFulfillmentCommand 是续费履约原子落库命令（更新实例、标记操作单完成、写入交付回执）。
type ApplyRenewFulfillmentCommand struct {
	OperationID             uint
	LocalOrderID            uint
	ProcurementOrderID      uint
	CompletedAt             time.Time
	Updates                 []RenewInstanceUpdate
	Receipt                 jsonmap.JSON
	FulfillmentPayload      string
	FulfillmentDeliveryData jsonmap.JSON
}

// ApplyBandwidthChangeFulfillmentCommand 是升配带宽履约原子落库命令（迁移带宽/规格键、清零本地 SKU、释放占位并写入交付回执）。
type ApplyBandwidthChangeFulfillmentCommand struct {
	OperationID             uint
	LocalOrderID            uint
	ProcurementOrderID      uint
	InstanceID              uint
	TargetMbps              int
	NextSpecKey             string
	CompletedAt             time.Time
	Receipt                 jsonmap.JSON
	FulfillmentPayload      string
	FulfillmentDeliveryData jsonmap.JSON
}

// ExpiryReminderMessage 是到期扫描阶段收集到的单条待发提醒载荷。
type ExpiryReminderMessage struct {
	InstanceID           uint
	UserID               uint
	ExternalInstanceID   string
	Host                 string
	ExitIP               string
	Port                 string
	CountryName          string
	CityName             string
	CountryCode          string
	CityCode             string
	ExpireAt             time.Time
	RenewCutoffAt        *time.Time
	RenewCutoffMinutes   int
	SupportsExpiredRenew bool
	TierDays             int
}
