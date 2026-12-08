<script setup lang="ts">
import { onMounted, reactive, ref, watch } from 'vue'
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, CheckCircle2, RefreshCw, XCircle } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import type {
  AdminConfirmManualRenewalItemPayload,
  AdminManualRenewalListParams,
  AdminManualRenewalView,
} from '@/api/types'
import IdCell from '@/components/IdCell.vue'
import ListPagination from '@/components/ListPagination.vue'
import TableSkeleton from '@/components/TableSkeleton.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogDescription, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { formatDate, formatMoney } from '@/utils/format'
import { createLatestRequestGuard, resolveClampedPage } from '@/utils/latestRequest'
import { notifyError, notifySuccess } from '@/utils/notify'
import { formatDateTimeLocalInput, formatStaticIPEndpoint, parseDateTimeLocalToISO } from '@/utils/staticIp'

const ALL_VALUE = '__all__'
const pageSizeOptions = [10, 20, 50, 100]

interface ConfirmItemDraft {
  instance_id: number
  label: string
  current_expire_at?: string
  new_expire_at_local: string
  rotate_credentials: boolean
  host: string
  port: string
  exit_ip: string
  username: string
  password: string
  protocol: string
}

const props = defineProps<{
  canConfirm: boolean
  canFail: boolean
  canViewOrders: boolean
  canViewUsers: boolean
  initialOrderNo?: string
}>()

const emit = defineEmits<{
  (e: 'pending-count-change', count: number): void
  (e: 'processed'): void
}>()

const { t } = useI18n()

const loading = ref(true)
const items = ref<AdminManualRenewalView[]>([])
const listGuard = createLatestRequestGuard()

const pagination = reactive({
  page: 1,
  page_size: 20,
  total: 0,
  total_page: 1,
})

const filters = reactive({
  status: 'paid',
  out_of_window: ALL_VALUE,
  order_no: props.initialOrderNo || '',
  keyword: '',
})

const showConfirmDialog = ref(false)
const confirmLoading = ref(false)
const confirmSubmitting = ref(false)
const confirmTarget = ref<AdminManualRenewalView | null>(null)
const confirmItems = ref<ConfirmItemDraft[]>([])
const confirmDeliveryNote = ref('')
const confirmError = ref('')

const showFailDialog = ref(false)
const failSubmitting = ref(false)
const failTarget = ref<AdminManualRenewalView | null>(null)
const failReason = ref('')
const failError = ref('')

const refreshPaidBadgeCount = async () => {
  try {
    const res = await adminAPI.getManualStaticIPRenewals({ status: 'paid', page: 1, page_size: 1 })
    const total = Number(res.data?.pagination?.total ?? 0)
    emit('pending-count-change', Number.isFinite(total) ? total : 0)
  } catch (err: any) {
    if (!err?.__notified) {
      notifyError(err?.message || t('staticIps.manual.messages.renewalsLoadFailed'))
    }
  }
}

const fetchRenewals = async (page = 1) => {
  const token = listGuard.next()
  loading.value = true
  try {
    const params: AdminManualRenewalListParams = {
      page,
      page_size: pagination.page_size,
    }
    if (filters.status !== ALL_VALUE) params.status = filters.status
    if (filters.out_of_window !== ALL_VALUE) params.out_of_window = filters.out_of_window
    if (filters.order_no.trim()) params.order_no = filters.order_no.trim()
    if (filters.keyword.trim()) params.keyword = filters.keyword.trim()

    const res = await adminAPI.getManualStaticIPRenewals(params)
    if (!listGuard.isLatest(token)) return
    const rows = (res.data?.data || []) as AdminManualRenewalView[]
    const p = res.data?.pagination
    const clampedPage = resolveClampedPage(page, rows.length, p?.total_page)
    if (clampedPage !== null) {
      await fetchRenewals(clampedPage)
      return
    }
    items.value = rows
    if (p) {
      pagination.page = p.page
      pagination.page_size = p.page_size
      pagination.total = p.total
      pagination.total_page = Math.max(1, p.total_page || 1)
      if (
        filters.status === 'paid' &&
        filters.out_of_window === ALL_VALUE &&
        !filters.order_no.trim() &&
        !filters.keyword.trim()
      ) {
        emit('pending-count-change', p.total)
      }
    }
  } catch (err: any) {
    if (!listGuard.isLatest(token)) return
    items.value = []
    if (!err?.__notified) {
      notifyError(err?.message || t('staticIps.manual.messages.renewalsLoadFailed'))
    }
  } finally {
    if (listGuard.isLatest(token)) {
      loading.value = false
    }
  }
}

