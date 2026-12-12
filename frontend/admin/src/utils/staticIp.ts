import type { StaticIPCatalogCountryOption, StaticIPSpecDisplay } from '@/api/staticIpSupply'
import type {
  AdminOrder,
  AdminOrderItem,
  AdminProcurementOrder,
  AdminSiteConnection,
  AdminSiteConnectionPingResult,
  AdminStaticIPBindSKUPayload,
  AdminStaticIPCapabilities,
  AdminStaticIPInstance,
  AdminStaticIPPricingConfig,
  AdminStaticIPRenewPlanInput,
  AdminStaticIPSaveRenewPlansPayload,
  AdminStaticIPSpec,
  AdminStaticIPStatus,
  AdminStaticProxyAreaNode,
  ProxyCheapLocationGranularity,
  ProxyCheapServiceID,
  ProxyCheapServiceSelection,
  ProxyCheapSyncConfig,
} from '@/api/types'

export interface StaticIPStatusMeta {
  value: AdminStaticIPStatus
  labelKey: string
  badgeClass: string
}

export const STATIC_IP_STATUS_META: Record<AdminStaticIPStatus, StaticIPStatusMeta> = {
  in_stock: {
    value: 'in_stock',
    labelKey: 'staticIps.status.in_stock',
    badgeClass: 'border-indigo-200 bg-indigo-50 text-indigo-700 dark:border-indigo-800 dark:bg-indigo-950/50 dark:text-indigo-300',
  },
  provisioning: {
    value: 'provisioning',
    labelKey: 'staticIps.status.provisioning',
    badgeClass: 'border-sky-200 bg-sky-50 text-sky-700 dark:border-sky-800 dark:bg-sky-950/50 dark:text-sky-300',
  },
  active: {
    value: 'active',
    labelKey: 'staticIps.status.active',
    badgeClass: 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300',
  },
  expiring_soon: {
    value: 'expiring_soon',
    labelKey: 'staticIps.status.expiring_soon',
    badgeClass: 'border-amber-200 bg-amber-50 text-amber-700 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-300',
  },
  expired: {
    value: 'expired',
    labelKey: 'staticIps.status.expired',
    badgeClass: 'border-rose-200 bg-rose-50 text-rose-700 dark:border-rose-800 dark:bg-rose-950/50 dark:text-rose-300',
  },
  failed: {
    value: 'failed',
    labelKey: 'staticIps.status.failed',
    badgeClass: 'border-red-200 bg-red-50 text-red-700 dark:border-red-800 dark:bg-red-950/50 dark:text-red-300',
  },
  released: {
    value: 'released',
    labelKey: 'staticIps.status.released',
    badgeClass: 'border-border bg-muted/40 text-muted-foreground',
  },
}

export const STATIC_IP_STATUSES: AdminStaticIPStatus[] = [
  'in_stock',
  'active',
  'expiring_soon',
  'expired',
  'provisioning',
  'failed',
  'released',
]

export const isManualStaticIPInstance = (
  item: Pick<AdminStaticIPInstance, 'source_type'> | null | undefined,
): boolean => String(item?.source_type || '').trim().toLowerCase() === 'manual'

export const canAssignManualStaticIP = (
  item: Pick<AdminStaticIPInstance, 'source_type' | 'status' | 'expire_at' | 'pending_operation_id'> | null | undefined,
  nowMs: number = Date.now(),
): boolean => {
  if (!item || !isManualStaticIPInstance(item)) return false
  if (item.status !== 'in_stock') return false
  if ((item.pending_operation_id ?? 0) > 0) return false
  if (!item.expire_at) return false
  const expireMs = Date.parse(item.expire_at)
  return !Number.isNaN(expireMs) && expireMs > nowMs
}

export const canReclaimManualStaticIP = (
  item: Pick<AdminStaticIPInstance, 'source_type' | 'status' | 'user_id' | 'pending_operation_id'> | null | undefined,
): boolean => {
  if (!item || !isManualStaticIPInstance(item)) return false
  if (!item.user_id || item.user_id <= 0) return false
  if (item.status === 'in_stock' || item.status === 'released') return false
  if ((item.pending_operation_id ?? 0) > 0) return false
  return true
}

const padTwoDigits = (n: number): string => String(n).padStart(2, '0')

export const formatDateTimeLocalInput = (iso?: string | null): string => {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  return `${date.getFullYear()}-${padTwoDigits(date.getMonth() + 1)}-${padTwoDigits(date.getDate())}T${padTwoDigits(date.getHours())}:${padTwoDigits(date.getMinutes())}`
}

export const parseDateTimeLocalToISO = (value?: string | null): string | null => {
  const trimmed = String(value || '').trim()
  if (!trimmed) return null
  const date = new Date(trimmed)
  if (Number.isNaN(date.getTime())) return null
  return date.toISOString()
}

export const getStaticIPStatusMeta = (status?: string): StaticIPStatusMeta => {
  if (status && status in STATIC_IP_STATUS_META) {
    return STATIC_IP_STATUS_META[status as AdminStaticIPStatus]
  }
  return STATIC_IP_STATUS_META.released
}

export type ConnectionProtocolValue = 'dujiao-next' | 'ipdeep' | 'proxy-cheap'

export interface ConnectionProtocolMeta {
  value: ConnectionProtocolValue
  labelKey: string
  isStaticProxy: boolean
  supportsCategoryMarkups: boolean
  billingCurrency: 'USD' | ''
  defaultBaseUrl: string
  hidesCallbackUrl: boolean
  hidesAutoSyncPrice: boolean
}

export const CONNECTION_PROTOCOLS: ConnectionProtocolMeta[] = [
  {
    value: 'dujiao-next',
    labelKey: 'siteConnections.protocols.dujiaoNext',
    isStaticProxy: false,
    supportsCategoryMarkups: true,
    billingCurrency: '',
    defaultBaseUrl: '',
    hidesCallbackUrl: false,
    hidesAutoSyncPrice: false,
  },
  {
    value: 'ipdeep',
    labelKey: 'siteConnections.protocols.ipdeep',
    isStaticProxy: true,
    supportsCategoryMarkups: false,
    billingCurrency: 'USD',
    defaultBaseUrl: 'https://openapi.ipdeep.com',
    hidesCallbackUrl: true,
    hidesAutoSyncPrice: true,
  },
  {
    value: 'proxy-cheap',
    labelKey: 'siteConnections.protocols.proxyCheap',
    isStaticProxy: true,
    supportsCategoryMarkups: false,
    billingCurrency: 'USD',
    defaultBaseUrl: 'https://api.proxy-cheap.com',
    hidesCallbackUrl: true,
    hidesAutoSyncPrice: true,
  },
]

const CONNECTION_PROTOCOL_MAP = new Map<string, ConnectionProtocolMeta>(
  CONNECTION_PROTOCOLS.map((item) => [item.value, item]),
)

export const getConnectionProtocolMeta = (protocol?: string): ConnectionProtocolMeta | undefined => {
  const key = String(protocol || '').trim().toLowerCase()
  return CONNECTION_PROTOCOL_MAP.get(key)
}

export const isStaticProxyProtocol = (protocol?: string): boolean =>
  getConnectionProtocolMeta(protocol)?.isStaticProxy ?? false

export const getConnectionProtocolLabelKey = (protocol?: string): string =>
  getConnectionProtocolMeta(protocol)?.labelKey ?? ''

export const isProxyCheapProtocol = (protocol?: string): boolean =>
  String(protocol || '').trim().toLowerCase() === 'proxy-cheap'

export const resolveProtocolBaseUrlOnSwitch = (
  currentBaseUrl: string | undefined,
  nextProtocol: string | undefined,
): string => {
  const trimmed = String(currentBaseUrl || '').trim()
  const normalizedCurrent = trimmed.toLowerCase()
  const matchesAnyDefault = CONNECTION_PROTOCOLS.some(
    (item) => item.defaultBaseUrl !== '' && item.defaultBaseUrl.toLowerCase() === normalizedCurrent,
  )
  if (!trimmed || matchesAnyDefault) {
    return getConnectionProtocolMeta(nextProtocol)?.defaultBaseUrl ?? ''
  }
  return trimmed
}

type AdminDisplayLocale = 'zh-CN' | 'zh-TW' | 'en-US'

const ADMIN_DISPLAY_LOCALES: readonly AdminDisplayLocale[] = ['zh-CN', 'zh-TW', 'en-US']

const COUNTRY_CODE_ALIASES: Record<string, string> = {
  UK: 'GB',
}

const EXCLUDED_COUNTRY_REGION_CODES = new Set([
  'AA', 'AC', 'AN', 'BU', 'CP', 'CQ', 'CS', 'DD', 'DG', 'EA', 'EU', 'EZ',
  'FX', 'IC', 'QO', 'SU', 'TA', 'TP', 'UN', 'XA', 'XB', 'YD', 'YU', 'ZR', 'ZZ',
])

const CANONICAL_STATIC_IP_COUNTRY_NAMES: Record<string, Record<AdminDisplayLocale, string>> = {
  US: { 'zh-CN': '美国', 'zh-TW': '美國', 'en-US': 'United States' },
  CA: { 'zh-CN': '加拿大', 'zh-TW': '加拿大', 'en-US': 'Canada' },
  MX: { 'zh-CN': '墨西哥', 'zh-TW': '墨西哥', 'en-US': 'Mexico' },
  JP: { 'zh-CN': '日本', 'zh-TW': '日本', 'en-US': 'Japan' },
  SG: { 'zh-CN': '新加坡', 'zh-TW': '新加坡', 'en-US': 'Singapore' },
  HK: { 'zh-CN': '中国香港', 'zh-TW': '中國香港', 'en-US': 'Hong Kong' },
  TW: { 'zh-CN': '中国台湾', 'zh-TW': '中國台灣', 'en-US': 'Taiwan' },
  MO: { 'zh-CN': '中国澳门', 'zh-TW': '中國澳門', 'en-US': 'Macao' },
  KR: { 'zh-CN': '韩国', 'zh-TW': '韓國', 'en-US': 'South Korea' },
  AU: { 'zh-CN': '澳大利亚', 'zh-TW': '澳洲', 'en-US': 'Australia' },
  MY: { 'zh-CN': '马来西亚', 'zh-TW': '馬來西亞', 'en-US': 'Malaysia' },
  TH: { 'zh-CN': '泰国', 'zh-TW': '泰國', 'en-US': 'Thailand' },
  VN: { 'zh-CN': '越南', 'zh-TW': '越南', 'en-US': 'Vietnam' },
  ID: { 'zh-CN': '印度尼西亚', 'zh-TW': '印尼', 'en-US': 'Indonesia' },
  PH: { 'zh-CN': '菲律宾', 'zh-TW': '菲律賓', 'en-US': 'Philippines' },
  IN: { 'zh-CN': '印度', 'zh-TW': '印度', 'en-US': 'India' },
  GB: { 'zh-CN': '英国', 'zh-TW': '英國', 'en-US': 'United Kingdom' },
  DE: { 'zh-CN': '德国', 'zh-TW': '德國', 'en-US': 'Germany' },
  FR: { 'zh-CN': '法国', 'zh-TW': '法國', 'en-US': 'France' },
  NL: { 'zh-CN': '荷兰', 'zh-TW': '荷蘭', 'en-US': 'Netherlands' },
  IT: { 'zh-CN': '意大利', 'zh-TW': '義大利', 'en-US': 'Italy' },
  ES: { 'zh-CN': '西班牙', 'zh-TW': '西班牙', 'en-US': 'Spain' },
  PL: { 'zh-CN': '波兰', 'zh-TW': '波蘭', 'en-US': 'Poland' },
  SE: { 'zh-CN': '瑞典', 'zh-TW': '瑞典', 'en-US': 'Sweden' },
  CH: { 'zh-CN': '瑞士', 'zh-TW': '瑞士', 'en-US': 'Switzerland' },
  BR: { 'zh-CN': '巴西', 'zh-TW': '巴西', 'en-US': 'Brazil' },
  AR: { 'zh-CN': '阿根廷', 'zh-TW': '阿根廷', 'en-US': 'Argentina' },
  TR: { 'zh-CN': '土耳其', 'zh-TW': '土耳其', 'en-US': 'Turkey' },
  AE: { 'zh-CN': '阿联酋', 'zh-TW': '阿聯酋', 'en-US': 'United Arab Emirates' },
  ZA: { 'zh-CN': '南非', 'zh-TW': '南非', 'en-US': 'South Africa' },
}

