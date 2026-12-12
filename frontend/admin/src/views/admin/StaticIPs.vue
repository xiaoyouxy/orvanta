<script setup lang="ts">
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, Ban, Copy, KeyRound, Layers, Pencil, Plus, RefreshCw, RotateCcw, Trash2, Upload, UserPlus } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import type {
  AdminManualRenewTemplate,
  AdminProduct,
  AdminProductSKU,
  AdminSiteConnection,
  AdminStaticIPBindingView,
  AdminStaticIPExpiryScanResult,
  AdminStaticIPInstance,
  AdminStaticIPListParams,
  AdminStaticIPRenewPlan,
  AdminStaticProxyAreaNode,
  AdminStaticProxyPackage,
  AdminStaticProxyProduct,
} from '@/api/types'
import IdCell from '@/components/IdCell.vue'
import ListPagination from '@/components/ListPagination.vue'
import TableSkeleton from '@/components/TableSkeleton.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogDescription, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { useAdminAuthStore } from '@/stores/auth'
import { formatDate, formatMoney, getLocalizedText } from '@/utils/format'
import { createLatestRequestGuard, resolveClampedPage } from '@/utils/latestRequest'
import { notifyError, notifySuccess } from '@/utils/notify'
import {
  STATIC_IP_CAPABILITY_ITEMS,
  STATIC_IP_STATUSES,
  buildBindSKUPayload,
  buildProcurementOrdersRouteLocation,
  buildSaveRenewPlansPayload,
  calculateLocalPricePreview,
  canAssignManualStaticIP,
  canReclaimManualStaticIP,
  createEmptyRenewPlanDraft,
  extractStaticIPAuthMode,
  extractStaticIPISPName,
  extractStaticIPPorts,
  extractStaticIPPricingConfig,
  flattenStaticProxyAreas,
  formatExpiryRemaining,
  formatStaticIPConnectionString,
  formatStaticIPEndpoint,
  formatStaticIPRegion,
  formatStaticIPSpecSummary,
  getStaticIPCountryName,
  getStaticIPProxyTypeLabelKey,
  getStaticIPStatusMeta,
  isManualStaticIPInstance,
  isStaticProxyProtocol,
  parseStaticIPsRouteQuery,
  resolveStaticIPCityDisplayName,
  resolveStaticIPCountryCodeInput,
  resolveStaticIPViewPermissions,
  type StaticIPRenewPlanDraft,
} from '@/utils/staticIp'
import { formatSkuSpecValues } from '@/utils/sku'
import ManualStaticIPAssignModal from './components/ManualStaticIPAssignModal.vue'
import ManualStaticIPBatchImportModal from './components/ManualStaticIPBatchImportModal.vue'
import ManualStaticIPCreateModal from './components/ManualStaticIPCreateModal.vue'
import ManualStaticIPRenewalsTab from './components/ManualStaticIPRenewalsTab.vue'
import ManualStaticIPTemplatesModal from './components/ManualStaticIPTemplatesModal.vue'

const ALL_VALUE = '__all__'
const pageSizeOptions = [10, 20, 50, 100]
const COUNTRY_CODE_OPTIONS = ['US', 'JP', 'SG', 'GB', 'DE', 'HK', 'TW', 'KR', 'CA', 'AU', 'FR', 'NL'] as const

const DETAIL_BOOLEAN_CAPABILITY_ITEMS = [
  ...STATIC_IP_CAPABILITY_ITEMS,
  { key: 'supports_expired_renew', labelKey: 'staticIps.capabilities.supports_expired_renew' },
  { key: 'supports_live_quote', labelKey: 'staticIps.capabilities.supports_live_quote' },
  { key: 'supports_live_stock', labelKey: 'staticIps.capabilities.supports_live_stock' },
  { key: 'supports_custom_password', labelKey: 'staticIps.capabilities.supports_custom_password' },
] as const

const { t, locale } = useI18n()
const route = useRoute()
const router = useRouter()
const authStore = useAdminAuthStore()

const viewPermissions = computed(() =>
  resolveStaticIPViewPermissions((permission) => authStore.hasPermission(permission)),
)
const canViewConnections = computed(() => viewPermissions.value.canViewConnections)
const canViewProducts = computed(() => viewPermissions.value.canViewProducts)
const canViewOrders = computed(() => viewPermissions.value.canViewOrders)
const canViewUsers = computed(() => viewPermissions.value.canViewUsers)
const canViewUsersList = computed(() => viewPermissions.value.canViewUsersList)
const canViewProcurementOrders = computed(() => viewPermissions.value.canViewProcurementOrders)
const canBindSKU = computed(() => viewPermissions.value.canBindSKU)
const canSaveRenewPlans = computed(() => viewPermissions.value.canSaveRenewPlans)
const canSyncInstance = computed(() => viewPermissions.value.canSyncInstance)
const canResetPassword = computed(() => viewPermissions.value.canResetPassword)
const canReleaseInstance = computed(() => viewPermissions.value.canReleaseInstance)
const canRunExpiryScan = computed(() => viewPermissions.value.canRunExpiryScan)
const canCreateManualInstance = computed(() => viewPermissions.value.canCreateManualInstance)
const canUpdateManualInstance = computed(() => viewPermissions.value.canUpdateManualInstance)
const canBatchImportManualInstances = computed(() => viewPermissions.value.canBatchImportManualInstances)
const canAssignManualInstance = computed(() => viewPermissions.value.canAssignManualInstance)
const canBatchAssignManualInstances = computed(() => viewPermissions.value.canBatchAssignManualInstances)
const canReclaimManualInstance = computed(() => viewPermissions.value.canReclaimManualInstance)
const canViewManualTemplates = computed(() => viewPermissions.value.canViewManualTemplates)
const canCreateManualTemplate = computed(() => viewPermissions.value.canCreateManualTemplate)
const canUpdateManualTemplate = computed(() => viewPermissions.value.canUpdateManualTemplate)
const canDeleteManualTemplate = computed(() => viewPermissions.value.canDeleteManualTemplate)
const canViewManualRenewals = computed(() => viewPermissions.value.canViewManualRenewals)
const canConfirmManualRenewal = computed(() => viewPermissions.value.canConfirmManualRenewal)
const canFailManualRenewal = computed(() => viewPermissions.value.canFailManualRenewal)

const activeTab = ref<'instances' | 'renewals'>('instances')
const pendingRenewalsCount = ref(0)
const renewalsTabRef = ref<InstanceType<typeof ManualStaticIPRenewalsTab> | null>(null)
const renewalsInitialOrderNo = ref('')

const manualTemplates = ref<AdminManualRenewTemplate[]>([])
const showManualCreateModal = ref(false)
const editingManualInstance = ref<AdminStaticIPInstance | null>(null)
const showManualBatchImportModal = ref(false)
const showManualAssignModal = ref(false)
const assignTargets = ref<AdminStaticIPInstance[]>([])
const showManualTemplatesModal = ref(false)
const selectedManualIds = ref<number[]>([])
const showReclaimDialog = ref(false)
const reclaimTarget = ref<AdminStaticIPInstance | null>(null)
const reclaimingId = ref<number | null>(null)
const instancesGuard = createLatestRequestGuard()

const loading = ref(true)
const instances = ref<AdminStaticIPInstance[]>([])
const connections = ref<AdminSiteConnection[]>([])
const syncingId = ref<number | null>(null)
const resettingPasswordId = ref<number | null>(null)
const showResetPasswordDialog = ref(false)
const resetPasswordTarget = ref<AdminStaticIPInstance | null>(null)
const releasingId = ref<number | null>(null)
const showReleaseDialog = ref(false)
const releaseTarget = ref<AdminStaticIPInstance | null>(null)
const releaseReason = ref('')
const scanningExpiry = ref(false)

const pagination = reactive({
  page: 1,
  page_size: 20,
  total: 0,
  total_page: 1,
})

const filters = reactive({
  source_type: ALL_VALUE,
  status: ALL_VALUE,
  connection_id: ALL_VALUE,
  order_no: '',
  order_id: '',
  procurement_order_id: '',
  user_id: '',
  user_email: '',
  upstream_order_no: '',
  country_code: '',
  exit_ip: '',
  keyword: '',
})

const manualTemplateMap = computed(() => {
  const map = new Map<number, AdminManualRenewTemplate>()
  for (const tpl of manualTemplates.value) {
    map.set(tpl.id, tpl)
  }
  return map
})

const assignableRowsOnPage = computed(() => instances.value.filter((row) => canAssignManualStaticIP(row)))

const allAssignableSelected = computed(
  () =>
    assignableRowsOnPage.value.length > 0 &&
    assignableRowsOnPage.value.every((row) => selectedManualIds.value.includes(row.id)),
)

const selectedManualInstances = computed(() =>
  instances.value.filter((row) => selectedManualIds.value.includes(row.id) && canAssignManualStaticIP(row)),
)

const tableColspan = computed(() => (canBatchAssignManualInstances.value ? 11 : 10))

const sortedConnections = computed(() =>
  [...connections.value].sort((a, b) => {
    const aStatic = isStaticProxyProtocol(a.protocol) ? 0 : 1
    const bStatic = isStaticProxyProtocol(b.protocol) ? 0 : 1
    if (aStatic !== bStatic) return aStatic - bStatic
    return a.id - b.id
  }),
)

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
    const res = await adminAPI.getSiteConnections({ page: 1, page_size: 200 })
    connections.value = (res.data?.data || []) as AdminSiteConnection[]
  } catch {
    connections.value = []
  }
}

const fetchManualTemplates = async () => {
  if (!canViewManualTemplates.value) {
    manualTemplates.value = []
    return
  }
  try {
    const res = await adminAPI.getManualStaticIPTemplates()
    manualTemplates.value = (res.data?.data || []) as AdminManualRenewTemplate[]
  } catch (err: any) {
    manualTemplates.value = []
    notifyUnhandledError(err)
  }
}

const fetchPendingRenewalsCount = async () => {
  if (!canViewManualRenewals.value) {
    pendingRenewalsCount.value = 0
    return
  }
  try {
    const res = await adminAPI.getManualStaticIPRenewals({ status: 'paid', page: 1, page_size: 1 })
    const total = Number(res.data?.pagination?.total ?? 0)
    pendingRenewalsCount.value = Number.isFinite(total) ? total : 0
  } catch (err: any) {
    pendingRenewalsCount.value = 0
    notifyUnhandledError(err)
  }
}

const fetchInstances = async (page = 1) => {
  const token = instancesGuard.next()
  loading.value = true
  try {
    const params: AdminStaticIPListParams = {
      page,
      page_size: pagination.page_size,
    }
    if (filters.source_type !== ALL_VALUE) params.source_type = filters.source_type
    if (filters.status !== ALL_VALUE) params.status = filters.status
    if (filters.connection_id !== ALL_VALUE) params.connection_id = Number(filters.connection_id)
    if (filters.order_no.trim()) params.order_no = filters.order_no.trim()
    if (filters.order_id) params.order_id = Number(filters.order_id)
    if (filters.procurement_order_id) params.procurement_order_id = Number(filters.procurement_order_id)
    if (filters.user_id) params.user_id = Number(filters.user_id)
    if (filters.user_email.trim()) params.user_email = filters.user_email.trim()
    if (filters.upstream_order_no.trim()) params.upstream_order_no = filters.upstream_order_no.trim()
    if (filters.country_code.trim()) {
      params.country_code = resolveStaticIPCountryCodeInput(filters.country_code, locale.value)
    }
    if (filters.exit_ip.trim()) params.exit_ip = filters.exit_ip.trim()
    if (filters.keyword.trim()) params.keyword = filters.keyword.trim()

    const res = await adminAPI.getStaticIPInstances(params)
    if (!instancesGuard.isLatest(token)) return
    const rows = (res.data?.data || []) as AdminStaticIPInstance[]
    const p = res.data?.pagination
    const clampedPage = resolveClampedPage(page, rows.length, p?.total_page)
    if (clampedPage !== null) {
      await fetchInstances(clampedPage)
      return
    }
    instances.value = rows
    selectedManualIds.value = []
    if (p) {
      pagination.page = p.page
      pagination.page_size = p.page_size
      pagination.total = p.total
      pagination.total_page = Math.max(1, p.total_page || 1)
    }
  } catch (err: any) {
    if (!instancesGuard.isLatest(token)) return
    instances.value = []
    selectedManualIds.value = []
    notifyUnhandledError(err)
  } finally {
    if (instancesGuard.isLatest(token)) {
      loading.value = false
    }
  }
}

const applyRouteQuery = (query: Record<string, unknown>): boolean => {
  const normalized = parseStaticIPsRouteQuery(query)
  const targetTab = normalized.tab === 'renewals' && canViewManualRenewals.value ? 'renewals' : 'instances'
  const changed = (
    activeTab.value !== targetTab
    || filters.source_type !== normalized.source_type
    || filters.status !== normalized.status
    || filters.connection_id !== normalized.connection_id
    || filters.order_no !== normalized.order_no
    || filters.order_id !== normalized.order_id
    || filters.procurement_order_id !== normalized.procurement_order_id
    || filters.user_id !== normalized.user_id
    || filters.user_email !== normalized.user_email
    || filters.upstream_order_no !== normalized.upstream_order_no
    || filters.country_code !== normalized.country_code
    || filters.exit_ip !== normalized.exit_ip
    || filters.keyword !== normalized.keyword
  )
  activeTab.value = targetTab
  renewalsInitialOrderNo.value = targetTab === 'renewals' ? normalized.order_no : ''
  filters.source_type = normalized.source_type
  filters.status = normalized.status
  filters.connection_id = normalized.connection_id
  filters.order_no = normalized.order_no
  filters.order_id = normalized.order_id
  filters.procurement_order_id = normalized.procurement_order_id
  filters.user_id = normalized.user_id
  filters.user_email = normalized.user_email
  filters.upstream_order_no = normalized.upstream_order_no
  filters.country_code = normalized.country_code
  filters.exit_ip = normalized.exit_ip
  filters.keyword = normalized.keyword
  return changed
}

