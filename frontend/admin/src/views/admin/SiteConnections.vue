<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { useAdminAuthStore } from '@/stores/auth'
import { AlertTriangle, ChevronDown } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import type {
  AdminSiteConnection,
  AdminSiteConnectionPingResult,
  AdminStaticIPPricingConfig,
  ProxyCheapLocationGranularity,
  ProxyCheapSyncConfig,
} from '@/api/types'
import IdCell from '@/components/IdCell.vue'
import { Button, buttonVariants } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Dialog, DialogScrollContent, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import TableSkeleton from '@/components/TableSkeleton.vue'
import ListPagination from '@/components/ListPagination.vue'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { getLocalizedText } from '@/utils/format'
import {
  CONNECTION_PROTOCOLS,
  PROXY_CHEAP_PERIOD_OPTIONS,
  PROXY_CHEAP_SERVICE_OPTIONS,
  extractPreservedExtraConfig,
  formatProxyCheapServiceKey,
  getConnectionProtocolMeta,
  isProxyCheapProtocol,
  isStaticProxyProtocol,
  mergeConnectionExtraConfig,
  parseLowBalanceThreshold,
  parseProxyCheapSyncConfig,
  resolveConnectionBalance,
  resolveProtocolBaseUrlOnSwitch,
  supportsCategoryMarkups,
  toProxyCheapSyncFormDraft,
  validateAndSerializeProxyCheapSyncConfig,
  validateConnectionExchangeRate,
  type ConnectionBalanceDisplay,
} from '@/utils/staticIp'
import { confirmAction } from '@/utils/confirm'
import { notifyError, notifySuccess } from '@/utils/notify'
import { useFormValidation, rules } from '@/composables/useFormValidation'

interface DurationMultiplierRow {
  days: string
  multiplier: string
}

interface DurationDiscountRow {
  days: string
  discount: string
}

const DEFAULT_NEW_STATIC_PROXY_MIN_PROFIT_30D = '20'

const DURATION_DISCOUNT_PRESETS = [
  { days: '60', discount: '95', labelKey: 'siteConnections.form.durationDiscountPreset60' },
  { days: '180', discount: '90', labelKey: 'siteConnections.form.durationDiscountPreset180' },
  { days: '360', discount: '85', labelKey: 'siteConnections.form.durationDiscountPreset360' },
  { days: '365', discount: '85', labelKey: 'siteConnections.form.durationDiscountPreset365' },
] as const

const { t } = useI18n()
const authStore = useAdminAuthStore()
const canCreateConnection = computed(() => authStore.hasPermission('POST:/admin/site-connections'))
const canEditConnection = computed(() => authStore.hasPermission('PUT:/admin/site-connections/:id'))
const canDeleteConnection = computed(() => authStore.hasPermission('DELETE:/admin/site-connections/:id'))
const canPingConnection = computed(() => authStore.hasPermission('POST:/admin/site-connections/:id/ping'))
const canToggleConnectionStatus = computed(() => authStore.hasPermission('PUT:/admin/site-connections/:id/status'))
const canReapplyMarkup = computed(() => authStore.hasPermission('POST:/admin/site-connections/:id/reapply-markup'))
const canViewStaticIPSupply = computed(() => authStore.hasPermission('GET:/admin/static-ips/lines'))
const canLoadUpstreamCategories = computed(() => authStore.hasPermission('GET:/admin/upstream-categories'))
const loading = ref(true)
const siteCurrency = ref('CNY')
const connections = ref<AdminSiteConnection[]>([])
const pingResults = reactive<Record<number, AdminSiteConnectionPingResult>>({})
const pagination = reactive({
  page: 1,
  page_size: 20,
  total: 0,
  total_page: 1,
})
const showModal = ref(false)
const isEditing = ref(false)
const editingId = ref<number | null>(null)
const pingingId = ref<number | null>(null)

const form = reactive({
  name: '',
  base_url: '',
  api_key: '',
  api_secret: '',
  protocol: 'dujiao-next',
  callback_url: '',
  retry_max: 3,
  retry_intervals: '30,60,120',
  exchange_rate: 1 as number | string,
  price_markup_percent: 0 as number | string,
  price_rounding_mode: 'none',
  auto_sync_price: 'false',
  allow_new_purchase: true,
  allow_renew: true,
  low_balance_threshold: 0 as number | string,
})
const pricingForm = reactive({
  min_margin_percent: '',
  min_profit_per_30d: '',
  base_bandwidth_mbps: '',
  bandwidth_step_mbps: '',
  bandwidth_step_upstream_price: '',
  duration_discounts: [] as DurationDiscountRow[],
  duration_multipliers: [] as DurationMultiplierRow[],
})
const pricingErrors = reactive<Record<string, string>>({})
const proxyCheapSectionOpen = ref(true)
const proxyCheapForm = reactive({
  serviceKeys: ['static-residential-ipv4:standard'] as string[],
  countriesText: '',
  location_granularity: 'country' as ProxyCheapLocationGranularity,
  cityCountriesText: '',
  periods_months: [1, 2, 3] as number[],
  coupon_code: '',
})
const proxyCheapErrors = reactive<Record<string, string>>({})
const modalFormRef = ref<HTMLFormElement | null>(null)
let preservedExtraConfig: Record<string, unknown> = {}
let minProfitPer30dTouched = false

const reapplyingId = ref<number | null>(null)
const protocolMeta = computed(() => getConnectionProtocolMeta(form.protocol))
const isUsdBilled = computed(() => protocolMeta.value?.billingCurrency === 'USD')
const hidesCallbackUrl = computed(() => protocolMeta.value?.hidesCallbackUrl ?? false)
const hidesAutoSyncPrice = computed(() => protocolMeta.value?.hidesAutoSyncPrice ?? false)
const isProxyCheap = computed(() => isProxyCheapProtocol(form.protocol))
const showCategoryMarkups = computed(() => supportsCategoryMarkups(form.protocol))
const showStaticIpPricing = computed(() => isStaticProxyProtocol(form.protocol))
const showUsdExchangeRateCallout = computed(
  () => isUsdBilled.value && siteCurrency.value !== protocolMeta.value?.billingCurrency,
)
const showZeroMarkupWarning = computed(() => {
  if (!isUsdBilled.value) return false
  const minProfit = parseStrictDecimal(pricingForm.min_profit_per_30d)
  if (minProfit !== null && minProfit > 0) return false
  if (form.price_markup_percent === '' || form.price_markup_percent === null) return true
  const n = Number(form.price_markup_percent)
  return !Number.isFinite(n) || n <= 0
})
const lowBalanceCurrencyLabel = computed(
  () => protocolMeta.value?.billingCurrency || siteCurrency.value,
)
const proxyCheapSummaryText = computed(() =>
  t('siteConnections.proxyCheap.summary', {
    services: proxyCheapForm.serviceKeys.length,
    periods: proxyCheapForm.periods_months.length > 0
      ? [...proxyCheapForm.periods_months].sort((a, b) => a - b).join('/')
      : '-',
  }),
)

const clearPricingErrors = () => {
  for (const key of Object.keys(pricingErrors)) {
    pricingErrors[key] = ''
  }
}

const clearProxyCheapErrors = () => {
  for (const key of Object.keys(proxyCheapErrors)) {
    proxyCheapErrors[key] = ''
  }
}

const toggleProxyCheapService = (serviceKey: string) => {
  const idx = proxyCheapForm.serviceKeys.indexOf(serviceKey)
  if (idx >= 0) {
    proxyCheapForm.serviceKeys.splice(idx, 1)
  } else {
    proxyCheapForm.serviceKeys.push(serviceKey)
  }
  proxyCheapErrors.services = ''
}

const toggleProxyCheapPeriod = (months: number) => {
  const idx = proxyCheapForm.periods_months.indexOf(months)
  if (idx >= 0) {
    proxyCheapForm.periods_months.splice(idx, 1)
  } else {
    proxyCheapForm.periods_months.push(months)
    proxyCheapForm.periods_months.sort((a, b) => a - b)
  }
  proxyCheapErrors.periods_months = ''
}

const validateAndBuildProxyCheapConfig = (): {
  valid: boolean
  config?: ProxyCheapSyncConfig
} => {
  clearProxyCheapErrors()
  if (!isProxyCheap.value) {
    return { valid: true }
  }
  const result = validateAndSerializeProxyCheapSyncConfig({
    serviceKeys: proxyCheapForm.serviceKeys,
    countriesText: proxyCheapForm.countriesText,
    location_granularity: proxyCheapForm.location_granularity,
    cityCountriesText: proxyCheapForm.cityCountriesText,
    periods_months: proxyCheapForm.periods_months,
    coupon_code: proxyCheapForm.coupon_code,
  })
  if (result.errors.services) {
    proxyCheapErrors.services = t('siteConnections.proxyCheap.servicesRequired')
  }
  if (result.errors.countries) {
    proxyCheapErrors.countries = t('siteConnections.proxyCheap.countriesInvalid')
  }
  if (result.errors.city_countries === 'required') {
    proxyCheapErrors.city_countries = t('siteConnections.proxyCheap.cityCountriesRequired')
  } else if (result.errors.city_countries === 'invalid_codes') {
    proxyCheapErrors.city_countries = t('siteConnections.proxyCheap.cityCountriesInvalid')
  }
  if (result.errors.periods_months) {
    proxyCheapErrors.periods_months = t('siteConnections.proxyCheap.periodsRequired')
  }
  if (result.errors.coupon_code) {
    proxyCheapErrors.coupon_code = t('siteConnections.proxyCheap.couponCodeTooLong')
  }
  return { valid: result.valid, config: result.config }
}

