package upstream

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dujiao-next/internal/cache"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/staticippricing"
	"github.com/shopspring/decimal"
)

const (
	proxyCheapUserAgent             = "dujiao-next/1.0"
	proxyCheapRenewOrderPrefix      = "proxy-renew:"
	proxyCheapMaxOrderNoLen         = 64
	proxyCheapMaxPriceRequests      = 100
	proxyCheapPriceConcurrency      = 6
	proxyCheapPriceTimeout          = 8 * time.Second
	proxyCheapMinDBReserveBudget    = 8 * time.Second
	proxyCheapPriceCacheTTL         = 30 * time.Minute
	proxyCheapDefaultRetryAfter     = 1 * time.Second
	proxyCheapMaxRetryAfter         = 5 * time.Second
	proxyCheapDefaultHTTPTimeout    = 30 * time.Second
	proxyCheapErrInvalidCouponCode  = "INVALID_COUPON_CODE"
	proxyCheapErrCodeOutOfStock     = "product_out_of_stock"
	proxyCheapErrCodeInvalidCoupon  = "invalid_coupon_code"
	proxyCheapErrCodeRateLimited    = "rate_limited"
	proxyCheapErrCodeUnauthorized   = "unauthorized"
	proxyCheapErrCodeInsufficient   = "insufficient_balance"
	proxyCheapErrCodeInvalidRequest = "invalid_request"
)

type proxyCheapPriceCache interface {
	Get(ctx context.Context, key string) (*proxyCheapPriceResult, bool)
	Set(ctx context.Context, key string, val proxyCheapPriceResult, ttl time.Duration)
}

type redisProxyCheapPriceCache struct{}

func (redisProxyCheapPriceCache) Get(ctx context.Context, key string) (*proxyCheapPriceResult, bool) {
	if !cache.Enabled() {
		return nil, false
	}
	var out proxyCheapPriceResult
	ok, err := cache.GetJSON(ctx, key, &out)
	if err != nil || !ok {
		return nil, false
	}
	return &out, true
}

func (redisProxyCheapPriceCache) Set(ctx context.Context, key string, val proxyCheapPriceResult, ttl time.Duration) {
	if !cache.Enabled() {
		return
	}
	_ = cache.SetJSON(ctx, key, val, ttl)
}

// ProxyCheapAdapter 实现 Proxy-Cheap 静态代理协议适配器。
type ProxyCheapAdapter struct {
	conn       *siteconnectiondomain.Connection
	baseURL    string
	apiKey     string
	apiSecret  string
	httpClient *http.Client
	priceCache proxyCheapPriceCache
}

var (
	_ Adapter                  = (*ProxyCheapAdapter)(nil)
	_ StaticProxyProvider      = (*ProxyCheapAdapter)(nil)
	_ StaticProxyImportCatalog = (*ProxyCheapAdapter)(nil)
)

// NewProxyCheapAdapter 创建 Proxy-Cheap 协议适配器。
func NewProxyCheapAdapter(conn *siteconnectiondomain.Connection) *ProxyCheapAdapter {
	spec, _ := LookupProtocolSpec(constants.ConnectionProtocolProxyCheap)
	baseURL := spec.DefaultBaseURL
	var apiKey, apiSecret string
	if conn != nil {
		if trimmed := strings.TrimRight(strings.TrimSpace(conn.BaseURL), "/"); trimmed != "" {
			baseURL = trimmed
		}
		apiKey = strings.TrimSpace(conn.ApiKey)
		apiSecret = strings.TrimSpace(conn.ApiSecret)
	}
	return &ProxyCheapAdapter{
		conn:       conn,
		baseURL:    baseURL,
		apiKey:     apiKey,
		apiSecret:  apiSecret,
		httpClient: &http.Client{Timeout: proxyCheapDefaultHTTPTimeout},
		priceCache: redisProxyCheapPriceCache{},
	}
}

func (a *ProxyCheapAdapter) Capabilities() ProviderCapabilities {
	return ProtocolCapabilities(constants.ConnectionProtocolProxyCheap)
}

func (a *ProxyCheapAdapter) Ping(ctx context.Context) (*PingResult, error) {
	var resp struct {
		Balance flexDecimalString `json:"balance"`
	}
	if err := a.doJSON(ctx, http.MethodGet, "/account/balance", nil, &resp); err != nil {
		return nil, err
	}
	balance := strings.TrimSpace(string(resp.Balance))
	if balance == "" {
		balance = "0"
	}
	return &PingResult{
		SiteName:        "Proxy-Cheap",
		ProtocolVersion: "v2",
		Balance:         balance,
		Currency:        "USD",
	}, nil
}

func (a *ProxyCheapAdapter) ListCategories(_ context.Context) (*CategoryListResult, error) {
	return &CategoryListResult{Supported: false, Categories: []UpstreamCategory{}}, nil
}

func (a *ProxyCheapAdapter) ListProducts(_ context.Context, _ ListProductsOpts) (*ProductListResult, error) {
	return nil, ErrUpstreamCatalogSyncUnsupported
}

func (a *ProxyCheapAdapter) GetProduct(_ context.Context, _ uint) (*UpstreamProduct, error) {
	return nil, ErrUpstreamCatalogSyncUnsupported
}

func (a *ProxyCheapAdapter) DownloadImage(_ context.Context, _ string) (string, error) {
	return "", ErrUpstreamCatalogSyncUnsupported
}

func (a *ProxyCheapAdapter) CancelOrder(_ context.Context, _ UpstreamOrderRef) error {
	return fmt.Errorf("%w: proxy-cheap does not support canceling orders", ErrUpstreamCancelNotAllowed)
}

func (a *ProxyCheapAdapter) ListStaticPackages(_ context.Context, _ string) ([]StaticProxyPackage, error) {
	return nil, ErrUpstreamCatalogSyncUnsupported
}

func (a *ProxyCheapAdapter) ListStaticProducts(_ context.Context, _ string) ([]StaticProxyProduct, error) {
	return nil, ErrUpstreamCatalogSyncUnsupported
}

func (a *ProxyCheapAdapter) ListStaticAreas(_ context.Context, _ string) ([]StaticProxyAreaNode, error) {
	return nil, ErrUpstreamCatalogSyncUnsupported
}

func (a *ProxyCheapAdapter) ChangeBandwidth(_ context.Context, _ ChangeBandwidthReq) (*CreateUpstreamOrderResp, error) {
	return &CreateUpstreamOrderResp{
		OK:           false,
		ErrorCode:    "unsupported_operation",
		ErrorMessage: "proxy-cheap does not support changing bandwidth",
	}, nil
}

type proxyCheapAPIError struct {
	StatusCode int
	Codes      []string
	Message    string
	RetryAfter time.Duration
}

func (e *proxyCheapAPIError) Error() string {
	if len(e.Codes) > 0 {
		return fmt.Sprintf("proxy-cheap api error (status=%d, codes=%s): %s", e.StatusCode, strings.Join(e.Codes, ","), e.Message)
	}
	return fmt.Sprintf("proxy-cheap api error (status=%d): %s", e.StatusCode, e.Message)
}

