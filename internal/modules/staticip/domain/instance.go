package domain

import (
	"crypto/sha256"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/shared/staticippricing"
	"github.com/shopspring/decimal"
)

// Instance 表示一条已开通并归属于注册会员的静态 IP 资产实例（供应商无关）。
type Instance struct {
	ID                 uint                      `gorm:"primarykey" json:"id"`
	SourceType         string                    `gorm:"type:varchar(32);index;not null;default:'upstream'" json:"source_type"`
	ManualTemplateID   uint                      `gorm:"index;not null;default:0" json:"manual_template_id"`
	AllowRenew         bool                      `gorm:"not null;default:false" json:"allow_renew"`
	CustomRenewPlans   ManualRenewPlanOptionList `gorm:"type:json" json:"custom_renew_plans,omitempty"`
	AdminNote          string                    `gorm:"type:varchar(255);not null;default:''" json:"admin_note"`
	UserID             uint                      `gorm:"index;not null" json:"user_id"`
	OrderID            uint                      `gorm:"index;not null" json:"order_id"`
	OrderNo            string                    `gorm:"type:varchar(64);index;not null" json:"order_no"`
	ProcurementOrderID uint                      `gorm:"index;not null" json:"procurement_order_id"`
	PendingOperationID uint                      `gorm:"index;not null;default:0" json:"pending_operation_id"`
	ConnectionID       uint                      `gorm:"uniqueIndex:uniq_static_ip_conn_ext;index;not null" json:"connection_id"`
	ProviderProtocol   string                    `gorm:"type:varchar(32);not null" json:"provider_protocol"`
	LocalProductID     uint                      `gorm:"index;not null" json:"local_product_id"`
	LocalSKUID         uint                      `gorm:"column:local_sku_id;index;not null" json:"local_sku_id"`
	ProductLineID      uint                      `gorm:"index;not null;default:0" json:"product_line_id"`
	UpstreamOrderNo    string                    `gorm:"type:varchar(64);index;not null;default:''" json:"upstream_order_no"`
	SpecKey            string                    `gorm:"type:varchar(160);index;not null;default:''" json:"spec_key"`
	ExternalInstanceID string                    `gorm:"type:varchar(128);uniqueIndex:uniq_static_ip_conn_ext;not null" json:"external_instance_id"`
	ProxyType          string                    `gorm:"type:varchar(32);not null;default:''" json:"proxy_type"`
	AreaCode           string                    `gorm:"type:varchar(64);not null;default:''" json:"area_code"`
	AreaName           string                    `gorm:"type:varchar(120);not null;default:''" json:"area_name"`
	CountryCode        string                    `gorm:"type:varchar(64);not null;default:''" json:"country_code"`
	CountryName        string                    `gorm:"type:varchar(120);not null;default:''" json:"country_name"`
	CityCode           string                    `gorm:"type:varchar(64);not null;default:''" json:"city_code"`
	CityName           string                    `gorm:"type:varchar(120);not null;default:''" json:"city_name"`
	Host               string                    `gorm:"type:varchar(255);not null;default:''" json:"host"`
	ExitIP             string                    `gorm:"type:varchar(64);index;not null;default:''" json:"exit_ip"`
	Port               string                    `gorm:"type:varchar(16);not null;default:''" json:"port"`
	Username           string                    `gorm:"type:varchar(128);not null;default:''" json:"username"`
	Password           string                    `gorm:"type:varchar(128);not null;default:''" json:"password"`
	AuthMode           string                    `gorm:"type:varchar(32);not null;default:''" json:"auth_mode"`
	Protocol           string                    `gorm:"type:varchar(32);not null;default:''" json:"protocol"`
	Status             string                    `gorm:"type:varchar(32);index;not null;default:'active'" json:"status"`
	UserNote           string                    `gorm:"type:varchar(255);not null;default:''" json:"user_note"`
	NativeType         int                       `gorm:"not null;default:0" json:"native_type"`
	Mbps               int                       `gorm:"not null;default:0" json:"mbps"`
	IsSpecialOffer     bool                      `gorm:"not null;default:false" json:"is_special_offer"`
	ActivatedAt        *time.Time                `json:"activated_at,omitempty"`
	ExpireAt           *time.Time                `gorm:"index" json:"expire_at,omitempty"`
	RenewCutoffAt      *time.Time                `gorm:"index" json:"renew_cutoff_at,omitempty"`
	LastSyncedAt       *time.Time                `json:"last_synced_at,omitempty"`
	RemindedTierDays   int                       `gorm:"not null;default:0" json:"reminded_tier_days"`
	RemindedExpireAt   *time.Time                `json:"reminded_expire_at,omitempty"`
	ProviderMeta       jsonmap.JSON              `gorm:"type:json" json:"provider_meta,omitempty"`
	CreatedAt          time.Time                 `gorm:"index" json:"created_at"`
	UpdatedAt          time.Time                 `gorm:"index" json:"updated_at"`
	DeletedAt          *time.Time                `gorm:"index" json:"-"`
}

