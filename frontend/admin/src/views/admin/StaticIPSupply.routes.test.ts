import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, defineComponent, h, nextTick, ref, type App } from 'vue'
import StaticIPSupply from './StaticIPSupply.vue'
import { staticIpSupplyAPI, type StaticIPRouteAdminView } from '@/api/staticIpSupply'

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
  const pass = defineComponent({
    setup(_, { slots }) {
      return () => h('div', slots.default?.())
    },
  })
  return { Select: pass, SelectTrigger: pass, SelectValue: pass, SelectContent: pass, SelectItem: pass }
})

let app: App | undefined
let root: HTMLDivElement

const makeRoute = (overrides: Partial<StaticIPRouteAdminView> & { id: number }): StaticIPRouteAdminView => ({
  local_sku_id: overrides.id,
  connection_id: 5,
  provider_offer_key: `offer-${overrides.id}`,
  renew_spec_key: 'isp:US:LAX:10m',
  provider_spec: {},
  upstream_price: '3.00',
  upstream_currency: 'USD',
  stock_mode: 'live',
  stock_status: 'in_stock',
  stock_quantity: 100,
  priority: 10,
  route_status: 'active',
  consecutive_failures: 0,
  last_failure_code: '',
  product_line_id: 1,
  product_line_code: 'isp',
  local_product_id: 1,
  sku_code: `US-LAX-10M-${overrides.id}`,
  duration_days: 30,
  local_price: '45.00',
  pricing_mode: 'auto',
  connection_name: 'IPDeep Main',
  provider_protocol: 'ipdeep',
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  ...overrides,
})