func (e *proxyCheapAPIError) hasCode(target string) bool {
	for _, code := range e.Codes {
		if strings.EqualFold(code, target) {
			return true
		}
	}
	return false
}

func (e *proxyCheapAPIError) hasAnyCode(targets ...string) bool {
	for _, t := range targets {
		if e.hasCode(t) {
			return true
		}
	}
	return false
}

type proxyCheapServiceInfoResp struct {
	ServiceID string                             `json:"serviceId"`
	Countries []string                           `json:"countries"`
	Cities    map[string][]proxyCheapCityOption  `json:"cities"`
	Periods   *proxyCheapPeriods                 `json:"periods"`
	Metadata  *proxyCheapServiceInfoRespMetadata `json:"metadata"`
}

type proxyCheapCityOption struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Region string `json:"region"`
}

type proxyCheapPeriods struct {
	Days   []int `json:"days"`
	Months []int `json:"months"`
}

type proxyCheapServiceInfoRespMetadata struct {
	Availability *proxyCheapAvailability `json:"availability"`
}

type proxyCheapAvailability struct {
	Countries map[string]int `json:"countries"`
}

type proxyCheapPriceResult struct {
	FinalPrice string `json:"final_price"`
	Discount   string `json:"discount"`
}

type proxyCheapPriceResp struct {
	FinalPrice flexDecimalString `json:"finalPrice"`
	Discount   flexDecimalString `json:"discount"`
}

type proxyCheapLocationTarget struct {
	countryCode   string
	region        string
	cityID        string
	cityLabel     string
	hasExactStock bool
	stockQty      int
}

type proxyCheapServicePlanBatch struct {
	serviceID string
	planID    string
	proxyType string
	tier      string
	months    []int
	locations []proxyCheapLocationTarget
}

type proxyCheapPriceJob struct {
	batchIdx int
	locIdx   int
	months   int
	derive   bool
}

type proxyCheapPriceOutcome struct {
	batchIdx int
	locIdx   int
	months   int
	derive   bool
	price    decimal.Decimal
	err      error
}