func (Instance) TableName() string { return "static_ip_instances" }

// IsManual 判断实例是否为商户自有托管静态 IP。
func (i Instance) IsManual() bool {
	return strings.TrimSpace(i.SourceType) == constants.StaticIPSourceManual
}

// EffectiveSourceType 返回实例规范化后的托管来源，空值按存量上游处理。
func (i Instance) EffectiveSourceType() string {
	if i.IsManual() {
		return constants.StaticIPSourceManual
	}
	return constants.StaticIPSourceUpstream
}

// ManualCapabilities 返回自有静态 IP 实例的能力矩阵，截止分钟数按系统设置动态计算。
func ManualCapabilities(cutoffHours int) Capabilities {
	if cutoffHours < 0 {
		cutoffHours = 0
	}
	return Capabilities{
		SupportsCatalogSync:     false,
		SupportsRenew:           true,
		SupportsChangePassword:  false,
		SupportsChangeBandwidth: false,
		SupportsReplaceIP:       false,
		SupportsPerIPWhitelist:  false,
		SupportsCancelOrder:     false,
		SupportsWebhook:         false,
		IdempotentOnReqOrderNo:  false,
		SupportsLiveQuote:       false,
		SupportsLiveStock:       false,
		SupportsExpiredRenew:    false,
		RenewCutoffMinutes:      cutoffHours * 60,
		RenewScope:              "instance",
		SupportsCustomPassword:  false,
	}
}

// RenewPlan 表示方案 2A 下按连接与 SKU/规格配置的站内多周期续费价。
type RenewPlan struct {
	ID               uint         `gorm:"primarykey" json:"id"`
	ConnectionID     uint         `gorm:"index;not null" json:"connection_id"`
	LocalProductID   uint         `gorm:"index;not null" json:"local_product_id"`
	LocalSKUID       uint         `gorm:"column:local_sku_id;index;not null" json:"local_sku_id"`
	SpecKey          string       `gorm:"type:varchar(160);index;not null;default:''" json:"spec_key"`
	ProviderPlanID   string       `gorm:"type:varchar(64);not null" json:"provider_plan_id"`
	Name             string       `gorm:"type:varchar(120);not null" json:"name"`
	DurationDays     int          `gorm:"not null" json:"duration_days"`
	UpstreamPrice    money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"upstream_price"`
	UpstreamCurrency string       `gorm:"type:varchar(16);not null;default:'USD'" json:"upstream_currency"`
	PriceAmount      money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"price_amount"`
	Currency         string       `gorm:"type:varchar(16);not null;default:''" json:"currency"`
	AutoPricing      bool         `gorm:"not null;default:false" json:"auto_pricing"`
	IsActive         bool         `gorm:"not null;default:true" json:"is_active"`
	SortOrder        int          `gorm:"not null;default:0" json:"sort_order"`
	CreatedAt        time.Time    `gorm:"index" json:"created_at"`
	UpdatedAt        time.Time    `gorm:"index" json:"updated_at"`
	DeletedAt        *time.Time   `gorm:"index" json:"-"`
}

func (RenewPlan) TableName() string { return "static_ip_renew_plans" }

// Spec 描述绑定在本地 SKU 上的标准化静态代理采购规格。
type Spec struct {
	ProxyType         string `json:"proxy_type"`
	AreaCode          string `json:"area_code"`
	AreaName          string `json:"area_name"`
	CountryCode       string `json:"country_code"`
	CountryName       string `json:"country_name"`
	CityCode          string `json:"city_code"`
	CityName          string `json:"city_name"`
	SetmealID         string `json:"setmeal_id"`
	DurationDays      int    `json:"duration_days"`
	NativeType        int    `json:"native_type"`
	Mbps              int    `json:"mbps"`
	IsSpecialOffer    bool   `json:"is_special_offer"`
	Protocol          string `json:"protocol"`
	UpstreamProductID string `json:"upstream_product_id"`
}

