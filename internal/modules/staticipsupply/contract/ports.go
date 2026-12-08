package contract

import (
	"context"
	"time"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/dujiao-next/internal/upstream"
)

// Repository defines persistence operations for static IP product lines, SKU routes, and their dedicated catalog rows.
type Repository interface {
	WithinTransaction(fn func(tx Repository) error) error

	ListProductLines() ([]domain.ProductLine, error)
	ListProductLineAdminViews() ([]ProductLineAdminView, error)
	ListActiveLinesWithProducts() ([]ProductLineWithProduct, error)
	GetProductLineByID(id uint) (*domain.ProductLine, error)
	GetProductLineAdminViewByID(id uint) (*ProductLineAdminView, error)
	GetProductLineByCode(code string) (*domain.ProductLine, error)
	GetProductLineByLocalProductID(localProductID uint) (*domain.ProductLine, error)
	CreateProductLine(line *domain.ProductLine) error
	UpdateProductLine(line *domain.ProductLine) error

	CreateDedicatedProduct(product *productdomain.Product) error
	UpdateDedicatedProduct(productID uint, title, description jsonmap.JSON, isActive bool, updateAffiliateRate bool, affiliateRatePercent *money.Amount) error
	GetSKUByID(skuID uint) (*productdomain.ProductSKU, error)
	GetSKUByProductAndCode(productID uint, skuCode string) (*productdomain.ProductSKU, error)
	ListActiveSKUsByProductIDs(productIDs []uint) ([]productdomain.ProductSKU, error)
	ListSKUsByIDs(skuIDs []uint) ([]productdomain.ProductSKU, error)
	CreateSKU(sku *productdomain.ProductSKU) error
	UpdateSKU(sku *productdomain.ProductSKU) error

	ListRoutes(filter RouteListFilter) ([]domain.SKURoute, int64, error)
	ListRoutesBySKUID(localSKUID uint) ([]domain.SKURoute, error)
	ListActiveConnectionRoutesByProductIDs(productIDs []uint) ([]domain.SKURoute, error)
	GetRouteByID(routeID uint) (*domain.SKURoute, error)
	GetRouteByUniqueKey(localSKUID, connectionID uint, offerKey string) (*domain.SKURoute, error)
	CreateRoute(route *domain.SKURoute) error
	UpdateRoute(route *domain.SKURoute) error
	ResetRouteCircuit(routeID uint, now time.Time) (*domain.SKURoute, error)
	RecordRouteFailureAtomic(routeID uint, failureCode string, threshold int, cooldown time.Duration, now time.Time) (*domain.SKURoute, error)

	LockConnectionForUpdate(connectionID uint) error
	ListSupplyRenewPlans(filter SupplyRenewPlanListFilter) ([]SupplyRenewPlan, int64, error)
	ListSupplyRenewPlansByConnectionID(connectionID uint) ([]SupplyRenewPlan, error)
	GetSupplyRenewPlanByID(id uint) (*SupplyRenewPlan, error)
	GetSupplyRenewPlanByKey(connectionID uint, specKey string, durationDays int) (*SupplyRenewPlan, error)
	CreateSupplyRenewPlan(plan *SupplyRenewPlan) error
	UpdateSupplyRenewPlan(plan *SupplyRenewPlan) error
}

// SettingsStore reads and persists site setting JSON blobs.
type SettingsStore interface {
	GetByKey(key string) (value jsonmap.JSON, found bool, err error)
	Upsert(key string, value jsonmap.JSON) (jsonmap.JSON, error)
}

// CurrencyProvider resolves the configured site currency.
type CurrencyProvider interface {
	GetSiteCurrency(defaultValue string) (string, error)
}

// ProviderGateway bridges site connections and supplier static proxy catalog adapters.
type ProviderGateway interface {
	EnsureStaticProxyConnection(connectionID uint) (*ConnectionSummary, error)
	GetConnectionSummary(connectionID uint) (*ConnectionSummary, error)
	ListConnectionSummariesByIDs(ids []uint) (map[uint]ConnectionSummary, error)
	ListStaticOffers(ctx context.Context, connectionID uint) ([]upstream.StaticProxyOffer, error)
}

// MemberPricingLoader batch-loads member level and exclusive user pricing for a storefront user.
type MemberPricingLoader interface {
	LoadBatch(userID, memberLevelID uint, productIDs []uint) (MemberPriceResolver, error)
}

// PurchaseRouteResolver is the runtime routing contract consumed by procurement during new static IP orders.
type PurchaseRouteResolver interface {
	ResolvePurchaseRoute(localSKUID uint, excludeConnectionIDs []uint) (*PurchaseRouteSpec, bool, error)
	RecordRouteFailure(routeID uint, failureCode string) error
}
