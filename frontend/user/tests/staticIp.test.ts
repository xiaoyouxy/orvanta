import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { performance } from 'node:perf_hooks'
import { resolve, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  STATIC_IP_NOTE_MAX_LENGTH,
  STATIC_IP_STATUS_VARIANT_MAP,
  buildProxyClientGuideSnippets,
  buildStaticIPCopyFields,
  calculateRenewTotalAmount,
  countUnicodeRunes,
  escapeCSVCell,
  evaluateStaticIPPostPaymentPoll,
  formatBatchProxyText,
  formatExpiryCountdown,
  formatProxyString,
  formatStaticIPHostPort,
  formatStaticIPRegion,
  formatStaticIPsCSV,
  getAvailableStaticIPPorts,
  getStaticIPSourceType,
  getStaticIPStatusVariant,
  getSupportedOperations,
  hasStaticIPCredentials,
  isInstanceRenewable,
  isManualRenewalAwaitingFulfillment,
  isManualStaticIP,
  isProxyFormatProtocolMismatch,
  isStaticIPFulfillment,
  isStaticIPFulfillmentContext,
  isStaticIPOrderItem,
  isStaticIPOrderRecord,
  isStaticIPReleased,
  maskProxyString,
  normalizeStaticIPNoteInput,
  parseStaticIPDelivery,
  resolveBatchRenewEligibility,
  resolveInstanceProxyFormat,
  resolvePortForFormat,
  resolveSingleRenewPlans,
  resolveStaticIPPendingOperationState,
  resolveStaticIPPostPaymentTimeoutState,
  resolveStaticIPRenewCutoffHours,
  resolveStaticIPRenewDisabledReason,
  selectBatchRenewableGroup,
} from '../src/utils/staticIp.ts'
import type { StaticIPCapabilities, StaticIPInstanceData, StaticIPRenewPlanData } from '../src/api/types.ts'

const __dirname = dirname(fileURLToPath(import.meta.url))

function makeCapabilities(overrides: Partial<StaticIPCapabilities> = {}): StaticIPCapabilities {
  return {
    supports_catalog_sync: true,
    supports_renew: true,
    supports_change_password: false,
    supports_change_bandwidth: false,
    supports_replace_ip: false,
    supports_per_ip_whitelist: false,
    supports_cancel_order: false,
    supports_webhook: false,
    idempotent_on_req_order_no: true,
    ...overrides,
  }
}

function makePlan(id: number, overrides: Partial<StaticIPRenewPlanData> = {}): StaticIPRenewPlanData {
  return {
    id,
    provider_plan_id: `plan-${id}`,
    name: `${id * 30} Days`,
    duration_days: id * 30,
    price_amount: '9.90',
    currency: 'USD',
    sort_order: id,
    ...overrides,
  }
}

function makeInstance(overrides: Partial<StaticIPInstanceData> = {}): StaticIPInstanceData {
  return {
    id: 1,
    user_id: 10,
    order_id: 100,
    order_no: 'ORD-100',
    connection_id: 7,
    provider_protocol: 'test_provider',
    local_product_id: 1,
    local_sku_id: 1,
    spec_key: 'us-nyc',
    external_instance_id: 'ext-1',
    proxy_type: 'static_isp',
    area_code: 'NA',
    area_name: 'North America',
    country_code: 'US',
    country_name: 'United States',
    city_code: 'NYC',
    city_name: 'New York',
    host: 'proxy.example.com',
    exit_ip: '203.0.113.10',
    port: '1080',
    username: 'user01',
    password: 'p@ss:word/1',
    protocol: 'socks5',
    status: 'active',
    native_type: 1,
    mbps: 100,
    is_special_offer: false,
    activated_at: '2026-01-01T00:00:00Z',
    expire_at: '2026-02-01T00:00:00Z',
    last_synced_at: '2026-01-02T00:00:00Z',
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-02T00:00:00Z',
    capabilities: makeCapabilities(),
    can_renew: true,
    renew_plans: [makePlan(1), makePlan(2)],
    ...overrides,
  }
}

test('formatProxyString handles colon, http, and socks5 formats with auth and special characters', () => {
  const item = {
    host: 'proxy.example.com',
    exit_ip: '203.0.113.10',
    port: '8080',
    username: 'alice+1',
    password: 'p@ss:word/1',
  }

  assert.equal(formatProxyString(item, 'colon'), 'proxy.example.com:8080:alice+1:p@ss:word/1')
  assert.equal(formatProxyString(item, 'http'), 'http://alice%2B1:p%40ss%3Aword%2F1@proxy.example.com:8080')
  assert.equal(formatProxyString(item, 'socks5'), 'socks5://alice%2B1:p%40ss%3Aword%2F1@proxy.example.com:8080')
})

test('formatProxyString falls back to exit_ip and gracefully handles missing credentials', () => {
  const item = {
    host: '',
    exit_ip: '198.51.100.25',
    port: '3128',
    username: '',
    password: '',
  }

  assert.equal(formatProxyString(item, 'colon'), '198.51.100.25:3128')
  assert.equal(formatProxyString(item, 'http'), 'http://198.51.100.25:3128')
  assert.equal(formatProxyString(item, 'socks5'), 'socks5://198.51.100.25:3128')
  assert.equal(formatProxyString({}, 'colon'), '')
})

test('maskProxyString hides password while preserving format and username', () => {
  const item = {
    host: '198.51.100.25',
    port: '1080',
    username: 'bob',
    password: 'secret-value',
  }

  assert.equal(maskProxyString(item, 'colon'), '198.51.100.25:1080:bob:••••••••')
  assert.equal(maskProxyString(item, 'http'), 'http://bob:••••••••@198.51.100.25:1080')
  assert.equal(maskProxyString(item, 'socks5'), 'socks5://bob:••••••••@198.51.100.25:1080')
})

test('resolveInstanceProxyFormat resolves auto mode by instance protocol and respects explicit modes', () => {
  assert.equal(resolveInstanceProxyFormat('auto', 'socks5'), 'socks5')
  assert.equal(resolveInstanceProxyFormat('auto', 'SOCKS5'), 'socks5')
  assert.equal(resolveInstanceProxyFormat('auto', ' socks5h '), 'socks5')
  assert.equal(resolveInstanceProxyFormat('auto', 'http'), 'http')
  assert.equal(resolveInstanceProxyFormat('auto', 'HTTP'), 'http')
  assert.equal(resolveInstanceProxyFormat('auto', 'https'), 'http')
  assert.equal(resolveInstanceProxyFormat('auto', 'http/socks5'), 'colon')
  assert.equal(resolveInstanceProxyFormat('auto', 'SOCKS5+HTTP'), 'colon')
  assert.equal(resolveInstanceProxyFormat('auto', ''), 'colon')
  assert.equal(resolveInstanceProxyFormat('auto', null), 'colon')
  assert.equal(resolveInstanceProxyFormat('auto', undefined), 'colon')
  assert.equal(resolveInstanceProxyFormat('auto', 'wireguard'), 'colon')

  assert.equal(resolveInstanceProxyFormat('colon', 'socks5'), 'colon')
  assert.equal(resolveInstanceProxyFormat('http', 'socks5'), 'http')
  assert.equal(resolveInstanceProxyFormat('socks5', 'http'), 'socks5')
})

test('isProxyFormatProtocolMismatch flags only explicit single-protocol mismatches', () => {
  assert.equal(isProxyFormatProtocolMismatch('http', 'socks5'), true)
  assert.equal(isProxyFormatProtocolMismatch('http', 'SOCKS5'), true)
  assert.equal(isProxyFormatProtocolMismatch('socks5', 'http'), true)
  assert.equal(isProxyFormatProtocolMismatch('socks5', 'HTTPS'), true)

  assert.equal(isProxyFormatProtocolMismatch('auto', 'socks5'), false)
  assert.equal(isProxyFormatProtocolMismatch('auto', 'http'), false)
  assert.equal(isProxyFormatProtocolMismatch('colon', 'socks5'), false)
  assert.equal(isProxyFormatProtocolMismatch('colon', 'http'), false)
  assert.equal(isProxyFormatProtocolMismatch('http', 'http'), false)
  assert.equal(isProxyFormatProtocolMismatch('socks5', 'socks5'), false)
  assert.equal(isProxyFormatProtocolMismatch('http', 'http/socks5'), false)
  assert.equal(isProxyFormatProtocolMismatch('socks5', 'http/socks5'), false)
  assert.equal(isProxyFormatProtocolMismatch('http', ''), false)
  assert.equal(isProxyFormatProtocolMismatch('socks5', null), false)
  assert.equal(isProxyFormatProtocolMismatch('http', 'unknown'), false)
})

test('parseStaticIPDelivery parses purchase, renew, and rejects non-static-ip fulfillments', () => {
  assert.equal(parseStaticIPDelivery(null), null)
  assert.equal(parseStaticIPDelivery({ delivery_data: { schema: 'other_v1', items: [] } }), null)
  assert.equal(isStaticIPFulfillment({ payload: 'plain text key' }), false)

  const purchase = parseStaticIPDelivery({
    delivery_data: {
      schema: 'static_ip_v1',
      items: [
        {
          external_instance_id: 'ext-1',
          country_name: 'Japan',
          city_name: 'Tokyo',
          host: 'jp.proxy.test',
          exit_ip: '203.0.113.55',
          port: '1080',
          username: 'u1',
          password: 'p1',
          protocol: 'socks5',
          status: 'active',
          mbps: 50,
          expire_at: '2026-06-01T00:00:00Z',
        },
      ],
    },
  })

  assert.ok(purchase)
  assert.equal(purchase.action, 'purchase')
  assert.equal(purchase.renewReceipt, null)
  assert.equal(purchase.items.length, 1)
  assert.equal(purchase.items[0]!.exit_ip, '203.0.113.55')
  assert.equal(purchase.items[0]!.mbps, 50)

  const renew = parseStaticIPDelivery({
    delivery_data: {
      schema: 'static_ip_v1',
      action: 'renew',
      renew_receipt: {
        operation_id: 99,
        duration_days: 30,
        quantity: 2,
      },
      items: [
        {
          instance_id: 12,
          external_instance_id: 'ext-12',
          exit_ip: '203.0.113.12',
          previous_expire_at: '2026-05-01T00:00:00Z',
          expire_at: '2026-05-31T00:00:00Z',
          status: 'active',
        },
      ],
    },
  })

  assert.ok(renew)
  assert.equal(renew.action, 'renew')
  assert.equal(renew.renewReceipt?.duration_days, 30)
  assert.equal(renew.items[0]!.previous_expire_at, '2026-05-01T00:00:00Z')
})

