import {
  resolveStaticIPCityDisplayName,
  resolveStaticIPCountryDisplayName,
} from './staticIp'

const SUPPORTED_LOCALES = ['zh-CN', 'zh-TW', 'en-US'] as const

type DisplayLocale = (typeof SUPPORTED_LOCALES)[number]

const INTERNAL_SPEC_KEYS = new Set([
  'renew_spec_key',
  'pricing_mode',
  'connection_id',
  'renew_plan_id',
  'renew_plan_name',
  'provider_plan_id',
  'target_instance_ids',
  'external_instance_ids',
  'external_instance_id',
  'instance_id',
  'local_sku_id',
  'local_product_id',
  'route_id',
  'offer_key',
  'spec_key',
  'next_spec_key',
  'step_mbps',
  'steps',
  'remaining_days',
])

const RANDOM_CITY_LABELS: Record<DisplayLocale, string> = {
  'zh-CN': '随机城市',
  'zh-TW': '隨機城市',
  'en-US': 'Random City',
}

const COMMON_CITY_NAMES: Record<string, Record<DisplayLocale, string>> = {
  LAX: { 'zh-CN': '洛杉矶', 'zh-TW': '洛杉磯', 'en-US': 'Los Angeles' },
  NYC: { 'zh-CN': '纽约', 'zh-TW': '紐約', 'en-US': 'New York' },
  SJC: { 'zh-CN': '圣何塞', 'zh-TW': '聖荷西', 'en-US': 'San Jose' },
  SFO: { 'zh-CN': '旧金山', 'zh-TW': '舊金山', 'en-US': 'San Francisco' },
  SEA: { 'zh-CN': '西雅图', 'zh-TW': '西雅圖', 'en-US': 'Seattle' },
  MIA: { 'zh-CN': '迈阿密', 'zh-TW': '邁阿密', 'en-US': 'Miami' },
  DAL: { 'zh-CN': '达拉斯', 'zh-TW': '達拉斯', 'en-US': 'Dallas' },
  DFW: { 'zh-CN': '达拉斯', 'zh-TW': '達拉斯', 'en-US': 'Dallas' },
  ORD: { 'zh-CN': '芝加哥', 'zh-TW': '芝加哥', 'en-US': 'Chicago' },
  CHI: { 'zh-CN': '芝加哥', 'zh-TW': '芝加哥', 'en-US': 'Chicago' },
  IAD: { 'zh-CN': '华盛顿', 'zh-TW': '華盛頓', 'en-US': 'Washington' },
  WAS: { 'zh-CN': '华盛顿', 'zh-TW': '華盛頓', 'en-US': 'Washington' },
  TYO: { 'zh-CN': '东京', 'zh-TW': '東京', 'en-US': 'Tokyo' },
  OSA: { 'zh-CN': '大阪', 'zh-TW': '大阪', 'en-US': 'Osaka' },
  SIN: { 'zh-CN': '新加坡', 'zh-TW': '新加坡', 'en-US': 'Singapore' },
  HKG: { 'zh-CN': '香港', 'zh-TW': '香港', 'en-US': 'Hong Kong' },
  TPE: { 'zh-CN': '台北', 'zh-TW': '台北', 'en-US': 'Taipei' },
  LON: { 'zh-CN': '伦敦', 'zh-TW': '倫敦', 'en-US': 'London' },
  FRA: { 'zh-CN': '法兰克福', 'zh-TW': '法蘭克福', 'en-US': 'Frankfurt' },
  BER: { 'zh-CN': '柏林', 'zh-TW': '柏林', 'en-US': 'Berlin' },
  MUC: { 'zh-CN': '慕尼黑', 'zh-TW': '慕尼黑', 'en-US': 'Munich' },
  AMS: { 'zh-CN': '阿姆斯特丹', 'zh-TW': '阿姆斯特丹', 'en-US': 'Amsterdam' },
  PAR: { 'zh-CN': '巴黎', 'zh-TW': '巴黎', 'en-US': 'Paris' },
  SEL: { 'zh-CN': '首尔', 'zh-TW': '首爾', 'en-US': 'Seoul' },
  SYD: { 'zh-CN': '悉尼', 'zh-TW': '雪梨', 'en-US': 'Sydney' },
  TOR: { 'zh-CN': '多伦多', 'zh-TW': '多倫多', 'en-US': 'Toronto' },
  YVR: { 'zh-CN': '温哥华', 'zh-TW': '溫哥華', 'en-US': 'Vancouver' },
}

const normalizeText = (value: unknown) => String(value ?? '').trim()

const normalizeLocaleCode = (locale?: unknown) => normalizeText(locale).toLowerCase()

