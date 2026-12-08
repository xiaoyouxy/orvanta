<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type {
  AdminBatchImportManualStaticIPPayload,
  AdminBatchImportManualStaticIPResult,
  AdminManualRenewTemplate,
} from '@/api/types'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogDescription, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { notifyError, notifySuccess } from '@/utils/notify'
import { formatDateTimeLocalInput, parseDateTimeLocalToISO } from '@/utils/staticIp'

const NONE_VALUE = '__none__'

const props = defineProps<{
  open: boolean
  templates: AdminManualRenewTemplate[]
}>()

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void
  (e: 'imported'): void
}>()

const { t } = useI18n()

const loadingPreview = ref(false)
const submitting = ref(false)
const formError = ref('')
const result = ref<AdminBatchImportManualStaticIPResult | null>(null)

const form = reactive({
  protocol: 'socks5',
  proxy_type: NONE_VALUE,
  country_code: '',
  country_name: '',
  city_code: '',
  city_name: '',
  mbps: 0,
  expire_at_local: '',
  manual_template_id: NONE_VALUE,
  allow_renew: true,
  admin_note: '',
  raw_lines: '',
})

const defaultExpireLocal = (): string => {
  const future = new Date(Date.now() + 30 * 24 * 60 * 60 * 1000)
  return formatDateTimeLocalInput(future.toISOString())
}

const resetForm = () => {
  formError.value = ''
  result.value = null
  form.protocol = 'socks5'
  form.proxy_type = NONE_VALUE
  form.country_code = ''
  form.country_name = ''
  form.city_code = ''
  form.city_name = ''
  form.mbps = 0
  form.expire_at_local = defaultExpireLocal()
  form.manual_template_id = NONE_VALUE
  form.allow_renew = true
  form.admin_note = ''
  form.raw_lines = ''
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      resetForm()
    }
  },
)

const buildPayload = (previewOnly: boolean): AdminBatchImportManualStaticIPPayload | null => {
  formError.value = ''
  const expireIso = parseDateTimeLocalToISO(form.expire_at_local)
  if (!expireIso) {
    formError.value = t('staticIps.manual.messages.expireAtRequired')
    return null
  }
  if (!form.raw_lines.trim()) {
    formError.value = t('staticIps.manual.messages.rawLinesRequired')
    return null
  }
  const templateId = form.manual_template_id === NONE_VALUE ? 0 : Number(form.manual_template_id)
  return {
    protocol: form.protocol.trim(),
    proxy_type: form.proxy_type === NONE_VALUE ? undefined : form.proxy_type,
    country_code: form.country_code.trim().toUpperCase() || undefined,
    country_name: form.country_name.trim() || undefined,
    city_code: form.city_code.trim().toUpperCase() || undefined,
    city_name: form.city_name.trim() || undefined,
    mbps: Math.max(0, Math.trunc(Number(form.mbps) || 0)),
    expire_at: expireIso,
    manual_template_id: templateId || undefined,
    allow_renew: form.allow_renew,
    admin_note: form.admin_note.trim() || undefined,
    raw_lines: form.raw_lines,
    preview_only: previewOnly,
  }
}

const runBatchImport = async (previewOnly: boolean) => {
  const payload = buildPayload(previewOnly)
  if (!payload) return

  if (previewOnly) {
    loadingPreview.value = true
  } else {
    submitting.value = true
  }

  try {
    const res = await adminAPI.batchImportManualStaticIPs(payload)
    const data = res.data?.data as AdminBatchImportManualStaticIPResult | undefined
    result.value = data || null
    if (!previewOnly && data) {
      notifySuccess(
        t('staticIps.manual.messages.batchImportSuccess', {
          created: data.created_count,
          duplicate: data.duplicate_count,
          invalid: data.invalid_count,
        }),
      )
      emit('imported')
    }
  } catch (err: any) {
    formError.value = err?.message || t('staticIps.manual.messages.batchImportFailed')
    if (!err?.__notified) {
      notifyError(formError.value)
    }
  } finally {
    loadingPreview.value = false
    submitting.value = false
  }
}

const lineStatusBadgeClass = (status: string): string => {
  switch (status) {
    case 'created':
    case 'valid':
    case 'ok':
      return 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300'
    case 'duplicate':
      return 'border-amber-200 bg-amber-50 text-amber-700 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-300'
    default:
      return 'border-rose-200 bg-rose-50 text-rose-700 dark:border-rose-800 dark:bg-rose-950/50 dark:text-rose-300'
  }
}

