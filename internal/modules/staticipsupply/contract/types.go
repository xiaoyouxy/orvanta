package contract

import (
	"time"

	productdomain "github.com/dujiao-next/internal/modules/catalog/product/domain"
	"github.com/dujiao-next/internal/modules/staticipsupply/domain"
	"github.com/dujiao-next/internal/shared/jsonmap"
	"github.com/dujiao-next/internal/shared/money"
	"github.com/shopspring/decimal"
)

// ConnectionSummary is the minimal supplier connection metadata needed for routing, sync, and pricing.
type ConnectionSummary struct {
	ID                 uint
	Name               string
	Protocol           string
	Status             string
	ExchangeRate       decimal.Decimal
	PriceMarkupPercent decimal.Decimal
	PriceRoundingMode  string
	AllowNewPurchase   bool
	AllowRenew         bool
	ExtraConfig        jsonmap.JSON
}

// ProductSnapshot carries the product fields needed to render the storefront static IP catalog.
type ProductSnapshot struct {
	ID                  uint
	IsActive            bool
	PurchaseType        string
	MinPurchaseQuantity int
	MaxPurchaseQuantity int
	WholesalePrices     productdomain.WholesalePriceTiers
}

// ProductLineWithProduct pairs a product line with its dedicated hidden product snapshot.
type ProductLineWithProduct struct {
	Line    domain.ProductLine
	Product ProductSnapshot
}

// ProductLineAdminView enriches a ProductLine with its paired dedicated product's affiliate commission rate.
type ProductLineAdminView struct {
	domain.ProductLine
	AffiliateRatePercent *money.Amount `json:"affiliate_rate_percent"`
}

// CreateProductLineInput specifies fields for creating a static IP product line and its dedicated hidden product.
type CreateProductLineInput struct {
	Code                    string        `json:"code"`
	ProxyCategory           string        `json:"proxy_category"`
	Name                    jsonmap.JSON  `json:"name"`
	Description             jsonmap.JSON  `json:"description"`
	CapabilityContract      jsonmap.JSON  `json:"capability_contract"`
	Status                  string        `json:"status"`
	SortOrder               int           `json:"sort_order"`
	CategoryID              uint          `json:"category_id"`
	AffiliateRatePercent    *money.Amount `json:"-"`
	AffiliateRatePercentSet bool          `json:"-"`
}

// UpdateProductLineInput specifies mutable fields for an existing static IP product line.
type UpdateProductLineInput struct {
	ID                      uint          `json:"id"`
	ProxyCategory           *string       `json:"proxy_category,omitempty"`
	Name                    jsonmap.JSON  `json:"name,omitempty"`
	Description             jsonmap.JSON  `json:"description,omitempty"`
	CapabilityContract      jsonmap.JSON  `json:"capability_contract,omitempty"`
	Status                  *string       `json:"status,omitempty"`
	SortOrder               *int          `json:"sort_order,omitempty"`
	AffiliateRatePercent    *money.Amount `json:"-"`
	AffiliateRatePercentSet bool          `json:"-"`
}

// SpecDisplay carries read-only localized specification metadata for admin static IP views.
type SpecDisplay struct {
	ProductLineName jsonmap.JSON `json:"product_line_name,omitempty"`
	CountryCode     string       `json:"country_code,omitempty"`
	CountryName     jsonmap.JSON `json:"country_name,omitempty"`
	CityCode        string       `json:"city_code,omitempty"`
	CityName        jsonmap.JSON `json:"city_name,omitempty"`
	BandwidthMbps   int          `json:"bandwidth_mbps,omitempty"`
}

// CatalogCityOption describes a standard city option from the geographic catalog.
type CatalogCityOption struct {
	Code string       `json:"code"`
	Name jsonmap.JSON `json:"name"`
}

// CatalogCountryOption describes a standard country option and its cities from the geographic catalog.
type CatalogCountryOption struct {
	Code       string              `json:"code"`
	RegionCode string              `json:"region_code"`
	Name       jsonmap.JSON        `json:"name"`
	Cities     []CatalogCityOption `json:"cities"`
}

// HotCountriesConfig stores ordered ISO-3166 country codes pinned as hot countries in storefront.
type HotCountriesConfig struct {
	Countries        []string               `json:"countries"`
	CatalogCountries []CatalogCountryOption `json:"catalog_countries,omitempty"`
}