const EXTRA_COUNTRY_NAME_ALIASES: Record<string, readonly string[]> = {
  US: ['USA', 'UNITED STATES OF AMERICA'],
  GB: ['UK', 'GBR', 'GREAT BRITAIN'],
  KR: ['KOR', 'KOREA', 'REPUBLIC OF KOREA'],
  AE: ['ARE', 'UAE'],
  CZ: ['CZE', 'CZECH REPUBLIC'],
  TR: ['TUR', 'TÜRKIYE', 'TURKIYE'],
  HK: ['HKG', 'HONGKONG', 'HONG KONG SAR', 'HONG KONG SAR CHINA', '中国香港特别行政区', '香港'],
  TW: ['TWN', '台湾', '台灣'],
  MO: ['MAC', 'MACAU', 'MACAO SAR', 'MACAO SAR CHINA', 'MACAU SAR CHINA', '中国澳门特别行政区', '澳门', '澳門'],
  NL: ['NLD', 'HOLLAND'],
  RU: ['RUS', 'RUSSIAN FEDERATION'],
}

const adminRegionDisplayNamesCache = new Map<AdminDisplayLocale, Intl.DisplayNames | null>()

const resolveAdminDisplayLocale = (locale: string): AdminDisplayLocale => {
  const lower = String(locale || '').trim().replace('_', '-').toLowerCase()
  if (lower.startsWith('zh-tw') || lower.startsWith('zh-hk') || lower.startsWith('zh-mo')) {
    return 'zh-TW'
  }
  if (lower === 'en' || lower.startsWith('en-')) {
    return 'en-US'
  }
  return 'zh-CN'
}

const getAdminRegionDisplayNames = (locale: AdminDisplayLocale): Intl.DisplayNames | null => {
  if (adminRegionDisplayNamesCache.has(locale)) {
    return adminRegionDisplayNamesCache.get(locale) ?? null
  }
  let instance: Intl.DisplayNames | null = null
  if (typeof Intl !== 'undefined' && typeof Intl.DisplayNames === 'function') {
    try {
      instance = new Intl.DisplayNames([locale], {
        type: 'region',
        style: locale === 'en-US' ? 'long' : 'short',
        fallback: 'none',
      })
    } catch {
      instance = null
    }
  }
  adminRegionDisplayNamesCache.set(locale, instance)
  return instance
}

const normalizeCanonicalCountryCode = (code: string): string => {
  const upper = String(code || '').trim().toUpperCase()
  return COUNTRY_CODE_ALIASES[upper] || upper
}

const isUsableIsoCountryCode = (code: string): boolean => {
  if (!/^[A-Z]{2}$/.test(code) || EXCLUDED_COUNTRY_REGION_CODES.has(code)) return false
  if (code >= 'QM' && code <= 'QZ') return false
  if (code >= 'XA' && code <= 'XZ' && code !== 'XK') return false
  return true
}

const normalizeCountryNameToken = (value: string): string => value.trim().replace(/\s+/g, ' ').toUpperCase()

const isUntranslatedCountryLabel = (rawCode: string, normalizedCode: string, explicitName: string): boolean => {
  const token = normalizeCountryNameToken(explicitName)
  if (!token) return true
  if (rawCode && token === rawCode) return true
  if (normalizedCode && token === normalizedCode) return true
  if (!normalizedCode) return false
  const canonical = CANONICAL_STATIC_IP_COUNTRY_NAMES[normalizedCode]
  if (canonical) {
    for (const val of Object.values(canonical)) {
      if (normalizeCountryNameToken(val) === token) return true
    }
  }
  const aliases = EXTRA_COUNTRY_NAME_ALIASES[normalizedCode]
  if (aliases && aliases.some((alias) => normalizeCountryNameToken(alias) === token)) {
    return true
  }
  if (isUsableIsoCountryCode(normalizedCode)) {
    for (const loc of ADMIN_DISPLAY_LOCALES) {
      const intlLabel = String(getAdminRegionDisplayNames(loc)?.of(normalizedCode) || '').trim()
      if (intlLabel && normalizeCountryNameToken(intlLabel) === token) return true
    }
  }
  return false
}

const extractDegenerateMapValue = (value: Record<string, string>): string | null => {
  const vals = Object.values(value)
    .map((v) => String(v || '').trim())
    .filter(Boolean)
  if (vals.length === 0) return ''
  const first = vals[0]!
  if (vals.every((v) => normalizeCountryNameToken(v) === normalizeCountryNameToken(first))) {
    return first
  }
  return null
}

export const getStaticIPCountryName = (code: string, name: string, locale: string): string => {
  const rawCode = String(code || '').trim().toUpperCase()
  const region = normalizeCanonicalCountryCode(rawCode)
  const trimmedName = String(name || '').trim()
  if (trimmedName && !isUntranslatedCountryLabel(rawCode, region, trimmedName)) {
    return trimmedName
  }
  const displayLocale = resolveAdminDisplayLocale(locale)
  const canonical = CANONICAL_STATIC_IP_COUNTRY_NAMES[region]?.[displayLocale]
  if (canonical) return canonical
  if (isUsableIsoCountryCode(region)) {
    const resolved = String(getAdminRegionDisplayNames(displayLocale)?.of(region) || '').trim()
    if (resolved && resolved.toUpperCase() !== region) {
      return resolved
    }
  }
  return trimmedName || rawCode
}

const buildLocaleFallbacks = (locale: string): string[] => {
  const normalized = String(locale || '').trim().replace('_', '-')
  const lower = normalized.toLowerCase()
  const candidates = new Set<string>()
  if (normalized) candidates.add(normalized)
  if (lower.startsWith('zh-tw') || lower.startsWith('zh-hk') || lower.startsWith('zh-mo')) {
    candidates.add('zh-TW')
    candidates.add('zh-CN')
    candidates.add('zh')
    candidates.add('en-US')
  } else if (lower.startsWith('zh')) {
    candidates.add('zh-CN')
    candidates.add('zh')
    candidates.add('zh-TW')
    candidates.add('en-US')
  } else if (lower.startsWith('en')) {
    candidates.add('en-US')
    candidates.add('en')
    candidates.add('zh-CN')
    candidates.add('zh-TW')
  } else {
    candidates.add('zh-CN')
    candidates.add('zh-TW')
    candidates.add('en-US')
  }
  return Array.from(candidates)
}

const pickLocalizedMapText = (
  value: Record<string, string> | string | undefined | null,
  locale: string,
): string => {
  if (!value) return ''
  if (typeof value === 'string') return value.trim()
  for (const key of buildLocaleFallbacks(locale)) {
    const candidate = value[key]
    if (typeof candidate === 'string' && candidate.trim() !== '') {
      return candidate.trim()
    }
  }
  for (const candidate of Object.values(value)) {
    if (typeof candidate === 'string' && candidate.trim() !== '') {
      return candidate.trim()
    }
  }
  return ''
}

export interface ParsedStaticIPSpecKey {
  line_code: string
  country_code: string
  city_code: string
  bandwidth_mbps: number
}

export const parseStaticIPSpecKey = (specKey?: string): ParsedStaticIPSpecKey | null => {
  const trimmed = String(specKey || '').trim()
  if (!trimmed) return null
  const parts = trimmed.split(':')
  if (parts.length === 4) {
    const lineCode = (parts[0] || '').trim()
    const countryCode = (parts[1] || '').trim().toUpperCase()
    const cityCode = (parts[2] || '').trim().toUpperCase()
    const bwMatch = /^(\d+)m?$/i.exec((parts[3] || '').trim())
    if (!lineCode || !countryCode || !cityCode || !bwMatch) return null
    return {
      line_code: lineCode,
      country_code: countryCode,
      city_code: cityCode,
      bandwidth_mbps: Number(bwMatch[1]),
    }
  }
  if (parts.length === 6) {
    const lineCode = (parts[0] || '').trim()
    const countryCode = (parts[2] || '').trim().toUpperCase()
    const cityCode = (parts[3] || '').trim().toUpperCase()
    const nativePart = (parts[4] || '').trim()
    const bwMatch = /^(\d+)m?$/i.exec((parts[5] || '').trim())
    if (!lineCode || !countryCode || !/^\d+$/.test(nativePart) || !bwMatch) return null
    return {
      line_code: lineCode,
      country_code: countryCode,
      city_code: cityCode,
      bandwidth_mbps: Number(bwMatch[1]),
    }
  }
  return null
}

export interface ParsedStaticIPSKUCode {
  country_code: string
  city_code: string
  bandwidth_mbps: number
  duration_days: number
}

export const parseStaticIPSKUCode = (skuCode?: string): ParsedStaticIPSKUCode | null => {
  const normalized = String(skuCode || '').trim().toUpperCase()
  if (!normalized) return null
  const withBandwidth = /^([A-Z]{2})-([A-Z0-9_-]+)-(\d+)M-(\d+)D$/.exec(normalized)
  if (withBandwidth) {
    const durationDays = Number(withBandwidth[4])
    if (durationDays <= 0) return null
    return {
      country_code: withBandwidth[1]!,
      city_code: withBandwidth[2]!,
      bandwidth_mbps: Number(withBandwidth[3]),
      duration_days: durationDays,
    }
  }
  const withoutBandwidth = /^([A-Z]{2})-([A-Z0-9_-]+)-(\d+)D$/.exec(normalized)
  if (withoutBandwidth) {
    const durationDays = Number(withoutBandwidth[3])
    if (durationDays <= 0) return null
    return {
      country_code: withoutBandwidth[1]!,
      city_code: withoutBandwidth[2]!,
      bandwidth_mbps: 0,
      duration_days: durationDays,
    }
  }
  return null
}

export const buildStaticIPRenewSpecKey = (
  lineCode: string,
  countryCode: string,
  cityCode: string,
  bandwidthMbps: number,
): string => {
  const line = String(lineCode || '').trim().toLowerCase()
  const country = String(countryCode || '').trim().toUpperCase()
  if (!line || !country) return ''
  const city = String(cityCode || '').trim().toUpperCase() || 'RANDOM'
  const parsedBw = Number(bandwidthMbps)
  const bw = Number.isFinite(parsedBw) && parsedBw > 0 ? Math.trunc(parsedBw) : 0
  return `${line}:${country}:${city}:${bw}m`
}

export const resolveStaticIPCountryDisplayName = (
  code: string | undefined,
  localizedName: Record<string, string> | string | undefined,
  locale: string,
  catalogCountries?: StaticIPCatalogCountryOption[],
): string => {
  const rawCode = String(code || '').trim().toUpperCase()
  const upperCode = normalizeCanonicalCountryCode(rawCode)
  if (localizedName && typeof localizedName === 'object') {
    const degenerate = extractDegenerateMapValue(localizedName)
    if (degenerate === null) {
      const directName = pickLocalizedMapText(localizedName, locale)
      if (directName && (!rawCode || directName.toUpperCase() !== rawCode) && (!upperCode || directName.toUpperCase() !== upperCode)) {
        return directName
      }
    } else if (degenerate && !isUntranslatedCountryLabel(rawCode, upperCode, degenerate)) {
      return degenerate
    }
  } else if (typeof localizedName === 'string') {
    const trimmed = localizedName.trim()
    if (trimmed && !isUntranslatedCountryLabel(rawCode, upperCode, trimmed)) {
      return trimmed
    }
  }
  if (upperCode && Array.isArray(catalogCountries) && catalogCountries.length > 0) {
    const matched = catalogCountries.find((item) => normalizeCanonicalCountryCode(item.code || '') === upperCode)
    const catalogName = pickLocalizedMapText(matched?.name, locale)
    if (catalogName && catalogName.toUpperCase() !== upperCode && catalogName.toUpperCase() !== rawCode) {
      return catalogName
    }
  }
  if (upperCode) {
    const resolved = getStaticIPCountryName(rawCode, '', locale)
    if (resolved && resolved.toUpperCase() !== upperCode && resolved.toUpperCase() !== rawCode) {
      return resolved
    }
  }
  const fallbackDirect = pickLocalizedMapText(localizedName, locale)
  return fallbackDirect || rawCode
}

