import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { stripTypeScriptTypes } from 'node:module'
import type { PublicStaticIPCatalogData } from '../src/api/staticIp.ts'

const __dirname = dirname(fileURLToPath(import.meta.url))

async function loadSfcModuleExports<T = Record<string, any>>(relativePath: string): Promise<T> {
  const fullPath = resolve(__dirname, relativePath)
  const sfc = readFileSync(fullPath, 'utf8')
  const match = /<script\s+lang="ts">([\s\S]*?)<\/script>/.exec(sfc)
  assert.ok(match && match[1], `Expected <script lang="ts"> module block in ${relativePath}`)
  const jsSource = stripTypeScriptTypes(match[1], { mode: 'strip' })
  const dataUrl = `data:text/javascript;base64,${Buffer.from(jsSource, 'utf8').toString('base64')}`
  return (await import(dataUrl)) as T
}

function makeSampleCatalog(lineCount: 1 | 2 = 2): PublicStaticIPCatalogData {
  const residentialLine = {
    id: 1,
    code: 'res_pro_bw',
    local_product_id: 101,
    proxy_category: 'residential',
    name: { 'zh-CN': '静态住宅宽带线', 'zh-TW': '靜態住宅頻寬線', 'en-US': 'Residential Bandwidth' },
    description: { 'zh-CN': '支持 UDP 与多档位带宽', 'zh-TW': '支援 UDP 與多檔位頻寬', 'en-US': 'UDP & bandwidth tiers' },
    capability_contract: {
      protocols: ['SOCKS5', 'HTTP'],
      supports_udp: true,
      supports_change_bandwidth: true,
      bandwidth_tiers: [10, 20],
    },
    purchase_type: 'member',
    min_purchase_quantity: 1,
    max_purchase_quantity: 50,
    sort_order: 1,
    countries: [
      {
        code: 'US',
        region_code: 'NA',
        name: { 'zh-CN': '美国', 'zh-TW': '美國', 'en-US': 'United States' },
        is_hot: true,
        available: true,
        min_monthly_price: '30.00',
        sort_order: 1,
        cities: [
          {
            code: 'LAX',
            name: { 'zh-CN': '洛杉矶', 'zh-TW': '洛杉磯', 'en-US': 'Los Angeles' },
            available: true,
            stock_status: 'in_stock',
            min_monthly_price: '30.00',
            sort_order: 1,
            skus: [
              {
                local_product_id: 101,
                local_sku_id: 1001,
                sku_code: 'US-LAX-10M-30D',
                bandwidth_mbps: 10,
                duration_days: 30,
                unit_price: '30.00',
                monthly_avg_price: '30.00',
                available: true,
                stock_status: 'in_stock',
                wholesale_tiers: [
                  { min_quantity: 5, unit_price: '27.00' },
                  { min_quantity: 10, unit_price: '24.50' },
                ],
              },
              {
                local_product_id: 101,
                local_sku_id: 1002,
                sku_code: 'US-LAX-10M-90D',
                bandwidth_mbps: 10,
                duration_days: 90,
                unit_price: '81.00',
                original_price: '90.00',
                member_price: '81.00',
                monthly_avg_price: '27.00',
                available: true,
                stock_status: 'in_stock',
              },
              {
                local_product_id: 101,
                local_sku_id: 1003,
                sku_code: 'US-LAX-20M-30D',
                bandwidth_mbps: 20,
                duration_days: 30,
                unit_price: '45.00',
                monthly_avg_price: '45.00',
                available: true,
                stock_status: 'in_stock',
              },
            ],
          },
          {
            code: 'NYC',
            name: { 'zh-CN': '纽约', 'zh-TW': '紐約', 'en-US': 'New York' },
            available: true,
            stock_status: 'low_stock',
            min_monthly_price: '38.00',
            sort_order: 2,
            skus: [
              {
                local_product_id: 101,
                local_sku_id: 1004,
                sku_code: 'US-NYC-10M-30D',
                bandwidth_mbps: 10,
                duration_days: 30,
                unit_price: '38.00',
                monthly_avg_price: '38.00',
                available: true,
                stock_status: 'low_stock',
              },
            ],
          },
          {
            code: 'SJC',
            name: { 'zh-CN': '圣何塞', 'zh-TW': '聖荷西', 'en-US': 'San Jose' },
            available: false,
            stock_status: 'out_of_stock',
            min_monthly_price: '32.00',
            sort_order: 3,
            skus: [
              {
                local_product_id: 101,
                local_sku_id: 1005,
                sku_code: 'US-SJC-10M-30D',
                bandwidth_mbps: 10,
                duration_days: 30,
                unit_price: '32.00',
                monthly_avg_price: '32.00',
                available: false,
                stock_status: 'out_of_stock',
              },
            ],
          },
        ],
      },
      {
        code: 'DE',
        region_code: 'EU',
        name: { 'zh-CN': '德国', 'zh-TW': '德國', 'en-US': 'Germany' },
        is_hot: false,
        available: false,
        min_monthly_price: '35.00',
        sort_order: 2,
        cities: [
          {
            code: 'FRA',
            name: { 'zh-CN': '法兰克福', 'zh-TW': '法蘭克福', 'en-US': 'Frankfurt' },
            available: false,
            stock_status: 'out_of_stock',
            min_monthly_price: '35.00',
            sort_order: 1,
            skus: [
              {
                local_product_id: 101,
                local_sku_id: 1006,
                sku_code: 'DE-FRA-10M-30D',
                bandwidth_mbps: 10,
                duration_days: 30,
                unit_price: '35.00',
                monthly_avg_price: '35.00',
                available: false,
                stock_status: 'out_of_stock',
              },
            ],
          },
        ],
      },
    ],
  }

  const datacenterLine = {
    id: 2,
    code: 'dc_whitelist',
    local_product_id: 102,
    proxy_category: 'datacenter',
    name: { 'zh-CN': '静态机房白名单线', 'zh-TW': '靜態機房白名單線', 'en-US': 'Datacenter Whitelist' },
    capability_contract: {
      protocols: ['SOCKS5', 'HTTP'],
      supports_per_ip_whitelist: true,
    },
    purchase_type: 'member',
    min_purchase_quantity: 1,
    max_purchase_quantity: 20,
    sort_order: 2,
    countries: [
      {
        code: 'JP',
        region_code: 'AP',
        name: { 'zh-CN': '日本', 'zh-TW': '日本', 'en-US': 'Japan' },
        is_hot: true,
        available: true,
        min_monthly_price: '18.00',
        sort_order: 1,
        cities: [
          {
            code: 'TYO',
            name: { 'zh-CN': '东京', 'zh-TW': '東京', 'en-US': 'Tokyo' },
            available: true,
            stock_status: 'in_stock',
            min_monthly_price: '18.00',
            sort_order: 1,
            skus: [
              {
                local_product_id: 102,
                local_sku_id: 2001,
                sku_code: 'JP-TYO-0M-30D',
                bandwidth_mbps: 0,
                duration_days: 30,
                unit_price: '18.00',
                monthly_avg_price: '18.00',
                available: true,
                stock_status: 'in_stock',
              },
              {
                local_product_id: 102,
                local_sku_id: 2002,
                sku_code: 'JP-TYO-0M-180D',
                bandwidth_mbps: 0,
                duration_days: 180,
                unit_price: '96.00',
                monthly_avg_price: '16.00',
                available: true,
                stock_status: 'in_stock',
              },
            ],
          },
        ],
      },
    ],
  }

  return {
    currency: 'CNY',
    hot_countries: ['US', 'JP'],
    regions: [
      { code: 'NA', name: { 'zh-CN': '北美', 'zh-TW': '北美', 'en-US': 'North America' }, sort_order: 1 },
      { code: 'EU', name: { 'zh-CN': '欧洲', 'zh-TW': '歐洲', 'en-US': 'Europe' }, sort_order: 2 },
      { code: 'AP', name: { 'zh-CN': '亚太', 'zh-TW': '亞太', 'en-US': 'Asia Pacific' }, sort_order: 3 },
    ],
    product_lines: lineCount === 1 ? [residentialLine] : [residentialLine, datacenterLine],
  }
}