func (a *ProxyCheapAdapter) ListStaticOffers(ctx context.Context) ([]StaticProxyOffer, error) {
	var extra jsonmap.JSON
	if a.conn != nil {
		extra = a.conn.ExtraConfig
	}
	cfg := staticippricing.ParseProxyCheapConfig(extra)
	countryFilter := make(map[string]struct{}, len(cfg.Countries))
	for _, cc := range cfg.Countries {
		countryFilter[strings.ToUpper(strings.TrimSpace(cc))] = struct{}{}
	}
	cityCountrySet := make(map[string]struct{}, len(cfg.CityCountries))
	for _, cc := range cfg.CityCountries {
		cityCountrySet[strings.ToUpper(strings.TrimSpace(cc))] = struct{}{}
	}

	batches := make([]proxyCheapServicePlanBatch, 0, len(cfg.Services))
	minLocations := 0
	for _, svc := range cfg.Services {
		info, err := a.fetchServiceInfo(ctx, svc.ServiceID, svc.PlanID)
		if err != nil {
			return nil, err
		}
		validMonths := intersectPositiveMonths(cfg.PeriodsMonths, info.Periods)
		if len(validMonths) == 0 {
			continue
		}
		hasAvailability := info.Metadata != nil && info.Metadata.Availability != nil && len(info.Metadata.Availability.Countries) > 0
		locations := make([]proxyCheapLocationTarget, 0, len(info.Countries))
		for _, rawCC := range info.Countries {
			cc := strings.ToUpper(strings.TrimSpace(rawCC))
			if cc == "" {
				continue
			}
			if len(countryFilter) > 0 {
				if _, ok := countryFilter[cc]; !ok {
					continue
				}
			}
			exactStock := false
			stockQty := -1
			if hasAvailability {
				if qty, exists := info.Metadata.Availability.Countries[cc]; exists {
					exactStock = true
					stockQty = qty
				}
			}
			if cfg.LocationGranularity == staticippricing.ProxyCheapGranularityCity {
				if _, wantCity := cityCountrySet[cc]; wantCity && len(info.Cities[cc]) > 0 {
					for _, city := range info.Cities[cc] {
						cid := strings.TrimSpace(city.ID)
						if cid == "" {
							continue
						}
						label := strings.TrimSpace(city.Label)
						if label == "" {
							label = cid
						}
						locations = append(locations, proxyCheapLocationTarget{
							countryCode:   cc,
							region:        strings.TrimSpace(city.Region),
							cityID:        cid,
							cityLabel:     label,
							hasExactStock: exactStock,
							stockQty:      stockQty,
						})
					}
					continue
				}
			}
			locations = append(locations, proxyCheapLocationTarget{
				countryCode:   cc,
				hasExactStock: exactStock,
				stockQty:      stockQty,
			})
		}
		if len(locations) == 0 {
			continue
		}
		minLocations += len(locations)
		batches = append(batches, proxyCheapServicePlanBatch{
			serviceID: svc.ServiceID,
			planID:    svc.PlanID,
			proxyType: proxyCheapServiceToProxyType(svc.ServiceID),
			tier:      staticippricing.ProxyCheapServiceTier(svc.PlanID),
			months:    validMonths,
			locations: locations,
		})
	}

	if len(batches) == 0 {
		return []StaticProxyOffer{}, nil
	}
	if minLocations > proxyCheapMaxPriceRequests {
		return nil, fmt.Errorf("proxy-cheap sync scope requires at least %d price queries, exceeding limit of %d; narrow countries, city_countries, or services", minLocations, proxyCheapMaxPriceRequests)
	}

	var offers []StaticProxyOffer
	var jobs []proxyCheapPriceJob
	plannedRequests := 0

	for batchIdx, batch := range batches {
		sampleLoc := batch.locations[0]
		sampleLinear := false
		samplePrices := make(map[int]decimal.Decimal, len(batch.months))

		if len(batch.locations) > 1 && len(batch.months) > 1 {
			probeMonths := ensureOneMonthIncluded(batch.months)
			var basePrice decimal.Decimal
			allZeroDiscount := true
			probeFailed := false
			for _, m := range probeMonths {
				plannedRequests++
				if plannedRequests > proxyCheapMaxPriceRequests {
					return nil, fmt.Errorf("proxy-cheap sync scope requires %d price queries, exceeding limit of %d; narrow countries, city_countries, or periods_months", plannedRequests, proxyCheapMaxPriceRequests)
				}
				res, err := a.fetchPriceWithCache(ctx, batch.serviceID, batch.planID, sampleLoc, m, cfg.CouponCode)
				if err != nil {
					if isProxyCheapInvalidCoupon(err) {
						return nil, err
					}
					logger.Warnw("proxy_cheap_sample_price_failed", "service_id", batch.serviceID, "plan_id", batch.planID, "country", sampleLoc.countryCode, "months", m, "error", err)
					probeFailed = true
					break
				}
				priceDec, parseErr := decimal.NewFromString(res.FinalPrice)
				if parseErr != nil || !priceDec.GreaterThan(decimal.Zero) {
					probeFailed = true
					break
				}
				discDec, _ := decimal.NewFromString(res.Discount)
				if !discDec.IsZero() {
					allZeroDiscount = false
				}
				if m == 1 {
					basePrice = priceDec
				}
				samplePrices[m] = priceDec
			}

			if !probeFailed && allZeroDiscount && basePrice.GreaterThan(decimal.Zero) {
				sampleLinear = true
				for _, m := range batch.months {
					got, ok := samplePrices[m]
					if !ok {
						sampleLinear = false
						break
					}
					expected := basePrice.Mul(decimal.NewFromInt(int64(m))).Round(2)
					if !got.Round(2).Equal(expected) {
						sampleLinear = false
						break
					}
				}
			}

			for _, m := range batch.months {
				if p, ok := samplePrices[m]; ok {
					offers = append(offers, buildProxyCheapOffer(batch, sampleLoc, m, p))
				}
			}

			for locIdx := 1; locIdx < len(batch.locations); locIdx++ {
				if sampleLinear {
					plannedRequests++
					jobs = append(jobs, proxyCheapPriceJob{batchIdx: batchIdx, locIdx: locIdx, months: 1, derive: true})
				} else {
					for _, m := range batch.months {
						plannedRequests++
						jobs = append(jobs, proxyCheapPriceJob{batchIdx: batchIdx, locIdx: locIdx, months: m, derive: false})
					}
				}
			}
		} else {
			for locIdx := range batch.locations {
				for _, m := range batch.months {
					plannedRequests++
					jobs = append(jobs, proxyCheapPriceJob{batchIdx: batchIdx, locIdx: locIdx, months: m, derive: false})
				}
			}
		}
	}

	if plannedRequests > proxyCheapMaxPriceRequests {
		return nil, fmt.Errorf("proxy-cheap sync scope requires %d price queries, exceeding limit of %d; narrow countries, city_countries, or periods_months", plannedRequests, proxyCheapMaxPriceRequests)
	}

	if len(jobs) == 0 {
		if len(offers) == 0 {
			return nil, errors.New("proxy-cheap price sync returned no offers")
		}
		return offers, nil
	}

	workCtx, cancelWork := context.WithCancel(ctx)
	defer cancelWork()

	jobCh := make(chan proxyCheapPriceJob, len(jobs))
	for _, job := range jobs {
		jobCh <- job
	}
	close(jobCh)

	outcomes := make([]proxyCheapPriceOutcome, 0, len(jobs))
	var outcomesMu sync.Mutex
	var fatalErr error
	var fatalOnce sync.Once

	workerCount := proxyCheapPriceConcurrency
	if len(jobs) < workerCount {
		workerCount = len(jobs)
	}

	var wg sync.WaitGroup
	for i := 0; i < workerCount; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobCh {
				if workCtx.Err() != nil {
					return
				}
				if deadline, ok := workCtx.Deadline(); ok && time.Until(deadline) < proxyCheapMinDBReserveBudget {
					return
				}
				batch := batches[job.batchIdx]
				loc := batch.locations[job.locIdx]
				res, err := a.fetchPriceWithCache(workCtx, batch.serviceID, batch.planID, loc, job.months, cfg.CouponCode)
				if err != nil {
					if isProxyCheapInvalidCoupon(err) {
						fatalOnce.Do(func() {
							fatalErr = err
							cancelWork()
						})
						return
					}
					logger.Warnw("proxy_cheap_price_query_failed", "service_id", batch.serviceID, "plan_id", batch.planID, "country", loc.countryCode, "city", loc.cityID, "months", job.months, "error", err)
					outcomesMu.Lock()
					outcomes = append(outcomes, proxyCheapPriceOutcome{batchIdx: job.batchIdx, locIdx: job.locIdx, months: job.months, derive: job.derive, err: err})
					outcomesMu.Unlock()
					continue
				}
				priceDec, parseErr := decimal.NewFromString(res.FinalPrice)
				if parseErr != nil || !priceDec.GreaterThan(decimal.Zero) {
					outcomesMu.Lock()
					outcomes = append(outcomes, proxyCheapPriceOutcome{batchIdx: job.batchIdx, locIdx: job.locIdx, months: job.months, derive: job.derive, err: fmt.Errorf("invalid price %q", res.FinalPrice)})
					outcomesMu.Unlock()
					continue
				}
				outcomesMu.Lock()
				outcomes = append(outcomes, proxyCheapPriceOutcome{batchIdx: job.batchIdx, locIdx: job.locIdx, months: job.months, derive: job.derive, price: priceDec})
				outcomesMu.Unlock()
			}
		}()
	}
	wg.Wait()

	if fatalErr != nil {
		return nil, fatalErr
	}

	var firstErr error
	for _, out := range outcomes {
		if out.err != nil {
			if firstErr == nil {
				firstErr = out.err
			}
			continue
		}
		batch := batches[out.batchIdx]
		loc := batch.locations[out.locIdx]
		if out.derive {
			for _, m := range batch.months {
				derived := out.price.Mul(decimal.NewFromInt(int64(m))).Round(2)
				offers = append(offers, buildProxyCheapOffer(batch, loc, m, derived))
			}
		} else {
			offers = append(offers, buildProxyCheapOffer(batch, loc, out.months, out.price))
		}
	}

	if len(offers) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return offers, nil
}

func (a *ProxyCheapAdapter) CreateOrder(ctx context.Context, req CreateUpstreamOrderReq) (*CreateUpstreamOrderResp, error) {
	spec := req.UpstreamSpec
	if len(spec) == 0 {
		return invalidProxyCheapResp("missing proxy-cheap upstream_spec"), nil
	}
	serviceID := specString(spec, "service_id", "serviceId")
	planID := specString(spec, "plan_id", "planId")
	country := strings.ToUpper(specString(spec, "country_code", "country"))
	if serviceID == "" || planID == "" || country == "" {
		return invalidProxyCheapResp("proxy-cheap purchase requires service_id, plan_id, and country_code"), nil
	}
	months := resolveProxyCheapMonths(spec, specString(spec, "setmeal_id", "provider_plan_id"), specInt(spec, "duration_days"))
	if months <= 0 {
		return invalidProxyCheapResp("proxy-cheap purchase requires positive period_months"), nil
	}
	qty := req.Quantity
	if qty <= 0 {
		qty = 1
	}

	payload := map[string]any{
		"planId":   planID,
		"quantity": qty,
		"country":  country,
		"period": map[string]any{
			"unit":  "months",
			"value": months,
		},
		"autoExtend": map[string]any{
			"isEnabled": false,
		},
	}
	if region := specString(spec, "region"); region != "" {
		payload["region"] = region
	}
	if city := specString(spec, "city"); city != "" {
		payload["city"] = city
	}
	coupon := specString(spec, "coupon_code", "couponCode")
	if coupon == "" && a.conn != nil {
		coupon = staticippricing.ParseProxyCheapConfig(a.conn.ExtraConfig).CouponCode
	}
	if coupon != "" {
		payload["couponCode"] = coupon
	}

	var resp struct {
		ID         flexString        `json:"id"`
		TotalPrice flexDecimalString `json:"totalPrice"`
	}
	path := fmt.Sprintf("/v2/order/%s/execute", url.PathEscape(serviceID))
	err := a.doJSON(ctx, http.MethodPost, path, payload, &resp)
	if err != nil {
		return a.mapOrderError(err, serviceID, planID, country, false)
	}
	orderNo := strings.TrimSpace(string(resp.ID))
	if orderNo == "" {
		return nil, errors.New("proxy-cheap execute returned empty order id")
	}
	return &CreateUpstreamOrderResp{
		OK:       true,
		OrderNo:  orderNo,
		Status:   "processing",
		Amount:   strings.TrimSpace(string(resp.TotalPrice)),
		Currency: "USD",
	}, nil
}

