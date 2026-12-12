import type {
    CreateStaticIPRenewOrderPayload,
    StaticIPCapabilities,
    StaticIPDeliveryItem,
    StaticIPInstanceData,
    StaticIPPendingOperationStatus,
    StaticIPPorts,
    StaticIPRenewPlanData,
    StaticIPRenewReceipt,
    StaticIPSourceType,
    StaticIPStatus,
} from '../api/types'
import type {
    PublicStaticIPSKUOption,
    StaticIPBandwidthChangeReceipt,
} from '../api/staticIp'
import { resolveCityDisplayName, resolveCountryDisplayName } from './sku.ts'

export type ProxyFormat = 'colon' | 'http' | 'socks5'

export type ProxyCopyFormatMode = 'auto' | ProxyFormat

type DetectedProtocol = 'http' | 'socks5' | 'mixed' | 'unknown'

export type StaticIPBadgeVariant = 'success' | 'warning' | 'danger' | 'info' | 'neutral'

export type StaticIPExpiryState = 'expired' | 'expiring_soon' | 'active' | 'unknown'

export interface StaticIPExpiryCountdown {
    state: StaticIPExpiryState
    days: number
    hours: number
    minutes: number
}

export interface ParsedStaticIPDeliveryItem extends StaticIPDeliveryItem {
    previous_mbps?: number
}

export interface ParsedStaticIPDelivery {
    action: 'purchase' | 'renew' | 'change_bandwidth'
    sourceType?: StaticIPSourceType
    note?: string
    items: ParsedStaticIPDeliveryItem[]
    renewReceipt: StaticIPRenewReceipt | null
    changeBandwidthReceipt: StaticIPBandwidthChangeReceipt | null
}

export interface ProxyEndpointLike {
    host?: string | null
    exit_ip?: string | null
    port?: string | number | null
    ports?: StaticIPPorts | null
    auth_mode?: string | null
    isp_name?: string | null
    username?: string | null
    password?: string | null
    status?: string | null
}

export interface StaticIPPortEntry {
    protocol: 'http' | 'https' | 'socks5'
    label: 'HTTP' | 'HTTPS' | 'SOCKS5'
    port: string
}

export type BatchRenewIneligibleReason =
    | 'empty'
    | 'not_renewable'
    | 'mixed_source'
    | 'single_renew_only'
    | 'batch_limit_exceeded'
    | 'mixed_connection'
    | 'mixed_manual_template'
    | 'manual_custom_plans'
    | 'no_common_plan'

export interface BatchRenewEligibility {
    eligible: boolean
    reason?: BatchRenewIneligibleReason
    sourceType?: StaticIPSourceType
    connectionId?: number
    manualTemplateId?: number
    maxBatchSize?: number
    commonPlans: StaticIPRenewPlanData[]
}

export type StaticIPPendingOperationState =
    | 'none'
    | 'pending_payment'
    | 'awaiting_manual_fulfillment'
    | 'processing'

export type StaticIPRenewDisabledReason =
    | 'operation_pending_payment'
    | 'operation_manual_processing'
    | 'operation_pending'
    | 'instance_released'
    | 'instance_expired'
    | 'renew_cutoff_passed'
    | 'renew_disabled'
    | null

export type StaticIPPostPaymentBannerState =
    | 'syncing'
    | 'synced'
    | 'manual_awaiting_fulfillment'
    | null

export interface StaticIPPostPaymentPollEvaluation {
    settled: boolean
    nextState: StaticIPPostPaymentBannerState
}

export type StaticIPCapabilityKey = keyof StaticIPCapabilities

const EXPIRING_SOON_WINDOW_MS = 7 * 24 * 60 * 60 * 1000

const CAPABILITY_ORDER: readonly StaticIPCapabilityKey[] = [
    'supports_renew',
    'supports_change_password',
    'supports_change_bandwidth',
    'supports_replace_ip',
    'supports_per_ip_whitelist',
    'supports_cancel_order',
    'supports_catalog_sync',
    'supports_webhook',
    'idempotent_on_req_order_no',
] as const

export const USER_FACING_CAPABILITY_KEYS: readonly StaticIPCapabilityKey[] = [
    'supports_renew',
    'supports_change_password',
    'supports_change_bandwidth',
    'supports_replace_ip',
    'supports_per_ip_whitelist',
] as const

export const STATIC_IP_STATUS_VARIANT_MAP: Record<StaticIPStatus, StaticIPBadgeVariant> = {
    provisioning: 'info',
    active: 'success',
    expiring_soon: 'warning',
    expired: 'danger',
    failed: 'danger',
    released: 'neutral',
}

function cleanStr(value: unknown): string {
    if (value === null || value === undefined) return ''
    return String(value).trim()
}

function formatUrlHostPort(host: string, port: string): string {
    const normalizedHost = host.includes(':') && !host.startsWith('[') ? `[${host}]` : host
    return port ? `${normalizedHost}:${port}` : normalizedHost
}

function detectInstanceProtocol(protocol?: string | null): DetectedProtocol {
    const normalized = cleanStr(protocol).toLowerCase()
    if (!normalized) return 'unknown'
    const hasSocks = normalized.includes('socks')
    const hasHttp = normalized.includes('http')
    if (hasSocks && hasHttp) return 'mixed'
    if (hasSocks) return 'socks5'
    if (hasHttp) return 'http'
    return 'unknown'
}

export function normalizeStaticIPPorts(raw: unknown): StaticIPPorts | undefined {
    if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return undefined
    const record = raw as Record<string, unknown>
    const http = cleanStr(record.http)
    const https = cleanStr(record.https)
    const socks5 = cleanStr(record.socks5)
    const normalized: StaticIPPorts = {}
    if (http && http !== '0') normalized.http = http
    if (https && https !== '0') normalized.https = https
    if (socks5 && socks5 !== '0') normalized.socks5 = socks5
    return Object.keys(normalized).length > 0 ? normalized : undefined
}

export function getAvailableStaticIPPorts(ports?: StaticIPPorts | null): StaticIPPortEntry[] {
    const normalized = normalizeStaticIPPorts(ports)
    if (!normalized) return []
    const entries: StaticIPPortEntry[] = []
    if (normalized.http) entries.push({ protocol: 'http', label: 'HTTP', port: normalized.http })
    if (normalized.https) entries.push({ protocol: 'https', label: 'HTTPS', port: normalized.https })
    if (normalized.socks5) entries.push({ protocol: 'socks5', label: 'SOCKS5', port: normalized.socks5 })
    return entries
}

export function resolvePortForFormat(
    item: Pick<ProxyEndpointLike, 'port' | 'ports'> | null | undefined,
    format: ProxyFormat,
): string {
    if (!item) return ''
    const fallback = cleanStr(item.port)
    const ports = normalizeStaticIPPorts(item.ports)
    if (format === 'http') {
        return ports?.http || fallback
    }
    if (format === 'socks5') {
        return ports?.socks5 || fallback
    }
    return fallback
}

export function resolveInstanceProxyFormat(mode: ProxyCopyFormatMode, protocol?: string | null): ProxyFormat {
    if (mode !== 'auto') return mode
    const detected = detectInstanceProtocol(protocol)
    if (detected === 'socks5') return 'socks5'
    if (detected === 'http') return 'http'
    return 'colon'
}

export function isProxyFormatProtocolMismatch(
    mode: ProxyCopyFormatMode,
    protocol?: string | null,
    ports?: StaticIPPorts | null,
): boolean {
    if (mode !== 'http' && mode !== 'socks5') return false
    const normalizedPorts = normalizeStaticIPPorts(ports)
    if (mode === 'http' && normalizedPorts?.http) return false
    if (mode === 'socks5' && normalizedPorts?.socks5) return false
    const detected = detectInstanceProtocol(protocol)
    return (mode === 'http' && detected === 'socks5') || (mode === 'socks5' && detected === 'http')
}

export function isStaticIPReleased(status?: string | null): boolean {
    return cleanStr(status) === 'released'
}

export function formatStaticIPHostPort(item: {
    host?: string | null
    exit_ip?: string | null
    port?: string | number | null
    status?: string | null
} | null | undefined): string {
    if (!item || isStaticIPReleased(item.status)) return ''
    const host = cleanStr(item.host) || cleanStr(item.exit_ip)
    if (!host) return ''
    const port = cleanStr(item.port)
    return port ? `${host}:${port}` : host
}

export function formatProxyString(item: ProxyEndpointLike | null | undefined, format: ProxyFormat): string {
    if (!item || isStaticIPReleased(item.status)) return ''
    const host = cleanStr(item.host) || cleanStr(item.exit_ip)
    if (!host) return ''
    const port = resolvePortForFormat(item, format)
    const username = cleanStr(item.username)
    const password = cleanStr(item.password)

    if (format === 'colon') {
        if (username || password) {
            return `${host}:${port}:${username}:${password}`
        }
        return port ? `${host}:${port}` : host
    }

    const hostPort = formatUrlHostPort(host, port)
    const scheme = `${format}://`
    if (username && password) {
        return `${scheme}${encodeURIComponent(username)}:${encodeURIComponent(password)}@${hostPort}`
    }
    if (username) {
        return `${scheme}${encodeURIComponent(username)}@${hostPort}`
    }
    if (password) {
        return `${scheme}:${encodeURIComponent(password)}@${hostPort}`
    }
    return `${scheme}${hostPort}`
}

