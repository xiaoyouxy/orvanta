package upstream

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dujiao-next/internal/constants"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

type mockProviderMode string

const (
	mockModeNormal          mockProviderMode = "normal"
	mockModeOutOfStock      mockProviderMode = "out_of_stock"
	mockModeTimeout         mockProviderMode = "timeout"
	mockModePartialDelivery mockProviderMode = "partial_delivery"
	mockModeRenewClosed     mockProviderMode = "renew_closed"
)

var errMockBandwidthUnsupported = errors.New("heterogeneous mock provider does not support bandwidth change")

type heterogeneousStaticProxyMock struct {
	mu               sync.Mutex
	mode             mockProviderMode
	orderSeq         int
	instanceSeq      int
	passwordSeq      int
	ordersByOrderNo  map[string]*UpstreamOrderDetail
	ordersByReqNo    map[string]*UpstreamOrderDetail
	instancesByExtID map[string]*StaticIPItem
	packages         []StaticProxyPackage
	products         []StaticProxyProduct
}

var (
	_ Adapter                  = (*heterogeneousStaticProxyMock)(nil)
	_ StaticProxyProvider      = (*heterogeneousStaticProxyMock)(nil)
	_ StaticProxyImportCatalog = (*heterogeneousStaticProxyMock)(nil)
)

func newHeterogeneousStaticProxyMock(mode mockProviderMode) *heterogeneousStaticProxyMock {
	if mode == "" {
		mode = mockModeNormal
	}
	return &heterogeneousStaticProxyMock{
		mode:             mode,
		ordersByOrderNo:  make(map[string]*UpstreamOrderDetail),
		ordersByReqNo:    make(map[string]*UpstreamOrderDetail),
		instancesByExtID: make(map[string]*StaticIPItem),
		packages: []StaticProxyPackage{
			{ID: "plan-res-30", Name: "Residential 30d", Type: ipdeepStaticResidential, DurationDays: 30},
			{ID: "plan-res-90", Name: "Residential 90d", Type: ipdeepStaticResidential, DurationDays: 90},
			{ID: "plan-dc-30", Name: "Datacenter 30d", Type: ipdeepStaticDataCenter, DurationDays: 30},
		},
		products: []StaticProxyProduct{
			{
				ID:          "hetero-us-lax-res",
				ProxyType:   ipdeepStaticResidential,
				CountryCode: "US",
				CountryName: "United States",
				CityCode:    "LAX",
				CityName:    "Los Angeles",
				Name:        "US Los Angeles Residential",
				Protocol:    "socks5",
				Price:       "4.50",
				Currency:    "USD",
			},
			{
				ID:          "hetero-de-fra-dc",
				ProxyType:   ipdeepStaticDataCenter,
				CountryCode: "DE",
				CountryName: "Germany",
				CityCode:    "FRA",
				CityName:    "Frankfurt",
				Name:        "DE Frankfurt Datacenter",
				Protocol:    "http",
				Price:       "1.80",
				Currency:    "USD",
			},
		},
	}
}

func (m *heterogeneousStaticProxyMock) SetMode(mode mockProviderMode) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.mode = mode
}

func (m *heterogeneousStaticProxyMock) Capabilities() ProviderCapabilities {
	return ProviderCapabilities{
		SupportsCatalogSync:     false,
		SupportsRenew:           true,
		SupportsChangePassword:  true,
		SupportsChangeBandwidth: false,
		SupportsReplaceIP:       false,
		SupportsPerIPWhitelist:  true,
		SupportsCancelOrder:     false,
		SupportsWebhook:         false,
		IdempotentOnReqOrderNo:  true,
		SupportsLiveQuote:       true,
		SupportsLiveStock:       true,
		SupportsExpiredRenew:    false,
		RenewCutoffMinutes:      0,
		RenewScope:              "order",
		SupportsCustomPassword:  true,
	}
}

func (m *heterogeneousStaticProxyMock) Ping(_ context.Context) (*PingResult, error) {
	return &PingResult{
		SiteName:        "HeterogeneousMock",
		ProtocolVersion: "v1",
		Balance:         "500.00",
		Currency:        "USD",
	}, nil
}

func (m *heterogeneousStaticProxyMock) ListCategories(_ context.Context) (*CategoryListResult, error) {
	return &CategoryListResult{Supported: false, Categories: []UpstreamCategory{}}, nil
}

func (m *heterogeneousStaticProxyMock) ListProducts(_ context.Context, _ ListProductsOpts) (*ProductListResult, error) {
	return nil, ErrUpstreamCatalogSyncUnsupported
}

