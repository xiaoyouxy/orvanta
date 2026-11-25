package application

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/dujiao-next/internal/constants"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	procurementdomain "github.com/dujiao-next/internal/modules/procurement/domain"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
)

const staticIPFulfillmentSchema = "static_ip_v1"

// OnProcurementFulfilled 在采购单首购交付完成后幂等落库静态 IP 资产实例。
func (s *Service) OnProcurementFulfilled(procOrder *procurementdomain.Order, fulfillment *procurementcontract.Fulfillment) error {
	if procOrder == nil || fulfillment == nil || len(fulfillment.DeliveryData) == 0 {
		return nil
	}
	schema, _ := fulfillment.DeliveryData["schema"].(string)
	if strings.TrimSpace(schema) != staticIPFulfillmentSchema {
		return nil
	}

	actionType := strings.TrimSpace(procOrder.ActionType)
	if actionType != "" && actionType != constants.ProcurementActionPurchase {
		return nil
	}

	items, err := parseDeliveryStaticIPItems(fulfillment.DeliveryData["items"])
	if err != nil {
		return fmt.Errorf("parse static ip fulfillment items: %w", err)
	}
	if len(items) == 0 {
		return nil
	}

	orderMeta, err := s.orderReader.GetOrderMeta(procOrder.LocalOrderID)
	if err != nil {
		return fmt.Errorf("load local order %d: %w", procOrder.LocalOrderID, err)
	}
	if orderMeta == nil {
		return fmt.Errorf("%w: order %d", staticipcontract.ErrNotFound, procOrder.LocalOrderID)
	}
	if orderMeta.UserID == 0 {
		return fmt.Errorf("%w: order %s", staticipcontract.ErrMemberOrderRequired, orderMeta.OrderNo)
	}

	providerProtocol := ""
	if procOrder.Connection != nil {
		providerProtocol = strings.TrimSpace(procOrder.Connection.Protocol)
	}
	if providerProtocol == "" {
		connSummary, err := s.bindings.GetConnectionSummary(procOrder.ConnectionID)
		if err != nil {
			return fmt.Errorf("load connection %d: %w", procOrder.ConnectionID, err)
		}
		if connSummary != nil {
			providerProtocol = strings.TrimSpace(connSummary.Protocol)
		}
	}

	var fallbackSpec domain.Spec
	var specKey string
	if orderMeta.LocalSKUID > 0 {
		if mappingMeta, mapErr := s.bindings.GetSKUMappingMeta(orderMeta.LocalSKUID); mapErr == nil && mappingMeta != nil {
			fallbackSpec = domain.ParseSpecFromJSONMap(mappingMeta.UpstreamSpec)
			specKey = strings.TrimSpace(mappingMeta.UpstreamProductKey)
		}
	}
	if len(procOrder.UpstreamSpec) > 0 {
		procSpec := domain.ParseSpecFromJSONMap(procOrder.UpstreamSpec)
		fallbackSpec = mergeSpecFallback(fallbackSpec, procSpec)
	}
	if specKey == "" && (fallbackSpec.AreaCode != "" || fallbackSpec.CountryCode != "" || fallbackSpec.CityCode != "") {
		specKey = domain.BuildSpecKey(fallbackSpec)
	}

	now := time.Now()
	instances := make([]*domain.Instance, 0, len(items))
	for _, item := range items {
		extID := strings.TrimSpace(item.ExternalInstanceID)
		if extID == "" {
			return fmt.Errorf("%w: fulfillment item missing external_instance_id", staticipcontract.ErrInvalidInput)
		}
		status := strings.TrimSpace(item.Status)
		if status == "" {
			status = constants.StaticIPStatusActive
		}
		nativeType := item.NativeType
		if nativeType == 0 {
			nativeType = fallbackSpec.NativeType
		}
		mbps := item.Mbps
		if mbps == 0 {
			mbps = fallbackSpec.Mbps
		}
		isSpecialOffer := item.IsSpecialOffer || fallbackSpec.IsSpecialOffer

		inst := &domain.Instance{
			UserID:             orderMeta.UserID,
			OrderID:            orderMeta.OrderID,
			OrderNo:            orderMeta.OrderNo,
			ProcurementOrderID: procOrder.ID,
			ConnectionID:       procOrder.ConnectionID,
			ProviderProtocol:   providerProtocol,
			LocalProductID:     orderMeta.LocalProductID,
			LocalSKUID:         orderMeta.LocalSKUID,
			SpecKey:            specKey,
			ExternalInstanceID: extID,
			ProxyType:          firstNonEmpty(item.ProxyType, fallbackSpec.ProxyType),
			AreaCode:           firstNonEmpty(item.AreaCode, fallbackSpec.AreaCode),
			AreaName:           firstNonEmpty(item.AreaName, fallbackSpec.AreaName),
			CountryCode:        firstNonEmpty(item.CountryCode, fallbackSpec.CountryCode),
			CountryName:        firstNonEmpty(item.CountryName, fallbackSpec.CountryName),
			CityCode:           firstNonEmpty(item.CityCode, fallbackSpec.CityCode),
			CityName:           firstNonEmpty(item.CityName, fallbackSpec.CityName),
			Host:               strings.TrimSpace(item.Host),
			ExitIP:             strings.TrimSpace(item.ExitIP),
			Port:               strings.TrimSpace(item.Port),
			Username:           strings.TrimSpace(item.Username),
			Password:           strings.TrimSpace(item.Password),
			Protocol:           firstNonEmpty(item.Protocol, fallbackSpec.Protocol),
			Status:             status,
			NativeType:         nativeType,
			Mbps:               mbps,
			IsSpecialOffer:     isSpecialOffer,
			ActivatedAt:        item.ActivatedAt.Time,
			ExpireAt:           item.ExpireAt.Time,
			LastSyncedAt:       &now,
			ProviderMeta:       item.ProviderMeta,
		}
		if inst.SpecKey == "" {
			inst.SpecKey = domain.BuildSpecKey(domain.Spec{
				ProxyType:   inst.ProxyType,
				AreaCode:    inst.AreaCode,
				CountryCode: inst.CountryCode,
				CityCode:    inst.CityCode,
				NativeType:  inst.NativeType,
				Mbps:        inst.Mbps,
			})
		}
		instances = append(instances, inst)
	}

	return s.instances.UpsertBatch(instances)
}

