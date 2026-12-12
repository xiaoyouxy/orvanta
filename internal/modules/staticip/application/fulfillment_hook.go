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
	"github.com/dujiao-next/internal/upstream"
)

const staticIPFulfillmentSchema = "static_ip_v1"

// OnProcurementFulfilled 在采购单首购或续费交付完成后幂等更新静态 IP 资产实例与交付回执。
func (s *Service) OnProcurementFulfilled(procOrder *procurementdomain.Order, fulfillment *procurementcontract.Fulfillment) error {
	if procOrder == nil {
		return nil
	}

	actionType := strings.TrimSpace(procOrder.ActionType)
	if actionType == constants.ProcurementActionRenew {
		return s.onRenewProcurementFulfilled(procOrder, fulfillment)
	}
	if actionType == constants.ProcurementActionChangeBandwidth {
		return s.onChangeBandwidthProcurementFulfilled(procOrder, fulfillment)
	}

	if fulfillment == nil || len(fulfillment.DeliveryData) == 0 {
		return nil
	}
	schema, _ := fulfillment.DeliveryData["schema"].(string)
	if strings.TrimSpace(schema) != staticIPFulfillmentSchema {
		return nil
	}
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
	var productLineID uint
	if len(procOrder.UpstreamSpec) > 0 {
		procSpec := domain.ParseSpecFromJSONMap(procOrder.UpstreamSpec)
		fallbackSpec = mergeSpecFallback(fallbackSpec, procSpec)
		if specKey == "" {
			specKey = readSpecString(procOrder.UpstreamSpec, "renew_spec_key")
		}
		productLineID = readSpecUint(procOrder.UpstreamSpec, "product_line_id")
	}
	if specKey == "" && (fallbackSpec.AreaCode != "" || fallbackSpec.CountryCode != "" || fallbackSpec.CityCode != "") {
		specKey = domain.BuildSpecKey(fallbackSpec)
	}

	upstreamOrderNo := strings.TrimSpace(procOrder.UpstreamOrderNo)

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

		renewCutoffAt := computeRenewCutoffAt(item.ExpireAt.Time, providerProtocol)
		username := strings.TrimSpace(item.Username)
		password := strings.TrimSpace(item.Password)
		authMode := firstNonEmpty(
			item.AuthMode,
			readSpecString(item.ProviderMeta, "auth_mode"),
			readSpecString(procOrder.UpstreamSpec, "auth_mode"),
		)
		if authMode == "" && (username != "" || password != "") {
			authMode = "userpass"
		}
		providerMeta := mergeFulfilledProviderMeta(item, procOrder.UpstreamSpec, authMode)

		inst := &domain.Instance{
			UserID:             orderMeta.UserID,
			OrderID:            orderMeta.OrderID,
			OrderNo:            orderMeta.OrderNo,
			ProcurementOrderID: procOrder.ID,
			ConnectionID:       procOrder.ConnectionID,
			ProviderProtocol:   providerProtocol,
			LocalProductID:     orderMeta.LocalProductID,
			LocalSKUID:         orderMeta.LocalSKUID,
			ProductLineID:      productLineID,
			UpstreamOrderNo:    upstreamOrderNo,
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
			Username:           username,
			Password:           password,
			AuthMode:           authMode,
			Protocol:           firstNonEmpty(item.Protocol, fallbackSpec.Protocol),
			Status:             status,
			NativeType:         nativeType,
			Mbps:               mbps,
			IsSpecialOffer:     isSpecialOffer,
			ActivatedAt:        item.ActivatedAt.Time,
			ExpireAt:           item.ExpireAt.Time,
			RenewCutoffAt:      renewCutoffAt,
			LastSyncedAt:       &now,
			ProviderMeta:       providerMeta,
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

func (s *Service) onRenewProcurementFulfilled(procOrder *procurementdomain.Order, fulfillment *procurementcontract.Fulfillment) error {
	if s.operations == nil {
		return nil
	}
	op, err := s.operations.GetByOrderID(procOrder.LocalOrderID)
	if err != nil {
		return fmt.Errorf("load static ip renew operation for order %d: %w", procOrder.LocalOrderID, err)
	}
	if op == nil {
		return nil
	}

	upstreamItemsByExt := make(map[string]deliveryStaticIPItem)
	if fulfillment != nil && len(fulfillment.DeliveryData) > 0 {
		parsedItems, parseErr := parseDeliveryStaticIPItems(fulfillment.DeliveryData["items"])
		if parseErr != nil {
			return fmt.Errorf("parse static ip renew fulfillment items: %w", parseErr)
		}
		for _, item := range parsedItems {
			if extID := strings.TrimSpace(item.ExternalInstanceID); extID != "" {
				upstreamItemsByExt[extID] = item
			}
		}
	}

	instances, err := s.instances.ListByIDs([]uint(op.TargetInstanceIDs))
	if err != nil {
		return fmt.Errorf("load target instances for renew operation %d: %w", op.ID, err)
	}
	instByID := make(map[uint]domain.Instance, len(instances))
	for _, inst := range instances {
		instByID[inst.ID] = inst
	}

	completedAt := time.Now().UTC()
	if fulfillment != nil && fulfillment.DeliveredAt != nil && !fulfillment.DeliveredAt.IsZero() {
		completedAt = fulfillment.DeliveredAt.UTC()
	}

	updates := make([]staticipcontract.RenewInstanceUpdate, 0, len(op.TargetInstanceIDs))
	receiptItems := make([]jsonmap.JSON, 0, len(op.TargetInstanceIDs))
	structuredItems := make([]jsonmap.JSON, 0, len(op.TargetInstanceIDs))
	entries := make([]jsonmap.JSON, 0, len(op.TargetInstanceIDs))
	payloadLines := make([]string, 0, len(op.TargetInstanceIDs))

	for idx, instID := range op.TargetInstanceIDs {
		inst, ok := instByID[instID]
		if !ok {
			continue
		}
		remote, hasRemote := upstreamItemsByExt[strings.TrimSpace(inst.ExternalInstanceID)]
		newExpireAt := computeRenewedExpireAt(inst.ExpireAt, remote.ExpireAt.Time, op.DurationDays, completedAt)

		update := staticipcontract.RenewInstanceUpdate{
			InstanceID: inst.ID,
			ExpireAt:   newExpireAt,
		}
		host := inst.Host
		exitIP := inst.ExitIP
		port := inst.Port
		username := inst.Username
		password := inst.Password
		protocol := inst.Protocol
		mbps := inst.Mbps
		if hasRemote {
			if v := strings.TrimSpace(remote.Host); v != "" {
				update.Host = v
				host = v
			}
			if v := strings.TrimSpace(remote.ExitIP); v != "" {
				update.ExitIP = v
				exitIP = v
			}
			if v := strings.TrimSpace(remote.Port); v != "" {
				update.Port = v
				port = v
			}
			if v := strings.TrimSpace(remote.Protocol); v != "" {
				update.Protocol = v
				protocol = v
			}
			if remote.Mbps > 0 {
				update.Mbps = remote.Mbps
				mbps = remote.Mbps
			}
			if len(remote.ProviderMeta) > 0 {
				update.ProviderMeta = remote.ProviderMeta
			}
		}
		updates = append(updates, update)

		prevExpireStr := ""
		if inst.ExpireAt != nil {
			prevExpireStr = inst.ExpireAt.UTC().Format(time.RFC3339)
		}
		newExpireStr := newExpireAt.UTC().Format(time.RFC3339)

		receiptItems = append(receiptItems, jsonmap.JSON{
			"instance_id":          inst.ID,
			"external_instance_id": inst.ExternalInstanceID,
			"host":                 host,
			"exit_ip":              exitIP,
			"port":                 port,
			"previous_expire_at":   prevExpireStr,
			"new_expire_at":        newExpireStr,
			"status":               constants.StaticIPStatusActive,
		})

		structuredItems = append(structuredItems, jsonmap.JSON{
			"instance_id":          inst.ID,
			"external_instance_id": inst.ExternalInstanceID,
			"proxy_type":           inst.ProxyType,
			"area_code":            inst.AreaCode,
			"country_code":         inst.CountryCode,
			"country_name":         inst.CountryName,
			"city_code":            inst.CityCode,
			"city_name":            inst.CityName,
			"host":                 host,
			"exit_ip":              exitIP,
			"port":                 port,
			"username":             username,
			"password":             password,
			"protocol":             protocol,
			"status":               constants.StaticIPStatusActive,
			"mbps":                 mbps,
			"previous_expire_at":   prevExpireStr,
			"expire_at":            newExpireStr,
		})

		endpoint := firstNonEmpty(exitIP, host, inst.ExternalInstanceID)
		line := fmt.Sprintf("Renewed %s (+%dd) -> Exp: %s", endpoint, op.DurationDays, newExpireAt.UTC().Format("2006-01-02 15:04:05 UTC"))
		payloadLines = append(payloadLines, line)
		entries = append(entries, jsonmap.JSON{
			"key":   fmt.Sprintf("Renew #%d", idx+1),
			"value": line,
		})
	}

	receipt := jsonmap.JSON{
		"operation_id":         op.ID,
		"local_order_id":       op.LocalOrderID,
		"local_order_no":       op.LocalOrderNo,
		"procurement_order_id": procOrder.ID,
		"upstream_order_no":    strings.TrimSpace(procOrder.UpstreamOrderNo),
		"connection_id":        op.ConnectionID,
		"renew_plan_id":        op.RenewPlanID,
		"provider_plan_id":     op.ProviderPlanID,
		"duration_days":        op.DurationDays,
		"quantity":             op.Quantity,
		"completed_at":         completedAt.Format(time.RFC3339),
		"instances":            receiptItems,
	}

	deliveryData := jsonmap.JSON{
		"schema":        staticIPFulfillmentSchema,
		"action":        constants.ProcurementActionRenew,
		"renew_receipt": receipt,
		"items":         structuredItems,
		"entries":       entries,
	}

	payload := strings.Join(payloadLines, "\n")
	if payload == "" && fulfillment != nil {
		payload = strings.TrimSpace(fulfillment.Payload)
	}

	_, err = s.operations.ApplyRenewFulfillment(staticipcontract.ApplyRenewFulfillmentCommand{
		OperationID:             op.ID,
		LocalOrderID:            procOrder.LocalOrderID,
		ProcurementOrderID:      procOrder.ID,
		CompletedAt:             completedAt,
		Updates:                 updates,
		Receipt:                 receipt,
		FulfillmentPayload:      payload,
		FulfillmentDeliveryData: deliveryData,
	})
	return err
}

func (s *Service) onChangeBandwidthProcurementFulfilled(procOrder *procurementdomain.Order, fulfillment *procurementcontract.Fulfillment) error {
	if s.operations == nil {
		return nil
	}
	op, err := s.operations.GetByOrderID(procOrder.LocalOrderID)
	if err != nil {
		return fmt.Errorf("load static ip bandwidth change operation for order %d: %w", procOrder.LocalOrderID, err)
	}
	if op == nil {
		return nil
	}

	upstreamItemsByExt := make(map[string]deliveryStaticIPItem)
	if fulfillment != nil && len(fulfillment.DeliveryData) > 0 {
		parsedItems, parseErr := parseDeliveryStaticIPItems(fulfillment.DeliveryData["items"])
		if parseErr != nil {
			return fmt.Errorf("parse static ip bandwidth fulfillment items: %w", parseErr)
		}
		for _, item := range parsedItems {
			if extID := strings.TrimSpace(item.ExternalInstanceID); extID != "" {
				upstreamItemsByExt[extID] = item
			}
		}
	}

	instances, err := s.instances.ListByIDs([]uint(op.TargetInstanceIDs))
	if err != nil {
		return fmt.Errorf("load target instances for bandwidth operation %d: %w", op.ID, err)
	}
	instByID := make(map[uint]domain.Instance, len(instances))
	for _, inst := range instances {
		instByID[inst.ID] = inst
	}

	completedAt := time.Now().UTC()
	if fulfillment != nil && fulfillment.DeliveredAt != nil && !fulfillment.DeliveredAt.IsZero() {
		completedAt = fulfillment.DeliveredAt.UTC()
	}

	previousMbps := readSpecInt(op.ResultMeta, "previous_mbps")
	if previousMbps <= 0 {
		previousMbps = readSpecInt(procOrder.UpstreamSpec, "previous_mbps")
	}
	targetMbps := readSpecInt(op.ResultMeta, "target_mbps")
	if targetMbps <= 0 {
		targetMbps = readSpecInt(procOrder.UpstreamSpec, "target_mbps")
	}
	nextSpecKey := readSpecString(op.ResultMeta, "next_spec_key")
	if nextSpecKey == "" {
		nextSpecKey = readSpecString(procOrder.UpstreamSpec, "next_spec_key")
	}

	var primaryInstID uint
	var primaryExtID string
	var previousSpecKey string
	receiptItems := make([]jsonmap.JSON, 0, len(op.TargetInstanceIDs))
	structuredItems := make([]jsonmap.JSON, 0, len(op.TargetInstanceIDs))
	entries := make([]jsonmap.JSON, 0, len(op.TargetInstanceIDs))
	payloadLines := make([]string, 0, len(op.TargetInstanceIDs))

	for idx, instID := range op.TargetInstanceIDs {
		inst, ok := instByID[instID]
		if !ok {
			continue
		}
		if primaryInstID == 0 {
			primaryInstID = inst.ID
			primaryExtID = inst.ExternalInstanceID
			previousSpecKey = inst.SpecKey
		}
		remote, hasRemote := upstreamItemsByExt[strings.TrimSpace(inst.ExternalInstanceID)]
		itemPrevMbps := previousMbps
		if itemPrevMbps <= 0 {
			itemPrevMbps = inst.Mbps
		}
		if previousMbps <= 0 {
			previousMbps = itemPrevMbps
		}
		itemTargetMbps := targetMbps
		if itemTargetMbps <= 0 && hasRemote && remote.Mbps > 0 {
			itemTargetMbps = remote.Mbps
		}
		if targetMbps <= 0 {
			targetMbps = itemTargetMbps
		}
		itemNextSpec := nextSpecKey
		if itemNextSpec == "" && itemTargetMbps > 0 {
			itemNextSpec = domain.BuildMigratedSpecKey(inst.SpecKey, itemTargetMbps)
		}
		if nextSpecKey == "" {
			nextSpecKey = itemNextSpec
		}

		host := inst.Host
		exitIP := inst.ExitIP
		port := inst.Port
		username := inst.Username
		password := inst.Password
		protocol := inst.Protocol
		status := inst.Status
		if status == "" {
			status = constants.StaticIPStatusActive
		}
		expireStr := ""
		if inst.ExpireAt != nil {
			expireStr = inst.ExpireAt.UTC().Format(time.RFC3339)
		}
		if hasRemote {
			host = firstNonEmpty(remote.Host, host)
			exitIP = firstNonEmpty(remote.ExitIP, exitIP)
			port = firstNonEmpty(remote.Port, port)
			username = firstNonEmpty(remote.Username, username)
			password = firstNonEmpty(remote.Password, password)
			protocol = firstNonEmpty(remote.Protocol, protocol)
			status = firstNonEmpty(remote.Status, status)
			if remote.ExpireAt.Time != nil && !remote.ExpireAt.Time.IsZero() {
				expireStr = remote.ExpireAt.Time.UTC().Format(time.RFC3339)
			}
		}

		receiptItems = append(receiptItems, jsonmap.JSON{
			"instance_id":          inst.ID,
			"external_instance_id": inst.ExternalInstanceID,
			"host":                 host,
			"exit_ip":              exitIP,
			"port":                 port,
			"previous_mbps":        itemPrevMbps,
			"new_mbps":             itemTargetMbps,
			"previous_spec_key":    inst.SpecKey,
			"next_spec_key":        itemNextSpec,
			"status":               status,
		})
		structuredItems = append(structuredItems, jsonmap.JSON{
			"instance_id":          inst.ID,
			"external_instance_id": inst.ExternalInstanceID,
			"proxy_type":           inst.ProxyType,
			"area_code":            inst.AreaCode,
			"country_code":         inst.CountryCode,
			"country_name":         inst.CountryName,
			"city_code":            inst.CityCode,
			"city_name":            inst.CityName,
			"host":                 host,
			"exit_ip":              exitIP,
			"port":                 port,
			"username":             username,
			"password":             password,
			"protocol":             protocol,
			"status":               status,
			"previous_mbps":        itemPrevMbps,
			"mbps":                 itemTargetMbps,
			"expire_at":            expireStr,
		})

		endpoint := firstNonEmpty(exitIP, host, inst.ExternalInstanceID)
		line := fmt.Sprintf("Bandwidth upgraded %s: %d -> %d Mbps", endpoint, itemPrevMbps, itemTargetMbps)
		payloadLines = append(payloadLines, line)
		entries = append(entries, jsonmap.JSON{
			"key":   fmt.Sprintf("Bandwidth #%d", idx+1),
			"value": line,
		})
	}

	receipt := jsonmap.JSON{
		"operation_id":         op.ID,
		"local_order_id":       op.LocalOrderID,
		"local_order_no":       op.LocalOrderNo,
		"procurement_order_id": procOrder.ID,
		"upstream_order_no":    strings.TrimSpace(procOrder.UpstreamOrderNo),
		"connection_id":        op.ConnectionID,
		"instance_id":          primaryInstID,
		"external_instance_id": primaryExtID,
		"previous_mbps":        previousMbps,
		"target_mbps":          targetMbps,
		"previous_spec_key":    previousSpecKey,
		"next_spec_key":        nextSpecKey,
		"completed_at":         completedAt.Format(time.RFC3339),
		"instances":            receiptItems,
	}

	deliveryData := jsonmap.JSON{
		"schema":                   staticIPFulfillmentSchema,
		"action":                   constants.ProcurementActionChangeBandwidth,
		"change_bandwidth_receipt": receipt,
		"items":                    structuredItems,
		"entries":                  entries,
	}

	payload := strings.Join(payloadLines, "\n")
	if payload == "" && fulfillment != nil {
		payload = strings.TrimSpace(fulfillment.Payload)
	}

	_, err = s.operations.ApplyBandwidthChangeFulfillment(staticipcontract.ApplyBandwidthChangeFulfillmentCommand{
		OperationID:             op.ID,
		LocalOrderID:            procOrder.LocalOrderID,
		ProcurementOrderID:      procOrder.ID,
		InstanceID:              primaryInstID,
		TargetMbps:              targetMbps,
		NextSpecKey:             nextSpecKey,
		CompletedAt:             completedAt,
		Receipt:                 receipt,
		FulfillmentPayload:      payload,
		FulfillmentDeliveryData: deliveryData,
	})
	return err
}

// MarkOperationTerminatedByOrderID 在采购终态失败或订单取消后收敛关联操作单并释放实例占位。
func (s *Service) MarkOperationTerminatedByOrderID(localOrderID uint, status string, reason string) error {
	if localOrderID == 0 || s.operations == nil {
		return nil
	}
	targetStatus := strings.TrimSpace(status)
	if targetStatus != constants.StaticIPOperationStatusFailed && targetStatus != constants.StaticIPOperationStatusCanceled {
		return staticipcontract.ErrInvalidInput
	}
	return s.operations.MarkTerminatedByOrderID(localOrderID, targetStatus, strings.TrimSpace(reason), time.Now().UTC())
}

// OnOrderCanceled 实现订单取消后置钩子，收敛静态 IP 操作单并释放实例占位。
func (s *Service) OnOrderCanceled(orderID uint, reason string) error {
	return s.MarkOperationTerminatedByOrderID(orderID, constants.StaticIPOperationStatusCanceled, reason)
}

func computeRenewedExpireAt(currentExpireAt, upstreamExpireAt *time.Time, durationDays int, now time.Time) time.Time {
	if upstreamExpireAt != nil && !upstreamExpireAt.IsZero() {
		upUTC := upstreamExpireAt.UTC()
		if currentExpireAt == nil || upUTC.After(currentExpireAt.UTC()) {
			return upUTC
		}
	}
	base := now.UTC()
	if currentExpireAt != nil && currentExpireAt.UTC().After(base) {
		base = currentExpireAt.UTC()
	}
	if durationDays <= 0 {
		return base
	}
	return base.Add(time.Duration(durationDays) * 24 * time.Hour)
}

func computeRenewCutoffAt(expireAt *time.Time, providerProtocol string) *time.Time {
	if expireAt == nil || expireAt.IsZero() {
		return nil
	}
	cutoffMinutes := upstream.ProtocolCapabilities(providerProtocol).RenewCutoffMinutes
	if cutoffMinutes <= 0 {
		return nil
	}
	cutoff := expireAt.UTC().Add(-time.Duration(cutoffMinutes) * time.Minute)
	return &cutoff
}

type deliveryStaticIPItem struct {
	ExternalInstanceID string            `json:"external_instance_id"`
	ProxyType          string            `json:"proxy_type"`
	AreaCode           string            `json:"area_code"`
	AreaName           string            `json:"area_name"`
	CountryCode        string            `json:"country_code"`
	CountryName        string            `json:"country_name"`
	CityCode           string            `json:"city_code"`
	CityName           string            `json:"city_name"`
	Host               string            `json:"host"`
	ExitIP             string            `json:"exit_ip"`
	Port               string            `json:"port"`
	Ports              map[string]string `json:"ports"`
	Username           string            `json:"username"`
	Password           string            `json:"password"`
	AuthMode           string            `json:"auth_mode"`
	ISPName            string            `json:"isp_name"`
	Protocol           string            `json:"protocol"`
	Status             string            `json:"status"`
	NativeType         int               `json:"native_type"`
	Mbps               int               `json:"mbps"`
	IsSpecialOffer     bool              `json:"is_special_offer"`
	ActivatedAt        flexibleTime      `json:"activated_at"`
	ExpireAt           flexibleTime      `json:"expire_at"`
	ProviderMeta       jsonmap.JSON      `json:"provider_meta"`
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

func mergeFulfilledProviderMeta(item deliveryStaticIPItem, upstreamSpec jsonmap.JSON, authMode string) jsonmap.JSON {
	meta := make(jsonmap.JSON, len(item.ProviderMeta)+8)
	for k, v := range item.ProviderMeta {
		meta[k] = v
	}
	if len(item.Ports) > 0 {
		ports := make(map[string]string, len(item.Ports))
		for k, v := range item.Ports {
			if trimmed := strings.TrimSpace(v); trimmed != "" {
				ports[k] = trimmed
			}
		}
		if len(ports) > 0 {
			meta["ports"] = ports
		}
	}
	if isp := strings.TrimSpace(item.ISPName); isp != "" {
		meta["isp_name"] = isp
	}
	if authMode != "" {
		meta["auth_mode"] = authMode
	}
	for _, key := range []string{"service_id", "plan_id", "region", "city", "period_months"} {
		if _, exists := meta[key]; exists {
			continue
		}
		if val, ok := upstreamSpec[key]; ok && val != nil {
			if s, isStr := val.(string); isStr {
				if strings.TrimSpace(s) == "" {
					continue
				}
			}
			meta[key] = val
		}
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func readSpecString(spec jsonmap.JSON, key string) string {
	if len(spec) == 0 {
		return ""
	}
	raw, ok := spec[key]
	if !ok || raw == nil {
		return ""
	}
	if s, ok := raw.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

func readSpecInt(spec jsonmap.JSON, key string) int {
	if len(spec) == 0 {
		return 0
	}
	raw, ok := spec[key]
	if !ok || raw == nil {
		return 0
	}
	switch v := raw.(type) {
	case int:
		return v
	case int64:
		return int(v)
	case uint:
		return int(v)
	case uint64:
		return int(v)
	case float64:
		return int(v)
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			return parsed
		}
	}
	return 0
}

func readSpecUint(spec jsonmap.JSON, key string) uint {
	if len(spec) == 0 {
		return 0
	}
	raw, ok := spec[key]
	if !ok || raw == nil {
		return 0
	}
	switch v := raw.(type) {
	case uint:
		return v
	case uint64:
		return uint(v)
	case int:
		if v > 0 {
			return uint(v)
		}
	case int64:
		if v > 0 {
			return uint(v)
		}
	case float64:
		if v > 0 {
			return uint(v)
		}
	case string:
		if parsed, err := strconv.ParseUint(strings.TrimSpace(v), 10, 64); err == nil {
			return uint(parsed)
		}
	}
	return 0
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
