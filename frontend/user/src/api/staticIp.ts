import { userApi } from './client'
import type { ApiResponse } from './client'
import type {
    CreateStaticIPRenewOrderPayload,
    StaticIPCapabilities,
    StaticIPInstanceData,
    StaticIPRenewOrderData,
    StaticIPListParams,
} from './types'

export type { StaticIPCapabilities, StaticIPInstanceData }

export type StaticIPLocalizedText = Record<string, string>

export interface PublicStaticIPRegion {
    code: string
    name: StaticIPLocalizedText
    sort_order: number
}

export interface PublicStaticIPWholesaleTier {
    min_quantity: number
    unit_price: string
}

export interface PublicStaticIPSKUOption {
    local_product_id: number
    local_sku_id: number
    sku_code: string
    bandwidth_mbps: number
    duration_days: number
    unit_price: string
    original_price?: string | null
    member_price?: string | null
    monthly_avg_price: string
    available: boolean
    stock_status: string
    wholesale_tiers?: PublicStaticIPWholesaleTier[]
}

export interface PublicStaticIPCity {
    code: string
    name: StaticIPLocalizedText
    available: boolean
    stock_status: string
    min_monthly_price?: string | null
    sort_order: number
    skus: PublicStaticIPSKUOption[]
}

export interface PublicStaticIPCountry {
    code: string
    region_code: string
    name: StaticIPLocalizedText
    is_hot: boolean
    available: boolean
    min_monthly_price?: string | null
    sort_order: number
    cities: PublicStaticIPCity[]
}

export interface PublicStaticIPProductLine {
    id: number
    code: string
    local_product_id: number
    proxy_category: string
    name: StaticIPLocalizedText
    description?: StaticIPLocalizedText
    capability_contract: Record<string, unknown>
    purchase_type: string
    min_purchase_quantity: number
    max_purchase_quantity: number
    sort_order: number
    countries: PublicStaticIPCountry[]
}

export interface PublicStaticIPCatalogData {
    currency: string
    hot_countries: string[]
    regions: PublicStaticIPRegion[]
    product_lines: PublicStaticIPProductLine[]
}

export interface StaticIPSummaryData {
    total: number
    active: number
    expiring_soon: number
    expired: number
    provisioning: number
    failed: number
    released: number
}

export const getPublicStaticIPCatalog = (): Promise<{ data: ApiResponse<PublicStaticIPCatalogData> }> =>
    userApi.get('/public/static-ips/catalog')

export const staticIPAPI = {
    getPublicCatalog: getPublicStaticIPCatalog,
    list: (params?: StaticIPListParams): Promise<{ data: ApiResponse<StaticIPInstanceData[]> }> =>
        userApi.get('/static-ips', { params }),
    summary: (): Promise<{ data: ApiResponse<StaticIPSummaryData> }> =>
        userApi.get('/static-ips/summary'),
    detail: (id: number): Promise<{ data: ApiResponse<StaticIPInstanceData> }> =>
        userApi.get(`/static-ips/${id}`),
    sync: (id: number): Promise<{ data: ApiResponse<StaticIPInstanceData> }> =>
        userApi.post(`/static-ips/${id}/sync`),
    resetPassword: (id: number): Promise<{ data: ApiResponse<StaticIPInstanceData> }> =>
        userApi.post(`/static-ips/${id}/reset-password`),
    createRenewOrder: (
        payload: CreateStaticIPRenewOrderPayload,
    ): Promise<{ data: ApiResponse<StaticIPRenewOrderData> }> =>
        userApi.post('/static-ips/renew-orders', payload),
}
