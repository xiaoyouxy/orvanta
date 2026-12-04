<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useDebounceFn } from '@vueuse/core'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AdminAffiliateReferral, AdminAffiliateUserConfigPayload } from '@/api/types'
import { AFFILIATE_PROFILE_STATUS_ACTIVE, AFFILIATE_PROFILE_STATUS_DISABLED } from '@/constants/affiliate'
import { useAdminAuthStore } from '@/stores/auth'
import IdCell from '@/components/IdCell.vue'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { toggleArrayMember } from '@/lib/utils'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import TableSkeleton from '@/components/TableSkeleton.vue'
import ListPagination from '@/components/ListPagination.vue'
import { useListRefresh, type ListFetchOptions } from '@/composables/useListRefresh'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { formatDate } from '@/utils/format'
import { confirmAction } from '@/utils/confirm'
import { notifyError, notifySuccess } from '@/utils/notify'
import { adminUrl } from '@/utils/adminBase'
import { createLatestRequestGuard, resolveClampedPage } from '@/utils/latestRequest'

const { t } = useI18n()
const authStore = useAdminAuthStore()
const loading = ref(true)
const { refreshing, refreshList } = useListRefresh()
const operatingProfileID = ref<number | null>(null)
const rows = ref<any[]>([])
const selectedIds = ref<number[]>([])
const canUpdateStatus = computed(() => authStore.hasPermission('PATCH:/admin/affiliates/users/:id/status'))
const canBatchStatus = computed(() => authStore.hasPermission('PATCH:/admin/affiliates/users/batch-status'))
const canUpdateConfig = computed(() => authStore.hasPermission('PATCH:/admin/affiliates/users/:id/config'))
const canBatchConfig = computed(() => authStore.hasPermission('PATCH:/admin/affiliates/users/batch-config'))
const canViewReferrals = computed(() => authStore.hasPermission('GET:/admin/affiliates/users/:id/referrals'))

const referralsSheetOpen = ref(false)
const referralsTargetProfileID = ref<number | null>(null)
const referralsTargetCode = ref('')
const referralsStatus = ref<'all' | 'converted' | 'unconverted'>('all')
const referralsLoading = ref(false)
const referralsRows = ref<AdminAffiliateReferral[]>([])
const referralsPagination = ref({
  page: 1,
  page_size: 20,
  total: 0,
  total_page: 1,
})
const referralStatusOptions = computed(() => [
  { value: 'all' as const, label: t('admin.affiliatesUsers.referrals.filters.all') },
  { value: 'converted' as const, label: t('admin.affiliatesUsers.referrals.filters.converted') },
  { value: 'unconverted' as const, label: t('admin.affiliatesUsers.referrals.filters.unconverted') },
])

const referralsRequest = createLatestRequestGuard()

const fetchProfileReferrals = async (page = 1) => {
  if (!referralsTargetProfileID.value || !canViewReferrals.value) return
  const token = referralsRequest.next()
  referralsLoading.value = true
  try {
    const response = await adminAPI.getAffiliateUserReferrals(referralsTargetProfileID.value, {
      page,
      page_size: referralsPagination.value.page_size,
      status: referralsStatus.value,
    })
    if (!referralsRequest.isLatest(token)) return
    const nextRows = (response.data.data as AdminAffiliateReferral[]) || []
    const nextPagination = response.data.pagination || referralsPagination.value
    const clampedPage = resolveClampedPage(page, nextRows.length, nextPagination.total_page)
    if (clampedPage !== null) {
      await fetchProfileReferrals(clampedPage)
      return
    }
    referralsRows.value = nextRows
    referralsPagination.value = nextPagination
  } catch {
    if (!referralsRequest.isLatest(token)) return
    referralsRows.value = []
  } finally {
    if (referralsRequest.isLatest(token)) referralsLoading.value = false
  }
}

const openReferralsSheet = (row: Record<string, unknown>) => {
  const profileID = resolveProfileID(row)
  if (!profileID || !canViewReferrals.value) return
  const profile = resolveProfile(row)
  referralsTargetProfileID.value = profileID
  referralsTargetCode.value = String(profile.code || profile.affiliate_code || `#${profileID}`)
  referralsStatus.value = 'all'
  referralsPagination.value = { page: 1, page_size: 20, total: 0, total_page: 1 }
  referralsSheetOpen.value = true
  void fetchProfileReferrals(1)
}

const changeReferralsStatus = (next: 'all' | 'converted' | 'unconverted') => {
  if (referralsStatus.value === next) return
  referralsStatus.value = next
  void fetchProfileReferrals(1)
}

const changeReferralsPage = (page: number) => {
  if (page < 1 || page > referralsPagination.value.total_page) return
  void fetchProfileReferrals(page)
}

const referralSourceLabel = (source?: string) => {
  const key = `admin.affiliatesUsers.referrals.sources.${source || ''}`
  const translated = t(key)
  return translated === key ? source || '-' : translated
}

