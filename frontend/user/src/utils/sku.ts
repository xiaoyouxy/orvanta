export const normalizeSkuId = (value: unknown) => {
  const numberValue = Number(value)
  if (!Number.isFinite(numberValue)) return 0
  const integerValue = Math.trunc(numberValue)
  return integerValue > 0 ? integerValue : 0
}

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

const STATIC_IP_SPEC_KEYS = [
  'country_code',
  'city_code',
  'country_name',
  'city_name',
  'bandwidth_mbps',
  'duration_days',
  'renew_spec_key',
  'area_code',
  'proxy_type',
] as const

const EN_COUNTRY_OVERRIDES: Record<string, string> = {
  HK: 'Hong Kong',
  MO: 'Macao',
}

const FALLBACK_COUNTRY_NAMES: Record<string, Record<DisplayLocale, string>> = {
  US: { 'zh-CN': '美国', 'zh-TW': '美國', 'en-US': 'United States' },
  JP: { 'zh-CN': '日本', 'zh-TW': '日本', 'en-US': 'Japan' },
  SG: { 'zh-CN': '新加坡', 'zh-TW': '新加坡', 'en-US': 'Singapore' },
  HK: { 'zh-CN': '香港', 'zh-TW': '香港', 'en-US': 'Hong Kong' },
  TW: { 'zh-CN': '台湾', 'zh-TW': '台灣', 'en-US': 'Taiwan' },
  GB: { 'zh-CN': '英国', 'zh-TW': '英國', 'en-US': 'United Kingdom' },
  DE: { 'zh-CN': '德国', 'zh-TW': '德國', 'en-US': 'Germany' },
  FR: { 'zh-CN': '法国', 'zh-TW': '法國', 'en-US': 'France' },
  CA: { 'zh-CN': '加拿大', 'zh-TW': '加拿大', 'en-US': 'Canada' },
  AU: { 'zh-CN': '澳大利亚', 'zh-TW': '澳洲', 'en-US': 'Australia' },
  KR: { 'zh-CN': '韩国', 'zh-TW': '韓國', 'en-US': 'South Korea' },
  NL: { 'zh-CN': '荷兰', 'zh-TW': '荷蘭', 'en-US': 'Netherlands' },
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

const regionDisplayNamesCache = new Map<DisplayLocale, Intl.DisplayNames | null>()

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

const getRegionDisplayNames = (locale: DisplayLocale): Intl.DisplayNames | null => {
  if (regionDisplayNamesCache.has(locale)) {
    return regionDisplayNamesCache.get(locale) ?? null
  }
  let instance: Intl.DisplayNames | null = null
  if (typeof Intl !== 'undefined' && typeof Intl.DisplayNames === 'function') {
    try {
      instance = new Intl.DisplayNames([locale], {
        type: 'region',
        style: locale === 'en-US' ? 'long' : 'short',
      })
    } catch {
      instance = null
    }
  }
  regionDisplayNamesCache.set(locale, instance)
  return instance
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

const resolveTextOrLocalized = (value: unknown, locale?: string): string => {
  const parsed = parseJSONLike(value)
  if (isLocalizedObject(parsed)) {
    return resolveLocalizedText(parsed, locale)
  }
  if (typeof parsed === 'string' || typeof parsed === 'number') {
    return normalizeText(parsed)
  }
  return ''
}

const resolveCountryLabel = (row: Record<string, unknown>, locale?: string): string => {
  const explicitName = resolveTextOrLocalized(row.country_name, locale)
  if (explicitName) return explicitName
  const code = normalizeText(row.country_code).toUpperCase()
  if (!code) return ''
  const displayLocale = resolveDisplayLocale(locale)
  if (displayLocale === 'en-US' && EN_COUNTRY_OVERRIDES[code]) {
    return EN_COUNTRY_OVERRIDES[code]
  }
  if (/^[A-Z]{2}$/.test(code)) {
    const displayNames = getRegionDisplayNames(displayLocale)
    if (displayNames) {
      const resolved = normalizeText(displayNames.of(code))
      if (resolved && resolved.toUpperCase() !== code) {
        return resolved
      }
    }
  }
  return FALLBACK_COUNTRY_NAMES[code]?.[displayLocale] || code
}

const resolveCityLabel = (row: Record<string, unknown>, locale?: string): string => {
  const explicitName = resolveTextOrLocalized(row.city_name, locale)
  if (explicitName) return explicitName
  const rawCode = normalizeText(row.city_code)
  if (!rawCode) return ''
  const displayLocale = resolveDisplayLocale(locale)
  return COMMON_CITY_NAMES[rawCode.toUpperCase()]?.[displayLocale] || rawCode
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
  return STATIC_IP_SPEC_KEYS.some((key) => Object.prototype.hasOwnProperty.call(row, key))
}

const formatStaticIPPurchaseSpec = (row: Record<string, unknown>, locale?: string): string => {
  const displayLocale = resolveDisplayLocale(locale)
  const country = resolveCountryLabel(row, locale)
  const city = resolveCityLabel(row, locale)
  const regionParts: string[] = []
  if (country) regionParts.push(country)
  if (city && city.toLowerCase() !== country.toLowerCase()) {
    regionParts.push(city)
  }
  const regionText = regionParts.join(' / ')
    || resolveTextOrLocalized(row.area_name, locale)
    || normalizeText(row.area_code)

  const parts: string[] = []
  if (regionText) parts.push(regionText)
  const mbps = parsePositiveInt(row.bandwidth_mbps ?? row.mbps)
  if (mbps > 0) parts.push(`${mbps} Mbps`)
  const duration = formatDurationLabel(parsePositiveInt(row.duration_days), displayLocale)
  if (duration) parts.push(duration)
  return parts.join(' · ')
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
  const rows = value as Record<string, unknown>
  const chain = localeFallbacks(locale)
  for (const code of chain) {
    const text = normalizeText(rows[code])
    if (text) return text
  }
  for (const code of SUPPORTED_LOCALES) {
    const text = normalizeText(rows[code])
    if (text) return text
  }
  return ''
}

const parseJSONLike = (value: unknown): unknown => {
  if (typeof value !== 'string') return value
  const trimmed = value.trim()
  if (!trimmed || (!trimmed.startsWith('{') && !trimmed.startsWith('['))) return value
  try {
    return JSON.parse(trimmed)
  } catch {
    return value
  }
}

const firstNonEmptyValue = (row: Record<string, unknown>, keys: string[]) => {
  for (const key of keys) {
    if (row[key] !== undefined && row[key] !== null && normalizeText(row[key])) {
      return row[key]
    }
  }
  return undefined
}

const formatSpecArray = (values: unknown[], locale?: string) => {
  return values
    .map((entry) => {
      const normalizedEntry = parseJSONLike(entry)
      if (normalizedEntry && typeof normalizedEntry === 'object' && !Array.isArray(normalizedEntry) && !isLocalizedObject(normalizedEntry)) {
        const row = normalizedEntry as Record<string, unknown>
        const label = normalizeText(firstNonEmptyValue(row, ['label', 'name', 'key', 'title', 'spec_name', 'option_name']))
        const value = firstNonEmptyValue(row, ['value', 'val', 'text', 'spec_value', 'option_value'])
        const valueText = normalizeSpecValue(value, locale)
        if (label && valueText) return `${label}:${valueText}`
        if (valueText) return valueText
      }
      return normalizeSpecValue(normalizedEntry, locale)
    })
    .filter(Boolean)
    .join(' / ')
}

const normalizeSpecValue = (raw: unknown, locale?: string): string => {
  const value = parseJSONLike(raw)
  if (Array.isArray(value)) {
    return formatSpecArray(value, locale)
  }
  if (value === null || value === undefined) return ''
  if (isLocalizedObject(value)) {
    return resolveLocalizedText(value, locale)
  }
  if (typeof value === 'object') {
    const entries = Object.entries(value as Record<string, unknown>)
      .filter(([key]) => !INTERNAL_SPEC_KEYS.has(normalizeText(key)))
      .map(([key, entryValue]) => {
        const valueText = normalizeSpecValue(entryValue, locale)
        if (!valueText) return ''
        const keyText = normalizeText(key)
        return keyText ? `${keyText}:${valueText}` : valueText
      })
      .filter(Boolean)
    return entries.join(', ')
  }
  return normalizeText(value)
}

export const formatSkuSpecValues = (specValues: unknown, locale?: string) => {
  const normalizedSpecValues = parseJSONLike(specValues)
  if (!normalizedSpecValues) return ''
  if (Array.isArray(normalizedSpecValues)) {
    return formatSpecArray(normalizedSpecValues, locale)
  }
  if (typeof normalizedSpecValues !== 'object') return normalizeSpecValue(normalizedSpecValues, locale)
  if (isLocalizedObject(normalizedSpecValues)) {
    return resolveLocalizedText(normalizedSpecValues, locale)
  }
  const row = normalizedSpecValues as Record<string, unknown>
  const staticIPActionText = formatStaticIPActionSnapshot(row, locale)
  if (staticIPActionText) return staticIPActionText
  if (isStaticIPPurchaseSpec(row)) {
    return formatStaticIPPurchaseSpec(row, locale)
  }
  const entries = Object.entries(row)
    .filter(([key]) => !INTERNAL_SPEC_KEYS.has(normalizeText(key)))
    .map(([key, value]) => {
      const normalizedValue = normalizeSpecValue(value, locale)
      if (!normalizedValue) return ''
      const normalizedKey = normalizeText(key)
      if (!normalizedKey) return normalizedValue
      return `${normalizedKey}:${normalizedValue}`
    })
    .filter(Boolean)
  return entries.join(' / ')
}

export const buildSkuDisplayText = (payload: {
  skuCode?: unknown
  specValues?: unknown
  fallback?: string
  locale?: string
}) => {
  const specText = formatSkuSpecValues(payload.specValues, payload.locale)
  if (specText) return specText
  return payload.fallback || ''
}

export const buildSkuDisplayTextFromSnapshot = (snapshot: unknown, options?: { fallback?: string; locale?: string }) => {
  const normalizedSnapshot = parseJSONLike(snapshot)
  if (!normalizedSnapshot || typeof normalizedSnapshot !== 'object' || Array.isArray(normalizedSnapshot)) {
    return options?.fallback || ''
  }
  const row = normalizedSnapshot as Record<string, unknown>
  const staticIPActionText = formatStaticIPActionSnapshot(row, options?.locale)
  if (staticIPActionText) return staticIPActionText
  const hasSpecValues = Object.prototype.hasOwnProperty.call(row, 'spec_values')
  const hasSkuMeta = ['sku_code', 'sku_id', 'image'].some((key) => Object.prototype.hasOwnProperty.call(row, key))
  const specValues = hasSpecValues ? row.spec_values : (hasSkuMeta ? undefined : row)
  return buildSkuDisplayText({
    skuCode: row.sku_code,
    specValues,
    fallback: options?.fallback || '',
    locale: options?.locale,
  })
}
