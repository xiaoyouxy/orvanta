package application

import (
	"context"
	"fmt"
	"strings"

	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/shared/staticippricing"
	"github.com/shopspring/decimal"
)

// BindSKU 将本地商品 SKU 绑定至静态代理规格，强制商品为注册会员购买与上游履约，并可选写入方案 2A 续费定价。
func (s *Service) BindSKU(_ context.Context, input staticipcontract.BindSKUInput) (*domain.BindingView, error) {
	if input.ConnectionID == 0 || input.LocalProductID == 0 || input.LocalSKUID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}

	conn, err := s.providerGateway.EnsureStaticProxyConnection(input.ConnectionID)
	if err != nil {
		return nil, err
	}

	if _, err := s.bindings.GetProductSKUMeta(input.LocalProductID, input.LocalSKUID); err != nil {
		return nil, err
	}

	spec := input.Spec.Normalize()
	if spec.AreaCode == "" || spec.CountryCode == "" || spec.CityCode == "" || spec.SetmealID == "" {
		return nil, fmt.Errorf("%w: area_code, country_code, city_code and setmeal_id are required", staticipcontract.ErrInvalidInput)
	}
	specKey := domain.BuildSpecKey(spec)

	upstreamPrice := decimal.Zero
	if input.UpstreamPrice != nil {
		if input.UpstreamPrice.IsNegative() {
			return nil, fmt.Errorf("%w: upstream_price cannot be negative", staticipcontract.ErrInvalidInput)
		}
		upstreamPrice = *input.UpstreamPrice
	}

	var updateSKUPrice bool
	var localPrice decimal.Decimal
	switch {
	case input.LocalPriceAmount != nil:
		if input.LocalPriceAmount.LessThanOrEqual(decimal.Zero) {
			return nil, fmt.Errorf("%w: local_price_amount must be positive", staticipcontract.ErrInvalidInput)
		}
		localPrice = *input.LocalPriceAmount
		updateSKUPrice = true
	case input.AutoPricing && upstreamPrice.GreaterThan(decimal.Zero):
		var base30dUpstream decimal.Decimal
		if spec.DurationDays > 0 && spec.DurationDays != 30 {
			for _, rp := range input.RenewPlans {
				if rp.DurationDays == 30 && rp.UpstreamPrice != nil && rp.UpstreamPrice.GreaterThan(decimal.Zero) {
					base30dUpstream = *rp.UpstreamPrice
					break
				}
			}
		}
		localPrice = staticippricing.CalculateRetailPrice(staticippricing.PriceInput{
			UpstreamPrice:        upstreamPrice,
			Base30dUpstreamPrice: base30dUpstream,
			ExchangeRate:         conn.ExchangeRate,
			MarkupPercent:        conn.PriceMarkupPercent,
			RoundingMode:         conn.PriceRoundingMode,
			DurationDays:         spec.DurationDays,
			Policy:               conn.PricingConfig.Policy,
		}).FinalPrice
		if localPrice.LessThanOrEqual(decimal.Zero) {
			return nil, fmt.Errorf("%w: computed local_price_amount must be positive", staticipcontract.ErrInvalidInput)
		}
		updateSKUPrice = true
	}

	var updateSKUCost bool
	var localCost decimal.Decimal
	switch {
	case input.LocalCostPriceAmount != nil:
		if input.LocalCostPriceAmount.IsNegative() {
			return nil, fmt.Errorf("%w: local_cost_price_amount cannot be negative", staticipcontract.ErrInvalidInput)
		}
		localCost = *input.LocalCostPriceAmount
		updateSKUCost = true
	case upstreamPrice.GreaterThan(decimal.Zero):
		localCost = ConvertCostPrice(upstreamPrice, conn.ExchangeRate)
		updateSKUCost = true
	}

	// 事务外预先读取站点币种，避免 SQLite 事务内访问全局 DB 死锁。
	siteCurrency := s.resolveSiteCurrency()

	replaceRenewPlans := input.ReplaceRenewPlans || len(input.RenewPlans) > 0
	var renewPlans []domain.RenewPlan
	if replaceRenewPlans {
		renewPlans, err = resolveRenewPlans(conn, input.LocalProductID, input.LocalSKUID, specKey, siteCurrency, input.RenewPlans)
		if err != nil {
			return nil, err
		}
	}

	cmd := staticipcontract.SaveBindingCommand{
		ConnectionID:      conn.ID,
		LocalProductID:    input.LocalProductID,
		LocalSKUID:        input.LocalSKUID,
		SpecKey:           specKey,
		UpstreamSpec:      spec.ToJSONMap(),
		UpstreamPrice:     money.FromDecimal(upstreamPrice),
		UpdateSKUPrice:    updateSKUPrice,
		LocalPriceAmount:  money.FromDecimal(localPrice),
		UpdateSKUCost:     updateSKUCost,
		LocalCostAmount:   money.FromDecimal(localCost),
		ReplaceRenewPlans: replaceRenewPlans,
		RenewPlans:        renewPlans,
	}
	if _, err := s.bindings.SaveBinding(cmd); err != nil {
		return nil, err
	}

	return s.GetBindingBySKUID(input.LocalSKUID)
}

