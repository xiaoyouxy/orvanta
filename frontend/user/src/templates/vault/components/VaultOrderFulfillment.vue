<template>
  <div class="flex w-0 min-w-full flex-col gap-2">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h3 v-if="title" class="text-[15px] font-bold">{{ title }}</h3>
      <div class="flex flex-wrap gap-2">
        <Button
          v-if="isFulfillmentTruncated(fulfillment)"
          type="button"
          variant="outline"
          size="sm"
          class="rounded-full"
          :disabled="downloading"
          @click="emit('download', orderNo)"
        >
          <Download /> {{ downloading ? t('orderDetail.fulfillmentDownloading') : t('orderDetail.fulfillmentDownload') }}
        </Button>
        <Button
          v-if="fulfillment.status === 'delivered' && !isFulfillmentTruncated(fulfillment) && !isStaticIPFulfillment(fulfillment)"
          type="button"
          :variant="fulfillmentCopied ? 'default' : 'outline'"
          size="sm"
          class="rounded-full"
          :class="fulfillmentCopied ? 'bg-[color:var(--teal-strong)] text-white hover:bg-[color:var(--teal-strong)]/90' : ''"
          @click="handleCopyFulfillment(fulfillment)"
        >
          <component :is="fulfillmentCopied ? Check : Copy" /> {{ fulfillmentCopied ? t('orderDetail.fulfillmentCopied') : t('orderDetail.fulfillmentCopy') }}
        </Button>
      </div>
    </div>

    <div class="flex justify-between gap-3 text-[13px]"><span class="text-muted-foreground">{{ t('orderDetail.fulfillmentType') }}</span><span class="font-semibold text-foreground">{{ fulfillmentTypeLabelText(fulfillment.type) }}</span></div>
    <div class="flex justify-between gap-3 text-[13px]"><span class="text-muted-foreground">{{ t('orderDetail.fulfillmentStatus') }}</span><span class="font-semibold text-foreground">{{ fulfillmentStatusLabelText(fulfillment.status) }}</span></div>

    <div
      v-if="isStaticIPOrder"
      class="mt-1 flex flex-col gap-2.5 rounded-md border border-primary/25 bg-primary/5 px-3.5 py-3 sm:flex-row sm:items-center sm:justify-between"
      data-testid="order-detail-static-ip-banner"
    >
      <div class="flex items-center gap-2 text-xs text-foreground">
        <Globe class="h-4 w-4 shrink-0 text-primary" aria-hidden="true" />
        <span>{{ t('staticIpBuy.orderGuide.orderDetailHint') }}</span>
      </div>
      <RouterLink
        to="/me/static-ips"
        class="inline-flex shrink-0 items-center gap-1 text-xs font-bold text-primary hover:underline"
        data-testid="order-detail-static-ip-link"
      >
        <span>{{ t('staticIp.actions.manageMyStaticIps') }}</span>
        <ArrowUpRight class="h-3.5 w-3.5" aria-hidden="true" />
      </RouterLink>
    </div>

    <div v-if="isStaticIPFulfillment(fulfillment)" class="min-w-0 max-w-full overflow-x-auto" tabindex="0">
      <StaticIPDeliveryCard
        :fulfillment="fulfillment"
        variant="vault"
      />
    </div>
    <template v-else-if="isFulfillmentTruncated(fulfillment)">
      <div class="text-xs text-muted-foreground">{{ t('orderDetail.fulfillmentTotalLines', { count: fulfillment.payload_line_count }) }}</div>
      <div class="rounded-sm bg-warning/10 px-2.5 py-2 text-xs font-semibold text-warning">{{ t('orderDetail.fulfillmentTruncatedHint') }}</div>
      <pre class="mt-1 max-h-[260px] overflow-y-auto whitespace-pre-wrap break-all rounded-sm border bg-secondary p-3 font-mono text-[12.5px] text-muted-foreground">{{ fulfillment.payload }}</pre>
    </template>
    <div v-else-if="fulfillmentDeliveryLines(fulfillment).length" class="mt-1 grid gap-0.5 rounded-sm border bg-secondary p-3 font-mono text-[12.5px] text-muted-foreground">
      <div v-for="(line, index) in fulfillmentDeliveryLines(fulfillment)" :key="index" class="whitespace-pre-wrap break-all">{{ line }}</div>
    </div>
    <pre v-else class="mt-1 whitespace-pre-wrap break-all rounded-sm border bg-secondary p-3 font-mono text-[12.5px] text-muted-foreground">{{ fulfillment.payload }}</pre>

    <div v-if="fulfillment.status === 'delivered' && instructionBlocks(items).length" class="mt-1.5 grid gap-2.5">
      <div v-for="(block, bi) in instructionBlocks(items)" :key="bi" class="rounded-md border border-primary/20 bg-primary/10 p-3.5">
        <div class="mb-2 flex items-center gap-2 text-[13px] font-bold text-primary"><Info class="h-4 w-4" /> {{ t('orderDetail.instructionsTitle') }}</div>
        <div class="prose prose-sm max-w-none dark:prose-invert prose-a:text-primary prose-img:rounded-sm" v-html="block.html"></div>
      </div>
    </div>
  </div>
</template>

<script lang="ts">
export function isStaticIPOrderItem(item: any): boolean {
  const snapshot = item?.sku_snapshot
  if (!snapshot || typeof snapshot !== 'object') return false
  if (snapshot.renew_plan_id || Array.isArray(snapshot.target_instance_ids)) return true
  const specValues = snapshot.spec_values
  if (!specValues || typeof specValues !== 'object') return false
  if (specValues.renew_spec_key) return true
  if (specValues.proxy_type || specValues.area_code) return true
  return Boolean(specValues.country_code && specValues.city_code && specValues.duration_days)
}

export function isStaticIPFulfillmentContext(fulfillment: any, items?: any[]): boolean {
  if (fulfillment && typeof fulfillment === 'object') {
    const rawData =
      fulfillment.delivery_data && typeof fulfillment.delivery_data === 'object'
        ? fulfillment.delivery_data
        : fulfillment.logistics && typeof fulfillment.logistics === 'object'
          ? fulfillment.logistics
          : null
    if (rawData && String(rawData.schema ?? '').trim() === 'static_ip_v1') {
      return true
    }
  }
  return Array.isArray(items) && items.some(isStaticIPOrderItem)
}
</script>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowUpRight, Copy, Check, Download, Globe, Info } from 'lucide-vue-next'
import { Button } from '@/components/ui/button'
import StaticIPDeliveryCard from '../../../components/StaticIPDeliveryCard.vue'
import { isStaticIPFulfillment } from '../../../utils/staticIp'
import { useOrderDisplayHelpers } from '../../../composables/useOrderDisplayHelpers'

const props = defineProps<{
  title?: string
  fulfillment: any
  items?: any[]
  orderNo: string
  downloading: boolean
}>()

const emit = defineEmits<{
  (e: 'download', orderNo: string): void
}>()

const { t } = useI18n()

const isStaticIPOrder = computed(() =>
  isStaticIPFulfillment(props.fulfillment) || isStaticIPFulfillmentContext(props.fulfillment, props.items),
)

const {
  isFulfillmentTruncated, fulfillmentDeliveryLines, instructionBlocks,
  fulfillmentTypeLabelText, fulfillmentStatusLabelText, fulfillmentCopied, handleCopyFulfillment,
} = useOrderDisplayHelpers(ref<any>(null))
</script>
