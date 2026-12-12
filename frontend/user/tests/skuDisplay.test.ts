import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  buildSkuDisplayText,
  buildSkuDisplayTextFromSnapshot,
  formatSkuSpecValues,
  resolveCountryDisplayName,
} from '../src/utils/sku.ts'

const __dirname = dirname(fileURLToPath(import.meta.url))

const INTERNAL_LEAK_TOKENS = [
  'renew_spec_key',
  'pricing_mode',
  'connection_id',
  'renew_plan_id',
  'provider_plan_id',
  'target_instance_ids',
  'external_instance_ids',
  'local_sku_id',
  'route_id',
  'offer_key',
  'spec_key',
  'next_spec_key',
]

function assertNoInternalLeak(output: string) {
  for (const token of INTERNAL_LEAK_TOKENS) {
    assert.equal(output.includes(token), false, `Output "${output}" leaked internal key "${token}"`)
  }
}

test('buildSkuDisplayText formats static IP purchase specs cleanly across all 3 locales and strips internal keys', () => {
  const specValues = {
    country_code: 'US',
    city_code: 'LAX',
    bandwidth_mbps: 10,
    duration_days: 30,
    renew_spec_key: 'res_pro_bw:US:LAX:10m',
    pricing_mode: 'fixed',
    connection_id: 9,
    local_sku_id: 42,
    route_id: 'r-1',
    offer_key: 'offer-us-lax',
    spec_key: 'us-lax-10m',
  }

  const zhCN = buildSkuDisplayText({ specValues, locale: 'zh-CN' })
  const zhTW = buildSkuDisplayText({ specValues, locale: 'zh-TW' })
  const enUS = buildSkuDisplayText({ specValues, locale: 'en-US' })

  assert.equal(zhCN, '美国 / 洛杉矶 · 10 Mbps · 30 天')
  assert.equal(zhTW, '美國 / 洛杉磯 · 10 Mbps · 30 天')
  assert.equal(enUS, 'United States / Los Angeles · 10 Mbps · 30 days')

  assertNoInternalLeak(zhCN)
  assertNoInternalLeak(zhTW)
  assertNoInternalLeak(enUS)
})

test('buildSkuDisplayText omits bandwidth when 0 and prefers explicit localized country/city names', () => {
  const customSpec = {
    country_code: 'FR',
    country_name: { 'zh-CN': '法国', 'zh-TW': '法國', 'en-US': 'France' },
    city_code: 'MRS',
    city_name: { 'zh-CN': '马赛', 'zh-TW': '馬賽', 'en-US': 'Marseille' },
    bandwidth_mbps: 0,
    duration_days: 30,
  }

  assert.equal(buildSkuDisplayText({ specValues: customSpec, locale: 'zh-CN' }), '法国 / 马赛 · 30 天')
  assert.equal(buildSkuDisplayText({ specValues: customSpec, locale: 'zh-TW' }), '法國 / 馬賽 · 30 天')
  assert.equal(buildSkuDisplayText({ specValues: customSpec, locale: 'en-US' }), 'France / Marseille · 30 days')

  const plainNameSpec = {
    country_code: 'SG',
    country_name: '新加坡',
    city_code: 'SIN',
    city_name: '新加坡',
    bandwidth_mbps: 0,
    duration_days: 90,
  }
  assert.equal(buildSkuDisplayText({ specValues: plainNameSpec, locale: 'zh-CN' }), '新加坡 · 90 天')

  const unknownCitySpec = {
    country_code: 'US',
    city_code: 'PDX',
    bandwidth_mbps: 0,
    duration_days: 30,
  }
  assert.equal(buildSkuDisplayText({ specValues: unknownCitySpec, locale: 'zh-CN' }), '美国 / PDX · 30 天')
})