func (a *ProxyCheapAdapter) GetOrder(ctx context.Context, ref UpstreamOrderRef) (*UpstreamOrderDetail, error) {
	orderNo := strings.TrimSpace(ref.OrderNo)
	if orderNo == "" {
		return nil, errors.New("proxy-cheap GetOrder requires order_no")
	}
	if strings.HasPrefix(orderNo, proxyCheapRenewOrderPrefix) {
		proxyID, minExpireUnix, err := parseProxyCheapRenewOrderNo(orderNo)
		if err != nil {
			return nil, err
		}
		item, err := a.GetStaticIP(ctx, proxyID)
		if err != nil {
			return nil, err
		}
		if item.ExpireAt != nil && item.ExpireAt.Unix() >= minExpireUnix {
			now := time.Now().UTC()
			return &UpstreamOrderDetail{
				OrderNo:       orderNo,
				Status:        "completed",
				Currency:      "USD",
				ExpectedCount: 1,
				SuccessCount:  1,
				Fulfillment:   FormatStaticIPFulfillment([]StaticIPItem{*item}, &now),
				StaticIPs:     []StaticIPItem{*item},
			}, nil
		}
		return &UpstreamOrderDetail{
			OrderNo:  orderNo,
			Status:   "processing",
			Currency: "USD",
		}, nil
	}

	path := fmt.Sprintf("/orders/%s/proxies", url.PathEscape(orderNo))
	rawBody, err := a.doRaw(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	proxies, err := decodeProxyCheapProxyList(rawBody)
	if err != nil {
		return nil, err
	}
	if len(proxies) == 0 {
		return &UpstreamOrderDetail{
			OrderNo:  orderNo,
			Status:   "processing",
			Currency: "USD",
		}, nil
	}

	allItems := make([]StaticIPItem, 0, len(proxies))
	activeItems := make([]StaticIPItem, 0, len(proxies))
	hasPending := false
	failedCount := 0

	for _, p := range proxies {
		item := p.toStaticIPItem()
		allItems = append(allItems, item)
		switch strings.ToUpper(strings.TrimSpace(p.Status)) {
		case "ACTIVE":
			activeItems = append(activeItems, item)
		case "PENDING", "INITIATING", "":
			hasPending = true
		default:
			failedCount++
		}
	}

	if hasPending {
		return &UpstreamOrderDetail{
			OrderNo:       orderNo,
			Status:        "processing",
			Currency:      "USD",
			ExpectedCount: len(allItems),
			SuccessCount:  len(activeItems),
			FailedCount:   failedCount,
			StaticIPs:     allItems,
		}, nil
	}

	if len(activeItems) == 0 {
		return &UpstreamOrderDetail{
			OrderNo:       orderNo,
			Status:        "provision_failed",
			Currency:      "USD",
			ExpectedCount: len(allItems),
			SuccessCount:  0,
			FailedCount:   failedCount,
			StaticIPs:     allItems,
		}, nil
	}

	now := time.Now().UTC()
	return &UpstreamOrderDetail{
		OrderNo:       orderNo,
		Status:        "completed",
		Currency:      "USD",
		ExpectedCount: len(allItems),
		SuccessCount:  len(activeItems),
		FailedCount:   failedCount,
		Fulfillment:   FormatStaticIPFulfillment(activeItems, &now),
		StaticIPs:     allItems,
	}, nil
}

func (a *ProxyCheapAdapter) RenewStaticIPs(ctx context.Context, req RenewStaticIPReq) (*CreateUpstreamOrderResp, error) {
	if len(req.ExternalInstanceIDs) != 1 || strings.TrimSpace(req.ExternalInstanceIDs[0]) == "" {
		return invalidProxyCheapResp("proxy-cheap supports renewing exactly 1 instance per request"), nil
	}
	proxyID := strings.TrimSpace(req.ExternalInstanceIDs[0])
	months := resolveProxyCheapMonths(req.ExtraSpec, req.ProviderPlanID, req.DurationDays)
	if months <= 0 {
		return invalidProxyCheapResp("proxy-cheap renewal requires positive period_months"), nil
	}
	payload := map[string]any{
		"periodInMonths": months,
	}
	coupon := specString(req.ExtraSpec, "coupon_code", "couponCode")
	if coupon == "" && a.conn != nil {
		coupon = staticippricing.ParseProxyCheapConfig(a.conn.ExtraConfig).CouponCode
	}
	if coupon != "" {
		payload["couponCode"] = coupon
	}

	path := fmt.Sprintf("/proxies/%s/extend-period", url.PathEscape(proxyID))
	rawBody, err := a.doRaw(ctx, http.MethodPost, path, payload)
	if err != nil {
		return a.mapOrderError(err, "extend-period", req.ProviderPlanID, proxyID, true)
	}

	var proxyObj proxyCheapProxy
	if len(bytes.TrimSpace(rawBody)) > 0 {
		proxyObj, _ = decodeProxyCheapSingleProxy(rawBody)
	}
	var item *StaticIPItem
	if proxyObj.ExpiresAt.Time != nil && !proxyObj.ExpiresAt.Time.IsZero() {
		converted := proxyObj.toStaticIPItem()
		if converted.ExternalInstanceID == "" {
			converted.ExternalInstanceID = proxyID
		}
		item = &converted
	} else {
		fetched, fetchErr := a.GetStaticIP(ctx, proxyID)
		if fetchErr != nil {
			return nil, fmt.Errorf("proxy-cheap extend-period succeeded but reading updated proxy failed: %w", fetchErr)
		}
		if fetched == nil || fetched.ExpireAt == nil || fetched.ExpireAt.IsZero() {
			return nil, errors.New("proxy-cheap extend-period did not return a valid expiresAt")
		}
		item = fetched
	}

	orderNo := fmt.Sprintf("%s%s:%d", proxyCheapRenewOrderPrefix, proxyID, item.ExpireAt.Unix())
	if len(orderNo) > proxyCheapMaxOrderNoLen {
		return nil, fmt.Errorf("proxy-cheap renew order_no %q exceeds %d chars", orderNo, proxyCheapMaxOrderNoLen)
	}
	now := time.Now().UTC()
	return &CreateUpstreamOrderResp{
		OK:          true,
		OrderNo:     orderNo,
		Status:      "completed",
		Currency:    "USD",
		Fulfillment: FormatStaticIPFulfillment([]StaticIPItem{*item}, &now),
	}, nil
}

func (a *ProxyCheapAdapter) FindOrderByReqNo(ctx context.Context, req ReconcileOrderReq) (*UpstreamOrderDetail, error) {
	if !strings.EqualFold(strings.TrimSpace(req.ActionType), constants.ProcurementActionRenew) {
		return nil, nil
	}
	spec := req.UpstreamSpec
	if len(spec) == 0 {
		return nil, nil
	}
	extIDs := specStringSlice(spec, "external_instance_ids")
	if len(extIDs) == 0 {
		return nil, nil
	}
	proxyID := strings.TrimSpace(extIDs[0])
	if proxyID == "" {
		return nil, nil
	}
	earliestExpireAt, ok := parseSpecTime(spec["earliest_expire_at"])
	if !ok || earliestExpireAt.IsZero() {
		return nil, nil
	}
	months := resolveProxyCheapMonths(spec, specString(spec, "provider_plan_id", "setmeal_id"), specInt(spec, "duration_days"))
	if months <= 0 {
		return nil, nil
	}

	item, err := a.GetStaticIP(ctx, proxyID)
	if err != nil {
		return nil, err
	}
	if item == nil || item.ExpireAt == nil || item.ExpireAt.IsZero() {
		return nil, nil
	}
	expectedMin := earliestExpireAt.UTC().AddDate(0, months, 0).Add(-24 * time.Hour)
	if item.ExpireAt.UTC().Before(expectedMin) {
		return nil, nil
	}
	orderNo := fmt.Sprintf("%s%s:%d", proxyCheapRenewOrderPrefix, proxyID, item.ExpireAt.Unix())
	if len(orderNo) > proxyCheapMaxOrderNoLen {
		return nil, fmt.Errorf("proxy-cheap reconciled renew order_no %q exceeds %d chars", orderNo, proxyCheapMaxOrderNoLen)
	}
	now := time.Now().UTC()
	return &UpstreamOrderDetail{
		OrderNo:       orderNo,
		Status:        "completed",
		Currency:      "USD",
		ExpectedCount: 1,
		SuccessCount:  1,
		Fulfillment:   FormatStaticIPFulfillment([]StaticIPItem{*item}, &now),
		StaticIPs:     []StaticIPItem{*item},
	}, nil
}

func (a *ProxyCheapAdapter) GetStaticIP(ctx context.Context, externalInstanceID string) (*StaticIPItem, error) {
	proxyID := strings.TrimSpace(externalInstanceID)
	if proxyID == "" {
		return nil, errors.New("proxy-cheap external instance id is empty")
	}
	path := fmt.Sprintf("/proxies/%s", url.PathEscape(proxyID))
	rawBody, err := a.doRaw(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	proxyObj, err := decodeProxyCheapSingleProxy(rawBody)
	if err != nil {
		return nil, err
	}
	item := proxyObj.toStaticIPItem()
	if item.ExternalInstanceID == "" {
		item.ExternalInstanceID = proxyID
	}
	return &item, nil
}

func (a *ProxyCheapAdapter) RegenerateStaticCredentials(ctx context.Context, externalInstanceID string) (*StaticProxyCredentials, error) {
	proxyID := strings.TrimSpace(externalInstanceID)
	if proxyID == "" {
		return nil, errors.New("proxy-cheap external instance id is empty")
	}
	path := fmt.Sprintf("/proxies/%s/regenerate-credentials", url.PathEscape(proxyID))
	if _, err := a.doRaw(ctx, http.MethodPost, path, map[string]any{}); err != nil {
		return nil, err
	}
	item, err := a.GetStaticIP(ctx, proxyID)
	if err != nil {
		return nil, fmt.Errorf("proxy-cheap regenerate-credentials accepted but reading updated credentials failed: %w", err)
	}
	if strings.TrimSpace(item.Password) == "" {
		return nil, errors.New("proxy-cheap regenerate-credentials accepted but returned empty password")
	}
	return &StaticProxyCredentials{
		Username: strings.TrimSpace(item.Username),
		Password: strings.TrimSpace(item.Password),
	}, nil
}

func (a *ProxyCheapAdapter) fetchServiceInfo(ctx context.Context, serviceID, planID string) (*proxyCheapServiceInfoResp, error) {
	var resp proxyCheapServiceInfoResp
	path := fmt.Sprintf("/v2/order/%s", url.PathEscape(serviceID))
	if err := a.doJSON(ctx, http.MethodPost, path, map[string]any{"planId": planID}, &resp); err != nil {
		return nil, fmt.Errorf("proxy-cheap service catalog %s/%s: %w", serviceID, planID, err)
	}
	return &resp, nil
}

func (a *ProxyCheapAdapter) fetchPriceWithCache(ctx context.Context, serviceID, planID string, loc proxyCheapLocationTarget, months int, couponCode string) (*proxyCheapPriceResult, error) {
	cacheKey := a.priceCacheKey(serviceID, planID, loc, months, couponCode)
	if a.priceCache != nil {
		if cached, ok := a.priceCache.Get(ctx, cacheKey); ok {
			return cached, nil
		}
	}

	payload := map[string]any{
		"planId":   planID,
		"quantity": 1,
		"country":  loc.countryCode,
		"period": map[string]any{
			"unit":  "months",
			"value": months,
		},
	}
	if loc.region != "" {
		payload["region"] = loc.region
	}
	if loc.cityID != "" {
		payload["city"] = loc.cityID
	}
	if couponCode != "" {
		payload["couponCode"] = couponCode
	}

	path := fmt.Sprintf("/v2/order/%s/price", url.PathEscape(serviceID))
	var resp proxyCheapPriceResp
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		reqCtx, cancel := context.WithTimeout(ctx, proxyCheapPriceTimeout)
		err := a.doJSON(reqCtx, http.MethodPost, path, payload, &resp)
		cancel()
		if err == nil {
			res := proxyCheapPriceResult{
				FinalPrice: strings.TrimSpace(string(resp.FinalPrice)),
				Discount:   strings.TrimSpace(string(resp.Discount)),
			}
			if res.Discount == "" {
				res.Discount = "0"
			}
			if a.priceCache != nil && res.FinalPrice != "" {
				a.priceCache.Set(ctx, cacheKey, res, proxyCheapPriceCacheTTL)
			}
			return &res, nil
		}
		lastErr = err
		var apiErr *proxyCheapAPIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusTooManyRequests && attempt == 0 {
			wait := apiErr.RetryAfter
			if wait <= 0 {
				wait = proxyCheapDefaultRetryAfter
			}
			if wait > proxyCheapMaxRetryAfter {
				wait = proxyCheapMaxRetryAfter
			}
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil, ctx.Err()
			case <-timer.C:
			}
			continue
		}
		break
	}
	return nil, lastErr
}