func (m *heterogeneousStaticProxyMock) GetProduct(_ context.Context, _ uint) (*UpstreamProduct, error) {
	return nil, ErrUpstreamCatalogSyncUnsupported
}

func (m *heterogeneousStaticProxyMock) DownloadImage(_ context.Context, _ string) (string, error) {
	return "", ErrUpstreamCatalogSyncUnsupported
}

func (m *heterogeneousStaticProxyMock) CancelOrder(_ context.Context, _ UpstreamOrderRef) error {
	return fmt.Errorf("%w: heterogeneous mock provider does not support canceling orders", ErrUpstreamCancelNotAllowed)
}

func (m *heterogeneousStaticProxyMock) ListStaticPackages(_ context.Context, proxyType string) ([]StaticProxyPackage, error) {
	filter := normalizeMockProxyFilter(proxyType)
	out := make([]StaticProxyPackage, 0, len(m.packages))
	for _, pkg := range m.packages {
		if filter != "" && !strings.EqualFold(pkg.Type, filter) {
			continue
		}
		out = append(out, pkg)
	}
	return out, nil
}

func (m *heterogeneousStaticProxyMock) ListStaticProducts(_ context.Context, proxyType string) ([]StaticProxyProduct, error) {
	filter := normalizeMockProxyFilter(proxyType)
	out := make([]StaticProxyProduct, 0, len(m.products))
	for _, prod := range m.products {
		if filter != "" && !strings.EqualFold(prod.ProxyType, filter) {
			continue
		}
		out = append(out, prod)
	}
	return out, nil
}

func (m *heterogeneousStaticProxyMock) ListStaticAreas(_ context.Context, proxyType string) ([]StaticProxyAreaNode, error) {
	products, err := m.ListStaticProducts(context.Background(), proxyType)
	if err != nil {
		return nil, err
	}
	countries := make([]StaticProxyAreaNode, 0, len(products))
	for _, prod := range products {
		countries = append(countries, StaticProxyAreaNode{
			Code:  prod.CountryCode,
			Name:  prod.CountryName,
			Level: 2,
			Children: []StaticProxyAreaNode{
				{Code: prod.CityCode, Name: prod.CityName, Level: 3},
			},
		})
	}
	return countries, nil
}

func (m *heterogeneousStaticProxyMock) ListStaticOffers(_ context.Context) ([]StaticProxyOffer, error) {
	packagesByType := make(map[string][]StaticProxyPackage, 2)
	for _, pkg := range m.packages {
		if pkg.DurationDays <= 0 {
			continue
		}
		key := strings.ToLower(pkg.Type)
		packagesByType[key] = append(packagesByType[key], pkg)
	}
	offers := make([]StaticProxyOffer, 0, len(m.products)*2)
	for _, prod := range m.products {
		for _, pkg := range packagesByType[strings.ToLower(prod.ProxyType)] {
			offers = append(offers, StaticProxyOffer{
				Product:    prod,
				Package:    pkg,
				Mbps:       0,
				QuoteBasis: "live",
			})
		}
	}
	return offers, nil
}

func (m *heterogeneousStaticProxyMock) CreateOrder(_ context.Context, req CreateUpstreamOrderReq) (*CreateUpstreamOrderResp, error) {
	reqOrderNo := strings.TrimSpace(req.DownstreamOrderNo)
	if reqOrderNo == "" {
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    "invalid_request",
			ErrorMessage: "downstream_order_no is required",
		}, nil
	}
	countryCode := specString(req.UpstreamSpec, "country_code", "CountryCode")
	cityCode := specString(req.UpstreamSpec, "city_code", "CityCode")
	planID := specString(req.UpstreamSpec, "plan_id", "setmeal_id", "provider_plan_id")
	if countryCode == "" || cityCode == "" || planID == "" {
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    "invalid_request",
			ErrorMessage: "country_code, city_code, and plan_id are required",
		}, nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if existing, ok := m.ordersByReqNo[reqOrderNo]; ok {
		return &CreateUpstreamOrderResp{
			OK:       true,
			OrderNo:  existing.OrderNo,
			Status:   existing.Status,
			Amount:   existing.Amount,
			Currency: existing.Currency,
		}, nil
	}

	switch m.mode {
	case mockModeOutOfStock:
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    "product_out_of_stock",
			ErrorMessage: "selected city is out of stock",
		}, nil
	case mockModeTimeout:
		detail := m.buildDeliveredOrderLocked(reqOrderNo, countryCode, cityCode, req)
		m.ordersByOrderNo[detail.OrderNo] = detail
		m.ordersByReqNo[reqOrderNo] = detail
		return nil, context.DeadlineExceeded
	case mockModePartialDelivery:
		detail := m.buildPartialOrderLocked(countryCode, cityCode, req)
		m.ordersByOrderNo[detail.OrderNo] = detail
		m.ordersByReqNo[reqOrderNo] = detail
		return &CreateUpstreamOrderResp{
			OK:       true,
			OrderNo:  detail.OrderNo,
			Status:   "processing",
			Amount:   detail.Amount,
			Currency: detail.Currency,
		}, nil
	default:
		detail := m.buildDeliveredOrderLocked(reqOrderNo, countryCode, cityCode, req)
		m.ordersByOrderNo[detail.OrderNo] = detail
		m.ordersByReqNo[reqOrderNo] = detail
		return &CreateUpstreamOrderResp{
			OK:       true,
			OrderNo:  detail.OrderNo,
			Status:   "completed",
			Amount:   detail.Amount,
			Currency: detail.Currency,
		}, nil
	}
}