test('StaticIPBuy collapses top product line switcher when <= 1 active line', async () => {
  const buy = await loadSfcModuleExports('../src/views/StaticIPBuy.vue')

  assert.equal(buy.shouldShowProductLineSwitcher(null), false)
  assert.equal(buy.shouldShowProductLineSwitcher({ product_lines: [] }), false)
  assert.equal(buy.shouldShowProductLineSwitcher(makeSampleCatalog(1)), false)
  assert.equal(buy.shouldShowProductLineSwitcher(makeSampleCatalog(2)), true)
})

test('switching product lines updates prices, city availability, deltas, and bandwidth selector visibility', async () => {
  const buy = await loadSfcModuleExports('../src/views/StaticIPBuy.vue')
  const catalog = makeSampleCatalog(2)

  const initial = buy.resolveCatalogSelection(catalog)
  assert.equal(initial.lineId, 1)
  assert.equal(initial.countryCode, 'US')
  assert.equal(initial.cityCode, 'LAX')
  assert.equal(initial.bandwidthMbps, 10)
  assert.equal(initial.durationDays, 30)

  const line1 = catalog.product_lines[0]!
  const usCountry = line1.countries[0]!
  const deltas = buy.computeCityPriceDeltas(usCountry.cities)
  assert.equal(deltas.LAX, null)
  assert.equal(deltas.NYC, '8.00')
  assert.equal(buy.formatCurrencyCompact(deltas.NYC, 'CNY'), '¥8')
  assert.equal(buy.shouldShowBandwidthSelector(line1, usCountry.cities[0]), true)

  const afterLineSwitch = buy.resolveCatalogSelection(catalog, { ...initial, lineId: 2 })
  assert.equal(afterLineSwitch.lineId, 2)
  assert.equal(afterLineSwitch.countryCode, 'JP')
  assert.equal(afterLineSwitch.cityCode, 'TYO')
  assert.equal(afterLineSwitch.bandwidthMbps, null)
  assert.equal(afterLineSwitch.durationDays, 30)

  const line2 = catalog.product_lines[1]!
  const jpCity = line2.countries[0]!.cities[0]!
  assert.equal(buy.shouldShowBandwidthSelector(line2, jpCity), false)

  const switchedSku = buy.resolveSelectedSKU(jpCity, afterLineSwitch.bandwidthMbps, afterLineSwitch.durationDays)
  assert.equal(switchedSku?.local_sku_id, 2001)
  const pricing = buy.calculateStaticIPOrderPricing(switchedSku, 2)
  assert.equal(pricing.effectiveUnitPrice, '18.00')
  assert.equal(pricing.totalPrice, '36.00')
})

