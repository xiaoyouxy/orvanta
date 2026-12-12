package gormstore

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	mappingdomain "github.com/dujiao-next/internal/modules/catalog/mapping/domain"
	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	fulfillmentdomain "github.com/dujiao-next/internal/modules/fulfillment/domain"
	orderdomain "github.com/dujiao-next/internal/modules/order/domain"
	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/persistence/gormutil"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store 实现 staticip 模块的全部 GORM 持久化端口。
type Store struct {
	db *gorm.DB
}

// RenewPlanStore 实现 RenewPlanRepository，避免 GetByID 与 InstanceRepository 签名冲突。
type RenewPlanStore struct {
	db *gorm.DB
}

var (
	_ staticipcontract.InstanceRepository       = (*Store)(nil)
	_ staticipcontract.BindingStore             = (*Store)(nil)
	_ staticipcontract.OperationRepository      = (*Store)(nil)
	_ staticipcontract.ManualTemplateRepository = (*Store)(nil)
	_ staticipcontract.ManualInstanceRepository = (*Store)(nil)
	_ staticipcontract.ManualRenewalRepository  = (*Store)(nil)
	_ staticipcontract.RenewPlanRepository      = (*RenewPlanStore)(nil)
)

// New 创建 staticip GORM 仓库。
func New(db *gorm.DB) *Store {
	if db == nil {
		panic("staticip gormstore: db is nil")
	}
	return &Store{db: db}
}

// RenewPlans 返回续费方案专用 GORM 仓储视图。
func (s *Store) RenewPlans() *RenewPlanStore {
	return &RenewPlanStore{db: s.db}
}

func (s *Store) GetByID(id uint) (*domain.Instance, error) {
	var inst domain.Instance
	if err := s.db.Where("deleted_at IS NULL").First(&inst, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &inst, nil
}

func (s *Store) ListByIDs(ids []uint) ([]domain.Instance, error) {
	if len(ids) == 0 {
		return []domain.Instance{}, nil
	}
	var items []domain.Instance
	if err := s.db.Where("deleted_at IS NULL AND id IN ?", ids).Order("id ASC").Find(&items).Error; err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Store) ListForExpiryScan(afterID uint, expiringBefore time.Time, limit int) ([]domain.Instance, error) {
	if limit <= 0 {
		limit = 200
	}
	var items []domain.Instance
	err := s.db.Where(
		"deleted_at IS NULL AND id > ? AND expire_at IS NOT NULL AND expire_at <= ? AND status IN ?",
		afterID,
		expiringBefore.UTC(),
		[]string{constants.StaticIPStatusActive, constants.StaticIPStatusExpiringSoon, constants.StaticIPStatusInStock},
	).Order("id ASC").Limit(limit).Find(&items).Error
	if err != nil {
		return nil, err
	}
	return items, nil
}

func (s *Store) UpdateStatusIfCurrent(id uint, fromStatus, toStatus string, now time.Time) (bool, error) {
	if id == 0 || strings.TrimSpace(fromStatus) == "" || strings.TrimSpace(toStatus) == "" {
		return false, staticipcontract.ErrInvalidInput
	}
	res := s.db.Model(&domain.Instance{}).
		Where("id = ? AND deleted_at IS NULL AND status = ?", id, fromStatus).
		Updates(map[string]any{
			"status":     toStatus,
			"updated_at": now.UTC(),
		})
	return res.RowsAffected > 0, res.Error
}

func (s *Store) ClaimExpiryReminder(id uint, expireAt time.Time, tierDays int, now time.Time) (bool, error) {
	if id == 0 || expireAt.IsZero() || tierDays <= 0 {
		return false, staticipcontract.ErrInvalidInput
	}
	normExpire := expireAt.UTC().Truncate(time.Second)
	res := s.db.Model(&domain.Instance{}).
		Where(
			"id = ? AND deleted_at IS NULL AND (reminded_expire_at IS NULL OR reminded_expire_at <> ? OR reminded_tier_days = 0 OR reminded_tier_days > ?)",
			id,
			normExpire,
			tierDays,
		).
		Updates(map[string]any{
			"reminded_tier_days": tierDays,
			"reminded_expire_at": normExpire,
			"updated_at":         now.UTC(),
		})
	return res.RowsAffected > 0, res.Error
}

func (s *Store) ReleaseByOrderID(orderID uint, reason string, now time.Time) (int64, error) {
	if orderID == 0 {
		return 0, nil
	}
	ts := now.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	trimmedReason := strings.TrimSpace(reason)
	var released int64
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var op domain.Operation
		opErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND local_order_id = ? AND status IN ?", orderID, []string{constants.StaticIPOperationStatusPending, constants.StaticIPOperationStatusPaid}).
			First(&op).Error
		if opErr != nil && !errors.Is(opErr, gorm.ErrRecordNotFound) {
			return opErr
		}
		if opErr == nil {
			meta := cloneJSONMap(op.ResultMeta)
			meta["terminated_at"] = ts.Format(time.RFC3339)
			if trimmedReason != "" {
				meta["termination_reason"] = trimmedReason
			}
			if err := tx.Model(&domain.Operation{}).
				Where("id = ? AND deleted_at IS NULL", op.ID).
				Updates(map[string]any{
					"status":         constants.StaticIPOperationStatusFailed,
					"failure_reason": trimmedReason,
					"result_meta":    meta,
					"updated_at":     ts,
				}).Error; err != nil {
				return err
			}
			if targetIDs := dedupeUintSlice([]uint(op.TargetInstanceIDs)); len(targetIDs) > 0 {
				if err := tx.Model(&domain.Instance{}).
					Where("id IN ? AND pending_operation_id = ? AND deleted_at IS NULL", targetIDs, op.ID).
					Updates(map[string]any{
						"pending_operation_id": 0,
						"updated_at":           ts,
					}).Error; err != nil {
					return err
				}
			}
		}

		var items []domain.Instance
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND order_id = ? AND status <> ?", orderID, constants.StaticIPStatusReleased).
			Find(&items).Error; err != nil {
			return err
		}
		for i := range items {
			if items[i].IsManual() {
				if items[i].PendingOperationID > 0 {
					continue
				}
				nextStatus := constants.StaticIPStatusExpired
				if items[i].ExpireAt != nil && items[i].ExpireAt.UTC().After(ts) {
					nextStatus = constants.StaticIPStatusInStock
				}
				res := tx.Model(&domain.Instance{}).
					Where("id = ? AND deleted_at IS NULL AND pending_operation_id = 0", items[i].ID).
					Updates(map[string]any{
						"user_id":            0,
						"order_id":           0,
						"order_no":           "",
						"user_note":          "",
						"activated_at":       nil,
						"status":             nextStatus,
						"reminded_tier_days": 0,
						"reminded_expire_at": nil,
						"updated_at":         ts,
					})
				if res.Error != nil {
					return res.Error
				}
				released += res.RowsAffected
				continue
			}

			meta := cloneJSONMap(items[i].ProviderMeta)
			meta["released_at"] = ts.Format(time.RFC3339)
			if trimmedReason != "" {
				meta["release_reason"] = trimmedReason
			}
			res := tx.Model(&domain.Instance{}).
				Where("id = ? AND deleted_at IS NULL AND status <> ?", items[i].ID, constants.StaticIPStatusReleased).
				Updates(map[string]any{
					"status":               constants.StaticIPStatusReleased,
					"pending_operation_id": 0,
					"provider_meta":        meta,
					"updated_at":           ts,
				})
			if res.Error != nil {
				return res.Error
			}
			released += res.RowsAffected
		}
		return nil
	})
	return released, err
}

func (s *Store) ReleaseByID(id uint, reason string, now time.Time) (*domain.Instance, error) {
	if id == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	ts := now.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	trimmedReason := strings.TrimSpace(reason)
	var result *domain.Instance
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var inst domain.Instance
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND id = ?", id).
			First(&inst).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if inst.Status == constants.StaticIPStatusReleased {
			cp := inst
			result = &cp
			return nil
		}
		if inst.IsManual() && inst.PendingOperationID > 0 {
			return staticipcontract.ErrInstanceOperationPending
		}
		meta := cloneJSONMap(inst.ProviderMeta)
		meta["released_at"] = ts.Format(time.RFC3339)
		if trimmedReason != "" {
			meta["release_reason"] = trimmedReason
		}
		if err := tx.Model(&domain.Instance{}).
			Where("id = ? AND deleted_at IS NULL", inst.ID).
			Updates(map[string]any{
				"status":               constants.StaticIPStatusReleased,
				"pending_operation_id": 0,
				"provider_meta":        meta,
				"updated_at":           ts,
			}).Error; err != nil {
			return err
		}
		inst.Status = constants.StaticIPStatusReleased
		inst.PendingOperationID = 0
		inst.ProviderMeta = meta
		inst.UpdatedAt = ts
		cp := inst
		result = &cp
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func cloneJSONMap(src jsonmap.JSON) jsonmap.JSON {
	out := make(jsonmap.JSON, len(src)+2)
	for k, v := range src {
		out[k] = v
	}
	return out
}

func (s *Store) GetByConnectionAndExternalID(connectionID uint, externalInstanceID string) (*domain.Instance, error) {
	var inst domain.Instance
	err := s.db.Where("deleted_at IS NULL AND connection_id = ? AND external_instance_id = ?", connectionID, externalInstanceID).First(&inst).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &inst, nil
}

func (s *Store) List(filter staticipcontract.InstanceListFilter) ([]domain.Instance, int64, error) {
	query := s.db.Model(&domain.Instance{}).Where("deleted_at IS NULL")
	if sourceType := strings.TrimSpace(filter.SourceType); sourceType != "" {
		if sourceType == constants.StaticIPSourceUpstream {
			query = query.Where("(source_type = ? OR source_type = '')", constants.StaticIPSourceUpstream)
		} else {
			query = query.Where("source_type = ?", sourceType)
		}
	}
	if filter.ManualTemplateID > 0 {
		query = query.Where("manual_template_id = ?", filter.ManualTemplateID)
	}
	if filter.LocalProductID > 0 {
		query = query.Where("local_product_id = ?", filter.LocalProductID)
	}
	if protocol := strings.TrimSpace(filter.Protocol); protocol != "" {
		query = query.Where("LOWER(protocol) = ?", strings.ToLower(protocol))
	}
	if filter.ExcludeExpired {
		query = query.Where("expire_at IS NOT NULL AND expire_at > ?", time.Now().UTC())
	}
	if filter.UserID > 0 {
		query = query.Where("user_id = ?", filter.UserID)
	}
	if filter.ConnectionID > 0 {
		query = query.Where("connection_id = ?", filter.ConnectionID)
	}
	if filter.OrderID > 0 {
		query = query.Where("order_id = ?", filter.OrderID)
	}
	if orderNo := strings.TrimSpace(filter.OrderNo); orderNo != "" {
		opInstanceIDs, err := s.listOperationTargetInstanceIDs("local_order_no = ?", orderNo)
		if err != nil {
			return nil, 0, err
		}
		if len(opInstanceIDs) > 0 {
			query = query.Where("(order_no = ? OR id IN ?)", orderNo, opInstanceIDs)
		} else {
			query = query.Where("order_no = ?", orderNo)
		}
	}
	if filter.ProcurementOrderID > 0 {
		opInstanceIDs, err := s.listOperationTargetInstanceIDs("procurement_order_id = ?", filter.ProcurementOrderID)
		if err != nil {
			return nil, 0, err
		}
		if len(opInstanceIDs) > 0 {
			query = query.Where("(procurement_order_id = ? OR id IN ?)", filter.ProcurementOrderID, opInstanceIDs)
		} else {
			query = query.Where("procurement_order_id = ?", filter.ProcurementOrderID)
		}
	}
	if upstreamOrderNo := strings.TrimSpace(filter.UpstreamOrderNo); upstreamOrderNo != "" {
		query = query.Where("LOWER(upstream_order_no) LIKE ?", "%"+strings.ToLower(upstreamOrderNo)+"%")
	}
	if countryCode := strings.TrimSpace(filter.CountryCode); countryCode != "" {
		query = query.Where("UPPER(country_code) = ?", strings.ToUpper(countryCode))
	}
	if userEmail := strings.TrimSpace(filter.UserEmail); userEmail != "" {
		query = query.Where(
			"user_id IN (SELECT users.id FROM users WHERE users.deleted_at IS NULL AND LOWER(users.email) LIKE ?)",
			"%"+strings.ToLower(userEmail)+"%",
		)
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		query = query.Where("status = ?", status)
	}
	if exitIP := strings.TrimSpace(filter.ExitIP); exitIP != "" {
		query = query.Where("exit_ip = ?", exitIP)
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		pattern := "%" + strings.ToLower(keyword) + "%"
		if filter.UserID > 0 {
			query = query.Where(
				"LOWER(exit_ip) LIKE ? OR LOWER(host) LIKE ? OR LOWER(order_no) LIKE ? OR LOWER(upstream_order_no) LIKE ? OR LOWER(external_instance_id) LIKE ? OR LOWER(country_code) LIKE ? OR LOWER(country_name) LIKE ? OR LOWER(city_name) LIKE ? OR LOWER(user_note) LIKE ?",
				pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern,
			)
		} else {
			query = query.Where(
				"LOWER(exit_ip) LIKE ? OR LOWER(host) LIKE ? OR LOWER(order_no) LIKE ? OR LOWER(upstream_order_no) LIKE ? OR LOWER(external_instance_id) LIKE ? OR LOWER(country_code) LIKE ? OR LOWER(country_name) LIKE ? OR LOWER(city_name) LIKE ? OR LOWER(user_note) LIKE ? OR LOWER(admin_note) LIKE ?",
				pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern,
			)
		}
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	page := filter.Page
	if page <= 0 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}

	var items []domain.Instance
	if err := query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (s *Store) listOperationTargetInstanceIDs(whereClause string, arg any) ([]uint, error) {
	var ops []domain.Operation
	if err := s.db.Model(&domain.Operation{}).
		Select("target_instance_ids").
		Where("deleted_at IS NULL AND "+whereClause, arg).
		Find(&ops).Error; err != nil {
		return nil, err
	}
	if len(ops) == 0 {
		return nil, nil
	}
	ids := make([]uint, 0, len(ops))
	for _, op := range ops {
		ids = append(ids, op.TargetInstanceIDs...)
	}
	return dedupeUintSlice(ids), nil
}

func (s *Store) ListUserBriefsByIDs(userIDs []uint) (map[uint]staticipcontract.UserBrief, error) {
	uniqueIDs := dedupeUintSlice(userIDs)
	result := make(map[uint]staticipcontract.UserBrief, len(uniqueIDs))
	if len(uniqueIDs) == 0 {
		return result, nil
	}
	var rows []struct {
		ID          uint
		Email       string
		DisplayName string
	}
	if err := s.db.Table("users").
		Select("id, email, display_name").
		Where("deleted_at IS NULL AND id IN ?", uniqueIDs).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ID] = staticipcontract.UserBrief{
			ID:          row.ID,
			Email:       row.Email,
			DisplayName: row.DisplayName,
		}
	}
	return result, nil
}