export function maskProxyString(item: ProxyEndpointLike | null | undefined, format: ProxyFormat): string {
    if (!item || isStaticIPReleased(item.status)) return ''
    const password = cleanStr(item.password)
    if (!password) {
        return formatProxyString(item, format)
    }
    const host = cleanStr(item.host) || cleanStr(item.exit_ip)
    if (!host) return ''
    const port = resolvePortForFormat(item, format)
    const username = cleanStr(item.username)
    const mask = '••••••••'

    if (format === 'colon') {
        return `${host}:${port}:${username}:${mask}`
    }
    const hostPort = formatUrlHostPort(host, port)
    const scheme = `${format}://`
    if (username) {
        return `${scheme}${encodeURIComponent(username)}:${mask}@${hostPort}`
    }
    return `${scheme}:${mask}@${hostPort}`
}

function normalizeDeliveryItem(raw: unknown): ParsedStaticIPDeliveryItem | null {
    if (!raw || typeof raw !== 'object') return null
    const obj = raw as Record<string, unknown>
    const externalId = cleanStr(obj.external_instance_id)
    const host = cleanStr(obj.host)
    const exitIp = cleanStr(obj.exit_ip)
    const status = cleanStr(obj.status)
    const instanceId = typeof obj.instance_id === 'number' && Number.isFinite(obj.instance_id)
        ? obj.instance_id
        : undefined
    if (!externalId && !host && !exitIp && !instanceId && status !== 'released') return null

    const mbps = typeof obj.mbps === 'number' && Number.isFinite(obj.mbps)
        ? obj.mbps
        : Number(obj.mbps) || 0
    const rawPrevMbps = typeof obj.previous_mbps === 'number' && Number.isFinite(obj.previous_mbps)
        ? obj.previous_mbps
        : Number(obj.previous_mbps) || 0

    return {
        instance_id: instanceId,
        external_instance_id: externalId,
        proxy_type: cleanStr(obj.proxy_type) || undefined,
        area_code: cleanStr(obj.area_code) || undefined,
        country_code: cleanStr(obj.country_code) || undefined,
        country_name: cleanStr(obj.country_name) || undefined,
        city_code: cleanStr(obj.city_code) || undefined,
        city_name: cleanStr(obj.city_name) || undefined,
        host: host || undefined,
        exit_ip: exitIp || undefined,
        port: cleanStr(obj.port) || undefined,
        ports: normalizeStaticIPPorts(obj.ports),
        username: cleanStr(obj.username) || undefined,
        password: cleanStr(obj.password) || undefined,
        protocol: cleanStr(obj.protocol) || undefined,
        auth_mode: cleanStr(obj.auth_mode) || undefined,
        isp_name: cleanStr(obj.isp_name) || undefined,
        status: status || undefined,
        mbps,
        previous_mbps: rawPrevMbps > 0 ? rawPrevMbps : undefined,
        activated_at: cleanStr(obj.activated_at) || null,
        expire_at: cleanStr(obj.expire_at) || null,
        previous_expire_at: cleanStr(obj.previous_expire_at) || null,
    }
}

export function parseStaticIPDelivery(fulfillment: unknown): ParsedStaticIPDelivery | null {
    if (!fulfillment || typeof fulfillment !== 'object') return null
    const record = fulfillment as Record<string, unknown>
    const rawData = (record.delivery_data && typeof record.delivery_data === 'object')
        ? (record.delivery_data as Record<string, unknown>)
        : (record.logistics && typeof record.logistics === 'object')
            ? (record.logistics as Record<string, unknown>)
            : null
    if (!rawData || cleanStr(rawData.schema) !== 'static_ip_v1') {
        return null
    }

    const rawAction = cleanStr(rawData.action)
    const changeBandwidthReceipt = rawData.change_bandwidth_receipt && typeof rawData.change_bandwidth_receipt === 'object'
        ? (rawData.change_bandwidth_receipt as StaticIPBandwidthChangeReceipt)
        : null
    const action: 'purchase' | 'renew' | 'change_bandwidth' =
        rawAction === 'change_bandwidth' || changeBandwidthReceipt
            ? 'change_bandwidth'
            : rawAction === 'renew'
                ? 'renew'
                : 'purchase'
    const rawItems = Array.isArray(rawData.items) ? rawData.items : []
    const items = rawItems
        .map(normalizeDeliveryItem)
        .filter((item): item is ParsedStaticIPDeliveryItem => item !== null)
    const renewReceipt = rawData.renew_receipt && typeof rawData.renew_receipt === 'object'
        ? (rawData.renew_receipt as StaticIPRenewReceipt)
        : null
    const rawSourceType = cleanStr(rawData.source_type).toLowerCase()
    const sourceType: StaticIPSourceType | undefined = rawSourceType === 'manual'
        ? 'manual'
        : rawSourceType === 'upstream'
            ? 'upstream'
            : undefined
    const note = cleanStr(rawData.note) || undefined

    return {
        action,
        ...(sourceType ? { sourceType } : {}),
        ...(note ? { note } : {}),
        items,
        renewReceipt,
        changeBandwidthReceipt,
    }
}

export function isStaticIPFulfillment(fulfillment: unknown): boolean {
    return parseStaticIPDelivery(fulfillment) !== null
}

function hasStaticIPSpecFields(specValues: unknown): boolean {
    if (!specValues || typeof specValues !== 'object') return false
    const record = specValues as Record<string, unknown>
    if (record.renew_spec_key) return true
    if (record.proxy_type || record.area_code) return true
    return Boolean(record.country_code && record.city_code && record.duration_days)
}

export function isStaticIPOrderItem(item: any): boolean {
    const snapshot = item?.sku_snapshot
    if (!snapshot || typeof snapshot !== 'object') return false
    if (snapshot.action === 'change_bandwidth' || snapshot.action === 'renew') return true
    if (snapshot.instance_id && snapshot.next_spec_key) return true
    if (snapshot.renew_plan_id || Array.isArray(snapshot.target_instance_ids)) return true
    return hasStaticIPSpecFields(snapshot.spec_values)
}

export function isStaticIPCartItem(
    item: { productRoute?: string | null; skuSpecValues?: Record<string, any> | null } | null | undefined,
): boolean {
    if (!item) return false
    if (cleanStr(item.productRoute) === '/static-ips/buy') return true
    return hasStaticIPSpecFields(item.skuSpecValues)
}

export function hasStaticIPCartItems(
    items: ReadonlyArray<{ productRoute?: string | null; skuSpecValues?: Record<string, any> | null }> | null | undefined,
): boolean {
    return Array.isArray(items) && items.some(isStaticIPCartItem)
}

export type StaticIPWalletConfirmPlan =
    | { required: false }
    | { required: true; mode: 'wallet_only' | 'wallet_and_online' }

export function resolveStaticIPWalletConfirmPlan(input: {
    isStaticIP: boolean
    isAuthenticated: boolean
    useBalance: boolean
    walletPaidCents: number
    onlinePayCents: number
}): StaticIPWalletConfirmPlan {
    if (!input.isStaticIP || !input.isAuthenticated || !input.useBalance || !(input.walletPaidCents > 0)) {
        return { required: false }
    }
    return {
        required: true,
        mode: input.onlinePayCents > 0 ? 'wallet_and_online' : 'wallet_only',
    }
}

export interface StaticIPWalletConfirmDialogOptions {
    title: string
    message: string
    confirmText: string
    cancelText: string
}

export function buildStaticIPWalletConfirmOptions(input: {
    t: (key: string, params?: Record<string, unknown>) => string
    mode: 'wallet_only' | 'wallet_and_online'
    walletAmount: string
    onlineAmount: string
    totalAmount: string
}): StaticIPWalletConfirmDialogOptions {
    const { t, mode, walletAmount, onlineAmount, totalAmount } = input
    return {
        title: t('staticIpBuy.walletConfirm.title'),
        message: mode === 'wallet_and_online'
            ? t('staticIpBuy.walletConfirm.mixedMessage', {
                walletAmount,
                onlineAmount,
                totalAmount,
            })
            : t('staticIpBuy.walletConfirm.walletOnlyMessage', {
                walletAmount,
                totalAmount,
            }),
        confirmText: t('staticIpBuy.walletConfirm.confirmButton'),
        cancelText: t('common.cancel'),
    }
}

export function isStaticIPFulfillmentContext(fulfillment: unknown, items?: any[]): boolean {
    if (isStaticIPFulfillment(fulfillment)) return true
    return Array.isArray(items) && items.some(isStaticIPOrderItem)
}

export function isStaticIPOrderRecord(order: any, extraItems?: any[]): boolean {
    if (!order || typeof order !== 'object') return false
    if (isStaticIPFulfillment(order.fulfillment)) return true
    if (Array.isArray(order.children)) {
        if (order.children.some((child: any) => isStaticIPFulfillment(child?.fulfillment))) return true
        if (order.children.some((child: any) => Array.isArray(child?.items) && child.items.some(isStaticIPOrderItem))) {
            return true
        }
    }
    if (Array.isArray(order.items) && order.items.some(isStaticIPOrderItem)) return true
    return Array.isArray(extraItems) && extraItems.some(isStaticIPOrderItem)
}

export function formatExpiryCountdown(
    expireAt: string | null | undefined,
    nowMs: number = Date.now(),
): StaticIPExpiryCountdown {
    const raw = cleanStr(expireAt)
    if (!raw) {
        return { state: 'unknown', days: 0, hours: 0, minutes: 0 }
    }
    const expireMs = Date.parse(raw)
    if (Number.isNaN(expireMs)) {
        return { state: 'unknown', days: 0, hours: 0, minutes: 0 }
    }
    const diffMs = expireMs - nowMs
    if (diffMs <= 0) {
        return { state: 'expired', days: 0, hours: 0, minutes: 0 }
    }
    const totalMinutes = Math.floor(diffMs / 60_000)
    const days = Math.floor(totalMinutes / (60 * 24))
    const hours = Math.floor((totalMinutes % (60 * 24)) / 60)
    const minutes = totalMinutes % 60
    const state: StaticIPExpiryState = diffMs <= EXPIRING_SOON_WINDOW_MS ? 'expiring_soon' : 'active'
    return { state, days, hours, minutes }
}

