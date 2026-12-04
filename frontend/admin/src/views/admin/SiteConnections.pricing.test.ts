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
    props: ['modelValue'],
    emits: ['update:modelValue'],
    setup(props, { emit, slots }) {
      return () =>
        h('div', { 'data-select-value': props.modelValue }, [
          h(
            'select',
            {
              value: props.modelValue,
              onChange: (event: Event) =>
                emit('update:modelValue', (event.target as HTMLSelectElement).value),
            },
            [
              h('option', { value: 'dujiao-next' }, 'dujiao-next'),
              h('option', { value: 'ipdeep' }, 'ipdeep'),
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
})
