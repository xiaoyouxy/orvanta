package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

const (
	// DefaultIPDeepBaseURL 是 IPDeep OpenAPI 的默认网关地址。
	DefaultIPDeepBaseURL         = "https://openapi.ipdeep.com"
	ipdeepDefaultBaseURL         = DefaultIPDeepBaseURL
	ipdeepDefaultLang            = "zh"
	ipdeepStaticResidential      = "staticResidential"
	ipdeepStaticDataCenter       = "staticDataCenter"
	ipdeepStaticResidentialLower = "staticresidential"
	ipdeepStaticDataCenterLower  = "staticdatacenter"
)

// IPDeepAdapter 实现 IPDeep OpenAPI V2 的通用上游与静态代理能力。
type IPDeepAdapter struct {
	baseURL   string
	apiKey    string
	apiSecret string
	language  string
	client    *http.Client
}

var (
	_ Adapter                  = (*IPDeepAdapter)(nil)
	_ StaticProxyProvider      = (*IPDeepAdapter)(nil)
	_ StaticProxyImportCatalog = (*IPDeepAdapter)(nil)
)

// NewIPDeepAdapter 创建 IPDeep V2 协议适配器。
func NewIPDeepAdapter(conn *siteconnectiondomain.Connection) *IPDeepAdapter {
	baseURL := strings.TrimRight(strings.TrimSpace(conn.BaseURL), "/")
	if baseURL == "" {
		baseURL = ipdeepDefaultBaseURL
	}
	lang := ipdeepDefaultLang
	if conn.ExtraConfig != nil {
		if rawLang, ok := conn.ExtraConfig["language"].(string); ok && strings.TrimSpace(rawLang) != "" {
			lang = strings.TrimSpace(rawLang)
		}
	}
	return &IPDeepAdapter{
		baseURL:   baseURL,
		apiKey:    strings.TrimSpace(conn.ApiKey),
		apiSecret: strings.TrimSpace(conn.ApiSecret),
		language:  lang,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

func (a *IPDeepAdapter) Capabilities() ProviderCapabilities {
	return ProtocolCapabilities(constants.ConnectionProtocolIPDeep)
}

func (a *IPDeepAdapter) Ping(ctx context.Context) (*PingResult, error) {
	var data struct {
		USD flexDecimalString `json:"USD"`
	}
	if err := a.call(ctx, "/openApi/V2/Account/balance", nil, &data); err != nil {
		return nil, err
	}
	balance := string(data.USD)
	if balance == "" {
		balance = "0"
	}
	return &PingResult{
		SiteName:        "IPDeep",
		ProtocolVersion: "v2",
		Balance:         balance,
		Currency:        "USD",
	}, nil
}

func (a *IPDeepAdapter) ListCategories(_ context.Context) (*CategoryListResult, error) {
	return &CategoryListResult{Supported: false, Categories: []UpstreamCategory{}}, nil
}

func (a *IPDeepAdapter) ListProducts(_ context.Context, _ ListProductsOpts) (*ProductListResult, error) {
	return nil, ErrUpstreamCatalogSyncUnsupported
}

func (a *IPDeepAdapter) GetProduct(_ context.Context, _ uint) (*UpstreamProduct, error) {
	return nil, ErrUpstreamCatalogSyncUnsupported
}

func (a *IPDeepAdapter) DownloadImage(_ context.Context, _ string) (string, error) {
	return "", ErrUpstreamCatalogSyncUnsupported
}

func (a *IPDeepAdapter) CancelOrder(_ context.Context, _ UpstreamOrderRef) error {
	return fmt.Errorf("%w: ipdeep does not support canceling orders", ErrUpstreamCancelNotAllowed)
}

// CreateOrder 调用 PayOrder/MoneyBuyStaticIp 发起静态 IP 采购单。
// 强制 IsAutoRenew=0，防止未收款时 IPDeep 自动扣减商户余额。
func (a *IPDeepAdapter) CreateOrder(ctx context.Context, req CreateUpstreamOrderReq) (*CreateUpstreamOrderResp, error) {
	reqOrderNo := strings.TrimSpace(req.DownstreamOrderNo)
	if reqOrderNo == "" {
		return invalidIPDeepOrder("ipdeep purchase requires req_order_no"), nil
	}
	spec := req.UpstreamSpec
	if len(spec) == 0 {
		return invalidIPDeepOrder("missing ipdeep upstream_spec"), nil
	}
	areaCode := specString(spec, "area_code", "AreaCode")
	countryCode := specString(spec, "country_code", "CountryCode")
	cityCode := specString(spec, "city_code", "CityCode")
	setmealID := specString(spec, "setmeal_id", "SetmealId")
	if areaCode == "" || countryCode == "" || cityCode == "" || setmealID == "" {
		return invalidIPDeepOrder("ipdeep spec requires area_code, country_code, city_code, and setmeal_id"), nil
	}
	quantity := req.Quantity
	if quantity <= 0 {
		quantity = 1
	}
	isSpecialOffer := "0"
	if specBool(spec, "is_special_offer", "IsSpecialOffer") {
		isSpecialOffer = "1"
	}

	payload := ipdeepBuyStaticIPReq{
		ReqOrderNo:     reqOrderNo,
		IsSpecialOffer: isSpecialOffer,
		AreaCode:       areaCode,
		CountryCode:    countryCode,
		CityCode:       cityCode,
		SetmealId:      setmealID,
		IsAutoRenew:    0,
		NativeType:     specInt(spec, "native_type", "NativeType"),
		Mbps:           specInt(spec, "mbps", "Mbps"),
		Num:            quantity,
	}

	var data struct {
		OrderNo     flexString `json:"OrderNo"`
		ReqOrderNo  flexString `json:"ReqOrderNo"`
		OrderStatus int        `json:"OrderStatus"`
	}
	if err := a.call(ctx, "/openApi/V2/PayOrder/MoneyBuyStaticIp", payload, &data); err != nil {
		var bizErr *ipdeepBizError
		if errors.As(err, &bizErr) {
			return &CreateUpstreamOrderResp{
				OK:           false,
				ErrorCode:    normalizeIPDeepBizError(bizErr.Code, bizErr.Message),
				ErrorMessage: bizErr.Message,
			}, nil
		}
		return nil, err
	}
	orderNo := string(data.OrderNo)
	if orderNo == "" {
		return nil, errors.New("ipdeep MoneyBuyStaticIp succeeded without OrderNo")
	}
	status := "processing"
	if data.OrderStatus == 1 {
		status = "completed"
	}
	return &CreateUpstreamOrderResp{
		OK:       true,
		OrderNo:  orderNo,
		Status:   status,
		Currency: "USD",
	}, nil
}

// GetOrder 调用 PayOrder/info 查询静态 IP 订单状态并归一化交付结果。
func (a *IPDeepAdapter) GetOrder(ctx context.Context, ref UpstreamOrderRef) (*UpstreamOrderDetail, error) {
	if strings.TrimSpace(ref.OrderNo) == "" && strings.TrimSpace(ref.DownstreamOrderNo) == "" {
		return nil, errors.New("ipdeep GetOrder requires order_no or downstream_order_no")
	}
	reqPayload := map[string]string{
		"OrderNo":    strings.TrimSpace(ref.OrderNo),
		"ReqOrderNo": strings.TrimSpace(ref.DownstreamOrderNo),
	}
	var data ipdeepOrderInfoResp
	if err := a.call(ctx, "/openApi/V2/PayOrder/info", reqPayload, &data); err != nil {
		return nil, err
	}
	return normalizeIPDeepOrderDetail(&data), nil
}

// FindOrderByReqNo 在网络超时/不确定是否已扣款时用于先查单恢复。
func (a *IPDeepAdapter) FindOrderByReqNo(ctx context.Context, req ReconcileOrderReq) (*UpstreamOrderDetail, error) {
	reqOrderNo := strings.TrimSpace(req.ReqOrderNo)
	if reqOrderNo == "" {
		return nil, nil
	}
	detail, err := a.GetOrder(ctx, UpstreamOrderRef{DownstreamOrderNo: reqOrderNo})
	if err != nil {
		var bizErr *ipdeepBizError
		if errors.As(err, &bizErr) && normalizeIPDeepErrorCode(bizErr.Code) == "not_found" {
			return nil, nil
		}
		return nil, err
	}
	if detail == nil || strings.TrimSpace(detail.OrderNo) == "" {
		return nil, nil
	}
	return detail, nil
}

func (a *IPDeepAdapter) ListStaticPackages(ctx context.Context, proxyType string) ([]StaticProxyPackage, error) {
	type packageRow struct {
		ID   flexString `json:"Id"`
		Name string     `json:"Name"`
		Type string     `json:"Type"`
		Day  int        `json:"Day"`
	}
	rows, err := listIPDeepCatalog[packageRow](ctx, a, "/openApi/V2/StaticProxy/package", proxyType)
	if err != nil {
		return nil, err
	}
	out := make([]StaticProxyPackage, 0, len(rows))
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		item := row.item
		id := string(item.ID)
		key := row.proxyType + ":" + id
		if id == "" || seen[key] {
			continue
		}
		seen[key] = true
		packageType := strings.TrimSpace(item.Type)
		if packageType == "" {
			packageType = row.proxyType
		}
		out = append(out, StaticProxyPackage{
			ID:           id,
			Name:         strings.TrimSpace(item.Name),
			Type:         packageType,
			DurationDays: item.Day,
		})
	}
	return out, nil
}

func (a *IPDeepAdapter) ListStaticProducts(ctx context.Context, proxyType string) ([]StaticProxyProduct, error) {
	type productRow struct {
		ID          flexString        `json:"Id"`
		AreaCode    string            `json:"AreaCode"`
		AreaName    string            `json:"AreaName"`
		CountryCode string            `json:"CountryCode"`
		CountryName string            `json:"CountryName"`
		CityCode    string            `json:"CityCode"`
		CityName    string            `json:"CityName"`
		Price       flexDecimalString `json:"Price"`
		Name        string            `json:"Name"`
		ProxyType   string            `json:"ProxyType"`
		Protocol    string            `json:"Protocol"`
	}
	rows, err := listIPDeepCatalog[productRow](ctx, a, "/openApi/V2/StaticProxy/products", proxyType)
	if err != nil {
		return nil, err
	}
	out := make([]StaticProxyProduct, 0, len(rows))
	for _, row := range rows {
		item := row.item
		pt := strings.TrimSpace(item.ProxyType)
		if pt == "" {
			pt = row.proxyType
		}
		out = append(out, StaticProxyProduct{
			ID:          string(item.ID),
			ProxyType:   pt,
			AreaCode:    strings.TrimSpace(item.AreaCode),
			AreaName:    strings.TrimSpace(item.AreaName),
			CountryCode: strings.TrimSpace(item.CountryCode),
			CountryName: strings.TrimSpace(item.CountryName),
			CityCode:    strings.TrimSpace(item.CityCode),
			CityName:    strings.TrimSpace(item.CityName),
			Name:        strings.TrimSpace(item.Name),
			Protocol:    strings.TrimSpace(item.Protocol),
			Price:       string(item.Price),
			Currency:    "USD",
		})
	}
	return out, nil
}

func (a *IPDeepAdapter) ListStaticAreas(ctx context.Context, proxyType string) ([]StaticProxyAreaNode, error) {
	rows, err := listIPDeepCatalog[ipdeepAreaNode](ctx, a, "/openApi/V2/StaticProxy/area", proxyType)
	if err != nil {
		return nil, err
	}
	var roots []ipdeepAreaNode
	for _, row := range rows {
		roots = mergeIPDeepAreas(roots, []ipdeepAreaNode{row.item})
	}
	return convertIPDeepAreas(roots), nil
}

func (a *IPDeepAdapter) ListStaticOffers(ctx context.Context) ([]StaticProxyOffer, error) {
	products, err := a.ListStaticProducts(ctx, "")
	if err != nil {
		return nil, err
	}
	packages, err := a.ListStaticPackages(ctx, "")
	if err != nil {
		return nil, err
	}
	packagesByType := make(map[string][]StaticProxyPackage, 2)
	for _, pkg := range packages {
		if pkg.DurationDays <= 0 {
			continue
		}
		key, ok := normalizeIPDeepRegularProxyType(pkg.Type)
		if !ok {
			continue
		}
		packagesByType[key] = append(packagesByType[key], pkg)
	}
	total := 0
	for _, product := range products {
		if product.AreaCode == "" || product.CountryCode == "" || product.CityCode == "" {
			continue
		}
		key, ok := normalizeIPDeepRegularProxyType(product.ProxyType)
		if !ok {
			continue
		}
		total += len(packagesByType[key])
	}
	offers := make([]StaticProxyOffer, 0, total)
	for _, product := range products {
		if product.AreaCode == "" || product.CountryCode == "" || product.CityCode == "" {
			continue
		}
		key, ok := normalizeIPDeepRegularProxyType(product.ProxyType)
		if !ok {
			continue
		}
		for _, pkg := range packagesByType[key] {
			offers = append(offers, StaticProxyOffer{Product: product, Package: pkg, Mbps: 10, QuoteBasis: "catalog"})
		}
	}
	return offers, nil
}

func normalizeIPDeepRegularProxyType(proxyType string) (string, bool) {
	switch {
	case strings.EqualFold(proxyType, ipdeepStaticResidential):
		return ipdeepStaticResidentialLower, true
	case strings.EqualFold(proxyType, ipdeepStaticDataCenter):
		return ipdeepStaticDataCenterLower, true
	default:
		return "", false
	}
}

type ipdeepCatalogRow[Item any] struct {
	item      Item
	proxyType string
}

func listIPDeepCatalog[Item any](ctx context.Context, adapter *IPDeepAdapter, path, filter string) ([]ipdeepCatalogRow[Item], error) {
	var proxyTypes []string
	switch strings.ToLower(strings.TrimSpace(filter)) {
	case "":
		proxyTypes = []string{ipdeepStaticResidential, ipdeepStaticDataCenter}
	case "isp", strings.ToLower(ipdeepStaticResidential):
		proxyTypes = []string{ipdeepStaticResidential}
	case "dc", strings.ToLower(ipdeepStaticDataCenter):
		proxyTypes = []string{ipdeepStaticDataCenter}
	default:
		return nil, fmt.Errorf("unsupported ipdeep catalog proxy type: %q", filter)
	}
	var rows []ipdeepCatalogRow[Item]
	for _, proxyType := range proxyTypes {
		var items []Item
		if err := adapter.call(ctx, path, map[string]string{"ProxyType": proxyType}, &items); err != nil {
			return nil, fmt.Errorf("ipdeep catalog %s (%s): %w", path, proxyType, err)
		}
		for _, item := range items {
			rows = append(rows, ipdeepCatalogRow[Item]{item: item, proxyType: proxyType})
		}
	}
	return rows, nil
}

func (a *IPDeepAdapter) RenewStaticIPs(ctx context.Context, req RenewStaticIPReq) (*CreateUpstreamOrderResp, error) {
	reqOrderNo := strings.TrimSpace(req.DownstreamOrderNo)
	if reqOrderNo == "" {
		return invalidIPDeepOrder("ipdeep renewal requires req_order_no"), nil
	}
	if len(req.ExternalInstanceIDs) == 0 || strings.TrimSpace(req.ProviderPlanID) == "" {
		return invalidIPDeepOrder("ipdeep renew requires external_instance_ids and provider_plan_id"), nil
	}
	instanceIDs := make([]int64, 0, len(req.ExternalInstanceIDs))
	for _, rawID := range req.ExternalInstanceIDs {
		parsed, err := strconv.ParseInt(strings.TrimSpace(rawID), 10, 64)
		if err != nil || parsed <= 0 {
			return invalidIPDeepOrder(fmt.Sprintf("invalid ipdeep instance id: %q", rawID)), nil
		}
		instanceIDs = append(instanceIDs, parsed)
	}
	planID, err := strconv.ParseInt(strings.TrimSpace(req.ProviderPlanID), 10, 64)
	if err != nil || planID <= 0 {
		return invalidIPDeepOrder(fmt.Sprintf("invalid ipdeep static setmeal id: %q", req.ProviderPlanID)), nil
	}

	payload := map[string]any{
		"ReqOrderNo":      reqOrderNo,
		"InstanceIdList":  instanceIDs,
		"StaticSetmealId": planID,
	}
	var data struct {
		OrderNo    flexString `json:"OrderNo"`
		ReqOrderNo flexString `json:"ReqOrderNo"`
		Status     int        `json:"Status"`
	}
	if err := a.call(ctx, "/openApi/V2/PayOrder/MoneyRenewStaticIp", payload, &data); err != nil {
		var bizErr *ipdeepBizError
		if errors.As(err, &bizErr) {
			return &CreateUpstreamOrderResp{
				OK:           false,
				ErrorCode:    normalizeIPDeepBizError(bizErr.Code, bizErr.Message),
				ErrorMessage: bizErr.Message,
			}, nil
		}
		return nil, err
	}
	orderNo := string(data.OrderNo)
	if orderNo == "" {
		return nil, errors.New("ipdeep MoneyRenewStaticIp succeeded without OrderNo")
	}
	status := "processing"
	if data.Status == 1 {
		status = "completed"
	}
	return &CreateUpstreamOrderResp{
		OK:       true,
		OrderNo:  orderNo,
		Status:   status,
		Currency: "USD",
	}, nil
}

func (a *IPDeepAdapter) GetStaticIP(ctx context.Context, externalInstanceID string) (*StaticIPItem, error) {
	parsed, err := strconv.ParseInt(strings.TrimSpace(externalInstanceID), 10, 64)
	if err != nil || parsed <= 0 {
		return nil, fmt.Errorf("invalid ipdeep instance id: %q", externalInstanceID)
	}
	var raw ipdeepIPInfo
	if err := a.call(ctx, "/openApi/V2/PayOrder/GetStaticIpInfo", map[string]int64{"InstanceId": parsed}, &raw); err != nil {
		return nil, err
	}
	if string(raw.InstanceID) != strconv.FormatInt(parsed, 10) {
		return nil, errors.New("ipdeep GetStaticIpInfo returned a missing or mismatched instance id")
	}
	item := convertIPDeepIPInfo(raw)
	return &item, nil
}

func (a *IPDeepAdapter) RegenerateStaticCredentials(ctx context.Context, externalInstanceID string) (*StaticProxyCredentials, error) {
	parsed, err := strconv.ParseInt(strings.TrimSpace(externalInstanceID), 10, 64)
	if err != nil || parsed <= 0 {
		return nil, fmt.Errorf("invalid ipdeep instance id: %q", externalInstanceID)
	}
	var data struct {
		InstanceID flexString `json:"InstanceId"`
		Password   string     `json:"Password"`
	}
	if err := a.call(ctx, "/openApi/V2/StaticProxy/updateStaticPassword", map[string]int64{"InstanceId": parsed}, &data); err != nil {
		return nil, err
	}
	if instanceID := string(data.InstanceID); instanceID != "" && instanceID != strconv.FormatInt(parsed, 10) {
		return nil, errors.New("ipdeep updateStaticPassword returned a mismatched instance id")
	}
	if password := strings.TrimSpace(data.Password); password != "" {
		return &StaticProxyCredentials{Password: password}, nil
	}
	item, err := a.GetStaticIP(ctx, externalInstanceID)
	if err != nil {
		return nil, fmt.Errorf("ipdeep password change accepted but reading the password failed: %w", err)
	}
	if item.Password == "" {
		return nil, errors.New("ipdeep password change accepted but no password was returned")
	}
	return &StaticProxyCredentials{Password: item.Password}, nil
}

func (a *IPDeepAdapter) ChangeBandwidth(ctx context.Context, req ChangeBandwidthReq) (*CreateUpstreamOrderResp, error) {
	reqOrderNo := strings.TrimSpace(req.DownstreamOrderNo)
	if reqOrderNo == "" {
		return invalidIPDeepOrder("ipdeep bandwidth change requires req_order_no"), nil
	}
	if len(req.Items) == 0 {
		return invalidIPDeepOrder("ipdeep change bandwidth requires items"), nil
	}
	rows := make([]map[string]any, 0, len(req.Items))
	for _, item := range req.Items {
		parsed, err := strconv.ParseInt(strings.TrimSpace(item.ExternalInstanceID), 10, 64)
		if err != nil || parsed <= 0 || item.Mbps <= 0 {
			return invalidIPDeepOrder("invalid ipdeep bandwidth change item"), nil
		}
		rows = append(rows, map[string]any{
			"InstanceId": parsed,
			"Mbps":       item.Mbps,
		})
	}
	payload := map[string]any{
		"ReqOrderNo":               reqOrderNo,
		"ChangeBandWidthPriceList": rows,
	}
	var data struct {
		OrderNo    flexString `json:"OrderNo"`
		ReqOrderNo flexString `json:"ReqOrderNo"`
		Status     int        `json:"Status"`
	}
	if err := a.call(ctx, "/openApi/V2/PayOrder/MoneyChangeBandWidth", payload, &data); err != nil {
		var bizErr *ipdeepBizError
		if errors.As(err, &bizErr) {
			return &CreateUpstreamOrderResp{
				OK:           false,
				ErrorCode:    normalizeIPDeepBizError(bizErr.Code, bizErr.Message),
				ErrorMessage: bizErr.Message,
			}, nil
		}
		return nil, err
	}
	orderNo := string(data.OrderNo)
	if orderNo == "" {
		return nil, errors.New("ipdeep MoneyChangeBandWidth succeeded without OrderNo")
	}
	status := "processing"
	if data.Status == 1 {
		status = "completed"
	}
	return &CreateUpstreamOrderResp{
		OK:       true,
		OrderNo:  orderNo,
		Status:   status,
		Currency: "USD",
	}, nil
}

func invalidIPDeepOrder(message string) *CreateUpstreamOrderResp {
	return &CreateUpstreamOrderResp{OK: false, ErrorCode: "invalid_request", ErrorMessage: message}
}

type ipdeepRequestEnvelope struct {
	Key       string  `json:"key"`
	Timestamp int64   `json:"timestamp"`
	Nonce     string  `json:"nonce"`
	Data      *string `json:"data"`
	Language  string  `json:"language"`
	Sign      string  `json:"sign"`
}

type ipdeepResponseEnvelope struct {
	Success bool            `json:"Success"`
	ErrCode flexString      `json:"ErrCode"`
	ErrMsg  string          `json:"ErrMsg"`
	ResData json.RawMessage `json:"ResData"`
}

type ipdeepBizError struct {
	Code    string
	Message string
}

func (e *ipdeepBizError) Error() string {
	return fmt.Sprintf("ipdeep error %s: %s", e.Code, e.Message)
}

func (a *IPDeepAdapter) call(ctx context.Context, apiPath string, bizData any, out any) error {
	var encryptedData *string
	if bizData != nil {
		bizJSON, err := json.Marshal(bizData)
		if err != nil {
			return fmt.Errorf("ipdeep marshal request: %w", err)
		}
		cipherText, err := ipdeepEncryptJSON(string(bizJSON), a.apiKey, a.apiSecret)
		if err != nil {
			return err
		}
		encryptedData = &cipherText
	}

	pacer := pacerFor(a.baseURL + "|" + a.apiKey)
	fullURL := a.baseURL + apiPath

	for attempt := 1; ; attempt++ {
		if err := pacer.wait(ctx); err != nil {
			return err
		}

		nonce, err := ipdeepRandomNonce()
		if err != nil {
			return err
		}
		timestamp := time.Now().UnixMilli()
		dataForSign := ""
		if encryptedData != nil {
			dataForSign = *encryptedData
		}
		envelope := ipdeepRequestEnvelope{
			Key:       a.apiKey,
			Timestamp: timestamp,
			Nonce:     nonce,
			Data:      encryptedData,
			Language:  a.language,
		}
		envelope.Sign = ipdeepSign(map[string]string{
			"key":       envelope.Key,
			"timestamp": strconv.FormatInt(envelope.Timestamp, 10),
			"nonce":     envelope.Nonce,
			"data":      dataForSign,
			"language":  envelope.Language,
		}, a.apiKey)

		reqBody, err := json.Marshal(envelope)
		if err != nil {
			return fmt.Errorf("ipdeep marshal envelope: %w", err)
		}

		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, fullURL, bytes.NewReader(reqBody))
		if err != nil {
			return fmt.Errorf("ipdeep build http request: %w", err)
		}
		httpReq.Header.Set("Content-Type", "application/json")

		resp, err := a.client.Do(httpReq)
		if err != nil {
			return fmt.Errorf("ipdeep send request: %w", err)
		}
		respBody, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return fmt.Errorf("ipdeep read response: %w", readErr)
		}

		if resp.StatusCode == http.StatusTooManyRequests && attempt < maxRequestAttempts {
			wait := upstreamRetryWait(resp, attempt)
			if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= wait {
				return newUpstreamHTTPError(resp.StatusCode, respBody)
			}
			if waitErr := sleepCtx(ctx, wait); waitErr != nil {
				return newUpstreamHTTPError(resp.StatusCode, respBody)
			}
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			logger.Warnw("ipdeep_http_error",
				"path", apiPath, "status", resp.StatusCode, "attempt", attempt, "body", string(respBody))
			return newUpstreamHTTPError(resp.StatusCode, respBody)
		}

		var env ipdeepResponseEnvelope
		if err := json.Unmarshal(respBody, &env); err != nil {
			return fmt.Errorf("ipdeep unmarshal envelope: %w", err)
		}
		if !env.Success {
			code := strings.TrimSpace(string(env.ErrCode))
			// 10007 表示限流拒收，上游未处理该请求，换新 nonce 退避重试安全。
			if code == "10007" && attempt < maxRequestAttempts {
				wait := time.Duration(attempt) * time.Second
				if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > wait {
					if sleepErr := sleepCtx(ctx, wait); sleepErr == nil {
						continue
					}
				}
			}
			return &ipdeepBizError{Code: code, Message: strings.TrimSpace(env.ErrMsg)}
		}

		if out == nil || len(env.ResData) == 0 || string(bytes.TrimSpace(env.ResData)) == "null" {
			return nil
		}

		// 若 ResData 为加密 Base64 字符串则按约定 AES-CBC 解密，否则直接按明文 JSON 解析。
		var encryptedStr string
		if err := json.Unmarshal(env.ResData, &encryptedStr); err == nil {
			encryptedStr = strings.TrimSpace(encryptedStr)
			if encryptedStr == "" {
				return nil
			}
			decrypted, decErr := ipdeepDecryptJSON(encryptedStr, a.apiKey, a.apiSecret)
			if decErr != nil {
				return fmt.Errorf("ipdeep decrypt ResData: %w", decErr)
			}
			if err := json.Unmarshal([]byte(decrypted), out); err != nil {
				return fmt.Errorf("ipdeep unmarshal decrypted ResData: %w", err)
			}
			return nil
		}

		if err := json.Unmarshal(env.ResData, out); err != nil {
			return fmt.Errorf("ipdeep unmarshal plain ResData: %w", err)
		}
		return nil
	}
}