export function getStaticIPStatusVariant(status?: string | null): StaticIPBadgeVariant {
    const normalized = cleanStr(status) as StaticIPStatus
    return STATIC_IP_STATUS_VARIANT_MAP[normalized] || 'neutral'
}

export function getStaticIPSourceType(
    inst: Pick<StaticIPInstanceData, 'source_type'> | null | undefined,
): StaticIPSourceType {
    return cleanStr(inst?.source_type).toLowerCase() === 'manual' ? 'manual' : 'upstream'
}

export function isManualStaticIP(
    inst: Pick<StaticIPInstanceData, 'source_type'> | null | undefined,
): boolean {
    return getStaticIPSourceType(inst) === 'manual'
}

export function resolveStaticIPPendingOperationState(
    inst: {
        source_type?: StaticIPSourceType | string | null
        pending_operation_id?: number | null
        pending_operation_status?: StaticIPPendingOperationStatus | null
    } | null | undefined,
): StaticIPPendingOperationState {
    if (!inst) return 'none'
    if (inst.pending_operation_id !== undefined && inst.pending_operation_id !== null && Number(inst.pending_operation_id) <= 0) {
        return 'none'
    }
    const status = cleanStr(inst.pending_operation_status).toLowerCase()
    if (status === 'pending') {
        return 'pending_payment'
    }
    if (status === 'paid') {
        return isManualStaticIP(inst as Pick<StaticIPInstanceData, 'source_type'>)
            ? 'awaiting_manual_fulfillment'
            : 'processing'
    }
    if (Number(inst.pending_operation_id ?? 0) > 0) {
        return 'processing'
    }
    return 'none'
}

export function isManualRenewalAwaitingFulfillment(
    inst: {
        source_type?: StaticIPSourceType | string | null
        pending_operation_id?: number | null
        pending_operation_status?: StaticIPPendingOperationStatus | null
    } | null | undefined,
): boolean {
    return resolveStaticIPPendingOperationState(inst) === 'awaiting_manual_fulfillment'
}

export function resolveStaticIPRenewCutoffHours(
    inst: {
        capabilities?: Partial<StaticIPCapabilities> | null
    } | null | undefined,
): number {
    const minutes = Math.trunc(Number(inst?.capabilities?.renew_cutoff_minutes ?? 0))
    if (!Number.isFinite(minutes) || minutes <= 0) return 0
    return Math.ceil(minutes / 60)
}

export function resolveStaticIPRenewDisabledReason(
    inst: {
        source_type?: StaticIPSourceType | string | null
        status?: string | null
        can_renew?: boolean
        renew_disabled_reason?: string | null
        expire_at?: string | null
        renew_cutoff_at?: string | null
        pending_operation_id?: number | null
        pending_operation_status?: StaticIPPendingOperationStatus | null
        renew_plans?: ReadonlyArray<{ id: number }> | null
        capabilities?: Partial<StaticIPCapabilities> | null
    } | null | undefined,
    nowMs: number = Date.now(),
): StaticIPRenewDisabledReason {
    if (!inst) return 'renew_disabled'
    const status = cleanStr(inst.status)
    if (status === 'released') return 'instance_released'

    const pendingState = resolveStaticIPPendingOperationState(inst)
    if (pendingState === 'awaiting_manual_fulfillment') return 'operation_manual_processing'
    if (pendingState === 'pending_payment') return 'operation_pending_payment'
    if (pendingState === 'processing') return 'operation_pending'

    const explicitReason = cleanStr(inst.renew_disabled_reason).toLowerCase()
    if (
        explicitReason === 'renew_cutoff_passed'
        || explicitReason === 'instance_expired'
        || explicitReason === 'renew_disabled'
        || explicitReason === 'operation_pending'
    ) {
        return explicitReason
    }

    const isManual = isManualStaticIP(inst as Pick<StaticIPInstanceData, 'source_type'>)
    const caps = inst.capabilities ?? {}
    const blocksExpiredRenew = isManual || caps.supports_expired_renew === false
    const expireRaw = cleanStr(inst.expire_at)
    const expireMs = expireRaw ? Date.parse(expireRaw) : Number.NaN
    const isExpiredByClock = !Number.isNaN(expireMs) && expireMs <= nowMs
    if (blocksExpiredRenew && (status === 'expired' || isExpiredByClock)) {
        return 'instance_expired'
    }

    let cutoffMs: number | null = null
    const directCutoff = cleanStr(inst.renew_cutoff_at)
    if (directCutoff) {
        const parsed = Date.parse(directCutoff)
        if (!Number.isNaN(parsed)) cutoffMs = parsed
    }
    if (cutoffMs === null) {
        const cutoffMinutes = Math.trunc(Number(caps.renew_cutoff_minutes ?? 0))
        if (!Number.isNaN(expireMs) && cutoffMinutes > 0) {
            cutoffMs = expireMs - cutoffMinutes * 60_000
        }
    }
    if (cutoffMs !== null && cutoffMs <= nowMs) {
        return 'renew_cutoff_passed'
    }

    if (
        !inst.can_renew
        || !caps.supports_renew
        || !isStaticIPStatusRenewable(status)
        || !Array.isArray(inst.renew_plans)
        || inst.renew_plans.length === 0
    ) {
        return 'renew_disabled'
    }

    return null
}

export function resolveSingleRenewPlans(
    inst: Pick<StaticIPInstanceData, 'renew_plans'> | null | undefined,
): StaticIPRenewPlanData[] {
    if (!inst || !Array.isArray(inst.renew_plans) || inst.renew_plans.length === 0) {
        return []
    }
    const planMap = new Map<number, StaticIPRenewPlanData>()
    for (const plan of inst.renew_plans) {
        if (!planMap.has(plan.id)) {
            planMap.set(plan.id, plan)
        }
    }
    return Array.from(planMap.values()).sort(
        (a, b) => (a.sort_order - b.sort_order) || (a.id - b.id),
    )
}

export function isStaticIPStatusRenewable(status?: string | null): boolean {
    const normalized = cleanStr(status)
    return normalized !== 'failed' && normalized !== 'released'
}

export function isInstanceRenewable(
    instance: Pick<
        StaticIPInstanceData,
        'source_type' | 'can_renew' | 'capabilities' | 'status' | 'renew_plans' | 'pending_operation_id' | 'pending_operation_status'
    >,
): boolean {
    if (resolveStaticIPPendingOperationState(instance) !== 'none') {
        return false
    }
    const status = cleanStr(instance.status)
    if (!isStaticIPStatusRenewable(status)) {
        return false
    }
    if (status === 'expired' && (isManualStaticIP(instance) || instance.capabilities?.supports_expired_renew === false)) {
        return false
    }
    return Boolean(
        instance.can_renew
        && instance.capabilities?.supports_renew
        && Array.isArray(instance.renew_plans)
        && instance.renew_plans.length > 0,
    )
}

type BatchRenewCandidate = Pick<
    StaticIPInstanceData,
    | 'source_type'
    | 'manual_template_id'
    | 'has_custom_renew_plans'
    | 'connection_id'
    | 'can_renew'
    | 'capabilities'
    | 'status'
    | 'renew_plans'
    | 'pending_operation_id'
    | 'pending_operation_status'
>

function resolveMaxRenewBatchSize(
    inst: Pick<BatchRenewCandidate, 'capabilities'> | null | undefined,
): number {
    const raw = Math.trunc(Number(inst?.capabilities?.max_renew_batch_size ?? 0))
    return Number.isFinite(raw) && raw > 0 ? raw : 0
}

function isSingleRenewOnlyInstance(
    inst: Pick<BatchRenewCandidate, 'capabilities'> | null | undefined,
): boolean {
    return resolveMaxRenewBatchSize(inst) === 1
}