const resolveDisplayLocale = (locale?: string): DisplayLocale => {
  const normalized = normalizeLocaleCode(locale)
  if (normalized === 'zh-tw' || normalized === 'zh-hk' || normalized === 'zh-mo') {
    return 'zh-TW'
  }
  if (normalized === 'en' || normalized.startsWith('en-')) {
    return 'en-US'
  }
  return 'zh-CN'
}

const localeFallbacks = (locale?: string) => {
  const normalized = normalizeLocaleCode(locale)
  switch (normalized) {
    case 'zh-tw':
    case 'zh-hk':
    case 'zh-mo':
      return ['zh-TW', 'zh-CN', 'en-US']
    case 'en':
    case 'en-us':
      return ['en-US', 'zh-CN', 'zh-TW']
    case 'zh':
    case 'zh-cn':
    default:
      return ['zh-CN', 'zh-TW', 'en-US']
  }
}

const isLocalizedObject = (value: unknown): value is Record<string, unknown> => {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return false
  const keys = Object.keys(value)
  if (keys.length === 0) return false
  return keys.every((key) => SUPPORTED_LOCALES.includes(key as typeof SUPPORTED_LOCALES[number]))
}

const resolveLocalizedText = (value: unknown, locale?: string) => {
  if (!isLocalizedObject(value)) return ''
  const row = value as Record<string, unknown>
  const chain = localeFallbacks(locale)
  for (const code of chain) {
    const text = normalizeText(row[code])
    if (text) return text
  }
  for (const code of SUPPORTED_LOCALES) {
    const text = normalizeText(row[code])
    if (text) return text
  }
  return ''
}

const parsePositiveInt = (value: unknown): number => {
  const num = Number(value)
  if (!Number.isFinite(num) || num <= 0) return 0
  return Math.trunc(num)
}

const formatDurationLabel = (days: number, locale: DisplayLocale): string => {
  if (days <= 0) return ''
  return locale === 'en-US' ? `${days} days` : `${days} 天`
}

const toLocalizedRecordOrString = (value: unknown): Record<string, string> | string | undefined => {
  if (typeof value === 'string') return value
  if (isLocalizedObject(value)) {
    const out: Record<string, string> = {}
    for (const [k, v] of Object.entries(value)) {
      const text = normalizeText(v)
      if (text) out[k] = text
    }
    return out
  }
  return undefined
}

const formatStaticIPActionSnapshot = (row: Record<string, unknown>, locale?: string): string => {
  const action = normalizeText(row.action)
  const displayLocale = resolveDisplayLocale(locale)
  const isRenew = action === 'renew' || (!action && (Boolean(row.renew_plan_id) || Array.isArray(row.target_instance_ids)))
  if (isRenew) {
    const label = displayLocale === 'en-US'
      ? 'Static IP Renewal'
      : displayLocale === 'zh-TW'
        ? '靜態 IP 續費'
        : '静态 IP 续费'
    const parts: string[] = [label]
    const duration = formatDurationLabel(parsePositiveInt(row.duration_days), displayLocale)
    if (duration) parts.push(duration)
    const count = Array.isArray(row.target_instance_ids)
      ? row.target_instance_ids.length
      : Array.isArray(row.external_instance_ids)
        ? row.external_instance_ids.length
        : 0
    if (count > 1) {
      parts.push(displayLocale === 'en-US' ? `${count} IPs` : `${count} 台`)
    }
    return parts.join(' · ')
  }

  const isChangeBandwidth = action === 'change_bandwidth' || (!action && Boolean(row.instance_id) && Boolean(row.next_spec_key))
  if (isChangeBandwidth) {
    const label = displayLocale === 'en-US'
      ? 'Static IP Bandwidth Upgrade'
      : displayLocale === 'zh-TW'
        ? '靜態 IP 升配頻寬'
        : '静态 IP 升配带宽'
    const parts: string[] = [label]
    const targetMbps = parsePositiveInt(row.target_mbps)
      || parsePositiveInt(row.mbps)
      || parsePositiveInt(row.bandwidth_mbps)
    if (targetMbps > 0) {
      parts.push(`${targetMbps} Mbps`)
    }
    return parts.join(' · ')
  }

  return ''
}

const isStaticIPPurchaseSpec = (row: Record<string, unknown>): boolean => {
  const hasCountryCode = Boolean(normalizeText(row.country_code))
  if (!hasCountryCode) return false
  const hasCityCode = Boolean(normalizeText(row.city_code))
  const hasDuration = parsePositiveInt(row.duration_days) > 0
  return hasCityCode || hasDuration
}

