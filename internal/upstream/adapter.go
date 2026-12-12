package upstream

import (
	"context"
	"errors"
	"fmt"
	"time"

	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

// 上游商品状态相关哨兵错误（adapter 层归一化）
var (
	// ErrUpstreamProductDeleted 上游商品已被软删除（不再存在）
	ErrUpstreamProductDeleted = errors.New("upstream product deleted")
	// ErrUpstreamProductUnavailable 上游商品已下架（仍然存在但不可购）
	// 旧版上游对下架商品返回 product_unavailable，新版改为 200 + is_active=false；
	// 此错误仅作为旧版兼容兜底使用。
	ErrUpstreamProductUnavailable = errors.New("upstream product unavailable")
	// ErrUpstreamCancelNotAllowed 上游拒绝取消订单（如订单已付款），重试也不会成功
	ErrUpstreamCancelNotAllowed = errors.New("upstream order cannot be canceled")
	// ErrUpstreamCatalogSyncUnsupported 该上游协议不支持通用商品目录自动同步（如代理厂商按规格向导建品）
	ErrUpstreamCatalogSyncUnsupported = errors.New("upstream protocol does not support catalog sync")
)

// ProviderCapabilities 描述上游协议支持的能力矩阵，供采购、资产与前端动态决策。
type ProviderCapabilities struct {
	SupportsCatalogSync     bool   `json:"supports_catalog_sync"`
	SupportsRenew           bool   `json:"supports_renew"`
	MaxRenewBatchSize       int    `json:"max_renew_batch_size"`
	SupportsUpstreamRefund  bool   `json:"supports_upstream_refund"`
	SupportsChangePassword  bool   `json:"supports_change_password"`
	SupportsChangeBandwidth bool   `json:"supports_change_bandwidth"`
	SupportsChangeProtocol  bool   `json:"supports_change_protocol"`
	SupportsAuthModeSwitch  bool   `json:"supports_auth_mode_switch"`
	SupportsReplaceIP       bool   `json:"supports_replace_ip"`
	SupportsPerIPWhitelist  bool   `json:"supports_per_ip_whitelist"`
	SupportsCancelOrder     bool   `json:"supports_cancel_order"`
	SupportsWebhook         bool   `json:"supports_webhook"`
	IdempotentOnReqOrderNo  bool   `json:"idempotent_on_req_order_no"`
	SupportsLiveQuote       bool   `json:"supports_live_quote"`
	SupportsLiveStock       bool   `json:"supports_live_stock"`
	SupportsExpiredRenew    bool   `json:"supports_expired_renew"`
	RenewCutoffMinutes      int    `json:"renew_cutoff_minutes"`
	RenewScope              string `json:"renew_scope"`
	SupportsCustomPassword  bool   `json:"supports_custom_password"`
}

// ProtocolSpec 描述已注册上游协议的元数据与能力矩阵。
type ProtocolSpec struct {
	Protocol        string
	DefaultBaseURL  string
	BillingCurrency string
	IsStaticProxy   bool
	Capabilities    ProviderCapabilities
}

var protocolSpecs = map[string]ProtocolSpec{
	constants.ConnectionProtocolDujiaoNext: {
		Protocol:        constants.ConnectionProtocolDujiaoNext,
		DefaultBaseURL:  "",
		BillingCurrency: "",
		IsStaticProxy:   false,
		Capabilities: ProviderCapabilities{
			SupportsCatalogSync:    true,
			SupportsUpstreamRefund: true,
			SupportsCancelOrder:    true,
			SupportsWebhook:        true,
			IdempotentOnReqOrderNo: true,
		},
	},
	constants.ConnectionProtocolIPDeep: {
		Protocol:        constants.ConnectionProtocolIPDeep,
		DefaultBaseURL:  "https://openapi.ipdeep.com",
		BillingCurrency: "USD",
		IsStaticProxy:   true,
		Capabilities: ProviderCapabilities{
			SupportsCatalogSync:     false,
			SupportsRenew:           true,
			MaxRenewBatchSize:       0,
			SupportsUpstreamRefund:  false,
			SupportsChangePassword:  true,
			SupportsChangeBandwidth: true,
			SupportsChangeProtocol:  false,
			SupportsAuthModeSwitch:  false,
			SupportsReplaceIP:       false,
			SupportsPerIPWhitelist:  false,
			SupportsCancelOrder:     false,
			SupportsWebhook:         false,
			IdempotentOnReqOrderNo:  false,
			SupportsLiveQuote:       false,
			SupportsLiveStock:       false,
			SupportsExpiredRenew:    false,
			RenewCutoffMinutes:      720,
			RenewScope:              "instance",
			SupportsCustomPassword:  false,
		},
	},
	constants.ConnectionProtocolProxyCheap: {
		Protocol:        constants.ConnectionProtocolProxyCheap,
		DefaultBaseURL:  "https://api.proxy-cheap.com",
		BillingCurrency: "USD",
		IsStaticProxy:   true,
		Capabilities: ProviderCapabilities{
			SupportsCatalogSync:     false,
			SupportsRenew:           true,
			MaxRenewBatchSize:       1,
			SupportsUpstreamRefund:  false,
			SupportsChangePassword:  true,
			SupportsChangeBandwidth: false,
			SupportsChangeProtocol:  false,
			SupportsAuthModeSwitch:  false,
			SupportsReplaceIP:       false,
			SupportsPerIPWhitelist:  false,
			SupportsCancelOrder:     false,
			SupportsWebhook:         false,
			IdempotentOnReqOrderNo:  false,
			SupportsLiveQuote:       false,
			SupportsLiveStock:       false,
			SupportsExpiredRenew:    false,
			RenewCutoffMinutes:      60,
			RenewScope:              "instance",
			SupportsCustomPassword:  false,
		},
	},
}

// LookupProtocolSpec 按协议名查询注册表中的元数据规格。
func LookupProtocolSpec(protocol string) (ProtocolSpec, bool) {
	spec, ok := protocolSpecs[protocol]
	return spec, ok
}

// IsSupportedProtocol 判断协议是否已在上游协议规格表中注册。
func IsSupportedProtocol(protocol string) bool {
	_, ok := protocolSpecs[protocol]
	return ok
}

// ProtocolCapabilities 返回指定协议的能力矩阵，未注册协议返回全 false 零值。
func ProtocolCapabilities(protocol string) ProviderCapabilities {
	spec, ok := LookupProtocolSpec(protocol)
	if !ok {
		return ProviderCapabilities{}
	}
	return spec.Capabilities
}

// UpstreamOrderRef 统一表示上游订单查询/取消引用，兼容整数主键与字符串订单号。
type UpstreamOrderRef struct {
	OrderID           uint   `json:"order_id,omitempty"`
	OrderNo           string `json:"order_no,omitempty"`
	DownstreamOrderNo string `json:"downstream_order_no,omitempty"`
}

// IsEmpty 判断上游订单引用是否不含任何有效标识。
func (r UpstreamOrderRef) IsEmpty() bool {
	return r.OrderID == 0 && r.OrderNo == ""
}

// PingResult 连接测试结果
type PingResult struct {
	SiteName        string                 `json:"site_name"`
	ProtocolVersion string                 `json:"protocol_version"`
	UserID          uint                   `json:"user_id"`
	Balance         string                 `json:"balance"`
	Currency        string                 `json:"currency"`
	MemberLevel     map[string]interface{} `json:"member_level,omitempty"`
}

// ListProductsOpts 商品列表参数
type ListProductsOpts struct {
	Page            int
	PageSize        int
	UpdatedAfter    *time.Time
	IncludeInactive bool // 是否包含已下架商品（用于下游识别上游下架/删除）
}

// ProductListResult 商品列表结果
type ProductListResult struct {
	Total int               `json:"total"`
	Items []UpstreamProduct `json:"items"`
	// Page/PageSize 是上游回声的分页参数。上游会把 page_size 压到自己的上限，
	// 下游翻页时必须以这里为准，否则请求 200 条只拿回 50 条会被误判成最后一页。
	// 旧版上游不返回这两个字段时为 0，调用方需回退到请求值。
	Page     int `json:"page"`
	PageSize int `json:"page_size"`
	// IncludesInactive 上游是否真的返回了下架商品（响应回声字段）
	// 旧上游不识别 include_inactive 参数，此字段为 false，下游不可据此推断"missing=已删除"
	IncludesInactive bool `json:"includes_inactive"`
}

// UpstreamProduct 上游商品信息
type UpstreamProduct struct {
	ID               uint                              `json:"id"`
	Slug             string                            `json:"slug"`
	SeoMeta          jsonmap.JSON                      `json:"seo_meta"`
	Title            jsonmap.JSON                      `json:"title"`
	Description      jsonmap.JSON                      `json:"description"`
	Content          jsonmap.JSON                      `json:"content"`
	Images           []string                          `json:"images"`
	Tags             []string                          `json:"tags"`
	PriceAmount      string                            `json:"price_amount"`
	OriginalPrice    string                            `json:"original_price,omitempty"`
	MemberPrice      string                            `json:"member_price,omitempty"`
	WholesalePrices  productdomain.WholesalePriceTiers `json:"wholesale_prices,omitempty"`
	Currency         string                            `json:"currency"`
	FulfillmentType  string                            `json:"fulfillment_type"`
	ManualFormSchema jsonmap.JSON                      `json:"manual_form_schema"`
	IsActive         bool                              `json:"is_active"`
	CategoryID       uint                              `json:"category_id"`
	SKUs             []UpstreamSKU                     `json:"skus"`
	UpdatedAt        time.Time                         `json:"updated_at"`
}

// UpstreamCategory 上游分类信息
type UpstreamCategory struct {
	ID        uint         `json:"id"`
	ParentID  uint         `json:"parent_id"`
	Slug      string       `json:"slug"`
	Name      jsonmap.JSON `json:"name"`
	Icon      string       `json:"icon"`
	SortOrder int          `json:"sort_order"`
}

// CategoryListResult 分类列表结果
type CategoryListResult struct {
	Supported  bool               `json:"supported"`
	Categories []UpstreamCategory `json:"categories"`
}

// UpstreamSKU 上游 SKU 信息
type UpstreamSKU struct {
	ID            uint         `json:"id"`
	SKUCode       string       `json:"sku_code"`
	SpecValues    jsonmap.JSON `json:"spec_values"`
	PriceAmount   string       `json:"price_amount"`
	OriginalPrice string       `json:"original_price,omitempty"`
	MemberPrice   string       `json:"member_price,omitempty"`
	StockStatus   string       `json:"stock_status"`
	StockQuantity int          `json:"stock_quantity"` // 实际可用库存（-1=无限）
	IsActive      bool         `json:"is_active"`
}

// CreateUpstreamOrderReq 创建上游采购单请求
type CreateUpstreamOrderReq struct {
	SKUID             uint         `json:"sku_id"`
	UpstreamSpec      jsonmap.JSON `json:"upstream_spec,omitempty"`
	Quantity          int          `json:"quantity"`
	ManualFormData    jsonmap.JSON `json:"manual_form_data,omitempty"`
	DownstreamOrderNo string       `json:"downstream_order_no"`
	TraceID           string       `json:"trace_id"`
	CallbackURL       string       `json:"callback_url"`
}

// CreateUpstreamOrderResp 创建上游采购单响应
type CreateUpstreamOrderResp struct {
	OK           bool                 `json:"ok"`
	OrderID      uint                 `json:"order_id,omitempty"`
	OrderNo      string               `json:"order_no,omitempty"`
	Status       string               `json:"status,omitempty"`
	Amount       string               `json:"amount,omitempty"`
	Currency     string               `json:"currency,omitempty"`
	Fulfillment  *UpstreamFulfillment `json:"fulfillment,omitempty"`
	ErrorCode    string               `json:"error_code,omitempty"`
	ErrorMessage string               `json:"error_message,omitempty"`
}

// UpstreamFulfillment 上游交付信息
type UpstreamFulfillment struct {
	Type         string       `json:"type"`
	Status       string       `json:"status"`
	Payload      string       `json:"payload"`
	DeliveryData jsonmap.JSON `json:"delivery_data"`
	DeliveredAt  *time.Time   `json:"delivered_at,omitempty"`
}

// UpstreamOrderDetail 上游订单详情
type UpstreamOrderDetail struct {
	OrderID        uint                 `json:"order_id"`
	OrderNo        string               `json:"order_no"`
	Status         string               `json:"status"`
	Amount         string               `json:"amount"`
	RefundedAmount string               `json:"refunded_amount,omitempty"`
	Currency       string               `json:"currency"`
	ExpectedCount  int                  `json:"expected_count,omitempty"`
	SuccessCount   int                  `json:"success_count,omitempty"`
	FailedCount    int                  `json:"failed_count,omitempty"`
	Fulfillment    *UpstreamFulfillment `json:"fulfillment,omitempty"`
	StaticIPs      []StaticIPItem       `json:"static_ips,omitempty"`
	// RefundRecords 上游退款记录（协议兼容字段）
	RefundRecords []jsonmap.JSON `json:"refund_records,omitempty"`
}

// Adapter 上游站点适配器接口
type Adapter interface {
	// Capabilities 返回该适配器的协议能力矩阵
	Capabilities() ProviderCapabilities

	// Ping 连接测试
	Ping(ctx context.Context) (*PingResult, error)

	// ListCategories 拉取上游分类列表
	ListCategories(ctx context.Context) (*CategoryListResult, error)

	// ListProducts 拉取上游商品列表
	ListProducts(ctx context.Context, opts ListProductsOpts) (*ProductListResult, error)

	// GetProduct 获取单个商品详情
	GetProduct(ctx context.Context, productID uint) (*UpstreamProduct, error)

	// CreateOrder 发起采购单
	CreateOrder(ctx context.Context, req CreateUpstreamOrderReq) (*CreateUpstreamOrderResp, error)

	// GetOrder 查询上游订单状态
	GetOrder(ctx context.Context, ref UpstreamOrderRef) (*UpstreamOrderDetail, error)

	// CancelOrder 取消采购单
	CancelOrder(ctx context.Context, ref UpstreamOrderRef) error

	// DownloadImage 下载图片到本地
	DownloadImage(ctx context.Context, imageURL string) (localPath string, err error)
}

// NewAdapter 根据协议类型创建适配器
func NewAdapter(conn *siteconnectiondomain.Connection, uploadsDir string) (Adapter, error) {
	if conn == nil {
		return nil, fmt.Errorf("connection is nil")
	}
	switch conn.Protocol {
	case constants.ConnectionProtocolDujiaoNext:
		return NewDujiaoNextAdapter(conn, uploadsDir), nil
	case constants.ConnectionProtocolIPDeep:
		return NewIPDeepAdapter(conn), nil
	case constants.ConnectionProtocolProxyCheap:
		return NewProxyCheapAdapter(conn), nil
	default:
		return nil, fmt.Errorf("unsupported protocol: %s", conn.Protocol)
	}
}