const configDialogOpen = ref(false)
const configDialogMode = ref<'single' | 'batch'>('single')
const configTargetProfileID = ref<number | null>(null)
const savingConfig = ref(false)
const configForm = reactive({
  commission_rate_percent: '',
  order_commission_cap_amount: '',
  commission_cap_amount: '',
  rate_note: '',
})
const batchApply = reactive({
  commission_rate_percent: false,
  order_commission_cap_amount: false,
  commission_cap_amount: false,
  rate_note: false,
})
const pagination = ref({
  page: 1,
  page_size: 20,
  total: 0,
  total_page: 1,
})

const filters = reactive({
  keyword: '',
  code: '',
  status: '__all__',
})

const normalizeFilterValue = (value: string) => (value === '__all__' ? '' : value)
const userDetailLink = (userId: number) => adminUrl(`/users/${userId}`)

const parseNumber = (value: unknown, fallback = 0) => {
  const parsed = Number(value)
  return Number.isFinite(parsed) ? parsed : fallback
}

const pickStatAmount = (stats: Record<string, unknown> | undefined, camelKey: string, snakeKey: string) => {
  const value = stats?.[snakeKey] ?? stats?.[camelKey]
  if (value === null || value === undefined || value === '') {
    return '0.00'
  }
  return String(value)
}

const pickStatNumber = (stats: Record<string, unknown> | undefined, camelKey: string, snakeKey: string) => {
  return parseNumber(stats?.[snakeKey] ?? stats?.[camelKey], 0)
}

const conversionRateText = (stats: Record<string, unknown> | undefined) => {
  const value = pickStatNumber(stats, 'ConversionRate', 'conversion_rate')
  return `${value.toFixed(2)}%`
}

const rowsRequest = createLatestRequestGuard()

const fetchRows = async (page = 1, options: ListFetchOptions = {}) => {
  const token = rowsRequest.next()
  if (!options.preserveRows) loading.value = true
  try {
    const response = await adminAPI.getAffiliateUsers({
      page,
      page_size: pagination.value.page_size,
      keyword: filters.keyword || undefined,
      code: filters.code || undefined,
      status: normalizeFilterValue(filters.status) || undefined,
    })
    if (!rowsRequest.isLatest(token)) return
    rows.value = (response.data.data as any[]) || []
    const currentIDs = new Set(
      rows.value
        .map((item) => resolveProfileID(item))
        .filter((id) => id > 0),
    )
    selectedIds.value = selectedIds.value.filter((id) => currentIDs.has(id))
    pagination.value = response.data.pagination || pagination.value
  } catch {
    if (!rowsRequest.isLatest(token)) return
    if (!options.preserveRows) {
      rows.value = []
      selectedIds.value = []
    }
  } finally {
    if (rowsRequest.isLatest(token) && !options.preserveRows) loading.value = false
  }
}

const handleSearch = () => {
  fetchRows(1, { preserveRows: true })
}
const debouncedSearch = useDebounceFn(handleSearch, 300)

const reloadCurrentPage = () => fetchRows(pagination.value.page, { preserveRows: true })

const refreshCurrentPage = () => {
  refreshList(reloadCurrentPage)
}

const changePage = (page: number) => {
  if (page < 1 || page > pagination.value.total_page) return
  fetchRows(page)
}

const pageSizeOptions = [10, 20, 50, 100]

const changePageSize = (size: number) => {
  if (size === pagination.value.page_size) return
  pagination.value.page_size = size
  fetchRows(1)
}

const statusLabel = (status?: string) => {
  if (status === AFFILIATE_PROFILE_STATUS_ACTIVE) return t('admin.affiliatesUsers.status.active')
  if (status === AFFILIATE_PROFILE_STATUS_DISABLED) return t('admin.affiliatesUsers.status.disabled')
  return status || '-'
}

const statusClass = (status?: string) => {
  if (status === AFFILIATE_PROFILE_STATUS_ACTIVE) return 'border-emerald-200 bg-emerald-50 text-emerald-700'
  if (status === AFFILIATE_PROFILE_STATUS_DISABLED) return 'border-zinc-200 bg-zinc-50 text-zinc-700'
  return 'border-border bg-muted/30 text-muted-foreground'
}

const resolveProfileID = (row: Record<string, unknown>) => Number((row?.profile as Record<string, unknown>)?.id || row?.id || 0)
const resolveUserID = (row: Record<string, unknown>) => Number((row?.profile as Record<string, unknown>)?.user_id || row?.user_id || 0)
const resolveProfileStatus = (row: Record<string, unknown>) => String((row?.profile as Record<string, unknown>)?.status || row?.status || '').trim()
const resolveProfile = (row: Record<string, unknown>) => ((row?.profile as Record<string, unknown>) || row || {})
const formatRateBadge = (row: Record<string, unknown>) => {
  const rate = resolveProfile(row).commission_rate_percent
  if (rate === null || rate === undefined || rate === '') return ''
  const parsed = Number(rate)
  if (Number.isFinite(parsed) && parsed === 0) return t('admin.affiliatesUsers.config.disabledRate')
  return `${rate}%`
}
const canToggleStatus = (row: Record<string, unknown>) => resolveProfileID(row) > 0

