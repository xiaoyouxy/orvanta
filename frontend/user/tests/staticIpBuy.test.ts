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

  clicks += 1
  state = buy.resolveCatalogSelection(catalog, { ...state, lineId: 2 })

  clicks += 1
  state = buy.resolveCatalogSelection(catalog, { ...state, durationDays: 180 })

  const line = catalog.product_lines.find((l) => l.id === state.lineId)!
  const country = line.countries.find((c) => c.code === state.countryCode)!
  const city = country.cities.find((c) => c.code === state.cityCode)!
  const sku = buy.resolveSelectedSKU(city, state.bandwidthMbps, state.durationDays)
  assert.equal(buy.canSubmitStaticIPOrder(city, sku, state.quantity, line.min_purchase_quantity, line.max_purchase_quantity), true)
  clicks += 1

  assert.ok(clicks <= 5, `Expected <= 5 clicks, got ${clicks}`)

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
  resClicks += 1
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

  const closedCutoffInst = {
    ...directWarningInst,
    id: 3,
    renew_cutoff_at: '2026-05-10T11:30:00Z',
  }
  assert.equal(panel.resolveRenewCutoffStatus(closedCutoffInst, nowMs).state, 'closed')
  assert.equal(panel.resolveInstanceActions(closedCutoffInst, nowMs).canRenew, false)

  const openCutoffInst = {
    ...directWarningInst,
    id: 4,
    renew_cutoff_at: '2026-05-15T12:00:00Z',
  }
  assert.equal(panel.resolveRenewCutoffStatus(openCutoffInst, nowMs).state, 'open')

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

test('resolveCartItemRoute resolves explicit productRoute, falls back for empty slug, and eliminates /products/ dead links across all templates', async () => {
  const cartMod = await import('../src/stores/cart.ts')
  assert.equal(typeof cartMod.resolveCartItemRoute, 'function', 'Expected resolveCartItemRoute export in stores/cart.ts')

  assert.equal(
    cartMod.resolveCartItemRoute({ slug: '', productRoute: '/static-ips/buy' }),
    '/static-ips/buy',
  )
  assert.equal(
    cartMod.resolveCartItemRoute({ slug: '', productRoute: undefined }),
    '/static-ips/buy',
  )
  assert.equal(
    cartMod.resolveCartItemRoute({ slug: '   ' }),
    '/static-ips/buy',
  )
  assert.equal(
    cartMod.resolveCartItemRoute({ slug: 'us-residential-ip' }),
    '/products/us-residential-ip',
  )
  assert.equal(
    cartMod.resolveCartItemRoute({ slug: 'us-residential-ip', productRoute: '/static-ips/buy' }),
    '/static-ips/buy',
  )
  assert.equal(
    cartMod.resolveCartItemRoute({ slug: 'us-residential-ip', productRoute: '//evil.example/phish' }),
    '/products/us-residential-ip',
  )
  assert.equal(
    cartMod.resolveCartItemRoute({ slug: '', productRoute: 'https://evil.example/phish' }),
    '/static-ips/buy',
  )

  const buySrc = readFileSync(resolve(__dirname, '../src/views/StaticIPBuy.vue'), 'utf8')
  assert.ok(buySrc.includes("productRoute: '/static-ips/buy'"), 'StaticIPBuy.vue must set productRoute on cart items')

  const cartCheckoutFiles = [
    '../src/views/Cart.vue',
    '../src/views/Checkout.vue',
    '../src/templates/vault/Cart.vue',
    '../src/templates/vault/Checkout.vue',
    '../src/templates/atelier/Cart.vue',
    '../src/templates/atelier/Checkout.vue',
  ]
  for (const relPath of cartCheckoutFiles) {
    const src = readFileSync(resolve(__dirname, relPath), 'utf8')
    assert.ok(
      !src.includes('/products/${item.slug}'),
      `${relPath} must not construct raw /products/\${item.slug} dead links`,
    )
    assert.ok(
      src.includes('resolveCartItemRoute(item)'),
      `${relPath} must use resolveCartItemRoute(item)`,
    )
  }
})

