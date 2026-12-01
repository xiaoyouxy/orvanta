<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { adminAPI } from '@/api/admin'
import type { AdminCategory, AdminStaticIPImportOffer, AdminStaticIPImportResult } from '@/api/types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { createAdminCategoryChildCountMap, flattenAdminCategories, isAdminProductCategorySelectable } from '@/utils/category'
import { getLocalizedText } from '@/utils/format'
import { getStaticIPCountryName } from '@/utils/staticIp'

const props = defineProps<{ connectionId: number; categories: AdminCategory[] }>()
const emit = defineEmits<{ busy: [value: boolean]; completed: []; close: [] }>()
const { t, locale } = useI18n()
const key = (name: string) => `productMappings.staticImport.${name}`
const offers = ref<AdminStaticIPImportOffer[]>([])
const loading = ref(false)
const saving = ref(false)
const error = ref('')
const siteCurrency = ref('CNY')
const step = ref(1)
const country = ref('US')
const city = ref('__all__')
const period = ref('__all__')
const productType = ref('__all__')
const selected = ref<string[]>([])
const drafts = reactive<Record<string, { price: string; bind: boolean }>>({})
const batchPrice = ref('')
const category = ref('')
const publish = ref(false)
const results = ref<AdminStaticIPImportResult[]>([])
const countries = computed(() => [...new Map(offers.value.map(offer => [offer.spec.country_code, getStaticIPCountryName(offer.spec.country_code, offer.spec.country_name, locale.value)])).entries()])
const productTypes = computed(() => [...new Set(offers.value.map(offer => offer.spec.proxy_type))])
const productTypeLabel = (value: string) => {
  if (value === 'staticResidential') return t(key('residential'))
  if (value === 'staticDataCenter') return t(key('datacenter'))
  return value
}
const cities = computed(() => [...new Map(offers.value.filter(offer => country.value === '__all__' || offer.spec.country_code === country.value).map(offer => [offer.spec.city_code, offer.spec.city_name || offer.spec.city_code])).entries()])
const periods = computed(() => [...new Set(offers.value.map(offer => offer.spec.duration_days))].sort((left, right) => left - right))
const filtered = computed(() => offers.value.filter(offer =>
  (productType.value === '__all__' || offer.spec.proxy_type === productType.value) &&
  (country.value === '__all__' || offer.spec.country_code === country.value) &&
  (city.value === '__all__' || offer.spec.city_code === city.value) &&
  (period.value === '__all__' || offer.spec.duration_days === Number(period.value)),
))
const chosen = computed(() => offers.value.filter(offer => selected.value.includes(offer.id) && !offer.imported))
const newCount = computed(() => chosen.value.filter(offer => !drafts[offer.id]?.bind).length)
const childCounts = computed(() => createAdminCategoryChildCountMap(props.categories))
const categoryOptions = computed(() => flattenAdminCategories(props.categories).filter(item => isAdminProductCategorySelectable(item.category, childCounts.value)))
const validPrice = (price: string) => /^[0-9]{1,12}(\.[0-9]{1,2})?$/.test(price) && Number(price) > 0
const canReview = computed(() => chosen.value.length > 0 && chosen.value.every(offer => validPrice(drafts[offer.id]?.price || '')) && (newCount.value === 0 || Boolean(category.value)))
const visibleAvailable = computed(() => filtered.value.filter(offer => !offer.imported))
const allVisibleSelected = computed(() => visibleAvailable.value.length > 0 && visibleAvailable.value.every(offer => selected.value.includes(offer.id)))
watch(country, () => { city.value = '__all__' })

const resolveSiteCurrency = async () => {
  try {
    const response = await adminAPI.getPublicConfig()
    const raw = String((response.data?.data as Record<string, unknown> | undefined)?.currency || '').trim().toUpperCase()
    siteCurrency.value = /^[A-Z]{3}$/.test(raw) ? raw : 'CNY'
  } catch {
    siteCurrency.value = 'CNY'
  }
}