// Normalize 清洗规格中的前后空白，确保规格键与映射持久化一致。
func (s Spec) Normalize() Spec {
	s.ProxyType = strings.TrimSpace(s.ProxyType)
	s.AreaCode = strings.TrimSpace(s.AreaCode)
	s.AreaName = strings.TrimSpace(s.AreaName)
	s.CountryCode = strings.TrimSpace(s.CountryCode)
	s.CountryName = strings.TrimSpace(s.CountryName)
	s.CityCode = strings.TrimSpace(s.CityCode)
	s.CityName = strings.TrimSpace(s.CityName)
	s.SetmealID = strings.TrimSpace(s.SetmealID)
	s.Protocol = strings.TrimSpace(s.Protocol)
	s.UpstreamProductID = strings.TrimSpace(s.UpstreamProductID)
	return s
}

// BuildSpecKey 生成用于跨周期/跨连接匹配的标准规格键。
func BuildSpecKey(spec Spec) string {
	n := spec.Normalize()
	return fmt.Sprintf("%s:%s:%s:%s:%d:%d",
		strings.ToLower(n.ProxyType),
		n.AreaCode,
		n.CountryCode,
		n.CityCode,
		n.NativeType,
		n.Mbps,
	)
}

// BuildMigratedSpecKey 将既有规格键中的带宽末段迁移为目标带宽，兼容旧版 6 段 `...:10` 与新版 `...:10m` 格式。
func BuildMigratedSpecKey(specKey string, targetMbps int) string {
	trimmed := strings.TrimSpace(specKey)
	if trimmed == "" || targetMbps <= 0 {
		return trimmed
	}
	idx := strings.LastIndex(trimmed, ":")
	if idx < 0 || idx == len(trimmed)-1 {
		return trimmed
	}
	prefix := trimmed[:idx+1]
	last := trimmed[idx+1:]
	if len(last) > 1 && (last[len(last)-1] == 'm' || last[len(last)-1] == 'M') {
		numPart := last[:len(last)-1]
		if isUnsignedDigits(numPart) {
			return prefix + strconv.Itoa(targetMbps) + last[len(last)-1:]
		}
	}
	if isUnsignedDigits(last) {
		return prefix + strconv.Itoa(targetMbps)
	}
	return trimmed
}

// PricingConfig 表示 site_connections.extra_config.static_ip_pricing 解析后的结构化定价参数。
type PricingConfig struct {
	staticippricing.Policy
}

// ParsePricingConfig 从 site_connections.extra_config 解析 static_ip_pricing 配置。
func ParsePricingConfig(extra jsonmap.JSON) PricingConfig {
	return PricingConfig{Policy: staticippricing.ParseExtraConfig(extra)}
}

// BandwidthChangeQuoteView 是静态 IP 升配带宽的本地试算结果视图。
type BandwidthChangeQuoteView struct {
	InstanceID       uint         `json:"instance_id"`
	ConnectionID     uint         `json:"connection_id"`
	CurrentMbps      int          `json:"current_mbps"`
	TargetMbps       int          `json:"target_mbps"`
	StepMbps         int          `json:"step_mbps"`
	Steps            int          `json:"steps"`
	NextSpecKey      string       `json:"next_spec_key"`
	RemainingDays    int          `json:"remaining_days"`
	UpstreamPrice    money.Amount `json:"-"`
	UpstreamCurrency string       `json:"-"`
	PriceAmount      money.Amount `json:"price_amount"`
	Currency         string       `json:"currency"`
}

// ImportOfferID identifies a first-purchase option independently of its price or display name.
func ImportOfferID(spec Spec) string {
	normalized := spec.Normalize()
	switch strings.ToLower(normalized.ProxyType) {
	case "isp", "staticresidential":
		normalized.ProxyType = "staticresidential"
	case "dc", "staticdatacenter":
		normalized.ProxyType = "staticdatacenter"
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s\x00%s\x00%d\x00%t",
		strings.ToLower(BuildSpecKey(normalized)), normalized.SetmealID, normalized.DurationDays, normalized.IsSpecialOffer))))
}

// ToJSONMap 转换为可直接写入 sku_mappings.upstream_spec 且被供应商适配器直读的 JSON 映射。
func (s Spec) ToJSONMap() jsonmap.JSON {
	n := s.Normalize()
	return jsonmap.JSON{
		"area_code":           n.AreaCode,
		"country_code":        n.CountryCode,
		"city_code":           n.CityCode,
		"setmeal_id":          n.SetmealID,
		"native_type":         n.NativeType,
		"mbps":                n.Mbps,
		"is_special_offer":    n.IsSpecialOffer,
		"proxy_type":          n.ProxyType,
		"area_name":           n.AreaName,
		"country_name":        n.CountryName,
		"city_name":           n.CityName,
		"protocol":            n.Protocol,
		"duration_days":       n.DurationDays,
		"upstream_product_id": n.UpstreamProductID,
		"spec_key":            BuildSpecKey(n),
	}
}