test('formatExpiryCountdown distinguishes active, expiring_soon, expired, and unknown', () => {
  const now = Date.parse('2026-05-01T00:00:00Z')

  assert.deepEqual(formatExpiryCountdown(null, now), { state: 'unknown', days: 0, hours: 0, minutes: 0 })
  assert.deepEqual(formatExpiryCountdown('invalid-date', now), { state: 'unknown', days: 0, hours: 0, minutes: 0 })

  const expired = formatExpiryCountdown('2026-04-30T23:59:00Z', now)
  assert.deepEqual(expired, { state: 'expired', days: 0, hours: 0, minutes: 0 })

  const expiringSoon = formatExpiryCountdown('2026-05-03T05:30:00Z', now)
  assert.deepEqual(expiringSoon, { state: 'expiring_soon', days: 2, hours: 5, minutes: 30 })

  const active = formatExpiryCountdown('2026-05-20T12:15:00Z', now)
  assert.deepEqual(active, { state: 'active', days: 19, hours: 12, minutes: 15 })
})

test('STATIC_IP_STATUS_VARIANT_MAP covers all six backend statuses', () => {
  assert.equal(STATIC_IP_STATUS_VARIANT_MAP.active, 'success')
  assert.equal(STATIC_IP_STATUS_VARIANT_MAP.expiring_soon, 'warning')
  assert.equal(STATIC_IP_STATUS_VARIANT_MAP.expired, 'danger')
  assert.equal(STATIC_IP_STATUS_VARIANT_MAP.failed, 'danger')
  assert.equal(STATIC_IP_STATUS_VARIANT_MAP.provisioning, 'info')
  assert.equal(STATIC_IP_STATUS_VARIANT_MAP.released, 'neutral')
  assert.equal(getStaticIPStatusVariant('unknown_status'), 'neutral')
})

test('resolveBatchRenewEligibility validates empty, single, batch, cross-connection, non-renewable, and plan intersection', () => {
  assert.deepEqual(resolveBatchRenewEligibility([]), {
    eligible: false,
    reason: 'empty',
    commonPlans: [],
  })

  const inst1 = makeInstance({
    id: 1,
    connection_id: 7,
    renew_plans: [makePlan(2, { sort_order: 2 }), makePlan(1, { sort_order: 1 })],
  })
  const inst2 = makeInstance({
    id: 2,
    connection_id: 7,
    renew_plans: [makePlan(2, { sort_order: 2 }), makePlan(3, { sort_order: 3 })],
  })

  const single = resolveBatchRenewEligibility([inst1])
  assert.equal(single.eligible, true)
  assert.equal(single.connectionId, 7)
  assert.deepEqual(single.commonPlans.map((p) => p.id), [1, 2])

  const sameConnBatch = resolveBatchRenewEligibility([inst1, inst2])
  assert.equal(sameConnBatch.eligible, true)
  assert.equal(sameConnBatch.connectionId, 7)
  assert.deepEqual(sameConnBatch.commonPlans.map((p) => p.id), [2])

  const crossConn = resolveBatchRenewEligibility([inst1, makeInstance({ id: 3, connection_id: 8 })])
  assert.equal(crossConn.eligible, false)
  assert.equal(crossConn.reason, 'mixed_connection')

  const noCommonPlan = resolveBatchRenewEligibility([
    inst1,
    makeInstance({ id: 4, connection_id: 7, renew_plans: [makePlan(9)] }),
  ])
  assert.equal(noCommonPlan.eligible, false)
  assert.equal(noCommonPlan.reason, 'no_common_plan')
  assert.equal(noCommonPlan.connectionId, 7)

  const cannotRenewFlag = resolveBatchRenewEligibility([makeInstance({ id: 5, can_renew: false })])
  assert.equal(cannotRenewFlag.eligible, false)
  assert.equal(cannotRenewFlag.reason, 'not_renewable')

  const unsupportedCapability = resolveBatchRenewEligibility([
    makeInstance({ id: 6, capabilities: makeCapabilities({ supports_renew: false }) }),
  ])
  assert.equal(unsupportedCapability.eligible, false)
  assert.equal(unsupportedCapability.reason, 'not_renewable')

  const releasedStatus = resolveBatchRenewEligibility([makeInstance({ id: 7, status: 'released' })])
  assert.equal(releasedStatus.eligible, false)
  assert.equal(releasedStatus.reason, 'not_renewable')
  assert.equal(isInstanceRenewable(makeInstance({ id: 8, status: 'failed' })), false)
})

test('getSupportedOperations returns only true capabilities and calculateRenewTotalAmount preserves decimals', () => {
  assert.deepEqual(
    getSupportedOperations(makeCapabilities({ supports_renew: true, supports_replace_ip: true, supports_catalog_sync: false, idempotent_on_req_order_no: false })),
    ['supports_renew', 'supports_replace_ip'],
  )
  assert.deepEqual(getSupportedOperations(null), [])
  assert.equal(calculateRenewTotalAmount('9.99', 3), '29.97')
  assert.equal(calculateRenewTotalAmount('12', 4), '48.00')
  assert.equal(formatStaticIPRegion({ country_name: 'Singapore', city_name: 'Singapore' }, 'en-US'), 'Singapore')
  assert.equal(formatStaticIPRegion({ country_code: 'US', city_name: 'Los Angeles' }, 'zh-CN'), '美国 / Los Angeles')
  assert.equal(formatStaticIPRegion({ country_code: 'US', city_code: 'RANDOM' }, 'zh-CN'), '美国 / 随机城市')
  assert.equal(formatStaticIPRegion({ country_code: 'US', city_code: 'RANDOM' }, 'zh-TW'), '美國 / 隨機城市')
  assert.equal(formatStaticIPRegion({ country_code: 'US', city_code: 'RANDOM' }, 'en-US'), 'United States / Random City')
  assert.equal(formatStaticIPRegion({ country_code: 'HK', country_name: 'Hong Kong' }, 'zh-CN'), '中国香港')
  assert.equal(formatStaticIPRegion({ country_code: 'TW', country_name: 'Taiwan' }, 'zh-TW'), '中國台灣')
  assert.equal(formatStaticIPRegion({ country_code: 'MO' }, 'zh-CN'), '中国澳门')
  assert.equal(formatStaticIPRegion({ country_code: 'KR' }, 'zh-TW'), '韓國')
  assert.equal(formatStaticIPRegion({ country_code: 'AE' }, 'zh-TW'), '阿聯酋')
  assert.equal(formatStaticIPRegion({ country_code: 'CZ', country_name: 'Czechia' }, 'zh-CN'), '捷克')
  assert.equal(formatStaticIPRegion({ country_code: 'US', country_name: '美国（原生住宅）' }, 'zh-CN'), '美国（原生住宅）')
  assert.equal(formatStaticIPRegion({ country_code: 'ZZ' }, 'zh-CN'), 'ZZ')
})

function collectLeafKeys(obj: unknown, prefix = ''): Map<string, unknown> {
  const result = new Map<string, unknown>()
  if (!obj || typeof obj !== 'object' || Array.isArray(obj)) {
    result.set(prefix, obj)
    return result
  }
  for (const [key, value] of Object.entries(obj as Record<string, unknown>)) {
    const next = prefix ? `${prefix}.${key}` : key
    if (value && typeof value === 'object' && !Array.isArray(value)) {
      for (const [childKey, childVal] of collectLeafKeys(value, next)) {
        result.set(childKey, childVal)
      }
    } else {
      result.set(next, value)
    }
  }
  return result
}

test('3-locale i18n parity for staticIp namespace and personalCenter.tabs.staticIps', () => {
  const locales = ['zh-CN', 'zh-TW', 'en-US'] as const
  const loaded = Object.fromEntries(
    locales.map((loc) => {
      const filePath = resolve(__dirname, `../src/i18n/locales/${loc}.json`)
      return [loc, JSON.parse(readFileSync(filePath, 'utf8')) as Record<string, any>]
    }),
  ) as Record<(typeof locales)[number], Record<string, any>>

  for (const loc of locales) {
    const tabLabel = loaded[loc]?.personalCenter?.tabs?.staticIps
    assert.equal(typeof tabLabel, 'string', `${loc} missing personalCenter.tabs.staticIps`)
    assert.ok(tabLabel.trim().length > 0, `${loc} personalCenter.tabs.staticIps is empty`)
    assert.ok(loaded[loc]?.staticIp && typeof loaded[loc].staticIp === 'object', `${loc} missing staticIp namespace`)
  }

  const keyMaps = Object.fromEntries(
    locales.map((loc) => [loc, collectLeafKeys(loaded[loc].staticIp, 'staticIp')]),
  ) as Record<(typeof locales)[number], Map<string, unknown>>

  const baseKeys = Array.from(keyMaps['zh-CN'].keys()).sort()
  assert.ok(baseKeys.length > 0, 'staticIp namespace should have keys')

  for (const loc of locales) {
    const locKeys = Array.from(keyMaps[loc].keys()).sort()
    assert.deepEqual(locKeys, baseKeys, `${loc} staticIp keys diverge from zh-CN`)
    for (const key of locKeys) {
      const value = keyMaps[loc].get(key)
      assert.equal(typeof value, 'string', `${loc} ${key} must be a string`)
      assert.ok((value as string).trim().length > 0, `${loc} ${key} must be non-empty`)
    }
  }
})

test('isStaticIPOrderItem recognizes purchase, renew, and bandwidth change snapshots', () => {
  assert.equal(isStaticIPOrderItem(null), false)
  assert.equal(isStaticIPOrderItem({ sku_snapshot: { spec_values: { plan: 'basic' } } }), false)
  assert.equal(isStaticIPOrderItem({ sku_snapshot: { action: 'change_bandwidth' } }), true)
  assert.equal(isStaticIPOrderItem({ sku_snapshot: { action: 'renew' } }), true)
  assert.equal(isStaticIPOrderItem({ sku_snapshot: { instance_id: 9, next_spec_key: 'res:US:LAX:20m' } }), true)
  assert.equal(isStaticIPOrderItem({ sku_snapshot: { renew_plan_id: 3 } }), true)
  assert.equal(isStaticIPOrderItem({ sku_snapshot: { spec_values: { renew_spec_key: 'res:US:LAX:10m' } } }), true)
  assert.equal(
    isStaticIPOrderItem({
      sku_snapshot: { spec_values: { country_code: 'US', city_code: 'LAX', duration_days: 30 } },
    }),
    true,
  )
})