export const resolveStaticIPCityDisplayName = (
  countryCode: string | undefined,
  cityCode: string | undefined,
  localizedName: Record<string, string> | string | undefined,
  locale: string,
  catalogCountries?: StaticIPCatalogCountryOption[],
  randomCityLabel?: string,
): string => {
  const upperCountry = String(countryCode || '').trim().toUpperCase()
  const rawCity = String(cityCode || '').trim()
  const upperCity = rawCity.toUpperCase()
  const directName = pickLocalizedMapText(localizedName, locale)
  if (directName && directName.toUpperCase() !== upperCity && (upperCity !== 'RANDOM' || directName.toUpperCase() !== 'RANDOM')) {
    return directName
  }
  if (upperCity && Array.isArray(catalogCountries) && catalogCountries.length > 0) {
    const country = upperCountry
      ? catalogCountries.find((item) => String(item.code || '').trim().toUpperCase() === upperCountry)
      : undefined
    const searchPool = country ? [country] : catalogCountries
    for (const entry of searchPool) {
      const matchedCity = entry.cities?.find((c) => String(c.code || '').trim().toUpperCase() === upperCity)
      if (matchedCity) {
        const catalogCityName = pickLocalizedMapText(matchedCity.name, locale)
        if (catalogCityName && catalogCityName.toUpperCase() !== upperCity) {
          return catalogCityName
        }
      }
    }
  }
  if (upperCity === 'RANDOM') {
    return String(randomCityLabel || '').trim() || rawCity
  }
  return rawCity || directName
}

export interface StaticIPSpecSummaryInput extends StaticIPSpecDisplay {
  sku_code?: string
  spec_key?: string
  renew_spec_key?: string
  duration_days?: number
  mbps?: number
}

export interface StaticIPSpecSummaryOptions {
  locale: string
  catalogCountries?: StaticIPCatalogCountryOption[]
  randomCityLabel?: string
  formatDuration?: (days: number) => string
  includeDuration?: boolean
}

export const formatStaticIPSpecSummary = (
  input: StaticIPSpecSummaryInput,
  options: StaticIPSpecSummaryOptions,
): string => {
  const parsedSpec = parseStaticIPSpecKey(input.renew_spec_key || input.spec_key)
  const parsedSku = parseStaticIPSKUCode(input.sku_code)

  const countryCode = String(input.country_code || parsedSpec?.country_code || parsedSku?.country_code || '').trim().toUpperCase()
  const cityCode = String(input.city_code || parsedSpec?.city_code || parsedSku?.city_code || '').trim().toUpperCase()
  const bandwidthMbps =
    (typeof input.bandwidth_mbps === 'number' && input.bandwidth_mbps > 0 ? input.bandwidth_mbps : 0)
    || (typeof input.mbps === 'number' && input.mbps > 0 ? input.mbps : 0)
    || parsedSpec?.bandwidth_mbps
    || parsedSku?.bandwidth_mbps
    || 0
  const durationDays =
    (typeof input.duration_days === 'number' && input.duration_days > 0 ? input.duration_days : 0)
    || parsedSku?.duration_days
    || 0

  const parts: string[] = []
  const countryDisplay = resolveStaticIPCountryDisplayName(
    countryCode,
    input.country_name,
    options.locale,
    options.catalogCountries,
  )
  if (countryDisplay) {
    parts.push(countryDisplay)
  }

  const cityDisplay = resolveStaticIPCityDisplayName(
    countryCode,
    cityCode,
    input.city_name,
    options.locale,
    options.catalogCountries,
    options.randomCityLabel,
  )
  if (cityDisplay) {
    parts.push(cityDisplay)
  }

  if (bandwidthMbps > 0) {
    parts.push(`${Math.trunc(bandwidthMbps)}M`)
  }

  if (options.includeDuration !== false && durationDays > 0) {
    const formattedDuration = options.formatDuration
      ? options.formatDuration(durationDays)
      : `${durationDays}d`
    if (formattedDuration) {
      parts.push(formattedDuration)
    }
  }

  if (parts.length > 0) {
    return parts.join(' · ')
  }
  return String(input.sku_code || input.renew_spec_key || input.spec_key || '').trim() || '-'
}

const NON_COUNTRY_REGION_CODES = new Set(['EU', 'EZ', 'QO', 'UN', 'XA', 'XB', 'ZZ'])
const intlCountryNameIndexCache = new Map<string, Map<string, string>>()

const getIntlCountryNameIndex = (locale: string): Map<string, string> => {
  const cacheKey = String(locale || 'en-US').trim() || 'en-US'
  const cached = intlCountryNameIndexCache.get(cacheKey)
  if (cached) return cached

  const index = new Map<string, string>()
  if (typeof Intl.DisplayNames === 'function') {
    const displayNames = new Intl.DisplayNames([cacheKey], { type: 'region', fallback: 'none' })
    for (let first = 65; first <= 90; first += 1) {
      for (let second = 65; second <= 90; second += 1) {
        const code = String.fromCharCode(first, second)
        if (NON_COUNTRY_REGION_CODES.has(code)) continue
        const label = displayNames.of(code)
        if (label && label.toUpperCase() !== code) {
          index.set(label.trim().toLowerCase(), code)
        }
      }
    }
  }
  intlCountryNameIndexCache.set(cacheKey, index)
  return index
}

const isKnownIsoCountryCode = (code: string, catalogCountries?: StaticIPCatalogCountryOption[]): boolean => {
  const upper = code.trim().toUpperCase()
  if (!/^[A-Z]{2}$/.test(upper) || NON_COUNTRY_REGION_CODES.has(upper)) return false
  if (catalogCountries?.some((item) => String(item.code || '').trim().toUpperCase() === upper)) {
    return true
  }
  if (typeof Intl.DisplayNames === 'function') {
    const label = new Intl.DisplayNames(['en-US'], { type: 'region', fallback: 'none' }).of(upper)
    return Boolean(label && label.toUpperCase() !== upper)
  }
  return false
}

export const resolveStaticIPCountryCodeInput = (
  raw: string,
  locale: string,
  catalogCountries?: StaticIPCatalogCountryOption[],
): string => {
  const trimmed = String(raw || '').trim()
  if (!trimmed) return ''
  if (/^[a-zA-Z]{2}$/.test(trimmed)) {
    return trimmed.toUpperCase()
  }

  const parenMatch = /\(([A-Za-z]{2})\)\s*$/.exec(trimmed)
  if (parenMatch && isKnownIsoCountryCode(parenMatch[1]!, catalogCountries)) {
    return parenMatch[1]!.toUpperCase()
  }
  const suffixMatch = /[·•\-\s]+([A-Za-z]{2})$/.exec(trimmed)
  if (suffixMatch && isKnownIsoCountryCode(suffixMatch[1]!, catalogCountries)) {
    return suffixMatch[1]!.toUpperCase()
  }

  const needle = trimmed.toLowerCase()
  if (Array.isArray(catalogCountries) && catalogCountries.length > 0) {
    for (const item of catalogCountries) {
      const code = String(item.code || '').trim().toUpperCase()
      if (!code) continue
      for (const nameVal of Object.values(item.name || {})) {
        if (typeof nameVal === 'string' && nameVal.trim().toLowerCase() === needle) {
          return code
        }
      }
    }
  }

  const localesToCheck = Array.from(new Set([locale, 'zh-CN', 'zh-TW', 'en-US'].filter(Boolean)))
  for (const loc of localesToCheck) {
    const exact = getIntlCountryNameIndex(loc).get(needle)
    if (exact) return exact
  }

  if (needle.length >= 2) {
    let bestCode = ''
    let bestLen = Infinity
    if (Array.isArray(catalogCountries) && catalogCountries.length > 0) {
      for (const item of catalogCountries) {
        const code = String(item.code || '').trim().toUpperCase()
        if (!code) continue
        for (const nameVal of Object.values(item.name || {})) {
          const normalized = typeof nameVal === 'string' ? nameVal.trim().toLowerCase() : ''
          if (normalized && normalized.includes(needle) && normalized.length < bestLen) {
            bestLen = normalized.length
            bestCode = code
          }
        }
      }
      if (bestCode) return bestCode
    }
    for (const loc of localesToCheck) {
      for (const [label, code] of getIntlCountryNameIndex(loc).entries()) {
        if (label.includes(needle) && label.length < bestLen) {
          bestLen = label.length
          bestCode = code
        }
      }
    }
    if (bestCode) return bestCode
  }

  return trimmed.toUpperCase()
}

export const isValidStaticIPCountryCode = (
  code: string,
  catalogCountries?: StaticIPCatalogCountryOption[],
): boolean => isKnownIsoCountryCode(code, catalogCountries)

const STATIC_IP_PROXY_TYPE_LABEL_KEYS: Record<string, string> = {
  residential: 'staticIpSupply.lines.categories.residential',
  staticresidential: 'staticIpSupply.lines.categories.residential',
  isp: 'staticIpSupply.lines.categories.residential',
  datacenter: 'staticIpSupply.lines.categories.datacenter',
  staticdatacenter: 'staticIpSupply.lines.categories.datacenter',
  dc: 'staticIpSupply.lines.categories.datacenter',
  mobile: 'staticIpSupply.lines.categories.mobile',
  staticmobile: 'staticIpSupply.lines.categories.mobile',
}

export const getStaticIPProxyTypeLabelKey = (proxyType?: string): string => {
  const key = String(proxyType || '').trim().toLowerCase()
  return STATIC_IP_PROXY_TYPE_LABEL_KEYS[key] ?? ''
}

export const supportsCategoryMarkups = (protocol?: string): boolean => {
  const key = String(protocol || '').trim().toLowerCase()
  return CONNECTION_PROTOCOL_MAP.get(key)?.supportsCategoryMarkups ?? true
}

export interface StaticIPCapabilityItem {
  key: keyof AdminStaticIPCapabilities
  labelKey: string
}

export const STATIC_IP_CAPABILITY_ITEMS: StaticIPCapabilityItem[] = [
  { key: 'supports_renew', labelKey: 'staticIps.capabilities.supports_renew' },
  { key: 'supports_catalog_sync', labelKey: 'staticIps.capabilities.supports_catalog_sync' },
  { key: 'supports_change_password', labelKey: 'staticIps.capabilities.supports_change_password' },
  { key: 'supports_change_bandwidth', labelKey: 'staticIps.capabilities.supports_change_bandwidth' },
  { key: 'supports_replace_ip', labelKey: 'staticIps.capabilities.supports_replace_ip' },
  { key: 'supports_per_ip_whitelist', labelKey: 'staticIps.capabilities.supports_per_ip_whitelist' },
  { key: 'supports_cancel_order', labelKey: 'staticIps.capabilities.supports_cancel_order' },
  { key: 'supports_webhook', labelKey: 'staticIps.capabilities.supports_webhook' },
  { key: 'idempotent_on_req_order_no', labelKey: 'staticIps.capabilities.idempotent_on_req_order_no' },
]

const roundToScale = (value: number, scale: number): number => {
  const factor = 10 ** scale
  const cleaned = Number(value.toPrecision(12))
  return Math.round((cleaned + Number.EPSILON) * factor) / factor
}

const parseFiniteNumber = (value: unknown): number | null => {
  if (value === null || value === undefined || value === '') return null
  const num = Number(String(value).trim())
  return Number.isFinite(num) ? num : null
}

export type StaticIPPriceRoundingMode = 'none' | 'ceil_int' | 'ceil_tenth'

