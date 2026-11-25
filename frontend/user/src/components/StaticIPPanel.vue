<template>
  <div class="space-y-4">
    <PanelHeading
      :title="t('staticIp.title')"
      :description="t('staticIp.subtitle')"
      :icon="Globe"
    >
      <template #actions>
        <Badge variant="neutral" size="sm" class="rounded-full">
          {{ t('staticIp.pageInfo', { page: pagination.page, total: pagination.total_page }) }}
        </Badge>
      </template>
    </PanelHeading>

    <Alert
      v-if="panelAlert"
      :variant="pageAlertVariant(panelAlert.level)"
      :class="pageAlertToneClass(panelAlert.level)"
    >
      <AlertDescription>{{ panelAlert.message }}</AlertDescription>
    </Alert>

    <div class="grid grid-cols-2 gap-3 lg:grid-cols-4">
      <StatCard
        :label="t('staticIp.stats.total')"
        :value="pagination.total"
        :icon="Globe"
        tone="info"
        mono
      />
      <StatCard
        :label="t('staticIp.stats.active')"
        :value="activeCount"
        :icon="CheckCircle2"
        tone="success"
        mono
      />
      <StatCard
        :label="t('staticIp.stats.expiringSoon')"
        :value="expiringSoonCount"
        :icon="Clock"
        tone="warning"
        mono
      />
      <StatCard
        :label="t('staticIp.stats.expired')"
        :value="expiredCount"
        :icon="AlertTriangle"
        tone="neutral"
        mono
      />
    </div>

    <div class="rounded-2xl border bg-card p-4 shadow-sm">
      <div class="flex flex-col gap-3 lg:flex-row lg:items-end">
        <div class="w-full lg:max-w-sm">
          <Label class="mb-1 block text-xs font-semibold text-muted-foreground">
            {{ t('staticIp.filters.keyword') }}
          </Label>
          <Input
            v-model="filters.keyword"
            type="text"
            :placeholder="t('staticIp.filters.keywordPlaceholder')"
            class="h-11"
            @input="handleKeywordInput"
            @keyup.enter="applyFilters"
          />
        </div>

        <div class="w-full lg:w-52">
          <Label class="mb-1 block text-xs font-semibold text-muted-foreground">
            {{ t('staticIp.filters.status') }}
          </Label>
          <Select v-model="statusProxy">
            <SelectTrigger class="h-11 w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem
                v-for="item in statusOptions"
                :key="item.value || 'all'"
                :value="item.value || 'all'"
              >
                {{ item.label }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>

        <div class="flex w-full flex-wrap items-center gap-2 lg:w-auto">
          <Button type="button" class="h-11 font-bold" @click="applyFilters">
            {{ t('staticIp.filters.search') }}
          </Button>
          <Button type="button" variant="outline" class="h-11 font-semibold" @click="resetFilters">
            {{ t('staticIp.filters.reset') }}
          </Button>
          <Button type="button" variant="outline" class="h-11 font-semibold" :disabled="loading" @click="refreshCurrentPage">
            <RefreshCw class="h-4 w-4" :class="loading ? 'animate-spin' : ''" />
            {{ t('staticIp.filters.refresh') }}
          </Button>
        </div>
      </div>
    </div>

    <div class="rounded-2xl border bg-card p-4 shadow-sm space-y-3">
      <div class="flex flex-col gap-3 xl:flex-row xl:items-center xl:justify-between">
        <div class="flex flex-wrap items-center gap-2">
          <span class="text-xs font-semibold text-muted-foreground">{{ t('staticIp.formats.label') }}:</span>
          <div class="inline-flex rounded-lg border bg-secondary/50 p-0.5">
            <button
              v-for="fmt in formatOptions"
              :key="fmt.value"
              type="button"
              class="rounded-md px-2.5 py-1 font-mono text-xs font-medium transition-colors"
              :class="selectedFormat === fmt.value
                ? 'bg-primary text-primary-foreground'
                : 'text-muted-foreground hover:text-foreground'"
              @click="selectedFormat = fmt.value"
            >
              {{ fmt.label }}
            </button>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <Button
            type="button"
            variant="outline"
            size="sm"
            :disabled="renewablePageInstances.length === 0"
            @click="selectAllSameConnectionRenewable"
          >
            {{ t('staticIp.actions.selectAllRenewable') }}
          </Button>
          <Button
            v-if="selectedIds.length > 0"
            type="button"
            variant="ghost"
            size="sm"
            @click="clearSelection"
          >
            {{ t('staticIp.actions.clearSelection') }}
          </Button>
          <Badge v-if="selectedIds.length > 0" variant="info" size="sm">
            {{ t('staticIp.batch.selectedCount', { count: selectedIds.length }) }}
          </Badge>
          <Button
            type="button"
            size="sm"
            class="font-semibold"
            :disabled="!batchEligibility.eligible"
            @click="openBatchRenewModal"
          >
            <RotateCw class="h-3.5 w-3.5" />
            {{ t('staticIp.actions.batchRenew') }}
          </Button>
        </div>
      </div>

      <div
        v-if="selectedInstances.length > 0 && !batchEligibility.eligible && batchEligibility.reason"
        class="rounded-xl border border-warning/30 bg-warning/10 px-3.5 py-2.5 text-xs font-medium text-warning"
      >
        {{ t(`staticIp.batch.reasons.${batchEligibility.reason}`) }}
      </div>
    </div>

    <div v-if="loading" class="space-y-4">
      <div v-for="i in 3" :key="i" class="h-36 animate-pulse rounded-2xl border bg-muted"></div>
    </div>

    <EmptyState
      v-else-if="instances.length === 0"
      icon="inbox"
      :title="hasActiveFilters ? t('staticIp.messages.emptyFiltered') : t('staticIp.messages.empty')"
      :description="hasActiveFilters ? t('staticIp.messages.emptyFilteredDesc') : t('staticIp.messages.emptyDesc')"
      :action-label="hasActiveFilters ? t('staticIp.filters.reset') : t('staticIp.actions.browseProducts')"
      :action-to="hasActiveFilters ? undefined : '/products'"
      @action="resetFilters"
    />

    <div v-else class="space-y-4">
      <div
        v-for="inst in instances"
        :key="inst.id"
        class="rounded-2xl border bg-card p-5 shadow-sm transition-colors"
        :class="isSelected(inst.id) ? 'border-primary/50 ring-1 ring-primary/20' : ''"
      >
        <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
          <div class="flex items-start gap-3 min-w-0">
            <div class="pt-0.5">
              <Checkbox
                :model-value="isSelected(inst.id)"
                :disabled="!isInstanceRenewable(inst)"
                :aria-label="inst.exit_ip || inst.host || String(inst.id)"
                @update:model-value="toggleSelection(inst.id, $event === true)"
              />
            </div>
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-2">
                <span class="font-mono text-base font-bold text-foreground break-all">
                  {{ inst.exit_ip || inst.host || inst.external_instance_id }}
                </span>
                <Badge :variant="getStaticIPStatusVariant(inst.status)" size="sm">
                  {{ statusLabel(inst.status) }}
                </Badge>
                <Badge v-if="inst.protocol" variant="neutral" size="xs" class="font-mono uppercase">
                  {{ inst.protocol }}
                </Badge>
                <Badge v-if="inst.mbps > 0" variant="info" size="xs">
                  {{ t('staticIp.fields.bandwidthValue', { mbps: inst.mbps }) }}
                </Badge>
              </div>

              <div class="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
                <span class="inline-flex items-center gap-1">
                  <MapPin class="h-3.5 w-3.5 shrink-0" />
                  {{ formatStaticIPRegion(inst) }}
                </span>
                <span v-if="inst.host || inst.port" class="font-mono">
                  {{ t('staticIp.fields.hostPort') }}: {{ hostPortText(inst) }}
                </span>
                <span v-if="inst.order_no">
                  {{ t('staticIp.fields.orderNo') }}:
                  <RouterLink
                    :to="`/orders/${inst.order_no}`"
                    class="font-mono font-medium text-primary hover:underline"
                  >
                    {{ inst.order_no }}
                  </RouterLink>
                </span>
              </div>
            </div>
          </div>

          <div class="flex flex-col items-start gap-1 sm:items-end shrink-0">
            <Badge
              v-if="inst.expire_at"
              :variant="countdownVariant(inst.expire_at)"
              size="sm"
            >
              <Clock class="h-3 w-3" />
              {{ countdownLabel(inst.expire_at) }}
            </Badge>
            <div v-if="inst.expire_at" class="text-xs text-muted-foreground">
              {{ t('staticIp.fields.expireAt') }}:
              <span class="font-mono text-foreground">{{ formatDate(inst.expire_at) }}</span>
            </div>
            <div v-if="inst.last_synced_at" class="text-[11px] text-muted-foreground">
              {{ t('staticIp.fields.lastSyncedAt') }}:
              <span class="font-mono">{{ formatDate(inst.last_synced_at) }}</span>
            </div>
          </div>
        </div>

        <div
          v-if="formatProxyString(inst, selectedFormat)"
          class="mt-3.5 flex flex-wrap items-center gap-1.5 rounded-xl border bg-secondary/40 p-2.5"
        >
          <code class="min-w-0 flex-1 break-all px-1 font-mono text-xs text-foreground select-all">
            {{ displayProxyString(inst) }}
          </code>
          <Button
            v-if="inst.password"
            type="button"
            variant="ghost"
            size="sm"
            class="h-8 px-2 text-muted-foreground hover:text-foreground"
            :title="revealedPasswords[inst.id] ? t('staticIp.actions.hidePassword') : t('staticIp.actions.showPassword')"
            :aria-label="revealedPasswords[inst.id] ? t('staticIp.actions.hidePassword') : t('staticIp.actions.showPassword')"
            @click="togglePassword(inst.id)"
          >
            <EyeOff v-if="revealedPasswords[inst.id]" class="h-3.5 w-3.5" />
            <Eye v-else class="h-3.5 w-3.5" />
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            class="h-8 px-2.5 text-xs"
            @click="handleCopyProxy(inst)"
          >
            <Check v-if="copiedId === inst.id" class="h-3.5 w-3.5 text-success" />
            <Copy v-else class="h-3.5 w-3.5" />
            {{ copiedId === inst.id ? t('staticIp.actions.copied') : t('staticIp.actions.copy') }}
          </Button>
        </div>

        <div class="mt-3.5 flex flex-col gap-3 border-t pt-3 sm:flex-row sm:items-center sm:justify-between">
          <div class="flex flex-wrap items-center gap-1.5">
            <Badge
              v-for="cap in visibleCapabilities(inst)"
              :key="cap"
              variant="neutral"
              size="xs"
            >
              {{ t(`staticIp.capabilities.${cap}`) }}
            </Badge>
            <Badge
              v-if="!isInstanceRenewable(inst)"
              variant="neutral"
              size="xs"
              class="opacity-75"
            >
              {{ t('staticIp.batch.nonRenewable') }}
            </Badge>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              :disabled="Boolean(syncingIds[inst.id])"
              @click="handleSyncInstance(inst)"
            >
              <RefreshCw class="h-3.5 w-3.5" :class="syncingIds[inst.id] ? 'animate-spin' : ''" />
              {{ syncingIds[inst.id] ? t('staticIp.actions.syncing') : t('staticIp.actions.sync') }}
            </Button>

            <Button
              v-if="isInstanceRenewable(inst)"
              type="button"
              size="sm"
              class="font-semibold"
              @click="openSingleRenewModal(inst)"
            >
              <RotateCw class="h-3.5 w-3.5" />
              {{ t('staticIp.actions.renew') }}
            </Button>
          </div>
        </div>
      </div>
    </div>

    <PaginationNav
      :current-page="pagination.page"
      :total-pages="pagination.total_page"
      :loading="loading"
      :scroll-top="false"
      @change-page="changePage"
    />

    <Teleport to="body">
      <Transition name="fade">
        <div
          v-if="showRenewModal"
          class="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4 backdrop-blur-sm"
          @click.self="closeRenewModal"
        >
          <div
            role="dialog"
            aria-modal="true"
            class="w-full max-w-lg rounded-2xl border bg-card p-6 shadow-2xl max-h-[90vh] overflow-y-auto"
          >
            <div class="flex items-start justify-between gap-3">
              <div>
                <h3 class="text-lg font-bold text-foreground">{{ t('staticIp.renewModal.title') }}</h3>
                <p class="mt-1 text-xs text-muted-foreground">{{ t('staticIp.renewModal.subtitle') }}</p>
              </div>
              <Button
                type="button"
                variant="ghost"
                size="icon"
                class="h-8 w-8 shrink-0"
                :aria-label="t('staticIp.renewModal.cancel')"
                @click="closeRenewModal"
              >
                <X class="h-4 w-4" />
              </Button>
            </div>

            <Alert
              v-if="renewModalError"
              class="mt-4"
              variant="destructive"
            >
              <AlertDescription>{{ renewModalError }}</AlertDescription>
            </Alert>

            <div class="mt-4">
              <div class="mb-2 text-xs font-semibold text-muted-foreground">
                {{ t('staticIp.renewModal.selectedInstances', { count: renewModalInstances.length }) }}
              </div>
              <div class="max-h-40 space-y-1.5 overflow-y-auto rounded-xl border bg-secondary/40 p-2.5">
                <div
                  v-for="inst in renewModalInstances"
                  :key="inst.id"
                  class="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-card px-3 py-2 text-xs"
                >
                  <div class="min-w-0">
                    <div class="font-mono font-semibold text-foreground truncate">
                      {{ inst.exit_ip || inst.host || inst.external_instance_id }}
                    </div>
                    <div class="text-muted-foreground truncate">
                      {{ formatStaticIPRegion(inst) }}
                    </div>
                  </div>
                  <div v-if="inst.expire_at" class="font-mono text-[11px] text-muted-foreground shrink-0">
                    {{ formatDate(inst.expire_at) }}
                  </div>
                </div>
              </div>
            </div>

            <div class="mt-4">
              <div class="mb-2 text-xs font-semibold text-muted-foreground">
                {{ t('staticIp.renewModal.selectPlan') }}
              </div>
              <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <button
                  v-for="plan in renewModalPlans"
                  :key="plan.id"
                  type="button"
                  class="flex flex-col items-start rounded-xl border p-3 text-left transition-all"
                  :class="selectedRenewPlanId === plan.id
                    ? 'border-primary bg-primary/10 ring-1 ring-primary'
                    : 'bg-background hover:border-primary/40'"
                  @click="selectedRenewPlanId = plan.id"
                >
                  <div class="flex w-full items-center justify-between gap-2">
                    <span class="text-sm font-bold text-foreground">{{ plan.name }}</span>
                    <Badge variant="info" size="xs">
                      {{ t('staticIp.renewModal.durationDays', { days: plan.duration_days }) }}
                    </Badge>
                  </div>
                  <div class="mt-2 font-mono text-base font-extrabold text-primary tabular-nums">
                    {{ formatMoney(plan.price_amount, plan.currency) }}
                  </div>
                </button>
              </div>
            </div>

            <div
              v-if="selectedRenewPlan"
              class="mt-4 rounded-xl border bg-secondary/40 p-3.5 text-sm space-y-1.5"
            >
              <div class="flex items-center justify-between text-xs text-muted-foreground">
                <span>{{ t('staticIp.renewModal.unitPrice') }}</span>
                <span class="font-mono tabular-nums text-foreground">
                  {{ formatMoney(selectedRenewPlan.price_amount, selectedRenewPlan.currency) }}
                </span>
              </div>
              <div class="flex items-center justify-between text-xs text-muted-foreground">
                <span>{{ t('staticIp.renewModal.quantity') }}</span>
                <span class="font-mono tabular-nums text-foreground">{{ renewModalInstances.length }}</span>
              </div>
              <div class="flex items-center justify-between border-t pt-2">
                <span class="text-xs font-semibold text-foreground">{{ t('staticIp.renewModal.totalAmount') }}</span>
                <span class="font-mono text-base font-extrabold tabular-nums text-primary">
                  {{ formatMoney(renewTotalAmount, selectedRenewPlan.currency) }}
                </span>
              </div>
              <div class="text-right font-mono text-[11px] text-muted-foreground">
                {{
                  t('staticIp.renewModal.priceSummary', {
                    quantity: renewModalInstances.length,
                    unitPrice: formatMoney(selectedRenewPlan.price_amount, selectedRenewPlan.currency),
                    total: formatMoney(renewTotalAmount, selectedRenewPlan.currency),
                  })
                }}
              </div>
            </div>

            <div class="mt-5 flex justify-end gap-2.5">
              <Button
                type="button"
                variant="outline"
                :disabled="renewSubmitting"
                @click="closeRenewModal"
              >
                {{ t('staticIp.renewModal.cancel') }}
              </Button>
              <Button
                type="button"
                class="font-bold"
                :disabled="!selectedRenewPlan || renewSubmitting"
                @click="submitRenewOrder"
              >
                {{ renewSubmitting ? t('staticIp.renewModal.submitting') : t('staticIp.renewModal.confirm') }}
              </Button>
            </div>
          </div>
        </div>
      </Transition>
    </Teleport>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  Clock,
  Copy,
  Eye,
  EyeOff,
  Globe,
  MapPin,
  RefreshCw,
  RotateCw,
  X,
} from 'lucide-vue-next'
import { staticIPAPI, type StaticIPInstanceData, type StaticIPRenewPlanData } from '../api'
import { pageAlertToneClass, pageAlertVariant, type PageAlert } from '../utils/alerts'
import { copyText } from '../utils/clipboard'
import { debounceAsync } from '../utils/debounce'
import {
  USER_FACING_CAPABILITY_KEYS,
  calculateRenewTotalAmount,
  formatExpiryCountdown,
  formatProxyString,
  formatStaticIPRegion,
  getStaticIPStatusVariant,
  getSupportedOperations,
  isInstanceRenewable,
  maskProxyString,
  resolveBatchRenewEligibility,
  type ProxyFormat,
  type StaticIPBadgeVariant,
  type StaticIPCapabilityKey,
} from '../utils/staticIp'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import EmptyState from './EmptyState.vue'
import PaginationNav from './PaginationNav.vue'
import PanelHeading from './shared/PanelHeading.vue'
import StatCard from './shared/StatCard.vue'