func (s *Store) SummarizeByUser(userID uint) (staticipcontract.UserInstanceSummary, error) {
	var summary staticipcontract.UserInstanceSummary
	if userID == 0 {
		return summary, nil
	}
	var rows []struct {
		Status string
		Count  int64
	}
	err := s.db.Model(&domain.Instance{}).
		Select("status, COUNT(*) AS count").
		Where("user_id = ? AND deleted_at IS NULL", userID).
		Group("status").
		Scan(&rows).Error
	if err != nil {
		return summary, err
	}
	for _, row := range rows {
		summary.Total += row.Count
		switch row.Status {
		case constants.StaticIPStatusActive:
			summary.Active += row.Count
		case constants.StaticIPStatusExpiringSoon:
			summary.ExpiringSoon += row.Count
		case constants.StaticIPStatusExpired:
			summary.Expired += row.Count
		case constants.StaticIPStatusProvisioning:
			summary.Provisioning += row.Count
		case constants.StaticIPStatusFailed:
			summary.Failed += row.Count
		case constants.StaticIPStatusReleased:
			summary.Released += row.Count
		}
	}
	return summary, nil
}

func (s *Store) UpsertBatch(instances []*domain.Instance) error {
	if len(instances) == 0 {
		return nil
	}
	now := time.Now().UTC()
	return s.db.Transaction(func(tx *gorm.DB) error {
		for _, inst := range instances {
			if inst == nil {
				continue
			}
			inst.ActivatedAt = normalizeTimePtrUTC(inst.ActivatedAt)
			inst.ExpireAt = normalizeTimePtrUTC(inst.ExpireAt)
			inst.RenewCutoffAt = normalizeTimePtrUTC(inst.RenewCutoffAt)
			inst.LastSyncedAt = normalizeTimePtrUTC(inst.LastSyncedAt)
			inst.RemindedExpireAt = normalizeTimePtrUTC(inst.RemindedExpireAt)
			var existing domain.Instance
			err := tx.Unscoped().
				Where("connection_id = ? AND external_instance_id = ?", inst.ConnectionID, inst.ExternalInstanceID).
				First(&existing).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				if inst.CreatedAt.IsZero() {
					inst.CreatedAt = now
				}
				inst.UpdatedAt = now
				if createErr := tx.Create(inst).Error; createErr != nil {
					return createErr
				}
				continue
			}
			if err != nil {
				return err
			}

			updates := map[string]any{
				"user_id":              inst.UserID,
				"order_id":             inst.OrderID,
				"order_no":             inst.OrderNo,
				"procurement_order_id": inst.ProcurementOrderID,
				"provider_protocol":    inst.ProviderProtocol,
				"local_product_id":     inst.LocalProductID,
				"local_sku_id":         inst.LocalSKUID,
				"product_line_id":      inst.ProductLineID,
				"upstream_order_no":    inst.UpstreamOrderNo,
				"spec_key":             inst.SpecKey,
				"proxy_type":           inst.ProxyType,
				"area_code":            inst.AreaCode,
				"area_name":            inst.AreaName,
				"country_code":         inst.CountryCode,
				"country_name":         inst.CountryName,
				"city_code":            inst.CityCode,
				"city_name":            inst.CityName,
				"host":                 inst.Host,
				"exit_ip":              inst.ExitIP,
				"port":                 inst.Port,
				"username":             inst.Username,
				"password":             inst.Password,
				"auth_mode":            inst.AuthMode,
				"protocol":             inst.Protocol,
				"status":               inst.Status,
				"native_type":          inst.NativeType,
				"mbps":                 inst.Mbps,
				"is_special_offer":     inst.IsSpecialOffer,
				"activated_at":         inst.ActivatedAt,
				"expire_at":            inst.ExpireAt,
				"renew_cutoff_at":      inst.RenewCutoffAt,
				"last_synced_at":       inst.LastSyncedAt,
				"provider_meta":        inst.ProviderMeta,
				"deleted_at":           nil,
				"updated_at":           now,
			}
			if updateErr := tx.Unscoped().Model(&domain.Instance{}).Where("id = ?", existing.ID).Updates(updates).Error; updateErr != nil {
				return updateErr
			}
			inst.ID = existing.ID
		}
		return nil
	})
}

func (s *Store) UpdateSyncedFields(instance *domain.Instance) error {
	if instance == nil || instance.ID == 0 {
		return staticipcontract.ErrInvalidInput
	}
	now := time.Now().UTC()
	if instance.UpdatedAt.IsZero() {
		instance.UpdatedAt = now
	}
	instance.ActivatedAt = normalizeTimePtrUTC(instance.ActivatedAt)
	instance.LastSyncedAt = normalizeTimePtrUTC(instance.LastSyncedAt)
	return s.db.Model(&domain.Instance{}).
		Where("id = ? AND deleted_at IS NULL", instance.ID).
		Updates(map[string]any{
			"proxy_type":       instance.ProxyType,
			"area_code":        instance.AreaCode,
			"area_name":        instance.AreaName,
			"country_code":     instance.CountryCode,
			"country_name":     instance.CountryName,
			"city_code":        instance.CityCode,
			"city_name":        instance.CityName,
			"host":             instance.Host,
			"exit_ip":          instance.ExitIP,
			"port":             instance.Port,
			"auth_mode":        instance.AuthMode,
			"protocol":         instance.Protocol,
			"native_type":      instance.NativeType,
			"is_special_offer": instance.IsSpecialOffer,
			"activated_at":     instance.ActivatedAt,
			"last_synced_at":   instance.LastSyncedAt,
			"provider_meta":    instance.ProviderMeta,
			"updated_at":       instance.UpdatedAt,
		}).Error
}

func (s *Store) UpdateExpireAtIfUnchanged(id uint, expectedExpireAt, newExpireAt, newRenewCutoffAt *time.Time, newStatus string, now time.Time) (bool, error) {
	if id == 0 {
		return false, staticipcontract.ErrInvalidInput
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	expectedUTC := normalizeTimePtrUTC(expectedExpireAt)
	newExpireUTC := normalizeTimePtrUTC(newExpireAt)
	newCutoffUTC := normalizeTimePtrUTC(newRenewCutoffAt)
	trimmedStatus := strings.TrimSpace(newStatus)

	var updated bool
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var current domain.Instance
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id", "expire_at", "status").
			Where("deleted_at IS NULL AND id = ?", id).
			First(&current).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if (current.ExpireAt == nil) != (expectedUTC == nil) {
			return nil
		}
		if current.ExpireAt != nil && !current.ExpireAt.UTC().Equal(expectedUTC.UTC()) {
			return nil
		}

		updates := map[string]any{
			"expire_at":       newExpireUTC,
			"renew_cutoff_at": newCutoffUTC,
			"updated_at":      now,
		}
		if trimmedStatus != "" {
			updates["status"] = trimmedStatus
		}
		res := tx.Model(&domain.Instance{}).
			Where("id = ? AND deleted_at IS NULL", id).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		updated = res.RowsAffected > 0
		return nil
	})
	return updated, err
}