func (a *ProxyCheapAdapter) priceCacheKey(serviceID, planID string, loc proxyCheapLocationTarget, months int, couponCode string) string {
	var connID uint
	if a.conn != nil {
		connID = a.conn.ID
	}
	return fmt.Sprintf("proxy_cheap:price:%d:%s:%s:%s:%s:%s:%d:%s",
		connID, serviceID, planID, loc.countryCode, loc.region, loc.cityID, months, couponCode)
}

func (a *ProxyCheapAdapter) doJSON(ctx context.Context, method, path string, payload any, dest any) error {
	rawBody, err := a.doRaw(ctx, method, path, payload)
	if err != nil {
		return err
	}
	if dest == nil || len(bytes.TrimSpace(rawBody)) == 0 {
		return nil
	}
	if err := json.Unmarshal(rawBody, dest); err != nil {
		return fmt.Errorf("proxy-cheap decode %s %s: %w", method, path, err)
	}
	return nil
}

func (a *ProxyCheapAdapter) doRaw(ctx context.Context, method, path string, payload any) ([]byte, error) {
	var bodyReader io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("proxy-cheap encode request: %w", err)
		}
		bodyReader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", proxyCheapUserAgent)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if a.apiKey != "" {
		req.Header.Set("X-Api-Key", a.apiKey)
	}
	if a.apiSecret != "" {
		req.Header.Set("X-Api-Secret", a.apiSecret)
	}

	resp, err := a.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}

	if softErr := parseProxyCheapSoftError(resp.StatusCode, rawBody, resp.Header.Get("Retry-After")); softErr != nil {
		return nil, softErr
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &proxyCheapAPIError{
			StatusCode: resp.StatusCode,
			Message:    extractProxyCheapErrorMessage(rawBody, resp.Status),
			RetryAfter: parseRetryAfterHeader(resp.Header.Get("Retry-After")),
		}
	}
	return rawBody, nil
}

