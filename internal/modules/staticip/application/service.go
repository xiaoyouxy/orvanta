package application

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dujiao-next/internal/constants"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

const (
	defaultManualRenewCutoffHours = 12
	maxManualNoteRunes            = 255
	maxManualBatchImportLines     = 2000
)

// Options 声明 staticip 应用服务所需的全部依赖端口。
type Options struct {
	Instances          staticipcontract.InstanceRepository
	RenewPlans         staticipcontract.RenewPlanRepository
	Bindings           staticipcontract.BindingStore
	ProviderGateway    staticipcontract.ProviderGateway
	OrderReader        staticipcontract.OrderReader
	CurrencyProvider   staticipcontract.CurrencyProvider
	ManualConfig       staticipcontract.ManualConfigReader
	ManualTemplates    staticipcontract.ManualTemplateRepository
	ManualInstances    staticipcontract.ManualInstanceRepository
	ManualRenewals     staticipcontract.ManualRenewalRepository
	DeliveryNotifier   staticipcontract.ManualRenewalDeliveryNotifier
	Operations         staticipcontract.OperationRepository
	OrderCreator       staticipcontract.RenewOrderCreator
	ExpiryNotifier     staticipcontract.ExpiryNotifier
	PeriodicLock       staticipcontract.PeriodicLock
	ExpiryScanPageSize int
}

// Service 编排静态 IP 选品、SKU 绑定与方案 2A 定价、首购交付落库、续费下单与履约、到期扫描及用户/后台实例查询与同步。
type Service struct {
	instances           staticipcontract.InstanceRepository
	renewPlans          staticipcontract.RenewPlanRepository
	bindings            staticipcontract.BindingStore
	providerGateway     staticipcontract.ProviderGateway
	orderReader         staticipcontract.OrderReader
	currencyProvider    staticipcontract.CurrencyProvider
	manualConfig        staticipcontract.ManualConfigReader
	manualTemplates     staticipcontract.ManualTemplateRepository
	manualInstances     staticipcontract.ManualInstanceRepository
	manualRenewals      staticipcontract.ManualRenewalRepository
	deliveryNotifier    staticipcontract.ManualRenewalDeliveryNotifier
	operations          staticipcontract.OperationRepository
	orderCreator        staticipcontract.RenewOrderCreator
	expiryNotifier      staticipcontract.ExpiryNotifier
	periodicLock        staticipcontract.PeriodicLock
	expiryScanPageSize  int
	passwordResetGuards sync.Map
}

var (
	_ procurementcontract.FulfillmentHook   = (*Service)(nil)
	_ procurementcontract.OperationResolver = (*Service)(nil)
)

// NewService 创建 staticip 应用服务。
func NewService(opts Options) *Service {
	if opts.Instances == nil || opts.RenewPlans == nil || opts.Bindings == nil || opts.ProviderGateway == nil || opts.OrderReader == nil {
		panic("staticip service: required dependency is nil")
	}
	manualTemplates := opts.ManualTemplates
	if manualTemplates == nil {
		if repo, ok := opts.Instances.(staticipcontract.ManualTemplateRepository); ok {
			manualTemplates = repo
		}
	}
	manualInstances := opts.ManualInstances
	if manualInstances == nil {
		if repo, ok := opts.Instances.(staticipcontract.ManualInstanceRepository); ok {
			manualInstances = repo
		}
	}
	manualRenewals := opts.ManualRenewals
	if manualRenewals == nil {
		if repo, ok := opts.Instances.(staticipcontract.ManualRenewalRepository); ok {
			manualRenewals = repo
		}
	}
	return &Service{
		instances:          opts.Instances,
		renewPlans:         opts.RenewPlans,
		bindings:           opts.Bindings,
		providerGateway:    opts.ProviderGateway,
		orderReader:        opts.OrderReader,
		currencyProvider:   opts.CurrencyProvider,
		manualConfig:       opts.ManualConfig,
		manualTemplates:    manualTemplates,
		manualInstances:    manualInstances,
		manualRenewals:     manualRenewals,
		deliveryNotifier:   opts.DeliveryNotifier,
		operations:         opts.Operations,
		orderCreator:       opts.OrderCreator,
		expiryNotifier:     opts.ExpiryNotifier,
		periodicLock:       opts.PeriodicLock,
		expiryScanPageSize: opts.ExpiryScanPageSize,
	}
}

