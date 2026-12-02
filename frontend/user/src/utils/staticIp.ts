import type {
    StaticIPCapabilities,
    StaticIPDeliveryItem,
    StaticIPInstanceData,
    StaticIPRenewPlanData,
    StaticIPRenewReceipt,
    StaticIPStatus,
} from '../api/types'
import type { StaticIPBandwidthChangeReceipt } from '../api/staticIp'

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
    items: ParsedStaticIPDeliveryItem[]
    renewReceipt: StaticIPRenewReceipt | null
    changeBandwidthReceipt: StaticIPBandwidthChangeReceipt | null
}

export interface ProxyEndpointLike {
    host?: string | null
    exit_ip?: string | null
    port?: string | number | null
    username?: string | null
    password?: string | null
    status?: string | null
}

export type BatchRenewIneligibleReason =
    | 'empty'
    | 'not_renewable'
    | 'mixed_connection'
    | 'no_common_plan'

export interface BatchRenewEligibility {
    eligible: boolean
    reason?: BatchRenewIneligibleReason
    connectionId?: number
    commonPlans: StaticIPRenewPlanData[]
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

export function resolveInstanceProxyFormat(mode: ProxyCopyFormatMode, protocol?: string | null): ProxyFormat {
    if (mode !== 'auto') return mode
    const detected = detectInstanceProtocol(protocol)
    if (detected === 'socks5') return 'socks5'
    if (detected === 'http') return 'http'
    return 'colon'
}

export function isProxyFormatProtocolMismatch(mode: ProxyCopyFormatMode, protocol?: string | null): boolean {
    if (mode !== 'http' && mode !== 'socks5') return false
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
    const port = cleanStr(item.port)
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
    const port = cleanStr(item.port)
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
        username: cleanStr(obj.username) || undefined,
        password: cleanStr(obj.password) || undefined,
        protocol: cleanStr(obj.protocol) || undefined,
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

    return {
        action,
        items,
        renewReceipt,
        changeBandwidthReceipt,
    }
}

export function isStaticIPFulfillment(fulfillment: unknown): boolean {
    return parseStaticIPDelivery(fulfillment) !== null
}

export function isStaticIPOrderItem(item: any): boolean {
    const snapshot = item?.sku_snapshot
    if (!snapshot || typeof snapshot !== 'object') return false
    if (snapshot.action === 'change_bandwidth' || snapshot.action === 'renew') return true
    if (snapshot.instance_id && snapshot.next_spec_key) return true
    if (snapshot.renew_plan_id || Array.isArray(snapshot.target_instance_ids)) return true
    const specValues = snapshot.spec_values
    if (!specValues || typeof specValues !== 'object') return false
    if (specValues.renew_spec_key) return true
    if (specValues.proxy_type || specValues.area_code) return true
    return Boolean(specValues.country_code && specValues.city_code && specValues.duration_days)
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

export function isStaticIPStatusRenewable(status?: string | null): boolean {
    const normalized = cleanStr(status)
    return normalized !== 'failed' && normalized !== 'released'
}

export function isInstanceRenewable(instance: Pick<StaticIPInstanceData, 'can_renew' | 'capabilities' | 'status' | 'renew_plans'>): boolean {
    return Boolean(
        instance.can_renew
        && instance.capabilities?.supports_renew
        && isStaticIPStatusRenewable(instance.status)
        && Array.isArray(instance.renew_plans)
        && instance.renew_plans.length > 0,
    )
}

export function resolveBatchRenewEligibility(
    selectedInstances: ReadonlyArray<Pick<StaticIPInstanceData, 'connection_id' | 'can_renew' | 'capabilities' | 'status' | 'renew_plans'>>,
): BatchRenewEligibility {
    if (!selectedInstances || selectedInstances.length === 0) {
        return { eligible: false, reason: 'empty', commonPlans: [] }
    }

    for (const inst of selectedInstances) {
        if (!inst.can_renew || !inst.capabilities?.supports_renew || !isStaticIPStatusRenewable(inst.status)) {
            return { eligible: false, reason: 'not_renewable', commonPlans: [] }
        }
    }

    const firstConnectionId = selectedInstances[0]!.connection_id
    for (const inst of selectedInstances) {
        if (inst.connection_id !== firstConnectionId) {
            return { eligible: false, reason: 'mixed_connection', commonPlans: [] }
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
        const idSet = new Set(instPlans.map((plan) => plan.id))
        for (const planId of Array.from(planMap.keys())) {
            if (!idSet.has(planId)) {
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
            connectionId: firstConnectionId,
            commonPlans: [],
        }
    }

    return {
        eligible: true,
        connectionId: firstConnectionId,
        commonPlans,
    }
}

export function getSupportedOperations(
    capabilities: Partial<StaticIPCapabilities> | null | undefined,
): StaticIPCapabilityKey[] {
    if (!capabilities || typeof capabilities !== 'object') return []
    return CAPABILITY_ORDER.filter((key) => capabilities[key] === true)
}

export function formatStaticIPRegion(item: {
    country_name?: string | null
    country_code?: string | null
    city_name?: string | null
    city_code?: string | null
    area_name?: string | null
    area_code?: string | null
}): string {
    const country = cleanStr(item.country_name) || cleanStr(item.country_code)
    const city = cleanStr(item.city_name) || cleanStr(item.city_code)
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