test('isStaticIPFulfillmentContext and isStaticIPOrderRecord inspect parent, children, and extra items', () => {
  assert.equal(isStaticIPFulfillmentContext(null, [{ sku_snapshot: { action: 'change_bandwidth' } }]), true)
  assert.equal(isStaticIPFulfillmentContext(null, [{ sku_snapshot: {} }]), false)
  assert.equal(isStaticIPOrderRecord(null), false)
  assert.equal(
    isStaticIPOrderRecord({
      children: [{ items: [{ sku_snapshot: { action: 'change_bandwidth' } }] }],
    }),
    true,
  )
  assert.equal(
    isStaticIPOrderRecord({ items: [] }, [{ sku_snapshot: { renew_plan_id: 5 } }]),
    true,
  )
  assert.equal(isStaticIPOrderRecord({ items: [{ sku_snapshot: { spec_values: { color: 'blue' } } }] }), false)
})

test('released static IP instances redact credentials, suppress broken host:port strings, and preserve redacted delivery rows', () => {
  assert.equal(isStaticIPReleased('released'), true)
  assert.equal(isStaticIPReleased('active'), false)

  const releasedWithLegacyFields = makeInstance({ status: 'released' })
  assert.equal(formatProxyString(releasedWithLegacyFields, 'colon'), '')
  assert.equal(maskProxyString(releasedWithLegacyFields, 'socks5'), '')
  assert.equal(formatStaticIPHostPort(releasedWithLegacyFields), '')

  assert.equal(formatStaticIPHostPort({ host: '', exit_ip: '', port: '1080', status: 'active' }), '')
  assert.equal(formatStaticIPHostPort({ host: '', exit_ip: '', port: '', status: 'released' }), '')
  assert.equal(formatStaticIPHostPort({ host: 'proxy.example.com', port: '1080', status: 'active' }), 'proxy.example.com:1080')

  const parsedRedacted = parseStaticIPDelivery({
    delivery_data: {
      schema: 'static_ip_v1',
      action: 'purchase',
      items: [
        {
          instance_id: 99,
          country_code: 'US',
          city_code: 'LAX',
          host: '',
          exit_ip: '',
          port: '',
          username: '',
          password: '',
          status: 'released',
        },
      ],
    },
  })
  assert.ok(parsedRedacted)
  assert.equal(parsedRedacted.items.length, 1)
  assert.equal(parsedRedacted.items[0]?.status, 'released')
  assert.equal(formatProxyString(parsedRedacted.items[0], 'colon'), '')
  assert.equal(formatStaticIPHostPort(parsedRedacted.items[0]), '')
})

test('static IP user note helpers count Unicode runes and validate max length', () => {
  assert.equal(STATIC_IP_NOTE_MAX_LENGTH, 255)
  assert.equal(countUnicodeRunes(''), 0)
  assert.equal(countUnicodeRunes(null), 0)
  assert.equal(countUnicodeRunes(undefined), 0)
  assert.equal(countUnicodeRunes('abc'), 3)
  assert.equal(countUnicodeRunes('主账号🚀🔥'), 5)

  assert.deepEqual(normalizeStaticIPNoteInput('  US-Shop 主号 🚀  '), {
    value: 'US-Shop 主号 🚀',
    runeCount: 12,
    valid: true,
  })
  assert.deepEqual(normalizeStaticIPNoteInput('   '), {
    value: '',
    runeCount: 0,
    valid: true,
  })

  const exactMax = `${'备'.repeat(254)}🚀`
  assert.deepEqual(normalizeStaticIPNoteInput(` ${exactMax} `), {
    value: exactMax,
    runeCount: 255,
    valid: true,
  })

  const tooLong = `${'备'.repeat(254)}🚀🔥`
  assert.deepEqual(normalizeStaticIPNoteInput(tooLong), {
    value: tooLong,
    runeCount: 256,
    valid: false,
  })
})

test('StaticIPPanel wires updateUserStaticIPNote with IME-safe inline editing controls', () => {
  const panelSrc = readFileSync(resolve(__dirname, '../src/components/StaticIPPanel.vue'), 'utf8')
  const apiSrc = readFileSync(resolve(__dirname, '../src/api/staticIp.ts'), 'utf8')

  assert.ok(apiSrc.includes('export const updateUserStaticIPNote'), 'staticIp.ts must export updateUserStaticIPNote')
  assert.ok(apiSrc.includes("userApi.patch(`/static-ips/${id}/note`"), 'updateUserStaticIPNote must PATCH /static-ips/:id/note')
  assert.ok(panelSrc.includes('updateUserStaticIPNote('), 'StaticIPPanel.vue must call updateUserStaticIPNote')
  assert.ok(panelSrc.includes('event.isComposing || event.keyCode === 229'), 'StaticIPPanel.vue must guard Enter with IME composition check')
  assert.ok(panelSrc.includes('data-testid="static-ip-note-edit-btn"'))
  assert.ok(panelSrc.includes('data-testid="static-ip-note-input"'))
  const noteInputMatch = panelSrc.match(/<input\b[^>]*data-testid="static-ip-note-input"[^>]*>/)
  assert.ok(noteInputMatch, 'StaticIPPanel.vue must render static-ip-note-input')
  assert.ok(
    !/:?maxlength\s*=/.test(noteInputMatch[0]),
    'static-ip-note-input must not bind maxlength so astral emoji notes are counted by Unicode runes',
  )
  assert.ok(panelSrc.includes('data-testid="static-ip-note-save-btn"'))
  assert.ok(panelSrc.includes('data-testid="static-ip-note-cancel-btn"'))
  assert.ok(panelSrc.includes('data-testid="static-ip-note-clear-btn"'))
})

test('formatBatchProxyText filters released and credential-less instances and formats auto/colon/http/socks5', () => {
  const socksInst = makeInstance({
    id: 1,
    host: 'socks.example.com',
    port: '1080',
    username: 'u1',
    password: 'p@1',
    protocol: 'socks5',
    status: 'active',
  })
  const httpInst = makeInstance({
    id: 2,
    host: 'http.example.com',
    port: '8080',
    username: 'u2',
    password: 'p:2',
    protocol: 'http',
    status: 'expiring_soon',
  })
  const mixedInst = makeInstance({
    id: 3,
    host: 'dual.example.com',
    port: '9000',
    username: 'u3',
    password: 'p3',
    protocol: 'http/socks5',
    status: 'active',
  })
  const releasedInst = makeInstance({
    id: 4,
    host: 'released.example.com',
    port: '1080',
    username: 'u4',
    password: 'p4',
    protocol: 'socks5',
    status: 'released',
  })
  const provisioningWithoutCreds = makeInstance({
    id: 5,
    host: '',
    exit_ip: '',
    port: '',
    username: '',
    password: '',
    status: 'provisioning',
  })

  const items = [socksInst, httpInst, mixedInst, releasedInst, provisioningWithoutCreds]

  assert.equal(hasStaticIPCredentials(socksInst), true)
  assert.equal(hasStaticIPCredentials(releasedInst), false)
  assert.equal(hasStaticIPCredentials(provisioningWithoutCreds), false)

  assert.equal(
    formatBatchProxyText(items, 'auto'),
    [
      'socks5://u1:p%401@socks.example.com:1080',
      'http://u2:p%3A2@http.example.com:8080',
      'dual.example.com:9000:u3:p3',
    ].join('\n'),
  )
  assert.equal(
    formatBatchProxyText(items, 'colon'),
    [
      'socks.example.com:1080:u1:p@1',
      'http.example.com:8080:u2:p:2',
      'dual.example.com:9000:u3:p3',
    ].join('\n'),
  )
  assert.equal(
    formatBatchProxyText(items, 'http'),
    [
      'http://u1:p%401@socks.example.com:1080',
      'http://u2:p%3A2@http.example.com:8080',
      'http://u3:p3@dual.example.com:9000',
    ].join('\n'),
  )
  assert.equal(
    formatBatchProxyText(items, 'socks5'),
    [
      'socks5://u1:p%401@socks.example.com:1080',
      'socks5://u2:p%3A2@http.example.com:8080',
      'socks5://u3:p3@dual.example.com:9000',
    ].join('\n'),
  )
  assert.equal(formatBatchProxyText([releasedInst, provisioningWithoutCreds], 'auto'), '')
})

test('escapeCSVCell neutralizes spreadsheet formula prefixes and applies RFC 4180 quoting', () => {
  assert.equal(escapeCSVCell(null), '')
  assert.equal(escapeCSVCell(undefined), '')
  assert.equal(escapeCSVCell('plain-text'), 'plain-text')
  assert.equal(escapeCSVCell('=CMD()'), "'=CMD()")
  assert.equal(escapeCSVCell('  =1+1'), "'  =1+1")
  assert.equal(escapeCSVCell('+1'), "'+1")
  assert.equal(escapeCSVCell('-2'), "'-2")
  assert.equal(escapeCSVCell('@SUM(A1:A2)'), "'@SUM(A1:A2)")
  assert.equal(escapeCSVCell('\tcalc'), "'\tcalc")
  assert.equal(escapeCSVCell('\rcalc'), "\"'\rcalc\"")
  assert.equal(escapeCSVCell('a,b'), '"a,b"')
  assert.equal(escapeCSVCell('say "hi"'), '"say ""hi"""')
  assert.equal(escapeCSVCell('line1\nline2'), '"line1\nline2"')
  assert.equal(escapeCSVCell('=HYPERLINK("http://x","click")'), '"\'=HYPERLINK(""http://x"",""click"")"')
})

function parseCsvRows(csvWithoutBom: string): string[][] {
  const rows: string[][] = []
  let row: string[] = []
  let cell = ''
  let inQuotes = false
  for (let i = 0; i < csvWithoutBom.length; i += 1) {
    const ch = csvWithoutBom[i]!
    if (inQuotes) {
      if (ch === '"') {
        if (csvWithoutBom[i + 1] === '"') {
          cell += '"'
          i += 1
        } else {
          inQuotes = false
        }
      } else {
        cell += ch
      }
    } else if (ch === '"') {
      inQuotes = true
    } else if (ch === ',') {
      row.push(cell)
      cell = ''
    } else if (ch === '\r' && csvWithoutBom[i + 1] === '\n') {
      row.push(cell)
      rows.push(row)
      row = []
      cell = ''
      i += 1
    } else if (ch === '\n') {
      row.push(cell)
      rows.push(row)
      row = []
      cell = ''
    } else {
      cell += ch
    }
  }
  row.push(cell)
  rows.push(row)
  return rows
}

