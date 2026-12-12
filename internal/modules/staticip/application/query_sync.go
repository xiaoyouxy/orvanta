package application

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dujiao-next/internal/cache"
	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/logger"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/upstream"
	"github.com/shopspring/decimal"
)

const (
	passwordResetCooldown    = 60 * time.Second
	maxStaticIPUserNoteRunes = 255
)

type passwordResetGuard struct {
	mu            sync.Mutex
	inFlight      bool
	cooldownUntil time.Time
}

// ListUserInstances 分页查询会员名下的静态 IP 实例，O(1) 批查连接策略与续费方案（零 N+1）。
func (s *Service) ListUserInstances(userID uint, filter staticipcontract.InstanceListFilter) ([]domain.UserInstanceView, int64, error) {
	if userID == 0 {
		return nil, 0, staticipcontract.ErrForbidden
	}
	filter.UserID = userID
	instances, total, err := s.instances.List(filter)
	if err != nil {
		return nil, 0, err
	}
	if len(instances) == 0 {
		return []domain.UserInstanceView{}, total, nil
	}
	views, err := s.buildUserInstanceViews(instances)
	if err != nil {
		return nil, 0, err
	}
	return views, total, nil
}

// SummarizeUserInstances 返回会员名下全部静态 IP 实例的状态汇总计数。
func (s *Service) SummarizeUserInstances(userID uint) (staticipcontract.UserInstanceSummary, error) {
	if userID == 0 {
		return staticipcontract.UserInstanceSummary{}, staticipcontract.ErrForbidden
	}
	return s.instances.SummarizeByUser(userID)
}