// ParseSpecFromJSONMap 从 sku_mappings.upstream_spec 还原标准规格对象。
func ParseSpecFromJSONMap(raw jsonmap.JSON) Spec {
	if len(raw) == 0 {
		return Spec{}
	}
	return Spec{
		ProxyType:         readMapString(raw, "proxy_type"),
		AreaCode:          readMapString(raw, "area_code", "AreaCode"),
		AreaName:          readMapString(raw, "area_name", "AreaName"),
		CountryCode:       readMapString(raw, "country_code", "CountryCode"),
		CountryName:       readMapString(raw, "country_name", "CountryName"),
		CityCode:          readMapString(raw, "city_code", "CityCode"),
		CityName:          readMapString(raw, "city_name", "CityName"),
		SetmealID:         readMapString(raw, "setmeal_id", "SetmealId"),
		DurationDays:      readMapInt(raw, "duration_days"),
		NativeType:        readMapInt(raw, "native_type", "NativeType"),
		Mbps:              readMapInt(raw, "mbps", "Mbps"),
		IsSpecialOffer:    readMapBool(raw, "is_special_offer", "IsSpecialOffer"),
		Protocol:          readMapString(raw, "protocol"),
		UpstreamProductID: readMapString(raw, "upstream_product_id"),
	}.Normalize()
}

// RenewPlanInput 描述管理员提交的单条续费方案配置。
type RenewPlanInput struct {
	ProviderPlanID   string           `json:"provider_plan_id"`
	Name             string           `json:"name"`
	DurationDays     int              `json:"duration_days"`
	UpstreamPrice    *decimal.Decimal `json:"upstream_price,omitempty"`
	UpstreamCurrency string           `json:"upstream_currency,omitempty"`
	PriceAmount      *decimal.Decimal `json:"price_amount,omitempty"`
	Currency         string           `json:"currency,omitempty"`
	AutoPricing      bool             `json:"auto_pricing"`
	IsActive         *bool            `json:"is_active,omitempty"`
	SortOrder        int              `json:"sort_order"`
}

// InstancePorts 描述静态 IP 实例对买家安全透出的多协议可用端口。
type InstancePorts struct {
	HTTP   string `json:"http,omitempty"`
	HTTPS  string `json:"https,omitempty"`
	SOCKS5 string `json:"socks5,omitempty"`
}