func (m *heterogeneousStaticProxyMock) GetOrder(_ context.Context, ref UpstreamOrderRef) (*UpstreamOrderDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var detail *UpstreamOrderDetail
	if orderNo := strings.TrimSpace(ref.OrderNo); orderNo != "" {
		detail = m.ordersByOrderNo[orderNo]
	}
	if detail == nil {
		if reqNo := strings.TrimSpace(ref.DownstreamOrderNo); reqNo != "" {
			detail = m.ordersByReqNo[reqNo]
		}
	}
	if detail == nil {
		return nil, errors.New("heterogeneous mock order not found")
	}
	return cloneOrderDetail(detail), nil
}

func (m *heterogeneousStaticProxyMock) FindOrderByReqNo(_ context.Context, req ReconcileOrderReq) (*UpstreamOrderDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	detail := m.ordersByReqNo[strings.TrimSpace(req.ReqOrderNo)]
	if detail == nil {
		return nil, nil
	}
	return cloneOrderDetail(detail), nil
}

func (m *heterogeneousStaticProxyMock) RenewStaticIPs(_ context.Context, req RenewStaticIPReq) (*CreateUpstreamOrderResp, error) {
	if strings.TrimSpace(req.DownstreamOrderNo) == "" || len(req.ExternalInstanceIDs) == 0 || strings.TrimSpace(req.ProviderPlanID) == "" {
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    "invalid_request",
			ErrorMessage: "downstream_order_no, external_instance_ids, and provider_plan_id are required",
		}, nil
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.mode == mockModeRenewClosed {
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    "renew_window_closed",
			ErrorMessage: "order renewal window is closed",
		}, nil
	}

	days := req.DurationDays
	if days <= 0 {
		days = 30
	}
	for _, extID := range req.ExternalInstanceIDs {
		inst, ok := m.instancesByExtID[strings.TrimSpace(extID)]
		if !ok {
			return &CreateUpstreamOrderResp{
				OK:           false,
				ErrorCode:    "not_found",
				ErrorMessage: fmt.Sprintf("instance %s not found", extID),
			}, nil
		}
		base := time.Now().UTC()
		if inst.ExpireAt != nil {
			base = *inst.ExpireAt
		}
		nextExpire := base.AddDate(0, 0, days)
		inst.ExpireAt = &nextExpire
	}
	m.orderSeq++
	return &CreateUpstreamOrderResp{
		OK:       true,
		OrderNo:  fmt.Sprintf("HETERO-RENEW-%03d", m.orderSeq),
		Status:   "completed",
		Amount:   "4.50",
		Currency: "USD",
	}, nil
}

func (m *heterogeneousStaticProxyMock) GetStaticIP(_ context.Context, externalInstanceID string) (*StaticIPItem, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	inst, ok := m.instancesByExtID[strings.TrimSpace(externalInstanceID)]
	if !ok {
		return nil, fmt.Errorf("instance %s not found", externalInstanceID)
	}
	copied := *inst
	return &copied, nil
}

func (m *heterogeneousStaticProxyMock) RegenerateStaticCredentials(_ context.Context, externalInstanceID string) (*StaticProxyCredentials, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	inst, ok := m.instancesByExtID[strings.TrimSpace(externalInstanceID)]
	if !ok {
		return nil, fmt.Errorf("instance %s not found", externalInstanceID)
	}
	m.passwordSeq++
	inst.Password = fmt.Sprintf("rotated-pass-%d", m.passwordSeq)
	return &StaticProxyCredentials{Username: inst.Username, Password: inst.Password}, nil
}

func (m *heterogeneousStaticProxyMock) ChangeBandwidth(_ context.Context, _ ChangeBandwidthReq) (*CreateUpstreamOrderResp, error) {
	return nil, errMockBandwidthUnsupported
}