// SetDeliveryNotifier 注入人工续费确认完成后的交付通知器（解决容器构造顺序依赖）。
func (s *Service) SetDeliveryNotifier(notifier staticipcontract.ManualRenewalDeliveryNotifier) {
	if s == nil {
		return
	}
	s.deliveryNotifier = notifier
}

func (s *Service) resolveSiteCurrency() string {
	if s.currencyProvider == nil {
		return constants.SiteCurrencyDefault
	}
	currency, err := s.currencyProvider.GetSiteCurrency(constants.SiteCurrencyDefault)
	if err != nil || currency == "" {
		return constants.SiteCurrencyDefault
	}
	return currency
}

func (s *Service) manualRenewCutoffHours() int {
	if s == nil || s.manualConfig == nil {
		return defaultManualRenewCutoffHours
	}
	hours := s.manualConfig.GetManualRenewCutoffHours()
	if hours < 0 {
		return 0
	}
	return hours
}

func computeManualInstanceStatus(expireAt time.Time, assigned bool, now time.Time) string {
	expireUTC := expireAt.UTC()
	nowUTC := now.UTC()
	if !expireUTC.After(nowUTC) {
		return constants.StaticIPStatusExpired
	}
	if !assigned {
		return constants.StaticIPStatusInStock
	}
	if expireUTC.Sub(nowUTC) <= expiryWindowDuration {
		return constants.StaticIPStatusExpiringSoon
	}
	return constants.StaticIPStatusActive
}

func computeManualRenewCutoffAt(expireAt *time.Time, cutoffHours int) *time.Time {
	if expireAt == nil || expireAt.IsZero() {
		return nil
	}
	if cutoffHours < 0 {
		cutoffHours = 0
	}
	cutoff := expireAt.UTC().Add(-time.Duration(cutoffHours) * time.Hour)
	return &cutoff
}

// ListManualTemplates 返回自有静态 IP 续费模板列表。
func (s *Service) ListManualTemplates(activeOnly bool) ([]domain.ManualRenewTemplate, error) {
	if s.manualTemplates == nil {
		return []domain.ManualRenewTemplate{}, nil
	}
	items, err := s.manualTemplates.ListManualTemplates(activeOnly)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []domain.ManualRenewTemplate{}, nil
	}
	return items, nil
}

// CreateManualTemplate 创建自有静态 IP 续费模板及周期方案。
func (s *Service) CreateManualTemplate(input staticipcontract.SaveManualTemplateInput) (*domain.ManualRenewTemplate, error) {
	if s.manualTemplates == nil {
		return nil, staticipcontract.ErrInvalidInput
	}
	tpl, err := s.buildManualTemplateFromInput(0, input)
	if err != nil {
		return nil, err
	}
	if err := s.manualTemplates.CreateManualTemplate(tpl); err != nil {
		return nil, err
	}
	return tpl, nil
}

// UpdateManualTemplate 更新自有静态 IP 续费模板与周期方案。
func (s *Service) UpdateManualTemplate(id uint, input staticipcontract.SaveManualTemplateInput) (*domain.ManualRenewTemplate, error) {
	if s.manualTemplates == nil || id == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	tpl, err := s.buildManualTemplateFromInput(id, input)
	if err != nil {
		return nil, err
	}
	if err := s.manualTemplates.UpdateManualTemplate(tpl); err != nil {
		return nil, err
	}
	return tpl, nil
}

// DeleteManualTemplate 删除未被未释放自有静态 IP 引用的续费模板。
func (s *Service) DeleteManualTemplate(id uint) error {
	if s.manualTemplates == nil || id == 0 {
		return staticipcontract.ErrInvalidInput
	}
	return s.manualTemplates.DeleteManualTemplate(id, time.Now().UTC())
}