var ipdeepErrorCodeMap = map[string]string{
	"20001":                "insufficient_balance",
	"40007":                "invalid_request",
	"10001":                "invalid_request",
	"401":                  "unauthorized",
	"10006":                "unauthorized",
	"10008":                "unauthorized",
	"1":                    "duplicate_order",
	"2":                    "duplicate_order",
	"60001":                "not_found",
	"10007":                "rate_limited",
	"10004":                "timestamp_expired",
	"10005":                "nonce_conflict",
	"product_out_of_stock": "product_out_of_stock",
	"out_of_stock":         "product_out_of_stock",
	"stock_insufficient":   "product_out_of_stock",
	"insufficient_stock":   "product_out_of_stock",
}

var ipdeepOutOfStockIndicators = []string{
	"out of stock",
	"insufficient stock",
	"no stock",
	"sold out",
	"stock shortage",
	"inventory insufficient",
	"no available ip",
	"insufficient ip",
	"库存不足",
	"缺货",
	"无库存",
	"售罄",
	"余量不足",
	"暂无可用ip",
}

func normalizeIPDeepErrorCode(code string) string {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return "upstream_error"
	}
	if mapped, ok := ipdeepErrorCodeMap[strings.ToLower(trimmed)]; ok {
		return mapped
	}
	return "ipdeep_" + trimmed
}