func (s *Store) UpdateCredentialsColumn(id uint, newUsername, newPassword string, now time.Time) error {
	trimmedPass := strings.TrimSpace(newPassword)
	if id == 0 || trimmedPass == "" {
		return staticipcontract.ErrInvalidInput
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	updates := map[string]any{
		"password":       trimmedPass,
		"last_synced_at": &now,
		"updated_at":     now,
	}
	if trimmedUser := strings.TrimSpace(newUsername); trimmedUser != "" {
		updates["username"] = trimmedUser
	}
	res := s.db.Model(&domain.Instance{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return staticipcontract.ErrNotFound
	}
	return nil
}

func (s *Store) UpdateUserNote(id uint, note string, updatedAt time.Time) error {
	if id == 0 {
		return staticipcontract.ErrInvalidInput
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	} else {
		updatedAt = updatedAt.UTC()
	}
	res := s.db.Model(&domain.Instance{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Updates(map[string]any{
			"user_note":  note,
			"updated_at": updatedAt,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return staticipcontract.ErrNotFound
	}
	return nil
}

func (s *Store) UpdateCredentialsIfUnchanged(id uint, expectedUsername, expectedPassword, newUsername, newPassword string, now time.Time) (bool, error) {
	trimmedPass := strings.TrimSpace(newPassword)
	if id == 0 || trimmedPass == "" {
		return false, staticipcontract.ErrInvalidInput
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	var updated bool
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var current domain.Instance
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id", "username", "password").
			Where("deleted_at IS NULL AND id = ?", id).
			First(&current).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if current.Username != expectedUsername || current.Password != expectedPassword {
			return nil
		}
		updates := map[string]any{
			"password":   trimmedPass,
			"updated_at": now,
		}
		if trimmedUser := strings.TrimSpace(newUsername); trimmedUser != "" {
			updates["username"] = trimmedUser
		}
		res := tx.Model(&domain.Instance{}).
			Where("id = ? AND deleted_at IS NULL", id).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		updated = res.RowsAffected > 0
		return nil
	})
	return updated, err
}

func (s *Store) UpdateBandwidthIfUnchanged(id uint, expectedMbps, newMbps int, nextSpecKey string, now time.Time) (bool, error) {
	if id == 0 || newMbps <= 0 {
		return false, staticipcontract.ErrInvalidInput
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	updates := map[string]any{
		"mbps":         newMbps,
		"local_sku_id": 0,
		"updated_at":   now,
	}
	if trimmed := strings.TrimSpace(nextSpecKey); trimmed != "" {
		updates["spec_key"] = trimmed
	}
	res := s.db.Model(&domain.Instance{}).
		Where("id = ? AND mbps = ? AND deleted_at IS NULL", id, expectedMbps).
		Updates(updates)
	return res.RowsAffected > 0, res.Error
}

func (s *RenewPlanStore) GetByID(id uint) (*domain.RenewPlan, error) {
	if id == 0 {
		return nil, nil
	}
	var plan domain.RenewPlan
	if err := s.db.Where("deleted_at IS NULL").First(&plan, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &plan, nil
}

func (s *RenewPlanStore) ListByConnectionAndSKU(connectionID, localSKUID uint, activeOnly bool) ([]domain.RenewPlan, error) {
	query := s.db.Model(&domain.RenewPlan{}).
		Where("deleted_at IS NULL AND connection_id = ? AND local_sku_id = ?", connectionID, localSKUID)
	if activeOnly {
		query = query.Where("is_active = ?", true)
	}
	var plans []domain.RenewPlan
	if err := query.Order("sort_order ASC, duration_days ASC, id ASC").Find(&plans).Error; err != nil {
		return nil, err
	}
	return plans, nil
}

func (s *RenewPlanStore) ListActiveByConnectionIDs(connectionIDs []uint) ([]domain.RenewPlan, error) {
	if len(connectionIDs) == 0 {
		return []domain.RenewPlan{}, nil
	}
	var plans []domain.RenewPlan
	if err := s.db.Model(&domain.RenewPlan{}).
		Where("deleted_at IS NULL AND is_active = ? AND connection_id IN ?", true, connectionIDs).
		Order("sort_order ASC, duration_days ASC, id ASC").
		Find(&plans).Error; err != nil {
		return nil, err
	}
	return plans, nil
}

func (s *RenewPlanStore) ListActiveByConnectionAndSpecKey(connectionID uint, specKey string) ([]domain.RenewPlan, error) {
	trimmedKey := strings.TrimSpace(specKey)
	if connectionID == 0 || trimmedKey == "" {
		return []domain.RenewPlan{}, nil
	}
	var plans []domain.RenewPlan
	if err := s.db.Model(&domain.RenewPlan{}).
		Where("deleted_at IS NULL AND is_active = ? AND connection_id = ? AND spec_key = ?", true, connectionID, trimmedKey).
		Order("sort_order ASC, duration_days ASC, id ASC").
		Find(&plans).Error; err != nil {
		return nil, err
	}
	return plans, nil
}

func (s *RenewPlanStore) ReplaceForConnectionSKU(connectionID, localSKUID uint, plans []domain.RenewPlan) error {
	now := time.Now().UTC()
	return s.db.Transaction(func(tx *gorm.DB) error {
		return replaceRenewPlansTx(tx, connectionID, localSKUID, plans, now)
	})
}

func (s *Store) GetByOrderID(orderID uint) (*domain.Operation, error) {
	if orderID == 0 {
		return nil, nil
	}
	var op domain.Operation
	if err := s.db.Where("deleted_at IS NULL AND local_order_id = ?", orderID).First(&op).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &op, nil
}

// CreateRenewOrderRecord 在单事务内原子写入 orders、order_items 与 static_ip_operations。
func (s *Store) CreateRenewOrderRecord(order *orderdomain.Order, item *orderdomain.OrderItem, op *domain.Operation) error {
	return s.CreateOperationOrderRecord(order, item, op)
}

func (s *Store) CreateOperationOrderRecord(order *orderdomain.Order, item *orderdomain.OrderItem, op *domain.Operation) error {
	if order == nil || item == nil || op == nil {
		return staticipcontract.ErrInvalidInput
	}
	targetIDs := dedupeUintSlice([]uint(op.TargetInstanceIDs))
	slices.Sort(targetIDs)
	return s.db.Transaction(func(tx *gorm.DB) error {
		if strings.TrimSpace(op.SourceType) == constants.StaticIPSourceManual && len(targetIDs) > 0 {
			var initialOrderIDs []uint
			if err := tx.Model(&domain.Instance{}).
				Distinct("order_id").
				Where("deleted_at IS NULL AND id IN ? AND order_id > 0", targetIDs).
				Order("order_id ASC").
				Pluck("order_id", &initialOrderIDs).Error; err != nil {
				return err
			}
			lockedOrderSet := make(map[uint]struct{}, len(initialOrderIDs))
			if len(initialOrderIDs) > 0 {
				var lockedOrders []orderdomain.Order
				if err := tx.Clauses(gormutil.LockForNoKeyUpdate()).
					Where("deleted_at IS NULL AND id IN ?", initialOrderIDs).
					Order("id ASC").
					Find(&lockedOrders).Error; err != nil {
					return err
				}
				for _, lo := range lockedOrders {
					lockedOrderSet[lo.ID] = struct{}{}
					if lo.Status == constants.OrderStatusRefunded {
						return staticipcontract.ErrInstanceNotRenewable
					}
				}
			}
			var lockedInstances []domain.Instance
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("deleted_at IS NULL AND id IN ?", targetIDs).
				Order("id ASC").
				Find(&lockedInstances).Error; err != nil {
				return err
			}
			if len(lockedInstances) != len(targetIDs) {
				return staticipcontract.ErrInstanceNotRenewable
			}
			for _, inst := range lockedInstances {
				if inst.UserID != op.UserID || inst.Status == constants.StaticIPStatusReleased || inst.Status == constants.StaticIPStatusInStock {
					return staticipcontract.ErrInstanceNotRenewable
				}
				if inst.PendingOperationID != 0 {
					return staticipcontract.ErrInstanceOperationPending
				}
				if inst.OrderID > 0 {
					if _, checked := lockedOrderSet[inst.OrderID]; !checked {
						var initOrder orderdomain.Order
						if err := tx.Where("deleted_at IS NULL AND id = ?", inst.OrderID).First(&initOrder).Error; err == nil && initOrder.Status == constants.OrderStatusRefunded {
							return staticipcontract.ErrInstanceNotRenewable
						}
					}
				}
			}
		}
		if err := tx.Create(order).Error; err != nil {
			return err
		}
		item.OrderID = order.ID
		if err := tx.Create(item).Error; err != nil {
			return err
		}
		op.LocalOrderID = order.ID
		op.LocalOrderNo = order.OrderNo
		if err := tx.Create(op).Error; err != nil {
			return err
		}
		if len(targetIDs) > 0 {
			claimAt := op.CreatedAt
			if claimAt.IsZero() {
				claimAt = time.Now().UTC()
			}
			res := tx.Model(&domain.Instance{}).
				Where("id IN ? AND pending_operation_id = 0 AND deleted_at IS NULL", targetIDs).
				Updates(map[string]any{
					"pending_operation_id": op.ID,
					"updated_at":           claimAt,
				})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != int64(len(targetIDs)) {
				return staticipcontract.ErrInstanceOperationPending
			}
		}
		return nil
	})
}

func (s *Store) ApplyRenewFulfillment(cmd staticipcontract.ApplyRenewFulfillmentCommand) (*domain.Operation, error) {
	if cmd.OperationID == 0 || cmd.LocalOrderID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	completedAt := cmd.CompletedAt.UTC()
	if completedAt.IsZero() {
		completedAt = time.Now().UTC()
	}

	var result domain.Operation
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var op domain.Operation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND id = ?", cmd.OperationID).
			First(&op).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return staticipcontract.ErrNotFound
			}
			return err
		}

		if op.Status == constants.StaticIPOperationStatusCompleted {
			if err := ensureRenewFulfillmentRecordTx(tx, cmd.LocalOrderID, cmd.FulfillmentPayload, cmd.FulfillmentDeliveryData, completedAt, false); err != nil {
				return err
			}
			result = op
			return nil
		}
		if op.Status != constants.StaticIPOperationStatusPending {
			return fmt.Errorf("static ip operation %d cannot apply fulfillment in status %q", op.ID, op.Status)
		}

		instanceIDs := make([]uint, 0, len(cmd.Updates))
		for _, u := range cmd.Updates {
			if u.InstanceID > 0 && !u.ExpireAt.IsZero() {
				instanceIDs = append(instanceIDs, u.InstanceID)
			}
		}
		protocolByInstID := make(map[uint]string, len(instanceIDs))
		if len(instanceIDs) > 0 {
			var rows []struct {
				ID               uint
				ProviderProtocol string
			}
			if err := tx.Model(&domain.Instance{}).
				Select("id", "provider_protocol").
				Where("deleted_at IS NULL AND id IN ?", instanceIDs).
				Find(&rows).Error; err != nil {
				return err
			}
			for _, row := range rows {
				protocolByInstID[row.ID] = strings.TrimSpace(row.ProviderProtocol)
			}
		}
		var connProtocol string
		needConnProtocol := false
		for _, id := range instanceIDs {
			if protocolByInstID[id] == "" {
				needConnProtocol = true
				break
			}
		}
		if needConnProtocol && op.ConnectionID > 0 {
			var conn siteconnectiondomain.Connection
			if err := tx.Select("protocol").Where("deleted_at IS NULL AND id = ?", op.ConnectionID).First(&conn).Error; err == nil {
				connProtocol = strings.TrimSpace(conn.Protocol)
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}

		for _, u := range cmd.Updates {
			if u.InstanceID == 0 || u.ExpireAt.IsZero() {
				continue
			}
			expireUTC := u.ExpireAt.UTC()
			protocol := protocolByInstID[u.InstanceID]
			if protocol == "" {
				protocol = connProtocol
			}
			var renewCutoffAt *time.Time
			if cutoffMinutes := upstream.ProtocolCapabilities(protocol).RenewCutoffMinutes; cutoffMinutes > 0 {
				cutoff := expireUTC.Add(-time.Duration(cutoffMinutes) * time.Minute)
				renewCutoffAt = &cutoff
			}
			updates := map[string]any{
				"expire_at":          expireUTC,
				"renew_cutoff_at":    renewCutoffAt,
				"status":             constants.StaticIPStatusActive,
				"last_synced_at":     completedAt,
				"reminded_tier_days": 0,
				"reminded_expire_at": nil,
				"updated_at":         completedAt,
			}
			if v := strings.TrimSpace(u.Host); v != "" {
				updates["host"] = v
			}
			if v := strings.TrimSpace(u.ExitIP); v != "" {
				updates["exit_ip"] = v
			}
			if v := strings.TrimSpace(u.Port); v != "" {
				updates["port"] = v
			}
			if v := strings.TrimSpace(u.Protocol); v != "" {
				updates["protocol"] = v
			}
			if u.Mbps > 0 {
				updates["mbps"] = u.Mbps
			}
			if len(u.ProviderMeta) > 0 {
				updates["provider_meta"] = u.ProviderMeta
			}
			if err := tx.Model(&domain.Instance{}).
				Where("id = ? AND deleted_at IS NULL", u.InstanceID).
				Updates(updates).Error; err != nil {
				return err
			}
		}

		opUpdates := map[string]any{
			"status":               constants.StaticIPOperationStatusCompleted,
			"procurement_order_id": cmd.ProcurementOrderID,
			"result_meta":          cmd.Receipt,
			"completed_at":         completedAt,
			"updated_at":           completedAt,
		}
		if err := tx.Model(&domain.Operation{}).
			Where("id = ? AND deleted_at IS NULL", op.ID).
			Updates(opUpdates).Error; err != nil {
			return err
		}

		releaseIDs := []uint(op.TargetInstanceIDs)
		if len(releaseIDs) == 0 {
			releaseIDs = instanceIDs
		}
		if len(releaseIDs) > 0 {
			if err := tx.Model(&domain.Instance{}).
				Where("id IN ? AND pending_operation_id = ? AND deleted_at IS NULL", releaseIDs, op.ID).
				Updates(map[string]any{
					"pending_operation_id": 0,
					"updated_at":           completedAt,
				}).Error; err != nil {
				return err
			}
		}

		if err := ensureRenewFulfillmentRecordTx(tx, cmd.LocalOrderID, cmd.FulfillmentPayload, cmd.FulfillmentDeliveryData, completedAt, true); err != nil {
			return err
		}

		op.Status = constants.StaticIPOperationStatusCompleted
		op.ProcurementOrderID = cmd.ProcurementOrderID
		op.ResultMeta = cmd.Receipt
		op.CompletedAt = &completedAt
		op.UpdatedAt = completedAt
		result = op
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *Store) ApplyBandwidthChangeFulfillment(cmd staticipcontract.ApplyBandwidthChangeFulfillmentCommand) (*domain.Operation, error) {
	if cmd.OperationID == 0 || cmd.LocalOrderID == 0 || cmd.TargetMbps <= 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	completedAt := cmd.CompletedAt.UTC()
	if completedAt.IsZero() {
		completedAt = time.Now().UTC()
	}

	var result domain.Operation
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var op domain.Operation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND id = ?", cmd.OperationID).
			First(&op).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return staticipcontract.ErrNotFound
			}
			return err
		}

		if op.Status == constants.StaticIPOperationStatusCompleted {
			if err := ensureOperationFulfillmentRecordTx(tx, cmd.LocalOrderID, constants.ProcurementActionChangeBandwidth, cmd.FulfillmentPayload, cmd.FulfillmentDeliveryData, completedAt, false); err != nil {
				return err
			}
			result = op
			return nil
		}
		if op.Status != constants.StaticIPOperationStatusPending {
			return fmt.Errorf("static ip operation %d cannot apply fulfillment in status %q", op.ID, op.Status)
		}

		targetIDs := dedupeUintSlice([]uint(op.TargetInstanceIDs))
		if cmd.InstanceID > 0 {
			targetIDs = []uint{cmd.InstanceID}
		}
		if len(targetIDs) == 0 {
			return staticipcontract.ErrInvalidInput
		}

		var rows []struct {
			ID      uint
			SpecKey string
		}
		if err := tx.Model(&domain.Instance{}).
			Select("id", "spec_key").
			Where("deleted_at IS NULL AND id IN ?", targetIDs).
			Find(&rows).Error; err != nil {
			return err
		}

		explicitSpecKey := strings.TrimSpace(cmd.NextSpecKey)
		for _, row := range rows {
			nextSpecKey := explicitSpecKey
			if nextSpecKey == "" {
				nextSpecKey = domain.BuildMigratedSpecKey(row.SpecKey, cmd.TargetMbps)
			}
			instUpdates := map[string]any{
				"mbps":           cmd.TargetMbps,
				"local_sku_id":   0,
				"last_synced_at": completedAt,
				"updated_at":     completedAt,
			}
			if nextSpecKey != "" {
				instUpdates["spec_key"] = nextSpecKey
			}
			if err := tx.Model(&domain.Instance{}).
				Where("id = ? AND deleted_at IS NULL", row.ID).
				Updates(instUpdates).Error; err != nil {
				return err
			}
		}

		opUpdates := map[string]any{
			"status":               constants.StaticIPOperationStatusCompleted,
			"procurement_order_id": cmd.ProcurementOrderID,
			"result_meta":          cmd.Receipt,
			"completed_at":         completedAt,
			"updated_at":           completedAt,
		}
		if err := tx.Model(&domain.Operation{}).
			Where("id = ? AND deleted_at IS NULL", op.ID).
			Updates(opUpdates).Error; err != nil {
			return err
		}

		releaseIDs := dedupeUintSlice([]uint(op.TargetInstanceIDs))
		if len(releaseIDs) == 0 {
			releaseIDs = targetIDs
		}
		if len(releaseIDs) > 0 {
			if err := tx.Model(&domain.Instance{}).
				Where("id IN ? AND pending_operation_id = ? AND deleted_at IS NULL", releaseIDs, op.ID).
				Updates(map[string]any{
					"pending_operation_id": 0,
					"updated_at":           completedAt,
				}).Error; err != nil {
				return err
			}
		}

		if err := ensureOperationFulfillmentRecordTx(tx, cmd.LocalOrderID, constants.ProcurementActionChangeBandwidth, cmd.FulfillmentPayload, cmd.FulfillmentDeliveryData, completedAt, true); err != nil {
			return err
		}

		op.Status = constants.StaticIPOperationStatusCompleted
		op.ProcurementOrderID = cmd.ProcurementOrderID
		op.ResultMeta = cmd.Receipt
		op.CompletedAt = &completedAt
		op.UpdatedAt = completedAt
		result = op
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *Store) MarkTerminatedByOrderID(localOrderID uint, status, reason string, now time.Time) error {
	if localOrderID == 0 {
		return nil
	}
	targetStatus := strings.TrimSpace(status)
	if targetStatus != constants.StaticIPOperationStatusFailed && targetStatus != constants.StaticIPOperationStatusCanceled {
		return staticipcontract.ErrInvalidInput
	}

	var probes []struct {
		ID     uint
		Status string
	}
	if err := s.db.Model(&domain.Operation{}).
		Select("id", "status").
		Where("deleted_at IS NULL AND local_order_id = ?", localOrderID).
		Limit(1).
		Find(&probes).Error; err != nil {
		return err
	}
	if len(probes) == 0 || probes[0].Status != constants.StaticIPOperationStatusPending {
		return nil
	}

	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	trimmedReason := strings.TrimSpace(reason)

	return s.db.Transaction(func(tx *gorm.DB) error {
		var op domain.Operation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND local_order_id = ?", localOrderID).
			First(&op).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if op.Status != constants.StaticIPOperationStatusPending {
			return nil
		}

		meta := cloneOperationMeta(op.ResultMeta)
		if trimmedReason != "" {
			meta["termination_reason"] = trimmedReason
		}
		meta["terminated_at"] = now.Format(time.RFC3339)

		res := tx.Model(&domain.Operation{}).
			Where("id = ? AND status = ? AND deleted_at IS NULL", op.ID, constants.StaticIPOperationStatusPending).
			Updates(map[string]any{
				"status":      targetStatus,
				"result_meta": meta,
				"updated_at":  now,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}

		return tx.Model(&domain.Instance{}).
			Where("pending_operation_id = ? AND deleted_at IS NULL", op.ID).
			Updates(map[string]any{
				"pending_operation_id": 0,
				"updated_at":           now,
			}).Error
	})
}

var errReopenOperationConflict = errors.New("static ip reopen operation conflict")

func (s *Store) ReopenCanceledForOrder(orderID uint, now time.Time) (*domain.Operation, bool, error) {
	if orderID == 0 {
		return nil, false, nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	var result domain.Operation
	var opID uint
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var op domain.Operation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND local_order_id = ?", orderID).
			First(&op).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		opID = op.ID
		if op.Status != constants.StaticIPOperationStatusCanceled {
			result = op
			return nil
		}

		targetIDs := dedupeUintSlice([]uint(op.TargetInstanceIDs))
		if len(targetIDs) > 0 {
			claimRes := tx.Model(&domain.Instance{}).
				Where("id IN ? AND pending_operation_id = 0 AND deleted_at IS NULL", targetIDs).
				Updates(map[string]any{
					"pending_operation_id": op.ID,
					"updated_at":           now,
				})
			if claimRes.Error != nil {
				return claimRes.Error
			}
			if claimRes.RowsAffected != int64(len(targetIDs)) {
				return errReopenOperationConflict
			}
		}

		if err := tx.Model(&domain.Operation{}).
			Where("id = ? AND status = ? AND deleted_at IS NULL", op.ID, constants.StaticIPOperationStatusCanceled).
			Updates(map[string]any{
				"status":     constants.StaticIPOperationStatusPending,
				"updated_at": now,
			}).Error; err != nil {
			return err
		}
		op.Status = constants.StaticIPOperationStatusPending
		op.UpdatedAt = now
		result = op
		return nil
	})
	if errors.Is(err, errReopenOperationConflict) {
		const conflictReason = "reopen conflict: target static ip instance already has a pending operation"
		var conflicted domain.Operation
		markErr := s.db.Transaction(func(tx *gorm.DB) error {
			var op domain.Operation
			if qErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("deleted_at IS NULL AND id = ?", opID).
				First(&op).Error; qErr != nil {
				return qErr
			}
			if op.Status != constants.StaticIPOperationStatusCanceled {
				conflicted = op
				return nil
			}
			meta := cloneOperationMeta(op.ResultMeta)
			meta["operation_conflict"] = true
			meta["termination_reason"] = conflictReason
			meta["terminated_at"] = now.Format(time.RFC3339)
			if uErr := tx.Model(&domain.Operation{}).
				Where("id = ? AND status = ? AND deleted_at IS NULL", op.ID, constants.StaticIPOperationStatusCanceled).
				Updates(map[string]any{
					"status":      constants.StaticIPOperationStatusFailed,
					"result_meta": meta,
					"updated_at":  now,
				}).Error; uErr != nil {
				return uErr
			}
			op.Status = constants.StaticIPOperationStatusFailed
			op.ResultMeta = meta
			op.UpdatedAt = now
			conflicted = op
			return nil
		})
		if markErr != nil {
			return nil, false, markErr
		}
		return &conflicted, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	if result.ID == 0 {
		return nil, false, nil
	}
	return &result, false, nil
}

func cloneOperationMeta(src jsonmap.JSON) jsonmap.JSON {
	out := make(jsonmap.JSON, len(src)+3)
	for k, v := range src {
		out[k] = v
	}
	return out
}

func dedupeUintSlice(ids []uint) []uint {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[uint]struct{}, len(ids))
	out := make([]uint, 0, len(ids))
	for _, id := range ids {
		if id == 0 {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func ensureRenewFulfillmentRecordTx(tx *gorm.DB, localOrderID uint, payload string, deliveryData jsonmap.JSON, completedAt time.Time, forceEnrich bool) error {
	return ensureOperationFulfillmentRecordTx(tx, localOrderID, constants.ProcurementActionRenew, payload, deliveryData, completedAt, forceEnrich)
}

func ensureOperationFulfillmentRecordTx(tx *gorm.DB, localOrderID uint, expectedAction, payload string, deliveryData jsonmap.JSON, completedAt time.Time, forceEnrich bool) error {
	if localOrderID == 0 {
		return nil
	}
	var existing fulfillmentdomain.Fulfillment
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("deleted_at IS NULL AND order_id = ?", localOrderID).
		First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		record := &fulfillmentdomain.Fulfillment{
			OrderID:       localOrderID,
			Type:          constants.FulfillmentTypeUpstream,
			Status:        constants.FulfillmentStatusDelivered,
			Payload:       payload,
			LogisticsJSON: deliveryData,
			DeliveredAt:   &completedAt,
			CreatedAt:     completedAt,
			UpdatedAt:     completedAt,
		}
		return tx.Create(record).Error
	}
	if err != nil {
		return err
	}

	hasActionReceipt := existing.LogisticsJSON != nil && existing.LogisticsJSON["action"] == expectedAction
	if !forceEnrich && hasActionReceipt {
		return nil
	}
	updates := map[string]any{
		"logistics_json": deliveryData,
		"updated_at":     completedAt,
	}
	if strings.TrimSpace(payload) != "" {
		updates["payload"] = payload
	}
	return tx.Model(&fulfillmentdomain.Fulfillment{}).
		Where("id = ? AND deleted_at IS NULL", existing.ID).
		Updates(updates).Error
}

func normalizeTimePtrUTC(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	utc := t.UTC()
	return &utc
}

func (s *Store) GetProductSKUMeta(productID, skuID uint) (*staticipcontract.ProductSKUMeta, error) {
	var product productdomain.Product
	if err := s.db.Select("id", "purchase_type", "fulfillment_type").
		Where("deleted_at IS NULL AND id = ?", productID).
		First(&product).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, staticipcontract.ErrProductNotFound
		}
		return nil, err
	}

	var sku productdomain.ProductSKU
	if err := s.db.Select("id", "product_id", "price_amount", "cost_price_amount", "is_active").
		Where("deleted_at IS NULL AND id = ?", skuID).
		First(&sku).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, staticipcontract.ErrSKUNotFound
		}
		return nil, err
	}
	if sku.ProductID != product.ID {
		return nil, staticipcontract.ErrSKUMismatch
	}

	return &staticipcontract.ProductSKUMeta{
		ProductID:          product.ID,
		SKUID:              sku.ID,
		PurchaseType:       product.PurchaseType,
		FulfillmentType:    product.FulfillmentType,
		SKUPriceAmount:     sku.PriceAmount,
		SKUCostPriceAmount: sku.CostPriceAmount,
		IsActive:           sku.IsActive,
	}, nil
}

func (s *Store) GetSKUMappingMeta(localSKUID uint) (*staticipcontract.SKUMappingMeta, error) {
	var sm mappingdomain.SKUMapping
	if err := s.db.Where("deleted_at IS NULL AND local_sku_id = ?", localSKUID).First(&sm).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var pm mappingdomain.Mapping
	if err := s.db.Where("deleted_at IS NULL AND id = ?", sm.ProductMappingID).First(&pm).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &staticipcontract.SKUMappingMeta{
		ProductMappingID:   pm.ID,
		SKUMappingID:       sm.ID,
		ConnectionID:       pm.ConnectionID,
		LocalProductID:     pm.LocalProductID,
		LocalSKUID:         sm.LocalSKUID,
		UpstreamProductKey: pm.UpstreamProductKey,
		UpstreamSpec:       sm.UpstreamSpec,
		UpstreamPrice:      sm.UpstreamPrice,
	}, nil
}

func (s *Store) SaveBinding(cmd staticipcontract.SaveBindingCommand) (*staticipcontract.SKUMappingMeta, error) {
	var result staticipcontract.SKUMappingMeta
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := lockBindingConnection(tx, cmd.ConnectionID, false); err != nil {
			return err
		}
		return saveBindingTx(tx, cmd, &result)
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func saveBindingTx(tx *gorm.DB, cmd staticipcontract.SaveBindingCommand, result *staticipcontract.SKUMappingMeta) error {
	var product productdomain.Product
	if err := tx.Clauses(gormutil.LockForNoKeyUpdate()).Select("id").Where("id = ? AND deleted_at IS NULL", cmd.LocalProductID).Take(&product).Error; err != nil {
		return err
	}
	now := time.Now()
	if err := tx.Model(&productdomain.Product{}).
		Where("id = ? AND deleted_at IS NULL", cmd.LocalProductID).
		Updates(map[string]any{
			"purchase_type":    constants.ProductPurchaseMember,
			"fulfillment_type": constants.FulfillmentTypeUpstream,
			"is_mapped":        true,
			"updated_at":       now,
		}).Error; err != nil {
		return err
	}

	if cmd.UpdateSKUPrice || cmd.UpdateSKUCost {
		skuUpdates := map[string]any{"updated_at": now}
		if cmd.UpdateSKUPrice {
			skuUpdates["price_amount"] = cmd.LocalPriceAmount
		}
		if cmd.UpdateSKUCost {
			skuUpdates["cost_price_amount"] = cmd.LocalCostAmount
		}
		if err := tx.Model(&productdomain.ProductSKU{}).
			Where("id = ? AND deleted_at IS NULL", cmd.LocalSKUID).
			Updates(skuUpdates).Error; err != nil {
			return err
		}

		var skus []productdomain.ProductSKU
		if err := tx.Select("price_amount", "cost_price_amount", "is_active").
			Where("product_id = ? AND deleted_at IS NULL", cmd.LocalProductID).
			Find(&skus).Error; err != nil {
			return err
		}
		minPrice, hasMinPrice, minCost, hasMinCost := computeMinSKUPrices(skus)
		productPriceUpdates := map[string]any{"updated_at": now}
		if cmd.UpdateSKUPrice && hasMinPrice {
			productPriceUpdates["price_amount"] = minPrice
		}
		if cmd.UpdateSKUCost && hasMinCost {
			productPriceUpdates["cost_price_amount"] = minCost
		}
		if len(productPriceUpdates) > 1 {
			if err := tx.Model(&productdomain.Product{}).
				Where("id = ? AND deleted_at IS NULL", cmd.LocalProductID).
				Updates(productPriceUpdates).Error; err != nil {
				return err
			}
		}
	}

	var pm mappingdomain.Mapping
	pmErr := tx.Unscoped().Where("local_product_id = ?", cmd.LocalProductID).First(&pm).Error
	if errors.Is(pmErr, gorm.ErrRecordNotFound) {
		pm = mappingdomain.Mapping{
			ConnectionID:            cmd.ConnectionID,
			LocalProductID:          cmd.LocalProductID,
			UpstreamProductID:       0,
			UpstreamProductKey:      cmd.SpecKey,
			UpstreamFulfillmentType: constants.FulfillmentTypeAuto,
			UpstreamStatus:          mappingdomain.UpstreamStatusActive,
			IsActive:                true,
			LastSyncedAt:            &now,
			CreatedAt:               now,
			UpdatedAt:               now,
		}
		if err := tx.Create(&pm).Error; err != nil {
			return err
		}
	} else if pmErr != nil {
		return pmErr
	} else {
		if err := tx.Unscoped().Model(&mappingdomain.Mapping{}).
			Where("id = ?", pm.ID).
			Updates(map[string]any{
				"connection_id":             cmd.ConnectionID,
				"upstream_product_id":       0,
				"upstream_product_key":      cmd.SpecKey,
				"upstream_fulfillment_type": constants.FulfillmentTypeAuto,
				"upstream_status":           mappingdomain.UpstreamStatusActive,
				"is_active":                 true,
				"last_synced_at":            &now,
				"deleted_at":                nil,
				"updated_at":                now,
			}).Error; err != nil {
			return err
		}
	}

	var sm mappingdomain.SKUMapping
	smErr := tx.Unscoped().Where("local_sku_id = ?", cmd.LocalSKUID).First(&sm).Error
	if errors.Is(smErr, gorm.ErrRecordNotFound) {
		sm = mappingdomain.SKUMapping{
			ProductMappingID: pm.ID,
			LocalSKUID:       cmd.LocalSKUID,
			UpstreamSKUID:    0,
			UpstreamSpec:     cmd.UpstreamSpec,
			UpstreamPrice:    cmd.UpstreamPrice,
			UpstreamStock:    constants.ManualStockUnlimited,
			UpstreamIsActive: true,
			StockSyncedAt:    &now,
			CreatedAt:        now,
			UpdatedAt:        now,
		}
		if err := tx.Create(&sm).Error; err != nil {
			return err
		}
	} else if smErr != nil {
		return smErr
	} else {
		if err := tx.Unscoped().Model(&mappingdomain.SKUMapping{}).
			Where("id = ?", sm.ID).
			Updates(map[string]any{
				"product_mapping_id": pm.ID,
				"upstream_sku_id":    0,
				"upstream_spec":      cmd.UpstreamSpec,
				"upstream_price":     cmd.UpstreamPrice,
				"upstream_stock":     constants.ManualStockUnlimited,
				"upstream_is_active": true,
				"stock_synced_at":    &now,
				"deleted_at":         nil,
				"updated_at":         now,
			}).Error; err != nil {
			return err
		}
	}

	if cmd.ReplaceRenewPlans {
		if err := replaceRenewPlansTx(tx, cmd.ConnectionID, cmd.LocalSKUID, cmd.RenewPlans, now); err != nil {
			return err
		}
	}

	*result = staticipcontract.SKUMappingMeta{
		ProductMappingID:   pm.ID,
		SKUMappingID:       sm.ID,
		ConnectionID:       cmd.ConnectionID,
		LocalProductID:     cmd.LocalProductID,
		LocalSKUID:         cmd.LocalSKUID,
		UpstreamProductKey: cmd.SpecKey,
		UpstreamSpec:       cmd.UpstreamSpec,
		UpstreamPrice:      cmd.UpstreamPrice,
	}
	return nil
}

type importBindingRow struct {
	ProductID uint
	SKUID     uint         `gorm:"column:sku_id"`
	Spec      jsonmap.JSON `gorm:"column:upstream_spec;type:json"`
}

func listImportBindingRows(db *gorm.DB, connectionID uint) ([]importBindingRow, error) {
	var rows []importBindingRow
	err := db.Table("sku_mappings AS sm").Select("pm.local_product_id AS product_id, sm.local_sku_id AS sku_id, sm.upstream_spec").
		Joins("JOIN product_mappings AS pm ON pm.id = sm.product_mapping_id AND pm.deleted_at IS NULL").
		Joins("JOIN products AS p ON p.id = pm.local_product_id AND p.deleted_at IS NULL").
		Joins("JOIN product_skus AS sku ON sku.id = sm.local_sku_id AND sku.deleted_at IS NULL").
		Where("pm.connection_id = ? AND sm.deleted_at IS NULL AND sm.upstream_spec IS NOT NULL", connectionID).Scan(&rows).Error
	return rows, err
}

func (s *Store) ListImportBindings(connectionID uint) ([]domain.Spec, error) {
	rows, err := listImportBindingRows(s.db, connectionID)
	if err != nil {
		return nil, err
	}
	specs := make([]domain.Spec, 0, len(rows))
	for _, row := range rows {
		specs = append(specs, domain.ParseSpecFromJSONMap(row.Spec))
	}
	return specs, nil
}

func (s *Store) ListImportCandidates(codes []string) ([]staticipcontract.ImportCandidate, error) {
	var candidates []staticipcontract.ImportCandidate
	slices.Sort(codes)
	for batch := range slices.Chunk(slices.Compact(codes), 500) {
		var rows []struct {
			ProductID uint
			SKUID     uint         `gorm:"column:sku_id"`
			Title     jsonmap.JSON `gorm:"type:json"`
			SKUCode   string
			Price     money.Amount
			Published bool
		}
		err := s.db.Table("product_skus AS sku").Select("p.id AS product_id, sku.id AS sku_id, p.title_json AS title, sku.sku_code, sku.price_amount AS price, p.is_active AS published").
			Joins("JOIN products AS p ON p.id = sku.product_id AND p.deleted_at IS NULL").
			Where("sku.deleted_at IS NULL AND sku.is_active = ? AND UPPER(sku.sku_code) IN ?", true, batch).
			Where("NOT EXISTS (SELECT 1 FROM product_mappings AS pm WHERE pm.local_product_id = p.id AND pm.deleted_at IS NULL)").
			Where("NOT EXISTS (SELECT 1 FROM product_skus AS other WHERE other.product_id = p.id AND other.id <> sku.id AND other.deleted_at IS NULL)").Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			candidates = append(candidates, staticipcontract.ImportCandidate{ProductID: row.ProductID, SKUID: row.SKUID, Title: row.Title, SKUCode: row.SKUCode, Price: row.Price, Published: row.Published})
		}
	}
	return candidates, nil
}

func lockBindingConnection(tx *gorm.DB, connectionID uint, requirePurchases bool) error {
	var connection siteconnectiondomain.Connection
	err := tx.Clauses(gormutil.LockForNoKeyUpdate()).Select("id", "status", "allow_new_purchase").
		Where("id = ? AND deleted_at IS NULL", connectionID).Take(&connection).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return staticipcontract.ErrConnectionNotFound
	}
	if err == nil && requirePurchases && (connection.Status != constants.ConnectionStatusActive || !connection.AllowNewPurchase) {
		return staticipcontract.ErrImportConnection
	}
	return err
}