const router = useRouter()
const { t } = useI18n()

const loading = ref(true)
const instances = ref<StaticIPInstanceData[]>([])
const pagination = ref({ page: 1, page_size: 20, total: 0, total_page: 1 })
const filters = reactive({ keyword: '', status: '' })
const panelAlert = ref<PageAlert | null>(null)
const selectedFormat = ref<ProxyFormat>('colon')
const revealedPasswords = ref<Record<number, boolean>>({})
const syncingIds = ref<Record<number, boolean>>({})
const copiedId = ref<number | null>(null)
const selectedIds = ref<number[]>([])

let copiedTimer: ReturnType<typeof setTimeout> | null = null

const showRenewModal = ref(false)
const renewModalInstances = ref<StaticIPInstanceData[]>([])
const renewModalPlans = ref<StaticIPRenewPlanData[]>([])
const selectedRenewPlanId = ref<number | null>(null)
const renewSubmitting = ref(false)
const renewModalError = ref('')

const statusOptions = computed(() => [
  { value: '', label: t('staticIp.status.all') },
  { value: 'active', label: t('staticIp.status.active') },
  { value: 'expiring_soon', label: t('staticIp.status.expiring_soon') },
  { value: 'expired', label: t('staticIp.status.expired') },
  { value: 'provisioning', label: t('staticIp.status.provisioning') },
  { value: 'failed', label: t('staticIp.status.failed') },
  { value: 'released', label: t('staticIp.status.released') },
])

