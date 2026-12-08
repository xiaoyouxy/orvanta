package settingsintegration

import (
	"errors"

	"github.com/dujiao-next/internal/constants"
	settingsvalue "github.com/dujiao-next/internal/modules/settings/schema/value"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

const (
	staticIPManualRenewCutoffHoursDefault = 12
	staticIPManualRenewCutoffHoursMin     = 0
	staticIPManualRenewCutoffHoursMax     = 720
)

// ErrStaticIPManualConfigInvalid 表示自有静态 IP 托管配置超出合法范围。
var ErrStaticIPManualConfigInvalid = errors.New("static ip manual config invalid")

// StaticIPManualSetting 是自有静态 IP 托管与人工续费设置的 typed representation。
type StaticIPManualSetting struct {
	RenewCutoffHours int `json:"renew_cutoff_hours"`
}

// DefaultStaticIPManualSetting 返回自有静态 IP 托管默认配置（默认到期前 12 小时截止续费）。
func DefaultStaticIPManualSetting() StaticIPManualSetting {
	return StaticIPManualSetting{
		RenewCutoffHours: staticIPManualRenewCutoffHoursDefault,
	}
}

// NormalizeStaticIPManualSetting 将截止小时数夹紧到合法范围 [0, 720]。
func NormalizeStaticIPManualSetting(setting StaticIPManualSetting) StaticIPManualSetting {
	if setting.RenewCutoffHours < staticIPManualRenewCutoffHoursMin {
		setting.RenewCutoffHours = staticIPManualRenewCutoffHoursMin
	}
	if setting.RenewCutoffHours > staticIPManualRenewCutoffHoursMax {
		setting.RenewCutoffHours = staticIPManualRenewCutoffHoursMax
	}
	return setting
}

// ValidateStaticIPManualSetting 校验自有静态 IP 托管配置是否处于合法范围。
func ValidateStaticIPManualSetting(setting StaticIPManualSetting) error {
	if setting.RenewCutoffHours < staticIPManualRenewCutoffHoursMin || setting.RenewCutoffHours > staticIPManualRenewCutoffHoursMax {
		return ErrStaticIPManualConfigInvalid
	}
	return nil
}

// DecodeStaticIPManualSetting 从持久化 JSON 解码，并对缺失字段回退到 fallback。
func DecodeStaticIPManualSetting(raw jsonmap.JSON, fallback StaticIPManualSetting) StaticIPManualSetting {
	result := NormalizeStaticIPManualSetting(fallback)
	if parsed, err := settingsvalue.ParseInt(raw[constants.SettingFieldStaticIPRenewCutoffHours]); err == nil {
		result.RenewCutoffHours = parsed
	}
	return NormalizeStaticIPManualSetting(result)
}

// EncodeStaticIPManualSetting 将 typed setting 编码为稳定的持久化 JSON。
func EncodeStaticIPManualSetting(setting StaticIPManualSetting) jsonmap.JSON {
	normalized := NormalizeStaticIPManualSetting(setting)
	return jsonmap.JSON{
		constants.SettingFieldStaticIPRenewCutoffHours: normalized.RenewCutoffHours,
	}
}

// NormalizeStaticIPManualSettingJSON 是 Registry 使用的原始 JSON 写入策略。
func NormalizeStaticIPManualSettingJSON(raw jsonmap.JSON) jsonmap.JSON {
	return EncodeStaticIPManualSetting(DecodeStaticIPManualSetting(raw, DefaultStaticIPManualSetting()))
}
