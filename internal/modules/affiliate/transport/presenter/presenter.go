package presenter

import (
	"strings"
	"time"

	affiliatedomain "github.com/dujiao-next/internal/modules/affiliate/domain"

	"github.com/dujiao-next/internal/shared/money"
)

// MaskOrderNo masks the middle portion of an order number so promoters can reconcile without seeing plaintext order numbers.
func MaskOrderNo(orderNo string) string {
	trimmed := strings.TrimSpace(orderNo)
	if trimmed == "" {
		return ""
	}
	runes := []rune(trimmed)
	n := len(runes)
	if n <= 4 {
		return "****"
	}
	if n <= 8 {
		return string(runes[:2]) + "****" + string(runes[n-2:])
	}
	return string(runes[:4]) + "****" + string(runes[n-4:])
}

// Profile 推广用户资料响应
type Profile struct {
	ID            uint      `json:"id"`
	AffiliateCode string    `json:"code"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
}

// NewProfile 从 affiliatedomain.Profile 构造响应
func NewProfile(p *affiliatedomain.Profile) Profile {
	return Profile{
		ID:            p.ID,
		AffiliateCode: p.AffiliateCode,
		Status:        p.Status,
		CreatedAt:     p.CreatedAt,
	}
	// 排除：UserID、User、UpdatedAt
}

// Commission 佣金记录响应
type Commission struct {
	ID               uint         `json:"id"`
	OrderNoMasked    string       `json:"order_no_masked,omitempty"`
	CommissionType   string       `json:"commission_type"`
	BaseAmount       money.Amount `json:"base_amount"`
	RatePercent      money.Amount `json:"rate_percent"`
	RateSource       string       `json:"rate_source,omitempty"`
	CommissionAmount money.Amount `json:"commission_amount"`
	Status           string       `json:"status"`
	ConfirmAt        *time.Time   `json:"confirm_at,omitempty"`
	AvailableAt      *time.Time   `json:"available_at,omitempty"`
	InvalidReason    string       `json:"invalid_reason,omitempty"`
	CreatedAt        time.Time    `json:"created_at"`
}

// NewCommission 从 affiliatedomain.Commission 构造响应
func NewCommission(c *affiliatedomain.Commission) Commission {
	return Commission{
		ID:               c.ID,
		OrderNoMasked:    MaskOrderNo(c.Order.OrderNo),
		CommissionType:   c.CommissionType,
		BaseAmount:       c.BaseAmount,
		RatePercent:      c.RatePercent,
		RateSource:       c.RateSource,
		CommissionAmount: c.CommissionAmount,
		Status:           c.Status,
		ConfirmAt:        c.ConfirmAt,
		AvailableAt:      c.AvailableAt,
		InvalidReason:    c.InvalidReason,
		CreatedAt:        c.CreatedAt,
	}
}

// NewCommissionList 批量转换佣金列表
func NewCommissionList(commissions []affiliatedomain.Commission) []Commission {
	result := make([]Commission, 0, len(commissions))
	for i := range commissions {
		result = append(result, NewCommission(&commissions[i]))
	}
	return result
}

// Withdraw 提现记录响应
type Withdraw struct {
	ID           uint         `json:"id"`
	Amount       money.Amount `json:"amount"`
	Channel      string       `json:"channel"`
	Account      string       `json:"account"`
	Status       string       `json:"status"`
	RejectReason string       `json:"reject_reason,omitempty"`
	CreatedAt    time.Time    `json:"created_at"`
}

// NewWithdraw 从 affiliatedomain.WithdrawRequest 构造响应
func NewWithdraw(w *affiliatedomain.WithdrawRequest) Withdraw {
	return Withdraw{
		ID:           w.ID,
		Amount:       w.Amount,
		Channel:      w.Channel,
		Account:      w.Account,
		Status:       w.Status,
		RejectReason: w.RejectReason,
		CreatedAt:    w.CreatedAt,
	}
	// 排除：AffiliateProfileID、ProcessedBy、ProcessedAt、UpdatedAt、关联
}

// NewWithdrawList 批量转换提现列表
func NewWithdrawList(withdraws []affiliatedomain.WithdrawRequest) []Withdraw {
	result := make([]Withdraw, 0, len(withdraws))
	for i := range withdraws {
		result = append(result, NewWithdraw(&withdraws[i]))
	}
	return result
}