const formatOptions = computed<Array<{ value: ProxyFormat; label: string }>>(() => [
  { value: 'colon', label: t('staticIp.formats.colon') },
  { value: 'http', label: t('staticIp.formats.http') },
  { value: 'socks5', label: t('staticIp.formats.socks5') },
])

const hasActiveFilters = computed(() => Boolean(filters.keyword.trim() || filters.status))

const activeCount = computed(() => instances.value.filter((i) => i.status === 'active').length)
const expiringSoonCount = computed(() => instances.value.filter((i) => i.status === 'expiring_soon').length)
const expiredCount = computed(() => instances.value.filter((i) => i.status === 'expired').length)

const renewablePageInstances = computed(() => instances.value.filter((i) => isInstanceRenewable(i)))

const selectedInstances = computed(() => {
  const idSet = new Set(selectedIds.value)
  return instances.value.filter((inst) => idSet.has(inst.id))
})

const batchEligibility = computed(() => resolveBatchRenewEligibility(selectedInstances.value))

const selectedRenewPlan = computed(
  () => renewModalPlans.value.find((p) => p.id === selectedRenewPlanId.value) || null,
)

const renewTotalAmount = computed(() => {
  if (!selectedRenewPlan.value) return '0.00'
  return calculateRenewTotalAmount(selectedRenewPlan.value.price_amount, renewModalInstances.value.length)
})

