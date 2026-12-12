import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, defineComponent, h, nextTick, ref, type App } from 'vue'
import StaticIPSupply from './StaticIPSupply.vue'
import { staticIpSupplyAPI, type StaticIPProductLine } from '@/api/staticIpSupply'
import { notifyError } from '@/utils/notify'
import {
  parseStaticIPAffiliateRate,
  resolveStaticIPAffiliateMode,
  resolveStaticIPAffiliateRatePayload,
} from '@/utils/staticIp'

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) =>
        params
          ? `${key}(${Object.entries(params).map(([k, v]) => `${k}=${v}`).join(',')})`
          : key,
      locale: ref('zh-CN'),
    }),
  }
})

vi.mock('@/stores/auth', () => ({
  useAdminAuthStore: () => ({
    hasPermission: () => true,
  }),
}))

vi.mock('@/api/staticIpSupply', () => ({
  staticIpSupplyAPI: {
    listProductLines: vi.fn(),
    createProductLine: vi.fn(),
    updateProductLine: vi.fn(),
    getHotCountries: vi.fn(),
    listConnections: vi.fn(),
    listRoutes: vi.fn(),
    listRenewPlans: vi.fn(),
    previewReprice: vi.fn(),
    applyReprice: vi.fn(),
  },
}))

vi.mock('@/utils/notify', () => ({
  notifyError: vi.fn(),
  notifySuccess: vi.fn(),
}))

vi.mock('@/components/ui/dialog', () => ({
  Dialog: defineComponent({
    props: ['open'],
    setup(props, { slots }) {
      return () => (props.open ? h('div', { 'data-testid': 'mock-dialog' }, slots.default?.()) : null)
    },
  }),
  DialogScrollContent: defineComponent({
    setup(_, { attrs, slots }) {
      return () => h('div', attrs, slots.default?.())
    },
  }),
  DialogHeader: defineComponent({
    setup(_, { slots }) {
      return () => h('div', slots.default?.())
    },
  }),
  DialogTitle: defineComponent({
    setup(_, { slots }) {
      return () => h('h2', slots.default?.())
    },
  }),
  DialogFooter: defineComponent({
    setup(_, { slots }) {
      return () => h('div', slots.default?.())
    },
  }),
}))

vi.mock('@/components/ui/tabs', () => {
  const pass = defineComponent({
    setup(_, { slots }) {
      return () => h('div', slots.default?.())
    },
  })
  return { Tabs: pass, TabsList: pass, TabsTrigger: pass, TabsContent: pass }
})

vi.mock('@/components/ui/select', () => {
  const Select = defineComponent({
    props: ['modelValue'],
    emits: ['update:modelValue'],
    setup(props, { emit, slots }) {
      return () =>
        h(
          'div',
          {
            'data-mock-select': 'true',
            'data-model-value': String(props.modelValue ?? ''),
          },
          [
            h('select', {
              value: String(props.modelValue ?? ''),
              onChange: (event: Event) => {
                emit('update:modelValue', (event.target as HTMLSelectElement).value)
              },
            }),
            slots.default?.(),
          ],
        )
    },
  })
  const SelectTrigger = defineComponent({
    setup(_, { attrs, slots }) {
      return () => h('div', attrs, slots.default?.())
    },
  })
  const SelectValue = defineComponent({
    setup(_, { slots }) {
      return () => h('span', slots.default?.())
    },
  })
  const SelectContent = defineComponent({
    setup(_, { slots }) {
      return () => h('div', slots.default?.())
    },
  })
  const SelectItem = defineComponent({
    props: ['value'],
    setup(props, { slots }) {
      return () => h('option', { value: props.value }, slots.default?.())
    },
  })
  return { Select, SelectTrigger, SelectValue, SelectContent, SelectItem }
})

let app: App | undefined
let root: HTMLDivElement

