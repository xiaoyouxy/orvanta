<template>
  <div v-if="delivery" :class="containerClass">
    <div class="flex flex-wrap items-center justify-between gap-2.5 pb-3 border-b border-border/60">
      <div class="flex flex-wrap items-center gap-2 min-w-0">
        <span class="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
          <Globe class="h-4 w-4" />
        </span>
        <span class="text-sm font-bold text-foreground">
          {{
            delivery.action === 'change_bandwidth'
              ? t('staticIp.delivery.changeBandwidthTitle')
              : delivery.action === 'renew'
                ? t('staticIp.delivery.renewTitle')
                : t('staticIp.delivery.title')
          }}
        </span>
        <Badge variant="info" size="sm">
          {{ t('staticIp.delivery.itemCount', { count: delivery.items.length }) }}
        </Badge>
        <Badge v-if="delivery.action === 'renew'" variant="success" size="sm">
          {{ t('staticIp.delivery.renewBadge') }}
        </Badge>
        <Badge v-else-if="delivery.action === 'change_bandwidth'" variant="success" size="sm">
          {{ t('staticIp.delivery.changeBandwidthBadge') }}
        </Badge>
      </div>

      <Button as-child variant="outline" size="sm" :class="actionButtonClass">
        <RouterLink to="/me/static-ips">
          {{ t('staticIp.actions.manageMyStaticIps') }}
          <ArrowUpRight class="h-3.5 w-3.5" />
        </RouterLink>
      </Button>
    </div>

    <div
      v-if="delivery.action === 'renew' && delivery.renewReceipt?.duration_days"
      class="mt-3 rounded-lg border border-success/25 bg-success/10 px-3 py-2 text-xs font-medium text-success"
    >
      {{
        t('staticIp.delivery.renewSummary', {
          count: delivery.renewReceipt.quantity || delivery.items.length,
          days: delivery.renewReceipt.duration_days,
        })
      }}
    </div>

    <div
      v-else-if="delivery.action === 'change_bandwidth' && bandwidthReceiptSummary"
      class="mt-3 rounded-lg border border-success/25 bg-success/10 px-3 py-2 text-xs font-medium text-success"
      data-testid="static-ip-change-bandwidth-receipt"
    >
      {{
        t('staticIp.delivery.changeBandwidthSummary', {
          from: bandwidthReceiptSummary.from,
          to: bandwidthReceiptSummary.to,
        })
      }}
    </div>

    <div
      v-if="delivery.note"
      class="mt-3 rounded-lg border border-border/70 bg-card px-3 py-2 text-xs text-foreground"
      data-testid="static-ip-delivery-note"
    >
      <span class="font-semibold text-muted-foreground">{{ t('staticIp.delivery.noteLabel') }}: </span>
      <span class="break-words">{{ delivery.note }}</span>
    </div>

    <div
      v-if="hasActiveItems"
      class="mt-3 flex flex-col gap-2 rounded-lg border border-primary/20 bg-primary/5 px-3 py-2.5 text-xs text-muted-foreground sm:flex-row sm:items-center sm:justify-between"
      data-testid="static-ip-delivery-password-notice"
    >
      <span class="inline-flex min-w-0 flex-1 items-start gap-1.5 leading-relaxed">
        <Info class="mt-0.5 h-3.5 w-3.5 shrink-0 text-primary" aria-hidden="true" />
        <span>
          {{
            delivery.sourceType === 'manual'
              ? t('staticIp.delivery.manualCredentialNotice')
              : t('staticIp.delivery.passwordChangedNotice')
          }}
        </span>
      </span>
      <Button as-child variant="outline" size="sm" class="self-start sm:self-auto shrink-0" :class="actionButtonClass">
        <RouterLink to="/me/static-ips" data-testid="static-ip-delivery-password-notice-link">
          {{ t('staticIp.actions.manageMyStaticIps') }}
          <ArrowUpRight class="h-3.5 w-3.5" aria-hidden="true" />
        </RouterLink>
      </Button>
    </div>

    <div v-if="copyableItems.length > 0" class="mt-3 flex flex-wrap items-center justify-between gap-2">
      <div class="flex flex-wrap items-center gap-1.5">
        <span class="text-xs font-medium text-muted-foreground">{{ t('staticIp.formats.label') }}:</span>
        <div class="inline-flex rounded-lg border bg-card p-0.5">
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

      <Button
        type="button"
        variant="outline"
        size="sm"
        :class="actionButtonClass"
        @click="handleCopyAll"
      >
        <Check v-if="copiedAll" class="h-3.5 w-3.5 text-success" />
        <Copy v-else class="h-3.5 w-3.5" />
        {{ copiedAll ? t('staticIp.actions.copiedAll') : t('staticIp.actions.copyAll') }}
      </Button>
    </div>

    <div v-if="copyError" class="mt-2 text-xs text-destructive" role="alert">
      {{ copyError }}
    </div>

    <span class="sr-only" role="status" aria-live="polite">{{ liveAnnouncement }}</span>

    <div
      v-if="delivery.items.length === 0"
      class="mt-3 rounded-lg border border-dashed px-3 py-4 text-center text-xs text-muted-foreground"
    >
      {{ t('staticIp.delivery.emptyItems') }}
    </div>

    <div v-else class="mt-3 space-y-2.5">
      <div
        v-for="(item, idx) in delivery.items"
        :key="itemKey(item, idx)"
        :class="itemCardClass"
      >
        <div class="flex flex-wrap items-start justify-between gap-2">
          <div class="flex flex-wrap items-center gap-1.5 min-w-0">
            <span
              v-if="regionText(item) !== '-'"
              class="inline-flex items-center gap-1 text-xs font-semibold text-foreground"
            >
              <MapPin class="h-3.5 w-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
              {{ regionText(item) }}
            </span>
            <span
              v-else-if="item.exit_ip || hostPortText(item) || item.external_instance_id"
              class="inline-flex items-center gap-1 font-mono text-xs font-semibold text-foreground"
            >
              <Globe class="h-3.5 w-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
              {{ item.exit_ip || hostPortText(item) || item.external_instance_id }}
            </span>
            <Badge v-if="item.protocol" variant="neutral" size="xs" class="uppercase font-mono">
              {{ item.protocol }}
            </Badge>
            <Badge
              v-if="item.isp_name"
              variant="neutral"
              size="xs"
              data-testid="static-ip-delivery-isp"
            >
              {{ item.isp_name }}
            </Badge>
            <Badge v-if="item.status" :variant="getStaticIPStatusVariant(item.status)" size="xs">
              {{ statusLabel(item.status) }}
            </Badge>
            <Badge v-if="item.previous_mbps && item.mbps" variant="success" size="xs" class="font-mono">
              {{ item.previous_mbps }} → {{ item.mbps }} Mbps
            </Badge>
            <Badge v-else-if="item.mbps && item.mbps > 0" variant="info" size="xs">
              {{ t('staticIp.fields.bandwidthValue', { mbps: item.mbps }) }}
            </Badge>
          </div>

          <div v-if="item.expire_at && !isStaticIPReleased(item.status)" class="flex flex-wrap items-center gap-1.5 text-xs">
            <Badge :variant="countdownVariant(item.expire_at)" size="xs">
              <Clock class="h-3 w-3" />
              {{ countdownLabel(item.expire_at) }}
            </Badge>
          </div>
        </div>

        <div
          v-if="!isStaticIPReleased(item.status) && availablePorts(item).length > 1"
          class="mt-2 flex flex-wrap items-center gap-1.5 text-[11px]"
          data-testid="static-ip-delivery-ports"
        >
          <span class="font-medium text-muted-foreground">{{ t('staticIp.fields.ports') }}:</span>
          <Badge
            v-for="entry in availablePorts(item)"
            :key="entry.protocol"
            variant="neutral"
            size="xs"
            class="font-mono tabular-nums"
          >
            {{ entry.label }}:{{ entry.port }}
          </Badge>
        </div>

        <div
          v-if="item.expire_at || item.previous_expire_at || (!hasStaticIPCredentials(item) && (item.exit_ip || hostPortText(item)))"
          class="mt-2.5 grid grid-cols-1 gap-x-4 gap-y-1 text-xs text-muted-foreground sm:grid-cols-2"
        >
          <div v-if="!hasStaticIPCredentials(item) && item.exit_ip && !isStaticIPReleased(item.status)" class="truncate">
            <span>{{ t('staticIp.fields.exitIp') }}: </span>
            <span class="font-mono text-foreground">{{ item.exit_ip }}</span>
          </div>
          <div v-if="!hasStaticIPCredentials(item) && hostPortText(item)" class="truncate">
            <span>{{ t('staticIp.fields.hostPort') }}: </span>
            <span class="font-mono text-foreground">{{ hostPortText(item) }}</span>
          </div>
          <div v-if="item.expire_at" class="truncate">
            <span>{{ t('staticIp.fields.expireAt') }}: </span>
            <span class="font-mono text-foreground">{{ formatDate(item.expire_at) }}</span>
          </div>
          <div v-if="item.previous_expire_at" class="truncate">
            <span>{{ t('staticIp.fields.previousExpireAt') }}: </span>
            <span class="font-mono text-muted-foreground line-through">{{ formatDate(item.previous_expire_at) }}</span>
          </div>
        </div>

        <div v-if="!isStaticIPReleased(item.status) && formatProxyString(item, selectedFormat)" class="mt-2.5 flex flex-wrap items-center gap-1.5">
          <code class="min-w-0 flex-1 break-all rounded-lg border bg-secondary/50 px-2.5 py-1.5 font-mono text-xs text-foreground select-all">
            {{ displayProxyString(item, idx) }}
          </code>
          <Button
            v-if="item.password"
            type="button"
            variant="ghost"
            size="sm"
            class="h-8 px-2 text-muted-foreground hover:text-foreground"
            :title="isPasswordVisible(item, idx) ? t('staticIp.actions.hidePassword') : t('staticIp.actions.showPassword')"
            :aria-label="isPasswordVisible(item, idx) ? t('staticIp.actions.hidePassword') : t('staticIp.actions.showPassword')"
            @click="togglePassword(item, idx)"
          >
            <EyeOff v-if="isPasswordVisible(item, idx)" class="h-3.5 w-3.5" aria-hidden="true" />
            <Eye v-else class="h-3.5 w-3.5" aria-hidden="true" />
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            class="h-8 px-2.5 text-xs"
            @click="handleCopyItem(item, idx)"
          >
            <Check v-if="copiedKey === itemKey(item, idx)" class="h-3.5 w-3.5 text-success" aria-hidden="true" />
            <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
            {{ copiedKey === itemKey(item, idx) ? t('staticIp.actions.copied') : t('staticIp.actions.copy') }}
          </Button>
        </div>

        <div v-if="hasStaticIPCredentials(item)" class="mt-2.5">
          <StaticIPCredentialFields
            :item="item"
            :password-visible="isPasswordVisible(item, idx)"
            @toggle-password="togglePassword(item, idx)"
            @copy-error="copyError = $event"
          />
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowUpRight, Check, Clock, Copy, Eye, EyeOff, Globe, Info, MapPin } from 'lucide-vue-next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import type { StaticIPDeliveryItem } from '../api/types'
import { copyText } from '../utils/clipboard'
import {
  formatExpiryCountdown,
  formatProxyString,
  formatStaticIPHostPort,
  formatStaticIPRegion,
  getAvailableStaticIPPorts,
  getStaticIPStatusVariant,
  hasStaticIPCredentials,
  isStaticIPReleased,
  maskProxyString,
  parseStaticIPDelivery,
  type ProxyFormat,
  type StaticIPBadgeVariant,
} from '../utils/staticIp'
import StaticIPCredentialFields from './StaticIPCredentialFields.vue'