const loadInstances = async (page = 1) => {
  loading.value = true
  panelAlert.value = null
  try {
    const response = await staticIPAPI.list({
      page,
      page_size: pagination.value.page_size,
      status: filters.status || undefined,
      keyword: filters.keyword.trim() || undefined,
    })
    instances.value = Array.isArray(response.data.data) ? response.data.data : []
    if (response.data.pagination) {
      pagination.value = response.data.pagination
    }
    const validIds = new Set(instances.value.map((item) => item.id))
    selectedIds.value = selectedIds.value.filter((id) => validIds.has(id))
  } catch (err: any) {
    instances.value = []
    panelAlert.value = {
      level: 'error',
      message: err?.message || t('staticIp.messages.loadFailed'),
    }
  } finally {
    loading.value = false
  }
}

const debouncedLoadInstances = debounceAsync(loadInstances, 300)

const handleKeywordInput = () => debouncedLoadInstances(1)
const applyFilters = () => loadInstances(1)
const refreshCurrentPage = () => loadInstances(pagination.value.page)

const resetFilters = () => {
  filters.keyword = ''
  filters.status = ''
  selectedIds.value = []
  loadInstances(1)
}

const statusProxy = computed({
  get: () => filters.status || 'all',
  set: (value: string) => {
    filters.status = value === 'all' ? '' : value
    loadInstances(1)
  },
})

