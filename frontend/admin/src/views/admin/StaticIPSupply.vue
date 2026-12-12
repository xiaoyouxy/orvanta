<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, Calculator, CalendarClock, ChevronDown, ChevronLeft, ChevronRight, Globe, Layers, Plus, RefreshCw, RotateCcw, Route, UploadCloud, X } from 'lucide-vue-next'
import type { AdminSiteConnection } from '@/api/types'
import {
  staticIpSupplyAPI,
  type CreateStaticIPSupplyRenewPlanPayload,
  type StaticIPCatalogCountryOption,
  type StaticIPHotCountriesResponse,
  type StaticIPProductLine,
  type StaticIPRepriceApplyResult,
  type StaticIPRepriceBackupMarginItem,
  type StaticIPRepricePreviewResult,
  type StaticIPRepricePrimaryItem,
  type StaticIPRouteAdminView,
  type StaticIPSupplyRenewPlanView,
  type SyncStaticIPOffersResult,
  type UpdateStaticIPRoutePayload,
  type UpdateStaticIPSupplyRenewPlanPayload,
} from '@/api/staticIpSupply'
import IdCell from '@/components/IdCell.vue'
import ListPagination from '@/components/ListPagination.vue'
import TableSkeleton from '@/components/TableSkeleton.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Dialog, DialogFooter, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { useAdminAuthStore } from '@/stores/auth'
import { formatDate, getLocalizedText } from '@/utils/format'
import { notifyError, notifySuccess } from '@/utils/notify'
import {
  PRODUCT_LINE_PROTOCOLS,
  applyCapabilityDraftToContract,
  buildStaticIPRenewSpecKey,
  createEmptyCapabilityDraft,
  formatStaticIPDiscountRate,
  formatStaticIPSpecSummary,
  getConnectionProtocolLabelKey,
  getPriceRoundingModeLabelKey,
  isActiveStaticIPDiscountRate,
  isProxyCheapProtocol,
  isStaticProxyProtocol,
  isValidStaticIPCountryCode,
  parseCapabilityContractToDraft,
  parseProxyCheapSyncConfig,
  parseStaticIPAffiliateRate,
  parseStaticIPSpecKey,
  resolveStaticIPAffiliateMode,
  resolveStaticIPAffiliateRatePayload,
  resolveStaticIPCityDisplayName,
  resolveStaticIPCountryCodeInput,
  resolveStaticIPCountryDisplayName,
  type ProductLineBadgeStyle,
  type ProductLineCapabilityDraft,
  type ProductLineProtocolOption,
  type ProductLineServiceTier,
  type StaticIPAffiliateMode,
} from '@/utils/staticIp'

const ALL_VALUE = '__all__'
const NONE_VALUE = '__none__'
const PRESET_COUNTRIES = ['US', 'JP', 'SG', 'GB', 'DE', 'HK', 'TW', 'KR', 'CA', 'AU']
const pageSizeOptions = [10, 20, 50, 100]

const { t, locale } = useI18n()
const authStore = useAdminAuthStore()

const canViewLines = computed(() => authStore.hasPermission('GET:/admin/static-ips/lines'))
const canCreateLines = computed(() => authStore.hasPermission('POST:/admin/static-ips/lines'))
const canEditLines = computed(() => authStore.hasPermission('PUT:/admin/static-ips/lines/:id'))
const canViewHotCountries = computed(() => authStore.hasPermission('GET:/admin/static-ips/hot-countries'))
const canManageHotCountries = computed(() => authStore.hasPermission('PUT:/admin/static-ips/hot-countries'))
const canViewConnections = computed(() => authStore.hasPermission('GET:/admin/site-connections'))
const canViewRoutes = computed(() => authStore.hasPermission('GET:/admin/static-ips/routes'))
const canEditRoutes = computed(() => authStore.hasPermission('PUT:/admin/static-ips/routes/:id'))
const canResetCircuit = computed(() => authStore.hasPermission('POST:/admin/static-ips/routes/:id/reset-circuit'))
const canSyncOffers = computed(() => authStore.hasPermission('POST:/admin/static-ips/offers/sync'))
const canPreviewReprice = computed(() => authStore.hasPermission('POST:/admin/static-ips/reprice/preview'))
const canApplyReprice = computed(() => authStore.hasPermission('POST:/admin/static-ips/reprice/apply'))
const canViewRenewPlans = computed(() => authStore.hasPermission('GET:/admin/static-ips/supply/renew-plans'))
const canCreateRenewPlans = computed(() => authStore.hasPermission('POST:/admin/static-ips/supply/renew-plans'))
const canEditRenewPlans = computed(() => authStore.hasPermission('PUT:/admin/static-ips/supply/renew-plans/:id'))

const activeTab = ref(canViewRoutes.value ? 'routes' : canViewRenewPlans.value ? 'renew-plans' : 'lines')
const loadingLines = ref(false)
const loadingRoutes = ref(false)
const loadingRenewPlans = ref(false)
const savingHotCountries = ref(false)
const resettingRouteId = ref<number | null>(null)
const updatingRenewPlanId = ref<number | null>(null)

const lines = ref<StaticIPProductLine[]>([])
const connections = ref<AdminSiteConnection[]>([])
const routes = ref<StaticIPRouteAdminView[]>([])
const renewPlans = ref<StaticIPSupplyRenewPlanView[]>([])
const renewPlanPriceDrafts = reactive<Record<number, string>>({})
const catalogCountries = ref<StaticIPCatalogCountryOption[]>([])
const hotCountriesList = ref<string[]>([])
const hotCountrySearch = ref('')

const routePagination = reactive({
  page: 1,
  page_size: 20,
  total: 0,
  total_page: 1,
})

const routeFilters = reactive({
  product_line_id: ALL_VALUE,
  connection_id: ALL_VALUE,
  country_code: ALL_VALUE,
  route_status: ALL_VALUE,
})

const renewPlanPagination = reactive({
  page: 1,
  page_size: 20,
  total: 0,
  total_page: 1,
})

const renewPlanFilters = reactive({
  connection_id: ALL_VALUE,
  product_line_id: ALL_VALUE,
  country_code: ALL_VALUE,
  spec_key: '',
})

const renewPlanDialogOpen = ref(false)
const creatingRenewPlan = ref(false)
const renewPlanSpecManualMode = ref(false)
const renewPlanSpecBuilder = reactive({
  country_code: '',
  city_code: 'RANDOM',
  bandwidth_mbps: 0,
})
const renewPlanCreateForm = reactive({
  connection_id: '',
  product_line_id: ALL_VALUE,
  spec_key: '',
  provider_plan_id: '',
  name: '',
  duration_days: 30,
  upstream_price: '',
  upstream_currency: 'USD',
  price_amount: '',
  currency: '',
  auto_pricing: true,
  is_active: true,
  sort_order: 30,
})

const repriceForm = reactive({
  connection_id: '',
  product_line_id: ALL_VALUE,
})

const previewingReprice = ref(false)
const applyingReprice = ref(false)
const repriceDialogOpen = ref(false)
const repricePreview = ref<StaticIPRepricePreviewResult | null>(null)

const syncDialogOpen = ref(false)
const syncingOffers = ref(false)
const syncForm = reactive({
  connection_id: '',
  product_line_id: ALL_VALUE,
  default_priority: 100,
  pricing_mode: 'auto',
})

const lineDialogOpen = ref(false)
const savingLine = ref(false)
const editingLineId = ref<number | null>(null)
const lineAffiliateRateError = ref('')
const lineCapabilityJsonOpen = ref(false)
const lineCapabilityJsonError = ref('')
let capabilityBaseContract: Record<string, unknown> = {}
const capabilityDraft = reactive<ProductLineCapabilityDraft>(createEmptyCapabilityDraft())
const lineForm = reactive({
  code: '',
  proxy_category: 'residential',
  status: 'active',
  sort_order: 0,
  affiliate_mode: 'inherit' as StaticIPAffiliateMode,
  affiliate_rate_percent: '',
  name_zh_cn: '',
  name_zh_tw: '',
  name_en_us: '',
  desc_zh_cn: '',
  desc_zh_tw: '',
  desc_en_us: '',
  capability_json: '{}',
})

const routeDialogOpen = ref(false)
const savingRoute = ref(false)
const editingRouteId = ref<number | null>(null)
const editingRoute = ref<StaticIPRouteAdminView | null>(null)
const editingRouteOriginalPrice = ref('')
const routeEditForm = reactive({
  priority: 100,
  route_status: 'active',
  upstream_price: '0.00',
  upstream_currency: 'USD',
  stock_status: 'unknown',
  pricing_mode: 'auto',
  local_price: '',
})

const sortedConnections = computed(() =>
  connections.value
    .filter((conn) => isStaticProxyProtocol(conn.protocol))
    .sort((a, b) => a.id - b.id),
)

const selectedSyncConnection = computed(() =>
  sortedConnections.value.find((conn) => String(conn.id) === String(syncForm.connection_id)) || null,
)

const selectedSyncProxyCheapScope = computed(() => {
  const conn = selectedSyncConnection.value
  if (!conn || !isProxyCheapProtocol(conn.protocol)) return null
  return parseProxyCheapSyncConfig(conn.extra_config)
})

const countryDisplayName = (code: string) =>
  resolveStaticIPCountryDisplayName(code, undefined, locale.value, catalogCountries.value)

const formatCountryCodeList = (codes?: string[] | null) =>
  (codes || []).map((code) => `${countryDisplayName(code)} (${code})`).join(', ')

const availableCountryOptions = computed(() => {
  const seen = new Set<string>()
  const options: Array<{ code: string; name: string; searchTokens: string }> = []
  const pushCode = (rawCode: string, entry?: StaticIPCatalogCountryOption) => {
    const code = String(rawCode || '').trim().toUpperCase()
    if (!code || seen.has(code)) return
    seen.add(code)
    const name = resolveStaticIPCountryDisplayName(code, entry?.name, locale.value, catalogCountries.value)
    const extraNames = entry?.name ? Object.values(entry.name) : []
    const intlEn = resolveStaticIPCountryDisplayName(code, entry?.name, 'en-US', catalogCountries.value)
    const searchTokens = [code, name, intlEn, ...extraNames].join(' ').toLowerCase()
    options.push({ code, name, searchTokens })
  }
  for (const item of catalogCountries.value) {
    pushCode(item.code, item)
  }
  for (const code of PRESET_COUNTRIES) {
    pushCode(code)
  }
  return options
})

const filteredHotCountryOptions = computed(() => {
  const query = hotCountrySearch.value.trim().toLowerCase()
  const selectedSet = new Set(hotCountriesList.value)
  const matches = availableCountryOptions.value.filter((opt) => {
    if (selectedSet.has(opt.code)) return false
    if (!query) return true
    return opt.searchTokens.includes(query)
  })
  return query ? matches.slice(0, 24) : matches.slice(0, 12)
})

const renewPlanBuilderCityOptions = computed(() => {
  const randomLabel = `${t('staticIpSupply.common.randomCity')} (RANDOM)`
  const list: Array<{ code: string; label: string }> = [{ code: 'RANDOM', label: randomLabel }]
  const countryCode = renewPlanSpecBuilder.country_code.trim().toUpperCase()
  if (!countryCode) return list
  const matchedCountry = catalogCountries.value.find(
    (item) => String(item.code || '').trim().toUpperCase() === countryCode,
  )
  const seen = new Set<string>(['RANDOM'])
  for (const city of matchedCountry?.cities || []) {
    const cityCode = String(city.code || '').trim().toUpperCase()
    if (!cityCode || seen.has(cityCode)) continue
    seen.add(cityCode)
    const cityName = resolveStaticIPCityDisplayName(
      countryCode,
      cityCode,
      city.name,
      locale.value,
      catalogCountries.value,
      t('staticIpSupply.common.randomCity'),
    )
    list.push({
      code: cityCode,
      label: cityName && cityName !== cityCode ? `${cityName} (${cityCode})` : cityCode,
    })
  }
  return list
})

const selectedRenewPlanLine = computed(() => {
  if (renewPlanCreateForm.product_line_id === ALL_VALUE) return null
  const id = Number(renewPlanCreateForm.product_line_id)
  return lines.value.find((line) => line.id === id) || null
})

watch(
  () => renewPlanSpecBuilder.country_code,
  () => {
    const validCodes = new Set(renewPlanBuilderCityOptions.value.map((item) => item.code))
    if (!validCodes.has(renewPlanSpecBuilder.city_code)) {
      renewPlanSpecBuilder.city_code = 'RANDOM'
    }
  },
)

watch(
  [
    () => renewPlanSpecManualMode.value,
    () => renewPlanCreateForm.product_line_id,
    () => renewPlanSpecBuilder.country_code,
    () => renewPlanSpecBuilder.city_code,
    () => renewPlanSpecBuilder.bandwidth_mbps,
  ],
  () => {
    if (renewPlanSpecManualMode.value) return
    const line = selectedRenewPlanLine.value
    if (!line || !renewPlanSpecBuilder.country_code) {
      renewPlanCreateForm.spec_key = ''
      return
    }
    renewPlanCreateForm.spec_key = buildStaticIPRenewSpecKey(
      line.code,
      renewPlanSpecBuilder.country_code,
      renewPlanSpecBuilder.city_code,
      Number(renewPlanSpecBuilder.bandwidth_mbps) || 0,
    )
  },
)

const normalizeHotCountryCodes = (items: unknown): string[] => {
  if (!Array.isArray(items)) return []
  const seen = new Set<string>()
  const result: string[] = []
  for (const raw of items) {
    const code = String(raw || '').trim().toUpperCase()
    if (/^[A-Z]{2}$/.test(code) && !seen.has(code)) {
      seen.add(code)
      result.push(code)
    }
  }
  return result
}

const notifyUnhandledError = (err: any) => {
  if (err?.__notified) return
  notifyError(err?.response?.data?.msg || err?.response?.data?.message || err?.message)
}

const fetchConnections = async () => {
  if (!canViewConnections.value) {
    connections.value = []
    return
  }
  try {
    const res = await staticIpSupplyAPI.listConnections({ page: 1, page_size: 200 }, [403])
    connections.value = (res.data?.data || []) as AdminSiteConnection[]
    const firstConn = sortedConnections.value[0]
    if (!repriceForm.connection_id && firstConn) {
      repriceForm.connection_id = String(firstConn.id)
    }
    if (!syncForm.connection_id && firstConn) {
      syncForm.connection_id = String(firstConn.id)
    }
    if (!renewPlanCreateForm.connection_id && firstConn) {
      renewPlanCreateForm.connection_id = String(firstConn.id)
    }
  } catch (err: any) {
    connections.value = []
    if (err?.statusCode !== 403) {
      notifyUnhandledError(err)
    }
  }
}

const fetchLines = async () => {
  if (!canViewLines.value) {
    lines.value = []
    return
  }
  loadingLines.value = true
  try {
    const res = await staticIpSupplyAPI.listProductLines([403])
    lines.value = (res.data?.data || []) as StaticIPProductLine[]
  } catch (err: any) {
    lines.value = []
    if (err?.statusCode !== 403) {
      notifyUnhandledError(err)
    }
  } finally {
    loadingLines.value = false
  }
}

const fetchHotCountries = async () => {
  if (!canViewHotCountries.value) {
    hotCountriesList.value = []
    catalogCountries.value = []
    return
  }
  try {
    const res = await staticIpSupplyAPI.getHotCountries([403])
    const data = res.data?.data as StaticIPHotCountriesResponse | undefined
    hotCountriesList.value = normalizeHotCountryCodes(data?.countries)
    catalogCountries.value = Array.isArray(data?.catalog_countries) ? data.catalog_countries : []
  } catch (err: any) {
    if (err?.statusCode !== 403) {
      notifyUnhandledError(err)
    }
  }
}

const fetchRoutes = async (page = 1) => {
  if (!canViewRoutes.value) {
    routes.value = []
    return
  }
  loadingRoutes.value = true
  try {
    const params: Record<string, unknown> = {
      page,
      page_size: routePagination.page_size,
    }
    if (routeFilters.product_line_id !== ALL_VALUE) {
      params.product_line_id = Number(routeFilters.product_line_id)
    }
    if (routeFilters.connection_id !== ALL_VALUE) {
      params.connection_id = Number(routeFilters.connection_id)
    }
    if (routeFilters.country_code !== ALL_VALUE) {
      params.country_code = routeFilters.country_code
    }
    if (routeFilters.route_status !== ALL_VALUE) {
      params.route_status = routeFilters.route_status
    }
    const res = await staticIpSupplyAPI.listRoutes(params, [403])
    routes.value = (res.data?.data || []) as StaticIPRouteAdminView[]
    const p = res.data?.pagination
    if (p) {
      routePagination.page = p.page
      routePagination.page_size = p.page_size
      routePagination.total = p.total
      routePagination.total_page = p.total_page
    }
  } catch (err: any) {
    routes.value = []
    if (err?.statusCode !== 403) {
      notifyUnhandledError(err)
    }
  } finally {
    loadingRoutes.value = false
  }
}