const normalizePriceRoundingMode = (mode?: string): StaticIPPriceRoundingMode => {
  const normalized = String(mode || 'none').trim()
  if (normalized === 'ceil_int' || normalized === 'ceil_tenth') {
    return normalized
  }
  return 'none'
}

const PRICE_ROUNDING_MODE_LABEL_KEYS: Record<StaticIPPriceRoundingMode, string> = {
  none: 'siteConnections.form.roundingNone',
  ceil_int: 'siteConnections.form.roundingCeilInt',
  ceil_tenth: 'siteConnections.form.roundingCeilTenth',
}

export const getPriceRoundingModeLabelKey = (mode?: string): string =>
  PRICE_ROUNDING_MODE_LABEL_KEYS[normalizePriceRoundingMode(mode)]

export interface LocalPricePreviewOptions {
  durationDays?: number | string | null
  base30dUpstreamPrice?: string | number | null
  minProfitPer30d?: string | number | null
  durationDiscounts?: Record<string, number | string> | null
}

export const extractStaticIPPricingConfig = (
  extraConfig?: Record<string, unknown> | null,
): AdminStaticIPPricingConfig | null => {
  if (!extraConfig || typeof extraConfig !== 'object' || Array.isArray(extraConfig)) {
    return null
  }
  const raw = extraConfig.static_ip_pricing
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    return null
  }
  return raw as AdminStaticIPPricingConfig
}

export const isActiveStaticIPDiscountRate = (rate: string | number | null | undefined): boolean => {
  const n = parseFiniteNumber(rate)
  return n !== null && n > 0 && n < 100
}

export const formatStaticIPDiscountRate = (rate: string | number | null | undefined): string => {
  const n = parseFiniteNumber(rate)
  if (n === null) return ''
  return String(roundToScale(n, 2))
}

const applyPriceRounding = (
  value: number,
  roundingMode?: StaticIPPriceRoundingMode | string,
): number => {
  const cleaned = Number(value.toPrecision(12))
  if (cleaned < 0) return 0
  switch (normalizePriceRoundingMode(roundingMode)) {
    case 'ceil_int': {
      const floored = Math.floor(cleaned)
      if (Math.abs(cleaned - floored) < 1e-9) {
        return floored
      }
      return Math.ceil(cleaned)
    }
    case 'ceil_tenth': {
      const scaled = Number((cleaned * 10).toPrecision(12))
      const floored = Math.floor(scaled)
      if (Math.abs(scaled - floored) < 1e-9) {
        return roundToScale(floored / 10, 1)
      }
      return roundToScale(Math.ceil(scaled) / 10, 1)
    }
    case 'none':
      return roundToScale(cleaned, 2)
  }
}

const resolveDurationDiscountRate = (
  durationDiscounts: Record<string, number | string> | null | undefined,
  effectiveDays: number,
): number | null => {
  if (!durationDiscounts || typeof durationDiscounts !== 'object' || Array.isArray(durationDiscounts)) {
    return null
  }
  const rate = parseFiniteNumber(durationDiscounts[String(effectiveDays)])
  if (rate === null || rate <= 0 || rate >= 100) {
    return null
  }
  return rate
}

export const calculateLocalPricePreview = (
  upstreamPrice: string | number | null | undefined,
  exchangeRate: string | number | null | undefined,
  markupPercent: string | number | null | undefined,
  roundingMode?: StaticIPPriceRoundingMode | string,
  options?: LocalPricePreviewOptions,
): number | null => {
  const base = parseFiniteNumber(upstreamPrice)
  if (base === null || base <= 0) return null

  const parsedRate = parseFiniteNumber(exchangeRate)
  const effectiveExchangeRate = parsedRate !== null && parsedRate > 0 ? parsedRate : 1
  const markup = parseFiniteNumber(markupPercent) ?? 0
  const parsedDays = parseFiniteNumber(options?.durationDays)
  const effectiveDays = parsedDays !== null && Math.trunc(parsedDays) > 0 ? Math.trunc(parsedDays) : 30
  const parsedMinProfit = parseFiniteNumber(options?.minProfitPer30d)
  const minProfit30d = parsedMinProfit !== null && parsedMinProfit > 0 ? roundToScale(parsedMinProfit, 2) : 0
  const discountRate = resolveDurationDiscountRate(options?.durationDiscounts, effectiveDays)

  const localCostRaw = Number((base * effectiveExchangeRate).toPrecision(12))
  const markupMultiplier = 1 + markup / 100

  if (discountRate === null) {
    const markupRaw = Math.max(0, Number((localCostRaw * markupMultiplier).toPrecision(12)))
    const floorRaw = Number((localCostRaw + (minProfit30d * effectiveDays) / 30).toPrecision(12))
    const floorApplied = minProfit30d > 0 && floorRaw > markupRaw
    const rawRetail = Math.max(markupRaw, floorRaw)
    if (markup === 0 && !floorApplied) {
      return roundToScale(localCostRaw, 2)
    }
    return applyPriceRounding(rawRetail, roundingMode)
  }

  const parsedBase30d = parseFiniteNumber(options?.base30dUpstreamPrice)
  const anchor30dUpstream =
    parsedBase30d !== null && parsedBase30d > 0
      ? parsedBase30d
      : Number(((base * 30) / effectiveDays).toPrecision(12))
  const cost30dRaw = Number((anchor30dUpstream * effectiveExchangeRate).toPrecision(12))
  const markup30d = Math.max(0, Number((cost30dRaw * markupMultiplier).toPrecision(12)))
  const floor30d = Number((cost30dRaw + minProfit30d).toPrecision(12))
  const floorApplied = minProfit30d > 0 && floor30d > markup30d
  const p30Raw = Math.max(markup30d, floor30d)

  const p30 =
    markup === 0 && !floorApplied
      ? roundToScale(cost30dRaw, 2)
      : applyPriceRounding(p30Raw, roundingMode)

  const pTarget = Number(((p30 * effectiveDays * discountRate) / 3000).toPrecision(12))
  const rawRetail = Math.max(pTarget, localCostRaw)
  return applyPriceRounding(rawRetail, roundingMode)
}

export interface FlattenedStaticProxyAreaOption {
  key: string
  label: string
  area_code: string
  area_name: string
  country_code: string
  country_name: string
  city_code: string
  city_name: string
  level: number
}

interface AreaPathState {
  area_code: string
  area_name: string
  country_code: string
  country_name: string
  city_code: string
  city_name: string
}

export const flattenStaticProxyAreas = (
  nodes: AdminStaticProxyAreaNode[] | null | undefined,
  locale?: string,
): FlattenedStaticProxyAreaOption[] => {
  if (!Array.isArray(nodes) || nodes.length === 0) return []

  const options: FlattenedStaticProxyAreaOption[] = []

  const walk = (list: AdminStaticProxyAreaNode[], depth: number, path: AreaPathState) => {
    const sorted = [...list].sort(
      (a, b) => (a.sort_code ?? 0) - (b.sort_code ?? 0) || String(a.code).localeCompare(String(b.code)),
    )
    for (const node of sorted) {
      const code = String(node.code || '').trim()
      const name = String(node.name || '').trim()
      const next: AreaPathState = { ...path }
      const effectiveLevel = node.level > 0 ? node.level : depth + 1

      if (effectiveLevel === 1) {
        next.area_code = code
        next.area_name = name || code
      } else if (effectiveLevel === 2) {
        next.country_code = code
        next.country_name = name || code
      } else {
        next.city_code = code
        next.city_name = name || code
      }

      if (Array.isArray(node.children) && node.children.length > 0) {
        walk(node.children, depth + 1, next)
      } else {
        const countryLabel = locale
          ? getStaticIPCountryName(next.country_code, next.country_name, locale)
          : (next.country_name || next.country_code)
        const cityLabel = locale
          ? resolveStaticIPCityDisplayName(next.country_code, next.city_code, next.city_name, locale)
          : (next.city_name || next.city_code)
        const labelParts = [
          next.area_name || next.area_code,
          countryLabel,
          cityLabel,
        ].filter(Boolean)
        const key = `${next.area_code}:${next.country_code}:${next.city_code}`
        options.push({
          key,
          label: labelParts.join(' / ') || code || name,
          ...next,
          level: effectiveLevel,
        })
      }
    }
  }

  walk(nodes, 0, {
    area_code: '',
    area_name: '',
    country_code: '',
    country_name: '',
    city_code: '',
    city_name: '',
  })

  return options
}

export interface StaticIPRenewPlanDraft {
  provider_plan_id: string
  name: string
  duration_days: number | string
  upstream_price: string | number
  upstream_currency: string
  price_amount: string | number
  currency: string
  auto_pricing: boolean
  is_active: boolean
  sort_order: number | string
}

export const createEmptyRenewPlanDraft = (sortOrder = 0): StaticIPRenewPlanDraft => ({
  provider_plan_id: '',
  name: '',
  duration_days: 30,
  upstream_price: '',
  upstream_currency: 'USD',
  price_amount: '',
  currency: '',
  auto_pricing: true,
  is_active: true,
  sort_order: sortOrder,
})

const normalizeOptionalDecimal = (raw: string | number | null | undefined): string | undefined => {
  if (raw === null || raw === undefined) return undefined
  const trimmed = String(raw).trim()
  if (!trimmed) return undefined
  const num = Number(trimmed)
  if (!Number.isFinite(num)) return undefined
  return trimmed
}

const normalizeSafeInt = (raw: string | number | null | undefined, fallback = 0): number => {
  const num = parseFiniteNumber(raw)
  if (num === null) return fallback
  return Math.trunc(num)
}

export const normalizeRenewPlansInput = (
  drafts: StaticIPRenewPlanDraft[],
): AdminStaticIPRenewPlanInput[] =>
  drafts.map((plan, index) => {
    const item: AdminStaticIPRenewPlanInput = {
      provider_plan_id: String(plan.provider_plan_id || '').trim(),
      name: String(plan.name || '').trim(),
      duration_days: Math.max(0, normalizeSafeInt(plan.duration_days, 0)),
      auto_pricing: Boolean(plan.auto_pricing),
      is_active: plan.is_active !== false,
      sort_order: normalizeSafeInt(plan.sort_order, index),
    }

    const upstreamPrice = normalizeOptionalDecimal(plan.upstream_price)
    if (upstreamPrice !== undefined) {
      item.upstream_price = upstreamPrice
    }

    const upstreamCurrency = String(plan.upstream_currency || '').trim().toUpperCase()
    if (upstreamCurrency) {
      item.upstream_currency = upstreamCurrency
    }

    const priceAmount = normalizeOptionalDecimal(plan.price_amount)
    if (priceAmount !== undefined) {
      item.price_amount = priceAmount
    }

    const currency = String(plan.currency || '').trim().toUpperCase()
    if (currency) {
      item.currency = currency
    }

    return item
  })

export interface BindSKUFormInput {
  connection_id: number | string
  local_product_id: number | string
  local_sku_id: number | string
  spec: Partial<AdminStaticIPSpec>
  upstream_price?: string | number | null
  local_price_amount?: string | number | null
  local_cost_price_amount?: string | number | null
  auto_pricing: boolean
  replace_renew_plans: boolean
  renew_plans?: StaticIPRenewPlanDraft[]
}

