package domain

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"

	"github.com/dujiao-next/internal/shared/money"
)

// CommissionSnapshotItem records an immutable per-order calculation breakdown.
type CommissionSnapshotItem struct {
	OrderID     uint         `json:"order_id"`
	OrderTotal  money.Amount `json:"order_total"`
	BaseAmount  money.Amount `json:"base_amount"`
	RatePercent money.Amount `json:"rate_percent"`
	Commission  money.Amount `json:"commission"`
}

// CommissionSnapshot stores the immutable calculation snapshot written once on creation.
type CommissionSnapshot struct {
	BaselineRootRefunded money.Amount             `json:"baseline_root_refunded"`
	InitialCommission    money.Amount             `json:"initial_commission"`
	UncappedTotal        money.Amount             `json:"uncapped_total"`
	Items                []CommissionSnapshotItem `json:"items"`
}

// Value implements driver.Valuer.
func (s CommissionSnapshot) Value() (driver.Value, error) {
	return json.Marshal(s)
}

// Scan implements sql.Scanner.
func (s *CommissionSnapshot) Scan(source interface{}) error {
	if source == nil {
		*s = CommissionSnapshot{}
		return nil
	}
	var raw []byte
	switch typed := source.(type) {
	case []byte:
		raw = typed
	case string:
		raw = []byte(typed)
	default:
		return fmt.Errorf("affiliate: unsupported commission snapshot scan type %T", source)
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		*s = CommissionSnapshot{}
		return nil
	}
	return json.Unmarshal(raw, s)
}

// Commission 推广返利佣金记录
type Commission struct {
	ID                   uint                `gorm:"primarykey" json:"id"`                                                                                          // 主键
	AffiliateProfileID   uint                `gorm:"not null;index;index:idx_affiliate_commission_unique,unique" json:"affiliate_profile_id"`                       // 推广用户ID
	OrderID              uint                `gorm:"not null;index;index:idx_affiliate_commission_unique,unique" json:"order_id"`                                   // 订单ID
	OrderItemID          *uint               `gorm:"index" json:"order_item_id,omitempty"`                                                                          // 订单项ID
	CommissionType       string              `gorm:"type:varchar(20);not null;default:'order';index:idx_affiliate_commission_unique,unique" json:"commission_type"` // 佣金类型
	BaseAmount           money.Amount        `gorm:"type:decimal(20,2);not null;default:0" json:"base_amount"`                                                      // 佣金基数金额
	RatePercent          money.Amount        `gorm:"type:decimal(10,2);not null;default:0" json:"rate_percent"`                                                     // 佣金比例（百分比）
	CommissionAmount     money.Amount        `gorm:"type:decimal(20,2);not null;default:0" json:"commission_amount"`                                                // 佣金金额
	DeferredRefundDeduct money.Amount        `gorm:"type:decimal(20,2);not null;default:0" json:"deferred_refund_deduct"`                                           // 提现冻结期间待核销退款扣减额
	RateSource           string              `gorm:"type:varchar(20);not null;default:''" json:"rate_source"`
	CommissionSnapshot   *CommissionSnapshot `gorm:"type:json" json:"-"`
	Status               string              `gorm:"type:varchar(32);not null;index" json:"status"` // 佣金状态
	ConfirmAt            *time.Time          `gorm:"index" json:"confirm_at,omitempty"`             // 待确认到期时间
	AvailableAt          *time.Time          `gorm:"index" json:"available_at,omitempty"`           // 转可提现时间
	WithdrawRequestID    *uint               `gorm:"index" json:"withdraw_request_id,omitempty"`    // 关联提现申请
	InvalidReason        string              `gorm:"type:varchar(255)" json:"invalid_reason"`       // 失效原因
	CreatedAt            time.Time           `gorm:"index" json:"created_at"`                       // 创建时间
	UpdatedAt            time.Time           `gorm:"index" json:"updated_at"`                       // 更新时间
	DeletedAt            *time.Time          `gorm:"index" json:"-"`                                // 软删除时间

	AffiliateProfile Profile          `gorm:"foreignKey:AffiliateProfileID" json:"affiliate_profile,omitempty"` // 推广用户
	Order            OrderReference   `gorm:"foreignKey:OrderID" json:"order,omitempty"`                        // 关联订单
	WithdrawRequest  *WithdrawRequest `gorm:"foreignKey:WithdrawRequestID" json:"withdraw_request,omitempty"`   // 提现申请
}

// TableName 指定表名
func (Commission) TableName() string {
	return "affiliate_commissions"
}