func (a *ProxyCheapAdapter) mapOrderError(err error, serviceID, planID, target string, isRenew bool) (*CreateUpstreamOrderResp, error) {
	var apiErr *proxyCheapAPIError
	if !errors.As(err, &apiErr) {
		return nil, err
	}
	if apiErr.StatusCode >= 500 || apiErr.StatusCode == 0 {
		return nil, err
	}
	if apiErr.StatusCode == http.StatusTooManyRequests {
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    proxyCheapErrCodeRateLimited,
			ErrorMessage: apiErr.Message,
		}, nil
	}
	if apiErr.StatusCode == http.StatusUnauthorized || apiErr.StatusCode == http.StatusForbidden {
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    proxyCheapErrCodeUnauthorized,
			ErrorMessage: apiErr.Message,
		}, nil
	}
	if apiErr.StatusCode == http.StatusPaymentRequired ||
		apiErr.hasCode("INSUFFICIENT_BALANCE") ||
		strings.Contains(strings.ToLower(apiErr.Message), "insufficient") {
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    proxyCheapErrCodeInsufficient,
			ErrorMessage: apiErr.Message,
		}, nil
	}
	if apiErr.hasCode(proxyCheapErrInvalidCouponCode) {
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    proxyCheapErrCodeInvalidCoupon,
			ErrorMessage: apiErr.Message,
		}, nil
	}
	if apiErr.StatusCode == http.StatusUnprocessableEntity ||
		apiErr.hasAnyCode("NO_SUCH_REGION", "NO_SUCH_CITY", "NO_SUCH_ISP", "NOT_ALLOWED", "OUT_OF_STOCK") {
		logger.Warnw("proxy_cheap_order_rejected_422",
			"service_id", serviceID,
			"plan_id", planID,
			"target", target,
			"is_renew", isRenew,
			"codes", apiErr.Codes,
			"message", apiErr.Message,
		)
		code := proxyCheapErrCodeOutOfStock
		if isRenew {
			code = "renew_window_closed"
		}
		return &CreateUpstreamOrderResp{
			OK:           false,
			ErrorCode:    code,
			ErrorMessage: apiErr.Message,
		}, nil
	}
	return &CreateUpstreamOrderResp{
		OK:           false,
		ErrorCode:    proxyCheapErrCodeInvalidRequest,
		ErrorMessage: apiErr.Message,
	}, nil
}

type proxyCheapProxy struct {
	ID                flexString               `json:"id"`
	Status            string                   `json:"status"`
	NetworkType       string                   `json:"networkType"`
	ProxyType         string                   `json:"proxyType"`
	CountryCode       string                   `json:"countryCode"`
	Country           string                   `json:"country"`
	AutoExtendEnabled bool                     `json:"autoExtendEnabled"`
	CreatedAt         flexTime                 `json:"createdAt"`
	ExpiresAt         flexTime                 `json:"expiresAt"`
	Authentication    proxyCheapAuthentication `json:"authentication"`
	Connection        proxyCheapConnectionInfo `json:"connection"`
	Metadata          proxyCheapProxyMetadata  `json:"metadata"`
}

type proxyCheapAuthentication struct {
	Username       string   `json:"username"`
	Password       string   `json:"password"`
	Type           string   `json:"type"`
	WhitelistedIPs []string `json:"whitelistedIps"`
}

type proxyCheapConnectionInfo struct {
	ConnectIP  string     `json:"connectIp"`
	PublicIP   string     `json:"publicIp"`
	HTTPPort   flexString `json:"httpPort"`
	HTTPSPort  flexString `json:"httpsPort"`
	SOCKS5Port flexString `json:"socks5Port"`
}

type proxyCheapProxyMetadata struct {
	ISPName     string `json:"ispName"`
	CountryCode string `json:"countryCode"`
	City        string `json:"city"`
	Region      string `json:"region"`
}