const load = async () => {
  loading.value = true
  error.value = ''
  try {
    const [response] = await Promise.all([
      adminAPI.getStaticIPImportOffers(props.connectionId),
      resolveSiteCurrency(),
    ])
    offers.value = response.data.data || []
    for (const offer of offers.value) {
      drafts[offer.id] ??= { price: offer.existing ? String(offer.existing.price) : '', bind: Boolean(offer.existing) }
    }
    if (!offers.value.some(offer => offer.spec.country_code === country.value)) country.value = '__all__'
  } catch (failure: any) {
    error.value = failure?.response?.data?.message || failure?.message || t(key('loadFailed'))
  } finally {
    loading.value = false
  }
}

const toggle = (offer: AdminStaticIPImportOffer, checked: boolean | 'indeterminate') => {
  if (offer.imported) return
  if (checked === true && !selected.value.includes(offer.id) && selected.value.length < 50) selected.value.push(offer.id)
  if (checked === false) selected.value = selected.value.filter(id => id !== offer.id)
}
const selectVisible = (checked: boolean | 'indeterminate') => {
  for (const offer of visibleAvailable.value) toggle(offer, checked)
}
const applyPrice = () => {
  if (!validPrice(batchPrice.value)) return
  for (const offer of chosen.value) drafts[offer.id]!.price = batchPrice.value
}
const save = async () => {
  if (!canReview.value || saving.value) return
  saving.value = true
  emit('busy', true)
  error.value = ''
  try {
    const response = await adminAPI.importStaticIPOffers({
      connection_id: props.connectionId,
      category_id: Number(category.value) || 0,
      publish: publish.value,
      items: chosen.value.map(offer => ({
        offer_id: offer.id,
        price: drafts[offer.id]!.price,
        local_product_id: drafts[offer.id]!.bind ? offer.existing?.product_id : undefined,
        local_sku_id: drafts[offer.id]!.bind ? offer.existing?.sku_id : undefined,
      })),
    })
    results.value = response.data.data || []
    const completed = new Set(results.value.filter(result => result.status !== 'failed').map(result => result.offer_id))
    for (const offer of offers.value) if (completed.has(offer.id)) offer.imported = true
    selected.value = selected.value.filter(id => !completed.has(id))
    emit('completed')
  } catch (failure: any) {
    error.value = failure?.response?.data?.message || failure?.message || t(key('saveFailed'))
  } finally {
    saving.value = false
    emit('busy', false)
  }
}
onMounted(load)
</script>

