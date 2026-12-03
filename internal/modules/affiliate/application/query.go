package application

import (
	"math"
	"strings"

	affiliatecontract "github.com/dujiao-next/internal/modules/affiliate/contract"
	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
)

// GetUserDashboard 获取用户返利中心数据
func (s *Service) GetUserDashboard(userID uint) (Dashboard, error) {
	dashboard := Dashboard{
		Opened:                false,
		PendingCommission:     money.FromDecimal(decimal.Zero),
		AvailableCommission:   money.FromDecimal(decimal.Zero),
		WithdrawingCommission: money.FromDecimal(decimal.Zero),
		WithdrawnCommission:   money.FromDecimal(decimal.Zero),
		UsedCommissionQuota:   money.FromDecimal(decimal.Zero),
	}
	if userID == 0 || s.repo == nil {
		return dashboard, nil
	}
	profile, err := s.repo.GetProfileByUserID(userID)
	if err != nil {
		return dashboard, err
	}
	if profile == nil {
		return dashboard, nil
	}

	stats, err := s.buildProfileStats(profile.ID)
	if err != nil {
		return dashboard, err
	}
	dashboard.Opened = true
	dashboard.AffiliateCode = profile.AffiliateCode
	dashboard.Status = profile.Status
	dashboard.PromotionPath = "/?aff=" + profile.AffiliateCode
	dashboard.ClickCount = stats.ClickCount
	dashboard.ValidOrderCount = stats.ValidOrderCount
	dashboard.ReferralCount = stats.ReferralCount
	dashboard.ConversionRate = stats.ConversionRate
	dashboard.PendingCommission = stats.PendingCommission
	dashboard.AvailableCommission = stats.AvailableCommission
	dashboard.WithdrawingCommission = stats.WithdrawingCommission
	dashboard.WithdrawnCommission = stats.WithdrawnCommission
	dashboard.CommissionRatePercent = profile.CommissionRatePercent
	dashboard.CommissionCapAmount = profile.CommissionCapAmount
	dashboard.OrderCommissionCapAmount = profile.OrderCommissionCapAmount
	dashboard.UsedCommissionQuota = stats.UsedCommissionQuota
	return dashboard, nil
}

// GetProductRates 返回当前推广员对某个商品（及其各规格）生效的返利比例。
//
// 比例与结算共用 ResolveAffiliateRate，保证“页面展示的比例”与“实际发放的比例”不会出现两套口径。
// 只对已开通且未停用的推广员开放：比例反映站点的毛利结构，不能暴露给普通访客。
func (s *Service) GetProductRates(userID, productID uint) (ProductRates, error) {
	result := ProductRates{SKUs: []SKURate{}}
	if userID == 0 || productID == 0 || s.repo == nil || s.productRepo == nil {
		return result, ErrNotOpened
	}
	setting, err := s.settings.GetAffiliateSetting()
	if err != nil {
		return result, err
	}
	if !setting.Enabled {
		return result, ErrDisabled
	}
	profile, err := s.repo.GetProfileByUserID(userID)
	if err != nil {
		return result, err
	}
	if profile == nil || strings.TrimSpace(profile.Status) != constants.AffiliateProfileStatusActive {
		return result, ErrNotOpened
	}
	products, err := s.productRepo.ListByIDs([]uint{productID})
	if err != nil {
		return result, err
	}
	if len(products) == 0 || !products[0].IsActive {
		return result, ErrNotFound
	}
	product := products[0]
	globalRate := decimal.NewFromFloat(setting.CommissionRate).Round(2)

	productRate, _ := ResolveAffiliateRateWithSource(nil, product.AffiliateRatePercent, profile.CommissionRatePercent, globalRate)
	result.RatePercent = money.FromDecimal(productRate)
	if s.skuRepo == nil {
		return result, nil
	}
	skus, err := s.skuRepo.ListByProduct(productID, true)
	if err != nil {
		return result, err
	}
	for _, sku := range skus {
		rate, _ := ResolveAffiliateRateWithSource(sku.AffiliateRatePercent, product.AffiliateRatePercent, profile.CommissionRatePercent, globalRate)
		result.SKUs = append(result.SKUs, SKURate{SKUID: sku.ID, RatePercent: money.FromDecimal(rate)})
	}
	return result, nil
}