export const buildBindSKUPayload = (input: BindSKUFormInput): AdminStaticIPBindSKUPayload => {
  const spec: AdminStaticIPSpec = {
    proxy_type: String(input.spec.proxy_type || '').trim(),
    area_code: String(input.spec.area_code || '').trim(),
    area_name: String(input.spec.area_name || '').trim(),
    country_code: String(input.spec.country_code || '').trim(),
    country_name: String(input.spec.country_name || '').trim(),
    city_code: String(input.spec.city_code || '').trim(),
    city_name: String(input.spec.city_name || '').trim(),
    setmeal_id: String(input.spec.setmeal_id || '').trim(),
    duration_days: Math.max(0, normalizeSafeInt(input.spec.duration_days, 0)),
    native_type: Math.max(0, normalizeSafeInt(input.spec.native_type, 0)),
    mbps: Math.max(0, normalizeSafeInt(input.spec.mbps, 0)),
    is_special_offer: Boolean(input.spec.is_special_offer),
    protocol: String(input.spec.protocol || '').trim(),
    upstream_product_id: String(input.spec.upstream_product_id || '').trim(),
  }

  const payload: AdminStaticIPBindSKUPayload = {
    connection_id: Math.max(0, normalizeSafeInt(input.connection_id, 0)),
    local_product_id: Math.max(0, normalizeSafeInt(input.local_product_id, 0)),
    local_sku_id: Math.max(0, normalizeSafeInt(input.local_sku_id, 0)),
    spec,
    auto_pricing: Boolean(input.auto_pricing),
    replace_renew_plans: Boolean(input.replace_renew_plans),
  }

  const upstreamPrice = normalizeOptionalDecimal(input.upstream_price)
  if (upstreamPrice !== undefined) {
    payload.upstream_price = upstreamPrice
  }

  const localPrice = normalizeOptionalDecimal(input.local_price_amount)
  if (localPrice !== undefined) {
    payload.local_price_amount = localPrice
  }

  const localCost = normalizeOptionalDecimal(input.local_cost_price_amount)
  if (localCost !== undefined) {
    payload.local_cost_price_amount = localCost
  }

  if (input.replace_renew_plans || (Array.isArray(input.renew_plans) && input.renew_plans.length > 0)) {
    payload.renew_plans = normalizeRenewPlansInput(input.renew_plans || [])
  }

  return payload
}

export interface SaveRenewPlansFormInput {
  connection_id: number | string
  local_product_id?: number | string
  local_sku_id: number | string
  spec_key?: string
  renew_plans: StaticIPRenewPlanDraft[]
}

export const buildSaveRenewPlansPayload = (
  input: SaveRenewPlansFormInput,
): AdminStaticIPSaveRenewPlansPayload => {
  const payload: AdminStaticIPSaveRenewPlansPayload = {
    connection_id: Math.max(0, normalizeSafeInt(input.connection_id, 0)),
    local_sku_id: Math.max(0, normalizeSafeInt(input.local_sku_id, 0)),
    renew_plans: normalizeRenewPlansInput(input.renew_plans || []),
  }

  const productId = Math.max(0, normalizeSafeInt(input.local_product_id, 0))
  if (productId > 0) {
    payload.local_product_id = productId
  }

  const specKey = String(input.spec_key || '').trim()
  if (specKey) {
    payload.spec_key = specKey
  }

  return payload
}

export type ExpiryRemainingState = 'none' | 'expired' | 'expiring_soon' | 'active'

export interface ExpiryRemainingInfo {
  state: ExpiryRemainingState
  days: number
  hours: number
}

const HOUR_MS = 60 * 60 * 1000
const EXPIRING_SOON_DAYS = 7

export const formatExpiryRemaining = (
  expireAt?: string | null,
  nowMs: number = Date.now(),
): ExpiryRemainingInfo => {
  if (!expireAt) {
    return { state: 'none', days: 0, hours: 0 }
  }
  const targetMs = Date.parse(expireAt)
  if (Number.isNaN(targetMs)) {
    return { state: 'none', days: 0, hours: 0 }
  }
  const diffMs = targetMs - nowMs
  if (diffMs <= 0) {
    return { state: 'expired', days: 0, hours: 0 }
  }
  const totalHours = Math.floor(diffMs / HOUR_MS)
  const days = Math.floor(totalHours / 24)
  const hours = totalHours % 24
  return {
    state: days < EXPIRING_SOON_DAYS ? 'expiring_soon' : 'active',
    days,
    hours,
  }
}

export interface FormatStaticIPRegionOptions {
  locale?: string
  catalogCountries?: StaticIPCatalogCountryOption[]
  randomCityLabel?: string
}

export const formatStaticIPRegion = (
  item: Pick<AdminStaticIPInstance, 'area_name' | 'area_code' | 'country_name' | 'country_code' | 'city_name' | 'city_code'>,
  options?: FormatStaticIPRegionOptions,
): string => {
  let country = item.country_name || item.country_code
  let city = item.city_name || item.city_code
  if (options?.locale) {
    country = resolveStaticIPCountryDisplayName(
      item.country_code,
      item.country_name,
      options.locale,
      options.catalogCountries,
    )
    city = resolveStaticIPCityDisplayName(
      item.country_code,
      item.city_code,
      item.city_name,
      options.locale,
      options.catalogCountries,
      options.randomCityLabel,
    )
  }
  const parts: string[] = []
  if (country) parts.push(country)
  if (city && city.toLowerCase() !== country.toLowerCase()) parts.push(city)
  if (parts.length > 0) return parts.join(' / ')
  return item.area_name || item.area_code || '-'
}

export const formatStaticIPEndpoint = (
  item: Pick<AdminStaticIPInstance, 'host' | 'port' | 'exit_ip'>,
): string => {
  const host = String(item.host || item.exit_ip || '').trim()
  const port = String(item.port || '').trim()
  if (!host) return '-'
  return port ? `${host}:${port}` : host
}

export const IPDEEP_DEFAULT_BASE_URL = 'https://openapi.ipdeep.com'
export const PROXY_CHEAP_DEFAULT_BASE_URL = 'https://api.proxy-cheap.com'
export const IPDEEP_BILLING_CURRENCY = 'USD'

export const isIpdeepProtocol = (protocol?: string): boolean =>
  String(protocol || '').trim().toLowerCase() === 'ipdeep'

export type ExchangeRateValidationError = 'non_positive' | 'ipdeep_same_rate_mismatch'

export const validateConnectionExchangeRate = (
  protocol: string | undefined,
  exchangeRate: unknown,
  siteCurrency: string | undefined,
): ExchangeRateValidationError | null => {
  const meta = getConnectionProtocolMeta(protocol)
  if (meta?.billingCurrency !== 'USD') return null
  const rate = parseFiniteNumber(exchangeRate)
  if (rate === null || rate <= 0) {
    return 'non_positive'
  }
  const currency = String(siteCurrency || 'CNY').trim().toUpperCase() || 'CNY'
  if (currency !== meta.billingCurrency && rate === 1) {
    return 'ipdeep_same_rate_mismatch'
  }
  return null
}

export const parseLowBalanceThreshold = (raw: unknown): number | null => {
  if (raw === null || raw === undefined || String(raw).trim() === '') {
    return 0
  }
  const num = parseFiniteNumber(raw)
  if (num === null || num < 0) {
    return null
  }
  return num
}

export const isConnectionLowBalance = (
  balance: string | number | null | undefined,
  threshold: string | number | null | undefined,
): boolean => {
  const thresholdVal = parseFiniteNumber(threshold)
  if (thresholdVal === null || thresholdVal <= 0) {
    return false
  }
  const balanceVal = parseFiniteNumber(balance)
  if (balanceVal === null) {
    return false
  }
  return balanceVal < thresholdVal
}

export interface ConnectionBalanceDisplay {
  amount: string | null
  currency: string
  formatted: string
  syncedAt: string | null
  isLow: boolean
}

export const resolveConnectionBalance = (
  conn: Pick<
    AdminSiteConnection,
    'last_balance' | 'last_balance_currency' | 'last_balance_synced_at' | 'low_balance_threshold'
  >,
  livePing?: AdminSiteConnectionPingResult | null,
): ConnectionBalanceDisplay => {
  const persistedAmount =
    conn.last_balance !== null && conn.last_balance !== undefined && String(conn.last_balance).trim() !== ''
      ? String(conn.last_balance).trim()
      : null
  const liveAmount =
    livePing?.balance !== null && livePing?.balance !== undefined && String(livePing.balance).trim() !== ''
      ? String(livePing.balance).trim()
      : null
  const amount = persistedAmount ?? liveAmount
  const currency = (
    (persistedAmount !== null ? conn.last_balance_currency : livePing?.currency || conn.last_balance_currency) || ''
  ).trim()
  const formatted = amount !== null ? [amount, currency].filter(Boolean).join(' ').trim() : ''
  const syncedAt = conn.last_balance_synced_at ? String(conn.last_balance_synced_at) : null
  const isLow = isConnectionLowBalance(amount, conn.low_balance_threshold)
  return {
    amount,
    currency,
    formatted,
    syncedAt,
    isLow,
  }
}

export const formatStaticIPConnectionString = (
  item: Pick<AdminStaticIPInstance, 'protocol' | 'username' | 'password' | 'host' | 'exit_ip' | 'port'>,
): string => {
  const endpoint = formatStaticIPEndpoint(item)
  if (endpoint === '-') return '-'
  const scheme = String(item.protocol || 'socks5').trim().toLowerCase()
  const user = String(item.username || '').trim()
  const pass = String(item.password || '').trim()
  if (user || pass) {
    return `${scheme}://${user}:${pass}@${endpoint}`
  }
  return `${scheme}://${endpoint}`
}

export const STATIC_IP_PERMISSIONS = {
  viewConnections: 'GET:/admin/site-connections',
  viewProducts: 'GET:/admin/products',
  viewOrders: 'GET:/admin/orders',
  viewUsersList: 'GET:/admin/users',
  viewUserDetail: 'GET:/admin/users/:id',
  viewStaticIPs: 'GET:/admin/static-ips',
  viewProcurementOrders: 'GET:/admin/procurement-orders',
  viewProcurementStats: 'GET:/admin/procurement-orders/stats',
  retryProcurementOrder: 'POST:/admin/procurement-orders/:id/retry',
  cancelProcurementOrder: 'POST:/admin/procurement-orders/:id/cancel',
  downloadProcurementPayload: 'GET:/admin/procurement-orders/:id/upstream-payload/download',
  bindSKU: 'POST:/admin/static-ips/bindings',
  saveRenewPlans: 'PUT:/admin/static-ips/renew-plans',
  syncInstance: 'POST:/admin/static-ips/:id/sync',
  resetPassword: 'POST:/admin/static-ips/:id/reset-password',
  releaseInstance: 'POST:/admin/static-ips/:id/release',
  runExpiryScan: 'POST:/admin/static-ips/expiry-scan',
  viewManualInstances: 'GET:/admin/static-ips/manual/instances',
  createManualInstance: 'POST:/admin/static-ips/manual/instances',
  updateManualInstance: 'PUT:/admin/static-ips/manual/instances/:id',
  batchImportManualInstances: 'POST:/admin/static-ips/manual/instances/batch-import',
  assignManualInstance: 'POST:/admin/static-ips/manual/instances/:id/assign',
  batchAssignManualInstances: 'POST:/admin/static-ips/manual/instances/batch-assign',
  reclaimManualInstance: 'POST:/admin/static-ips/manual/instances/:id/reclaim',
  viewManualTemplates: 'GET:/admin/static-ips/manual/templates',
  createManualTemplate: 'POST:/admin/static-ips/manual/templates',
  updateManualTemplate: 'PUT:/admin/static-ips/manual/templates/:id',
  deleteManualTemplate: 'DELETE:/admin/static-ips/manual/templates/:id',
  fulfillOrderFromManualPool: 'POST:/admin/static-ips/manual/fulfill-order',
  viewManualRenewals: 'GET:/admin/static-ips/manual/renewals',
  confirmManualRenewal: 'POST:/admin/static-ips/manual/renewals/:id/confirm',
  failManualRenewal: 'POST:/admin/static-ips/manual/renewals/:id/fail',
} as const

export type PermissionChecker = (permission?: string) => boolean