test('vault and atelier Payment and OrderDetail components detect static IP orders and render /me/static-ips guidance banner', async () => {
  const staticIpFirstPurchaseOrder = {
    order_no: 'DJ-STATIC-001',
    items: [
      {
        sku_snapshot: {
          spec_values: {
            country_code: 'US',
            city_code: 'LAX',
            duration_days: 30,
          },
        },
      },
    ],
  }
  const staticIpRenewOrder = {
    order_no: 'DJ-STATIC-REN-001',
    items: [
      {
        sku_snapshot: {
          renew_plan_id: 9,
          target_instance_ids: [101],
        },
      },
    ],
  }
  const staticIpChildFulfillmentOrder = {
    order_no: 'DJ-STATIC-CHILD-001',
    items: [],
    children: [
      {
        fulfillment: {
          delivery_data: {
            schema: 'static_ip_v1',
            items: [{ external_instance_id: 'ext-1', exit_ip: '203.0.113.10' }],
          },
        },
      },
    ],
  }
  const regularOrder = {
    order_no: 'DJ-REG-001',
    items: [{ sku_snapshot: { spec_values: { edition: 'pro' } } }],
    fulfillment: { delivery_data: { schema: 'card_secret_v1' } },
  }

  const staticIpUtils = await import('../src/utils/staticIp.ts')
  assert.equal(typeof staticIpUtils.isStaticIPOrderRecord, 'function', 'Expected isStaticIPOrderRecord in utils/staticIp.ts')
  assert.equal(staticIpUtils.isStaticIPOrderRecord(staticIpFirstPurchaseOrder), true, 'utils/staticIp.ts first purchase')
  assert.equal(staticIpUtils.isStaticIPOrderRecord(staticIpRenewOrder), true, 'utils/staticIp.ts renew order')
  assert.equal(staticIpUtils.isStaticIPOrderRecord(staticIpChildFulfillmentOrder), true, 'utils/staticIp.ts child fulfillment')
  assert.equal(staticIpUtils.isStaticIPOrderRecord(regularOrder), false, 'utils/staticIp.ts regular order')

  assert.equal(typeof staticIpUtils.isStaticIPFulfillmentContext, 'function')
  assert.equal(
    staticIpUtils.isStaticIPFulfillmentContext(
      { delivery_data: { schema: 'static_ip_v1', items: [] } },
      [],
    ),
    true,
  )
  assert.equal(
    staticIpUtils.isStaticIPFulfillmentContext(
      { status: 'pending' },
      staticIpFirstPurchaseOrder.items,
    ),
    true,
  )
  assert.equal(
    staticIpUtils.isStaticIPFulfillmentContext(
      { status: 'delivered', payload: 'CODE-123' },
      regularOrder.items,
    ),
    false,
  )

  for (const relPath of [
    '../src/templates/vault/Payment.vue',
    '../src/templates/atelier/Payment.vue',
  ]) {
    const src = readFileSync(resolve(__dirname, relPath), 'utf8')
    assert.ok(src.includes('data-testid="payment-static-ip-banner"'), `${relPath} missing payment-static-ip-banner`)
    assert.ok(src.includes('data-testid="payment-static-ip-link"'), `${relPath} missing payment-static-ip-link`)
    assert.ok(src.includes('to="/me/static-ips"'), `${relPath} missing /me/static-ips link`)
  }

  for (const relPath of [
    '../src/templates/vault/components/VaultOrderFulfillment.vue',
    '../src/templates/atelier/components/AtelierOrderBody.vue',
  ]) {
    const src = readFileSync(resolve(__dirname, relPath), 'utf8')
    assert.ok(src.includes('data-testid="order-detail-static-ip-banner"'), `${relPath} missing order-detail-static-ip-banner`)
    assert.ok(src.includes('data-testid="order-detail-static-ip-link"'), `${relPath} missing order-detail-static-ip-link`)
    assert.ok(src.includes('to="/me/static-ips"'), `${relPath} missing /me/static-ips link`)
  }
})

test('StaticIPPanel consumes /static-ips/summary for global counts above page size 20', async () => {
  const apiSrc = readFileSync(resolve(__dirname, '../src/api/staticIp.ts'), 'utf8')
  assert.ok(apiSrc.includes("'/static-ips/summary'"), 'api/staticIp.ts must expose /static-ips/summary')

  const panelSrc = readFileSync(resolve(__dirname, '../src/components/StaticIPPanel.vue'), 'utf8')
  assert.ok(panelSrc.includes('staticIPAPI.summary()'), 'StaticIPPanel.vue must call staticIPAPI.summary()')

  const panel = await loadSfcModuleExports('../src/components/StaticIPPanel.vue')
  assert.equal(typeof panel.normalizeStaticIPSummaryCounts, 'function')
  assert.deepEqual(
    panel.normalizeStaticIPSummaryCounts({
      total: 25,
      active: 15,
      expiring_soon: 6,
      expired: 4,
      provisioning: 0,
      failed: 0,
      released: 0,
    }),
    { total: 25, active: 15, expiringSoon: 6, expired: 4 },
  )
  assert.deepEqual(
    panel.normalizeStaticIPSummaryCounts(null),
    { total: 0, active: 0, expiringSoon: 0, expired: 0 },
  )
})

test('StaticIPBuy adapts top padding and sticky offset per storefront template', async () => {
  const buy = await loadSfcModuleExports('../src/views/StaticIPBuy.vue')
  assert.equal(typeof buy.resolveStaticIPBuyTopPaddingClass, 'function')
  assert.equal(typeof buy.resolveStaticIPBuyStickyTopClass, 'function')

  assert.equal(buy.resolveStaticIPBuyTopPaddingClass('classic'), 'pt-24')
  assert.equal(buy.resolveStaticIPBuyTopPaddingClass('vault'), 'pt-6')
  assert.equal(buy.resolveStaticIPBuyTopPaddingClass('atelier'), 'pt-[88px]')
  assert.equal(buy.resolveStaticIPBuyTopPaddingClass(undefined), 'pt-24')

  assert.equal(buy.resolveStaticIPBuyStickyTopClass('classic'), 'lg:top-24')
  assert.equal(buy.resolveStaticIPBuyStickyTopClass('vault'), 'lg:top-[90px]')
  assert.equal(buy.resolveStaticIPBuyStickyTopClass('atelier'), 'lg:top-[84px]')

  const buySrc = readFileSync(resolve(__dirname, '../src/views/StaticIPBuy.vue'), 'utf8')
  assert.ok(buySrc.includes('getActiveTemplate'), 'StaticIPBuy.vue must read active template')
  assert.ok(buySrc.includes('resolveStaticIPBuyTopPaddingClass'), 'StaticIPBuy.vue must apply template-aware top padding')
})

