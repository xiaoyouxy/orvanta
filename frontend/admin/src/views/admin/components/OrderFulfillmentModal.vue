<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, RefreshCw, Search } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import type { AdminOrder, AdminStaticIPInstance, AdminStaticIPListParams } from '@/api/types'
import IdCell from '@/components/IdCell.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { useAdminAuthStore } from '@/stores/auth'
import { formatDate } from '@/utils/format'
import { createLatestRequestGuard } from '@/utils/latestRequest'
import {
  evaluateOrderManualStaticIPPoolEligibility,
  procurementStatusLabel,
} from '@/utils/orderFulfillment'
import {
  STATIC_IP_PERMISSIONS,
  formatStaticIPEndpoint,
  formatStaticIPRegion,
} from '@/utils/staticIp'

const ALL_VALUE = '__all__'

const props = defineProps<{
  modelValue: boolean
  order: AdminOrder | null
  siteCurrency: string
  parentId?: number | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void
  (e: 'success', parentId?: number | null): void
}>()

const { t, locale } = useI18n()
const authStore = useAdminAuthStore()

const canUseManualPool = computed(
  () =>
    authStore.hasPermission(STATIC_IP_PERMISSIONS.fulfillOrderFromManualPool) &&
    authStore.hasPermission(STATIC_IP_PERMISSIONS.viewManualInstances),
)

const procurementFallbackHeading = (status?: string) =>
  t('admin.orders.procurementFallbackTitle', { status: procurementStatusLabel(t, status) })

const detailLoading = ref(false)
const detailError = ref('')
const selectedOrder = ref<AdminOrder | null>(null)
const fulfillmentSubmitting = ref(false)
const fulfillmentError = ref('')
const fulfillmentSuccess = ref('')
const deliveryMode = ref<'standard' | 'manual_pool'>('standard')

const fulfillmentForm = reactive({
  note: '',
  entries: [] as Array<{ key: string; value: string }>,
})

const poolLoading = ref(false)
const poolError = ref('')
const poolInstances = ref<AdminStaticIPInstance[]>([])
const selectedPoolIds = ref<number[]>([])
const poolFilters = reactive({
  keyword: '',
  country_code: '',
  protocol: ALL_VALUE,
})
const poolGuard = createLatestRequestGuard()

const poolEligibility = computed(() => evaluateOrderManualStaticIPPoolEligibility(selectedOrder.value))

const showPoolModeSwitcher = computed(
  () =>
    canUseManualPool.value &&
    Boolean(selectedOrder.value) &&
    (poolEligibility.value.eligible || poolEligibility.value.reason === 'guest'),
)

const isPoolSubmitReady = computed(
  () =>
    poolEligibility.value.eligible &&
    selectedPoolIds.value.length === poolEligibility.value.requiredQty,
)

const createEmptyDeliveryEntry = () => ({ key: '', value: '' })

const addDeliveryEntry = () => {
  fulfillmentForm.entries.push(createEmptyDeliveryEntry())
}

const removeDeliveryEntry = (index: number) => {
  fulfillmentForm.entries.splice(index, 1)
}

const buildDeliveryDataPayload = () => {
  const note = String(fulfillmentForm.note || '').trim()
  const entries = fulfillmentForm.entries
    .map((item) => ({
      key: String(item.key || '').trim(),
      value: String(item.value || '').trim(),
    }))
    .filter((item) => item.key || item.value)

  const payload: Record<string, unknown> = {}
  if (note) {
    payload.note = note
  }
  if (entries.length) {
    payload.entries = entries
  }
  return payload
}

const hasFulfillmentSubmitData = () => {
  const data = buildDeliveryDataPayload()
  return Object.keys(data).length > 0
}

const resetFulfillmentForm = () => {
  deliveryMode.value = 'standard'
  fulfillmentForm.note = ''
  fulfillmentForm.entries = [createEmptyDeliveryEntry()]
  fulfillmentError.value = ''
  fulfillmentSuccess.value = ''
  poolError.value = ''
  poolInstances.value = []
  selectedPoolIds.value = []
  poolFilters.keyword = ''
  poolFilters.country_code = ''
  poolFilters.protocol = ALL_VALUE
  poolGuard.invalidate()
}