// ListUserCommissions 查询用户佣金记录
func (s *Service) ListUserCommissions(userID uint, page, pageSize int, status string) ([]affiliatedomain.Commission, int64, error) {
	if userID == 0 || s.repo == nil {
		return []affiliatedomain.Commission{}, 0, nil
	}
	profile, err := s.repo.GetProfileByUserID(userID)
	if err != nil {
		return nil, 0, err
	}
	if profile == nil {
		return []affiliatedomain.Commission{}, 0, nil
	}
	return s.repo.ListCommissions(affiliatecontract.CommissionListFilter{
		Page:               page,
		PageSize:           pageSize,
		AffiliateProfileID: profile.ID,
		Status:             strings.TrimSpace(status),
	})
}

// ListUserWithdraws 查询用户提现记录
func (s *Service) ListUserWithdraws(userID uint, page, pageSize int, status string) ([]affiliatedomain.WithdrawRequest, int64, error) {
	if userID == 0 || s.repo == nil {
		return []affiliatedomain.WithdrawRequest{}, 0, nil
	}
	profile, err := s.repo.GetProfileByUserID(userID)
	if err != nil {
		return nil, 0, err
	}
	if profile == nil {
		return []affiliatedomain.WithdrawRequest{}, 0, nil
	}
	return s.repo.ListWithdraws(affiliatecontract.WithdrawListFilter{
		Page:               page,
		PageSize:           pageSize,
		AffiliateProfileID: profile.ID,
		Status:             strings.TrimSpace(status),
	})
}

// ListAdminUsers 后台查询推广用户列表
func (s *Service) ListAdminUsers(filter AdminProfileListFilter) ([]AdminUserItem, int64, error) {
	if s.repo == nil {
		return []AdminUserItem{}, 0, nil
	}
	rows, total, err := s.repo.ListProfiles(affiliatecontract.ProfileListFilter{
		Page:     filter.Page,
		PageSize: filter.PageSize,
		UserID:   filter.UserID,
		Status:   strings.TrimSpace(filter.Status),
		Code:     strings.TrimSpace(filter.Code),
		Keyword:  strings.TrimSpace(filter.Keyword),
	})
	if err != nil {
		return nil, 0, err
	}
	profileIDs := make([]uint, 0, len(rows))
	for _, row := range rows {
		if row.ID == 0 {
			continue
		}
		profileIDs = append(profileIDs, row.ID)
	}
	statsMap, err := s.repo.GetProfileStatsBatch(profileIDs)
	if err != nil {
		return nil, 0, err
	}
	result := make([]AdminUserItem, 0, len(rows))
	for _, row := range rows {
		agg := statsMap[row.ID]
		stats := Stats{
			ClickCount:            agg.ClickCount,
			ValidOrderCount:       agg.ValidOrderCount,
			ReferralCount:         agg.ReferralCount,
			ConversionRate:        calcAffiliateConversion(agg.ValidOrderCount, agg.ClickCount),
			PendingCommission:     money.FromDecimal(agg.PendingCommission.Round(2)),
			AvailableCommission:   money.FromDecimal(agg.AvailableCommission.Round(2)),
			WithdrawingCommission: money.FromDecimal(agg.WithdrawingCommission.Round(2)),
			WithdrawnCommission:   money.FromDecimal(agg.WithdrawnCommission.Round(2)),
			UsedCommissionQuota:   money.FromDecimal(agg.UsedCommissionQuota.Round(2)),
		}
		result = append(result, AdminUserItem{
			Profile: row,
			Stats:   stats,
		})
	}
	return result, total, nil
}

