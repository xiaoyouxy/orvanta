import { userApi } from './client'
import type { ApiResponse } from './client'
import { getAffiliateCode, getAffiliateVisitorKey } from '../utils/affiliate'
import {
    buildStaticIPBandwidthChangeOrderPayload,
    buildStaticIPRenewOrderPayload,
} from '../utils/staticIp'
import type {
    CreateStaticIPRenewOrderPayload,
    StaticIPCapabilities,
    StaticIPInstanceData,
    StaticIPPendingOperationStatus,
    StaticIPPorts,
    StaticIPRenewOrderData,
    StaticIPListParams,
    StaticIPSourceType,
} from './types'

export type {
    StaticIPCapabilities,
    StaticIPInstanceData,
    StaticIPPendingOperationStatus,
    StaticIPPorts,
    StaticIPSourceType,
}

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
    duration_reference_price?: string | null
    duration_discount_rate?: string | null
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
    renew_cutoff_minutes?: number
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

export interface StaticIPBandwidthChangeQuoteData {
    instance_id: number
    connection_id: number
    current_mbps: number
    target_mbps: number
    step_mbps: number
    steps: number
    next_spec_key: string
    remaining_days: number
    price_amount: string
    currency: string
}

export interface StaticIPBandwidthChangeOrderData {
    order_id: number
    order_no: string
    operation_id: number
    instance_id: number
    connection_id: number
    current_mbps: number
    target_mbps: number
    step_mbps: number
    steps: number
    next_spec_key: string
    remaining_days: number
    total_amount: string
    currency: string
    status: string
    expires_at?: string | null
}

export interface StaticIPBandwidthChangeReceiptItem {
    instance_id?: number
    external_instance_id?: string
    host?: string
    exit_ip?: string
    port?: string
    previous_mbps?: number
    new_mbps?: number
    previous_spec_key?: string
    next_spec_key?: string
    status?: string
}

export interface StaticIPBandwidthChangeReceipt {
    operation_id?: number
    local_order_id?: number
    local_order_no?: string
    procurement_order_id?: number
    upstream_order_no?: string
    connection_id?: number
    instance_id?: number
    external_instance_id?: string
    previous_mbps?: number
    target_mbps?: number
    previous_spec_key?: string
    next_spec_key?: string
    completed_at?: string
    instances?: StaticIPBandwidthChangeReceiptItem[]
}

export type StaticIPInstanceViewData = StaticIPInstanceData & {
    can_change_bandwidth?: boolean
    bandwidth_step_mbps?: number
    bandwidth_options?: number[]
}

export const getPublicStaticIPCatalog = (): Promise<{ data: ApiResponse<PublicStaticIPCatalogData> }> =>
    userApi.get('/public/static-ips/catalog')

export const updateUserStaticIPNote = (
    id: number,
    userNote: string,
): Promise<{ data: ApiResponse<StaticIPInstanceViewData> }> =>
    userApi.patch(`/static-ips/${id}/note`, { user_note: userNote })

export const staticIPAPI = {
    getPublicCatalog: getPublicStaticIPCatalog,
    updateNote: updateUserStaticIPNote,
    list: (params?: StaticIPListParams): Promise<{ data: ApiResponse<StaticIPInstanceViewData[]> }> =>
        userApi.get('/static-ips', { params }),
    summary: (): Promise<{ data: ApiResponse<StaticIPSummaryData> }> =>
        userApi.get('/static-ips/summary'),
    detail: (id: number): Promise<{ data: ApiResponse<StaticIPInstanceViewData> }> =>
        userApi.get(`/static-ips/${id}`),
    sync: (id: number): Promise<{ data: ApiResponse<StaticIPInstanceViewData> }> =>
        userApi.post(`/static-ips/${id}/sync`),
    resetPassword: (id: number): Promise<{ data: ApiResponse<StaticIPInstanceViewData> }> =>
        userApi.post(`/static-ips/${id}/reset-password`),
    quoteBandwidthChange: (
        id: number,
        targetMbps: number,
    ): Promise<{ data: ApiResponse<StaticIPBandwidthChangeQuoteData> }> =>
        userApi.post(`/static-ips/${id}/change-bandwidth-quote`, { target_mbps: targetMbps }),
    createBandwidthChangeOrder: (
        id: number,
        targetMbps: number,
    ): Promise<{ data: ApiResponse<StaticIPBandwidthChangeOrderData> }> =>
        userApi.post(
            `/static-ips/${id}/change-bandwidth-orders`,
            buildStaticIPBandwidthChangeOrderPayload(targetMbps, {
                code: getAffiliateCode(),
                visitorKey: getAffiliateVisitorKey(),
            }),
        ),
    createRenewOrder: (
        payload: CreateStaticIPRenewOrderPayload,
    ): Promise<{ data: ApiResponse<StaticIPRenewOrderData> }> =>
        userApi.post(
            '/static-ips/renew-orders',
            buildStaticIPRenewOrderPayload(payload, {
                code: getAffiliateCode(),
                visitorKey: getAffiliateVisitorKey(),
            }),
        ),
}
