package settingsintegration

import (
	"errors"
	"testing"

	"github.com/dujiao-next/internal/constants"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

func TestStaticIPManualSettingCodecAndValidation(t *testing.T) {
	def := DefaultStaticIPManualSetting()
	if def.RenewCutoffHours != 12 {
		t.Fatalf("default renew_cutoff_hours want 12 got %d", def.RenewCutoffHours)
	}

	if err := ValidateStaticIPManualSetting(StaticIPManualSetting{RenewCutoffHours: 0}); err != nil {
		t.Fatalf("0 hours must be valid: %v", err)
	}
	if err := ValidateStaticIPManualSetting(StaticIPManualSetting{RenewCutoffHours: 720}); err != nil {
		t.Fatalf("720 hours must be valid: %v", err)
	}
	if err := ValidateStaticIPManualSetting(StaticIPManualSetting{RenewCutoffHours: -1}); !errors.Is(err, ErrStaticIPManualConfigInvalid) {
		t.Fatalf("negative hours must fail validation, got %v", err)
	}
	if err := ValidateStaticIPManualSetting(StaticIPManualSetting{RenewCutoffHours: 721}); !errors.Is(err, ErrStaticIPManualConfigInvalid) {
		t.Fatalf("hours > 720 must fail validation, got %v", err)
	}

	decodedMissing := DecodeStaticIPManualSetting(jsonmap.JSON{}, def)
	if decodedMissing.RenewCutoffHours != 12 {
		t.Fatalf("missing field should fall back to 12, got %d", decodedMissing.RenewCutoffHours)
	}

	decodedZero := DecodeStaticIPManualSetting(jsonmap.JSON{constants.SettingFieldStaticIPRenewCutoffHours: 0}, def)
	if decodedZero.RenewCutoffHours != 0 {
		t.Fatalf("explicit 0 should stay 0, got %d", decodedZero.RenewCutoffHours)
	}

	normalizedNeg := NormalizeStaticIPManualSettingJSON(jsonmap.JSON{constants.SettingFieldStaticIPRenewCutoffHours: -5})
	if normalizedNeg[constants.SettingFieldStaticIPRenewCutoffHours] != 0 {
		t.Fatalf("negative value should clamp to 0, got %#v", normalizedNeg)
	}

	normalizedHigh := NormalizeStaticIPManualSettingJSON(jsonmap.JSON{constants.SettingFieldStaticIPRenewCutoffHours: "999"})
	if normalizedHigh[constants.SettingFieldStaticIPRenewCutoffHours] != 720 {
		t.Fatalf("value > 720 should clamp to 720, got %#v", normalizedHigh)
	}
}
