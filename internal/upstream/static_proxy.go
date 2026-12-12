package upstream

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

// StaticProxyPackage 描述代理供应商的时长套餐选项（供应商无关标准化模型）。
type StaticProxyPackage struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Type         string `json:"type"`
	DurationDays int    `json:"duration_days"`
}

// StaticProxyProduct 描述代理供应商可售地区与基准定价。
type StaticProxyProduct struct {
	ID           string       `json:"id"`
	ProxyType    string       `json:"proxy_type"`
	AreaCode     string       `json:"area_code"`
	AreaName     string       `json:"area_name"`
	CountryCode  string       `json:"country_code"`
	CountryName  string       `json:"country_name"`
	CityCode     string       `json:"city_code"`
	CityName     string       `json:"city_name"`
	Name         string       `json:"name"`
	Protocol     string       `json:"protocol"`
	Price        string       `json:"price"`
	Currency     string       `json:"currency"`
	ProviderMeta jsonmap.JSON `json:"provider_meta,omitempty"`
}

type StaticProxyOffer struct {
	Product    StaticProxyProduct
	Package    StaticProxyPackage
	NativeType int
	Mbps       int
	QuoteBasis string
}

type StaticProxyImportCatalog interface {
	ListStaticOffers(ctx context.Context) ([]StaticProxyOffer, error)
}

// StaticProxyAreaNode 描述代理供应商地区层级树。
type StaticProxyAreaNode struct {
	Code     string                `json:"code"`
	Name     string                `json:"name"`
	Level    int                   `json:"level"`
	SortCode int                   `json:"sort_code"`
	Children []StaticProxyAreaNode `json:"children,omitempty"`
}

// StaticProxyCredentials 描述静态代理凭据轮换后的最新账号密码。
type StaticProxyCredentials struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// StaticIPPorts 描述静态代理在各协议下的可用监听端口。
type StaticIPPorts struct {
	HTTP   string `json:"http,omitempty"`
	HTTPS  string `json:"https,omitempty"`
	SOCKS5 string `json:"socks5,omitempty"`
}

// ReconcileOrderReq 封装超时或不确定采购单的上游查单对账上下文。
type ReconcileOrderReq struct {
	ActionType   string       `json:"action_type,omitempty"`
	ReqOrderNo   string       `json:"req_order_no,omitempty"`
	SubmittedAt  *time.Time   `json:"submitted_at,omitempty"`
	UpstreamSpec jsonmap.JSON `json:"upstream_spec,omitempty"`
}

// StaticIPItem 描述一条标准化的静态 IP 实例交付数据（供应商无关）。
type StaticIPItem struct {
	ExternalInstanceID string         `json:"external_instance_id"`
	ProxyType          string         `json:"proxy_type"`
	AreaCode           string         `json:"area_code"`
	AreaName           string         `json:"area_name"`
	CountryCode        string         `json:"country_code"`
	CountryName        string         `json:"country_name"`
	CityCode           string         `json:"city_code"`
	CityName           string         `json:"city_name"`
	Host               string         `json:"host"`
	ExitIP             string         `json:"exit_ip"`
	Port               string         `json:"port"`
	Username           string         `json:"username"`
	Password           string         `json:"password"`
	Protocol           string         `json:"protocol"`
	AuthMode           string         `json:"auth_mode,omitempty"`
	ISPName            string         `json:"isp_name,omitempty"`
	Ports              *StaticIPPorts `json:"ports,omitempty"`
	Status             string         `json:"status"`
	NativeType         int            `json:"native_type"`
	Mbps               int            `json:"mbps"`
	IsSpecialOffer     bool           `json:"is_special_offer"`
	ActivatedAt        *time.Time     `json:"activated_at,omitempty"`
	ExpireAt           *time.Time     `json:"expire_at,omitempty"`
	ProviderMeta       jsonmap.JSON   `json:"provider_meta,omitempty"`
}

// RenewStaticIPReq 发起静态 IP 续费请求。
type RenewStaticIPReq struct {
	DownstreamOrderNo   string       `json:"downstream_order_no"`
	ExternalInstanceIDs []string     `json:"external_instance_ids"`
	ProviderPlanID      string       `json:"provider_plan_id"`
	DurationDays        int          `json:"duration_days,omitempty"`
	ExtraSpec           jsonmap.JSON `json:"extra_spec,omitempty"`
}

