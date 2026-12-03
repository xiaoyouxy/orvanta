package application

import (
	"time"

	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"
	"github.com/dujiao-next/internal/shared/money"

	"github.com/shopspring/decimal"
)

// TrackClickInput 推广点击记录输入。
type TrackClickInput struct {
	AffiliateCode string
	VisitorKey    string
	LandingPath   string
	Referrer      string
	ClientIP      string
	UserAgent     string
}

// WithdrawApplyInput 提现申请输入。
type WithdrawApplyInput struct {
	Amount  decimal.Decimal
	Channel string
	Account string
}

// Dashboard 推广用户中心数据。
type Dashboard struct {
	Opened                   bool          `json:"opened"`
	AffiliateCode            string        `json:"affiliate_code"`
	Status                   string        `json:"status"` // 推广账号状态（active/disabled），停用后推广不再产生佣金
	PromotionPath            string        `json:"promotion_path"`
	ClickCount               int64         `json:"click_count"`
	ValidOrderCount          int64         `json:"valid_order_count"`
	ReferralCount            int64         `json:"referral_count"`
	ConversionRate           float64       `json:"conversion_rate"`
	PendingCommission        money.Amount  `json:"pending_commission"`
	AvailableCommission      money.Amount  `json:"available_commission"`
	WithdrawingCommission    money.Amount  `json:"withdrawing_commission"`
	WithdrawnCommission      money.Amount  `json:"withdrawn_commission"`
	CommissionRatePercent    *money.Amount `json:"commission_rate_percent"`
	CommissionCapAmount      *money.Amount `json:"commission_cap_amount"`
	OrderCommissionCapAmount *money.Amount `json:"order_commission_cap_amount"`
	UsedCommissionQuota      money.Amount  `json:"used_commission_quota"`
}

// ProfileConfigInput carries tri-state per-promoter rate/cap/note updates.
type ProfileConfigInput struct {
	SetCommissionRatePercent    bool
	CommissionRatePercent       *money.Amount
	SetCommissionCapAmount      bool
	CommissionCapAmount         *money.Amount
	SetOrderCommissionCapAmount bool
	OrderCommissionCapAmount    *money.Amount
	SetRateNote                 bool
	RateNote                    string
}

// SKURate 是单个规格对推广员生效的返利比例。
type SKURate struct {
	SKUID       uint         `json:"sku_id"`
	RatePercent money.Amount `json:"rate_percent"`
}

// ProductRates 是推广员查看某个商品时生效的返利比例（已按 SKU → 商品 → 全站解析）。
// 0 表示该商品/规格不参与返利。
type ProductRates struct {
	RatePercent money.Amount `json:"rate_percent"`
	SKUs        []SKURate    `json:"skus"`
}

// Stats 推广统计数据。
type Stats struct {
	ClickCount            int64
	ValidOrderCount       int64
	ReferralCount         int64
	ConversionRate        float64
	PendingCommission     money.Amount
	AvailableCommission   money.Amount
	WithdrawingCommission money.Amount
	WithdrawnCommission   money.Amount
	UsedCommissionQuota   money.Amount
}

// UserReferralItem is the masked referred-customer view returned to promoters and channels.
type UserReferralItem struct {
	ID              uint         `json:"id"`
	UserLabel       string       `json:"user_label"`
	Source          string       `json:"source"`
	Converted       bool         `json:"converted"`
	ValidOrderCount int64        `json:"valid_order_count"`
	TotalCommission money.Amount `json:"total_commission"`
	RegisteredAt    time.Time    `json:"registered_at"`
}

// AdminReferralItem is the full referred-customer view returned to admin roles.
type AdminReferralItem struct {
	ID              uint         `json:"id"`
	ReferredUserID  uint         `json:"referred_user_id"`
	UserEmail       string       `json:"user_email"`
	UserDisplayName string       `json:"user_display_name"`
	AffiliateCode   string       `json:"affiliate_code"`
	Source          string       `json:"source"`
	Converted       bool         `json:"converted"`
	ValidOrderCount int64        `json:"valid_order_count"`
	TotalCommission money.Amount `json:"total_commission"`
	CreatedAt       time.Time    `json:"created_at"`
}

// AdminUserReferrer describes a user's current affiliate referrer for support administration.
type AdminUserReferrer struct {
	UserID              uint      `json:"user_id"`
	AffiliateProfileID  uint      `json:"affiliate_profile_id"`
	AffiliateCode       string    `json:"affiliate_code"`
	ReferrerUserID      uint      `json:"referrer_user_id"`
	ReferrerEmail       string    `json:"referrer_email"`
	ReferrerDisplayName string    `json:"referrer_display_name"`
	ReferrerStatus      string    `json:"referrer_status"`
	Source              string    `json:"source"`
	CreatedAt           time.Time `json:"created_at"`
}

// AdminUserItem 后台推广用户列表项。
type AdminUserItem struct {
	Profile affiliatedomain.Profile `json:"profile"`
	Stats   Stats                   `json:"stats"`
}

// AdminProfileListFilter 后台推广用户列表过滤。
type AdminProfileListFilter struct {
	Page     int
	PageSize int
	UserID   uint
	Status   string
	Code     string
	Keyword  string
}

// AdminCommissionListFilter 后台佣金列表过滤。
type AdminCommissionListFilter struct {
	Page               int
	PageSize           int
	AffiliateProfileID uint
	OrderNo            string
	Status             string
	Keyword            string
}

// AdminWithdrawListFilter 后台提现列表过滤。
type AdminWithdrawListFilter struct {
	Page               int
	PageSize           int
	AffiliateProfileID uint
	Status             string
	Keyword            string
}
