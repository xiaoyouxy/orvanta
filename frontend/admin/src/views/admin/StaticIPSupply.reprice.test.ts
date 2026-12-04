import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, defineComponent, h, nextTick, ref, type App } from 'vue'
import StaticIPSupply from './StaticIPSupply.vue'
import { staticIpSupplyAPI, type StaticIPRepricePreviewResult } from '@/api/staticIpSupply'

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

const mountSupply = async (preview: StaticIPRepricePreviewResult) => {
  vi.mocked(staticIpSupplyAPI.listProductLines).mockResolvedValue({ data: { data: [] } } as never)
  vi.mocked(staticIpSupplyAPI.getHotCountries).mockResolvedValue({ data: { data: { countries: [], catalog_countries: [] } } } as never)
  vi.mocked(staticIpSupplyAPI.listConnections).mockResolvedValue({
    data: {
      data: [
        { id: 5, name: 'IPDeep Main', protocol: 'ipdeep', is_active: true },
      ],
    },
  } as never)
  vi.mocked(staticIpSupplyAPI.listRoutes).mockResolvedValue({ data: { data: [], pagination: { page: 1, page_size: 20, total: 0, total_page: 1 } } } as never)
  vi.mocked(staticIpSupplyAPI.listRenewPlans).mockResolvedValue({ data: { data: [], pagination: { page: 1, page_size: 20, total: 0, total_page: 1 } } } as never)
  vi.mocked(staticIpSupplyAPI.previewReprice).mockResolvedValue({ data: { data: preview } } as never)

  root = document.createElement('div')
  document.body.appendChild(root)
  app = createApp(StaticIPSupply)
  app.mount(root)
  await vi.waitFor(() => expect(staticIpSupplyAPI.listConnections).toHaveBeenCalled())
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

describe('StaticIPSupply reprice preview policy display', () => {
  it('renders min_profit_per_30d, duration_discounts, profit_per_30d, discount badge, and margin warning cue', async () => {
    const preview: StaticIPRepricePreviewResult = {
      connection_id: 5,
      connection_name: 'IPDeep Main',
      exchange_rate: '7.2',
      price_markup_percent: '20',
      price_rounding_mode: 'none',
      min_margin_percent: '15',
      min_profit_per_30d: '20.00',
      duration_discounts: { '360': '85.00', '60': '95' },
      summary: {
        total_routes: 3,
        primary_item_count: 2,
        primary_price_changed: 2,
        renew_plan_count: 0,
        renew_plan_price_changed: 0,
        backup_margin_item_count: 1,
        margin_warning_count: 1,
        negative_margin_count: 0,
        will_pause_count: 0,
      },
      primary_items: [
        {
          route_id: 101,
          local_sku_id: 1,
          local_product_id: 1,
          product_line_id: 1,
          product_line_code: 'isp',
          sku_code: 'US-LAX-10M-360D',
          duration_days: 360,
          renew_spec_key: 'isp:US:LAX:10m',
          priority: 1,
          upstream_price: '30.00',
          upstream_currency: 'USD',
          local_cost: '216.00',
          old_local_price: '450.00',
          new_local_price: '424.32',
          price_changed: true,
          margin_amount: '208.32',
          margin_percent: '49.10',
          profit_per_30d: '17.36',
          discount_rate: '85.00',
          margin_warning: false,
          renew_plans: [],
        },
        {
          route_id: 102,
          local_sku_id: 2,
          local_product_id: 1,
          product_line_id: 1,
          product_line_code: 'isp',
          sku_code: 'US-LAX-10M-30D',
          duration_days: 30,
          renew_spec_key: 'isp:US:LAX:10m',
          priority: 1,
          upstream_price: '3.00',
          upstream_currency: 'USD',
          local_cost: '21.60',
          old_local_price: '30.00',
          new_local_price: '41.60',
          price_changed: true,
          margin_amount: '20.00',
          margin_percent: '48.08',
          profit_per_30d: '20.00',
          discount_rate: '100',
          margin_warning: true,
          renew_plans: [],
        },
      ],
      backup_margin_items: [
        {
          route_id: 201,
          local_sku_id: 1,
          local_product_id: 1,
          product_line_id: 1,
          product_line_code: 'isp',
          sku_code: 'US-LAX-10M-360D',
          duration_days: 360,
          renew_spec_key: 'isp:US:LAX:10m',
          priority: 2,
          route_status: 'active',
          pricing_mode: 'auto',
          impact_type: 'backup_route',
          upstream_price: '32.00',
          upstream_currency: 'USD',
          local_cost: '230.40',
          local_retail_price: '424.32',
          margin_amount: '193.92',
          margin_percent: '45.70',
          profit_per_30d: '16.16',
          margin_warning: false,
          negative_margin: false,
          will_pause: false,
        },
      ],
    }

    await mountSupply(preview)

    const previewBtn = root.querySelector<HTMLButtonElement>('[data-testid="preview-reprice-btn"]')!
    expect(previewBtn).not.toBeNull()
    previewBtn.click()
    await vi.waitFor(() => expect(root.querySelector('[data-testid="reprice-preview-meta"]')).not.toBeNull())

    const metaText = root.querySelector('[data-testid="reprice-preview-meta"]')?.textContent || ''
    expect(metaText).toContain('staticIpSupply.repriceDialog.metaMinProfitPer30d(amount=20.00)')
    expect(metaText).toContain('staticIpSupply.repriceDialog.discountEntry(days=60,rate=95)')
    expect(metaText).toContain('staticIpSupply.repriceDialog.discountEntry(days=360,rate=85)')
    expect(metaText.indexOf('days=60')).toBeLessThan(metaText.indexOf('days=360'))

    const discountBadges = root.querySelectorAll('[data-testid="reprice-primary-discount-badge"]')
    expect(discountBadges).toHaveLength(1)
    expect(discountBadges[0]?.textContent).toContain('staticIpSupply.repriceDialog.discountBadge(rate=85)')

    const primaryProfits = [...root.querySelectorAll('[data-testid="reprice-primary-profit-per-30d"]')].map(
      (el) => el.textContent,
    )
    expect(primaryProfits).toHaveLength(2)
    expect(primaryProfits[0]).toContain('staticIpSupply.repriceDialog.profitPer30d(amount=17.36)')
    expect(primaryProfits[1]).toContain('staticIpSupply.repriceDialog.profitPer30d(amount=20.00)')

    const primaryWarnings = root.querySelectorAll('[data-testid="reprice-primary-margin-warning"]')
    expect(primaryWarnings).toHaveLength(1)
    expect(primaryWarnings[0]?.textContent).toContain('staticIpSupply.repriceDialog.actions.marginWarning')

    const backupProfits = root.querySelectorAll('[data-testid="reprice-backup-profit-per-30d"]')
    expect(backupProfits).toHaveLength(1)
    expect(backupProfits[0]?.textContent).toContain('staticIpSupply.repriceDialog.profitPer30d(amount=16.16)')
  })

  it('omits min_profit_per_30d and duration_discounts meta segments when zero or unset', async () => {
    const preview: StaticIPRepricePreviewResult = {
      connection_id: 5,
      connection_name: 'IPDeep Main',
      exchange_rate: '7.2',
      price_markup_percent: '20',
      price_rounding_mode: 'none',
      min_margin_percent: '15',
      min_profit_per_30d: '0.00',
      summary: {
        total_routes: 0,
        primary_item_count: 0,
        primary_price_changed: 0,
        renew_plan_count: 0,
        renew_plan_price_changed: 0,
        backup_margin_item_count: 0,
        margin_warning_count: 0,
        negative_margin_count: 0,
        will_pause_count: 0,
      },
      primary_items: [],
      backup_margin_items: [],
    }

    await mountSupply(preview)

    const previewBtn = root.querySelector<HTMLButtonElement>('[data-testid="preview-reprice-btn"]')!
    previewBtn.click()
    await vi.waitFor(() => expect(root.querySelector('[data-testid="reprice-preview-meta"]')).not.toBeNull())

    const metaText = root.querySelector('[data-testid="reprice-preview-meta"]')?.textContent || ''
    expect(metaText).not.toContain('metaMinProfitPer30d')
    expect(metaText).not.toContain('metaDurationDiscounts')
  })
})