const props = withDefaults(defineProps<{
  fulfillment: unknown
  variant?: 'classic' | 'vault' | 'atelier'
}>(), {
  variant: 'classic',
})

const { t, locale } = useI18n()

const selectedFormat = ref<ProxyFormat>('colon')
const revealedPasswords = ref<Record<string, boolean>>({})
const copiedKey = ref<string | null>(null)
const copiedAll = ref(false)
const copyError = ref('')
const liveAnnouncement = ref('')

let lastAnnouncement = ''
let copiedItemTimer: ReturnType<typeof setTimeout> | null = null
let copiedAllTimer: ReturnType<typeof setTimeout> | null = null

const announceStatus = (message: string) => {
  const next = message === lastAnnouncement ? `${message}\u00A0` : message
  lastAnnouncement = next
  liveAnnouncement.value = next
}

const delivery = computed(() => parseStaticIPDelivery(props.fulfillment))

const hasActiveItems = computed(() =>
  Boolean(delivery.value?.items.some((item) => !isStaticIPReleased(item.status))),
)

const copyableItems = computed(() =>
  (delivery.value?.items ?? []).filter(
    (item) => !isStaticIPReleased(item.status) && Boolean(formatProxyString(item, selectedFormat.value)),
  ),
)

const bandwidthReceiptSummary = computed<{ from: number; to: number } | null>(() => {
  const current = delivery.value
  if (!current || current.action !== 'change_bandwidth') return null
  const receipt = current.changeBandwidthReceipt
  const firstReceiptItem = receipt?.instances?.[0]
  const firstItem = current.items[0]
  const from = Number(receipt?.previous_mbps ?? firstReceiptItem?.previous_mbps ?? firstItem?.previous_mbps ?? 0)
  const to = Number(receipt?.target_mbps ?? firstReceiptItem?.new_mbps ?? firstItem?.mbps ?? 0)
  if (!Number.isFinite(from) || !Number.isFinite(to) || to <= 0) return null
  return { from, to }
})