export function resolveBatchRenewEligibility(
    selectedInstances: ReadonlyArray<BatchRenewCandidate>,
): BatchRenewEligibility {
    if (!selectedInstances || selectedInstances.length === 0) {
        return { eligible: false, reason: 'empty', commonPlans: [] }
    }

    for (const inst of selectedInstances) {
        if (!isInstanceRenewable(inst)) {
            return { eligible: false, reason: 'not_renewable', commonPlans: [] }
        }
    }

    const firstSourceType = getStaticIPSourceType(selectedInstances[0]!)
    for (let i = 1; i < selectedInstances.length; i += 1) {
        if (getStaticIPSourceType(selectedInstances[i]!) !== firstSourceType) {
            return { eligible: false, reason: 'mixed_source', commonPlans: [] }
        }
    }

    if (selectedInstances.length > 1) {
        let minLimit = 0
        for (const inst of selectedInstances) {
            const limit = resolveMaxRenewBatchSize(inst)
            if (limit > 0 && (minLimit === 0 || limit < minLimit)) {
                minLimit = limit
            }
        }
        if (minLimit > 0 && selectedInstances.length > minLimit) {
            const sameConnection =
                firstSourceType === 'upstream'
                && selectedInstances.every((inst) => inst.connection_id === selectedInstances[0]!.connection_id)
            if (minLimit === 1) {
                return {
                    eligible: false,
                    reason: 'single_renew_only',
                    sourceType: firstSourceType,
                    ...(sameConnection ? { connectionId: selectedInstances[0]!.connection_id } : {}),
                    commonPlans: [],
                }
            }
            return {
                eligible: false,
                reason: 'batch_limit_exceeded',
                sourceType: firstSourceType,
                ...(sameConnection ? { connectionId: selectedInstances[0]!.connection_id } : {}),
                maxBatchSize: minLimit,
                commonPlans: [],
            }
        }
    }

    if (firstSourceType === 'manual') {
        for (const inst of selectedInstances) {
            if (inst.has_custom_renew_plans) {
                return {
                    eligible: false,
                    reason: 'manual_custom_plans',
                    sourceType: 'manual',
                    commonPlans: [],
                }
            }
        }
        const firstTemplateId = Math.trunc(Number(selectedInstances[0]!.manual_template_id ?? 0))
        if (firstTemplateId <= 0) {
            return {
                eligible: false,
                reason: 'mixed_manual_template',
                sourceType: 'manual',
                commonPlans: [],
            }
        }
        for (let i = 1; i < selectedInstances.length; i += 1) {
            const templateId = Math.trunc(Number(selectedInstances[i]!.manual_template_id ?? 0))
            if (templateId <= 0 || templateId !== firstTemplateId) {
                return {
                    eligible: false,
                    reason: 'mixed_manual_template',
                    sourceType: 'manual',
                    commonPlans: [],
                }
            }
        }

        const firstPlans = Array.isArray(selectedInstances[0]!.renew_plans) ? selectedInstances[0]!.renew_plans : []
        const planMap = new Map<number, StaticIPRenewPlanData>()
        for (const plan of firstPlans) {
            if (!planMap.has(plan.id)) {
                planMap.set(plan.id, plan)
            }
        }
        for (let i = 1; i < selectedInstances.length; i += 1) {
            const instPlans = Array.isArray(selectedInstances[i]!.renew_plans) ? selectedInstances[i]!.renew_plans : []
            const byId = new Map<number, StaticIPRenewPlanData>()
            for (const plan of instPlans) {
                if (!byId.has(plan.id)) byId.set(plan.id, plan)
            }
            for (const [planId, basePlan] of Array.from(planMap.entries())) {
                const candidate = byId.get(planId)
                if (
                    !candidate
                    || cleanStr(candidate.currency).toUpperCase() !== cleanStr(basePlan.currency).toUpperCase()
                    || cleanStr(candidate.price_amount) !== cleanStr(basePlan.price_amount)
                    || candidate.duration_days !== basePlan.duration_days
                ) {
                    planMap.delete(planId)
                }
            }
        }

        const commonPlans = Array.from(planMap.values()).sort(
            (a, b) => (a.sort_order - b.sort_order) || (a.id - b.id),
        )
        if (commonPlans.length === 0) {
            return {
                eligible: false,
                reason: 'no_common_plan',
                sourceType: 'manual',
                manualTemplateId: firstTemplateId,
                commonPlans: [],
            }
        }
        return {
            eligible: true,
            sourceType: 'manual',
            manualTemplateId: firstTemplateId,
            commonPlans,
        }
    }

    const firstConnectionId = selectedInstances[0]!.connection_id
    for (const inst of selectedInstances) {
        if (inst.connection_id !== firstConnectionId) {
            return { eligible: false, reason: 'mixed_connection', sourceType: 'upstream', commonPlans: [] }
        }
    }

    const firstPlans = Array.isArray(selectedInstances[0]!.renew_plans) ? selectedInstances[0]!.renew_plans : []
    const planMap = new Map<number, StaticIPRenewPlanData>()
    for (const plan of firstPlans) {
        if (!planMap.has(plan.id)) {
            planMap.set(plan.id, plan)
        }
    }

    for (let i = 1; i < selectedInstances.length; i += 1) {
        const instPlans = Array.isArray(selectedInstances[i]!.renew_plans) ? selectedInstances[i]!.renew_plans : []
        const byId = new Map<number, StaticIPRenewPlanData>()
        for (const plan of instPlans) {
            if (!byId.has(plan.id)) byId.set(plan.id, plan)
        }
        for (const [planId, basePlan] of Array.from(planMap.entries())) {
            const candidate = byId.get(planId)
            if (
                !candidate
                || cleanStr(candidate.currency).toUpperCase() !== cleanStr(basePlan.currency).toUpperCase()
            ) {
                planMap.delete(planId)
            }
        }
    }

    const commonPlans = Array.from(planMap.values()).sort(
        (a, b) => (a.sort_order - b.sort_order) || (a.id - b.id),
    )

    if (commonPlans.length === 0) {
        return {
            eligible: false,
            reason: 'no_common_plan',
            sourceType: 'upstream',
            connectionId: firstConnectionId,
            commonPlans: [],
        }
    }

    return {
        eligible: true,
        sourceType: 'upstream',
        connectionId: firstConnectionId,
        commonPlans,
    }
}

export function selectBatchRenewableGroup<T extends { id: number } & BatchRenewCandidate>(
    renewableCandidates: ReadonlyArray<T>,
    currentlySelected: ReadonlyArray<T> = [],
): number[] {
    if (!renewableCandidates || renewableCandidates.length === 0) return []
    const batchCapableCandidates = renewableCandidates.filter((item) => !isSingleRenewOnlyInstance(item))
    if (batchCapableCandidates.length === 0) return []
    const candidateIds = new Set(batchCapableCandidates.map((item) => item.id))
    const selectedRenewable = currentlySelected.filter((item) => candidateIds.has(item.id))
    const isBatchEligibleCandidate = (item: T) => {
        if (isManualStaticIP(item)) {
            return !item.has_custom_renew_plans && Math.trunc(Number(item.manual_template_id ?? 0)) > 0
        }
        return true
    }

    const anchor =
        selectedRenewable.find(isBatchEligibleCandidate)
        ?? selectedRenewable[0]
        ?? batchCapableCandidates.find(isBatchEligibleCandidate)
        ?? batchCapableCandidates[0]!

    if (isManualStaticIP(anchor)) {
        const templateId = Math.trunc(Number(anchor.manual_template_id ?? 0))
        if (anchor.has_custom_renew_plans || templateId <= 0) {
            return [anchor.id]
        }
        return batchCapableCandidates
            .filter(
                (item) =>
                    isManualStaticIP(item)
                    && !item.has_custom_renew_plans
                    && Math.trunc(Number(item.manual_template_id ?? 0)) === templateId,
            )
            .map((item) => item.id)
    }

    const group = batchCapableCandidates
        .filter((item) => !isManualStaticIP(item) && item.connection_id === anchor.connection_id)
        .map((item) => item.id)
    const anchorLimit = resolveMaxRenewBatchSize(anchor)
    return anchorLimit > 0 ? group.slice(0, anchorLimit) : group
}

export function evaluateStaticIPPostPaymentPoll(
    instances: ReadonlyArray<{
        source_type?: StaticIPSourceType | string | null
        pending_operation_id?: number | null
        pending_operation_status?: StaticIPPendingOperationStatus | null
        pending_operation_order_no?: string | null
    }>,
    fromOrderNo?: string | null,
): StaticIPPostPaymentPollEvaluation {
    const targetOrderNo = cleanStr(fromOrderNo)
    if (targetOrderNo) {
        const matching = instances.filter(
            (inst) => cleanStr(inst.pending_operation_order_no) === targetOrderNo && Number(inst.pending_operation_id ?? 0) > 0,
        )
        if (matching.length > 0) {
            if (matching.some((inst) => isManualRenewalAwaitingFulfillment(inst))) {
                return { settled: true, nextState: 'manual_awaiting_fulfillment' }
            }
            return { settled: false, nextState: 'syncing' }
        }
    }

    const awaitingManual = instances.some((inst) => isManualRenewalAwaitingFulfillment(inst))
    const hasBlockingPending = instances.some((inst) => {
        if (Number(inst.pending_operation_id ?? 0) <= 0 || isManualRenewalAwaitingFulfillment(inst)) {
            return false
        }
        const pendingOrderNo = cleanStr(inst.pending_operation_order_no)
        if (targetOrderNo && pendingOrderNo && pendingOrderNo !== targetOrderNo) {
            return false
        }
        return true
    })

    if (!targetOrderNo && awaitingManual) {
        return { settled: true, nextState: 'manual_awaiting_fulfillment' }
    }
    if (hasBlockingPending) {
        return { settled: false, nextState: 'syncing' }
    }
    if (awaitingManual && instances.some((inst) => isManualRenewalAwaitingFulfillment(inst) && !cleanStr(inst.pending_operation_order_no))) {
        return { settled: true, nextState: 'manual_awaiting_fulfillment' }
    }
    return { settled: true, nextState: 'synced' }
}

export function resolveStaticIPPostPaymentTimeoutState(
    instances: ReadonlyArray<{
        source_type?: StaticIPSourceType | string | null
        pending_operation_id?: number | null
        pending_operation_status?: StaticIPPendingOperationStatus | null
        pending_operation_order_no?: string | null
    }>,
    fromOrderNo?: string | null,
): StaticIPPostPaymentBannerState {
    const targetOrderNo = cleanStr(fromOrderNo)
    if (targetOrderNo) {
        const matchingManualPaid = instances.some(
            (inst) =>
                cleanStr(inst.pending_operation_order_no) === targetOrderNo
                && isManualRenewalAwaitingFulfillment(inst),
        )
        if (matchingManualPaid) {
            return 'manual_awaiting_fulfillment'
        }
    }
    const unattributedManualPaid = instances.some(
        (inst) => isManualRenewalAwaitingFulfillment(inst) && (!targetOrderNo || !cleanStr(inst.pending_operation_order_no)),
    )
    return unattributedManualPaid ? 'manual_awaiting_fulfillment' : null
}

export function getSupportedOperations(
    capabilities: Partial<StaticIPCapabilities> | null | undefined,
): StaticIPCapabilityKey[] {
    if (!capabilities || typeof capabilities !== 'object') return []
    return CAPABILITY_ORDER.filter((key) => capabilities[key] === true)
}

