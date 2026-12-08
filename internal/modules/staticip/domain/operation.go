package domain

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"time"

	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/jsonslice"
	"github.com/dujiao-next/internal/shared/money"
)

// UintSlice 兼容 SQLite 与 PostgreSQL JSON 列的 uint 切片类型。
type UintSlice []uint

// Value 实现 driver.Valuer。
func (s UintSlice) Value() (driver.Value, error) {
	if s == nil {
		return "[]", nil
	}
	encoded, err := json.Marshal([]uint(s))
	if err != nil {
		return nil, err
	}
	return string(encoded), nil
}

// Scan 实现 sql.Scanner，同时兼容驱动返回 []byte 与 string。
func (s *UintSlice) Scan(value interface{}) error {
	if value == nil {
		*s = UintSlice{}
		return nil
	}
	var raw []byte
	switch typed := value.(type) {
	case []byte:
		raw = typed
	case string:
		raw = []byte(typed)
	default:
		return fmt.Errorf("staticip UintSlice: unsupported scan source %T", value)
	}
	if len(raw) == 0 {
		*s = UintSlice{}
		return nil
	}
	var parsed []uint
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return err
	}
	if parsed == nil {
		parsed = []uint{}
	}
	*s = UintSlice(parsed)
	return nil
}

// Operation 记录静态 IP 续费等关联操作的完整路由、定价与履约回执。
type Operation struct {
	ID                  uint              `gorm:"primarykey" json:"id"`
	SourceType          string            `gorm:"type:varchar(32);index;not null;default:'upstream'" json:"source_type"`
	UserID              uint              `gorm:"index;not null" json:"user_id"`
	LocalOrderID        uint              `gorm:"uniqueIndex;not null" json:"local_order_id"`
	LocalOrderNo        string            `gorm:"type:varchar(64);index;not null" json:"local_order_no"`
	ProcurementOrderID  uint              `gorm:"index;not null;default:0" json:"procurement_order_id"`
	ConnectionID        uint              `gorm:"index;not null" json:"connection_id"`
	ActionType          string            `gorm:"type:varchar(32);index;not null" json:"action_type"`
	RenewPlanID         uint              `gorm:"index;not null;default:0" json:"renew_plan_id"`
	ProviderPlanID      string            `gorm:"type:varchar(64);not null;default:''" json:"provider_plan_id"`
	DurationDays        int               `gorm:"not null;default:0" json:"duration_days"`
	TargetInstanceIDs   UintSlice         `gorm:"type:json" json:"target_instance_ids"`
	ExternalInstanceIDs jsonslice.Strings `gorm:"type:json" json:"external_instance_ids"`
	Quantity            int               `gorm:"not null;default:1" json:"quantity"`
	UnitPrice           money.Amount      `gorm:"type:decimal(20,2);not null;default:0" json:"unit_price"`
	TotalAmount         money.Amount      `gorm:"type:decimal(20,2);not null;default:0" json:"total_amount"`
	Currency            string            `gorm:"type:varchar(16);not null;default:''" json:"currency"`
	Status              string            `gorm:"type:varchar(32);index;not null;default:'pending'" json:"status"`
	OutOfWindow         bool              `gorm:"index;not null;default:false" json:"out_of_window"`
	FailureReason       string            `gorm:"type:varchar(255);not null;default:''" json:"failure_reason"`
	ResultMeta          jsonmap.JSON      `gorm:"type:json" json:"result_meta,omitempty"`
	CompletedAt         *time.Time        `json:"completed_at,omitempty"`
	CreatedAt           time.Time         `gorm:"index" json:"created_at"`
	UpdatedAt           time.Time         `gorm:"index" json:"updated_at"`
	DeletedAt           *time.Time        `gorm:"index" json:"-"`
}

func (Operation) TableName() string { return "static_ip_operations" }

// RenewOrderView 是创建静态 IP 续费订单接口的响应视图。
type RenewOrderView struct {
	OrderID        uint         `json:"order_id"`
	OrderNo        string       `json:"order_no"`
	OperationID    uint         `json:"operation_id"`
	ConnectionID   uint         `json:"connection_id"`
	RenewPlanID    uint         `json:"renew_plan_id"`
	ProviderPlanID string       `json:"provider_plan_id"`
	DurationDays   int          `json:"duration_days"`
	InstanceIDs    []uint       `json:"instance_ids"`
	Quantity       int          `json:"quantity"`
	UnitPrice      money.Amount `json:"unit_price"`
	TotalAmount    money.Amount `json:"total_amount"`
	Currency       string       `json:"currency"`
	Status         string       `json:"status"`
	ExpiresAt      *time.Time   `json:"expires_at,omitempty"`
}