export interface StaticIPViewPermissions {
  canViewConnections: boolean
  canViewProducts: boolean
  canViewOrders: boolean
  canViewUsers: boolean
  canViewUsersList: boolean
  canViewProcurementOrders: boolean
  canBindSKU: boolean
  canSaveRenewPlans: boolean
  canSyncInstance: boolean
  canResetPassword: boolean
  canReleaseInstance: boolean
  canRunExpiryScan: boolean
  canCreateManualInstance: boolean
  canUpdateManualInstance: boolean
  canBatchImportManualInstances: boolean
  canAssignManualInstance: boolean
  canBatchAssignManualInstances: boolean
  canReclaimManualInstance: boolean
  canViewManualTemplates: boolean
  canCreateManualTemplate: boolean
  canUpdateManualTemplate: boolean
  canDeleteManualTemplate: boolean
  canViewManualRenewals: boolean
  canConfirmManualRenewal: boolean
  canFailManualRenewal: boolean
}

export const resolveStaticIPViewPermissions = (
  hasPermission: PermissionChecker,
): StaticIPViewPermissions => {
  const canViewProducts = hasPermission(STATIC_IP_PERMISSIONS.viewProducts)
  return {
    canViewConnections: hasPermission(STATIC_IP_PERMISSIONS.viewConnections),
    canViewProducts,
    canViewOrders: hasPermission(STATIC_IP_PERMISSIONS.viewOrders),
    canViewUsers: hasPermission(STATIC_IP_PERMISSIONS.viewUserDetail),
    canViewUsersList: hasPermission(STATIC_IP_PERMISSIONS.viewUsersList),
    canViewProcurementOrders: hasPermission(STATIC_IP_PERMISSIONS.viewProcurementOrders),
    canBindSKU: hasPermission(STATIC_IP_PERMISSIONS.bindSKU) && canViewProducts,
    canSaveRenewPlans: hasPermission(STATIC_IP_PERMISSIONS.saveRenewPlans),
    canSyncInstance: hasPermission(STATIC_IP_PERMISSIONS.syncInstance),
    canResetPassword: hasPermission(STATIC_IP_PERMISSIONS.resetPassword),
    canReleaseInstance: hasPermission(STATIC_IP_PERMISSIONS.releaseInstance),
    canRunExpiryScan: hasPermission(STATIC_IP_PERMISSIONS.runExpiryScan),
    canCreateManualInstance: hasPermission(STATIC_IP_PERMISSIONS.createManualInstance),
    canUpdateManualInstance: hasPermission(STATIC_IP_PERMISSIONS.updateManualInstance),
    canBatchImportManualInstances: hasPermission(STATIC_IP_PERMISSIONS.batchImportManualInstances),
    canAssignManualInstance: hasPermission(STATIC_IP_PERMISSIONS.assignManualInstance),
    canBatchAssignManualInstances: hasPermission(STATIC_IP_PERMISSIONS.batchAssignManualInstances),
    canReclaimManualInstance: hasPermission(STATIC_IP_PERMISSIONS.reclaimManualInstance),
    canViewManualTemplates: hasPermission(STATIC_IP_PERMISSIONS.viewManualTemplates),
    canCreateManualTemplate: hasPermission(STATIC_IP_PERMISSIONS.createManualTemplate),
    canUpdateManualTemplate: hasPermission(STATIC_IP_PERMISSIONS.updateManualTemplate),
    canDeleteManualTemplate: hasPermission(STATIC_IP_PERMISSIONS.deleteManualTemplate),
    canViewManualRenewals: hasPermission(STATIC_IP_PERMISSIONS.viewManualRenewals),
    canConfirmManualRenewal: hasPermission(STATIC_IP_PERMISSIONS.confirmManualRenewal),
    canFailManualRenewal: hasPermission(STATIC_IP_PERMISSIONS.failManualRenewal),
  }
}

export interface ProcurementOrdersViewPermissions {
  canViewConnections: boolean
  canViewOrders: boolean
  canViewStaticIPs: boolean
  canViewStats: boolean
  canRetry: boolean
  canCancel: boolean
  canDownloadPayload: boolean
}

export const resolveProcurementOrdersViewPermissions = (
  hasPermission: PermissionChecker,
): ProcurementOrdersViewPermissions => ({
  canViewConnections: hasPermission(STATIC_IP_PERMISSIONS.viewConnections),
  canViewOrders: hasPermission(STATIC_IP_PERMISSIONS.viewOrders),
  canViewStaticIPs: hasPermission(STATIC_IP_PERMISSIONS.viewStaticIPs),
  canViewStats: hasPermission(STATIC_IP_PERMISSIONS.viewProcurementStats),
  canRetry: hasPermission(STATIC_IP_PERMISSIONS.retryProcurementOrder),
  canCancel: hasPermission(STATIC_IP_PERMISSIONS.cancelProcurementOrder),
  canDownloadPayload: hasPermission(STATIC_IP_PERMISSIONS.downloadProcurementPayload),
})

export const canQueryOrderProcurement = (hasPermission: PermissionChecker): boolean =>
  hasPermission(STATIC_IP_PERMISSIONS.viewProcurementOrders)

export interface ProcurementOrderCancelSubject {
  status?: string | null
  supports_cancel_order?: boolean | null
  connection?: { protocol?: string | null } | null
}

export const canCancelProcurementOrder = (
  order: ProcurementOrderCancelSubject | null | undefined,
): boolean => {
  if (!order) return false
  const status = String(order.status || '').trim().toLowerCase()
  switch (status) {
    case 'pending':
    case 'failed':
    case 'rejected':
      return true
    case 'accepted':
      return order.supports_cancel_order !== false
    case 'submitted':
    default:
      return false
  }
}

export interface ProcurementOrderStaticIPSubject {
  action_type?: string | null
  connection?: { protocol?: string | null } | null
  upstream_spec?: Record<string, unknown> | null
}

export const isStaticIPProcurementOrder = (
  order: ProcurementOrderStaticIPSubject | null | undefined,
): boolean => {
  if (!order) return false
  if (isStaticProxyProtocol(order.connection?.protocol ?? undefined)) return true
  const actionType = String(order.action_type || '').trim().toLowerCase()
  if (actionType === 'renew' || actionType === 'change_bandwidth') return true
  const spec = order.upstream_spec
  if (spec && typeof spec === 'object') {
    if (
      spec.proxy_type
      || spec.area_code
      || spec.setmeal_id
      || spec.external_instance_ids
      || spec.target_mbps
      || spec.provider_plan_id
    ) {
      return true
    }
  }
  return false
}

const isStaticIPFulfillmentPayload = (fulfillment: { delivery_data?: Record<string, unknown> } | null | undefined): boolean => {
  if (!fulfillment?.delivery_data || typeof fulfillment.delivery_data !== 'object') return false
  return String(fulfillment.delivery_data.schema || '').trim() === 'static_ip_v1'
}

const isStaticIPAdminOrderItem = (item: Pick<AdminOrderItem, 'sku_snapshot'> | null | undefined): boolean => {
  const snapshot = item?.sku_snapshot
  if (!snapshot || typeof snapshot !== 'object') return false
  const action = String(snapshot.action || '').trim().toLowerCase()
  if (action === 'renew' || action === 'change_bandwidth') return true
  if (snapshot.instance_id && snapshot.next_spec_key) return true
  if (snapshot.renew_plan_id || Array.isArray(snapshot.target_instance_ids)) return true
  const specValues = snapshot.spec_values
  if (!specValues || typeof specValues !== 'object') return false
  const specRecord = specValues as Record<string, unknown>
  if (specRecord.renew_spec_key || specRecord.proxy_type || specRecord.area_code) return true
  return Boolean(specRecord.country_code && specRecord.city_code && specRecord.duration_days)
}

const isSingleAdminOrderStaticIP = (order: Partial<AdminOrder> | null | undefined): boolean => {
  if (!order) return false
  if (isStaticIPFulfillmentPayload(order.fulfillment)) return true
  const procAction = String(order.procurement?.action_type || '').trim().toLowerCase()
  if (procAction === 'renew' || procAction === 'change_bandwidth') return true
  if (Array.isArray(order.items) && order.items.some(isStaticIPAdminOrderItem)) return true
  return false
}

export const isAdminStaticIPOrder = (
  order: Partial<AdminOrder> | null | undefined,
  procurementOrder?: Partial<AdminProcurementOrder> | null,
): boolean => {
  if (isStaticIPProcurementOrder(procurementOrder)) return true
  if (!order) return false
  if (isSingleAdminOrderStaticIP(order)) return true
  if (Array.isArray(order.children) && order.children.some((child) => isSingleAdminOrderStaticIP(child))) {
    return true
  }
  return false
}

export const resolveAdminOrderStaticIPOrderNo = (
  order: Partial<AdminOrder> | null | undefined,
  procurementOrder?: Partial<AdminProcurementOrder> | null,
): string => {
  if (!order) return ''
  if (Array.isArray(order.children) && order.children.length > 0) {
    const matchedChild = order.children.find(
      (child) => isSingleAdminOrderStaticIP(child) && String(child.order_no || '').trim(),
    )
    if (matchedChild?.order_no) {
      return String(matchedChild.order_no).trim()
    }
  }
  if (isStaticIPProcurementOrder(procurementOrder) || isSingleAdminOrderStaticIP(order)) {
    return String(order.order_no || '').trim()
  }
  return String(order.order_no || '').trim()
}

export const PROCUREMENT_ORDER_STATUSES = [
  'pending',
  'submitted',
  'accepted',
  'rejected',
  'failed',
  'failed_definitive',
  'partially_refunded',
  'fulfilled',
  'completed',
  'refunded',
  'canceled',
] as const

const PROCUREMENT_STATUS_SET = new Set<string>(PROCUREMENT_ORDER_STATUSES)
const STATIC_IP_STATUS_SET = new Set<string>(STATIC_IP_STATUSES)

export type RouteQueryRecord = Record<string, unknown>

const readQueryString = (value: unknown): string => {
  if (Array.isArray(value)) {
    return readQueryString(value[0])
  }
  if (value === null || value === undefined) return ''
  return String(value).trim()
}

const readPositiveIntQueryString = (value: unknown): string => {
  const raw = readQueryString(value)
  if (!/^\d+$/.test(raw)) return ''
  const num = Number(raw)
  return Number.isSafeInteger(num) && num > 0 ? String(num) : ''
}

export interface NormalizedProcurementOrdersQuery {
  id: string
  order_no: string
  upstream_order_no: string
  connection_id: string
  status: string
}

export const parseProcurementOrdersRouteQuery = (
  query: RouteQueryRecord | null | undefined,
): NormalizedProcurementOrdersQuery => {
  const source = query || {}
  const rawStatus = readQueryString(source.status).toLowerCase()
  const connectionId = readPositiveIntQueryString(source.connection_id)
  return {
    id: readPositiveIntQueryString(source.id),
    order_no: readQueryString(source.order_no),
    upstream_order_no: readQueryString(source.upstream_order_no),
    connection_id: connectionId || '__all__',
    status: PROCUREMENT_STATUS_SET.has(rawStatus) ? rawStatus : '__all__',
  }
}

export interface NormalizedStaticIPsQuery {
  tab: 'instances' | 'renewals'
  source_type: string
  status: string
  connection_id: string
  order_no: string
  order_id: string
  procurement_order_id: string
  upstream_order_no: string
  user_id: string
  user_email: string
  country_code: string
  exit_ip: string
  keyword: string
}

export const parseStaticIPsRouteQuery = (
  query: RouteQueryRecord | null | undefined,
): NormalizedStaticIPsQuery => {
  const source = query || {}
  const rawTab = readQueryString(source.tab).toLowerCase()
  const rawSourceType = readQueryString(source.source_type).toLowerCase()
  const rawStatus = readQueryString(source.status).toLowerCase()
  const connectionId = readPositiveIntQueryString(source.connection_id)
  return {
    tab: rawTab === 'renewals' ? 'renewals' : 'instances',
    source_type: rawSourceType === 'upstream' || rawSourceType === 'manual' ? rawSourceType : '__all__',
    status: STATIC_IP_STATUS_SET.has(rawStatus) ? rawStatus : '__all__',
    connection_id: connectionId || '__all__',
    order_no: readQueryString(source.order_no),
    order_id: readPositiveIntQueryString(source.order_id),
    procurement_order_id: readPositiveIntQueryString(source.procurement_order_id),
    upstream_order_no: readQueryString(source.upstream_order_no),
    user_id: readPositiveIntQueryString(source.user_id),
    user_email: readQueryString(source.user_email),
    country_code: readQueryString(source.country_code).toUpperCase(),
    exit_ip: readQueryString(source.exit_ip),
    keyword: readQueryString(source.keyword),
  }
}