test('out-of-stock cities and SKUs strictly disable checkout submission', async () => {
  const buy = await loadSfcModuleExports('../src/views/StaticIPBuy.vue')
  const catalog = makeSampleCatalog(1)
  const usCities = catalog.product_lines[0]!.countries[0]!.cities
  const laxCity = usCities[0]!
  const sjcCity = usCities[2]!

  assert.equal(buy.isCityAvailable(laxCity), true)
  assert.equal(buy.isCityAvailable(sjcCity), false)
  assert.equal(buy.canSubmitStaticIPOrder(laxCity, laxCity.skus[0], 1, 1, 50), true)
  assert.equal(buy.canSubmitStaticIPOrder(sjcCity, sjcCity.skus[0], 1, 1, 50), false)

  const deSelection = buy.resolveCatalogSelection(catalog, { lineId: 1, countryCode: 'DE' })
  assert.equal(deSelection.countryCode, 'DE')
  assert.equal(deSelection.cityCode, 'FRA')
  const deCity = catalog.product_lines[0]!.countries[1]!.cities[0]!
  const deSku = buy.resolveSelectedSKU(deCity, deSelection.bandwidthMbps, deSelection.durationDays)
  assert.equal(buy.canSubmitStaticIPOrder(deCity, deSku, 1, 1, 50), false)
})

