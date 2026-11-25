package application

import (
	"context"
	"strings"

	staticipcontract "github.com/dujiao-next/internal/modules/staticip/contract"
	"github.com/dujiao-next/internal/upstream"
)

// ListCatalogPackages 拉取静态代理供应商时长套餐列表。
func (s *Service) ListCatalogPackages(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyPackage, error) {
	if connectionID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	return s.providerGateway.ListStaticPackages(ctx, connectionID, strings.TrimSpace(proxyType))
}

// ListCatalogProducts 拉取静态代理供应商可售产品与地区底价列表。
func (s *Service) ListCatalogProducts(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyProduct, error) {
	if connectionID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	return s.providerGateway.ListStaticProducts(ctx, connectionID, strings.TrimSpace(proxyType))
}

// ListCatalogAreas 拉取静态代理供应商地区层级树。
func (s *Service) ListCatalogAreas(ctx context.Context, connectionID uint, proxyType string) ([]upstream.StaticProxyAreaNode, error) {
	if connectionID == 0 {
		return nil, staticipcontract.ErrInvalidInput
	}
	return s.providerGateway.ListStaticAreas(ctx, connectionID, strings.TrimSpace(proxyType))
}