func isIPDeepOutOfStockMessage(message string) bool {
	lower := strings.ToLower(strings.TrimSpace(message))
	if lower == "" {
		return false
	}
	for _, indicator := range ipdeepOutOfStockIndicators {
		if strings.Contains(lower, indicator) {
			return true
		}
	}
	return false
}

func normalizeIPDeepBizError(code, message string) string {
	trimmed := strings.TrimSpace(code)
	if mapped, ok := ipdeepErrorCodeMap[strings.ToLower(trimmed)]; ok {
		return mapped
	}
	if isIPDeepOutOfStockMessage(message) {
		return "product_out_of_stock"
	}
	return normalizeIPDeepErrorCode(trimmed)
}

type ipdeepBuyStaticIPReq struct {
	ReqOrderNo     string `json:"ReqOrderNo"`
	IsSpecialOffer string `json:"IsSpecialOffer"`
	AreaCode       string `json:"AreaCode"`
	CountryCode    string `json:"CountryCode"`
	CityCode       string `json:"CityCode"`
	SetmealId      string `json:"SetmealId"`
	IsAutoRenew    int    `json:"IsAutoRenew"`
	NativeType     int    `json:"NativeType"`
	Mbps           int    `json:"Mbps"`
	Num            int    `json:"Num"`
}