const resetStaticIpPricing = (extraConfig?: Record<string, unknown> | null) => {
  preservedExtraConfig = extractPreservedExtraConfig(extraConfig, ['static_ip_pricing', 'proxy_cheap'])

  const parsedProxyCheap = toProxyCheapSyncFormDraft(parseProxyCheapSyncConfig(extraConfig))
  proxyCheapForm.serviceKeys = parsedProxyCheap.serviceKeys
  proxyCheapForm.countriesText = parsedProxyCheap.countriesText
  proxyCheapForm.location_granularity = parsedProxyCheap.location_granularity
  proxyCheapForm.cityCountriesText = parsedProxyCheap.cityCountriesText
  proxyCheapForm.periods_months = parsedProxyCheap.periods_months
  proxyCheapForm.coupon_code = parsedProxyCheap.coupon_code
  proxyCheapSectionOpen.value = true
  clearProxyCheapErrors()

  const rawPricing =
    extraConfig && typeof extraConfig === 'object' && !Array.isArray(extraConfig)
      ? extraConfig.static_ip_pricing
      : null
  const pricing =
    rawPricing && typeof rawPricing === 'object' && !Array.isArray(rawPricing)
      ? (rawPricing as Record<string, unknown>)
      : null

  const stringifyNum = (v: unknown) => (v === null || v === undefined ? '' : String(v))
  pricingForm.min_margin_percent = stringifyNum(pricing?.min_margin_percent)
  pricingForm.min_profit_per_30d = stringifyNum(pricing?.min_profit_per_30d)
  pricingForm.base_bandwidth_mbps = stringifyNum(pricing?.base_bandwidth_mbps)
  pricingForm.bandwidth_step_mbps = stringifyNum(pricing?.bandwidth_step_mbps)
  pricingForm.bandwidth_step_upstream_price = stringifyNum(pricing?.bandwidth_step_upstream_price)
  minProfitPer30dTouched = false

  const discountRows: DurationDiscountRow[] = []
  const rawDiscounts = pricing?.duration_discounts
  if (rawDiscounts && typeof rawDiscounts === 'object' && !Array.isArray(rawDiscounts)) {
    const entries = Object.entries(rawDiscounts as Record<string, unknown>).sort(
      (a, b) => Number(a[0]) - Number(b[0]),
    )
    for (const [days, rate] of entries) {
      discountRows.push({ days: String(days), discount: stringifyNum(rate) })
    }
  }
  pricingForm.duration_discounts = discountRows

  const rows: DurationMultiplierRow[] = []
  const rawMults = pricing?.duration_multipliers
  if (rawMults && typeof rawMults === 'object' && !Array.isArray(rawMults)) {
    const entries = Object.entries(rawMults as Record<string, unknown>).sort(
      (a, b) => Number(a[0]) - Number(b[0]),
    )
    for (const [days, mult] of entries) {
      rows.push({ days: String(days), multiplier: stringifyNum(mult) })
    }
  }
  pricingForm.duration_multipliers = rows
  clearPricingErrors()
}

const hasDurationDiscountDay = (days: string): boolean =>
  pricingForm.duration_discounts.some((row) => String(row.days ?? '').trim() === days)

const addDurationDiscountPreset = (days: string, discount: string) => {
  if (hasDurationDiscountDay(days)) return
  pricingForm.duration_discounts.push({ days, discount })
  pricingErrors.duration_discounts = ''
}

const addDurationDiscountRow = () => {
  pricingForm.duration_discounts.push({ days: '', discount: '' })
  pricingErrors.duration_discounts = ''
}

const removeDurationDiscountRow = (index: number) => {
  pricingForm.duration_discounts.splice(index, 1)
  pricingErrors.duration_discounts = ''
}

const addDurationMultiplierRow = () => {
  pricingForm.duration_multipliers.push({ days: '', multiplier: '' })
  pricingErrors.duration_multipliers = ''
}

const removeDurationMultiplierRow = (index: number) => {
  pricingForm.duration_multipliers.splice(index, 1)
  pricingErrors.duration_multipliers = ''
}

const parseStrictDecimal = (raw: string): number | null => {
  const trimmed = raw.trim()
  if (!trimmed) return null
  const n = Number(trimmed)
  return Number.isFinite(n) ? n : null
}

const handleMinProfitPer30dInput = () => {
  minProfitPer30dTouched = true
  pricingErrors.min_profit_per_30d = ''
}

const handleMinProfitPer30dBlur = () => {
  const raw = pricingForm.min_profit_per_30d.trim()
  if (!raw) {
    pricingErrors.min_profit_per_30d = ''
    return
  }
  const n = parseStrictDecimal(raw)
  pricingErrors.min_profit_per_30d =
    n === null || n < 0 ? t('siteConnections.form.invalidMinProfitPer30d') : ''
}

const handleDurationDiscountInput = () => {
  pricingErrors.duration_discounts = ''
}

const handleDurationDiscountDaysBlur = (index: number) => {
  const row = pricingForm.duration_discounts[index]
  if (!row) return
  const daysText = String(row.days ?? '').trim()
  if (!daysText) return
  const duplicate = pricingForm.duration_discounts.some(
    (other, idx) => idx !== index && String(other.days ?? '').trim() === daysText,
  )
  if (!/^[1-9]\d*$/.test(daysText) || duplicate) {
    pricingErrors.duration_discounts = t('siteConnections.form.invalidDurationDiscount')
  }
}

const handleDurationDiscountRateBlur = (index: number) => {
  const row = pricingForm.duration_discounts[index]
  if (!row) return
  const rateText = String(row.discount ?? '').trim()
  if (!rateText) return
  const rate = parseStrictDecimal(rateText)
  if (rate === null || rate <= 0 || rate > 100) {
    pricingErrors.duration_discounts = t('siteConnections.form.invalidDurationDiscount')
  }
}

const validateAndBuildStaticIpPricing = (): {
  valid: boolean
  pricing?: AdminStaticIPPricingConfig
} => {
  clearPricingErrors()
  if (!showStaticIpPricing.value) {
    return { valid: true }
  }

  let valid = true
  const pricing: AdminStaticIPPricingConfig = {}

  if (pricingForm.min_margin_percent.trim() !== '') {
    const n = parseStrictDecimal(pricingForm.min_margin_percent)
    if (n === null || n < 0) {
      pricingErrors.min_margin_percent = t('siteConnections.form.invalidMinMargin')
      valid = false
    } else {
      pricing.min_margin_percent = n
    }
  }

  if (pricingForm.min_profit_per_30d.trim() !== '') {
    const n = parseStrictDecimal(pricingForm.min_profit_per_30d)
    if (n === null || n < 0) {
      pricingErrors.min_profit_per_30d = t('siteConnections.form.invalidMinProfitPer30d')
      valid = false
    } else {
      pricing.min_profit_per_30d = n
    }
  }

  if (pricingForm.base_bandwidth_mbps.trim() !== '') {
    const trimmed = pricingForm.base_bandwidth_mbps.trim()
    if (!/^[1-9]\d*$/.test(trimmed)) {
      pricingErrors.base_bandwidth_mbps = t('siteConnections.form.invalidBaseBandwidth')
      valid = false
    } else {
      pricing.base_bandwidth_mbps = Number(trimmed)
    }
  }

  if (pricingForm.bandwidth_step_mbps.trim() !== '') {
    const trimmed = pricingForm.bandwidth_step_mbps.trim()
    if (!/^\d+$/.test(trimmed)) {
      pricingErrors.bandwidth_step_mbps = t('siteConnections.form.invalidBandwidthStep')
      valid = false
    } else {
      pricing.bandwidth_step_mbps = Number(trimmed)
    }
  }

  if (pricingForm.bandwidth_step_upstream_price.trim() !== '') {
    const n = parseStrictDecimal(pricingForm.bandwidth_step_upstream_price)
    if (n === null || n < 0) {
      pricingErrors.bandwidth_step_upstream_price = t('siteConnections.form.invalidBandwidthStepPrice')
      valid = false
    } else {
      pricing.bandwidth_step_upstream_price = n
    }
  }

  const discounts: Record<string, number> = {}
  const seenDiscountDays = new Set<string>()
  for (const row of pricingForm.duration_discounts) {
    const daysText = String(row.days ?? '').trim()
    const rateText = String(row.discount ?? '').trim()
    if (!daysText && !rateText) continue
    if (!/^[1-9]\d*$/.test(daysText) || seenDiscountDays.has(daysText)) {
      pricingErrors.duration_discounts = t('siteConnections.form.invalidDurationDiscount')
      valid = false
      continue
    }
    const rate = parseStrictDecimal(rateText)
    if (rate === null || rate <= 0 || rate > 100) {
      pricingErrors.duration_discounts = t('siteConnections.form.invalidDurationDiscount')
      valid = false
      continue
    }
    seenDiscountDays.add(daysText)
    discounts[daysText] = rate
  }
  if (Object.keys(discounts).length > 0) {
    pricing.duration_discounts = discounts
  }

  const multipliers: Record<string, number> = {}
  const seenDays = new Set<string>()
  for (const row of pricingForm.duration_multipliers) {
    const daysText = String(row.days ?? '').trim()
    const multText = String(row.multiplier ?? '').trim()
    if (!daysText && !multText) continue
    if (!/^[1-9]\d*$/.test(daysText) || seenDays.has(daysText)) {
      pricingErrors.duration_multipliers = t('siteConnections.form.invalidDurationMultiplier')
      valid = false
      continue
    }
    const mult = parseStrictDecimal(multText)
    if (mult === null || mult <= 0) {
      pricingErrors.duration_multipliers = t('siteConnections.form.invalidDurationMultiplier')
      valid = false
      continue
    }
    seenDays.add(daysText)
    multipliers[daysText] = mult
  }
  if (Object.keys(multipliers).length > 0) {
    pricing.duration_multipliers = multipliers
  }

  return {
    valid,
    pricing: Object.keys(pricing).length > 0 ? pricing : undefined,
  }
}

// 按上游分类加价：键为上游分类 ID，值为输入框内容（空表示沿用默认加价）
interface UpstreamCategoryItem {
  id: number
  parent_id: number
  name: Record<string, string>
  sort_order: number
}
const categoryMarkupInputs = reactive<Record<string, number | string>>({})
const upstreamCategories = ref<UpstreamCategoryItem[]>([])
const loadingUpstreamCategories = ref(false)
const upstreamCategoriesLoaded = ref(false)
const upstreamCategoriesSupported = ref(true)

const resetCategoryMarkups = (source?: Record<string, number> | null) => {
  for (const key of Object.keys(categoryMarkupInputs)) delete categoryMarkupInputs[key]
  for (const [key, value] of Object.entries(source || {})) categoryMarkupInputs[key] = value
  upstreamCategories.value = []
  upstreamCategoriesLoaded.value = false
  upstreamCategoriesSupported.value = true
}