// RouteListFilter filters admin SKU route queries.
type RouteListFilter struct {
	ProductLineID uint
	LocalSKUID    uint
	ConnectionID  uint
	RouteStatus   string
	CountryCode   string
	Page          int
	PageSize      int
}

// RouteAdminView enriches a SKURoute with local SKU and connection metadata for admin management.
type RouteAdminView struct {
	domain.SKURoute
	SpecDisplay
	ProductLineID   uint             `json:"product_line_id"`
	ProductLineCode string           `json:"product_line_code,omitempty"`
	LocalProductID  uint             `json:"local_product_id"`
	SKUCode         string           `json:"sku_code,omitempty"`
	DurationDays    int              `json:"duration_days,omitempty"`
	LocalPrice      money.Amount     `json:"local_price"`
	PricingMode     string           `json:"pricing_mode"`
	ConnectionName  string           `json:"connection_name,omitempty"`
	ProviderName    string           `json:"provider_protocol,omitempty"`
	LocalCost       *money.Amount    `json:"local_cost,omitempty"`
	MarginAmount    *money.Amount    `json:"margin_amount,omitempty"`
	MarginPercent   *decimal.Decimal `json:"margin_percent,omitempty"`
	ProfitPer30d    *money.Amount    `json:"profit_per_30d,omitempty"`
	NegativeMargin  bool             `json:"negative_margin,omitempty"`
	MarginWarning   bool             `json:"margin_warning,omitempty"`
}

// UpsertRouteInput creates or updates a route binding for a local static IP SKU.
type UpsertRouteInput struct {
	ID               uint             `json:"id,omitempty"`
	LocalSKUID       uint             `json:"local_sku_id"`
	ConnectionID     uint             `json:"connection_id"`
	ProviderOfferKey string           `json:"provider_offer_key"`
	RenewSpecKey     string           `json:"renew_spec_key,omitempty"`
	ProviderSpec     jsonmap.JSON     `json:"provider_spec"`
	UpstreamPrice    *decimal.Decimal `json:"upstream_price,omitempty"`
	UpstreamCurrency string           `json:"upstream_currency,omitempty"`
	StockMode        string           `json:"stock_mode,omitempty"`
	StockStatus      string           `json:"stock_status,omitempty"`
	StockQuantity    *int             `json:"stock_quantity,omitempty"`
	Priority         *int             `json:"priority,omitempty"`
	RouteStatus      string           `json:"route_status,omitempty"`
}

// UpdateRouteInput updates operational attributes of an existing route.
type UpdateRouteInput struct {
	ID               uint             `json:"id"`
	Priority         *int             `json:"priority,omitempty"`
	RouteStatus      *string          `json:"route_status,omitempty"`
	UpstreamPrice    *decimal.Decimal `json:"upstream_price,omitempty"`
	UpstreamCurrency *string          `json:"upstream_currency,omitempty"`
	StockMode        *string          `json:"stock_mode,omitempty"`
	StockStatus      *string          `json:"stock_status,omitempty"`
	StockQuantity    *int             `json:"stock_quantity,omitempty"`
	ProviderSpec     jsonmap.JSON     `json:"provider_spec,omitempty"`
	RenewSpecKey     *string          `json:"renew_spec_key,omitempty"`
	ResetCircuit     bool             `json:"reset_circuit,omitempty"`
	LocalPrice       *decimal.Decimal `json:"local_price,omitempty"`
	PricingMode      *string          `json:"pricing_mode,omitempty"`
}

// SyncOffersInput configures a supplier offer synchronization run.
type SyncOffersInput struct {
	ConnectionID    uint   `json:"connection_id"`
	ProductLineID   uint   `json:"product_line_id,omitempty"`
	ProductLineCode string `json:"product_line_code,omitempty"`
	DefaultPriority int    `json:"default_priority,omitempty"`
	PricingMode     string `json:"pricing_mode,omitempty"`
}

// SyncOffersResult reports counts produced by SyncOffers.
type SyncOffersResult struct {
	ConnectionID         uint `json:"connection_id"`
	TotalOffers          int  `json:"total_offers"`
	MatchedOffers        int  `json:"matched_offers"`
	SkippedOffers        int  `json:"skipped_offers"`
	CreatedSKUs          int  `json:"created_skus"`
	UpdatedSKUs          int  `json:"updated_skus"`
	CreatedRoutes        int  `json:"created_routes"`
	UpdatedRoutes        int  `json:"updated_routes"`
	PausedNegativeMargin int  `json:"paused_negative_margin"`
	CreatedRenewPlans    int  `json:"created_renew_plans"`
	UpdatedRenewPlans    int  `json:"updated_renew_plans"`
	SkippedRenewPlans    int  `json:"skipped_renew_plans"`
}