export const buildManualStaticIPRenewalsRouteLocation = (
  orderNo?: string | null,
): { path: '/static-ips'; query: Record<string, string> } => {
  const query: Record<string, string> = { tab: 'renewals' }
  const normalizedOrderNo = readQueryString(orderNo)
  if (normalizedOrderNo) {
    query.order_no = normalizedOrderNo
  }
  return { path: '/static-ips', query }
}

export interface ProcurementOrderRouteTarget {
  id?: number | string | null
  order_no?: string | null
  upstream_order_no?: string | null
}

export const buildProcurementOrdersRouteLocation = (
  target: ProcurementOrderRouteTarget,
): { path: '/procurement-orders'; query: Record<string, string> } => {
  const query: Record<string, string> = {}
  const id = readPositiveIntQueryString(target.id)
  const upstreamOrderNo = readQueryString(target.upstream_order_no)
  const orderNo = readQueryString(target.order_no)
  if (id) {
    query.id = id
  } else if (upstreamOrderNo) {
    query.upstream_order_no = upstreamOrderNo
  } else if (orderNo) {
    query.order_no = orderNo
  }
  return { path: '/procurement-orders', query }
}

export interface StaticIPsRouteTarget {
  procurement_order_id?: number | string | null
  order_no?: string | null
  order_id?: number | string | null
  upstream_order_no?: string | null
}

export const buildStaticIPsRouteLocation = (
  target: StaticIPsRouteTarget,
): { path: '/static-ips'; query: Record<string, string> } => {
  const query: Record<string, string> = {}
  const procurementOrderId = readPositiveIntQueryString(target.procurement_order_id)
  const orderNo = readQueryString(target.order_no)
  const orderId = readPositiveIntQueryString(target.order_id)
  const upstreamOrderNo = readQueryString(target.upstream_order_no)
  if (procurementOrderId) {
    query.procurement_order_id = procurementOrderId
  } else if (orderNo) {
    query.order_no = orderNo
  } else if (orderId) {
    query.order_id = orderId
  } else if (upstreamOrderNo) {
    query.upstream_order_no = upstreamOrderNo
  }
  return { path: '/static-ips', query }
}

export type StaticIPAffiliateMode = 'inherit' | 'disabled' | 'custom'

export type StaticIPAffiliateRatePayloadResult =
  | { ok: true; value: number | null }
  | { ok: false }

export const parseStaticIPAffiliateRate = (raw: string | number | null | undefined): number | null => {
  if (raw === null || raw === undefined) return null
  const trimmed = String(raw).trim()
  if (trimmed === '') return null
  const value = Number(trimmed)
  if (!Number.isFinite(value) || value < 0) return null
  return value
}

export const resolveStaticIPAffiliateMode = (raw: string | number | null | undefined): StaticIPAffiliateMode => {
  const rate = parseStaticIPAffiliateRate(raw)
  if (rate === null) return 'inherit'
  return rate === 0 ? 'disabled' : 'custom'
}

export const resolveStaticIPAffiliateRatePayload = (
  mode: StaticIPAffiliateMode,
  rawRate: string | number | null | undefined,
): StaticIPAffiliateRatePayloadResult => {
  if (mode === 'inherit') return { ok: true, value: null }
  if (mode === 'disabled') return { ok: true, value: 0 }
  if (rawRate === null || rawRate === undefined) return { ok: false }
  const trimmed = String(rawRate).trim()
  if (trimmed === '') return { ok: false }
  const parsed = Number(trimmed)
  if (!Number.isFinite(parsed) || parsed <= 0 || parsed > 100) return { ok: false }
  return { ok: true, value: parsed }
}

export interface ProxyCheapServiceOption {
  service_id: ProxyCheapServiceID
  plan_id: string
  labelKey: string
  serviceTier: 'basic' | 'dedicated' | 'premium'
}

export const PROXY_CHEAP_SERVICE_OPTIONS: ProxyCheapServiceOption[] = [
  {
    service_id: 'static-residential-ipv4',
    plan_id: 'basic',
    labelKey: 'siteConnections.proxyCheap.services.residentialBasic',
    serviceTier: 'basic',
  },
  {
    service_id: 'static-residential-ipv4',
    plan_id: 'standard',
    labelKey: 'siteConnections.proxyCheap.services.residentialStandard',
    serviceTier: 'dedicated',
  },
  {
    service_id: 'static-residential-ipv4',
    plan_id: 'premium',
    labelKey: 'siteConnections.proxyCheap.services.residentialPremium',
    serviceTier: 'premium',
  },
  {
    service_id: 'static-datacenter-ipv4',
    plan_id: 'basic',
    labelKey: 'siteConnections.proxyCheap.services.datacenterBasic',
    serviceTier: 'basic',
  },
  {
    service_id: 'static-datacenter-ipv4',
    plan_id: 'standard',
    labelKey: 'siteConnections.proxyCheap.services.datacenterStandard',
    serviceTier: 'dedicated',
  },
  {
    service_id: 'static-datacenter-ipv4',
    plan_id: 'premium',
    labelKey: 'siteConnections.proxyCheap.services.datacenterPremium',
    serviceTier: 'premium',
  },
  {
    service_id: 'dedicated-mobile',
    plan_id: 'dedicated',
    labelKey: 'siteConnections.proxyCheap.services.mobileDedicated',
    serviceTier: 'dedicated',
  },
  {
    service_id: 'dedicated-mobile',
    plan_id: 'premium',
    labelKey: 'siteConnections.proxyCheap.services.mobilePremium',
    serviceTier: 'premium',
  },
]

export const PROXY_CHEAP_PERIOD_OPTIONS = [1, 2, 3, 6, 12] as const
const MAX_PROXY_CHEAP_COUPON_LEN = 64

const ALLOWED_PROXY_CHEAP_SERVICE_KEYS = new Set(
  PROXY_CHEAP_SERVICE_OPTIONS.map((opt) => `${opt.service_id}:${opt.plan_id}`),
)

export const formatProxyCheapServiceKey = (serviceId: string, planId: string): string =>
  `${String(serviceId || '').trim().toLowerCase()}:${String(planId || '').trim().toLowerCase()}`

export const parseProxyCheapServiceKey = (key: string): ProxyCheapServiceSelection | null => {
  const normalized = String(key || '').trim().toLowerCase()
  if (!ALLOWED_PROXY_CHEAP_SERVICE_KEYS.has(normalized)) return null
  const [service_id, plan_id] = normalized.split(':')
  if (!service_id || !plan_id) return null
  return { service_id: service_id as ProxyCheapServiceID, plan_id }
}

export const createDefaultProxyCheapSyncConfig = (): ProxyCheapSyncConfig => ({
  services: [{ service_id: 'static-residential-ipv4', plan_id: 'standard' }],
  countries: [],
  location_granularity: 'country',
  city_countries: [],
  periods_months: [1, 2, 3],
  coupon_code: '',
})

const normalizeIso2Array = (raw: unknown): string[] => {
  if (!Array.isArray(raw)) return []
  const seen = new Set<string>()
  const out: string[] = []
  for (const item of raw) {
    if (typeof item !== 'string') continue
    const code = item.trim().toUpperCase()
    if (/^[A-Z]{2}$/.test(code) && !seen.has(code)) {
      seen.add(code)
      out.push(code)
    }
  }
  return out
}

export const parseProxyCheapCountryCodesInput = (
  raw: string | undefined | null,
): { codes: string[]; invalid: string[] } => {
  const tokens = String(raw || '')
    .split(/[\s,，;；]+/)
    .map((token) => token.trim().toUpperCase())
    .filter(Boolean)
  const codes: string[] = []
  const invalid: string[] = []
  const seen = new Set<string>()
  for (const token of tokens) {
    if (/^[A-Z]{2}$/.test(token)) {
      if (!seen.has(token)) {
        seen.add(token)
        codes.push(token)
      }
    } else {
      invalid.push(token)
    }
  }
  return { codes, invalid }
}

export const parseProxyCheapSyncConfig = (
  extraConfig?: Record<string, unknown> | null,
): ProxyCheapSyncConfig => {
  const cfg = createDefaultProxyCheapSyncConfig()
  if (!extraConfig || typeof extraConfig !== 'object' || Array.isArray(extraConfig)) {
    return cfg
  }
  const raw = extraConfig.proxy_cheap
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    return cfg
  }
  const record = raw as Record<string, unknown>

  if (Array.isArray(record.services)) {
    const seen = new Set<string>()
    const services: ProxyCheapServiceSelection[] = []
    for (const item of record.services) {
      if (!item || typeof item !== 'object' || Array.isArray(item)) continue
      const pair = item as Record<string, unknown>
      const key = formatProxyCheapServiceKey(String(pair.service_id || ''), String(pair.plan_id || ''))
      if (ALLOWED_PROXY_CHEAP_SERVICE_KEYS.has(key) && !seen.has(key)) {
        seen.add(key)
        const parsed = parseProxyCheapServiceKey(key)
        if (parsed) services.push(parsed)
      }
    }
    if (services.length > 0) {
      cfg.services = services
    }
  }

  cfg.countries = normalizeIso2Array(record.countries)

  const rawGranularity = String(record.location_granularity || '').trim().toLowerCase()
  cfg.location_granularity = rawGranularity === 'city' ? 'city' : 'country'
  cfg.city_countries = normalizeIso2Array(record.city_countries)

  if (Array.isArray(record.periods_months)) {
    const seen = new Set<number>()
    const periods: number[] = []
    for (const item of record.periods_months) {
      const n = Number(item)
      if (Number.isInteger(n) && n >= 1 && n <= 12 && !seen.has(n)) {
        seen.add(n)
        periods.push(n)
      }
    }
    if (periods.length > 0) {
      cfg.periods_months = periods.sort((a, b) => a - b)
    }
  }

  if (typeof record.coupon_code === 'string') {
    cfg.coupon_code = record.coupon_code.trim().slice(0, MAX_PROXY_CHEAP_COUPON_LEN)
  }

  return cfg
}

export interface ProxyCheapSyncFormDraft {
  serviceKeys: string[]
  countriesText: string
  location_granularity: ProxyCheapLocationGranularity
  cityCountriesText: string
  periods_months: number[]
  coupon_code: string
}

export interface ProxyCheapSyncValidationErrors {
  services?: 'required'
  countries?: 'invalid_codes'
  city_countries?: 'required' | 'invalid_codes'
  periods_months?: 'required'
  coupon_code?: 'too_long'
}

export const toProxyCheapSyncFormDraft = (config: ProxyCheapSyncConfig): ProxyCheapSyncFormDraft => ({
  serviceKeys: config.services.map((item) => formatProxyCheapServiceKey(item.service_id, item.plan_id)),
  countriesText: (config.countries || []).join(', '),
  location_granularity: config.location_granularity === 'city' ? 'city' : 'country',
  cityCountriesText: (config.city_countries || []).join(', '),
  periods_months: [...config.periods_months],
  coupon_code: config.coupon_code || '',
})