// 按父子关系展开成带缩进层级的列表，成环或父分类缺失的分类按顶层处理
const categoryRows = computed(() => {
  const items = upstreamCategories.value
  const ids = new Set(items.map((c) => c.id))
  const childrenOf = new Map<number, UpstreamCategoryItem[]>()
  for (const c of items) {
    const parent = ids.has(c.parent_id) && c.parent_id !== c.id ? c.parent_id : 0
    const list = childrenOf.get(parent) || []
    list.push(c)
    childrenOf.set(parent, list)
  }
  const rows: { category: UpstreamCategoryItem; depth: number }[] = []
  const visited = new Set<number>()
  const walk = (parent: number, depth: number) => {
    const list = [...(childrenOf.get(parent) || [])].sort((a, b) => a.sort_order - b.sort_order || a.id - b.id)
    for (const c of list) {
      if (visited.has(c.id)) continue
      visited.add(c.id)
      rows.push({ category: c, depth })
      walk(c.id, depth + 1)
    }
  }
  walk(0, 0)
  return rows
})

const loadUpstreamCategories = async () => {
  if (!canLoadUpstreamCategories.value || !editingId.value) return
  loadingUpstreamCategories.value = true
  try {
    const res = await adminAPI.getUpstreamCategories({ connection_id: String(editingId.value) })
    const data = res.data.data as { supported?: boolean; categories?: UpstreamCategoryItem[] } | null
    upstreamCategoriesSupported.value = data?.supported ?? false
    upstreamCategories.value = data?.categories || []
    upstreamCategoriesLoaded.value = true
  } catch (err: any) {
    notifyError(err?.response?.data?.message || err?.message)
  } finally {
    loadingUpstreamCategories.value = false
  }
}

const siteConnectionSchema = {
  name: [rules.required()],
  base_url: [rules.required(), rules.url()],
  api_key: [rules.required()],
  api_secret: [
    (value: unknown) => {
      if (!isEditing.value && String(value ?? '').trim() === '') {
        return t('siteConnections.form.apiSecretRequired')
      }
      return true
    },
  ],
  exchange_rate: [
    (value: unknown) => {
      const err = validateConnectionExchangeRate(form.protocol, value, siteCurrency.value)
      if (err === 'non_positive') {
        return t('siteConnections.form.exchangeRateInvalid')
      }
      if (err === 'ipdeep_same_rate_mismatch') {
        return t('siteConnections.form.exchangeRateIpdeepMismatch', { currency: siteCurrency.value })
      }
      return true
    },
  ],
  low_balance_threshold: [
    (value: unknown) => {
      if (parseLowBalanceThreshold(value) === null) {
        return t('siteConnections.form.lowBalanceThresholdInvalid')
      }
      return true
    },
  ],
}
const { errors, validate, validateField, clearErrors } = useFormValidation(siteConnectionSchema)

const fetchSiteCurrency = async () => {
  try {
    const res = await adminAPI.getPublicConfig()
    const raw = String((res.data?.data as Record<string, unknown> | undefined)?.currency || '').trim().toUpperCase()
    siteCurrency.value = /^[A-Z]{3}$/.test(raw) ? raw : 'CNY'
  } catch {
    siteCurrency.value = 'CNY'
  }
}

const handleProtocolChange = (nextProtocol: string) => {
  if (isEditing.value) return
  const prevBaseUrl = form.base_url
  form.protocol = nextProtocol
  const nextBaseUrl = resolveProtocolBaseUrlOnSwitch(prevBaseUrl, nextProtocol)
  if (nextBaseUrl !== prevBaseUrl) {
    form.base_url = nextBaseUrl
    errors.base_url = ''
  }
  if (isStaticProxyProtocol(nextProtocol)) {
    if (!minProfitPer30dTouched && pricingForm.min_profit_per_30d.trim() === '') {
      pricingForm.min_profit_per_30d = DEFAULT_NEW_STATIC_PROXY_MIN_PROFIT_30D
    }
  }
  const nextMeta = getConnectionProtocolMeta(nextProtocol)
  if (nextMeta?.billingCurrency === 'USD') {
    if (siteCurrency.value !== nextMeta.billingCurrency && Number(form.exchange_rate) === 1) {
      form.exchange_rate = ''
    }
  } else {
    errors.exchange_rate = ''
  }
  if (!isProxyCheapProtocol(nextProtocol)) {
    clearProxyCheapErrors()
  }
}

const handleExchangeRateBlur = () => {
  validateField('exchange_rate', form.exchange_rate)
}

const handleExchangeRateInput = () => {
  if (errors.exchange_rate) {
    validateField('exchange_rate', form.exchange_rate)
  }
}

const handleLowBalanceThresholdBlur = () => {
  validateField('low_balance_threshold', form.low_balance_threshold)
}

const handleLowBalanceThresholdInput = () => {
  if (errors.low_balance_threshold) {
    validateField('low_balance_threshold', form.low_balance_threshold)
  }
}

const fetchConnections = async (page = 1) => {
  loading.value = true
  try {
    const res = await adminAPI.getSiteConnections({
      page,
      page_size: pagination.page_size,
    })
    connections.value = res.data.data || []
    const p = res.data.pagination
    if (p) {
      pagination.page = p.page
      pagination.page_size = p.page_size
      pagination.total = p.total
      pagination.total_page = p.total_page
    }
  } catch {
    connections.value = []
  } finally {
    loading.value = false
  }
}

const changePage = (page: number) => {
  if (page < 1 || page > pagination.total_page) return
  fetchConnections(page)
}

const pageSizeOptions = [10, 20, 50, 100]

const changePageSize = (size: number) => {
  if (size === pagination.page_size) return
  pagination.page_size = size
  fetchConnections(1)
}

const resetForm = () => {
  Object.assign(form, {
    name: '',
    base_url: '',
    api_key: '',
    api_secret: '',
    protocol: 'dujiao-next',
    callback_url: '',
    retry_max: 3,
    retry_intervals: '30,60,120',
    exchange_rate: 1,
    price_markup_percent: 0,
    price_rounding_mode: 'none',
    auto_sync_price: 'false',
    allow_new_purchase: true,
    allow_renew: true,
    low_balance_threshold: 0,
  })
  resetCategoryMarkups()
  resetStaticIpPricing(null)
}

const openCreateModal = () => {
  if (!canCreateConnection.value) return
  isEditing.value = false
  editingId.value = null
  clearErrors()
  resetForm()
  showModal.value = true
}

const openEditModal = (conn: AdminSiteConnection) => {
  if (!canEditConnection.value) return
  isEditing.value = true
  editingId.value = conn.id
  clearErrors()
  Object.assign(form, {
    name: conn.name || '',
    base_url: conn.base_url || '',
    api_key: conn.api_key || '',
    api_secret: conn.api_secret || '',
    protocol: conn.protocol || 'dujiao-next',
    callback_url: conn.callback_url || '',
    retry_max: conn.retry_max ?? 3,
    retry_intervals: (() => {
      const ri = conn.retry_intervals
      if (Array.isArray(ri)) return ri.join(',')
      if (typeof ri === 'string') {
        try {
          const parsed = JSON.parse(ri)
          if (Array.isArray(parsed)) return parsed.join(',')
        } catch { /* ignore */ }
        return ri
      }
      return '30,60,120'
    })(),
    exchange_rate: conn.exchange_rate ?? 1,
    price_markup_percent: conn.price_markup_percent ?? 0,
    price_rounding_mode: conn.price_rounding_mode || 'none',
    auto_sync_price: conn.auto_sync_price ? 'true' : 'false',
    allow_new_purchase: conn.allow_new_purchase !== false,
    allow_renew: conn.allow_renew !== false,
    low_balance_threshold:
      conn.low_balance_threshold !== undefined && conn.low_balance_threshold !== null
        ? Number(conn.low_balance_threshold)
        : 0,
  })
  resetCategoryMarkups(conn.category_markups)
  resetStaticIpPricing(conn.extra_config)
  pricingSnapshot = pricingKey(buildPayload())
  showModal.value = true
}

const closeModal = () => {
  showModal.value = false
  clearErrors()
  clearPricingErrors()
  clearProxyCheapErrors()
}

const buildPayload = (
  staticIpPricing?: AdminStaticIPPricingConfig,
  proxyCheapConfig?: ProxyCheapSyncConfig,
) => {
  const intervals = form.retry_intervals
    .split(',')
    .map((s: string) => Number(s.trim()))
    .filter((n: number) => !Number.isNaN(n) && n > 0)
  const extraConfig = mergeConnectionExtraConfig(preservedExtraConfig, {
    staticIpPricing: showStaticIpPricing.value ? staticIpPricing : undefined,
    proxyCheap: isProxyCheap.value ? proxyCheapConfig : undefined,
  })
  const payload: Record<string, unknown> = {
    name: form.name,
    base_url: form.base_url,
    api_key: form.api_key,
    api_secret: form.api_secret,
    protocol: form.protocol,
    callback_url: hidesCallbackUrl.value ? '' : form.callback_url,
    retry_max: Number(form.retry_max) || 3,
    retry_intervals: JSON.stringify(intervals),
    exchange_rate: Number(form.exchange_rate) || 1,
    price_markup_percent: Number(form.price_markup_percent) || 0,
    price_rounding_mode: form.price_rounding_mode,
    auto_sync_price: hidesAutoSyncPrice.value ? false : form.auto_sync_price === 'true',
    allow_new_purchase: Boolean(form.allow_new_purchase),
    allow_renew: Boolean(form.allow_renew),
    low_balance_threshold: parseLowBalanceThreshold(form.low_balance_threshold) ?? 0,
    category_markups: supportsCategoryMarkups(form.protocol) ? buildCategoryMarkups() : {},
  }
  if (showStaticIpPricing.value || isProxyCheap.value || Object.keys(extraConfig).length > 0) {
    payload.extra_config = extraConfig
  }
  return payload
}

// 空输入表示沿用默认加价，不写入；始终提交对象（可为空）以便清空已有配置。
//
// 只有「上游支持分类 + 确实拿到了分类列表」时才按已知分类过滤：
// 上游返回 supported=false 或空列表时，known 集合会是空的，一旦用来过滤就会把
// 已配置的加价全部丢掉，保存时被后端当成「清空」并触发重算。
const buildCategoryMarkups = () => {
  const canFilter = upstreamCategoriesLoaded.value &&
    upstreamCategoriesSupported.value &&
    upstreamCategories.value.length > 0
  const known = canFilter
    ? new Set(upstreamCategories.value.map((c) => String(c.id)))
    : null
  const result: Record<string, number> = {}
  for (const [key, value] of Object.entries(categoryMarkupInputs)) {
    if (known && !known.has(key)) continue
    if (value === '' || value === null || value === undefined) continue
    const n = Number(value)
    if (Number.isFinite(n) && n >= 0) result[key] = n
  }
  return result
}