const fetchManualPool = async () => {
  if (!canUseManualPool.value || !poolEligibility.value.eligible) return
  const token = poolGuard.next()
  poolLoading.value = true
  poolError.value = ''
  try {
    const params: AdminStaticIPListParams = {
      status: 'in_stock',
      exclude_expired: true,
      page: 1,
      page_size: 50,
    }
    if (poolFilters.keyword.trim()) params.keyword = poolFilters.keyword.trim()
    if (poolFilters.country_code.trim()) params.country_code = poolFilters.country_code.trim().toUpperCase()
    if (poolFilters.protocol !== ALL_VALUE) params.protocol = poolFilters.protocol

    const res = await adminAPI.getManualStaticIPInstances(params)
    if (!poolGuard.isLatest(token)) return
    const list = (res.data?.data || []) as AdminStaticIPInstance[]
    poolInstances.value = list
    const isUnfiltered = !params.keyword && !params.country_code && !params.protocol
    if (isUnfiltered && selectedPoolIds.value.length > 0) {
      const availableIds = new Set(list.map((item) => item.id))
      selectedPoolIds.value = selectedPoolIds.value.filter((id) => availableIds.has(id))
    }
  } catch (err: any) {
    if (!poolGuard.isLatest(token)) return
    poolInstances.value = []
    poolError.value = err?.message || t('admin.orders.manualPoolLoadFailed')
  } finally {
    if (poolGuard.isLatest(token)) {
      poolLoading.value = false
    }
  }
}

const switchDeliveryMode = (mode: 'standard' | 'manual_pool') => {
  if (mode === 'manual_pool' && !poolEligibility.value.eligible) return
  deliveryMode.value = mode
  fulfillmentError.value = ''
  fulfillmentSuccess.value = ''
  if (mode === 'manual_pool' && poolInstances.value.length === 0 && !poolLoading.value) {
    fetchManualPool()
  }
}

const togglePoolInstance = (id: number, checked: boolean | 'indeterminate') => {
  if (checked === true) {
    if (selectedPoolIds.value.includes(id)) return
    if (selectedPoolIds.value.length >= poolEligibility.value.requiredQty) return
    selectedPoolIds.value = [...selectedPoolIds.value, id]
  } else {
    selectedPoolIds.value = selectedPoolIds.value.filter((item) => item !== id)
  }
}

const fetchOrderDetail = async (orderId: number) => {
  detailLoading.value = true
  detailError.value = ''
  selectedOrder.value = null
  try {
    const response = await adminAPI.getOrder(orderId)
    selectedOrder.value = response.data.data
  } catch (err: any) {
    detailError.value = err?.message || t('admin.orders.detailFetchFailed')
  } finally {
    detailLoading.value = false
  }
}

const submitFulfillment = async () => {
  if (!selectedOrder.value) return
  fulfillmentError.value = ''
  fulfillmentSuccess.value = ''

  if (deliveryMode.value === 'manual_pool') {
    if (!poolEligibility.value.eligible) {
      fulfillmentError.value = t('admin.orders.manualPoolMemberOnly')
      return
    }
    if (selectedPoolIds.value.length !== poolEligibility.value.requiredQty) {
      fulfillmentError.value = t('admin.orders.manualPoolCountMismatch', {
        required: poolEligibility.value.requiredQty,
        selected: selectedPoolIds.value.length,
      })
      return
    }
    fulfillmentSubmitting.value = true
    try {
      await adminAPI.fulfillOrderFromManualStaticIPPool({
        order_id: Number(selectedOrder.value.id),
        instance_ids: selectedPoolIds.value,
        note: String(fulfillmentForm.note || '').trim() || undefined,
      })
      fulfillmentSuccess.value = t('admin.orders.fulfillmentSuccess')
      emit('success', props.parentId)
    } catch (err: any) {
      fulfillmentError.value = err?.message || t('admin.orders.fulfillmentFailed')
    } finally {
      fulfillmentSubmitting.value = false
    }
    return
  }

  if (!hasFulfillmentSubmitData()) {
    fulfillmentError.value = t('admin.orders.fulfillmentSubmitRequired')
    return
  }
  fulfillmentSubmitting.value = true
  try {
    await adminAPI.createFulfillment({
      order_id: Number(selectedOrder.value.id),
      delivery_data: buildDeliveryDataPayload(),
    })
    fulfillmentSuccess.value = t('admin.orders.fulfillmentSuccess')
    emit('success', props.parentId)
  } catch (err: any) {
    fulfillmentError.value = err?.message || t('admin.orders.fulfillmentFailed')
  } finally {
    fulfillmentSubmitting.value = false
  }
}

const handleClose = () => {
  emit('update:modelValue', false)
  selectedOrder.value = null
  detailError.value = ''
  resetFulfillmentForm()
}