let suppressRouteQueryWatch = false

const clearScopedFilter = async (field: 'procurement_order_id' | 'order_id' | 'user_id') => {
  filters[field] = ''
  if (route.query[field] !== undefined) {
    const nextQuery = { ...route.query }
    delete nextQuery[field]
    suppressRouteQueryWatch = true
    try {
      await router.replace({ query: nextQuery })
      await nextTick()
    } finally {
      suppressRouteQueryWatch = false
    }
  }
  fetchInstances(1)
}

const handleSearch = () => {
  fetchInstances(1)
}

const handleResetFilters = async () => {
  filters.source_type = ALL_VALUE
  filters.status = ALL_VALUE
  filters.connection_id = ALL_VALUE
  filters.order_no = ''
  filters.order_id = ''
  filters.procurement_order_id = ''
  filters.user_id = ''
  filters.user_email = ''
  filters.upstream_order_no = ''
  filters.country_code = ''
  filters.exit_ip = ''
  filters.keyword = ''
  if (Object.keys(route.query).length > 0) {
    suppressRouteQueryWatch = true
    try {
      await router.replace({ query: {} })
      await nextTick()
    } finally {
      suppressRouteQueryWatch = false
    }
  }
  fetchInstances(1)
}

const changePage = (page: number) => {
  if (page < 1 || page > pagination.total_page) return
  fetchInstances(page)
}

const changePageSize = (size: number) => {
  if (size === pagination.page_size) return
  pagination.page_size = size
  fetchInstances(1)
}

const isInstanceReleased = (item: AdminStaticIPInstance | null | undefined): boolean =>
  item?.status === 'released'

const handleSyncInstance = async (item: AdminStaticIPInstance) => {
  if (isInstanceReleased(item)) return
  syncingId.value = item.id
  try {
    const res = await adminAPI.syncStaticIPInstance(item.id)
    const updated = res.data?.data as AdminStaticIPInstance | undefined
    if (updated) {
      const idx = instances.value.findIndex((row) => row.id === item.id)
      if (idx >= 0) {
        instances.value[idx] = updated
      }
      if (detailInstance.value?.id === item.id) {
        detailInstance.value = updated
      }
    }
    notifySuccess(t('staticIps.messages.syncSuccess'))
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    syncingId.value = null
  }
}

const canResetInstancePassword = (item: AdminStaticIPInstance | null | undefined): boolean => {
  if (!item || !canResetPassword.value || isManualStaticIPInstance(item)) return false
  if (!item.capabilities?.supports_change_password) return false
  if (item.status !== 'active' && item.status !== 'expiring_soon') return false
  if (item.expire_at) {
    const expireMs = Date.parse(item.expire_at)
    if (!Number.isNaN(expireMs) && expireMs <= Date.now()) {
      return false
    }
  }
  return true
}

const toggleSelectAllAssignable = (checked: boolean | 'indeterminate') => {
  if (checked === true) {
    selectedManualIds.value = assignableRowsOnPage.value.map((row) => row.id)
  } else {
    selectedManualIds.value = []
  }
}

const toggleManualRowSelection = (id: number, checked: boolean | 'indeterminate') => {
  if (checked === true) {
    if (!selectedManualIds.value.includes(id)) {
      selectedManualIds.value = [...selectedManualIds.value, id]
    }
  } else {
    selectedManualIds.value = selectedManualIds.value.filter((item) => item !== id)
  }
}

const openManualCreateModal = () => {
  editingManualInstance.value = null
  showManualCreateModal.value = true
}

const openManualEditModal = (item: AdminStaticIPInstance) => {
  editingManualInstance.value = item
  showManualCreateModal.value = true
}

const openManualAssignSingle = (item: AdminStaticIPInstance) => {
  assignTargets.value = [item]
  showManualAssignModal.value = true
}

const openManualAssignBatch = () => {
  if (selectedManualInstances.value.length === 0) return
  assignTargets.value = selectedManualInstances.value
  showManualAssignModal.value = true
}

const openReclaimDialog = (item: AdminStaticIPInstance) => {
  if (!canReclaimManualStaticIP(item)) return
  reclaimTarget.value = item
  showReclaimDialog.value = true
}

const handleConfirmReclaim = async () => {
  const target = reclaimTarget.value
  if (!target || reclaimingId.value !== null) return
  reclaimingId.value = target.id
  try {
    await adminAPI.reclaimManualStaticIP(target.id)
    showReclaimDialog.value = false
    reclaimTarget.value = null
    notifySuccess(t('staticIps.manual.messages.reclaimSuccess'))
    await fetchInstances(pagination.page)
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    reclaimingId.value = null
  }
}

const handleManualInstancesChanged = () => {
  selectedManualIds.value = []
  fetchInstances(pagination.page)
}

const handleManualTemplatesUpdated = () => {
  fetchManualTemplates()
  fetchInstances(pagination.page)
}

const handleRenewalsProcessed = () => {
  fetchInstances(pagination.page)
}

const openResetPasswordDialog = (item: AdminStaticIPInstance) => {
  resetPasswordTarget.value = item
  showResetPasswordDialog.value = true
}

const handleConfirmResetPassword = async () => {
  const target = resetPasswordTarget.value
  if (!target || resettingPasswordId.value !== null) return
  resettingPasswordId.value = target.id
  try {
    const res = await adminAPI.resetStaticIPPassword(target.id)
    const updated = res.data?.data as Partial<AdminStaticIPInstance> | undefined
    if (updated) {
      const idx = instances.value.findIndex((row) => row.id === target.id)
      if (idx >= 0) {
        instances.value[idx] = { ...instances.value[idx], ...updated } as AdminStaticIPInstance
      }
      if (detailInstance.value?.id === target.id) {
        detailInstance.value = { ...detailInstance.value, ...updated } as AdminStaticIPInstance
      }
    }
    showResetPasswordDialog.value = false
    resetPasswordTarget.value = null
    notifySuccess(t('staticIps.messages.resetPasswordSuccess'))
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    resettingPasswordId.value = null
  }
}

const openReleaseDialog = (item: AdminStaticIPInstance) => {
  if (isInstanceReleased(item)) return
  releaseTarget.value = item
  releaseReason.value = ''
  showReleaseDialog.value = true
}

const closeReleaseDialog = () => {
  if (releasingId.value !== null) return
  showReleaseDialog.value = false
  releaseTarget.value = null
  releaseReason.value = ''
}

const handleConfirmRelease = async () => {
  const target = releaseTarget.value
  if (!target || isInstanceReleased(target) || releasingId.value !== null) return
  releasingId.value = target.id
  try {
    const trimmedReason = releaseReason.value.trim()
    const res = await adminAPI.releaseStaticIP(
      target.id,
      trimmedReason ? { reason: trimmedReason } : {},
    )
    const updated = res.data?.data as Partial<AdminStaticIPInstance> | undefined
    if (updated) {
      const idx = instances.value.findIndex((row) => row.id === target.id)
      if (idx >= 0) {
        instances.value[idx] = { ...instances.value[idx], ...updated } as AdminStaticIPInstance
      }
      if (detailInstance.value?.id === target.id) {
        detailInstance.value = { ...detailInstance.value, ...updated } as AdminStaticIPInstance
      }
    }
    showReleaseDialog.value = false
    releaseTarget.value = null
    releaseReason.value = ''
    notifySuccess(t('staticIps.messages.releaseSuccess'))
    await fetchInstances(pagination.page)
    if (detailInstance.value?.id === target.id) {
      const refreshed = instances.value.find((row) => row.id === target.id)
      if (refreshed) {
        detailInstance.value = refreshed
      }
    }
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    releasingId.value = null
  }
}

const handleRunExpiryScan = async () => {
  scanningExpiry.value = true
  try {
    const res = await adminAPI.triggerStaticIPExpiryScan()
    const result = res.data?.data as AdminStaticIPExpiryScanResult | undefined
    if (result?.skipped_by_lock) {
      notifySuccess(t('staticIps.messages.expiryScanSkipped'))
    } else {
      notifySuccess(
        t('staticIps.messages.expiryScanSuccess', {
          scanned: result?.scanned_count ?? 0,
          expired: result?.marked_expired_count ?? 0,
          expiringSoon: result?.marked_expiring_soon_count ?? 0,
          reminders: result?.reminders_sent_count ?? 0,
        }),
      )
    }
    fetchInstances(pagination.page)
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    scanningExpiry.value = false
  }
}

const expiryLabel = (expireAt?: string) => {
  const info = formatExpiryRemaining(expireAt)
  if (info.state === 'none') return t('staticIps.expiry.none')
  if (info.state === 'expired') return t('staticIps.expiry.expired')
  if (info.days > 0) {
    return t('staticIps.expiry.daysHours', { days: info.days, hours: info.hours })
  }
  if (info.hours > 0) {
    return t('staticIps.expiry.hoursOnly', { hours: info.hours })
  }
  return t('staticIps.expiry.lessThanHour')
}

const expiryTextClass = (expireAt?: string) => {
  const info = formatExpiryRemaining(expireAt)
  if (info.state === 'expired') return 'text-rose-600 dark:text-rose-400'
  if (info.state === 'expiring_soon') return 'text-amber-600 dark:text-amber-400'
  return 'text-muted-foreground'
}

const copyText = async (value: string) => {
  if (!value || value === '-') return
  try {
    await navigator.clipboard.writeText(value)
    notifySuccess(t('staticIps.copied'))
  } catch {
    notifyError(t('staticIps.copyFailed'))
  }
}

const showDetailDialog = ref(false)
const detailInstance = ref<AdminStaticIPInstance | null>(null)

const openDetailDialog = (item: AdminStaticIPInstance) => {
  detailInstance.value = item
  showDetailDialog.value = true
}

const detailConnectionString = computed(() =>
  detailInstance.value ? formatStaticIPConnectionString(detailInstance.value) : '-',
)

const detailAuthMode = computed(() => extractStaticIPAuthMode(detailInstance.value))

const detailAuthModeLabel = computed(() => {
  switch (detailAuthMode.value) {
    case 'userpass':
      return t('staticIps.detailDialog.authModeUserpass')
    case 'whitelist':
      return t('staticIps.detailDialog.authModeWhitelist')
    default:
      return detailAuthMode.value
  }
})

const detailISPName = computed(() => extractStaticIPISPName(detailInstance.value))
const detailPorts = computed(() => extractStaticIPPorts(detailInstance.value))

const formatInstanceRegion = (item: AdminStaticIPInstance) =>
  formatStaticIPRegion(item, {
    locale: locale.value,
    randomCityLabel: t('staticIpSupply.common.randomCity'),
  })

const formatInstanceProxyType = (proxyType?: string) => {
  const labelKey = getStaticIPProxyTypeLabelKey(proxyType)
  if (labelKey) return t(labelKey)
  return proxyType || ''
}

const formatDetailSpecSummary = (item: AdminStaticIPInstance) =>
  formatStaticIPSpecSummary(
    {
      spec_key: item.spec_key,
      country_code: item.country_code,
      city_code: item.city_code,
      bandwidth_mbps: item.mbps,
    },
    {
      locale: locale.value,
      randomCityLabel: t('staticIpSupply.common.randomCity'),
      includeDuration: false,
    },
  )

const showBindingDialog = ref(false)
const loadingProducts = ref(false)
const loadingSkus = ref(false)
const loadingBinding = ref(false)
const loadingRenewPlans = ref(false)
const loadingCatalog = ref(false)
const savingBinding = ref(false)
const savingPlansOnly = ref(false)

const products = ref<AdminProduct[]>([])
const productSearchKeyword = ref('')
const productPagination = reactive({
  page: 1,
  page_size: 20,
  total: 0,
  total_page: 1,
})
const productSkus = ref<AdminProductSKU[]>([])
const existingBinding = ref<AdminStaticIPBindingView | null>(null)
const loadedRenewPlansSpecKey = ref('')

const catalogPackages = ref<AdminStaticProxyPackage[]>([])
const catalogProducts = ref<AdminStaticProxyProduct[]>([])
const catalogAreas = ref<AdminStaticProxyAreaNode[]>([])

const flattenedAreas = computed(() => flattenStaticProxyAreas(catalogAreas.value, locale.value))

const selectedProductId = ref('')
const selectedSkuId = ref('')
const selectedConnectionId = ref('')
const catalogProxyTypeFilter = ref(ALL_VALUE)
const selectedCatalogProductKey = ref('')
const selectedCatalogPackageId = ref('')
const selectedCatalogAreaKey = ref('')

const bindingForm = reactive({
  spec: {
    proxy_type: '',
    area_code: '',
    area_name: '',
    country_code: '',
    country_name: '',
    city_code: '',
    city_name: '',
    setmeal_id: '',
    duration_days: 30,
    native_type: 0,
    mbps: 0,
    is_special_offer: false,
    protocol: 'socks5',
    upstream_product_id: '',
  },
  upstream_price: '',
  local_price_amount: '',
  local_cost_price_amount: '',
  auto_pricing: true,
})

const renewPlanDrafts = ref<StaticIPRenewPlanDraft[]>([])

const selectedConnection = computed(() => {
  const id = Number(selectedConnectionId.value)
  if (!id) return null
  return connections.value.find((conn) => conn.id === id) || null
})

const selectedConnectionPricing = computed(() =>
  extractStaticIPPricingConfig(selectedConnection.value?.extra_config),
)