// 定价相关字段的快照：只有它们变了，保存后才补一次完整重算，
// 否则只改名称/密钥也会把手动调过的售价全部覆盖。
let pricingSnapshot = ''
const pricingKey = (p: ReturnType<typeof buildPayload>) =>
  JSON.stringify([p.exchange_rate, p.price_markup_percent, p.price_rounding_mode, p.category_markups])

const handleSubmit = async () => {
  if (isEditing.value ? !canEditConnection.value : !canCreateConnection.value) return
  const baseValid = validate({ ...form } as Record<string, unknown>)
  const pricingResult = validateAndBuildStaticIpPricing()
  const proxyCheapResult = validateAndBuildProxyCheapConfig()
  if (!proxyCheapResult.valid) {
    proxyCheapSectionOpen.value = true
  }
  if (!baseValid || !pricingResult.valid || !proxyCheapResult.valid) {
    await nextTick()
    const firstInvalid = modalFormRef.value?.querySelector<HTMLElement>('[aria-invalid="true"]')
    firstInvalid?.focus()
    return
  }
  try {
    const payload = buildPayload(pricingResult.pricing, proxyCheapResult.config)
    let savedId = editingId.value
    if (isEditing.value && editingId.value) {
      await adminAPI.updateSiteConnection(editingId.value, payload as Partial<AdminSiteConnection>)
    } else {
      const res = await adminAPI.createSiteConnection(payload as Partial<AdminSiteConnection>)
      savedId = (res.data?.data as { id?: number } | undefined)?.id ?? null
    }
    closeModal()
    fetchConnections(isEditing.value ? pagination.page : 1)

    const pricingChanged = !isEditing.value || pricingKey(payload) !== pricingSnapshot
    const categoryMarkups = (payload.category_markups ?? {}) as Record<string, number>
    if (savedId && canReapplyMarkup.value && pricingChanged && Object.keys(categoryMarkups).length > 0) {
      try {
        const res = await adminAPI.reapplyConnectionMarkup(savedId)
        const count = (res.data?.data as { updated_products?: number } | undefined)?.updated_products ?? 0
        notifySuccess(t('siteConnections.reapplyMarkup.success', { count }))
      } catch (err: any) {
        notifyError(t('siteConnections.reapplyMarkup.autoFailed') + ': ' + (err?.response?.data?.message || err?.message || ''))
      }
    } else {
      notifySuccess()
    }
  } catch (err: any) {
    notifyError(err?.response?.data?.message || err?.message)
  }
}

const formatPingBalance = (result?: AdminSiteConnectionPingResult | null) => {
  if (!result?.balance) return ''
  return [result.balance, result.currency].filter(Boolean).join(' ').trim()
}

const connectionBalances = computed<Record<number, ConnectionBalanceDisplay>>(() => {
  const map: Record<number, ConnectionBalanceDisplay> = {}
  for (const conn of connections.value) {
    map[conn.id] = resolveConnectionBalance(conn, pingResults[conn.id])
  }
  return map
})

const balanceTooltip = (conn: AdminSiteConnection, info: ConnectionBalanceDisplay): string => {
  const parts: string[] = []
  if (info.syncedAt) {
    parts.push(t('siteConnections.balance.syncedAtTooltip', { time: formatTime(info.syncedAt) }))
  }
  const threshold = parseLowBalanceThreshold(conn.low_balance_threshold)
  if (threshold !== null && threshold > 0) {
    const thresholdText = [String(threshold), info.currency || conn.last_balance_currency || ''].filter(Boolean).join(' ')
    parts.push(t('siteConnections.balance.thresholdTooltip', { threshold: thresholdText }))
  }
  return parts.join(' · ')
}

const handlePing = async (conn: AdminSiteConnection) => {
  if (!canPingConnection.value) return
  pingingId.value = conn.id
  try {
    const res = await adminAPI.pingSiteConnection(conn.id)
    const result = (res.data?.data || null) as AdminSiteConnectionPingResult | null
    if (result) {
      pingResults[conn.id] = result
      if (result.balance !== undefined && result.balance !== null && String(result.balance).trim() !== '') {
        conn.last_balance = String(result.balance).trim()
        if (result.currency) {
          conn.last_balance_currency = result.currency
        }
        conn.last_balance_synced_at = new Date().toISOString()
      }
    }
    const balance = formatPingBalance(result)
    const siteName = String(result?.site_name || '').trim()
    if (siteName && balance) {
      notifySuccess(t('siteConnections.ping.successWithSiteAndBalance', { site: siteName, balance }))
    } else if (balance) {
      notifySuccess(t('siteConnections.ping.successWithBalance', { balance }))
    } else if (siteName) {
      notifySuccess(t('siteConnections.ping.successWithSite', { site: siteName }))
    } else {
      notifySuccess(t('siteConnections.ping.success'))
    }
    fetchConnections(pagination.page)
  } catch (err: any) {
    delete pingResults[conn.id]
    notifyError(t('siteConnections.ping.failed') + ': ' + (err?.response?.data?.message || err?.message || ''))
    fetchConnections(pagination.page)
  } finally {
    pingingId.value = null
  }
}

const handleToggleStatus = async (conn: AdminSiteConnection) => {
  if (!canToggleConnectionStatus.value) return
  const nextStatus = conn.status === 'active' ? 'disabled' : 'active'
  try {
    await adminAPI.updateSiteConnectionStatus(conn.id, { status: nextStatus })
    fetchConnections(pagination.page)
    notifySuccess()
  } catch (err: any) {
    notifyError(err?.response?.data?.message || err?.message)
  }
}

const handleDelete = async (conn: AdminSiteConnection) => {
  if (!canDeleteConnection.value) return
  const confirmed = await confirmAction({
    description: t('siteConnections.delete.confirm', { name: conn.name || '#' + conn.id }),
    confirmText: t('admin.common.delete'),
    variant: 'destructive',
  })
  if (!confirmed) return
  try {
    await adminAPI.deleteSiteConnection(conn.id)
    fetchConnections(pagination.page)
    notifySuccess()
  } catch (err: any) {
    notifyError(err?.response?.data?.message || err?.message)
  }
}

const handleReapplyMarkup = async (conn: AdminSiteConnection) => {
  if (!canReapplyMarkup.value) return
  const confirmed = await confirmAction({
    description: t('siteConnections.reapplyMarkup.confirm', { name: conn.name || '#' + conn.id }),
    confirmText: t('siteConnections.actions.reapplyMarkup'),
  })
  if (!confirmed) return
  reapplyingId.value = conn.id
  try {
    const res = await adminAPI.reapplyConnectionMarkup(conn.id)
    const count = (res.data?.data as Record<string, number>)?.updated_products ?? 0
    notifySuccess(t('siteConnections.reapplyMarkup.success', { count }))
  } catch (err: any) {
    notifyError(err?.response?.data?.message || err?.message)
  } finally {
    reapplyingId.value = null
  }
}

const statusBadgeClass = (status?: string) => {
  switch (status) {
    case 'active':
      return 'text-emerald-700 border-emerald-200 bg-emerald-50'
    case 'pending':
      return 'text-yellow-700 border-yellow-200 bg-yellow-50'
    default:
      return 'text-muted-foreground border-border bg-muted/30'
  }
}

const statusLabel = (status?: string) => {
  const key = `siteConnections.status.${status}`
  const translated = t(key)
  return translated !== key ? translated : status
}

const formatTime = (raw?: string) => {
  if (!raw) return '-'
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return '-'
  return d.toLocaleString()
}