const fetchRenewPlans = async (page = 1) => {
  if (!canViewRenewPlans.value) {
    renewPlans.value = []
    return
  }
  loadingRenewPlans.value = true
  try {
    const params: Record<string, unknown> = {
      page,
      page_size: renewPlanPagination.page_size,
    }
    if (renewPlanFilters.connection_id !== ALL_VALUE) {
      params.connection_id = Number(renewPlanFilters.connection_id)
    }
    if (renewPlanFilters.product_line_id !== ALL_VALUE) {
      params.product_line_id = Number(renewPlanFilters.product_line_id)
    }
    if (renewPlanFilters.country_code !== ALL_VALUE) {
      params.country_code = renewPlanFilters.country_code
    }
    if (renewPlanFilters.spec_key.trim()) {
      params.spec_key = renewPlanFilters.spec_key.trim()
    }
    const res = await staticIpSupplyAPI.listRenewPlans(params, [403])
    const items = (res.data?.data || []) as StaticIPSupplyRenewPlanView[]
    renewPlans.value = items
    for (const item of items) {
      renewPlanPriceDrafts[item.id] = item.price_amount
    }
    const p = res.data?.pagination
    if (p) {
      renewPlanPagination.page = p.page
      renewPlanPagination.page_size = p.page_size
      renewPlanPagination.total = p.total
      renewPlanPagination.total_page = p.total_page
    }
  } catch (err: any) {
    renewPlans.value = []
    if (err?.statusCode !== 403) {
      notifyUnhandledError(err)
    }
  } finally {
    loadingRenewPlans.value = false
  }
}

const refreshAll = async () => {
  await Promise.all([
    fetchConnections(),
    fetchLines(),
    fetchHotCountries(),
    fetchRoutes(routePagination.page),
    fetchRenewPlans(renewPlanPagination.page),
  ])
}

const handleRenewPlanFilterReset = () => {
  renewPlanFilters.connection_id = ALL_VALUE
  renewPlanFilters.product_line_id = ALL_VALUE
  renewPlanFilters.country_code = ALL_VALUE
  renewPlanFilters.spec_key = ''
  fetchRenewPlans(1)
}

const handleRenewPlanFilterEnter = (event: KeyboardEvent) => {
  if (event.isComposing || event.keyCode === 229) return
  event.preventDefault()
  fetchRenewPlans(1)
}

const changeRenewPlanPage = (page: number) => {
  if (page < 1 || page > renewPlanPagination.total_page) return
  fetchRenewPlans(page)
}

const changeRenewPlanPageSize = (size: number) => {
  if (size === renewPlanPagination.page_size) return
  renewPlanPagination.page_size = size
  fetchRenewPlans(1)
}

const applyUpdatedRenewPlan = (updated: StaticIPSupplyRenewPlanView) => {
  const idx = renewPlans.value.findIndex((item) => item.id === updated.id)
  if (idx >= 0) {
    renewPlans.value[idx] = updated
  }
  renewPlanPriceDrafts[updated.id] = updated.price_amount
}

const patchRenewPlan = async (plan: StaticIPSupplyRenewPlanView, payload: UpdateStaticIPSupplyRenewPlanPayload) => {
  updatingRenewPlanId.value = plan.id
  try {
    const res = await staticIpSupplyAPI.updateRenewPlan(plan.id, payload)
    const updated = res.data?.data as StaticIPSupplyRenewPlanView | undefined
    if (updated) {
      applyUpdatedRenewPlan(updated)
    } else {
      await fetchRenewPlans(renewPlanPagination.page)
    }
    notifySuccess(t('staticIpSupply.messages.renewPlanUpdated'))
  } catch (err: any) {
    renewPlanPriceDrafts[plan.id] = plan.price_amount
    notifyUnhandledError(err)
  } finally {
    updatingRenewPlanId.value = null
  }
}

const handleSaveRenewPlanPrice = async (plan: StaticIPSupplyRenewPlanView) => {
  const rawPrice = String(renewPlanPriceDrafts[plan.id] ?? '').trim()
  if (!isValidPositiveDecimal(rawPrice)) {
    notifyError(t('staticIpSupply.messages.invalidRenewPlanPrice'))
    return
  }
  await patchRenewPlan(plan, {
    price_amount: rawPrice,
    auto_pricing: false,
  })
}

const handleRenewPlanPriceEnter = (event: KeyboardEvent, plan: StaticIPSupplyRenewPlanView) => {
  if (event.isComposing || event.keyCode === 229) return
  event.preventDefault()
  void handleSaveRenewPlanPrice(plan)
}

const handleToggleRenewPlanAutoPricing = async (plan: StaticIPSupplyRenewPlanView, nextVal: boolean) => {
  await patchRenewPlan(plan, { auto_pricing: nextVal })
}

const handleToggleRenewPlanActive = async (plan: StaticIPSupplyRenewPlanView, nextVal: boolean) => {
  await patchRenewPlan(plan, { is_active: nextVal })
}

const openCreateRenewPlanDialog = () => {
  const firstConn = sortedConnections.value[0]
  const firstLine = lines.value[0]
  renewPlanCreateForm.connection_id = firstConn ? String(firstConn.id) : ''
  renewPlanCreateForm.product_line_id = firstLine ? String(firstLine.id) : ALL_VALUE
  renewPlanSpecManualMode.value = false
  renewPlanSpecBuilder.country_code = ''
  renewPlanSpecBuilder.city_code = 'RANDOM'
  renewPlanSpecBuilder.bandwidth_mbps = 0
  renewPlanCreateForm.spec_key = ''
  renewPlanCreateForm.provider_plan_id = ''
  renewPlanCreateForm.name = ''
  renewPlanCreateForm.duration_days = 30
  renewPlanCreateForm.upstream_price = ''
  renewPlanCreateForm.upstream_currency = 'USD'
  renewPlanCreateForm.price_amount = ''
  renewPlanCreateForm.currency = ''
  renewPlanCreateForm.auto_pricing = true
  renewPlanCreateForm.is_active = true
  renewPlanCreateForm.sort_order = 30
  renewPlanDialogOpen.value = true
}

const toggleRenewPlanSpecManualMode = () => {
  if (renewPlanSpecManualMode.value) {
    const parsed = parseStaticIPSpecKey(renewPlanCreateForm.spec_key)
    if (parsed) {
      const matchedLine = lines.value.find(
        (line) => line.code.trim().toLowerCase() === parsed.line_code.trim().toLowerCase(),
      )
      if (matchedLine) {
        renewPlanCreateForm.product_line_id = String(matchedLine.id)
      }
      renewPlanSpecBuilder.country_code = parsed.country_code
      renewPlanSpecBuilder.city_code = parsed.city_code || 'RANDOM'
      renewPlanSpecBuilder.bandwidth_mbps = parsed.bandwidth_mbps
    }
    renewPlanSpecManualMode.value = false
    return
  }
  renewPlanSpecManualMode.value = true
}

const handleManualSpecKeyInput = () => {
  if (!renewPlanSpecManualMode.value) {
    renewPlanSpecManualMode.value = true
  }
}

const handleCreateRenewPlan = async () => {
  const connectionId = Number(renewPlanCreateForm.connection_id)
  const specKey = renewPlanCreateForm.spec_key.trim()
  const providerPlanId = renewPlanCreateForm.provider_plan_id.trim()
  const durationDays = Number(renewPlanCreateForm.duration_days)
  if (!connectionId || !specKey || !providerPlanId || !Number.isFinite(durationDays) || durationDays <= 0) {
    notifyError(t('staticIpSupply.messages.renewPlanRequiredFields'))
    return
  }
  const priceStr = renewPlanCreateForm.price_amount.trim()
  const upstreamStr = renewPlanCreateForm.upstream_price.trim()
  if (priceStr && !isValidPositiveDecimal(priceStr)) {
    notifyError(t('staticIpSupply.messages.invalidRenewPlanPrice'))
    return
  }
  if (!renewPlanCreateForm.auto_pricing && !priceStr) {
    notifyError(t('staticIpSupply.messages.invalidRenewPlanPrice'))
    return
  }

  creatingRenewPlan.value = true
  try {
    const payload: CreateStaticIPSupplyRenewPlanPayload = {
      connection_id: connectionId,
      product_line_id: renewPlanCreateForm.product_line_id !== ALL_VALUE ? Number(renewPlanCreateForm.product_line_id) : undefined,
      spec_key: specKey,
      provider_plan_id: providerPlanId,
      name: renewPlanCreateForm.name.trim() || `${durationDays} Days`,
      duration_days: Math.trunc(durationDays),
      upstream_currency: renewPlanCreateForm.upstream_currency.trim().toUpperCase() || 'USD',
      auto_pricing: renewPlanCreateForm.auto_pricing,
      is_active: renewPlanCreateForm.is_active,
      sort_order: Number(renewPlanCreateForm.sort_order) || Math.trunc(durationDays),
    }
    if (upstreamStr) {
      payload.upstream_price = upstreamStr
    }
    if (priceStr) {
      payload.price_amount = priceStr
    }
    if (renewPlanCreateForm.currency.trim()) {
      payload.currency = renewPlanCreateForm.currency.trim().toUpperCase()
    }
    await staticIpSupplyAPI.createRenewPlan(payload)
    notifySuccess(t('staticIpSupply.messages.renewPlanCreated'))
    renewPlanDialogOpen.value = false
    await fetchRenewPlans(1)
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    creatingRenewPlan.value = false
  }
}

const handleRouteFilterReset = () => {
  routeFilters.product_line_id = ALL_VALUE
  routeFilters.connection_id = ALL_VALUE
  routeFilters.country_code = ALL_VALUE
  routeFilters.route_status = ALL_VALUE
  fetchRoutes(1)
}

const changeRoutePage = (page: number) => {
  if (page < 1 || page > routePagination.total_page) return
  fetchRoutes(page)
}

const changeRoutePageSize = (size: number) => {
  if (size === routePagination.page_size) return
  routePagination.page_size = size
  fetchRoutes(1)
}

watch(
  () => lineForm.affiliate_mode,
  (mode) => {
    if (mode !== 'custom') {
      lineAffiliateRateError.value = ''
    }
  },
)

const clearLineAffiliateRateError = () => {
  if (lineAffiliateRateError.value) {
    lineAffiliateRateError.value = ''
  }
}

const validateLineAffiliateRateOnBlur = () => {
  if (lineForm.affiliate_mode !== 'custom') {
    lineAffiliateRateError.value = ''
    return
  }
  const raw = String(lineForm.affiliate_rate_percent ?? '').trim()
  if (!raw) {
    lineAffiliateRateError.value = ''
    return
  }
  const resolved = resolveStaticIPAffiliateRatePayload('custom', raw)
  lineAffiliateRateError.value = resolved.ok ? '' : t('staticIpSupply.messages.invalidAffiliateRate')
}

const assignCapabilityDraft = (next: ProductLineCapabilityDraft) => {
  capabilityDraft.service_tier = next.service_tier
  capabilityDraft.badge_style = next.badge_style
  capabilityDraft.high_bandwidth = next.high_bandwidth
  capabilityDraft.protocols = [...next.protocols]
  capabilityDraft.supports_change_password = next.supports_change_password
  capabilityDraft.supports_change_bandwidth = next.supports_change_bandwidth
  capabilityDraft.whitelist = next.whitelist
  capabilityDraft.supports_udp = next.supports_udp
  capabilityDraft.badge_text = { ...next.badge_text }
  capabilityDraft.bandwidth_label = { ...next.bandwidth_label }
  capabilityDraft.bandwidth_desc = { ...next.bandwidth_desc }
  capabilityDraft.use_case = { ...next.use_case }
}

const syncCapabilityDraftToJson = () => {
  const next = applyCapabilityDraftToContract(capabilityBaseContract, capabilityDraft)
  capabilityBaseContract = next
  lineForm.capability_json = JSON.stringify(next, null, 2)
  lineCapabilityJsonError.value = ''
}

const handleCapabilityServiceTierChange = (raw: string) => {
  capabilityDraft.service_tier = (raw === NONE_VALUE ? '' : raw) as ProductLineServiceTier
  syncCapabilityDraftToJson()
}

const handleCapabilityBadgeStyleChange = (raw: string) => {
  capabilityDraft.badge_style = (raw === 'primary' ? 'primary' : 'neutral') as ProductLineBadgeStyle
  syncCapabilityDraftToJson()
}

const toggleCapabilityProtocol = (proto: ProductLineProtocolOption) => {
  const idx = capabilityDraft.protocols.indexOf(proto)
  if (idx >= 0) {
    capabilityDraft.protocols.splice(idx, 1)
  } else {
    capabilityDraft.protocols.push(proto)
  }
  syncCapabilityDraftToJson()
}

const handleCapabilitySwitchChange = (
  key: 'high_bandwidth' | 'supports_change_password' | 'supports_change_bandwidth' | 'whitelist' | 'supports_udp',
  nextVal: boolean,
) => {
  capabilityDraft[key] = nextVal
  syncCapabilityDraftToJson()
}

const handleCapabilityJsonInput = (rawVal: string | number) => {
  const text = String(rawVal)
  lineForm.capability_json = text
  const trimmed = text.trim()
  if (!trimmed) {
    capabilityBaseContract = {}
    assignCapabilityDraft(createEmptyCapabilityDraft())
    lineCapabilityJsonError.value = ''
    return
  }
  try {
    const parsed = JSON.parse(trimmed)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      lineCapabilityJsonError.value = t('staticIpSupply.messages.invalidCapabilityJson')
      return
    }
    capabilityBaseContract = parsed as Record<string, unknown>
    assignCapabilityDraft(parseCapabilityContractToDraft(capabilityBaseContract))
    lineCapabilityJsonError.value = ''
  } catch (err: any) {
    lineCapabilityJsonError.value = err?.message
      ? `${t('staticIpSupply.messages.invalidCapabilityJson')}: ${err.message}`
      : t('staticIpSupply.messages.invalidCapabilityJson')
  }
}

const openCreateLineDialog = () => {
  editingLineId.value = null
  lineForm.code = ''
  lineForm.proxy_category = 'residential'
  lineForm.status = 'active'
  lineForm.sort_order = 0
  lineForm.affiliate_mode = 'inherit'
  lineForm.affiliate_rate_percent = ''
  lineAffiliateRateError.value = ''
  lineForm.name_zh_cn = ''
  lineForm.name_zh_tw = ''
  lineForm.name_en_us = ''
  lineForm.desc_zh_cn = ''
  lineForm.desc_zh_tw = ''
  lineForm.desc_en_us = ''
  capabilityBaseContract = {}
  assignCapabilityDraft(createEmptyCapabilityDraft())
  lineForm.capability_json = '{}'
  lineCapabilityJsonOpen.value = false
  lineCapabilityJsonError.value = ''
  lineDialogOpen.value = true
}

const openEditLineDialog = (line: StaticIPProductLine) => {
  editingLineId.value = line.id
  lineForm.code = line.code
  lineForm.proxy_category = line.proxy_category || 'residential'
  lineForm.status = line.status || 'active'
  lineForm.sort_order = line.sort_order ?? 0
  const parsedAffiliateRate = parseStaticIPAffiliateRate(line.affiliate_rate_percent)
  lineForm.affiliate_mode = resolveStaticIPAffiliateMode(line.affiliate_rate_percent)
  lineForm.affiliate_rate_percent = lineForm.affiliate_mode === 'custom' && parsedAffiliateRate !== null
    ? String(parsedAffiliateRate)
    : ''
  lineAffiliateRateError.value = ''
  lineForm.name_zh_cn = line.name?.['zh-CN'] || ''
  lineForm.name_zh_tw = line.name?.['zh-TW'] || ''
  lineForm.name_en_us = line.name?.['en-US'] || ''
  lineForm.desc_zh_cn = line.description?.['zh-CN'] || ''
  lineForm.desc_zh_tw = line.description?.['zh-TW'] || ''
  lineForm.desc_en_us = line.description?.['en-US'] || ''
  const initialContract =
    line.capability_contract && typeof line.capability_contract === 'object' && !Array.isArray(line.capability_contract)
      ? { ...line.capability_contract }
      : {}
  capabilityBaseContract = initialContract
  assignCapabilityDraft(parseCapabilityContractToDraft(initialContract))
  lineForm.capability_json = JSON.stringify(initialContract, null, 2)
  lineCapabilityJsonOpen.value = false
  lineCapabilityJsonError.value = ''
  lineDialogOpen.value = true
}

const handleSaveLine = async () => {
  const code = lineForm.code.trim()
  const zhCN = lineForm.name_zh_cn.trim()
  const zhTW = lineForm.name_zh_tw.trim() || zhCN
  const enUS = lineForm.name_en_us.trim() || zhCN
  if ((!editingLineId.value && !code) || !zhCN) {
    notifyError(t('staticIpSupply.messages.lineCodeRequired'))
    return
  }

  const resolvedAffiliate = resolveStaticIPAffiliateRatePayload(
    lineForm.affiliate_mode,
    lineForm.affiliate_rate_percent,
  )
  if (!resolvedAffiliate.ok) {
    const errMsg = t('staticIpSupply.messages.invalidAffiliateRate')
    lineAffiliateRateError.value = errMsg
    notifyError(errMsg)
    document.getElementById('line-affiliate-rate')?.focus()
    return
  }
  lineAffiliateRateError.value = ''

  let capabilityContract: Record<string, unknown> = {}
  const rawJson = lineForm.capability_json.trim()
  if (rawJson) {
    try {
      const parsed = JSON.parse(rawJson)
      if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
        lineCapabilityJsonOpen.value = true
        lineCapabilityJsonError.value = t('staticIpSupply.messages.invalidCapabilityJson')
        notifyError(t('staticIpSupply.messages.invalidCapabilityJson'))
        return
      }
      capabilityContract = parsed as Record<string, unknown>
    } catch (err: any) {
      const msg = err?.message ? `${t('staticIpSupply.messages.invalidCapabilityJson')}: ${err.message}` : t('staticIpSupply.messages.invalidCapabilityJson')
      lineCapabilityJsonOpen.value = true
      lineCapabilityJsonError.value = msg
      notifyError(msg)
      return
    }
  }

  savingLine.value = true
  try {
    const name: Record<string, string> = { 'zh-CN': zhCN, 'zh-TW': zhTW, 'en-US': enUS }
    const description: Record<string, string> = {}
    if (lineForm.desc_zh_cn.trim()) description['zh-CN'] = lineForm.desc_zh_cn.trim()
    if (lineForm.desc_zh_tw.trim()) description['zh-TW'] = lineForm.desc_zh_tw.trim()
    if (lineForm.desc_en_us.trim()) description['en-US'] = lineForm.desc_en_us.trim()

    if (editingLineId.value) {
      await staticIpSupplyAPI.updateProductLine(editingLineId.value, {
        proxy_category: lineForm.proxy_category,
        status: lineForm.status,
        sort_order: Number(lineForm.sort_order) || 0,
        name,
        description,
        capability_contract: capabilityContract,
        affiliate_rate_percent: resolvedAffiliate.value,
      })
    } else {
      await staticIpSupplyAPI.createProductLine({
        code,
        proxy_category: lineForm.proxy_category,
        status: lineForm.status,
        sort_order: Number(lineForm.sort_order) || 0,
        name,
        description,
        capability_contract: capabilityContract,
        affiliate_rate_percent: resolvedAffiliate.value,
      })
    }
    notifySuccess(t('staticIpSupply.messages.lineSaved'))
    lineDialogOpen.value = false
    await fetchLines()
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    savingLine.value = false
  }
}