const changePage = (page: number) => {
  if (page < 1 || page > pagination.value.total_page) return
  selectedIds.value = []
  debouncedLoadInstances(page)
}

const isSelected = (id: number) => selectedIds.value.includes(id)

const toggleSelection = (id: number, checked: boolean) => {
  if (checked) {
    if (!selectedIds.value.includes(id)) {
      selectedIds.value = [...selectedIds.value, id]
    }
  } else {
    selectedIds.value = selectedIds.value.filter((item) => item !== id)
  }
}

const selectAllSameConnectionRenewable = () => {
  const candidates = renewablePageInstances.value
  if (candidates.length === 0) return
  const targetConnectionId = selectedInstances.value[0]?.connection_id ?? candidates[0]!.connection_id
  selectedIds.value = candidates
    .filter((inst) => inst.connection_id === targetConnectionId)
    .map((inst) => inst.id)
}

const clearSelection = () => {
  selectedIds.value = []
}

const statusLabel = (status?: string) => {
  if (!status) return '-'
  const key = `staticIp.status.${status}`
  const translated = t(key)
  return translated === key ? status : translated
}

const hostPortText = (inst: StaticIPInstanceData) => {
  const host = inst.host || inst.exit_ip || '-'
  return inst.port ? `${host}:${inst.port}` : host
}