type ipdeepAreaNode struct {
	Name     string           `json:"Name"`
	Code     string           `json:"Code"`
	Level    int              `json:"Level"`
	SortCode int              `json:"SortCode"`
	Children []ipdeepAreaNode `json:"Children"`
}

func convertIPDeepAreas(nodes []ipdeepAreaNode) []StaticProxyAreaNode {
	if len(nodes) == 0 {
		return nil
	}
	out := make([]StaticProxyAreaNode, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, StaticProxyAreaNode{
			Code:     strings.TrimSpace(n.Code),
			Name:     strings.TrimSpace(n.Name),
			Level:    n.Level,
			SortCode: n.SortCode,
			Children: convertIPDeepAreas(n.Children),
		})
	}
	return out
}

func mergeIPDeepAreas(target, incoming []ipdeepAreaNode) []ipdeepAreaNode {
	for _, node := range incoming {
		index := slices.IndexFunc(target, func(existing ipdeepAreaNode) bool {
			return existing.Level == node.Level && strings.TrimSpace(existing.Code) == strings.TrimSpace(node.Code)
		})
		if index < 0 {
			target = append(target, node)
			continue
		}
		target[index].Children = mergeIPDeepAreas(target[index].Children, node.Children)
	}
	return target
}

type ipdeepIPInfo struct {
	InstanceID     flexString `json:"InstanceId"`
	AreaCode       string     `json:"AreaCode"`
	AreaName       string     `json:"AreaName"`
	CountryCode    string     `json:"CountryCode"`
	CountryName    string     `json:"CountryName"`
	CityCode       string     `json:"CityCode"`
	CityName       string     `json:"CityName"`
	CreateTime     flexTime   `json:"CreateTime"`
	ExpireTime     flexTime   `json:"ExpireTime"`
	Host           string     `json:"Host"`
	IP             string     `json:"Ip"`
	Port           flexString `json:"Port"`
	UserName       string     `json:"UserName"`
	Password       string     `json:"Password"`
	Protocol       string     `json:"Protocol"`
	Status         int        `json:"Status"`
	ProxyType      string     `json:"ProxyType"`
	IsSpecialOffer int        `json:"IsSpecialOffer"`
	NativeType     int        `json:"NativeType"`
	Mbps           int        `json:"Mbps"`
}