const makeLine = (overrides: Partial<StaticIPProductLine> & { id: number; code: string }): StaticIPProductLine => ({
  local_product_id: overrides.id + 100,
  proxy_category: 'residential',
  name: { 'zh-CN': `产品线 ${overrides.id}`, 'zh-TW': `產品線 ${overrides.id}`, 'en-US': `Line ${overrides.id}` },
  description: {},
  capability_contract: {},
  status: 'active',
  sort_order: overrides.id,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  ...overrides,
})

const mountWithLines = async (items: StaticIPProductLine[]) => {
  vi.mocked(staticIpSupplyAPI.listProductLines).mockResolvedValue({ data: { data: items } } as never)
  vi.mocked(staticIpSupplyAPI.createProductLine).mockResolvedValue({ data: { data: {} } } as never)
  vi.mocked(staticIpSupplyAPI.updateProductLine).mockResolvedValue({ data: { data: {} } } as never)
  vi.mocked(staticIpSupplyAPI.getHotCountries).mockResolvedValue({
    data: { data: { countries: [], catalog_countries: [] } },
  } as never)
  vi.mocked(staticIpSupplyAPI.listConnections).mockResolvedValue({ data: { data: [] } } as never)
  vi.mocked(staticIpSupplyAPI.listRoutes).mockResolvedValue({
    data: { data: [], pagination: { page: 1, page_size: 20, total: 0, total_page: 1 } },
  } as never)
  vi.mocked(staticIpSupplyAPI.listRenewPlans).mockResolvedValue({
    data: { data: [], pagination: { page: 1, page_size: 20, total: 0, total_page: 1 } },
  } as never)

  root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp(StaticIPSupply)
  app.mount(root)
  await vi.waitFor(() => expect(staticIpSupplyAPI.listProductLines).toHaveBeenCalled())
  await nextTick()
  await nextTick()
}

const setSelectValue = async (triggerSelector: string, value: string) => {
  const trigger = root.querySelector(triggerSelector)
  const wrapper = trigger?.closest('[data-mock-select]')
  const select = wrapper?.querySelector('select') as HTMLSelectElement | null
  expect(select).not.toBeNull()
  const opt = document.createElement('option')
  opt.value = value
  opt.textContent = value
  select!.appendChild(opt)
  select!.value = value
  select!.dispatchEvent(new Event('change', { bubbles: true }))
  await nextTick()
}

const setInputValue = async (selector: string, value: string) => {
  const input = root.querySelector(selector) as HTMLInputElement | null
  expect(input).not.toBeNull()
  input!.value = value
  input!.dispatchEvent(new Event('input', { bubbles: true }))
  await nextTick()
}

beforeEach(() => {
  vi.clearAllMocks()
})

afterEach(() => {
  app?.unmount()
  app = undefined
  root?.remove()
})

describe('static IP product line affiliate rate helpers', () => {
  it('parses tri-state backend values and resolves submit payloads accurately', () => {
    expect(parseStaticIPAffiliateRate(null)).toBeNull()
    expect(parseStaticIPAffiliateRate(undefined)).toBeNull()
    expect(parseStaticIPAffiliateRate('')).toBeNull()
    expect(parseStaticIPAffiliateRate('0.00')).toBe(0)
    expect(parseStaticIPAffiliateRate(0)).toBe(0)
    expect(parseStaticIPAffiliateRate('12.50')).toBe(12.5)

    expect(resolveStaticIPAffiliateMode(null)).toBe('inherit')
    expect(resolveStaticIPAffiliateMode('0.00')).toBe('disabled')
    expect(resolveStaticIPAffiliateMode('12.50')).toBe('custom')

    expect(resolveStaticIPAffiliateRatePayload('inherit', '15')).toEqual({ ok: true, value: null })
    expect(resolveStaticIPAffiliateRatePayload('disabled', '15')).toEqual({ ok: true, value: 0 })
    expect(resolveStaticIPAffiliateRatePayload('custom', '12.5')).toEqual({ ok: true, value: 12.5 })
    expect(resolveStaticIPAffiliateRatePayload('custom', '0.01')).toEqual({ ok: true, value: 0.01 })
    expect(resolveStaticIPAffiliateRatePayload('custom', '100')).toEqual({ ok: true, value: 100 })
    expect(resolveStaticIPAffiliateRatePayload('custom', '')).toEqual({ ok: false })
    expect(resolveStaticIPAffiliateRatePayload('custom', '0')).toEqual({ ok: false })
    expect(resolveStaticIPAffiliateRatePayload('custom', '-2')).toEqual({ ok: false })
    expect(resolveStaticIPAffiliateRatePayload('custom', '100.01')).toEqual({ ok: false })
  })
})