// ListAdminCommissions 后台查询佣金记录
func (s *Service) ListAdminCommissions(filter AdminCommissionListFilter) ([]affiliatedomain.Commission, int64, error) {
	if s.repo == nil {
		return []affiliatedomain.Commission{}, 0, nil
	}
	return s.repo.ListCommissions(affiliatecontract.CommissionListFilter{
		Page:               filter.Page,
		PageSize:           filter.PageSize,
		AffiliateProfileID: filter.AffiliateProfileID,
		OrderNo:            strings.TrimSpace(filter.OrderNo),
		Status:             strings.TrimSpace(filter.Status),
		Keyword:            strings.TrimSpace(filter.Keyword),
	})
}

// ListAdminWithdraws 后台查询提现申请
func (s *Service) ListAdminWithdraws(filter AdminWithdrawListFilter) ([]affiliatedomain.WithdrawRequest, int64, error) {
	if s.repo == nil {
		return []affiliatedomain.WithdrawRequest{}, 0, nil
	}
	rows, total, err := s.repo.ListWithdraws(affiliatecontract.WithdrawListFilter{
		Page:               filter.Page,
		PageSize:           filter.PageSize,
		AffiliateProfileID: filter.AffiliateProfileID,
		Status:             strings.TrimSpace(filter.Status),
		Keyword:            strings.TrimSpace(filter.Keyword),
	})
	if err != nil || len(rows) == 0 {
		return rows, total, err
	}
	withdrawIDs := make([]uint, 0, len(rows))
	for _, row := range rows {
		if row.ID > 0 {
			withdrawIDs = append(withdrawIDs, row.ID)
		}
	}
	warnings, err := s.repo.SumDeferredRefundDeductByWithdrawIDs(withdrawIDs)
	if err != nil {
		return nil, 0, err
	}
	for i := range rows {
		warnAmount := warnings[rows[i].ID].Round(2)
		rows[i].RefundDeductWarningAmount = money.FromDecimal(warnAmount)
		rows[i].HasRefundWarning = warnAmount.GreaterThan(decimal.Zero)
	}
	return rows, total, nil
}

func (s *Service) buildProfileStats(profileID uint) (Stats, error) {
	stats := Stats{
		PendingCommission:     money.FromDecimal(decimal.Zero),
		AvailableCommission:   money.FromDecimal(decimal.Zero),
		WithdrawingCommission: money.FromDecimal(decimal.Zero),
		WithdrawnCommission:   money.FromDecimal(decimal.Zero),
		UsedCommissionQuota:   money.FromDecimal(decimal.Zero),
	}
	if profileID == 0 || s.repo == nil {
		return stats, nil
	}
	batch, err := s.repo.GetProfileStatsBatch([]uint{profileID})
	if err != nil {
		return stats, err
	}
	agg := batch[profileID]
	stats.ClickCount = agg.ClickCount
	stats.ValidOrderCount = agg.ValidOrderCount
	stats.ReferralCount = agg.ReferralCount
	stats.ConversionRate = calcAffiliateConversion(agg.ValidOrderCount, agg.ClickCount)
	stats.PendingCommission = money.FromDecimal(agg.PendingCommission.Round(2))
	stats.AvailableCommission = money.FromDecimal(agg.AvailableCommission.Round(2))
	stats.WithdrawingCommission = money.FromDecimal(agg.WithdrawingCommission.Round(2))
	stats.WithdrawnCommission = money.FromDecimal(agg.WithdrawnCommission.Round(2))
	stats.UsedCommissionQuota = money.FromDecimal(agg.UsedCommissionQuota.Round(2))
	return stats, nil
}

func calcAffiliateConversion(validOrders, clicks int64) float64 {
	if clicks <= 0 || validOrders <= 0 {
		return 0
	}
	value := (float64(validOrders) / float64(clicks)) * 100
	return math.Round(value*100) / 100
}

func normalizeReferralStatusFilter(raw string) (string, error) {
	status := strings.ToLower(strings.TrimSpace(raw))
	switch status {
	case "", "all", "converted", "unconverted":
		return status, nil
	default:
		return "", ErrReferralStatusInvalid
	}
}