watch(
  () => props.initialOrderNo,
  (nextOrderNo) => {
    const trimmed = String(nextOrderNo || '').trim()
    if (trimmed && trimmed !== filters.order_no) {
      filters.order_no = trimmed
      filters.status = ALL_VALUE
      fetchRenewals(1)
    }
  },
)

const handleSearch = () => {
  fetchRenewals(1)
}

const handleReset = () => {
  filters.status = 'paid'
  filters.out_of_window = ALL_VALUE
  filters.order_no = ''
  filters.keyword = ''
  fetchRenewals(1)
}

const changePage = (page: number) => {
  if (page < 1 || page > pagination.total_page) return
  fetchRenewals(page)
}

const changePageSize = (size: number) => {
  if (size === pagination.page_size) return
  pagination.page_size = size
  fetchRenewals(1)
}

const renewalStatusBadgeClass = (status: string): string => {
  switch (status) {
    case 'paid':
      return 'border-amber-200 bg-amber-50 text-amber-700 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-300'
    case 'completed':
      return 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300'
    case 'failed':
      return 'border-rose-200 bg-rose-50 text-rose-700 dark:border-rose-800 dark:bg-rose-950/50 dark:text-rose-300'
    case 'pending':
      return 'border-sky-200 bg-sky-50 text-sky-700 dark:border-sky-800 dark:bg-sky-950/50 dark:text-sky-300'
    default:
      return 'border-border bg-muted/40 text-muted-foreground'
  }
}

const renewalStatusLabel = (status: string): string => {
  const key = `staticIps.manual.renewals.status.${status}`
  const translated = t(key)
  return translated === key ? status : translated
}

const buildConfirmDrafts = (view: AdminManualRenewalView): ConfirmItemDraft[] =>
  (view.instances || []).map((inst) => ({
    instance_id: inst.instance_id,
    label: `#${inst.instance_id} · ${formatStaticIPEndpoint(inst)}`,
    current_expire_at: inst.current_expire_at,
    new_expire_at_local: formatDateTimeLocalInput(inst.suggested_expire_at),
    rotate_credentials: false,
    host: inst.host || '',
    port: inst.port || '',
    exit_ip: inst.exit_ip || '',
    username: inst.username || '',
    password: inst.password || '',
    protocol: inst.protocol || 'socks5',
  }))

const openConfirmDialog = async (row: AdminManualRenewalView) => {
  confirmTarget.value = row
  confirmItems.value = buildConfirmDrafts(row)
  confirmDeliveryNote.value = ''
  confirmError.value = ''
  showConfirmDialog.value = true

  confirmLoading.value = true
  try {
    const res = await adminAPI.getManualStaticIPRenewal(row.operation_id)
    const fresh = res.data?.data as AdminManualRenewalView | undefined
    if (fresh && confirmTarget.value?.operation_id === row.operation_id) {
      confirmTarget.value = fresh
      confirmItems.value = buildConfirmDrafts(fresh)
    }
  } catch (err: any) {
    if (!err?.__notified) {
      notifyError(err?.message || t('staticIps.manual.messages.renewalsLoadFailed'))
    }
  } finally {
    confirmLoading.value = false
  }
}

