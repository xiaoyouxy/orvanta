package gormstore

import (
	"errors"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	affiliatecontract "github.com/dujiao-next/internal/modules/affiliate/contract"
	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Store GORM 推广返利仓储
type Store struct {
	db *gorm.DB
}

// New 创建推广返利仓储
func New(db *gorm.DB) *Store {
	return &Store{db: db}
}

func (r *Store) WithinTransaction(fn func(affiliatecontract.Store) error) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		return fn(New(tx))
	})
}

// GetProfileByID 按ID获取推广档案
func (r *Store) GetProfileByID(id uint) (*affiliatedomain.Profile, error) {
	if id == 0 {
		return nil, nil
	}
	var profile affiliatedomain.Profile
	if err := r.db.Where("affiliate_profiles.deleted_at IS NULL").Preload("User", "deleted_at IS NULL").First(&profile, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &profile, nil
}

// GetProfileByIDForUpdate locks and loads an affiliate profile row inside a transaction.
func (r *Store) GetProfileByIDForUpdate(id uint) (*affiliatedomain.Profile, error) {
	if id == 0 {
		return nil, nil
	}
	var profile affiliatedomain.Profile
	if err := r.db.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).
		Where("affiliate_profiles.deleted_at IS NULL").
		First(&profile, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &profile, nil
}

// UpdateProfileStatus 更新推广档案状态
func (r *Store) UpdateProfileStatus(id uint, status string, updatedAt time.Time) error {
	if id == 0 {
		return nil
	}
	return r.db.Model(&affiliatedomain.Profile{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Updates(map[string]interface{}{
			"status":     strings.TrimSpace(status),
			"updated_at": updatedAt,
		}).Error
}

// BatchUpdateProfileStatus 批量更新推广档案状态
func (r *Store) BatchUpdateProfileStatus(ids []uint, status string, updatedAt time.Time) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	result := r.db.Model(&affiliatedomain.Profile{}).
		Where("id IN ? AND deleted_at IS NULL", ids).
		Updates(map[string]interface{}{
			"status":     strings.TrimSpace(status),
			"updated_at": updatedAt,
		})
	if result.Error != nil {
		return 0, result.Error
	}
	return result.RowsAffected, nil
}

// UpdateProfileConfig updates per-promoter rate/cap/note fields with tri-state semantics.
func (r *Store) UpdateProfileConfig(id uint, update affiliatecontract.ProfileConfigUpdate, updatedAt time.Time) error {
	if id == 0 {
		return nil
	}
	fields := buildProfileConfigUpdateMap(update, updatedAt)
	if len(fields) <= 1 {
		return nil
	}
	return r.db.Model(&affiliatedomain.Profile{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Updates(fields).Error
}

// BatchUpdateProfileConfig updates per-promoter rate/cap/note fields for multiple profiles.
func (r *Store) BatchUpdateProfileConfig(ids []uint, update affiliatecontract.ProfileConfigUpdate, updatedAt time.Time) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	fields := buildProfileConfigUpdateMap(update, updatedAt)
	if len(fields) <= 1 {
		return 0, nil
	}
	result := r.db.Model(&affiliatedomain.Profile{}).
		Where("id IN ? AND deleted_at IS NULL", ids).
		Updates(fields)
	if result.Error != nil {
		return 0, result.Error
	}
	return result.RowsAffected, nil
}

func buildProfileConfigUpdateMap(update affiliatecontract.ProfileConfigUpdate, updatedAt time.Time) map[string]interface{} {
	fields := map[string]interface{}{
		"updated_at": updatedAt,
	}
	if update.SetCommissionRatePercent {
		if update.CommissionRatePercent == nil {
			fields["commission_rate_percent"] = nil
		} else {
			fields["commission_rate_percent"] = *update.CommissionRatePercent
		}
	}
	if update.SetCommissionCapAmount {
		if update.CommissionCapAmount == nil {
			fields["commission_cap_amount"] = nil
		} else {
			fields["commission_cap_amount"] = *update.CommissionCapAmount
		}
	}
	if update.SetOrderCommissionCapAmount {
		if update.OrderCommissionCapAmount == nil {
			fields["order_commission_cap_amount"] = nil
		} else {
			fields["order_commission_cap_amount"] = *update.OrderCommissionCapAmount
		}
	}
	if update.SetRateNote {
		fields["rate_note"] = strings.TrimSpace(update.RateNote)
	}
	return fields
}

// GetProfileByUserID 按用户ID获取推广档案
func (r *Store) GetProfileByUserID(userID uint) (*affiliatedomain.Profile, error) {
	if userID == 0 {
		return nil, nil
	}
	var profile affiliatedomain.Profile
	if err := r.db.Preload("User", "deleted_at IS NULL").Where("user_id = ? AND affiliate_profiles.deleted_at IS NULL", userID).First(&profile).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &profile, nil
}

// GetProfileByUserIDForUpdate locks and loads a user's affiliate profile inside a transaction.
func (r *Store) GetProfileByUserIDForUpdate(userID uint) (*affiliatedomain.Profile, error) {
	if userID == 0 {
		return nil, nil
	}
	var profile affiliatedomain.Profile
	if err := r.db.Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).
		Where("user_id = ? AND affiliate_profiles.deleted_at IS NULL", userID).
		First(&profile).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &profile, nil
}

// GetProfileByCode 按联盟ID获取推广档案
func (r *Store) GetProfileByCode(code string) (*affiliatedomain.Profile, error) {
	normalized := strings.ToUpper(strings.TrimSpace(code))
	if normalized == "" {
		return nil, nil
	}
	var profile affiliatedomain.Profile
	if err := r.db.Preload("User", "deleted_at IS NULL").Where("affiliate_code = ? AND affiliate_profiles.deleted_at IS NULL", normalized).First(&profile).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &profile, nil
}

// CreateProfile 创建推广档案
func (r *Store) CreateProfile(profile *affiliatedomain.Profile) error {
	return r.db.Create(profile).Error
}

// ListProfiles 查询推广档案列表
func (r *Store) ListProfiles(filter affiliatecontract.ProfileListFilter) ([]affiliatedomain.Profile, int64, error) {
	query := r.db.Model(&affiliatedomain.Profile{}).Where("affiliate_profiles.deleted_at IS NULL").Preload("User", "deleted_at IS NULL")
	if filter.UserID != 0 {
		query = query.Where("affiliate_profiles.user_id = ?", filter.UserID)
	}
	if code := strings.TrimSpace(filter.Code); code != "" {
		query = query.Where("affiliate_profiles.affiliate_code = ?", strings.ToUpper(code))
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		query = query.Where("affiliate_profiles.status = ?", status)
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		query = query.
			Joins("LEFT JOIN users ON users.id = affiliate_profiles.user_id AND users.deleted_at IS NULL").
			Where("(users.email LIKE ? OR users.display_name LIKE ? OR affiliate_profiles.affiliate_code LIKE ?)", like, like, like)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	query = applyPagination(query, filter.Page, filter.PageSize)

	var rows []affiliatedomain.Profile
	if err := query.Order("affiliate_profiles.id desc").Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// CreateClick 创建推广点击记录
func (r *Store) CreateClick(click *affiliatedomain.Click) error {
	return r.db.Create(click).Error
}

// HasRecentClick 查询是否存在近期重复点击记录
func (r *Store) HasRecentClick(profileID uint, visitorKey, landingPath string, since time.Time) (bool, error) {
	if profileID == 0 || strings.TrimSpace(visitorKey) == "" {
		return false, nil
	}
	query := r.db.Model(&affiliatedomain.Click{}).
		Where("affiliate_profile_id = ? AND visitor_key = ? AND created_at >= ?",
			profileID,
			strings.TrimSpace(visitorKey),
			since,
		)
	if path := strings.TrimSpace(landingPath); path != "" {
		query = query.Where("landing_path = ?", path)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return false, err
	}
	return total > 0, nil
}

// GetLatestActiveProfileByVisitorKey 查询访客最近一次有效点击对应的推广用户
func (r *Store) GetLatestActiveProfileByVisitorKey(visitorKey string, since time.Time) (*affiliatedomain.Profile, error) {
	key := strings.TrimSpace(visitorKey)
	if key == "" {
		return nil, nil
	}

	var profile affiliatedomain.Profile
	err := r.db.Model(&affiliatedomain.Profile{}).
		Joins("JOIN affiliate_clicks ac ON ac.affiliate_profile_id = affiliate_profiles.id").
		Where("ac.visitor_key = ? AND ac.created_at >= ? AND affiliate_profiles.status = ? AND affiliate_profiles.deleted_at IS NULL",
			key,
			since,
			constants.AffiliateProfileStatusActive,
		).
		Order("ac.created_at DESC, ac.id DESC").
		Limit(1).
		Preload("User", "deleted_at IS NULL").
		First(&profile).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &profile, nil
}

// CountClicksByProfile 统计推广点击数
func (r *Store) CountClicksByProfile(profileID uint) (int64, error) {
	if profileID == 0 {
		return 0, nil
	}
	var total int64
	if err := r.db.Model(&affiliatedomain.Click{}).Where("affiliate_profile_id = ?", profileID).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

// GetCommissionByOrderAndProfile 按订单和推广人查询佣金
func (r *Store) GetCommissionByOrderAndProfile(orderID, profileID uint, commissionType string) (*affiliatedomain.Commission, error) {
	if orderID == 0 || profileID == 0 {
		return nil, nil
	}
	ctype := strings.TrimSpace(commissionType)
	if ctype == "" {
		ctype = constants.AffiliateCommissionTypeOrder
	}
	var commission affiliatedomain.Commission
	if err := r.db.Where("order_id = ? AND affiliate_profile_id = ? AND commission_type = ? AND deleted_at IS NULL", orderID, profileID, ctype).
		First(&commission).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &commission, nil
}

// CreateCommission 创建佣金记录
func (r *Store) CreateCommission(commission *affiliatedomain.Commission) error {
	return r.db.Create(commission).Error
}

// UpdateCommission 更新佣金记录
func (r *Store) UpdateCommission(commission *affiliatedomain.Commission) error {
	if commission == nil || commission.ID == 0 {
		return nil
	}
	return r.db.Model(&affiliatedomain.Commission{}).
		Where("id = ? AND deleted_at IS NULL", commission.ID).
		Select("*").
		Updates(commission).Error
}

// ListCommissions 查询佣金记录
func (r *Store) ListCommissions(filter affiliatecontract.CommissionListFilter) ([]affiliatedomain.Commission, int64, error) {
	query := r.db.Model(&affiliatedomain.Commission{}).
		Where("affiliate_commissions.deleted_at IS NULL").
		Preload("AffiliateProfile", "deleted_at IS NULL").
		Preload("AffiliateProfile.User", "deleted_at IS NULL").
		Preload("Order", "deleted_at IS NULL")
	if filter.AffiliateProfileID != 0 {
		query = query.Where("affiliate_commissions.affiliate_profile_id = ?", filter.AffiliateProfileID)
	}
	if filter.OrderID != 0 {
		query = query.Where("affiliate_commissions.order_id = ?", filter.OrderID)
	}
	if orderNo := strings.TrimSpace(filter.OrderNo); orderNo != "" {
		query = query.Joins("LEFT JOIN orders ON orders.id = affiliate_commissions.order_id AND orders.deleted_at IS NULL").
			Where("orders.order_no LIKE ?", "%"+orderNo+"%")
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		query = query.Where("affiliate_commissions.status = ?", status)
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		query = query.
			Joins("LEFT JOIN affiliate_profiles ap ON ap.id = affiliate_commissions.affiliate_profile_id AND ap.deleted_at IS NULL").
			Joins("LEFT JOIN users u ON u.id = ap.user_id AND u.deleted_at IS NULL").
			Where("(u.email LIKE ? OR u.display_name LIKE ? OR ap.affiliate_code LIKE ?)", like, like, like)
	}
	if filter.CreatedFrom != nil {
		query = query.Where("affiliate_commissions.created_at >= ?", *filter.CreatedFrom)
	}
	if filter.CreatedTo != nil {
		query = query.Where("affiliate_commissions.created_at <= ?", *filter.CreatedTo)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	query = applyPagination(query, filter.Page, filter.PageSize)

	var rows []affiliatedomain.Commission
	if err := query.Order("affiliate_commissions.id desc").Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ListCommissionsByOrder 按订单查询佣金记录
func (r *Store) ListCommissionsByOrder(orderID uint, statuses []string) ([]affiliatedomain.Commission, error) {
	if orderID == 0 {
		return []affiliatedomain.Commission{}, nil
	}
	query := r.db.Model(&affiliatedomain.Commission{}).Where("order_id = ? AND deleted_at IS NULL", orderID)
	if len(statuses) > 0 {
		query = query.Where("status IN ?", statuses)
	}
	var rows []affiliatedomain.Commission
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListCommissionsByOrderForUpdate 按订单查询佣金并加锁
func (r *Store) ListCommissionsByOrderForUpdate(orderID uint, statuses []string) ([]affiliatedomain.Commission, error) {
	if orderID == 0 {
		return []affiliatedomain.Commission{}, nil
	}
	query := r.db.Model(&affiliatedomain.Commission{}).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("order_id = ? AND deleted_at IS NULL", orderID)
	if len(statuses) > 0 {
		query = query.Where("status IN ?", statuses)
	}
	var rows []affiliatedomain.Commission
	if err := query.Order("id asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListCommissionsByWithdrawIDForUpdate 按提现单查询并锁定佣金记录
func (r *Store) ListCommissionsByWithdrawIDForUpdate(withdrawID uint) ([]affiliatedomain.Commission, error) {
	if withdrawID == 0 {
		return []affiliatedomain.Commission{}, nil
	}
	var rows []affiliatedomain.Commission
	if err := r.db.Model(&affiliatedomain.Commission{}).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("withdraw_request_id = ? AND deleted_at IS NULL", withdrawID).
		Order("id asc").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// ListCommissionsForWithdrawPayForUpdate locks all commissions bound to the withdraw and any sibling rows of the same orders in id ASC order.
func (r *Store) ListCommissionsForWithdrawPayForUpdate(withdrawID uint) ([]affiliatedomain.Commission, error) {
	if withdrawID == 0 {
		return []affiliatedomain.Commission{}, nil
	}
	var orderIDs []uint
	if err := r.db.Model(&affiliatedomain.Commission{}).
		Distinct("order_id").
		Where("withdraw_request_id = ? AND deleted_at IS NULL", withdrawID).
		Pluck("order_id", &orderIDs).Error; err != nil {
		return nil, err
	}
	query := r.db.Model(&affiliatedomain.Commission{}).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("deleted_at IS NULL")
	if len(orderIDs) > 0 {
		query = query.Where("(withdraw_request_id = ? OR order_id IN ?)", withdrawID, orderIDs)
	} else {
		query = query.Where("withdraw_request_id = ?", withdrawID)
	}
	var rows []affiliatedomain.Commission
	if err := query.Order("id asc").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// MarkPendingCommissionsAvailable 批量将待确认佣金转可提现
func (r *Store) MarkPendingCommissionsAvailable(before, now time.Time) (int64, error) {
	result := r.db.Model(&affiliatedomain.Commission{}).
		Where("status = ? AND confirm_at IS NOT NULL AND confirm_at <= ? AND withdraw_request_id IS NULL AND deleted_at IS NULL",
			constants.AffiliateCommissionStatusPendingConfirm, before).
		Updates(map[string]interface{}{
			"status":       constants.AffiliateCommissionStatusAvailable,
			"available_at": now,
			"updated_at":   now,
		})
	if result.Error != nil {
		return 0, result.Error
	}
	return result.RowsAffected, nil
}

// CountValidOrdersByProfile 统计有效订单数
func (r *Store) CountValidOrdersByProfile(profileID uint) (int64, error) {
	if profileID == 0 {
		return 0, nil
	}
	var total int64
	if err := r.db.Model(&affiliatedomain.Commission{}).
		Where("affiliate_profile_id = ? AND status <> ? AND deleted_at IS NULL", profileID, constants.AffiliateCommissionStatusRejected).
		Distinct("order_id").
		Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

// SumCommissionByProfile 汇总指定状态佣金金额
func (r *Store) SumCommissionByProfile(profileID uint, statuses []string, unboundOnly bool) (decimal.Decimal, error) {
	if profileID == 0 || len(statuses) == 0 {
		return decimal.Zero, nil
	}
	query := r.db.Model(&affiliatedomain.Commission{}).
		Where("affiliate_profile_id = ? AND status IN ? AND deleted_at IS NULL", profileID, statuses)
	if unboundOnly {
		query = query.Where("withdraw_request_id IS NULL")
	}

	var row struct {
		Total decimal.Decimal `gorm:"column:total"`
	}
	if err := query.Select("COALESCE(SUM(commission_amount), 0) AS total").Scan(&row).Error; err != nil {
		return decimal.Zero, err
	}
	return row.Total.Round(2), nil
}

// ListAvailableCommissionsForUpdate 查询并锁定可提现佣金
func (r *Store) ListAvailableCommissionsForUpdate(profileID uint) ([]affiliatedomain.Commission, error) {
	if profileID == 0 {
		return []affiliatedomain.Commission{}, nil
	}
	var rows []affiliatedomain.Commission
	if err := r.db.Model(&affiliatedomain.Commission{}).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("affiliate_profile_id = ? AND status = ? AND withdraw_request_id IS NULL AND deleted_at IS NULL",
			profileID, constants.AffiliateCommissionStatusAvailable).
		Order("id asc").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// BatchUpdateCommissions 批量更新佣金记录
func (r *Store) BatchUpdateCommissions(ids []uint, updates map[string]interface{}) error {
	if len(ids) == 0 {
		return nil
	}
	return r.db.Model(&affiliatedomain.Commission{}).Where("id IN ? AND deleted_at IS NULL", ids).Updates(updates).Error
}

// SumDeferredRefundDeductByWithdrawIDs aggregates pending deferred refund deductions per withdraw request.
func (r *Store) SumDeferredRefundDeductByWithdrawIDs(withdrawIDs []uint) (map[uint]decimal.Decimal, error) {
	result := make(map[uint]decimal.Decimal, len(withdrawIDs))
	if len(withdrawIDs) == 0 {
		return result, nil
	}
	var rows []struct {
		WithdrawRequestID uint            `gorm:"column:withdraw_request_id"`
		Total             decimal.Decimal `gorm:"column:total"`
	}
	if err := r.db.Model(&affiliatedomain.Commission{}).
		Select("withdraw_request_id, COALESCE(SUM(deferred_refund_deduct), 0) AS total").
		Where("withdraw_request_id IN ? AND deleted_at IS NULL", withdrawIDs).
		Group("withdraw_request_id").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		if row.WithdrawRequestID == 0 {
			continue
		}
		result[row.WithdrawRequestID] = row.Total.Round(2)
	}
	return result, nil
}

// SumActiveCommissionUsageByProfile returns total active commission quota usage (commission_amount - deferred_refund_deduct) for non-rejected rows.
func (r *Store) SumActiveCommissionUsageByProfile(profileID uint) (decimal.Decimal, error) {
	if profileID == 0 {
		return decimal.Zero, nil
	}
	var agg struct {
		Total decimal.Decimal `gorm:"column:total"`
	}
	if err := r.db.Model(&affiliatedomain.Commission{}).
		Select("COALESCE(SUM(CASE WHEN commission_amount > deferred_refund_deduct THEN commission_amount - deferred_refund_deduct ELSE 0 END), 0) AS total").
		Where("affiliate_profile_id = ? AND status <> ? AND deleted_at IS NULL", profileID, constants.AffiliateCommissionStatusRejected).
		Scan(&agg).Error; err != nil {
		return decimal.Zero, err
	}
	return agg.Total.Round(2), nil
}

// CreateWithdraw 创建提现申请
func (r *Store) CreateWithdraw(req *affiliatedomain.WithdrawRequest) error {
	return r.db.Create(req).Error
}

// UpdateWithdraw 更新提现申请
func (r *Store) UpdateWithdraw(req *affiliatedomain.WithdrawRequest) error {
	if req == nil || req.ID == 0 {
		return nil
	}
	return r.db.Model(&affiliatedomain.WithdrawRequest{}).
		Where("id = ? AND deleted_at IS NULL", req.ID).
		Select("*").
		Updates(req).Error
}

// GetWithdrawByID 按ID查询提现申请
func (r *Store) GetWithdrawByID(id uint) (*affiliatedomain.WithdrawRequest, error) {
	if id == 0 {
		return nil, nil
	}
	var row affiliatedomain.WithdrawRequest
	if err := r.db.Where("affiliate_withdraw_requests.deleted_at IS NULL").Preload("AffiliateProfile", "deleted_at IS NULL").Preload("AffiliateProfile.User", "deleted_at IS NULL").Preload("Processor", "deleted_at IS NULL").First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

// GetWithdrawByIDForUpdate 按ID锁定查询提现申请
func (r *Store) GetWithdrawByIDForUpdate(id uint) (*affiliatedomain.WithdrawRequest, error) {
	if id == 0 {
		return nil, nil
	}
	var row affiliatedomain.WithdrawRequest
	if err := r.db.Where("affiliate_withdraw_requests.deleted_at IS NULL").Clauses(clause.Locking{Strength: "NO KEY UPDATE"}).First(&row, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &row, nil
}

// ListWithdraws 查询提现申请列表
func (r *Store) ListWithdraws(filter affiliatecontract.WithdrawListFilter) ([]affiliatedomain.WithdrawRequest, int64, error) {
	query := r.db.Model(&affiliatedomain.WithdrawRequest{}).
		Where("affiliate_withdraw_requests.deleted_at IS NULL").
		Preload("AffiliateProfile", "deleted_at IS NULL").
		Preload("AffiliateProfile.User", "deleted_at IS NULL").
		Preload("Processor", "deleted_at IS NULL")

	if filter.AffiliateProfileID != 0 {
		query = query.Where("affiliate_withdraw_requests.affiliate_profile_id = ?", filter.AffiliateProfileID)
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		query = query.Where("affiliate_withdraw_requests.status = ?", status)
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		query = query.
			Joins("LEFT JOIN affiliate_profiles ap ON ap.id = affiliate_withdraw_requests.affiliate_profile_id AND ap.deleted_at IS NULL").
			Joins("LEFT JOIN users u ON u.id = ap.user_id AND u.deleted_at IS NULL").
			Where("(u.email LIKE ? OR u.display_name LIKE ? OR ap.affiliate_code LIKE ? OR affiliate_withdraw_requests.account LIKE ?)",
				like, like, like, like)
	}
	if filter.CreatedFrom != nil {
		query = query.Where("affiliate_withdraw_requests.created_at >= ?", *filter.CreatedFrom)
	}
	if filter.CreatedTo != nil {
		query = query.Where("affiliate_withdraw_requests.created_at <= ?", *filter.CreatedTo)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	query = applyPagination(query, filter.Page, filter.PageSize)

	var rows []affiliatedomain.WithdrawRequest
	if err := query.Order("affiliate_withdraw_requests.id desc").Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// GetProfileStatsBatch 批量汇总推广用户统计信息
func (r *Store) GetProfileStatsBatch(profileIDs []uint) (map[uint]affiliatecontract.ProfileStatsAggregate, error) {
	result := make(map[uint]affiliatecontract.ProfileStatsAggregate, len(profileIDs))
	if len(profileIDs) == 0 {
		return result, nil
	}

	for _, id := range profileIDs {
		if id == 0 {
			continue
		}
		result[id] = affiliatecontract.ProfileStatsAggregate{
			PendingCommission:     decimal.Zero,
			AvailableCommission:   decimal.Zero,
			WithdrawingCommission: decimal.Zero,
			WithdrawnCommission:   decimal.Zero,
			UsedCommissionQuota:   decimal.Zero,
		}
	}

	var clickRows []struct {
		AffiliateProfileID uint  `gorm:"column:affiliate_profile_id"`
		Total              int64 `gorm:"column:total"`
	}
	if err := r.db.Model(&affiliatedomain.Click{}).
		Select("affiliate_profile_id, COUNT(*) AS total").
		Where("affiliate_profile_id IN ?", profileIDs).
		Group("affiliate_profile_id").
		Scan(&clickRows).Error; err != nil {
		return nil, err
	}
	for _, row := range clickRows {
		item := result[row.AffiliateProfileID]
		item.ClickCount = row.Total
		result[row.AffiliateProfileID] = item
	}

	var commRows []struct {
		AffiliateProfileID uint            `gorm:"column:affiliate_profile_id"`
		ValidOrders        int64           `gorm:"column:valid_orders"`
		PendingTotal       decimal.Decimal `gorm:"column:pending_total"`
		AvailableTotal     decimal.Decimal `gorm:"column:available_total"`
		WithdrawingTotal   decimal.Decimal `gorm:"column:withdrawing_total"`
		WithdrawnTotal     decimal.Decimal `gorm:"column:withdrawn_total"`
		UsedQuotaTotal     decimal.Decimal `gorm:"column:used_quota_total"`
	}
	if err := r.db.Model(&affiliatedomain.Commission{}).
		Select(
			`affiliate_profile_id,
			COUNT(DISTINCT CASE WHEN status <> ? THEN order_id END) AS valid_orders,
			COALESCE(SUM(CASE WHEN status = ? THEN commission_amount ELSE 0 END), 0) AS pending_total,
			COALESCE(SUM(CASE WHEN status = ? AND withdraw_request_id IS NULL THEN commission_amount ELSE 0 END), 0) AS available_total,
			COALESCE(SUM(CASE WHEN status = ? AND withdraw_request_id IS NOT NULL THEN commission_amount ELSE 0 END), 0) AS withdrawing_total,
			COALESCE(SUM(CASE WHEN status = ? THEN commission_amount ELSE 0 END), 0) AS withdrawn_total,
			COALESCE(SUM(CASE WHEN status <> ? THEN (CASE WHEN commission_amount > deferred_refund_deduct THEN commission_amount - deferred_refund_deduct ELSE 0 END) ELSE 0 END), 0) AS used_quota_total`,
			constants.AffiliateCommissionStatusRejected,
			constants.AffiliateCommissionStatusPendingConfirm,
			constants.AffiliateCommissionStatusAvailable,
			constants.AffiliateCommissionStatusAvailable,
			constants.AffiliateCommissionStatusWithdrawn,
			constants.AffiliateCommissionStatusRejected,
		).
		Where("affiliate_profile_id IN ? AND deleted_at IS NULL", profileIDs).
		Group("affiliate_profile_id").
		Scan(&commRows).Error; err != nil {
		return nil, err
	}
	for _, row := range commRows {
		item := result[row.AffiliateProfileID]
		item.ValidOrderCount = row.ValidOrders
		item.PendingCommission = row.PendingTotal.Round(2)
		item.AvailableCommission = row.AvailableTotal.Round(2)
		item.WithdrawingCommission = row.WithdrawingTotal.Round(2)
		item.WithdrawnCommission = row.WithdrawnTotal.Round(2)
		item.UsedCommissionQuota = row.UsedQuotaTotal.Round(2)
		result[row.AffiliateProfileID] = item
	}

	if r.db.Migrator().HasTable(&affiliatedomain.Referral{}) {
		var referralRows []struct {
			AffiliateProfileID uint  `gorm:"column:affiliate_profile_id"`
			Total              int64 `gorm:"column:total"`
		}
		if err := r.db.Table("affiliate_referrals AS r").
			Joins("INNER JOIN users u ON u.id = r.referred_user_id AND u.deleted_at IS NULL").
			Select("r.affiliate_profile_id, COUNT(*) AS total").
			Where("r.affiliate_profile_id IN ?", profileIDs).
			Group("r.affiliate_profile_id").
			Scan(&referralRows).Error; err != nil {
			return nil, err
		}
		for _, row := range referralRows {
			item := result[row.AffiliateProfileID]
			item.ReferralCount = row.Total
			result[row.AffiliateProfileID] = item
		}
	}

	return result, nil
}

// GetReferralByReferredUserID loads the unique referral binding for a referred user.
func (r *Store) GetReferralByReferredUserID(userID uint) (*affiliatedomain.Referral, error) {
	if userID == 0 {
		return nil, nil
	}
	var ref affiliatedomain.Referral
	if err := r.db.Where("referred_user_id = ?", userID).First(&ref).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &ref, nil
}

// CreateReferralIfAbsent idempotently inserts a referral row, returning true when inserted.
func (r *Store) CreateReferralIfAbsent(referral *affiliatedomain.Referral) (bool, error) {
	if referral == nil || referral.AffiliateProfileID == 0 || referral.ReferredUserID == 0 {
		return false, nil
	}
	result := r.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "referred_user_id"}},
		DoNothing: true,
	}).Create(referral)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// UpsertReferral inserts or replaces a user's referral binding (used by admin referrer assignment).
func (r *Store) UpsertReferral(referral *affiliatedomain.Referral) error {
	if referral == nil || referral.AffiliateProfileID == 0 || referral.ReferredUserID == 0 {
		return nil
	}
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "referred_user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"affiliate_profile_id",
			"affiliate_code",
			"source",
			"created_at",
		}),
	}).Create(referral).Error
}

// DeleteReferralByReferredUserID hard-deletes a user's referral binding.
func (r *Store) DeleteReferralByReferredUserID(userID uint) error {
	if userID == 0 {
		return nil
	}
	return r.db.Where("referred_user_id = ?", userID).Delete(&affiliatedomain.Referral{}).Error
}

// ListReferralsByProfile paginates referred customers using idx_affiliate_referrals_profile_created
// and aggregates per-customer contribution strictly scoped to filter.AffiliateProfileID.
func (r *Store) ListReferralsByProfile(filter affiliatecontract.ReferralListFilter) ([]affiliatecontract.ReferralRow, int64, error) {
	if filter.AffiliateProfileID == 0 {
		return []affiliatecontract.ReferralRow{}, 0, nil
	}
	status := strings.ToLower(strings.TrimSpace(filter.Status))
	var total int64
	var refs []affiliatedomain.Referral
	if status == "converted" || status == "unconverted" {
		page := filter.Page
		if page <= 0 {
			page = 1
		}
		pageSize := filter.PageSize
		if pageSize <= 0 {
			pageSize = 20
		}
		offset := (page - 1) * pageSize

		var convertedUserIDs []uint
		if err := r.db.Table("affiliate_commissions AS c").
			Distinct("o.user_id").
			Joins("INNER JOIN orders o ON o.id = c.order_id").
			Where("c.affiliate_profile_id = ? AND c.status <> ? AND c.deleted_at IS NULL AND o.deleted_at IS NULL AND o.user_id > 0",
				filter.AffiliateProfileID, constants.AffiliateCommissionStatusRejected).
			Pluck("o.user_id", &convertedUserIDs).Error; err != nil {
			return nil, 0, err
		}
		convertedSet := make(map[uint]struct{}, len(convertedUserIDs))
		for _, uid := range convertedUserIDs {
			convertedSet[uid] = struct{}{}
		}

		type refKey struct {
			ID             uint `gorm:"column:id"`
			ReferredUserID uint `gorm:"column:referred_user_id"`
		}
		var allKeys []refKey
		if err := r.db.Table("affiliate_referrals AS r").
			Joins("INNER JOIN users u ON u.id = r.referred_user_id AND u.deleted_at IS NULL").
			Select("r.id, r.referred_user_id").
			Where("r.affiliate_profile_id = ?", filter.AffiliateProfileID).
			Order("r.created_at DESC, r.id DESC").
			Scan(&allKeys).Error; err != nil {
			return nil, 0, err
		}

		wantConverted := status == "converted"
		pageIDs := make([]uint, 0, pageSize)
		for _, k := range allKeys {
			_, isConv := convertedSet[k.ReferredUserID]
			if isConv != wantConverted {
				continue
			}
			if int(total) >= offset && len(pageIDs) < pageSize {
				pageIDs = append(pageIDs, k.ID)
			}
			total++
		}
		if len(pageIDs) == 0 {
			return []affiliatecontract.ReferralRow{}, total, nil
		}
		if err := r.db.Table("affiliate_referrals AS r").
			Select("r.id, r.affiliate_profile_id, r.referred_user_id, r.affiliate_code, r.source, r.created_at").
			Where("r.id IN ?", pageIDs).
			Order("r.created_at DESC, r.id DESC").
			Scan(&refs).Error; err != nil {
			return nil, 0, err
		}
	} else {
		query := r.db.Table("affiliate_referrals AS r").
			Joins("INNER JOIN users u ON u.id = r.referred_user_id AND u.deleted_at IS NULL").
			Where("r.affiliate_profile_id = ?", filter.AffiliateProfileID)
		if err := query.Count(&total).Error; err != nil {
			return nil, 0, err
		}
		if total == 0 {
			return []affiliatecontract.ReferralRow{}, 0, nil
		}
		if err := applyPagination(
			query.Select("r.id, r.affiliate_profile_id, r.referred_user_id, r.affiliate_code, r.source, r.created_at").
				Order("r.created_at DESC, r.id DESC"),
			filter.Page,
			filter.PageSize,
		).Scan(&refs).Error; err != nil {
			return nil, 0, err
		}
		if len(refs) == 0 {
			return []affiliatecontract.ReferralRow{}, total, nil
		}
	}

	userIDs := make([]uint, 0, len(refs))
	for _, ref := range refs {
		userIDs = append(userIDs, ref.ReferredUserID)
	}

	type userBrief struct {
		ID          uint   `gorm:"column:id"`
		Email       string `gorm:"column:email"`
		DisplayName string `gorm:"column:display_name"`
	}
	var users []userBrief
	if err := r.db.Table("users").
		Select("id, email, display_name").
		Where("id IN ? AND deleted_at IS NULL", userIDs).
		Scan(&users).Error; err != nil {
		return nil, 0, err
	}
	userMap := make(map[uint]userBrief, len(users))
	for _, u := range users {
		userMap[u.ID] = u
	}

	type orderOwner struct {
		ID     uint `gorm:"column:id"`
		UserID uint `gorm:"column:user_id"`
	}
	var pageOrders []orderOwner
	if err := r.db.Table("orders").
		Select("id, user_id").
		Where("user_id IN ? AND deleted_at IS NULL", userIDs).
		Scan(&pageOrders).Error; err != nil {
		return nil, 0, err
	}

	type contribAgg struct {
		ValidOrderCount int64
		TotalCommission decimal.Decimal
	}
	contribMap := make(map[uint]contribAgg, len(userIDs))
	if len(pageOrders) > 0 {
		orderIDs := make([]uint, 0, len(pageOrders))
		orderUserMap := make(map[uint]uint, len(pageOrders))
		for _, o := range pageOrders {
			orderIDs = append(orderIDs, o.ID)
			orderUserMap[o.ID] = o.UserID
		}
		type orderCommAgg struct {
			OrderID         uint            `gorm:"column:order_id"`
			TotalCommission decimal.Decimal `gorm:"column:total_commission"`
		}
		const orderIDBatchSize = 500
		for start := 0; start < len(orderIDs); start += orderIDBatchSize {
			end := start + orderIDBatchSize
			if end > len(orderIDs) {
				end = len(orderIDs)
			}
			var orderComms []orderCommAgg
			if err := r.db.Table("affiliate_commissions").
				Select("order_id, COALESCE(SUM(CASE WHEN commission_amount > deferred_refund_deduct THEN commission_amount - deferred_refund_deduct ELSE 0 END), 0) AS total_commission").
				Where("order_id IN ? AND affiliate_profile_id = ? AND status <> ? AND deleted_at IS NULL",
					orderIDs[start:end], filter.AffiliateProfileID, constants.AffiliateCommissionStatusRejected).
				Group("order_id").
				Scan(&orderComms).Error; err != nil {
				return nil, 0, err
			}
			for _, oc := range orderComms {
				uid := orderUserMap[oc.OrderID]
				agg := contribMap[uid]
				agg.ValidOrderCount++
				agg.TotalCommission = agg.TotalCommission.Add(oc.TotalCommission)
				contribMap[uid] = agg
			}
		}
	}

	rows := make([]affiliatecontract.ReferralRow, 0, len(refs))
	for _, ref := range refs {
		u := userMap[ref.ReferredUserID]
		c := contribMap[ref.ReferredUserID]
		rows = append(rows, affiliatecontract.ReferralRow{
			Referral:        ref,
			UserEmail:       u.Email,
			UserDisplayName: u.DisplayName,
			ValidOrderCount: c.ValidOrderCount,
			TotalCommission: c.TotalCommission.Round(2),
		})
	}
	return rows, total, nil
}

func applyPagination(query *gorm.DB, page, pageSize int) *gorm.DB {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	return query.Offset((page - 1) * pageSize).Limit(pageSize)
}

var _ affiliatecontract.Store = (*Store)(nil)