// GetUserInstance 查询会员单条静态 IP 实例详情。
func (s *Service) GetUserInstance(userID, instanceID uint) (*domain.UserInstanceView, error) {
	if userID == 0 {
		return nil, staticipcontract.ErrForbidden
	}
	if instanceID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	inst, err := s.instances.GetByID(instanceID)
	if err != nil {
		return nil, err
	}
	if inst == nil || inst.UserID != userID {
		return nil, staticipcontract.ErrNotFound
	}
	views, err := s.buildUserInstanceViews([]domain.Instance{*inst})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// UpdateUserNote 更新会员静态 IP 实例的自定义备注（留空表示清除，最长 255 个 Unicode 字符）。
func (s *Service) UpdateUserNote(userID, instanceID uint, rawNote string) (*domain.UserInstanceView, error) {
	if userID == 0 {
		return nil, staticipcontract.ErrForbidden
	}
	if instanceID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	note := strings.TrimSpace(rawNote)
	if utf8.RuneCountInString(note) > maxStaticIPUserNoteRunes {
		return nil, staticipcontract.ErrInvalidInput
	}
	inst, err := s.instances.GetByID(instanceID)
	if err != nil {
		return nil, err
	}
	if inst == nil {
		return nil, staticipcontract.ErrNotFound
	}
	if inst.UserID != userID {
		return nil, staticipcontract.ErrForbidden
	}
	now := time.Now().UTC()
	if err := s.instances.UpdateUserNote(inst.ID, note, now); err != nil {
		return nil, err
	}
	inst.UserNote = note
	inst.UpdatedAt = now
	views, err := s.buildUserInstanceViews([]domain.Instance{*inst})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// SyncUserInstance 主动从上游供应商同步单条会员静态 IP 最新状态与凭据（网络调用在事务外执行）。
func (s *Service) SyncUserInstance(ctx context.Context, userID, instanceID uint) (*domain.UserInstanceView, error) {
	if userID == 0 {
		return nil, staticipcontract.ErrForbidden
	}
	if instanceID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	inst, err := s.instances.GetByID(instanceID)
	if err != nil {
		return nil, err
	}
	if inst == nil || inst.UserID != userID {
		return nil, staticipcontract.ErrNotFound
	}
	updated, err := s.syncInstanceFromProvider(ctx, inst)
	if err != nil {
		return nil, err
	}
	views, err := s.buildUserInstanceViews([]domain.Instance{*updated})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// ResetUserInstancePassword 会员自助重置单条静态 IP 随机密码（免费、同步、事务外调上游）。
func (s *Service) ResetUserInstancePassword(ctx context.Context, userID, instanceID uint) (*domain.UserInstanceView, error) {
	if userID == 0 {
		return nil, staticipcontract.ErrForbidden
	}
	if instanceID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	inst, err := s.instances.GetByID(instanceID)
	if err != nil {
		return nil, err
	}
	if inst == nil || inst.UserID != userID {
		return nil, staticipcontract.ErrNotFound
	}
	updated, err := s.resetInstancePassword(ctx, inst, "user", userID)
	if err != nil {
		return nil, err
	}
	views, err := s.buildUserInstanceViews([]domain.Instance{*updated})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// ListAdminInstances 分页查询后台全部静态 IP 实例，O(1) 批查连接与续费方案（零 N+1）。
func (s *Service) ListAdminInstances(filter staticipcontract.InstanceListFilter) ([]domain.AdminInstanceView, int64, error) {
	instances, total, err := s.instances.List(filter)
	if err != nil {
		return nil, 0, err
	}
	if len(instances) == 0 {
		return []domain.AdminInstanceView{}, total, nil
	}
	views, err := s.buildAdminInstanceViews(instances)
	if err != nil {
		return nil, 0, err
	}
	return views, total, nil
}

// GetAdminInstance 查询后台单条静态 IP 实例详情。
func (s *Service) GetAdminInstance(instanceID uint) (*domain.AdminInstanceView, error) {
	if instanceID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	inst, err := s.instances.GetByID(instanceID)
	if err != nil {
		return nil, err
	}
	if inst == nil {
		return nil, staticipcontract.ErrNotFound
	}
	views, err := s.buildAdminInstanceViews([]domain.Instance{*inst})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// SyncAdminInstance 管理员手动同步单条静态 IP 实例最新状态与凭据。
func (s *Service) SyncAdminInstance(ctx context.Context, instanceID uint) (*domain.AdminInstanceView, error) {
	if instanceID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	inst, err := s.instances.GetByID(instanceID)
	if err != nil {
		return nil, err
	}
	if inst == nil {
		return nil, staticipcontract.ErrNotFound
	}
	updated, err := s.syncInstanceFromProvider(ctx, inst)
	if err != nil {
		return nil, err
	}
	views, err := s.buildAdminInstanceViews([]domain.Instance{*updated})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// ResetAdminInstancePassword 管理员重置单条静态 IP 随机密码（免费、同步、事务外调上游）。
func (s *Service) ResetAdminInstancePassword(ctx context.Context, adminID, instanceID uint) (*domain.AdminInstanceView, error) {
	if instanceID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	inst, err := s.instances.GetByID(instanceID)
	if err != nil {
		return nil, err
	}
	if inst == nil {
		return nil, staticipcontract.ErrNotFound
	}
	updated, err := s.resetInstancePassword(ctx, inst, "admin", adminID)
	if err != nil {
		return nil, err
	}
	views, err := s.buildAdminInstanceViews([]domain.Instance{*updated})
	if err != nil {
		return nil, err
	}
	return &views[0], nil
}

// RevokeInstancesByOrderID 按本地订单 ID 幂等释放关联的静态 IP 实例（供全额退款后置钩子调用）。
func (s *Service) RevokeInstancesByOrderID(orderID uint, reason string) (int64, error) {
	if orderID == 0 || s == nil || s.instances == nil {
		return 0, nil
	}
	released, err := s.instances.ReleaseByOrderID(orderID, strings.TrimSpace(reason), time.Now().UTC())
	if err != nil {
		return 0, err
	}
	if released > 0 {
		logger.Infow("static_ip_instances_revoked_by_order",
			"order_id", orderID,
			"released_count", released,
			"reason", strings.TrimSpace(reason),
		)
	}
	return released, nil
}

// AdminReleaseInstance 管理员手动释放指定静态 IP 实例，释放后对用户侧隐藏凭据并禁止同步恢复。
func (s *Service) AdminReleaseInstance(id uint, reason string) (*domain.Instance, error) {
	if id == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	inst, err := s.instances.ReleaseByID(id, strings.TrimSpace(reason), time.Now().UTC())
	if err != nil {
		return nil, err
	}
	if inst == nil {
		return nil, staticipcontract.ErrNotFound
	}
	logger.Infow("static_ip_instance_released_by_admin",
		"instance_id", inst.ID,
		"order_id", inst.OrderID,
		"reason", strings.TrimSpace(reason),
	)
	return inst, nil
}

func (s *Service) resetInstancePassword(ctx context.Context, inst *domain.Instance, actorType string, actorID uint) (*domain.Instance, error) {
	if inst.IsManual() {
		return nil, staticipcontract.ErrPasswordResetUnsupported
	}
	now := time.Now().UTC()
	if inst.Status != constants.StaticIPStatusActive && inst.Status != constants.StaticIPStatusExpiringSoon {
		return nil, staticipcontract.ErrPasswordResetNotAllowed
	}
	if inst.ExpireAt != nil && !inst.ExpireAt.IsZero() && !now.Before(inst.ExpireAt.UTC()) {
		return nil, staticipcontract.ErrPasswordResetNotAllowed
	}

	conn, err := s.bindings.GetConnectionSummary(inst.ConnectionID)
	if err != nil {
		return nil, err
	}
	if conn == nil {
		return nil, staticipcontract.ErrConnectionNotFound
	}
	protocol := strings.TrimSpace(inst.ProviderProtocol)
	if protocol == "" {
		protocol = strings.TrimSpace(conn.Protocol)
	}
	if !upstream.ProtocolCapabilities(protocol).SupportsChangePassword {
		return nil, staticipcontract.ErrPasswordResetUnsupported
	}
	if conn.Status != constants.ConnectionStatusActive {
		return nil, staticipcontract.ErrPasswordResetNotAllowed
	}

	release, err := s.acquirePasswordResetSlot(ctx, inst.ID, now)
	if err != nil {
		return nil, err
	}
	succeeded := false
	defer func() {
		release(succeeded)
	}()

	creds, err := s.providerGateway.RegenerateStaticCredentials(ctx, inst.ConnectionID, inst.ExternalInstanceID)
	if err != nil {
		return nil, err
	}
	if creds == nil || strings.TrimSpace(creds.Password) == "" {
		return nil, staticipcontract.ErrProviderUnavailable
	}
	newUsername := strings.TrimSpace(creds.Username)
	newPassword := strings.TrimSpace(creds.Password)

	updatedAt := time.Now().UTC()
	if err := s.instances.UpdateCredentialsColumn(inst.ID, newUsername, newPassword, updatedAt); err != nil {
		return nil, err
	}
	succeeded = true

	if newUsername != "" {
		inst.Username = newUsername
	}
	inst.Password = newPassword
	inst.LastSyncedAt = &updatedAt
	inst.UpdatedAt = updatedAt

	logger.Infow("static_ip_password_reset",
		"actor_type", actorType,
		"actor_id", actorID,
		"instance_id", inst.ID,
		"connection_id", inst.ConnectionID,
		"external_instance_id", inst.ExternalInstanceID,
	)
	return inst, nil
}

func (s *Service) acquirePasswordResetSlot(ctx context.Context, instanceID uint, now time.Time) (func(success bool), error) {
	if s.periodicLock != nil || cache.Enabled() {
		key := fmt.Sprintf("static_ip:password_reset:%d", instanceID)
		claimed, err := s.claimPeriodicLock(ctx, key, passwordResetCooldown)
		if err == nil {
			if !claimed {
				return nil, staticipcontract.ErrPasswordResetCooldown
			}
			return func(bool) {}, nil
		}
		logger.Warnw("static_ip_password_reset_lock_fallback", "instance_id", instanceID, "error", err)
	}

	raw, _ := s.passwordResetGuards.LoadOrStore(instanceID, &passwordResetGuard{})
	guard := raw.(*passwordResetGuard)
	guard.mu.Lock()
	if guard.inFlight || now.Before(guard.cooldownUntil) {
		guard.mu.Unlock()
		return nil, staticipcontract.ErrPasswordResetCooldown
	}
	guard.inFlight = true
	guard.mu.Unlock()

	return func(success bool) {
		guard.mu.Lock()
		guard.inFlight = false
		if success {
			guard.cooldownUntil = time.Now().UTC().Add(passwordResetCooldown)
		}
		guard.mu.Unlock()
	}, nil
}

func (s *Service) syncInstanceFromProvider(ctx context.Context, inst *domain.Instance) (*domain.Instance, error) {
	if inst.IsManual() {
		return nil, staticipcontract.ErrConnectionUnsupported
	}
	if inst.Status == constants.StaticIPStatusReleased {
		return nil, staticipcontract.ErrInstanceReleased
	}
	beforeUsername := inst.Username
	beforePassword := inst.Password
	beforeMbps := inst.Mbps
	beforeSpecKey := inst.SpecKey
	var beforeExpireAt *time.Time
	if inst.ExpireAt != nil {
		t := inst.ExpireAt.UTC()
		beforeExpireAt = &t
	}
	remote, err := s.providerGateway.GetStaticIP(ctx, inst.ConnectionID, inst.ExternalInstanceID)
	if err != nil {
		return nil, err
	}
	if remote == nil {
		return nil, staticipcontract.ErrProviderUnavailable
	}

	now := time.Now().UTC()
	applyRemoteStaticIP(inst, remote, now)
	if err := s.instances.UpdateSyncedFields(inst); err != nil {
		return nil, err
	}
	needReload := false
	expireChanged, err := s.instances.UpdateExpireAtIfUnchanged(inst.ID, beforeExpireAt, inst.ExpireAt, inst.RenewCutoffAt, inst.Status, now)
	if err != nil {
		return nil, err
	}
	if !expireChanged {
		needReload = true
	}
	remoteUsername := strings.TrimSpace(remote.Username)
	if remotePassword := strings.TrimSpace(remote.Password); remotePassword != "" {
		changed, err := s.instances.UpdateCredentialsIfUnchanged(inst.ID, beforeUsername, beforePassword, remoteUsername, remotePassword, now)
		if err != nil {
			return nil, err
		}
		if !changed {
			needReload = true
		}
	}
	if remote.Mbps > 0 && remote.Mbps != beforeMbps {
		nextSpecKey := domain.BuildMigratedSpecKey(beforeSpecKey, remote.Mbps)
		changed, err := s.instances.UpdateBandwidthIfUnchanged(inst.ID, beforeMbps, remote.Mbps, nextSpecKey, now)
		if err != nil {
			return nil, err
		}
		if changed {
			inst.Mbps = remote.Mbps
			if nextSpecKey != "" {
				inst.SpecKey = nextSpecKey
			}
			inst.LocalSKUID = 0
		} else {
			needReload = true
		}
	} else {
		needReload = true
	}
	if needReload {
		if fresh, loadErr := s.instances.GetByID(inst.ID); loadErr == nil && fresh != nil {
			inst.Username = fresh.Username
			inst.Password = fresh.Password
			inst.Mbps = fresh.Mbps
			inst.SpecKey = fresh.SpecKey
			inst.LocalSKUID = fresh.LocalSKUID
			inst.ExpireAt = fresh.ExpireAt
			inst.RenewCutoffAt = fresh.RenewCutoffAt
			inst.Status = fresh.Status
			inst.UserNote = fresh.UserNote
		}
	}
	return inst, nil
}

func applyRemoteStaticIP(inst *domain.Instance, remote *upstream.StaticIPItem, now time.Time) {
	if v := strings.TrimSpace(remote.ProxyType); v != "" {
		inst.ProxyType = v
	}
	if v := strings.TrimSpace(remote.AreaCode); v != "" {
		inst.AreaCode = v
	}
	if v := strings.TrimSpace(remote.AreaName); v != "" {
		inst.AreaName = v
	}
	if v := strings.TrimSpace(remote.CountryCode); v != "" {
		inst.CountryCode = v
	}
	if v := strings.TrimSpace(remote.CountryName); v != "" {
		inst.CountryName = v
	}
	if v := strings.TrimSpace(remote.CityCode); v != "" {
		inst.CityCode = v
	}
	if v := strings.TrimSpace(remote.CityName); v != "" {
		inst.CityName = v
	}
	if v := strings.TrimSpace(remote.Host); v != "" {
		inst.Host = v
	}
	if v := strings.TrimSpace(remote.ExitIP); v != "" {
		inst.ExitIP = v
	}
	if v := strings.TrimSpace(remote.Port); v != "" {
		inst.Port = v
	}
	if v := strings.TrimSpace(remote.Username); v != "" {
		inst.Username = v
	}
	if v := strings.TrimSpace(remote.Password); v != "" {
		inst.Password = v
	}
	if v := strings.TrimSpace(remote.AuthMode); v != "" {
		inst.AuthMode = v
	}
	if v := strings.TrimSpace(remote.Protocol); v != "" {
		inst.Protocol = v
	}
	if v := strings.TrimSpace(remote.Status); v != "" {
		inst.Status = v
	}
	if remote.NativeType > 0 {
		inst.NativeType = remote.NativeType
	}
	if remote.Mbps > 0 && remote.Mbps != inst.Mbps {
		inst.Mbps = remote.Mbps
		if nextSpecKey := domain.BuildMigratedSpecKey(inst.SpecKey, remote.Mbps); nextSpecKey != "" {
			inst.SpecKey = nextSpecKey
		}
		inst.LocalSKUID = 0
	}
	if remote.IsSpecialOffer {
		inst.IsSpecialOffer = true
	}
	if remote.ActivatedAt != nil {
		inst.ActivatedAt = remote.ActivatedAt
	}
	if remote.ExpireAt != nil && !remote.ExpireAt.IsZero() {
		inst.ExpireAt = remote.ExpireAt
		inst.RenewCutoffAt = computeRenewCutoffAt(remote.ExpireAt, inst.ProviderProtocol)
	}
	if len(remote.ProviderMeta) > 0 {
		merged := make(jsonmap.JSON, len(inst.ProviderMeta)+len(remote.ProviderMeta))
		for k, v := range inst.ProviderMeta {
			merged[k] = v
		}
		for k, v := range remote.ProviderMeta {
			merged[k] = v
		}
		inst.ProviderMeta = merged
	}
	inst.LastSyncedAt = &now
	inst.UpdatedAt = now
}

type enrichmentIndex struct {
	connections       map[uint]staticipcontract.ConnectionSummary
	plansByConnSKU    map[connSKUKey][]domain.RenewPlan
	plansByConnKey    map[connSpecKey][]domain.RenewPlan
	specKeysByConn    map[uint][]string
	manualTemplates   map[uint]domain.ManualRenewTemplate
	pendingOperations map[uint]domain.Operation
	manualCutoffHours int
}

type connSKUKey struct {
	connectionID uint
	localSKUID   uint
}

type connSpecKey struct {
	connectionID uint
	specKey      string
}

func (s *Service) loadEnrichmentIndex(instances []domain.Instance) (*enrichmentIndex, error) {
	connIDSet := make(map[uint]struct{}, len(instances))
	connIDs := make([]uint, 0, len(instances))
	templateIDSet := make(map[uint]struct{})
	templateIDs := make([]uint, 0)
	pendingOpIDSet := make(map[uint]struct{})
	pendingOpIDs := make([]uint, 0)
	hasManual := false

	for _, inst := range instances {
		if inst.PendingOperationID > 0 {
			if _, exists := pendingOpIDSet[inst.PendingOperationID]; !exists {
				pendingOpIDSet[inst.PendingOperationID] = struct{}{}
				pendingOpIDs = append(pendingOpIDs, inst.PendingOperationID)
			}
		}
		if inst.IsManual() {
			hasManual = true
			if inst.ManualTemplateID > 0 && len(inst.CustomRenewPlans) == 0 {
				if _, exists := templateIDSet[inst.ManualTemplateID]; !exists {
					templateIDSet[inst.ManualTemplateID] = struct{}{}
					templateIDs = append(templateIDs, inst.ManualTemplateID)
				}
			}
			continue
		}
		if inst.ConnectionID == 0 {
			continue
		}
		if _, exists := connIDSet[inst.ConnectionID]; !exists {
			connIDSet[inst.ConnectionID] = struct{}{}
			connIDs = append(connIDs, inst.ConnectionID)
		}
	}

	var (
		connMap map[uint]staticipcontract.ConnectionSummary
		plans   []domain.RenewPlan
		err     error
	)
	if len(connIDs) > 0 {
		connMap, err = s.bindings.ListConnectionSummariesByIDs(connIDs)
		if err != nil {
			return nil, err
		}
		plans, err = s.renewPlans.ListActiveByConnectionIDs(connIDs)
		if err != nil {
			return nil, err
		}
	} else {
		connMap = map[uint]staticipcontract.ConnectionSummary{}
	}

	manualTemplates := map[uint]domain.ManualRenewTemplate{}
	if len(templateIDs) > 0 && s.manualTemplates != nil {
		manualTemplates, err = s.manualTemplates.ListManualTemplatesByIDs(templateIDs)
		if err != nil {
			return nil, err
		}
	}

	pendingOps := map[uint]domain.Operation{}
	if len(pendingOpIDs) > 0 && s.operations != nil {
		pendingOps, err = s.operations.ListOperationsByIDs(pendingOpIDs)
		if err != nil {
			return nil, err
		}
	}

	cutoffHours := defaultManualRenewCutoffHours
	if hasManual {
		cutoffHours = s.manualRenewCutoffHours()
	}

	bySKU := make(map[connSKUKey][]domain.RenewPlan, len(plans))
	bySpec := make(map[connSpecKey][]domain.RenewPlan, len(plans))
	specKeysByConn := make(map[uint][]string, len(connIDs))
	seenSpecKeys := make(map[connSpecKey]struct{}, len(plans))
	for _, plan := range plans {
		if plan.LocalSKUID > 0 {
			k := connSKUKey{connectionID: plan.ConnectionID, localSKUID: plan.LocalSKUID}
			bySKU[k] = append(bySKU[k], plan)
		}
		if key := strings.TrimSpace(plan.SpecKey); key != "" {
			k := connSpecKey{connectionID: plan.ConnectionID, specKey: key}
			bySpec[k] = append(bySpec[k], plan)
			if plan.DurationDays > 0 && plan.PriceAmount.Decimal.GreaterThan(decimal.Zero) {
				if _, exists := seenSpecKeys[k]; !exists {
					seenSpecKeys[k] = struct{}{}
					specKeysByConn[plan.ConnectionID] = append(specKeysByConn[plan.ConnectionID], key)
				}
			}
		}
	}

	return &enrichmentIndex{
		connections:       connMap,
		plansByConnSKU:    bySKU,
		plansByConnKey:    bySpec,
		specKeysByConn:    specKeysByConn,
		manualTemplates:   manualTemplates,
		pendingOperations: pendingOps,
		manualCutoffHours: cutoffHours,
	}, nil
}

func (idx *enrichmentIndex) matchRenewPlans(inst domain.Instance) []domain.RenewPlan {
	if inst.IsManual() {
		return idx.matchManualRenewPlans(inst)
	}
	if inst.LocalSKUID > 0 {
		if plans := idx.plansByConnSKU[connSKUKey{connectionID: inst.ConnectionID, localSKUID: inst.LocalSKUID}]; len(plans) > 0 {
			return plans
		}
	}
	if key := strings.TrimSpace(inst.SpecKey); key != "" {
		if plans := idx.plansByConnKey[connSpecKey{connectionID: inst.ConnectionID, specKey: key}]; len(plans) > 0 {
			return plans
		}
	}
	return []domain.RenewPlan{}
}

func (idx *enrichmentIndex) matchManualRenewPlans(inst domain.Instance) []domain.RenewPlan {
	if !inst.AllowRenew {
		return []domain.RenewPlan{}
	}
	if len(inst.CustomRenewPlans) > 0 {
		out := make([]domain.RenewPlan, 0, len(inst.CustomRenewPlans))
		for _, p := range inst.CustomRenewPlans {
			if !p.IsActive || p.DurationDays <= 0 || !p.PriceAmount.Decimal.GreaterThan(decimal.Zero) {
				continue
			}
			out = append(out, domain.RenewPlan{
				ID:             p.ID,
				ProviderPlanID: fmt.Sprintf("custom-%d", p.ID),
				Name:           p.Name,
				DurationDays:   p.DurationDays,
				PriceAmount:    p.PriceAmount,
				Currency:       p.Currency,
				IsActive:       true,
				SortOrder:      p.SortOrder,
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
		return out
	}
	if inst.ManualTemplateID == 0 {
		return []domain.RenewPlan{}
	}
	tpl, ok := idx.manualTemplates[inst.ManualTemplateID]
	if !ok || !tpl.IsActive {
		return []domain.RenewPlan{}
	}
	out := make([]domain.RenewPlan, 0, len(tpl.Plans))
	for _, p := range tpl.Plans {
		if !p.IsActive || p.DurationDays <= 0 || !p.PriceAmount.Decimal.GreaterThan(decimal.Zero) {
			continue
		}
		out = append(out, domain.RenewPlan{
			ID:             p.ID,
			ProviderPlanID: fmt.Sprintf("tpl-%d-%d", tpl.ID, p.ID),
			Name:           p.Name,
			DurationDays:   p.DurationDays,
			PriceAmount:    p.PriceAmount,
			Currency:       tpl.Currency,
			IsActive:       true,
			SortOrder:      p.SortOrder,
		})
	}
	return out
}

func (s *Service) buildUserInstanceViews(instances []domain.Instance) ([]domain.UserInstanceView, error) {
	idx, err := s.loadEnrichmentIndex(instances)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	views := make([]domain.UserInstanceView, 0, len(instances))
	for _, inst := range instances {
		var (
			conn               staticipcontract.ConnectionSummary
			caps               domain.Capabilities
			renewCutoffAt      *time.Time
			canRenew           bool
			canChangeBandwidth bool
			bandwidthStepMbps  int
			bandwidthOptions   []int
		)
		matched := idx.matchRenewPlans(inst)
		if inst.IsManual() {
			caps = domain.ManualCapabilities(idx.manualCutoffHours)
			renewCutoffAt = computeManualRenewCutoffAt(inst.ExpireAt, idx.manualCutoffHours)
			instForCheck := inst
			instForCheck.RenewCutoffAt = renewCutoffAt
			canRenew = canRenewManualInstance(caps, len(matched), instForCheck, now)
		} else {
			conn = idx.connections[inst.ConnectionID]
			caps = toDomainCapabilities(upstream.ProtocolCapabilities(inst.ProviderProtocol))
			renewCutoffAt = inst.RenewCutoffAt
			canRenew = canRenewInstance(caps, conn, len(matched), inst, now)
			canChangeBandwidth, bandwidthStepMbps, bandwidthOptions = idx.resolveBandwidthOptions(inst, caps, conn, now)
		}

		userPlans := make([]domain.UserRenewPlanView, 0, len(matched))
		showPlans := false
		if inst.IsManual() {
			showPlans = inst.Status != constants.StaticIPStatusReleased && inst.AllowRenew && caps.SupportsRenew
		} else {
			showPlans = inst.Status != constants.StaticIPStatusReleased && conn.Status == constants.ConnectionStatusActive && conn.AllowRenew && caps.SupportsRenew
		}
		if showPlans {
			for _, plan := range matched {
				userPlans = append(userPlans, domain.UserRenewPlanView{
					ID:             plan.ID,
					ProviderPlanID: plan.ProviderPlanID,
					Name:           plan.Name,
					DurationDays:   plan.DurationDays,
					PriceAmount:    plan.PriceAmount,
					Currency:       plan.Currency,
					SortOrder:      plan.SortOrder,
				})
			}
		}

		host := inst.Host
		port := inst.Port
		ports := extractInstancePorts(inst.ProviderMeta)
		username := inst.Username
		password := inst.Password
		if inst.Status == constants.StaticIPStatusReleased {
			host = ""
			port = ""
			ports = nil
			username = ""
			password = ""
		}

		pendingOp := idx.pendingOperations[inst.PendingOperationID]
		views = append(views, domain.UserInstanceView{
			ID:                      inst.ID,
			SourceType:              inst.EffectiveSourceType(),
			ManualTemplateID:        inst.ManualTemplateID,
			HasCustomRenewPlans:     len(inst.CustomRenewPlans) > 0,
			UserID:                  inst.UserID,
			OrderID:                 inst.OrderID,
			OrderNo:                 inst.OrderNo,
			ConnectionID:            inst.ConnectionID,
			ProviderProtocol:        "",
			LocalProductID:          inst.LocalProductID,
			LocalSKUID:              inst.LocalSKUID,
			SpecKey:                 inst.SpecKey,
			ExternalInstanceID:      inst.ExternalInstanceID,
			ProxyType:               inst.ProxyType,
			AreaCode:                inst.AreaCode,
			AreaName:                inst.AreaName,
			CountryCode:             inst.CountryCode,
			CountryName:             inst.CountryName,
			CityCode:                inst.CityCode,
			CityName:                inst.CityName,
			Host:                    host,
			ExitIP:                  inst.ExitIP,
			Port:                    port,
			Ports:                   ports,
			Username:                username,
			Password:                password,
			AuthMode:                strings.TrimSpace(inst.AuthMode),
			ISPName:                 readSpecString(inst.ProviderMeta, "isp_name"),
			Protocol:                inst.Protocol,
			Status:                  inst.Status,
			PendingOperationID:      inst.PendingOperationID,
			PendingOperationStatus:  pendingOp.Status,
			PendingOperationOrderNo: pendingOp.LocalOrderNo,
			UserNote:                inst.UserNote,
			NativeType:              inst.NativeType,
			Mbps:                    inst.Mbps,
			IsSpecialOffer:          inst.IsSpecialOffer,
			ActivatedAt:             inst.ActivatedAt,
			ExpireAt:                inst.ExpireAt,
			RenewCutoffAt:           renewCutoffAt,
			LastSyncedAt:            inst.LastSyncedAt,
			CreatedAt:               inst.CreatedAt,
			UpdatedAt:               inst.UpdatedAt,
			Capabilities:            caps,
			CanRenew:                canRenew,
			RenewPlans:              userPlans,
			CanChangeBandwidth:      canChangeBandwidth,
			BandwidthStepMbps:       bandwidthStepMbps,
			BandwidthOptions:        bandwidthOptions,
		})
	}
	return views, nil
}

func (s *Service) buildAdminInstanceViews(instances []domain.Instance) ([]domain.AdminInstanceView, error) {
	idx, err := s.loadEnrichmentIndex(instances)
	if err != nil {
		return nil, err
	}

	userIDSet := make(map[uint]struct{}, len(instances))
	userIDs := make([]uint, 0, len(instances))
	for _, inst := range instances {
		if inst.UserID == 0 {
			continue
		}
		if _, exists := userIDSet[inst.UserID]; !exists {
			userIDSet[inst.UserID] = struct{}{}
			userIDs = append(userIDs, inst.UserID)
		}
	}
	var userMap map[uint]staticipcontract.UserBrief
	if len(userIDs) > 0 {
		userMap, err = s.instances.ListUserBriefsByIDs(userIDs)
		if err != nil {
			return nil, err
		}
	}

	now := time.Now().UTC()
	views := make([]domain.AdminInstanceView, 0, len(instances))
	for _, inst := range instances {
		userBrief := userMap[inst.UserID]
		matched := idx.matchRenewPlans(inst)
		plansCopy := make([]domain.RenewPlan, len(matched))
		copy(plansCopy, matched)

		instCopy := inst
		instCopy.SourceType = inst.EffectiveSourceType()

		var (
			connName   string
			allowRenew bool
			caps       domain.Capabilities
			canRenew   bool
		)
		if inst.IsManual() {
			caps = domain.ManualCapabilities(idx.manualCutoffHours)
			liveCutoff := computeManualRenewCutoffAt(inst.ExpireAt, idx.manualCutoffHours)
			instCopy.RenewCutoffAt = liveCutoff
			allowRenew = inst.AllowRenew
			canRenew = canRenewManualInstance(caps, len(matched), instCopy, now)
		} else {
			conn := idx.connections[inst.ConnectionID]
			connName = conn.Name
			allowRenew = conn.AllowRenew
			caps = toDomainCapabilities(upstream.ProtocolCapabilities(inst.ProviderProtocol))
			canRenew = canRenewInstance(caps, conn, len(matched), inst, now)
		}

		views = append(views, domain.AdminInstanceView{
			Instance:        instCopy,
			UserEmail:       userBrief.Email,
			UserDisplayName: userBrief.DisplayName,
			ConnectionName:  connName,
			AllowRenew:      allowRenew,
			Capabilities:    caps,
			CanRenew:        canRenew,
			RenewPlans:      plansCopy,
		})
	}
	return views, nil
}

func canRenewManualInstance(caps domain.Capabilities, planCount int, inst domain.Instance, now time.Time) bool {
	if !caps.SupportsRenew || !inst.AllowRenew || planCount == 0 {
		return false
	}
	if inst.Status != constants.StaticIPStatusActive && inst.Status != constants.StaticIPStatusExpiringSoon {
		return false
	}
	if inst.ExpireAt == nil || inst.ExpireAt.IsZero() {
		return false
	}
	nowUTC := now.UTC()
	expireAt := inst.ExpireAt.UTC()
	if !nowUTC.Before(expireAt) {
		return false
	}
	if caps.RenewCutoffMinutes > 0 && !nowUTC.Add(time.Duration(caps.RenewCutoffMinutes)*time.Minute).Before(expireAt) {
		return false
	}
	return true
}

func canRenewInstance(caps domain.Capabilities, conn staticipcontract.ConnectionSummary, planCount int, inst domain.Instance, now time.Time) bool {
	if !caps.SupportsRenew || conn.Status != constants.ConnectionStatusActive || !conn.AllowRenew || planCount == 0 {
		return false
	}
	if inst.Status == constants.StaticIPStatusFailed || inst.Status == constants.StaticIPStatusReleased {
		return false
	}
	if !caps.SupportsExpiredRenew && inst.Status == constants.StaticIPStatusExpired {
		return false
	}
	nowUTC := now.UTC()
	if inst.RenewCutoffAt != nil && !inst.RenewCutoffAt.IsZero() && !nowUTC.Before(inst.RenewCutoffAt.UTC()) {
		return false
	}
	if inst.ExpireAt != nil && !inst.ExpireAt.IsZero() {
		expireAt := inst.ExpireAt.UTC()
		if !caps.SupportsExpiredRenew && !nowUTC.Before(expireAt) {
			return false
		}
		if caps.RenewCutoffMinutes > 0 && !nowUTC.Add(time.Duration(caps.RenewCutoffMinutes)*time.Minute).Before(expireAt) {
			return false
		}
	}
	return true
}

func extractInstancePorts(meta jsonmap.JSON) *domain.InstancePorts {
	if len(meta) == 0 {
		return nil
	}
	rawPorts, ok := meta["ports"]
	if !ok || rawPorts == nil {
		return nil
	}
	var out domain.InstancePorts
	switch typed := rawPorts.(type) {
	case map[string]string:
		out.HTTP = strings.TrimSpace(typed["http"])
		out.HTTPS = strings.TrimSpace(typed["https"])
		out.SOCKS5 = strings.TrimSpace(typed["socks5"])
	case map[string]any:
		out.HTTP = readSpecString(jsonmap.JSON(typed), "http")
		out.HTTPS = readSpecString(jsonmap.JSON(typed), "https")
		out.SOCKS5 = readSpecString(jsonmap.JSON(typed), "socks5")
	case jsonmap.JSON:
		out.HTTP = readSpecString(typed, "http")
		out.HTTPS = readSpecString(typed, "https")
		out.SOCKS5 = readSpecString(typed, "socks5")
	default:
		return nil
	}
	if out.HTTP == "" && out.HTTPS == "" && out.SOCKS5 == "" {
		return nil
	}
	return &out
}

func toDomainCapabilities(caps upstream.ProviderCapabilities) domain.Capabilities {
	return domain.Capabilities{
		SupportsCatalogSync:     caps.SupportsCatalogSync,
		SupportsRenew:           caps.SupportsRenew,
		MaxRenewBatchSize:       caps.MaxRenewBatchSize,
		SupportsUpstreamRefund:  caps.SupportsUpstreamRefund,
		SupportsChangePassword:  caps.SupportsChangePassword,
		SupportsChangeBandwidth: caps.SupportsChangeBandwidth,
		SupportsChangeProtocol:  caps.SupportsChangeProtocol,
		SupportsAuthModeSwitch:  caps.SupportsAuthModeSwitch,
		SupportsReplaceIP:       caps.SupportsReplaceIP,
		SupportsPerIPWhitelist:  caps.SupportsPerIPWhitelist,
		SupportsCancelOrder:     caps.SupportsCancelOrder,
		SupportsWebhook:         caps.SupportsWebhook,
		IdempotentOnReqOrderNo:  caps.IdempotentOnReqOrderNo,
		SupportsLiveQuote:       caps.SupportsLiveQuote,
		SupportsLiveStock:       caps.SupportsLiveStock,
		SupportsExpiredRenew:    caps.SupportsExpiredRenew,
		RenewCutoffMinutes:      caps.RenewCutoffMinutes,
		RenewScope:              caps.RenewScope,
		SupportsCustomPassword:  caps.SupportsCustomPassword,
	}
}

func (idx *enrichmentIndex) resolveBandwidthOptions(inst domain.Instance, caps domain.Capabilities, conn staticipcontract.ConnectionSummary, now time.Time) (bool, int, []int) {
	if !caps.SupportsChangeBandwidth || conn.Status != constants.ConnectionStatusActive {
		return false, 0, nil
	}
	if inst.Status != constants.StaticIPStatusActive && inst.Status != constants.StaticIPStatusExpiringSoon {
		return false, 0, nil
	}
	if inst.ExpireAt == nil || inst.ExpireAt.IsZero() || !now.UTC().Before(inst.ExpireAt.UTC()) {
		return false, 0, nil
	}
	if inst.Mbps <= 0 {
		return false, 0, nil
	}
	cfg := conn.PricingConfig
	if cfg.BandwidthStepMbps <= 0 || !cfg.BandwidthStepUpstreamPrice.GreaterThan(decimal.Zero) {
		return false, 0, nil
	}
	specKey := strings.TrimSpace(inst.SpecKey)
	if specKey == "" {
		return false, cfg.BandwidthStepMbps, nil
	}
	seen := make(map[int]struct{})
	options := make([]int, 0)
	for _, planSpecKey := range idx.specKeysByConn[inst.ConnectionID] {
		candidateMbps := parseTrailingSpecKeyMbps(planSpecKey)
		if candidateMbps <= inst.Mbps || (candidateMbps-inst.Mbps)%cfg.BandwidthStepMbps != 0 {
			continue
		}
		if domain.BuildMigratedSpecKey(specKey, candidateMbps) != planSpecKey {
			continue
		}
		if _, dup := seen[candidateMbps]; dup {
			continue
		}
		seen[candidateMbps] = struct{}{}
		options = append(options, candidateMbps)
	}
	sort.Ints(options)
	return len(options) > 0, cfg.BandwidthStepMbps, options
}

func parseTrailingSpecKeyMbps(specKey string) int {
	trimmed := strings.TrimSpace(specKey)
	sepIdx := strings.LastIndex(trimmed, ":")
	if sepIdx < 0 || sepIdx == len(trimmed)-1 {
		return 0
	}
	last := trimmed[sepIdx+1:]
	if len(last) > 1 && (last[len(last)-1] == 'm' || last[len(last)-1] == 'M') {
		last = last[:len(last)-1]
	}
	parsed, err := strconv.Atoi(last)
	if err != nil || parsed <= 0 {
		return 0
	}
	return parsed
}
