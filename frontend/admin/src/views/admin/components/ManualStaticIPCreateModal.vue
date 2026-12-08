<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Plus, Search, Trash2, X } from 'lucide-vue-next'
import { adminAPI } from '@/api/admin'
import type {
  AdminCreateManualStaticIPPayload,
  AdminManualRenewPlanOptionInput,
  AdminManualRenewTemplate,
  AdminStaticIPInstance,
  AdminUpdateManualStaticIPPayload,
  AdminUser,
} from '@/api/types'
import { Button } from '@/components/ui/button'
import { Dialog, DialogDescription, DialogHeader, DialogScrollContent, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import { createLatestRequestGuard } from '@/utils/latestRequest'
import { notifyError, notifySuccess } from '@/utils/notify'
import { formatDateTimeLocalInput, parseDateTimeLocalToISO } from '@/utils/staticIp'

const NONE_TEMPLATE_VALUE = '__none__'
const NONE_PROXY_TYPE_VALUE = '__none__'

interface CustomPlanDraft {
  id?: number
  name: string
  duration_days: number
  price_amount: string
  currency: string
  is_active: boolean
  sort_order: number
}

const props = defineProps<{
  open: boolean
  instance: AdminStaticIPInstance | null
  templates: AdminManualRenewTemplate[]
  canSearchUsers: boolean
  siteCurrency?: string
}>()

const emit = defineEmits<{
  (e: 'update:open', value: boolean): void
  (e: 'saved'): void
}>()

const { t } = useI18n()

const isEditMode = computed(() => Boolean(props.instance))
const submitting = ref(false)
const formError = ref('')
const fieldErrors = reactive<Record<string, string>>({})

const userSearchKeyword = ref('')
const userSearchLoading = ref(false)
const userSearchResults = ref<AdminUser[]>([])
const selectedUser = ref<AdminUser | null>(null)
const manualUserIdInput = ref('')
const userSearchGuard = createLatestRequestGuard()

const form = reactive({
  host: '',
  port: '',
  exit_ip: '',
  username: '',
  password: '',
  protocol: 'socks5',
  proxy_type: NONE_PROXY_TYPE_VALUE,
  country_code: '',
  country_name: '',
  city_code: '',
  city_name: '',
  mbps: 0,
  expire_at_local: '',
  manual_template_id: NONE_TEMPLATE_VALUE,
  allow_renew: true,
  use_custom_renew_plans: false,
  custom_renew_plans: [] as CustomPlanDraft[],
  admin_note: '',
})

const defaultExpireLocal = (): string => {
  const future = new Date(Date.now() + 30 * 24 * 60 * 60 * 1000)
  return formatDateTimeLocalInput(future.toISOString())
}

const clearErrors = () => {
  formError.value = ''
  Object.keys(fieldErrors).forEach((key) => {
    delete fieldErrors[key]
  })
}

const populateForm = () => {
  clearErrors()
  userSearchKeyword.value = ''
  userSearchResults.value = []
  selectedUser.value = null
  manualUserIdInput.value = ''

  const inst = props.instance
  if (!inst) {
    form.host = ''
    form.port = ''
    form.exit_ip = ''
    form.username = ''
    form.password = ''
    form.protocol = 'socks5'
    form.proxy_type = NONE_PROXY_TYPE_VALUE
    form.country_code = ''
    form.country_name = ''
    form.city_code = ''
    form.city_name = ''
    form.mbps = 0
    form.expire_at_local = defaultExpireLocal()
    form.manual_template_id = NONE_TEMPLATE_VALUE
    form.allow_renew = true
    form.use_custom_renew_plans = false
    form.custom_renew_plans = []
    form.admin_note = ''
    return
  }

  form.host = inst.host || ''
  form.port = inst.port || ''
  form.exit_ip = inst.exit_ip || ''
  form.username = inst.username || ''
  form.password = inst.password || ''
  form.protocol = inst.protocol || 'socks5'
  form.proxy_type = inst.proxy_type ? inst.proxy_type : NONE_PROXY_TYPE_VALUE
  form.country_code = inst.country_code || ''
  form.country_name = inst.country_name || ''
  form.city_code = inst.city_code || ''
  form.city_name = inst.city_name || ''
  form.mbps = inst.mbps || 0
  form.expire_at_local = formatDateTimeLocalInput(inst.expire_at) || defaultExpireLocal()
  form.manual_template_id =
    inst.manual_template_id && inst.manual_template_id > 0
      ? String(inst.manual_template_id)
      : NONE_TEMPLATE_VALUE
  form.allow_renew = Boolean(inst.allow_renew)
  const existingCustom = Array.isArray(inst.custom_renew_plans) ? inst.custom_renew_plans : []
  form.use_custom_renew_plans = existingCustom.length > 0
  form.custom_renew_plans = existingCustom.map((plan, idx) => ({
    id: plan.id,
    name: plan.name || '',
    duration_days: plan.duration_days || 30,
    price_amount: plan.price_amount !== undefined && plan.price_amount !== null ? String(plan.price_amount) : '',
    currency: plan.currency || props.siteCurrency || 'CNY',
    is_active: plan.is_active !== false,
    sort_order: plan.sort_order ?? idx,
  }))
  form.admin_note = inst.admin_note || ''
}

watch(
  () => [props.open, props.instance] as const,
  ([isOpen]) => {
    if (isOpen) {
      populateForm()
    } else {
      userSearchGuard.invalidate()
    }
  },
)

const addCustomPlan = () => {
  form.custom_renew_plans.push({
    name: '',
    duration_days: 30,
    price_amount: '',
    currency: props.siteCurrency || 'CNY',
    is_active: true,
    sort_order: form.custom_renew_plans.length,
  })
}

const removeCustomPlan = (index: number) => {
  form.custom_renew_plans.splice(index, 1)
}

const handleSearchUsers = async () => {
  if (!props.canSearchUsers) return
  const keyword = userSearchKeyword.value.trim()
  if (!keyword) {
    userSearchResults.value = []
    return
  }
  const token = userSearchGuard.next()
  userSearchLoading.value = true
  try {
    const res = await adminAPI.getUsers({ page: 1, page_size: 10, keyword })
    if (!userSearchGuard.isLatest(token)) return
    userSearchResults.value = (res.data?.data || []) as AdminUser[]
  } catch (err: any) {
    if (!userSearchGuard.isLatest(token)) return
    userSearchResults.value = []
    if (!err?.__notified) {
      notifyError(err?.message || t('staticIps.manual.messages.userSearchFailed'))
    }
  } finally {
    if (userSearchGuard.isLatest(token)) {
      userSearchLoading.value = false
    }
  }
}

const handleSelectUser = (user: AdminUser) => {
  selectedUser.value = user
  manualUserIdInput.value = String(user.id)
  userSearchResults.value = []
}

const clearSelectedUser = () => {
  selectedUser.value = null
  manualUserIdInput.value = ''
}

const buildCustomRenewPlans = (): AdminManualRenewPlanOptionInput[] | null => {
  if (!form.use_custom_renew_plans) return []
  const out: AdminManualRenewPlanOptionInput[] = []
  for (let i = 0; i < form.custom_renew_plans.length; i += 1) {
    const row = form.custom_renew_plans[i]
    if (!row) continue
    const name = row.name.trim()
    const days = Math.trunc(Number(row.duration_days))
    const price = Number(String(row.price_amount).trim())
    if (!name || !Number.isFinite(days) || days <= 0 || !Number.isFinite(price) || price <= 0) {
      formError.value = t('staticIps.manual.messages.customPlanInvalid', { index: i + 1 })
      return null
    }
    out.push({
      ...(row.id ? { id: row.id } : {}),
      name,
      duration_days: days,
      price_amount: String(row.price_amount).trim(),
      currency: (row.currency || props.siteCurrency || 'CNY').trim().toUpperCase(),
      is_active: row.is_active !== false,
      sort_order: Math.trunc(Number(row.sort_order) || 0),
    })
  }
  return out
}

const validateForm = (): { expireIso: string; customPlans: AdminManualRenewPlanOptionInput[]; initialUserId: number } | null => {
  clearErrors()
  if (!form.host.trim()) {
    fieldErrors.host = t('staticIps.manual.messages.hostRequired')
  }
  if (!form.port.trim()) {
    fieldErrors.port = t('staticIps.manual.messages.portRequired')
  }
  if (!form.protocol.trim()) {
    fieldErrors.protocol = t('staticIps.manual.messages.protocolRequired')
  }
  const expireIso = parseDateTimeLocalToISO(form.expire_at_local)
  if (!expireIso) {
    fieldErrors.expire_at = t('staticIps.manual.messages.expireAtRequired')
  }
  if (Object.keys(fieldErrors).length > 0) {
    formError.value = Object.values(fieldErrors)[0] || t('staticIps.manual.messages.checkRequiredFields')
    return null
  }

  const customPlans = buildCustomRenewPlans()
  if (customPlans === null) {
    return null
  }

  let initialUserId = 0
  if (!isEditMode.value) {
    if (selectedUser.value?.id) {
      initialUserId = selectedUser.value.id
    } else if (manualUserIdInput.value.trim()) {
      const parsed = Number(manualUserIdInput.value.trim())
      if (!Number.isSafeInteger(parsed) || parsed <= 0) {
        fieldErrors.user_id = t('staticIps.manual.messages.invalidUserId')
        formError.value = fieldErrors.user_id
        return null
      }
      initialUserId = parsed
    }
  }

  return { expireIso: expireIso!, customPlans, initialUserId }
}

const handleSubmit = async () => {
  const validated = validateForm()
  if (!validated || submitting.value) return

  const templateId = form.manual_template_id === NONE_TEMPLATE_VALUE ? 0 : Number(form.manual_template_id)
  const proxyType = form.proxy_type === NONE_PROXY_TYPE_VALUE ? '' : form.proxy_type

  submitting.value = true
  try {
    if (isEditMode.value && props.instance) {
      const payload: AdminUpdateManualStaticIPPayload = {
        host: form.host.trim(),
        port: form.port.trim(),
        exit_ip: form.exit_ip.trim(),
        username: form.username.trim(),
        password: form.password,
        protocol: form.protocol.trim(),
        proxy_type: proxyType,
        country_code: form.country_code.trim().toUpperCase(),
        country_name: form.country_name.trim(),
        city_code: form.city_code.trim().toUpperCase(),
        city_name: form.city_name.trim(),
        mbps: Math.max(0, Math.trunc(Number(form.mbps) || 0)),
        expire_at: validated.expireIso,
        manual_template_id: templateId,
        allow_renew: form.allow_renew,
        replace_custom_renew_plans: true,
        custom_renew_plans: form.use_custom_renew_plans ? validated.customPlans : [],
        admin_note: form.admin_note.trim(),
      }
      await adminAPI.updateManualStaticIP(props.instance.id, payload)
      notifySuccess(t('staticIps.manual.messages.updateSuccess'))
    } else {
      const payload: AdminCreateManualStaticIPPayload = {
        host: form.host.trim(),
        port: form.port.trim(),
        exit_ip: form.exit_ip.trim() || undefined,
        username: form.username.trim() || undefined,
        password: form.password || undefined,
        protocol: form.protocol.trim(),
        proxy_type: proxyType || undefined,
        country_code: form.country_code.trim().toUpperCase() || undefined,
        country_name: form.country_name.trim() || undefined,
        city_code: form.city_code.trim().toUpperCase() || undefined,
        city_name: form.city_name.trim() || undefined,
        mbps: Math.max(0, Math.trunc(Number(form.mbps) || 0)),
        expire_at: validated.expireIso,
        manual_template_id: templateId || undefined,
        allow_renew: form.allow_renew,
        custom_renew_plans: form.use_custom_renew_plans && validated.customPlans.length > 0 ? validated.customPlans : undefined,
        admin_note: form.admin_note.trim() || undefined,
        user_id: validated.initialUserId > 0 ? validated.initialUserId : undefined,
      }
      await adminAPI.createManualStaticIP(payload)
      notifySuccess(t('staticIps.manual.messages.createSuccess'))
    }
    emit('saved')
    emit('update:open', false)
  } catch (err: any) {
    formError.value = err?.message || t('staticIps.manual.messages.saveFailed')
    if (!err?.__notified) {
      notifyError(formError.value)
    }
  } finally {
    submitting.value = false
  }
}

const handleClose = () => {
  if (submitting.value) return
  emit('update:open', false)
}
</script>

<template>
  <Dialog :open="open" @update:open="(val) => { if (!val) handleClose() }">
    <DialogScrollContent class="w-[calc(100vw-1rem)] max-w-3xl p-4 sm:p-6" data-testid="manual-static-ip-create-modal">
      <DialogHeader>
        <DialogTitle>
          {{ isEditMode ? t('staticIps.manual.createModal.editTitle', { id: instance?.id ?? '' }) : t('staticIps.manual.createModal.createTitle') }}
        </DialogTitle>
        <DialogDescription class="text-xs">
          {{ isEditMode ? t('staticIps.manual.createModal.editSubtitle') : t('staticIps.manual.createModal.createSubtitle') }}
        </DialogDescription>
      </DialogHeader>

      <form class="space-y-5" novalidate @submit.prevent="handleSubmit">
        <div v-if="formError" role="alert" class="rounded-lg border border-destructive/30 bg-destructive/10 px-3 py-2 text-xs text-destructive">
          {{ formError }}
        </div>

        <fieldset class="space-y-3 rounded-lg border border-border p-3.5">
          <legend class="px-1 text-xs font-semibold text-foreground">{{ t('staticIps.manual.createModal.connectionSection') }}</legend>
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <div>
              <label for="manual-ip-host" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.host') }} <span aria-hidden="true">*</span>
              </label>
              <Input
                id="manual-ip-host"
                v-model="form.host"
                name="host"
                required
                autocorrect="off"
                autocapitalize="none"
                spellcheck="false"
                :aria-invalid="Boolean(fieldErrors.host)"
                :aria-describedby="fieldErrors.host ? 'manual-ip-host-err' : undefined"
                placeholder="1.2.3.4"
                data-testid="manual-ip-host-input"
                @input="delete fieldErrors.host"
              />
              <p v-if="fieldErrors.host" id="manual-ip-host-err" class="mt-1 text-xs text-destructive">{{ fieldErrors.host }}</p>
            </div>

            <div>
              <label for="manual-ip-port" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.port') }} <span aria-hidden="true">*</span>
              </label>
              <Input
                id="manual-ip-port"
                v-model="form.port"
                name="port"
                required
                inputmode="numeric"
                autocorrect="off"
                autocapitalize="none"
                spellcheck="false"
                :aria-invalid="Boolean(fieldErrors.port)"
                :aria-describedby="fieldErrors.port ? 'manual-ip-port-err' : undefined"
                placeholder="1080"
                data-testid="manual-ip-port-input"
                @input="delete fieldErrors.port"
              />
              <p v-if="fieldErrors.port" id="manual-ip-port-err" class="mt-1 text-xs text-destructive">{{ fieldErrors.port }}</p>
            </div>

            <div>
              <label for="manual-ip-protocol" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.protocol') }} <span aria-hidden="true">*</span>
              </label>
              <Select v-model="form.protocol">
                <SelectTrigger id="manual-ip-protocol" class="h-9 w-full">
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
              <label for="manual-ip-exit-ip" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.exitIp') }}
              </label>
              <Input
                id="manual-ip-exit-ip"
                v-model="form.exit_ip"
                name="exit_ip"
                autocorrect="off"
                autocapitalize="none"
                spellcheck="false"
                :placeholder="t('staticIps.manual.fields.exitIpPlaceholder')"
              />
            </div>

            <div>
              <label for="manual-ip-username" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.username') }}
              </label>
              <Input
                id="manual-ip-username"
                v-model="form.username"
                name="username"
                autocorrect="off"
                autocapitalize="none"
                spellcheck="false"
                data-testid="manual-ip-username-input"
              />
            </div>

            <div>
              <label for="manual-ip-password" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.password') }}
              </label>
              <Input
                id="manual-ip-password"
                v-model="form.password"
                name="password"
                autocorrect="off"
                autocapitalize="none"
                spellcheck="false"
                data-testid="manual-ip-password-input"
              />
            </div>
          </div>
        </fieldset>

        <fieldset class="space-y-3 rounded-lg border border-border p-3.5">
          <legend class="px-1 text-xs font-semibold text-foreground">{{ t('staticIps.manual.createModal.regionSection') }}</legend>
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
            <div>
              <label for="manual-ip-proxy-type" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.proxyType') }}
              </label>
              <Select v-model="form.proxy_type">
                <SelectTrigger id="manual-ip-proxy-type" class="h-9 w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem :value="NONE_PROXY_TYPE_VALUE">{{ t('staticIps.manual.fields.proxyTypeUnset') }}</SelectItem>
                  <SelectItem value="residential">{{ t('staticIpSupply.lines.categories.residential') }}</SelectItem>
                  <SelectItem value="datacenter">{{ t('staticIpSupply.lines.categories.datacenter') }}</SelectItem>
                  <SelectItem value="mobile">{{ t('staticIpSupply.lines.categories.mobile') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>

            <div>
              <label for="manual-ip-country-code" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.countryCode') }}
              </label>
              <Input
                id="manual-ip-country-code"
                v-model="form.country_code"
                name="country_code"
                autocorrect="off"
                autocapitalize="characters"
                spellcheck="false"
                placeholder="US"
                data-testid="manual-ip-country-code-input"
              />
            </div>

            <div>
              <label for="manual-ip-country-name" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.countryName') }}
              </label>
              <Input id="manual-ip-country-name" v-model="form.country_name" name="country_name" />
            </div>

            <div>
              <label for="manual-ip-city-code" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.cityCode') }}
              </label>
              <Input
                id="manual-ip-city-code"
                v-model="form.city_code"
                name="city_code"
                autocorrect="off"
                autocapitalize="characters"
                spellcheck="false"
                placeholder="LAX"
              />
            </div>

            <div>
              <label for="manual-ip-city-name" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.cityName') }}
              </label>
              <Input id="manual-ip-city-name" v-model="form.city_name" name="city_name" />
            </div>

            <div>
              <label for="manual-ip-mbps" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.mbps') }}
              </label>
              <Input id="manual-ip-mbps" v-model.number="form.mbps" name="mbps" type="number" min="0" />
            </div>
          </div>
        </fieldset>

        <fieldset class="space-y-3 rounded-lg border border-border p-3.5">
          <legend class="px-1 text-xs font-semibold text-foreground">{{ t('staticIps.manual.createModal.renewSection') }}</legend>
          <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div>
              <label for="manual-ip-expire-at" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.expireAt') }} <span aria-hidden="true">*</span>
              </label>
              <Input
                id="manual-ip-expire-at"
                v-model="form.expire_at_local"
                name="expire_at"
                type="datetime-local"
                required
                :aria-invalid="Boolean(fieldErrors.expire_at)"
                :aria-describedby="fieldErrors.expire_at ? 'manual-ip-expire-err' : undefined"
                data-testid="manual-ip-expire-at-input"
                @input="delete fieldErrors.expire_at"
              />
              <p v-if="fieldErrors.expire_at" id="manual-ip-expire-err" class="mt-1 text-xs text-destructive">{{ fieldErrors.expire_at }}</p>
            </div>

            <div>
              <label for="manual-ip-template" class="mb-1 block text-xs font-medium text-muted-foreground">
                {{ t('staticIps.manual.fields.renewTemplate') }}
              </label>
              <Select v-model="form.manual_template_id">
                <SelectTrigger id="manual-ip-template" class="h-9 w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem :value="NONE_TEMPLATE_VALUE">{{ t('staticIps.manual.fields.noTemplate') }}</SelectItem>
                  <SelectItem v-for="tpl in templates" :key="tpl.id" :value="String(tpl.id)">
                    {{ tpl.name }} ({{ tpl.currency }}){{ tpl.is_active ? '' : ` · ${t('staticIps.manual.templates.inactiveTag')}` }}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-muted/20 px-3 py-2.5">
            <div>
              <label for="manual-ip-allow-renew" class="text-xs font-medium text-foreground">
                {{ t('staticIps.manual.fields.allowRenew') }}
              </label>
              <p class="text-[11px] text-muted-foreground">{{ t('staticIps.manual.fields.allowRenewHint') }}</p>
            </div>
            <Switch id="manual-ip-allow-renew" v-model="form.allow_renew" data-testid="manual-ip-allow-renew-switch" />
          </div>

          <div class="space-y-3 rounded-lg border border-border bg-muted/10 p-3">
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div>
                <label for="manual-ip-use-custom-plans" class="text-xs font-medium text-foreground">
                  {{ t('staticIps.manual.fields.customRenewPlans') }}
                </label>
                <p class="text-[11px] text-muted-foreground">{{ t('staticIps.manual.fields.customRenewPlansHint') }}</p>
              </div>
              <Switch id="manual-ip-use-custom-plans" v-model="form.use_custom_renew_plans" />
            </div>

            <div v-if="form.use_custom_renew_plans" class="space-y-2.5 border-t border-border pt-3">
              <div class="flex justify-end">
                <Button type="button" size="sm" variant="outline" @click="addCustomPlan">
                  <Plus class="mr-1 h-3.5 w-3.5" aria-hidden="true" />
                  {{ t('staticIps.manual.fields.addCustomPlan') }}
                </Button>
              </div>

              <div
                v-if="form.custom_renew_plans.length === 0"
                class="rounded-md border border-dashed border-border p-3 text-center text-xs text-muted-foreground"
              >
                {{ t('staticIps.manual.fields.noCustomPlans') }}
              </div>

              <div
                v-for="(plan, index) in form.custom_renew_plans"
                :key="index"
                class="grid grid-cols-1 gap-2 rounded-md border border-border bg-background p-2.5 sm:grid-cols-6 sm:items-end"
              >
                <div class="sm:col-span-2">
                  <label :for="`custom-plan-name-${index}`" class="mb-1 block text-[11px] text-muted-foreground">
                    {{ t('staticIps.manual.templates.planName') }} *
                  </label>
                  <Input :id="`custom-plan-name-${index}`" v-model="plan.name" class="h-8 text-xs" />
                </div>
                <div>
                  <label :for="`custom-plan-days-${index}`" class="mb-1 block text-[11px] text-muted-foreground">
                    {{ t('staticIps.manual.templates.durationDays') }} *
                  </label>
                  <Input :id="`custom-plan-days-${index}`" v-model.number="plan.duration_days" type="number" min="1" class="h-8 text-xs" />
                </div>
                <div>
                  <label :for="`custom-plan-price-${index}`" class="mb-1 block text-[11px] text-muted-foreground">
                    {{ t('staticIps.manual.templates.priceAmount') }} *
                  </label>
                  <Input :id="`custom-plan-price-${index}`" v-model="plan.price_amount" type="number" step="0.01" min="0.01" class="h-8 text-xs" />
                </div>
                <div>
                  <label :for="`custom-plan-currency-${index}`" class="mb-1 block text-[11px] text-muted-foreground">
                    {{ t('staticIps.manual.templates.currency') }}
                  </label>
                  <Input :id="`custom-plan-currency-${index}`" v-model="plan.currency" class="h-8 text-xs uppercase" maxlength="16" />
                </div>
                <div class="flex items-center justify-between gap-2 sm:justify-end">
                  <Switch v-model="plan.is_active" :aria-label="t('staticIps.manual.templates.active')" />
                  <Button type="button" size="sm" variant="destructive" class="h-8 px-2" @click="removeCustomPlan(index)">
                    <Trash2 class="h-3.5 w-3.5" aria-hidden="true" />
                    <span class="sr-only">{{ t('admin.common.delete') }}</span>
                  </Button>
                </div>
              </div>
            </div>
          </div>
        </fieldset>

        <fieldset v-if="!isEditMode" class="space-y-3 rounded-lg border border-border p-3.5">
          <legend class="px-1 text-xs font-semibold text-foreground">{{ t('staticIps.manual.createModal.initialAssignSection') }}</legend>
          <p class="text-xs text-muted-foreground">{{ t('staticIps.manual.createModal.initialAssignHint') }}</p>

          <div v-if="selectedUser" class="flex items-center justify-between gap-2 rounded-lg border border-primary/30 bg-primary/5 px-3 py-2 text-xs">
            <div>
              <span class="font-medium text-foreground">{{ selectedUser.email }}</span>
              <span class="ml-2 font-mono text-muted-foreground">#{{ selectedUser.id }}</span>
              <span v-if="selectedUser.display_name" class="ml-1 text-muted-foreground">({{ selectedUser.display_name }})</span>
            </div>
            <Button type="button" size="sm" variant="ghost" class="h-7 px-2" @click="clearSelectedUser">
              <X class="h-3.5 w-3.5" aria-hidden="true" />
              <span class="sr-only">{{ t('staticIps.filters.clearFilter') }}</span>
            </Button>
          </div>

          <div v-else-if="canSearchUsers" class="space-y-2">
            <div class="flex gap-2">
              <Input
                v-model="userSearchKeyword"
                type="search"
                class="h-9 flex-1"
                :aria-label="t('staticIps.manual.assignModal.searchPlaceholder')"
                :placeholder="t('staticIps.manual.assignModal.searchPlaceholder')"
                @keydown.enter.prevent="handleSearchUsers"
              />
              <Button type="button" variant="outline" class="h-9" :disabled="userSearchLoading" @click="handleSearchUsers">
                <Search class="mr-1.5 h-3.5 w-3.5" aria-hidden="true" />
                {{ t('staticIps.filters.search') }}
              </Button>
            </div>
            <div v-if="userSearchResults.length > 0" class="max-h-40 divide-y divide-border overflow-y-auto rounded-lg border border-border">
              <button
                v-for="user in userSearchResults"
                :key="user.id"
                type="button"
                class="flex w-full items-center justify-between px-3 py-2 text-left text-xs hover:bg-muted/50 focus-visible:bg-muted/50 focus-visible:outline-none"
                @click="handleSelectUser(user)"
              >
                <span class="font-medium text-foreground">{{ user.email }}</span>
                <span class="font-mono text-muted-foreground">
                  #{{ user.id }}<span v-if="user.display_name"> · {{ user.display_name }}</span>
                </span>
              </button>
            </div>
          </div>

          <div v-else>
            <label for="manual-ip-user-id" class="mb-1 block text-xs font-medium text-muted-foreground">
              {{ t('staticIps.manual.assignModal.userIdLabel') }}
            </label>
            <Input
              id="manual-ip-user-id"
              v-model="manualUserIdInput"
              inputmode="numeric"
              :placeholder="t('staticIps.manual.assignModal.userIdPlaceholder')"
            />
          </div>
        </fieldset>

        <div>
          <label for="manual-ip-admin-note" class="mb-1 block text-xs font-medium text-muted-foreground">
            {{ t('staticIps.manual.fields.adminNote') }}
          </label>
          <Textarea
            id="manual-ip-admin-note"
            v-model="form.admin_note"
            name="admin_note"
            rows="2"
            maxlength="255"
            :placeholder="t('staticIps.manual.fields.adminNotePlaceholder')"
          />
        </div>

        <div class="flex flex-col-reverse gap-2 border-t border-border pt-4 sm:flex-row sm:justify-end">
          <Button type="button" variant="outline" :disabled="submitting" @click="handleClose">
            {{ t('admin.common.cancel') }}
          </Button>
          <Button type="submit" :disabled="submitting" data-testid="manual-ip-submit-btn">
            {{ submitting ? t('staticIps.manual.actions.saving') : (isEditMode ? t('staticIps.manual.actions.saveChanges') : t('staticIps.manual.actions.create')) }}
          </Button>
        </div>
      </form>
    </DialogScrollContent>
  </Dialog>
</template>