type ipdeepOrderInfoResp struct {
	OrderNo      flexString        `json:"OrderNo"`
	CreateTime   flexTime          `json:"CreateTime"`
	OrderPrice   flexDecimalString `json:"OrderPrice"`
	PackageName  string            `json:"PackageName"`
	ProxyType    string            `json:"ProxyType"`
	Duration     int               `json:"Duration"`
	SuccessCount int               `json:"SuccessCount"`
	OrderStatus  int               `json:"OrderStatus"`
	IpInfos      []ipdeepIPInfo    `json:"IpInfos"`
}

func convertIPDeepIPInfo(raw ipdeepIPInfo) StaticIPItem {
	return StaticIPItem{
		ExternalInstanceID: string(raw.InstanceID),
		ProxyType:          strings.TrimSpace(raw.ProxyType),
		AreaCode:           strings.TrimSpace(raw.AreaCode),
		AreaName:           strings.TrimSpace(raw.AreaName),
		CountryCode:        strings.TrimSpace(raw.CountryCode),
		CountryName:        strings.TrimSpace(raw.CountryName),
		CityCode:           strings.TrimSpace(raw.CityCode),
		CityName:           strings.TrimSpace(raw.CityName),
		Host:               strings.TrimSpace(raw.Host),
		ExitIP:             strings.TrimSpace(raw.IP),
		Port:               string(raw.Port),
		Username:           strings.TrimSpace(raw.UserName),
		Password:           strings.TrimSpace(raw.Password),
		Protocol:           strings.TrimSpace(raw.Protocol),
		Status:             normalizeIPDeepIPStatus(raw.Status),
		NativeType:         raw.NativeType,
		Mbps:               raw.Mbps,
		IsSpecialOffer:     raw.IsSpecialOffer == 1,
		ActivatedAt:        raw.CreateTime.Time,
		ExpireAt:           raw.ExpireTime.Time,
	}
}