const handleConfirmSubmit = async () => {
  const target = confirmTarget.value
  if (!target || confirmSubmitting.value) return
  confirmError.value = ''

  const payloadItems: AdminConfirmManualRenewalItemPayload[] = []
  for (const draft of confirmItems.value) {
    const iso = parseDateTimeLocalToISO(draft.new_expire_at_local)
    if (!iso) {
      confirmError.value = t('staticIps.manual.messages.expireAtRequired')
      return
    }
    const entry: AdminConfirmManualRenewalItemPayload = {
      instance_id: draft.instance_id,
      new_expire_at: iso,
    }
    if (draft.rotate_credentials) {
      if (draft.host.trim()) entry.host = draft.host.trim()
      if (draft.port.trim()) entry.port = draft.port.trim()
      entry.exit_ip = draft.exit_ip.trim()
      entry.username = draft.username.trim()
      entry.password = draft.password
      if (draft.protocol.trim()) entry.protocol = draft.protocol.trim()
    }
    payloadItems.push(entry)
  }

  confirmSubmitting.value = true
  try {
    await adminAPI.confirmManualStaticIPRenewal(target.operation_id, {
      items: payloadItems,
      delivery_note: confirmDeliveryNote.value.trim(),
    })
    showConfirmDialog.value = false
    confirmTarget.value = null
    notifySuccess(t('staticIps.manual.messages.renewalConfirmSuccess'))
    await Promise.all([fetchRenewals(pagination.page), refreshPaidBadgeCount()])
    emit('processed')
  } catch (err: any) {
    confirmError.value = err?.message || t('staticIps.manual.messages.renewalConfirmFailed')
    if (!err?.__notified) {
      notifyError(confirmError.value)
    }
  } finally {
    confirmSubmitting.value = false
  }
}

const openFailDialog = (row: AdminManualRenewalView) => {
  failTarget.value = row
  failReason.value = ''
  failError.value = ''
  showFailDialog.value = true
}

const handleFailSubmit = async () => {
  const target = failTarget.value
  if (!target || failSubmitting.value) return
  const reason = failReason.value.trim()
  if (!reason) {
    failError.value = t('staticIps.manual.messages.failReasonRequired')
    return
  }

  failSubmitting.value = true
  failError.value = ''
  try {
    await adminAPI.failManualStaticIPRenewal(target.operation_id, { reason })
    showFailDialog.value = false
    failTarget.value = null
    notifySuccess(t('staticIps.manual.messages.renewalFailSuccess'))
    await Promise.all([fetchRenewals(pagination.page), refreshPaidBadgeCount()])
    emit('processed')
  } catch (err: any) {
    failError.value = err?.message || t('staticIps.manual.messages.renewalFailFailed')
    if (!err?.__notified) {
      notifyError(failError.value)
    }
  } finally {
    failSubmitting.value = false
  }
}

defineExpose({
  refresh: () => Promise.all([fetchRenewals(pagination.page), refreshPaidBadgeCount()]),
})

onMounted(() => {
  if (props.initialOrderNo) {
    filters.status = ALL_VALUE
  }
  fetchRenewals(1)
  if (filters.status !== 'paid' || filters.order_no) {
    refreshPaidBadgeCount()
  }
})
</script>

