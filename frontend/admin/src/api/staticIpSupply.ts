import { api } from './client'

export interface StaticIPProductLine {
  id: number
  code: string
  local_product_id: number
  proxy_category: string
  name: Record<string, string>
  description?: Record<string, string>
  capability_contract: Record<string, unknown>
  affiliate_rate_percent?: string | number | null
  status: string
  sort_order: number
  created_at: string
  updated_at: string
}

export interface CreateStaticIPProductLinePayload {
  code: string
  proxy_category: string
  name: Record<string, string>
  description?: Record<string, string>
  capability_contract?: Record<string, unknown>
  affiliate_rate_percent?: number | null
  status?: string
  sort_order?: number
}

export interface UpdateStaticIPProductLinePayload {
  proxy_category?: string
  name?: Record<string, string>
  description?: Record<string, string>
  capability_contract?: Record<string, unknown>
  affiliate_rate_percent?: number | null
  status?: string
  sort_order?: number
}

export interface StaticIPCatalogCityOption {
  code: string
  name: Record<string, string>
}

export interface StaticIPCatalogCountryOption {
  code: string
  region_code: string
  name: Record<string, string>
  cities?: StaticIPCatalogCityOption[]
}

export interface StaticIPHotCountriesResponse {
  countries: string[]
  catalog_countries?: StaticIPCatalogCountryOption[]
}

export interface StaticIPSpecDisplay {
  product_line_name?: Record<string, string>
  country_code?: string
  country_name?: Record<string, string>
  city_code?: string
  city_name?: Record<string, string>
  bandwidth_mbps?: number
}

export interface StaticIPRouteAdminView extends StaticIPSpecDisplay {
  id: number
  local_sku_id: number
  connection_id: number
  provider_offer_key: string
  renew_spec_key: string
  provider_spec: Record<string, unknown>
  upstream_price: string
  upstream_currency: string
  stock_mode: string
  stock_status: string
  stock_quantity: number
  priority: number
  route_status: string
  consecutive_failures: number
  circuit_open_until?: string
  last_failure_code: string
  last_synced_at?: string
  product_line_id: number
  product_line_code?: string
  local_product_id: number
  sku_code?: string
  duration_days?: number
  local_price: string
  pricing_mode: string
  local_cost?: string
  margin_amount?: string
  margin_percent?: string
  profit_per_30d?: string
  negative_margin?: boolean
  margin_warning?: boolean
  connection_name?: string
  provider_protocol?: string
  created_at: string
  updated_at: string
}

export interface UpdateStaticIPRoutePayload {
  priority?: number
  route_status?: string
  upstream_price?: string
  upstream_currency?: string
  stock_status?: string
  reset_circuit?: boolean
  local_price?: string
  pricing_mode?: string
}

export interface SyncStaticIPOffersPayload {
  connection_id: number
  product_line_id?: number
  default_priority?: number
  pricing_mode?: string
}

export interface SyncStaticIPOffersResult {
  connection_id: number
  total_offers: number
  matched_offers: number
  skipped_offers: number
  created_skus: number
  updated_skus: number
  created_routes: number
  updated_routes: number
  paused_negative_margin: number
  created_renew_plans: number
  updated_renew_plans: number
  skipped_renew_plans: number
}

export interface StaticIPSupplyRenewPlanView extends StaticIPSpecDisplay {
  id: number
  connection_id: number
  local_product_id: number
  local_sku_id: number
  spec_key: string
  provider_plan_id: string
  name: string
  duration_days: number
  upstream_price: string
  upstream_currency: string
  price_amount: string
  currency: string
  auto_pricing: boolean
  is_active: boolean
  sort_order: number
  product_line_id: number
  product_line_code?: string
  connection_name?: string
  provider_protocol?: string
  created_at: string
  updated_at: string
}

export interface CreateStaticIPSupplyRenewPlanPayload {
  connection_id: number
  product_line_id?: number
  local_product_id?: number
  spec_key: string
  provider_plan_id: string
  name: string
  duration_days: number
  upstream_price?: string
  upstream_currency?: string
  price_amount?: string
  currency?: string
  auto_pricing?: boolean
  is_active?: boolean
  sort_order?: number
}

export interface UpdateStaticIPSupplyRenewPlanPayload {
  provider_plan_id?: string
  name?: string
  duration_days?: number
  upstream_price?: string
  upstream_currency?: string
  price_amount?: string
  currency?: string
  auto_pricing?: boolean
  is_active?: boolean
  sort_order?: number
}

export interface StaticIPRepriceInput {
  connection_id: number
  product_line_id?: number
}

export interface StaticIPRepriceRenewPlanItem {
  renew_plan_id: number
  provider_plan_id: string
  name: string
  duration_days: number
  upstream_price: string
  old_price: string
  new_price: string
  price_changed: boolean
}