func normalizeIPDeepIPStatus(status int) string {
	switch status {
	case 0:
		return "provisioning"
	case 1:
		return "active"
	case 2:
		return "expired"
	case 3:
		return "failed"
	default:
		return "provisioning"
	}
}

func normalizeIPDeepOrderDetail(raw *ipdeepOrderInfoResp) *UpstreamOrderDetail {
	items := make([]StaticIPItem, 0, len(raw.IpInfos))
	activeItems := make([]StaticIPItem, 0, len(raw.IpInfos))
	provisioningCount := 0
	failedCount := 0

	for _, info := range raw.IpInfos {
		converted := convertIPDeepIPInfo(info)
		items = append(items, converted)
		switch converted.Status {
		case "provisioning":
			provisioningCount++
		case "failed":
			failedCount++
		default:
			activeItems = append(activeItems, converted)
		}
	}

	successCount := raw.SuccessCount
	if successCount == 0 && len(activeItems) > 0 {
		successCount = len(activeItems)
	}

	var status string
	var fulfillment *UpstreamFulfillment
	switch {
	case raw.OrderStatus == 0 || provisioningCount > 0:
		status = "processing"
	case successCount == 0 && len(activeItems) == 0:
		status = "provision_failed"
	case failedCount > 0 || (len(items) > 0 && successCount < len(items)):
		status = "partial_failed"
		if len(activeItems) > 0 {
			now := time.Now()
			fulfillment = FormatStaticIPFulfillment(activeItems, &now)
		}
	default:
		status = "delivered"
		now := time.Now()
		fulfillment = FormatStaticIPFulfillment(activeItems, &now)
	}

	return &UpstreamOrderDetail{
		OrderNo:       string(raw.OrderNo),
		Status:        status,
		Amount:        string(raw.OrderPrice),
		Currency:      "USD",
		ExpectedCount: len(items),
		SuccessCount:  successCount,
		FailedCount:   failedCount,
		Fulfillment:   fulfillment,
		StaticIPs:     items,
	}
}