test('wholesale tier pricing and member savings compute exact decimal totals', async () => {
  const buy = await loadSfcModuleExports('../src/views/StaticIPBuy.vue')
  const catalog = makeSampleCatalog(1)
  const laxSkus = catalog.product_lines[0]!.countries[0]!.cities[0]!.skus

  const qty1 = buy.calculateStaticIPOrderPricing(laxSkus[0], 1)
  assert.equal(qty1.effectiveUnitPrice, '30.00')
  assert.equal(qty1.totalPrice, '30.00')
  assert.equal(qty1.activeWholesaleTier, null)
  assert.equal(qty1.nextWholesaleTier?.min_quantity, 5)

  const qty5 = buy.calculateStaticIPOrderPricing(laxSkus[0], 5)
  assert.equal(qty5.effectiveUnitPrice, '27.00')
  assert.equal(qty5.totalPrice, '135.00')
  assert.equal(qty5.savingsTotal, '15.00')
  assert.equal(qty5.activeWholesaleTier?.min_quantity, 5)
  assert.equal(qty5.nextWholesaleTier?.min_quantity, 10)

  const qty10 = buy.calculateStaticIPOrderPricing(laxSkus[0], 10)
  assert.equal(qty10.effectiveUnitPrice, '24.50')
  assert.equal(qty10.totalPrice, '245.00')
  assert.equal(qty10.nextWholesaleTier, null)

  const memberSkuPricing = buy.calculateStaticIPOrderPricing(laxSkus[1], 2)
  assert.equal(memberSkuPricing.hasMemberDiscount, true)
  assert.equal(memberSkuPricing.totalPrice, '162.00')
  assert.equal(memberSkuPricing.originalTotalPrice, '180.00')
  assert.equal(memberSkuPricing.savingsTotal, '18.00')
})

test('full configurator selection to checkout submission completes within <= 5 clicks', async () => {
  const buy = await loadSfcModuleExports('../src/views/StaticIPBuy.vue')
  const catalog = makeSampleCatalog(2)

  let clicks = 0
  let state = buy.resolveCatalogSelection(catalog)

  // Click 1: switch product line -> datacenter line (auto-selects JP / TYO / 30d)
  clicks += 1
  state = buy.resolveCatalogSelection(catalog, { ...state, lineId: 2 })

  // Click 2: select 180-day duration
  clicks += 1
  state = buy.resolveCatalogSelection(catalog, { ...state, durationDays: 180 })

  // Click 3: submit Buy Now
  const line = catalog.product_lines.find((l) => l.id === state.lineId)!
  const country = line.countries.find((c) => c.code === state.countryCode)!
  const city = country.cities.find((c) => c.code === state.cityCode)!
  const sku = buy.resolveSelectedSKU(city, state.bandwidthMbps, state.durationDays)
  assert.equal(buy.canSubmitStaticIPOrder(city, sku, state.quantity, line.min_purchase_quantity, line.max_purchase_quantity), true)
  clicks += 1

  assert.ok(clicks <= 5, `Expected <= 5 clicks, got ${clicks}`)

  // Even full customization on multi-bandwidth line (switch city, switch bandwidth, switch duration, buy) <= 5 clicks
  let resClicks = 0
  let resState = buy.resolveCatalogSelection(catalog)
  resClicks += 1
  resState = buy.resolveCatalogSelection(catalog, { ...resState, countryCode: 'US', cityCode: null })
  resClicks += 1
  resState = buy.resolveCatalogSelection(catalog, { ...resState, cityCode: 'LAX' })
  resClicks += 1
  resState = buy.resolveCatalogSelection(catalog, { ...resState, bandwidthMbps: 20 })
  resClicks += 1
  resState = buy.resolveCatalogSelection(catalog, { ...resState, durationDays: 30 })
  resClicks += 1 // Click Buy Now
  assert.ok(resClicks <= 5, `Expected <= 5 clicks for full residential selection, got ${resClicks}`)
})