test('buildSkuDisplayTextFromSnapshot formats purchase, renew, and change_bandwidth snapshots without internal metadata', () => {
  const purchaseSnapshot = {
    sku_id: 101,
    sku_code: 'US-LAX-10M-30D',
    spec_values: {
      country_code: 'US',
      city_code: 'LAX',
      bandwidth_mbps: 10,
      duration_days: 30,
      renew_spec_key: 'res:US:LAX:10m',
    },
  }
  assert.equal(
    buildSkuDisplayTextFromSnapshot(purchaseSnapshot, { locale: 'zh-CN' }),
    '美国 / 洛杉矶 · 10 Mbps · 30 天',
  )

  const singleRenewSnapshot = {
    action: 'renew',
    connection_id: 3,
    renew_plan_id: 12,
    provider_plan_id: 'plan-30d',
    duration_days: 30,
    target_instance_ids: [10],
    external_instance_ids: ['ext-10'],
  }
  const batchRenewSnapshot = {
    ...singleRenewSnapshot,
    target_instance_ids: [10, 11, 12],
    external_instance_ids: ['ext-10', 'ext-11', 'ext-12'],
  }

  const singleZhCN = buildSkuDisplayTextFromSnapshot(singleRenewSnapshot, { locale: 'zh-CN' })
  const batchZhCN = buildSkuDisplayTextFromSnapshot(batchRenewSnapshot, { locale: 'zh-CN' })
  const batchZhTW = buildSkuDisplayTextFromSnapshot(batchRenewSnapshot, { locale: 'zh-TW' })
  const batchEnUS = buildSkuDisplayTextFromSnapshot(batchRenewSnapshot, { locale: 'en-US' })

  assert.equal(singleZhCN, '静态 IP 续费 · 30 天')
  assert.equal(batchZhCN, '静态 IP 续费 · 30 天 · 3 台')
  assert.equal(batchZhTW, '靜態 IP 續費 · 30 天 · 3 台')
  assert.equal(batchEnUS, 'Static IP Renewal · 30 days · 3 IPs')
  assertNoInternalLeak(batchZhCN)
  assertNoInternalLeak(batchEnUS)

  const bwSnapshot = {
    action: 'change_bandwidth',
    connection_id: 3,
    instance_id: 5,
    external_instance_id: 'ext-5',
    previous_mbps: 10,
    target_mbps: 20,
    next_spec_key: 'res:US:LAX:20m',
    remaining_days: 15,
    step_mbps: 5,
    steps: 2,
  }
  const bwZhCN = buildSkuDisplayTextFromSnapshot(bwSnapshot, { locale: 'zh-CN' })
  const bwZhTW = buildSkuDisplayTextFromSnapshot(bwSnapshot, { locale: 'zh-TW' })
  const bwEnUS = buildSkuDisplayTextFromSnapshot(bwSnapshot, { locale: 'en-US' })

  assert.equal(bwZhCN, '静态 IP 升配带宽 · 20 Mbps')
  assert.equal(bwZhTW, '靜態 IP 升配頻寬 · 20 Mbps')
  assert.equal(bwEnUS, 'Static IP Bandwidth Upgrade · 20 Mbps')
  assertNoInternalLeak(bwZhCN)
  assertNoInternalLeak(bwEnUS)

  const bwFallbackSnapshot = {
    action: 'change_bandwidth',
    mbps: 50,
  }
  assert.equal(
    buildSkuDisplayTextFromSnapshot(bwFallbackSnapshot, { locale: 'zh-CN' }),
    '静态 IP 升配带宽 · 50 Mbps',
  )
})

test('formatSkuSpecValues preserves normal product specs while stripping internal keys', () => {
  const normal = formatSkuSpecValues({
    套餐: '专业版',
    时长: '年付',
    pricing_mode: 'fixed',
    connection_id: 4,
    route_id: 'r-2',
  }, 'zh-CN')
  assert.equal(normal, '套餐:专业版 / 时长:年付')
  assertNoInternalLeak(normal)
})

test('StaticIPBuy cart payload includes localized country_name and city_name alongside codes', () => {
  const src = readFileSync(resolve(__dirname, '../src/views/StaticIPBuy.vue'), 'utf8')
  assert.ok(src.includes('country_name: country.name'), 'StaticIPBuy.vue must include country_name in skuSpecValues')
  assert.ok(src.includes('city_name: city.name'), 'StaticIPBuy.vue must include city_name in skuSpecValues')
})

test('resolveCountryDisplayName and buildSkuDisplayText localize RANDOM, canonical HK/TW/MO/KR/AE, non-catalog codes, and preserve custom names', () => {
  assert.equal(
    buildSkuDisplayText({
      specValues: { country_code: 'US', city_code: 'RANDOM', duration_days: 30 },
      locale: 'zh-CN',
    }),
    '美国 / 随机城市 · 30 天',
  )
  assert.equal(
    buildSkuDisplayText({
      specValues: { country_code: 'US', country_name: 'United States', city_code: 'RANDOM', duration_days: 30 },
      locale: 'zh-TW',
    }),
    '美國 / 隨機城市 · 30 天',
  )
  assert.equal(
    buildSkuDisplayText({
      specValues: { country_code: 'GB', city_code: 'RANDOM', duration_days: 30 },
      locale: 'en-US',
    }),
    'United Kingdom / Random City · 30 days',
  )
  assert.equal(
    resolveCountryDisplayName('CZ', { 'zh-CN': 'CZ', 'zh-TW': 'CZ', 'en-US': 'CZ' }, 'zh-CN'),
    '捷克',
  )
  assert.equal(
    resolveCountryDisplayName('CZ', { 'zh-CN': 'Czechia', 'zh-TW': 'Czechia', 'en-US': 'Czechia' }, 'zh-CN'),
    '捷克',
  )
  assert.equal(resolveCountryDisplayName('HK', '', 'zh-CN'), '中国香港')
  assert.equal(resolveCountryDisplayName('HK', '', 'zh-TW'), '中國香港')
  assert.equal(resolveCountryDisplayName('HK', '', 'en-US'), 'Hong Kong')
  assert.equal(resolveCountryDisplayName('TW', '', 'zh-CN'), '中国台湾')
  assert.equal(resolveCountryDisplayName('MO', '', 'zh-TW'), '中國澳門')
  assert.equal(resolveCountryDisplayName('KR', '', 'zh-TW'), '韓國')
  assert.equal(resolveCountryDisplayName('AE', '', 'zh-TW'), '阿聯酋')
  assert.equal(resolveCountryDisplayName('US', '美国（原生住宅）', 'zh-CN'), '美国（原生住宅）')
  assert.equal(resolveCountryDisplayName('ZZ', '', 'zh-CN'), 'ZZ')
})