watch(
  () => props.order,
  (newOrder) => {
    if (newOrder && props.modelValue) {
      resetFulfillmentForm()
      fetchOrderDetail(newOrder.id)
    }
  },
)

watch(
  () => props.modelValue,
  (open) => {
    if (open && props.order) {
      resetFulfillmentForm()
      fetchOrderDetail(props.order.id)
    }
    if (!open) {
      handleClose()
    }
  },
)
</script>

<template>
  <Dialog :open="modelValue" @update:open="(value) => { if (!value) handleClose() }">
    <DialogScrollContent class="w-[calc(100vw-1rem)] max-w-3xl p-4 sm:p-6">
      <DialogHeader>
        <DialogTitle>
          {{ selectedOrder?.procurement?.can_manual_fulfill ? t('admin.orders.manualFulfillAction') : t('admin.orders.fulfillmentModalTitle') }}
        </DialogTitle>
      </DialogHeader>
      <div class="space-y-4">
        <div v-if="detailLoading" class="h-24 rounded-lg border border-border bg-muted/40 animate-pulse"></div>
        <div v-else-if="detailError" role="alert" class="rounded-lg border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive">
          {{ detailError }}
        </div>
        <div v-else-if="selectedOrder" class="space-y-4">
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <Card class="rounded-lg border-border bg-background shadow-none">
              <CardContent class="p-3">
                <div class="text-xs text-muted-foreground">{{ t('admin.orders.table.id') }}</div>
                <div class="mt-1 font-mono text-foreground">
                  <IdCell :value="selectedOrder.id" />
                </div>
              </CardContent>
            </Card>
            <Card class="rounded-lg border-border bg-background shadow-none">
              <CardContent class="p-3">
                <div class="text-xs text-muted-foreground">{{ t('admin.orders.detailOrderNo') }}</div>
                <div class="mt-1 font-mono text-foreground">{{ selectedOrder.order_no }}</div>
              </CardContent>
            </Card>
          </div>

          <div
            v-if="selectedOrder.procurement?.can_manual_fulfill"
            class="flex items-start gap-2.5 rounded-lg border border-amber-200 bg-amber-50 p-3 text-xs text-amber-900 dark:border-amber-800 dark:bg-amber-950/30 dark:text-amber-200"
          >
            <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" aria-hidden="true" />
            <div class="min-w-0 space-y-1">
              <div class="font-semibold">
                {{ procurementFallbackHeading(selectedOrder.procurement.status) }}
              </div>
              <div v-if="selectedOrder.procurement.error_message" class="break-words text-amber-800 dark:text-amber-300">
                {{ t('procurement.columns.errorMessage') }}：{{ selectedOrder.procurement.error_message }}
              </div>
              <p class="text-amber-800/90 dark:text-amber-300/90">
                {{ t('admin.orders.procurementFallbackModalHint') }}
              </p>
            </div>
          </div>

          <div v-if="showPoolModeSwitcher" class="space-y-2 rounded-lg border border-border bg-muted/20 p-3" data-testid="fulfillment-mode-switcher">
            <div class="text-xs font-medium text-muted-foreground">{{ t('admin.orders.fulfillmentModeLabel') }}</div>
            <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
              <Button
                type="button"
                size="sm"
                :variant="deliveryMode === 'standard' ? 'default' : 'outline'"
                data-testid="fulfillment-mode-standard-btn"
                @click="switchDeliveryMode('standard')"
              >
                {{ t('admin.orders.fulfillmentModeStandard') }}
              </Button>
              <Button
                type="button"
                size="sm"
                :variant="deliveryMode === 'manual_pool' ? 'default' : 'outline'"
                :disabled="!poolEligibility.eligible"
                data-testid="fulfillment-mode-pool-btn"
                @click="switchDeliveryMode('manual_pool')"
              >
                {{ t('admin.orders.fulfillmentModeManualPool') }}
              </Button>
            </div>
            <p v-if="poolEligibility.reason === 'guest'" class="text-xs text-amber-700 dark:text-amber-300" data-testid="fulfillment-pool-guest-notice">
              {{ t('admin.orders.manualPoolMemberOnly') }}
            </p>
          </div>

          <form class="space-y-4" @submit.prevent="submitFulfillment">
            <template v-if="deliveryMode === 'manual_pool'">
              <div class="space-y-3 rounded-lg border border-border bg-muted/10 p-3" data-testid="fulfillment-manual-pool-panel">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div class="text-xs font-medium text-foreground">
                    {{
                      t('admin.orders.manualPoolSelectionStatus', {
                        selected: selectedPoolIds.length,
                        required: poolEligibility.requiredQty,
                      })
                    }}
                  </div>
                  <div class="flex items-center gap-2">
                    <Button
                      v-if="selectedPoolIds.length > 0"
                      type="button"
                      size="sm"
                      variant="ghost"
                      class="h-6 px-2 text-xs text-muted-foreground hover:text-foreground"
                      data-testid="fulfillment-pool-clear-btn"
                      @click="selectedPoolIds = []"
                    >
                      {{ t('admin.common.reset') }}
                    </Button>
                    <Badge :variant="isPoolSubmitReady ? 'default' : 'secondary'">
                      {{ selectedPoolIds.length }} / {{ poolEligibility.requiredQty }}
                    </Badge>
                  </div>
                </div>

                <div class="grid grid-cols-1 gap-2 sm:grid-cols-4">
                  <Input
                    v-model="poolFilters.keyword"
                    type="search"
                    class="h-8 text-xs sm:col-span-2"
                    :aria-label="t('staticIps.filters.keyword')"
                    :placeholder="t('staticIps.filters.keyword')"
                    @keydown.enter.prevent="fetchManualPool"
                  />
                  <Input
                    v-model="poolFilters.country_code"
                    class="h-8 text-xs uppercase"
                    :aria-label="t('staticIps.manual.fields.countryCode')"
                    :placeholder="t('staticIps.manual.fields.countryCode')"
                    @keydown.enter.prevent="fetchManualPool"
                  />
                  <div class="flex gap-1.5">
                    <Select v-model="poolFilters.protocol">
                      <SelectTrigger class="h-8 flex-1 text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem :value="ALL_VALUE">{{ t('admin.orders.manualPoolAllProtocols') }}</SelectItem>
                        <SelectItem value="socks5">SOCKS5</SelectItem>
                        <SelectItem value="http">HTTP</SelectItem>
                        <SelectItem value="https">HTTPS</SelectItem>
                      </SelectContent>
                    </Select>
                    <Button type="button" size="sm" variant="outline" class="h-8 px-2.5" :disabled="poolLoading" @click="fetchManualPool">
                      <Search v-if="!poolLoading" class="h-3.5 w-3.5" aria-hidden="true" />
                      <RefreshCw v-else class="h-3.5 w-3.5 animate-spin" aria-hidden="true" />
                      <span class="sr-only">{{ t('staticIps.filters.search') }}</span>
                    </Button>
                  </div>
                </div>

                <div v-if="poolError" role="alert" class="rounded-md border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                  {{ poolError }}
                </div>

                <div v-if="poolLoading" class="h-24 animate-pulse rounded-md border border-border bg-muted/30"></div>

                <div
                  v-else-if="poolInstances.length === 0"
                  class="rounded-md border border-dashed border-border p-4 text-center text-xs text-muted-foreground"
                >
                  {{ t('admin.orders.manualPoolEmpty') }}
                </div>

                <div v-else class="max-h-60 overflow-auto rounded-md border border-border bg-background">
                  <Table>
                    <TableHeader class="bg-muted/40 text-xs">
                      <TableRow>
                        <TableHead scope="col" class="w-10 px-3 py-2"></TableHead>
                        <TableHead scope="col" class="px-3 py-2">{{ t('staticIps.columns.endpoint') }}</TableHead>
                        <TableHead scope="col" class="px-3 py-2">{{ t('staticIps.columns.region') }}</TableHead>
                        <TableHead scope="col" class="px-3 py-2">{{ t('staticIps.columns.expiry') }}</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody class="divide-y divide-border text-xs">
                      <TableRow v-for="inst in poolInstances" :key="inst.id" class="hover:bg-muted/30" data-testid="fulfillment-pool-row">
                        <TableCell class="px-3 py-2">
                          <Checkbox
                            :model-value="selectedPoolIds.includes(inst.id)"
                            :disabled="!selectedPoolIds.includes(inst.id) && selectedPoolIds.length >= poolEligibility.requiredQty"
                            :aria-label="t('staticIps.manual.actions.selectInstance', { id: inst.id })"
                            @update:model-value="(val) => togglePoolInstance(inst.id, val)"
                          />
                        </TableCell>
                        <TableCell class="px-3 py-2 font-mono">
                          <div>#{{ inst.id }} · {{ formatStaticIPEndpoint(inst) }}</div>
                          <div class="mt-0.5 flex items-center gap-1 text-[11px] text-muted-foreground">
                            <Badge v-if="inst.protocol" variant="secondary" class="px-1 py-0 text-[10px] uppercase">{{ inst.protocol }}</Badge>
                            <span v-if="inst.admin_note">{{ inst.admin_note }}</span>
                          </div>
                        </TableCell>
                        <TableCell class="px-3 py-2">{{ formatStaticIPRegion(inst, { locale, randomCityLabel: t('staticIpSupply.common.randomCity') }) }}</TableCell>
                        <TableCell class="px-3 py-2 font-mono text-muted-foreground">{{ formatDate(inst.expire_at) || '-' }}</TableCell>
                      </TableRow>
                    </TableBody>
                  </Table>
                </div>
              </div>

              <div>
                <label for="fulfillment-note" class="mb-1.5 block text-xs font-medium text-muted-foreground">
                  {{ t('admin.orders.fulfillmentNote') }}
                </label>
                <Textarea
                  id="fulfillment-note"
                  v-model="fulfillmentForm.note"
                  name="note"
                  rows="2"
                  :placeholder="t('admin.orders.fulfillmentNotePlaceholder')"
                />
              </div>
            </template>

            <template v-else>
              <div>
                <label for="fulfillment-note" class="mb-1.5 block text-xs font-medium text-muted-foreground">
                  {{ t('admin.orders.fulfillmentNote') }}
                </label>
                <Textarea
                  id="fulfillment-note"
                  v-model="fulfillmentForm.note"
                  name="note"
                  rows="3"
                  :placeholder="t('admin.orders.fulfillmentNotePlaceholder')"
                />
              </div>

              <div class="space-y-3 rounded-lg border border-border bg-muted/20 p-3">
                <div class="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
                  <div class="text-xs font-medium text-muted-foreground">{{ t('admin.orders.fulfillmentDeliveryData') }}</div>
                  <Button class="w-full sm:w-auto" type="button" size="sm" variant="outline" @click="addDeliveryEntry">
                    {{ t('admin.orders.fulfillmentAddDeliveryField') }}
                  </Button>
                </div>
                <div class="space-y-2">
                  <div v-for="(entry, entryIndex) in fulfillmentForm.entries" :key="entryIndex" class="grid grid-cols-1 gap-2 md:grid-cols-[1fr_1fr_auto]">
                    <Input
                      v-model="entry.key"
                      :name="`delivery-key-${entryIndex}`"
                      :aria-label="t('admin.orders.fulfillmentDeliveryKeyPlaceholder')"
                      :placeholder="t('admin.orders.fulfillmentDeliveryKeyPlaceholder')"
                    />
                    <Input
                      v-model="entry.value"
                      :name="`delivery-value-${entryIndex}`"
                      :aria-label="t('admin.orders.fulfillmentDeliveryValuePlaceholder')"
                      :placeholder="t('admin.orders.fulfillmentDeliveryValuePlaceholder')"
                    />
                    <Button class="w-full md:w-auto" type="button" size="sm" variant="destructive" @click="removeDeliveryEntry(entryIndex)">
                      {{ t('admin.common.delete') }}
                    </Button>
                  </div>
                </div>
              </div>
            </template>

            <div v-if="fulfillmentError" role="alert" class="rounded-lg border border-destructive/30 bg-destructive/10 p-3 text-sm text-destructive">
              {{ fulfillmentError }}
            </div>
            <div v-if="fulfillmentSuccess" role="status" class="rounded-lg border border-emerald-200 bg-emerald-50 p-3 text-sm text-emerald-700">
              {{ fulfillmentSuccess }}
            </div>

            <div class="flex flex-col-reverse gap-3 sm:flex-row sm:justify-end">
              <Button class="w-full sm:w-auto" type="button" variant="outline" size="sm" @click="resetFulfillmentForm">
                {{ t('admin.common.reset') }}
              </Button>
              <Button
                class="w-full sm:w-auto"
                type="submit"
                size="sm"
                :disabled="fulfillmentSubmitting || (deliveryMode === 'manual_pool' && !isPoolSubmitReady)"
                data-testid="fulfillment-submit-btn"
              >
                {{
                  fulfillmentSubmitting
                    ? t('admin.orders.fulfillmentSubmitting')
                    : (deliveryMode === 'manual_pool' ? t('admin.orders.manualPoolSubmit') : t('admin.orders.fulfillmentSubmit'))
                }}
              </Button>
            </div>
          </form>
        </div>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>