const formatOptions = computed<Array<{ value: ProxyFormat; label: string }>>(() => [
  { value: 'colon', label: t('staticIp.formats.colon') },
  { value: 'http', label: t('staticIp.formats.http') },
  { value: 'socks5', label: t('staticIp.formats.socks5') },
])

const containerClass = computed(() => {
  switch (props.variant) {
    case 'vault':
      return 'mt-2 rounded-lg border bg-secondary/40 p-3.5'
    case 'atelier':
      return 'mt-3.5 rounded-[14px] border bg-background p-4'
    default:
      return 'mt-3 rounded-2xl bg-secondary/60 p-4'
  }
})

const itemCardClass = computed(() => {
  switch (props.variant) {
    case 'vault':
      return 'rounded-md border bg-card p-3'
    case 'atelier':
      return 'rounded-[12px] border bg-card p-3.5'
    default:
      return 'rounded-xl border border-border/60 bg-card p-3.5'
  }
})

const actionButtonClass = computed(() => {
  switch (props.variant) {
    case 'vault':
      return 'h-8 rounded-full text-xs'
    case 'atelier':
      return 'h-8 rounded-[9px] text-xs'
    default:
      return 'h-8 rounded-full text-xs'
  }
})

const itemKey = (item: StaticIPDeliveryItem, idx: number) =>
  `${item.instance_id ?? item.external_instance_id ?? item.exit_ip ?? 'ip'}-${idx}`