onMounted(() => {
  fetchConnections()
  fetchSiteCurrency()
})
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <h1 class="text-2xl font-semibold">{{ t('siteConnections.title') }}</h1>
      <Button v-if="canCreateConnection" class="w-full sm:w-auto" @click="openCreateModal">{{ t('siteConnections.createButton') }}</Button>
    </div>

    <div tabindex="0" role="region" :aria-label="t('siteConnections.title')" class="rounded-xl border border-border bg-card overflow-x-auto">
      <Table class="min-w-[960px]">
        <TableHeader class="border-b border-border bg-muted/40 text-xs uppercase text-muted-foreground">
          <TableRow>
            <TableHead class="px-6 py-3">{{ t('siteConnections.columns.id') }}</TableHead>
            <TableHead class="min-w-[160px] px-6 py-3">{{ t('siteConnections.columns.name') }}</TableHead>
            <TableHead class="min-w-[200px] px-6 py-3">{{ t('siteConnections.columns.baseUrl') }}</TableHead>
            <TableHead class="min-w-[80px] px-6 py-3">{{ t('siteConnections.columns.protocol') }}</TableHead>
            <TableHead class="min-w-[140px] px-6 py-3">{{ t('siteConnections.columns.policies') }}</TableHead>
            <TableHead class="min-w-[80px] px-6 py-3">{{ t('siteConnections.columns.markup') }}</TableHead>
            <TableHead class="min-w-[140px] px-6 py-3">{{ t('siteConnections.columns.status') }}</TableHead>
            <TableHead class="min-w-[80px] px-6 py-3">{{ t('siteConnections.columns.lastPing') }}</TableHead>
            <TableHead class="min-w-[200px] px-6 py-3 text-right">{{ t('siteConnections.columns.actions') }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody class="divide-y divide-border">
          <TableRow v-if="loading">
            <TableCell :colspan="9" class="p-0">
              <TableSkeleton :columns="9" :rows="5" />
            </TableCell>
          </TableRow>
          <TableRow v-else-if="connections.length === 0">
            <TableCell colspan="9" class="px-6 py-8 text-center text-muted-foreground">{{ t('siteConnections.empty') }}</TableCell>
          </TableRow>
          <TableRow v-for="conn in connections" :key="conn.id" class="hover:bg-muted/30">
            <TableCell class="px-6 py-4">
              <IdCell :value="conn.id" />
            </TableCell>
            <TableCell class="min-w-[160px] px-6 py-4 font-medium text-foreground break-words">{{ conn.name }}</TableCell>
            <TableCell class="min-w-[200px] px-6 py-4 text-xs text-muted-foreground font-mono break-all">{{ conn.base_url }}</TableCell>
            <TableCell class="min-w-[80px] px-6 py-4 text-xs text-muted-foreground break-words">{{ conn.protocol }}</TableCell>
            <TableCell class="min-w-[140px] px-6 py-4">
              <div class="flex flex-wrap gap-1.5">
                <span
                  class="inline-flex rounded-full border px-2 py-0.5 text-xs"
                  :class="conn.allow_new_purchase !== false ? 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300' : 'border-amber-200 bg-amber-50 text-amber-700 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-300'"
                >
                  {{ conn.allow_new_purchase !== false ? t('siteConnections.policies.newPurchaseOn') : t('siteConnections.policies.newPurchaseOff') }}
                </span>
                <span
                  class="inline-flex rounded-full border px-2 py-0.5 text-xs"
                  :class="conn.allow_renew !== false ? 'border-sky-200 bg-sky-50 text-sky-700 dark:border-sky-800 dark:bg-sky-950/50 dark:text-sky-300' : 'border-border bg-muted/40 text-muted-foreground'"
                >
                  {{ conn.allow_renew !== false ? t('siteConnections.policies.renewOn') : t('siteConnections.policies.renewOff') }}
                </span>
              </div>
            </TableCell>
            <TableCell class="min-w-[80px] px-6 py-4 text-xs text-muted-foreground">
              <span v-if="conn.price_markup_percent && Number(conn.price_markup_percent) !== 0" class="inline-flex rounded-full border border-blue-200 bg-blue-50 px-2 py-0.5 text-xs text-blue-700">
                +{{ conn.price_markup_percent }}%
              </span>
              <span v-else class="text-muted-foreground">-</span>
            </TableCell>
            <TableCell class="min-w-[160px] px-6 py-4">
              <div class="flex flex-col items-start gap-1.5">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span
                    class="inline-flex whitespace-nowrap rounded-full border px-2.5 py-0.5 text-xs"
                    :class="statusBadgeClass(conn.status)"
                  >
                    {{ statusLabel(conn.status) }}
                  </span>
                  <span
                    v-if="conn.last_ping_at"
                    :data-testid="`connection-ping-badge-${conn.id}`"
                    class="inline-flex whitespace-nowrap rounded-full border px-2 py-0.5 text-[11px] font-medium"
                    :class="conn.last_ping_ok ? 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300' : 'border-rose-200 bg-rose-50 text-rose-700 dark:border-rose-800 dark:bg-rose-950/50 dark:text-rose-300'"
                  >
                    {{ conn.last_ping_ok ? t('siteConnections.ping.ok') : t('siteConnections.ping.fail') }}
                  </span>
                  <span
                    v-else
                    :data-testid="`connection-ping-badge-${conn.id}`"
                    class="inline-flex whitespace-nowrap rounded-full border border-border bg-muted/40 px-2 py-0.5 text-[11px] text-muted-foreground"
                  >
                    {{ t('siteConnections.ping.never') }}
                  </span>
                </div>
                <div
                  v-if="connectionBalances[conn.id]?.formatted"
                  class="flex flex-wrap items-center gap-1.5"
                >
                  <div
                    :data-testid="`connection-ping-balance-${conn.id}`"
                    :title="balanceTooltip(conn, connectionBalances[conn.id]!)"
                    class="inline-flex items-center gap-1 whitespace-nowrap rounded-md border px-2 py-0.5 font-mono text-[11px]"
                    :class="
                      connectionBalances[conn.id]?.isLow
                        ? 'border-rose-200 bg-rose-50 text-rose-700 dark:border-rose-800 dark:bg-rose-950/50 dark:text-rose-300'
                        : 'border-sky-200 bg-sky-50 text-sky-700 dark:border-sky-800 dark:bg-sky-950/50 dark:text-sky-300'
                    "
                  >
                    <span>{{ t('siteConnections.ping.balanceLabel') }}:</span>
                    <span class="font-semibold">{{ connectionBalances[conn.id]?.formatted }}</span>
                  </div>
                  <span
                    v-if="connectionBalances[conn.id]?.isLow"
                    :data-testid="`connection-low-balance-badge-${conn.id}`"
                    class="inline-flex items-center gap-1 whitespace-nowrap rounded-full border border-rose-300 bg-rose-100 px-2 py-0.5 text-[11px] font-medium text-rose-800 dark:border-rose-800 dark:bg-rose-950/70 dark:text-rose-200"
                  >
                    <AlertTriangle class="h-3 w-3 shrink-0" aria-hidden="true" />
                    <span>{{ t('siteConnections.balance.lowBadge') }}</span>
                  </span>
                </div>
                <div
                  v-if="connectionBalances[conn.id]?.syncedAt"
                  class="whitespace-nowrap text-[11px] text-muted-foreground"
                >
                  {{ t('siteConnections.balance.syncedAtTooltip', { time: formatTime(connectionBalances[conn.id]?.syncedAt || undefined) }) }}
                </div>
                <div
                  v-if="pingResults[conn.id]?.site_name"
                  class="whitespace-nowrap text-[11px] text-muted-foreground"
                >
                  {{ pingResults[conn.id]?.site_name }}
                </div>
              </div>
            </TableCell>
            <TableCell class="min-w-[80px] px-6 py-4 text-xs text-muted-foreground">{{ formatTime(conn.last_ping_at) }}</TableCell>
            <TableCell class="min-w-[160px] px-6 py-4 text-right">
              <div class="flex flex-wrap items-center justify-end gap-2">
                <Button v-if="canEditConnection" size="sm" variant="outline" :data-testid="`edit-connection-btn-${conn.id}`" @click="openEditModal(conn)">{{ t('admin.common.edit') }}</Button>
                <Button
                  v-if="canPingConnection"
                  size="sm"
                  variant="outline"
                  :data-testid="`ping-connection-btn-${conn.id}`"
                  :disabled="pingingId === conn.id"
                  @click="handlePing(conn)"
                >
                  {{ pingingId === conn.id ? t('siteConnections.ping.loading') : 'Ping' }}
                </Button>
                <RouterLink
                  v-if="isStaticProxyProtocol(conn.protocol) && canViewStaticIPSupply"
                  to="/static-ip-supply"
                  :data-testid="`supply-link-btn-${conn.id}`"
                  :class="buttonVariants({ variant: 'outline', size: 'sm' })"
                >
                  {{ t('siteConnections.actions.manageStaticIpSupply') }}
                </RouterLink>
                <Button
                  v-if="!isStaticProxyProtocol(conn.protocol) && canReapplyMarkup && ((conn.price_markup_percent && Number(conn.price_markup_percent) !== 0) || (conn.exchange_rate != null && Number(conn.exchange_rate) !== 1))"
                  size="sm"
                  variant="outline"
                  :disabled="reapplyingId === conn.id"
                  @click="handleReapplyMarkup(conn)"
                >
                  {{ reapplyingId === conn.id ? '...' : t('siteConnections.actions.reapplyMarkup') }}
                </Button>
                <Button v-if="canToggleConnectionStatus" size="sm" variant="outline" @click="handleToggleStatus(conn)">
                  {{ conn.status === 'active' ? t('siteConnections.actions.disable') : t('siteConnections.actions.enable') }}
                </Button>
                <Button v-if="canDeleteConnection" size="sm" variant="destructive" @click="handleDelete(conn)">{{ t('admin.common.delete') }}</Button>
              </div>
            </TableCell>
          </TableRow>
        </TableBody>
      </Table>

      <ListPagination
        :page="pagination.page"
        :total-page="pagination.total_page"
        :total="pagination.total"
        :page-size="pagination.page_size"
        :page-size-options="pageSizeOptions"
        @change-page="changePage"
        @change-page-size="changePageSize"
      />
    </div>

    <Dialog v-model:open="showModal" @update:open="(value: boolean) => { if (!value) closeModal() }">
      <DialogScrollContent class="w-[calc(100vw-1rem)] max-w-2xl p-4 sm:p-6" @interact-outside="(e: Event) => e.preventDefault()">
        <DialogHeader>
          <DialogTitle>{{ isEditing ? t('siteConnections.editTitle') : t('siteConnections.createTitle') }}</DialogTitle>
        </DialogHeader>

        <form ref="modalFormRef" class="space-y-6" novalidate @submit.prevent="handleSubmit">
          <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
            <div class="md:col-span-2">
              <label for="conn-name" class="mb-1.5 block text-xs font-medium text-muted-foreground">{{ t('siteConnections.form.name') }}</label>
              <Input id="conn-name" v-model="form.name" required :aria-invalid="Boolean(errors.name)" :placeholder="t('siteConnections.form.namePlaceholder')" @input="errors.name = ''" />
              <p v-if="errors.name" class="text-xs text-destructive mt-1">{{ errors.name }}</p>
            </div>
            <div class="md:col-span-2">
              <label for="conn-base-url" class="mb-1.5 block text-xs font-medium text-muted-foreground">{{ t('siteConnections.form.baseUrl') }}</label>
              <Input id="conn-base-url" v-model="form.base_url" required :aria-invalid="Boolean(errors.base_url)" :placeholder="t('siteConnections.form.baseUrlPlaceholder')" @input="errors.base_url = ''" />
              <p v-if="errors.base_url" class="text-xs text-destructive mt-1">{{ errors.base_url }}</p>
            </div>
            <div>
              <label for="conn-api-key" class="mb-1.5 block text-xs font-medium text-muted-foreground">{{ t('siteConnections.form.apiKey') }}</label>
              <Input id="conn-api-key" v-model="form.api_key" required :aria-invalid="Boolean(errors.api_key)" :placeholder="t('siteConnections.form.apiKeyPlaceholder')" @input="errors.api_key = ''" />
              <p v-if="errors.api_key" class="text-xs text-destructive mt-1">{{ errors.api_key }}</p>
            </div>
            <div>
              <label for="conn-api-secret" class="mb-1.5 block text-xs font-medium text-muted-foreground">
                {{ t('siteConnections.form.apiSecret') }}
                <span v-if="!isEditing" aria-hidden="true" class="text-destructive">*</span>
              </label>
              <Input
                id="conn-api-secret"
                v-model="form.api_secret"
                type="password"
                autocomplete="new-password"
                :required="!isEditing"
                :aria-invalid="Boolean(errors.api_secret)"
                :placeholder="isEditing ? t('siteConnections.form.apiSecretEditPlaceholder') : t('siteConnections.form.apiSecretPlaceholder')"
                @input="errors.api_secret = ''"
              />
              <p v-if="errors.api_secret" class="text-xs text-destructive mt-1">{{ errors.api_secret }}</p>
            </div>
            <div
              v-if="isProxyCheap"
              data-testid="proxy-cheap-api-key-hint"
              class="md:col-span-2 rounded-lg border border-sky-200 bg-sky-50/70 px-3 py-2 text-xs text-sky-900 dark:border-sky-800 dark:bg-sky-950/40 dark:text-sky-200"
            >
              {{ t('siteConnections.form.proxyCheapApiKeyHint') }}
            </div>
            <div>
              <label for="conn-protocol" class="mb-1.5 block text-xs font-medium text-muted-foreground">{{ t('siteConnections.form.protocol') }}</label>
              <Select
                :model-value="form.protocol"
                :disabled="isEditing"
                @update:model-value="handleProtocolChange(String($event))"
              >
                <SelectTrigger id="conn-protocol" :disabled="isEditing" data-testid="conn-protocol-trigger" class="h-9 w-full">
                  <SelectValue :placeholder="t('siteConnections.form.protocolPlaceholder')" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem
                    v-for="item in CONNECTION_PROTOCOLS"
                    :key="item.value"
                    :value="item.value"
                  >
                    {{ t(item.labelKey) }}
                  </SelectItem>
                </SelectContent>
              </Select>
              <p v-if="isEditing" data-testid="conn-protocol-locked-hint" class="mt-1 text-xs text-muted-foreground">
                {{ t('siteConnections.form.protocolLockedHint') }}
              </p>
            </div>
            <div v-if="!hidesCallbackUrl">
              <label for="conn-callback-url" class="mb-1.5 block text-xs font-medium text-muted-foreground">{{ t('siteConnections.form.callbackUrl') }}</label>
              <Input id="conn-callback-url" v-model="form.callback_url" :placeholder="t('siteConnections.form.callbackUrlPlaceholder')" />
            </div>
            <div>
              <label for="conn-retry-max" class="mb-1.5 block text-xs font-medium text-muted-foreground">{{ t('siteConnections.form.retryMax') }}</label>
              <Input id="conn-retry-max" v-model.number="form.retry_max" type="number" min="0" placeholder="3" />
            </div>
            <div>
              <label for="conn-retry-intervals" class="mb-1.5 block text-xs font-medium text-muted-foreground">{{ t('siteConnections.form.retryIntervals') }}</label>
              <Input id="conn-retry-intervals" v-model="form.retry_intervals" placeholder="30,60,120" />
            </div>
          </div>

          <div class="border-t border-border pt-4">
            <h3 class="mb-3 text-sm font-medium text-foreground">{{ t('siteConnections.form.policySection') }}</h3>
            <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
              <div class="flex items-start justify-between gap-3 rounded-lg border border-border p-3">
                <div class="space-y-1">
                  <label for="conn-allow-new-purchase" class="block text-sm font-medium text-foreground">
                    {{ t('siteConnections.form.allowNewPurchase') }}
                  </label>
                  <p class="text-xs text-muted-foreground">{{ t('siteConnections.form.allowNewPurchaseHint') }}</p>
                </div>
                <Switch id="conn-allow-new-purchase" v-model="form.allow_new_purchase" />
              </div>
              <div class="flex items-start justify-between gap-3 rounded-lg border border-border p-3">
                <div class="space-y-1">
                  <label for="conn-allow-renew" class="block text-sm font-medium text-foreground">
                    {{ t('siteConnections.form.allowRenew') }}
                  </label>
                  <p class="text-xs text-muted-foreground">{{ t('siteConnections.form.allowRenewHint') }}</p>
                </div>
                <Switch id="conn-allow-renew" v-model="form.allow_renew" />
              </div>
            </div>
          </div>

          <div class="border-t border-border pt-4">
            <h3 class="mb-3 text-sm font-medium text-foreground">{{ t('siteConnections.form.markupSection') }}</h3>
            <div
              v-if="showUsdExchangeRateCallout"
              role="note"
              data-testid="ipdeep-exchange-rate-callout"
              class="mb-4 flex items-start gap-2.5 rounded-lg border border-amber-300 bg-amber-50 px-3 py-2.5 text-xs text-amber-900 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-200"
            >
              <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden="true" />
              <p class="leading-relaxed">
                {{ t('siteConnections.form.ipdeepExchangeRateCallout', { currency: siteCurrency }) }}
              </p>
            </div>
            <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
              <div>
                <label for="conn-exchange-rate" class="mb-1.5 block text-xs font-medium text-muted-foreground">
                  {{ t('siteConnections.form.exchangeRate') }}
                  <span v-if="isUsdBilled" aria-hidden="true" class="text-destructive">*</span>
                </label>
                <Input
                  id="conn-exchange-rate"
                  v-model="form.exchange_rate"
                  type="number"
                  step="0.000001"
                  min="0"
                  data-testid="conn-exchange-rate-input"
                  :aria-invalid="Boolean(errors.exchange_rate)"
                  :aria-describedby="errors.exchange_rate ? 'conn-exchange-rate-error conn-exchange-rate-hint' : 'conn-exchange-rate-hint'"
                  :placeholder="showUsdExchangeRateCallout ? t('siteConnections.form.exchangeRatePlaceholderIpdeep') : '1'"
                  @blur="handleExchangeRateBlur"
                  @input="handleExchangeRateInput"
                />
                <p id="conn-exchange-rate-hint" class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.form.exchangeRateHint') }}</p>
                <p
                  v-if="errors.exchange_rate"
                  id="conn-exchange-rate-error"
                  role="alert"
                  class="mt-1 flex items-start gap-1.5 text-xs text-destructive"
                >
                  <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                  <span>{{ errors.exchange_rate }}</span>
                </p>
              </div>
              <div>
                <label for="conn-price-markup" class="mb-1.5 block text-xs font-medium text-muted-foreground">{{ t('siteConnections.form.priceMarkupPercent') }}</label>
                <div class="relative">
                  <Input
                    id="conn-price-markup"
                    v-model="form.price_markup_percent"
                    type="number"
                    step="0.01"
                    min="0"
                    class="pr-8"
                    placeholder="0"
                    :aria-describedby="showZeroMarkupWarning ? 'conn-price-markup-warning conn-price-markup-hint' : 'conn-price-markup-hint'"
                  />
                  <span class="absolute right-3 top-1/2 -translate-y-1/2 text-xs text-muted-foreground">%</span>
                </div>
                <p id="conn-price-markup-hint" class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.form.priceMarkupPercentHint') }}</p>
                <p
                  v-if="showZeroMarkupWarning"
                  id="conn-price-markup-warning"
                  data-testid="ipdeep-zero-markup-warning"
                  class="mt-1 flex items-start gap-1.5 text-xs text-amber-700 dark:text-amber-300"
                >
                  <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                  <span>{{ t('siteConnections.form.zeroMarkupWarning') }}</span>
                </p>
              </div>
              <div>
                <label for="conn-price-rounding" class="mb-1.5 block text-xs font-medium text-muted-foreground">{{ t('siteConnections.form.priceRoundingMode') }}</label>
                <Select v-model="form.price_rounding_mode">
                  <SelectTrigger id="conn-price-rounding" class="h-9 w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="none">{{ t('siteConnections.form.roundingNone') }}</SelectItem>
                    <SelectItem value="ceil_int">{{ t('siteConnections.form.roundingCeilInt') }}</SelectItem>
                    <SelectItem value="ceil_tenth">{{ t('siteConnections.form.roundingCeilTenth') }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div v-if="!hidesAutoSyncPrice">
                <label for="conn-auto-sync-price" class="mb-1.5 block text-xs font-medium text-muted-foreground">{{ t('siteConnections.form.autoSyncPrice') }}</label>
                <Select v-model="form.auto_sync_price">
                  <SelectTrigger id="conn-auto-sync-price" class="h-9 w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="false">{{ t('admin.common.no') }}</SelectItem>
                    <SelectItem value="true">{{ t('admin.common.yes') }}</SelectItem>
                  </SelectContent>
                </Select>
                <p class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.form.autoSyncPriceHint') }}</p>
              </div>
              <div :class="hidesAutoSyncPrice ? '' : 'md:col-span-2'">
                <label for="conn-low-balance-threshold" class="mb-1.5 block text-xs font-medium text-muted-foreground">
                  {{ t('siteConnections.form.lowBalanceThreshold') }}
                </label>
                <div class="relative">
                  <Input
                    id="conn-low-balance-threshold"
                    v-model="form.low_balance_threshold"
                    type="number"
                    step="0.01"
                    min="0"
                    class="pr-14"
                    data-testid="conn-low-balance-threshold-input"
                    :aria-invalid="Boolean(errors.low_balance_threshold)"
                    :aria-describedby="errors.low_balance_threshold ? 'conn-low-balance-threshold-error conn-low-balance-threshold-hint' : 'conn-low-balance-threshold-hint'"
                    :placeholder="t('siteConnections.form.lowBalanceThresholdPlaceholder')"
                    @blur="handleLowBalanceThresholdBlur"
                    @input="handleLowBalanceThresholdInput"
                  />
                  <span class="absolute right-3 top-1/2 -translate-y-1/2 text-xs text-muted-foreground">{{ lowBalanceCurrencyLabel }}</span>
                </div>
                <p id="conn-low-balance-threshold-hint" class="mt-1 text-xs text-muted-foreground">
                  {{ t('siteConnections.form.lowBalanceThresholdHint', { currency: lowBalanceCurrencyLabel }) }}
                </p>
                <p
                  v-if="errors.low_balance_threshold"
                  id="conn-low-balance-threshold-error"
                  role="alert"
                  class="mt-1 flex items-start gap-1.5 text-xs text-destructive"
                >
                  <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                  <span>{{ errors.low_balance_threshold }}</span>
                </p>
              </div>
            </div>

            <div
              v-if="isProxyCheap"
              class="mt-5 rounded-lg border border-border bg-muted/20"
              data-testid="proxy-cheap-sync-section"
            >
              <button
                type="button"
                class="flex w-full items-center justify-between gap-3 px-4 py-3 text-left"
                :aria-expanded="proxyCheapSectionOpen"
                data-testid="proxy-cheap-sync-toggle"
                @click="proxyCheapSectionOpen = !proxyCheapSectionOpen"
              >
                <div class="min-w-0">
                  <div class="text-sm font-medium text-foreground">
                    {{ t('siteConnections.proxyCheap.sectionTitle') }}
                  </div>
                  <div class="mt-0.5 text-xs text-muted-foreground">
                    {{ proxyCheapSummaryText }}
                  </div>
                </div>
                <ChevronDown
                  class="h-4 w-4 shrink-0 text-muted-foreground transition-transform"
                  :class="proxyCheapSectionOpen ? 'rotate-180' : ''"
                  aria-hidden="true"
                />
              </button>

              <div v-if="proxyCheapSectionOpen" class="space-y-4 border-t border-border px-4 py-4">
                <p class="text-xs text-muted-foreground">{{ t('siteConnections.proxyCheap.sectionHint') }}</p>

                <fieldset>
                  <legend class="block text-xs font-medium text-muted-foreground">
                    {{ t('siteConnections.proxyCheap.servicesLabel') }}
                    <span aria-hidden="true" class="text-destructive">*</span>
                  </legend>
                  <p class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.proxyCheap.servicesHint') }}</p>
                  <div class="mt-2 grid grid-cols-1 gap-2 sm:grid-cols-2">
                    <label
                      v-for="opt in PROXY_CHEAP_SERVICE_OPTIONS"
                      :key="formatProxyCheapServiceKey(opt.service_id, opt.plan_id)"
                      class="flex cursor-pointer items-center gap-2 rounded-md border border-border bg-background px-3 py-2 text-xs hover:bg-muted/40"
                    >
                      <input
                        type="checkbox"
                        class="h-4 w-4 rounded border-input accent-primary"
                        :checked="proxyCheapForm.serviceKeys.includes(formatProxyCheapServiceKey(opt.service_id, opt.plan_id))"
                        :aria-invalid="Boolean(proxyCheapErrors.services)"
                        :data-testid="`proxy-cheap-service-${opt.service_id}-${opt.plan_id}`"
                        @change="toggleProxyCheapService(formatProxyCheapServiceKey(opt.service_id, opt.plan_id))"
                      />
                      <span class="text-foreground">{{ t(opt.labelKey) }}</span>
                    </label>
                  </div>
                  <p v-if="proxyCheapErrors.services" role="alert" class="mt-1 text-xs text-destructive" data-testid="proxy-cheap-services-error">
                    {{ proxyCheapErrors.services }}
                  </p>
                </fieldset>

                <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
                  <div>
                    <label for="pc-countries" class="mb-1.5 block text-xs font-medium text-muted-foreground">
                      {{ t('siteConnections.proxyCheap.countriesLabel') }}
                    </label>
                    <Input
                      id="pc-countries"
                      v-model="proxyCheapForm.countriesText"
                      data-testid="proxy-cheap-countries-input"
                      :aria-invalid="Boolean(proxyCheapErrors.countries)"
                      :placeholder="t('siteConnections.proxyCheap.countriesPlaceholder')"
                      @input="proxyCheapErrors.countries = ''"
                    />
                    <p class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.proxyCheap.countriesHint') }}</p>
                    <p v-if="proxyCheapErrors.countries" role="alert" class="mt-1 text-xs text-destructive" data-testid="proxy-cheap-countries-error">
                      {{ proxyCheapErrors.countries }}
                    </p>
                  </div>

                  <div>
                    <label for="pc-granularity" class="mb-1.5 block text-xs font-medium text-muted-foreground">
                      {{ t('siteConnections.proxyCheap.granularityLabel') }}
                    </label>
                    <Select v-model="proxyCheapForm.location_granularity" @update:model-value="proxyCheapErrors.city_countries = ''">
                      <SelectTrigger id="pc-granularity" data-testid="proxy-cheap-granularity-trigger" class="h-9 w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="country">{{ t('siteConnections.proxyCheap.granularityCountry') }}</SelectItem>
                        <SelectItem value="city">{{ t('siteConnections.proxyCheap.granularityCity') }}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>

                  <div v-if="proxyCheapForm.location_granularity === 'city'" class="md:col-span-2">
                    <label for="pc-city-countries" class="mb-1.5 block text-xs font-medium text-muted-foreground">
                      {{ t('siteConnections.proxyCheap.cityCountriesLabel') }}
                      <span aria-hidden="true" class="text-destructive">*</span>
                    </label>
                    <Input
                      id="pc-city-countries"
                      v-model="proxyCheapForm.cityCountriesText"
                      data-testid="proxy-cheap-city-countries-input"
                      :aria-invalid="Boolean(proxyCheapErrors.city_countries)"
                      :placeholder="t('siteConnections.proxyCheap.cityCountriesPlaceholder')"
                      @input="proxyCheapErrors.city_countries = ''"
                    />
                    <p class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.proxyCheap.cityCountriesHint') }}</p>
                    <p v-if="proxyCheapErrors.city_countries" role="alert" class="mt-1 text-xs text-destructive" data-testid="proxy-cheap-city-countries-error">
                      {{ proxyCheapErrors.city_countries }}
                    </p>
                  </div>
                </div>

                <div>
                  <label class="mb-1.5 block text-xs font-medium text-muted-foreground">
                    {{ t('siteConnections.proxyCheap.periodsLabel') }}
                    <span aria-hidden="true" class="text-destructive">*</span>
                  </label>
                  <div class="flex flex-wrap gap-2">
                    <Button
                      v-for="months in PROXY_CHEAP_PERIOD_OPTIONS"
                      :key="months"
                      type="button"
                      size="sm"
                      :variant="proxyCheapForm.periods_months.includes(months) ? 'default' : 'outline'"
                      class="h-8 text-xs"
                      :aria-pressed="proxyCheapForm.periods_months.includes(months)"
                      :aria-invalid="Boolean(proxyCheapErrors.periods_months)"
                      :data-testid="`proxy-cheap-period-${months}`"
                      @click="toggleProxyCheapPeriod(months)"
                    >
                      {{ t('siteConnections.proxyCheap.monthOption', { months }) }}
                    </Button>
                  </div>
                  <p class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.proxyCheap.periodsHint') }}</p>
                  <p v-if="proxyCheapErrors.periods_months" role="alert" class="mt-1 text-xs text-destructive" data-testid="proxy-cheap-periods-error">
                    {{ proxyCheapErrors.periods_months }}
                  </p>
                </div>

                <div>
                  <label for="pc-coupon" class="mb-1.5 block text-xs font-medium text-muted-foreground">
                    {{ t('siteConnections.proxyCheap.couponCodeLabel') }}
                  </label>
                  <Input
                    id="pc-coupon"
                    v-model="proxyCheapForm.coupon_code"
                    data-testid="proxy-cheap-coupon-input"
                    :aria-invalid="Boolean(proxyCheapErrors.coupon_code)"
                    :placeholder="t('siteConnections.proxyCheap.couponCodePlaceholder')"
                    @input="proxyCheapErrors.coupon_code = ''"
                  />
                  <p class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.proxyCheap.couponCodeHint') }}</p>
                  <p v-if="proxyCheapErrors.coupon_code" role="alert" class="mt-1 text-xs text-destructive" data-testid="proxy-cheap-coupon-error">
                    {{ proxyCheapErrors.coupon_code }}
                  </p>
                </div>
              </div>
            </div>

            <div v-if="showStaticIpPricing" class="mt-5 border-t border-border pt-4" data-testid="static-ip-pricing-section">
              <h4 class="text-sm font-medium text-foreground">{{ t('siteConnections.form.staticIpPricingSection') }}</h4>
              <p class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.form.staticIpPricingHint') }}</p>
              <div class="mt-3 grid grid-cols-1 gap-4 md:grid-cols-2">
                <div>
                  <label for="pricing-min-margin" class="mb-1.5 block text-xs font-medium text-muted-foreground">
                    {{ t('siteConnections.form.minMarginPercent') }}
                  </label>
                  <Input
                    id="pricing-min-margin"
                    v-model="pricingForm.min_margin_percent"
                    type="text"
                    inputmode="decimal"
                    data-testid="pricing-min-margin-input"
                    :aria-invalid="Boolean(pricingErrors.min_margin_percent)"
                    :aria-describedby="pricingErrors.min_margin_percent ? 'pricing-min-margin-error pricing-min-margin-hint' : 'pricing-min-margin-hint'"
                    placeholder="20"
                    @input="pricingErrors.min_margin_percent = ''"
                  />
                  <p id="pricing-min-margin-hint" class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.form.minMarginPercentHint') }}</p>
                  <p
                    v-if="pricingErrors.min_margin_percent"
                    id="pricing-min-margin-error"
                    role="alert"
                    class="mt-1 flex items-start gap-1.5 text-xs text-destructive"
                  >
                    <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                    <span>{{ pricingErrors.min_margin_percent }}</span>
                  </p>
                </div>
                <div>
                  <label for="pricing-min-profit-30d" class="mb-1.5 block text-xs font-medium text-muted-foreground">
                    {{ t('siteConnections.form.minProfitPer30d', { currency: siteCurrency }) }}
                  </label>
                  <div class="relative">
                    <Input
                      id="pricing-min-profit-30d"
                      v-model="pricingForm.min_profit_per_30d"
                      type="text"
                      inputmode="decimal"
                      class="pr-14"
                      data-testid="pricing-min-profit-30d-input"
                      :aria-invalid="Boolean(pricingErrors.min_profit_per_30d)"
                      :aria-describedby="pricingErrors.min_profit_per_30d ? 'pricing-min-profit-30d-error pricing-min-profit-30d-hint' : 'pricing-min-profit-30d-hint'"
                      placeholder="20"
                      @blur="handleMinProfitPer30dBlur"
                      @input="handleMinProfitPer30dInput"
                    />
                    <span class="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-xs text-muted-foreground">{{ siteCurrency }}</span>
                  </div>
                  <p id="pricing-min-profit-30d-hint" class="mt-1 text-xs text-muted-foreground">
                    {{ t('siteConnections.form.minProfitPer30dHint', { currency: siteCurrency }) }}
                  </p>
                  <p
                    v-if="pricingErrors.min_profit_per_30d"
                    id="pricing-min-profit-30d-error"
                    role="alert"
                    class="mt-1 flex items-start gap-1.5 text-xs text-destructive"
                  >
                    <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                    <span>{{ pricingErrors.min_profit_per_30d }}</span>
                  </p>
                </div>
                <div>
                  <label for="pricing-base-bw" class="mb-1.5 block text-xs font-medium text-muted-foreground">
                    {{ t('siteConnections.form.baseBandwidthMbps') }}
                  </label>
                  <Input
                    id="pricing-base-bw"
                    v-model="pricingForm.base_bandwidth_mbps"
                    type="text"
                    inputmode="numeric"
                    data-testid="pricing-base-bw-input"
                    :aria-invalid="Boolean(pricingErrors.base_bandwidth_mbps)"
                    placeholder="10"
                    @input="pricingErrors.base_bandwidth_mbps = ''"
                  />
                  <p class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.form.baseBandwidthMbpsHint') }}</p>
                  <p v-if="pricingErrors.base_bandwidth_mbps" class="mt-1 text-xs text-destructive">{{ pricingErrors.base_bandwidth_mbps }}</p>
                </div>
                <div>
                  <label for="pricing-step-bw" class="mb-1.5 block text-xs font-medium text-muted-foreground">
                    {{ t('siteConnections.form.bandwidthStepMbps') }}
                  </label>
                  <Input
                    id="pricing-step-bw"
                    v-model="pricingForm.bandwidth_step_mbps"
                    type="text"
                    inputmode="numeric"
                    data-testid="pricing-step-bw-input"
                    :aria-invalid="Boolean(pricingErrors.bandwidth_step_mbps)"
                    placeholder="5"
                    @input="pricingErrors.bandwidth_step_mbps = ''"
                  />
                  <p class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.form.bandwidthStepMbpsHint') }}</p>
                  <p v-if="pricingErrors.bandwidth_step_mbps" class="mt-1 text-xs text-destructive">{{ pricingErrors.bandwidth_step_mbps }}</p>
                </div>
                <div class="md:col-span-2">
                  <label for="pricing-step-price" class="mb-1.5 block text-xs font-medium text-muted-foreground">
                    {{ t('siteConnections.form.bandwidthStepUpstreamPrice') }}
                  </label>
                  <Input
                    id="pricing-step-price"
                    v-model="pricingForm.bandwidth_step_upstream_price"
                    type="text"
                    inputmode="decimal"
                    data-testid="pricing-step-price-input"
                    :aria-invalid="Boolean(pricingErrors.bandwidth_step_upstream_price)"
                    placeholder="2.5"
                    @input="pricingErrors.bandwidth_step_upstream_price = ''"
                  />
                  <p class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.form.bandwidthStepUpstreamPriceHint') }}</p>
                  <p v-if="pricingErrors.bandwidth_step_upstream_price" class="mt-1 text-xs text-destructive">{{ pricingErrors.bandwidth_step_upstream_price }}</p>
                </div>
              </div>

              <fieldset class="mt-4" data-testid="pricing-duration-discounts-section">
                <legend class="block text-xs font-medium text-muted-foreground">
                  {{ t('siteConnections.form.durationDiscounts') }}
                </legend>
                <p id="pricing-duration-discounts-hint" class="mt-1 text-xs text-muted-foreground">
                  {{ t('siteConnections.form.durationDiscountsHint') }}
                </p>
                <div class="mt-2 flex flex-wrap items-center justify-between gap-2">
                  <div class="flex flex-wrap gap-1.5">
                    <Button
                      v-for="preset in DURATION_DISCOUNT_PRESETS"
                      :key="preset.days"
                      type="button"
                      size="sm"
                      variant="secondary"
                      class="h-7 text-xs"
                      :data-testid="`preset-duration-discount-${preset.days}`"
                      :disabled="hasDurationDiscountDay(preset.days)"
                      @click="addDurationDiscountPreset(preset.days, preset.discount)"
                    >
                      {{ t(preset.labelKey) }}
                    </Button>
                  </div>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    class="h-7 text-xs"
                    data-testid="add-duration-discount-btn"
                    @click="addDurationDiscountRow"
                  >
                    {{ t('siteConnections.form.addDurationDiscount') }}
                  </Button>
                </div>
                <div v-if="pricingForm.duration_discounts.length > 0" class="mt-2 space-y-2">
                  <div
                    v-for="(row, idx) in pricingForm.duration_discounts"
                    :key="idx"
                    class="flex items-center gap-2"
                  >
                    <label :for="`pricing-discount-days-${idx}`" class="sr-only">
                      {{ t('siteConnections.form.durationDiscountDaysLabel') }}
                    </label>
                    <Input
                      :id="`pricing-discount-days-${idx}`"
                      v-model="row.days"
                      type="text"
                      inputmode="numeric"
                      class="w-32"
                      :data-testid="`pricing-discount-days-${idx}`"
                      :aria-invalid="Boolean(pricingErrors.duration_discounts)"
                      :aria-describedby="pricingErrors.duration_discounts ? 'pricing-duration-discounts-error pricing-duration-discounts-hint' : 'pricing-duration-discounts-hint'"
                      :placeholder="t('siteConnections.form.durationDiscountDaysPlaceholder')"
                      @blur="handleDurationDiscountDaysBlur(idx)"
                      @input="handleDurationDiscountInput"
                    />
                    <label :for="`pricing-discount-rate-${idx}`" class="sr-only">
                      {{ t('siteConnections.form.durationDiscountRateLabel') }}
                    </label>
                    <div class="relative flex-1">
                      <Input
                        :id="`pricing-discount-rate-${idx}`"
                        v-model="row.discount"
                        type="text"
                        inputmode="decimal"
                        class="pr-8"
                        :data-testid="`pricing-discount-rate-${idx}`"
                        :aria-invalid="Boolean(pricingErrors.duration_discounts)"
                        :aria-describedby="pricingErrors.duration_discounts ? 'pricing-duration-discounts-error pricing-duration-discounts-hint' : 'pricing-duration-discounts-hint'"
                        :placeholder="t('siteConnections.form.durationDiscountRatePlaceholder')"
                        @blur="handleDurationDiscountRateBlur(idx)"
                        @input="handleDurationDiscountInput"
                      />
                      <span class="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-xs text-muted-foreground">%</span>
                    </div>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      class="h-9 shrink-0 text-xs"
                      :data-testid="`remove-duration-discount-btn-${idx}`"
                      @click="removeDurationDiscountRow(idx)"
                    >
                      {{ t('siteConnections.form.removeDurationDiscount') }}
                    </Button>
                  </div>
                </div>
                <p
                  v-if="pricingErrors.duration_discounts"
                  id="pricing-duration-discounts-error"
                  role="alert"
                  class="mt-1 flex items-start gap-1.5 text-xs text-destructive"
                >
                  <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                  <span>{{ pricingErrors.duration_discounts }}</span>
                </p>
              </fieldset>

              <div class="mt-4">
                <div class="flex items-center justify-between gap-2">
                  <label class="block text-xs font-medium text-muted-foreground">
                    {{ t('siteConnections.form.durationMultipliers') }}
                  </label>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    class="h-7 text-xs"
                    data-testid="add-duration-multiplier-btn"
                    @click="addDurationMultiplierRow"
                  >
                    {{ t('siteConnections.form.addDurationMultiplier') }}
                  </Button>
                </div>
                <p class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.form.durationMultipliersHint') }}</p>
                <div v-if="pricingForm.duration_multipliers.length > 0" class="mt-2 space-y-2">
                  <div
                    v-for="(row, idx) in pricingForm.duration_multipliers"
                    :key="idx"
                    class="flex items-center gap-2"
                  >
                    <Input
                      v-model="row.days"
                      type="text"
                      inputmode="numeric"
                      class="w-32"
                      :data-testid="`pricing-multiplier-days-${idx}`"
                      :placeholder="t('siteConnections.form.durationDaysPlaceholder')"
                      @input="pricingErrors.duration_multipliers = ''"
                    />
                    <Input
                      v-model="row.multiplier"
                      type="text"
                      inputmode="decimal"
                      class="flex-1"
                      :data-testid="`pricing-multiplier-value-${idx}`"
                      :placeholder="t('siteConnections.form.durationMultiplierPlaceholder')"
                      @input="pricingErrors.duration_multipliers = ''"
                    />
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      class="h-9 shrink-0 text-xs"
                      :data-testid="`remove-duration-multiplier-btn-${idx}`"
                      @click="removeDurationMultiplierRow(idx)"
                    >
                      {{ t('siteConnections.form.removeDurationMultiplier') }}
                    </Button>
                  </div>
                </div>
                <p v-if="pricingErrors.duration_multipliers" class="mt-1 text-xs text-destructive">
                  {{ pricingErrors.duration_multipliers }}
                </p>
              </div>
            </div>

            <div v-if="showCategoryMarkups" class="mt-4">
              <div class="flex items-center justify-between gap-2">
                <label class="block text-xs font-medium text-muted-foreground">{{ t('siteConnections.form.categoryMarkups') }}</label>
                <Button
                  v-if="isEditing && canLoadUpstreamCategories"
                  type="button"
                  variant="outline"
                  size="sm"
                  class="h-7 text-xs"
                  :disabled="loadingUpstreamCategories"
                  @click="loadUpstreamCategories"
                >{{ upstreamCategoriesLoaded ? t('siteConnections.form.categoryMarkupsReload') : t('siteConnections.form.categoryMarkupsLoad') }}</Button>
              </div>
              <p class="mt-1 text-xs text-muted-foreground">{{ t('siteConnections.form.categoryMarkupsHint') }}</p>
              <p v-if="!isEditing" class="mt-2 text-xs text-amber-600">{{ t('siteConnections.form.categoryMarkupsSaveFirst') }}</p>
              <p v-else-if="upstreamCategoriesLoaded && !upstreamCategoriesSupported" class="mt-2 text-xs text-amber-600">{{ t('siteConnections.form.categoryMarkupsUnsupported') }}</p>
              <p v-else-if="upstreamCategoriesLoaded && categoryRows.length === 0" class="mt-2 text-xs text-muted-foreground">{{ t('siteConnections.form.categoryMarkupsEmpty') }}</p>
              <div v-else-if="categoryRows.length > 0" class="mt-2 max-h-64 divide-y divide-border overflow-y-auto rounded-lg border border-border">
                <div v-for="row in categoryRows" :key="row.category.id" class="flex items-center gap-3 px-3 py-2">
                  <span class="min-w-0 flex-1 truncate text-sm text-foreground" :style="{ paddingLeft: `${row.depth * 16}px` }">{{ getLocalizedText(row.category.name) }}</span>
                  <div class="relative w-32 shrink-0">
                    <Input
                      v-model.number="categoryMarkupInputs[String(row.category.id)]"
                      type="number"
                      step="0.01"
                      min="0"
                      :placeholder="t('siteConnections.form.categoryMarkupsDefaultPlaceholder')"
                    />
                    <span class="absolute right-3 top-1/2 -translate-y-1/2 text-xs text-muted-foreground">%</span>
                  </div>
                </div>
              </div>
            </div>
          </div>

          <div class="flex flex-col-reverse gap-3 border-t border-border pt-6 sm:flex-row sm:justify-end">
            <Button type="button" variant="outline" class="w-full sm:w-auto" @click="closeModal">{{ t('admin.common.cancel') }}</Button>
            <Button type="submit" class="w-full sm:w-auto">{{ isEditing ? t('admin.common.save') : t('admin.common.create') }}</Button>
          </div>
        </form>
      </DialogScrollContent>
    </Dialog>
  </div>
</template>