export interface StaticIPRepricePrimaryItem extends StaticIPSpecDisplay {
  route_id: number
  local_sku_id: number
  local_product_id: number
  product_line_id: number
  product_line_code: string
  sku_code: string
  duration_days?: number
  renew_spec_key: string
  priority: number
  upstream_price: string
  upstream_currency: string
  local_cost: string
  old_local_price: string
  new_local_price: string
  price_changed: boolean
  margin_amount: string
  margin_percent: string
  profit_per_30d?: string
  discount_rate?: string
  margin_warning: boolean
  renew_plans: StaticIPRepriceRenewPlanItem[]
}

export interface StaticIPRepriceBackupMarginItem extends StaticIPSpecDisplay {
  route_id: number
  local_sku_id: number
  local_product_id: number
  product_line_id: number
  product_line_code: string
  sku_code: string
  duration_days?: number
  renew_spec_key: string
  priority: number
  route_status: string
  pricing_mode: string
  impact_type: 'backup_route' | 'fixed_price' | string
  primary_connection_id?: number
  upstream_price: string
  upstream_currency: string
  local_cost: string
  local_retail_price: string
  margin_amount: string
  margin_percent: string
  profit_per_30d?: string
  margin_warning: boolean
  negative_margin: boolean
  will_pause: boolean
}

export interface StaticIPRepriceSummary {
  total_routes: number
  primary_item_count: number
  primary_price_changed: number
  renew_plan_count: number
  renew_plan_price_changed: number
  backup_margin_item_count: number
  margin_warning_count: number
  negative_margin_count: number
  will_pause_count: number
}

export interface StaticIPRepricePreviewResult {
  connection_id: number
  connection_name: string
  exchange_rate: string
  price_markup_percent: string
  price_rounding_mode: string
  min_margin_percent: string
  min_profit_per_30d?: string
  duration_discounts?: Record<string, string>
  summary: StaticIPRepriceSummary
  primary_items: StaticIPRepricePrimaryItem[]
  backup_margin_items: StaticIPRepriceBackupMarginItem[]
}

export interface StaticIPRepriceApplyResult {
  connection_id: number
  connection_name: string
  updated_skus: number
  updated_renew_plans: number
  paused_routes: number
  paused_route_ids: number[]
  margin_warning_count: number
  summary: StaticIPRepriceSummary
}

export const staticIpSupplyAPI = {
  listProductLines: (silentStatuses?: number[]) =>
    api.get('/admin/static-ips/lines', silentStatuses ? { silentStatuses } : undefined),
  createProductLine: (data: CreateStaticIPProductLinePayload) =>
    api.post('/admin/static-ips/lines', data),
  updateProductLine: (id: number, data: UpdateStaticIPProductLinePayload) =>
    api.put(`/admin/static-ips/lines/${id}`, data),

  getHotCountries: (silentStatuses?: number[]) =>
    api.get('/admin/static-ips/hot-countries', silentStatuses ? { silentStatuses } : undefined),
  saveHotCountries: (countries: string[]) =>
    api.put('/admin/static-ips/hot-countries', { countries }),

  listRoutes: (params?: Record<string, unknown>, silentStatuses?: number[]) =>
    api.get('/admin/static-ips/routes', { params, silentStatuses }),
  updateRoute: (id: number, data: UpdateStaticIPRoutePayload) =>
    api.put(`/admin/static-ips/routes/${id}`, data),
  resetRouteCircuit: (id: number) =>
    api.post(`/admin/static-ips/routes/${id}/reset-circuit`, {}),

  syncOffers: (data: SyncStaticIPOffersPayload) =>
    api.post('/admin/static-ips/offers/sync', data),

  previewReprice: (data: StaticIPRepriceInput) =>
    api.post('/admin/static-ips/reprice/preview', data),
  applyReprice: (data: StaticIPRepriceInput) =>
    api.post('/admin/static-ips/reprice/apply', data),

  listRenewPlans: (params?: Record<string, unknown>, silentStatuses?: number[]) =>
    api.get('/admin/static-ips/supply/renew-plans', { params, silentStatuses }),
  createRenewPlan: (data: CreateStaticIPSupplyRenewPlanPayload) =>
    api.post('/admin/static-ips/supply/renew-plans', data),
  updateRenewPlan: (id: number, data: UpdateStaticIPSupplyRenewPlanPayload) =>
    api.put(`/admin/static-ips/supply/renew-plans/${id}`, data),

  listConnections: (params?: Record<string, unknown>, silentStatuses?: number[]) =>
    api.get('/admin/site-connections', { params, silentStatuses }),
}