// ChangeBandwidthReq 发起静态 IP 调整带宽请求。
type ChangeBandwidthReq struct {
	DownstreamOrderNo string                `json:"downstream_order_no"`
	Items             []ChangeBandwidthItem `json:"items"`
}

// ChangeBandwidthItem 单条静态 IP 调带宽明细。
type ChangeBandwidthItem struct {
	ExternalInstanceID string `json:"external_instance_id"`
	Mbps               int    `json:"mbps"`
}

// StaticProxyProvider 是静态代理供应商的可选能力接口，避免把代理专有操作污染到通用 Adapter。
type StaticProxyProvider interface {
	ListStaticPackages(ctx context.Context, proxyType string) ([]StaticProxyPackage, error)
	ListStaticProducts(ctx context.Context, proxyType string) ([]StaticProxyProduct, error)
	ListStaticAreas(ctx context.Context, proxyType string) ([]StaticProxyAreaNode, error)
	FindOrderByReqNo(ctx context.Context, req ReconcileOrderReq) (*UpstreamOrderDetail, error)
	RenewStaticIPs(ctx context.Context, req RenewStaticIPReq) (*CreateUpstreamOrderResp, error)
	GetStaticIP(ctx context.Context, externalInstanceID string) (*StaticIPItem, error)
	RegenerateStaticCredentials(ctx context.Context, externalInstanceID string) (*StaticProxyCredentials, error)
	ChangeBandwidth(ctx context.Context, req ChangeBandwidthReq) (*CreateUpstreamOrderResp, error)
}

// FormatStaticIPFulfillment 把标准化静态 IP 列表组装为兼容现有交付区与专属卡片的交付载荷。
func FormatStaticIPFulfillment(items []StaticIPItem, deliveredAt *time.Time) *UpstreamFulfillment {
	if len(items) == 0 {
		return nil
	}

	payloadLines := make([]string, 0, len(items))
	structuredItems := make([]jsonmap.JSON, 0, len(items))
	entries := make([]jsonmap.JSON, 0, len(items))

	for i, item := range items {
		endpointHost := strings.TrimSpace(item.Host)
		if endpointHost == "" {
			endpointHost = strings.TrimSpace(item.ExitIP)
		}
		line := formatProxyLine(endpointHost, item.Port, item.Username, item.Password)
		if line != "" {
			payloadLines = append(payloadLines, line)
		}

		region := joinNonEmpty(" / ", item.CountryName, item.CityName)
		if region == "" {
			region = joinNonEmpty(" / ", item.CountryCode, item.CityCode)
		}

		row := jsonmap.JSON{
			"external_instance_id": item.ExternalInstanceID,
			"proxy_type":           item.ProxyType,
			"area_code":            item.AreaCode,
			"country_code":         item.CountryCode,
			"country_name":         item.CountryName,
			"city_code":            item.CityCode,
			"city_name":            item.CityName,
			"host":                 endpointHost,
			"exit_ip":              item.ExitIP,
			"port":                 item.Port,
			"username":             item.Username,
			"password":             item.Password,
			"protocol":             item.Protocol,
			"status":               item.Status,
			"mbps":                 item.Mbps,
		}
		if item.ActivatedAt != nil {
			row["activated_at"] = item.ActivatedAt.UTC().Format(time.RFC3339)
		}
		if item.ExpireAt != nil {
			row["expire_at"] = item.ExpireAt.UTC().Format(time.RFC3339)
		}
		if authMode := resolveItemSafeString(item.AuthMode, item.ProviderMeta, "auth_mode"); authMode != "" {
			row["auth_mode"] = authMode
		}
		if ispName := resolveItemSafeString(item.ISPName, item.ProviderMeta, "isp_name"); ispName != "" {
			row["isp_name"] = ispName
		}
		if ports := resolveItemSafePorts(item.Ports, item.ProviderMeta); len(ports) > 0 {
			row["ports"] = ports
		}
		structuredItems = append(structuredItems, row)

		summaryParts := []string{line}
		if item.Protocol != "" {
			summaryParts = append(summaryParts, strings.ToUpper(item.Protocol))
		}
		if region != "" {
			summaryParts = append(summaryParts, region)
		}
		if item.ExpireAt != nil {
			summaryParts = append(summaryParts, "Exp: "+item.ExpireAt.UTC().Format("2006-01-02"))
		}
		entries = append(entries, jsonmap.JSON{
			"key":   fmt.Sprintf("IP #%d", i+1),
			"value": strings.Join(summaryParts, " | "),
		})
	}

	return &UpstreamFulfillment{
		Type:    constants.FulfillmentTypeUpstream,
		Status:  constants.FulfillmentStatusDelivered,
		Payload: strings.Join(payloadLines, "\n"),
		DeliveryData: jsonmap.JSON{
			"schema":  "static_ip_v1",
			"items":   structuredItems,
			"entries": entries,
		},
		DeliveredAt: deliveredAt,
	}
}