func (s *Store) ImportOffer(cmd staticipcontract.ImportCommand) (staticipcontract.ImportResult, error) {
	result := staticipcontract.ImportResult{OfferID: cmd.OfferID}
	if len(cmd.OfferID) != 64 || cmd.OfferID != domain.ImportOfferID(domain.ParseSpecFromJSONMap(cmd.Binding.UpstreamSpec)) {
		return result, staticipcontract.ErrInvalidInput
	}
	err := s.db.Transaction(func(tx *gorm.DB) error {
		binding := cmd.Binding
		if err := lockBindingConnection(tx, binding.ConnectionID, true); err != nil {
			return err
		}
		rows, err := listImportBindingRows(tx, binding.ConnectionID)
		if err != nil {
			return err
		}
		for _, row := range rows {
			if domain.ImportOfferID(domain.ParseSpecFromJSONMap(row.Spec)) == cmd.OfferID {
				result.Status, result.ProductID, result.SKUID = "skipped", row.ProductID, row.SKUID
				return nil
			}
		}
		if binding.LocalProductID == 0 {
			if err := createImportedProduct(tx, cmd, &binding); err != nil {
				return err
			}
			result.Status = "created"
		} else {
			if err := lockImportTarget(tx, binding.LocalProductID, binding.LocalSKUID); err != nil {
				return err
			}
			result.Status = "bound"
		}
		var saved staticipcontract.SKUMappingMeta
		if err := saveBindingTx(tx, binding, &saved); err != nil {
			return err
		}
		result.ProductID, result.SKUID = saved.LocalProductID, saved.LocalSKUID
		return nil
	})
	return result, err
}