test('parseStaticIPDelivery parses change_bandwidth_receipt and StaticIPPanel exposes bandwidth upgrade controls', async () => {
  const staticIpUtils = await import('../src/utils/staticIp.ts')
  const parsed = staticIpUtils.parseStaticIPDelivery({
    delivery_data: {
      schema: 'static_ip_v1',
      action: 'change_bandwidth',
      change_bandwidth_receipt: {
        operation_id: 12,
        instance_id: 5,
        previous_mbps: 10,
        target_mbps: 20,
        next_spec_key: 'res_pro_bw:US:LAX:20m',
      },
      items: [
        {
          instance_id: 5,
          external_instance_id: '90010',
          host: 'lax.example',
          exit_ip: '198.51.100.90',
          port: '1080',
          username: 'u',
          password: 'p',
          protocol: 'socks5',
          status: 'active',
          previous_mbps: 10,
          mbps: 20,
        },
      ],
    },
  })
  assert.ok(parsed, 'expected change_bandwidth delivery to parse')
  assert.equal(parsed.action, 'change_bandwidth')
  assert.equal(parsed.changeBandwidthReceipt?.previous_mbps, 10)
  assert.equal(parsed.changeBandwidthReceipt?.target_mbps, 20)
  assert.equal(parsed.items.length, 1)
  assert.equal(parsed.items[0]?.previous_mbps, 10)
  assert.equal(parsed.items[0]?.mbps, 20)

  const panel = await loadSfcModuleExports('../src/components/StaticIPPanel.vue')
  assert.equal(typeof panel.resolveBandwidthTargetOptions, 'function')
  assert.deepEqual(
    panel.resolveBandwidthTargetOptions({ mbps: 10, bandwidth_step_mbps: 5, bandwidth_options: [30, 20, 10, 20] }),
    [20, 30],
  )
  assert.deepEqual(
    panel.resolveBandwidthTargetOptions({ mbps: 10, bandwidth_step_mbps: 5 }),
    [15, 20, 25, 30],
  )

  const nowMs = Date.parse('2026-05-10T12:00:00Z')
  assert.equal(
    panel.resolveInstanceActions({
      id: 9,
      status: 'expired',
      expire_at: '2026-05-09T12:00:00Z',
      capabilities: { supports_change_bandwidth: true },
    }, nowMs).canChangeBandwidth,
    false,
  )

  const panelSrc = readFileSync(resolve(__dirname, '../src/components/StaticIPPanel.vue'), 'utf8')
  assert.ok(panelSrc.includes('data-testid="static-ip-change-bandwidth-dialog"'))
  assert.ok(panelSrc.includes('staticIPAPI.quoteBandwidthChange'))
  assert.ok(panelSrc.includes('staticIPAPI.createBandwidthChangeOrder'))

  const cardSrc = readFileSync(resolve(__dirname, '../src/components/StaticIPDeliveryCard.vue'), 'utf8')
  assert.ok(cardSrc.includes('data-testid="static-ip-change-bandwidth-receipt"'))
})

test('resolveCartItemRoute rejects backslash and control-character open redirects', async () => {
  const cartMod = await import('../src/stores/cart.ts')
  assert.equal(
    cartMod.resolveCartItemRoute({ slug: '', productRoute: '/\\evil.com' }),
    '/static-ips/buy',
  )
  assert.equal(
    cartMod.resolveCartItemRoute({ slug: 'us-residential-ip', productRoute: '/\\evil.com' }),
    '/products/us-residential-ip',
  )
  assert.equal(
    cartMod.resolveCartItemRoute({ slug: '', productRoute: '/path\\with\\backslash' }),
    '/static-ips/buy',
  )
  assert.equal(
    cartMod.resolveCartItemRoute({ slug: '', productRoute: '/\tevil.com' }),
    '/static-ips/buy',
  )
})

test('change_bandwidth orders are detected consistently across all 3 storefront templates and vault OrderDetail shows static IP banner when fulfillment is null', async () => {
  const staticIpUtils = await import('../src/utils/staticIp.ts')
  assert.equal(typeof staticIpUtils.isStaticIPOrderItem, 'function', 'Expected shared isStaticIPOrderItem in utils/staticIp.ts')
  assert.equal(typeof staticIpUtils.isStaticIPOrderRecord, 'function', 'Expected shared isStaticIPOrderRecord in utils/staticIp.ts')

  const changeBandwidthOrder = {
    order_no: 'DJ-STATIC-BW-001',
    fulfillment: null,
    items: [
      {
        sku_snapshot: {
          action: 'change_bandwidth',
          instance_id: 42,
          next_spec_key: 'res_pro_bw:US:LAX:20m',
          previous_mbps: 10,
          target_mbps: 20,
        },
      },
    ],
  }
  const renewActionOnlyOrder = {
    order_no: 'DJ-STATIC-REN-ACTION-001',
    fulfillment: null,
    items: [
      {
        sku_snapshot: {
          action: 'renew',
        },
      },
    ],
  }
  const instanceSpecKeyOnlyOrder = {
    order_no: 'DJ-STATIC-BW-FALLBACK-001',
    fulfillment: null,
    items: [
      {
        sku_snapshot: {
          instance_id: 42,
          next_spec_key: 'res_pro_bw:US:LAX:20m',
        },
      },
    ],
  }
  assert.equal(staticIpUtils.isStaticIPOrderRecord(changeBandwidthOrder), true)
  assert.equal(staticIpUtils.isStaticIPOrderRecord(renewActionOnlyOrder), true)
  assert.equal(staticIpUtils.isStaticIPOrderRecord(instanceSpecKeyOnlyOrder), true)

  const consumerFiles = [
    '../src/views/Payment.vue',
    '../src/views/OrderDetail.vue',
    '../src/templates/vault/Payment.vue',
    '../src/templates/vault/components/VaultOrderFulfillment.vue',
    '../src/templates/atelier/Payment.vue',
    '../src/templates/atelier/components/AtelierOrderBody.vue',
  ]
  for (const relPath of consumerFiles) {
    const src = readFileSync(resolve(__dirname, relPath), 'utf8')
    assert.ok(
      src.includes('utils/staticIp'),
      `${relPath} must import shared static IP order helpers from utils/staticIp`,
    )
  }

  const vaultBodySrc = readFileSync(resolve(__dirname, '../src/templates/vault/components/VaultOrderBody.vue'), 'utf8')
  assert.ok(
    vaultBodySrc.includes('data-testid="order-detail-static-ip-banner"'),
    'VaultOrderBody.vue must render order-detail-static-ip-banner even when fulfillment is null',
  )
  assert.ok(
    vaultBodySrc.includes('to="/me/static-ips"'),
    'VaultOrderBody.vue must render /me/static-ips link',
  )
  assert.ok(
    vaultBodySrc.includes(':hide-static-ip-banner="true"'),
    'VaultOrderBody.vue must suppress duplicate banner inside VaultOrderFulfillment',
  )

  const vaultFulfillmentSrc = readFileSync(
    resolve(__dirname, '../src/templates/vault/components/VaultOrderFulfillment.vue'),
    'utf8',
  )
  const propsBlock = /defineProps<\{([\s\S]*?)\}>\(\)/.exec(vaultFulfillmentSrc)
  assert.ok(propsBlock, 'VaultOrderFulfillment.vue must declare props via defineProps')
  const declaredProps = new Set([...propsBlock[1].matchAll(/^\s*(\w+)\??:/gm)].map((m) => m[1]))
  const camelize = (name: string) => name.replace(/-(\w)/g, (_, c: string) => c.toUpperCase())
  for (const usage of vaultBodySrc.matchAll(/<VaultOrderFulfillment\b([\s\S]*?)\/>/g)) {
    for (const bound of usage[1].matchAll(/\s:([a-z][\w-]*)=/g)) {
      assert.ok(
        declaredProps.has(camelize(bound[1])),
        `VaultOrderBody.vue binds :${bound[1]} but VaultOrderFulfillment.vue declares no prop ${camelize(bound[1])}`,
      )
    }
  }
})