const base30dUpstreamPrice = computed(() => {
  const plan30d = renewPlanDrafts.value.find((plan) => {
    const days = Math.trunc(Number(plan.duration_days))
    const price = Number(String(plan.upstream_price ?? '').trim())
    return days === 30 && Number.isFinite(price) && price > 0
  })
  if (plan30d) {
    return plan30d.upstream_price
  }
  const bindingDays = Math.trunc(Number(bindingForm.spec.duration_days))
  const bindingPrice = Number(String(bindingForm.upstream_price ?? '').trim())
  if (bindingDays === 30 && Number.isFinite(bindingPrice) && bindingPrice > 0) {
    return bindingForm.upstream_price
  }
  return undefined
})

const initialLocalPricePreview = computed(() => {
  if (!selectedConnection.value) return null
  const pricing = selectedConnectionPricing.value
  return calculateLocalPricePreview(
    bindingForm.upstream_price,
    selectedConnection.value.exchange_rate,
    selectedConnection.value.price_markup_percent,
    selectedConnection.value.price_rounding_mode,
    {
      durationDays: bindingForm.spec.duration_days,
      base30dUpstreamPrice: base30dUpstreamPrice.value,
      minProfitPer30d: pricing?.min_profit_per_30d,
      durationDiscounts: pricing?.duration_discounts,
    },
  )
})

const previewRenewPlanPrice = (plan: StaticIPRenewPlanDraft) => {
  if (!selectedConnection.value) return null
  const pricing = selectedConnectionPricing.value
  return calculateLocalPricePreview(
    plan.upstream_price,
    selectedConnection.value.exchange_rate,
    selectedConnection.value.price_markup_percent,
    selectedConnection.value.price_rounding_mode,
    {
      durationDays: plan.duration_days,
      base30dUpstreamPrice: base30dUpstreamPrice.value,
      minProfitPer30d: pricing?.min_profit_per_30d,
      durationDiscounts: pricing?.duration_discounts,
    },
  )
}

const mapRenewPlansToDrafts = (plans: AdminStaticIPRenewPlan[]): StaticIPRenewPlanDraft[] =>
  plans.map((plan, idx) => ({
    provider_plan_id: plan.provider_plan_id || '',
    name: plan.name || '',
    duration_days: plan.duration_days ?? 30,
    upstream_price: plan.upstream_price !== undefined && plan.upstream_price !== null ? String(plan.upstream_price) : '',
    upstream_currency: plan.upstream_currency || 'USD',
    price_amount: plan.price_amount !== undefined && plan.price_amount !== null ? String(plan.price_amount) : '',
    currency: plan.currency || '',
    auto_pricing: Boolean(plan.auto_pricing),
    is_active: plan.is_active !== false,
    sort_order: plan.sort_order ?? idx,
  }))

const computeSpecKeyFromForm = (): string => {
  const proxyType = bindingForm.spec.proxy_type.trim().toLowerCase()
  const areaCode = bindingForm.spec.area_code.trim()
  const countryCode = bindingForm.spec.country_code.trim()
  const cityCode = bindingForm.spec.city_code.trim()
  if (!areaCode && !countryCode && !cityCode) {
    return ''
  }
  const nativeType = Math.max(0, Math.trunc(Number(bindingForm.spec.native_type) || 0))
  const mbps = Math.max(0, Math.trunc(Number(bindingForm.spec.mbps) || 0))
  return `${proxyType}:${areaCode}:${countryCode}:${cityCode}:${nativeType}:${mbps}`
}

const resolveBindingSpecKey = (): string | undefined => {
  const computedKey = computeSpecKeyFromForm()
  if (existingBinding.value?.spec_key) {
    const existing = existingBinding.value.spec
    const unchanged =
      existing &&
      (existing.proxy_type || '').trim().toLowerCase() === bindingForm.spec.proxy_type.trim().toLowerCase() &&
      (existing.area_code || '').trim() === bindingForm.spec.area_code.trim() &&
      (existing.country_code || '').trim() === bindingForm.spec.country_code.trim() &&
      (existing.city_code || '').trim() === bindingForm.spec.city_code.trim() &&
      (existing.native_type ?? 0) === Math.max(0, Math.trunc(Number(bindingForm.spec.native_type) || 0)) &&
      (existing.mbps ?? 0) === Math.max(0, Math.trunc(Number(bindingForm.spec.mbps) || 0))
    if (unchanged || !computedKey) {
      return existingBinding.value.spec_key
    }
  }
  return computedKey || loadedRenewPlansSpecKey.value || existingBinding.value?.spec_key || undefined
}

const fetchExistingRenewPlansForBinding = async (connectionId: number, skuId: number) => {
  if (!connectionId || !skuId) {
    renewPlanDrafts.value = []
    loadedRenewPlansSpecKey.value = ''
    return
  }
  loadingRenewPlans.value = true
  try {
    const res = await adminAPI.getStaticIPRenewPlans(
      { connection_id: connectionId, local_sku_id: skuId },
      [404],
    )
    const plans = (res.data?.data || []) as AdminStaticIPRenewPlan[]
    renewPlanDrafts.value = mapRenewPlansToDrafts(plans)
    loadedRenewPlansSpecKey.value = plans.find((p) => String(p.spec_key || '').trim())?.spec_key?.trim() || ''
  } catch (err: any) {
    if (err?.statusCode !== 404) {
      notifyUnhandledError(err)
    }
  } finally {
    loadingRenewPlans.value = false
  }
}

const resetBindingSpecAndPlans = () => {
  existingBinding.value = null
  loadedRenewPlansSpecKey.value = ''
  Object.assign(bindingForm.spec, {
    proxy_type: '',
    area_code: '',
    area_name: '',
    country_code: '',
    country_name: '',
    city_code: '',
    city_name: '',
    setmeal_id: '',
    duration_days: 30,
    native_type: 0,
    mbps: 0,
    is_special_offer: false,
    protocol: 'socks5',
    upstream_product_id: '',
  })
  bindingForm.upstream_price = ''
  bindingForm.local_price_amount = ''
  bindingForm.local_cost_price_amount = ''
  bindingForm.auto_pricing = true
  renewPlanDrafts.value = []
  selectedCatalogProductKey.value = ''
  selectedCatalogPackageId.value = ''
  selectedCatalogAreaKey.value = ''
}

const applyBindingView = (view: AdminStaticIPBindingView) => {
  existingBinding.value = view
  if (view.connection_id) {
    selectedConnectionId.value = String(view.connection_id)
  }
  Object.assign(bindingForm.spec, {
    proxy_type: view.spec?.proxy_type || '',
    area_code: view.spec?.area_code || '',
    area_name: view.spec?.area_name || '',
    country_code: view.spec?.country_code || '',
    country_name: view.spec?.country_name || '',
    city_code: view.spec?.city_code || '',
    city_name: view.spec?.city_name || '',
    setmeal_id: view.spec?.setmeal_id || '',
    duration_days: view.spec?.duration_days ?? 30,
    native_type: view.spec?.native_type ?? 0,
    mbps: view.spec?.mbps ?? 0,
    is_special_offer: Boolean(view.spec?.is_special_offer),
    protocol: view.spec?.protocol || 'socks5',
    upstream_product_id: view.spec?.upstream_product_id || '',
  })
  bindingForm.upstream_price = view.upstream_price !== undefined && view.upstream_price !== null ? String(view.upstream_price) : ''
  bindingForm.local_price_amount = view.local_price_amount !== undefined && view.local_price_amount !== null ? String(view.local_price_amount) : ''
  bindingForm.local_cost_price_amount = view.local_cost_price_amount !== undefined && view.local_cost_price_amount !== null ? String(view.local_cost_price_amount) : ''
  bindingForm.auto_pricing = false

  renewPlanDrafts.value = mapRenewPlansToDrafts(view.renew_plans || [])
  loadedRenewPlansSpecKey.value = view.spec_key || ''
}

const fetchProductsForBinding = async (page = 1) => {
  if (!canViewProducts.value) {
    products.value = []
    return
  }
  loadingProducts.value = true
  try {
    const keyword = productSearchKeyword.value.trim()
    const res = await adminAPI.getProducts({
      page,
      page_size: productPagination.page_size,
      search: keyword || undefined,
    })
    products.value = (res.data?.data || []) as AdminProduct[]
    const p = res.data?.pagination
    if (p) {
      productPagination.page = p.page
      productPagination.page_size = p.page_size
      productPagination.total = p.total
      productPagination.total_page = Math.max(1, p.total_page || 1)
    } else {
      productPagination.page = page
      productPagination.total = products.value.length
      productPagination.total_page = 1
    }
  } catch (err: any) {
    products.value = []
    notifyUnhandledError(err)
  } finally {
    loadingProducts.value = false
  }
}

const handleProductSearchEnter = (event: KeyboardEvent) => {
  if (event.isComposing || event.keyCode === 229) return
  event.preventDefault()
  void fetchProductsForBinding(1)
}

const handleBindingConnectionChange = async (connIdStr: string) => {
  selectedConnectionId.value = connIdStr
  const connId = Number(connIdStr)
  const skuId = Number(selectedSkuId.value)
  if (connId && skuId) {
    await fetchExistingRenewPlansForBinding(connId, skuId)
  }
}

const handleSelectProduct = async (productIdStr: string) => {
  selectedProductId.value = productIdStr
  selectedSkuId.value = ''
  productSkus.value = []
  resetBindingSpecAndPlans()

  const productId = Number(productIdStr)
  if (!productId) return

  loadingSkus.value = true
  try {
    const res = await adminAPI.getProduct(productId)
    const detail = res.data?.data as AdminProduct | undefined
    const skus = detail?.skus || []
    productSkus.value = skus
    if (skus.length === 1 && skus[0]) {
      await handleSelectSku(String(skus[0].id))
    }
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    loadingSkus.value = false
  }
}

const handleSelectSku = async (skuIdStr: string) => {
  selectedSkuId.value = skuIdStr
  resetBindingSpecAndPlans()

  const skuId = Number(skuIdStr)
  if (!skuId) return

  loadingBinding.value = true
  try {
    const res = await adminAPI.getStaticIPBinding(skuId)
    const view = res.data?.data as AdminStaticIPBindingView | undefined
    if (view) {
      applyBindingView(view)
    }
  } catch (err: any) {
    existingBinding.value = null
    if (err?.statusCode !== 404) {
      notifyUnhandledError(err)
    }
  } finally {
    loadingBinding.value = false
  }

  const activeConnectionId = Number(selectedConnectionId.value)
  if (activeConnectionId) {
    await fetchExistingRenewPlansForBinding(activeConnectionId, skuId)
  }
}

const openBindingDialog = async () => {
  if (!canBindSKU.value) return
  showBindingDialog.value = true
  selectedProductId.value = ''
  selectedSkuId.value = ''
  productSearchKeyword.value = ''
  productSkus.value = []
  catalogPackages.value = []
  catalogProducts.value = []
  catalogAreas.value = []
  catalogProxyTypeFilter.value = ALL_VALUE
  resetBindingSpecAndPlans()

  const defaultStaticConn = sortedConnections.value.find((c) => isStaticProxyProtocol(c.protocol))
  selectedConnectionId.value = defaultStaticConn
    ? String(defaultStaticConn.id)
    : sortedConnections.value[0]
      ? String(sortedConnections.value[0].id)
      : ''

  await fetchProductsForBinding(1)
}

const handleLoadCatalog = async () => {
  const connectionId = Number(selectedConnectionId.value)
  if (!connectionId) {
    notifyError(t('staticIps.messages.selectConnectionFirst'))
    return
  }

  const proxyType = catalogProxyTypeFilter.value === ALL_VALUE ? undefined : catalogProxyTypeFilter.value
  const params = proxyType ? { connection_id: connectionId, proxy_type: proxyType } : { connection_id: connectionId }

  loadingCatalog.value = true
  try {
    const [pkgRes, prodRes, areaRes] = await Promise.all([
      adminAPI.getStaticIPCatalogPackages(params),
      adminAPI.getStaticIPCatalogProducts(params),
      adminAPI.getStaticIPCatalogAreas(params),
    ])
    catalogPackages.value = (pkgRes.data?.data || []) as AdminStaticProxyPackage[]
    catalogProducts.value = (prodRes.data?.data || []) as AdminStaticProxyProduct[]
    catalogAreas.value = (areaRes.data?.data || []) as AdminStaticProxyAreaNode[]
    selectedCatalogProductKey.value = ''
    selectedCatalogPackageId.value = ''
    selectedCatalogAreaKey.value = ''

    notifySuccess(
      t('staticIps.messages.catalogLoadedSummary', {
        products: catalogProducts.value.length,
        packages: catalogPackages.value.length,
        areas: flattenedAreas.value.length,
      }),
    )
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    loadingCatalog.value = false
  }
}

const handleSelectCatalogProduct = (key: string) => {
  selectedCatalogProductKey.value = key
  const idx = Number(key)
  const item = catalogProducts.value[idx]
  if (!item) return

  bindingForm.spec.upstream_product_id = item.id || ''
  if (item.proxy_type) bindingForm.spec.proxy_type = item.proxy_type
  if (item.area_code) bindingForm.spec.area_code = item.area_code
  if (item.area_name) bindingForm.spec.area_name = item.area_name
  if (item.country_code) bindingForm.spec.country_code = item.country_code
  if (item.country_name) bindingForm.spec.country_name = item.country_name
  if (item.city_code) bindingForm.spec.city_code = item.city_code
  if (item.city_name) bindingForm.spec.city_name = item.city_name
  if (item.protocol) bindingForm.spec.protocol = item.protocol
  if (item.price) bindingForm.upstream_price = item.price
}

const handleSelectCatalogPackage = (pkgId: string) => {
  selectedCatalogPackageId.value = pkgId
  const pkg = catalogPackages.value.find((item) => item.id === pkgId)
  if (!pkg) return
  bindingForm.spec.setmeal_id = pkg.id
  if (pkg.duration_days > 0) {
    bindingForm.spec.duration_days = pkg.duration_days
  }
}