<template>
  <div class="space-y-4" data-testid="manual-static-ip-renewals-tab">
    <search class="block rounded-xl border border-border bg-card p-4">
      <form class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-5" @submit.prevent="handleSearch">
        <div>
          <Select v-model="filters.status">
            <SelectTrigger class="h-9 w-full" data-testid="renewal-filter-status">
              <SelectValue :placeholder="t('staticIps.manual.renewals.filters.status')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="paid">{{ t('staticIps.manual.renewals.status.paid') }}</SelectItem>
              <SelectItem :value="ALL_VALUE">{{ t('staticIps.manual.renewals.status.all') }}</SelectItem>
              <SelectItem value="pending">{{ t('staticIps.manual.renewals.status.pending') }}</SelectItem>
              <SelectItem value="completed">{{ t('staticIps.manual.renewals.status.completed') }}</SelectItem>
              <SelectItem value="failed">{{ t('staticIps.manual.renewals.status.failed') }}</SelectItem>
              <SelectItem value="canceled">{{ t('staticIps.manual.renewals.status.canceled') }}</SelectItem>
            </SelectContent>
          </Select>
        </div>

        <div>
          <Select v-model="filters.out_of_window">
            <SelectTrigger class="h-9 w-full">
              <SelectValue :placeholder="t('staticIps.manual.renewals.filters.outOfWindow')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem :value="ALL_VALUE">{{ t('staticIps.manual.renewals.filters.allWindow') }}</SelectItem>
              <SelectItem value="true">{{ t('staticIps.manual.renewals.filters.onlyOutOfWindow') }}</SelectItem>
              <SelectItem value="false">{{ t('staticIps.manual.renewals.filters.onlyNormalWindow') }}</SelectItem>
            </SelectContent>
          </Select>
        </div>

        <Input
          v-model="filters.order_no"
          name="renewal_order_no"
          class="h-9"
          autocorrect="off"
          autocapitalize="none"
          spellcheck="false"
          :aria-label="t('staticIps.filters.orderNo')"
          :placeholder="t('staticIps.filters.orderNo')"
        />

        <Input
          v-model="filters.keyword"
          type="search"
          name="renewal_keyword"
          class="h-9"
          autocorrect="off"
          autocapitalize="none"
          spellcheck="false"
          :aria-label="t('staticIps.manual.renewals.filters.keyword')"
          :placeholder="t('staticIps.manual.renewals.filters.keyword')"
        />

        <div class="flex items-center gap-2">
          <Button type="submit" class="h-9 flex-1">{{ t('staticIps.filters.search') }}</Button>
          <Button type="button" class="h-9" variant="outline" @click="handleReset">{{ t('staticIps.filters.reset') }}</Button>
          <Button type="button" class="h-9 px-2.5" variant="outline" :disabled="loading" @click="fetchRenewals(pagination.page)">
            <RefreshCw class="h-4 w-4" :class="loading ? 'animate-spin' : ''" aria-hidden="true" />
            <span class="sr-only">{{ t('staticIps.refresh') }}</span>
          </Button>
        </div>
      </form>
    </search>

    <div class="overflow-x-auto rounded-xl border border-border bg-card">
      <Table class="min-w-[1080px]">
        <TableHeader class="border-b border-border bg-muted/40 text-xs uppercase text-muted-foreground">
          <TableRow>
            <TableHead scope="col" class="px-4 py-3">{{ t('staticIps.manual.renewals.columns.id') }}</TableHead>
            <TableHead scope="col" class="min-w-[170px] px-4 py-3">{{ t('staticIps.manual.renewals.columns.order') }}</TableHead>
            <TableHead scope="col" class="min-w-[160px] px-4 py-3">{{ t('staticIps.manual.renewals.columns.user') }}</TableHead>
            <TableHead scope="col" class="min-w-[220px] px-4 py-3">{{ t('staticIps.manual.renewals.columns.instances') }}</TableHead>
            <TableHead scope="col" class="min-w-[140px] px-4 py-3">{{ t('staticIps.manual.renewals.columns.plan') }}</TableHead>
            <TableHead scope="col" class="min-w-[130px] px-4 py-3">{{ t('staticIps.manual.renewals.columns.amount') }}</TableHead>
            <TableHead scope="col" class="px-4 py-3">{{ t('staticIps.manual.renewals.columns.status') }}</TableHead>
            <TableHead scope="col" class="min-w-[170px] px-4 py-3 text-right">{{ t('staticIps.columns.actions') }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody class="divide-y divide-border">
          <TableRow v-if="loading">
            <TableCell :colspan="8" class="p-0">
              <TableSkeleton :columns="8" :rows="4" />
            </TableCell>
          </TableRow>
          <TableRow v-else-if="items.length === 0">
            <TableCell :colspan="8" class="px-6 py-8 text-center text-muted-foreground">
              {{ t('staticIps.manual.renewals.empty') }}
            </TableCell>
          </TableRow>
          <TableRow v-for="row in items" :key="row.operation_id" class="hover:bg-muted/30" data-testid="manual-renewal-row">
            <TableCell class="px-4 py-3">
              <IdCell :value="row.operation_id" />
            </TableCell>
            <TableCell class="px-4 py-3 text-xs">
              <div class="font-mono">
                <RouterLink
                  v-if="row.order_no && canViewOrders"
                  :to="{ path: '/orders', query: { order_no: row.order_no } }"
                  class="text-primary hover:underline"
                  data-testid="manual-renewal-order-link"
                >
                  {{ row.order_no }}
                </RouterLink>
                <span v-else class="text-foreground">{{ row.order_no || '-' }}</span>
              </div>
              <div class="mt-1 flex flex-wrap items-center gap-1.5">
                <Badge
                  v-if="row.out_of_window"
                  variant="destructive"
                  class="px-1.5 py-0 text-[10px]"
                  data-testid="manual-renewal-out-of-window-badge"
                >
                  <AlertTriangle class="mr-1 h-3 w-3" aria-hidden="true" />
                  {{ t('staticIps.manual.renewals.outOfWindowBadge') }}
                </Badge>
                <span v-if="row.paid_at" class="text-[11px] text-muted-foreground">{{ formatDate(row.paid_at) }}</span>
              </div>
            </TableCell>
            <TableCell class="px-4 py-3 text-xs">
              <RouterLink
                v-if="row.user_id && canViewUsers"
                :to="`/users/${row.user_id}`"
                class="block break-all font-medium text-primary hover:underline"
              >
                {{ row.user_email || `#${row.user_id}` }}
              </RouterLink>
              <div v-else class="break-all font-medium text-foreground">{{ row.user_email || `#${row.user_id}` }}</div>
              <div class="font-mono text-[11px] text-muted-foreground">
                #{{ row.user_id }}<span v-if="row.user_display_name"> · {{ row.user_display_name }}</span>
              </div>
            </TableCell>
            <TableCell class="px-4 py-3 text-xs">
              <div v-if="row.instances && row.instances.length > 0" class="space-y-1">
                <div v-for="inst in row.instances" :key="inst.instance_id" class="rounded border border-border/60 bg-muted/20 px-2 py-1">
                  <div class="font-mono text-foreground">#{{ inst.instance_id }} · {{ formatStaticIPEndpoint(inst) }}</div>
                  <div class="text-[11px] text-muted-foreground">
                    {{ t('staticIps.manual.renewals.currentExpire') }}: {{ formatDate(inst.current_expire_at) || '-' }}
                  </div>
                </div>
              </div>
              <span v-else class="text-muted-foreground">-</span>
            </TableCell>
            <TableCell class="px-4 py-3 text-xs">
              <div class="font-medium text-foreground">{{ row.plan_name || '-' }}</div>
              <div class="mt-0.5 text-muted-foreground">
                {{ t('staticIps.durationDays', { days: row.duration_days }) }} × {{ row.quantity }}
              </div>
            </TableCell>
            <TableCell class="px-4 py-3 font-mono text-xs text-foreground">
              {{ formatMoney(row.total_amount, row.currency) }}
            </TableCell>
            <TableCell class="px-4 py-3 text-xs">
              <span class="inline-flex rounded-full border px-2.5 py-0.5 text-xs font-medium" :class="renewalStatusBadgeClass(row.status)">
                {{ renewalStatusLabel(row.status) }}
              </span>
              <div v-if="row.failure_reason" class="mt-1 max-w-[180px] break-words text-[11px] text-rose-600 dark:text-rose-400">
                {{ row.failure_reason }}
              </div>
            </TableCell>
            <TableCell class="px-4 py-3 text-right">
              <div class="flex flex-wrap items-center justify-end gap-1.5">
                <Button
                  v-if="row.status === 'paid' && canConfirm"
                  type="button"
                  size="sm"
                  data-testid="manual-renewal-confirm-btn"
                  @click="openConfirmDialog(row)"
                >
                  <CheckCircle2 class="mr-1 h-3.5 w-3.5" aria-hidden="true" />
                  {{ t('staticIps.manual.renewals.confirmBtn') }}
                </Button>
                <Button
                  v-if="row.status === 'paid' && canFail"
                  type="button"
                  size="sm"
                  variant="destructive"
                  data-testid="manual-renewal-fail-btn"
                  @click="openFailDialog(row)"
                >
                  <XCircle class="mr-1 h-3.5 w-3.5" aria-hidden="true" />
                  {{ t('staticIps.manual.renewals.failBtn') }}
                </Button>
                <RouterLink
                  v-if="row.status === 'failed' && row.order_no && canViewOrders"
                  :to="{ path: '/orders', query: { order_no: row.order_no } }"
                  class="inline-flex h-8 items-center rounded-md border border-border px-2.5 text-xs font-medium text-primary hover:bg-muted/50"
                >
                  {{ t('staticIps.manual.renewals.goToRefund') }}
                </RouterLink>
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

    <Dialog v-model:open="showConfirmDialog">
      <DialogScrollContent class="w-[calc(100vw-1rem)] max-w-3xl p-4 sm:p-6" data-testid="manual-renewal-confirm-dialog">
        <DialogHeader>
          <DialogTitle>{{ t('staticIps.manual.renewals.confirmDialog.title') }}</DialogTitle>
          <DialogDescription v-if="confirmTarget" class="text-xs">
            {{ t('staticIps.manual.renewals.confirmDialog.subtitle', { orderNo: confirmTarget.order_no, days: confirmTarget.duration_days }) }}
          </DialogDescription>
        </DialogHeader>

        <form v-if="confirmTarget" class="space-y-4" novalidate @submit.prevent="handleConfirmSubmit">
          <div
            v-if="confirmTarget.out_of_window"
            role="note"
            class="flex items-start gap-2 rounded-lg border border-amber-300 bg-amber-50 px-3 py-2 text-xs text-amber-900 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200"
          >
            <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true" />
            <span>{{ t('staticIps.manual.renewals.confirmDialog.outOfWindowNotice') }}</span>
          </div>

          <div v-if="confirmError" role="alert" class="rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
            {{ confirmError }}
          </div>

          <div v-if="confirmLoading" class="h-20 animate-pulse rounded-lg border border-border bg-muted/30"></div>

          <div v-else class="space-y-3">
            <div
              v-for="(item, idx) in confirmItems"
              :key="item.instance_id"
              class="space-y-3 rounded-lg border border-border p-3"
            >
              <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
                <span class="font-mono font-medium text-foreground">{{ item.label }}</span>
                <span class="text-muted-foreground">
                  {{ t('staticIps.manual.renewals.currentExpire') }}: {{ formatDate(item.current_expire_at) || '-' }}
                </span>
              </div>

              <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div>
                  <label :for="`confirm-expire-${idx}`" class="mb-1 block text-xs font-medium text-muted-foreground">
                    {{ t('staticIps.manual.renewals.confirmDialog.newExpireAt') }} *
                  </label>
                  <Input
                    :id="`confirm-expire-${idx}`"
                    v-model="item.new_expire_at_local"
                    type="datetime-local"
                    required
                    :data-testid="`renewal-confirm-expire-${idx}`"
                  />
                </div>
                <div class="flex items-end">
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    @click="item.rotate_credentials = !item.rotate_credentials"
                  >
                    {{
                      item.rotate_credentials
                        ? t('staticIps.manual.renewals.confirmDialog.hideCredentialEdit')
                        : t('staticIps.manual.renewals.confirmDialog.showCredentialEdit')
                    }}
                  </Button>
                </div>
              </div>

              <div v-if="item.rotate_credentials" class="grid grid-cols-1 gap-2.5 border-t border-border/60 pt-3 sm:grid-cols-3">
                <div>
                  <label :for="`confirm-host-${idx}`" class="mb-1 block text-[11px] text-muted-foreground">{{ t('staticIps.manual.fields.host') }}</label>
                  <Input :id="`confirm-host-${idx}`" v-model="item.host" class="h-8 text-xs" />
                </div>
                <div>
                  <label :for="`confirm-port-${idx}`" class="mb-1 block text-[11px] text-muted-foreground">{{ t('staticIps.manual.fields.port') }}</label>
                  <Input :id="`confirm-port-${idx}`" v-model="item.port" class="h-8 text-xs" />
                </div>
                <div>
                  <label :for="`confirm-exit-ip-${idx}`" class="mb-1 block text-[11px] text-muted-foreground">{{ t('staticIps.manual.fields.exitIp') }}</label>
                  <Input :id="`confirm-exit-ip-${idx}`" v-model="item.exit_ip" class="h-8 text-xs" />
                </div>
                <div>
                  <label :for="`confirm-username-${idx}`" class="mb-1 block text-[11px] text-muted-foreground">{{ t('staticIps.manual.fields.username') }}</label>
                  <Input :id="`confirm-username-${idx}`" v-model="item.username" class="h-8 text-xs" />
                </div>
                <div>
                  <label :for="`confirm-password-${idx}`" class="mb-1 block text-[11px] text-muted-foreground">{{ t('staticIps.manual.fields.password') }}</label>
                  <Input :id="`confirm-password-${idx}`" v-model="item.password" class="h-8 text-xs" />
                </div>
                <div>
                  <label :for="`confirm-protocol-${idx}`" class="mb-1 block text-[11px] text-muted-foreground">{{ t('staticIps.manual.fields.protocol') }}</label>
                  <Input :id="`confirm-protocol-${idx}`" v-model="item.protocol" class="h-8 text-xs" />
                </div>
              </div>
            </div>
          </div>

          <div>
            <label for="renewal-confirm-note" class="mb-1 block text-xs font-medium text-muted-foreground">
              {{ t('staticIps.manual.renewals.confirmDialog.deliveryNote') }}
            </label>
            <Textarea
              id="renewal-confirm-note"
              v-model="confirmDeliveryNote"
              rows="2"
              maxlength="500"
              :placeholder="t('staticIps.manual.renewals.confirmDialog.deliveryNotePlaceholder')"
            />
          </div>

          <div class="flex flex-col-reverse gap-2 border-t border-border pt-4 sm:flex-row sm:justify-end">
            <Button type="button" variant="outline" :disabled="confirmSubmitting" @click="showConfirmDialog = false">
              {{ t('admin.common.cancel') }}
            </Button>
            <Button type="submit" :disabled="confirmSubmitting || confirmLoading" data-testid="renewal-confirm-submit-btn">
              {{ confirmSubmitting ? t('staticIps.manual.renewals.confirmDialog.submitting') : t('staticIps.manual.renewals.confirmDialog.submit') }}
            </Button>
          </div>
        </form>
      </DialogScrollContent>
    </Dialog>

    <Dialog v-model:open="showFailDialog">
      <DialogScrollContent class="w-[calc(100vw-1rem)] max-w-md p-4 sm:p-6" data-testid="manual-renewal-fail-dialog">
        <DialogHeader>
          <DialogTitle>{{ t('staticIps.manual.renewals.failDialog.title') }}</DialogTitle>
          <DialogDescription v-if="failTarget" class="text-xs leading-relaxed">
            {{ t('staticIps.manual.renewals.failDialog.subtitle', { orderNo: failTarget.order_no }) }}
          </DialogDescription>
        </DialogHeader>

        <form v-if="failTarget" class="space-y-4" novalidate @submit.prevent="handleFailSubmit">
          <div v-if="failError" role="alert" class="rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
            {{ failError }}
          </div>

          <div class="rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-900 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200">
            {{ t('staticIps.manual.renewals.failDialog.refundGuide') }}
            <RouterLink
              v-if="canViewOrders && failTarget.order_no"
              :to="{ path: '/orders', query: { order_no: failTarget.order_no } }"
              class="ml-1 font-medium text-primary underline underline-offset-2"
            >
              {{ t('staticIps.manual.renewals.goToRefund') }}
            </RouterLink>
          </div>

          <div>
            <label for="renewal-fail-reason" class="mb-1 block text-xs font-medium text-muted-foreground">
              {{ t('staticIps.manual.renewals.failDialog.reasonLabel') }} *
            </label>
            <Textarea
              id="renewal-fail-reason"
              v-model="failReason"
              rows="3"
              maxlength="255"
              required
              :placeholder="t('staticIps.manual.renewals.failDialog.reasonPlaceholder')"
              data-testid="renewal-fail-reason-input"
            />
          </div>

          <div class="flex flex-col-reverse gap-2 border-t border-border pt-4 sm:flex-row sm:justify-end">
            <Button type="button" variant="outline" :disabled="failSubmitting" @click="showFailDialog = false">
              {{ t('admin.common.cancel') }}
            </Button>
            <Button type="submit" variant="destructive" :disabled="failSubmitting" data-testid="renewal-fail-submit-btn">
              {{ failSubmitting ? t('staticIps.manual.renewals.failDialog.submitting') : t('staticIps.manual.renewals.failDialog.submit') }}
            </Button>
          </div>
        </form>
      </DialogScrollContent>
    </Dialog>
  </div>
</template>