test('StaticIPPanel disables sync, password reset, bandwidth upgrade, and renew actions for released instances', async () => {
  const panel = await loadSfcModuleExports('../src/components/StaticIPPanel.vue')
  const nowMs = Date.parse('2026-05-10T12:00:00Z')
  const actions = panel.resolveInstanceActions({
    id: 11,
    status: 'released',
    can_renew: true,
    can_change_bandwidth: true,
    expire_at: '2026-06-10T12:00:00Z',
    renew_plans: [{ id: 1 }],
    capabilities: {
      supports_renew: true,
      supports_change_password: true,
      supports_change_bandwidth: true,
    },
  }, nowMs)

  assert.equal(actions.canSync, false)
  assert.equal(actions.canRenew, false)
  assert.equal(actions.canChangePassword, false)
  assert.equal(actions.canChangeBandwidth, false)

  const activeActions = panel.resolveInstanceActions({
    id: 12,
    status: 'active',
    can_renew: true,
    can_change_bandwidth: true,
    expire_at: '2026-06-10T12:00:00Z',
    renew_plans: [{ id: 1 }],
    capabilities: {
      supports_catalog_sync: true,
      supports_renew: true,
      supports_change_password: true,
      supports_change_bandwidth: true,
    },
  }, nowMs)
  assert.equal(activeActions.canSync, true)
  assert.equal(activeActions.canRenew, true)
  assert.equal(activeActions.canChangePassword, true)
  assert.equal(activeActions.canChangeBandwidth, true)

  const upstreamNoCatalogSyncActions = panel.resolveInstanceActions({
    id: 14,
    source_type: 'upstream',
    status: 'active',
    can_renew: true,
    expire_at: '2026-06-10T12:00:00Z',
    renew_plans: [{ id: 1 }],
    capabilities: {
      supports_catalog_sync: false,
      supports_renew: true,
      supports_change_password: true,
      supports_change_bandwidth: true,
    },
  }, nowMs)
  assert.equal(upstreamNoCatalogSyncActions.canSync, true)
  assert.equal(upstreamNoCatalogSyncActions.canChangePassword, true)

  const manualActions = panel.resolveInstanceActions({
    id: 15,
    source_type: 'manual',
    status: 'active',
    can_renew: true,
    can_change_bandwidth: true,
    expire_at: '2026-06-10T12:00:00Z',
    renew_cutoff_at: '2026-06-10T00:00:00Z',
    renew_plans: [{ id: 1 }],
    capabilities: {
      supports_catalog_sync: false,
      supports_renew: true,
      supports_expired_renew: false,
      supports_change_password: false,
      supports_change_bandwidth: false,
      renew_cutoff_minutes: 720,
    },
  }, nowMs)
  assert.equal(manualActions.canSync, false)
  assert.equal(manualActions.canChangePassword, false)
  assert.equal(manualActions.canChangeBandwidth, false)
  assert.equal(manualActions.canRenew, true)

  const manualPaidPendingActions = panel.resolveInstanceActions({
    id: 16,
    source_type: 'manual',
    status: 'active',
    can_renew: true,
    pending_operation_id: 77,
    pending_operation_status: 'paid',
    pending_operation_order_no: 'DJ-MAN-77',
    expire_at: '2026-06-10T12:00:00Z',
    renew_cutoff_at: '2026-06-10T00:00:00Z',
    renew_plans: [{ id: 1 }],
    capabilities: {
      supports_catalog_sync: false,
      supports_renew: true,
      supports_expired_renew: false,
      renew_cutoff_minutes: 720,
    },
  }, nowMs)
  assert.equal(manualPaidPendingActions.canRenew, false)
  assert.equal(manualPaidPendingActions.canSync, false)

  const panelSrcCheck = readFileSync(resolve(__dirname, '../src/components/StaticIPPanel.vue'), 'utf8')
  assert.ok(panelSrcCheck.includes('data-testid="static-ip-manual-renewal-processing-badge"'))
  assert.ok(panelSrcCheck.includes('data-testid="static-ip-manual-renewal-notice"'))
  assert.ok(panelSrcCheck.includes('data-testid="static-ip-pay-pending-order-btn"'))
  assert.ok(panelSrcCheck.includes('data-testid="static-ip-cancel-pending-order-btn"'))
  assert.ok(panelSrcCheck.includes('data-testid="static-ip-renew-disabled-btn"'))
  assert.ok(panelSrcCheck.includes('aria-live="polite"'))

  const staticIpUtils = await import('../src/utils/staticIp.ts')
  const provisioningRenewable = {
    id: 13,
    status: 'provisioning',
    host: '',
    exit_ip: '',
    can_renew: true,
    expire_at: '2026-06-10T12:00:00Z',
    renew_plans: [{ id: 1 }],
    capabilities: { supports_renew: true },
  }
  assert.equal(staticIpUtils.hasStaticIPCredentials(provisioningRenewable), false)
  assert.equal(panel.resolveInstanceActions(provisioningRenewable, nowMs).canRenew, true)

  const panelSrc = readFileSync(resolve(__dirname, '../src/components/StaticIPPanel.vue'), 'utf8')
  assert.ok(
    panelSrc.includes('hasStaticIPCredentials(inst) || canRenewPanelInstance(inst)'),
    'StaticIPPanel.vue must allow selecting credential-less renewable instances',
  )
})