func lockImportTarget(tx *gorm.DB, productID, skuID uint) error {
	var product productdomain.Product
	err := tx.Clauses(gormutil.LockForNoKeyUpdate()).Select("id").Where("id = ? AND deleted_at IS NULL", productID).Take(&product).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return staticipcontract.ErrImportTargetUnavailable
	}
	if err != nil {
		return err
	}
	var skus []productdomain.ProductSKU
	if err := tx.Select("id", "is_active").Where("product_id = ? AND deleted_at IS NULL", productID).Limit(2).Find(&skus).Error; err != nil {
		return err
	}
	if len(skus) != 1 || skus[0].ID != skuID || !skus[0].IsActive {
		return staticipcontract.ErrImportTargetUnavailable
	}
	var count int64
	if err := tx.Model(&mappingdomain.Mapping{}).Where("local_product_id = ? AND deleted_at IS NULL", productID).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return staticipcontract.ErrImportTargetUnavailable
	}
	return nil
}

func createImportedProduct(tx *gorm.DB, cmd staticipcontract.ImportCommand, binding *staticipcontract.SaveBindingCommand) error {
	var count int64
	if err := tx.Table("categories AS category").Where("category.id = ? AND category.deleted_at IS NULL AND category.is_active = ?", cmd.CategoryID, true).
		Where("NOT EXISTS (SELECT 1 FROM categories AS child WHERE child.parent_id = category.id AND child.deleted_at IS NULL)").Count(&count).Error; err != nil {
		return err
	}
	if count != 1 {
		return staticipcontract.ErrImportCategoryInvalid
	}
	zeroRate := money.FromDecimal(decimal.Zero)
	product := productdomain.Product{
		CategoryID: cmd.CategoryID, Slug: fmt.Sprintf("static-ip-%d-%s", binding.ConnectionID, cmd.OfferID), TitleJSON: cmd.Title,
		PriceAmount: binding.LocalPriceAmount, CostPriceAmount: binding.LocalCostAmount, IsActive: cmd.Publish,
		StockDisplayMode: constants.ProductStockDisplayHidden, AffiliateRatePercent: &zeroRate,
	}
	if err := tx.Create(&product).Error; err != nil {
		return err
	}
	sku := productdomain.ProductSKU{
		ProductID: product.ID, SKUCode: productdomain.DefaultSKUCode,
		SpecValuesJSON: cmd.Title,
		PriceAmount:    binding.LocalPriceAmount, CostPriceAmount: binding.LocalCostAmount, IsActive: true,
	}
	if err := tx.Create(&sku).Error; err != nil {
		return err
	}
	binding.LocalProductID, binding.LocalSKUID = product.ID, sku.ID
	return nil
}

func (s *Store) GetConnectionSummary(id uint) (*staticipcontract.ConnectionSummary, error) {
	if id == 0 {
		return nil, nil
	}
	var conn siteconnectiondomain.Connection
	err := s.db.Select(
		"id", "name", "protocol", "status",
		"exchange_rate", "price_markup_percent", "price_rounding_mode",
		"allow_new_purchase", "allow_renew", "extra_config",
	).Where("deleted_at IS NULL AND id = ?", id).First(&conn).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	summary := mapConnectionSummary(conn)
	return &summary, nil
}