func (p proxyCheapProxy) toStaticIPItem() StaticIPItem {
	activeProto := normalizeProxyCheapProtocol(p.ProxyType)
	httpPort := sanitizePortString(string(p.Connection.HTTPPort))
	httpsPort := sanitizePortString(string(p.Connection.HTTPSPort))
	socks5Port := sanitizePortString(string(p.Connection.SOCKS5Port))

	activePort := selectProxyCheapActivePort(activeProto, httpPort, httpsPort, socks5Port)
	var ports *StaticIPPorts
	portsMeta := make(map[string]string, 3)
	if httpPort != "" || httpsPort != "" || socks5Port != "" {
		ports = &StaticIPPorts{
			HTTP:   httpPort,
			HTTPS:  httpsPort,
			SOCKS5: socks5Port,
		}
		if httpPort != "" {
			portsMeta["http"] = httpPort
		}
		if httpsPort != "" {
			portsMeta["https"] = httpsPort
		}
		if socks5Port != "" {
			portsMeta["socks5"] = socks5Port
		}
	}

	host := strings.TrimSpace(p.Connection.ConnectIP)
	exitIP := strings.TrimSpace(p.Connection.PublicIP)
	if host == "" {
		host = exitIP
	}
	if exitIP == "" {
		exitIP = host
	}

	countryCode := strings.ToUpper(strings.TrimSpace(firstNonEmpty(p.CountryCode, p.Country, p.Metadata.CountryCode)))
	city := strings.TrimSpace(p.Metadata.City)
	ispName := strings.TrimSpace(p.Metadata.ISPName)
	authMode := normalizeProxyCheapAuthMode(p.Authentication)

	meta := jsonmap.JSON{
		"active_protocol": activeProto,
		"auth_mode":       authMode,
	}
	if len(portsMeta) > 0 {
		meta["ports"] = portsMeta
	}
	if nt := strings.TrimSpace(p.NetworkType); nt != "" {
		meta["network_type"] = nt
	}
	if ispName != "" {
		meta["isp_name"] = ispName
	}
	if region := strings.TrimSpace(p.Metadata.Region); region != "" {
		meta["region"] = region
	}

	return StaticIPItem{
		ExternalInstanceID: strings.TrimSpace(string(p.ID)),
		ProxyType:          normalizeProxyCheapNetworkType(p.NetworkType),
		CountryCode:        countryCode,
		CityCode:           city,
		CityName:           city,
		Host:               host,
		ExitIP:             exitIP,
		Port:               activePort,
		Username:           strings.TrimSpace(p.Authentication.Username),
		Password:           strings.TrimSpace(p.Authentication.Password),
		Protocol:           activeProto,
		AuthMode:           authMode,
		ISPName:            ispName,
		Ports:              ports,
		Status:             normalizeProxyCheapStatus(p.Status),
		ActivatedAt:        p.CreatedAt.Time,
		ExpireAt:           p.ExpiresAt.Time,
		ProviderMeta:       meta,
	}
}

func decodeProxyCheapProxyList(raw []byte) ([]proxyCheapProxy, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var list []proxyCheapProxy
		if err := json.Unmarshal(trimmed, &list); err != nil {
			return nil, fmt.Errorf("proxy-cheap decode proxy array: %w", err)
		}
		return list, nil
	}
	var wrapped struct {
		Proxies []proxyCheapProxy `json:"proxies"`
		Data    []proxyCheapProxy `json:"data"`
	}
	if err := json.Unmarshal(trimmed, &wrapped); err != nil {
		return nil, fmt.Errorf("proxy-cheap decode proxy wrapper: %w", err)
	}
	if wrapped.Proxies != nil {
		return wrapped.Proxies, nil
	}
	return wrapped.Data, nil
}

func decodeProxyCheapSingleProxy(raw []byte) (proxyCheapProxy, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return proxyCheapProxy{}, errors.New("empty proxy-cheap proxy response")
	}
	var direct proxyCheapProxy
	if err := json.Unmarshal(trimmed, &direct); err != nil {
		return proxyCheapProxy{}, fmt.Errorf("proxy-cheap decode proxy: %w", err)
	}
	if string(direct.ID) != "" || direct.ExpiresAt.Time != nil || direct.Connection.ConnectIP != "" || direct.Connection.PublicIP != "" {
		return direct, nil
	}
	var wrapped struct {
		Proxy *proxyCheapProxy `json:"proxy"`
	}
	if err := json.Unmarshal(trimmed, &wrapped); err == nil && wrapped.Proxy != nil {
		return *wrapped.Proxy, nil
	}
	return direct, nil
}

func parseProxyCheapSoftError(statusCode int, raw []byte, retryAfterHeader string) *proxyCheapAPIError {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return nil
	}
	rawErrors, exists := envelope["errors"]
	if !exists || len(bytes.TrimSpace(rawErrors)) == 0 {
		return nil
	}
	trimmedErr := bytes.TrimSpace(rawErrors)
	if string(trimmedErr) == "null" || string(trimmedErr) == "{}" || string(trimmedErr) == "[]" || string(trimmedErr) == `""` {
		return nil
	}
	var codes []string
	var messages []string
	collectProxyCheapErrors(trimmedErr, &codes, &messages)
	if len(codes) == 0 && len(messages) == 0 {
		if statusCode >= 200 && statusCode < 300 {
			return nil
		}
		messages = append(messages, string(trimmedErr))
	}
	msg := strings.Join(messages, "; ")
	if msg == "" {
		msg = strings.Join(codes, ", ")
	}
	return &proxyCheapAPIError{
		StatusCode: statusCode,
		Codes:      codes,
		Message:    msg,
		RetryAfter: parseRetryAfterHeader(retryAfterHeader),
	}
}

func collectProxyCheapErrors(raw json.RawMessage, codes *[]string, messages *[]string) {
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return
	}
	var walk func(v any)
	walk = func(v any) {
		switch typed := v.(type) {
		case map[string]any:
			if c, ok := typed["code"].(string); ok && strings.TrimSpace(c) != "" {
				*codes = append(*codes, strings.TrimSpace(c))
			}
			if m, ok := typed["message"].(string); ok && strings.TrimSpace(m) != "" {
				*messages = append(*messages, strings.TrimSpace(m))
			}
			for k, sub := range typed {
				if k == "code" || k == "message" {
					continue
				}
				walk(sub)
			}
		case []any:
			for _, elem := range typed {
				walk(elem)
			}
		case string:
			if s := strings.TrimSpace(typed); s != "" {
				*messages = append(*messages, s)
			}
		}
	}
	walk(parsed)
}

