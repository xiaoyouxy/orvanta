import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, defineComponent, h, nextTick, type App } from 'vue'
import SiteConnections from './SiteConnections.vue'
import { adminAPI } from '@/api/admin'

vi.mock('vue-router', () => ({
  RouterLink: defineComponent({
    props: ['to'],
    setup(_, { slots }) {
      return () => h('a', slots.default?.())
    },
  }),
}))

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) =>
        params ? `${key}:${JSON.stringify(params)}` : key,
    }),
  }
})

vi.mock('@/stores/auth', () => ({
  useAdminAuthStore: () => ({
    hasPermission: () => true,
  }),
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    getSiteConnections: vi.fn(),
    getPublicConfig: vi.fn(),
    createSiteConnection: vi.fn(),
    updateSiteConnection: vi.fn(),
    deleteSiteConnection: vi.fn(),
    pingSiteConnection: vi.fn(),
    updateSiteConnectionStatus: vi.fn(),
    reapplyConnectionMarkup: vi.fn(),
    getUpstreamCategories: vi.fn(),
  },
}))

vi.mock('@/utils/notify', () => ({
  notifyError: vi.fn(),
  notifySuccess: vi.fn(),
}))

vi.mock('@/utils/confirm', () => ({
  confirmAction: vi.fn(),
}))