test('formatStaticIPsCSV emits UTF-8 BOM, 12 aligned columns, skips released items, and neutralizes note formulas', () => {
  const inst1 = makeInstance({
    id: 11,
    external_instance_id: 'ext-11',
    user_note: 'Shop A, "Main"',
    protocol: 'socks5',
    status: 'active',
  })
  const inst2 = makeInstance({
    id: 12,
    external_instance_id: 'ext-12',
    user_note: '=CMD()|note',
    protocol: 'http',
    status: 'expiring_soon',
  })
  const released = makeInstance({
    id: 13,
    external_instance_id: 'ext-13',
    status: 'released',
  })

  const csv = formatStaticIPsCSV([inst1, inst2, released], 'auto')
  assert.equal(csv.startsWith('\uFEFF'), true)

  const parsed = parseCsvRows(csv.slice(1))
  assert.equal(parsed.length, 3)
  assert.equal(parsed[0]!.length, 12)
  assert.equal(parsed[1]!.length, 12)
  assert.equal(parsed[2]!.length, 12)

  assert.equal(parsed[1]![0], 'ext-11')
  assert.equal(parsed[1]![1], 'Shop A, "Main"')
  assert.equal(parsed[1]![2], 'United States / New York')
  assert.equal(parsed[1]![9], 'socks5://user01:p%40ss%3Aword%2F1@proxy.example.com:1080')
  assert.equal(parsed[2]![0], 'ext-12')
  assert.equal(parsed[2]![1], "'=CMD()|note")
  assert.equal(parsed[2]![9], 'http://user01:p%40ss%3Aword%2F1@proxy.example.com:1080')

  const zhCsv = formatStaticIPsCSV([
    makeInstance({
      id: 14,
      external_instance_id: 'ext-14',
      country_code: 'US',
      country_name: '',
      city_code: 'RANDOM',
      city_name: '',
      protocol: 'http',
      status: 'active',
    }),
  ], 'auto', undefined, 'zh-CN')
  const zhParsed = parseCsvRows(zhCsv.slice(1))
  assert.equal(zhParsed[1]![2], '美国 / 随机城市')
})

test('buildProxyClientGuideSnippets builds IPv4, IPv6, URL-encoded credentials, masked previews, and HTTP/SOCKS5 CLI snippets', () => {
  const ipv4Inst = makeInstance({
    host: 'proxy.example.com',
    exit_ip: '203.0.113.10',
    port: '1080',
    username: 'user+1',
    password: "p@ss:word/1'q",
    protocol: 'socks5',
    user_note: 'US Shop',
  })

  const guide = buildProxyClientGuideSnippets(ipv4Inst)
  assert.ok(guide)
  assert.equal(guide.protocol, 'socks5')
  assert.equal(guide.hasPassword, true)
  assert.equal(guide.fingerprint.proxyType, 'SOCKS5')
  assert.equal(guide.fingerprint.colonLine.value, "proxy.example.com:1080:user+1:p@ss:word/1'q")
  assert.equal(guide.fingerprint.colonLine.maskedValue, 'proxy.example.com:1080:user+1:••••••••')
  assert.ok(guide.fingerprint.fieldsBlock.maskedValue.includes('Password: ••••••••'))
  assert.ok(!guide.fingerprint.fieldsBlock.maskedValue.includes("p@ss:word/1'q"))

  assert.equal(
    guide.extension.httpUrl.value,
    "http://user%2B1:p%40ss%3Aword%2F1'q@proxy.example.com:1080",
  )
  assert.equal(
    guide.extension.socks5Url.value,
    "socks5://user%2B1:p%40ss%3Aword%2F1'q@proxy.example.com:1080",
  )
  assert.equal(
    guide.client.shadowrocketUri.value,
    "socks://user%2B1:p%40ss%3Aword%2F1'q@proxy.example.com:1080#US%20Shop",
  )
  assert.equal(
    guide.client.v2raynUri.value,
    "socks5://user%2B1:p%40ss%3Aword%2F1'q@proxy.example.com:1080#US%20Shop",
  )
  assert.ok(guide.client.clashYaml.value.includes('type: socks5'))
  assert.ok(guide.client.clashYaml.value.includes('server: "proxy.example.com"'))
  assert.ok(guide.client.clashYaml.value.includes('port: 1080'))
  assert.ok(guide.client.clashYaml.value.includes('udp: true'))
  assert.ok(guide.client.clashYaml.maskedValue.includes('password: "••••••••"'))
  assert.ok(!guide.client.clashYaml.maskedValue.includes("p@ss:word/1'q"))

  assert.ok(guide.cli.curlHttp.value.includes("curl -x 'http://user%2B1:p%40ss%3Aword%2F1'\\''q@proxy.example.com:1080'"))
  assert.ok(guide.cli.curlSocks5.value.includes("curl -x 'socks5://user%2B1:p%40ss%3Aword%2F1'\\''q@proxy.example.com:1080'"))
  assert.ok(guide.cli.pythonHttp.value.includes('import requests'))
  assert.ok(guide.cli.pythonHttp.value.includes('"http": proxy'))
  assert.ok(guide.cli.pythonHttp.value.includes('http://user%2B1:p%40ss%3Aword%2F1'))
  assert.ok(guide.cli.pythonSocks5.value.includes('socks5://user%2B1:p%40ss%3Aword%2F1'))
  assert.ok(!guide.cli.pythonSocks5.maskedValue.includes("p@ss:word/1'q"))

  const ipv6HttpInst = makeInstance({
    host: '2001:db8::1',
    exit_ip: '2001:db8::1',
    port: '8080',
    username: 'u:v',
    password: 'p#w/1',
    protocol: 'http',
    user_note: '',
  })
  const ipv6Guide = buildProxyClientGuideSnippets(ipv6HttpInst)
  assert.ok(ipv6Guide)
  assert.equal(ipv6Guide.protocol, 'http')
  assert.equal(ipv6Guide.bracketedHost, '[2001:db8::1]')
  assert.ok(ipv6Guide.client.shadowrocketUri.value.startsWith('http://u%3Av:p%23w%2F1@[2001:db8::1]:8080#'))
  assert.ok(ipv6Guide.client.v2raynUri.value.startsWith('http://u%3Av:p%23w%2F1@[2001:db8::1]:8080#'))
  assert.ok(ipv6Guide.client.clashYaml.value.includes('server: "2001:db8::1"'))
  assert.ok(!ipv6Guide.client.clashYaml.value.includes('udp: true'))
  assert.ok(ipv6Guide.cli.curlHttp.value.includes('http://u%3Av:p%23w%2F1@[2001:db8::1]:8080'))
  assert.ok(ipv6Guide.cli.curlSocks5.value.includes('socks5://u%3Av:p%23w%2F1@[2001:db8::1]:8080'))

  const bracketedIpv6Guide = buildProxyClientGuideSnippets(makeInstance({
    host: '[2001:db8::1]',
    exit_ip: '2001:db8::1',
    port: '8080',
    protocol: 'http',
  }))
  assert.ok(bracketedIpv6Guide)
  assert.equal(bracketedIpv6Guide.bracketedHost, '[2001:db8::1]')
  assert.ok(bracketedIpv6Guide.client.clashYaml.value.includes('  server: "2001:db8::1"'))
  assert.ok(!bracketedIpv6Guide.client.clashYaml.value.includes('[2001:db8::1]'))
  assert.ok(!bracketedIpv6Guide.client.v2raynUri.value.includes('[['))

  const hashHostGuide = buildProxyClientGuideSnippets(makeInstance({
    host: 'proxy#node.example.com',
    port: '1080',
    protocol: 'socks5',
  }))
  assert.ok(hashHostGuide)
  assert.ok(hashHostGuide.client.clashYaml.value.includes('  server: "proxy#node.example.com"'))

  const newlineHostGuide = buildProxyClientGuideSnippets(makeInstance({
    host: 'proxy.example.com\ninjected: true',
    port: '1080',
    protocol: 'socks5',
  }))
  assert.ok(newlineHostGuide)
  assert.ok(newlineHostGuide.client.clashYaml.value.includes('  server: "proxy.example.com\\ninjected: true"'))
  assert.ok(!newlineHostGuide.client.clashYaml.value.split('\n').some((line) => line.trim() === 'injected: true'))

  assert.equal(buildProxyClientGuideSnippets(makeInstance({ status: 'released' })), null)
  assert.equal(buildProxyClientGuideSnippets(makeInstance({ host: '', exit_ip: '' })), null)
})

test('buildStaticIPCopyFields emits 7 copy fields with masked secrets and real copy values', () => {
  const fields = buildStaticIPCopyFields(makeInstance({
    host: 'proxy.example.com',
    exit_ip: '203.0.113.10',
    port: '1080',
    username: 'user01',
    password: 'secret-value',
  }))

  assert.deepEqual(
    fields.map((f) => f.key),
    ['host', 'exit-ip', 'port', 'username', 'password', 'http-url', 'socks5-url'],
  )
  const passwordField = fields.find((f) => f.key === 'password')!
  assert.equal(passwordField.value, 'secret-value')
  assert.equal(passwordField.maskedValue, '••••••••')
  assert.equal(passwordField.isSecret, true)

  const httpField = fields.find((f) => f.key === 'http-url')!
  assert.equal(httpField.value, 'http://user01:secret-value@proxy.example.com:1080')
  assert.equal(httpField.maskedValue, 'http://user01:••••••••@proxy.example.com:1080')

  assert.deepEqual(buildStaticIPCopyFields(makeInstance({ status: 'released' })), [])
})