const lineStatusLabel = (status: string): string => {
  const key = `staticIps.manual.batchImport.lineStatus.${status}`
  const translated = t(key)
  return translated === key ? status : translated
}

const handleClose = () => {
  if (submitting.value || loadingPreview.value) return
  emit('update:open', false)
}
</script>

<template>
  <Dialog :open="open" @update:open="(val) => { if (!val) handleClose() }">
    <DialogScrollContent class="w-[calc(100vw-1rem)] max-w-4xl p-4 sm:p-6" data-testid="manual-static-ip-batch-import-modal">
      <DialogHeader>
        <DialogTitle>{{ t('staticIps.manual.batchImport.title') }}</DialogTitle>
        <DialogDescription class="text-xs">
          {{ t('staticIps.manual.batchImport.subtitle') }}
        </DialogDescription>
      </DialogHeader>

      <form class="space-y-4" novalidate @submit.prevent="runBatchImport(false)">
        <div v-if="formError" role="alert" class="rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
          {{ formError }}
        </div>

        <fieldset class="space-y-3 rounded-lg border border-border p-3.5">
          <legend class="px-1 text-xs font-semibold text-foreground">{{ t('staticIps.manual.batchImport.defaultsSection') }}</legend>
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <div>
              <label for="batch-protocol" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.protocol') }} *
              </label>
              <Select v-model="form.protocol">
                <SelectTrigger id="batch-protocol" class="h-9 w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="socks5">SOCKS5</SelectItem>
                  <SelectItem value="http">HTTP</SelectItem>
                  <SelectItem value="https">HTTPS</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div>
              <label for="batch-proxy-type" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.proxyType') }}
              </label>
              <Select v-model="form.proxy_type">
                <SelectTrigger id="batch-proxy-type" class="h-9 w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem :value="NONE_VALUE">{{ t('staticIps.manual.fields.proxyTypeUnset') }}</SelectItem>
                  <SelectItem value="residential">{{ t('staticIpSupply.lines.categories.residential') }}</SelectItem>
                  <SelectItem value="datacenter">{{ t('staticIpSupply.lines.categories.datacenter') }}</SelectItem>
                  <SelectItem value="mobile">{{ t('staticIpSupply.lines.categories.mobile') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div>
              <label for="batch-country-code" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.countryCode') }}
              </label>
              <Input id="batch-country-code" v-model="form.country_code" autocorrect="off" autocapitalize="characters" spellcheck="false" placeholder="US" />
            </div>

            <div>
              <label for="batch-city-name" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.cityName') }}
              </label>
              <Input id="batch-city-name" v-model="form.city_name" />
            </div>

            <div>
              <label for="batch-mbps" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.mbps') }}
              </label>
              <Input id="batch-mbps" v-model.number="form.mbps" type="number" min="0" />
            </div>

            <div>
              <label for="batch-expire-at" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.expireAt') }} *
              </label>
              <Input id="batch-expire-at" v-model="form.expire_at_local" type="datetime-local" required data-testid="batch-expire-at-input" />
            </div>

            <div class="sm:col-span-2">
              <label for="batch-template" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.renewTemplate') }}
              </label>
              <Select v-model="form.manual_template_id">
                <SelectTrigger id="batch-template" class="h-9 w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem :value="NONE_VALUE">{{ t('staticIps.manual.fields.noTemplate') }}</SelectItem>
                  <SelectItem v-for="tpl in templates" :key="tpl.id" :value="String(tpl.id)">
                    {{ tpl.name }} ({{ tpl.currency }})
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div class="flex items-center justify-between rounded-lg border border-border bg-muted/20 px-3 py-2">
              <label for="batch-allow-renew" class="text-xs font-medium text-foreground">
                {{ t('staticIps.manual.fields.allowRenew') }}
              </label>
              <Switch id="batch-allow-renew" v-model="form.allow_renew" />
            </div>
            <div>
              <label for="batch-admin-note" class="sr-only">{{ t('staticIps.manual.fields.adminNote') }}</label>
              <Input id="batch-admin-note" v-model="form.admin_note" maxlength="255" :placeholder="t('staticIps.manual.fields.adminNotePlaceholder')" />
            </div>
          </div>
        </fieldset>

        <div>
          <label for="batch-raw-lines" class="mb-1 block text-xs font-medium text-muted-foreground">
            {{ t('staticIps.manual.batchImport.rawLinesLabel') }} *
          </label>
          <p id="batch-raw-lines-hint" class="mb-1.5 text-xs text-muted-foreground">
            {{ t('staticIps.manual.batchImport.rawLinesHint') }}
          </p>
          <Textarea
            id="batch-raw-lines"
            v-model="form.raw_lines"
            rows="6"
            class="font-mono text-xs"
            autocorrect="off"
            autocapitalize="none"
            spellcheck="false"
            aria-describedby="batch-raw-lines-hint"
            placeholder="1.2.3.4:1080:user1:pass1&#10;5.6.7.8:8080"
            data-testid="batch-raw-lines-input"
          />
        </div>

        <div v-if="result" role="status" class="space-y-3 rounded-lg border border-border bg-muted/10 p-3.5" data-testid="batch-import-result">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <span class="text-xs font-semibold text-foreground">
              {{ result.preview_only ? t('staticIps.manual.batchImport.previewSummaryTitle') : t('staticIps.manual.batchImport.importSummaryTitle') }}
            </span>
            <div class="flex flex-wrap items-center gap-1.5 text-xs">
              <Badge variant="outline">{{ t('staticIps.manual.batchImport.summaryTotal', { count: result.total_lines }) }}</Badge>
              <Badge variant="secondary">{{ t('staticIps.manual.batchImport.summaryValid', { count: result.valid_count }) }}</Badge>
              <Badge v-if="!result.preview_only" variant="default">{{ t('staticIps.manual.batchImport.summaryCreated', { count: result.created_count }) }}</Badge>
              <Badge variant="outline" class="text-amber-700 dark:text-amber-300">{{ t('staticIps.manual.batchImport.summaryDuplicate', { count: result.duplicate_count }) }}</Badge>
              <Badge variant="outline" class="text-rose-700 dark:text-rose-300">{{ t('staticIps.manual.batchImport.summaryInvalid', { count: result.invalid_count }) }}</Badge>
            </div>
          </div>

          <div v-if="result.items && result.items.length > 0" class="max-h-60 overflow-auto rounded-md border border-border bg-background">
            <Table>
              <TableHeader class="bg-muted/40 text-xs">
                <TableRow>
                  <TableHead scope="col" class="px-3 py-2">{{ t('staticIps.manual.batchImport.colLine') }}</TableHead>
                  <TableHead scope="col" class="px-3 py-2">{{ t('staticIps.manual.batchImport.colEndpoint') }}</TableHead>
                  <TableHead scope="col" class="px-3 py-2">{{ t('staticIps.manual.batchImport.colStatus') }}</TableHead>
                  <TableHead scope="col" class="px-3 py-2">{{ t('staticIps.manual.batchImport.colMessage') }}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody class="divide-y divide-border text-xs">
                <TableRow v-for="item in result.items" :key="`${item.line_no}-${item.raw}`">
                  <TableCell class="px-3 py-1.5 font-mono">#{{ item.line_no }}</TableCell>
                  <TableCell class="px-3 py-1.5 font-mono">
                    <span v-if="item.host">{{ item.host }}:{{ item.port }}<span v-if="item.username"> ({{ item.username }})</span></span>
                    <span v-else class="break-all text-muted-foreground">{{ item.raw }}</span>
                  </TableCell>
                  <TableCell class="px-3 py-1.5">
                    <span class="inline-flex rounded-full border px-2 py-0.5 text-[11px] font-medium" :class="lineStatusBadgeClass(item.status)">
                      {{ lineStatusLabel(item.status) }}
                    </span>
                  </TableCell>
                  <TableCell class="px-3 py-1.5 text-muted-foreground">{{ item.message || (item.instance_id ? `#${item.instance_id}` : '-') }}</TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </div>
        </div>

        <div class="flex flex-col-reverse gap-2 border-t border-border pt-4 sm:flex-row sm:justify-end">
          <Button type="button" variant="outline" :disabled="submitting || loadingPreview" @click="handleClose">
            {{ t('admin.common.close') }}
          </Button>
          <Button
            type="button"
            variant="outline"
            :disabled="loadingPreview || submitting"
            data-testid="batch-import-preview-btn"
            @click="runBatchImport(true)"
          >
            {{ loadingPreview ? t('staticIps.manual.batchImport.previewing') : t('staticIps.manual.batchImport.previewBtn') }}
          </Button>
          <Button
            type="submit"
            :disabled="submitting || loadingPreview"
            data-testid="batch-import-confirm-btn"
          >
            {{ submitting ? t('staticIps.manual.batchImport.importing') : t('staticIps.manual.batchImport.confirmBtn') }}
          </Button>
        </div>
      </form>
    </DialogScrollContent>
  </Dialog>
</template>
