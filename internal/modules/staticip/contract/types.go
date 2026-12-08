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

// ManualCredentialKey 是自有静态 IP 非 released 状态判重的三元组键。
type ManualCredentialKey struct {
	Host     string
	Port     string
	Username string
}

// ManualTemplatePlanInput 描述自有静态 IP 续费模板中的单条周期方案输入。
type ManualTemplatePlanInput struct {
	ID           uint            `json:"id,omitempty"`
	Name         string          `json:"name"`
	DurationDays int             `json:"duration_days"`
	PriceAmount  decimal.Decimal `json:"price_amount"`
	IsActive     *bool           `json:"is_active,omitempty"`
	SortOrder    int             `json:"sort_order"`
}

// SaveManualTemplateInput 是创建或更新自有静态 IP 续费模板的输入。
type SaveManualTemplateInput struct {
	Name      string                    `json:"name"`
	Currency  string                    `json:"currency"`
	IsActive  *bool                     `json:"is_active,omitempty"`
	SortOrder int                       `json:"sort_order"`
	Remark    string                    `json:"remark"`
	Plans     []ManualTemplatePlanInput `json:"plans"`
}

// ManualRenewPlanOptionInput 描述自有静态 IP 单条实例覆写续费方案输入。
type ManualRenewPlanOptionInput struct {
	ID           uint            `json:"id,omitempty"`
	Name         string          `json:"name"`
	DurationDays int             `json:"duration_days"`
	PriceAmount  decimal.Decimal `json:"price_amount"`
	Currency     string          `json:"currency"`
	IsActive     *bool           `json:"is_active,omitempty"`
	SortOrder    int             `json:"sort_order"`
}

// CreateManualInstanceInput 描述后台单条录入自有静态 IP 的输入。
type CreateManualInstanceInput struct {
	Host             string                       `json:"host"`
	Port             string                       `json:"port"`
	ExitIP           string                       `json:"exit_ip"`
	Username         string                       `json:"username"`
	Password         string                       `json:"password"`
	Protocol         string                       `json:"protocol"`
	ProxyType        string                       `json:"proxy_type"`
	AreaCode         string                       `json:"area_code"`
	AreaName         string                       `json:"area_name"`
	CountryCode      string                       `json:"country_code"`
	CountryName      string                       `json:"country_name"`
	CityCode         string                       `json:"city_code"`
	CityName         string                       `json:"city_name"`
	Mbps             int                          `json:"mbps"`
	ExpireAt         time.Time                    `json:"expire_at"`
	LocalProductID   uint                         `json:"local_product_id"`
	LocalSKUID       uint                         `json:"local_sku_id"`
	ManualTemplateID uint                         `json:"manual_template_id"`
	AllowRenew       bool                         `json:"allow_renew"`
	CustomRenewPlans []ManualRenewPlanOptionInput `json:"custom_renew_plans,omitempty"`
	AdminNote        string                       `json:"admin_note"`
	UserID           uint                         `json:"user_id"`
}

// UpdateManualInstanceInput 描述后台编辑自有静态 IP 的输入。
type UpdateManualInstanceInput struct {
	Host                    *string                      `json:"host,omitempty"`
	Port                    *string                      `json:"port,omitempty"`
	ExitIP                  *string                      `json:"exit_ip,omitempty"`
	Username                *string                      `json:"username,omitempty"`
	Password                *string                      `json:"password,omitempty"`
	Protocol                *string                      `json:"protocol,omitempty"`
	ProxyType               *string                      `json:"proxy_type,omitempty"`
	AreaCode                *string                      `json:"area_code,omitempty"`
	AreaName                *string                      `json:"area_name,omitempty"`
	CountryCode             *string                      `json:"country_code,omitempty"`
	CountryName             *string                      `json:"country_name,omitempty"`
	CityCode                *string                      `json:"city_code,omitempty"`
	CityName                *string                      `json:"city_name,omitempty"`
	Mbps                    *int                         `json:"mbps,omitempty"`
	ExpireAt                *time.Time                   `json:"expire_at,omitempty"`
	LocalProductID          *uint                        `json:"local_product_id,omitempty"`
	LocalSKUID              *uint                        `json:"local_sku_id,omitempty"`
	ManualTemplateID        *uint                        `json:"manual_template_id,omitempty"`
	AllowRenew              *bool                        `json:"allow_renew,omitempty"`
	ReplaceCustomRenewPlans bool                         `json:"replace_custom_renew_plans"`
	CustomRenewPlans        []ManualRenewPlanOptionInput `json:"custom_renew_plans,omitempty"`
	AdminNote               *string                      `json:"admin_note,omitempty"`
}

// BatchImportManualInstancesInput 描述后台按行批量导入自有静态 IP 的输入。
type BatchImportManualInstancesInput struct {
	Protocol         string    `json:"protocol"`
	ProxyType        string    `json:"proxy_type"`
	AreaCode         string    `json:"area_code"`
	AreaName         string    `json:"area_name"`
	CountryCode      string    `json:"country_code"`
	CountryName      string    `json:"country_name"`
	CityCode         string    `json:"city_code"`
	CityName         string    `json:"city_name"`
	Mbps             int       `json:"mbps"`
	ExpireAt         time.Time `json:"expire_at"`
	LocalProductID   uint      `json:"local_product_id"`
	LocalSKUID       uint      `json:"local_sku_id"`
	ManualTemplateID uint      `json:"manual_template_id"`
	AllowRenew       bool      `json:"allow_renew"`
	AdminNote        string    `json:"admin_note"`
	RawLines         string    `json:"raw_lines"`
	PreviewOnly      bool      `json:"preview_only"`
}