test('200-instance TXT and CSV batch export completes under 50ms with verified output', () => {
  const dataset: StaticIPInstanceData[] = Array.from({ length: 200 }, (_, idx) =>
    makeInstance({
      id: idx + 1,
      external_instance_id: `ext-${idx + 1}`,
      host: `node-${idx + 1}.proxy.example.com`,
      exit_ip: `203.0.113.${(idx % 250) + 1}`,
      port: String(10000 + idx),
      username: `user_${idx + 1}`,
      password: `p@ss_${idx + 1}/#`,
      protocol: idx % 2 === 0 ? 'socks5' : 'http',
      user_note: idx % 10 === 0 ? `=SHOP-${idx}, "VIP"` : `Shop-${idx}`,
    }),
  )

  const txt = formatBatchProxyText(dataset, 'auto')
  const txtLines = txt.split('\n')
  assert.equal(txtLines.length, 200)

  const startMs = performance.now()
  const csv = formatStaticIPsCSV(dataset, 'auto')
  const elapsedMs = performance.now() - startMs

  assert.equal(csv.startsWith('\uFEFF'), true)
  const rows = parseCsvRows(csv.slice(1))
  assert.equal(rows.length, 201)
  assert.equal(rows[0]!.length, 12)
  assert.equal(rows[1]![1], '\'=SHOP-0, "VIP"')
  assert.equal(rows[200]![0], 'ext-200')
  assert.ok(elapsedMs < 50, `Expected 200-item CSV generation < 50ms, got ${elapsedMs.toFixed(2)}ms`)
})

test('P1-4 components satisfy native dialog and accessibility wiring contracts', () => {
  const panelSrc = readFileSync(resolve(__dirname, '../src/components/StaticIPPanel.vue'), 'utf8')
  const cardSrc = readFileSync(resolve(__dirname, '../src/components/StaticIPDeliveryCard.vue'), 'utf8')
  const fieldsSrc = readFileSync(resolve(__dirname, '../src/components/StaticIPCredentialFields.vue'), 'utf8')
  const guideSrc = readFileSync(resolve(__dirname, '../src/components/StaticIPClientGuideDialog.vue'), 'utf8')

  assert.ok(panelSrc.includes('data-testid="static-ip-select-all-btn"'))
  assert.ok(panelSrc.includes('data-testid="static-ip-select-renewable-btn"'))
  assert.ok(panelSrc.includes('data-testid="static-ip-batch-copy-btn"'))
  assert.ok(panelSrc.includes('data-testid="static-ip-batch-export-txt-btn"'))
  assert.ok(panelSrc.includes('data-testid="static-ip-batch-export-csv-btn"'))
  assert.ok(panelSrc.includes('data-testid="static-ip-client-guide-btn"'))
  assert.ok(panelSrc.includes('StaticIPCredentialFields'))
  assert.ok(cardSrc.includes('StaticIPCredentialFields'))
  assert.ok(fieldsSrc.includes(':data-testid="`static-ip-copy-field-${field.key}`"'))
  assert.ok(fieldsSrc.includes('role="status"'))

  assert.ok(guideSrc.includes('<dialog'))
  assert.ok(guideSrc.includes('data-testid="static-ip-client-guide-dialog"'))
  assert.ok(guideSrc.includes('closedby="any"'))
  assert.ok(guideSrc.includes('aria-labelledby="static-ip-client-guide-title"'))
  assert.ok(guideSrc.includes('dialog.showModal()'))
  assert.ok(guideSrc.includes("dialog.returnValue = ''"))
  assert.ok(guideSrc.includes('overscroll-behavior: contain'))
  assert.ok(!guideSrc.includes('role="dialog"'))
  assert.ok(!guideSrc.includes('aria-modal'))
  assert.ok(guideSrc.includes('role="status"'))
})

test('P1-9 selection query serialization, draft TTL, and safe internal redirect normalization', async () => {
  const {
    STATIC_IP_BUY_DRAFT_KEY,
    STATIC_IP_BUY_DRAFT_TTL_MS,
    buildStaticIPBuyRedirectPath,
    consumeStaticIPBuySelectionDraft,
    normalizeSafeInternalRedirect,
    parseStaticIPBuySelectionQuery,
    saveStaticIPBuySelectionDraft,
    serializeStaticIPBuySelectionQuery,
  } = await import('../src/utils/staticIp.ts')

  const original = {
    lineId: 2,
    regionCode: 'AP',
    countryCode: 'JP',
    cityCode: 'OSA',
    bandwidthMbps: 20,
    durationDays: 90,
    quantity: 3,
  }
  const encoded = serializeStaticIPBuySelectionQuery(original)
  assert.deepEqual(encoded, {
    line: '2',
    region: 'AP',
    country: 'JP',
    city: 'OSA',
    bw: '20',
    duration: '90',
    qty: '3',
  })
  assert.deepEqual(parseStaticIPBuySelectionQuery(encoded), original)

  const sanitized = parseStaticIPBuySelectionQuery({
    line: '-1',
    bw: '0',
    duration: 'abc',
    qty: '999999',
    country: ' us ',
  })
  assert.deepEqual(sanitized, { countryCode: 'US' })

  assert.equal(
    buildStaticIPBuyRedirectPath(original, { template: 'vault', qty: '1' }),
    '/static-ips/buy?template=vault&line=2&region=AP&country=JP&city=OSA&bw=20&duration=90&qty=3',
  )

  const backing = new Map<string, string>()
  const fakeStorage = {
    getItem: (k: string) => backing.get(k) ?? null,
    setItem: (k: string, v: string) => { backing.set(k, v) },
    removeItem: (k: string) => { backing.delete(k) },
  }
  const t0 = 1_700_000_000_000
  assert.equal(saveStaticIPBuySelectionDraft(original, fakeStorage, t0), true)
  assert.ok(backing.has(STATIC_IP_BUY_DRAFT_KEY))
  assert.deepEqual(consumeStaticIPBuySelectionDraft(t0 + 5_000, fakeStorage), original)
  assert.equal(backing.has(STATIC_IP_BUY_DRAFT_KEY), false)
  assert.equal(consumeStaticIPBuySelectionDraft(t0 + 6_000, fakeStorage), null)

  saveStaticIPBuySelectionDraft(original, fakeStorage, t0)
  assert.equal(consumeStaticIPBuySelectionDraft(t0 + STATIC_IP_BUY_DRAFT_TTL_MS + 1, fakeStorage), null)
  assert.equal(backing.has(STATIC_IP_BUY_DRAFT_KEY), false)

  assert.equal(normalizeSafeInternalRedirect('/static-ips/buy?line=1&country=US'), '/static-ips/buy?line=1&country=US')
  assert.equal(normalizeSafeInternalRedirect('https://evil.com/phish'), null)
  assert.equal(normalizeSafeInternalRedirect('http://evil.com/phish'), null)
  assert.equal(normalizeSafeInternalRedirect('//evil.com/phish'), null)
  assert.equal(normalizeSafeInternalRedirect('/\\evil.com/phish'), null)
  assert.equal(normalizeSafeInternalRedirect('javascript:alert(1)'), null)
  assert.equal(normalizeSafeInternalRedirect(''), null)
})

test('P1-10 post-purchase order detection, payment navigation, and bounded poller cleanup', async () => {
  const {
    createStaticIPPostPaymentPoller,
    isStaticIPPostPurchaseActionOrder,
    resolveStaticIPPaymentNavigation,
  } = await import('../src/utils/staticIp.ts')

  const renewOrder = {
    order_no: 'DJ-REN-100',
    items: [{ sku_snapshot: { renew_plan_id: 5, target_instance_ids: [11] } }],
  }
  const upgradeOrder = {
    order_no: 'DJ-UPG-101',
    items: [{ sku_snapshot: { next_spec_key: 'res:US:LAX:20m', target_instance_ids: [11] } }],
  }
  const initialPurchaseOrder = {
    order_no: 'DJ-BUY-102',
    items: [{ sku_snapshot: { spec_values: { renew_spec_key: 'res:US:LAX:10m' } } }],
  }
  const regularOrder = {
    order_no: 'DJ-REG-103',
    items: [{ sku_snapshot: { spec_values: { tier: 'gold' } } }],
  }

  assert.equal(isStaticIPPostPurchaseActionOrder(renewOrder), true)
  assert.equal(isStaticIPPostPurchaseActionOrder(upgradeOrder), true)
  assert.equal(isStaticIPPostPurchaseActionOrder(initialPurchaseOrder), false)
  assert.equal(isStaticIPPostPurchaseActionOrder(regularOrder), false)

  const navRenewWithQuery = resolveStaticIPPaymentNavigation({
    order: renewOrder,
    isGuest: false,
    returnToQuery: '/me/static-ips',
  })
  assert.equal(navRenewWithQuery.backLink, '/me/static-ips')
  assert.equal(navRenewWithQuery.backLabelKey, 'payment.backToStaticIps')
  assert.deepEqual(navRenewWithQuery.postPayTarget, {
    path: '/me/static-ips',
    query: { from_order: 'DJ-REN-100' },
  })
  assert.equal(navRenewWithQuery.redirectsToStaticIPs, true)

  const navRenewNoQuery = resolveStaticIPPaymentNavigation({
    order: renewOrder,
    isGuest: false,
    returnToQuery: '',
  })
  assert.equal(navRenewNoQuery.backLink, '/me/static-ips')
  assert.equal(navRenewNoQuery.redirectsToStaticIPs, true)

  const navUpgradeNoQuery = resolveStaticIPPaymentNavigation({
    order: upgradeOrder,
    isGuest: false,
  })
  assert.equal(navUpgradeNoQuery.backLink, '/me/static-ips')
  assert.equal(navUpgradeNoQuery.redirectsToStaticIPs, true)

  const navInitialBuy = resolveStaticIPPaymentNavigation({
    order: initialPurchaseOrder,
    isGuest: false,
  })
  assert.equal(navInitialBuy.backLink, '/me/orders')
  assert.equal(navInitialBuy.backLabelKey, 'payment.backToOrders')
  assert.deepEqual(navInitialBuy.postPayTarget, {
    name: 'order-detail',
    params: { order_no: 'DJ-BUY-102' },
  })
  assert.equal(navInitialBuy.redirectsToStaticIPs, false)

  const navGuest = resolveStaticIPPaymentNavigation({
    order: renewOrder,
    isGuest: true,
    returnToQuery: '/me/static-ips',
  })
  assert.equal(navGuest.backLink, '/guest/orders')
  assert.equal(navGuest.redirectsToStaticIPs, false)

  const navEvil = resolveStaticIPPaymentNavigation({
    order: regularOrder,
    isGuest: false,
    returnToQuery: 'https://evil.com/me/static-ips',
  })
  assert.equal(navEvil.backLink, '/me/orders')
  assert.equal(navEvil.redirectsToStaticIPs, false)

  const scheduled: Array<() => void> = []
  let clearedCount = 0
  let settledResult: boolean | null = null
  const poller = createStaticIPPostPaymentPoller({
    maxAttempts: 3,
    intervalMs: 2000,
    poll: async () => false,
    onSettled: (ok) => { settledResult = ok },
    setTimer: (fn) => {
      scheduled.push(fn)
      return scheduled.length as unknown as ReturnType<typeof setTimeout>
    },
    clearTimer: () => { clearedCount += 1 },
  })
  poller.start()
  await Promise.resolve()
  assert.equal(poller.getAttempts(), 1)
  assert.equal(scheduled.length, 1)
  scheduled.shift()!()
  await Promise.resolve()
  assert.equal(poller.getAttempts(), 2)
  scheduled.shift()!()
  await Promise.resolve()
  assert.equal(poller.getAttempts(), 3)
  assert.equal(poller.isRunning(), false)
  assert.equal(settledResult, false)

  const scheduledStop: Array<() => void> = []
  const pollerStop = createStaticIPPostPaymentPoller({
    maxAttempts: 10,
    intervalMs: 2000,
    poll: async () => false,
    setTimer: (fn) => {
      scheduledStop.push(fn)
      return scheduledStop.length as unknown as ReturnType<typeof setTimeout>
    },
    clearTimer: () => { clearedCount += 1 },
  })
  pollerStop.start()
  await Promise.resolve()
  assert.equal(pollerStop.isRunning(), true)
  pollerStop.stop()
  assert.equal(pollerStop.isRunning(), false)
  assert.ok(clearedCount >= 1)

  for (const rel of ['../src/views/Payment.vue', '../src/templates/vault/Payment.vue', '../src/templates/atelier/Payment.vue']) {
    const src = readFileSync(resolve(__dirname, rel), 'utf8')
    assert.ok(src.includes('backLabelKey'), `${rel} must bind backLabelKey`)
    assert.ok(src.includes('data-testid="payment-static-ip-banner"'), `${rel} must preserve payment-static-ip-banner`)
    assert.ok(src.includes('data-testid="payment-static-ip-link"'), `${rel} must preserve payment-static-ip-link`)
  }
})