func (m *heterogeneousStaticProxyMock) buildDeliveredOrderLocked(_ string, countryCode, cityCode string, req CreateUpstreamOrderReq) *UpstreamOrderDetail {
	m.orderSeq++
	orderNo := fmt.Sprintf("HETERO-ORD-%03d", m.orderSeq)
	qty := req.Quantity
	if qty <= 0 {
		qty = 1
	}
	proxyType := specString(req.UpstreamSpec, "proxy_type", "ProxyType")
	if proxyType == "" {
		proxyType = ipdeepStaticResidential
	}
	customPassword := specString(req.ManualFormData, "password")
	if customPassword == "" {
		customPassword = specString(req.UpstreamSpec, "password")
	}

	now := time.Now().UTC()
	expire := now.AddDate(0, 0, 30)
	items := make([]StaticIPItem, 0, qty)
	for i := 0; i < qty; i++ {
		m.instanceSeq++
		extID := fmt.Sprintf("hetero-inst-%d", m.instanceSeq)
		password := customPassword
		if password == "" {
			password = fmt.Sprintf("init-pass-%d", m.instanceSeq)
		}
		item := StaticIPItem{
			ExternalInstanceID: extID,
			ProxyType:          proxyType,
			AreaCode:           "",
			CountryCode:        countryCode,
			CityCode:           cityCode,
			Host:               fmt.Sprintf("node-%d.hetero.test", m.instanceSeq),
			ExitIP:             fmt.Sprintf("198.51.100.%d", m.instanceSeq),
			Port:               "1080",
			Username:           fmt.Sprintf("user_%d", m.instanceSeq),
			Password:           password,
			Protocol:           "socks5",
			Status:             "active",
			Mbps:               0,
			ActivatedAt:        &now,
			ExpireAt:           &expire,
		}
		itemCopy := item
		m.instancesByExtID[extID] = &itemCopy
		items = append(items, item)
	}

	return &UpstreamOrderDetail{
		OrderNo:       orderNo,
		Status:        "delivered",
		Amount:        "4.50",
		Currency:      "USD",
		ExpectedCount: qty,
		SuccessCount:  qty,
		FailedCount:   0,
		Fulfillment:   FormatStaticIPFulfillment(items, &now),
		StaticIPs:     items,
	}
}

func (m *heterogeneousStaticProxyMock) buildPartialOrderLocked(countryCode, cityCode string, req CreateUpstreamOrderReq) *UpstreamOrderDetail {
	m.orderSeq++
	orderNo := fmt.Sprintf("HETERO-ORD-%03d", m.orderSeq)
	proxyType := specString(req.UpstreamSpec, "proxy_type", "ProxyType")
	if proxyType == "" {
		proxyType = ipdeepStaticResidential
	}
	now := time.Now().UTC()
	expire := now.AddDate(0, 0, 30)

	m.instanceSeq++
	activeID := fmt.Sprintf("hetero-inst-%d", m.instanceSeq)
	activeItem := StaticIPItem{
		ExternalInstanceID: activeID,
		ProxyType:          proxyType,
		AreaCode:           "",
		CountryCode:        countryCode,
		CityCode:           cityCode,
		Host:               fmt.Sprintf("node-%d.hetero.test", m.instanceSeq),
		ExitIP:             fmt.Sprintf("198.51.100.%d", m.instanceSeq),
		Port:               "1080",
		Username:           fmt.Sprintf("user_%d", m.instanceSeq),
		Password:           fmt.Sprintf("init-pass-%d", m.instanceSeq),
		Protocol:           "socks5",
		Status:             "active",
		Mbps:               0,
		ActivatedAt:        &now,
		ExpireAt:           &expire,
	}
	activeCopy := activeItem
	m.instancesByExtID[activeID] = &activeCopy

	m.instanceSeq++
	failedItem := StaticIPItem{
		ExternalInstanceID: fmt.Sprintf("hetero-inst-%d", m.instanceSeq),
		ProxyType:          proxyType,
		AreaCode:           "",
		CountryCode:        countryCode,
		CityCode:           cityCode,
		Protocol:           "socks5",
		Status:             "failed",
		Mbps:               0,
	}

	return &UpstreamOrderDetail{
		OrderNo:       orderNo,
		Status:        "partial_failed",
		Amount:        "9.00",
		Currency:      "USD",
		ExpectedCount: 2,
		SuccessCount:  1,
		FailedCount:   1,
		Fulfillment:   nil,
		StaticIPs:     []StaticIPItem{activeItem, failedItem},
	}
}

func cloneOrderDetail(src *UpstreamOrderDetail) *UpstreamOrderDetail {
	copied := *src
	copied.StaticIPs = slices.Clone(src.StaticIPs)
	return &copied
}