type deliveryStaticIPItem struct {
	ExternalInstanceID string       `json:"external_instance_id"`
	ProxyType          string       `json:"proxy_type"`
	AreaCode           string       `json:"area_code"`
	AreaName           string       `json:"area_name"`
	CountryCode        string       `json:"country_code"`
	CountryName        string       `json:"country_name"`
	CityCode           string       `json:"city_code"`
	CityName           string       `json:"city_name"`
	Host               string       `json:"host"`
	ExitIP             string       `json:"exit_ip"`
	Port               string       `json:"port"`
	Username           string       `json:"username"`
	Password           string       `json:"password"`
	Protocol           string       `json:"protocol"`
	Status             string       `json:"status"`
	NativeType         int          `json:"native_type"`
	Mbps               int          `json:"mbps"`
	IsSpecialOffer     bool         `json:"is_special_offer"`
	ActivatedAt        flexibleTime `json:"activated_at"`
	ExpireAt           flexibleTime `json:"expire_at"`
	ProviderMeta       jsonmap.JSON `json:"provider_meta"`
}

type flexibleTime struct {
	Time *time.Time
}

func (f *flexibleTime) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" || trimmed == `""` {
		f.Time = nil
		return nil
	}
	if len(trimmed) >= 2 && trimmed[0] == '"' && trimmed[len(trimmed)-1] == '"' {
		var raw string
		if err := json.Unmarshal(data, &raw); err != nil {
			return err
		}
		raw = strings.TrimSpace(raw)
		if raw == "" {
			f.Time = nil
			return nil
		}
		for _, layout := range []string{
			time.RFC3339Nano,
			time.RFC3339,
			"2006-01-02 15:04:05",
			"2006-01-02T15:04:05",
			"2006-01-02",
		} {
			if parsed, err := time.Parse(layout, raw); err == nil {
				utc := parsed.UTC()
				f.Time = &utc
				return nil
			}
		}
		if unix, err := strconv.ParseInt(raw, 10, 64); err == nil && unix > 0 {
			if unix > 1e12 {
				t := time.UnixMilli(unix).UTC()
				f.Time = &t
			} else {
				t := time.Unix(unix, 0).UTC()
				f.Time = &t
			}
			return nil
		}
		return fmt.Errorf("unsupported time format %q", raw)
	}
	var unix int64
	if err := json.Unmarshal(data, &unix); err == nil && unix > 0 {
		if unix > 1e12 {
			t := time.UnixMilli(unix).UTC()
			f.Time = &t
		} else {
			t := time.Unix(unix, 0).UTC()
			f.Time = &t
		}
		return nil
	}
	return nil
}

func parseDeliveryStaticIPItems(raw any) ([]deliveryStaticIPItem, error) {
	if raw == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var items []deliveryStaticIPItem
	if err := json.Unmarshal(encoded, &items); err != nil {
		return nil, err
	}
	return items, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func mergeSpecFallback(primary, secondary domain.Spec) domain.Spec {
	primary.ProxyType = firstNonEmpty(primary.ProxyType, secondary.ProxyType)
	primary.AreaCode = firstNonEmpty(primary.AreaCode, secondary.AreaCode)
	primary.AreaName = firstNonEmpty(primary.AreaName, secondary.AreaName)
	primary.CountryCode = firstNonEmpty(primary.CountryCode, secondary.CountryCode)
	primary.CountryName = firstNonEmpty(primary.CountryName, secondary.CountryName)
	primary.CityCode = firstNonEmpty(primary.CityCode, secondary.CityCode)
	primary.CityName = firstNonEmpty(primary.CityName, secondary.CityName)
	primary.SetmealID = firstNonEmpty(primary.SetmealID, secondary.SetmealID)
	primary.Protocol = firstNonEmpty(primary.Protocol, secondary.Protocol)
	if primary.NativeType == 0 {
		primary.NativeType = secondary.NativeType
	}
	if primary.Mbps == 0 {
		primary.Mbps = secondary.Mbps
	}
	if !primary.IsSpecialOffer {
		primary.IsSpecialOffer = secondary.IsSpecialOffer
	}
	return primary
}