// Capabilities 描述实例所属供应商协议对外暴露的操作能力矩阵。
type Capabilities struct {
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

// UserRenewPlanView 是用户侧可见的续费方案视图（不含上游底价）。
type UserRenewPlanView struct {
	ID             uint         `json:"id"`
	ProviderPlanID string       `json:"provider_plan_id"`
	Name           string       `json:"name"`
	DurationDays   int          `json:"duration_days"`
	PriceAmount    money.Amount `json:"price_amount"`
	Currency       string       `json:"currency"`
	SortOrder      int          `json:"sort_order"`
}

// UserInstanceView 是前台会员“我的静态 IP”返回的实例视图。
type UserInstanceView struct {
	ID                      uint                `json:"id"`
	SourceType              string              `json:"source_type"`
	ManualTemplateID        uint                `json:"manual_template_id"`
	HasCustomRenewPlans     bool                `json:"has_custom_renew_plans"`
	UserID                  uint                `json:"user_id"`
	OrderID                 uint                `json:"order_id"`
	OrderNo                 string              `json:"order_no"`
	ConnectionID            uint                `json:"connection_id"`
	ProviderProtocol        string              `json:"provider_protocol"`
	LocalProductID          uint                `json:"local_product_id"`
	LocalSKUID              uint                `json:"local_sku_id"`
	SpecKey                 string              `json:"spec_key"`
	ExternalInstanceID      string              `json:"external_instance_id"`
	ProxyType               string              `json:"proxy_type"`
	AreaCode                string              `json:"area_code"`
	AreaName                string              `json:"area_name"`
	CountryCode             string              `json:"country_code"`
	CountryName             string              `json:"country_name"`
	CityCode                string              `json:"city_code"`
	CityName                string              `json:"city_name"`
	Host                    string              `json:"host"`
	ExitIP                  string              `json:"exit_ip"`
	Port                    string              `json:"port"`
	Ports                   *InstancePorts      `json:"ports,omitempty"`
	Username                string              `json:"username"`
	Password                string              `json:"password"`
	AuthMode                string              `json:"auth_mode,omitempty"`
	ISPName                 string              `json:"isp_name,omitempty"`
	Protocol                string              `json:"protocol"`
	Status                  string              `json:"status"`
	PendingOperationID      uint                `json:"pending_operation_id"`
	PendingOperationStatus  string              `json:"pending_operation_status,omitempty"`
	PendingOperationOrderNo string              `json:"pending_operation_order_no,omitempty"`
	UserNote                string              `json:"user_note"`
	NativeType              int                 `json:"native_type"`
	Mbps                    int                 `json:"mbps"`
	IsSpecialOffer          bool                `json:"is_special_offer"`
	ActivatedAt             *time.Time          `json:"activated_at,omitempty"`
	ExpireAt                *time.Time          `json:"expire_at,omitempty"`
	RenewCutoffAt           *time.Time          `json:"renew_cutoff_at,omitempty"`
	LastSyncedAt            *time.Time          `json:"last_synced_at,omitempty"`
	CreatedAt               time.Time           `json:"created_at"`
	UpdatedAt               time.Time           `json:"updated_at"`
	Capabilities            Capabilities        `json:"capabilities"`
	CanRenew                bool                `json:"can_renew"`
	RenewPlans              []UserRenewPlanView `json:"renew_plans"`
	CanChangeBandwidth      bool                `json:"can_change_bandwidth"`
	BandwidthStepMbps       int                 `json:"bandwidth_step_mbps,omitempty"`
	BandwidthOptions        []int               `json:"bandwidth_options,omitempty"`
}

// AdminInstanceView 是后台管理返回的静态 IP 实例视图。
type AdminInstanceView struct {
	Instance
	UserEmail       string       `json:"user_email"`
	UserDisplayName string       `json:"user_display_name"`
	ConnectionName  string       `json:"connection_name"`
	AllowRenew      bool         `json:"allow_renew"`
	Capabilities    Capabilities `json:"capabilities"`
	CanRenew        bool         `json:"can_renew"`
	RenewPlans      []RenewPlan  `json:"renew_plans"`
}

// BindingView 是后台查询/保存 SKU 静态 IP 绑定后返回的完整视图。
type BindingView struct {
	ConnectionID         uint         `json:"connection_id"`
	ConnectionName       string       `json:"connection_name,omitempty"`
	ProviderProtocol     string       `json:"provider_protocol,omitempty"`
	LocalProductID       uint         `json:"local_product_id"`
	LocalSKUID           uint         `json:"local_sku_id"`
	ProductMappingID     uint         `json:"product_mapping_id"`
	SKUMappingID         uint         `json:"sku_mapping_id"`
	SpecKey              string       `json:"spec_key"`
	Spec                 Spec         `json:"spec"`
	UpstreamPrice        money.Amount `json:"upstream_price"`
	LocalPriceAmount     money.Amount `json:"local_price_amount"`
	LocalCostPriceAmount money.Amount `json:"local_cost_price_amount"`
	PurchaseType         string       `json:"purchase_type"`
	FulfillmentType      string       `json:"fulfillment_type"`
	RenewPlans           []RenewPlan  `json:"renew_plans"`
}

func readMapString(m jsonmap.JSON, keys ...string) string {
	for _, key := range keys {
		raw, ok := m[key]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case string:
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				return trimmed
			}
		case float64:
			return strconv.FormatInt(int64(v), 10)
		case int:
			return strconv.Itoa(v)
		case int64:
			return strconv.FormatInt(v, 10)
		}
	}
	return ""
}

func readMapInt(m jsonmap.JSON, keys ...string) int {
	for _, key := range keys {
		raw, ok := m[key]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case int:
			return v
		case int64:
			return int(v)
		case float64:
			return int(v)
		case string:
			if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
				return parsed
			}
		}
	}
	return 0
}

func readMapBool(m jsonmap.JSON, keys ...string) bool {
	for _, key := range keys {
		raw, ok := m[key]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case bool:
			return v
		case string:
			trimmed := strings.TrimSpace(strings.ToLower(v))
			return trimmed == "1" || trimmed == "true"
		case float64:
			return v != 0
		case int:
			return v != 0
		}
	}
	return false
}

func isUnsignedDigits(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