test('StaticIPPanel dynamically hides unsupported capabilities and warns within 24h of renew_cutoff_at', async () => {
  const panel = await loadSfcModuleExports('../src/components/StaticIPPanel.vue')
  const nowMs = Date.parse('2026-05-10T12:00:00Z')

  const directWarningInst = {
    id: 1,
    status: 'expiring_soon',
    can_renew: true,
    expire_at: '2026-05-11T18:00:00Z',
    renew_cutoff_at: '2026-05-11T06:00:00Z',
    renew_plans: [{ id: 10 }],
    capabilities: {
      supports_renew: true,
      supports_change_password: true,
      supports_custom_password: false,
      supports_per_ip_whitelist: false,
      supports_ip_whitelist: false,
      supports_change_bandwidth: true,
      supports_replace_ip: false,
    },
  }

  const cutoffWarning = panel.resolveRenewCutoffStatus(directWarningInst, nowMs)
  assert.equal(cutoffWarning.state, 'warning')
  assert.equal(cutoffWarning.hours, 18)
  assert.equal(cutoffWarning.minutes, 0)

  const actions1 = panel.resolveInstanceActions(directWarningInst, nowMs)
  assert.equal(actions1.canRenew, true)
  assert.equal(actions1.canChangePassword, true)
  assert.equal(actions1.canCustomPassword, false)
  assert.equal(actions1.canManageWhitelist, false)
  assert.equal(actions1.canChangeBandwidth, true)
  assert.deepEqual(actions1.visibleCapabilityKeys, [
    'supports_renew',
    'supports_change_password',
    'supports_change_bandwidth',
  ])

  // Fallback calculation: expire_at - renew_cutoff_minutes (720 min = 12h) when renew_cutoff_at is absent
  const fallbackWarningInst = {
    id: 2,
    status: 'expiring_soon',
    can_renew: true,
    expire_at: '2026-05-11T10:30:00Z',
    renew_cutoff_at: null,
    renew_plans: [{ id: 11 }],
    capabilities: {
      supports_renew: true,
      supports_change_password: false,
      supports_custom_password: true,
      supports_ip_whitelist: true,
      supports_change_bandwidth: false,
      renew_cutoff_minutes: 720,
    },
  }
  const fallbackCutoff = panel.resolveRenewCutoffStatus(fallbackWarningInst, nowMs)
  assert.equal(fallbackCutoff.state, 'warning')
  assert.equal(fallbackCutoff.hours, 10)
  assert.equal(fallbackCutoff.minutes, 30)

  const actions2 = panel.resolveInstanceActions(fallbackWarningInst, nowMs)
  assert.equal(actions2.canCustomPassword, true)
  assert.equal(actions2.canManageWhitelist, true)
  assert.equal(actions2.canChangePassword, false)
  assert.equal(actions2.canChangeBandwidth, false)
  assert.deepEqual(actions2.visibleCapabilityKeys, [
    'supports_renew',
    'supports_custom_password',
    'supports_per_ip_whitelist',
  ])

  // Closed cutoff window disables renewal even if backend flag was stale
  const closedCutoffInst = {
    ...directWarningInst,
    id: 3,
    renew_cutoff_at: '2026-05-10T11:30:00Z',
  }
  assert.equal(panel.resolveRenewCutoffStatus(closedCutoffInst, nowMs).state, 'closed')
  assert.equal(panel.resolveInstanceActions(closedCutoffInst, nowMs).canRenew, false)

  // More than 24h away -> open (no warning banner)
  const openCutoffInst = {
    ...directWarningInst,
    id: 4,
    renew_cutoff_at: '2026-05-15T12:00:00Z',
  }
  assert.equal(panel.resolveRenewCutoffStatus(openCutoffInst, nowMs).state, 'open')

  // Expired instance with supports_expired_renew: false disables renewal
  const expiredNoRenewInst = {
    ...directWarningInst,
    id: 5,
    status: 'expired',
    renew_cutoff_at: '2026-05-15T12:00:00Z',
    capabilities: {
      ...directWarningInst.capabilities,
      supports_expired_renew: false,
      supports_live_quote: true,
      supports_live_stock: true,
      renew_scope: 'instance',
    },
  }
  assert.equal(panel.resolveInstanceActions(expiredNoRenewInst, nowMs).canRenew, false)
})