func (s *Store) ListConnectionSummariesByIDs(ids []uint) (map[uint]staticipcontract.ConnectionSummary, error) {
	result := make(map[uint]staticipcontract.ConnectionSummary, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var conns []siteconnectiondomain.Connection
	if err := s.db.Select(
		"id", "name", "protocol", "status",
		"exchange_rate", "price_markup_percent", "price_rounding_mode",
		"allow_new_purchase", "allow_renew", "extra_config",
	).Where("deleted_at IS NULL AND id IN ?", ids).Find(&conns).Error; err != nil {
		return nil, err
	}
	for _, conn := range conns {
		result[conn.ID] = mapConnectionSummary(conn)
	}
	return result, nil
}

func replaceRenewPlansTx(tx *gorm.DB, connectionID, localSKUID uint, plans []domain.RenewPlan, now time.Time) error {
	if err := tx.Model(&domain.RenewPlan{}).
		Where("deleted_at IS NULL AND connection_id = ? AND local_sku_id = ?", connectionID, localSKUID).
		Updates(map[string]any{
			"deleted_at": now,
			"updated_at": now,
		}).Error; err != nil {
		return err
	}
	for i := range plans {
		plan := plans[i]
		plan.ID = 0
		plan.ConnectionID = connectionID
		plan.LocalSKUID = localSKUID
		plan.CreatedAt = now
		plan.UpdatedAt = now
		plan.DeletedAt = nil
		if err := gormutil.CreatePreservingFalseBools(tx, &plan, map[string]*bool{
			"is_active": &plan.IsActive,
		}); err != nil {
			return err
		}
	}
	return nil
}

func computeMinSKUPrices(skus []productdomain.ProductSKU) (money.Amount, bool, money.Amount, bool) {
	if len(skus) == 0 {
		return money.Amount{}, false, money.Amount{}, false
	}
	candidates := make([]productdomain.ProductSKU, 0, len(skus))
	for _, sku := range skus {
		if sku.IsActive {
			candidates = append(candidates, sku)
		}
	}
	if len(candidates) == 0 {
		candidates = skus
	}
	var minPrice decimal.Decimal
	var hasPrice bool
	var minCost decimal.Decimal
	var hasCost bool
	for _, sku := range candidates {
		if !hasPrice || sku.PriceAmount.Decimal.LessThan(minPrice) {
			minPrice = sku.PriceAmount.Decimal
			hasPrice = true
		}
		if sku.CostPriceAmount.Decimal.GreaterThan(decimal.Zero) {
			if !hasCost || sku.CostPriceAmount.Decimal.LessThan(minCost) {
				minCost = sku.CostPriceAmount.Decimal
				hasCost = true
			}
		}
	}
	return money.FromDecimal(minPrice), hasPrice, money.FromDecimal(minCost), hasCost
}

func mapConnectionSummary(conn siteconnectiondomain.Connection) staticipcontract.ConnectionSummary {
	return staticipcontract.ConnectionSummary{
		ID:                 conn.ID,
		Name:               conn.Name,
		Protocol:           conn.Protocol,
		Status:             conn.Status,
		ExchangeRate:       conn.ExchangeRate,
		PriceMarkupPercent: conn.PriceMarkupPercent,
		PriceRoundingMode:  conn.PriceRoundingMode,
		AllowNewPurchase:   conn.AllowNewPurchase,
		AllowRenew:         conn.AllowRenew,
		PricingConfig:      domain.ParsePricingConfig(conn.ExtraConfig),
	}
}

func (s *Store) ListOperationsByIDs(ids []uint) (map[uint]domain.Operation, error) {
	uniqueIDs := dedupeUintSlice(ids)
	result := make(map[uint]domain.Operation, len(uniqueIDs))
	if len(uniqueIDs) == 0 {
		return result, nil
	}
	var ops []domain.Operation
	if err := s.db.Where("deleted_at IS NULL AND id IN ?", uniqueIDs).Find(&ops).Error; err != nil {
		return nil, err
	}
	for _, op := range ops {
		result[op.ID] = op
	}
	return result, nil
}

func (s *Store) ListManualTemplates(activeOnly bool) ([]domain.ManualRenewTemplate, error) {
	query := s.db.Model(&domain.ManualRenewTemplate{}).Where("deleted_at IS NULL")
	if activeOnly {
		query = query.Where("is_active = ?", true)
	}
	var templates []domain.ManualRenewTemplate
	if err := query.Order("sort_order ASC, id ASC").Find(&templates).Error; err != nil {
		return nil, err
	}
	if err := s.attachManualTemplatePlans(templates, activeOnly); err != nil {
		return nil, err
	}
	return templates, nil
}

func (s *Store) GetManualTemplateByID(id uint) (*domain.ManualRenewTemplate, error) {
	if id == 0 {
		return nil, nil
	}
	var tpl domain.ManualRenewTemplate
	if err := s.db.Where("deleted_at IS NULL AND id = ?", id).First(&tpl).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	list := []domain.ManualRenewTemplate{tpl}
	if err := s.attachManualTemplatePlans(list, false); err != nil {
		return nil, err
	}
	return &list[0], nil
}

func (s *Store) ListManualTemplatesByIDs(ids []uint) (map[uint]domain.ManualRenewTemplate, error) {
	uniqueIDs := dedupeUintSlice(ids)
	result := make(map[uint]domain.ManualRenewTemplate, len(uniqueIDs))
	if len(uniqueIDs) == 0 {
		return result, nil
	}
	var templates []domain.ManualRenewTemplate
	if err := s.db.Where("deleted_at IS NULL AND id IN ?", uniqueIDs).Find(&templates).Error; err != nil {
		return nil, err
	}
	if err := s.attachManualTemplatePlans(templates, false); err != nil {
		return nil, err
	}
	for _, tpl := range templates {
		result[tpl.ID] = tpl
	}
	return result, nil
}

func (s *Store) attachManualTemplatePlans(templates []domain.ManualRenewTemplate, activeOnly bool) error {
	if len(templates) == 0 {
		return nil
	}
	ids := make([]uint, 0, len(templates))
	for _, tpl := range templates {
		ids = append(ids, tpl.ID)
	}
	query := s.db.Where("deleted_at IS NULL AND template_id IN ?", ids)
	if activeOnly {
		query = query.Where("is_active = ?", true)
	}
	var plans []domain.ManualRenewTemplatePlan
	if err := query.Order("sort_order ASC, duration_days ASC, id ASC").Find(&plans).Error; err != nil {
		return err
	}
	byTpl := make(map[uint][]domain.ManualRenewTemplatePlan, len(templates))
	for _, p := range plans {
		byTpl[p.TemplateID] = append(byTpl[p.TemplateID], p)
	}
	for i := range templates {
		if list := byTpl[templates[i].ID]; list != nil {
			templates[i].Plans = list
		} else {
			templates[i].Plans = []domain.ManualRenewTemplatePlan{}
		}
	}
	return nil
}

func (s *Store) CreateManualTemplate(tpl *domain.ManualRenewTemplate) error {
	if tpl == nil {
		return staticipcontract.ErrInvalidInput
	}
	now := time.Now().UTC()
	return s.db.Transaction(func(tx *gorm.DB) error {
		plans := tpl.Plans
		tpl.Plans = nil
		tpl.CreatedAt = now
		tpl.UpdatedAt = now
		if err := tx.Create(tpl).Error; err != nil {
			return err
		}
		createdPlans := make([]domain.ManualRenewTemplatePlan, 0, len(plans))
		for i := range plans {
			plan := plans[i]
			plan.ID = 0
			plan.TemplateID = tpl.ID
			plan.CreatedAt = now
			plan.UpdatedAt = now
			plan.DeletedAt = nil
			if err := tx.Create(&plan).Error; err != nil {
				return err
			}
			createdPlans = append(createdPlans, plan)
		}
		tpl.Plans = createdPlans
		return nil
	})
}

func (s *Store) UpdateManualTemplate(tpl *domain.ManualRenewTemplate) error {
	if tpl == nil || tpl.ID == 0 {
		return staticipcontract.ErrInvalidInput
	}
	now := time.Now().UTC()
	return s.db.Transaction(func(tx *gorm.DB) error {
		var existing domain.ManualRenewTemplate
		if err := tx.Clauses(gormutil.LockForNoKeyUpdate()).
			Where("deleted_at IS NULL AND id = ?", tpl.ID).
			First(&existing).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return staticipcontract.ErrManualTemplateNotFound
			}
			return err
		}
		if err := tx.Model(&domain.ManualRenewTemplate{}).
			Where("id = ? AND deleted_at IS NULL", tpl.ID).
			Updates(map[string]any{
				"name":       tpl.Name,
				"currency":   tpl.Currency,
				"is_active":  tpl.IsActive,
				"sort_order": tpl.SortOrder,
				"remark":     tpl.Remark,
				"updated_at": now,
			}).Error; err != nil {
			return err
		}

		var existingPlans []domain.ManualRenewTemplatePlan
		if err := tx.Where("deleted_at IS NULL AND template_id = ?", tpl.ID).Find(&existingPlans).Error; err != nil {
			return err
		}
		existingByID := make(map[uint]domain.ManualRenewTemplatePlan, len(existingPlans))
		for _, ep := range existingPlans {
			existingByID[ep.ID] = ep
		}

		keepIDs := make(map[uint]struct{}, len(tpl.Plans))
		savedPlans := make([]domain.ManualRenewTemplatePlan, 0, len(tpl.Plans))
		for i := range tpl.Plans {
			plan := tpl.Plans[i]
			if plan.ID > 0 {
				if _, ok := existingByID[plan.ID]; ok {
					keepIDs[plan.ID] = struct{}{}
					if err := tx.Model(&domain.ManualRenewTemplatePlan{}).
						Where("id = ? AND template_id = ? AND deleted_at IS NULL", plan.ID, tpl.ID).
						Updates(map[string]any{
							"name":          plan.Name,
							"duration_days": plan.DurationDays,
							"price_amount":  plan.PriceAmount,
							"is_active":     plan.IsActive,
							"sort_order":    plan.SortOrder,
							"updated_at":    now,
						}).Error; err != nil {
						return err
					}
					plan.TemplateID = tpl.ID
					plan.UpdatedAt = now
					savedPlans = append(savedPlans, plan)
					continue
				}
			}
			plan.ID = 0
			plan.TemplateID = tpl.ID
			plan.CreatedAt = now
			plan.UpdatedAt = now
			plan.DeletedAt = nil
			if err := tx.Create(&plan).Error; err != nil {
				return err
			}
			keepIDs[plan.ID] = struct{}{}
			savedPlans = append(savedPlans, plan)
		}

		var deleteIDs []uint
		for id := range existingByID {
			if _, keep := keepIDs[id]; !keep {
				deleteIDs = append(deleteIDs, id)
			}
		}
		if len(deleteIDs) > 0 {
			if err := tx.Model(&domain.ManualRenewTemplatePlan{}).
				Where("id IN ? AND template_id = ? AND deleted_at IS NULL", deleteIDs, tpl.ID).
				Updates(map[string]any{
					"deleted_at": now,
					"updated_at": now,
				}).Error; err != nil {
				return err
			}
		}
		tpl.CreatedAt = existing.CreatedAt
		tpl.UpdatedAt = now
		tpl.Plans = savedPlans
		return nil
	})
}

func (s *Store) DeleteManualTemplate(id uint, now time.Time) error {
	if id == 0 {
		return staticipcontract.ErrInvalidInput
	}
	ts := now.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		var existing domain.ManualRenewTemplate
		if err := tx.Clauses(gormutil.LockForNoKeyUpdate()).
			Where("deleted_at IS NULL AND id = ?", id).
			First(&existing).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return staticipcontract.ErrManualTemplateNotFound
			}
			return err
		}
		var refCount int64
		if err := tx.Model(&domain.Instance{}).
			Where("deleted_at IS NULL AND source_type = ? AND manual_template_id = ? AND status <> ?", constants.StaticIPSourceManual, id, constants.StaticIPStatusReleased).
			Count(&refCount).Error; err != nil {
			return err
		}
		if refCount > 0 {
			return staticipcontract.ErrManualTemplateInUse
		}
		if err := tx.Model(&domain.ManualRenewTemplatePlan{}).
			Where("deleted_at IS NULL AND template_id = ?", id).
			Updates(map[string]any{"deleted_at": ts, "updated_at": ts}).Error; err != nil {
			return err
		}
		return tx.Model(&domain.ManualRenewTemplate{}).
			Where("deleted_at IS NULL AND id = ?", id).
			Updates(map[string]any{"deleted_at": ts, "updated_at": ts}).Error
	})
}

func (s *Store) FindActiveManualCredentials(creds []staticipcontract.ManualCredentialKey) (map[staticipcontract.ManualCredentialKey]uint, error) {
	result := make(map[staticipcontract.ManualCredentialKey]uint)
	if len(creds) == 0 {
		return result, nil
	}
	wanted := make(map[staticipcontract.ManualCredentialKey]struct{}, len(creds))
	hostSet := make(map[string]struct{}, len(creds))
	hosts := make([]string, 0, len(creds))
	for _, c := range creds {
		key := staticipcontract.ManualCredentialKey{
			Host:     strings.ToLower(strings.TrimSpace(c.Host)),
			Port:     strings.TrimSpace(c.Port),
			Username: strings.TrimSpace(c.Username),
		}
		wanted[key] = struct{}{}
		if _, ok := hostSet[key.Host]; !ok {
			hostSet[key.Host] = struct{}{}
			hosts = append(hosts, key.Host)
		}
	}
	for batch := range slices.Chunk(hosts, 500) {
		var rows []struct {
			ID       uint
			Host     string
			Port     string
			Username string
		}
		if err := s.db.Model(&domain.Instance{}).
			Select("id, host, port, username").
			Where("deleted_at IS NULL AND source_type = ? AND status <> ? AND host IN ?", constants.StaticIPSourceManual, constants.StaticIPStatusReleased, batch).
			Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			key := staticipcontract.ManualCredentialKey{
				Host:     strings.ToLower(strings.TrimSpace(row.Host)),
				Port:     strings.TrimSpace(row.Port),
				Username: strings.TrimSpace(row.Username),
			}
			if _, ok := wanted[key]; ok {
				result[key] = row.ID
			}
		}
	}
	return result, nil
}

func lockActiveManualTemplatesTx(tx *gorm.DB, templateIDs []uint) error {
	unique := dedupeUintSlice(templateIDs)
	if len(unique) == 0 {
		return nil
	}
	slices.Sort(unique)
	var rows []domain.ManualRenewTemplate
	if err := tx.Clauses(gormutil.LockForNoKeyUpdate()).
		Where("deleted_at IS NULL AND id IN ?", unique).
		Order("id ASC").
		Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) != len(unique) {
		return staticipcontract.ErrManualTemplateNotFound
	}
	return nil
}

func (s *Store) CreateManualInstance(inst *domain.Instance) error {
	if inst == nil {
		return staticipcontract.ErrInvalidInput
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if inst.ManualTemplateID > 0 {
			if err := lockActiveManualTemplatesTx(tx, []uint{inst.ManualTemplateID}); err != nil {
				return err
			}
		}
		var dupCount int64
		if err := tx.Model(&domain.Instance{}).
			Where("deleted_at IS NULL AND source_type = ? AND status <> ? AND host = ? AND port = ? AND username = ?",
				constants.StaticIPSourceManual, constants.StaticIPStatusReleased, inst.Host, inst.Port, inst.Username).
			Count(&dupCount).Error; err != nil {
			return err
		}
		if dupCount > 0 {
			return staticipcontract.ErrManualInstanceDuplicate
		}
		if err := tx.Create(inst).Error; err != nil {
			if isUniqueConstraintErr(err) {
				return staticipcontract.ErrManualInstanceDuplicate
			}
			return err
		}
		return nil
	})
}

func (s *Store) CreateManualInstancesBatch(instances []*domain.Instance) error {
	if len(instances) == 0 {
		return nil
	}
	templateIDs := make([]uint, 0, len(instances))
	for _, inst := range instances {
		if inst != nil && inst.ManualTemplateID > 0 {
			templateIDs = append(templateIDs, inst.ManualTemplateID)
		}
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if err := lockActiveManualTemplatesTx(tx, templateIDs); err != nil {
			return err
		}
		if err := tx.CreateInBatches(instances, 100).Error; err != nil {
			if isUniqueConstraintErr(err) {
				return staticipcontract.ErrManualInstanceDuplicate
			}
			return err
		}
		return nil
	})
}