// BatchImportManualLineResult 描述批量导入中单行凭据的解析或入库结果。
type BatchImportManualLineResult struct {
	LineNo     int    `json:"line_no"`
	Raw        string `json:"raw"`
	Host       string `json:"host,omitempty"`
	Port       string `json:"port,omitempty"`
	Username   string `json:"username,omitempty"`
	Status     string `json:"status"`
	InstanceID uint   `json:"instance_id,omitempty"`
	ErrorKey   string `json:"-"`
	Message    string `json:"message,omitempty"`
}

// BatchImportManualInstancesResult 描述批量导入自有静态 IP 的汇总结果。
type BatchImportManualInstancesResult struct {
	TotalLines     int                           `json:"total_lines"`
	ValidCount     int                           `json:"valid_count"`
	CreatedCount   int                           `json:"created_count"`
	DuplicateCount int                           `json:"duplicate_count"`
	InvalidCount   int                           `json:"invalid_count"`
	PreviewOnly    bool                          `json:"preview_only"`
	Items          []BatchImportManualLineResult `json:"items"`
}

// AssignManualInstancesInput 描述将一条或多条库存自有静态 IP 指派给指定会员的输入。
type AssignManualInstancesInput struct {
	InstanceIDs []uint `json:"instance_ids"`
	UserID      uint   `json:"user_id"`
}

// ManualRenewalListFilter 描述后台待人工续费操作单列表筛选条件。
type ManualRenewalListFilter struct {
	Status      string
	OrderNo     string
	OutOfWindow *bool
	Keyword     string
	Page        int
	PageSize    int
}

// ManualRenewalInstanceItem 描述人工续费操作单中的单条目标实例及其建议新到期时间。
type ManualRenewalInstanceItem struct {
	InstanceID         uint       `json:"instance_id"`
	ExternalInstanceID string     `json:"external_instance_id"`
	Host               string     `json:"host"`
	ExitIP             string     `json:"exit_ip"`
	Port               string     `json:"port"`
	Username           string     `json:"username"`
	Password           string     `json:"password"`
	Protocol           string     `json:"protocol"`
	CountryCode        string     `json:"country_code"`
	CountryName        string     `json:"country_name"`
	CityName           string     `json:"city_name"`
	Status             string     `json:"status"`
	CurrentExpireAt    *time.Time `json:"current_expire_at,omitempty"`
	SuggestedExpireAt  time.Time  `json:"suggested_expire_at"`
}

// ManualRenewalView 描述后台人工续费待办单视图。
type ManualRenewalView struct {
	OperationID     uint                        `json:"operation_id"`
	OrderID         uint                        `json:"order_id"`
	OrderNo         string                      `json:"order_no"`
	OrderStatus     string                      `json:"order_status"`
	UserID          uint                        `json:"user_id"`
	UserEmail       string                      `json:"user_email"`
	UserDisplayName string                      `json:"user_display_name"`
	PlanName        string                      `json:"plan_name"`
	DurationDays    int                         `json:"duration_days"`
	Quantity        int                         `json:"quantity"`
	UnitPrice       money.Amount                `json:"unit_price"`
	TotalAmount     money.Amount                `json:"total_amount"`
	Currency        string                      `json:"currency"`
	Status          string                      `json:"status"`
	OutOfWindow     bool                        `json:"out_of_window"`
	FailureReason   string                      `json:"failure_reason,omitempty"`
	PaidAt          *time.Time                  `json:"paid_at,omitempty"`
	CompletedAt     *time.Time                  `json:"completed_at,omitempty"`
	CreatedAt       time.Time                   `json:"created_at"`
	UpdatedAt       time.Time                   `json:"updated_at"`
	Instances       []ManualRenewalInstanceItem `json:"instances"`
}

// ConfirmManualRenewalItemInput 描述管理员确认人工续费时单条实例的新到期时间与可选凭据变更。
type ConfirmManualRenewalItemInput struct {
	InstanceID  uint       `json:"instance_id"`
	NewExpireAt *time.Time `json:"new_expire_at,omitempty"`
	Host        *string    `json:"host,omitempty"`
	ExitIP      *string    `json:"exit_ip,omitempty"`
	Port        *string    `json:"port,omitempty"`
	Username    *string    `json:"username,omitempty"`
	Password    *string    `json:"password,omitempty"`
	Protocol    *string    `json:"protocol,omitempty"`
}

// ConfirmManualRenewalInput 描述管理员确认人工续费完成的输入。
type ConfirmManualRenewalInput struct {
	OperationID  uint                            `json:"-"`
	AdminID      uint                            `json:"-"`
	Items        []ConfirmManualRenewalItemInput `json:"items"`
	DeliveryNote string                          `json:"delivery_note"`
}

// FailManualRenewalInput 描述管理员标记人工续费失败的输入。
type FailManualRenewalInput struct {
	OperationID uint   `json:"-"`
	AdminID     uint   `json:"-"`
	Reason      string `json:"reason"`
}

// OrderPaidMeta 描述后台待人工续费列表所需的订单状态与实付时间摘要。
type OrderPaidMeta struct {
	OrderID     uint
	OrderStatus string
	PaidAt      *time.Time
}

// ManualRenewalOrderMeta 描述支付回调层判别人工续费订单与实时截止时间所需的摘要。
type ManualRenewalOrderMeta struct {
	IsManualRenewal  bool
	OperationID      uint
	OperationStatus  string
	EarliestCutoffAt *time.Time
}

// ConfirmManualRenewalCommand 描述人工续费确认的原子事务写入命令。
type ConfirmManualRenewalCommand struct {
	OperationID  uint
	AdminID      uint
	CutoffHours  int
	Now          time.Time
	DeliveryNote string
	Items        []ConfirmManualRenewalItemInput
}