func formatProxyLine(host, port, username, password string) string {
	host = strings.TrimSpace(host)
	port = strings.TrimSpace(port)
	username = strings.TrimSpace(username)
	password = strings.TrimSpace(password)
	if host == "" {
		return ""
	}
	parts := []string{host}
	if port != "" {
		parts = append(parts, port)
	}
	if username != "" || password != "" {
		parts = append(parts, username, password)
	}
	return strings.Join(parts, ":")
}

func joinNonEmpty(sep string, parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return strings.Join(out, sep)
}

func resolveItemSafeString(direct string, meta jsonmap.JSON, key string) string {
	if trimmed := strings.TrimSpace(direct); trimmed != "" {
		return trimmed
	}
	if len(meta) == 0 {
		return ""
	}
	if raw, ok := meta[key].(string); ok {
		return strings.TrimSpace(raw)
	}
	return ""
}

func resolveItemSafePorts(direct *StaticIPPorts, meta jsonmap.JSON) map[string]string {
	var httpPort, httpsPort, socks5Port string
	if direct != nil {
		httpPort = sanitizePortString(direct.HTTP)
		httpsPort = sanitizePortString(direct.HTTPS)
		socks5Port = sanitizePortString(direct.SOCKS5)
	} else if len(meta) > 0 {
		if rawPorts, ok := meta["ports"]; ok && rawPorts != nil {
			httpPort, httpsPort, socks5Port = extractRawPorts(rawPorts)
		}
	}
	if httpPort == "" && httpsPort == "" && socks5Port == "" {
		return nil
	}
	ports := make(map[string]string, 3)
	if httpPort != "" {
		ports["http"] = httpPort
	}
	if httpsPort != "" {
		ports["https"] = httpsPort
	}
	if socks5Port != "" {
		ports["socks5"] = socks5Port
	}
	return ports
}

func extractRawPorts(raw any) (string, string, string) {
	switch typed := raw.(type) {
	case StaticIPPorts:
		return sanitizePortString(typed.HTTP), sanitizePortString(typed.HTTPS), sanitizePortString(typed.SOCKS5)
	case *StaticIPPorts:
		if typed == nil {
			return "", "", ""
		}
		return sanitizePortString(typed.HTTP), sanitizePortString(typed.HTTPS), sanitizePortString(typed.SOCKS5)
	case map[string]string:
		return sanitizePortString(typed["http"]), sanitizePortString(typed["https"]), sanitizePortString(typed["socks5"])
	case map[string]any:
		return extractAnyPort(typed["http"]), extractAnyPort(typed["https"]), extractAnyPort(typed["socks5"])
	case jsonmap.JSON:
		return extractAnyPort(typed["http"]), extractAnyPort(typed["https"]), extractAnyPort(typed["socks5"])
	default:
		return "", "", ""
	}
}

func extractAnyPort(raw any) string {
	switch v := raw.(type) {
	case string:
		return sanitizePortString(v)
	case int:
		if v <= 0 {
			return ""
		}
		return fmt.Sprintf("%d", v)
	case int64:
		if v <= 0 {
			return ""
		}
		return fmt.Sprintf("%d", v)
	case float64:
		if v <= 0 || v != float64(int64(v)) {
			return ""
		}
		return fmt.Sprintf("%d", int64(v))
	default:
		return ""
	}
}

func sanitizePortString(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "0" {
		return ""
	}
	return trimmed
}
