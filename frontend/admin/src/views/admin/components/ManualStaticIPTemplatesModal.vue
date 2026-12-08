<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Pencil, Plus, Trash2 } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import type { AdminManualRenewTemplate, AdminSaveManualTemplatePayload } from '@/api/types'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogDescription, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { formatMoney } from '@/utils/format'
import { createLatestRequestGuard } from '@/utils/latestRequest'
import { notifyError, notifySuccess } from '@/utils/notify'

interface TemplatePlanDraft {
  id?: number
  name: string
  duration_days: number
  price_amount: string
  is_active: boolean
  sort_order: number
}

const props = defineProps<{
  open: boolean
  canCreate: boolean
  canUpdate: boolean
  canDelete: boolean
  siteCurrency?: string
}>()

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void
  (e: 'updated'): void
}>()

const { t } = useI18n()

const loading = ref(false)
const saving = ref(false)
const deletingId = ref<number | null>(null)
const templates = ref<AdminManualRenewTemplate[]>([])
const editingId = ref<number | null>(null)
const showEditor = ref(false)
const formError = ref('')
const listGuard = createLatestRequestGuard()

const form = reactive({
  name: '',
  currency: 'CNY',
  is_active: true,
  sort_order: 0,
  remark: '',
  plans: [] as TemplatePlanDraft[],
})

const createEmptyPlan = (sortOrder = 0): TemplatePlanDraft => ({
  name: '',
  duration_days: 30,
  price_amount: '',
  is_active: true,
  sort_order: sortOrder,
})

const fetchTemplates = async () => {
  const token = listGuard.next()
  loading.value = true
  try {
    const res = await adminAPI.getManualStaticIPTemplates()
    if (!listGuard.isLatest(token)) return
    templates.value = (res.data?.data || []) as AdminManualRenewTemplate[]
  } catch (err: any) {
    if (!listGuard.isLatest(token)) return
    templates.value = []
    if (!err?.__notified) {
      notifyError(err?.message || t('staticIps.manual.messages.templatesLoadFailed'))
    }
  } finally {
    if (listGuard.isLatest(token)) {
      loading.value = false
    }
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      showEditor.value = false
      editingId.value = null
      formError.value = ''
      fetchTemplates()
    } else {
      listGuard.invalidate()
    }
  },
)

const openCreate = () => {
  editingId.value = null
  formError.value = ''
  form.name = ''
  form.currency = props.siteCurrency || 'CNY'
  form.is_active = true
  form.sort_order = templates.value.length
  form.remark = ''
  form.plans = [createEmptyPlan(0)]
  showEditor.value = true
}

const openEdit = (tpl: AdminManualRenewTemplate) => {
  editingId.value = tpl.id
  formError.value = ''
  form.name = tpl.name || ''
  form.currency = tpl.currency || props.siteCurrency || 'CNY'
  form.is_active = tpl.is_active !== false
  form.sort_order = tpl.sort_order ?? 0
  form.remark = tpl.remark || ''
  form.plans = (tpl.plans || []).map((plan, idx) => ({
    id: plan.id,
    name: plan.name || '',
    duration_days: plan.duration_days || 30,
    price_amount: plan.price_amount !== undefined && plan.price_amount !== null ? String(plan.price_amount) : '',
    is_active: plan.is_active !== false,
    sort_order: plan.sort_order ?? idx,
  }))
  if (form.plans.length === 0) {
    form.plans.push(createEmptyPlan(0))
  }
  showEditor.value = true
}

const addPlan = () => {
  form.plans.push(createEmptyPlan(form.plans.length))
}

const removePlan = (index: number) => {
  form.plans.splice(index, 1)
}

const handleSave = async () => {
  formError.value = ''
  if (!form.name.trim()) {
    formError.value = t('staticIps.manual.messages.templateNameRequired')
    return
  }
  if (!form.currency.trim()) {
    formError.value = t('staticIps.manual.messages.templateCurrencyRequired')
    return
  }
  if (form.plans.length === 0) {
    formError.value = t('staticIps.manual.messages.templatePlansRequired')
    return
  }
  const normalizedPlans = []
  for (let i = 0; i < form.plans.length; i += 1) {
    const plan = form.plans[i]
    if (!plan) continue
    const name = plan.name.trim()
    const days = Math.trunc(Number(plan.duration_days))
    const priceNum = Number(String(plan.price_amount).trim())
    if (!name || !Number.isFinite(days) || days <= 0 || !Number.isFinite(priceNum) || priceNum <= 0) {
      formError.value = t('staticIps.manual.messages.customPlanInvalid', { index: i + 1 })
      return
    }
    normalizedPlans.push({
      ...(plan.id ? { id: plan.id } : {}),
      name,
      duration_days: days,
      price_amount: String(plan.price_amount).trim(),
      is_active: plan.is_active !== false,
      sort_order: Math.trunc(Number(plan.sort_order) || 0),
    })
  }

  const payload: AdminSaveManualTemplatePayload = {
    name: form.name.trim(),
    currency: form.currency.trim().toUpperCase(),
    is_active: form.is_active,
    sort_order: Math.trunc(Number(form.sort_order) || 0),
    remark: form.remark.trim(),
    plans: normalizedPlans,
  }

  saving.value = true
  try {
    if (editingId.value) {
      await adminAPI.updateManualStaticIPTemplate(editingId.value, payload)
      notifySuccess(t('staticIps.manual.messages.templateUpdateSuccess'))
    } else {
      await adminAPI.createManualStaticIPTemplate(payload)
      notifySuccess(t('staticIps.manual.messages.templateCreateSuccess'))
    }
    showEditor.value = false
    editingId.value = null
    await fetchTemplates()
    emit('updated')
  } catch (err: any) {
    formError.value = err?.message || t('staticIps.manual.messages.templateSaveFailed')
    if (!err?.__notified) {
      notifyError(formError.value)
    }
  } finally {
    saving.value = false
  }
}