// flexString 兼容上游把数字 ID 或端口以 string 或 number 返回的情况。
type flexString string

func (f *flexString) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		*f = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		*f = flexString(strings.TrimSpace(s))
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(trimmed, &n); err == nil {
		*f = flexString(strings.TrimSpace(n.String()))
		return nil
	}
	return fmt.Errorf("cannot unmarshal %s into flexString", string(trimmed))
}

// flexDecimalString 兼容金额返回为数字或字符串的情况。
type flexDecimalString string

func (f *flexDecimalString) UnmarshalJSON(data []byte) error {
	var fs flexString
	if err := fs.UnmarshalJSON(data); err != nil {
		return err
	}
	*f = flexDecimalString(fs)
	return nil
}

// flexTime 兼容毫秒时间戳、秒时间戳与常见日期字符串。
type flexTime struct {
	Time *time.Time
}

func (f *flexTime) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || string(trimmed) == "null" || string(trimmed) == `""` || string(trimmed) == "0" {
		f.Time = nil
		return nil
	}
	var unixVal int64
	if err := json.Unmarshal(trimmed, &unixVal); err == nil {
		f.Time = parseUnixFlexible(unixVal)
		return nil
	}
	var strVal string
	if err := json.Unmarshal(trimmed, &strVal); err != nil {
		return nil
	}
	strVal = strings.TrimSpace(strVal)
	if strVal == "" || strVal == "0" {
		f.Time = nil
		return nil
	}
	if n, err := strconv.ParseInt(strVal, 10, 64); err == nil {
		f.Time = parseUnixFlexible(n)
		return nil
	}
	for _, layout := range []string{
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
		"2006/01/02 15:04:05",
		"2006-01-02",
	} {
		if parsed, err := time.ParseInLocation(layout, strVal, time.UTC); err == nil {
			t := parsed.UTC()
			f.Time = &t
			return nil
		}
	}
	return nil
}

func parseUnixFlexible(v int64) *time.Time {
	if v <= 0 {
		return nil
	}
	var t time.Time
	if v >= 1_000_000_000_000 {
		t = time.UnixMilli(v).UTC()
	} else {
		t = time.Unix(v, 0).UTC()
	}
	return &t
}

func specString(spec jsonmap.JSON, keys ...string) string {
	for _, k := range keys {
		raw, ok := spec[k]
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
		case uint:
			return strconv.FormatUint(uint64(v), 10)
		case json.Number:
			return strings.TrimSpace(v.String())
		}
	}
	return ""
}

func specInt(spec jsonmap.JSON, keys ...string) int {
	for _, k := range keys {
		raw, ok := spec[k]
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
		case json.Number:
			if parsed, err := v.Int64(); err == nil {
				return int(parsed)
			}
		}
	}
	return 0
}

func specBool(spec jsonmap.JSON, keys ...string) bool {
	for _, k := range keys {
		raw, ok := spec[k]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case bool:
			return v
		case int:
			return v != 0
		case float64:
			return v != 0
		case string:
			s := strings.ToLower(strings.TrimSpace(v))
			return s == "1" || s == "true"
		}
	}
	return false
}