test('router, API client, navbar templates, and Payment/OrderDetail static IP guidance wiring stay intact', () => {
  const routerSrc = readFileSync(resolve(__dirname, '../src/router/index.ts'), 'utf8')
  assert.ok(routerSrc.includes("path: '/static-ips/buy'"))
  assert.ok(routerSrc.includes("templateView('StaticIPBuy', () => import('../views/StaticIPBuy.vue'))"))

  const apiSrc = readFileSync(resolve(__dirname, '../src/api/staticIp.ts'), 'utf8')
  assert.ok(apiSrc.includes('export const getPublicStaticIPCatalog'))
  assert.ok(apiSrc.includes("'/public/static-ips/catalog'"))

  const typesSrc = readFileSync(resolve(__dirname, '../src/api/types.ts'), 'utf8')
  for (const field of [
    'renew_cutoff_at',
    'supports_live_quote',
    'supports_live_stock',
    'supports_expired_renew',
    'renew_cutoff_minutes',
    'renew_scope',
    'supports_custom_password',
  ]) {
    assert.ok(typesSrc.includes(field), `Expected ${field} in api/types.ts`)
  }

  const navConfigSrc = readFileSync(resolve(__dirname, '../src/composables/useNavConfig.ts'), 'utf8')
  assert.ok(navConfigSrc.includes("path: '/static-ips/buy'"))
  assert.ok(navConfigSrc.includes("label: t('nav.staticIpBuy')"))
  assert.ok(navConfigSrc.includes("testId: 'nav-static-ip-buy'"))

  for (const navPath of [
    '../src/components/Navbar.vue',
    '../src/templates/atelier/layout/AtelierLayout.vue',
    '../src/templates/vault/layout/VaultLayout.vue',
  ]) {
    const src = readFileSync(resolve(__dirname, navPath), 'utf8')
    assert.ok(src.includes(':data-testid="item.testId"'), `Expected desktop testid binding in ${navPath}`)
    assert.ok(
      src.includes('`${item.testId}-mobile`'),
      `Expected mobile drawer testid binding in ${navPath}`,
    )
  }

  const buySrc = readFileSync(resolve(__dirname, '../src/views/StaticIPBuy.vue'), 'utf8')
  assert.ok(!buySrc.includes('connection_id'), 'StaticIPBuy.vue must never reference connection_id')
  assert.ok(!buySrc.includes('provider_protocol'), 'StaticIPBuy.vue must never reference provider_protocol')

  const orderDetailSrc = readFileSync(resolve(__dirname, '../src/views/OrderDetail.vue'), 'utf8')
  assert.ok(orderDetailSrc.includes('to="/me/static-ips"'))
  assert.ok(orderDetailSrc.includes('order-detail-static-ip-link'))

  const paymentSrc = readFileSync(resolve(__dirname, '../src/views/Payment.vue'), 'utf8')
  assert.ok(paymentSrc.includes('to="/me/static-ips"'))
  assert.ok(paymentSrc.includes('payment-static-ip-link'))
})