const handleSelectCatalogArea = (areaKey: string) => {
  selectedCatalogAreaKey.value = areaKey
  const area = flattenedAreas.value.find((item) => item.key === areaKey)
  if (!area) return
  if (area.area_code) bindingForm.spec.area_code = area.area_code
  if (area.area_name) bindingForm.spec.area_name = area.area_name
  if (area.country_code) bindingForm.spec.country_code = area.country_code
  if (area.country_name) bindingForm.spec.country_name = area.country_name
  if (area.city_code) bindingForm.spec.city_code = area.city_code
  if (area.city_name) bindingForm.spec.city_name = area.city_name
}

const addRenewPlanRow = () => {
  renewPlanDrafts.value.push(createEmptyRenewPlanDraft(renewPlanDrafts.value.length))
}

const removeRenewPlanRow = (index: number) => {
  renewPlanDrafts.value.splice(index, 1)
}

const fillRenewPlansFromPackages = () => {
  if (catalogPackages.value.length === 0) return
  renewPlanDrafts.value = catalogPackages.value.map((pkg, index) => ({
    provider_plan_id: pkg.id,
    name: pkg.name || t('staticIps.durationDays', { days: pkg.duration_days }),
    duration_days: pkg.duration_days > 0 ? pkg.duration_days : 30,
    upstream_price: bindingForm.upstream_price || '',
    upstream_currency: 'USD',
    price_amount: '',
    currency: '',
    auto_pricing: true,
    is_active: true,
    sort_order: index,
  }))
}

const validateRenewPlans = (): boolean => {
  for (let i = 0; i < renewPlanDrafts.value.length; i += 1) {
    const plan = renewPlanDrafts.value[i]
    if (!plan) continue
    if (!String(plan.provider_plan_id || '').trim() || Number(plan.duration_days) <= 0) {
      notifyError(t('staticIps.messages.renewPlanValidationFailed', { index: i + 1 }))
      return false
    }
  }
  return true
}

const handleSaveBindingAndPlans = async () => {
  if (!selectedConnectionId.value) {
    notifyError(t('staticIps.messages.selectConnectionFirst'))
    return
  }
  if (!selectedProductId.value || !selectedSkuId.value) {
    notifyError(t('staticIps.messages.selectProductAndSkuFirst'))
    return
  }
  if (
    !bindingForm.spec.area_code.trim() ||
    !bindingForm.spec.country_code.trim() ||
    !bindingForm.spec.city_code.trim() ||
    !bindingForm.spec.setmeal_id.trim()
  ) {
    notifyError(t('staticIps.messages.specRequiredFields'))
    return
  }
  if (!validateRenewPlans()) return

  savingBinding.value = true
  try {
    const payload = buildBindSKUPayload({
      connection_id: selectedConnectionId.value,
      local_product_id: selectedProductId.value,
      local_sku_id: selectedSkuId.value,
      spec: bindingForm.spec,
      upstream_price: bindingForm.upstream_price,
      local_price_amount: bindingForm.local_price_amount,
      local_cost_price_amount: bindingForm.local_cost_price_amount,
      auto_pricing: bindingForm.auto_pricing,
      replace_renew_plans: true,
      renew_plans: renewPlanDrafts.value,
    })
    const res = await adminAPI.bindStaticIPSKU(payload)
    const view = res.data?.data as AdminStaticIPBindingView | undefined
    if (view) {
      applyBindingView(view)
    }
    notifySuccess(t('staticIps.messages.bindSaveSuccess'))
    fetchInstances(pagination.page)
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    savingBinding.value = false
  }
}

const handleSaveRenewPlansOnly = async () => {
  if (!selectedConnectionId.value) {
    notifyError(t('staticIps.messages.selectConnectionFirst'))
    return
  }
  if (!selectedSkuId.value) {
    notifyError(t('staticIps.messages.selectProductAndSkuFirst'))
    return
  }
  if (!validateRenewPlans()) return

  savingPlansOnly.value = true
  try {
    const resolvedSpecKey = resolveBindingSpecKey()
    const payload = buildSaveRenewPlansPayload({
      connection_id: selectedConnectionId.value,
      local_product_id: selectedProductId.value || undefined,
      local_sku_id: selectedSkuId.value,
      spec_key: resolvedSpecKey,
      renew_plans: renewPlanDrafts.value,
    })
    const res = await adminAPI.saveStaticIPRenewPlans(payload)
    const savedPlans = (res.data?.data || []) as AdminStaticIPRenewPlan[]
    if (Array.isArray(savedPlans)) {
      renewPlanDrafts.value = mapRenewPlansToDrafts(savedPlans)
      loadedRenewPlansSpecKey.value =
        savedPlans.find((p) => String(p.spec_key || '').trim())?.spec_key?.trim() || resolvedSpecKey || ''
    }
    notifySuccess(t('staticIps.messages.renewPlansSaveSuccess'))
    fetchInstances(pagination.page)
  } catch (err: any) {
    notifyUnhandledError(err)
  } finally {
    savingPlansOnly.value = false
  }
}

const formatSkuOptionLabel = (sku: AdminProductSKU) => {
  const specText = formatSkuSpecValues(sku.spec_values, locale.value)
  const code = sku.sku_code || `#${sku.id}`
  return specText ? `${code} (${specText}) · ${sku.price_amount}` : `${code} · ${sku.price_amount}`
}

watch(
  () => route.query,
  (nextQuery) => {
    if (suppressRouteQueryWatch) return
    if (!applyRouteQuery(nextQuery as Record<string, unknown>)) return
    fetchInstances(1)
  },
)