const formatDate = (raw?: string | null) => {
  if (!raw) return '-'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  return date.toLocaleString()
}

const formatMoney = (amount?: string, currency?: string) => {
  if (!amount) return '-'
  return currency ? `${amount} ${currency}` : amount
}

const countdownVariant = (expireAt?: string | null): StaticIPBadgeVariant => {
  const cd = formatExpiryCountdown(expireAt)
  if (cd.state === 'expired') return 'danger'
  if (cd.state === 'expiring_soon') return 'warning'
  if (cd.state === 'active') return 'success'
  return 'neutral'
}

const countdownLabel = (expireAt?: string | null) => {
  const cd = formatExpiryCountdown(expireAt)
  if (cd.state === 'expired') return t('staticIp.countdown.expired')
  if (cd.state === 'unknown') return t('staticIp.countdown.unknown')
  if (cd.days > 0) return t('staticIp.countdown.daysHours', { days: cd.days, hours: cd.hours })
  if (cd.hours > 0) return t('staticIp.countdown.hoursMinutes', { hours: cd.hours, minutes: cd.minutes })
  return t('staticIp.countdown.minutes', { minutes: Math.max(1, cd.minutes) })
}

const togglePassword = (id: number) => {
  revealedPasswords.value = {
    ...revealedPasswords.value,
    [id]: !revealedPasswords.value[id],
  }
}