func (s *Service) buildManualTemplateFromInput(id uint, input staticipcontract.SaveManualTemplateInput) (*domain.ManualRenewTemplate, error) {
	name := strings.TrimSpace(input.Name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return nil, staticipcontract.ErrInvalidInput
	}
	remark := strings.TrimSpace(input.Remark)
	if utf8.RuneCountInString(remark) > maxManualNoteRunes {
		return nil, staticipcontract.ErrInvalidInput
	}
	currency := strings.ToUpper(strings.TrimSpace(input.Currency))
	if currency == "" {
		currency = s.resolveSiteCurrency()
	}
	if len(currency) > 16 {
		return nil, staticipcontract.ErrInvalidInput
	}
	isActive := true
	if input.IsActive != nil {
		isActive = *input.IsActive
	}
	if len(input.Plans) == 0 {
		return nil, staticipcontract.ErrInvalidRenewPlan
	}
	plans := make([]domain.ManualRenewTemplatePlan, 0, len(input.Plans))
	seenPlanIDs := make(map[uint]struct{}, len(input.Plans))
	for _, p := range input.Plans {
		planName := strings.TrimSpace(p.Name)
		if planName == "" || utf8.RuneCountInString(planName) > 120 {
			return nil, staticipcontract.ErrInvalidRenewPlan
		}
		roundedPrice := p.PriceAmount.Round(2)
		if p.DurationDays <= 0 || !roundedPrice.GreaterThan(decimal.Zero) {
			return nil, staticipcontract.ErrInvalidRenewPlan
		}
		if p.ID > 0 {
			if _, dup := seenPlanIDs[p.ID]; dup {
				return nil, staticipcontract.ErrInvalidRenewPlan
			}
			seenPlanIDs[p.ID] = struct{}{}
		}
		planActive := true
		if p.IsActive != nil {
			planActive = *p.IsActive
		}
		plans = append(plans, domain.ManualRenewTemplatePlan{
			ID:           p.ID,
			TemplateID:   id,
			Name:         planName,
			DurationDays: p.DurationDays,
			PriceAmount:  money.FromDecimal(roundedPrice),
			IsActive:     planActive,
			SortOrder:    p.SortOrder,
		})
	}
	return &domain.ManualRenewTemplate{
		ID:        id,
		Name:      name,
		Currency:  currency,
		IsActive:  isActive,
		SortOrder: input.SortOrder,
		Remark:    remark,
		Plans:     plans,
	}, nil
}