func normalizeMockProxyFilter(filter string) string {
	switch strings.ToLower(strings.TrimSpace(filter)) {
	case "":
		return ""
	case "isp", ipdeepStaticResidentialLower:
		return ipdeepStaticResidential
	case "dc", ipdeepStaticDataCenterLower:
		return ipdeepStaticDataCenter
	default:
		return strings.TrimSpace(filter)
	}
}

func TestHeterogeneousMockProviderContract(t *testing.T) {
	ctx := context.Background()
	mock := newHeterogeneousStaticProxyMock(mockModeNormal)

	wantCaps := ProviderCapabilities{
		SupportsCatalogSync:     false,
		SupportsRenew:           true,
		SupportsChangePassword:  true,
		SupportsChangeBandwidth: false,
		SupportsReplaceIP:       false,
		SupportsPerIPWhitelist:  true,
		SupportsCancelOrder:     false,
		SupportsWebhook:         false,
		IdempotentOnReqOrderNo:  true,
		SupportsLiveQuote:       true,
		SupportsLiveStock:       true,
		SupportsExpiredRenew:    false,
		RenewCutoffMinutes:      0,
		RenewScope:              "order",
		SupportsCustomPassword:  true,
	}
	if got := mock.Capabilities(); got != wantCaps {
		t.Fatalf("capabilities mismatch:\n got: %+v\nwant: %+v", got, wantCaps)
	}

	offers, err := mock.ListStaticOffers(ctx)
	if err != nil {
		t.Fatalf("ListStaticOffers failed: %v", err)
	}
	if len(offers) != 3 {
		t.Fatalf("expected 3 heterogeneous offers (2 res + 1 dc), got %d: %+v", len(offers), offers)
	}
	var seenRes, seenDC bool
	for _, offer := range offers {
		if offer.Product.AreaCode != "" || offer.Mbps != 0 || offer.QuoteBasis != "live" {
			t.Fatalf("heterogeneous offer must omit AreaCode/Mbps and use live quote basis: %+v", offer)
		}
		switch offer.Product.ProxyType {
		case ipdeepStaticResidential:
			seenRes = true
		case ipdeepStaticDataCenter:
			seenDC = true
		}
	}
	if !seenRes || !seenDC {
		t.Fatalf("expected both residential and datacenter offers, got res=%v dc=%v", seenRes, seenDC)
	}

	createReq := CreateUpstreamOrderReq{
		Quantity:          1,
		DownstreamOrderNo: "DJ-HETERO-NORMAL-1",
		UpstreamSpec: jsonmap.JSON{
			"country_code": "US",
			"city_code":    "LAX",
			"plan_id":      "plan-res-30",
			"proxy_type":   ipdeepStaticResidential,
		},
		ManualFormData: jsonmap.JSON{
			"password": "custom-user-pass",
		},
	}
	created, err := mock.CreateOrder(ctx, createReq)
	if err != nil || !created.OK || created.OrderNo == "" {
		t.Fatalf("normal CreateOrder failed: resp=%+v err=%v", created, err)
	}
	duplicate, err := mock.CreateOrder(ctx, createReq)
	if err != nil || !duplicate.OK || duplicate.OrderNo != created.OrderNo {
		t.Fatalf("idempotent CreateOrder mismatch: first=%+v second=%+v err=%v", created, duplicate, err)
	}

	detail, err := mock.GetOrder(ctx, UpstreamOrderRef{OrderNo: created.OrderNo})
	if err != nil {
		t.Fatalf("GetOrder failed: %v", err)
	}
	if detail.Status != "delivered" || detail.Fulfillment == nil || len(detail.StaticIPs) != 1 {
		t.Fatalf("unexpected delivered detail: %+v", detail)
	}
	inst := detail.StaticIPs[0]
	if inst.AreaCode != "" || inst.Mbps != 0 || inst.Password != "custom-user-pass" {
		t.Fatalf("unexpected heterogeneous instance shape: %+v", inst)
	}

	creds, err := mock.RegenerateStaticCredentials(ctx, inst.ExternalInstanceID)
	if err != nil || creds == nil || creds.Password == "" || creds.Password == "custom-user-pass" {
		t.Fatalf("RegenerateStaticCredentials failed: creds=%+v err=%v", creds, err)
	}
	refreshed, err := mock.GetStaticIP(ctx, inst.ExternalInstanceID)
	if err != nil || refreshed.Password != creds.Password {
		t.Fatalf("GetStaticIP did not reflect updated password: inst=%+v err=%v", refreshed, err)
	}

	beforeExpire := *refreshed.ExpireAt
	renewResp, err := mock.RenewStaticIPs(ctx, RenewStaticIPReq{
		DownstreamOrderNo:   "DJ-HETERO-RENEW-1",
		ExternalInstanceIDs: []string{inst.ExternalInstanceID},
		ProviderPlanID:      "plan-res-30",
		DurationDays:        30,
	})
	if err != nil || !renewResp.OK || renewResp.OrderNo == "" {
		t.Fatalf("normal RenewStaticIPs failed: resp=%+v err=%v", renewResp, err)
	}
	afterRenew, err := mock.GetStaticIP(ctx, inst.ExternalInstanceID)
	if err != nil || afterRenew.ExpireAt == nil || !afterRenew.ExpireAt.After(beforeExpire) {
		t.Fatalf("expected renewed ExpireAt after %v, got %+v err=%v", beforeExpire, afterRenew, err)
	}

	if _, err := mock.ChangeBandwidth(ctx, ChangeBandwidthReq{
		DownstreamOrderNo: "DJ-HETERO-BW-1",
		Items:             []ChangeBandwidthItem{{ExternalInstanceID: inst.ExternalInstanceID, Mbps: 20}},
	}); !errors.Is(err, errMockBandwidthUnsupported) {
		t.Fatalf("expected unsupported bandwidth error, got %v", err)
	}

	mock.SetMode(mockModeOutOfStock)
	oosResp, err := mock.CreateOrder(ctx, CreateUpstreamOrderReq{
		Quantity:          1,
		DownstreamOrderNo: "DJ-HETERO-OOS-1",
		UpstreamSpec: jsonmap.JSON{
			"country_code": "US",
			"city_code":    "LAX",
			"plan_id":      "plan-res-30",
		},
	})
	if err != nil || oosResp == nil || oosResp.OK || oosResp.ErrorCode != "product_out_of_stock" {
		t.Fatalf("expected product_out_of_stock rejection, got resp=%+v err=%v", oosResp, err)
	}

	mock.SetMode(mockModeTimeout)
	timeoutResp, err := mock.CreateOrder(ctx, CreateUpstreamOrderReq{
		Quantity:          1,
		DownstreamOrderNo: "DJ-HETERO-TIMEOUT-1",
		UpstreamSpec: jsonmap.JSON{
			"country_code": "DE",
			"city_code":    "FRA",
			"plan_id":      "plan-dc-30",
			"proxy_type":   ipdeepStaticDataCenter,
		},
	})
	if !errors.Is(err, context.DeadlineExceeded) || timeoutResp != nil {
		t.Fatalf("expected DeadlineExceeded on timeout mode, got resp=%+v err=%v", timeoutResp, err)
	}
	recovered, err := mock.FindOrderByReqNo(ctx, ReconcileOrderReq{ReqOrderNo: "DJ-HETERO-TIMEOUT-1"})
	if err != nil || recovered == nil || recovered.OrderNo == "" || len(recovered.StaticIPs) != 1 {
		t.Fatalf("expected FindOrderByReqNo recovery after timeout, got detail=%+v err=%v", recovered, err)
	}

	mock.SetMode(mockModePartialDelivery)
	partialCreate, err := mock.CreateOrder(ctx, CreateUpstreamOrderReq{
		Quantity:          2,
		DownstreamOrderNo: "DJ-HETERO-PARTIAL-1",
		UpstreamSpec: jsonmap.JSON{
			"country_code": "US",
			"city_code":    "LAX",
			"plan_id":      "plan-res-30",
		},
	})
	if err != nil || !partialCreate.OK {
		t.Fatalf("partial CreateOrder failed: resp=%+v err=%v", partialCreate, err)
	}
	partialDetail, err := mock.GetOrder(ctx, UpstreamOrderRef{OrderNo: partialCreate.OrderNo})
	if err != nil {
		t.Fatalf("partial GetOrder failed: %v", err)
	}
	if partialDetail.Status != "partial_failed" ||
		partialDetail.ExpectedCount != 2 ||
		partialDetail.SuccessCount != 1 ||
		partialDetail.FailedCount != 1 ||
		partialDetail.Fulfillment != nil ||
		len(partialDetail.StaticIPs) != 2 {
		t.Fatalf("unexpected partial delivery detail: %+v", partialDetail)
	}
	var activeCount, failedCount int
	for _, item := range partialDetail.StaticIPs {
		if item.AreaCode != "" || item.Mbps != 0 {
			t.Fatalf("partial delivery item must omit AreaCode and Mbps: %+v", item)
		}
		switch item.Status {
		case "active":
			activeCount++
		case "failed":
			failedCount++
		}
	}
	if activeCount != 1 || failedCount != 1 {
		t.Fatalf("expected 1 active and 1 failed IP, got active=%d failed=%d", activeCount, failedCount)
	}

	mock.SetMode(mockModeRenewClosed)
	closedResp, err := mock.RenewStaticIPs(ctx, RenewStaticIPReq{
		DownstreamOrderNo:   "DJ-HETERO-RENEW-CLOSED-1",
		ExternalInstanceIDs: []string{inst.ExternalInstanceID},
		ProviderPlanID:      "plan-res-30",
	})
	if err != nil || closedResp == nil || closedResp.OK || closedResp.ErrorCode != "renew_window_closed" {
		t.Fatalf("expected renew_window_closed rejection, got resp=%+v err=%v", closedResp, err)
	}

	for _, proto := range []string{"hetero-mock", "mock-static-proxy", "test_provider"} {
		if adapter, err := NewAdapter(&siteconnectiondomain.Connection{Protocol: proto}, t.TempDir()); err == nil || adapter != nil {
			t.Fatalf("NewAdapter must reject mock protocol %q, got adapter=%v err=%v", proto, adapter, err)
		}
		if caps := ProtocolCapabilities(proto); caps != (ProviderCapabilities{}) {
			t.Fatalf("ProtocolCapabilities(%q) must return zero value, got %+v", proto, caps)
		}
	}
}