test('formatDurationDiscountBadge formats localized duration discounts and rejects invalid or sub-1% rates', async () => {
  const { formatDurationDiscountBadge } = await import('../src/utils/staticIp.ts')

  assert.equal(formatDurationDiscountBadge('85', 'zh-CN'), '8.5折')
  assert.equal(formatDurationDiscountBadge('90', 'zh-CN'), '9折')
  assert.equal(formatDurationDiscountBadge('91.3', 'zh-CN'), '9.1折')
  assert.equal(formatDurationDiscountBadge(85, 'zh-TW'), '8.5折')
  assert.equal(formatDurationDiscountBadge('90', 'zh-TW'), '9折')
  assert.equal(formatDurationDiscountBadge('91.3', 'zh-TW'), '9.1折')

  assert.equal(formatDurationDiscountBadge('85', 'en-US'), '15% OFF')
  assert.equal(formatDurationDiscountBadge('90', 'en-US'), '10% OFF')
  assert.equal(formatDurationDiscountBadge('91.3', 'en-US'), '9% OFF')
  assert.equal(formatDurationDiscountBadge('99', 'en-US'), '1% OFF')
  assert.equal(formatDurationDiscountBadge('99', 'zh-CN'), '9.9折')

  assert.equal(formatDurationDiscountBadge('99.5', 'zh-CN'), null)
  assert.equal(formatDurationDiscountBadge('99.5', 'en-US'), null)
  assert.equal(formatDurationDiscountBadge('100', 'zh-CN'), null)
  assert.equal(formatDurationDiscountBadge('100', 'en-US'), null)
  assert.equal(formatDurationDiscountBadge('105', 'zh-CN'), null)
  assert.equal(formatDurationDiscountBadge('0', 'zh-CN'), null)
  assert.equal(formatDurationDiscountBadge('-15', 'en-US'), null)
  assert.equal(formatDurationDiscountBadge('', 'zh-CN'), null)
  assert.equal(formatDurationDiscountBadge('abc', 'en-US'), null)
  assert.equal(formatDurationDiscountBadge(undefined, 'zh-CN'), null)
  assert.equal(formatDurationDiscountBadge(null, 'en-US'), null)

  assert.equal(
    formatDurationDiscountBadge('85', 'en-US', (v) => `SAVE ${v}%`),
    'SAVE 15%',
  )
})

test('static IP renew and bandwidth-change order payloads attach affiliate attribution fields', async () => {
  const {
    buildStaticIPBandwidthChangeOrderPayload,
    buildStaticIPRenewOrderPayload,
  } = await import('../src/utils/staticIp.ts')

  assert.deepEqual(
    buildStaticIPRenewOrderPayload(
      { instance_ids: [11, 12], renew_plan_id: 5 },
      { code: 'AFF2026', visitorKey: 'vk_abc123' },
    ),
    {
      instance_ids: [11, 12],
      renew_plan_id: 5,
      affiliate_code: 'AFF2026',
      affiliate_visitor_key: 'vk_abc123',
    },
  )

  assert.deepEqual(
    buildStaticIPRenewOrderPayload(
      { instance_ids: [11], renew_plan_id: 5 },
      { code: '', visitorKey: '' },
    ),
    {
      instance_ids: [11],
      renew_plan_id: 5,
      affiliate_code: undefined,
      affiliate_visitor_key: undefined,
    },
  )

  assert.deepEqual(
    buildStaticIPBandwidthChangeOrderPayload(20, { code: 'AFF2026', visitorKey: 'vk_abc123' }),
    {
      target_mbps: 20,
      affiliate_code: 'AFF2026',
      affiliate_visitor_key: 'vk_abc123',
    },
  )

  assert.deepEqual(
    buildStaticIPBandwidthChangeOrderPayload(20, { code: '', visitorKey: '' }),
    {
      target_mbps: 20,
      affiliate_code: undefined,
      affiliate_visitor_key: undefined,
    },
  )

  const apiSrc = readFileSync(resolve(__dirname, '../src/api/staticIp.ts'), 'utf8')
  assert.ok(
    apiSrc.includes("from '../utils/affiliate'"),
    'staticIp API must import affiliate helpers from ../utils/affiliate',
  )
  assert.ok(
    apiSrc.includes('buildStaticIPBandwidthChangeOrderPayload') && apiSrc.includes('buildStaticIPRenewOrderPayload'),
    'staticIp API must build renew and bandwidth-change payloads with affiliate attribution',
  )
  assert.ok(
    apiSrc.includes('getAffiliateCode()') && apiSrc.includes('getAffiliateVisitorKey()'),
    'staticIp API must read affiliate_code and affiliate_visitor_key on order creation',
  )
})

test('manual static IP source and pending operation helpers distinguish pending vs paid states', () => {
  const manualPaid = makeInstance({
    id: 101,
    source_type: 'manual',
    connection_id: 0,
    manual_template_id: 10,
    pending_operation_id: 501,
    pending_operation_status: 'paid',
    pending_operation_order_no: 'DJ-MAN-PAID-1',
  })
  const manualPending = makeInstance({
    id: 102,
    source_type: 'manual',
    connection_id: 0,
    manual_template_id: 10,
    pending_operation_id: 502,
    pending_operation_status: 'pending',
    pending_operation_order_no: 'DJ-MAN-PEND-2',
  })
  const manualCleared = makeInstance({
    id: 103,
    source_type: 'manual',
    connection_id: 0,
    pending_operation_id: 0,
    pending_operation_status: 'paid',
  })
  const upstreamPaid = makeInstance({
    id: 104,
    source_type: 'upstream',
    connection_id: 7,
    pending_operation_id: 503,
    pending_operation_status: 'paid',
    pending_operation_order_no: 'DJ-UP-PAID-3',
  })

  assert.equal(getStaticIPSourceType(manualPaid), 'manual')
  assert.equal(isManualStaticIP(manualPaid), true)
  assert.equal(getStaticIPSourceType(upstreamPaid), 'upstream')
  assert.equal(isManualStaticIP(upstreamPaid), false)
  assert.equal(isManualStaticIP(makeInstance()), false)

  assert.equal(resolveStaticIPPendingOperationState(manualPaid), 'awaiting_manual_fulfillment')
  assert.equal(isManualRenewalAwaitingFulfillment(manualPaid), true)
  assert.equal(isManualRenewalAwaitingFulfillment({ source_type: 'manual', pending_operation_status: 'paid' }), true)
  assert.equal(isManualRenewalAwaitingFulfillment(manualPending), false)
  assert.equal(resolveStaticIPPendingOperationState(manualPending), 'pending_payment')
  assert.equal(resolveStaticIPPendingOperationState(manualCleared), 'none')
  assert.equal(isManualRenewalAwaitingFulfillment(manualCleared), false)
  assert.equal(resolveStaticIPPendingOperationState(upstreamPaid), 'processing')
  assert.equal(isManualRenewalAwaitingFulfillment(upstreamPaid), false)

  assert.equal(isInstanceRenewable(manualPaid), false)
  assert.equal(isInstanceRenewable(manualPending), false)
})