export const validateAndSerializeProxyCheapSyncConfig = (
  draft: ProxyCheapSyncFormDraft,
): {
  valid: boolean
  config?: ProxyCheapSyncConfig
  errors: ProxyCheapSyncValidationErrors
} => {
  const errors: ProxyCheapSyncValidationErrors = {}

  const seenServices = new Set<string>()
  const services: ProxyCheapServiceSelection[] = []
  for (const key of draft.serviceKeys || []) {
    const parsed = parseProxyCheapServiceKey(key)
    if (!parsed) continue
    const canonical = formatProxyCheapServiceKey(parsed.service_id, parsed.plan_id)
    if (!seenServices.has(canonical)) {
      seenServices.add(canonical)
      services.push(parsed)
    }
  }
  if (services.length === 0) {
    errors.services = 'required'
  }

  const parsedCountries = parseProxyCheapCountryCodesInput(draft.countriesText)
  if (parsedCountries.invalid.length > 0) {
    errors.countries = 'invalid_codes'
  }

  const granularity: ProxyCheapLocationGranularity =
    draft.location_granularity === 'city' ? 'city' : 'country'
  const parsedCityCountries = parseProxyCheapCountryCodesInput(draft.cityCountriesText)
  if (granularity === 'city') {
    if (parsedCityCountries.invalid.length > 0) {
      errors.city_countries = 'invalid_codes'
    } else if (parsedCityCountries.codes.length === 0) {
      errors.city_countries = 'required'
    }
  }

  const seenPeriods = new Set<number>()
  const periods: number[] = []
  for (const rawPeriod of draft.periods_months || []) {
    const n = Number(rawPeriod)
    if (Number.isInteger(n) && n >= 1 && n <= 12 && !seenPeriods.has(n)) {
      seenPeriods.add(n)
      periods.push(n)
    }
  }
  periods.sort((a, b) => a - b)
  if (periods.length === 0) {
    errors.periods_months = 'required'
  }

  const couponCode = String(draft.coupon_code || '').trim()
  if (couponCode.length > MAX_PROXY_CHEAP_COUPON_LEN) {
    errors.coupon_code = 'too_long'
  }

  if (Object.keys(errors).length > 0) {
    return { valid: false, errors }
  }

  const config: ProxyCheapSyncConfig = {
    services,
    location_granularity: granularity,
    periods_months: periods,
  }
  if (parsedCountries.codes.length > 0) {
    config.countries = parsedCountries.codes
  }
  if (granularity === 'city' && parsedCityCountries.codes.length > 0) {
    config.city_countries = parsedCityCountries.codes
  }
  if (couponCode) {
    config.coupon_code = couponCode
  }
  return { valid: true, config, errors }
}

export const extractPreservedExtraConfig = (
  extraConfig?: Record<string, unknown> | null,
  managedKeys: readonly string[] = ['static_ip_pricing', 'proxy_cheap'],
): Record<string, unknown> => {
  const preserved: Record<string, unknown> = {}
  if (!extraConfig || typeof extraConfig !== 'object' || Array.isArray(extraConfig)) {
    return preserved
  }
  const managed = new Set(managedKeys)
  for (const [key, value] of Object.entries(extraConfig)) {
    if (!managed.has(key)) {
      preserved[key] = value
    }
  }
  return preserved
}

export const mergeConnectionExtraConfig = (
  preserved: Record<string, unknown>,
  updates: {
    staticIpPricing?: AdminStaticIPPricingConfig
    proxyCheap?: ProxyCheapSyncConfig
  },
): Record<string, unknown> => {
  const next: Record<string, unknown> = { ...preserved }
  if (updates.staticIpPricing && Object.keys(updates.staticIpPricing).length > 0) {
    next.static_ip_pricing = updates.staticIpPricing
  }
  if (updates.proxyCheap) {
    next.proxy_cheap = updates.proxyCheap
  }
  return next
}

export type ProductLineServiceTier = '' | 'basic' | 'dedicated' | 'premium'
export type ProductLineBadgeStyle = 'neutral' | 'primary'
export type ProductLineProtocolOption = 'HTTP' | 'HTTPS' | 'SOCKS5'

export const PRODUCT_LINE_SERVICE_TIERS = ['basic', 'dedicated', 'premium'] as const
export const PRODUCT_LINE_PROTOCOLS: readonly ProductLineProtocolOption[] = ['HTTP', 'HTTPS', 'SOCKS5']

export interface ProductLineLocalizedFields {
  'zh-CN': string
  'zh-TW': string
  'en-US': string
}

export interface ProductLineCapabilityDraft {
  service_tier: ProductLineServiceTier
  badge_text: ProductLineLocalizedFields
  badge_style: ProductLineBadgeStyle
  bandwidth_label: ProductLineLocalizedFields
  bandwidth_desc: ProductLineLocalizedFields
  use_case: ProductLineLocalizedFields
  high_bandwidth: boolean
  protocols: ProductLineProtocolOption[]
  supports_change_password: boolean
  supports_change_bandwidth: boolean
  whitelist: boolean
  supports_udp: boolean
}

const createEmptyLocalizedFields = (): ProductLineLocalizedFields => ({
  'zh-CN': '',
  'zh-TW': '',
  'en-US': '',
})

export const createEmptyCapabilityDraft = (): ProductLineCapabilityDraft => ({
  service_tier: '',
  badge_text: createEmptyLocalizedFields(),
  badge_style: 'neutral',
  bandwidth_label: createEmptyLocalizedFields(),
  bandwidth_desc: createEmptyLocalizedFields(),
  use_case: createEmptyLocalizedFields(),
  high_bandwidth: false,
  protocols: [],
  supports_change_password: false,
  supports_change_bandwidth: false,
  whitelist: false,
  supports_udp: false,
})

const readLocalizedFieldsFromRaw = (raw: unknown): ProductLineLocalizedFields => {
  if (typeof raw === 'string') {
    return { 'zh-CN': raw.trim(), 'zh-TW': '', 'en-US': '' }
  }
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) {
    return createEmptyLocalizedFields()
  }
  const map = raw as Record<string, unknown>
  return {
    'zh-CN': typeof map['zh-CN'] === 'string' ? map['zh-CN'] : '',
    'zh-TW': typeof map['zh-TW'] === 'string' ? map['zh-TW'] : '',
    'en-US': typeof map['en-US'] === 'string' ? map['en-US'] : '',
  }
}

export const parseCapabilityContractToDraft = (
  contract?: Record<string, unknown> | null,
): ProductLineCapabilityDraft => {
  const draft = createEmptyCapabilityDraft()
  if (!contract || typeof contract !== 'object' || Array.isArray(contract)) {
    return draft
  }

  const rawTier = String(contract.service_tier || '').trim().toLowerCase()
  if (rawTier === 'basic' || rawTier === 'dedicated' || rawTier === 'premium') {
    draft.service_tier = rawTier
  }

  draft.badge_text = readLocalizedFieldsFromRaw(contract.badge_text)
  const rawBadgeStyle = String(contract.badge_style || '').trim().toLowerCase()
  draft.badge_style = rawBadgeStyle === 'primary' ? 'primary' : 'neutral'

  draft.bandwidth_label = readLocalizedFieldsFromRaw(contract.bandwidth_label)
  draft.bandwidth_desc = readLocalizedFieldsFromRaw(contract.bandwidth_desc)
  draft.use_case = readLocalizedFieldsFromRaw(contract.use_case)
  draft.high_bandwidth = contract.high_bandwidth === true

  if (Array.isArray(contract.protocols)) {
    const selected = new Set(
      contract.protocols
        .filter((item): item is string => typeof item === 'string')
        .map((item) => item.trim().toUpperCase()),
    )
    draft.protocols = PRODUCT_LINE_PROTOCOLS.filter((proto) => selected.has(proto))
  }

  draft.supports_change_password = contract.supports_change_password === true
  draft.supports_change_bandwidth = contract.supports_change_bandwidth === true
  draft.whitelist = contract.whitelist === true
  draft.supports_udp = contract.supports_udp === true || contract.udp === true

  return draft
}

const buildLocalizedMapPreservingExtra = (
  existingRaw: unknown,
  fields: ProductLineLocalizedFields,
): Record<string, string> | undefined => {
  const next: Record<string, string> = {}
  if (existingRaw && typeof existingRaw === 'object' && !Array.isArray(existingRaw)) {
    for (const [localeKey, value] of Object.entries(existingRaw as Record<string, unknown>)) {
      if (
        localeKey !== 'zh-CN'
        && localeKey !== 'zh-TW'
        && localeKey !== 'en-US'
        && typeof value === 'string'
        && value.trim() !== ''
      ) {
        next[localeKey] = value.trim()
      }
    }
  }
  for (const localeKey of ['zh-CN', 'zh-TW', 'en-US'] as const) {
    const trimmed = String(fields[localeKey] || '').trim()
    if (trimmed) {
      next[localeKey] = trimmed
    }
  }
  return Object.keys(next).length > 0 ? next : undefined
}

const applyBooleanCapabilityKey = (
  target: Record<string, unknown>,
  base: Record<string, unknown>,
  key: string,
  value: boolean,
) => {
  if (value) {
    target[key] = true
  } else if (key in base) {
    target[key] = false
  } else {
    delete target[key]
  }
}

export const applyCapabilityDraftToContract = (
  baseContract: Record<string, unknown> | null | undefined,
  draft: ProductLineCapabilityDraft,
): Record<string, unknown> => {
  const base =
    baseContract && typeof baseContract === 'object' && !Array.isArray(baseContract)
      ? baseContract
      : {}
  const next: Record<string, unknown> = { ...base }

  if (draft.service_tier) {
    next.service_tier = draft.service_tier
  } else {
    delete next.service_tier
  }

  for (const field of ['badge_text', 'bandwidth_label', 'bandwidth_desc', 'use_case'] as const) {
    const built = buildLocalizedMapPreservingExtra(base[field], draft[field])
    if (built) {
      next[field] = built
    } else {
      delete next[field]
    }
  }

  if (draft.badge_style === 'primary' || next.badge_text || 'badge_style' in base) {
    next.badge_style = draft.badge_style
  } else {
    delete next.badge_style
  }

  const normalizedProtocols = PRODUCT_LINE_PROTOCOLS.filter((proto) => draft.protocols.includes(proto))
  if (normalizedProtocols.length > 0) {
    next.protocols = normalizedProtocols
  } else {
    delete next.protocols
  }

  applyBooleanCapabilityKey(next, base, 'high_bandwidth', draft.high_bandwidth)
  applyBooleanCapabilityKey(next, base, 'supports_change_password', draft.supports_change_password)
  applyBooleanCapabilityKey(next, base, 'supports_change_bandwidth', draft.supports_change_bandwidth)
  applyBooleanCapabilityKey(next, base, 'whitelist', draft.whitelist)
  if ('udp' in next) {
    delete next.udp
  }
  applyBooleanCapabilityKey(next, base, 'supports_udp', draft.supports_udp)

  return next
}

export interface StaticIPInstancePortEntry {
  protocol: 'http' | 'https' | 'socks5'
  label: string
  port: string
}

export const extractStaticIPAuthMode = (
  item: Pick<AdminStaticIPInstance, 'auth_mode' | 'provider_meta'> | null | undefined,
): string => {
  const direct = String(item?.auth_mode || '').trim().toLowerCase()
  if (direct) return direct
  const metaAuth = item?.provider_meta?.auth_mode
  return typeof metaAuth === 'string' ? metaAuth.trim().toLowerCase() : ''
}

export const extractStaticIPISPName = (
  item: Pick<AdminStaticIPInstance, 'provider_meta'> | null | undefined,
): string => {
  const raw = item?.provider_meta?.isp_name
  return typeof raw === 'string' ? raw.trim() : ''
}

export const extractStaticIPPorts = (
  item: Pick<AdminStaticIPInstance, 'provider_meta'> | null | undefined,
): StaticIPInstancePortEntry[] => {
  const rawPorts = item?.provider_meta?.ports
  if (!rawPorts || typeof rawPorts !== 'object' || Array.isArray(rawPorts)) {
    return []
  }
  const map = rawPorts as Record<string, unknown>
  const entries: StaticIPInstancePortEntry[] = []
  const order: Array<{ key: 'http' | 'https' | 'socks5'; label: string }> = [
    { key: 'http', label: 'HTTP' },
    { key: 'https', label: 'HTTPS' },
    { key: 'socks5', label: 'SOCKS5' },
  ]
  for (const { key, label } of order) {
    const val = map[key]
    if (val === null || val === undefined) continue
    const port = String(val).trim()
    if (port && port !== '0') {
      entries.push({ protocol: key, label, port })
    }
  }
  return entries
}