const hostPortText = (item: StaticIPDeliveryItem) => formatStaticIPHostPort(item)
const regionText = (item: StaticIPDeliveryItem) => formatStaticIPRegion(item, locale.value)

const availablePorts = (item: StaticIPDeliveryItem) => getAvailableStaticIPPorts(item.ports)

const isPasswordVisible = (item: StaticIPDeliveryItem, idx: number) =>
  Boolean(revealedPasswords.value[itemKey(item, idx)])

const togglePassword = (item: StaticIPDeliveryItem, idx: number) => {
  const key = itemKey(item, idx)
  revealedPasswords.value = {
    ...revealedPasswords.value,
    [key]: !revealedPasswords.value[key],
  }
}

const displayProxyString = (item: StaticIPDeliveryItem, idx: number) => {
  if (isPasswordVisible(item, idx)) {
    return formatProxyString(item, selectedFormat.value)
  }
  return maskProxyString(item, selectedFormat.value)
}

const statusLabel = (status?: string) => {
  if (!status) return '-'
  const key = `staticIp.status.${status}`
  const translated = t(key)
  return translated === key ? status : translated
}

const formatDate = (raw?: string | null) => {
  if (!raw) return '-'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  return date.toLocaleString()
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

const handleCopyItem = async (item: StaticIPDeliveryItem, idx: number) => {
  if (isStaticIPReleased(item.status)) return
  const value = formatProxyString(item, selectedFormat.value)
  if (!value) return
  copyError.value = ''
  try {
    await copyText(value)
    const key = itemKey(item, idx)
    copiedKey.value = key
    announceStatus(t('staticIp.actions.copied'))
    if (copiedItemTimer) clearTimeout(copiedItemTimer)
    copiedItemTimer = setTimeout(() => {
      if (copiedKey.value === key) copiedKey.value = null
      liveAnnouncement.value = ''
    }, 1500)
  } catch {
    const failedMessage = t('staticIp.messages.copyFailed')
    copyError.value = failedMessage
    announceStatus(failedMessage)
  }
}

const handleCopyAll = async () => {
  if (!delivery.value) return
  const lines = copyableItems.value
    .map((item) => formatProxyString(item, selectedFormat.value))
    .filter(Boolean)
  if (lines.length === 0) return
  copyError.value = ''
  try {
    await copyText(lines.join('\n'))
    copiedAll.value = true
    announceStatus(t('staticIp.actions.copiedAll'))
    if (copiedAllTimer) clearTimeout(copiedAllTimer)
    copiedAllTimer = setTimeout(() => {
      copiedAll.value = false
      liveAnnouncement.value = ''
    }, 1500)
  } catch {
    const failedMessage = t('staticIp.messages.copyFailed')
    copyError.value = failedMessage
    announceStatus(failedMessage)
  }
}

onUnmounted(() => {
  if (copiedItemTimer) clearTimeout(copiedItemTimer)
  if (copiedAllTimer) clearTimeout(copiedAllTimer)
})
</script>