const openSingleConfigDialog = (row: Record<string, unknown>) => {
  const profile = resolveProfile(row)
  const id = resolveProfileID(row)
  if (id <= 0) return
  configDialogMode.value = 'single'
  configTargetProfileID.value = id
  configForm.commission_rate_percent = profile.commission_rate_percent != null ? String(profile.commission_rate_percent) : ''
  configForm.order_commission_cap_amount = profile.order_commission_cap_amount != null ? String(profile.order_commission_cap_amount) : ''
  configForm.commission_cap_amount = profile.commission_cap_amount != null ? String(profile.commission_cap_amount) : ''
  configForm.rate_note = typeof profile.rate_note === 'string' ? profile.rate_note : ''
  configDialogOpen.value = true
}

const openBatchConfigDialog = () => {
  if (selectedIds.value.length === 0) return
  configDialogMode.value = 'batch'
  configTargetProfileID.value = null
  configForm.commission_rate_percent = ''
  configForm.order_commission_cap_amount = ''
  configForm.commission_cap_amount = ''
  configForm.rate_note = ''
  batchApply.commission_rate_percent = false
  batchApply.order_commission_cap_amount = false
  batchApply.commission_cap_amount = false
  batchApply.rate_note = false
  configDialogOpen.value = true
}

const resetSingleConfigForm = () => {
  configForm.commission_rate_percent = ''
  configForm.order_commission_cap_amount = ''
  configForm.commission_cap_amount = ''
  configForm.rate_note = ''
}

const nullableFieldValue = (raw: string): string | null => {
  const trimmed = raw.trim()
  return trimmed === '' ? null : trimmed
}

const submitConfigDialog = async () => {
  if (savingConfig.value) return
  if (configDialogMode.value === 'single') {
    const profileID = configTargetProfileID.value
    if (!profileID || profileID <= 0) return
    const payload: AdminAffiliateUserConfigPayload = {
      commission_rate_percent: nullableFieldValue(configForm.commission_rate_percent),
      order_commission_cap_amount: nullableFieldValue(configForm.order_commission_cap_amount),
      commission_cap_amount: nullableFieldValue(configForm.commission_cap_amount),
      rate_note: configForm.rate_note.trim(),
    }
    savingConfig.value = true
    try {
      await adminAPI.updateAffiliateUserConfig(profileID, payload)
      notifySuccess(t('admin.affiliatesUsers.config.saveSuccess'))
      configDialogOpen.value = false
      await reloadCurrentPage()
    } catch (err: any) {
      notifyError(err?.message || t('admin.affiliatesUsers.config.saveFailed'))
    } finally {
      savingConfig.value = false
    }
    return
  }

  const payload: AdminAffiliateUserConfigPayload = {}
  if (batchApply.commission_rate_percent) {
    payload.commission_rate_percent = nullableFieldValue(configForm.commission_rate_percent)
  }
  if (batchApply.order_commission_cap_amount) {
    payload.order_commission_cap_amount = nullableFieldValue(configForm.order_commission_cap_amount)
  }
  if (batchApply.commission_cap_amount) {
    payload.commission_cap_amount = nullableFieldValue(configForm.commission_cap_amount)
  }
  if (batchApply.rate_note) {
    payload.rate_note = configForm.rate_note.trim()
  }
  if (Object.keys(payload).length === 0) {
    notifyError(t('admin.affiliatesUsers.config.selectAtLeastOneField'))
    return
  }

  savingConfig.value = true
  try {
    const count = selectedIds.value.length
    await adminAPI.batchUpdateAffiliateUserConfig({
      profile_ids: selectedIds.value,
      ...payload,
    })
    notifySuccess(t('admin.affiliatesUsers.config.batchSuccess', { count }))
    configDialogOpen.value = false
    selectedIds.value = []
    await reloadCurrentPage()
  } catch (err: any) {
    notifyError(err?.message || t('admin.affiliatesUsers.config.batchFailed'))
  } finally {
    savingConfig.value = false
  }
}
const allSelected = computed(() => {
  if (rows.value.length === 0) return false
  return rows.value.every((item) => {
    const id = resolveProfileID(item)
    return id > 0 && selectedIds.value.includes(id)
  })
})

const toggleSelectAll = () => {
  if (allSelected.value) {
    selectedIds.value = []
    return
  }
  selectedIds.value = rows.value
    .map((item) => resolveProfileID(item))
    .filter((id) => id > 0)
}

