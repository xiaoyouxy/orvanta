package providergateway

import (
	"context"

	siteconnectiondomain "github.com/dujiao-next/internal/modules/siteconnection/domain"
	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/modules/staticip/domain"
	"github.com/dujiao-next/internal/upstream"
)

// ConnectionSource 是 siteconnection 服务暴露给 staticip 的窄端口，避免跨模块依赖 application 包。
type ConnectionSource interface {
	GetByID(id uint) (*siteconnectiondomain.Connection, error)
	GetAdapter(connection *siteconnectiondomain.Connection) (upstream.Adapter, error)
}

// Gateway 将 siteconnection 服务与 StaticProxyProvider 能力适配为 staticip 协议网关。
type Gateway struct {
	source ConnectionSource
}

var _ staticipcontract.ProviderGateway = (*Gateway)(nil)

// New 创建静态代理协议网关。
func New(source ConnectionSource) *Gateway {
	if source == nil {
		panic("staticip providergateway: source is nil")
	}
	return &Gateway{source: source}
}

func (g *Gateway) EnsureStaticProxyConnection(connectionID uint) (*staticipcontract.ConnectionSummary, error) {
	conn, _, err := g.openStaticProvider(connectionID)
	if err != nil {
		return nil, err
	}
	return &staticipcontract.ConnectionSummary{
		ID:                 conn.ID,
		Name:               conn.Name,
		Protocol:           conn.Protocol,
		Status:             conn.Status,
		ExchangeRate:       conn.ExchangeRate,
		PriceMarkupPercent: conn.PriceMarkupPercent,
		PriceRoundingMode:  conn.PriceRoundingMode,
		AllowNewPurchase:   conn.AllowNewPurchase,
		AllowRenew:         conn.AllowRenew,
		PricingConfig:      domain.ParsePricingConfig(conn.ExtraConfig),
	}, nil
}

func (g *Gateway) ListStaticPackages(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyPackage, error) {
	_, provider, err := g.openStaticProvider(connectionID)
	if err != nil {
		return nil, err
	}
	return provider.ListStaticPackages(ctx, proxyType)
}

func (g *Gateway) ListStaticProducts(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyProduct, error) {
	_, provider, err := g.openStaticProvider(connectionID)
	if err != nil {
		return nil, err
	}
	return provider.ListStaticProducts(ctx, proxyType)
}

func (g *Gateway) ListStaticAreas(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyAreaNode, error) {
	_, provider, err := g.openStaticProvider(connectionID)
	if err != nil {
		return nil, err
	}
	return provider.ListStaticAreas(ctx, proxyType)
}

func (g *Gateway) GetStaticIP(ctx context.Context, connectionID uint, externalInstanceID string) (*upstream.StaticIPItem, error) {
	_, provider, err := g.openStaticProvider(connectionID)
	if err != nil {
		return nil, err
	}
	return provider.GetStaticIP(ctx, externalInstanceID)
}

func (g *Gateway) UpdateStaticPassword(ctx context.Context, connectionID uint, externalInstanceID string) (string, error) {
	_, provider, err := g.openStaticProvider(connectionID)
	if err != nil {
		return "", err
	}
	creds, err := provider.RegenerateStaticCredentials(ctx, externalInstanceID)
	if err != nil {
		return "", err
	}
	if creds == nil {
		return "", nil
	}
	return creds.Password, nil
}

func (g *Gateway) ListImportSpecs(ctx context.Context, connectionID uint) ([]upstream.StaticProxyOffer, error) {
	_, provider, err := g.openStaticProvider(connectionID)
	if err != nil {
		return nil, err
	}
	catalog, ok := provider.(upstream.StaticProxyImportCatalog)
	if !ok {
		return nil, staticipcontract.ErrConnectionUnsupported
	}
	return catalog.ListStaticOffers(ctx)
}

func (g *Gateway) openStaticProvider(connectionID uint) (*siteconnectiondomain.Connection, upstream.StaticProxyProvider, error) {
	conn, err := g.source.GetByID(connectionID)
	if err != nil {
		return nil, nil, err
	}
	if conn == nil {
		return nil, nil, staticipcontract.ErrConnectionNotFound
	}
	adapter, err := g.source.GetAdapter(conn)
	if err != nil {
		return nil, nil, err
	}
	provider, ok := adapter.(upstream.StaticProxyProvider)
	if !ok {
		return nil, nil, staticipcontract.ErrConnectionUnsupported
	}
	return conn, provider, nil
}