export function formatStaticIPRegion(
    item: {
        country_name?: string | null
        country_code?: string | null
        city_name?: string | null
        city_code?: string | null
        area_name?: string | null
        area_code?: string | null
    },
    locale: string,
): string {
    const country = resolveCountryDisplayName(item.country_code, item.country_name, locale)
    const city = resolveCityDisplayName(item.city_code, item.city_name, locale)
    const parts: string[] = []
    if (country) parts.push(country)
    if (city && city.toLowerCase() !== country.toLowerCase()) parts.push(city)
    if (parts.length > 0) return parts.join(' / ')
    return cleanStr(item.area_name) || cleanStr(item.area_code) || '-'
}

export const STATIC_IP_NOTE_MAX_LENGTH = 255

export interface NormalizedStaticIPNote {
    value: string
    runeCount: number
    valid: boolean
}

export function countUnicodeRunes(value: string | null | undefined): number {
    if (!value) return 0
    return Array.from(value).length
}

export function normalizeStaticIPNoteInput(raw: string | null | undefined): NormalizedStaticIPNote {
    const value = cleanStr(raw)
    const runeCount = countUnicodeRunes(value)
    return {
        value,
        runeCount,
        valid: runeCount <= STATIC_IP_NOTE_MAX_LENGTH,
    }
}

export function calculateRenewTotalAmount(unitPrice: string, quantity: number): string {
    const raw = cleanStr(unitPrice)
    if (!raw || !Number.isFinite(quantity) || quantity <= 0) return '0.00'
    const match = /^(\d+)(?:\.(\d+))?$/.exec(raw)
    if (!match) {
        const fallback = Number(raw) * quantity
        return Number.isFinite(fallback) ? fallback.toFixed(2) : '0.00'
    }
    const whole = match[1]!
    const frac = match[2] || ''
    const decimals = Math.max(2, frac.length)
    const paddedFrac = frac.padEnd(decimals, '0')
    const scaledUnit = BigInt(`${whole}${paddedFrac}`)
    const scaledTotal = scaledUnit * BigInt(Math.floor(quantity))
    const factor = BigInt(10) ** BigInt(decimals)
    const intPart = scaledTotal / factor
    const fracPart = (scaledTotal % factor).toString().padStart(decimals, '0')
    return `${intPart.toString()}.${fracPart}`
}

export interface StaticIPExportableItem extends ProxyEndpointLike {
    id?: number | string | null
    instance_id?: number | string | null
    external_instance_id?: string | null
    user_note?: string | null
    country_name?: string | null
    country_code?: string | null
    city_name?: string | null
    city_code?: string | null
    area_name?: string | null
    area_code?: string | null
    protocol?: string | null
    expire_at?: string | null
}

export interface StaticIPCSVHeaders {
    instanceId: string
    userNote: string
    location: string
    protocol: string
    host: string
    exitIp: string
    port: string
    username: string
    password: string
    proxyUri: string
    status: string
    expireAt: string
}

export const DEFAULT_STATIC_IP_CSV_HEADERS: StaticIPCSVHeaders = {
    instanceId: 'Instance ID',
    userNote: 'Note',
    location: 'Location',
    protocol: 'Protocol',
    host: 'Host',
    exitIp: 'Exit IP',
    port: 'Port',
    username: 'Username',
    password: 'Password',
    proxyUri: 'Proxy URI',
    status: 'Status',
    expireAt: 'Expire At',
}

export type StaticIPCopyFieldKey =
    | 'host'
    | 'exit-ip'
    | 'port'
    | 'http-port'
    | 'https-port'
    | 'socks5-port'
    | 'username'
    | 'password'
    | 'http-url'
    | 'socks5-url'

export interface StaticIPCopyFieldRow {
    key: StaticIPCopyFieldKey
    labelKey: string
    value: string
    maskedValue: string
    isSecret: boolean
    fullWidth: boolean
}

export type ProxyClientGuideCategory = 'fingerprint' | 'extension' | 'client' | 'cli'

export interface ProxyGuideSnippetText {
    value: string
    maskedValue: string
}

export interface ProxyClientGuideSnippets {
    protocol: 'http' | 'socks5'
    protocolLabel: string
    host: string
    bracketedHost: string
    exitIp: string
    port: string
    username: string
    password: string
    hasPassword: boolean
    fingerprint: {
        proxyType: string
        host: string
        port: string
        username: string
        password: string
        colonLine: ProxyGuideSnippetText
        fieldsBlock: ProxyGuideSnippetText
    }
    extension: {
        protocol: string
        server: string
        port: string
        username: string
        password: string
        httpUrl: ProxyGuideSnippetText
        socks5Url: ProxyGuideSnippetText
        fieldsBlock: ProxyGuideSnippetText
    }
    client: {
        shadowrocketUri: ProxyGuideSnippetText
        clashYaml: ProxyGuideSnippetText
        v2raynUri: ProxyGuideSnippetText
    }
    cli: {
        curlHttp: ProxyGuideSnippetText
        curlSocks5: ProxyGuideSnippetText
        pythonHttp: ProxyGuideSnippetText
        pythonSocks5: ProxyGuideSnippetText
    }
}

const PASSWORD_MASK = '••••••••'
const CSV_FORMULA_PREFIX_RE = /^[=+\-@\t\r]/
const CSV_TRIMMED_FORMULA_PREFIX_RE = /^[=+\-@]/

export function hasStaticIPCredentials(item: ProxyEndpointLike | null | undefined): boolean {
    if (!item || isStaticIPReleased(item.status)) return false
    return Boolean(cleanStr(item.host) || cleanStr(item.exit_ip))
}

export function formatBatchProxyText(
    items: ReadonlyArray<ProxyEndpointLike & { protocol?: string | null }>,
    formatMode: ProxyCopyFormatMode = 'auto',
): string {
    if (!Array.isArray(items) || items.length === 0) return ''
    const lines: string[] = []
    for (const item of items) {
        if (!hasStaticIPCredentials(item)) continue
        const format = resolveInstanceProxyFormat(formatMode, item.protocol)
        const formatted = formatProxyString(item, format)
        if (formatted) {
            lines.push(formatted)
        }
    }
    return lines.join('\n')
}

export function escapeCSVCell(value: unknown): string {
    if (value === null || value === undefined) return ''
    let text = String(value)
    if (CSV_FORMULA_PREFIX_RE.test(text) || CSV_TRIMMED_FORMULA_PREFIX_RE.test(text.trimStart())) {
        text = `'${text}`
    }
    if (text.includes(',') || text.includes('"') || text.includes('\n') || text.includes('\r')) {
        return `"${text.replace(/"/g, '""')}"`
    }
    return text
}

export function formatStaticIPsCSV(
    items: ReadonlyArray<StaticIPExportableItem>,
    formatMode: ProxyCopyFormatMode = 'auto',
    headers?: Partial<StaticIPCSVHeaders>,
    locale = 'en-US',
): string {
    const resolvedHeaders: StaticIPCSVHeaders = {
        ...DEFAULT_STATIC_IP_CSV_HEADERS,
        ...headers,
    }
    const headerRow = [
        resolvedHeaders.instanceId,
        resolvedHeaders.userNote,
        resolvedHeaders.location,
        resolvedHeaders.protocol,
        resolvedHeaders.host,
        resolvedHeaders.exitIp,
        resolvedHeaders.port,
        resolvedHeaders.username,
        resolvedHeaders.password,
        resolvedHeaders.proxyUri,
        resolvedHeaders.status,
        resolvedHeaders.expireAt,
    ].map(escapeCSVCell).join(',')

    const rows: string[] = [headerRow]
    if (Array.isArray(items)) {
        for (const item of items) {
            if (!hasStaticIPCredentials(item)) continue
            const format = resolveInstanceProxyFormat(formatMode, item.protocol)
            const proxyUri = formatProxyString(item, format)
            if (!proxyUri) continue
            const region = formatStaticIPRegion(item, locale)
            const location = region === '-' ? '' : region
            const instanceId = cleanStr(item.external_instance_id) || cleanStr(item.id) || cleanStr(item.instance_id)
            const host = cleanStr(item.host) || cleanStr(item.exit_ip)
            rows.push([
                instanceId,
                cleanStr(item.user_note),
                location,
                cleanStr(item.protocol),
                host,
                cleanStr(item.exit_ip),
                resolvePortForFormat(item, format),
                cleanStr(item.username),
                cleanStr(item.password),
                proxyUri,
                cleanStr(item.status),
                cleanStr(item.expire_at),
            ].map(escapeCSVCell).join(','))
        }
    }

    return `\uFEFF${rows.join('\r\n')}`
}