test('StaticIPBuy renders purchase notice card with localized renewal cutoff and billing rules', () => {
  const buyViewSrc = readFileSync(resolve(__dirname, '../src/views/StaticIPBuy.vue'), 'utf8')
  assert.ok(
    buyViewSrc.includes('data-testid="static-ip-purchase-notice"'),
    'StaticIPBuy.vue must render static-ip-purchase-notice section',
  )
  assert.ok(
    buyViewSrc.includes("t('staticIpBuy.purchaseNotice.renewRuleDesc', { hours: activeLineMeta.renewCutoffHours })"),
    'StaticIPBuy.vue must render dynamic parameterized renew cutoff rule description',
  )
  const zhCN = JSON.parse(readFileSync(resolve(__dirname, '../src/i18n/locales/zh-CN.json'), 'utf8'))
  assert.ok(zhCN.staticIpBuy.purchaseNotice.renewRuleDesc.includes('{hours} 小时'))
  assert.ok(zhCN.staticIpBuy.purchaseNotice.renewRuleDesc.includes('北京时间'))
})

test('StaticIPBuy and StaticIPPanel compute template-aware mobile bottom bar clearance classes', async () => {
  const buy = await loadSfcModuleExports('../src/views/StaticIPBuy.vue')
  const panel = await loadSfcModuleExports('../src/components/StaticIPPanel.vue')

  assert.equal(
    buy.resolveStaticIPBuyBottomPaddingClass('classic'),
    'pb-[calc(5.5rem+env(safe-area-inset-bottom,0px))] lg:pb-16',
  )
  assert.equal(
    buy.resolveStaticIPBuyBottomPaddingClass('atelier'),
    'pb-[calc(5.5rem+env(safe-area-inset-bottom,0px))] lg:pb-16',
  )
  assert.equal(
    buy.resolveStaticIPBuyBottomPaddingClass('vault'),
    'pb-[calc(2.5rem+env(safe-area-inset-bottom,0px))] lg:pb-16',
  )

  assert.equal(
    panel.resolveStaticIPBatchBarClass('classic'),
    'bottom-[calc(3.5rem+env(safe-area-inset-bottom,0px)+0.75rem)] z-[45] lg:bottom-4 lg:z-40',
  )
  assert.equal(
    panel.resolveStaticIPBatchBarClass('atelier'),
    'bottom-[calc(3.5rem+env(safe-area-inset-bottom,0px)+0.75rem)] z-[45] lg:bottom-4 lg:z-40',
  )
  assert.equal(
    panel.resolveStaticIPBatchBarClass('vault'),
    'bottom-[calc(env(safe-area-inset-bottom,0px)+1rem)] z-[45] lg:bottom-4',
  )

  assert.equal(
    panel.resolveStaticIPPanelBottomPaddingClass('classic', true),
    'pb-[calc(9.5rem+env(safe-area-inset-bottom,0px))] lg:pb-24',
  )
  assert.equal(
    panel.resolveStaticIPPanelBottomPaddingClass('atelier', true),
    'pb-[calc(9.5rem+env(safe-area-inset-bottom,0px))] lg:pb-24',
  )
  assert.equal(
    panel.resolveStaticIPPanelBottomPaddingClass('vault', true),
    'pb-[calc(6.5rem+env(safe-area-inset-bottom,0px))] lg:pb-24',
  )
})

test('StaticIPBuy degrades gracefully when restored city is delisted and auth flows preserve redirect', async () => {
  const buy = await loadSfcModuleExports('../src/views/StaticIPBuy.vue')
  const catalog = makeSampleCatalog(2)

  const degraded = buy.resolveCatalogSelection(catalog, {
    lineId: 1,
    regionCode: 'ALL',
    countryCode: 'US',
    cityCode: 'DELISTED_CITY',
    bandwidthMbps: 10,
    durationDays: 90,
    quantity: 2,
  })
  assert.equal(degraded.lineId, 1)
  assert.equal(degraded.countryCode, 'US')
  assert.equal(degraded.cityCode, 'LAX')
  assert.equal(degraded.durationDays, 90)
  assert.equal(degraded.quantity, 2)

  const loginSrc = readFileSync(resolve(__dirname, '../src/composables/useLogin.ts'), 'utf8')
  const registerSrc = readFileSync(resolve(__dirname, '../src/composables/useRegister.ts'), 'utf8')
  const routerSrc = readFileSync(resolve(__dirname, '../src/router/index.ts'), 'utf8')
  assert.ok(loginSrc.includes('normalizeSafeInternalRedirect'))
  assert.ok(registerSrc.includes('normalizeSafeInternalRedirect'))
  assert.ok(routerSrc.includes('normalizeSafeInternalRedirect'))
})