const togglePresetCountry = (code: string) => {
  const upper = code.trim().toUpperCase()
  const idx = hotCountriesList.value.indexOf(upper)
  if (idx >= 0) {
    hotCountriesList.value.splice(idx, 1)
  } else {
    hotCountriesList.value.push(upper)
  }
}

const addHotCountryCode = (code: string) => {
  const upper = code.trim().toUpperCase()
  if (!isValidStaticIPCountryCode(upper, catalogCountries.value)) {
    notifyError(t('staticIpSupply.hotCountries.invalidCountryCode'))
    return
  }
  if (hotCountriesList.value.includes(upper)) {
    notifyError(t('staticIpSupply.hotCountries.alreadyAdded', { country: `${countryDisplayName(upper)} (${upper})` }))
    return
  }
  hotCountriesList.value.push(upper)
  hotCountrySearch.value = ''
}

const handleAddHotCountryInput = () => {
  const raw = hotCountrySearch.value.trim()
  if (!raw) return
  const resolved = resolveStaticIPCountryCodeInput(raw, locale.value, catalogCountries.value)
  addHotCountryCode(resolved)
}

const handleHotCountrySearchEnter = (event: KeyboardEvent) => {
  if (event.isComposing || event.keyCode === 229) return
  event.preventDefault()
  handleAddHotCountryInput()
}

const moveHotCountry = (index: number, delta: -1 | 1) => {
  const target = index + delta
  if (target < 0 || target >= hotCountriesList.value.length) return
  const next = [...hotCountriesList.value]
  const current = next[index]!
  next[index] = next[target]!
  next[target] = current
  hotCountriesList.value = next
}

const removeHotCountry = (code: string) => {
  hotCountriesList.value = hotCountriesList.value.filter((item) => item !== code)
}

const handleSaveHotCountries = async () => {
  savingHotCountries.value = true
  try {
    const res = await staticIpSupplyAPI.saveHotCountries(hotCountriesList.value)
    const data = res.data?.data as StaticIPHotCountriesResponse | undefined
    hotCountriesList.value = normalizeHotCountryCodes(data?.countries)
    if (Array.isArray(data?.catalog_countries)) {
      catalogCountries.value = data.catalog_countries
    }
    notifySuccess(t('staticIpSupply.messages.hotCountriesSaved'))
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    savingHotCountries.value = false
  }
}

const isValidPositiveDecimal = (raw: string): boolean => {
  if (!/^(?:\d+(?:\.\d+)?|\.\d+)$/.test(raw)) return false
  const parsed = Number(raw)
  return Number.isFinite(parsed) && parsed > 0
}

const openEditRouteDialog = (route: StaticIPRouteAdminView) => {
  editingRouteId.value = route.id
  editingRoute.value = route
  routeEditForm.priority = route.priority
  routeEditForm.route_status = route.route_status
  routeEditForm.upstream_price = route.upstream_price
  routeEditForm.upstream_currency = route.upstream_currency || 'USD'
  routeEditForm.stock_status = route.stock_status || 'unknown'
  routeEditForm.pricing_mode = route.pricing_mode === 'fixed' ? 'fixed' : 'auto'
  routeEditForm.local_price = route.local_price || ''
  editingRouteOriginalPrice.value = routeEditForm.local_price
  routeDialogOpen.value = true
}

const handleLocalPriceInput = (value: string | number) => {
  const next = String(value)
  routeEditForm.local_price = next
  if (next.trim() !== editingRouteOriginalPrice.value.trim() && routeEditForm.pricing_mode === 'auto') {
    routeEditForm.pricing_mode = 'fixed'
  }
}

const handleSaveRoute = async () => {
  if (!editingRouteId.value) return
  const trimmedLocalPrice = routeEditForm.local_price.trim()
  const localPriceChanged = trimmedLocalPrice !== editingRouteOriginalPrice.value.trim()
  const shouldSendLocalPrice = localPriceChanged || (routeEditForm.pricing_mode === 'fixed' && trimmedLocalPrice !== '')
  if (shouldSendLocalPrice && !isValidPositiveDecimal(trimmedLocalPrice)) {
    notifyError(t('staticIpSupply.messages.invalidLocalPrice'))
    return
  }

  savingRoute.value = true
  try {
    const payload: UpdateStaticIPRoutePayload = {
      priority: Number(routeEditForm.priority),
      route_status: routeEditForm.route_status,
      upstream_price: routeEditForm.upstream_price.trim(),
      upstream_currency: routeEditForm.upstream_currency.trim().toUpperCase() || 'USD',
      stock_status: routeEditForm.stock_status,
      pricing_mode: routeEditForm.pricing_mode,
    }
    if (shouldSendLocalPrice) {
      payload.local_price = trimmedLocalPrice
    }
    await staticIpSupplyAPI.updateRoute(editingRouteId.value, payload)
    notifySuccess(t('staticIpSupply.messages.routeUpdated'))
    routeDialogOpen.value = false
    await fetchRoutes(routePagination.page)
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    savingRoute.value = false
  }
}

const handleResetCircuit = async (route: StaticIPRouteAdminView) => {
  resettingRouteId.value = route.id
  try {
    await staticIpSupplyAPI.resetRouteCircuit(route.id)
    notifySuccess(t('staticIpSupply.messages.circuitResetSuccess'))
    await fetchRoutes(routePagination.page)
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    resettingRouteId.value = null
  }
}

const handleSyncOffers = async () => {
  const connectionId = Number(syncForm.connection_id)
  if (!connectionId) {
    notifyError(t('staticIpSupply.messages.selectConnectionFirst'))
    return
  }
  syncingOffers.value = true
  try {
    const payload = {
      connection_id: connectionId,
      product_line_id: syncForm.product_line_id !== ALL_VALUE ? Number(syncForm.product_line_id) : undefined,
      default_priority: Number(syncForm.default_priority) || 100,
      pricing_mode: syncForm.pricing_mode,
    }
    const res = await staticIpSupplyAPI.syncOffers(payload)
    const result = res.data?.data as SyncStaticIPOffersResult | undefined
    notifySuccess(
      t('staticIpSupply.messages.syncSuccess', {
        matched: result?.matched_offers ?? 0,
        createdSkus: result?.created_skus ?? 0,
        createdRoutes: result?.created_routes ?? 0,
        paused: result?.paused_negative_margin ?? 0,
      }),
    )
    syncDialogOpen.value = false
    await Promise.all([fetchRoutes(1), fetchRenewPlans(1)])
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    syncingOffers.value = false
  }
}

const repricePreviewMinProfit = computed(() => {
  const raw = repricePreview.value?.min_profit_per_30d
  if (raw === undefined || raw === null || String(raw).trim() === '') return ''
  const parsed = Number(raw)
  return Number.isFinite(parsed) && parsed > 0 ? String(raw).trim() : ''
})

const repricePreviewDiscountsSummary = computed(() => {
  const discounts = repricePreview.value?.duration_discounts
  if (!discounts || typeof discounts !== 'object') return ''
  const parts = Object.entries(discounts)
    .map(([days, rate]) => ({ days: Number(days), daysKey: days, rate }))
    .filter((entry) => Number.isInteger(entry.days) && entry.days > 0 && formatStaticIPDiscountRate(entry.rate) !== '')
    .sort((a, b) => a.days - b.days)
    .map((entry) =>
      t('staticIpSupply.repriceDialog.discountEntry', {
        days: entry.daysKey,
        rate: formatStaticIPDiscountRate(entry.rate),
      }),
    )
  return parts.join(', ')
})

const handlePreviewReprice = async () => {
  const connectionId = Number(repriceForm.connection_id)
  if (!connectionId) {
    notifyError(t('staticIpSupply.messages.selectConnectionFirst'))
    return
  }
  previewingReprice.value = true
  try {
    const res = await staticIpSupplyAPI.previewReprice({
      connection_id: connectionId,
      product_line_id: repriceForm.product_line_id !== ALL_VALUE ? Number(repriceForm.product_line_id) : undefined,
    })
    repricePreview.value = (res.data?.data || null) as StaticIPRepricePreviewResult | null
    repriceDialogOpen.value = true
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    previewingReprice.value = false
  }
}

const handleApplyReprice = async () => {
  const connectionId = repricePreview.value?.connection_id || Number(repriceForm.connection_id)
  if (!connectionId) return
  applyingReprice.value = true
  try {
    const res = await staticIpSupplyAPI.applyReprice({
      connection_id: connectionId,
      product_line_id: repriceForm.product_line_id !== ALL_VALUE ? Number(repriceForm.product_line_id) : undefined,
    })
    const result = res.data?.data as StaticIPRepriceApplyResult | undefined
    notifySuccess(
      t('staticIpSupply.messages.repriceApplied', {
        skus: result?.updated_skus ?? 0,
        plans: result?.updated_renew_plans ?? 0,
        paused: result?.paused_routes ?? 0,
      }),
    )
    repriceDialogOpen.value = false
    await Promise.all([fetchRoutes(routePagination.page), fetchRenewPlans(renewPlanPagination.page)])
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    applyingReprice.value = false
  }
}

const routeStatusVariant = (status: string): 'default' | 'secondary' | 'destructive' | 'outline' => {
  switch (status) {
    case 'active':
      return 'default'
    case 'circuit_open':
      return 'destructive'
    default:
      return 'secondary'
  }
}

const routeStatusLabel = (status: string) => {
  const key = `staticIpSupply.routes.status.${status}`
  return t(key)
}

const stockStatusVariant = (status?: string): 'default' | 'secondary' | 'destructive' | 'outline' => {
  switch (status) {
    case 'in_stock':
      return 'default'
    case 'low_stock':
      return 'secondary'
    case 'out_of_stock':
      return 'destructive'
    default:
      return 'outline'
  }
}

const stockStatusLabel = (status?: string) => {
  const normalized = status && ['in_stock', 'low_stock', 'out_of_stock', 'unknown'].includes(status) ? status : 'unknown'
  return t(`staticIpSupply.routes.stockStatus.${normalized}`)
}

const formatRouteStockBadgeText = (item: Pick<StaticIPRouteAdminView, 'stock_mode' | 'stock_status' | 'stock_quantity'>) => {
  const label = stockStatusLabel(item.stock_status)
  if (item.stock_mode === 'exact' && typeof item.stock_quantity === 'number' && item.stock_quantity >= 0) {
    return `${label} · ${item.stock_quantity}`
  }
  return label
}

const lineDisplayName = (line: StaticIPProductLine) =>
  getLocalizedText(line.name) || line.code

const lineAffiliateBadgeClass = (line: StaticIPProductLine) => {
  const rate = parseStaticIPAffiliateRate(line.affiliate_rate_percent)
  if (rate === null || rate === 0) return 'border-border bg-muted/30 text-muted-foreground'
  return 'border-sky-200 bg-sky-50 text-sky-700 dark:border-sky-800 dark:bg-sky-950/50 dark:text-sky-300'
}

const lineAffiliateBadgeText = (line: StaticIPProductLine) => {
  const rate = parseStaticIPAffiliateRate(line.affiliate_rate_percent)
  if (rate === null) return t('staticIpSupply.lines.affiliate.inherit')
  if (rate === 0) return t('staticIpSupply.lines.affiliate.disabled')
  return t('staticIpSupply.lines.affiliate.custom', { rate })
}

const formatConnectionProtocol = (protocol?: string) => {
  const labelKey = getConnectionProtocolLabelKey(protocol)
  if (labelKey) return t(labelKey)
  return protocol || '-'
}

const resolveProductLineName = (
  lineId?: number,
  lineCode?: string,
  lineNameMap?: Record<string, string>,
) => {
  const direct = getLocalizedText(lineNameMap)
  if (direct && (!lineCode || direct !== lineCode)) {
    return direct
  }
  const byId = lineId ? lines.value.find((line) => line.id === lineId) : undefined
  if (byId) return lineDisplayName(byId)
  const normalizedCode = String(lineCode || '').trim().toLowerCase()
  const byCode = normalizedCode
    ? lines.value.find((line) => line.code.trim().toLowerCase() === normalizedCode)
    : undefined
  if (byCode) return lineDisplayName(byCode)
  return direct || lineCode || '-'
}

const formatRouteSpec = (
  item: StaticIPRouteAdminView | StaticIPRepricePrimaryItem | StaticIPRepriceBackupMarginItem,
) =>
  formatStaticIPSpecSummary(item, {
    locale: locale.value,
    catalogCountries: catalogCountries.value,
    randomCityLabel: t('staticIpSupply.common.randomCity'),
    formatDuration: (days) => t('staticIpSupply.renewPlans.durationDays', { days }),
    includeDuration: true,
  })

const formatRenewPlanSpec = (plan: StaticIPSupplyRenewPlanView) =>
  formatStaticIPSpecSummary(plan, {
    locale: locale.value,
    catalogCountries: catalogCountries.value,
    randomCityLabel: t('staticIpSupply.common.randomCity'),
    includeDuration: false,
  })

const routeSpecTooltip = (item: Pick<StaticIPRouteAdminView, 'sku_code' | 'renew_spec_key' | 'local_sku_id'>) => {
  const parts = [item.sku_code || `SKU #${item.local_sku_id}`, item.renew_spec_key].filter(Boolean)
  return parts.join(' · ')
}

onMounted(async () => {
  await refreshAll()
})
</script>