vi.mock('@/components/ui/dialog', () => ({
  Dialog: defineComponent({
    props: ['open'],
    setup(props, { slots }) {
      return () => (props.open ? h('div', { 'data-testid': 'mock-dialog' }, slots.default?.()) : null)
    },
  }),
  DialogScrollContent: defineComponent({
    setup(_, { slots }) {
      return () => h('div', slots.default?.())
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
}))

vi.mock('@/components/ui/select', () => ({
  Select: defineComponent({
    props: ['modelValue', 'disabled'],
    emits: ['update:modelValue'],
    setup(props, { emit, slots }) {
      return () =>
        h('div', { 'data-select-value': props.modelValue }, [
          h(
            'select',
            {
              value: props.modelValue,
              disabled: Boolean(props.disabled),
              onChange: (event: Event) =>
                emit('update:modelValue', (event.target as HTMLSelectElement).value),
            },
            [
              h('option', { value: 'dujiao-next' }, 'dujiao-next'),
              h('option', { value: 'ipdeep' }, 'ipdeep'),
              h('option', { value: 'proxy-cheap' }, 'proxy-cheap'),
              h('option', { value: 'country' }, 'country'),
              h('option', { value: 'city' }, 'city'),
              h('option', { value: 'none' }, 'none'),
              h('option', { value: 'ceil_int' }, 'ceil_int'),
              h('option', { value: 'ceil_tenth' }, 'ceil_tenth'),
              h('option', { value: 'false' }, 'false'),
              h('option', { value: 'true' }, 'true'),
            ],
          ),
          slots.default?.(),
        ])
    },
  }),
  SelectTrigger: defineComponent({
    setup(_, { slots }) {
      return () => h('div', slots.default?.())
    },
  }),
  SelectValue: defineComponent({
    setup() {
      return () => null
    },
  }),
  SelectContent: defineComponent({
    setup() {
      return () => null
    },
  }),
  SelectItem: defineComponent({
    setup() {
      return () => null
    },
  }),
}))

let app: App | undefined
let root: HTMLDivElement

const setInput = async (selector: string, value: string) => {
  const input = root.querySelector<HTMLInputElement>(selector)
  expect(input, `missing input ${selector}`).not.toBeNull()
  input!.value = value
  input!.dispatchEvent(new Event('input', { bubbles: true }))
  await nextTick()
  return input!
}

const mountView = async (connections: Record<string, unknown>[] = []) => {
  vi.mocked(adminAPI.getSiteConnections).mockResolvedValue({
    data: {
      data: connections,
      pagination: { page: 1, page_size: 20, total: connections.length, total_page: 1 },
    },
  } as never)
  vi.mocked(adminAPI.getPublicConfig).mockResolvedValue({
    data: { data: { currency: 'CNY' } },
  } as never)
  root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp(SiteConnections)
  app.mount(root)
  await vi.waitFor(() => expect(adminAPI.getSiteConnections).toHaveBeenCalled())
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

describe('SiteConnections static IP pricing policy form', () => {
  it('pre-fills min_profit_per_30d=20 on new ipdeep connections, controls zero-markup warning, validates presets/discounts, and submits payload', async () => {
    vi.mocked(adminAPI.createSiteConnection).mockResolvedValue({ data: { data: { id: 99 } } } as never)
    await mountView()

    const createBtn = [...root.querySelectorAll('button')].find((btn) =>
      btn.textContent?.includes('siteConnections.createButton'),
    )!
    createBtn.click()
    await nextTick()

    const protocolSelect = root.querySelector<HTMLSelectElement>('select')!
    protocolSelect.value = 'ipdeep'
    protocolSelect.dispatchEvent(new Event('change', { bubbles: true }))
    await nextTick()

    const minProfitInput = root.querySelector<HTMLInputElement>('[data-testid="pricing-min-profit-30d-input"]')!
    expect(minProfitInput).not.toBeNull()
    expect(minProfitInput.type).toBe('text')
    expect(minProfitInput.getAttribute('inputmode')).toBe('decimal')
    expect(minProfitInput.value).toBe('20')

    expect(root.querySelector('[data-testid="ipdeep-zero-markup-warning"]')).toBeNull()

    await setInput('[data-testid="pricing-min-profit-30d-input"]', '')
    expect(root.querySelector('[data-testid="ipdeep-zero-markup-warning"]')).not.toBeNull()

    await setInput('[data-testid="pricing-min-profit-30d-input"]', '25.5')
    expect(root.querySelector('[data-testid="ipdeep-zero-markup-warning"]')).toBeNull()

    const preset60 = root.querySelector<HTMLButtonElement>('[data-testid="preset-duration-discount-60"]')!
    const preset360 = root.querySelector<HTMLButtonElement>('[data-testid="preset-duration-discount-360"]')!
    expect(preset60.type).toBe('button')
    preset60.click()
    await nextTick()
    expect(preset60.disabled).toBe(true)
    preset360.click()
    await nextTick()

    expect(root.querySelector<HTMLInputElement>('[data-testid="pricing-discount-days-0"]')?.value).toBe('60')
    expect(root.querySelector<HTMLInputElement>('[data-testid="pricing-discount-rate-0"]')?.value).toBe('95')
    expect(root.querySelector<HTMLInputElement>('[data-testid="pricing-discount-days-1"]')?.value).toBe('360')
    expect(root.querySelector<HTMLInputElement>('[data-testid="pricing-discount-rate-1"]')?.value).toBe('85')

    await setInput('#conn-name', 'IPDeep Prod')
    await setInput('#conn-api-key', 'key-1')
    await setInput('#conn-api-secret', 'sec-1')
    await setInput('[data-testid="conn-exchange-rate-input"]', '7.2')

    await setInput('[data-testid="pricing-discount-rate-1"]', '120')
    root.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true, bubbles: true }))
    await nextTick()
    expect(adminAPI.createSiteConnection).not.toHaveBeenCalled()
    expect(root.querySelector('[data-testid="pricing-discount-rate-1"]')?.getAttribute('aria-invalid')).toBe('true')

    await setInput('[data-testid="pricing-discount-rate-1"]', '85')
    root.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true, bubbles: true }))
    await vi.waitFor(() => expect(adminAPI.createSiteConnection).toHaveBeenCalledTimes(1))

    expect(adminAPI.createSiteConnection).toHaveBeenCalledWith(
      expect.objectContaining({
        protocol: 'ipdeep',
        extra_config: {
          static_ip_pricing: {
            min_profit_per_30d: 25.5,
            duration_discounts: { '60': 95, '360': 85 },
          },
        },
      }),
    )
  })

  it('preserves unset min_profit_per_30d when editing an existing ipdeep connection and loads saved policy values', async () => {
    await mountView([
      {
        id: 11,
        name: 'Legacy IPDeep',
        protocol: 'ipdeep',
        base_url: 'https://openapi.ipdeep.com',
        api_key: 'k1',
        exchange_rate: 7.2,
        price_markup_percent: 0,
        price_rounding_mode: 'none',
        status: 'active',
        is_active: true,
        extra_config: {},
      },
      {
        id: 12,
        name: 'Configured IPDeep',
        protocol: 'ipdeep',
        base_url: 'https://openapi.ipdeep.com',
        api_key: 'k2',
        exchange_rate: 7.2,
        price_markup_percent: 0,
        price_rounding_mode: 'ceil_int',
        status: 'active',
        is_active: true,
        extra_config: {
          static_ip_pricing: {
            min_profit_per_30d: 30,
            duration_discounts: { '180': 90, '365': 85 },
          },
        },
      },
    ])

    root.querySelector<HTMLButtonElement>('[data-testid="edit-connection-btn-11"]')!.click()
    await nextTick()
    expect(root.querySelector<HTMLInputElement>('[data-testid="pricing-min-profit-30d-input"]')?.value).toBe('')
    expect(root.querySelector('[data-testid="ipdeep-zero-markup-warning"]')).not.toBeNull()

    root.querySelector<HTMLButtonElement>('[data-testid="edit-connection-btn-12"]')!.click()
    await nextTick()
    expect(root.querySelector<HTMLInputElement>('[data-testid="pricing-min-profit-30d-input"]')?.value).toBe('30')
    expect(root.querySelector('[data-testid="ipdeep-zero-markup-warning"]')).toBeNull()
    expect(root.querySelector<HTMLInputElement>('[data-testid="pricing-discount-days-0"]')?.value).toBe('180')
    expect(root.querySelector<HTMLInputElement>('[data-testid="pricing-discount-rate-0"]')?.value).toBe('90')
    expect(root.querySelector<HTMLInputElement>('[data-testid="pricing-discount-days-1"]')?.value).toBe('365')
    expect(root.querySelector<HTMLInputElement>('[data-testid="pricing-discount-rate-1"]')?.value).toBe('85')
  })

  it('auto-switches default base_url from ipdeep to proxy-cheap, configures sync scope, and locks protocol on edit preserving unknown extra_config keys', async () => {
    vi.mocked(adminAPI.createSiteConnection).mockResolvedValue({ data: { data: { id: 101 } } } as never)
    vi.mocked(adminAPI.updateSiteConnection).mockResolvedValue({ data: { data: { id: 21 } } } as never)

    await mountView([
      {
        id: 21,
        name: 'Existing Proxy-Cheap',
        protocol: 'proxy-cheap',
        base_url: 'https://api.proxy-cheap.com',
        api_key: 'pc-key',
        exchange_rate: 7.25,
        price_markup_percent: 30,
        price_rounding_mode: 'ceil_int',
        status: 'active',
        is_active: true,
        extra_config: {
          custom_preserved_flag: 'keep-me',
          static_ip_pricing: { min_profit_per_30d: 18 },
          proxy_cheap: {
            services: [
              { service_id: 'static-residential-ipv4', plan_id: 'standard' },
              { service_id: 'dedicated-mobile', plan_id: 'premium' },
            ],
            countries: ['US', 'GB'],
            location_granularity: 'city',
            city_countries: ['US'],
            periods_months: [1, 3],
            coupon_code: 'SAVE10',
          },
        },
      },
    ])

    const createBtn = [...root.querySelectorAll('button')].find((btn) =>
      btn.textContent?.includes('siteConnections.createButton'),
    )!
    createBtn.click()
    await nextTick()

    const protocolSelect = root.querySelector<HTMLSelectElement>('[data-testid="mock-dialog"] select')!
    expect(protocolSelect.disabled).toBe(false)

    protocolSelect.value = 'ipdeep'
    protocolSelect.dispatchEvent(new Event('change', { bubbles: true }))
    await nextTick()
    expect(root.querySelector<HTMLInputElement>('#conn-base-url')?.value).toBe('https://openapi.ipdeep.com')

    protocolSelect.value = 'proxy-cheap'
    protocolSelect.dispatchEvent(new Event('change', { bubbles: true }))
    await nextTick()
    expect(root.querySelector<HTMLInputElement>('#conn-base-url')?.value).toBe('https://api.proxy-cheap.com')
    expect(root.querySelector('[data-testid="proxy-cheap-api-key-hint"]')).not.toBeNull()
    expect(root.querySelector('[data-testid="proxy-cheap-sync-section"]')).not.toBeNull()
    expect(root.querySelector('#conn-callback-url')).toBeNull()

    const mobilePrem = root.querySelector<HTMLInputElement>('[data-testid="proxy-cheap-service-dedicated-mobile-premium"]')!
    mobilePrem.click()
    await nextTick()
    await setInput('[data-testid="proxy-cheap-countries-input"]', 'us, de')
    await setInput('[data-testid="proxy-cheap-coupon-input"]', 'PROMO5')

    await setInput('#conn-name', 'Proxy-Cheap Prod')
    await setInput('#conn-api-key', 'key-pc')
    await setInput('#conn-api-secret', 'sec-pc')
    await setInput('[data-testid="conn-exchange-rate-input"]', '7.3')

    root.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true, bubbles: true }))
    await vi.waitFor(() => expect(adminAPI.createSiteConnection).toHaveBeenCalledTimes(1))
    expect(adminAPI.createSiteConnection).toHaveBeenCalledWith(
      expect.objectContaining({
        protocol: 'proxy-cheap',
        base_url: 'https://api.proxy-cheap.com',
        callback_url: '',
        auto_sync_price: false,
        extra_config: {
          static_ip_pricing: { min_profit_per_30d: 20 },
          proxy_cheap: {
            services: [
              { service_id: 'static-residential-ipv4', plan_id: 'standard' },
              { service_id: 'dedicated-mobile', plan_id: 'premium' },
            ],
            countries: ['US', 'DE'],
            location_granularity: 'country',
            periods_months: [1, 2, 3],
            coupon_code: 'PROMO5',
          },
        },
      }),
    )

    root.querySelector<HTMLButtonElement>('[data-testid="edit-connection-btn-21"]')!.click()
    await nextTick()

    const editProtocolSelect = root.querySelector<HTMLSelectElement>('[data-testid="mock-dialog"] select')!
    expect(editProtocolSelect.disabled).toBe(true)
    expect(root.querySelector('[data-testid="conn-protocol-locked-hint"]')).not.toBeNull()
    expect(root.querySelector<HTMLInputElement>('[data-testid="proxy-cheap-countries-input"]')?.value).toBe('US, GB')
    expect(root.querySelector<HTMLInputElement>('[data-testid="proxy-cheap-city-countries-input"]')?.value).toBe('US')
    expect(root.querySelector<HTMLInputElement>('[data-testid="proxy-cheap-coupon-input"]')?.value).toBe('SAVE10')

    root.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true, bubbles: true }))
    await vi.waitFor(() => expect(adminAPI.updateSiteConnection).toHaveBeenCalledTimes(1))
    expect(adminAPI.updateSiteConnection).toHaveBeenCalledWith(
      21,
      expect.objectContaining({
        protocol: 'proxy-cheap',
        extra_config: {
          custom_preserved_flag: 'keep-me',
          static_ip_pricing: { min_profit_per_30d: 18 },
          proxy_cheap: {
            services: [
              { service_id: 'static-residential-ipv4', plan_id: 'standard' },
              { service_id: 'dedicated-mobile', plan_id: 'premium' },
            ],
            countries: ['US', 'GB'],
            location_granularity: 'city',
            city_countries: ['US'],
            periods_months: [1, 3],
            coupon_code: 'SAVE10',
          },
        },
      }),
    )
  })
})