onMounted(async () => {
  applyRouteQuery(route.query as Record<string, unknown>)
  const tasks: Promise<unknown>[] = [fetchInstances(1)]
  if (canViewConnections.value) {
    tasks.unshift(fetchConnections())
  }
  if (canViewManualTemplates.value) {
    tasks.push(fetchManualTemplates())
  }
  if (canViewManualRenewals.value) {
    tasks.push(fetchPendingRenewalsCount())
  }
  await Promise.all(tasks)
})
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
      <div>
        <h1 class="text-2xl font-semibold">{{ t('staticIps.title') }}</h1>
        <p class="mt-1 text-sm text-muted-foreground">{{ t('staticIps.subtitle') }}</p>
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <Button
          v-if="canCreateManualInstance"
          type="button"
          data-testid="static-ip-create-manual-btn"
          @click="openManualCreateModal"
        >
          <Plus class="mr-1.5 h-4 w-4" aria-hidden="true" />
          {{ t('staticIps.manual.actions.createBtn') }}
        </Button>
        <Button
          v-if="canBatchImportManualInstances"
          type="button"
          variant="outline"
          data-testid="static-ip-batch-import-btn"
          @click="showManualBatchImportModal = true"
        >
          <Upload class="mr-1.5 h-4 w-4" aria-hidden="true" />
          {{ t('staticIps.manual.actions.batchImportBtn') }}
        </Button>
        <Button
          v-if="canViewManualTemplates"
          type="button"
          variant="outline"
          data-testid="static-ip-templates-btn"
          @click="showManualTemplatesModal = true"
        >
          <Layers class="mr-1.5 h-4 w-4" aria-hidden="true" />
          {{ t('staticIps.manual.actions.templatesBtn') }}
        </Button>
        <Button
          v-if="canBatchAssignManualInstances && selectedManualInstances.length > 0"
          type="button"
          variant="secondary"
          data-testid="static-ip-batch-assign-btn"
          @click="openManualAssignBatch"
        >
          <UserPlus class="mr-1.5 h-4 w-4" aria-hidden="true" />
          {{ t('staticIps.manual.actions.batchAssignBtn', { count: selectedManualInstances.length }) }}
        </Button>
        <Button v-if="canBindSKU" type="button" variant="outline" @click="openBindingDialog">
          {{ t('staticIps.bindSkuButton') }}
        </Button>
        <Button
          v-if="canRunExpiryScan"
          type="button"
          variant="outline"
          :disabled="scanningExpiry"
          @click="handleRunExpiryScan"
        >
          {{ scanningExpiry ? t('staticIps.expiryScanning') : t('staticIps.expiryScanButton') }}
        </Button>
        <Button type="button" variant="outline" :disabled="loading" @click="activeTab === 'renewals' ? renewalsTabRef?.refresh() : fetchInstances(pagination.page)">
          <RefreshCw class="mr-1.5 h-4 w-4" :class="loading ? 'animate-spin' : ''" aria-hidden="true" />
          {{ t('staticIps.refresh') }}
        </Button>
      </div>
    </div>

    <Tabs v-model="activeTab" class="space-y-4">
      <TabsList v-if="canViewManualRenewals" class="w-fit" data-testid="static-ip-main-tabs">
        <TabsTrigger value="instances" data-testid="static-ip-tab-instances">
          {{ t('staticIps.manual.tabs.instances') }}
        </TabsTrigger>
        <TabsTrigger value="renewals" data-testid="static-ip-tab-renewals" class="gap-1.5">
          <span>{{ t('staticIps.manual.tabs.renewals') }}</span>
          <Badge
            v-if="pendingRenewalsCount > 0"
            variant="destructive"
            class="h-5 min-w-5 px-1.5 text-[11px]"
            data-testid="static-ip-renewals-badge"
          >
            {{ pendingRenewalsCount }}
          </Badge>
        </TabsTrigger>
      </TabsList>

      <TabsContent value="instances" class="mt-0 space-y-4">
    <search class="block rounded-xl border border-border bg-card p-4">
      <form
        class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4 xl:grid-cols-5"
        @submit.prevent="handleSearch"
      >
        <div>
          <Select v-model="filters.source_type">
            <SelectTrigger class="h-9 w-full" data-testid="static-ip-filter-source-type">
              <SelectValue :placeholder="t('staticIps.manual.filters.sourceType')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem :value="ALL_VALUE">{{ t('staticIps.manual.source.all') }}</SelectItem>
              <SelectItem value="upstream">{{ t('staticIps.manual.source.upstream') }}</SelectItem>
              <SelectItem value="manual">{{ t('staticIps.manual.source.manual') }}</SelectItem>
            </SelectContent>
          </Select>
        </div>

        <div>
          <Select v-model="filters.status">
            <SelectTrigger class="h-9 w-full">
              <SelectValue :placeholder="t('staticIps.filters.status')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem :value="ALL_VALUE">{{ t('staticIps.status.all') }}</SelectItem>
              <SelectItem v-for="status in STATIC_IP_STATUSES" :key="status" :value="status">
                {{ t(getStaticIPStatusMeta(status).labelKey) }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>

        <div v-if="canViewConnections">
          <Select v-model="filters.connection_id">
            <SelectTrigger class="h-9 w-full">
              <SelectValue :placeholder="t('staticIps.filters.connection')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem :value="ALL_VALUE">{{ t('staticIps.filters.allConnections') }}</SelectItem>
              <SelectItem v-for="conn in sortedConnections" :key="conn.id" :value="String(conn.id)">
                {{ conn.name }} ({{ conn.protocol || 'dujiao-next' }})
              </SelectItem>
            </SelectContent>
          </Select>
        </div>

        <Input
          v-model="filters.user_email"
          type="search"
          name="user_email"
          class="h-9"
          autocorrect="off"
          autocapitalize="none"
          spellcheck="false"
          enterkeyhint="search"
          data-testid="static-ip-filter-user-email"
          :aria-label="t('staticIps.filters.userEmail')"
          :placeholder="t('staticIps.filters.userEmail')"
        />

        <Input
          v-model="filters.order_no"
          name="order_no"
          class="h-9"
          autocorrect="off"
          autocapitalize="none"
          spellcheck="false"
          enterkeyhint="search"
          :aria-label="t('staticIps.filters.orderNo')"
          :placeholder="t('staticIps.filters.orderNo')"
        />

        <Input
          v-model="filters.upstream_order_no"
          name="upstream_order_no"
          class="h-9"
          autocorrect="off"
          autocapitalize="none"
          spellcheck="false"
          enterkeyhint="search"
          data-testid="static-ip-filter-upstream-order-no"
          :aria-label="t('staticIps.filters.upstreamOrderNo')"
          :placeholder="t('staticIps.filters.upstreamOrderNo')"
        />

        <Input
          v-model="filters.country_code"
          name="country_code"
          list="static-ip-country-code-options"
          class="h-9"
          autocorrect="off"
          autocapitalize="none"
          spellcheck="false"
          enterkeyhint="search"
          data-testid="static-ip-filter-country-code"
          :aria-label="t('staticIps.filters.countryCode')"
          :placeholder="t('staticIps.filters.countryCode')"
        />

        <Input
          v-model="filters.exit_ip"
          name="exit_ip"
          class="h-9"
          autocorrect="off"
          autocapitalize="none"
          spellcheck="false"
          enterkeyhint="search"
          :aria-label="t('staticIps.filters.exitIp')"
          :placeholder="t('staticIps.filters.exitIp')"
        />

        <Input
          v-model="filters.keyword"
          type="search"
          name="keyword"
          class="h-9"
          autocorrect="off"
          autocapitalize="none"
          spellcheck="false"
          enterkeyhint="search"
          :aria-label="t('staticIps.filters.keyword')"
          :placeholder="t('staticIps.filters.keyword')"
        />

        <div class="flex items-center gap-2">
          <Button type="submit" class="h-9 flex-1">{{ t('staticIps.filters.search') }}</Button>
          <Button type="button" class="h-9" variant="outline" @click="handleResetFilters">{{ t('staticIps.filters.reset') }}</Button>
        </div>
      </form>
      <datalist id="static-ip-country-code-options">
        <option
          v-for="code in COUNTRY_CODE_OPTIONS"
          :key="code"
          :value="code"
          :label="`${getStaticIPCountryName(code, '', locale)} (${code})`"
        />
      </datalist>
      <div
        v-if="filters.procurement_order_id || filters.order_id || filters.user_id"
        class="mt-3 flex flex-wrap items-center gap-2 border-t border-border/60 pt-3"
      >
        <span
          v-if="filters.procurement_order_id"
          class="inline-flex items-center gap-1.5 rounded-full border border-primary/30 bg-primary/10 px-3 py-1 text-xs font-medium text-primary"
          data-testid="static-ip-active-procurement-filter"
        >
          <span>{{ t('staticIps.filters.activeProcurementOrderId', { id: filters.procurement_order_id }) }}</span>
          <button
            type="button"
            class="inline-flex h-4 w-4 items-center justify-center rounded-full hover:bg-primary/20 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            :aria-label="t('staticIps.filters.clearFilter')"
            @click="clearScopedFilter('procurement_order_id')"
          >
            ×
          </button>
        </span>
        <span
          v-if="filters.order_id"
          class="inline-flex items-center gap-1.5 rounded-full border border-primary/30 bg-primary/10 px-3 py-1 text-xs font-medium text-primary"
          data-testid="static-ip-active-order-id-filter"
        >
          <span>{{ t('staticIps.filters.activeOrderId', { id: filters.order_id }) }}</span>
          <button
            type="button"
            class="inline-flex h-4 w-4 items-center justify-center rounded-full hover:bg-primary/20 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            :aria-label="t('staticIps.filters.clearFilter')"
            @click="clearScopedFilter('order_id')"
          >
            ×
          </button>
        </span>
        <span
          v-if="filters.user_id"
          class="inline-flex items-center gap-1.5 rounded-full border border-primary/30 bg-primary/10 px-3 py-1 text-xs font-medium text-primary"
          data-testid="static-ip-active-user-id-filter"
        >
          <span>{{ t('staticIps.filters.activeUserId', { id: filters.user_id }) }}</span>
          <button
            type="button"
            class="inline-flex h-4 w-4 items-center justify-center rounded-full hover:bg-primary/20 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            :aria-label="t('staticIps.filters.clearFilter')"
            @click="clearScopedFilter('user_id')"
          >
            ×
          </button>
        </span>
      </div>
    </search>

    <div class="overflow-x-auto rounded-xl border border-border bg-card">
      <Table class="min-w-[1160px]">
        <TableHeader class="border-b border-border bg-muted/40 text-xs uppercase text-muted-foreground">
          <TableRow>
            <TableHead v-if="canBatchAssignManualInstances" scope="col" class="w-10 px-3 py-3">
              <Checkbox
                :model-value="allAssignableSelected"
                :disabled="assignableRowsOnPage.length === 0"
                :aria-label="t('staticIps.manual.actions.selectAllAssignable')"
                @update:model-value="toggleSelectAllAssignable"
              />
            </TableHead>
            <TableHead scope="col" class="px-4 py-3">{{ t('staticIps.columns.id') }}</TableHead>
            <TableHead scope="col" class="min-w-[160px] px-4 py-3">{{ t('staticIps.columns.orderNo') }}</TableHead>
            <TableHead scope="col" class="min-w-[160px] px-4 py-3">{{ t('staticIps.columns.user') }}</TableHead>
            <TableHead scope="col" class="min-w-[150px] px-4 py-3">{{ t('staticIps.columns.connection') }}</TableHead>
            <TableHead scope="col" class="min-w-[130px] px-4 py-3">{{ t('staticIps.columns.region') }}</TableHead>
            <TableHead scope="col" class="min-w-[170px] px-4 py-3">{{ t('staticIps.columns.endpoint') }}</TableHead>
            <TableHead scope="col" class="px-4 py-3">{{ t('staticIps.columns.status') }}</TableHead>
            <TableHead scope="col" class="min-w-[150px] px-4 py-3">{{ t('staticIps.columns.expiry') }}</TableHead>
            <TableHead scope="col" class="min-w-[130px] px-4 py-3">{{ t('staticIps.columns.renew') }}</TableHead>
            <TableHead scope="col" class="min-w-[180px] px-4 py-3 text-right">{{ t('staticIps.columns.actions') }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody class="divide-y divide-border">
          <TableRow v-if="loading">
            <TableCell :colspan="tableColspan" class="p-0">
              <TableSkeleton :columns="tableColspan" :rows="5" />
            </TableCell>
          </TableRow>
          <TableRow v-else-if="instances.length === 0">
            <TableCell :colspan="tableColspan" class="px-6 py-8 text-center text-muted-foreground">
              {{ t('staticIps.empty') }}
            </TableCell>
          </TableRow>
          <TableRow v-for="item in instances" :key="item.id" class="hover:bg-muted/30">
            <TableCell v-if="canBatchAssignManualInstances" class="px-3 py-3">
              <Checkbox
                v-if="canAssignManualStaticIP(item)"
                :model-value="selectedManualIds.includes(item.id)"
                :aria-label="t('staticIps.manual.actions.selectInstance', { id: item.id })"
                @update:model-value="(val) => toggleManualRowSelection(item.id, val)"
              />
            </TableCell>
            <TableCell class="px-4 py-3">
              <IdCell :value="item.id" />
            </TableCell>
            <TableCell class="px-4 py-3 text-xs font-mono">
              <div>
                <RouterLink
                  v-if="item.order_no && canViewOrders"
                  :to="{ path: '/orders', query: { order_no: item.order_no } }"
                  class="text-primary hover:underline"
                >
                  {{ item.order_no }}
                </RouterLink>
                <span v-else-if="item.order_no" class="text-foreground">{{ item.order_no }}</span>
                <span v-else class="text-muted-foreground">-</span>
              </div>
              <div
                v-if="item.upstream_order_no"
                class="mt-0.5 text-[11px] text-muted-foreground"
                data-testid="admin-static-ip-upstream-order-no"
              >
                {{ item.upstream_order_no }}
              </div>
              <div
                v-if="(item.procurement_order_id > 0 || item.upstream_order_no) && canViewProcurementOrders"
                class="mt-0.5"
              >
                <RouterLink
                  :to="buildProcurementOrdersRouteLocation({ id: item.procurement_order_id, upstream_order_no: item.upstream_order_no, order_no: item.order_no })"
                  class="font-sans text-[11px] text-primary hover:underline"
                  data-testid="static-ip-view-procurement-link"
                >
                  {{ item.procurement_order_id > 0 ? t('staticIps.viewProcurementWithId', { id: item.procurement_order_id }) : t('staticIps.viewProcurement') }}
                </RouterLink>
              </div>
            </TableCell>
            <TableCell class="px-4 py-3 text-xs">
              <div v-if="item.user_id" class="space-y-0.5">
                <RouterLink
                  v-if="item.user_id && canViewUsers"
                  :to="`/users/${item.user_id}`"
                  class="block break-all font-medium text-primary hover:underline"
                  data-testid="admin-static-ip-user-link"
                >
                  {{ item.user_email || `#${item.user_id}` }}
                </RouterLink>
                <div v-else class="break-all font-medium text-foreground" data-testid="admin-static-ip-user-text">
                  {{ item.user_email || `#${item.user_id}` }}
                </div>
                <div v-if="item.user_email" class="font-mono text-[11px] text-muted-foreground">
                  #{{ item.user_id }}<span v-if="item.user_display_name"> · {{ item.user_display_name }}</span>
                </div>
              </div>
              <span v-else class="text-muted-foreground">-</span>
            </TableCell>
            <TableCell class="px-4 py-3">
              <div class="flex flex-wrap items-center gap-1.5">
                <Badge
                  :variant="isManualStaticIPInstance(item) ? 'default' : 'outline'"
                  class="px-1.5 py-0 text-[10px]"
                  data-testid="admin-static-ip-source-badge"
                >
                  {{ isManualStaticIPInstance(item) ? t('staticIps.manual.source.manualBadge') : t('staticIps.manual.source.upstreamBadge') }}
                </Badge>
                <span class="text-sm font-medium text-foreground">
                  {{
                    isManualStaticIPInstance(item)
                      ? (manualTemplateMap.get(item.manual_template_id || 0)?.name || t('staticIps.manual.source.manualLabel'))
                      : (item.connection_name || `#${item.connection_id}`)
                  }}
                </span>
              </div>
              <div class="mt-0.5 font-mono text-xs text-muted-foreground">
                {{ isManualStaticIPInstance(item) ? (item.custom_renew_plans?.length ? t('staticIps.manual.source.customPlansTag') : (item.protocol || '-')) : (item.provider_protocol || '-') }}
              </div>
            </TableCell>
            <TableCell class="px-4 py-3">
              <div class="text-sm text-foreground">{{ formatInstanceRegion(item) }}</div>
              <div v-if="item.proxy_type" class="mt-0.5 text-xs text-muted-foreground" :title="item.proxy_type">
                {{ formatInstanceProxyType(item.proxy_type) }}
              </div>
            </TableCell>
            <TableCell class="px-4 py-3 text-xs">
              <div class="font-mono text-foreground">{{ formatStaticIPEndpoint(item) }}</div>
              <div class="mt-0.5 flex flex-wrap items-center gap-1.5 text-muted-foreground">
                <span v-if="item.exit_ip && item.exit_ip !== item.host" class="font-mono">{{ item.exit_ip }}</span>
                <Badge v-if="item.protocol" variant="secondary" class="px-1.5 py-0 text-[10px] uppercase">
                  {{ item.protocol }}
                </Badge>
                <Badge v-if="item.mbps && item.mbps > 0" variant="outline" class="px-1.5 py-0 font-mono text-[10px]" data-testid="admin-static-ip-mbps">
                  {{ item.mbps }} Mbps
                </Badge>
                <Badge
                  v-if="item.capabilities?.supports_change_bandwidth"
                  variant="secondary"
                  class="px-1.5 py-0 text-[10px] text-indigo-700"
                  data-testid="admin-static-ip-change-bandwidth-badge"
                >
                  {{ t('staticIps.actionChangeBandwidth') }}
                </Badge>
              </div>
            </TableCell>
            <TableCell class="px-4 py-3">
              <span
                class="inline-flex rounded-full border px-2.5 py-0.5 text-xs font-medium"
                :class="getStaticIPStatusMeta(item.status).badgeClass"
              >
                {{ t(getStaticIPStatusMeta(item.status).labelKey) }}
              </span>
            </TableCell>
            <TableCell class="px-4 py-3 text-xs">
              <div class="text-foreground">{{ formatDate(item.expire_at) || '-' }}</div>
              <div class="mt-0.5" :class="expiryTextClass(item.expire_at)">
                {{ expiryLabel(item.expire_at) }}
              </div>
            </TableCell>
            <TableCell class="px-4 py-3 text-xs">
              <div class="flex flex-col gap-1">
                <span
                  class="inline-flex w-fit rounded-full border px-2 py-0.5 text-xs"
                  :class="item.can_renew ? 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300' : 'border-border bg-muted/40 text-muted-foreground'"
                >
                  {{ item.can_renew ? t('staticIps.renew.allowed') : t('staticIps.renew.disabled') }}
                </span>
                <span class="text-muted-foreground">
                  {{
                    (item.renew_plans?.length || 0) > 0
                      ? t('staticIps.renew.plansCount', { count: item.renew_plans.length })
                      : t('staticIps.renew.noPlans')
                  }}
                </span>
              </div>
            </TableCell>
            <TableCell class="px-4 py-3 text-right">
              <div class="flex flex-wrap items-center justify-end gap-2">
                <Button type="button" size="sm" variant="outline" @click="openDetailDialog(item)">
                  {{ t('staticIps.detail') }}
                </Button>
                <Button
                  v-if="isManualStaticIPInstance(item) && canUpdateManualInstance && !isInstanceReleased(item)"
                  type="button"
                  size="sm"
                  variant="outline"
                  data-testid="admin-static-ip-edit-manual-btn"
                  @click="openManualEditModal(item)"
                >
                  <Pencil class="mr-1 h-3.5 w-3.5" aria-hidden="true" />
                  {{ t('admin.common.edit') }}
                </Button>
                <Button
                  v-if="canAssignManualInstance && canAssignManualStaticIP(item)"
                  type="button"
                  size="sm"
                  variant="secondary"
                  data-testid="admin-static-ip-assign-btn"
                  @click="openManualAssignSingle(item)"
                >
                  <UserPlus class="mr-1 h-3.5 w-3.5" aria-hidden="true" />
                  {{ t('staticIps.manual.actions.assign') }}
                </Button>
                <Button
                  v-if="canReclaimManualInstance && canReclaimManualStaticIP(item)"
                  type="button"
                  size="sm"
                  variant="outline"
                  :disabled="reclaimingId === item.id"
                  data-testid="admin-static-ip-reclaim-btn"
                  @click="openReclaimDialog(item)"
                >
                  <RotateCcw class="mr-1 h-3.5 w-3.5" aria-hidden="true" />
                  {{ t('staticIps.manual.actions.reclaim') }}
                </Button>
                <Button
                  v-if="canSyncInstance && !isManualStaticIPInstance(item)"
                  type="button"
                  size="sm"
                  variant="outline"
                  :disabled="syncingId === item.id || isInstanceReleased(item)"
                  data-testid="admin-static-ip-sync-btn"
                  @click="handleSyncInstance(item)"
                >
                  {{ syncingId === item.id ? t('staticIps.syncing') : t('staticIps.sync') }}
                </Button>
                <Button
                  v-if="canResetInstancePassword(item)"
                  type="button"
                  size="sm"
                  variant="outline"
                  :disabled="resettingPasswordId === item.id"
                  data-testid="admin-static-ip-reset-password-btn"
                  @click="openResetPasswordDialog(item)"
                >
                  <KeyRound class="mr-1 h-3.5 w-3.5" aria-hidden="true" />
                  {{ resettingPasswordId === item.id ? t('staticIps.resettingPassword') : t('staticIps.resetPassword') }}
                </Button>
                <Button
                  v-if="canReleaseInstance && !isInstanceReleased(item)"
                  type="button"
                  size="sm"
                  variant="destructive"
                  :disabled="releasingId === item.id || (isManualStaticIPInstance(item) && (item.pending_operation_id ?? 0) > 0)"
                  data-testid="admin-static-ip-release-btn"
                  @click="openReleaseDialog(item)"
                >
                  <Ban class="mr-1 h-3.5 w-3.5" aria-hidden="true" />
                  {{ releasingId === item.id ? t('staticIps.releasing') : t('staticIps.release') }}
                </Button>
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
      </TabsContent>

      <TabsContent v-if="canViewManualRenewals" value="renewals" class="mt-0">
        <ManualStaticIPRenewalsTab
          ref="renewalsTabRef"
          :can-confirm="canConfirmManualRenewal"
          :can-fail="canFailManualRenewal"
          :can-view-orders="canViewOrders"
          :can-view-users="canViewUsers"
          :initial-order-no="renewalsInitialOrderNo"
          @pending-count-change="(count) => { pendingRenewalsCount = count }"
          @processed="handleRenewalsProcessed"
        />
      </TabsContent>
    </Tabs>

    <Dialog v-model:open="showDetailDialog">
      <DialogScrollContent class="w-[calc(100vw-1rem)] max-w-3xl p-4 sm:p-6">
        <DialogHeader>
          <DialogTitle class="flex flex-wrap items-center gap-2">
            <span>{{ t('staticIps.detailDialog.title', { id: detailInstance?.id ?? '' }) }}</span>
            <span
              v-if="detailInstance"
              class="inline-flex rounded-full border px-2.5 py-0.5 text-xs font-medium"
              :class="getStaticIPStatusMeta(detailInstance.status).badgeClass"
              data-testid="admin-detail-status-badge"
            >
              {{ t(getStaticIPStatusMeta(detailInstance.status).labelKey) }}
            </span>
            <Badge
              v-if="detailInstance"
              :variant="isManualStaticIPInstance(detailInstance) ? 'default' : 'outline'"
              class="text-xs"
            >
              {{ isManualStaticIPInstance(detailInstance) ? t('staticIps.manual.source.manualBadge') : t('staticIps.manual.source.upstreamBadge') }}
            </Badge>
            <Badge
              v-if="detailAuthMode"
              variant="secondary"
              class="text-xs"
              data-testid="admin-detail-auth-mode-badge"
            >
              {{ t('staticIps.detailDialog.authMode') }}: {{ detailAuthModeLabel }}
            </Badge>
          </DialogTitle>
        </DialogHeader>

        <div v-if="detailInstance" class="space-y-5 text-sm">
          <div class="rounded-lg border border-border bg-muted/30 p-3">
            <div class="mb-1.5 flex items-center justify-between gap-2">
              <span class="text-xs font-medium text-muted-foreground">
                {{ t('staticIps.detailDialog.connectionString') }}
              </span>
              <div class="flex flex-wrap items-center gap-1.5">
                <Button
                  v-if="canResetInstancePassword(detailInstance)"
                  type="button"
                  size="sm"
                  variant="outline"
                  class="h-7 text-xs"
                  :disabled="resettingPasswordId === detailInstance.id"
                  data-testid="admin-detail-reset-password-btn"
                  @click="openResetPasswordDialog(detailInstance)"
                >
                  <KeyRound class="mr-1 h-3.5 w-3.5" aria-hidden="true" />
                  {{ resettingPasswordId === detailInstance.id ? t('staticIps.resettingPassword') : t('staticIps.resetPassword') }}
                </Button>
                <Button
                  v-if="canReleaseInstance && !isInstanceReleased(detailInstance)"
                  type="button"
                  size="sm"
                  variant="destructive"
                  class="h-7 text-xs"
                  :disabled="releasingId === detailInstance.id"
                  data-testid="admin-detail-release-btn"
                  @click="openReleaseDialog(detailInstance)"
                >
                  <Ban class="mr-1 h-3.5 w-3.5" aria-hidden="true" />
                  {{ releasingId === detailInstance.id ? t('staticIps.releasing') : t('staticIps.release') }}
                </Button>
                <Button type="button" size="sm" variant="outline" class="h-7 text-xs" @click="copyText(detailConnectionString)">
                  <Copy class="mr-1 h-3.5 w-3.5" />
                  {{ t('staticIps.copy') }}
                </Button>
              </div>
            </div>
            <div class="break-all font-mono text-xs text-foreground">{{ detailConnectionString }}</div>
          </div>

          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div class="rounded-lg border border-border p-3">
              <div class="text-xs text-muted-foreground">{{ t('staticIps.detailDialog.externalInstanceId') }}</div>
              <div class="mt-1 break-all font-mono text-xs text-foreground">
                {{ detailInstance.external_instance_id || '-' }}
              </div>
            </div>
            <div class="rounded-lg border border-border p-3">
              <div class="text-xs text-muted-foreground">{{ t('staticIps.detailDialog.orderNo') }}</div>
              <div class="mt-1 font-mono text-xs">
                <RouterLink
                  v-if="detailInstance.order_no && canViewOrders"
                  :to="{ path: '/orders', query: { order_no: detailInstance.order_no } }"
                  class="text-primary hover:underline"
                >
                  {{ detailInstance.order_no }}
                </RouterLink>
                <span v-else-if="detailInstance.order_no" class="text-foreground">{{ detailInstance.order_no }}</span>
                <span v-else>-</span>
              </div>
              <div class="mt-1.5 text-xs text-muted-foreground" data-testid="admin-detail-upstream-order-no">
                {{ t('staticIps.detailDialog.upstreamOrderNo') }}:
                <span class="font-mono text-foreground">{{ detailInstance.upstream_order_no || '-' }}</span>
              </div>
            </div>
            <div class="rounded-lg border border-border p-3">
              <div class="text-xs text-muted-foreground">{{ t('staticIps.detailDialog.connection') }}</div>
              <div class="mt-1 text-xs text-foreground">
                <template v-if="isManualStaticIPInstance(detailInstance)">
                  {{ t('staticIps.manual.source.manualLabel') }}
                  <span v-if="detailInstance.manual_template_id" class="ml-1 text-muted-foreground">
                    ({{ manualTemplateMap.get(detailInstance.manual_template_id)?.name || `#${detailInstance.manual_template_id}` }})
                  </span>
                </template>
                <template v-else>
                  {{ detailInstance.connection_name || `#${detailInstance.connection_id}` }}
                  <span class="ml-1 font-mono text-muted-foreground">({{ detailInstance.provider_protocol }})</span>
                </template>
              </div>
              <div v-if="isManualStaticIPInstance(detailInstance) && detailInstance.admin_note" class="mt-1.5 text-xs text-muted-foreground">
                {{ t('staticIps.manual.fields.adminNote') }}:
                <span class="text-foreground">{{ detailInstance.admin_note }}</span>
              </div>
            </div>
            <div class="rounded-lg border border-border p-3">
              <div class="text-xs text-muted-foreground">{{ t('staticIps.detailDialog.user') }}</div>
              <div class="mt-1 space-y-0.5 text-xs" data-testid="admin-detail-user">
                <div v-if="detailInstance.user_id">
                  <RouterLink
                    v-if="detailInstance.user_id && canViewUsers"
                    :to="`/users/${detailInstance.user_id}`"
                    class="break-all font-medium text-primary hover:underline"
                  >
                    {{ detailInstance.user_email || `#${detailInstance.user_id}` }}
                  </RouterLink>
                  <span v-else class="break-all font-medium text-foreground">
                    {{ detailInstance.user_email || `#${detailInstance.user_id}` }}
                  </span>
                  <span v-if="detailInstance.user_email" class="ml-1.5 font-mono text-muted-foreground">
                    #{{ detailInstance.user_id }}
                  </span>
                  <span v-if="detailInstance.user_display_name" class="ml-1.5 text-muted-foreground">
                    ({{ detailInstance.user_display_name }})
                  </span>
                </div>
                <div v-else class="text-muted-foreground">-</div>
                <div class="font-mono text-muted-foreground">
                  {{ t('staticIps.detailDialog.procurementOrderId') }}:
                  <RouterLink
                    v-if="(detailInstance.procurement_order_id > 0 || detailInstance.upstream_order_no) && canViewProcurementOrders"
                    :to="buildProcurementOrdersRouteLocation({ id: detailInstance.procurement_order_id, upstream_order_no: detailInstance.upstream_order_no, order_no: detailInstance.order_no })"
                    class="text-primary hover:underline"
                    data-testid="static-ip-view-procurement-link"
                    @click="showDetailDialog = false"
                  >
                    {{ detailInstance.procurement_order_id > 0 ? `#${detailInstance.procurement_order_id}` : detailInstance.upstream_order_no }}
                  </RouterLink>
                  <span v-else>{{ detailInstance.procurement_order_id > 0 ? `#${detailInstance.procurement_order_id}` : '-' }}</span>
                </div>
              </div>
            </div>
            <div class="rounded-lg border border-border p-3">
              <div class="text-xs text-muted-foreground">{{ t('staticIps.detailDialog.productSku') }}</div>
              <div class="mt-1 font-mono text-xs text-foreground">
                #{{ detailInstance.local_product_id }} / SKU #{{ detailInstance.local_sku_id }}
              </div>
            </div>
            <div class="rounded-lg border border-border p-3">
              <div class="text-xs text-muted-foreground">{{ t('staticIps.detailDialog.specKey') }}</div>
              <div
                v-if="detailInstance.spec_key || detailInstance.country_code"
                class="mt-1 text-xs font-medium text-foreground"
              >
                {{ formatDetailSpecSummary(detailInstance) }}
              </div>
              <div class="mt-0.5 break-all font-mono text-[11px] text-muted-foreground">
                {{ detailInstance.spec_key || '-' }}
              </div>
            </div>
            <div class="rounded-lg border border-border p-3">
              <div class="text-xs text-muted-foreground">{{ t('staticIps.detailDialog.region') }}</div>
              <div class="mt-1 text-xs text-foreground">
                {{ formatInstanceRegion(detailInstance) }}
                <span v-if="detailInstance.proxy_type" class="ml-1 text-muted-foreground" :title="detailInstance.proxy_type">
                  ({{ formatInstanceProxyType(detailInstance.proxy_type) }})
                </span>
              </div>
              <div v-if="detailISPName" class="mt-1.5 text-xs text-muted-foreground" data-testid="admin-detail-isp-name">
                {{ t('staticIps.detailDialog.ispName') }}:
                <span class="text-foreground">{{ detailISPName }}</span>
              </div>
            </div>
            <div class="rounded-lg border border-border p-3">
              <div class="text-xs text-muted-foreground">{{ t('staticIps.detailDialog.credentials') }}</div>
              <div class="mt-1 space-y-0.5 font-mono text-xs text-foreground">
                <div>{{ t('staticIps.detailDialog.endpoint') }}: {{ formatStaticIPEndpoint(detailInstance) }}</div>
                <div>{{ t('staticIps.detailDialog.exitIp') }}: {{ detailInstance.exit_ip || '-' }}</div>
                <div>{{ t('staticIps.detailDialog.username') }}: {{ detailInstance.username || '-' }}</div>
                <div>{{ t('staticIps.detailDialog.password') }}: {{ detailInstance.password || '-' }}</div>
              </div>
              <div
                v-if="detailPorts.length > 0"
                class="mt-2 flex flex-wrap items-center gap-1.5 border-t border-border/60 pt-2 text-xs"
                data-testid="admin-detail-ports"
              >
                <span class="text-muted-foreground">{{ t('staticIps.detailDialog.ports') }}:</span>
                <Badge
                  v-for="entry in detailPorts"
                  :key="entry.protocol"
                  variant="outline"
                  class="font-mono text-[11px]"
                  :data-testid="`admin-detail-port-${entry.protocol}`"
                >
                  {{ entry.label }}: {{ entry.port }}
                </Badge>
              </div>
            </div>
            <div class="rounded-lg border border-border p-3">
              <div class="text-xs text-muted-foreground">{{ t('staticIps.detailDialog.protocol') }}</div>
              <div class="mt-1 text-xs text-foreground">
                {{ detailInstance.protocol || '-' }} · {{ t('staticIps.detailDialog.mbps') }}: {{ detailInstance.mbps }} ·
                {{ t('staticIps.detailDialog.nativeType') }}: {{ detailInstance.native_type }} ·
                {{ t('staticIps.detailDialog.specialOffer') }}:
                {{ detailInstance.is_special_offer ? t('staticIps.detailDialog.yes') : t('staticIps.detailDialog.no') }}
              </div>
            </div>
            <div class="rounded-lg border border-border p-3">
              <div class="text-xs text-muted-foreground">{{ t('staticIps.detailDialog.expireAt') }}</div>
              <div class="mt-1 text-xs text-foreground">
                {{ formatDate(detailInstance.expire_at) || '-' }}
                <span class="ml-1" :class="expiryTextClass(detailInstance.expire_at)">
                  ({{ expiryLabel(detailInstance.expire_at) }})
                </span>
              </div>
              <div class="mt-1.5 text-xs text-muted-foreground" data-testid="detail-renew-cutoff-at">
                {{ t('staticIps.detailDialog.renewCutoffAt') }}:
                <span class="text-foreground">{{ formatDate(detailInstance.renew_cutoff_at) || '-' }}</span>
              </div>
            </div>
          </div>

          <div data-testid="detail-capabilities">
            <h3 class="mb-2 text-xs font-medium uppercase text-muted-foreground">
              {{ t('staticIps.detailDialog.capabilities') }}
            </h3>
            <div class="flex flex-wrap gap-1.5">
              <Badge
                v-for="cap in DETAIL_BOOLEAN_CAPABILITY_ITEMS"
                :key="cap.key"
                :variant="detailInstance.capabilities?.[cap.key] ? 'default' : 'outline'"
                :class="detailInstance.capabilities?.[cap.key] ? '' : 'text-muted-foreground opacity-60'"
              >
                {{ t(cap.labelKey) }}
              </Badge>
              <Badge variant="secondary" data-testid="detail-cap-renew-cutoff-minutes">
                {{ t('staticIps.capabilities.renew_cutoff_minutes') }}:
                {{
                  (detailInstance.capabilities?.renew_cutoff_minutes ?? 0) > 0
                    ? t('staticIps.capabilities.renew_cutoff_minutes_value', { minutes: detailInstance.capabilities?.renew_cutoff_minutes })
                    : t('staticIps.capabilities.renew_cutoff_none')
                }}
              </Badge>
              <Badge v-if="detailInstance.capabilities?.renew_scope" variant="secondary" data-testid="detail-cap-renew-scope">
                {{ t('staticIps.capabilities.renew_scope') }}: {{ detailInstance.capabilities.renew_scope }}
              </Badge>
              <Badge
                v-if="detailInstance.capabilities?.max_renew_batch_size === 1"
                variant="secondary"
                data-testid="detail-cap-single-renew-only"
              >
                {{ t('staticIps.capabilities.single_renew_only') }}
              </Badge>
            </div>
          </div>

          <div>
            <h3 class="mb-2 text-xs font-medium uppercase text-muted-foreground">
              {{ t('staticIps.detailDialog.renewPlans') }}
            </h3>
            <div
              v-if="!detailInstance.renew_plans || detailInstance.renew_plans.length === 0"
              class="rounded-lg border border-dashed border-border p-3 text-xs text-muted-foreground"
            >
              {{ t('staticIps.detailDialog.noRenewPlans') }}
            </div>
            <div v-else class="divide-y divide-border rounded-lg border border-border">
              <div
                v-for="plan in detailInstance.renew_plans"
                :key="plan.id"
                class="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-xs"
              >
                <div>
                  <span class="font-medium text-foreground">{{ plan.name }}</span>
                  <span class="ml-2 font-mono text-muted-foreground">({{ plan.provider_plan_id }} · {{ t('staticIps.durationDays', { days: plan.duration_days }) }})</span>
                </div>
                <div class="flex items-center gap-3">
                  <span class="text-muted-foreground">
                    {{ formatMoney(plan.upstream_price, plan.upstream_currency) }}
                  </span>
                  <span class="font-medium text-foreground">
                    {{ formatMoney(plan.price_amount, plan.currency) }}
                  </span>
                  <Badge :variant="plan.is_active ? 'default' : 'secondary'">
                    {{ plan.is_active ? t('staticIps.bindingDialog.planActive') : t('staticIps.renew.disabled') }}
                  </Badge>
                </div>
              </div>
            </div>
          </div>

          <div class="grid grid-cols-2 gap-2 border-t border-border pt-3 text-xs text-muted-foreground sm:grid-cols-4">
            <div>
              <div>{{ t('staticIps.detailDialog.activatedAt') }}</div>
              <div class="mt-0.5 text-foreground">{{ formatDate(detailInstance.activated_at) || '-' }}</div>
            </div>
            <div>
              <div>{{ t('staticIps.detailDialog.lastSyncedAt') }}</div>
              <div class="mt-0.5 text-foreground">{{ formatDate(detailInstance.last_synced_at) || '-' }}</div>
            </div>
            <div>
              <div>{{ t('staticIps.detailDialog.createdAt') }}</div>
              <div class="mt-0.5 text-foreground">{{ formatDate(detailInstance.created_at) || '-' }}</div>
            </div>
            <div>
              <div>{{ t('staticIps.detailDialog.updatedAt') }}</div>
              <div class="mt-0.5 text-foreground">{{ formatDate(detailInstance.updated_at) || '-' }}</div>
            </div>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>

    <Dialog v-model:open="showBindingDialog">
      <DialogScrollContent class="w-[calc(100vw-1rem)] max-w-4xl p-4 sm:p-6" @interact-outside="(e: Event) => e.preventDefault()">
        <DialogHeader>
          <DialogTitle>{{ t('staticIps.bindingDialog.title') }}</DialogTitle>
        </DialogHeader>

        <div class="space-y-6">
          <div class="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-800 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200">
            {{ t('staticIps.bindingDialog.memberOnlyNotice') }}
          </div>

          <div class="grid grid-cols-1 gap-4 md:grid-cols-2">
            <div class="space-y-2">
              <label class="block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.bindingDialog.localProduct') }}
              </label>
              <div class="flex items-center gap-2">
                <Input
                  v-model="productSearchKeyword"
                  class="h-8 flex-1 text-xs"
                  data-testid="binding-product-search-input"
                  :placeholder="t('staticIps.bindingDialog.productSearchPlaceholder')"
                  @keydown.enter="handleProductSearchEnter"
                />
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  class="h-8 text-xs"
                  data-testid="binding-product-search-btn"
                  :disabled="loadingProducts"
                  @click="fetchProductsForBinding(1)"
                >
                  {{ t('staticIps.bindingDialog.productSearchBtn') }}
                </Button>
              </div>
              <Select :model-value="selectedProductId" :disabled="loadingProducts" @update:model-value="handleSelectProduct(String($event))">
                <SelectTrigger class="h-9 w-full">
                  <SelectValue :placeholder="t('staticIps.bindingDialog.selectProduct')" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="prod in products" :key="prod.id" :value="String(prod.id)">
                    #{{ prod.id }} · {{ getLocalizedText(prod.title) || prod.slug }}
                  </SelectItem>
                </SelectContent>
              </Select>
              <div class="flex items-center justify-between gap-2 text-xs text-muted-foreground">
                <span>
                  {{
                    t('staticIps.bindingDialog.productPageInfo', {
                      page: productPagination.page,
                      totalPage: productPagination.total_page,
                      total: productPagination.total,
                    })
                  }}
                </span>
                <div class="flex items-center gap-1">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    class="h-7 px-2 text-xs"
                    :disabled="loadingProducts || productPagination.page <= 1"
                    @click="fetchProductsForBinding(productPagination.page - 1)"
                  >
                    {{ t('staticIps.bindingDialog.prevPage') }}
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    class="h-7 px-2 text-xs"
                    :disabled="loadingProducts || productPagination.page >= productPagination.total_page"
                    @click="fetchProductsForBinding(productPagination.page + 1)"
                  >
                    {{ t('staticIps.bindingDialog.nextPage') }}
                  </Button>
                </div>
              </div>
            </div>

            <div>
              <label class="mb-1.5 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.bindingDialog.localSku') }}
              </label>
              <Select
                :model-value="selectedSkuId"
                :disabled="!selectedProductId || loadingSkus"
                @update:model-value="handleSelectSku(String($event))"
              >
                <SelectTrigger class="h-9 w-full">
                  <SelectValue :placeholder="t('staticIps.bindingDialog.selectSku')" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="sku in productSkus" :key="sku.id" :value="String(sku.id)">
                    {{ formatSkuOptionLabel(sku) }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          <div v-if="selectedSkuId && !loadingBinding" class="text-xs">
            <span
              v-if="existingBinding"
              class="inline-flex rounded-full border border-emerald-200 bg-emerald-50 px-2.5 py-0.5 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300"
            >
              {{
                t('staticIps.bindingDialog.bindingStatusBound', {
                  connectionId: existingBinding.connection_id,
                  specKey: existingBinding.spec_key,
                })
              }}
            </span>
            <span
              v-else
              class="inline-flex rounded-full border border-border bg-muted/40 px-2.5 py-0.5 text-muted-foreground"
            >
              {{ t('staticIps.bindingDialog.bindingStatusUnbound') }}
            </span>
          </div>

          <div class="space-y-4 border-t border-border pt-4">
            <div class="grid grid-cols-1 gap-3 md:grid-cols-3">
              <div>
                <label class="mb-1.5 block text-xs font-medium text-muted-foreground">
                  {{ t('staticIps.bindingDialog.connection') }}
                </label>
                <Select :model-value="selectedConnectionId" @update:model-value="handleBindingConnectionChange(String($event))">
                  <SelectTrigger class="h-9 w-full">
                    <SelectValue :placeholder="t('staticIps.bindingDialog.selectConnection')" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="conn in sortedConnections" :key="conn.id" :value="String(conn.id)">
                      {{ conn.name }} [{{ conn.protocol || 'dujiao-next' }}]{{ isStaticProxyProtocol(conn.protocol) ? ` · ${t('staticIps.bindingDialog.staticProxyTag')}` : '' }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div>
                <label class="mb-1.5 block text-xs font-medium text-muted-foreground">
                  {{ t('staticIps.bindingDialog.proxyType') }}
                </label>
                <Select v-model="catalogProxyTypeFilter">
                  <SelectTrigger class="h-9 w-full">
                    <SelectValue :placeholder="t('staticIps.bindingDialog.proxyTypePlaceholder')" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem :value="ALL_VALUE">{{ t('staticIps.bindingDialog.proxyTypeAll') }}</SelectItem>
                    <SelectItem value="isp">{{ t('staticIps.bindingDialog.proxyTypeIsp') }}</SelectItem>
                    <SelectItem value="dc">{{ t('staticIps.bindingDialog.proxyTypeDc') }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div class="flex items-end">
                <Button
                  type="button"
                  variant="outline"
                  class="h-9 w-full"
                  :disabled="!selectedConnectionId || loadingCatalog"
                  @click="handleLoadCatalog"
                >
                  {{ loadingCatalog ? t('staticIps.bindingDialog.loadingCatalog') : t('staticIps.bindingDialog.loadCatalog') }}
                </Button>
              </div>
            </div>

            <div
              v-if="catalogProducts.length > 0 || catalogPackages.length > 0 || flattenedAreas.length > 0"
              class="grid grid-cols-1 gap-3 rounded-lg border border-border bg-muted/20 p-3 md:grid-cols-3"
            >
              <div v-if="catalogProducts.length > 0">
                <label class="mb-1.5 block text-xs font-medium text-muted-foreground">
                  {{ t('staticIps.bindingDialog.catalogProduct') }}
                </label>
                <Select :model-value="selectedCatalogProductKey" @update:model-value="handleSelectCatalogProduct(String($event))">
                  <SelectTrigger class="h-9 w-full">
                    <SelectValue :placeholder="t('staticIps.bindingDialog.selectCatalogProduct')" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem
                      v-for="(prod, idx) in catalogProducts"
                      :key="`${prod.id}-${idx}`"
                      :value="String(idx)"
                    >
                      {{ prod.name || [getStaticIPCountryName(prod.country_code, prod.country_name, locale), resolveStaticIPCityDisplayName(prod.country_code, prod.city_code, prod.city_name, locale, undefined, t('staticIpSupply.common.randomCity'))].filter(Boolean).join(' / ') }} · {{ prod.price }} {{ prod.currency }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div v-if="catalogPackages.length > 0">
                <label class="mb-1.5 block text-xs font-medium text-muted-foreground">
                  {{ t('staticIps.bindingDialog.catalogPackage') }}
                </label>
                <Select :model-value="selectedCatalogPackageId" @update:model-value="handleSelectCatalogPackage(String($event))">
                  <SelectTrigger class="h-9 w-full">
                    <SelectValue :placeholder="t('staticIps.bindingDialog.selectCatalogPackage')" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="pkg in catalogPackages" :key="pkg.id" :value="pkg.id">
                      {{ pkg.name }} ({{ t('staticIps.durationDays', { days: pkg.duration_days }) }} · {{ pkg.id }})
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>

              <div v-if="flattenedAreas.length > 0">
                <label class="mb-1.5 block text-xs font-medium text-muted-foreground">
                  {{ t('staticIps.bindingDialog.catalogArea') }}
                </label>
                <Select :model-value="selectedCatalogAreaKey" @update:model-value="handleSelectCatalogArea(String($event))">
                  <SelectTrigger class="h-9 w-full">
                    <SelectValue :placeholder="t('staticIps.bindingDialog.selectCatalogArea')" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem v-for="area in flattenedAreas" :key="area.key" :value="area.key">
                      {{ area.label }}
                    </SelectItem>
                  </SelectContent>
                </Select>
              </div>
            </div>
          </div>

          <div class="space-y-3 border-t border-border pt-4">
            <h3 class="text-sm font-medium text-foreground">{{ t('staticIps.bindingDialog.specSection') }}</h3>
            <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.areaCode') }}</label>
                <Input v-model="bindingForm.spec.area_code" class="h-9" />
              </div>
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.areaName') }}</label>
                <Input v-model="bindingForm.spec.area_name" class="h-9" />
              </div>
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.countryCode') }}</label>
                <Input v-model="bindingForm.spec.country_code" class="h-9" />
              </div>
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.countryName') }}</label>
                <Input v-model="bindingForm.spec.country_name" class="h-9" />
              </div>
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.cityCode') }}</label>
                <Input v-model="bindingForm.spec.city_code" class="h-9" />
              </div>
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.cityName') }}</label>
                <Input v-model="bindingForm.spec.city_name" class="h-9" />
              </div>
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.setmealId') }}</label>
                <Input v-model="bindingForm.spec.setmeal_id" class="h-9" />
              </div>
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.durationDays') }}</label>
                <Input v-model.number="bindingForm.spec.duration_days" type="number" min="1" class="h-9" />
              </div>
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.proxyType') }}</label>
                <Input v-model="bindingForm.spec.proxy_type" class="h-9" :placeholder="t('staticIps.bindingDialog.proxyTypePlaceholder')" />
              </div>
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.protocol') }}</label>
                <Input v-model="bindingForm.spec.protocol" class="h-9" placeholder="socks5" />
              </div>
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.nativeType') }}</label>
                <Input v-model.number="bindingForm.spec.native_type" type="number" min="0" class="h-9" />
              </div>
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.mbps') }}</label>
                <Input v-model.number="bindingForm.spec.mbps" type="number" min="0" class="h-9" />
              </div>
              <div class="sm:col-span-2">
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.upstreamProductId') }}</label>
                <Input v-model="bindingForm.spec.upstream_product_id" class="h-9" />
              </div>
              <div class="flex items-center justify-between rounded-lg border border-border px-3 py-2 sm:col-span-2">
                <label for="spec-special-offer" class="text-xs font-medium text-foreground">
                  {{ t('staticIps.bindingDialog.isSpecialOffer') }}
                </label>
                <Switch id="spec-special-offer" v-model="bindingForm.spec.is_special_offer" />
              </div>
            </div>
          </div>

          <div class="space-y-3 border-t border-border pt-4">
            <h3 class="text-sm font-medium text-foreground">{{ t('staticIps.bindingDialog.pricingSection') }}</h3>
            <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.upstreamPrice') }}</label>
                <Input v-model="bindingForm.upstream_price" type="number" step="0.01" min="0" class="h-9" />
                <p class="mt-1 text-xs text-muted-foreground">
                  {{
                    initialLocalPricePreview !== null
                      ? t('staticIps.bindingDialog.localPricePreview', { price: initialLocalPricePreview.toFixed(2) })
                      : t('staticIps.bindingDialog.localPricePreviewEmpty')
                  }}
                </p>
              </div>
              <div class="flex items-start justify-between gap-3 rounded-lg border border-border p-3">
                <div class="space-y-1">
                  <label for="binding-auto-pricing" class="block text-xs font-medium text-foreground">
                    {{ t('staticIps.bindingDialog.autoPricing') }}
                  </label>
                  <p class="text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.autoPricingHint') }}</p>
                </div>
                <Switch id="binding-auto-pricing" v-model="bindingForm.auto_pricing" />
              </div>
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.localPriceAmount') }}</label>
                <Input v-model="bindingForm.local_price_amount" type="number" step="0.01" min="0" class="h-9" />
              </div>
              <div>
                <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.localCostPriceAmount') }}</label>
                <Input v-model="bindingForm.local_cost_price_amount" type="number" step="0.01" min="0" class="h-9" />
              </div>
            </div>
          </div>

          <div class="space-y-3 border-t border-border pt-4">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div>
                <h3 class="text-sm font-medium text-foreground">{{ t('staticIps.bindingDialog.renewPlansSection') }}</h3>
                <p class="mt-0.5 text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.renewPlansHint') }}</p>
              </div>
              <div class="flex flex-wrap items-center gap-2">
                <Button
                  v-if="catalogPackages.length > 0"
                  type="button"
                  size="sm"
                  variant="outline"
                  @click="fillRenewPlansFromPackages"
                >
                  {{ t('staticIps.bindingDialog.fillFromPackages') }}
                </Button>
                <Button type="button" size="sm" variant="outline" @click="addRenewPlanRow">
                  <Plus class="mr-1 h-3.5 w-3.5" />
                  {{ t('staticIps.bindingDialog.addPlan') }}
                </Button>
              </div>
            </div>

            <div
              v-if="loadingRenewPlans"
              class="rounded-lg border border-dashed border-border p-4 text-center text-xs text-muted-foreground"
            >
              {{ t('staticIps.bindingDialog.loadingRenewPlans') }}
            </div>

            <div
              v-else-if="renewPlanDrafts.length === 0"
              class="rounded-lg border border-dashed border-border p-4 text-center text-xs text-muted-foreground"
            >
              {{ t('staticIps.bindingDialog.noRenewPlansHint') }}
            </div>

            <div v-else class="space-y-3">
              <div
                v-for="(plan, index) in renewPlanDrafts"
                :key="index"
                class="space-y-3 rounded-lg border border-border p-3"
              >
                <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
                  <div>
                    <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.planProviderId') }}</label>
                    <Input v-model="plan.provider_plan_id" class="h-8 text-xs" />
                  </div>
                  <div>
                    <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.planName') }}</label>
                    <Input v-model="plan.name" class="h-8 text-xs" />
                  </div>
                  <div>
                    <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.planDurationDays') }}</label>
                    <Input v-model.number="plan.duration_days" type="number" min="1" class="h-8 text-xs" />
                  </div>
                  <div>
                    <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.planSortOrder') }}</label>
                    <Input v-model.number="plan.sort_order" type="number" class="h-8 text-xs" />
                  </div>
                  <div>
                    <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.planUpstreamPrice') }}</label>
                    <Input v-model="plan.upstream_price" type="number" step="0.01" min="0" class="h-8 text-xs" />
                    <p v-if="plan.auto_pricing && previewRenewPlanPrice(plan) !== null" class="mt-0.5 text-[11px] text-muted-foreground">
                      {{ t('staticIps.bindingDialog.planPreview', { price: previewRenewPlanPrice(plan)!.toFixed(2) }) }}
                    </p>
                  </div>
                  <div>
                    <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.planUpstreamCurrency') }}</label>
                    <Input v-model="plan.upstream_currency" class="h-8 text-xs" placeholder="USD" />
                  </div>
                  <div>
                    <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.planPriceAmount') }}</label>
                    <Input
                      v-model="plan.price_amount"
                      type="number"
                      step="0.01"
                      min="0"
                      :disabled="plan.auto_pricing"
                      class="h-8 text-xs"
                    />
                  </div>
                  <div>
                    <label class="mb-1 block text-xs text-muted-foreground">{{ t('staticIps.bindingDialog.planCurrency') }}</label>
                    <Input v-model="plan.currency" class="h-8 text-xs" />
                  </div>
                </div>

                <div class="flex flex-wrap items-center justify-between gap-3 border-t border-border/60 pt-2">
                  <div class="flex flex-wrap items-center gap-4">
                    <label class="flex items-center gap-2 text-xs text-foreground">
                      <Switch v-model="plan.auto_pricing" />
                      <span>{{ t('staticIps.bindingDialog.planAutoPricing') }}</span>
                    </label>
                    <label class="flex items-center gap-2 text-xs text-foreground">
                      <Switch v-model="plan.is_active" />
                      <span>{{ t('staticIps.bindingDialog.planActive') }}</span>
                    </label>
                  </div>
                  <Button
                    type="button"
                    size="sm"
                    variant="destructive"
                    class="h-7 text-xs"
                    @click="removeRenewPlanRow(index)"
                  >
                    <Trash2 class="mr-1 h-3.5 w-3.5" />
                    {{ t('staticIps.bindingDialog.removePlan') }}
                  </Button>
                </div>
              </div>
            </div>
          </div>

          <div class="flex flex-col-reverse gap-2 border-t border-border pt-4 sm:flex-row sm:justify-end">
            <Button type="button" variant="outline" @click="showBindingDialog = false">
              {{ t('admin.common.cancel') }}
            </Button>
            <Button
              v-if="canSaveRenewPlans"
              type="button"
              variant="outline"
              :disabled="savingPlansOnly || savingBinding"
              @click="handleSaveRenewPlansOnly"
            >
              {{ savingPlansOnly ? t('staticIps.bindingDialog.saving') : t('staticIps.bindingDialog.saveRenewPlansOnly') }}
            </Button>
            <Button
              v-if="canBindSKU"
              type="button"
              :disabled="savingBinding || savingPlansOnly"
              @click="handleSaveBindingAndPlans"
            >
              {{ savingBinding ? t('staticIps.bindingDialog.saving') : t('staticIps.bindingDialog.saveBindingAndPlans') }}
            </Button>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>

    <Dialog v-model:open="showResetPasswordDialog">
      <DialogScrollContent
        class="w-[calc(100vw-1rem)] max-w-md p-4 sm:p-6"
        data-testid="admin-reset-password-dialog"
      >
        <DialogHeader>
          <DialogTitle>{{ t('staticIps.resetPasswordDialog.title') }}</DialogTitle>
          <DialogDescription v-if="resetPasswordTarget" class="text-xs leading-relaxed">
            {{
              t('staticIps.resetPasswordDialog.description', {
                id: resetPasswordTarget.id,
                endpoint: formatStaticIPEndpoint(resetPasswordTarget),
              })
            }}
          </DialogDescription>
        </DialogHeader>

        <div v-if="resetPasswordTarget" class="space-y-4 text-sm">
          <div class="flex flex-col-reverse gap-2 border-t border-border pt-4 sm:flex-row sm:justify-end">
            <Button
              type="button"
              variant="outline"
              autofocus
              :disabled="resettingPasswordId !== null"
              @click="showResetPasswordDialog = false"
            >
              {{ t('staticIps.resetPasswordDialog.cancel') }}
            </Button>
            <Button
              type="button"
              :disabled="resettingPasswordId !== null"
              data-testid="admin-reset-password-confirm"
              @click="handleConfirmResetPassword"
            >
              {{
                resettingPasswordId !== null
                  ? t('staticIps.resetPasswordDialog.submitting')
                  : t('staticIps.resetPasswordDialog.confirm')
              }}
            </Button>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>

    <Dialog v-model:open="showReleaseDialog" @update:open="(value: boolean) => { if (!value) closeReleaseDialog() }">
      <DialogScrollContent
        class="w-[calc(100vw-1rem)] max-w-md p-4 sm:p-6"
        data-testid="admin-release-dialog"
      >
        <DialogHeader>
          <DialogTitle>{{ t('staticIps.releaseDialog.title') }}</DialogTitle>
          <DialogDescription v-if="releaseTarget" class="text-xs leading-relaxed">
            {{
              t('staticIps.releaseDialog.description', {
                id: releaseTarget.id,
                endpoint: formatStaticIPEndpoint(releaseTarget),
              })
            }}
          </DialogDescription>
        </DialogHeader>

        <div v-if="releaseTarget" class="space-y-4 text-sm">
          <div
            role="note"
            class="flex items-start gap-2 rounded-lg border border-amber-300 bg-amber-50 px-3 py-2.5 text-xs text-amber-900 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-200"
          >
            <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden="true" />
            <p class="leading-relaxed">
              {{ isManualStaticIPInstance(releaseTarget) ? t('staticIps.manual.releaseNotice') : t('staticIps.releaseDialog.upstreamNotice') }}
            </p>
          </div>

          <div>
            <label for="release-static-ip-reason" class="mb-1.5 block text-xs font-medium text-muted-foreground">
              {{ t('staticIps.releaseDialog.reasonLabel') }}
            </label>
            <Textarea
              id="release-static-ip-reason"
              v-model="releaseReason"
              rows="3"
              maxlength="255"
              data-testid="admin-release-reason-input"
              :placeholder="t('staticIps.releaseDialog.reasonPlaceholder')"
              :disabled="releasingId !== null"
            />
          </div>

          <div class="flex flex-col-reverse gap-2 border-t border-border pt-4 sm:flex-row sm:justify-end">
            <Button
              type="button"
              variant="outline"
              autofocus
              :disabled="releasingId !== null"
              @click="closeReleaseDialog"
            >
              {{ t('staticIps.releaseDialog.cancel') }}
            </Button>
            <Button
              type="button"
              variant="destructive"
              :disabled="releasingId !== null"
              data-testid="admin-release-confirm"
              @click="handleConfirmRelease"
            >
              {{
                releasingId !== null
                  ? t('staticIps.releaseDialog.submitting')
                  : t('staticIps.releaseDialog.confirm')
              }}
            </Button>
          </div>
        </div>
      </DialogScrollContent>
    </Dialog>

    <Dialog v-model:open="showReclaimDialog">
      <DialogScrollContent class="w-[calc(100vw-1rem)] max-w-md p-4 sm:p-6" data-testid="admin-reclaim-dialog">
        <DialogHeader>
          <DialogTitle>{{ t('staticIps.manual.reclaimDialog.title') }}</DialogTitle>
          <DialogDescription v-if="reclaimTarget" class="text-xs leading-relaxed">
            {{
              t('staticIps.manual.reclaimDialog.description', {
                id: reclaimTarget.id,
                endpoint: formatStaticIPEndpoint(reclaimTarget),
              })
            }}
          </DialogDescription>
        </DialogHeader>
        <div v-if="reclaimTarget" class="flex flex-col-reverse gap-2 border-t border-border pt-4 sm:flex-row sm:justify-end">
          <Button type="button" variant="outline" autofocus :disabled="reclaimingId !== null" @click="showReclaimDialog = false">
            {{ t('admin.common.cancel') }}
          </Button>
          <Button
            type="button"
            variant="destructive"
            :disabled="reclaimingId !== null"
            data-testid="admin-reclaim-confirm-btn"
            @click="handleConfirmReclaim"
          >
            {{ reclaimingId !== null ? t('staticIps.manual.reclaimDialog.submitting') : t('staticIps.manual.reclaimDialog.confirm') }}
          </Button>
        </div>
      </DialogScrollContent>
    </Dialog>

    <ManualStaticIPCreateModal
      v-model:open="showManualCreateModal"
      :instance="editingManualInstance"
      :templates="manualTemplates"
      :can-search-users="canViewUsersList"
      @saved="handleManualInstancesChanged"
    />

    <ManualStaticIPBatchImportModal
      v-model:open="showManualBatchImportModal"
      :templates="manualTemplates"
      @imported="handleManualInstancesChanged"
    />

    <ManualStaticIPAssignModal
      v-model:open="showManualAssignModal"
      :instances="assignTargets"
      :can-search-users="canViewUsersList"
      @assigned="handleManualInstancesChanged"
    />

    <ManualStaticIPTemplatesModal
      v-model:open="showManualTemplatesModal"
      :can-create="canCreateManualTemplate"
      :can-update="canUpdateManualTemplate"
      :can-delete="canDeleteManualTemplate"
      @updated="handleManualTemplatesUpdated"
    />
  </div>
</template>