<template>
  <section class="space-y-5" :aria-busy="loading || saving">
    <ol class="grid grid-cols-3 gap-2 border-b border-border pb-4 text-sm" :aria-label="t(key('steps'))">
      <li v-for="(name, index) in ['choose', 'price', 'review']" :key="name" class="flex items-center gap-2" :class="step === index + 1 ? 'font-semibold text-primary' : 'text-muted-foreground'" :aria-current="step === index + 1 ? 'step' : undefined">
        <span class="flex h-7 w-7 shrink-0 items-center justify-center rounded-full border" :class="step === index + 1 ? 'border-primary bg-primary/10' : 'border-border'">{{ index + 1 }}</span>
        {{ t(key(name)) }}
      </li>
    </ol>
    <div v-if="error" role="alert" class="rounded-md border border-destructive/30 bg-destructive/5 p-3 text-sm text-destructive">{{ error }}</div>
    <div v-if="loading" role="status" class="py-12 text-center text-sm text-muted-foreground">{{ t(key('loading')) }}</div>
    <template v-else>
      <template v-if="step === 1">
        <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <div>
            <Label for="import-product-type">{{ t(key('productType')) }}</Label>
            <Select v-model="productType"><SelectTrigger id="import-product-type"><SelectValue /></SelectTrigger><SelectContent>
              <SelectItem value="__all__">{{ t(key('all')) }}</SelectItem>
              <SelectItem v-for="value in productTypes" :key="value" :value="value">{{ productTypeLabel(value) }}</SelectItem>
            </SelectContent></Select>
          </div>
          <div>
            <Label for="import-country">{{ t(key('country')) }}</Label>
            <Select v-model="country"><SelectTrigger id="import-country"><SelectValue /></SelectTrigger><SelectContent>
              <SelectItem value="__all__">{{ t(key('all')) }}</SelectItem>
              <SelectItem v-for="[code, name] in countries" :key="code" :value="code">{{ name }}</SelectItem>
            </SelectContent></Select>
          </div>
          <div>
            <Label for="import-city">{{ t(key('city')) }}</Label>
            <Select v-model="city"><SelectTrigger id="import-city"><SelectValue /></SelectTrigger><SelectContent>
              <SelectItem value="__all__">{{ t(key('all')) }}</SelectItem>
              <SelectItem v-for="[code, name] in cities" :key="code" :value="code">{{ name }}</SelectItem>
            </SelectContent></Select>
          </div>
          <div>
            <Label for="import-period">{{ t(key('period')) }}</Label>
            <Select v-model="period"><SelectTrigger id="import-period"><SelectValue /></SelectTrigger><SelectContent>
              <SelectItem value="__all__">{{ t(key('all')) }}</SelectItem>
              <SelectItem v-for="days in periods" :key="days" :value="String(days)">{{ t(key('days'), { days }) }}</SelectItem>
            </SelectContent></Select>
          </div>
        </div>
        <div class="overflow-hidden rounded-lg border border-border">
          <div class="flex items-center gap-3 bg-muted/40 px-4 py-3">
            <Checkbox id="import-select-all" :model-value="allVisibleSelected" @update:model-value="selectVisible" />
            <Label for="import-select-all">{{ t(key('selectAll')) }}</Label>
            <span class="ml-auto text-xs text-muted-foreground">{{ t(key('limit'), { count: selected.length }) }}</span>
          </div>
          <div class="max-h-[38vh] divide-y divide-border overflow-y-auto">
            <div v-for="offer in filtered" :key="offer.id" class="flex items-start gap-3 px-4 py-3" :class="{ 'bg-muted/30 text-muted-foreground': offer.imported }">
              <Checkbox :id="`offer-${offer.id}`" class="mt-1" :model-value="selected.includes(offer.id)" :disabled="offer.imported || (selected.length >= 50 && !selected.includes(offer.id))" @update:model-value="value => toggle(offer, value)" />
              <div class="min-w-0 flex-1">
                <Label :for="`offer-${offer.id}`" class="font-medium">{{ offer.name }}</Label>
                <p class="mt-1 text-xs text-muted-foreground">{{ productTypeLabel(offer.spec.proxy_type) }} · {{ getStaticIPCountryName(offer.spec.country_code, offer.spec.country_name, locale) }} · {{ t(key('days'), { days: offer.spec.duration_days }) }} · {{ t(key('bandwidth'), { mbps: offer.spec.mbps }) }}</p>
                <p v-if="offer.existing" class="mt-1 text-xs text-primary">{{ t(key('candidate'), { code: offer.existing.sku_code }) }}</p>
              </div>
              <span class="max-w-40 text-right text-xs text-muted-foreground">{{ offer.imported ? t(key('imported')) : offer.quote ? t(key(offer.quote_basis === 'package' ? 'quote' : 'catalogQuote'), { price: offer.quote, currency: offer.quote_currency }) : t(key('unknownQuote')) }}</span>
            </div>
            <p v-if="!filtered.length" class="px-4 py-10 text-center text-sm text-muted-foreground">{{ t(key('empty')) }}</p>
          </div>
        </div>
        <p v-if="offers.some(offer => offer.quote && offer.quote_basis !== 'package')" class="text-xs text-muted-foreground">{{ t(key('catalogQuoteHint')) }}</p>
        <Button v-if="error" variant="outline" @click="load">{{ t(key('reload')) }}</Button>
      </template>
      <template v-if="step === 2">
        <p class="text-sm text-muted-foreground">{{ t(key('fixedHint')) }}</p>
        <div class="flex flex-wrap items-end gap-3">
          <div class="w-44"><Label for="import-batch-price">{{ t(key('batchPrice')) }}</Label><Input id="import-batch-price" v-model="batchPrice" inputmode="decimal" /></div>
          <Button variant="outline" :disabled="!validPrice(batchPrice)" @click="applyPrice">{{ t(key('applyPrice')) }}</Button>
          <div v-if="newCount" class="min-w-48 flex-1">
            <Label for="import-category">{{ t(key('category')) }}</Label>
            <Select v-model="category"><SelectTrigger id="import-category"><SelectValue :placeholder="t(key('selectCategory'))" /></SelectTrigger><SelectContent>
              <SelectItem v-for="item in categoryOptions" :key="item.category.id" :value="String(item.category.id)">{{ getLocalizedText(item.category.name) }}</SelectItem>
            </SelectContent></Select>
          </div>
        </div>
        <div class="max-h-[40vh] space-y-3 overflow-y-auto">
          <div v-for="offer in chosen" :key="offer.id" class="grid gap-3 rounded-lg border border-border p-4 sm:grid-cols-[1fr_160px]">
            <div>
              <p class="text-sm font-medium">{{ offer.name }} · {{ t(key('days'), { days: offer.spec.duration_days }) }}</p>
              <div v-if="offer.existing" class="mt-2 flex items-center gap-2">
                <Checkbox :id="`bind-${offer.id}`" v-model="drafts[offer.id]!.bind" />
                <Label :for="`bind-${offer.id}`" class="text-xs">{{ t(key('bind'), { code: offer.existing.sku_code }) }}</Label>
              </div>
              <p v-else class="mt-2 text-xs text-muted-foreground">{{ t(key('createNew')) }}</p>
            </div>
            <div>
              <Label :for="`price-${offer.id}`">{{ t(key('salePrice')) }}</Label>
              <Input :id="`price-${offer.id}`" v-model="drafts[offer.id]!.price" inputmode="decimal" :aria-invalid="!validPrice(drafts[offer.id]!.price)" />
              <p v-if="!validPrice(drafts[offer.id]!.price)" class="mt-1 text-xs text-destructive">{{ t(key('priceError')) }}</p>
            </div>
          </div>
        </div>
      </template>
      <template v-if="step === 3">
        <div v-if="chosen.length" class="rounded-lg border border-border p-4">
          <p class="text-sm font-medium">{{ t(key('summary'), { create: newCount, bind: chosen.length - newCount }) }}</p>
          <p class="mt-2 text-sm text-muted-foreground">{{ t(key('bindHint')) }}</p>
          <div v-if="newCount" class="mt-4 flex items-center gap-2"><Checkbox id="import-publish" v-model="publish" :disabled="saving" /><Label for="import-publish">{{ t(key('publish')) }}</Label></div>
          <p v-if="newCount && !publish" class="mt-2 text-xs text-muted-foreground">{{ t(key('draftHint')) }}</p>
        </div>
        <div class="max-h-[32vh] divide-y divide-border overflow-y-auto">
          <div v-for="offer in chosen" :key="offer.id" class="flex justify-between gap-4 py-3 text-sm"><span>{{ offer.name }} · {{ t(key('days'), { days: offer.spec.duration_days }) }}</span><span class="shrink-0 tabular-nums">{{ siteCurrency }} {{ drafts[offer.id]!.price }}</span></div>
        </div>
        <div v-if="results.length" role="status" class="space-y-2 rounded-lg border border-border p-4 text-sm">
          <div v-for="result in results" :key="result.offer_id" :class="result.status === 'failed' ? 'text-destructive' : 'text-foreground'">
            {{ offers.find(offer => offer.id === result.offer_id)?.name }} · {{ t(key('days'), { days: offers.find(offer => offer.id === result.offer_id)?.spec.duration_days }) }} — {{ t(key(result.status)) }}<span v-if="result.message"> · {{ result.message }}</span>
          </div>
        </div>
      </template>
      <div class="flex items-center justify-between gap-3 border-t border-border pt-4">
        <Button variant="outline" :disabled="saving" @click="step > 1 ? step-- : emit('close')">{{ t(key(step > 1 ? 'back' : 'close')) }}</Button>
        <Button v-if="step < 3" :disabled="step === 1 ? chosen.length === 0 : !canReview" @click="step++">{{ t(key('next')) }}</Button>
        <Button v-else-if="chosen.length" :disabled="saving || !canReview" @click="save">{{ t(key(saving ? 'saving' : 'save')) }}</Button>
        <Button v-else @click="emit('close')">{{ t(key('done')) }}</Button>
      </div>
    </template>
  </section>
</template>