const displayProxyString = (inst: StaticIPInstanceData) => {
  if (revealedPasswords.value[inst.id]) {
    return formatProxyString(inst, selectedFormat.value)
  }
  return maskProxyString(inst, selectedFormat.value)
}

const visibleCapabilities = (inst: StaticIPInstanceData): StaticIPCapabilityKey[] => {
  const supported = new Set(getSupportedOperations(inst.capabilities))
  return USER_FACING_CAPABILITY_KEYS.filter((key) => supported.has(key))
}

const handleCopyProxy = async (inst: StaticIPInstanceData) => {
  const value = formatProxyString(inst, selectedFormat.value)
  if (!value) return
  try {
    await copyText(value)
    copiedId.value = inst.id
    if (copiedTimer) clearTimeout(copiedTimer)
    copiedTimer = setTimeout(() => {
      if (copiedId.value === inst.id) copiedId.value = null
    }, 1500)
  } catch {
    panelAlert.value = {
      level: 'error',
      message: t('staticIp.messages.copyFailed'),
    }
  }
}

const handleSyncInstance = async (inst: StaticIPInstanceData) => {
  syncingIds.value = { ...syncingIds.value, [inst.id]: true }
  panelAlert.value = null
  try {
    const response = await staticIPAPI.sync(inst.id)
    const updated = response.data.data
    if (updated) {
      instances.value = instances.value.map((item) => (item.id === inst.id ? updated : item))
    }
    panelAlert.value = {
      level: 'success',
      message: t('staticIp.messages.syncSuccess'),
    }
  } catch (err: any) {
    panelAlert.value = {
      level: 'error',
      message: err?.message || t('staticIp.messages.syncFailed'),
    }
  } finally {
    const next = { ...syncingIds.value }
    delete next[inst.id]
    syncingIds.value = next
  }
}

const openRenewModal = (targetInstances: StaticIPInstanceData[], plans: StaticIPRenewPlanData[]) => {
  renewModalInstances.value = targetInstances
  renewModalPlans.value = plans
  selectedRenewPlanId.value = plans[0]?.id ?? null
  renewModalError.value = ''
  showRenewModal.value = true
}

const openSingleRenewModal = (inst: StaticIPInstanceData) => {
  const eligibility = resolveBatchRenewEligibility([inst])
  if (!eligibility.eligible) return
  openRenewModal([inst], eligibility.commonPlans)
}

const openBatchRenewModal = () => {
  if (!batchEligibility.value.eligible) return
  openRenewModal(selectedInstances.value, batchEligibility.value.commonPlans)
}

const closeRenewModal = () => {
  if (renewSubmitting.value) return
  showRenewModal.value = false
  renewModalError.value = ''
}

const submitRenewOrder = async () => {
  if (!selectedRenewPlan.value || renewModalInstances.value.length === 0) return
  renewSubmitting.value = true
  renewModalError.value = ''
  try {
    const response = await staticIPAPI.createRenewOrder({
      instance_ids: renewModalInstances.value.map((inst) => inst.id),
      renew_plan_id: selectedRenewPlan.value.id,
    })
    const orderNo = response.data.data?.order_no
    if (!orderNo) {
      throw new Error(t('staticIp.messages.renewCreateFailed'))
    }
    showRenewModal.value = false
    selectedIds.value = []
    await router.push(`/pay?order_no=${encodeURIComponent(orderNo)}`)
  } catch (err: any) {
    renewModalError.value = err?.message || t('staticIp.messages.renewCreateFailed')
  } finally {
    renewSubmitting.value = false
  }
}

const handleKeydown = (event: KeyboardEvent) => {
  if (event.key === 'Escape' && showRenewModal.value) {
    closeRenewModal()
  }
}

onMounted(() => {
  loadInstances(1)
  window.addEventListener('keydown', handleKeydown)
})

onUnmounted(() => {
  debouncedLoadInstances.cancel()
  if (copiedTimer) clearTimeout(copiedTimer)
  window.removeEventListener('keydown', handleKeydown)
})
</script>

<style scoped>
.fade-enter-active,
.fade-leave-active {
  transition: opacity 0.2s ease;
}

.fade-enter-from,
.fade-leave-to {
  opacity: 0;
}
</style>