// SupplyRenewPlan represents a supply-managed static IP renewal plan (local_sku_id = 0).
type SupplyRenewPlan struct {
	ID               uint         `json:"id"`
	ConnectionID     uint         `json:"connection_id"`
	LocalProductID   uint         `json:"local_product_id"`
	LocalSKUID       uint         `json:"local_sku_id"`
	SpecKey          string       `json:"spec_key"`
	ProviderPlanID   string       `json:"provider_plan_id"`
	Name             string       `json:"name"`
	DurationDays     int          `json:"duration_days"`
	UpstreamPrice    money.Amount `json:"upstream_price"`
	UpstreamCurrency string       `json:"upstream_currency"`
	PriceAmount      money.Amount `json:"price_amount"`
	Currency         string       `json:"currency"`
	AutoPricing      bool         `json:"auto_pricing"`
	IsActive         bool         `json:"is_active"`
	SortOrder        int          `json:"sort_order"`
	CreatedAt        time.Time    `json:"created_at"`
	UpdatedAt        time.Time    `json:"updated_at"`
}

// SupplyRenewPlanAdminView enriches a supply renew plan with product line and connection metadata.
type SupplyRenewPlanAdminView struct {
	SupplyRenewPlan
	SpecDisplay
	ProductLineID   uint   `json:"product_line_id"`
	ProductLineCode string `json:"product_line_code,omitempty"`
	ConnectionName  string `json:"connection_name,omitempty"`
	ProviderName    string `json:"provider_protocol,omitempty"`
}

// SupplyRenewPlanListFilter filters admin supply renew-plan queries.
type SupplyRenewPlanListFilter struct {
	ConnectionID  uint
	ProductLineID uint
	SpecKey       string
	CountryCode   string
	IsActive      *bool
	AutoPricing   *bool
	Page          int
	PageSize      int
}

// CreateSupplyRenewPlanInput specifies fields for creating a supply-managed renew plan (local_sku_id = 0).
type CreateSupplyRenewPlanInput struct {
	ConnectionID     uint             `json:"connection_id"`
	ProductLineID    uint             `json:"product_line_id,omitempty"`
	LocalProductID   uint             `json:"local_product_id,omitempty"`
	SpecKey          string           `json:"spec_key"`
	ProviderPlanID   string           `json:"provider_plan_id"`
	Name             string           `json:"name"`
	DurationDays     int              `json:"duration_days"`
	UpstreamPrice    *decimal.Decimal `json:"upstream_price,omitempty"`
	UpstreamCurrency string           `json:"upstream_currency,omitempty"`
	PriceAmount      *decimal.Decimal `json:"price_amount,omitempty"`
	Currency         string           `json:"currency,omitempty"`
	AutoPricing      *bool            `json:"auto_pricing,omitempty"`
	IsActive         *bool            `json:"is_active,omitempty"`
	SortOrder        int              `json:"sort_order"`
}

// UpdateSupplyRenewPlanInput specifies fields for updating a single supply renew plan while preserving its ID.
type UpdateSupplyRenewPlanInput struct {
	ID               uint             `json:"id"`
	ProviderPlanID   *string          `json:"provider_plan_id,omitempty"`
	Name             *string          `json:"name,omitempty"`
	DurationDays     *int             `json:"duration_days,omitempty"`
	UpstreamPrice    *decimal.Decimal `json:"upstream_price,omitempty"`
	UpstreamCurrency *string          `json:"upstream_currency,omitempty"`
	PriceAmount      *decimal.Decimal `json:"price_amount,omitempty"`
	Currency         *string          `json:"currency,omitempty"`
	AutoPricing      *bool            `json:"auto_pricing,omitempty"`
	IsActive         *bool            `json:"is_active,omitempty"`
	SortOrder        *int             `json:"sort_order,omitempty"`
}

// PurchaseRouteSpec is the resolved upstream route returned for new static IP purchases.
type PurchaseRouteSpec struct {
	RouteID          uint         `json:"route_id"`
	LocalProductID   uint         `json:"local_product_id"`
	LocalSKUID       uint         `json:"local_sku_id"`
	ProductLineID    uint         `json:"product_line_id"`
	ProductLineCode  string       `json:"product_line_code"`
	ConnectionID     uint         `json:"connection_id"`
	ProviderOfferKey string       `json:"provider_offer_key"`
	RenewSpecKey     string       `json:"renew_spec_key"`
	UpstreamSpec     jsonmap.JSON `json:"upstream_spec"`
}