func TestProtocolSpec(t *testing.T) {
	for _, proto := range []string{
		constants.ConnectionProtocolDujiaoNext,
		constants.ConnectionProtocolIPDeep,
		constants.ConnectionProtocolProxyCheap,
	} {
		if !IsSupportedProtocol(proto) {
			t.Fatalf("IsSupportedProtocol(%q) = false, want true", proto)
		}
		spec, ok := LookupProtocolSpec(proto)
		if !ok {
			t.Fatalf("LookupProtocolSpec(%q) returned !ok", proto)
		}
		if spec.Protocol != proto {
			t.Fatalf("spec.Protocol = %q, want %q", spec.Protocol, proto)
		}
		if got := ProtocolCapabilities(proto); got != spec.Capabilities {
			t.Fatalf("ProtocolCapabilities(%q) = %+v, want %+v", proto, got, spec.Capabilities)
		}
	}

	if IsSupportedProtocol("unknown") {
		t.Fatal("IsSupportedProtocol(unknown) = true, want false")
	}

	dujiaoSpec, _ := LookupProtocolSpec(constants.ConnectionProtocolDujiaoNext)
	if dujiaoSpec.IsStaticProxy || dujiaoSpec.BillingCurrency != "" || !dujiaoSpec.Capabilities.SupportsUpstreamRefund {
		t.Fatalf("unexpected dujiao-next spec: %+v", dujiaoSpec)
	}

	ipdeepSpec, _ := LookupProtocolSpec(constants.ConnectionProtocolIPDeep)
	if !ipdeepSpec.IsStaticProxy || ipdeepSpec.BillingCurrency != "USD" || ipdeepSpec.DefaultBaseURL != "https://openapi.ipdeep.com" ||
		ipdeepSpec.Capabilities.MaxRenewBatchSize != 0 || ipdeepSpec.Capabilities.RenewCutoffMinutes != 720 || ipdeepSpec.Capabilities.SupportsUpstreamRefund {
		t.Fatalf("unexpected ipdeep spec: %+v", ipdeepSpec)
	}

	pcSpec, _ := LookupProtocolSpec(constants.ConnectionProtocolProxyCheap)
	if !pcSpec.IsStaticProxy || pcSpec.BillingCurrency != "USD" || pcSpec.DefaultBaseURL != "https://api.proxy-cheap.com" ||
		!pcSpec.Capabilities.SupportsRenew || pcSpec.Capabilities.MaxRenewBatchSize != 1 ||
		pcSpec.Capabilities.RenewCutoffMinutes != 60 || pcSpec.Capabilities.RenewScope != "instance" ||
		!pcSpec.Capabilities.SupportsChangePassword || pcSpec.Capabilities.SupportsChangeBandwidth ||
		pcSpec.Capabilities.SupportsUpstreamRefund || pcSpec.Capabilities.SupportsChangeProtocol ||
		pcSpec.Capabilities.SupportsAuthModeSwitch || pcSpec.Capabilities.SupportsCancelOrder ||
		pcSpec.Capabilities.SupportsWebhook || pcSpec.Capabilities.IdempotentOnReqOrderNo {
		t.Fatalf("unexpected proxy-cheap spec: %+v", pcSpec)
	}
}

