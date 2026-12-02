package application

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/crypto"
	"github.com/dujiao-next/internal/logger"
	siteconnectioncontract "github.com/dujiao-next/internal/modules/siteconnection/contract"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/upstream"

	"github.com/shopspring/decimal"
)

// normalizeCategoryMarkups 清洗前端提交的分类加价：键必须是正整数的上游分类 ID，值必须是非负数，
// 其余条目直接丢弃。结果为空时返回 nil，避免库里留下空对象。
func normalizeCategoryMarkups(input map[string]float64) jsonmap.JSON {
	if len(input) == 0 {
		return nil
	}
	result := make(jsonmap.JSON, len(input))
	for key, percent := range input {
		id, err := strconv.ParseUint(strings.TrimSpace(key), 10, 64)
		if err != nil || id == 0 || percent < 0 {
			continue
		}
		result[strconv.FormatUint(id, 10)] = percent
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// categoryMarkupsEqual 比较两份分类加价是否相同（nil 与空视为相同）。
func categoryMarkupsEqual(a, b jsonmap.JSON) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}

// MarkupReapplier 在连接定价配置（汇率/加价/取整）变更后，按新配置重算该连接已映射商品的本地售价。
// 由 Catalog Mapping 应用服务实现，通过 setter 注入以避免与本服务的循环依赖。
type MarkupReapplier interface {
	ReapplyMarkup(connectionID uint) (int, error)
	// ReapplyMarkupLocal 只用本地已知数据重算，不访问上游，供保存请求这种必须快速返回的路径使用。
	ReapplyMarkupLocal(connectionID uint) (int, error)
}

// CurrencyProvider 读取站点默认币种，用于校验美元计价上游连接的汇率。
type CurrencyProvider interface {
	GetSiteCurrency(defaultValue string) (string, error)
}

// LowBalanceAlert 描述上游连接余额低于告警阈值时的通知数据。
type LowBalanceAlert struct {
	ConnectionID   uint
	ConnectionName string
	Protocol       string
	Balance        decimal.Decimal
	Currency       string
	Threshold      decimal.Decimal
}

// AlertNotifier 发送上游连接低余额异常告警。
type AlertNotifier interface {
	NotifyLowBalance(alert LowBalanceAlert) error
}

const lowBalanceAlertCooldown = 6 * time.Hour

// Service 对接连接服务。
type Service struct {
	connRepo         siteconnectioncontract.Repository
	encryptKey       []byte
	uploadsDir       string
	markupReapplier  MarkupReapplier
	currencyProvider CurrencyProvider
	alertNotifier    AlertNotifier
}

// NewService 创建连接服务。
func NewService(connRepo siteconnectioncontract.Repository, appSecretKey, uploadsDir string) *Service {
	return &Service{
		connRepo:   connRepo,
		encryptKey: crypto.DeriveKey(appSecretKey),
		uploadsDir: uploadsDir,
	}
}

// SetMarkupReapplier 注入定价重算器（容器装配时调用）。
func (s *Service) SetMarkupReapplier(r MarkupReapplier) {
	s.markupReapplier = r
}

// SetCurrencyProvider 注入站点币种读取器（容器装配时调用）。
func (s *Service) SetCurrencyProvider(p CurrencyProvider) {
	s.currencyProvider = p
}

// SetAlertNotifier 注入上游连接低余额告警通知器（容器装配时调用）。
func (s *Service) SetAlertNotifier(n AlertNotifier) {
	s.alertNotifier = n
}

// Create 创建连接
func (s *Service) Create(input CreateInput) (*siteconnectiondomain.Connection, error) {
	protocol := strings.TrimSpace(input.Protocol)
	if protocol == "" {
		protocol = constants.ConnectionProtocolDujiaoNext
	}
	if !isSupportedProtocol(protocol) {
		return nil, siteconnectioncontract.ErrInvalid
	}
	baseURL := strings.TrimSpace(input.BaseURL)
	if baseURL == "" && protocol == constants.ConnectionProtocolIPDeep {
		baseURL = upstream.DefaultIPDeepBaseURL
	}
	if strings.TrimSpace(input.Name) == "" || baseURL == "" {
		return nil, siteconnectioncontract.ErrInvalid
	}
	if strings.TrimSpace(input.ApiKey) == "" || strings.TrimSpace(input.ApiSecret) == "" {
		return nil, siteconnectioncontract.ErrInvalid
	}
	if err := validateExtraConfig(input.ExtraConfig); err != nil {
		return nil, err
	}

	var exchangeRate decimal.Decimal
	if protocol == constants.ConnectionProtocolIPDeep {
		if input.ExchangeRate <= 0 || math.IsNaN(input.ExchangeRate) || math.IsInf(input.ExchangeRate, 0) {
			return nil, siteconnectioncontract.ErrInvalidExchangeRate
		}
		exchangeRate = decimal.NewFromFloat(input.ExchangeRate)
		if err := s.validateIPDeepExchangeRate(exchangeRate); err != nil {
			return nil, err
		}
	} else {
		exchangeRate = s.normalizeExchangeRate(input.ExchangeRate)
	}

	lowBalanceThreshold := decimal.Zero
	if input.LowBalanceThreshold != nil {
		if *input.LowBalanceThreshold < 0 || math.IsNaN(*input.LowBalanceThreshold) || math.IsInf(*input.LowBalanceThreshold, 0) {
			return nil, siteconnectioncontract.ErrInvalid
		}
		lowBalanceThreshold = decimal.NewFromFloat(*input.LowBalanceThreshold)
	}

	encryptedSecret, err := crypto.Encrypt(s.encryptKey, input.ApiSecret)
	if err != nil {
		return nil, err
	}

	retryMax := input.RetryMax
	if retryMax <= 0 {
		retryMax = 5
	}
	retryIntervals := strings.TrimSpace(input.RetryIntervals)
	if retryIntervals == "" {
		retryIntervals = "[30,60,300]"
	}

	roundingMode := strings.TrimSpace(input.PriceRoundingMode)
	if roundingMode == "" {
		roundingMode = "none"
	}

	allowNewPurchase := true
	if input.AllowNewPurchase != nil {
		allowNewPurchase = *input.AllowNewPurchase
	}
	allowRenew := true
	if input.AllowRenew != nil {
		allowRenew = *input.AllowRenew
	}

	conn := &siteconnectiondomain.Connection{
		Name:                strings.TrimSpace(input.Name),
		BaseURL:             strings.TrimRight(baseURL, "/"),
		ApiKey:              strings.TrimSpace(input.ApiKey),
		ApiSecret:           encryptedSecret,
		Protocol:            protocol,
		CallbackURL:         strings.TrimSpace(input.CallbackURL),
		Status:              constants.ConnectionStatusPending,
		LowBalanceThreshold: lowBalanceThreshold,
		RetryMax:            retryMax,
		RetryIntervals:      retryIntervals,
		ExchangeRate:        exchangeRate,
		PriceMarkupPercent:  decimal.NewFromFloat(input.PriceMarkupPercent),
		PriceRoundingMode:   roundingMode,
		CategoryMarkups:     normalizeCategoryMarkups(input.CategoryMarkups),
		AutoSyncPrice:       input.AutoSyncPrice,
		AllowNewPurchase:    allowNewPurchase,
		AllowRenew:          allowRenew,
		ExtraConfig:         input.ExtraConfig,
	}

	if err := s.connRepo.Create(conn); err != nil {
		return nil, err
	}
	return conn, nil
}

// Update 更新连接
func (s *Service) Update(id uint, input UpdateInput) (*siteconnectiondomain.Connection, error) {
	conn, err := s.connRepo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if conn == nil {
		return nil, siteconnectioncontract.ErrNotFound
	}

	// 记录定价配置旧值，用于判断本次保存是否需要重算已映射商品的本地售价。
	prevExchangeRate := conn.ExchangeRate
	prevMarkupPercent := conn.PriceMarkupPercent
	prevRoundingMode := conn.PriceRoundingMode
	prevCategoryMarkups := conn.CategoryMarkups

	if strings.TrimSpace(input.Name) != "" {
		conn.Name = strings.TrimSpace(input.Name)
	}
	if strings.TrimSpace(input.BaseURL) != "" {
		conn.BaseURL = strings.TrimRight(strings.TrimSpace(input.BaseURL), "/")
	}
	if strings.TrimSpace(input.ApiKey) != "" {
		conn.ApiKey = strings.TrimSpace(input.ApiKey)
	}
	if strings.TrimSpace(input.ApiSecret) != "" {
		encrypted, err := crypto.Encrypt(s.encryptKey, input.ApiSecret)
		if err != nil {
			return nil, err
		}
		conn.ApiSecret = encrypted
	}
	if strings.TrimSpace(input.Protocol) != "" {
		protocol := strings.TrimSpace(input.Protocol)
		if !isSupportedProtocol(protocol) {
			return nil, siteconnectioncontract.ErrInvalid
		}
		conn.Protocol = protocol
	}
	if input.CallbackURL != "" {
		conn.CallbackURL = strings.TrimSpace(input.CallbackURL)
	}
	if input.RetryMax > 0 {
		conn.RetryMax = input.RetryMax
	}
	if strings.TrimSpace(input.RetryIntervals) != "" {
		conn.RetryIntervals = strings.TrimSpace(input.RetryIntervals)
	}
	if input.ExchangeRate != nil {
		if conn.Protocol == constants.ConnectionProtocolIPDeep {
			if *input.ExchangeRate <= 0 || math.IsNaN(*input.ExchangeRate) || math.IsInf(*input.ExchangeRate, 0) {
				return nil, siteconnectioncontract.ErrInvalidExchangeRate
			}
			conn.ExchangeRate = decimal.NewFromFloat(*input.ExchangeRate)
		} else {
			conn.ExchangeRate = s.normalizeExchangeRate(*input.ExchangeRate)
		}
	}
	if conn.Protocol == constants.ConnectionProtocolIPDeep {
		if err := s.validateIPDeepExchangeRate(conn.ExchangeRate); err != nil {
			return nil, err
		}
	}
	if input.LowBalanceThreshold != nil {
		if *input.LowBalanceThreshold < 0 || math.IsNaN(*input.LowBalanceThreshold) || math.IsInf(*input.LowBalanceThreshold, 0) {
			return nil, siteconnectioncontract.ErrInvalid
		}
		conn.LowBalanceThreshold = decimal.NewFromFloat(*input.LowBalanceThreshold)
	}
	if input.PriceMarkupPercent != nil {
		conn.PriceMarkupPercent = decimal.NewFromFloat(*input.PriceMarkupPercent)
	}
	if input.PriceRoundingMode != nil {
		mode := strings.TrimSpace(*input.PriceRoundingMode)
		if mode == "" {
			mode = "none"
		}
		conn.PriceRoundingMode = mode
	}
	if input.CategoryMarkups != nil {
		conn.CategoryMarkups = normalizeCategoryMarkups(input.CategoryMarkups)
	}
	if input.AutoSyncPrice != nil {
		conn.AutoSyncPrice = *input.AutoSyncPrice
	}
	if input.AllowNewPurchase != nil {
		conn.AllowNewPurchase = *input.AllowNewPurchase
	}
	if input.AllowRenew != nil {
		conn.AllowRenew = *input.AllowRenew
	}
	if input.ExtraConfig != nil {
		if err := validateExtraConfig(input.ExtraConfig); err != nil {
			return nil, err
		}
		conn.ExtraConfig = input.ExtraConfig
	}

	if err := s.connRepo.Update(conn); err != nil {
		return nil, err
	}

	// 定价配置（汇率/加价/取整）发生实际变化时，自动重算该连接已映射商品的本地售价，
	// 避免「改了汇率但已有商品价格不联动」。重算为尽力而为：失败不影响连接保存本身，
	// 仅记录告警，用户仍可通过「重新应用加价」手动补救。
	priceConfigChanged := !conn.ExchangeRate.Equal(prevExchangeRate) ||
		!conn.PriceMarkupPercent.Equal(prevMarkupPercent) ||
		conn.PriceRoundingMode != prevRoundingMode ||
		!categoryMarkupsEqual(conn.CategoryMarkups, prevCategoryMarkups)
	if priceConfigChanged && s.markupReapplier != nil {
		// 保存请求里只能用本地数据重算：完整重算要拉上游全部商品和分类树，
		// 最长可到 5 分钟，会把保存请求拖到反向代理超时、价格只改一半。
		// 需要补齐分类 ID 的场景留给「重新应用加价」按钮。
		if _, err := s.markupReapplier.ReapplyMarkupLocal(conn.ID); err != nil {
			logger.Warnw("reapply_markup_after_connection_update_failed",
				"connection_id", conn.ID, "error", err)
		}
	}

	return conn, nil
}

// Delete 删除连接
func (s *Service) Delete(id uint) error {
	conn, err := s.connRepo.GetByID(id)
	if err != nil {
		return err
	}
	if conn == nil {
		return siteconnectioncontract.ErrNotFound
	}
	return s.connRepo.Delete(id)
}

// GetByID 获取连接
func (s *Service) GetByID(id uint) (*siteconnectiondomain.Connection, error) {
	return s.connRepo.GetByID(id)
}

// List 列表查询
func (s *Service) List(filter siteconnectioncontract.ListFilter) ([]siteconnectiondomain.Connection, int64, error) {
	return s.connRepo.List(filter)
}

// SetStatus 设置连接状态
func (s *Service) SetStatus(id uint, status string) error {
	conn, err := s.connRepo.GetByID(id)
	if err != nil {
		return err
	}
	if conn == nil {
		return siteconnectioncontract.ErrNotFound
	}
	conn.Status = status
	return s.connRepo.Update(conn)
}

// Ping 测试连接
func (s *Service) Ping(id uint) (*PingResult, error) {
	conn, err := s.connRepo.GetByID(id)
	if err != nil {
		return nil, err
	}
	if conn == nil {
		return nil, siteconnectioncontract.ErrNotFound
	}

	// 解密 secret
	decrypted, err := s.decryptSecret(conn)
	if err != nil {
		return nil, err
	}

	adapter, err := upstream.NewAdapter(&siteconnectiondomain.Connection{
		BaseURL:     conn.BaseURL,
		ApiKey:      conn.ApiKey,
		ApiSecret:   decrypted,
		Protocol:    conn.Protocol,
		ExtraConfig: conn.ExtraConfig,
	}, s.uploadsDir)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	result, pingErr := adapter.Ping(ctx)
	now := time.Now()
	conn.LastPingAt = &now
	conn.LastPingOK = pingErr == nil

	if pingErr == nil && conn.Status == constants.ConnectionStatusPending {
		conn.Status = constants.ConnectionStatusActive
	}
	if pingErr == nil && result != nil && strings.TrimSpace(result.Balance) != "" {
		if parsed, parseErr := decimal.NewFromString(strings.TrimSpace(result.Balance)); parseErr == nil {
			conn.LastBalance = &parsed
			conn.LastBalanceCurrency = strings.TrimSpace(result.Currency)
			conn.LastBalanceSyncedAt = &now
		}
	}

	_ = s.connRepo.Update(conn)

	if pingErr != nil {
		return nil, pingErr
	}
	if result == nil {
		return nil, nil
	}
	return &PingResult{
		SiteName:        result.SiteName,
		ProtocolVersion: result.ProtocolVersion,
		UserID:          result.UserID,
		Balance:         result.Balance,
		Currency:        result.Currency,
		MemberLevel:     result.MemberLevel,
	}, nil
}

// GetAdapter 获取连接的适配器（解密 secret 后构建）
func (s *Service) GetAdapter(conn *siteconnectiondomain.Connection) (upstream.Adapter, error) {
	decrypted, err := s.decryptSecret(conn)
	if err != nil {
		return nil, err
	}

	return upstream.NewAdapter(&siteconnectiondomain.Connection{
		BaseURL:     conn.BaseURL,
		ApiKey:      conn.ApiKey,
		ApiSecret:   decrypted,
		Protocol:    conn.Protocol,
		ExtraConfig: conn.ExtraConfig,
	}, s.uploadsDir)
}

func (s *Service) decryptSecret(conn *siteconnectiondomain.Connection) (string, error) {
	return crypto.Decrypt(s.encryptKey, conn.ApiSecret)
}

// DecryptSecret 解密加密后的 api_secret（公开方法，用于回调签名验证）
func (s *Service) DecryptSecret(encrypted string) (string, error) {
	return crypto.Decrypt(s.encryptKey, encrypted)
}

// CheckBalancesAndAlert 巡检活跃上游连接余额，低于告警阈值且不在冷却期时触发异常告警。
func (s *Service) CheckBalancesAndAlert(ctx context.Context) (checked int, alerted int, err error) {
	conns, err := s.connRepo.ListActive()
	if err != nil {
		return 0, 0, err
	}
	for i := range conns {
		if ctx != nil && ctx.Err() != nil {
			return checked, alerted, ctx.Err()
		}
		conn := conns[i]
		if !conn.LowBalanceThreshold.GreaterThan(decimal.Zero) && conn.Protocol != constants.ConnectionProtocolIPDeep {
			continue
		}
		checked++
		if _, pingErr := s.Ping(conn.ID); pingErr != nil {
			logger.Warnw("site_connection_balance_check_ping_failed",
				"connection_id", conn.ID,
				"connection_name", conn.Name,
				"protocol", conn.Protocol,
				"error", pingErr,
			)
			continue
		}
		fresh, getErr := s.connRepo.GetByID(conn.ID)
		if getErr != nil || fresh == nil {
			continue
		}
		if fresh.LastBalance == nil || !fresh.LowBalanceThreshold.GreaterThan(decimal.Zero) || !fresh.LastBalance.LessThan(fresh.LowBalanceThreshold) {
			continue
		}
		now := time.Now()
		if fresh.LastBalanceAlertAt != nil && now.Sub(*fresh.LastBalanceAlertAt) < lowBalanceAlertCooldown {
			continue
		}
		if s.alertNotifier == nil {
			continue
		}
		if notifyErr := s.alertNotifier.NotifyLowBalance(LowBalanceAlert{
			ConnectionID:   fresh.ID,
			ConnectionName: fresh.Name,
			Protocol:       fresh.Protocol,
			Balance:        *fresh.LastBalance,
			Currency:       fresh.LastBalanceCurrency,
			Threshold:      fresh.LowBalanceThreshold,
		}); notifyErr != nil {
			logger.Warnw("site_connection_low_balance_alert_failed",
				"connection_id", fresh.ID,
				"connection_name", fresh.Name,
				"error", notifyErr,
			)
			continue
		}
		fresh.LastBalanceAlertAt = &now
		if updateErr := s.connRepo.Update(fresh); updateErr != nil {
			logger.Warnw("site_connection_low_balance_alert_timestamp_update_failed",
				"connection_id", fresh.ID,
				"error", updateErr,
			)
		}
		alerted++
	}
	return checked, alerted, nil
}

func (s *Service) validateIPDeepExchangeRate(rate decimal.Decimal) error {
	if !rate.GreaterThan(decimal.Zero) {
		return siteconnectioncontract.ErrInvalidExchangeRate
	}
	if s.currencyProvider == nil {
		return nil
	}
	currency, err := s.currencyProvider.GetSiteCurrency("CNY")
	if err != nil {
		currency = "CNY"
	}
	if strings.ToUpper(strings.TrimSpace(currency)) != "USD" && rate.Equal(decimal.NewFromInt(1)) {
		return siteconnectioncontract.ErrInvalidExchangeRate
	}
	return nil
}

// normalizeExchangeRate 规范化汇率值，<=0 时返回 1
func (s *Service) normalizeExchangeRate(rate float64) decimal.Decimal {
	if rate <= 0 {
		return decimal.NewFromInt(1)
	}
	return decimal.NewFromFloat(rate)
}

func isSupportedProtocol(protocol string) bool {
	switch protocol {
	case constants.ConnectionProtocolDujiaoNext, constants.ConnectionProtocolIPDeep:
		return true
	default:
		return false
	}
}

func validateExtraConfig(extra jsonmap.JSON) error {
	if len(extra) == 0 {
		return nil
	}
	rawPricing, exists := extra["static_ip_pricing"]
	if !exists || rawPricing == nil {
		return nil
	}
	pricingMap, ok := extractExtraConfigMap(rawPricing)
	if !ok {
		return siteconnectioncontract.ErrInvalid
	}

	if raw, ok := pricingMap["min_margin_percent"]; ok && raw != nil {
		val, parsed := parsePricingDecimal(raw)
		if !parsed || val.LessThan(decimal.Zero) {
			return siteconnectioncontract.ErrInvalid
		}
	}
	if raw, ok := pricingMap["base_bandwidth_mbps"]; ok && raw != nil {
		val, parsed := parsePricingInt(raw)
		if !parsed || val <= 0 {
			return siteconnectioncontract.ErrInvalid
		}
	}
	if raw, ok := pricingMap["bandwidth_step_mbps"]; ok && raw != nil {
		val, parsed := parsePricingInt(raw)
		if !parsed || val < 0 {
			return siteconnectioncontract.ErrInvalid
		}
	}
	if raw, ok := pricingMap["bandwidth_step_upstream_price"]; ok && raw != nil {
		val, parsed := parsePricingDecimal(raw)
		if !parsed || val.LessThan(decimal.Zero) {
			return siteconnectioncontract.ErrInvalid
		}
	}
	if raw, ok := pricingMap["duration_multipliers"]; ok && raw != nil {
		mults, parsedMap := extractExtraConfigMap(raw)
		if !parsedMap {
			return siteconnectioncontract.ErrInvalid
		}
		for k, v := range mults {
			trimmedKey := strings.TrimSpace(k)
			days, err := strconv.Atoi(trimmedKey)
			if err != nil || days <= 0 || strconv.Itoa(days) != trimmedKey {
				return siteconnectioncontract.ErrInvalid
			}
			mult, parsedVal := parsePricingDecimal(v)
			if !parsedVal || !mult.GreaterThan(decimal.Zero) {
				return siteconnectioncontract.ErrInvalid
			}
		}
	}
	return nil
}

func extractExtraConfigMap(raw any) (map[string]any, bool) {
	switch v := raw.(type) {
	case map[string]any:
		return v, true
	case jsonmap.JSON:
		return map[string]any(v), true
	case map[string]float64:
		out := make(map[string]any, len(v))
		for k, val := range v {
			out[k] = val
		}
		return out, true
	default:
		return nil, false
	}
}

func parsePricingDecimal(raw any) (decimal.Decimal, bool) {
	switch v := raw.(type) {
	case decimal.Decimal:
		return v, true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return decimal.Zero, false
		}
		return decimal.NewFromFloat(v), true
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return decimal.Zero, false
		}
		return decimal.NewFromFloat(f), true
	case int:
		return decimal.NewFromInt(int64(v)), true
	case int64:
		return decimal.NewFromInt(v), true
	case int32:
		return decimal.NewFromInt(int64(v)), true
	case uint:
		return decimal.NewFromUint64(uint64(v)), true
	case uint64:
		return decimal.NewFromUint64(v), true
	case uint32:
		return decimal.NewFromUint64(uint64(v)), true
	case json.Number:
		d, err := decimal.NewFromString(strings.TrimSpace(v.String()))
		return d, err == nil
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return decimal.Zero, false
		}
		d, err := decimal.NewFromString(trimmed)
		return d, err == nil
	default:
		return decimal.Zero, false
	}
}

func parsePricingInt(raw any) (int64, bool) {
	switch v := raw.(type) {
	case int:
		return int64(v), true
	case int64:
		return v, true
	case int32:
		return int64(v), true
	case uint:
		if uint64(v) > math.MaxInt64 {
			return 0, false
		}
		return int64(v), true
	case uint64:
		if v > math.MaxInt64 {
			return 0, false
		}
		return int64(v), true
	case uint32:
		return int64(v), true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v || v < math.MinInt64 || v > math.MaxInt64 {
			return 0, false
		}
		return int64(v), true
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) || math.Trunc(f) != f {
			return 0, false
		}
		return int64(f), true
	case json.Number:
		n, err := strconv.ParseInt(strings.TrimSpace(v.String()), 10, 64)
		return n, err == nil
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return 0, false
		}
		n, err := strconv.ParseInt(trimmed, 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}
