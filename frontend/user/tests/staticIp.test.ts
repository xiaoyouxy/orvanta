import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { resolve, dirname } from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  STATIC_IP_NOTE_MAX_LENGTH,
  STATIC_IP_STATUS_VARIANT_MAP,
  calculateRenewTotalAmount,
  countUnicodeRunes,
  formatExpiryCountdown,
  formatProxyString,
  formatStaticIPHostPort,
  formatStaticIPRegion,
  getStaticIPStatusVariant,
  getSupportedOperations,
  isInstanceRenewable,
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
  assert.equal(formatStaticIPRegion({ country_name: 'Singapore', city_name: 'Singapore' }), 'Singapore')
  assert.equal(formatStaticIPRegion({ country_code: 'US', city_name: 'Los Angeles' }), 'US / Los Angeles')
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
  assert.ok(panelSrc.includes('data-testid="static-ip-note-save-btn"'))
  assert.ok(panelSrc.includes('data-testid="static-ip-note-cancel-btn"'))
  assert.ok(panelSrc.includes('data-testid="static-ip-note-clear-btn"'))
})