test('StaticIPBuy duration cards render duration discount badges and reference prices while coexisting cleanly with member pricing', async () => {
  const { resolveDurationCardDisplay } = await import('../src/utils/staticIp.ts')

  const multiMonthDiscountOnly = resolveDurationCardDisplay(
    {
      available: true,
      stock_status: 'in_stock',
      unit_price: '76.50',
      duration_reference_price: '90.00',
      duration_discount_rate: '85',
    },
    'zh-CN',
  )
  assert.deepEqual(multiMonthDiscountOnly, {
    showOutOfStockBadge: false,
    showMemberBadge: false,
    durationDiscountLabel: '8.5折',
    strikethroughPrice: '90.00',
    strikethroughKind: 'duration_reference',
  })

  const multiMonthDiscountOnlyEn = resolveDurationCardDisplay(
    {
      available: true,
      stock_status: 'in_stock',
      unit_price: '76.50',
      duration_reference_price: '90.00',
      duration_discount_rate: '85',
    },
    'en-US',
  )
  assert.deepEqual(multiMonthDiscountOnlyEn, {
    showOutOfStockBadge: false,
    showMemberBadge: false,
    durationDiscountLabel: '15% OFF',
    strikethroughPrice: '90.00',
    strikethroughKind: 'duration_reference',
  })

  const memberAndDuration = resolveDurationCardDisplay(
    {
      available: true,
      stock_status: 'in_stock',
      unit_price: '68.85',
      original_price: '76.50',
      member_price: '68.85',
      duration_reference_price: '90.00',
      duration_discount_rate: '85',
    },
    'zh-CN',
  )
  assert.deepEqual(memberAndDuration, {
    showOutOfStockBadge: false,
    showMemberBadge: true,
    durationDiscountLabel: '8.5折',
    strikethroughPrice: '76.50',
    strikethroughKind: 'member_original',
  })

  const monthlyNoDiscount = resolveDurationCardDisplay(
    {
      available: true,
      stock_status: 'in_stock',
      unit_price: '30.00',
    },
    'zh-CN',
  )
  assert.deepEqual(monthlyNoDiscount, {
    showOutOfStockBadge: false,
    showMemberBadge: false,
    durationDiscountLabel: null,
    strikethroughPrice: null,
    strikethroughKind: null,
  })

  const outOfStockMultiMonth = resolveDurationCardDisplay(
    {
      available: false,
      stock_status: 'out_of_stock',
      unit_price: '76.50',
      original_price: '80.00',
      member_price: '76.50',
      duration_reference_price: '90.00',
      duration_discount_rate: '85',
    },
    'zh-CN',
  )
  assert.deepEqual(outOfStockMultiMonth, {
    showOutOfStockBadge: true,
    showMemberBadge: false,
    durationDiscountLabel: null,
    strikethroughPrice: null,
    strikethroughKind: null,
  })

  const apiSrc = readFileSync(resolve(__dirname, '../src/api/staticIp.ts'), 'utf8')
  assert.ok(apiSrc.includes('duration_reference_price?: string | null'))
  assert.ok(apiSrc.includes('duration_discount_rate?: string | null'))

  const buySrc = readFileSync(resolve(__dirname, '../src/views/StaticIPBuy.vue'), 'utf8')
  assert.ok(buySrc.includes('resolveDurationCardDisplay'))
  assert.ok(buySrc.includes('data-testid="static-ip-duration-discount-badge"'))
  assert.ok(buySrc.includes('data-testid="static-ip-member-badge"'))
  assert.ok(buySrc.includes("'static-ip-duration-reference-price'"))
  assert.ok(buySrc.includes("'static-ip-original-price'"))
  assert.ok(buySrc.includes("t('staticIpBuy.durationDiscountBadge'"))
  assert.ok(buySrc.includes("t('staticIpBuy.durationReferencePriceSr')"))
  assert.ok(buySrc.includes("t('staticIpBuy.originalPriceSr')"))
})

test('isStaticIPCartItem and hasStaticIPCartItems distinguish static IP cart items from regular products', async () => {
  const { isStaticIPCartItem, hasStaticIPCartItems } = await import('../src/utils/staticIp.ts')

  assert.equal(isStaticIPCartItem(null), false)
  assert.equal(isStaticIPCartItem(undefined), false)
  assert.equal(isStaticIPCartItem({}), false)
  assert.equal(
    isStaticIPCartItem({
      productRoute: '/products/regular-card',
      skuSpecValues: { edition: 'pro' },
    }),
    false,
  )
  assert.equal(
    isStaticIPCartItem({
      skuSpecValues: { country_code: 'US', city_code: 'LAX' },
    }),
    false,
  )

  assert.equal(isStaticIPCartItem({ productRoute: '/static-ips/buy' }), true)
  assert.equal(isStaticIPCartItem({ productRoute: '  /static-ips/buy  ' }), true)
  assert.equal(
    isStaticIPCartItem({
      skuSpecValues: { country_code: 'US', city_code: 'LAX', duration_days: 30 },
    }),
    true,
  )
  assert.equal(
    isStaticIPCartItem({
      skuSpecValues: { proxy_type: 'residential' },
    }),
    true,
  )
  assert.equal(
    isStaticIPCartItem({
      skuSpecValues: { area_code: 'us-lax' },
    }),
    true,
  )
  assert.equal(
    isStaticIPCartItem({
      skuSpecValues: { renew_spec_key: 'res_pro_bw:US:LAX:30d' },
    }),
    true,
  )

  assert.equal(hasStaticIPCartItems(null), false)
  assert.equal(hasStaticIPCartItems(undefined), false)
  assert.equal(hasStaticIPCartItems([]), false)
  assert.equal(
    hasStaticIPCartItems([
      { productRoute: '/products/regular-a', skuSpecValues: { tier: 'basic' } },
      { productRoute: '/products/regular-b', skuSpecValues: null },
    ]),
    false,
  )
  assert.equal(
    hasStaticIPCartItems([
      { productRoute: '/products/regular-a', skuSpecValues: { tier: 'basic' } },
      { productRoute: '/static-ips/buy' },
    ]),
    true,
  )
  assert.equal(
    hasStaticIPCartItems([
      { productRoute: '/products/regular-a' },
      { skuSpecValues: { country_code: 'JP', city_code: 'TYO', duration_days: 90 } },
    ]),
    true,
  )
})