export function buildStaticIPCopyFields(
    item: (ProxyEndpointLike & { protocol?: string | null }) | null | undefined,
): StaticIPCopyFieldRow[] {
    if (!hasStaticIPCredentials(item) || !item) return []
    const host = cleanStr(item.host) || cleanStr(item.exit_ip)
    const exitIp = cleanStr(item.exit_ip)
    const port = cleanStr(item.port)
    const availablePorts = getAvailableStaticIPPorts(item.ports)
    const hasMultiPorts =
        availablePorts.length > 1
        || (availablePorts.length === 1 && Boolean(port) && availablePorts[0]!.port !== port)
    const username = cleanStr(item.username)
    const password = cleanStr(item.password)
    const httpUrl = formatProxyString(item, 'http')
    const socks5Url = formatProxyString(item, 'socks5')
    const hasPassword = Boolean(password)

    const rows: StaticIPCopyFieldRow[] = []
    if (host) {
        rows.push({
            key: 'host',
            labelKey: 'staticIp.fields.host',
            value: host,
            maskedValue: host,
            isSecret: false,
            fullWidth: false,
        })
    }
    if (exitIp) {
        rows.push({
            key: 'exit-ip',
            labelKey: 'staticIp.fields.exitIp',
            value: exitIp,
            maskedValue: exitIp,
            isSecret: false,
            fullWidth: false,
        })
    }
    if (hasMultiPorts) {
        const portFieldMeta: Record<StaticIPPortEntry['protocol'], { key: StaticIPCopyFieldKey; labelKey: string }> = {
            http: { key: 'http-port', labelKey: 'staticIp.fields.httpPort' },
            https: { key: 'https-port', labelKey: 'staticIp.fields.httpsPort' },
            socks5: { key: 'socks5-port', labelKey: 'staticIp.fields.socks5Port' },
        }
        for (const entry of availablePorts) {
            const meta = portFieldMeta[entry.protocol]
            rows.push({
                key: meta.key,
                labelKey: meta.labelKey,
                value: entry.port,
                maskedValue: entry.port,
                isSecret: false,
                fullWidth: false,
            })
        }
    } else if (port || availablePorts.length === 1) {
        const resolvedPort = port || availablePorts[0]!.port
        rows.push({
            key: 'port',
            labelKey: 'staticIp.fields.port',
            value: resolvedPort,
            maskedValue: resolvedPort,
            isSecret: false,
            fullWidth: false,
        })
    }
    if (username) {
        rows.push({
            key: 'username',
            labelKey: 'staticIp.fields.username',
            value: username,
            maskedValue: username,
            isSecret: false,
            fullWidth: false,
        })
    }
    if (password) {
        rows.push({
            key: 'password',
            labelKey: 'staticIp.fields.password',
            value: password,
            maskedValue: PASSWORD_MASK,
            isSecret: true,
            fullWidth: false,
        })
    }
    if (httpUrl) {
        rows.push({
            key: 'http-url',
            labelKey: 'staticIp.fields.httpUrl',
            value: httpUrl,
            maskedValue: maskProxyString(item, 'http'),
            isSecret: hasPassword,
            fullWidth: true,
        })
    }
    if (socks5Url) {
        rows.push({
            key: 'socks5-url',
            labelKey: 'staticIp.fields.socks5Url',
            value: socks5Url,
            maskedValue: maskProxyString(item, 'socks5'),
            isSecret: hasPassword,
            fullWidth: true,
        })
    }
    return rows
}

function shellSingleQuote(value: string): string {
    return `'${value.replace(/'/g, "'\\''")}'`
}

function formatSchemeUri(
    scheme: string,
    host: string,
    port: string,
    username: string,
    password: string,
    maskPassword: boolean,
    remark?: string,
): string {
    const hostPort = formatUrlHostPort(host, port)
    const encodedUser = username ? encodeURIComponent(username) : ''
    const renderedPass = password
        ? (maskPassword ? PASSWORD_MASK : encodeURIComponent(password))
        : ''
    let auth = ''
    if (encodedUser && renderedPass) {
        auth = `${encodedUser}:${renderedPass}@`
    } else if (encodedUser) {
        auth = `${encodedUser}@`
    } else if (renderedPass) {
        auth = `:${renderedPass}@`
    }
    const fragment = remark ? `#${encodeURIComponent(remark)}` : ''
    return `${scheme}://${auth}${hostPort}${fragment}`
}

function buildClashYamlNode(params: {
    name: string
    type: 'http' | 'socks5'
    host: string
    port: string
    username: string
    password: string
    maskPassword: boolean
}): string {
    const cleanHost = params.host.startsWith('[') && params.host.endsWith(']') && params.host.includes(':')
        ? params.host.slice(1, -1)
        : params.host
    const lines: string[] = [
        `- name: ${JSON.stringify(params.name)}`,
        `  type: ${params.type}`,
        `  server: ${JSON.stringify(cleanHost)}`,
    ]
    if (params.port) {
        const numericPort = /^\d+$/.test(params.port) ? Number(params.port) : null
        lines.push(`  port: ${numericPort !== null ? numericPort : JSON.stringify(params.port)}`)
    }
    if (params.username) {
        lines.push(`  username: ${JSON.stringify(params.username)}`)
    }
    if (params.password) {
        const pw = params.maskPassword ? PASSWORD_MASK : params.password
        lines.push(`  password: ${JSON.stringify(pw)}`)
    }
    if (params.type === 'socks5') {
        lines.push('  udp: true')
    }
    return lines.join('\n')
}

function buildPythonRequestsSnippet(proxyUrl: string): string {
    return [
        'import requests',
        '',
        `proxy = ${JSON.stringify(proxyUrl)}`,
        'proxies = {',
        '    "http": proxy,',
        '    "https": proxy,',
        '}',
        'resp = requests.get("https://api.ipify.org", proxies=proxies, timeout=15)',
        'print(resp.text)',
    ].join('\n')
}

export function buildProxyClientGuideSnippets(
    item: StaticIPExportableItem | null | undefined,
    locale = 'en-US',
): ProxyClientGuideSnippets | null {
    if (!hasStaticIPCredentials(item) || !item) return null

    const host = cleanStr(item.host) || cleanStr(item.exit_ip)
    const bracketedHost = host.includes(':') && !host.startsWith('[') ? `[${host}]` : host
    const exitIp = cleanStr(item.exit_ip)
    const username = cleanStr(item.username)
    const password = cleanStr(item.password)
    const hasPassword = Boolean(password)

    const detected = detectInstanceProtocol(item.protocol)
    const availablePorts = getAvailableStaticIPPorts(item.ports)
    const hasBothHttpAndSocks = Boolean(item.ports?.http && item.ports?.socks5)
    const protocol: 'http' | 'socks5' = detected === 'http' ? 'http' : 'socks5'
    const protocolLabel = protocol === 'http' ? 'HTTP' : 'SOCKS5'
    const fingerprintProxyType = detected === 'mixed' || hasBothHttpAndSocks ? 'SOCKS5 / HTTP' : protocolLabel
    const port = resolvePortForFormat(item, protocol)

    const region = formatStaticIPRegion(item, locale)
    const rawNodeName = cleanStr(item.user_note) || (region !== '-' ? region : '') || exitIp || host
    const nodeName = rawNodeName.replace(/[\r\n]+/g, ' ').trim() || host

    const colonValue = formatProxyString(item, 'colon')
    const colonMasked = maskProxyString(item, 'colon')
    const httpValue = formatProxyString(item, 'http')
    const httpMasked = maskProxyString(item, 'http')
    const socks5Value = formatProxyString(item, 'socks5')
    const socks5Masked = maskProxyString(item, 'socks5')

    const makeFieldsBlock = (kind: 'fingerprint' | 'extension', masked: boolean): string => {
        const renderedPassword = password ? (masked ? PASSWORD_MASK : password) : ''
        const portLines = availablePorts.length > 1
            ? availablePorts.map((entry) => `${entry.label} Port: ${entry.port}`)
            : (port ? [`Port: ${port}`] : [])
        const rows = kind === 'fingerprint'
            ? [
                `Type: ${fingerprintProxyType}`,
                `Host: ${host}`,
                ...portLines,
                username ? `Username: ${username}` : '',
                renderedPassword ? `Password: ${renderedPassword}` : '',
            ]
            : [
                `Protocol: ${protocolLabel}`,
                `Server: ${host}`,
                ...portLines,
                username ? `Username: ${username}` : '',
                renderedPassword ? `Password: ${renderedPassword}` : '',
            ]
        return rows.filter(Boolean).join('\n')
    }

    const shadowrocketScheme = protocol === 'http' ? 'http' : 'socks'

    return {
        protocol,
        protocolLabel,
        host,
        bracketedHost,
        exitIp,
        port,
        username,
        password,
        hasPassword,
        fingerprint: {
            proxyType: fingerprintProxyType,
            host,
            port,
            username,
            password,
            colonLine: {
                value: colonValue,
                maskedValue: colonMasked,
            },
            fieldsBlock: {
                value: makeFieldsBlock('fingerprint', false),
                maskedValue: makeFieldsBlock('fingerprint', hasPassword),
            },
        },
        extension: {
            protocol: protocolLabel,
            server: host,
            port,
            username,
            password,
            httpUrl: {
                value: httpValue,
                maskedValue: httpMasked,
            },
            socks5Url: {
                value: socks5Value,
                maskedValue: socks5Masked,
            },
            fieldsBlock: {
                value: makeFieldsBlock('extension', false),
                maskedValue: makeFieldsBlock('extension', hasPassword),
            },
        },
        client: {
            shadowrocketUri: {
                value: formatSchemeUri(shadowrocketScheme, host, port, username, password, false, nodeName),
                maskedValue: formatSchemeUri(shadowrocketScheme, host, port, username, password, hasPassword, nodeName),
            },
            clashYaml: {
                value: buildClashYamlNode({
                    name: nodeName,
                    type: protocol,
                    host,
                    port,
                    username,
                    password,
                    maskPassword: false,
                }),
                maskedValue: buildClashYamlNode({
                    name: nodeName,
                    type: protocol,
                    host,
                    port,
                    username,
                    password,
                    maskPassword: hasPassword,
                }),
            },
            v2raynUri: {
                value: formatSchemeUri(protocol, host, port, username, password, false, nodeName),
                maskedValue: formatSchemeUri(protocol, host, port, username, password, hasPassword, nodeName),
            },
        },
        cli: {
            curlHttp: {
                value: `curl -x ${shellSingleQuote(httpValue)} https://api.ipify.org`,
                maskedValue: `curl -x ${shellSingleQuote(httpMasked)} https://api.ipify.org`,
            },
            curlSocks5: {
                value: `curl -x ${shellSingleQuote(socks5Value)} https://api.ipify.org`,
                maskedValue: `curl -x ${shellSingleQuote(socks5Masked)} https://api.ipify.org`,
            },
            pythonHttp: {
                value: buildPythonRequestsSnippet(httpValue),
                maskedValue: buildPythonRequestsSnippet(httpMasked),
            },
            pythonSocks5: {
                value: buildPythonRequestsSnippet(socks5Value),
                maskedValue: buildPythonRequestsSnippet(socks5Masked),
            },
        },
    }
}