const handleDelete = async (tpl: AdminManualRenewTemplate) => {
  if (deletingId.value !== null) return
  deletingId.value = tpl.id
  try {
    await adminAPI.deleteManualStaticIPTemplate(tpl.id)
    notifySuccess(t('staticIps.manual.messages.templateDeleteSuccess'))
    await fetchTemplates()
    emit('updated')
  } catch (err: any) {
    if (!err?.__notified) {
      notifyError(err?.message || t('staticIps.manual.messages.templateDeleteFailed'))
    }
  } finally {
    deletingId.value = null
  }
}

const handleClose = () => {
  if (saving.value) return
  emit('update:open', false)
}
</script>

<template>
  <Dialog :open="open" @update:open="(val) => { if (!val) handleClose() }">
    <DialogScrollContent class="w-[calc(100vw-1rem)] max-w-4xl p-4 sm:p-6" data-testid="manual-static-ip-templates-modal">
      <DialogHeader>
        <div class="flex flex-wrap items-center justify-between gap-2 pr-6">
          <div>
            <DialogTitle>{{ t('staticIps.manual.templates.title') }}</DialogTitle>
            <DialogDescription class="mt-1 text-xs">
              {{ t('staticIps.manual.templates.subtitle') }}
            </DialogDescription>
          </div>
          <Button v-if="canCreate && !showEditor" type="button" size="sm" data-testid="manual-template-new-btn" @click="openCreate">
            <Plus class="mr-1 h-3.5 w-3.5" aria-hidden="true" />
            {{ t('staticIps.manual.templates.createBtn') }}
          </Button>
        </div>
      </DialogHeader>

      <div v-if="showEditor" class="space-y-4">
        <form class="space-y-4" novalidate @submit.prevent="handleSave">
          <div v-if="formError" role="alert" class="rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
            {{ formError }}
          </div>

          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <div class="sm:col-span-2">
              <label for="tpl-name" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.templates.name') }} *
              </label>
              <Input id="tpl-name" v-model="form.name" required data-testid="manual-template-name-input" />
            </div>
            <div>
              <label for="tpl-currency" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.templates.currency') }} *
              </label>
              <Input id="tpl-currency" v-model="form.currency" required class="uppercase" maxlength="16" data-testid="manual-template-currency-input" />
            </div>
            <div>
              <label for="tpl-sort" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.templates.sortOrder') }}
              </label>
              <Input id="tpl-sort" v-model.number="form.sort_order" type="number" />
            </div>
          </div>

          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div class="flex items-center justify-between rounded-lg border border-border bg-muted/20 px-3 py-2">
              <label for="tpl-active" class="text-xs font-medium text-foreground">
                {{ t('staticIps.manual.templates.active') }}
              </label>
              <Switch id="tpl-active" v-model="form.is_active" />
            </div>
            <div>
              <label for="tpl-remark" class="sr-only">{{ t('staticIps.manual.templates.remark') }}</label>
              <Textarea id="tpl-remark" v-model="form.remark" rows="1" maxlength="255" :placeholder="t('staticIps.manual.templates.remarkPlaceholder')" />
            </div>
          </div>

          <div class="space-y-2.5 rounded-lg border border-border p-3">
            <div class="flex items-center justify-between">
              <span class="text-xs font-semibold text-foreground">{{ t('staticIps.manual.templates.plansSection') }}</span>
              <Button type="button" size="sm" variant="outline" @click="addPlan">
                <Plus class="mr-1 h-3.5 w-3.5" aria-hidden="true" />
                {{ t('staticIps.manual.templates.addPlan') }}
              </Button>
            </div>

            <div
              v-for="(plan, idx) in form.plans"
              :key="idx"
              class="grid grid-cols-1 gap-2 rounded-md border border-border bg-muted/10 p-2.5 sm:grid-cols-6 sm:items-end"
            >
              <div class="sm:col-span-2">
                <label :for="`tpl-plan-name-${idx}`" class="mb-1 block text-[11px] text-muted-foreground">
                  {{ t('staticIps.manual.templates.planName') }} *
                </label>
                <Input :id="`tpl-plan-name-${idx}`" v-model="plan.name" class="h-8 text-xs" :data-testid="`manual-template-plan-name-${idx}`" />
              </div>
              <div>
                <label :for="`tpl-plan-days-${idx}`" class="mb-1 block text-[11px] text-muted-foreground">
                  {{ t('staticIps.manual.templates.durationDays') }} *
                </label>
                <Input :id="`tpl-plan-days-${idx}`" v-model.number="plan.duration_days" type="number" min="1" class="h-8 text-xs" :data-testid="`manual-template-plan-days-${idx}`" />
              </div>
              <div>
                <label :for="`tpl-plan-price-${idx}`" class="mb-1 block text-[11px] text-muted-foreground">
                  {{ t('staticIps.manual.templates.priceAmount') }} *
                </label>
                <Input :id="`tpl-plan-price-${idx}`" v-model="plan.price_amount" type="number" step="0.01" min="0.01" class="h-8 text-xs" :data-testid="`manual-template-plan-price-${idx}`" />
              </div>
              <div>
                <label :for="`tpl-plan-sort-${idx}`" class="mb-1 block text-[11px] text-muted-foreground">
                  {{ t('staticIps.manual.templates.sortOrder') }}
                </label>
                <Input :id="`tpl-plan-sort-${idx}`" v-model.number="plan.sort_order" type="number" class="h-8 text-xs" />
              </div>
              <div class="flex items-center justify-between gap-2 sm:justify-end">
                <Switch v-model="plan.is_active" :aria-label="t('staticIps.manual.templates.active')" />
                <Button type="button" size="sm" variant="destructive" class="h-8 px-2" :disabled="form.plans.length <= 1" @click="removePlan(idx)">
                  <Trash2 class="h-3.5 w-3.5" aria-hidden="true" />
                  <span class="sr-only">{{ t('admin.common.delete') }}</span>
                </Button>
              </div>
            </div>
          </div>

          <div class="flex flex-col-reverse gap-2 border-t border-border pt-3 sm:flex-row sm:justify-end">
            <Button type="button" variant="outline" :disabled="saving" @click="showEditor = false">
              {{ t('admin.common.cancel') }}
            </Button>
            <Button type="submit" :disabled="saving" data-testid="manual-template-save-btn">
              {{ saving ? t('staticIps.manual.actions.saving') : t('staticIps.manual.actions.saveChanges') }}
            </Button>
          </div>
        </form>
      </div>

      <div v-else class="space-y-3">
        <div v-if="loading" class="h-24 animate-pulse rounded-lg border border-border bg-muted/30"></div>
        <div
          v-else-if="templates.length === 0"
          class="rounded-lg border border-dashed border-border p-8 text-center text-xs text-muted-foreground"
        >
          {{ t('staticIps.manual.templates.empty') }}
        </div>
        <div v-else class="space-y-3">
          <div
            v-for="tpl in templates"
            :key="tpl.id"
            class="rounded-lg border border-border bg-card p-3.5"
            data-testid="manual-template-card"
          >
            <div class="flex flex-wrap items-start justify-between gap-2">
              <div class="space-y-1">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="font-medium text-foreground">{{ tpl.name }}</span>
                  <Badge variant="outline" class="font-mono text-[11px]">{{ tpl.currency }}</Badge>
                  <Badge :variant="tpl.is_active ? 'default' : 'secondary'">
                    {{ tpl.is_active ? t('staticIps.manual.templates.activeTag') : t('staticIps.manual.templates.inactiveTag') }}
                  </Badge>
                </div>
                <p v-if="tpl.remark" class="text-xs text-muted-foreground">{{ tpl.remark }}</p>
              </div>
              <div class="flex items-center gap-1.5">
                <Button v-if="canUpdate" type="button" size="sm" variant="outline" @click="openEdit(tpl)">
                  <Pencil class="mr-1 h-3.5 w-3.5" aria-hidden="true" />
                  {{ t('admin.common.edit') }}
                </Button>
                <Button
                  v-if="canDelete"
                  type="button"
                  size="sm"
                  variant="destructive"
                  :disabled="deletingId === tpl.id"
                  @click="handleDelete(tpl)"
                >
                  <Trash2 class="mr-1 h-3.5 w-3.5" aria-hidden="true" />
                  {{ t('admin.common.delete') }}
                </Button>
              </div>
            </div>

            <div v-if="tpl.plans && tpl.plans.length > 0" class="mt-3 flex flex-wrap gap-2 border-t border-border/60 pt-2.5 text-xs">
              <div
                v-for="plan in tpl.plans"
                :key="plan.id"
                class="flex items-center gap-1.5 rounded-md border border-border bg-muted/20 px-2.5 py-1"
                :class="plan.is_active ? '' : 'opacity-60'"
              >
                <span class="font-medium text-foreground">{{ plan.name }}</span>
                <span class="text-muted-foreground">({{ t('staticIps.durationDays', { days: plan.duration_days }) }})</span>
                <span class="font-mono font-medium text-primary">{{ formatMoney(plan.price_amount, tpl.currency) }}</span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </DialogScrollContent>
  </Dialog>
</template>