test('resolveStaticIPWalletConfirmPlan requires confirmation only for authenticated static IP wallet deductions', async () => {
  const { resolveStaticIPWalletConfirmPlan } = await import('../src/utils/staticIp.ts')

  assert.deepEqual(
    resolveStaticIPWalletConfirmPlan({
      isStaticIP: false,
      isAuthenticated: true,
      useBalance: true,
      walletPaidCents: 3000,
      onlinePayCents: 0,
    }),
    { required: false },
  )

  assert.deepEqual(
    resolveStaticIPWalletConfirmPlan({
      isStaticIP: true,
      isAuthenticated: false,
      useBalance: true,
      walletPaidCents: 3000,
      onlinePayCents: 0,
    }),
    { required: false },
  )

  assert.deepEqual(
    resolveStaticIPWalletConfirmPlan({
      isStaticIP: true,
      isAuthenticated: true,
      useBalance: false,
      walletPaidCents: 3000,
      onlinePayCents: 0,
    }),
    { required: false },
  )

  assert.deepEqual(
    resolveStaticIPWalletConfirmPlan({
      isStaticIP: true,
      isAuthenticated: true,
      useBalance: true,
      walletPaidCents: 0,
      onlinePayCents: 3000,
    }),
    { required: false },
  )

  assert.deepEqual(
    resolveStaticIPWalletConfirmPlan({
      isStaticIP: true,
      isAuthenticated: true,
      useBalance: true,
      walletPaidCents: -100,
      onlinePayCents: 3000,
    }),
    { required: false },
  )

  assert.deepEqual(
    resolveStaticIPWalletConfirmPlan({
      isStaticIP: true,
      isAuthenticated: true,
      useBalance: true,
      walletPaidCents: Number.NaN,
      onlinePayCents: 0,
    }),
    { required: false },
  )

  assert.deepEqual(
    resolveStaticIPWalletConfirmPlan({
      isStaticIP: true,
      isAuthenticated: true,
      useBalance: true,
      walletPaidCents: 3000,
      onlinePayCents: 0,
    }),
    { required: true, mode: 'wallet_only' },
  )

  assert.deepEqual(
    resolveStaticIPWalletConfirmPlan({
      isStaticIP: true,
      isAuthenticated: true,
      useBalance: true,
      walletPaidCents: 1000,
      onlinePayCents: 2000,
    }),
    { required: true, mode: 'wallet_and_online' },
  )
})

test('buildStaticIPWalletConfirmOptions maps wallet_only and wallet_and_online copy keys with amounts', async () => {
  const { buildStaticIPWalletConfirmOptions } = await import('../src/utils/staticIp.ts')
  const calls: Array<{ key: string; params?: Record<string, unknown> }> = []
  const fakeT = (key: string, params?: Record<string, unknown>) => {
    calls.push({ key, params })
    return params ? `${key}:${JSON.stringify(params)}` : key
  }

  const walletOnly = buildStaticIPWalletConfirmOptions({
    t: fakeT,
    mode: 'wallet_only',
    walletAmount: '¥30.00',
    onlineAmount: '¥0.00',
    totalAmount: '¥30.00',
  })
  assert.equal(walletOnly.title, 'staticIpBuy.walletConfirm.title')
  assert.equal(walletOnly.confirmText, 'staticIpBuy.walletConfirm.confirmButton')
  assert.equal(walletOnly.cancelText, 'common.cancel')
  assert.ok(walletOnly.message.startsWith('staticIpBuy.walletConfirm.walletOnlyMessage:'))
  assert.deepEqual(calls.find((c) => c.key === 'staticIpBuy.walletConfirm.walletOnlyMessage')?.params, {
    walletAmount: '¥30.00',
    totalAmount: '¥30.00',
  })

  calls.length = 0
  const mixed = buildStaticIPWalletConfirmOptions({
    t: fakeT,
    mode: 'wallet_and_online',
    walletAmount: '¥10.00',
    onlineAmount: '¥20.00',
    totalAmount: '¥30.00',
  })
  assert.ok(mixed.message.startsWith('staticIpBuy.walletConfirm.mixedMessage:'))
  assert.deepEqual(calls.find((c) => c.key === 'staticIpBuy.walletConfirm.mixedMessage')?.params, {
    walletAmount: '¥10.00',
    onlineAmount: '¥20.00',
    totalAmount: '¥30.00',
  })
})

test('resolveLineMinMonthlyPrice computes O(N) minimum available country price with unavailable fallback', async () => {
  const buy = await loadSfcModuleExports('../src/views/StaticIPBuy.vue')

  assert.equal(buy.resolveLineMinMonthlyPrice(null), null)
  assert.equal(buy.resolveLineMinMonthlyPrice({ countries: [] }), null)

  assert.equal(
    buy.resolveLineMinMonthlyPrice({
      countries: [
        { available: false, min_monthly_price: '12.00' },
        { available: true, min_monthly_price: '48.50' },
        { available: true, min_monthly_price: '36.00' },
        { available: true, min_monthly_price: null },
      ],
    }),
    '36.00',
  )

  assert.equal(
    buy.resolveLineMinMonthlyPrice({
      countries: [
        { available: false, min_monthly_price: '28.00' },
        { available: false, min_monthly_price: '19.50' },
      ],
    }),
    '19.50',
  )

  assert.equal(
    buy.resolveLineMinMonthlyPrice({
      countries: [
        { available: true, min_monthly_price: '0' },
        { available: true, min_monthly_price: 'invalid' },
      ],
    }),
    null,
  )
})