const toggleAffiliateUserSelected = (id: number, v: boolean | 'indeterminate') => {
  toggleArrayMember(selectedIds, id, v)
}

const toggleProfileStatus = async (row: Record<string, unknown>) => {
  const profileID = resolveProfileID(row)
  if (profileID <= 0) return
  const currentStatus = resolveProfileStatus(row)
  const isActive = currentStatus === AFFILIATE_PROFILE_STATUS_ACTIVE
  const nextStatus = isActive ? AFFILIATE_PROFILE_STATUS_DISABLED : AFFILIATE_PROFILE_STATUS_ACTIVE

  const confirmed = await confirmAction({
    description: isActive
      ? t('admin.affiliatesUsers.actions.disableConfirm', { id: profileID })
      : t('admin.affiliatesUsers.actions.enableConfirm', { id: profileID }),
  })
  if (!confirmed) return

  operatingProfileID.value = profileID
  try {
    await adminAPI.updateAffiliateUserStatus(profileID, { status: nextStatus })
    notifySuccess(
      isActive
        ? t('admin.affiliatesUsers.actions.disableSuccess')
        : t('admin.affiliatesUsers.actions.enableSuccess'),
    )
    await reloadCurrentPage()
  } catch (err: any) {
    notifyError(
      err?.message
      || (isActive
        ? t('admin.affiliatesUsers.actions.disableFailed')
        : t('admin.affiliatesUsers.actions.enableFailed')),
    )
  } finally {
    operatingProfileID.value = null
  }
}

const batchUpdateStatus = async (status: string) => {
  if (selectedIds.value.length === 0) return
  const isEnable = status === AFFILIATE_PROFILE_STATUS_ACTIVE
  const confirmed = await confirmAction({
    description: t('admin.affiliatesUsers.batch.confirm', { count: selectedIds.value.length }),
  })
  if (!confirmed) return

  try {
    await adminAPI.batchUpdateAffiliateUserStatus({
      profile_ids: selectedIds.value,
      status,
    })
    notifySuccess(
      isEnable
        ? t('admin.affiliatesUsers.batch.enableSuccess', { count: selectedIds.value.length })
        : t('admin.affiliatesUsers.batch.disableSuccess', { count: selectedIds.value.length }),
    )
    selectedIds.value = []
    await reloadCurrentPage()
  } catch (err: any) {
    notifyError(
      err?.message
      || (isEnable
        ? t('admin.affiliatesUsers.batch.enableFailed')
        : t('admin.affiliatesUsers.batch.disableFailed')),
    )
  }
}