// ExpiryScanResult 描述单次静态 IP 到期扫描的执行统计。
type ExpiryScanResult struct {
	ScannedCount            int  `json:"scanned_count"`
	MarkedExpiredCount      int  `json:"marked_expired_count"`
	MarkedExpiringSoonCount int  `json:"marked_expiring_soon_count"`
	RemindersSentCount      int  `json:"reminders_sent_count"`
	SkippedByLock           bool `json:"skipped_by_lock"`
}

// ManualRenewPlanOption 描述自有静态 IP 单条实例覆写的续费周期方案。
type ManualRenewPlanOption struct {
	ID           uint         `json:"id"`
	Name         string       `json:"name"`
	DurationDays int          `json:"duration_days"`
	PriceAmount  money.Amount `json:"price_amount"`
	Currency     string       `json:"currency"`
	IsActive     bool         `json:"is_active"`
	SortOrder    int          `json:"sort_order"`
}

// ManualRenewPlanOptionList 兼容 JSON 列的自有静态 IP 单条覆写周期方案切片。
type ManualRenewPlanOptionList []ManualRenewPlanOption

// Value 实现 driver.Valuer。
func (s ManualRenewPlanOptionList) Value() (driver.Value, error) {
	if s == nil {
		return "[]", nil
	}
	encoded, err := json.Marshal([]ManualRenewPlanOption(s))
	if err != nil {
		return nil, err
	}
	return string(encoded), nil
}

// Scan 实现 sql.Scanner，同时兼容驱动返回 []byte 与 string。
func (s *ManualRenewPlanOptionList) Scan(value interface{}) error {
	if value == nil {
		*s = ManualRenewPlanOptionList{}
		return nil
	}
	var raw []byte
	switch typed := value.(type) {
	case []byte:
		raw = typed
	case string:
		raw = []byte(typed)
	default:
		return fmt.Errorf("staticip ManualRenewPlanOptionList: unsupported scan source %T", value)
	}
	if len(raw) == 0 {
		*s = ManualRenewPlanOptionList{}
		return nil
	}
	var parsed []ManualRenewPlanOption
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return err
	}
	if parsed == nil {
		parsed = []ManualRenewPlanOption{}
	}
	*s = ManualRenewPlanOptionList(parsed)
	return nil
}

// ManualRenewTemplate 表示商户维护的自有静态 IP 续费定价模板。
type ManualRenewTemplate struct {
	ID        uint                      `gorm:"primarykey" json:"id"`
	Name      string                    `gorm:"type:varchar(120);not null" json:"name"`
	Currency  string                    `gorm:"type:varchar(16);not null;default:'CNY'" json:"currency"`
	IsActive  bool                      `gorm:"not null;default:false" json:"is_active"`
	SortOrder int                       `gorm:"not null;default:0" json:"sort_order"`
	Remark    string                    `gorm:"type:varchar(255);not null;default:''" json:"remark"`
	Plans     []ManualRenewTemplatePlan `gorm:"foreignKey:TemplateID;references:ID" json:"plans,omitempty"`
	CreatedAt time.Time                 `gorm:"index" json:"created_at"`
	UpdatedAt time.Time                 `gorm:"index" json:"updated_at"`
	DeletedAt *time.Time                `gorm:"index" json:"-"`
}

func (ManualRenewTemplate) TableName() string { return "static_ip_manual_renew_templates" }

// ManualRenewTemplatePlan 表示自有静态 IP 续费模板下的单条周期方案。
type ManualRenewTemplatePlan struct {
	ID           uint         `gorm:"primarykey" json:"id"`
	TemplateID   uint         `gorm:"index;not null" json:"template_id"`
	Name         string       `gorm:"type:varchar(120);not null" json:"name"`
	DurationDays int          `gorm:"not null" json:"duration_days"`
	PriceAmount  money.Amount `gorm:"type:decimal(20,2);not null;default:0" json:"price_amount"`
	IsActive     bool         `gorm:"not null;default:false" json:"is_active"`
	SortOrder    int          `gorm:"not null;default:0" json:"sort_order"`
	CreatedAt    time.Time    `gorm:"index" json:"created_at"`
	UpdatedAt    time.Time    `gorm:"index" json:"updated_at"`
	DeletedAt    *time.Time   `gorm:"index" json:"-"`
}

func (ManualRenewTemplatePlan) TableName() string { return "static_ip_manual_renew_template_plans" }