func TestFormatStaticIPFulfillment(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	exp := now.AddDate(0, 1, 0)
	fulfillment := FormatStaticIPFulfillment([]StaticIPItem{
		{
			ExternalInstanceID: "pc-101",
			ProxyType:          "residential",
			CountryCode:        "US",
			CountryName:        "United States",
			CityCode:           "NYC",
			CityName:           "New York",
			Host:               "203.0.113.10",
			ExitIP:             "198.51.100.10",
			Port:               "31112",
			Username:           "user1",
			Password:           "pass1",
			Protocol:           "http",
			AuthMode:           "userpass",
			ISPName:            "AT&T Services",
			Ports:              &StaticIPPorts{HTTP: "31112", HTTPS: "0", SOCKS5: "31114"},
			Status:             "active",
			ActivatedAt:        &now,
			ExpireAt:           &exp,
			ProviderMeta: jsonmap.JSON{
				"service_id":   "static-residential-ipv4",
				"plan_id":      "standard",
				"network_type": "RESIDENTIAL_STATIC",
				"offer_key":    "pc:static-residential-ipv4:standard:US::1m",
			},
		},
	}, &now)
	if fulfillment == nil {
		t.Fatal("expected non-nil fulfillment")
	}
	if fulfillment.DeliveryData["schema"] != "static_ip_v1" {
		t.Fatalf("schema = %v, want static_ip_v1", fulfillment.DeliveryData["schema"])
	}
	items, ok := fulfillment.DeliveryData["items"].([]jsonmap.JSON)
	if !ok || len(items) != 1 {
		t.Fatalf("unexpected items: %#v", fulfillment.DeliveryData["items"])
	}
	row := items[0]
	if row["auth_mode"] != "userpass" {
		t.Fatalf("auth_mode = %v, want userpass", row["auth_mode"])
	}
	if row["isp_name"] != "AT&T Services" {
		t.Fatalf("isp_name = %v, want AT&T Services", row["isp_name"])
	}
	ports, ok := row["ports"].(map[string]string)
	if !ok || ports["http"] != "31112" || ports["socks5"] != "31114" {
		t.Fatalf("unexpected ports: %#v", row["ports"])
	}
	if _, hasHTTPS := ports["https"]; hasHTTPS {
		t.Fatalf("zero https port must be omitted: %#v", ports)
	}
	for _, forbidden := range []string{"service_id", "plan_id", "network_type", "provider_meta", "offer_key"} {
		if _, leaked := row[forbidden]; leaked {
			t.Fatalf("forbidden provider key %q leaked into delivery row: %#v", forbidden, row)
		}
	}

	codeOnly := FormatStaticIPFulfillment([]StaticIPItem{
		{
			ExternalInstanceID: "pc-102",
			CountryCode:        "US",
			CityCode:           "RANDOM",
			Host:               "203.0.113.11",
			Port:               "31112",
			Protocol:           "http",
			Status:             "active",
		},
	}, &now)
	entries, ok := codeOnly.DeliveryData["entries"].([]jsonmap.JSON)
	if !ok || len(entries) != 1 {
		t.Fatalf("unexpected entries: %#v", codeOnly.DeliveryData["entries"])
	}
	entryVal, _ := entries[0]["value"].(string)
	if !strings.Contains(entryVal, "United States / Random City") {
		t.Fatalf("expected localized region in entries, got %q", entryVal)
	}
}