onMounted(() => {
  fetchRows()
})
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <h1 class="text-2xl font-semibold">{{ t('admin.affiliatesUsers.title') }}</h1>
    </div>

    <div class="rounded-xl border border-border bg-card p-4 shadow-sm">
      <div class="flex flex-wrap items-center gap-3">
        <div class="w-full md:w-56">
          <Input v-model="filters.keyword" :placeholder="t('admin.affiliatesUsers.filters.keyword')" @update:modelValue="debouncedSearch" />
        </div>
        <div class="w-full md:w-44">
          <Input v-model="filters.code" :placeholder="t('admin.affiliatesUsers.filters.code')" @update:modelValue="debouncedSearch" />
        </div>
        <div class="w-full md:w-44">
          <Select v-model="filters.status" @update:modelValue="handleSearch">
            <SelectTrigger class="h-9 w-full">
              <SelectValue :placeholder="t('admin.affiliatesUsers.filters.statusAll')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="__all__">{{ t('admin.affiliatesUsers.filters.statusAll') }}</SelectItem>
              <SelectItem :value="AFFILIATE_PROFILE_STATUS_ACTIVE">{{ t('admin.affiliatesUsers.status.active') }}</SelectItem>
              <SelectItem :value="AFFILIATE_PROFILE_STATUS_DISABLED">{{ t('admin.affiliatesUsers.status.disabled') }}</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div class="flex-1"></div>
        <template v-if="selectedIds.length > 0">
          <Button
            v-if="canBatchConfig"
            size="sm"
            variant="outline"
            @click="openBatchConfigDialog"
          >
            {{ t('admin.affiliatesUsers.batch.config') }}
          </Button>
          <Button
            v-if="canBatchStatus"
            size="sm"
            variant="outline"
            class="border-emerald-200 text-emerald-700 hover:bg-emerald-50"
            @click="batchUpdateStatus(AFFILIATE_PROFILE_STATUS_ACTIVE)"
          >
            {{ t('admin.affiliatesUsers.batch.enable') }}
          </Button>
          <Button
            v-if="canBatchStatus"
            size="sm"
            variant="outline"
            class="border-destructive/40 text-destructive hover:bg-destructive/10"
            @click="batchUpdateStatus(AFFILIATE_PROFILE_STATUS_DISABLED)"
          >
            {{ t('admin.affiliatesUsers.batch.disable') }}
          </Button>
        </template>
        <Button size="sm" variant="outline" :disabled="refreshing" @click="refreshCurrentPage">{{ t('admin.common.refresh') }}</Button>
      </div>
    </div>

    <div class="rounded-xl border border-border bg-card overflow-x-auto">
      <Table class="min-w-[1100px]">
        <TableHeader class="border-b border-border bg-muted/40 text-xs uppercase text-muted-foreground">
          <TableRow>
            <TableHead class="px-6 py-3">
              <Checkbox :model-value="allSelected" @update:model-value="toggleSelectAll" />
            </TableHead>
            <TableHead class="px-6 py-3">{{ t('admin.affiliatesUsers.table.id') }}</TableHead>
            <TableHead class="min-w-[160px] px-6 py-3">{{ t('admin.affiliatesUsers.table.user') }}</TableHead>
            <TableHead class="min-w-[140px] px-6 py-3">{{ t('admin.affiliatesUsers.table.code') }}</TableHead>
            <TableHead class="px-6 py-3">{{ t('admin.affiliatesUsers.table.clicks') }}</TableHead>
            <TableHead class="px-6 py-3">{{ t('admin.affiliatesUsers.table.referrals') }}</TableHead>
            <TableHead class="px-6 py-3">{{ t('admin.affiliatesUsers.table.validOrders') }}</TableHead>
            <TableHead class="px-6 py-3">{{ t('admin.affiliatesUsers.table.conversionRate') }}</TableHead>
            <TableHead class="px-6 py-3">{{ t('admin.affiliatesUsers.table.pending') }}</TableHead>
            <TableHead class="px-6 py-3">{{ t('admin.affiliatesUsers.table.available') }}</TableHead>
            <TableHead class="px-6 py-3">{{ t('admin.affiliatesUsers.table.withdrawing') }}</TableHead>
            <TableHead class="px-6 py-3">{{ t('admin.affiliatesUsers.table.withdrawn') }}</TableHead>
            <TableHead class="min-w-[160px] px-6 py-3">{{ t('admin.affiliatesUsers.table.rateConfig') }}</TableHead>
            <TableHead class="min-w-[90px] px-6 py-3">{{ t('admin.affiliatesUsers.table.status') }}</TableHead>
            <TableHead class="min-w-[140px] px-6 py-3">{{ t('admin.affiliatesUsers.table.createdAt') }}</TableHead>
            <TableHead class="min-w-[180px] px-6 py-3 text-right">{{ t('admin.affiliatesUsers.table.action') }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody class="divide-y divide-border">
          <TableRow v-if="loading">
            <TableCell :colspan="16" class="p-0">
              <TableSkeleton :columns="16" :rows="5" />
            </TableCell>
          </TableRow>
          <TableRow v-else-if="rows.length === 0">
            <TableCell colspan="16" class="px-6 py-8 text-center text-muted-foreground">{{ t('admin.affiliatesUsers.empty') }}</TableCell>
          </TableRow>
          <TableRow v-for="item in rows" :key="item?.profile?.id || item?.id" class="hover:bg-muted/30">
            <TableCell class="px-6 py-4">
              <Checkbox
                :model-value="selectedIds.includes(resolveProfileID(item))"
                :disabled="resolveProfileID(item) <= 0"
                @update:model-value="(v) => toggleAffiliateUserSelected(resolveProfileID(item), v)"
              />
            </TableCell>
            <TableCell class="px-6 py-4">
              <IdCell :value="item?.profile?.id || item?.id" />
            </TableCell>
            <TableCell class="min-w-[160px] px-6 py-4 text-xs text-muted-foreground">
              <div>
                <a
                  v-if="resolveUserID(item) > 0"
                  :href="userDetailLink(resolveUserID(item))"
                  target="_blank"
                  rel="noopener"
                  class="font-mono text-primary underline-offset-4 hover:underline"
                >
                  #{{ resolveUserID(item) }}
                </a>
                <span v-else class="text-foreground">-</span>
              </div>
              <div v-if="item?.profile?.user?.display_name" class="mt-0.5 break-words text-foreground">{{ item.profile.user.display_name }}</div>
              <div v-if="item?.profile?.user?.email" class="mt-0.5 break-all">{{ item.profile.user.email }}</div>
            </TableCell>
            <TableCell class="min-w-[140px] px-6 py-4">
              <span class="break-all rounded-md border border-border bg-muted/30 px-2 py-1 font-mono text-xs text-foreground">
                {{ item?.profile?.code || item?.profile?.affiliate_code || '-' }}
              </span>
            </TableCell>
            <TableCell class="px-6 py-4 font-mono text-xs text-foreground">{{ pickStatNumber(item?.stats, 'ClickCount', 'click_count') }}</TableCell>
            <TableCell class="px-6 py-4 font-mono text-xs text-foreground">{{ pickStatNumber(item?.stats, 'ReferralCount', 'referral_count') }}</TableCell>
            <TableCell class="px-6 py-4 font-mono text-xs text-foreground">{{ pickStatNumber(item?.stats, 'ValidOrderCount', 'valid_order_count') }}</TableCell>
            <TableCell class="px-6 py-4 font-mono text-xs text-foreground">{{ conversionRateText(item?.stats) }}</TableCell>
            <TableCell class="px-6 py-4 font-mono text-xs text-foreground">{{ pickStatAmount(item?.stats, 'PendingCommission', 'pending_commission') }}</TableCell>
            <TableCell class="px-6 py-4 font-mono text-xs text-foreground">{{ pickStatAmount(item?.stats, 'AvailableCommission', 'available_commission') }}</TableCell>
            <TableCell class="px-6 py-4 font-mono text-xs text-foreground">{{ pickStatAmount(item?.stats, 'WithdrawingCommission', 'withdrawing_commission') }}</TableCell>
            <TableCell class="px-6 py-4 font-mono text-xs text-foreground">{{ pickStatAmount(item?.stats, 'WithdrawnCommission', 'withdrawn_commission') }}</TableCell>
            <TableCell class="min-w-[160px] px-6 py-4 text-xs">
              <div class="flex flex-col items-start gap-1">
                <span
                  v-if="formatRateBadge(item)"
                  class="inline-flex rounded-full border border-indigo-200 bg-indigo-50 px-2 py-0.5 font-mono text-xs text-indigo-700"
                >
                  {{ formatRateBadge(item) }}
                </span>
                <span v-else class="text-muted-foreground">{{ t('admin.affiliatesUsers.config.inherit') }}</span>
                <span v-if="resolveProfile(item).order_commission_cap_amount != null" class="font-mono text-[11px] text-muted-foreground">
                  {{ t('admin.affiliatesUsers.config.orderCapShort', { amount: resolveProfile(item).order_commission_cap_amount }) }}
                </span>
                <span v-if="resolveProfile(item).commission_cap_amount != null" class="font-mono text-[11px] text-muted-foreground">
                  {{
                    t('admin.affiliatesUsers.config.cumulativeCapShort', {
                      used: pickStatAmount(item?.stats, 'UsedCommissionQuota', 'used_commission_quota'),
                      cap: resolveProfile(item).commission_cap_amount,
                    })
                  }}
                </span>
                <span v-if="resolveProfile(item).rate_note" class="max-w-[180px] truncate text-[11px] text-muted-foreground" :title="String(resolveProfile(item).rate_note)">
                  {{ resolveProfile(item).rate_note }}
                </span>
              </div>
            </TableCell>
            <TableCell class="min-w-[90px] px-6 py-4 text-xs">
              <span class="inline-flex rounded-full border px-2.5 py-1 text-xs" :class="statusClass(item?.profile?.status || item?.status)">
                {{ statusLabel(item?.profile?.status || item?.status) }}
              </span>
            </TableCell>
            <TableCell class="min-w-[140px] px-6 py-4 text-xs text-muted-foreground">{{ formatDate(item?.profile?.created_at || item?.created_at) }}</TableCell>
            <TableCell class="min-w-[180px] px-6 py-4 text-right">
              <div class="flex items-center justify-end gap-2">
                <Button
                  v-if="canViewReferrals"
                  size="sm"
                  variant="outline"
                  :disabled="resolveProfileID(item) <= 0"
                  @click="openReferralsSheet(item)"
                >
                  {{ t('admin.affiliatesUsers.actions.viewReferrals') }}
                </Button>
                <Button
                  v-if="canUpdateConfig"
                  size="sm"
                  variant="outline"
                  :disabled="resolveProfileID(item) <= 0"
                  @click="openSingleConfigDialog(item)"
                >
                  {{ t('admin.affiliatesUsers.actions.config') }}
                </Button>
                <Button
                  v-if="canUpdateStatus"
                  size="sm"
                  variant="outline"
                  :disabled="!canToggleStatus(item) || operatingProfileID === resolveProfileID(item)"
                  @click="toggleProfileStatus(item)"
                >
                  {{
                    resolveProfileStatus(item) === AFFILIATE_PROFILE_STATUS_ACTIVE
                      ? t('admin.affiliatesUsers.actions.disable')
                      : t('admin.affiliatesUsers.actions.enable')
                  }}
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

    <Dialog v-model:open="configDialogOpen">
      <DialogContent class="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>
            {{
              configDialogMode === 'single'
                ? t('admin.affiliatesUsers.config.singleTitle', { id: configTargetProfileID || 0 })
                : t('admin.affiliatesUsers.config.batchTitle', { count: selectedIds.length })
            }}
          </DialogTitle>
          <DialogDescription>
            {{ t('admin.affiliatesUsers.config.description') }}
          </DialogDescription>
        </DialogHeader>

        <form class="space-y-4" @submit.prevent="submitConfigDialog">
          <div class="space-y-2">
            <div class="flex items-center justify-between gap-2">
              <Label for="aff-cfg-rate">{{ t('admin.affiliatesUsers.config.rateLabel') }}</Label>
              <label v-if="configDialogMode === 'batch'" class="flex items-center gap-1.5 text-xs text-muted-foreground">
                <Checkbox :model-value="batchApply.commission_rate_percent" @update:model-value="(v) => (batchApply.commission_rate_percent = Boolean(v))" />
                {{ t('admin.affiliatesUsers.config.applyField') }}
              </label>
            </div>
            <Input
              id="aff-cfg-rate"
              v-model="configForm.commission_rate_percent"
              type="text"
              inputmode="decimal"
              :placeholder="t('admin.affiliatesUsers.config.ratePlaceholder')"
              @update:model-value="() => { if (configDialogMode === 'batch') batchApply.commission_rate_percent = true }"
            />
          </div>

          <div class="space-y-2">
            <div class="flex items-center justify-between gap-2">
              <Label for="aff-cfg-order-cap">{{ t('admin.affiliatesUsers.config.orderCapLabel') }}</Label>
              <label v-if="configDialogMode === 'batch'" class="flex items-center gap-1.5 text-xs text-muted-foreground">
                <Checkbox :model-value="batchApply.order_commission_cap_amount" @update:model-value="(v) => (batchApply.order_commission_cap_amount = Boolean(v))" />
                {{ t('admin.affiliatesUsers.config.applyField') }}
              </label>
            </div>
            <Input
              id="aff-cfg-order-cap"
              v-model="configForm.order_commission_cap_amount"
              type="text"
              inputmode="decimal"
              :placeholder="t('admin.affiliatesUsers.config.orderCapPlaceholder')"
              @update:model-value="() => { if (configDialogMode === 'batch') batchApply.order_commission_cap_amount = true }"
            />
          </div>

          <div class="space-y-2">
            <div class="flex items-center justify-between gap-2">
              <Label for="aff-cfg-cum-cap">{{ t('admin.affiliatesUsers.config.cumulativeCapLabel') }}</Label>
              <label v-if="configDialogMode === 'batch'" class="flex items-center gap-1.5 text-xs text-muted-foreground">
                <Checkbox :model-value="batchApply.commission_cap_amount" @update:model-value="(v) => (batchApply.commission_cap_amount = Boolean(v))" />
                {{ t('admin.affiliatesUsers.config.applyField') }}
              </label>
            </div>
            <Input
              id="aff-cfg-cum-cap"
              v-model="configForm.commission_cap_amount"
              type="text"
              inputmode="decimal"
              :placeholder="t('admin.affiliatesUsers.config.cumulativeCapPlaceholder')"
              @update:model-value="() => { if (configDialogMode === 'batch') batchApply.commission_cap_amount = true }"
            />
          </div>

          <div class="space-y-2">
            <div class="flex items-center justify-between gap-2">
              <Label for="aff-cfg-note">{{ t('admin.affiliatesUsers.config.noteLabel') }}</Label>
              <label v-if="configDialogMode === 'batch'" class="flex items-center gap-1.5 text-xs text-muted-foreground">
                <Checkbox :model-value="batchApply.rate_note" @update:model-value="(v) => (batchApply.rate_note = Boolean(v))" />
                {{ t('admin.affiliatesUsers.config.applyField') }}
              </label>
            </div>
            <Input
              id="aff-cfg-note"
              v-model="configForm.rate_note"
              type="text"
              maxlength="255"
              :placeholder="t('admin.affiliatesUsers.config.notePlaceholder')"
              @update:model-value="() => { if (configDialogMode === 'batch') batchApply.rate_note = true }"
            />
          </div>

          <DialogFooter class="flex flex-wrap items-center justify-between gap-2 pt-2">
            <Button
              v-if="configDialogMode === 'single'"
              type="button"
              variant="ghost"
              size="sm"
              @click="resetSingleConfigForm"
            >
              {{ t('admin.affiliatesUsers.config.resetToInherit') }}
            </Button>
            <div class="ml-auto flex items-center gap-2">
              <Button type="button" variant="outline" @click="configDialogOpen = false">{{ t('admin.common.cancel') }}</Button>
              <Button type="submit" :disabled="savingConfig">{{ t('admin.common.save') }}</Button>
            </div>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>

    <Sheet v-model:open="referralsSheetOpen">
      <SheetContent side="right" class="w-full overflow-y-auto sm:max-w-3xl">
        <SheetHeader>
          <SheetTitle>{{ t('admin.affiliatesUsers.referrals.title', { code: referralsTargetCode }) }}</SheetTitle>
          <SheetDescription>{{ t('admin.affiliatesUsers.referrals.description') }}</SheetDescription>
        </SheetHeader>

        <div class="mt-4 space-y-4">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div role="group" :aria-label="t('admin.affiliatesUsers.referrals.title', { code: referralsTargetCode })" class="inline-flex items-center gap-1">
              <Button
                v-for="opt in referralStatusOptions"
                :key="opt.value"
                type="button"
                size="sm"
                :variant="referralsStatus === opt.value ? 'default' : 'outline'"
                :aria-pressed="referralsStatus === opt.value"
                @click="changeReferralsStatus(opt.value)"
              >
                {{ opt.label }}
              </Button>
            </div>
            <Button type="button" size="sm" variant="outline" :disabled="referralsLoading" @click="fetchProfileReferrals(referralsPagination.page)">
              {{ t('admin.common.refresh') }}
            </Button>
          </div>

          <div tabindex="0" role="region" :aria-label="t('admin.affiliatesUsers.referrals.title', { code: referralsTargetCode })" class="overflow-x-auto rounded-xl border border-border bg-card">
            <Table>
              <TableHeader class="border-b border-border bg-muted/40 text-xs uppercase text-muted-foreground">
                <TableRow>
                  <TableHead class="px-4 py-3">{{ t('admin.affiliatesUsers.referrals.table.customer') }}</TableHead>
                  <TableHead class="px-4 py-3">{{ t('admin.affiliatesUsers.referrals.table.source') }}</TableHead>
                  <TableHead class="px-4 py-3">{{ t('admin.affiliatesUsers.referrals.table.status') }}</TableHead>
                  <TableHead class="px-4 py-3">{{ t('admin.affiliatesUsers.referrals.table.validOrders') }}</TableHead>
                  <TableHead class="px-4 py-3">{{ t('admin.affiliatesUsers.referrals.table.totalCommission') }}</TableHead>
                  <TableHead class="px-4 py-3">{{ t('admin.affiliatesUsers.referrals.table.registeredAt') }}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody class="divide-y divide-border">
                <TableRow v-if="referralsLoading">
                  <TableCell :colspan="6" class="p-0">
                    <TableSkeleton :columns="6" :rows="4" />
                  </TableCell>
                </TableRow>
                <TableRow v-else-if="referralsRows.length === 0">
                  <TableCell :colspan="6" class="px-4 py-8 text-center text-muted-foreground">
                    {{ t('admin.affiliatesUsers.referrals.empty') }}
                  </TableCell>
                </TableRow>
                <TableRow v-for="refItem in referralsRows" :key="refItem.id" class="hover:bg-muted/30">
                  <TableCell class="px-4 py-3 text-xs text-muted-foreground">
                    <div>
                      <a
                        v-if="refItem.referred_user_id > 0"
                        :href="userDetailLink(refItem.referred_user_id)"
                        target="_blank"
                        rel="noopener"
                        class="font-mono text-primary underline-offset-4 hover:underline"
                      >
                        #{{ refItem.referred_user_id }}
                      </a>
                      <span v-else>-</span>
                    </div>
                    <div v-if="refItem.user_display_name" class="mt-0.5 text-foreground">{{ refItem.user_display_name }}</div>
                    <div v-if="refItem.user_email" class="mt-0.5 break-all">{{ refItem.user_email }}</div>
                  </TableCell>
                  <TableCell class="px-4 py-3 text-xs text-muted-foreground">{{ referralSourceLabel(refItem.source) }}</TableCell>
                  <TableCell class="px-4 py-3 text-xs">
                    <span
                      class="inline-flex rounded-full border px-2 py-0.5 text-xs"
                      :class="refItem.converted ? 'border-emerald-200 bg-emerald-50 text-emerald-700' : 'border-zinc-200 bg-zinc-50 text-zinc-700'"
                    >
                      {{
                        refItem.converted
                          ? t('admin.affiliatesUsers.referrals.status.converted')
                          : t('admin.affiliatesUsers.referrals.status.unconverted')
                      }}
                    </span>
                  </TableCell>
                  <TableCell class="px-4 py-3 font-mono text-xs text-foreground">{{ refItem.valid_order_count }}</TableCell>
                  <TableCell class="px-4 py-3 font-mono text-xs font-medium text-foreground">{{ refItem.total_commission }}</TableCell>
                  <TableCell class="px-4 py-3 text-xs text-muted-foreground">{{ formatDate(refItem.created_at) }}</TableCell>
                </TableRow>
              </TableBody>
            </Table>

            <ListPagination
              :page="referralsPagination.page"
              :total-page="referralsPagination.total_page"
              :total="referralsPagination.total"
              :page-size="referralsPagination.page_size"
              @change-page="changeReferralsPage"
            />
          </div>
        </div>
      </SheetContent>
    </Sheet>
  </div>
</template>