describe('StaticIPSupply product lines affiliate UI', () => {
  it('renders tri-state affiliate commission badges in the product lines table', async () => {
    await mountWithLines([
      makeLine({ id: 1, code: 'res_inherit', affiliate_rate_percent: null }),
      makeLine({ id: 2, code: 'res_disabled', affiliate_rate_percent: '0.00' }),
      makeLine({ id: 3, code: 'res_custom', affiliate_rate_percent: '12.50' }),
    ])

    const headers = [...root.querySelectorAll('[data-testid="product-lines-table"] thead th')].map((el) =>
      el.textContent?.trim(),
    )
    expect(headers).toContain('staticIpSupply.lines.columns.affiliate')

    expect(root.querySelector('[data-testid="line-affiliate-badge-1"]')?.textContent?.trim()).toBe(
      'staticIpSupply.lines.affiliate.inherit',
    )
    expect(root.querySelector('[data-testid="line-affiliate-badge-2"]')?.textContent?.trim()).toBe(
      'staticIpSupply.lines.affiliate.disabled',
    )
    expect(root.querySelector('[data-testid="line-affiliate-badge-3"]')?.textContent?.trim()).toBe(
      'staticIpSupply.lines.affiliate.custom(rate=12.5)',
    )
  })

  it('defaults new product line to inherit and submits affiliate_rate_percent: null', async () => {
    await mountWithLines([])

    const createBtn = root.querySelector('[data-testid="create-line-btn"]') as HTMLButtonElement | null
    expect(createBtn).not.toBeNull()
    createBtn!.click()
    await nextTick()

    const modeWrapper = root
      .querySelector('[data-testid="line-affiliate-mode-select"]')
      ?.closest('[data-mock-select]')
    expect(modeWrapper?.getAttribute('data-model-value')).toBe('inherit')
    expect(root.querySelector('[data-testid="line-affiliate-rate-input"]')).toBeNull()

    await setInputValue('[data-testid="line-code-input"]', 'res_new')
    await setInputValue('[data-testid="line-name-zh-cn-input"]', '新建住宅')

    const form = root.querySelector('[data-testid="product-line-dialog"] form') as HTMLFormElement
    form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await vi.waitFor(() => expect(staticIpSupplyAPI.createProductLine).toHaveBeenCalledTimes(1))

    expect(staticIpSupplyAPI.createProductLine).toHaveBeenCalledWith(
      expect.objectContaining({
        code: 'res_new',
        affiliate_rate_percent: null,
      }),
    )
  })

  it('validates custom affiliate rate with accessible feedback and submits disabled/custom updates', async () => {
    await mountWithLines([
      makeLine({ id: 7, code: 'res_custom', affiliate_rate_percent: '12.50' }),
    ])

    const editBtn = root.querySelector('[data-testid="edit-line-btn-7"]') as HTMLButtonElement | null
    expect(editBtn).not.toBeNull()
    editBtn!.click()
    await nextTick()

    const modeWrapper = root
      .querySelector('[data-testid="line-affiliate-mode-select"]')
      ?.closest('[data-mock-select]')
    expect(modeWrapper?.getAttribute('data-model-value')).toBe('custom')
    const rateInput = root.querySelector('[data-testid="line-affiliate-rate-input"]') as HTMLInputElement | null
    expect(rateInput?.value).toBe('12.5')

    await setInputValue('[data-testid="line-affiliate-rate-input"]', '0')
    const form = root.querySelector('[data-testid="product-line-dialog"] form') as HTMLFormElement
    form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await nextTick()

    expect(staticIpSupplyAPI.updateProductLine).not.toHaveBeenCalled()
    expect(notifyError).toHaveBeenCalledWith('staticIpSupply.messages.invalidAffiliateRate')
    expect(rateInput?.getAttribute('aria-invalid')).toBe('true')
    const errorEl = root.querySelector('[data-testid="line-affiliate-rate-error"]')
    expect(errorEl?.getAttribute('role')).toBe('alert')
    expect(document.activeElement).toBe(rateInput)

    await setInputValue('[data-testid="line-affiliate-rate-input"]', '18.75')
    expect(root.querySelector('[data-testid="line-affiliate-rate-error"]')).toBeNull()
    expect(rateInput?.getAttribute('aria-invalid')).toBeNull()

    form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await vi.waitFor(() => expect(staticIpSupplyAPI.updateProductLine).toHaveBeenCalledTimes(1))
    expect(staticIpSupplyAPI.updateProductLine).toHaveBeenLastCalledWith(
      7,
      expect.objectContaining({ affiliate_rate_percent: 18.75 }),
    )

    editBtn!.click()
    await nextTick()
    await setSelectValue('[data-testid="line-affiliate-mode-select"]', 'disabled')
    const nextForm = root.querySelector('[data-testid="product-line-dialog"] form') as HTMLFormElement
    nextForm.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await vi.waitFor(() => expect(staticIpSupplyAPI.updateProductLine).toHaveBeenCalledTimes(2))
    expect(staticIpSupplyAPI.updateProductLine).toHaveBeenLastCalledWith(
      7,
      expect.objectContaining({ affiliate_rate_percent: 0 }),
    )
  })

  it('syncs structured capability_contract form with collapsible advanced JSON while preserving unknown keys', async () => {
    await mountWithLines([
      makeLine({
        id: 9,
        code: 'res_high_bw',
        capability_contract: {
          native_type: 1,
          custom_note: 'keep-unknown',
          service_tier: 'dedicated',
          badge_text: { 'zh-CN': '高速推荐', 'en-US': 'High Speed' },
          badge_style: 'primary',
          high_bandwidth: true,
          protocols: ['HTTP', 'SOCKS5'],
          supports_change_password: true,
        },
      }),
    ])

    const editBtn = root.querySelector('[data-testid="edit-line-btn-9"]') as HTMLButtonElement
    editBtn.click()
    await nextTick()

    expect(root.querySelector('[data-testid="line-capability-structured-form"]')).not.toBeNull()
    expect(root.querySelector('[data-testid="line-capability-json-input"]')).toBeNull()
    expect(root.querySelector<HTMLInputElement>('[data-testid="line-cap-badge-zh-cn"]')?.value).toBe('高速推荐')
    expect(root.querySelector<HTMLInputElement>('[data-testid="line-cap-protocol-HTTP"]')?.checked).toBe(true)
    expect(root.querySelector<HTMLInputElement>('[data-testid="line-cap-protocol-HTTPS"]')?.checked).toBe(false)

    await setInputValue('[data-testid="line-cap-bw-label-zh-cn"]', '高速带宽 · 不限速')
    const httpsBox = root.querySelector<HTMLInputElement>('[data-testid="line-cap-protocol-HTTPS"]')!
    httpsBox.click()
    await nextTick()

    const toggleBtn = root.querySelector<HTMLButtonElement>('[data-testid="line-capability-json-toggle"]')!
    toggleBtn.click()
    await nextTick()

    const textarea = root.querySelector<HTMLTextAreaElement>('[data-testid="line-capability-json-input"]')!
    expect(textarea).not.toBeNull()
    const syncedFromForm = JSON.parse(textarea.value)
    expect(syncedFromForm).toMatchObject({
      native_type: 1,
      custom_note: 'keep-unknown',
      service_tier: 'dedicated',
      bandwidth_label: { 'zh-CN': '高速带宽 · 不限速' },
      protocols: ['HTTP', 'HTTPS', 'SOCKS5'],
      high_bandwidth: true,
    })

    textarea.value = JSON.stringify({
      ...syncedFromForm,
      service_tier: 'premium',
      extra_custom: 42,
    })
    textarea.dispatchEvent(new Event('input', { bubbles: true }))
    await nextTick()

    const tierWrapper = root.querySelector('[data-testid="line-cap-service-tier"]')?.closest('[data-mock-select]')
    expect(tierWrapper?.getAttribute('data-model-value')).toBe('premium')

    const form = root.querySelector('[data-testid="product-line-dialog"] form') as HTMLFormElement
    form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await vi.waitFor(() => expect(staticIpSupplyAPI.updateProductLine).toHaveBeenCalledTimes(1))
    expect(staticIpSupplyAPI.updateProductLine).toHaveBeenCalledWith(
      9,
      expect.objectContaining({
        capability_contract: expect.objectContaining({
          native_type: 1,
          custom_note: 'keep-unknown',
          extra_custom: 42,
          service_tier: 'premium',
          bandwidth_label: { 'zh-CN': '高速带宽 · 不限速' },
          protocols: ['HTTP', 'HTTPS', 'SOCKS5'],
        }),
      }),
    )
  })

  it('displays Proxy-Cheap sync scope summary and latency tip in the offer sync dialog', async () => {
    vi.mocked(staticIpSupplyAPI.listProductLines).mockResolvedValue({ data: { data: [] } } as never)
    vi.mocked(staticIpSupplyAPI.getHotCountries).mockResolvedValue({
      data: { data: { countries: [], catalog_countries: [] } },
    } as never)
    vi.mocked(staticIpSupplyAPI.listConnections).mockResolvedValue({
      data: {
        data: [
          {
            id: 77,
            name: 'Proxy-Cheap US',
            protocol: 'proxy-cheap',
            is_active: true,
            extra_config: {
              proxy_cheap: {
                services: [
                  { service_id: 'static-residential-ipv4', plan_id: 'standard' },
                  { service_id: 'dedicated-mobile', plan_id: 'dedicated' },
                ],
                countries: ['US', 'GB'],
                location_granularity: 'city',
                city_countries: ['US'],
                periods_months: [1, 3],
                coupon_code: 'VIP10',
              },
            },
          },
        ],
      },
    } as never)
    vi.mocked(staticIpSupplyAPI.listRoutes).mockResolvedValue({
      data: { data: [], pagination: { page: 1, page_size: 20, total: 0, total_page: 1 } },
    } as never)
    vi.mocked(staticIpSupplyAPI.listRenewPlans).mockResolvedValue({
      data: { data: [], pagination: { page: 1, page_size: 20, total: 0, total_page: 1 } },
    } as never)

    root = document.createElement('div')
    document.body.appendChild(root)
    app = createApp(StaticIPSupply)
    app.mount(root)
    await vi.waitFor(() => expect(staticIpSupplyAPI.listConnections).toHaveBeenCalled())
    await nextTick()
    await nextTick()

    const syncBtn = root.querySelector<HTMLButtonElement>('[data-testid="open-sync-offers-btn"]')!
    syncBtn.click()
    await nextTick()

    const summary = root.querySelector('[data-testid="sync-proxy-cheap-summary"]')
    expect(summary).not.toBeNull()
    expect(summary?.textContent).toContain('staticIpSupply.syncDialog.proxyCheapScopeServices(count=2)')
    expect(summary?.textContent).toContain('美国 (US), 英国 (GB)')
    expect(summary?.textContent).toContain('proxyCheapScopeGranularityCity(countries=美国 (US))')
    expect(summary?.textContent).toContain('1 / 3')
    expect(summary?.textContent).toContain('VIP10')
    expect(summary?.textContent).toContain('staticIpSupply.syncDialog.proxyCheapLatencyTip')
  })
})