// CatalogQueryOptions carries optional authenticated storefront user context for member pricing.
type CatalogQueryOptions struct {
	UserID        uint
	MemberLevelID uint
	Now           time.Time
}

// PublicCatalog is the storefront-safe aggregated static IP catalog response.
type PublicCatalog struct {
	Currency     string              `json:"currency"`
	HotCountries []string            `json:"hot_countries"`
	Regions      []PublicRegion      `json:"regions"`
	ProductLines []PublicProductLine `json:"product_lines"`
}

// PublicRegion represents a standard geographic region tab.
type PublicRegion struct {
	Code      string       `json:"code"`
	Name      jsonmap.JSON `json:"name"`
	SortOrder int          `json:"sort_order"`
}

// PublicProductLine represents an active customer-facing static IP capability line.
type PublicProductLine struct {
	ID                  uint            `json:"id"`
	Code                string          `json:"code"`
	LocalProductID      uint            `json:"local_product_id"`
	ProxyCategory       string          `json:"proxy_category"`
	Name                jsonmap.JSON    `json:"name"`
	Description         jsonmap.JSON    `json:"description,omitempty"`
	CapabilityContract  jsonmap.JSON    `json:"capability_contract"`
	RenewCutoffMinutes  int             `json:"renew_cutoff_minutes,omitempty"`
	PurchaseType        string          `json:"purchase_type"`
	MinPurchaseQuantity int             `json:"min_purchase_quantity"`
	MaxPurchaseQuantity int             `json:"max_purchase_quantity"`
	SortOrder           int             `json:"sort_order"`
	Countries           []PublicCountry `json:"countries"`
}

// PublicCountry aggregates cities under one country within a product line.
type PublicCountry struct {
	Code            string        `json:"code"`
	RegionCode      string        `json:"region_code"`
	Name            jsonmap.JSON  `json:"name"`
	IsHot           bool          `json:"is_hot"`
	Available       bool          `json:"available"`
	MinMonthlyPrice *money.Amount `json:"min_monthly_price,omitempty"`
	SortOrder       int           `json:"sort_order"`
	Cities          []PublicCity  `json:"cities"`
}

// PublicCity aggregates buyable duration/bandwidth SKU options for one city.
type PublicCity struct {
	Code            string            `json:"code"`
	Name            jsonmap.JSON      `json:"name"`
	Available       bool              `json:"available"`
	StockStatus     string            `json:"stock_status"`
	MinMonthlyPrice *money.Amount     `json:"min_monthly_price,omitempty"`
	SortOrder       int               `json:"sort_order"`
	SKUs            []PublicSKUOption `json:"skus"`
}

// PublicSKUOption is a storefront-safe buyable leaf SKU; it never exposes provider identity or cost.
type PublicSKUOption struct {
	LocalProductID         uint                `json:"local_product_id"`
	LocalSKUID             uint                `json:"local_sku_id"`
	SKUCode                string              `json:"sku_code"`
	BandwidthMbps          int                 `json:"bandwidth_mbps"`
	DurationDays           int                 `json:"duration_days"`
	UnitPrice              money.Amount        `json:"unit_price"`
	OriginalPrice          *money.Amount       `json:"original_price,omitempty"`
	MemberPrice            *money.Amount       `json:"member_price,omitempty"`
	MonthlyAvgPrice        money.Amount        `json:"monthly_avg_price"`
	DurationReferencePrice *money.Amount       `json:"duration_reference_price,omitempty"`
	DurationDiscountRate   *decimal.Decimal    `json:"duration_discount_rate,omitempty"`
	Available              bool                `json:"available"`
	StockStatus            string              `json:"stock_status"`
	WholesaleTiers         []WholesaleTierView `json:"wholesale_tiers,omitempty"`
}

// WholesaleTierView describes a single wholesale quantity price break for a SKU.
type WholesaleTierView struct {
	MinQuantity int          `json:"min_quantity"`
	UnitPrice   money.Amount `json:"unit_price"`
}

// MemberPriceResolver computes per-SKU member/exclusive prices in memory from a preloaded batch.
type MemberPriceResolver interface {
	Resolve(productID, skuID uint, basePrice decimal.Decimal) (resolved decimal.Decimal, hit bool)
}