<template>
  <div class="space-y-6" data-testid="static-ip-supply-page">
    <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
      <div>
        <h1 class="text-2xl font-semibold">{{ t('staticIpSupply.title') }}</h1>
        <p class="mt-1 text-sm text-muted-foreground">{{ t('staticIpSupply.subtitle') }}</p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <Button
          v-if="canSyncOffers"
          variant="outline"
          data-testid="open-sync-offers-btn"
          @click="syncDialogOpen = true"
        >
          <UploadCloud class="mr-1.5 h-4 w-4" />
          {{ t('staticIpSupply.syncOffersBtn') }}
        </Button>
        <Button
          variant="outline"
          data-testid="refresh-supply-btn"
          :disabled="loadingRoutes || loadingLines || loadingRenewPlans"
          @click="refreshAll"
        >
          <RefreshCw class="mr-1.5 h-4 w-4" :class="loadingRoutes || loadingLines || loadingRenewPlans ? 'animate-spin' : ''" />
          {{ t('staticIpSupply.refresh') }}
        </Button>
      </div>
    </div>

    <Card v-if="canPreviewReprice" data-testid="reprice-bar-card">
      <CardHeader class="pb-3">
        <CardTitle class="flex items-center gap-2 text-base">
          <Calculator class="h-4 w-4 text-primary" />
          {{ t('staticIpSupply.repriceBar.title') }}
        </CardTitle>
        <CardDescription>{{ t('staticIpSupply.repriceBar.description') }}</CardDescription>
      </CardHeader>
      <CardContent>
        <div class="grid grid-cols-1 gap-3 md:grid-cols-4">
          <div class="space-y-1.5 md:col-span-2">
            <Label>{{ t('staticIpSupply.repriceBar.connectionLabel') }}</Label>
            <Select v-if="canViewConnections" v-model="repriceForm.connection_id">
              <SelectTrigger class="h-9 w-full" data-testid="reprice-connection-select">
                <SelectValue :placeholder="t('staticIpSupply.repriceBar.connectionPlaceholder')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem
                  v-for="conn in sortedConnections"
                  :key="conn.id"
                  :value="String(conn.id)"
                >
                  #{{ conn.id }} {{ conn.name }} ({{ formatConnectionProtocol(conn.protocol || 'dujiao-next') }})
                </SelectItem>
              </SelectContent>
            </Select>
            <Input
              v-else
              v-model="repriceForm.connection_id"
              type="number"
              min="1"
              class="h-9"
              data-testid="reprice-connection-input"
              :placeholder="t('staticIpSupply.repriceBar.connectionPlaceholder')"
            />
          </div>
          <div class="space-y-1.5">
            <Label>{{ t('staticIpSupply.repriceBar.lineLabel') }}</Label>
            <Select v-model="repriceForm.product_line_id">
              <SelectTrigger class="h-9 w-full" data-testid="reprice-line-select">
                <SelectValue :placeholder="t('staticIpSupply.repriceBar.allLines')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="ALL_VALUE">{{ t('staticIpSupply.repriceBar.allLines') }}</SelectItem>
                <SelectItem v-for="line in lines" :key="line.id" :value="String(line.id)">
                  {{ lineDisplayName(line) }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="flex items-end">
            <Button
              class="h-9 w-full"
              data-testid="preview-reprice-btn"
              :disabled="previewingReprice || !Number(repriceForm.connection_id)"
              @click="handlePreviewReprice"
            >
              <Calculator class="mr-1.5 h-4 w-4" />
              {{ previewingReprice ? t('staticIpSupply.previewing') : t('staticIpSupply.previewRepriceBtn') }}
            </Button>
          </div>
        </div>
      </CardContent>
    </Card>

    <Tabs v-model="activeTab" class="space-y-4">
      <TabsList class="max-w-full flex-nowrap overflow-x-auto">
        <TabsTrigger v-if="canViewRoutes" value="routes" data-testid="tab-routes" class="flex-none gap-1.5">
          <Route class="h-4 w-4" />
          {{ t('staticIpSupply.tabs.routes') }}
        </TabsTrigger>
        <TabsTrigger v-if="canViewRenewPlans" value="renew-plans" data-testid="tab-renew-plans" class="flex-none gap-1.5">
          <CalendarClock class="h-4 w-4" />
          {{ t('staticIpSupply.tabs.renewPlans') }}
        </TabsTrigger>
        <TabsTrigger value="lines" data-testid="tab-lines" class="flex-none gap-1.5">
          <Layers class="h-4 w-4" />
          {{ t('staticIpSupply.tabs.lines') }}
        </TabsTrigger>
        <TabsTrigger v-if="canViewHotCountries" value="hot-countries" data-testid="tab-hot-countries" class="flex-none gap-1.5">
          <Globe class="h-4 w-4" />
          {{ t('staticIpSupply.tabs.hotCountries') }}
        </TabsTrigger>
      </TabsList>

      <TabsContent v-if="canViewRoutes" value="routes" class="space-y-4">
        <div class="rounded-xl border border-border bg-card p-4">
          <div class="grid grid-cols-1 gap-3 md:grid-cols-2 lg:grid-cols-6">
            <Select v-model="routeFilters.product_line_id">
              <SelectTrigger class="h-9 w-full" data-testid="route-filter-line">
                <SelectValue :placeholder="t('staticIpSupply.routes.filters.productLine')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="ALL_VALUE">{{ t('staticIpSupply.routes.filters.allLines') }}</SelectItem>
                <SelectItem v-for="line in lines" :key="line.id" :value="String(line.id)">
                  {{ lineDisplayName(line) }}
                </SelectItem>
              </SelectContent>
            </Select>

            <Select v-if="canViewConnections" v-model="routeFilters.connection_id">
              <SelectTrigger class="h-9 w-full" data-testid="route-filter-connection">
                <SelectValue :placeholder="t('staticIpSupply.routes.filters.connection')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="ALL_VALUE">{{ t('staticIpSupply.routes.filters.allConnections') }}</SelectItem>
                <SelectItem v-for="conn in sortedConnections" :key="conn.id" :value="String(conn.id)">
                  #{{ conn.id }} {{ conn.name }}
                </SelectItem>
              </SelectContent>
            </Select>

            <Select v-model="routeFilters.country_code">
              <SelectTrigger class="h-9 w-full" data-testid="route-filter-country">
                <SelectValue :placeholder="t('staticIpSupply.routes.filters.country')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="ALL_VALUE">{{ t('staticIpSupply.routes.filters.allCountries') }}</SelectItem>
                <SelectItem v-for="opt in availableCountryOptions" :key="opt.code" :value="opt.code">
                  {{ opt.name }} ({{ opt.code }})
                </SelectItem>
              </SelectContent>
            </Select>

            <Select v-model="routeFilters.route_status">
              <SelectTrigger class="h-9 w-full" data-testid="route-filter-status">
                <SelectValue :placeholder="t('staticIpSupply.routes.filters.status')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="ALL_VALUE">{{ t('staticIpSupply.routes.filters.allStatuses') }}</SelectItem>
                <SelectItem value="active">{{ t('staticIpSupply.routes.status.active') }}</SelectItem>
                <SelectItem value="paused">{{ t('staticIpSupply.routes.status.paused') }}</SelectItem>
                <SelectItem value="circuit_open">{{ t('staticIpSupply.routes.status.circuit_open') }}</SelectItem>
              </SelectContent>
            </Select>

            <div class="flex items-center gap-2 lg:col-span-2">
              <Button type="button" class="h-9" data-testid="route-filter-search-btn" @click="fetchRoutes(1)">
                {{ t('staticIpSupply.routes.filters.search') }}
              </Button>
              <Button type="button" class="h-9" variant="outline" @click="handleRouteFilterReset">
                {{ t('staticIpSupply.routes.filters.reset') }}
              </Button>
            </div>
          </div>
        </div>

        <div class="rounded-xl border border-border bg-card">
          <TableSkeleton v-if="loadingRoutes" :rows="6" :columns="11" />
          <div v-else tabindex="0" role="region" :aria-label="t('staticIpSupply.tabs.routes')" class="overflow-x-auto">
            <Table data-testid="routes-table" class="text-xs [&_th]:px-1.5 [&_td]:px-1.5">
              <TableHeader>
                <TableRow>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.routes.columns.id') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.routes.columns.sku') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.routes.columns.connection') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.routes.columns.upstreamPrice') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.routes.columns.localPrice') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.routes.columns.margin') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.routes.columns.priority') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.routes.columns.stockStatus') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.routes.columns.status') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.routes.columns.circuit') }}</TableHead>
                  <TableHead class="text-right whitespace-nowrap">{{ t('staticIpSupply.routes.columns.actions') }}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow v-if="routes.length === 0">
                  <TableCell colspan="11" class="py-10 text-center text-muted-foreground">
                    {{ t('staticIpSupply.routes.empty') }}
                  </TableCell>
                </TableRow>
                <TableRow
                  v-for="item in routes"
                  :key="item.id"
                  :data-testid="`route-row-${item.id}`"
                >
                  <TableCell class="whitespace-nowrap">
                    <IdCell :value="item.id" />
                  </TableCell>
                  <TableCell>
                    <div
                      class="max-w-[220px] truncate font-medium"
                      :title="routeSpecTooltip(item)"
                    >
                      {{ formatRouteSpec(item) }}
                    </div>
                    <div
                      class="max-w-[220px] truncate text-xs text-muted-foreground"
                      :title="item.renew_spec_key || item.sku_code || ''"
                    >
                      {{ resolveProductLineName(item.product_line_id, item.product_line_code, item.product_line_name) }}
                    </div>
                  </TableCell>
                  <TableCell>
                    <div
                      class="max-w-[165px] truncate font-medium"
                      :title="`#${item.connection_id} ${item.connection_name || '-'}`"
                    >
                      #{{ item.connection_id }} {{ item.connection_name || '-' }}
                    </div>
                    <div class="max-w-[165px] truncate text-xs text-muted-foreground" :title="item.provider_offer_key">
                      {{ formatConnectionProtocol(item.provider_protocol) }}
                    </div>
                  </TableCell>
                  <TableCell class="font-mono text-xs tabular-nums whitespace-nowrap">
                    <div>{{ item.upstream_price }} {{ item.upstream_currency }}</div>
                    <div
                      v-if="item.local_cost !== undefined && item.local_cost !== ''"
                      class="text-[11px] text-muted-foreground"
                      :title="`${t('staticIpSupply.routes.localCostLabel')}: ${item.local_cost}`"
                      :data-testid="`route-local-cost-${item.id}`"
                    >
                      ≈ {{ item.local_cost }}
                    </div>
                  </TableCell>
                  <TableCell class="font-mono text-xs font-medium tabular-nums whitespace-nowrap">
                    <div class="inline-flex items-center gap-1.5">
                      <span>{{ item.local_price }}</span>
                      <Badge
                        v-if="item.pricing_mode === 'fixed'"
                        variant="secondary"
                        class="px-1.5 py-0 font-sans text-[10px] font-normal"
                        :data-testid="`route-pricing-mode-badge-${item.id}`"
                      >
                        {{ t('staticIpSupply.routes.pricingModeFixedTag') }}
                      </Badge>
                    </div>
                  </TableCell>
                  <TableCell
                    class="font-mono text-xs tabular-nums whitespace-nowrap"
                    :data-testid="`route-margin-${item.id}`"
                  >
                    <template v-if="item.margin_amount !== undefined && item.margin_amount !== ''">
                      <div :class="item.negative_margin ? 'font-semibold text-destructive' : ''">
                        {{ item.margin_amount }} ({{ item.margin_percent ?? '0' }}%)
                      </div>
                      <div
                        v-if="item.profit_per_30d !== undefined && item.profit_per_30d !== ''"
                        class="text-[11px]"
                        :class="item.negative_margin ? 'text-destructive/90' : 'text-muted-foreground'"
                        :data-testid="`route-profit-per-30d-${item.id}`"
                      >
                        {{ t('staticIpSupply.repriceDialog.profitPer30d', { amount: item.profit_per_30d }) }}
                      </div>
                      <div
                        v-if="item.negative_margin"
                        class="mt-0.5 inline-flex items-center gap-1 font-sans text-[11px] text-destructive"
                        :data-testid="`route-negative-margin-${item.id}`"
                      >
                        <AlertTriangle class="h-3 w-3 shrink-0" aria-hidden="true" />
                        <span>{{ t('staticIpSupply.routes.negativeMargin') }}</span>
                      </div>
                      <div
                        v-else-if="item.margin_warning"
                        class="mt-0.5 inline-flex items-center gap-1 font-sans text-[11px] text-amber-700 dark:text-amber-300"
                        :data-testid="`route-margin-warning-${item.id}`"
                      >
                        <AlertTriangle class="h-3 w-3 shrink-0" aria-hidden="true" />
                        <span>{{ t('staticIpSupply.repriceDialog.actions.marginWarning') }}</span>
                      </div>
                    </template>
                    <span v-else class="text-muted-foreground">-</span>
                  </TableCell>
                  <TableCell class="whitespace-nowrap">
                    <Badge variant="outline">{{ item.priority }}</Badge>
                  </TableCell>
                  <TableCell class="whitespace-nowrap">
                    <Badge
                      :variant="stockStatusVariant(item.stock_status)"
                      :data-testid="`route-stock-status-badge-${item.id}`"
                    >
                      {{ formatRouteStockBadgeText(item) }}
                    </Badge>
                  </TableCell>
                  <TableCell class="whitespace-nowrap">
                    <Badge
                      :variant="routeStatusVariant(item.route_status)"
                      :data-testid="`route-status-badge-${item.id}`"
                    >
                      {{ routeStatusLabel(item.route_status) }}
                    </Badge>
                  </TableCell>
                  <TableCell>
                    <div class="max-w-[125px] text-xs">
                      <span :class="item.consecutive_failures > 0 ? 'font-medium text-destructive' : 'text-muted-foreground'">
                        {{ t('staticIpSupply.routes.failures', { count: item.consecutive_failures }) }}
                      </span>
                      <div v-if="item.last_failure_code" class="truncate text-muted-foreground" :title="item.last_failure_code">
                        {{ item.last_failure_code }}
                      </div>
                      <div v-if="item.circuit_open_until" class="text-destructive">
                        {{ t('staticIpSupply.routes.circuitUntil', { time: formatDate(item.circuit_open_until) }) }}
                      </div>
                    </div>
                  </TableCell>
                  <TableCell class="text-right whitespace-nowrap">
                    <div class="flex items-center justify-end gap-1">
                      <Button
                        v-if="canEditRoutes"
                        size="sm"
                        variant="outline"
                        class="h-7 px-2 text-xs"
                        :data-testid="`edit-route-btn-${item.id}`"
                        @click="openEditRouteDialog(item)"
                      >
                        {{ t('staticIpSupply.routes.edit') }}
                      </Button>
                      <Button
                        v-if="canResetCircuit && (item.route_status !== 'active' || item.consecutive_failures > 0)"
                        size="sm"
                        variant="secondary"
                        class="h-7 px-2 text-xs"
                        :data-testid="`reset-circuit-btn-${item.id}`"
                        :disabled="resettingRouteId === item.id"
                        @click="handleResetCircuit(item)"
                      >
                        <RotateCcw class="mr-1 h-3 w-3" />
                        {{ resettingRouteId === item.id ? t('staticIpSupply.routes.resetting') : t('staticIpSupply.routes.resetCircuit') }}
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </div>
          <div class="border-t border-border p-3">
            <ListPagination
              :page="routePagination.page"
              :total-page="routePagination.total_page"
              :total="routePagination.total"
              :page-size="routePagination.page_size"
              :page-size-options="pageSizeOptions"
              @change-page="changeRoutePage"
              @change-page-size="changeRoutePageSize"
            />
          </div>
        </div>
      </TabsContent>

      <TabsContent v-if="canViewRenewPlans" value="renew-plans" class="space-y-4">
        <div class="rounded-xl border border-border bg-card p-4">
          <div class="grid grid-cols-1 gap-3 md:grid-cols-2 lg:grid-cols-6">
            <Select v-if="canViewConnections" v-model="renewPlanFilters.connection_id">
              <SelectTrigger class="h-9 w-full" data-testid="renew-plan-filter-connection">
                <SelectValue :placeholder="t('staticIpSupply.renewPlans.filters.connection')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="ALL_VALUE">{{ t('staticIpSupply.renewPlans.filters.allConnections') }}</SelectItem>
                <SelectItem v-for="conn in sortedConnections" :key="conn.id" :value="String(conn.id)">
                  #{{ conn.id }} {{ conn.name }}
                </SelectItem>
              </SelectContent>
            </Select>

            <Select v-model="renewPlanFilters.product_line_id">
              <SelectTrigger class="h-9 w-full" data-testid="renew-plan-filter-line">
                <SelectValue :placeholder="t('staticIpSupply.renewPlans.filters.productLine')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="ALL_VALUE">{{ t('staticIpSupply.renewPlans.filters.allLines') }}</SelectItem>
                <SelectItem v-for="line in lines" :key="line.id" :value="String(line.id)">
                  {{ lineDisplayName(line) }}
                </SelectItem>
              </SelectContent>
            </Select>

            <Select v-model="renewPlanFilters.country_code">
              <SelectTrigger class="h-9 w-full" data-testid="renew-plan-filter-country">
                <SelectValue :placeholder="t('staticIpSupply.renewPlans.filters.country')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="ALL_VALUE">{{ t('staticIpSupply.renewPlans.filters.allCountries') }}</SelectItem>
                <SelectItem v-for="opt in availableCountryOptions" :key="opt.code" :value="opt.code">
                  {{ opt.name }} ({{ opt.code }})
                </SelectItem>
              </SelectContent>
            </Select>

            <Input
              v-model="renewPlanFilters.spec_key"
              type="search"
              autocorrect="off"
              autocapitalize="none"
              spellcheck="false"
              enterkeyhint="search"
              class="h-9"
              data-testid="renew-plan-filter-spec-key"
              :aria-label="t('staticIpSupply.renewPlans.filters.specKeyPlaceholder')"
              :placeholder="t('staticIpSupply.renewPlans.filters.specKeyPlaceholder')"
              @keydown.enter="handleRenewPlanFilterEnter"
            />

            <div class="flex flex-wrap items-center gap-2 lg:col-span-2">
              <Button type="button" class="h-9" data-testid="renew-plan-filter-search-btn" @click="fetchRenewPlans(1)">
                {{ t('staticIpSupply.renewPlans.filters.search') }}
              </Button>
              <Button type="button" class="h-9" variant="outline" @click="handleRenewPlanFilterReset">
                {{ t('staticIpSupply.renewPlans.filters.reset') }}
              </Button>
              <Button
                v-if="canCreateRenewPlans"
                type="button"
                class="h-9 ml-auto"
                data-testid="create-renew-plan-btn"
                @click="openCreateRenewPlanDialog"
              >
                <Plus class="mr-1.5 h-4 w-4" />
                {{ t('staticIpSupply.renewPlans.createBtn') }}
              </Button>
            </div>
          </div>
        </div>

        <div class="rounded-xl border border-border bg-card">
          <TableSkeleton v-if="loadingRenewPlans" :rows="6" :columns="9" />
          <div
            v-else
            tabindex="0"
            role="region"
            :aria-label="t('staticIpSupply.tabs.renewPlans')"
            class="overflow-x-auto"
          >
            <Table data-testid="renew-plans-table" class="text-xs [&_th]:px-2 [&_td]:px-2">
              <TableHeader>
                <TableRow>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.renewPlans.columns.id') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.renewPlans.columns.specKey') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.renewPlans.columns.connection') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.renewPlans.columns.duration') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.renewPlans.columns.upstreamPrice') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.renewPlans.columns.localPrice') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.renewPlans.columns.pricingMode') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.renewPlans.columns.status') }}</TableHead>
                  <TableHead class="whitespace-nowrap">{{ t('staticIpSupply.renewPlans.columns.updatedAt') }}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow v-if="renewPlans.length === 0">
                  <TableCell colspan="9" class="py-10 text-center text-muted-foreground">
                    {{ t('staticIpSupply.renewPlans.empty') }}
                  </TableCell>
                </TableRow>
                <TableRow
                  v-for="plan in renewPlans"
                  :key="plan.id"
                  :data-testid="`renew-plan-row-${plan.id}`"
                >
                  <TableCell class="whitespace-nowrap">
                    <IdCell :value="plan.id" />
                  </TableCell>
                  <TableCell>
                    <div class="max-w-[220px] truncate font-medium" :title="plan.spec_key">
                      {{ formatRenewPlanSpec(plan) }}
                    </div>
                    <div
                      class="max-w-[220px] truncate text-xs text-muted-foreground"
                      :title="plan.spec_key"
                    >
                      {{ resolveProductLineName(plan.product_line_id, plan.product_line_code, plan.product_line_name) }}
                    </div>
                  </TableCell>
                  <TableCell>
                    <div
                      class="max-w-[170px] truncate font-medium"
                      :title="`#${plan.connection_id} ${plan.connection_name || '-'}`"
                    >
                      #{{ plan.connection_id }} {{ plan.connection_name || '-' }}
                    </div>
                    <div
                      class="max-w-[170px] truncate text-xs text-muted-foreground"
                      :title="`${plan.name} (${plan.provider_plan_id})`"
                    >
                      {{ plan.name || plan.provider_plan_id }}
                    </div>
                  </TableCell>
                  <TableCell class="whitespace-nowrap">
                    <Badge variant="outline">
                      {{ t('staticIpSupply.renewPlans.durationDays', { days: plan.duration_days }) }}
                    </Badge>
                  </TableCell>
                  <TableCell class="font-mono whitespace-nowrap">
                    {{ plan.upstream_price }} {{ plan.upstream_currency }}
                  </TableCell>
                  <TableCell class="whitespace-nowrap">
                    <div v-if="canEditRenewPlans" class="flex items-center gap-1.5">
                      <Input
                        v-model="renewPlanPriceDrafts[plan.id]"
                        type="text"
                        inputmode="decimal"
                        class="h-7 w-24 font-mono text-xs"
                        :data-testid="`renew-plan-price-input-${plan.id}`"
                        :disabled="updatingRenewPlanId === plan.id"
                        @keydown.enter="handleRenewPlanPriceEnter($event, plan)"
                      />
                      <span class="text-muted-foreground">{{ plan.currency }}</span>
                      <Button
                        size="sm"
                        variant="outline"
                        class="h-7 px-2 text-xs"
                        :data-testid="`save-renew-plan-price-btn-${plan.id}`"
                        :disabled="updatingRenewPlanId === plan.id"
                        @click="handleSaveRenewPlanPrice(plan)"
                      >
                        {{ updatingRenewPlanId === plan.id ? t('staticIpSupply.renewPlans.saving') : t('staticIpSupply.renewPlans.savePrice') }}
                      </Button>
                    </div>
                    <span v-else class="font-mono font-medium">{{ plan.price_amount }} {{ plan.currency }}</span>
                  </TableCell>
                  <TableCell class="whitespace-nowrap">
                    <div class="flex items-center gap-2">
                      <Switch
                        v-if="canEditRenewPlans"
                        :model-value="plan.auto_pricing"
                        :disabled="updatingRenewPlanId === plan.id"
                        :data-testid="`renew-plan-auto-switch-${plan.id}`"
                        @update:model-value="handleToggleRenewPlanAutoPricing(plan, Boolean($event))"
                      />
                      <Badge
                        :variant="plan.auto_pricing ? 'outline' : 'secondary'"
                        :data-testid="`renew-plan-pricing-badge-${plan.id}`"
                      >
                        {{ plan.auto_pricing ? t('staticIpSupply.renewPlans.autoPricing') : t('staticIpSupply.renewPlans.manualPricing') }}
                      </Badge>
                    </div>
                  </TableCell>
                  <TableCell class="whitespace-nowrap">
                    <div class="flex items-center gap-2">
                      <Switch
                        v-if="canEditRenewPlans"
                        :model-value="plan.is_active"
                        :disabled="updatingRenewPlanId === plan.id"
                        :data-testid="`renew-plan-active-switch-${plan.id}`"
                        @update:model-value="handleToggleRenewPlanActive(plan, Boolean($event))"
                      />
                      <Badge
                        :variant="plan.is_active ? 'default' : 'secondary'"
                        :data-testid="`renew-plan-status-badge-${plan.id}`"
                      >
                        {{ plan.is_active ? t('staticIpSupply.renewPlans.active') : t('staticIpSupply.renewPlans.inactive') }}
                      </Badge>
                    </div>
                  </TableCell>
                  <TableCell class="whitespace-nowrap text-muted-foreground">
                    {{ formatDate(plan.updated_at) || '-' }}
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </div>
          <div class="border-t border-border p-3">
            <ListPagination
              :page="renewPlanPagination.page"
              :total-page="renewPlanPagination.total_page"
              :total="renewPlanPagination.total"
              :page-size="renewPlanPagination.page_size"
              :page-size-options="pageSizeOptions"
              @change-page="changeRenewPlanPage"
              @change-page-size="changeRenewPlanPageSize"
            />
          </div>
        </div>
      </TabsContent>

      <TabsContent value="lines" class="space-y-4">
        <div v-if="canCreateLines" class="flex justify-end">
          <Button data-testid="create-line-btn" @click="openCreateLineDialog">
            <Plus class="mr-1.5 h-4 w-4" />
            {{ t('staticIpSupply.lines.createBtn') }}
          </Button>
        </div>

        <div class="rounded-xl border border-border bg-card">
          <TableSkeleton v-if="loadingLines" :rows="4" :columns="9" />
          <div v-else class="overflow-x-auto">
            <Table data-testid="product-lines-table">
              <TableHeader>
                <TableRow>
                  <TableHead>{{ t('staticIpSupply.lines.columns.id') }}</TableHead>
                  <TableHead>{{ t('staticIpSupply.lines.columns.code') }}</TableHead>
                  <TableHead>{{ t('staticIpSupply.lines.columns.name') }}</TableHead>
                  <TableHead>{{ t('staticIpSupply.lines.columns.category') }}</TableHead>
                  <TableHead>{{ t('staticIpSupply.lines.columns.productId') }}</TableHead>
                  <TableHead>{{ t('staticIpSupply.lines.columns.affiliate') }}</TableHead>
                  <TableHead>{{ t('staticIpSupply.lines.columns.sortOrder') }}</TableHead>
                  <TableHead>{{ t('staticIpSupply.lines.columns.status') }}</TableHead>
                  <TableHead class="text-right">{{ t('staticIpSupply.lines.columns.actions') }}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow v-if="lines.length === 0">
                  <TableCell colspan="9" class="py-10 text-center text-muted-foreground">
                    {{ t('staticIpSupply.lines.empty') }}
                  </TableCell>
                </TableRow>
                <TableRow v-for="line in lines" :key="line.id" :data-testid="`product-line-row-${line.id}`">
                  <TableCell><IdCell :value="line.id" /></TableCell>
                  <TableCell class="font-mono text-sm">{{ line.code }}</TableCell>
                  <TableCell class="font-medium">{{ lineDisplayName(line) }}</TableCell>
                  <TableCell>
                    <Badge variant="outline">
                      {{ t(`staticIpSupply.lines.categories.${line.proxy_category}`) }}
                    </Badge>
                  </TableCell>
                  <TableCell class="font-mono text-sm">#{{ line.local_product_id }}</TableCell>
                  <TableCell class="whitespace-nowrap">
                    <span
                      class="inline-flex items-center rounded-full border px-2 py-0.5 text-xs font-medium"
                      :class="lineAffiliateBadgeClass(line)"
                      :data-testid="`line-affiliate-badge-${line.id}`"
                    >
                      {{ lineAffiliateBadgeText(line) }}
                    </span>
                  </TableCell>
                  <TableCell>{{ line.sort_order }}</TableCell>
                  <TableCell>
                    <Badge :variant="line.status === 'active' ? 'default' : 'secondary'">
                      {{ t(`staticIpSupply.lines.status.${line.status}`) }}
                    </Badge>
                  </TableCell>
                  <TableCell class="text-right">
                    <Button
                      v-if="canEditLines"
                      size="sm"
                      variant="outline"
                      :data-testid="`edit-line-btn-${line.id}`"
                      @click="openEditLineDialog(line)"
                    >
                      {{ t('staticIpSupply.lines.editBtn') }}
                    </Button>
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </div>
        </div>
      </TabsContent>

      <TabsContent v-if="canViewHotCountries" value="hot-countries">
        <Card>
          <CardHeader>
            <CardTitle>{{ t('staticIpSupply.hotCountries.title') }}</CardTitle>
            <CardDescription>{{ t('staticIpSupply.hotCountries.description') }}</CardDescription>
          </CardHeader>
          <CardContent class="space-y-5">
            <div class="space-y-2">
              <div class="text-sm font-medium">{{ t('staticIpSupply.hotCountries.selectedLabel') }}</div>
              <div
                v-if="hotCountriesList.length === 0"
                class="rounded-lg border border-dashed border-border px-3 py-4 text-xs text-muted-foreground"
              >
                {{ t('staticIpSupply.hotCountries.emptySelected') }}
              </div>
              <ol
                v-else
                role="list"
                class="flex flex-wrap gap-2"
                data-testid="hot-countries-selected-list"
              >
                <li
                  v-for="(code, index) in hotCountriesList"
                  :key="code"
                  class="inline-flex items-center gap-1 rounded-lg border border-border bg-muted/40 py-1 pl-2.5 pr-1 text-xs font-medium text-foreground"
                  :data-testid="`hot-country-chip-${code}`"
                >
                  <span class="tabular-nums text-muted-foreground">{{ index + 1 }}.</span>
                  <span>{{ countryDisplayName(code) }}</span>
                  <span class="font-mono text-[11px] text-muted-foreground">({{ code }})</span>
                  <span class="ml-1 inline-flex items-center gap-0.5">
                    <button
                      type="button"
                      class="inline-flex h-6 w-6 items-center justify-center rounded hover:bg-muted disabled:opacity-40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                      :disabled="index === 0"
                      :aria-label="t('staticIpSupply.hotCountries.moveLeft', { country: countryDisplayName(code) })"
                      :data-testid="`hot-country-move-left-${code}`"
                      @click="moveHotCountry(index, -1)"
                    >
                      <ChevronLeft class="h-3.5 w-3.5" aria-hidden="true" />
                    </button>
                    <button
                      type="button"
                      class="inline-flex h-6 w-6 items-center justify-center rounded hover:bg-muted disabled:opacity-40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                      :disabled="index === hotCountriesList.length - 1"
                      :aria-label="t('staticIpSupply.hotCountries.moveRight', { country: countryDisplayName(code) })"
                      :data-testid="`hot-country-move-right-${code}`"
                      @click="moveHotCountry(index, 1)"
                    >
                      <ChevronRight class="h-3.5 w-3.5" aria-hidden="true" />
                    </button>
                    <button
                      type="button"
                      class="inline-flex h-6 w-6 items-center justify-center rounded text-muted-foreground hover:bg-destructive/10 hover:text-destructive focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                      :aria-label="t('staticIpSupply.hotCountries.remove', { country: countryDisplayName(code) })"
                      :data-testid="`hot-country-remove-${code}`"
                      @click="removeHotCountry(code)"
                    >
                      <X class="h-3.5 w-3.5" aria-hidden="true" />
                    </button>
                  </span>
                </li>
              </ol>
              <p v-if="hotCountriesList.length > 0" class="font-mono text-[11px] text-muted-foreground">
                {{ t('staticIpSupply.hotCountries.codeSummary', { codes: hotCountriesList.join(', ') }) }}
              </p>
            </div>

            <div class="space-y-2">
              <Label for="hot-country-search-input">{{ t('staticIpSupply.hotCountries.searchLabel') }}</Label>
              <div class="flex flex-wrap items-center gap-2">
                <Input
                  id="hot-country-search-input"
                  v-model="hotCountrySearch"
                  type="search"
                  autocorrect="off"
                  autocapitalize="none"
                  spellcheck="false"
                  enterkeyhint="done"
                  class="h-9 max-w-md flex-1"
                  data-testid="hot-countries-input"
                  :placeholder="t('staticIpSupply.hotCountries.searchPlaceholder')"
                  @keydown.enter="handleHotCountrySearchEnter"
                />
                <Button
                  type="button"
                  variant="outline"
                  class="h-9"
                  data-testid="hot-country-add-btn"
                  :disabled="!hotCountrySearch.trim()"
                  @click="handleAddHotCountryInput"
                >
                  <Plus class="mr-1 h-4 w-4" aria-hidden="true" />
                  {{ t('staticIpSupply.hotCountries.addBtn') }}
                </Button>
              </div>
              <div
                v-if="hotCountrySearch.trim() && filteredHotCountryOptions.length === 0"
                class="text-xs text-muted-foreground"
              >
                {{ t('staticIpSupply.hotCountries.noMatchingCountries') }}
              </div>
              <div v-else-if="filteredHotCountryOptions.length > 0" class="flex flex-wrap gap-1.5 pt-1">
                <Button
                  v-for="opt in filteredHotCountryOptions"
                  :key="opt.code"
                  type="button"
                  size="sm"
                  variant="ghost"
                  class="h-7 border border-dashed border-border px-2 text-xs"
                  :data-testid="`hot-country-option-${opt.code}`"
                  @click="addHotCountryCode(opt.code)"
                >
                  <Plus class="mr-1 h-3 w-3 text-muted-foreground" aria-hidden="true" />
                  {{ opt.name }} · {{ opt.code }}
                </Button>
              </div>
            </div>

            <div class="space-y-2">
              <div class="text-xs font-medium text-muted-foreground">{{ t('staticIpSupply.hotCountries.quickAdd') }}</div>
              <div class="flex flex-wrap gap-2">
                <Button
                  v-for="code in PRESET_COUNTRIES"
                  :key="code"
                  type="button"
                  size="sm"
                  :variant="hotCountriesList.includes(code) ? 'default' : 'outline'"
                  :data-testid="`hot-country-preset-${code}`"
                  @click="togglePresetCountry(code)"
                >
                  {{ countryDisplayName(code) }} · {{ code }}
                </Button>
              </div>
            </div>

            <div>
              <Button
                v-if="canManageHotCountries"
                type="button"
                data-testid="save-hot-countries-btn"
                :disabled="savingHotCountries"
                @click="handleSaveHotCountries"
              >
                {{ savingHotCountries ? t('staticIpSupply.hotCountries.saving') : t('staticIpSupply.hotCountries.save') }}
              </Button>
            </div>
          </CardContent>
        </Card>
      </TabsContent>
    </Tabs>

    <Dialog v-model:open="repriceDialogOpen">
      <DialogScrollContent class="max-w-5xl" data-testid="reprice-preview-dialog">
        <DialogHeader>
          <DialogTitle>
            {{ t('staticIpSupply.repriceDialog.title', { name: repricePreview?.connection_name || `#${repricePreview?.connection_id ?? ''}` }) }}
          </DialogTitle>
          <p v-if="repricePreview" class="text-xs text-muted-foreground" data-testid="reprice-preview-meta">
            {{
              t('staticIpSupply.repriceDialog.meta', {
                rate: repricePreview.exchange_rate,
                markup: repricePreview.price_markup_percent,
                rounding: t(getPriceRoundingModeLabelKey(repricePreview.price_rounding_mode)),
                minMargin: repricePreview.min_margin_percent,
              })
            }}<template v-if="repricePreviewMinProfit"> · {{
              t('staticIpSupply.repriceDialog.metaMinProfitPer30d', { amount: repricePreviewMinProfit })
            }}</template><template v-if="repricePreviewDiscountsSummary"> · {{
              t('staticIpSupply.repriceDialog.metaDurationDiscounts', { discounts: repricePreviewDiscountsSummary })
            }}</template>
          </p>
        </DialogHeader>

        <div v-if="repricePreview" class="space-y-5">
          <div class="grid grid-cols-2 gap-3 md:grid-cols-4">
            <div class="rounded-lg border border-border bg-muted/30 p-3">
              <div class="text-xs text-muted-foreground">{{ t('staticIpSupply.repriceDialog.summary.primaryCount') }}</div>
              <div class="mt-1 text-xl font-semibold">{{ repricePreview.summary.primary_item_count }}</div>
              <div class="text-xs text-muted-foreground">
                {{ t('staticIpSupply.repriceDialog.summary.primaryChanged', { count: repricePreview.summary.primary_price_changed }) }}
              </div>
            </div>
            <div class="rounded-lg border border-border bg-muted/30 p-3">
              <div class="text-xs text-muted-foreground">{{ t('staticIpSupply.repriceDialog.summary.renewPlanCount') }}</div>
              <div class="mt-1 text-xl font-semibold">{{ repricePreview.summary.renew_plan_count }}</div>
              <div class="text-xs text-muted-foreground">
                {{ t('staticIpSupply.repriceDialog.summary.renewPlanChanged', { count: repricePreview.summary.renew_plan_price_changed }) }}
              </div>
            </div>
            <div class="rounded-lg border border-border bg-muted/30 p-3">
              <div class="text-xs text-muted-foreground">{{ t('staticIpSupply.repriceDialog.summary.backupCount') }}</div>
              <div class="mt-1 text-xl font-semibold">{{ repricePreview.summary.backup_margin_item_count }}</div>
              <div class="text-xs text-muted-foreground">
                {{ t('staticIpSupply.repriceDialog.summary.marginWarnings', { count: repricePreview.summary.margin_warning_count }) }}
              </div>
            </div>
            <div
              class="rounded-lg border p-3"
              :class="repricePreview.summary.will_pause_count > 0 ? 'border-destructive/50 bg-destructive/10' : 'border-border bg-muted/30'"
            >
              <div class="text-xs text-muted-foreground">{{ t('staticIpSupply.repriceDialog.summary.willPauseCount') }}</div>
              <div
                class="mt-1 text-xl font-semibold"
                :class="repricePreview.summary.will_pause_count > 0 ? 'text-destructive' : ''"
              >
                {{ repricePreview.summary.will_pause_count }}
              </div>
              <div class="text-xs text-muted-foreground">
                {{ repricePreview.summary.will_pause_count > 0 ? t('staticIpSupply.repriceDialog.actions.willPause') : t('staticIpSupply.repriceDialog.summary.noPauseHint') }}
              </div>
            </div>
          </div>

          <div class="space-y-2 rounded-lg border border-border p-3" data-testid="reprice-primary-section">
            <div class="flex items-center justify-between">
              <h3 class="text-sm font-semibold">
                {{ t('staticIpSupply.repriceDialog.primarySectionTitle') }}
              </h3>
              <Badge variant="default">{{ repricePreview.primary_items.length }}</Badge>
            </div>
            <div v-if="repricePreview.primary_items.length === 0" class="py-4 text-center text-xs text-muted-foreground">
              {{ t('staticIpSupply.repriceDialog.primaryEmpty') }}
            </div>
            <div v-else class="max-h-64 overflow-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{{ t('staticIpSupply.repriceDialog.columns.sku') }}</TableHead>
                    <TableHead>{{ t('staticIpSupply.repriceDialog.columns.priority') }}</TableHead>
                    <TableHead>{{ t('staticIpSupply.repriceDialog.columns.upstreamCost') }}</TableHead>
                    <TableHead>{{ t('staticIpSupply.repriceDialog.columns.priceDelta') }}</TableHead>
                    <TableHead>{{ t('staticIpSupply.repriceDialog.columns.margin') }}</TableHead>
                    <TableHead>{{ t('staticIpSupply.repriceDialog.columns.renewPlans') }}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <TableRow v-for="item in repricePreview.primary_items" :key="item.route_id">
                    <TableCell>
                      <div class="font-medium" :title="item.sku_code">{{ formatRouteSpec(item) }}</div>
                      <div class="text-xs text-muted-foreground" :title="item.renew_spec_key || item.sku_code">
                        {{ resolveProductLineName(item.product_line_id, item.product_line_code, item.product_line_name) }}
                      </div>
                    </TableCell>
                    <TableCell><Badge variant="outline">{{ item.priority }}</Badge></TableCell>
                    <TableCell class="font-mono text-xs">
                      {{ item.upstream_price }} {{ item.upstream_currency }} / {{ item.local_cost }}
                    </TableCell>
                    <TableCell class="font-mono text-xs">
                      <div class="flex flex-wrap items-center gap-1.5">
                        <span>
                          <span class="text-muted-foreground">{{ item.old_local_price }}</span>
                          <span class="mx-1">→</span>
                          <span :class="item.price_changed ? 'font-semibold text-primary' : ''">
                            {{ item.new_local_price }}
                          </span>
                        </span>
                        <Badge
                          v-if="isActiveStaticIPDiscountRate(item.discount_rate)"
                          variant="secondary"
                          class="font-sans text-[11px]"
                          data-testid="reprice-primary-discount-badge"
                        >
                          {{ t('staticIpSupply.repriceDialog.discountBadge', { rate: formatStaticIPDiscountRate(item.discount_rate) }) }}
                        </Badge>
                      </div>
                    </TableCell>
                    <TableCell class="font-mono text-xs">
                      <div>{{ item.margin_amount }} ({{ item.margin_percent }}%)</div>
                      <div
                        v-if="item.profit_per_30d !== undefined && item.profit_per_30d !== ''"
                        class="text-[11px] text-muted-foreground"
                        data-testid="reprice-primary-profit-per-30d"
                      >
                        {{ t('staticIpSupply.repriceDialog.profitPer30d', { amount: item.profit_per_30d }) }}
                      </div>
                      <div
                        v-if="item.margin_warning"
                        class="mt-0.5 inline-flex items-center gap-1 font-sans text-[11px] text-amber-700 dark:text-amber-300"
                        data-testid="reprice-primary-margin-warning"
                      >
                        <AlertTriangle class="h-3 w-3 shrink-0" aria-hidden="true" />
                        <span>{{ t('staticIpSupply.repriceDialog.actions.marginWarning') }}</span>
                      </div>
                    </TableCell>
                    <TableCell class="text-xs">
                      <div v-if="item.renew_plans.length === 0" class="text-muted-foreground">-</div>
                      <div v-for="plan in item.renew_plans" :key="plan.renew_plan_id" class="font-mono">
                        {{ t('staticIpSupply.renewPlans.durationDays', { days: plan.duration_days }) }}: {{ plan.old_price }} → {{ plan.new_price }}
                      </div>
                    </TableCell>
                  </TableRow>
                </TableBody>
              </Table>
            </div>
          </div>

          <div class="space-y-2 rounded-lg border border-border p-3" data-testid="reprice-backup-section">
            <div class="flex items-center justify-between">
              <h3 class="flex items-center gap-1.5 text-sm font-semibold">
                <AlertTriangle v-if="repricePreview.summary.will_pause_count > 0" class="h-4 w-4 text-destructive" />
                {{ t('staticIpSupply.repriceDialog.backupSectionTitle') }}
              </h3>
              <Badge :variant="repricePreview.summary.will_pause_count > 0 ? 'destructive' : 'secondary'">
                {{ repricePreview.backup_margin_items.length }}
              </Badge>
            </div>
            <div v-if="repricePreview.backup_margin_items.length === 0" class="py-4 text-center text-xs text-muted-foreground">
              {{ t('staticIpSupply.repriceDialog.backupEmpty') }}
            </div>
            <div v-else class="max-h-64 overflow-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{{ t('staticIpSupply.repriceDialog.columns.sku') }}</TableHead>
                    <TableHead>{{ t('staticIpSupply.repriceDialog.columns.impactType') }}</TableHead>
                    <TableHead>{{ t('staticIpSupply.repriceDialog.columns.upstreamCost') }}</TableHead>
                    <TableHead>{{ t('staticIpSupply.repriceDialog.columns.retailPreserved') }}</TableHead>
                    <TableHead>{{ t('staticIpSupply.repriceDialog.columns.margin') }}</TableHead>
                    <TableHead>{{ t('staticIpSupply.repriceDialog.columns.action') }}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <TableRow
                    v-for="item in repricePreview.backup_margin_items"
                    :key="item.route_id"
                    :class="item.will_pause ? 'bg-destructive/5' : ''"
                  >
                    <TableCell>
                      <div class="font-medium" :title="item.sku_code">{{ formatRouteSpec(item) }}</div>
                      <div class="text-xs text-muted-foreground" :title="item.renew_spec_key || item.sku_code">
                        {{ resolveProductLineName(item.product_line_id, item.product_line_code, item.product_line_name) }} · P{{ item.priority }}
                      </div>
                    </TableCell>
                    <TableCell>
                      <Badge variant="outline">
                        {{ t(`staticIpSupply.repriceDialog.impactTypes.${item.impact_type}`) }}
                      </Badge>
                    </TableCell>
                    <TableCell class="font-mono text-xs">
                      {{ item.upstream_price }} {{ item.upstream_currency }} / {{ item.local_cost }}
                    </TableCell>
                    <TableCell class="font-mono text-xs font-medium">
                      {{ item.local_retail_price }}
                    </TableCell>
                    <TableCell class="font-mono text-xs" :class="item.negative_margin ? 'font-semibold text-destructive' : ''">
                      <div>{{ item.margin_amount }} ({{ item.margin_percent }}%)</div>
                      <div
                        v-if="item.profit_per_30d !== undefined && item.profit_per_30d !== ''"
                        class="text-[11px]"
                        :class="item.negative_margin ? 'text-destructive/90' : 'text-muted-foreground'"
                        data-testid="reprice-backup-profit-per-30d"
                      >
                        {{ t('staticIpSupply.repriceDialog.profitPer30d', { amount: item.profit_per_30d }) }}
                      </div>
                    </TableCell>
                    <TableCell>
                      <Badge v-if="item.will_pause" variant="destructive" class="inline-flex items-center gap-1">
                        <AlertTriangle class="h-3 w-3 shrink-0" aria-hidden="true" />
                        <span>{{ t('staticIpSupply.repriceDialog.actions.willPause') }}</span>
                      </Badge>
                      <Badge v-else-if="item.negative_margin" variant="secondary">
                        {{ t('staticIpSupply.repriceDialog.actions.alreadyPaused') }}
                      </Badge>
                      <Badge v-else-if="item.margin_warning" variant="secondary" class="inline-flex items-center gap-1">
                        <AlertTriangle class="h-3 w-3 shrink-0" aria-hidden="true" />
                        <span>{{ t('staticIpSupply.repriceDialog.actions.marginWarning') }}</span>
                      </Badge>
                      <Badge v-else variant="outline">
                        {{ t('staticIpSupply.repriceDialog.actions.healthy') }}
                      </Badge>
                    </TableCell>
                  </TableRow>
                </TableBody>
              </Table>
            </div>
          </div>
        </div>

        <DialogFooter class="gap-2">
          <Button variant="outline" @click="repriceDialogOpen = false">
            {{ t('staticIpSupply.repriceDialog.cancel') }}
          </Button>
          <Button
            v-if="canApplyReprice"
            data-testid="confirm-apply-reprice-btn"
            :disabled="applyingReprice"
            @click="handleApplyReprice"
          >
            {{ applyingReprice ? t('staticIpSupply.repriceDialog.applying') : t('staticIpSupply.repriceDialog.confirmApply') }}
          </Button>
        </DialogFooter>
      </DialogScrollContent>
    </Dialog>

    <Dialog v-model:open="syncDialogOpen">
      <DialogScrollContent class="max-w-lg" data-testid="sync-offers-dialog">
        <DialogHeader>
          <DialogTitle>{{ t('staticIpSupply.syncDialog.title') }}</DialogTitle>
        </DialogHeader>
        <div class="space-y-4">
          <div class="space-y-1.5">
            <Label>{{ t('staticIpSupply.syncDialog.connection') }}</Label>
            <Select v-if="canViewConnections" v-model="syncForm.connection_id">
              <SelectTrigger class="h-9 w-full">
                <SelectValue :placeholder="t('staticIpSupply.syncDialog.connectionPlaceholder')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem v-for="conn in sortedConnections" :key="conn.id" :value="String(conn.id)">
                  #{{ conn.id }} {{ conn.name }} ({{ formatConnectionProtocol(conn.protocol || 'dujiao-next') }})
                </SelectItem>
              </SelectContent>
            </Select>
            <Input
              v-else
              v-model="syncForm.connection_id"
              type="number"
              min="1"
              class="h-9"
              :placeholder="t('staticIpSupply.syncDialog.connectionPlaceholder')"
            />
          </div>
          <div
            v-if="selectedSyncProxyCheapScope"
            data-testid="sync-proxy-cheap-summary"
            class="space-y-1.5 rounded-lg border border-sky-200 bg-sky-50/70 p-3 text-xs text-sky-950 dark:border-sky-800 dark:bg-sky-950/40 dark:text-sky-100"
          >
            <div class="font-medium">{{ t('staticIpSupply.syncDialog.proxyCheapScopeTitle') }}</div>
            <div class="flex flex-wrap gap-x-3 gap-y-1 text-sky-900/90 dark:text-sky-200">
              <span>{{ t('staticIpSupply.syncDialog.proxyCheapScopeServices', { count: selectedSyncProxyCheapScope.services.length }) }}</span>
              <span>
                {{
                  selectedSyncProxyCheapScope.countries && selectedSyncProxyCheapScope.countries.length > 0
                    ? t('staticIpSupply.syncDialog.proxyCheapScopeCountriesList', { countries: formatCountryCodeList(selectedSyncProxyCheapScope.countries) })
                    : t('staticIpSupply.syncDialog.proxyCheapScopeCountriesAll')
                }}
              </span>
              <span>
                {{
                  selectedSyncProxyCheapScope.location_granularity === 'city'
                    ? t('staticIpSupply.syncDialog.proxyCheapScopeGranularityCity', { countries: formatCountryCodeList(selectedSyncProxyCheapScope.city_countries) })
                    : t('staticIpSupply.syncDialog.proxyCheapScopeGranularityCountry')
                }}
              </span>
              <span>{{ t('staticIpSupply.syncDialog.proxyCheapScopePeriods', { periods: selectedSyncProxyCheapScope.periods_months.join(' / ') }) }}</span>
              <span v-if="selectedSyncProxyCheapScope.coupon_code">
                {{ t('staticIpSupply.syncDialog.proxyCheapScopeCoupon', { code: selectedSyncProxyCheapScope.coupon_code }) }}
              </span>
            </div>
            <p class="leading-relaxed text-sky-900/80 dark:text-sky-200/80">
              {{ t('staticIpSupply.syncDialog.proxyCheapLatencyTip') }}
            </p>
          </div>
          <div class="space-y-1.5">
            <Label>{{ t('staticIpSupply.syncDialog.productLine') }}</Label>
            <Select v-model="syncForm.product_line_id">
              <SelectTrigger class="h-9 w-full">
                <SelectValue :placeholder="t('staticIpSupply.syncDialog.allActiveLines')" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem :value="ALL_VALUE">{{ t('staticIpSupply.syncDialog.allActiveLines') }}</SelectItem>
                <SelectItem v-for="line in lines" :key="line.id" :value="String(line.id)">
                  {{ lineDisplayName(line) }}
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="grid grid-cols-2 gap-3">
            <div class="space-y-1.5">
              <Label>{{ t('staticIpSupply.syncDialog.defaultPriority') }}</Label>
              <Input v-model.number="syncForm.default_priority" type="number" class="h-9" />
            </div>
            <div class="space-y-1.5">
              <Label>{{ t('staticIpSupply.syncDialog.pricingMode') }}</Label>
              <Select v-model="syncForm.pricing_mode">
                <SelectTrigger class="h-9 w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="auto">{{ t('staticIpSupply.syncDialog.pricingModeAuto') }}</SelectItem>
                  <SelectItem value="fixed">{{ t('staticIpSupply.syncDialog.pricingModeFixed') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>
        </div>
        <DialogFooter class="gap-2">
          <Button variant="outline" @click="syncDialogOpen = false">
            {{ t('staticIpSupply.syncDialog.cancel') }}
          </Button>
          <Button data-testid="confirm-sync-offers-btn" :disabled="syncingOffers" @click="handleSyncOffers">
            {{ syncingOffers ? t('staticIpSupply.syncDialog.syncing') : t('staticIpSupply.syncDialog.confirm') }}
          </Button>
        </DialogFooter>
      </DialogScrollContent>
    </Dialog>

    <Dialog v-model:open="routeDialogOpen">
      <DialogScrollContent class="max-w-lg" data-testid="edit-route-dialog">
        <DialogHeader>
          <DialogTitle>{{ t('staticIpSupply.routes.editDialog.title', { id: editingRouteId ?? '' }) }}</DialogTitle>
        </DialogHeader>
        <div class="space-y-4">
          <div
            v-if="editingRoute"
            class="space-y-2 rounded-lg border border-border bg-muted/30 p-3 text-xs"
            data-testid="edit-route-summary"
          >
            <div class="font-medium text-foreground">{{ formatRouteSpec(editingRoute) }}</div>
            <div class="flex flex-wrap gap-x-4 gap-y-1 text-muted-foreground">
              <span>
                {{ t('staticIpSupply.routes.editDialog.productLine') }}:
                <span class="text-foreground">
                  {{ resolveProductLineName(editingRoute.product_line_id, editingRoute.product_line_code, editingRoute.product_line_name) }}
                </span>
              </span>
              <span>
                {{ t('staticIpSupply.routes.editDialog.connection') }}:
                <span class="text-foreground">
                  #{{ editingRoute.connection_id }} {{ editingRoute.connection_name || '-' }}
                </span>
              </span>
            </div>
            <div class="space-y-0.5 border-t border-border/60 pt-2 font-mono text-[11px] text-muted-foreground">
              <div class="break-all">
                {{ t('staticIpSupply.routes.editDialog.skuCode') }}: {{ editingRoute.sku_code || `SKU #${editingRoute.local_sku_id}` }}
              </div>
              <div v-if="editingRoute.provider_offer_key" class="break-all">
                {{ t('staticIpSupply.routes.editDialog.offerKey') }}: {{ editingRoute.provider_offer_key }}
              </div>
              <div v-if="editingRoute.renew_spec_key" class="break-all">
                {{ t('staticIpSupply.routes.editDialog.renewSpecKey') }}: {{ editingRoute.renew_spec_key }}
              </div>
            </div>
          </div>

          <div class="space-y-1.5">
            <Label>{{ t('staticIpSupply.routes.editDialog.priority') }}</Label>
            <Input v-model.number="routeEditForm.priority" type="number" class="h-9" />
          </div>
          <div class="space-y-1.5">
            <Label>{{ t('staticIpSupply.routes.editDialog.status') }}</Label>
            <Select v-model="routeEditForm.route_status">
              <SelectTrigger class="h-9 w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="active">{{ t('staticIpSupply.routes.status.active') }}</SelectItem>
                <SelectItem value="paused">{{ t('staticIpSupply.routes.status.paused') }}</SelectItem>
                <SelectItem value="circuit_open">{{ t('staticIpSupply.routes.status.circuit_open') }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="grid grid-cols-2 gap-3">
            <div class="space-y-1.5">
              <Label>{{ t('staticIpSupply.routes.editDialog.upstreamPrice') }}</Label>
              <Input v-model="routeEditForm.upstream_price" class="h-9" />
            </div>
            <div class="space-y-1.5">
              <Label>{{ t('staticIpSupply.routes.editDialog.upstreamCurrency') }}</Label>
              <Input v-model="routeEditForm.upstream_currency" class="h-9" />
            </div>
          </div>
          <div class="space-y-1.5">
            <div class="grid grid-cols-2 gap-3">
              <div class="space-y-1.5">
                <Label>{{ t('staticIpSupply.routes.editDialog.pricingMode') }}</Label>
                <Select v-model="routeEditForm.pricing_mode">
                  <SelectTrigger class="h-9 w-full" data-testid="edit-route-pricing-mode">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="auto">{{ t('staticIpSupply.routes.editDialog.pricingModeAuto') }}</SelectItem>
                    <SelectItem value="fixed">{{ t('staticIpSupply.routes.editDialog.pricingModeFixed') }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div class="space-y-1.5">
                <Label>{{ t('staticIpSupply.routes.editDialog.localPrice') }}</Label>
                <Input
                  :model-value="routeEditForm.local_price"
                  class="h-9"
                  data-testid="edit-route-local-price"
                  @update:model-value="handleLocalPriceInput"
                />
              </div>
            </div>
            <p class="text-xs text-muted-foreground">
              {{ t('staticIpSupply.routes.editDialog.localPriceHint') }}
            </p>
          </div>
          <div class="space-y-1.5">
            <Label>{{ t('staticIpSupply.routes.editDialog.stockStatus') }}</Label>
            <Select v-model="routeEditForm.stock_status">
              <SelectTrigger class="h-9 w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="in_stock">{{ t('staticIpSupply.routes.stockStatus.in_stock') }}</SelectItem>
                <SelectItem value="low_stock">{{ t('staticIpSupply.routes.stockStatus.low_stock') }}</SelectItem>
                <SelectItem value="out_of_stock">{{ t('staticIpSupply.routes.stockStatus.out_of_stock') }}</SelectItem>
                <SelectItem value="unknown">{{ t('staticIpSupply.routes.stockStatus.unknown') }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
        <DialogFooter class="gap-2">
          <Button variant="outline" @click="routeDialogOpen = false">
            {{ t('staticIpSupply.routes.editDialog.cancel') }}
          </Button>
          <Button data-testid="save-route-btn" :disabled="savingRoute" @click="handleSaveRoute">
            {{ savingRoute ? t('staticIpSupply.routes.editDialog.saving') : t('staticIpSupply.routes.editDialog.save') }}
          </Button>
        </DialogFooter>
      </DialogScrollContent>
    </Dialog>

    <Dialog v-model:open="lineDialogOpen">
      <DialogScrollContent class="max-w-2xl" data-testid="product-line-dialog">
        <DialogHeader>
          <DialogTitle>
            {{ editingLineId ? t('staticIpSupply.lines.dialog.editTitle', { id: editingLineId }) : t('staticIpSupply.lines.dialog.createTitle') }}
          </DialogTitle>
        </DialogHeader>
        <form class="space-y-4" novalidate @submit.prevent="handleSaveLine">
          <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
            <div class="space-y-1.5">
              <Label for="line-code">{{ t('staticIpSupply.lines.dialog.code') }}</Label>
              <Input
                id="line-code"
                v-model="lineForm.code"
                name="code"
                autocorrect="off"
                autocapitalize="none"
                spellcheck="false"
                :disabled="Boolean(editingLineId)"
                :placeholder="t('staticIpSupply.lines.dialog.codePlaceholder')"
                class="h-9"
                data-testid="line-code-input"
              />
            </div>
            <div class="space-y-1.5">
              <Label for="line-category">{{ t('staticIpSupply.lines.dialog.category') }}</Label>
              <Select v-model="lineForm.proxy_category">
                <SelectTrigger id="line-category" class="h-9 w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="residential">{{ t('staticIpSupply.lines.categories.residential') }}</SelectItem>
                  <SelectItem value="datacenter">{{ t('staticIpSupply.lines.categories.datacenter') }}</SelectItem>
                  <SelectItem value="mobile">{{ t('staticIpSupply.lines.categories.mobile') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
            <div class="space-y-1.5">
              <Label for="line-status">{{ t('staticIpSupply.lines.dialog.status') }}</Label>
              <Select v-model="lineForm.status">
                <SelectTrigger id="line-status" class="h-9 w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="active">{{ t('staticIpSupply.lines.status.active') }}</SelectItem>
                  <SelectItem value="disabled">{{ t('staticIpSupply.lines.status.disabled') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div class="space-y-1.5">
              <Label for="line-sort-order">{{ t('staticIpSupply.lines.dialog.sortOrder') }}</Label>
              <Input id="line-sort-order" v-model.number="lineForm.sort_order" name="sort_order" type="number" class="h-9" />
            </div>
          </div>

          <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
            <div class="space-y-1.5">
              <Label for="line-affiliate-mode">{{ t('staticIpSupply.lines.dialog.affiliateMode') }}</Label>
              <Select v-model="lineForm.affiliate_mode">
                <SelectTrigger
                  id="line-affiliate-mode"
                  class="h-9 w-full"
                  data-testid="line-affiliate-mode-select"
                >
                  <SelectValue :placeholder="t('staticIpSupply.lines.dialog.affiliateModeInherit')" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="inherit">{{ t('staticIpSupply.lines.dialog.affiliateModeInherit') }}</SelectItem>
                  <SelectItem value="disabled">{{ t('staticIpSupply.lines.dialog.affiliateModeDisabled') }}</SelectItem>
                  <SelectItem value="custom">{{ t('staticIpSupply.lines.dialog.affiliateModeCustom') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div v-if="lineForm.affiliate_mode === 'custom'" class="space-y-1.5">
              <Label for="line-affiliate-rate">
                {{ t('staticIpSupply.lines.dialog.affiliateRate') }}
                <span class="text-destructive" aria-hidden="true">*</span>
              </Label>
              <Input
                id="line-affiliate-rate"
                v-model="lineForm.affiliate_rate_percent"
                name="affiliate_rate_percent"
                type="number"
                inputmode="decimal"
                min="0.01"
                max="100"
                step="0.01"
                required
                class="h-9 tabular-nums"
                data-testid="line-affiliate-rate-input"
                :placeholder="t('staticIpSupply.lines.dialog.affiliateRatePlaceholder')"
                :aria-invalid="lineAffiliateRateError ? 'true' : undefined"
                :aria-describedby="lineAffiliateRateError ? 'line-affiliate-rate-error line-affiliate-rate-hint' : 'line-affiliate-rate-hint'"
                @input="clearLineAffiliateRateError"
                @blur="validateLineAffiliateRateOnBlur"
              />
              <p
                v-if="lineAffiliateRateError"
                id="line-affiliate-rate-error"
                role="alert"
                aria-live="polite"
                class="text-xs text-destructive"
                data-testid="line-affiliate-rate-error"
              >
                {{ lineAffiliateRateError }}
              </p>
              <p id="line-affiliate-rate-hint" class="text-xs text-muted-foreground">
                {{ t('staticIpSupply.lines.dialog.affiliateRateHint') }}
              </p>
            </div>
          </div>

          <div class="grid grid-cols-1 gap-3 md:grid-cols-3">
            <div class="space-y-1.5">
              <Label for="line-name-zh-cn">{{ t('staticIpSupply.lines.dialog.nameZhCN') }}</Label>
              <Input id="line-name-zh-cn" v-model="lineForm.name_zh_cn" name="name_zh_cn" class="h-9" data-testid="line-name-zh-cn-input" />
            </div>
            <div class="space-y-1.5">
              <Label for="line-name-zh-tw">{{ t('staticIpSupply.lines.dialog.nameZhTW') }}</Label>
              <Input id="line-name-zh-tw" v-model="lineForm.name_zh_tw" name="name_zh_tw" class="h-9" />
            </div>
            <div class="space-y-1.5">
              <Label for="line-name-en-us">{{ t('staticIpSupply.lines.dialog.nameEnUS') }}</Label>
              <Input id="line-name-en-us" v-model="lineForm.name_en_us" name="name_en_us" class="h-9" />
            </div>
          </div>

          <div class="grid grid-cols-1 gap-3 md:grid-cols-3">
            <div class="space-y-1.5">
              <Label for="line-desc-zh-cn">{{ t('staticIpSupply.lines.dialog.descZhCN') }}</Label>
              <Input id="line-desc-zh-cn" v-model="lineForm.desc_zh_cn" name="desc_zh_cn" class="h-9" />
            </div>
            <div class="space-y-1.5">
              <Label for="line-desc-zh-tw">{{ t('staticIpSupply.lines.dialog.descZhTW') }}</Label>
              <Input id="line-desc-zh-tw" v-model="lineForm.desc_zh_tw" name="desc_zh_tw" class="h-9" />
            </div>
            <div class="space-y-1.5">
              <Label for="line-desc-en-us">{{ t('staticIpSupply.lines.dialog.descEnUS') }}</Label>
              <Input id="line-desc-en-us" v-model="lineForm.desc_en_us" name="desc_en_us" class="h-9" />
            </div>
          </div>

          <div class="space-y-4 rounded-lg border border-border bg-muted/20 p-4" data-testid="line-capability-structured-form">
            <div>
              <div class="text-sm font-medium text-foreground">
                {{ t('staticIpSupply.lines.dialog.capabilitySectionTitle') }}
              </div>
              <p class="mt-0.5 text-xs text-muted-foreground">
                {{ t('staticIpSupply.lines.dialog.capabilitySectionHint') }}
              </p>
            </div>

            <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
              <div class="space-y-1.5">
                <Label for="line-cap-service-tier">{{ t('staticIpSupply.lines.dialog.serviceTier') }}</Label>
                <Select
                  :model-value="capabilityDraft.service_tier || NONE_VALUE"
                  @update:model-value="handleCapabilityServiceTierChange(String($event))"
                >
                  <SelectTrigger id="line-cap-service-tier" class="h-9 w-full" data-testid="line-cap-service-tier">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem :value="NONE_VALUE">{{ t('staticIpSupply.lines.dialog.serviceTierNone') }}</SelectItem>
                    <SelectItem value="basic">{{ t('staticIpSupply.lines.dialog.serviceTierBasic') }}</SelectItem>
                    <SelectItem value="dedicated">{{ t('staticIpSupply.lines.dialog.serviceTierDedicated') }}</SelectItem>
                    <SelectItem value="premium">{{ t('staticIpSupply.lines.dialog.serviceTierPremium') }}</SelectItem>
                  </SelectContent>
                </Select>
                <p class="text-[11px] text-muted-foreground">{{ t('staticIpSupply.lines.dialog.serviceTierHint') }}</p>
              </div>
              <div class="space-y-1.5">
                <Label for="line-cap-badge-style">{{ t('staticIpSupply.lines.dialog.badgeStyle') }}</Label>
                <Select
                  :model-value="capabilityDraft.badge_style"
                  @update:model-value="handleCapabilityBadgeStyleChange(String($event))"
                >
                  <SelectTrigger id="line-cap-badge-style" class="h-9 w-full" data-testid="line-cap-badge-style">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="neutral">{{ t('staticIpSupply.lines.dialog.badgeStyleNeutral') }}</SelectItem>
                    <SelectItem value="primary">{{ t('staticIpSupply.lines.dialog.badgeStylePrimary') }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div class="flex items-start justify-between gap-3 rounded-md border border-border bg-background px-3 py-2.5">
              <div class="space-y-0.5">
                <Label for="line-cap-high-bandwidth" class="text-xs font-medium">
                  {{ t('staticIpSupply.lines.dialog.highBandwidth') }}
                </Label>
                <p class="text-[11px] text-muted-foreground">
                  {{ t('staticIpSupply.lines.dialog.highBandwidthHint') }}
                </p>
              </div>
              <Switch
                id="line-cap-high-bandwidth"
                :model-value="capabilityDraft.high_bandwidth"
                data-testid="line-cap-high-bandwidth"
                @update:model-value="handleCapabilitySwitchChange('high_bandwidth', Boolean($event))"
              />
            </div>

            <div class="grid grid-cols-1 gap-3 md:grid-cols-3">
              <div class="space-y-1.5">
                <Label for="line-cap-badge-zh-cn">{{ t('staticIpSupply.lines.dialog.badgeTextZhCN') }}</Label>
                <Input
                  id="line-cap-badge-zh-cn"
                  v-model="capabilityDraft.badge_text['zh-CN']"
                  class="h-9"
                  data-testid="line-cap-badge-zh-cn"
                  :placeholder="t('staticIpSupply.lines.dialog.badgeTextPlaceholder')"
                  @input="syncCapabilityDraftToJson"
                />
              </div>
              <div class="space-y-1.5">
                <Label for="line-cap-badge-zh-tw">{{ t('staticIpSupply.lines.dialog.badgeTextZhTW') }}</Label>
                <Input
                  id="line-cap-badge-zh-tw"
                  v-model="capabilityDraft.badge_text['zh-TW']"
                  class="h-9"
                  data-testid="line-cap-badge-zh-tw"
                  @input="syncCapabilityDraftToJson"
                />
              </div>
              <div class="space-y-1.5">
                <Label for="line-cap-badge-en-us">{{ t('staticIpSupply.lines.dialog.badgeTextEnUS') }}</Label>
                <Input
                  id="line-cap-badge-en-us"
                  v-model="capabilityDraft.badge_text['en-US']"
                  class="h-9"
                  data-testid="line-cap-badge-en-us"
                  @input="syncCapabilityDraftToJson"
                />
              </div>
            </div>

            <div class="grid grid-cols-1 gap-3 md:grid-cols-3">
              <div class="space-y-1.5">
                <Label for="line-cap-bw-label-zh-cn">{{ t('staticIpSupply.lines.dialog.bandwidthLabelZhCN') }}</Label>
                <Input
                  id="line-cap-bw-label-zh-cn"
                  v-model="capabilityDraft.bandwidth_label['zh-CN']"
                  class="h-9"
                  data-testid="line-cap-bw-label-zh-cn"
                  :placeholder="t('staticIpSupply.lines.dialog.bandwidthLabelPlaceholder')"
                  @input="syncCapabilityDraftToJson"
                />
              </div>
              <div class="space-y-1.5">
                <Label for="line-cap-bw-label-zh-tw">{{ t('staticIpSupply.lines.dialog.bandwidthLabelZhTW') }}</Label>
                <Input
                  id="line-cap-bw-label-zh-tw"
                  v-model="capabilityDraft.bandwidth_label['zh-TW']"
                  class="h-9"
                  data-testid="line-cap-bw-label-zh-tw"
                  @input="syncCapabilityDraftToJson"
                />
              </div>
              <div class="space-y-1.5">
                <Label for="line-cap-bw-label-en-us">{{ t('staticIpSupply.lines.dialog.bandwidthLabelEnUS') }}</Label>
                <Input
                  id="line-cap-bw-label-en-us"
                  v-model="capabilityDraft.bandwidth_label['en-US']"
                  class="h-9"
                  data-testid="line-cap-bw-label-en-us"
                  @input="syncCapabilityDraftToJson"
                />
              </div>
            </div>

            <div class="grid grid-cols-1 gap-3 md:grid-cols-3">
              <div class="space-y-1.5">
                <Label for="line-cap-bw-desc-zh-cn">{{ t('staticIpSupply.lines.dialog.bandwidthDescZhCN') }}</Label>
                <Input
                  id="line-cap-bw-desc-zh-cn"
                  v-model="capabilityDraft.bandwidth_desc['zh-CN']"
                  class="h-9"
                  data-testid="line-cap-bw-desc-zh-cn"
                  @input="syncCapabilityDraftToJson"
                />
              </div>
              <div class="space-y-1.5">
                <Label for="line-cap-bw-desc-zh-tw">{{ t('staticIpSupply.lines.dialog.bandwidthDescZhTW') }}</Label>
                <Input
                  id="line-cap-bw-desc-zh-tw"
                  v-model="capabilityDraft.bandwidth_desc['zh-TW']"
                  class="h-9"
                  data-testid="line-cap-bw-desc-zh-tw"
                  @input="syncCapabilityDraftToJson"
                />
              </div>
              <div class="space-y-1.5">
                <Label for="line-cap-bw-desc-en-us">{{ t('staticIpSupply.lines.dialog.bandwidthDescEnUS') }}</Label>
                <Input
                  id="line-cap-bw-desc-en-us"
                  v-model="capabilityDraft.bandwidth_desc['en-US']"
                  class="h-9"
                  data-testid="line-cap-bw-desc-en-us"
                  @input="syncCapabilityDraftToJson"
                />
              </div>
            </div>

            <div class="grid grid-cols-1 gap-3 md:grid-cols-3">
              <div class="space-y-1.5">
                <Label for="line-cap-use-case-zh-cn">{{ t('staticIpSupply.lines.dialog.useCaseZhCN') }}</Label>
                <Input
                  id="line-cap-use-case-zh-cn"
                  v-model="capabilityDraft.use_case['zh-CN']"
                  class="h-9"
                  data-testid="line-cap-use-case-zh-cn"
                  @input="syncCapabilityDraftToJson"
                />
              </div>
              <div class="space-y-1.5">
                <Label for="line-cap-use-case-zh-tw">{{ t('staticIpSupply.lines.dialog.useCaseZhTW') }}</Label>
                <Input
                  id="line-cap-use-case-zh-tw"
                  v-model="capabilityDraft.use_case['zh-TW']"
                  class="h-9"
                  data-testid="line-cap-use-case-zh-tw"
                  @input="syncCapabilityDraftToJson"
                />
              </div>
              <div class="space-y-1.5">
                <Label for="line-cap-use-case-en-us">{{ t('staticIpSupply.lines.dialog.useCaseEnUS') }}</Label>
                <Input
                  id="line-cap-use-case-en-us"
                  v-model="capabilityDraft.use_case['en-US']"
                  class="h-9"
                  data-testid="line-cap-use-case-en-us"
                  @input="syncCapabilityDraftToJson"
                />
              </div>
            </div>

            <div class="space-y-1.5">
              <div class="text-xs font-medium text-foreground">{{ t('staticIpSupply.lines.dialog.protocols') }}</div>
              <div class="flex flex-wrap gap-3">
                <label
                  v-for="proto in PRODUCT_LINE_PROTOCOLS"
                  :key="proto"
                  class="flex cursor-pointer items-center gap-2 rounded-md border border-border bg-background px-3 py-1.5 text-xs"
                >
                  <input
                    type="checkbox"
                    class="h-4 w-4 rounded border-input accent-primary"
                    :checked="capabilityDraft.protocols.includes(proto)"
                    :data-testid="`line-cap-protocol-${proto}`"
                    @change="toggleCapabilityProtocol(proto)"
                  />
                  <span>{{ proto }}</span>
                </label>
              </div>
              <p class="text-[11px] text-muted-foreground">{{ t('staticIpSupply.lines.dialog.protocolsHint') }}</p>
            </div>

            <div class="space-y-2">
              <div class="text-xs font-medium text-foreground">{{ t('staticIpSupply.lines.dialog.capabilityFlags') }}</div>
              <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <label class="flex items-center justify-between gap-2 rounded-md border border-border bg-background px-3 py-2 text-xs">
                  <span>{{ t('staticIpSupply.lines.dialog.supportsChangePassword') }}</span>
                  <Switch
                    :model-value="capabilityDraft.supports_change_password"
                    data-testid="line-cap-change-password"
                    @update:model-value="handleCapabilitySwitchChange('supports_change_password', Boolean($event))"
                  />
                </label>
                <label class="flex items-center justify-between gap-2 rounded-md border border-border bg-background px-3 py-2 text-xs">
                  <span>{{ t('staticIpSupply.lines.dialog.supportsChangeBandwidth') }}</span>
                  <Switch
                    :model-value="capabilityDraft.supports_change_bandwidth"
                    data-testid="line-cap-change-bandwidth"
                    @update:model-value="handleCapabilitySwitchChange('supports_change_bandwidth', Boolean($event))"
                  />
                </label>
                <label class="flex items-center justify-between gap-2 rounded-md border border-border bg-background px-3 py-2 text-xs">
                  <span>{{ t('staticIpSupply.lines.dialog.whitelist') }}</span>
                  <Switch
                    :model-value="capabilityDraft.whitelist"
                    data-testid="line-cap-whitelist"
                    @update:model-value="handleCapabilitySwitchChange('whitelist', Boolean($event))"
                  />
                </label>
                <label class="flex items-center justify-between gap-2 rounded-md border border-border bg-background px-3 py-2 text-xs">
                  <span>{{ t('staticIpSupply.lines.dialog.supportsUdp') }}</span>
                  <Switch
                    :model-value="capabilityDraft.supports_udp"
                    data-testid="line-cap-supports-udp"
                    @update:model-value="handleCapabilitySwitchChange('supports_udp', Boolean($event))"
                  />
                </label>
              </div>
            </div>

            <div class="rounded-md border border-border bg-background">
              <button
                type="button"
                class="flex w-full items-center justify-between gap-2 px-3 py-2 text-left text-xs font-medium text-muted-foreground hover:text-foreground"
                :aria-expanded="lineCapabilityJsonOpen"
                data-testid="line-capability-json-toggle"
                @click="lineCapabilityJsonOpen = !lineCapabilityJsonOpen"
              >
                <span>{{ t('staticIpSupply.lines.dialog.advancedJsonToggle') }}</span>
                <ChevronDown
                  class="h-4 w-4 shrink-0 transition-transform"
                  :class="lineCapabilityJsonOpen ? 'rotate-180' : ''"
                  aria-hidden="true"
                />
              </button>
              <div v-if="lineCapabilityJsonOpen" class="space-y-1.5 border-t border-border p-3">
                <Label for="line-capability-json" class="sr-only">{{ t('staticIpSupply.lines.dialog.capabilityContract') }}</Label>
                <Textarea
                  id="line-capability-json"
                  :model-value="lineForm.capability_json"
                  name="capability_json"
                  rows="5"
                  class="font-mono text-xs"
                  data-testid="line-capability-json-input"
                  :aria-invalid="Boolean(lineCapabilityJsonError)"
                  @update:model-value="handleCapabilityJsonInput"
                />
                <p v-if="lineCapabilityJsonError" role="alert" class="text-xs text-destructive" data-testid="line-capability-json-error">
                  {{ lineCapabilityJsonError }}
                </p>
                <p class="text-[11px] text-muted-foreground">
                  {{ t('staticIpSupply.lines.dialog.advancedJsonHint') }}
                </p>
              </div>
            </div>
          </div>
          <DialogFooter class="gap-2">
            <Button type="button" variant="outline" @click="lineDialogOpen = false">
              {{ t('staticIpSupply.lines.dialog.cancel') }}
            </Button>
            <Button type="submit" data-testid="save-line-btn" :disabled="savingLine">
              {{ savingLine ? t('staticIpSupply.lines.dialog.saving') : t('staticIpSupply.lines.dialog.save') }}
            </Button>
          </DialogFooter>
        </form>
      </DialogScrollContent>
    </Dialog>

    <Dialog v-model:open="renewPlanDialogOpen">
      <DialogScrollContent
        class="w-[calc(100%-2rem)] max-w-2xl p-5 sm:p-6"
        data-testid="create-renew-plan-dialog"
      >
        <DialogHeader class="border-b border-border pb-3">
          <DialogTitle>{{ t('staticIpSupply.renewPlans.dialog.title') }}</DialogTitle>
        </DialogHeader>
        <form class="space-y-5" @submit.prevent="handleCreateRenewPlan">
          <section class="space-y-3.5">
            <h3 class="text-xs font-medium tracking-wide text-muted-foreground">
              {{ t('staticIpSupply.renewPlans.dialog.basicSection') }}
            </h3>
            <div class="grid grid-cols-1 gap-x-4 gap-y-3.5 sm:grid-cols-2 sm:items-end">
              <div class="flex flex-col gap-1.5">
                <Label for="renew-plan-connection" class="block leading-snug">
                  {{ t('staticIpSupply.renewPlans.dialog.connection') }}
                  <span class="text-destructive" aria-hidden="true">*</span>
                </Label>
                <Select v-if="canViewConnections" v-model="renewPlanCreateForm.connection_id">
                  <SelectTrigger
                    id="renew-plan-connection"
                    class="h-9 w-full"
                    data-testid="create-renew-plan-connection"
                  >
                    <SelectValue :placeholder="t('staticIpSupply.renewPlans.dialog.connectionPlaceholder')" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="conn in sortedConnections" :key="conn.id" :value="String(conn.id)">
                      #{{ conn.id }} {{ conn.name }}
                    </SelectItem>
                  </SelectContent>
                </Select>
                <Input
                  v-else
                  id="renew-plan-connection"
                  v-model="renewPlanCreateForm.connection_id"
                  type="number"
                  min="1"
                  class="h-9"
                />
              </div>
              <div class="flex flex-col gap-1.5">
                <Label for="renew-plan-product-line" class="block leading-snug">
                  {{ t('staticIpSupply.renewPlans.dialog.productLine') }}
                </Label>
                <Select v-model="renewPlanCreateForm.product_line_id">
                  <SelectTrigger id="renew-plan-product-line" class="h-9 w-full">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem :value="ALL_VALUE">{{ t('staticIpSupply.renewPlans.dialog.productLineNone') }}</SelectItem>
                    <SelectItem v-for="line in lines" :key="line.id" :value="String(line.id)">
                      {{ lineDisplayName(line) }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>

            <div class="space-y-3 rounded-lg border border-border bg-muted/20 p-3.5">
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="text-xs font-medium text-foreground">
                  {{ t('staticIpSupply.renewPlans.dialog.visualBuilderTitle') }}
                </span>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  class="h-7 px-2 text-xs"
                  data-testid="toggle-renew-plan-spec-mode-btn"
                  @click="toggleRenewPlanSpecManualMode"
                >
                  {{
                    renewPlanSpecManualMode
                      ? t('staticIpSupply.renewPlans.dialog.visualBuilderToggle')
                      : t('staticIpSupply.renewPlans.dialog.manualSpecKeyToggle')
                  }}
                </Button>
              </div>

              <div v-if="!renewPlanSpecManualMode" class="space-y-3">
                <p
                  v-if="renewPlanCreateForm.product_line_id === ALL_VALUE"
                  class="text-xs text-amber-600 dark:text-amber-400"
                >
                  {{ t('staticIpSupply.renewPlans.dialog.selectLineForBuilder') }}
                </p>
                <div class="grid grid-cols-1 gap-3 sm:grid-cols-3">
                  <div class="flex flex-col gap-1.5">
                    <Label for="renew-plan-builder-country" class="block leading-snug">
                      {{ t('staticIpSupply.renewPlans.dialog.country') }}
                      <span class="text-destructive" aria-hidden="true">*</span>
                    </Label>
                    <Select v-model="renewPlanSpecBuilder.country_code">
                      <SelectTrigger
                        id="renew-plan-builder-country"
                        class="h-9 w-full"
                        data-testid="create-renew-plan-country"
                      >
                        <SelectValue :placeholder="t('staticIpSupply.renewPlans.dialog.countryPlaceholder')" />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem v-for="opt in availableCountryOptions" :key="opt.code" :value="opt.code">
                          {{ opt.name }} ({{ opt.code }})
                        </SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <div class="flex flex-col gap-1.5">
                    <Label for="renew-plan-builder-city" class="block leading-snug">
                      {{ t('staticIpSupply.renewPlans.dialog.city') }}
                    </Label>
                    <Select v-model="renewPlanSpecBuilder.city_code">
                      <SelectTrigger
                        id="renew-plan-builder-city"
                        class="h-9 w-full"
                        data-testid="create-renew-plan-city"
                      >
                        <SelectValue :placeholder="t('staticIpSupply.renewPlans.dialog.cityPlaceholder')" />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem v-for="city in renewPlanBuilderCityOptions" :key="city.code" :value="city.code">
                          {{ city.label }}
                        </SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <div class="flex flex-col gap-1.5">
                    <Label for="renew-plan-builder-bandwidth" class="block leading-snug">
                      {{ t('staticIpSupply.renewPlans.dialog.bandwidthMbps') }}
                    </Label>
                    <Input
                      id="renew-plan-builder-bandwidth"
                      v-model.number="renewPlanSpecBuilder.bandwidth_mbps"
                      type="number"
                      min="0"
                      class="h-9 tabular-nums"
                      data-testid="create-renew-plan-bandwidth"
                      :placeholder="t('staticIpSupply.renewPlans.dialog.bandwidthPlaceholder')"
                    />
                  </div>
                </div>
              </div>

              <div class="grid grid-cols-1 gap-x-4 gap-y-3 sm:grid-cols-2 sm:items-end">
                <div class="flex flex-col gap-1.5">
                  <Label for="renew-plan-spec-key" class="block leading-snug">
                    {{
                      renewPlanSpecManualMode
                        ? t('staticIpSupply.renewPlans.dialog.specKey')
                        : t('staticIpSupply.renewPlans.dialog.generatedSpecKey')
                    }}
                    <span class="text-destructive" aria-hidden="true">*</span>
                  </Label>
                  <Input
                    id="renew-plan-spec-key"
                    v-model="renewPlanCreateForm.spec_key"
                    autocorrect="off"
                    autocapitalize="none"
                    spellcheck="false"
                    class="h-9 font-mono"
                    :class="!renewPlanSpecManualMode ? 'bg-muted/40' : ''"
                    data-testid="create-renew-plan-spec-key"
                    :placeholder="t('staticIpSupply.renewPlans.dialog.specKeyPlaceholder')"
                    @input="handleManualSpecKeyInput"
                  />
                </div>
                <div class="flex flex-col gap-1.5">
                  <Label for="renew-plan-name" class="block leading-snug">
                    {{ t('staticIpSupply.renewPlans.dialog.name') }}
                  </Label>
                  <Input
                    id="renew-plan-name"
                    v-model="renewPlanCreateForm.name"
                    class="h-9"
                    data-testid="create-renew-plan-name"
                    :placeholder="t('staticIpSupply.renewPlans.dialog.namePlaceholder')"
                  />
                </div>
              </div>
              <p class="text-[11px] text-muted-foreground">
                {{ t('staticIpSupply.renewPlans.dialog.generatedSpecKeyHint') }}
              </p>
            </div>

            <div class="grid grid-cols-1 gap-x-4 gap-y-3.5 sm:grid-cols-12 sm:grid-rows-[auto_auto] sm:gap-y-1.5">
              <div class="grid gap-1.5 sm:col-span-6 sm:row-span-2 sm:grid-rows-subgrid">
                <Label for="renew-plan-provider-id" class="block leading-snug">
                  {{ t('staticIpSupply.renewPlans.dialog.providerPlanId') }}
                  <span class="text-destructive" aria-hidden="true">*</span>
                </Label>
                <Input
                  id="renew-plan-provider-id"
                  v-model="renewPlanCreateForm.provider_plan_id"
                  class="h-9 font-mono"
                  data-testid="create-renew-plan-provider-id"
                  :placeholder="t('staticIpSupply.renewPlans.dialog.providerPlanIdPlaceholder')"
                />
              </div>
              <div class="grid gap-1.5 sm:col-span-3 sm:row-span-2 sm:grid-rows-subgrid">
                <Label for="renew-plan-duration" class="block leading-snug">
                  {{ t('staticIpSupply.renewPlans.dialog.durationDays') }}
                  <span class="text-destructive" aria-hidden="true">*</span>
                </Label>
                <Input
                  id="renew-plan-duration"
                  v-model.number="renewPlanCreateForm.duration_days"
                  type="number"
                  min="1"
                  class="h-9 tabular-nums"
                  data-testid="create-renew-plan-duration"
                />
              </div>
              <div class="grid gap-1.5 sm:col-span-3 sm:row-span-2 sm:grid-rows-subgrid">
                <Label for="renew-plan-sort-order" class="block leading-snug">
                  {{ t('staticIpSupply.renewPlans.dialog.sortOrder') }}
                </Label>
                <Input
                  id="renew-plan-sort-order"
                  v-model.number="renewPlanCreateForm.sort_order"
                  type="number"
                  class="h-9 tabular-nums"
                />
              </div>
            </div>
          </section>

          <section class="space-y-3.5 rounded-lg border border-border bg-muted/25 p-4">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <h3 class="text-xs font-medium tracking-wide text-muted-foreground">
                {{ t('staticIpSupply.renewPlans.dialog.pricingSection') }}
              </h3>
              <label
                for="renew-plan-auto-pricing"
                class="flex cursor-pointer items-center gap-2 text-xs font-medium text-foreground select-none"
              >
                <Switch
                  id="renew-plan-auto-pricing"
                  v-model="renewPlanCreateForm.auto_pricing"
                  data-testid="create-renew-plan-auto-switch"
                />
                <span>{{ t('staticIpSupply.renewPlans.dialog.autoPricing') }}</span>
              </label>
            </div>

            <div class="grid grid-cols-1 gap-x-4 gap-y-3.5 sm:grid-cols-12 sm:items-end">
              <div class="flex flex-col gap-1.5 sm:col-span-7">
                <Label for="renew-plan-upstream-price" class="block leading-snug">
                  {{ t('staticIpSupply.renewPlans.dialog.upstreamPrice') }}
                </Label>
                <Input
                  id="renew-plan-upstream-price"
                  v-model="renewPlanCreateForm.upstream_price"
                  type="text"
                  inputmode="decimal"
                  class="h-9 font-mono"
                />
              </div>
              <div class="flex flex-col gap-1.5 sm:col-span-5">
                <Label for="renew-plan-upstream-currency" class="block leading-snug">
                  {{ t('staticIpSupply.renewPlans.dialog.upstreamCurrency') }}
                </Label>
                <Input
                  id="renew-plan-upstream-currency"
                  v-model="renewPlanCreateForm.upstream_currency"
                  class="h-9 font-mono uppercase"
                />
              </div>
              <div class="flex flex-col gap-1.5 sm:col-span-7">
                <Label for="renew-plan-local-price" class="block leading-snug">
                  {{ t('staticIpSupply.renewPlans.dialog.priceAmount') }}
                  <span v-if="!renewPlanCreateForm.auto_pricing" class="text-destructive" aria-hidden="true">*</span>
                </Label>
                <Input
                  id="renew-plan-local-price"
                  v-model="renewPlanCreateForm.price_amount"
                  type="text"
                  inputmode="decimal"
                  class="h-9 font-mono"
                  data-testid="create-renew-plan-price"
                />
              </div>
              <div class="flex flex-col gap-1.5 sm:col-span-5">
                <Label for="renew-plan-local-currency" class="block leading-snug">
                  {{ t('staticIpSupply.renewPlans.dialog.currency') }}
                </Label>
                <Input
                  id="renew-plan-local-currency"
                  v-model="renewPlanCreateForm.currency"
                  class="h-9 font-mono uppercase"
                />
              </div>
            </div>

            <p class="text-xs leading-relaxed text-muted-foreground">
              {{ t('staticIpSupply.renewPlans.dialog.priceAmountHint') }}
            </p>
          </section>

          <DialogFooter class="flex-col gap-3 border-t border-border pt-4 sm:flex-row sm:items-center sm:justify-between">
            <label
              for="renew-plan-is-active"
              class="flex cursor-pointer items-center gap-2 text-sm text-foreground select-none"
            >
              <Switch
                id="renew-plan-is-active"
                v-model="renewPlanCreateForm.is_active"
                data-testid="create-renew-plan-active-switch"
              />
              <span>{{ t('staticIpSupply.renewPlans.dialog.isActive') }}</span>
            </label>
            <div class="flex justify-end gap-2">
              <Button type="button" variant="outline" @click="renewPlanDialogOpen = false">
                {{ t('staticIpSupply.renewPlans.dialog.cancel') }}
              </Button>
              <Button type="submit" data-testid="submit-create-renew-plan-btn" :disabled="creatingRenewPlan">
                {{ creatingRenewPlan ? t('staticIpSupply.renewPlans.dialog.saving') : t('staticIpSupply.renewPlans.dialog.save') }}
              </Button>
            </div>
          </DialogFooter>
        </form>
      </DialogScrollContent>
    </Dialog>
  </div>
</template>