test('resolveBatchRenewEligibility enforces manual vs upstream isolation, custom plan exclusion, template match, and currency match', () => {
  const manualCaps = makeCapabilities({
    supports_catalog_sync: false,
    supports_renew: true,
    supports_expired_renew: false,
    supports_change_password: false,
    supports_change_bandwidth: false,
    renew_cutoff_minutes: 720,
  })
  const plan30 = makePlan(11, { provider_plan_id: 'tpl-1-11', duration_days: 30, price_amount: '15.00', currency: 'USD', sort_order: 1 })
  const plan90 = makePlan(12, { provider_plan_id: 'tpl-1-12', duration_days: 90, price_amount: '40.00', currency: 'USD', sort_order: 2 })

  const m1 = makeInstance({
    id: 201,
    source_type: 'manual',
    connection_id: 0,
    manual_template_id: 1,
    has_custom_renew_plans: false,
    capabilities: manualCaps,
    renew_plans: [plan30, plan90],
  })
  const m2 = makeInstance({
    id: 202,
    source_type: 'manual',
    connection_id: 0,
    manual_template_id: 1,
    has_custom_renew_plans: false,
    capabilities: manualCaps,
    renew_plans: [plan90, plan30],
  })
  const mDiffTemplate = makeInstance({
    id: 203,
    source_type: 'manual',
    connection_id: 0,
    manual_template_id: 2,
    has_custom_renew_plans: false,
    capabilities: manualCaps,
    renew_plans: [plan30],
  })
  const mNoTemplate = makeInstance({
    id: 204,
    source_type: 'manual',
    connection_id: 0,
    manual_template_id: 0,
    has_custom_renew_plans: false,
    capabilities: manualCaps,
    renew_plans: [plan30],
  })
  const mCustom = makeInstance({
    id: 205,
    source_type: 'manual',
    connection_id: 0,
    manual_template_id: 1,
    has_custom_renew_plans: true,
    capabilities: manualCaps,
    renew_plans: [makePlan(99, { provider_plan_id: 'custom-99', price_amount: '12.00', currency: 'USD' })],
  })
  const mDiffCurrency = makeInstance({
    id: 206,
    source_type: 'manual',
    connection_id: 0,
    manual_template_id: 1,
    has_custom_renew_plans: false,
    capabilities: manualCaps,
    renew_plans: [makePlan(11, { provider_plan_id: 'tpl-1-11', duration_days: 30, price_amount: '15.00', currency: 'CNY' })],
  })
  const upstreamSameConn0 = makeInstance({
    id: 207,
    source_type: 'upstream',
    connection_id: 0,
    renew_plans: [plan30],
  })

  const validManualBatch = resolveBatchRenewEligibility([m1, m2])
  assert.equal(validManualBatch.eligible, true)
  assert.equal(validManualBatch.sourceType, 'manual')
  assert.equal(validManualBatch.manualTemplateId, 1)
  assert.deepEqual(validManualBatch.commonPlans.map((p) => p.id), [11, 12])

  const mixedSource = resolveBatchRenewEligibility([m1, upstreamSameConn0])
  assert.equal(mixedSource.eligible, false)
  assert.equal(mixedSource.reason, 'mixed_source')

  const customBatch = resolveBatchRenewEligibility([m1, mCustom])
  assert.equal(customBatch.eligible, false)
  assert.equal(customBatch.reason, 'manual_custom_plans')

  const customSingleInBatch = resolveBatchRenewEligibility([mCustom])
  assert.equal(customSingleInBatch.eligible, false)
  assert.equal(customSingleInBatch.reason, 'manual_custom_plans')
  assert.deepEqual(resolveSingleRenewPlans(mCustom).map((p) => p.id), [99])

  const diffTpl = resolveBatchRenewEligibility([m1, mDiffTemplate])
  assert.equal(diffTpl.eligible, false)
  assert.equal(diffTpl.reason, 'mixed_manual_template')

  const noTpl = resolveBatchRenewEligibility([mNoTemplate])
  assert.equal(noTpl.eligible, false)
  assert.equal(noTpl.reason, 'mixed_manual_template')

  const diffCurrency = resolveBatchRenewEligibility([m1, mDiffCurrency])
  assert.equal(diffCurrency.eligible, false)
  assert.equal(diffCurrency.reason, 'no_common_plan')

  const pendingBlocked = resolveBatchRenewEligibility([
    m1,
    { ...m2, pending_operation_id: 88, pending_operation_status: 'paid' },
  ])
  assert.equal(pendingBlocked.eligible, false)
  assert.equal(pendingBlocked.reason, 'not_renewable')

  assert.deepEqual(
    selectBatchRenewableGroup([mCustom, m1, mDiffTemplate, m2, upstreamSameConn0]),
    [201, 202],
  )
  assert.deepEqual(
    selectBatchRenewableGroup([m1, m2, mDiffTemplate], [mDiffTemplate]),
    [203],
  )
})

test('resolveStaticIPRenewDisabledReason and post-payment poll evaluation cover manual cutoff, expiry, and paid awaiting fulfillment', () => {
  const nowMs = Date.parse('2026-05-10T12:00:00Z')
  const manualCaps = makeCapabilities({
    supports_catalog_sync: false,
    supports_renew: true,
    supports_expired_renew: false,
    renew_cutoff_minutes: 720,
  })

  assert.equal(resolveStaticIPRenewCutoffHours({ capabilities: manualCaps }), 12)
  assert.equal(resolveStaticIPRenewCutoffHours({ capabilities: { renew_cutoff_minutes: 0 } }), 0)

  assert.equal(
    resolveStaticIPRenewDisabledReason(
      makeInstance({
        source_type: 'manual',
        status: 'expiring_soon',
        expire_at: '2026-05-10T20:00:00Z',
        renew_cutoff_at: '2026-05-10T08:00:00Z',
        can_renew: false,
        capabilities: manualCaps,
      }),
      nowMs,
    ),
    'renew_cutoff_passed',
  )

  assert.equal(
    resolveStaticIPRenewDisabledReason(
      makeInstance({
        source_type: 'manual',
        status: 'expired',
        expire_at: '2026-05-09T12:00:00Z',
        renew_cutoff_at: '2026-05-09T00:00:00Z',
        can_renew: false,
        capabilities: manualCaps,
      }),
      nowMs,
    ),
    'instance_expired',
  )

  assert.equal(
    resolveStaticIPRenewDisabledReason(
      makeInstance({
        source_type: 'manual',
        status: 'active',
        expire_at: '2026-06-10T12:00:00Z',
        renew_cutoff_at: '2026-06-10T00:00:00Z',
        can_renew: false,
        renew_plans: [],
        capabilities: manualCaps,
      }),
      nowMs,
    ),
    'renew_disabled',
  )

  assert.equal(
    resolveStaticIPRenewDisabledReason(
      makeInstance({
        source_type: 'manual',
        status: 'active',
        expire_at: '2026-06-10T12:00:00Z',
        renew_cutoff_at: '2026-06-10T00:00:00Z',
        pending_operation_id: 91,
        pending_operation_status: 'paid',
        capabilities: manualCaps,
      }),
      nowMs,
    ),
    'operation_manual_processing',
  )

  assert.equal(
    resolveStaticIPRenewDisabledReason(
      makeInstance({
        source_type: 'manual',
        status: 'active',
        expire_at: '2026-06-10T12:00:00Z',
        renew_cutoff_at: '2026-06-10T00:00:00Z',
        pending_operation_id: 92,
        pending_operation_status: 'pending',
        capabilities: manualCaps,
      }),
      nowMs,
    ),
    'operation_pending_payment',
  )

  const manualPaidList = [
    makeInstance({
      id: 301,
      source_type: 'manual',
      pending_operation_id: 91,
      pending_operation_status: 'paid',
      pending_operation_order_no: 'DJ-MAN-001',
    }),
  ]
  assert.deepEqual(evaluateStaticIPPostPaymentPoll(manualPaidList, 'DJ-MAN-001'), {
    settled: true,
    nextState: 'manual_awaiting_fulfillment',
  })
  assert.equal(resolveStaticIPPostPaymentTimeoutState(manualPaidList, 'DJ-MAN-001'), 'manual_awaiting_fulfillment')

  const unrelatedPendingList = [
    makeInstance({
      id: 301,
      source_type: 'manual',
      pending_operation_id: 91,
      pending_operation_status: 'pending',
      pending_operation_order_no: 'DJ-MAN-PENDING-1',
    }),
    makeInstance({
      id: 302,
      source_type: 'upstream',
      pending_operation_id: 0,
      pending_operation_status: '',
      pending_operation_order_no: '',
    }),
  ]
  assert.deepEqual(evaluateStaticIPPostPaymentPoll(unrelatedPendingList, 'DJ-UP-COMPLETED-2'), {
    settled: true,
    nextState: 'synced',
  })

  const manualStillPendingList = [
    makeInstance({
      id: 301,
      source_type: 'manual',
      pending_operation_id: 91,
      pending_operation_status: 'pending',
      pending_operation_order_no: 'DJ-MAN-001',
    }),
  ]
  assert.deepEqual(evaluateStaticIPPostPaymentPoll(manualStillPendingList, 'DJ-MAN-001'), {
    settled: false,
    nextState: 'syncing',
  })
  assert.equal(resolveStaticIPPostPaymentTimeoutState(manualStillPendingList, 'DJ-MAN-001'), null)

  const upstreamDoneWithOtherManualPaid = [
    makeInstance({ id: 302, source_type: 'upstream', pending_operation_id: 0 }),
    makeInstance({
      id: 301,
      source_type: 'manual',
      pending_operation_id: 91,
      pending_operation_status: 'paid',
      pending_operation_order_no: 'DJ-MAN-OTHER',
    }),
  ]
  assert.deepEqual(evaluateStaticIPPostPaymentPoll(upstreamDoneWithOtherManualPaid, 'DJ-UP-999'), {
    settled: true,
    nextState: 'synced',
  })
})

test('parseStaticIPDelivery handles manual pool-assigned and manual renewal payloads with minimal optional fields', () => {
  const poolDelivery = parseStaticIPDelivery({
    delivery_data: {
      schema: 'static_ip_v1',
      action: 'purchase',
      source_type: 'manual',
      note: 'Pool batch assigned',
      items: [
        {
          external_instance_id: 'manual-uuid-1',
          host: '198.51.100.77',
          port: '1080',
          username: 'u_man',
          password: 'p_man',
          protocol: 'socks5',
          status: 'active',
          mbps: 0,
          country_name: '',
          city_name: '',
          expire_at: '2026-07-01T00:00:00Z',
        },
      ],
    },
  })
  assert.ok(poolDelivery)
  assert.equal(poolDelivery.action, 'purchase')
  assert.equal(poolDelivery.sourceType, 'manual')
  assert.equal(poolDelivery.note, 'Pool batch assigned')
  assert.equal(poolDelivery.items.length, 1)
  assert.equal(poolDelivery.items[0]?.mbps, 0)
  assert.equal(formatStaticIPRegion(poolDelivery.items[0]!, 'zh-CN'), '-')
  assert.equal(formatProxyString(poolDelivery.items[0]!, 'colon'), '198.51.100.77:1080:u_man:p_man')

  const manualRenewDelivery = parseStaticIPDelivery({
    delivery_data: {
      schema: 'static_ip_v1',
      action: 'renew',
      source_type: 'manual',
      items: [
        {
          external_instance_id: 'manual-uuid-1',
          host: '198.51.100.77',
          port: '1080',
          protocol: 'http',
          status: 'active',
          expire_at: '2026-08-01T00:00:00Z',
        },
      ],
    },
  })
  assert.ok(manualRenewDelivery)
  assert.equal(manualRenewDelivery.action, 'renew')
  assert.equal(manualRenewDelivery.sourceType, 'manual')
  assert.equal(manualRenewDelivery.items.length, 1)
})