// CreateManualInstance 后台单条录入自有静态 IP，可选在录入时原子指派给注册会员。
func (s *Service) CreateManualInstance(input staticipcontract.CreateManualInstanceInput) (*domain.AdminInstanceView, error) {
	if s.manualInstances == nil {
		return nil, staticipcontract.ErrInvalidInput
	}
	host := normalizeManualHost(input.Host)
	port, portOK := canonicalizeTCPPort(input.Port)
	protocol := strings.ToLower(strings.TrimSpace(input.Protocol))
	if host == "" || !portOK || protocol == "" || input.ExpireAt.IsZero() {
		return nil, staticipcontract.ErrInvalidInput
	}
	adminNote := strings.TrimSpace(input.AdminNote)
	if utf8.RuneCountInString(adminNote) > maxManualNoteRunes {
		return nil, staticipcontract.ErrInvalidInput
	}
	if input.ManualTemplateID > 0 {
		if err := s.ensureManualTemplateExists(input.ManualTemplateID); err != nil {
			return nil, err
		}
	}
	customPlans, err := s.normalizeCustomRenewPlans(input.CustomRenewPlans)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	expireUTC := input.ExpireAt.UTC()
	var activatedAt *time.Time
	assigned := input.UserID > 0
	if assigned {
		exists, err := s.manualInstances.UserExists(input.UserID)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, staticipcontract.ErrManualUserNotFound
		}
		if !expireUTC.After(now) {
			return nil, staticipcontract.ErrManualInstanceExpired
		}
		activatedAt = &now
	}

	extID, err := generateManualExternalID()
	if err != nil {
		return nil, err
	}
	cutoffHours := s.manualRenewCutoffHours()
	inst := &domain.Instance{
		SourceType:         constants.StaticIPSourceManual,
		ManualTemplateID:   input.ManualTemplateID,
		AllowRenew:         input.AllowRenew,
		CustomRenewPlans:   customPlans,
		AdminNote:          adminNote,
		UserID:             input.UserID,
		ConnectionID:       0,
		ProviderProtocol:   constants.StaticIPSourceManual,
		LocalProductID:     input.LocalProductID,
		LocalSKUID:         input.LocalSKUID,
		ExternalInstanceID: extID,
		ProxyType:          strings.TrimSpace(input.ProxyType),
		AreaCode:           strings.TrimSpace(input.AreaCode),
		AreaName:           strings.TrimSpace(input.AreaName),
		CountryCode:        strings.ToUpper(strings.TrimSpace(input.CountryCode)),
		CountryName:        strings.TrimSpace(input.CountryName),
		CityCode:           strings.TrimSpace(input.CityCode),
		CityName:           strings.TrimSpace(input.CityName),
		Host:               host,
		ExitIP:             strings.TrimSpace(input.ExitIP),
		Port:               port,
		Username:           strings.TrimSpace(input.Username),
		Password:           strings.TrimSpace(input.Password),
		Protocol:           protocol,
		Status:             computeManualInstanceStatus(expireUTC, assigned, now),
		Mbps:               max(input.Mbps, 0),
		ActivatedAt:        activatedAt,
		ExpireAt:           &expireUTC,
		RenewCutoffAt:      computeManualRenewCutoffAt(&expireUTC, cutoffHours),
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.manualInstances.CreateManualInstance(inst); err != nil {
		return nil, err
	}
	views, err := s.buildAdminInstanceViews([]domain.Instance{*inst})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// UpdateManualInstance 编辑自有静态 IP 凭据、地区、备注、到期时间、模板与续费覆写。
func (s *Service) UpdateManualInstance(id uint, input staticipcontract.UpdateManualInstanceInput) (*domain.AdminInstanceView, error) {
	if s.manualInstances == nil || id == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	current, err := s.instances.GetByID(id)
	if err != nil {
		return nil, err
	}
	if current == nil {
		return nil, staticipcontract.ErrNotFound
	}
	if !current.IsManual() {
		return nil, staticipcontract.ErrInvalidInput
	}
	if current.Status == constants.StaticIPStatusReleased {
		return nil, staticipcontract.ErrInstanceReleased
	}

	now := time.Now().UTC()
	cutoffHours := s.manualRenewCutoffHours()
	updates := map[string]any{"updated_at": now}

	if input.Host != nil {
		host := normalizeManualHost(*input.Host)
		if host == "" {
			return nil, staticipcontract.ErrInvalidInput
		}
		updates["host"] = host
	}
	if input.Port != nil {
		port, ok := canonicalizeTCPPort(*input.Port)
		if !ok {
			return nil, staticipcontract.ErrInvalidInput
		}
		updates["port"] = port
	}
	if input.ExitIP != nil {
		updates["exit_ip"] = strings.TrimSpace(*input.ExitIP)
	}
	if input.Username != nil {
		updates["username"] = strings.TrimSpace(*input.Username)
	}
	if input.Password != nil {
		updates["password"] = strings.TrimSpace(*input.Password)
	}
	if input.Protocol != nil {
		protocol := strings.ToLower(strings.TrimSpace(*input.Protocol))
		if protocol == "" {
			return nil, staticipcontract.ErrInvalidInput
		}
		updates["protocol"] = protocol
	}
	if input.ProxyType != nil {
		updates["proxy_type"] = strings.TrimSpace(*input.ProxyType)
	}
	if input.AreaCode != nil {
		updates["area_code"] = strings.TrimSpace(*input.AreaCode)
	}
	if input.AreaName != nil {
		updates["area_name"] = strings.TrimSpace(*input.AreaName)
	}
	if input.CountryCode != nil {
		updates["country_code"] = strings.ToUpper(strings.TrimSpace(*input.CountryCode))
	}
	if input.CountryName != nil {
		updates["country_name"] = strings.TrimSpace(*input.CountryName)
	}
	if input.CityCode != nil {
		updates["city_code"] = strings.TrimSpace(*input.CityCode)
	}
	if input.CityName != nil {
		updates["city_name"] = strings.TrimSpace(*input.CityName)
	}
	if input.Mbps != nil {
		if *input.Mbps < 0 {
			return nil, staticipcontract.ErrInvalidInput
		}
		updates["mbps"] = *input.Mbps
	}
	if input.LocalProductID != nil {
		updates["local_product_id"] = *input.LocalProductID
	}
	if input.LocalSKUID != nil {
		updates["local_sku_id"] = *input.LocalSKUID
	}
	if input.ManualTemplateID != nil {
		if *input.ManualTemplateID > 0 {
			if err := s.ensureManualTemplateExists(*input.ManualTemplateID); err != nil {
				return nil, err
			}
		}
		updates["manual_template_id"] = *input.ManualTemplateID
	}
	if input.AllowRenew != nil {
		updates["allow_renew"] = *input.AllowRenew
	}
	if input.ReplaceCustomRenewPlans {
		customPlans, err := s.normalizeCustomRenewPlans(input.CustomRenewPlans)
		if err != nil {
			return nil, err
		}
		updates["custom_renew_plans"] = customPlans
	}
	if input.AdminNote != nil {
		note := strings.TrimSpace(*input.AdminNote)
		if utf8.RuneCountInString(note) > maxManualNoteRunes {
			return nil, staticipcontract.ErrInvalidInput
		}
		updates["admin_note"] = note
	}
	if input.ExpireAt != nil {
		if input.ExpireAt.IsZero() {
			return nil, staticipcontract.ErrInvalidInput
		}
		expireUTC := input.ExpireAt.UTC()
		updates["expire_at"] = &expireUTC
		updates["renew_cutoff_at"] = computeManualRenewCutoffAt(&expireUTC, cutoffHours)
		updates["reminded_tier_days"] = 0
		updates["reminded_expire_at"] = nil
	}

	updated, err := s.manualInstances.UpdateManualInstance(id, updates)
	if err != nil {
		return nil, err
	}
	views, err := s.buildAdminInstanceViews([]domain.Instance{*updated})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// BatchImportManualInstances 解析并按行批量导入自有静态 IP（支持预览与逐行回执，O(1) 判重与批量写入）。
func (s *Service) BatchImportManualInstances(input staticipcontract.BatchImportManualInstancesInput) (*staticipcontract.BatchImportManualInstancesResult, error) {
	if s.manualInstances == nil {
		return nil, staticipcontract.ErrInvalidInput
	}
	protocol := strings.ToLower(strings.TrimSpace(input.Protocol))
	if protocol == "" || input.ExpireAt.IsZero() {
		return nil, staticipcontract.ErrInvalidInput
	}
	adminNote := strings.TrimSpace(input.AdminNote)
	if utf8.RuneCountInString(adminNote) > maxManualNoteRunes {
		return nil, staticipcontract.ErrInvalidInput
	}
	if input.ManualTemplateID > 0 {
		if err := s.ensureManualTemplateExists(input.ManualTemplateID); err != nil {
			return nil, err
		}
	}

	rawLines := strings.Split(strings.ReplaceAll(input.RawLines, "\r\n", "\n"), "\n")
	type parsedCandidate struct {
		resultIdx int
		key       staticipcontract.ManualCredentialKey
		password  string
	}
	results := make([]staticipcontract.BatchImportManualLineResult, 0, len(rawLines))
	candidates := make([]parsedCandidate, 0, len(rawLines))
	seenInBatch := make(map[staticipcontract.ManualCredentialKey]struct{}, len(rawLines))

	nonEmptyLines := 0
	for idx, raw := range rawLines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		nonEmptyLines++
		if nonEmptyLines > maxManualBatchImportLines {
			return nil, staticipcontract.ErrInvalidInput
		}
		lineNo := idx + 1
		host, port, username, password, ok := parseManualCredentialLine(trimmed)
		if !ok {
			results = append(results, staticipcontract.BatchImportManualLineResult{
				LineNo:   lineNo,
				Raw:      trimmed,
				Status:   "invalid",
				ErrorKey: "error.static_ip_manual_import_invalid_format",
			})
			continue
		}
		key := staticipcontract.ManualCredentialKey{Host: host, Port: port, Username: username}
		if _, dup := seenInBatch[key]; dup {
			results = append(results, staticipcontract.BatchImportManualLineResult{
				LineNo:   lineNo,
				Raw:      trimmed,
				Host:     host,
				Port:     port,
				Username: username,
				Status:   "duplicate",
				ErrorKey: "error.static_ip_manual_import_duplicate_in_batch",
			})
			continue
		}
		seenInBatch[key] = struct{}{}
		resIdx := len(results)
		results = append(results, staticipcontract.BatchImportManualLineResult{
			LineNo:   lineNo,
			Raw:      trimmed,
			Host:     host,
			Port:     port,
			Username: username,
			Status:   "valid",
		})
		candidates = append(candidates, parsedCandidate{
			resultIdx: resIdx,
			key:       key,
			password:  password,
		})
	}

	credKeys := make([]staticipcontract.ManualCredentialKey, 0, len(candidates))
	for _, c := range candidates {
		credKeys = append(credKeys, c.key)
	}
	existingMap, err := s.manualInstances.FindActiveManualCredentials(credKeys)
	if err != nil {
		return nil, err
	}

	toInsert := make([]*domain.Instance, 0, len(candidates))
	insertResultIdx := make([]int, 0, len(candidates))
	now := time.Now().UTC()
	expireUTC := input.ExpireAt.UTC()
	cutoffHours := s.manualRenewCutoffHours()
	cutoffAt := computeManualRenewCutoffAt(&expireUTC, cutoffHours)
	initialStatus := computeManualInstanceStatus(expireUTC, false, now)

	for _, c := range candidates {
		if _, exists := existingMap[c.key]; exists {
			results[c.resultIdx].Status = "duplicate"
			results[c.resultIdx].ErrorKey = "error.static_ip_manual_import_duplicate_existing"
			continue
		}
		if input.PreviewOnly {
			continue
		}
		extID, genErr := generateManualExternalID()
		if genErr != nil {
			return nil, genErr
		}
		inst := &domain.Instance{
			SourceType:         constants.StaticIPSourceManual,
			ManualTemplateID:   input.ManualTemplateID,
			AllowRenew:         input.AllowRenew,
			AdminNote:          adminNote,
			UserID:             0,
			ConnectionID:       0,
			ProviderProtocol:   constants.StaticIPSourceManual,
			LocalProductID:     input.LocalProductID,
			LocalSKUID:         input.LocalSKUID,
			ExternalInstanceID: extID,
			ProxyType:          strings.TrimSpace(input.ProxyType),
			AreaCode:           strings.TrimSpace(input.AreaCode),
			AreaName:           strings.TrimSpace(input.AreaName),
			CountryCode:        strings.ToUpper(strings.TrimSpace(input.CountryCode)),
			CountryName:        strings.TrimSpace(input.CountryName),
			CityCode:           strings.TrimSpace(input.CityCode),
			CityName:           strings.TrimSpace(input.CityName),
			Host:               c.key.Host,
			Port:               c.key.Port,
			Username:           c.key.Username,
			Password:           c.password,
			Protocol:           protocol,
			Status:             initialStatus,
			Mbps:               max(input.Mbps, 0),
			ExpireAt:           &expireUTC,
			RenewCutoffAt:      cutoffAt,
			CreatedAt:          now,
			UpdatedAt:          now,
		}
		toInsert = append(toInsert, inst)
		insertResultIdx = append(insertResultIdx, c.resultIdx)
	}

	if !input.PreviewOnly && len(toInsert) > 0 {
		if err := s.manualInstances.CreateManualInstancesBatch(toInsert); err != nil {
			return nil, err
		}
		for i, inst := range toInsert {
			rIdx := insertResultIdx[i]
			results[rIdx].Status = "created"
			results[rIdx].InstanceID = inst.ID
		}
	}

	summary := &staticipcontract.BatchImportManualInstancesResult{
		TotalLines:  len(results),
		PreviewOnly: input.PreviewOnly,
		Items:       results,
	}
	for _, item := range results {
		switch item.Status {
		case "valid":
			summary.ValidCount++
		case "created":
			summary.ValidCount++
			summary.CreatedCount++
		case "duplicate":
			summary.DuplicateCount++
		case "invalid":
			summary.InvalidCount++
		}
	}
	return summary, nil
}

// AssignManualInstances 将一条或多条库存自有静态 IP 指派给指定注册会员。
func (s *Service) AssignManualInstances(input staticipcontract.AssignManualInstancesInput) ([]domain.AdminInstanceView, error) {
	if s.manualInstances == nil || input.UserID == 0 || len(input.InstanceIDs) == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	cutoffHours := s.manualRenewCutoffHours()
	assigned, err := s.manualInstances.AssignManualInstances(input.InstanceIDs, input.UserID, time.Now().UTC(), cutoffHours)
	if err != nil {
		return nil, err
	}
	return s.buildAdminInstanceViews(assigned)
}

// ReclaimManualInstance 将无在途续费单的自有静态 IP 回收至库存池。
func (s *Service) ReclaimManualInstance(id uint) (*domain.AdminInstanceView, error) {
	if s.manualInstances == nil || id == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	reclaimed, err := s.manualInstances.ReclaimManualInstance(id, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	views, err := s.buildAdminInstanceViews([]domain.Instance{*reclaimed})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

func (s *Service) ensureManualTemplateExists(templateID uint) error {
	if s.manualTemplates == nil {
		return staticipcontract.ErrManualTemplateNotFound
	}
	tpl, err := s.manualTemplates.GetManualTemplateByID(templateID)
	if err != nil {
		return err
	}
	if tpl == nil {
		return staticipcontract.ErrManualTemplateNotFound
	}
	return nil
}

func (s *Service) normalizeCustomRenewPlans(inputs []staticipcontract.ManualRenewPlanOptionInput) (domain.ManualRenewPlanOptionList, error) {
	if len(inputs) == 0 {
		return domain.ManualRenewPlanOptionList{}, nil
	}
	defaultCurrency := s.resolveSiteCurrency()
	seenIDs := make(map[uint]struct{}, len(inputs))
	nextID := uint(1)
	for _, in := range inputs {
		if in.ID >= nextID {
			nextID = in.ID + 1
		}
	}
	out := make(domain.ManualRenewPlanOptionList, 0, len(inputs))
	for _, in := range inputs {
		name := strings.TrimSpace(in.Name)
		if name == "" || utf8.RuneCountInString(name) > 120 {
			return nil, staticipcontract.ErrInvalidRenewPlan
		}
		roundedPrice := in.PriceAmount.Round(2)
		if in.DurationDays <= 0 || !roundedPrice.GreaterThan(decimal.Zero) {
			return nil, staticipcontract.ErrInvalidRenewPlan
		}
		currency := strings.ToUpper(strings.TrimSpace(in.Currency))
		if currency == "" {
			currency = defaultCurrency
		}
		if len(currency) > 16 {
			return nil, staticipcontract.ErrInvalidRenewPlan
		}
		planID := in.ID
		if planID == 0 {
			planID = nextID
			nextID++
		}
		if _, dup := seenIDs[planID]; dup {
			return nil, staticipcontract.ErrInvalidRenewPlan
		}
		seenIDs[planID] = struct{}{}
		isActive := true
		if in.IsActive != nil {
			isActive = *in.IsActive
		}
		out = append(out, domain.ManualRenewPlanOption{
			ID:           planID,
			Name:         name,
			DurationDays: in.DurationDays,
			PriceAmount:  money.FromDecimal(roundedPrice),
			Currency:     currency,
			IsActive:     isActive,
			SortOrder:    in.SortOrder,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SortOrder != out[j].SortOrder {
			return out[i].SortOrder < out[j].SortOrder
		}
		if out[i].DurationDays != out[j].DurationDays {
			return out[i].DurationDays < out[j].DurationDays
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func parseManualCredentialLine(line string) (host, port, username, password string, ok bool) {
	parts := strings.Split(line, ":")
	if len(parts) != 2 && len(parts) != 4 {
		return "", "", "", "", false
	}
	host = normalizeManualHost(parts[0])
	port, portOK := canonicalizeTCPPort(parts[1])
	if host == "" || !portOK {
		return "", "", "", "", false
	}
	if len(parts) == 4 {
		username = strings.TrimSpace(parts[2])
		password = strings.TrimSpace(parts[3])
	}
	return host, port, username, password, true
}

func normalizeManualHost(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func canonicalizeTCPPort(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 5 || trimmed[0] == '0' {
		return "", false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < '0' || trimmed[i] > '9' {
			return "", false
		}
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n < 1 || n > 65535 {
		return "", false
	}
	return strconv.Itoa(n), true
}

func generateManualExternalID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", fmt.Errorf("generate manual static ip id: %w", err)
	}
	return "manual-" + hex.EncodeToString(raw[:]), nil
}