test('resolveProductLineDisplayMeta extracts localized metadata, renew cutoff hours, and graceful legacy fallbacks', async () => {
  const buy = await loadSfcModuleExports('../src/views/StaticIPBuy.vue')

  const highSpeedLine = {
    description: { 'zh-CN': '旧描述', 'en-US': 'Legacy description' },
    renew_cutoff_minutes: 60,
    capability_contract: {
      badge_text: { 'zh-CN': '高速推荐', 'zh-TW': '高速推薦', 'en-US': 'High Speed' },
      badge_style: 'primary',
      bandwidth_label: { 'zh-CN': '高速带宽 · 不限速', 'zh-TW': '高速頻寬 · 不限速', 'en-US': 'High-Speed Unthrottled' },
      bandwidth_desc: {
        'zh-CN': '原生独享 ISP 住宅网络，无 10 Mbps 限速瓶颈。',
        'en-US': 'Dedicated ISP link with no 10 Mbps cap.',
      },
      use_case: {
        'zh-CN': '适合直播推流、高清视频',
        'en-US': 'Built for live streaming and HD video',
      },
      protocols: ['http', 'https', 'socks5', 'HTTP'],
      high_bandwidth: true,
      supports_change_password: true,
      supports_change_bandwidth: false,
      whitelist: false,
      supports_udp: false,
    },
    countries: [
      {
        cities: [{ skus: [{ bandwidth_mbps: 0 }] }],
      },
    ],
  }

  const zhMeta = buy.resolveProductLineDisplayMeta(highSpeedLine, 'zh-CN')
  assert.deepEqual(zhMeta, {
    badgeText: '高速推荐',
    badgeStyle: 'primary',
    bandwidthLabel: '高速带宽 · 不限速',
    bandwidthDesc: '原生独享 ISP 住宅网络，无 10 Mbps 限速瓶颈。',
    useCase: '适合直播推流、高清视频',
    highBandwidth: true,
    protocols: ['HTTP', 'HTTPS', 'SOCKS5'],
    renewCutoffHours: 1,
    minBandwidthMbps: null,
    supportsChangePassword: true,
    supportsChangeBandwidth: false,
    whitelist: false,
    supportsUdp: false,
  })

  const enMeta = buy.resolveProductLineDisplayMeta(highSpeedLine, 'en-US')
  assert.equal(enMeta.badgeText, 'High Speed')
  assert.equal(enMeta.bandwidthLabel, 'High-Speed Unthrottled')
  assert.equal(enMeta.useCase, 'Built for live streaming and HD video')

  const legacyLine = {
    description: { 'zh-CN': '标准住宅描述', 'en-US': 'Standard residential' },
    capability_contract: {
      supports_udp: true,
      supports_change_bandwidth: true,
    },
    countries: [
      {
        cities: [
          {
            skus: [{ bandwidth_mbps: 20 }, { bandwidth_mbps: 10 }],
          },
        ],
      },
    ],
  }

  const legacyMeta = buy.resolveProductLineDisplayMeta(legacyLine, 'zh-CN')
  assert.deepEqual(legacyMeta, {
    badgeText: '',
    badgeStyle: 'neutral',
    bandwidthLabel: '',
    bandwidthDesc: '',
    useCase: '标准住宅描述',
    highBandwidth: false,
    protocols: ['SOCKS5', 'HTTP(S)'],
    renewCutoffHours: 12,
    minBandwidthMbps: 10,
    supportsChangePassword: false,
    supportsChangeBandwidth: true,
    whitelist: false,
    supportsUdp: true,
  })

  const partialHourLine = { renew_cutoff_minutes: 90, capability_contract: {}, countries: [] }
  assert.equal(buy.resolveProductLineDisplayMeta(partialHourLine, 'zh-CN').renewCutoffHours, 2)
})

test('shouldShowLineComparisonToggle enables comparison only when >= 2 lines exist and StaticIPBuy wires redesign hooks cleanly', async () => {
  const buy = await loadSfcModuleExports('../src/views/StaticIPBuy.vue')

  assert.equal(buy.shouldShowLineComparisonToggle(null), false)
  assert.equal(buy.shouldShowLineComparisonToggle([]), false)
  assert.equal(buy.shouldShowLineComparisonToggle([{ id: 1 }]), false)
  assert.equal(buy.shouldShowLineComparisonToggle([{ id: 1 }, { id: 2 }]), true)

  const buySrc = readFileSync(resolve(__dirname, '../src/views/StaticIPBuy.vue'), 'utf8')
  assert.ok(buySrc.includes('data-testid="static-ip-line-compare-toggle"'))
  assert.ok(buySrc.includes('data-testid="static-ip-line-compare-table"'))
  assert.ok(buySrc.includes('data-testid="static-ip-high-bandwidth-banner"'))
  assert.ok(buySrc.includes('data-testid="static-ip-summary-high-bandwidth-badge"'))
  assert.ok(buySrc.includes('data-testid="static-ip-info-strip-bandwidth"'))
  assert.ok(!buySrc.includes('proxy-cheap'), 'StaticIPBuy.vue must never hardcode supplier slug proxy-cheap')
  assert.ok(!buySrc.includes('service_tier'), 'StaticIPBuy.vue must never reference internal matching key service_tier')
})