const formatStaticIPPurchaseSpec = (row: Record<string, unknown>, locale?: string): string => {
  const displayLocale = resolveDisplayLocale(locale)
  const countryCode = normalizeText(row.country_code)
  const cityCode = normalizeText(row.city_code)
  const country = resolveStaticIPCountryDisplayName(
    countryCode,
    toLocalizedRecordOrString(row.country_name),
    displayLocale,
  )
  let city = resolveStaticIPCityDisplayName(
    countryCode,
    cityCode,
    toLocalizedRecordOrString(row.city_name),
    displayLocale,
    undefined,
    RANDOM_CITY_LABELS[displayLocale],
  )
  if (city && cityCode && city.toUpperCase() === cityCode.toUpperCase() && COMMON_CITY_NAMES[cityCode.toUpperCase()]?.[displayLocale]) {
    city = COMMON_CITY_NAMES[cityCode.toUpperCase()]![displayLocale]
  }
  const regionParts: string[] = []
  if (country) regionParts.push(country)
  if (city && city.toLowerCase() !== country.toLowerCase()) {
    regionParts.push(city)
  }
  const regionText = regionParts.join(' / ')
    || resolveLocalizedText(row.area_name, locale)
    || normalizeText(row.area_name)
    || normalizeText(row.area_code)

  const parts: string[] = []
  if (regionText) parts.push(regionText)
  const mbps = parsePositiveInt(row.bandwidth_mbps ?? row.mbps)
  if (mbps > 0) parts.push(`${mbps} Mbps`)
  const duration = formatDurationLabel(parsePositiveInt(row.duration_days), displayLocale)
  if (duration) parts.push(duration)
  return parts.join(' · ')
}

const formatSpecValue = (value: unknown, locale?: string): string => {
  if (Array.isArray(value)) {
    return value.map((entry) => formatSpecValue(entry, locale)).filter(Boolean).join(', ')
  }
  if (value === null || value === undefined) return ''
  if (isLocalizedObject(value)) {
    return resolveLocalizedText(value, locale)
  }
  if (typeof value === 'object') {
    try {
      return JSON.stringify(value)
    } catch {
      return ''
    }
  }
  return normalizeText(value)
}

export const formatSkuSpecValues = (specValues: unknown, locale?: string) => {
  if (!specValues || typeof specValues !== 'object' || Array.isArray(specValues)) return ''
  if (isLocalizedObject(specValues)) {
    return resolveLocalizedText(specValues, locale)
  }
  const row = specValues as Record<string, unknown>
  const actionText = formatStaticIPActionSnapshot(row, locale)
  if (actionText) return actionText
  if (isStaticIPPurchaseSpec(row)) {
    const formatted = formatStaticIPPurchaseSpec(row, locale)
    if (formatted) return formatted
  }
  return Object.entries(row)
    .filter(([key]) => !INTERNAL_SPEC_KEYS.has(normalizeText(key)))
    .map(([key, value]) => {
      const keyText = normalizeText(key)
      const valueText = formatSpecValue(value, locale)
      if (!valueText) return ''
      if (!keyText) return valueText
      return `${keyText}: ${valueText}`
    })
    .filter(Boolean)
    .join(' / ')
}

export const formatCurrentLocaleSkuSpec = (specValues: Record<string, string> | undefined, locale: string) => {
  if (specValues && SUPPORTED_LOCALES.some((code) => code in specValues)) {
    return normalizeText(specValues[locale])
  }
  return formatSkuSpecValues(specValues, locale)
}

export const resolveSkuCodeFromSnapshot = (snapshot: unknown, options?: { defaultLabel?: string }) => {
  if (!snapshot || typeof snapshot !== 'object' || Array.isArray(snapshot)) return ''
  const row = snapshot as Record<string, unknown>
  const rawCode = normalizeText(row.sku_code)
  if (!rawCode) return ''
  if (rawCode.toUpperCase() === 'DEFAULT') {
    return normalizeText(options?.defaultLabel)
  }
  return rawCode
}

export const resolveSkuSpecFromSnapshot = (snapshot: unknown, locale?: string) => {
  if (!snapshot || typeof snapshot !== 'object' || Array.isArray(snapshot)) return ''
  const row = snapshot as Record<string, unknown>
  if (Object.prototype.hasOwnProperty.call(row, 'spec_values')) {
    return formatSkuSpecValues(row.spec_values, locale)
  }
  return formatSkuSpecValues(row, locale)
}

// formatSkuDisplayLabel 构造"规格 · 编码"展示文本，spec 和 code 有任一显示，都有则拼接。
// 用于订单列表、退款列表等后台管理界面统一 SKU 展示。
export const formatSkuDisplayLabel = (snapshot: unknown, locale?: string) => {
  const spec = resolveSkuSpecFromSnapshot(snapshot, locale)
  const code = resolveSkuCodeFromSnapshot(snapshot)
  if (spec && code) return `${spec} · ${code}`
  return spec || code
}