export function downloadTextFile(
    filename: string,
    content: string,
    mimeType: string = 'text/plain;charset=utf-8',
): boolean {
    if (
        typeof document === 'undefined'
        || typeof Blob === 'undefined'
        || typeof URL === 'undefined'
        || typeof URL.createObjectURL !== 'function'
    ) {
        return false
    }
    const blob = new Blob([content], { type: mimeType })
    const url = URL.createObjectURL(blob)
    const anchor = document.createElement('a')
    anchor.href = url
    anchor.download = filename
    anchor.rel = 'noopener'
    anchor.style.display = 'none'
    document.body.appendChild(anchor)
    anchor.click()
    document.body.removeChild(anchor)
    setTimeout(() => {
        URL.revokeObjectURL(url)
    }, 1000)
    return true
}

export interface StaticIPDurationCardDisplay {
    showOutOfStockBadge: boolean
    showMemberBadge: boolean
    durationDiscountLabel: string | null
    strikethroughPrice: string | null
    strikethroughKind: 'member_original' | 'duration_reference' | null
}

export function formatDurationDiscountBadge(
    rate: string | number | null | undefined,
    locale: string = 'zh-CN',
    formatLabel?: (value: string) => string,
): string | null {
    if (rate === null || rate === undefined) return null
    const raw = String(rate).trim()
    if (!raw || !/^[+-]?\d+(?:\.\d+)?$/.test(raw)) return null
    const parsed = Number(raw)
    if (!Number.isFinite(parsed) || parsed <= 0 || parsed >= 100) return null
    if (100 - parsed < 1) return null

    const isZh = cleanStr(locale).toLowerCase().startsWith('zh')
    const value = isZh
        ? (Math.min(99, Math.max(1, Math.round(parsed))) / 10).toFixed(1).replace(/\.0$/, '')
        : String(Math.min(99, Math.max(1, Math.round(100 - parsed))))

    if (formatLabel) return formatLabel(value)
    return isZh ? `${value}折` : `${value}% OFF`
}

export function resolveDurationCardDisplay(
    sku: Pick<
        PublicStaticIPSKUOption,
        | 'available'
        | 'stock_status'
        | 'unit_price'
        | 'original_price'
        | 'member_price'
        | 'duration_reference_price'
        | 'duration_discount_rate'
    > | null | undefined,
    locale: string = 'zh-CN',
    formatDiscountLabel?: (value: string) => string,
): StaticIPDurationCardDisplay {
    const available = Boolean(sku && sku.available && sku.stock_status !== 'out_of_stock')
    if (!available || !sku) {
        return {
            showOutOfStockBadge: true,
            showMemberBadge: false,
            durationDiscountLabel: null,
            strikethroughPrice: null,
            strikethroughKind: null,
        }
    }

    const hasMemberPrice = Boolean(cleanStr(sku.member_price))
    const durationDiscountLabel = formatDurationDiscountBadge(
        sku.duration_discount_rate,
        locale,
        formatDiscountLabel,
    )

    if (hasMemberPrice) {
        const originalPrice = cleanStr(sku.original_price)
        return {
            showOutOfStockBadge: false,
            showMemberBadge: true,
            durationDiscountLabel,
            strikethroughPrice: originalPrice || null,
            strikethroughKind: originalPrice ? 'member_original' : null,
        }
    }

    const refPrice = cleanStr(sku.duration_reference_price)
    const refNum = Number(refPrice)
    const unitNum = Number(cleanStr(sku.unit_price))
    const showRefPrice = Boolean(
        durationDiscountLabel
        && refPrice
        && Number.isFinite(refNum)
        && refNum > 0
        && (!Number.isFinite(unitNum) || refNum > unitNum),
    )

    return {
        showOutOfStockBadge: false,
        showMemberBadge: false,
        durationDiscountLabel,
        strikethroughPrice: showRefPrice ? refPrice : null,
        strikethroughKind: showRefPrice ? 'duration_reference' : null,
    }
}

export const STATIC_IP_BUY_DRAFT_KEY = 'static_ip_buy_draft_v1'
export const STATIC_IP_BUY_DRAFT_TTL_MS = 30 * 60 * 1000
const STATIC_IP_BUY_MAX_QUERY_QTY = 9999

export interface StaticIPBuySelectionDraft {
    lineId?: number | null
    regionCode?: string
    countryCode?: string | null
    cityCode?: string | null
    bandwidthMbps?: number | null
    durationDays?: number | null
    quantity?: number
}

type QueryInputValue = string | number | null | undefined | ReadonlyArray<string | null | undefined>
type StorageLike = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>

function firstQueryScalar(value: QueryInputValue): string {
    if (Array.isArray(value)) {
        for (const item of value) {
            if (typeof item === 'string' && item.trim() !== '') {
                return item.trim()
            }
        }
        return ''
    }
    if (typeof value === 'number') {
        return Number.isFinite(value) ? String(value) : ''
    }
    return typeof value === 'string' ? value.trim() : ''
}

function parsePositiveInt(raw: string, max: number = Number.MAX_SAFE_INTEGER): number | null {
    if (!/^\d+$/.test(raw)) return null
    const parsed = Number(raw)
    if (!Number.isSafeInteger(parsed) || parsed <= 0 || parsed > max) return null
    return parsed
}

export function normalizeSafeInternalRedirect(raw: QueryInputValue): string | null {
    const candidate = firstQueryScalar(raw)
    if (!candidate) return null
    if (!candidate.startsWith('/') || candidate.startsWith('//')) return null
    if (candidate.includes('\\') || /[\u0000-\u001f\u007f]/.test(candidate)) return null
    try {
        const parsed = new URL(candidate, 'https://internal.invalid')
        if (parsed.origin !== 'https://internal.invalid') return null
        if (!parsed.pathname.startsWith('/') || parsed.pathname.startsWith('//')) return null
    } catch (err) {
        return err ? null : null
    }
    return candidate
}

export function serializeStaticIPBuySelectionQuery(
    selection: StaticIPBuySelectionDraft | null | undefined,
): Record<string, string> {
    const out: Record<string, string> = {}
    if (!selection) return out
    if (typeof selection.lineId === 'number' && Number.isSafeInteger(selection.lineId) && selection.lineId > 0) {
        out.line = String(selection.lineId)
    }
    const region = cleanStr(selection.regionCode).toUpperCase()
    if (region) {
        out.region = region
    }
    const country = cleanStr(selection.countryCode).toUpperCase()
    if (country) {
        out.country = country
    }
    const city = cleanStr(selection.cityCode).toUpperCase()
    if (city) {
        out.city = city
    }
    if (typeof selection.bandwidthMbps === 'number' && Number.isSafeInteger(selection.bandwidthMbps) && selection.bandwidthMbps > 0) {
        out.bw = String(selection.bandwidthMbps)
    }
    if (typeof selection.durationDays === 'number' && Number.isSafeInteger(selection.durationDays) && selection.durationDays > 0) {
        out.duration = String(selection.durationDays)
    }
    if (
        typeof selection.quantity === 'number'
        && Number.isSafeInteger(selection.quantity)
        && selection.quantity > 0
        && selection.quantity <= STATIC_IP_BUY_MAX_QUERY_QTY
    ) {
        out.qty = String(selection.quantity)
    }
    return out
}

export function parseStaticIPBuySelectionQuery(
    query: Record<string, QueryInputValue> | null | undefined,
): StaticIPBuySelectionDraft {
    const out: StaticIPBuySelectionDraft = {}
    if (!query) return out

    const lineId = parsePositiveInt(firstQueryScalar(query.line))
    if (lineId !== null) out.lineId = lineId

    const region = firstQueryScalar(query.region).toUpperCase()
    if (region) out.regionCode = region

    const country = firstQueryScalar(query.country).toUpperCase()
    if (country) out.countryCode = country

    const city = firstQueryScalar(query.city).toUpperCase()
    if (city) out.cityCode = city

    const bw = parsePositiveInt(firstQueryScalar(query.bw))
    if (bw !== null) out.bandwidthMbps = bw

    const duration = parsePositiveInt(firstQueryScalar(query.duration))
    if (duration !== null) out.durationDays = duration

    const qty = parsePositiveInt(firstQueryScalar(query.qty), STATIC_IP_BUY_MAX_QUERY_QTY)
    if (qty !== null) out.quantity = qty

    return out
}

export function buildStaticIPBuyRedirectPath(
    selection: StaticIPBuySelectionDraft | null | undefined,
    currentQuery?: Record<string, QueryInputValue> | null,
): string {
    const params = new URLSearchParams()
    const managedKeys = new Set(['line', 'region', 'country', 'city', 'bw', 'duration', 'qty'])
    if (currentQuery) {
        for (const [key, val] of Object.entries(currentQuery)) {
            if (managedKeys.has(key)) continue
            const scalar = firstQueryScalar(val)
            if (scalar) params.set(key, scalar)
        }
    }
    const serialized = serializeStaticIPBuySelectionQuery(selection)
    for (const [key, val] of Object.entries(serialized)) {
        params.set(key, val)
    }
    const qs = params.toString()
    return qs ? `/static-ips/buy?${qs}` : '/static-ips/buy'
}

function resolveSessionStorage(explicit?: StorageLike | null): StorageLike | null {
    if (explicit !== undefined) return explicit
    if (typeof window === 'undefined') return null
    try {
        return window.sessionStorage
    } catch (err) {
        return err ? null : null
    }
}