func (s *Store) UpdateManualInstance(id uint, updates map[string]any) (*domain.Instance, error) {
	if id == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	var result *domain.Instance
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if rawTplID, ok := updates["manual_template_id"]; ok {
			if tplID, okUint := rawTplID.(uint); okUint && tplID > 0 {
				if err := lockActiveManualTemplatesTx(tx, []uint{tplID}); err != nil {
					return err
				}
			}
		}
		var inst domain.Instance
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND id = ?", id).
			First(&inst).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return staticipcontract.ErrNotFound
			}
			return err
		}
		if !inst.IsManual() {
			return staticipcontract.ErrInvalidInput
		}
		if inst.Status == constants.StaticIPStatusReleased {
			return staticipcontract.ErrInstanceReleased
		}
		if rawExp, hasExp := updates["expire_at"]; hasExp {
			var exp time.Time
			switch v := rawExp.(type) {
			case *time.Time:
				if v != nil {
					exp = v.UTC()
				}
			case time.Time:
				exp = v.UTC()
			}
			if !exp.IsZero() {
				now := time.Now().UTC()
				if rawNow, ok := updates["updated_at"].(time.Time); ok && !rawNow.IsZero() {
					now = rawNow.UTC()
				}
				switch {
				case !exp.After(now):
					updates["status"] = constants.StaticIPStatusExpired
				case inst.UserID == 0:
					updates["status"] = constants.StaticIPStatusInStock
				case exp.Sub(now) <= 7*24*time.Hour:
					updates["status"] = constants.StaticIPStatusExpiringSoon
				default:
					updates["status"] = constants.StaticIPStatusActive
				}
			}
		}
		nextHost := inst.Host
		nextPort := inst.Port
		nextUsername := inst.Username
		if v, ok := updates["host"].(string); ok {
			nextHost = v
		}
		if v, ok := updates["port"].(string); ok {
			nextPort = v
		}
		if v, ok := updates["username"].(string); ok {
			nextUsername = v
		}
		if nextHost != inst.Host || nextPort != inst.Port || nextUsername != inst.Username {
			var dupCount int64
			if err := tx.Model(&domain.Instance{}).
				Where("deleted_at IS NULL AND id <> ? AND source_type = ? AND status <> ? AND host = ? AND port = ? AND username = ?",
					id, constants.StaticIPSourceManual, constants.StaticIPStatusReleased, nextHost, nextPort, nextUsername).
				Count(&dupCount).Error; err != nil {
				return err
			}
			if dupCount > 0 {
				return staticipcontract.ErrManualInstanceDuplicate
			}
		}
		if err := tx.Model(&domain.Instance{}).
			Where("id = ? AND deleted_at IS NULL", id).
			Updates(updates).Error; err != nil {
			if isUniqueConstraintErr(err) {
				return staticipcontract.ErrManualInstanceDuplicate
			}
			return err
		}
		var reloaded domain.Instance
		if err := tx.Where("deleted_at IS NULL AND id = ?", id).First(&reloaded).Error; err != nil {
			return err
		}
		result = &reloaded
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Store) AssignManualInstances(ids []uint, userID uint, now time.Time, cutoffHours int) ([]domain.Instance, error) {
	uniqueIDs := dedupeUintSlice(ids)
	if len(uniqueIDs) == 0 || userID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	slices.Sort(uniqueIDs)
	ts := now.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	var updated []domain.Instance
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var userCount int64
		if err := tx.Table("users").Where("id = ? AND deleted_at IS NULL", userID).Count(&userCount).Error; err != nil {
			return err
		}
		if userCount == 0 {
			return staticipcontract.ErrManualUserNotFound
		}
		var items []domain.Instance
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND id IN ?", uniqueIDs).
			Order("id ASC").
			Find(&items).Error; err != nil {
			return err
		}
		if len(items) != len(uniqueIDs) {
			return staticipcontract.ErrNotFound
		}
		for i := range items {
			inst := &items[i]
			if !inst.IsManual() {
				return staticipcontract.ErrInvalidInput
			}
			if inst.Status != constants.StaticIPStatusInStock {
				return staticipcontract.ErrManualInstanceNotInStock
			}
			if inst.PendingOperationID > 0 {
				return staticipcontract.ErrInstanceOperationPending
			}
			if inst.ExpireAt == nil || !inst.ExpireAt.UTC().After(ts) {
				return staticipcontract.ErrManualInstanceExpired
			}
		}
		for i := range items {
			inst := &items[i]
			expireUTC := inst.ExpireAt.UTC()
			status := constants.StaticIPStatusActive
			if expireUTC.Sub(ts) <= 7*24*time.Hour {
				status = constants.StaticIPStatusExpiringSoon
			}
			cutoff := expireUTC.Add(-time.Duration(max(cutoffHours, 0)) * time.Hour)
			if err := tx.Model(&domain.Instance{}).
				Where("id = ? AND deleted_at IS NULL", inst.ID).
				Updates(map[string]any{
					"user_id":            userID,
					"status":             status,
					"activated_at":       ts,
					"renew_cutoff_at":    cutoff,
					"reminded_tier_days": 0,
					"reminded_expire_at": nil,
					"updated_at":         ts,
				}).Error; err != nil {
				return err
			}
			inst.UserID = userID
			inst.Status = status
			inst.ActivatedAt = &ts
			inst.RenewCutoffAt = &cutoff
			inst.RemindedTierDays = 0
			inst.RemindedExpireAt = nil
			inst.UpdatedAt = ts
		}
		updated = items
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (s *Store) ReclaimManualInstance(id uint, now time.Time) (*domain.Instance, error) {
	if id == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	ts := now.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	var result *domain.Instance
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var inst domain.Instance
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND id = ?", id).
			First(&inst).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return staticipcontract.ErrNotFound
			}
			return err
		}
		if !inst.IsManual() {
			return staticipcontract.ErrInvalidInput
		}
		if inst.Status == constants.StaticIPStatusReleased {
			return staticipcontract.ErrInstanceReleased
		}
		if inst.Status == constants.StaticIPStatusInStock {
			cp := inst
			result = &cp
			return nil
		}
		if inst.PendingOperationID > 0 {
			return staticipcontract.ErrInstanceOperationPending
		}
		nextStatus := constants.StaticIPStatusExpired
		if inst.ExpireAt != nil && inst.ExpireAt.UTC().After(ts) {
			nextStatus = constants.StaticIPStatusInStock
		}
		if err := tx.Model(&domain.Instance{}).
			Where("id = ? AND deleted_at IS NULL", inst.ID).
			Updates(map[string]any{
				"user_id":            0,
				"order_id":           0,
				"order_no":           "",
				"user_note":          "",
				"activated_at":       nil,
				"status":             nextStatus,
				"reminded_tier_days": 0,
				"reminded_expire_at": nil,
				"updated_at":         ts,
			}).Error; err != nil {
			return err
		}
		inst.UserID = 0
		inst.OrderID = 0
		inst.OrderNo = ""
		inst.UserNote = ""
		inst.ActivatedAt = nil
		inst.Status = nextStatus
		inst.RemindedTierDays = 0
		inst.RemindedExpireAt = nil
		inst.UpdatedAt = ts
		cp := inst
		result = &cp
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Store) UserExists(userID uint) (bool, error) {
	if userID == 0 {
		return false, nil
	}
	var count int64
	if err := s.db.Table("users").Where("id = ? AND deleted_at IS NULL", userID).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func isUniqueConstraintErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "unique constraint") ||
		strings.Contains(msg, "duplicate key value") ||
		strings.Contains(msg, "sqlstate 23505")
}

func (s *Store) GetUserMemberLevelID(userID uint) (*uint, error) {
	if userID == 0 {
		return nil, nil
	}
	var row struct {
		MemberLevelID uint
	}
	err := s.db.Table("users").
		Select("member_level_id").
		Where("id = ? AND deleted_at IS NULL", userID).
		Take(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if row.MemberLevelID == 0 {
		return nil, nil
	}
	id := row.MemberLevelID
	return &id, nil
}

func (s *Store) GetOperationByID(id uint) (*domain.Operation, error) {
	if id == 0 {
		return nil, nil
	}
	var op domain.Operation
	if err := s.db.Where("deleted_at IS NULL AND id = ?", id).First(&op).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &op, nil
}

func (s *Store) ListManualRenewalOperations(filter staticipcontract.ManualRenewalListFilter) ([]domain.Operation, int64, error) {
	query := s.db.Model(&domain.Operation{}).
		Where("deleted_at IS NULL AND source_type = ?", constants.StaticIPSourceManual)
	if status := strings.TrimSpace(filter.Status); status != "" {
		query = query.Where("status = ?", status)
	}
	if orderNo := strings.TrimSpace(filter.OrderNo); orderNo != "" {
		query = query.Where("LOWER(local_order_no) LIKE ?", "%"+strings.ToLower(orderNo)+"%")
	}
	if filter.OutOfWindow != nil {
		query = query.Where("out_of_window = ?", *filter.OutOfWindow)
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		pattern := "%" + strings.ToLower(kw) + "%"
		query = query.Where(
			"(LOWER(local_order_no) LIKE ? OR user_id IN (SELECT users.id FROM users WHERE users.deleted_at IS NULL AND (LOWER(users.email) LIKE ? OR LOWER(users.display_name) LIKE ?)))",
			pattern, pattern, pattern,
		)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page := filter.Page
	if page <= 0 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}
	var ops []domain.Operation
	if err := query.Order("id DESC").Offset((page - 1) * pageSize).Limit(pageSize).Find(&ops).Error; err != nil {
		return nil, 0, err
	}
	return ops, total, nil
}

func (s *Store) GetOrderPaidMetaByIDs(orderIDs []uint) (map[uint]staticipcontract.OrderPaidMeta, error) {
	uniqueIDs := dedupeUintSlice(orderIDs)
	result := make(map[uint]staticipcontract.OrderPaidMeta, len(uniqueIDs))
	if len(uniqueIDs) == 0 {
		return result, nil
	}
	var rows []struct {
		ID     uint
		Status string
		PaidAt *time.Time
	}
	if err := s.db.Model(&orderdomain.Order{}).
		Select("id, status, paid_at").
		Where("deleted_at IS NULL AND id IN ?", uniqueIDs).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ID] = staticipcontract.OrderPaidMeta{
			OrderID:     row.ID,
			OrderStatus: row.Status,
			PaidAt:      row.PaidAt,
		}
	}
	return result, nil
}

func (s *Store) MarkManualOperationPaid(orderID uint, paidAt time.Time, outOfWindow bool) (*domain.Operation, bool, error) {
	if orderID == 0 {
		return nil, false, nil
	}
	ts := paidAt.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	var (
		result     *domain.Operation
		conflicted bool
	)
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var op domain.Operation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND local_order_id = ?", orderID).
			First(&op).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if strings.TrimSpace(op.SourceType) != constants.StaticIPSourceManual {
			return nil
		}
		var order orderdomain.Order
		if err := tx.Clauses(gormutil.LockForNoKeyUpdate()).
			Where("deleted_at IS NULL AND id = ?", orderID).
			First(&order).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				conflicted = true
				cp := op
				result = &cp
				return nil
			}
			return err
		}
		orderClosed := order.PaidAt == nil ||
			order.Status == constants.OrderStatusCanceled ||
			order.Status == constants.OrderStatusRefunded ||
			order.Status == constants.OrderStatusPartiallyRefunded ||
			order.RefundedAmount.Decimal.IsPositive()
		if orderClosed {
			conflicted = true
			if op.Status == constants.StaticIPOperationStatusPending || op.Status == constants.StaticIPOperationStatusPaid {
				targetIDs := dedupeUintSlice([]uint(op.TargetInstanceIDs))
				if len(targetIDs) > 0 {
					if err := tx.Model(&domain.Instance{}).
						Where("id IN ? AND pending_operation_id = ? AND deleted_at IS NULL", targetIDs, op.ID).
						Updates(map[string]any{"pending_operation_id": 0, "updated_at": ts}).Error; err != nil {
						return err
					}
				}
				if err := tx.Model(&domain.Operation{}).
					Where("id = ? AND deleted_at IS NULL", op.ID).
					Updates(map[string]any{
						"status":         constants.StaticIPOperationStatusFailed,
						"failure_reason": "order_closed_or_refunded",
						"updated_at":     ts,
					}).Error; err != nil {
					return err
				}
				op.Status = constants.StaticIPOperationStatusFailed
				op.FailureReason = "order_closed_or_refunded"
				op.UpdatedAt = ts
			}
			cp := op
			result = &cp
			return nil
		}
		switch op.Status {
		case constants.StaticIPOperationStatusPaid:
			if outOfWindow && !op.OutOfWindow {
				if err := tx.Model(&domain.Operation{}).
					Where("id = ? AND deleted_at IS NULL", op.ID).
					Updates(map[string]any{"out_of_window": true, "updated_at": ts}).Error; err != nil {
					return err
				}
				op.OutOfWindow = true
			}
			cp := op
			result = &cp
			return nil
		case constants.StaticIPOperationStatusCompleted:
			cp := op
			result = &cp
			return nil
		case constants.StaticIPOperationStatusPending, constants.StaticIPOperationStatusCanceled:
			targetIDs := dedupeUintSlice([]uint(op.TargetInstanceIDs))
			slices.Sort(targetIDs)
			var instances []domain.Instance
			if len(targetIDs) > 0 {
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
					Where("deleted_at IS NULL AND id IN ?", targetIDs).
					Order("id ASC").
					Find(&instances).Error; err != nil {
					return err
				}
			}
			hasConflict := len(instances) != len(targetIDs)
			if !hasConflict {
				for _, inst := range instances {
					if inst.Status == constants.StaticIPStatusReleased || inst.Status == constants.StaticIPStatusInStock || inst.UserID != op.UserID {
						hasConflict = true
						break
					}
					if inst.PendingOperationID != 0 && inst.PendingOperationID != op.ID {
						hasConflict = true
						break
					}
				}
			}
			wasCanceled := op.Status == constants.StaticIPOperationStatusCanceled
			effectiveOutOfWindow := outOfWindow || wasCanceled
			if hasConflict {
				conflicted = true
				reason := "late_payment_instance_conflict"
				if len(targetIDs) > 0 {
					if err := tx.Model(&domain.Instance{}).
						Where("id IN ? AND pending_operation_id = ? AND deleted_at IS NULL", targetIDs, op.ID).
						Updates(map[string]any{"pending_operation_id": 0, "updated_at": ts}).Error; err != nil {
						return err
					}
				}
				if err := tx.Model(&domain.Operation{}).
					Where("id = ? AND deleted_at IS NULL", op.ID).
					Updates(map[string]any{
						"status":         constants.StaticIPOperationStatusFailed,
						"out_of_window":  effectiveOutOfWindow,
						"failure_reason": reason,
						"updated_at":     ts,
					}).Error; err != nil {
					return err
				}
				op.Status = constants.StaticIPOperationStatusFailed
				op.OutOfWindow = effectiveOutOfWindow
				op.FailureReason = reason
				op.UpdatedAt = ts
				cp := op
				result = &cp
				return nil
			}
			if len(targetIDs) > 0 {
				if err := tx.Model(&domain.Instance{}).
					Where("id IN ? AND (pending_operation_id = 0 OR pending_operation_id = ?) AND deleted_at IS NULL", targetIDs, op.ID).
					Updates(map[string]any{
						"pending_operation_id": op.ID,
						"updated_at":           ts,
					}).Error; err != nil {
					return err
				}
			}
			if err := tx.Model(&domain.Operation{}).
				Where("id = ? AND deleted_at IS NULL", op.ID).
				Updates(map[string]any{
					"status":         constants.StaticIPOperationStatusPaid,
					"out_of_window":  effectiveOutOfWindow,
					"failure_reason": "",
					"updated_at":     ts,
				}).Error; err != nil {
				return err
			}
			op.Status = constants.StaticIPOperationStatusPaid
			op.OutOfWindow = effectiveOutOfWindow
			op.FailureReason = ""
			op.UpdatedAt = ts
			cp := op
			result = &cp
			return nil
		default:
			conflicted = true
			cp := op
			result = &cp
			return nil
		}
	})
	if err != nil {
		return nil, false, err
	}
	return result, conflicted, nil
}