func BenchmarkFormatStaticIPFulfillment(b *testing.B) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	exp := now.AddDate(0, 1, 0)
	items := make([]StaticIPItem, 100)
	for i := range items {
		items[i] = StaticIPItem{
			ExternalInstanceID: fmt.Sprintf("inst-%03d", i),
			ProxyType:          "residential",
			AreaCode:           "NA",
			CountryCode:        "US",
			CountryName:        "United States",
			CityCode:           "NYC",
			CityName:           "New York",
			Host:               fmt.Sprintf("203.0.113.%d", (i%250)+1),
			ExitIP:             fmt.Sprintf("198.51.100.%d", (i%250)+1),
			Port:               "31112",
			Username:           fmt.Sprintf("user_%03d", i),
			Password:           fmt.Sprintf("pass_%03d", i),
			Protocol:           "http",
			Status:             "active",
			Mbps:               0,
			ActivatedAt:        &now,
			ExpireAt:           &exp,
			ProviderMeta: jsonmap.JSON{
				"auth_mode": "username_password",
				"isp_name":  "AT&T Services",
				"ports": map[string]any{
					"http":   "31112",
					"https":  "31113",
					"socks5": "31114",
				},
				"service_id": "static-residential-ipv4",
				"plan_id":    "standard",
			},
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f := FormatStaticIPFulfillment(items, &now)
		if f == nil {
			b.Fatal("nil fulfillment")
		}
	}
}