const mountWithRoutes = async (items: StaticIPRouteAdminView[]) => {
  vi.mocked(staticIpSupplyAPI.listProductLines).mockResolvedValue({ data: { data: [] } } as never)
  vi.mocked(staticIpSupplyAPI.getHotCountries).mockResolvedValue({ data: { data: { countries: [], catalog_countries: [] } } } as never)
  vi.mocked(staticIpSupplyAPI.listConnections).mockResolvedValue({
    data: {
      data: [{ id: 5, name: 'IPDeep Main', protocol: 'ipdeep', is_active: true }],
    },
  } as never)
  vi.mocked(staticIpSupplyAPI.listRoutes).mockResolvedValue({
    data: {
      data: items,
      pagination: { page: 1, page_size: 20, total: items.length, total_page: 1 },
    },
  } as never)
  vi.mocked(staticIpSupplyAPI.listRenewPlans).mockResolvedValue({
    data: {
      data: [],
      pagination: { page: 1, page_size: 20, total: 0, total_page: 1 },
    },
  } as never)

  root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp(StaticIPSupply)
  app.mount(root)
  await vi.waitFor(() => expect(staticIpSupplyAPI.listRoutes).toHaveBeenCalled())
  await nextTick()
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

describe('StaticIPSupply routes table margin display', () => {
  it('renders healthy, margin-warning, negative-margin, and missing-margin routes accurately', async () => {
    const routes: StaticIPRouteAdminView[] = [
      makeRoute({
        id: 1,
        upstream_price: '3.00',
        upstream_currency: 'USD',
        local_cost: '21.60',
        local_price: '45.00',
        margin_amount: '23.40',
        margin_percent: '52.00',
        profit_per_30d: '23.40',
        margin_warning: false,
        negative_margin: false,
      }),
      makeRoute({
        id: 2,
        upstream_price: '4.00',
        upstream_currency: 'USD',
        local_cost: '28.80',
        local_price: '32.00',
        margin_amount: '3.20',
        margin_percent: '10.00',
        profit_per_30d: '3.20',
        margin_warning: true,
        negative_margin: false,
      }),
      makeRoute({
        id: 3,
        upstream_price: '5.00',
        upstream_currency: 'USD',
        local_cost: '36.00',
        local_price: '30.00',
        margin_amount: '-6.00',
        margin_percent: '-20.00',
        profit_per_30d: '-6.00',
        margin_warning: true,
        negative_margin: true,
      }),
      makeRoute({
        id: 4,
        upstream_price: '2.50',
        upstream_currency: 'USD',
        local_price: '25.00',
      }),
    ]

    await mountWithRoutes(routes)

    const headers = [...root.querySelectorAll('[data-testid="routes-table"] thead th')].map((el) => el.textContent?.trim())
    expect(headers).toHaveLength(11)
    expect(headers[4]).toBe('staticIpSupply.routes.columns.localPrice')
    expect(headers[5]).toBe('staticIpSupply.routes.columns.margin')

    const localCost1 = root.querySelector('[data-testid="route-local-cost-1"]')
    expect(localCost1?.textContent?.trim()).toBe('≈ 21.60')
    expect(localCost1?.getAttribute('title')).toBe('staticIpSupply.routes.localCostLabel: 21.60')

    const margin1 = root.querySelector('[data-testid="route-margin-1"]')
    expect(margin1?.textContent).toContain('23.40 (52.00%)')
    expect(root.querySelector('[data-testid="route-profit-per-30d-1"]')?.textContent?.trim()).toBe(
      'staticIpSupply.repriceDialog.profitPer30d(amount=23.40)',
    )
    expect(root.querySelector('[data-testid="route-margin-warning-1"]')).toBeNull()
    expect(root.querySelector('[data-testid="route-negative-margin-1"]')).toBeNull()

    const margin2 = root.querySelector('[data-testid="route-margin-2"]')
    expect(margin2?.textContent).toContain('3.20 (10.00%)')
    expect(root.querySelector('[data-testid="route-margin-warning-2"]')?.textContent).toContain(
      'staticIpSupply.repriceDialog.actions.marginWarning',
    )
    expect(root.querySelector('[data-testid="route-negative-margin-2"]')).toBeNull()

    const margin3 = root.querySelector('[data-testid="route-margin-3"]')
    expect(margin3?.textContent).toContain('-6.00 (-20.00%)')
    expect(margin3?.firstElementChild?.className).toContain('text-destructive')
    expect(root.querySelector('[data-testid="route-profit-per-30d-3"]')?.className).toContain('text-destructive/90')
    const negativeIndicator3 = root.querySelector('[data-testid="route-negative-margin-3"]')
    expect(negativeIndicator3?.textContent).toContain('staticIpSupply.routes.negativeMargin')
    expect(negativeIndicator3?.className).toContain('text-destructive')
    expect(root.querySelector('[data-testid="route-margin-warning-3"]')).toBeNull()

    expect(root.querySelector('[data-testid="route-local-cost-4"]')).toBeNull()
    const margin4 = root.querySelector('[data-testid="route-margin-4"]')
    expect(margin4?.textContent?.trim()).toBe('-')
    expect(root.querySelector('[data-testid="route-profit-per-30d-4"]')).toBeNull()
    expect(root.querySelector('[data-testid="route-margin-warning-4"]')).toBeNull()
    expect(root.querySelector('[data-testid="route-negative-margin-4"]')).toBeNull()
  })

  it('spans all 11 columns in the empty routes row', async () => {
    await mountWithRoutes([])

    const emptyCell = root.querySelector('[data-testid="routes-table"] tbody td')
    expect(emptyCell?.getAttribute('colspan')).toBe('11')
    expect(emptyCell?.textContent?.trim()).toBe('staticIpSupply.routes.empty')
  })

  it('renders exact stock quantity alongside stock status badge only when stock_mode is exact', async () => {
    await mountWithRoutes([
      makeRoute({
        id: 10,
        stock_mode: 'exact',
        stock_status: 'in_stock',
        stock_quantity: 585,
      }),
      makeRoute({
        id: 11,
        stock_mode: 'exact',
        stock_status: 'out_of_stock',
        stock_quantity: 0,
      }),
      makeRoute({
        id: 12,
        stock_mode: 'status',
        stock_status: 'in_stock',
        stock_quantity: 99,
      }),
    ])

    expect(root.querySelector('[data-testid="route-stock-status-badge-10"]')?.textContent?.trim()).toBe(
      'staticIpSupply.routes.stockStatus.in_stock · 585',
    )
    expect(root.querySelector('[data-testid="route-stock-status-badge-11"]')?.textContent?.trim()).toBe(
      'staticIpSupply.routes.stockStatus.out_of_stock · 0',
    )
    expect(root.querySelector('[data-testid="route-stock-status-badge-12"]')?.textContent?.trim()).toBe(
      'staticIpSupply.routes.stockStatus.in_stock',
    )
  })
})