// ListUserReferrals lists masked referred customers belonging strictly to the caller's affiliate profile.
func (s *Service) ListUserReferrals(userID uint, page, pageSize int, status string) ([]UserReferralItem, int64, error) {
	normalizedStatus, err := normalizeReferralStatusFilter(status)
	if err != nil {
		return nil, 0, err
	}
	if userID == 0 || s.repo == nil {
		return []UserReferralItem{}, 0, nil
	}
	profile, err := s.repo.GetProfileByUserID(userID)
	if err != nil {
		return nil, 0, err
	}
	if profile == nil {
		return []UserReferralItem{}, 0, nil
	}
	rows, total, err := s.repo.ListReferralsByProfile(affiliatecontract.ReferralListFilter{
		Page:               page,
		PageSize:           pageSize,
		AffiliateProfileID: profile.ID,
		Status:             normalizedStatus,
	})
	if err != nil {
		return nil, 0, err
	}
	items := make([]UserReferralItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, UserReferralItem{
			ID:              row.Referral.ID,
			UserLabel:       MaskUserLabel(row.UserEmail, row.UserDisplayName),
			Source:          row.Referral.Source,
			Converted:       row.ValidOrderCount > 0,
			ValidOrderCount: row.ValidOrderCount,
			TotalCommission: money.FromDecimal(row.TotalCommission.Round(2)),
			RegisteredAt:    row.Referral.CreatedAt,
		})
	}
	return items, total, nil
}

// ListAdminProfileReferrals lists full referred-customer rows for an affiliate profile in admin view.
func (s *Service) ListAdminProfileReferrals(profileID uint, page, pageSize int, status string) ([]AdminReferralItem, int64, error) {
	normalizedStatus, err := normalizeReferralStatusFilter(status)
	if err != nil {
		return nil, 0, err
	}
	if profileID == 0 || s.repo == nil {
		return nil, 0, ErrNotFound
	}
	profile, err := s.repo.GetProfileByID(profileID)
	if err != nil {
		return nil, 0, err
	}
	if profile == nil {
		return nil, 0, ErrNotFound
	}
	rows, total, err := s.repo.ListReferralsByProfile(affiliatecontract.ReferralListFilter{
		Page:               page,
		PageSize:           pageSize,
		AffiliateProfileID: profile.ID,
		Status:             normalizedStatus,
	})
	if err != nil {
		return nil, 0, err
	}
	items := make([]AdminReferralItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, AdminReferralItem{
			ID:              row.Referral.ID,
			ReferredUserID:  row.Referral.ReferredUserID,
			UserEmail:       row.UserEmail,
			UserDisplayName: row.UserDisplayName,
			AffiliateCode:   row.Referral.AffiliateCode,
			Source:          row.Referral.Source,
			Converted:       row.ValidOrderCount > 0,
			ValidOrderCount: row.ValidOrderCount,
			TotalCommission: money.FromDecimal(row.TotalCommission.Round(2)),
			CreatedAt:       row.Referral.CreatedAt,
		})
	}
	return items, total, nil
}

// MaskUserLabel returns a privacy-safe customer label without leaking plaintext emails or user IDs.
func MaskUserLabel(email, displayName string) string {
	trimmedEmail := strings.TrimSpace(email)
	if trimmedEmail != "" && !strings.HasSuffix(strings.ToLower(trimmedEmail), "@login.local") {
		if at := strings.Index(trimmedEmail, "@"); at > 0 && at < len(trimmedEmail)-1 {
			local := []rune(trimmedEmail[:at])
			domain := trimmedEmail[at:]
			if len(local) <= 1 {
				return string(local) + "***" + domain
			}
			if len(local) == 2 {
				return string(local[:1]) + "***" + domain
			}
			return string(local[:2]) + "***" + domain
		}
	}
	name := []rune(strings.TrimSpace(displayName))
	if len(name) == 0 {
		return "***"
	}
	if len(name) <= 2 {
		return string(name[:1]) + "***"
	}
	return string(name[:1]) + "***" + string(name[len(name)-1:])
}
