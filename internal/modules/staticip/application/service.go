package application

import (
	"github.com/dujiao-next/internal/constants"
	procurementcontract "github.com/dujiao-next/internal/modules/procurement/contract"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
)

// Options 声明 staticip 应用服务所需的全部依赖端口。
type Options struct {
	Instances        staticipcontract.InstanceRepository
	RenewPlans       staticipcontract.RenewPlanRepository
	Bindings         staticipcontract.BindingStore
	ProviderGateway  staticipcontract.ProviderGateway
	OrderReader      staticipcontract.OrderReader
	CurrencyProvider staticipcontract.CurrencyProvider
}

// Service 编排静态 IP 选品、SKU 绑定与方案 2A 定价、首购交付落库及用户/后台实例查询与同步。
type Service struct {
	instances        staticipcontract.InstanceRepository
	renewPlans       staticipcontract.RenewPlanRepository
	bindings         staticipcontract.BindingStore
	providerGateway  staticipcontract.ProviderGateway
	orderReader      staticipcontract.OrderReader
	currencyProvider staticipcontract.CurrencyProvider
}

var _ procurementcontract.FulfillmentHook = (*Service)(nil)

// NewService 创建 staticip 应用服务。
func NewService(opts Options) *Service {
	if opts.Instances == nil || opts.RenewPlans == nil || opts.Bindings == nil || opts.ProviderGateway == nil || opts.OrderReader == nil {
		panic("staticip service: required dependency is nil")
	}
	return &Service{
		instances:        opts.Instances,
		renewPlans:       opts.RenewPlans,
		bindings:         opts.Bindings,
		providerGateway:  opts.ProviderGateway,
		orderReader:      opts.OrderReader,
		currencyProvider: opts.CurrencyProvider,
	}
}

func (s *Service) resolveSiteCurrency() string {
	if s.currencyProvider == nil {
		return constants.SiteCurrencyDefault
	}
	currency, err := s.currencyProvider.GetSiteCurrency(constants.SiteCurrencyDefault)
	if err != nil || currency == "" {
		return constants.SiteCurrencyDefault
	}
	return currency
}