func (s *Store) ConfirmManualRenewalTx(cmd staticipcontract.ConfirmManualRenewalCommand) (*domain.Operation, bool, error) {
	if cmd.OperationID == 0 || cmd.AdminID == 0 {
		return nil, false, staticipcontract.ErrInvalidInput
	}
	now := cmd.Now.UTC()
	if now.IsZero() {
		now = time.Now().UTC()
	}
	overrides := make(map[uint]staticipcontract.ConfirmManualRenewalItemInput, len(cmd.Items))
	for _, item := range cmd.Items {
		if item.InstanceID == 0 {
			return nil, false, staticipcontract.ErrInvalidInput
		}
		if _, dup := overrides[item.InstanceID]; dup {
			return nil, false, staticipcontract.ErrInvalidInput
		}
		overrides[item.InstanceID] = item
	}

	var (
		result        domain.Operation
		justCompleted bool
	)
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var op domain.Operation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND id = ?", cmd.OperationID).
			First(&op).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return staticipcontract.ErrNotFound
			}
			return err
		}
		if strings.TrimSpace(op.SourceType) != constants.StaticIPSourceManual {
			return staticipcontract.ErrInvalidInput
		}
		if op.Status == constants.StaticIPOperationStatusCompleted {
			result = op
			return nil
		}
		if op.Status != constants.StaticIPOperationStatusPaid {
			return staticipcontract.ErrManualOperationNotPaid
		}

		var order orderdomain.Order
		if err := tx.Clauses(gormutil.LockForNoKeyUpdate()).
			Where("deleted_at IS NULL AND id = ?", op.LocalOrderID).
			First(&order).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return staticipcontract.ErrNotFound
			}
			return err
		}
		if order.PaidAt == nil ||
			order.Status == constants.OrderStatusCanceled ||
			order.Status == constants.OrderStatusRefunded ||
			order.Status == constants.OrderStatusPartiallyRefunded ||
			order.RefundedAmount.Decimal.IsPositive() {
			return staticipcontract.ErrManualOperationNotPaid
		}

		targetIDs := dedupeUintSlice([]uint(op.TargetInstanceIDs))
		slices.Sort(targetIDs)
		if len(targetIDs) == 0 {
			return staticipcontract.ErrInvalidInput
		}
		targetSet := make(map[uint]struct{}, len(targetIDs))
		for _, tid := range targetIDs {
			targetSet[tid] = struct{}{}
		}
		for itemInstID := range overrides {
			if _, ok := targetSet[itemInstID]; !ok {
				return staticipcontract.ErrInvalidInput
			}
		}
		var instances []domain.Instance
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND id IN ?", targetIDs).
			Order("id ASC").
			Find(&instances).Error; err != nil {
			return err
		}
		if len(instances) != len(targetIDs) {
			return staticipcontract.ErrNotFound
		}

		upstreamItems := make([]upstream.StaticIPItem, 0, len(instances))
		for i := range instances {
			inst := &instances[i]
			if inst.UserID != op.UserID ||
				inst.Status == constants.StaticIPStatusReleased ||
				inst.Status == constants.StaticIPStatusInStock ||
				inst.PendingOperationID != op.ID {
				return staticipcontract.ErrManualOperationNotPaid
			}
			ov := overrides[inst.ID]

			var newExpire time.Time
			if ov.NewExpireAt != nil && !ov.NewExpireAt.IsZero() {
				newExpire = ov.NewExpireAt.UTC()
			} else {
				base := now
				if inst.ExpireAt != nil && inst.ExpireAt.UTC().After(base) {
					base = inst.ExpireAt.UTC()
				}
				newExpire = base.Add(time.Duration(max(op.DurationDays, 1)) * 24 * time.Hour)
			}
			if !newExpire.After(now) {
				return staticipcontract.ErrInvalidInput
			}

			nextHost := inst.Host
			nextExitIP := inst.ExitIP
			nextPort := inst.Port
			nextUsername := inst.Username
			nextPassword := inst.Password
			nextProtocol := inst.Protocol
			if ov.Host != nil {
				nextHost = strings.ToLower(strings.TrimSpace(*ov.Host))
				if nextHost == "" {
					return staticipcontract.ErrInvalidInput
				}
			}
			if ov.ExitIP != nil {
				nextExitIP = strings.TrimSpace(*ov.ExitIP)
			}
			if ov.Port != nil {
				port, portOK := canonicalizeTCPPortStore(*ov.Port)
				if !portOK {
					return staticipcontract.ErrInvalidInput
				}
				nextPort = port
			}
			if ov.Username != nil {
				nextUsername = strings.TrimSpace(*ov.Username)
			}
			if ov.Password != nil {
				nextPassword = strings.TrimSpace(*ov.Password)
			}
			if ov.Protocol != nil {
				nextProtocol = strings.ToLower(strings.TrimSpace(*ov.Protocol))
				if nextProtocol == "" {
					return staticipcontract.ErrInvalidInput
				}
			}
			if nextHost != inst.Host || nextPort != inst.Port || nextUsername != inst.Username {
				var dupCount int64
				if err := tx.Model(&domain.Instance{}).
					Where("deleted_at IS NULL AND id <> ? AND source_type = ? AND status <> ? AND host = ? AND port = ? AND username = ?",
						inst.ID, constants.StaticIPSourceManual, constants.StaticIPStatusReleased, nextHost, nextPort, nextUsername).
					Count(&dupCount).Error; err != nil {
					return err
				}
				if dupCount > 0 {
					return staticipcontract.ErrManualInstanceDuplicate
				}
			}

			newStatus := constants.StaticIPStatusActive
			if newExpire.Sub(now) <= 7*24*time.Hour {
				newStatus = constants.StaticIPStatusExpiringSoon
			}
			cutoff := newExpire.Add(-time.Duration(max(cmd.CutoffHours, 0)) * time.Hour)
			if err := tx.Model(&domain.Instance{}).
				Where("id = ? AND deleted_at IS NULL", inst.ID).
				Updates(map[string]any{
					"host":                 nextHost,
					"exit_ip":              nextExitIP,
					"port":                 nextPort,
					"username":             nextUsername,
					"password":             nextPassword,
					"protocol":             nextProtocol,
					"expire_at":            newExpire,
					"renew_cutoff_at":      cutoff,
					"status":               newStatus,
					"reminded_tier_days":   0,
					"reminded_expire_at":   nil,
					"pending_operation_id": 0,
					"updated_at":           now,
				}).Error; err != nil {
				if isUniqueConstraintErr(err) {
					return staticipcontract.ErrManualInstanceDuplicate
				}
				return err
			}

			upstreamItems = append(upstreamItems, upstream.StaticIPItem{
				ExternalInstanceID: inst.ExternalInstanceID,
				ProxyType:          inst.ProxyType,
				AreaCode:           inst.AreaCode,
				AreaName:           inst.AreaName,
				CountryCode:        inst.CountryCode,
				CountryName:        inst.CountryName,
				CityCode:           inst.CityCode,
				CityName:           inst.CityName,
				Host:               nextHost,
				ExitIP:             nextExitIP,
				Port:               nextPort,
				Username:           nextUsername,
				Password:           nextPassword,
				Protocol:           nextProtocol,
				Status:             newStatus,
				Mbps:               inst.Mbps,
				ActivatedAt:        inst.ActivatedAt,
				ExpireAt:           &newExpire,
			})
		}

		formatted := upstream.FormatStaticIPFulfillment(upstreamItems, &now)
		deliveryData := formatted.DeliveryData
		if deliveryData == nil {
			deliveryData = jsonmap.JSON{}
		}
		deliveryData["action"] = constants.ProcurementActionRenew
		deliveryData["source_type"] = constants.StaticIPSourceManual
		if note := strings.TrimSpace(cmd.DeliveryNote); note != "" {
			deliveryData["note"] = note
		}

		var existingFulfillment fulfillmentdomain.Fulfillment
		fErr := tx.Where("order_id = ?", op.LocalOrderID).First(&existingFulfillment).Error
		if errors.Is(fErr, gorm.ErrRecordNotFound) {
			deliveredBy := cmd.AdminID
			f := &fulfillmentdomain.Fulfillment{
				OrderID:       op.LocalOrderID,
				Type:          constants.FulfillmentTypeManual,
				Status:        constants.FulfillmentStatusDelivered,
				Payload:       formatted.Payload,
				LogisticsJSON: deliveryData,
				DeliveredBy:   &deliveredBy,
				DeliveredAt:   &now,
				CreatedAt:     now,
				UpdatedAt:     now,
			}
			if err := tx.Create(f).Error; err != nil {
				return err
			}
		} else if fErr != nil {
			return fErr
		}

		if err := tx.Model(&orderdomain.Order{}).
			Where("id = ? AND deleted_at IS NULL", op.LocalOrderID).
			Updates(map[string]any{
				"status":     constants.OrderStatusDelivered,
				"updated_at": now,
			}).Error; err != nil {
			return err
		}

		meta := cloneJSONMap(op.ResultMeta)
		meta["confirmed_by_admin_id"] = cmd.AdminID
		meta["confirmed_at"] = now.Format(time.RFC3339)
		if note := strings.TrimSpace(cmd.DeliveryNote); note != "" {
			meta["delivery_note"] = note
		}
		if err := tx.Model(&domain.Operation{}).
			Where("id = ? AND deleted_at IS NULL", op.ID).
			Updates(map[string]any{
				"status":       constants.StaticIPOperationStatusCompleted,
				"result_meta":  meta,
				"completed_at": now,
				"updated_at":   now,
			}).Error; err != nil {
			return err
		}
		op.Status = constants.StaticIPOperationStatusCompleted
		op.ResultMeta = meta
		op.CompletedAt = &now
		op.UpdatedAt = now
		result = op
		justCompleted = true
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return &result, justCompleted, nil
}

func (s *Store) FailManualRenewalTx(opID uint, adminID uint, reason string, now time.Time) (*domain.Operation, error) {
	if opID == 0 || adminID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	ts := now.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	trimmedReason := strings.TrimSpace(reason)
	var result domain.Operation
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var op domain.Operation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("deleted_at IS NULL AND id = ?", opID).
			First(&op).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return staticipcontract.ErrNotFound
			}
			return err
		}
		if strings.TrimSpace(op.SourceType) != constants.StaticIPSourceManual {
			return staticipcontract.ErrInvalidInput
		}
		if op.Status == constants.StaticIPOperationStatusFailed {
			result = op
			return nil
		}
		if op.Status != constants.StaticIPOperationStatusPaid {
			return staticipcontract.ErrManualOperationNotPaid
		}
		meta := cloneJSONMap(op.ResultMeta)
		meta["failed_by_admin_id"] = adminID
		meta["failed_at"] = ts.Format(time.RFC3339)
		if err := tx.Model(&domain.Operation{}).
			Where("id = ? AND deleted_at IS NULL", op.ID).
			Updates(map[string]any{
				"status":         constants.StaticIPOperationStatusFailed,
				"failure_reason": trimmedReason,
				"result_meta":    meta,
				"updated_at":     ts,
			}).Error; err != nil {
			return err
		}
		if targetIDs := dedupeUintSlice([]uint(op.TargetInstanceIDs)); len(targetIDs) > 0 {
			if err := tx.Model(&domain.Instance{}).
				Where("id IN ? AND pending_operation_id = ? AND deleted_at IS NULL", targetIDs, op.ID).
				Updates(map[string]any{
					"pending_operation_id": 0,
					"updated_at":           ts,
				}).Error; err != nil {
				return err
			}
		}
		op.Status = constants.StaticIPOperationStatusFailed
		op.FailureReason = trimmedReason
		op.ResultMeta = meta
		op.UpdatedAt = ts
		result = op
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *Store) HasPendingManualRenewalForOrderInstances(orderID uint) (bool, error) {
	if orderID == 0 {
		return false, nil
	}
	var count int64
	if err := s.db.Model(&domain.Instance{}).
		Where("deleted_at IS NULL AND order_id = ? AND source_type = ? AND status <> ? AND pending_operation_id > 0",
			orderID, constants.StaticIPSourceManual, constants.StaticIPStatusReleased).
		Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func canonicalizeTCPPortStore(raw string) (string, bool) {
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