export function saveStaticIPBuySelectionDraft(
    selection: StaticIPBuySelectionDraft | null | undefined,
    storage?: StorageLike | null,
    nowMs: number = Date.now(),
): boolean {
    const target = resolveSessionStorage(storage)
    if (!target || !selection) return false
    const serialized = serializeStaticIPBuySelectionQuery(selection)
    if (Object.keys(serialized).length === 0) return false
    try {
        target.setItem(
            STATIC_IP_BUY_DRAFT_KEY,
            JSON.stringify({
                savedAt: nowMs,
                selection: parseStaticIPBuySelectionQuery(serialized),
            }),
        )
        return true
    } catch (err) {
        return err ? false : false
    }
}

export function consumeStaticIPBuySelectionDraft(
    nowMs: number = Date.now(),
    storage?: StorageLike | null,
): StaticIPBuySelectionDraft | null {
    const target = resolveSessionStorage(storage)
    if (!target) return null
    let raw: string | null = null
    try {
        raw = target.getItem(STATIC_IP_BUY_DRAFT_KEY)
        target.removeItem(STATIC_IP_BUY_DRAFT_KEY)
    } catch (err) {
        return err ? null : null
    }
    if (!raw) return null
    try {
        const parsed = JSON.parse(raw) as { savedAt?: unknown; selection?: Record<string, unknown> }
        const savedAt = Number(parsed?.savedAt)
        if (!Number.isFinite(savedAt) || nowMs - savedAt > STATIC_IP_BUY_DRAFT_TTL_MS || nowMs < savedAt - 60_000) {
            return null
        }
        const sel = parsed?.selection
        if (!sel || typeof sel !== 'object') return null
        const normalized = serializeStaticIPBuySelectionQuery(sel as StaticIPBuySelectionDraft)
        if (Object.keys(normalized).length === 0) return null
        return parseStaticIPBuySelectionQuery(normalized)
    } catch (err) {
        return err ? null : null
    }
}

export interface StaticIPPaymentNavigation {
    backLink: string
    backLabelKey: 'payment.backToOrders' | 'payment.backToStaticIps'
    postPayTarget: { name: 'guest-order-detail' | 'order-detail'; params: { order_no: string } } | { path: '/me/static-ips'; query?: Record<string, string> }
    postPayFallbackPath: string
    redirectsToStaticIPs: boolean
}

export function isStaticIPPostPurchaseActionItem(item: any): boolean {
    if (!item || typeof item !== 'object') return false
    const directAction = cleanStr(item.action_type || item.action).toLowerCase()
    if (directAction === 'renew' || directAction === 'change_bandwidth') return true

    const snapshot = item.sku_snapshot && typeof item.sku_snapshot === 'object' ? item.sku_snapshot : null
    if (!snapshot) return false
    const snapAction = cleanStr(snapshot.action || snapshot.action_type).toLowerCase()
    if (snapAction === 'renew' || snapAction === 'change_bandwidth') return true
    if (Number(snapshot.renew_plan_id) > 0) return true
    if (Array.isArray(snapshot.target_instance_ids) && snapshot.target_instance_ids.length > 0) return true
    if (cleanStr(snapshot.next_spec_key) !== '') return true

    const specValues = snapshot.spec_values && typeof snapshot.spec_values === 'object' ? snapshot.spec_values : null
    if (!specValues) return false
    if (Number(specValues.renew_plan_id) > 0) return true
    if (Array.isArray(specValues.target_instance_ids) && specValues.target_instance_ids.length > 0) return true
    if (cleanStr(specValues.next_spec_key) !== '') return true
    return false
}

export function isStaticIPPostPurchaseActionOrder(order: any, items?: any[]): boolean {
    const allItems: any[] = []
    if (Array.isArray(items)) allItems.push(...items)
    if (Array.isArray(order?.items)) allItems.push(...order.items)
    if (Array.isArray(order?.children)) {
        for (const child of order.children) {
            if (Array.isArray(child?.items)) allItems.push(...child.items)
        }
    }
    if (allItems.some((item) => isStaticIPPostPurchaseActionItem(item))) return true

    const orderAction = cleanStr(order?.action_type || order?.fulfillment?.logistics_json?.action).toLowerCase()
    if (orderAction === 'renew' || orderAction === 'change_bandwidth') return true
    if (Array.isArray(order?.children)) {
        for (const child of order.children) {
            const childAction = cleanStr(child?.action_type || child?.fulfillment?.logistics_json?.action).toLowerCase()
            if (childAction === 'renew' || childAction === 'change_bandwidth') return true
        }
    }
    return false
}

export function resolveStaticIPPaymentNavigation(options: {
    order?: any
    items?: any[]
    isGuest?: boolean
    returnToQuery?: QueryInputValue
    orderNo?: string
}): StaticIPPaymentNavigation {
    const resolvedOrderNo = cleanStr(options.orderNo || options.order?.order_no)
    if (options.isGuest) {
        return {
            backLink: '/guest/orders',
            backLabelKey: 'payment.backToOrders',
            postPayTarget: { name: 'guest-order-detail', params: { order_no: resolvedOrderNo } },
            postPayFallbackPath: `/guest/orders/${encodeURIComponent(resolvedOrderNo)}`,
            redirectsToStaticIPs: false,
        }
    }

    const safeReturnTo = normalizeSafeInternalRedirect(options.returnToQuery)
    const hasStaticIPReturnQuery = safeReturnTo === '/me/static-ips' || Boolean(safeReturnTo?.startsWith('/me/static-ips?'))
    const isPostPurchaseAction = isStaticIPPostPurchaseActionOrder(options.order, options.items)

    if (isPostPurchaseAction || hasStaticIPReturnQuery) {
        const query = resolvedOrderNo ? { from_order: resolvedOrderNo } : undefined
        const fallbackPath = resolvedOrderNo
            ? `/me/static-ips?from_order=${encodeURIComponent(resolvedOrderNo)}`
            : '/me/static-ips'
        return {
            backLink: '/me/static-ips',
            backLabelKey: 'payment.backToStaticIps',
            postPayTarget: query ? { path: '/me/static-ips', query } : { path: '/me/static-ips' },
            postPayFallbackPath: fallbackPath,
            redirectsToStaticIPs: true,
        }
    }

    return {
        backLink: '/me/orders',
        backLabelKey: 'payment.backToOrders',
        postPayTarget: { name: 'order-detail', params: { order_no: resolvedOrderNo } },
        postPayFallbackPath: `/orders/${encodeURIComponent(resolvedOrderNo)}`,
        redirectsToStaticIPs: false,
    }
}

export const STATIC_IP_POST_PAYMENT_POLL_MAX_ATTEMPTS = 10
export const STATIC_IP_POST_PAYMENT_POLL_INTERVAL_MS = 2000

export interface StaticIPPostPaymentPoller {
    start: () => void
    stop: () => void
    getAttempts: () => number
    isRunning: () => boolean
}

export function createStaticIPPostPaymentPoller(options: {
    poll: () => Promise<boolean>
    onSettled?: (completed: boolean) => void
    maxAttempts?: number
    intervalMs?: number
    setTimer?: (fn: () => void, ms: number) => ReturnType<typeof setTimeout>
    clearTimer?: (handle: ReturnType<typeof setTimeout>) => void
}): StaticIPPostPaymentPoller {
    const maxAttempts = Math.max(1, Math.trunc(options.maxAttempts ?? STATIC_IP_POST_PAYMENT_POLL_MAX_ATTEMPTS))
    const intervalMs = Math.max(100, Math.trunc(options.intervalMs ?? STATIC_IP_POST_PAYMENT_POLL_INTERVAL_MS))
    const schedule = options.setTimer ?? ((fn, ms) => setTimeout(fn, ms))
    const cancel = options.clearTimer ?? ((handle) => clearTimeout(handle))

    let attempts = 0
    let running = false
    let timer: ReturnType<typeof setTimeout> | null = null

    const stop = () => {
        running = false
        if (timer !== null) {
            cancel(timer)
            timer = null
        }
    }

    const step = async () => {
        if (!running) return
        attempts += 1
        let settled = false
        try {
            settled = await options.poll()
        } catch (err) {
            settled = err ? false : false
        }
        if (!running) return
        if (settled || attempts >= maxAttempts) {
            stop()
            options.onSettled?.(settled)
            return
        }
        timer = schedule(() => {
            void step()
        }, intervalMs)
    }

    return {
        start: () => {
            stop()
            attempts = 0
            running = true
            void step()
        },
        stop,
        getAttempts: () => attempts,
        isRunning: () => running,
    }
}

export interface StaticIPAffiliateAttributionInput {
    code?: string
    visitorKey?: string
}

export interface StaticIPBandwidthChangeOrderPayload {
    target_mbps: number
    affiliate_code?: string
    affiliate_visitor_key?: string
}

export function buildStaticIPRenewOrderPayload(
    payload: CreateStaticIPRenewOrderPayload,
    attribution: StaticIPAffiliateAttributionInput,
): CreateStaticIPRenewOrderPayload {
    return {
        ...payload,
        affiliate_code: payload.affiliate_code || attribution.code || undefined,
        affiliate_visitor_key: payload.affiliate_visitor_key || attribution.visitorKey || undefined,
    }
}

export function buildStaticIPBandwidthChangeOrderPayload(
    targetMbps: number,
    attribution: StaticIPAffiliateAttributionInput,
): StaticIPBandwidthChangeOrderPayload {
    return {
        target_mbps: targetMbps,
        affiliate_code: attribution.code || undefined,
        affiliate_visitor_key: attribution.visitorKey || undefined,
    }
}
