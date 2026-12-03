package domain

import (
	"strings"
	"time"

	userdomain "github.com/dujiao-next/internal/modules/identity/user/domain"
	"github.com/dujiao-next/internal/shared/money"
)

// NormalizeCode 归一化外部输入的推广码，并限制为持久化字段允许的长度。
func NormalizeCode(raw string) string {
	code := strings.TrimSpace(raw)
	if code == "" {
		return ""
	}
	if len(code) > 32 {
		return code[:32]
	}
	return code
}

// Profile 推广返利用户档案
type Profile struct {
	ID                       uint          `gorm:"primarykey" json:"id"`                              // 主键
	UserID                   uint          `gorm:"not null;uniqueIndex" json:"user_id"`               // 用户ID
	AffiliateCode            string        `gorm:"type:varchar(32);not null;uniqueIndex" json:"code"` // 联盟短ID
	Status                   string        `gorm:"type:varchar(20);not null;index" json:"status"`     // 状态
	CommissionRatePercent    *money.Amount `gorm:"type:decimal(10,2)" json:"commission_rate_percent"`
	CommissionCapAmount      *money.Amount `gorm:"type:decimal(20,2)" json:"commission_cap_amount"`
	OrderCommissionCapAmount *money.Amount `gorm:"type:decimal(20,2)" json:"order_commission_cap_amount"`
	RateNote                 string        `gorm:"type:varchar(255);not null;default:''" json:"rate_note"`
	CreatedAt                time.Time     `gorm:"index" json:"created_at"` // 创建时间
	UpdatedAt                time.Time     `gorm:"index" json:"updated_at"` // 更新时间
	DeletedAt                *time.Time    `gorm:"index" json:"-"`          // 软删除时间

	User userdomain.User `gorm:"foreignKey:UserID" json:"user,omitempty"` // 用户信息
}

// TableName 指定表名
func (Profile) TableName() string {
	return "affiliate_profiles"
}

const (
	ReferralSourceRegister  = "register"
	ReferralSourceAdminBind = "admin_bind"
	ReferralSourceBackfill  = "backfill"
)

// Referral persists the permanent promoter-to-referred-user binding (hard-deleted on admin unbind).
type Referral struct {
	ID                 uint      `gorm:"primarykey" json:"id"`
	AffiliateProfileID uint      `gorm:"not null;index:idx_affiliate_referrals_profile_created,priority:1" json:"affiliate_profile_id"`
	ReferredUserID     uint      `gorm:"not null;uniqueIndex" json:"referred_user_id"`
	AffiliateCode      string    `gorm:"type:varchar(32);not null" json:"affiliate_code"`
	Source             string    `gorm:"type:varchar(24);not null" json:"source"`
	CreatedAt          time.Time `gorm:"not null;index:idx_affiliate_referrals_profile_created,priority:2" json:"created_at"`
}

// TableName 指定表名
func (Referral) TableName() string {
	return "affiliate_referrals"
}