// GetBindingBySKUID 查询单个本地 SKU 当前的静态 IP 绑定规格与续费方案。
func (s *Service) GetBindingBySKUID(localSKUID uint) (*domain.BindingView, error) {
	if localSKUID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	mappingMeta, err := s.bindings.GetSKUMappingMeta(localSKUID)
	if err != nil {
		return nil, err
	}
	if mappingMeta == nil {
		return nil, staticipcontract.ErrNotFound
	}

	skuMeta, err := s.bindings.GetProductSKUMeta(mappingMeta.LocalProductID, mappingMeta.LocalSKUID)
	if err != nil {
		return nil, err
	}
	conn, err := s.bindings.GetConnectionSummary(mappingMeta.ConnectionID)
	if err != nil {
		return nil, err
	}
	plans, err := s.renewPlans.ListByConnectionAndSKU(mappingMeta.ConnectionID, mappingMeta.LocalSKUID, false)
	if err != nil {
		return nil, err
	}
	if plans == nil {
		plans = []domain.RenewPlan{}
	}

	spec := domain.ParseSpecFromJSONMap(mappingMeta.UpstreamSpec)
	specKey := strings.TrimSpace(mappingMeta.UpstreamProductKey)
	if specKey == "" {
		specKey = domain.BuildSpecKey(spec)
	}

	view := &domain.BindingView{
		ConnectionID:         mappingMeta.ConnectionID,
		LocalProductID:       mappingMeta.LocalProductID,
		LocalSKUID:           mappingMeta.LocalSKUID,
		ProductMappingID:     mappingMeta.ProductMappingID,
		SKUMappingID:         mappingMeta.SKUMappingID,
		SpecKey:              specKey,
		Spec:                 spec,
		UpstreamPrice:        mappingMeta.UpstreamPrice,
		LocalPriceAmount:     skuMeta.SKUPriceAmount,
		LocalCostPriceAmount: skuMeta.SKUCostPriceAmount,
		PurchaseType:         skuMeta.PurchaseType,
		FulfillmentType:      skuMeta.FulfillmentType,
		RenewPlans:           plans,
	}
	if conn != nil {
		view.ConnectionName = conn.Name
		view.ProviderProtocol = conn.Protocol
	}
	return view, nil
}

// ListRenewPlans 按 (connection_id, local_sku_id) 查询后台管理的续费方案列表。
func (s *Service) ListRenewPlans(connectionID, localSKUID uint) ([]domain.RenewPlan, error) {
	if connectionID == 0 || localSKUID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	plans, err := s.renewPlans.ListByConnectionAndSKU(connectionID, localSKUID, false)
	if err != nil {
		return nil, err
	}
	if plans == nil {
		return []domain.RenewPlan{}, nil
	}
	return plans, nil
}

// SaveRenewPlans 独立更新某个 (connection_id, local_sku_id) 的方案 2A 续费周期定价，不影响其他连接的方案。
func (s *Service) SaveRenewPlans(_ context.Context, input staticipcontract.SaveRenewPlansInput) ([]domain.RenewPlan, error) {
	if input.ConnectionID == 0 || input.LocalSKUID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	conn, err := s.providerGateway.EnsureStaticProxyConnection(input.ConnectionID)
	if err != nil {
		return nil, err
	}

	localProductID := input.LocalProductID
	specKey := strings.TrimSpace(input.SpecKey)
	if localProductID == 0 || specKey == "" {
		mappingMeta, err := s.bindings.GetSKUMappingMeta(input.LocalSKUID)
		if err != nil {
			return nil, err
		}
		if mappingMeta != nil {
			if localProductID == 0 {
				localProductID = mappingMeta.LocalProductID
			}
			if specKey == "" {
				specKey = strings.TrimSpace(mappingMeta.UpstreamProductKey)
				if specKey == "" {
					specKey = domain.BuildSpecKey(domain.ParseSpecFromJSONMap(mappingMeta.UpstreamSpec))
				}
			}
		}
	}
	if localProductID == 0 {
		return nil, fmt.Errorf("%w: local_product_id is required when sku has no active mapping", staticipcontract.ErrInvalidInput)
	}
	if _, err := s.bindings.GetProductSKUMeta(localProductID, input.LocalSKUID); err != nil {
		return nil, err
	}

	siteCurrency := s.resolveSiteCurrency()
	plans, err := resolveRenewPlans(conn, localProductID, input.LocalSKUID, specKey, siteCurrency, input.RenewPlans)
	if err != nil {
		return nil, err
	}
	if err := s.renewPlans.ReplaceForConnectionSKU(conn.ID, input.LocalSKUID, plans); err != nil {
		return nil, err
	}
	return s.ListRenewPlans(conn.ID, input.LocalSKUID)
}