func extractProxyCheapErrorMessage(raw []byte, fallback string) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return fallback
	}
	var body map[string]any
	if err := json.Unmarshal(trimmed, &body); err == nil {
		for _, key := range []string{"message", "error", "detail"} {
			if s, ok := body[key].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	if len(trimmed) > 256 {
		return string(trimmed[:256])
	}
	return string(trimmed)
}

func parseRetryAfterHeader(val string) time.Duration {
	val = strings.TrimSpace(val)
	if val == "" {
		return 0
	}
	if secs, err := strconv.Atoi(val); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if ts, err := http.ParseTime(val); err == nil {
		if d := time.Until(ts); d > 0 {
			return d
		}
	}
	return 0
}

func isProxyCheapInvalidCoupon(err error) bool {
	var apiErr *proxyCheapAPIError
	return errors.As(err, &apiErr) && apiErr.hasCode(proxyCheapErrInvalidCouponCode)
}

func buildProxyCheapOffer(batch proxyCheapServicePlanBatch, loc proxyCheapLocationTarget, months int, price decimal.Decimal) StaticProxyOffer {
	meta := jsonmap.JSON{
		"offer_key":     fmt.Sprintf("pc:%s:%s:%s:%s:%dm", batch.serviceID, batch.planID, loc.countryCode, loc.cityID, months),
		"service_id":    batch.serviceID,
		"plan_id":       batch.planID,
		"service_tier":  batch.tier,
		"period_months": months,
	}
	if loc.region != "" {
		meta["region"] = loc.region
	}
	if loc.cityID != "" {
		meta["city"] = loc.cityID
	}
	if loc.hasExactStock {
		meta["stock_mode"] = "exact"
		meta["stock_quantity"] = loc.stockQty
	} else {
		meta["stock_mode"] = "status"
		meta["stock_status"] = "in_stock"
	}

	pkgName := fmt.Sprintf("%d Months", months)
	if months == 1 {
		pkgName = "1 Month"
	}

	return StaticProxyOffer{
		Product: StaticProxyProduct{
			ID:           fmt.Sprintf("pc:%s:%s:%s:%s", batch.serviceID, batch.planID, loc.countryCode, loc.cityID),
			ProxyType:    batch.proxyType,
			CountryCode:  loc.countryCode,
			CityCode:     loc.cityID,
			CityName:     loc.cityLabel,
			Protocol:     "http",
			Price:        price.Round(2).StringFixed(2),
			Currency:     "USD",
			ProviderMeta: meta,
		},
		Package: StaticProxyPackage{
			ID:           fmt.Sprintf("months:%d", months),
			Name:         pkgName,
			Type:         batch.proxyType,
			DurationDays: months * 30,
		},
		Mbps:       0,
		QuoteBasis: "package",
	}
}

func proxyCheapServiceToProxyType(serviceID string) string {
	switch strings.ToLower(strings.TrimSpace(serviceID)) {
	case staticippricing.ProxyCheapServiceDatacenterIPv4:
		return "datacenter"
	case staticippricing.ProxyCheapServiceDedicatedMobile:
		return "mobile"
	default:
		return "residential"
	}
}

func normalizeProxyCheapNetworkType(networkType string) string {
	upper := strings.ToUpper(strings.TrimSpace(networkType))
	switch {
	case strings.Contains(upper, "MOBILE"):
		return "mobile"
	case strings.Contains(upper, "DATACENTER") || strings.Contains(upper, "DC"):
		return "datacenter"
	default:
		return "residential"
	}
}

func normalizeProxyCheapProtocol(proxyType string) string {
	switch strings.ToLower(strings.TrimSpace(proxyType)) {
	case "socks5":
		return "socks5"
	case "https":
		return "https"
	default:
		return "http"
	}
}

func selectProxyCheapActivePort(protocol, httpPort, httpsPort, socks5Port string) string {
	switch protocol {
	case "socks5":
		return firstNonEmpty(socks5Port, httpPort, httpsPort)
	case "https":
		return firstNonEmpty(httpsPort, httpPort, socks5Port)
	default:
		return firstNonEmpty(httpPort, httpsPort, socks5Port)
	}
}

func normalizeProxyCheapAuthMode(auth proxyCheapAuthentication) string {
	lower := strings.ToLower(strings.TrimSpace(auth.Type))
	if strings.Contains(lower, "whitelist") {
		return "whitelist"
	}
	if len(auth.WhitelistedIPs) > 0 && strings.TrimSpace(auth.Username) == "" && strings.TrimSpace(auth.Password) == "" {
		return "whitelist"
	}
	return "userpass"
}

func normalizeProxyCheapStatus(status string) string {
	switch strings.ToUpper(strings.TrimSpace(status)) {
	case "ACTIVE":
		return constants.StaticIPStatusActive
	case "PENDING", "INITIATING":
		return constants.StaticIPStatusProvisioning
	case "EXPIRED":
		return constants.StaticIPStatusExpired
	case "CANCELED", "CANCELLED":
		return constants.StaticIPStatusFailed
	default:
		return constants.StaticIPStatusProvisioning
	}
}

func intersectPositiveMonths(configured []int, periods *proxyCheapPeriods) []int {
	if periods == nil || len(periods.Months) == 0 {
		out := make([]int, 0, len(configured))
		for _, m := range configured {
			if m > 0 {
				out = append(out, m)
			}
		}
		return out
	}
	allowed := make(map[int]struct{}, len(periods.Months))
	for _, m := range periods.Months {
		if m > 0 {
			allowed[m] = struct{}{}
		}
	}
	out := make([]int, 0, len(configured))
	for _, m := range configured {
		if _, ok := allowed[m]; ok {
			out = append(out, m)
		}
	}
	return out
}

func ensureOneMonthIncluded(months []int) []int {
	for _, m := range months {
		if m == 1 {
			return months
		}
	}
	out := make([]int, 0, len(months)+1)
	out = append(out, 1)
	out = append(out, months...)
	return out
}

func parseProxyCheapRenewOrderNo(orderNo string) (string, int64, error) {
	if len(orderNo) > proxyCheapMaxOrderNoLen {
		return "", 0, fmt.Errorf("invalid proxy-cheap renew order_no length: %d", len(orderNo))
	}
	rest := strings.TrimPrefix(orderNo, proxyCheapRenewOrderPrefix)
	idx := strings.LastIndex(rest, ":")
	if idx <= 0 || idx >= len(rest)-1 {
		return "", 0, fmt.Errorf("malformed proxy-cheap renew order_no: %q", orderNo)
	}
	proxyID := strings.TrimSpace(rest[:idx])
	minExpireUnix, err := strconv.ParseInt(strings.TrimSpace(rest[idx+1:]), 10, 64)
	if err != nil || proxyID == "" || minExpireUnix <= 0 {
		return "", 0, fmt.Errorf("invalid proxy-cheap renew order_no: %q", orderNo)
	}
	return proxyID, minExpireUnix, nil
}

func resolveProxyCheapMonths(spec jsonmap.JSON, providerPlanID string, durationDays int) int {
	if m := specInt(spec, "period_months"); m > 0 {
		return m
	}
	plan := strings.ToLower(strings.TrimSpace(providerPlanID))
	if strings.HasPrefix(plan, "months:") {
		if m, err := strconv.Atoi(strings.TrimPrefix(plan, "months:")); err == nil && m > 0 {
			return m
		}
	}
	if durationDays > 0 {
		m := durationDays / 30
		if m <= 0 {
			m = 1
		}
		return m
	}
	return 0
}

func specStringSlice(spec jsonmap.JSON, key string) []string {
	if len(spec) == 0 {
		return nil
	}
	raw, ok := spec[key]
	if !ok || raw == nil {
		return nil
	}
	switch typed := raw.(type) {
	case []string:
		return typed
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	default:
		return nil
	}
}

func parseSpecTime(raw any) (time.Time, bool) {
	switch v := raw.(type) {
	case time.Time:
		return v, !v.IsZero()
	case *time.Time:
		if v == nil || v.IsZero() {
			return time.Time{}, false
		}
		return *v, true
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return time.Time{}, false
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
			if ts, err := time.Parse(layout, s); err == nil {
				return ts, true
			}
		}
		if unixSec, err := strconv.ParseInt(s, 10, 64); err == nil && unixSec > 0 {
			return time.Unix(unixSec, 0).UTC(), true
		}
	case float64:
		if v > 0 {
			return time.Unix(int64(v), 0).UTC(), true
		}
	case int64:
		if v > 0 {
			return time.Unix(v, 0).UTC(), true
		}
	}
	return time.Time{}, false
}

func invalidProxyCheapResp(msg string) *CreateUpstreamOrderResp {
	return &CreateUpstreamOrderResp{
		OK:           false,
		ErrorCode:    proxyCheapErrCodeInvalidRequest,
		ErrorMessage: msg,
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