test('resolvePortForFormat and multi-port formatting route HTTP, SOCKS5, colon, copy fields, and client guide snippets accurately', () => {
  const multiPortItem = makeInstance({
    host: 'gw.example.net',
    exit_ip: '203.0.113.88',
    port: '31112',
    ports: { http: '31112', https: '31113', socks5: '31114' },
    protocol: 'http',
    auth_mode: 'userpass',
    isp_name: 'AT&T Services',
    username: 'pc_user',
    password: 'pc_pass',
    user_note: 'US High Speed',
  })

  assert.equal(resolvePortForFormat(multiPortItem, 'http'), '31112')
  assert.equal(resolvePortForFormat(multiPortItem, 'socks5'), '31114')
  assert.equal(resolvePortForFormat(multiPortItem, 'colon'), '31112')
  assert.equal(resolvePortForFormat({ port: '1080', ports: { http: '0', socks5: '' } }, 'http'), '1080')
  assert.equal(resolvePortForFormat({ port: '1080' }, 'socks5'), '1080')
  assert.equal(resolvePortForFormat(null, 'http'), '')

  assert.deepEqual(getAvailableStaticIPPorts({ http: '31112', https: '0', socks5: '31114' }), [
    { protocol: 'http', label: 'HTTP', port: '31112' },
    { protocol: 'socks5', label: 'SOCKS5', port: '31114' },
  ])

  assert.equal(formatProxyString(multiPortItem, 'http'), 'http://pc_user:pc_pass@gw.example.net:31112')
  assert.equal(formatProxyString(multiPortItem, 'socks5'), 'socks5://pc_user:pc_pass@gw.example.net:31114')
  assert.equal(formatProxyString(multiPortItem, 'colon'), 'gw.example.net:31112:pc_user:pc_pass')
  assert.equal(maskProxyString(multiPortItem, 'socks5'), 'socks5://pc_user:••••••••@gw.example.net:31114')
  assert.equal(maskProxyString(multiPortItem, 'http'), 'http://pc_user:••••••••@gw.example.net:31112')

  assert.equal(isProxyFormatProtocolMismatch('socks5', 'http', multiPortItem.ports), false)
  assert.equal(isProxyFormatProtocolMismatch('http', 'socks5', multiPortItem.ports), false)
  assert.equal(isProxyFormatProtocolMismatch('socks5', 'http', { http: '31112' }), true)
  assert.equal(isProxyFormatProtocolMismatch('http', 'socks5', { socks5: '31114' }), true)

  const fields = buildStaticIPCopyFields(multiPortItem)
  assert.deepEqual(
    fields.map((f) => f.key),
    ['host', 'exit-ip', 'http-port', 'https-port', 'socks5-port', 'username', 'password', 'http-url', 'socks5-url'],
  )
  assert.equal(fields.find((f) => f.key === 'http-port')?.value, '31112')
  assert.equal(fields.find((f) => f.key === 'https-port')?.value, '31113')
  assert.equal(fields.find((f) => f.key === 'socks5-port')?.value, '31114')
  assert.equal(fields.find((f) => f.key === 'http-url')?.value, 'http://pc_user:pc_pass@gw.example.net:31112')
  assert.equal(fields.find((f) => f.key === 'socks5-url')?.value, 'socks5://pc_user:pc_pass@gw.example.net:31114')

  const guide = buildProxyClientGuideSnippets(multiPortItem)
  assert.ok(guide)
  assert.equal(guide.protocol, 'http')
  assert.equal(guide.port, '31112')
  assert.equal(guide.fingerprint.proxyType, 'SOCKS5 / HTTP')
  assert.ok(guide.fingerprint.fieldsBlock.value.includes('HTTP Port: 31112'))
  assert.ok(guide.fingerprint.fieldsBlock.value.includes('HTTPS Port: 31113'))
  assert.ok(guide.fingerprint.fieldsBlock.value.includes('SOCKS5 Port: 31114'))
  assert.equal(guide.extension.httpUrl.value, 'http://pc_user:pc_pass@gw.example.net:31112')
  assert.equal(guide.extension.socks5Url.value, 'socks5://pc_user:pc_pass@gw.example.net:31114')
  assert.ok(guide.cli.curlHttp.value.includes('gw.example.net:31112'))
  assert.ok(guide.cli.curlSocks5.value.includes('gw.example.net:31114'))
  assert.ok(guide.cli.pythonHttp.value.includes('gw.example.net:31112'))
  assert.ok(guide.cli.pythonSocks5.value.includes('gw.example.net:31114'))
  assert.ok(guide.client.shadowrocketUri.value.startsWith('http://pc_user:pc_pass@gw.example.net:31112#'))
  assert.ok(guide.client.clashYaml.value.includes('port: 31112'))

  const csvSocks = formatStaticIPsCSV([multiPortItem], 'socks5')
  assert.ok(csvSocks.includes(',31114,pc_user,pc_pass,socks5://pc_user:pc_pass@gw.example.net:31114,'))

  const parsedDelivery = parseStaticIPDelivery({
    delivery_data: {
      schema: 'static_ip_v1',
      items: [
        {
          external_instance_id: 'pc-ext-1',
          host: 'gw.example.net',
          exit_ip: '203.0.113.88',
          port: '31112',
          ports: { http: '31112', https: '0', socks5: '31114' },
          auth_mode: 'userpass',
          isp_name: 'AT&T Services',
          protocol: 'http',
          status: 'active',
        },
      ],
    },
  })
  assert.ok(parsedDelivery)
  assert.deepEqual(parsedDelivery.items[0]?.ports, { http: '31112', socks5: '31114' })
  assert.equal(parsedDelivery.items[0]?.auth_mode, 'userpass')
  assert.equal(parsedDelivery.items[0]?.isp_name, 'AT&T Services')
})

test('resolveBatchRenewEligibility and selectBatchRenewableGroup enforce single_renew_only and batch_limit_exceeded', () => {
  const singleRenewCaps = makeCapabilities({ max_renew_batch_size: 1 })
  const batchRenewCaps = makeCapabilities({ max_renew_batch_size: 0 })
  const cappedBatchCaps = makeCapabilities({ max_renew_batch_size: 2 })
  const largerCapCaps = makeCapabilities({ max_renew_batch_size: 5 })

  const pc1 = makeInstance({ id: 501, connection_id: 21, capabilities: singleRenewCaps })
  const pc2 = makeInstance({ id: 502, connection_id: 21, capabilities: singleRenewCaps })
  const ipd1 = makeInstance({ id: 503, connection_id: 22, capabilities: batchRenewCaps })
  const ipd2 = makeInstance({ id: 504, connection_id: 22, capabilities: batchRenewCaps })
  const cap1 = makeInstance({ id: 505, connection_id: 23, capabilities: cappedBatchCaps })
  const cap2 = makeInstance({ id: 506, connection_id: 23, capabilities: cappedBatchCaps })
  const cap3 = makeInstance({ id: 507, connection_id: 23, capabilities: cappedBatchCaps })
  const capLarge = makeInstance({ id: 508, connection_id: 23, capabilities: largerCapCaps })

  const singleSelected = resolveBatchRenewEligibility([pc1])
  assert.equal(singleSelected.eligible, true)

  const multiSingleRenewOnly = resolveBatchRenewEligibility([pc1, pc2])
  assert.equal(multiSingleRenewOnly.eligible, false)
  assert.equal(multiSingleRenewOnly.reason, 'single_renew_only')
  assert.equal(multiSingleRenewOnly.connectionId, 21)
  assert.equal(multiSingleRenewOnly.maxBatchSize, undefined)

  const mixedSingleAndCapped = resolveBatchRenewEligibility([pc1, cap1, cap2])
  assert.equal(mixedSingleAndCapped.eligible, false)
  assert.equal(mixedSingleAndCapped.reason, 'single_renew_only')
  assert.equal(mixedSingleAndCapped.maxBatchSize, undefined)

  const withinCap = resolveBatchRenewEligibility([cap1, cap2])
  assert.equal(withinCap.eligible, true)
  const overCap = resolveBatchRenewEligibility([cap1, cap2, cap3])
  assert.equal(overCap.eligible, false)
  assert.equal(overCap.reason, 'batch_limit_exceeded')
  assert.equal(overCap.maxBatchSize, 2)
  assert.equal(overCap.connectionId, 23)

  const overMinCap = resolveBatchRenewEligibility([capLarge, cap1, cap2])
  assert.equal(overMinCap.eligible, false)
  assert.equal(overMinCap.reason, 'batch_limit_exceeded')
  assert.equal(overMinCap.maxBatchSize, 2)

  assert.deepEqual(selectBatchRenewableGroup([pc1, pc2]), [])
  assert.deepEqual(selectBatchRenewableGroup([pc1, pc2], [pc1]), [])
  assert.deepEqual(selectBatchRenewableGroup([pc1, pc2, ipd1, ipd2]), [503, 504])
  assert.deepEqual(selectBatchRenewableGroup([pc1, ipd1, ipd2], [pc1]), [503, 504])
  assert.deepEqual(selectBatchRenewableGroup([cap1, cap2, cap3]), [505, 506])

  const panelSrc = readFileSync(resolve(__dirname, '../src/components/StaticIPPanel.vue'), 'utf8')
  assert.ok(panelSrc.includes('data-testid="static-ip-batch-ineligible-reason"'))
  assert.ok(panelSrc.includes('data-testid="static-ip-instance-ports"'))
  assert.ok(panelSrc.includes('data-testid="static-ip-instance-isp"'))
  assert.ok(panelSrc.includes('isProxyFormatProtocolMismatch(selectedFormatMode, inst.protocol, inst.ports)'))

  const deliverySrc = readFileSync(resolve(__dirname, '../src/components/StaticIPDeliveryCard.vue'), 'utf8')
  assert.ok(deliverySrc.includes('data-testid="static-ip-delivery-ports"'))
  assert.ok(deliverySrc.includes('data-testid="static-ip-delivery-isp"'))

  const zhCN = JSON.parse(readFileSync(resolve(__dirname, '../src/i18n/locales/zh-CN.json'), 'utf8'))
  assert.ok(zhCN.staticIp.batch.reasons.single_renew_only.includes('逐条续费'))
  assert.ok(zhCN.staticIp.batch.reasons.batch_limit_exceeded.includes('{max}'))
  assert.ok(zhCN.staticIp.resetPasswordModal.warning.includes('用户名与密码'))
})
