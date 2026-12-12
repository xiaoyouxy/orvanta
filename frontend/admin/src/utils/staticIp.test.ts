import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it } from 'vitest'
import i18n from '@/i18n'
import { useAdminAuthStore } from '@/stores/auth'
import type { AdminStaticProxyAreaNode } from '@/api/types'
import type { StaticIPCatalogCountryOption } from '@/api/staticIpSupply'
import {
  CONNECTION_PROTOCOLS,
  IPDEEP_DEFAULT_BASE_URL,
  PROXY_CHEAP_DEFAULT_BASE_URL,
  PROXY_CHEAP_SERVICE_OPTIONS,
  STATIC_IP_CAPABILITY_ITEMS,
  STATIC_IP_PERMISSIONS,
  STATIC_IP_STATUSES,
  STATIC_IP_STATUS_META,
  applyCapabilityDraftToContract,
  buildBindSKUPayload,
  buildManualStaticIPRenewalsRouteLocation,
  buildProcurementOrdersRouteLocation,
  buildSaveRenewPlansPayload,
  buildStaticIPRenewSpecKey,
  buildStaticIPsRouteLocation,
  calculateLocalPricePreview,
  canAssignManualStaticIP,
  canCancelProcurementOrder,
  canQueryOrderProcurement,
  canReclaimManualStaticIP,
  createEmptyCapabilityDraft,
  extractPreservedExtraConfig,
  extractStaticIPAuthMode,
  extractStaticIPISPName,
  extractStaticIPPorts,
  extractStaticIPPricingConfig,
  flattenStaticProxyAreas,
  formatDateTimeLocalInput,
  formatExpiryRemaining,
  formatStaticIPConnectionString,
  formatStaticIPDiscountRate,
  formatStaticIPEndpoint,
  formatStaticIPRegion,
  formatStaticIPSpecSummary,
  getConnectionProtocolLabelKey,
  getConnectionProtocolMeta,
  getPriceRoundingModeLabelKey,
  getStaticIPCountryName,
  getStaticIPProxyTypeLabelKey,
  getStaticIPStatusMeta,
  isAdminStaticIPOrder,
  isActiveStaticIPDiscountRate,
  isConnectionLowBalance,
  isIpdeepProtocol,
  isManualStaticIPInstance,
  isProxyCheapProtocol,
  isStaticIPProcurementOrder,
  isStaticProxyProtocol,
  isValidStaticIPCountryCode,
  mergeConnectionExtraConfig,
  parseCapabilityContractToDraft,
  parseDateTimeLocalToISO,
  parseLowBalanceThreshold,
  parseProcurementOrdersRouteQuery,
  parseProxyCheapSyncConfig,
  parseStaticIPSKUCode,
  parseStaticIPSpecKey,
  parseStaticIPsRouteQuery,
  resolveAdminOrderStaticIPOrderNo,
  resolveConnectionBalance,
  resolveProcurementOrdersViewPermissions,
  resolveProtocolBaseUrlOnSwitch,
  resolveStaticIPCityDisplayName,
  resolveStaticIPCountryCodeInput,
  resolveStaticIPCountryDisplayName,
  resolveStaticIPViewPermissions,
  supportsCategoryMarkups,
  toProxyCheapSyncFormDraft,
  validateAndSerializeProxyCheapSyncConfig,
  validateConnectionExchangeRate,
} from './staticIp'

const collectLeafKeys = (node: Record<string, unknown>, prefix = ''): string[] => {
  const keys: string[] = []
  for (const [k, v] of Object.entries(node)) {
    const next = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      keys.push(...collectLeafKeys(v as Record<string, unknown>, next))
    } else {
      keys.push(next)
    }
  }
  return keys.sort()
}

const getNestedValue = (obj: Record<string, unknown>, path: string): unknown => {
  return path.split('.').reduce<unknown>((acc, key) => {
    if (acc && typeof acc === 'object' && key in (acc as Record<string, unknown>)) {
      return (acc as Record<string, unknown>)[key]
    }
    return undefined
  }, obj)
}

describe('staticIp domain tables', () => {
  it('localizes country codes and falls back for provider-specific regions', () => {
    expect(getStaticIPCountryName('us', 'United States', 'zh-CN')).toBe('美国')
    expect(getStaticIPCountryName('US', 'United States', 'zh-TW')).toBe('美國')
    expect(getStaticIPCountryName('US', '美国', 'en-US')).toBe('United States')
    expect(getStaticIPCountryName('HK', 'Hong Kong', 'zh-CN')).toBe('中国香港')
    expect(getStaticIPCountryName('HK', '', 'zh-TW')).toBe('中國香港')
    expect(getStaticIPCountryName('HK', '', 'en-US')).toBe('Hong Kong')
    expect(getStaticIPCountryName('TW', '', 'zh-CN')).toBe('中国台湾')
    expect(getStaticIPCountryName('MO', '', 'zh-CN')).toBe('中国澳门')
    expect(getStaticIPCountryName('KR', '', 'zh-TW')).toBe('韓國')
    expect(getStaticIPCountryName('AE', '', 'zh-TW')).toBe('阿聯酋')
    expect(getStaticIPCountryName('CZ', 'Czechia', 'zh-CN')).toBe('捷克')
    expect(getStaticIPCountryName('US', '美国（原生住宅）', 'zh-CN')).toBe('美国（原生住宅）')
    expect(getStaticIPCountryName('ZZ', '', 'zh-CN')).toBe('ZZ')
    expect(getStaticIPCountryName('CUSTOM', 'Provider region', 'zh-CN')).toBe('Provider region')
    expect(getStaticIPCountryName('XX', 'Provider region', 'zh-CN')).toBe('Provider region')
  })
  it('defines metadata for every valid static IP status and falls back for unknown values', () => {
    for (const status of STATIC_IP_STATUSES) {
      const meta = STATIC_IP_STATUS_META[status]
      expect(meta).toBeDefined()
      expect(meta.value).toBe(status)
      expect(meta.labelKey).toBe(`staticIps.status.${status}`)
      expect(meta.badgeClass.length).toBeGreaterThan(0)
    }
    expect(getStaticIPStatusMeta('unknown_status').value).toBe('released')
  })

  it('distinguishes static proxy protocol capabilities cleanly', () => {
    expect(CONNECTION_PROTOCOLS.map((p) => p.value)).toEqual(['dujiao-next', 'ipdeep', 'proxy-cheap'])
    expect(isStaticProxyProtocol('ipdeep')).toBe(true)
    expect(isStaticProxyProtocol(' IPDEEP ')).toBe(true)
    expect(isStaticProxyProtocol('proxy-cheap')).toBe(true)
    expect(isStaticProxyProtocol(' PROXY-CHEAP ')).toBe(true)
    expect(isStaticProxyProtocol('dujiao-next')).toBe(false)
    expect(isStaticProxyProtocol(undefined)).toBe(false)

    expect(supportsCategoryMarkups('dujiao-next')).toBe(true)
    expect(supportsCategoryMarkups('ipdeep')).toBe(false)
    expect(supportsCategoryMarkups('proxy-cheap')).toBe(false)
    expect(isIpdeepProtocol('ipdeep')).toBe(true)
    expect(isIpdeepProtocol('dujiao-next')).toBe(false)
    expect(isProxyCheapProtocol('proxy-cheap')).toBe(true)
    expect(isProxyCheapProtocol('ipdeep')).toBe(false)
    expect(IPDEEP_DEFAULT_BASE_URL).toBe('https://openapi.ipdeep.com')
    expect(PROXY_CHEAP_DEFAULT_BASE_URL).toBe('https://api.proxy-cheap.com')

    expect(getConnectionProtocolMeta('proxy-cheap')).toEqual({
      value: 'proxy-cheap',
      labelKey: 'siteConnections.protocols.proxyCheap',
      isStaticProxy: true,
      supportsCategoryMarkups: false,
      billingCurrency: 'USD',
      defaultBaseUrl: 'https://api.proxy-cheap.com',
      hidesCallbackUrl: true,
      hidesAutoSyncPrice: true,
    })
  })

  it('switches default base_url cleanly across protocols without overwriting custom URLs', () => {
    expect(resolveProtocolBaseUrlOnSwitch('', 'ipdeep')).toBe('https://openapi.ipdeep.com')
    expect(resolveProtocolBaseUrlOnSwitch('https://openapi.ipdeep.com', 'proxy-cheap')).toBe('https://api.proxy-cheap.com')
    expect(resolveProtocolBaseUrlOnSwitch('https://api.proxy-cheap.com', 'dujiao-next')).toBe('')
    expect(resolveProtocolBaseUrlOnSwitch('https://custom.upstream.local', 'proxy-cheap')).toBe('https://custom.upstream.local')
    expect(resolveProtocolBaseUrlOnSwitch('https://custom.upstream.local', 'dujiao-next')).toBe('https://custom.upstream.local')
  })
})

describe('validateConnectionExchangeRate', () => {
  it('rejects non-positive and empty exchange rates on USD-billed protocols', () => {
    for (const protocol of ['ipdeep', 'proxy-cheap'] as const) {
      expect(validateConnectionExchangeRate(protocol, 0, 'CNY')).toBe('non_positive')
      expect(validateConnectionExchangeRate(protocol, -1.5, 'USD')).toBe('non_positive')
      expect(validateConnectionExchangeRate(protocol, '', 'CNY')).toBe('non_positive')
      expect(validateConnectionExchangeRate(protocol, 'abc', 'CNY')).toBe('non_positive')
    }
  })

  it('rejects rate 1 on USD-billed protocols when site currency is not USD', () => {
    for (const protocol of ['ipdeep', 'proxy-cheap'] as const) {
      expect(validateConnectionExchangeRate(protocol, 1, 'CNY')).toBe('ipdeep_same_rate_mismatch')
      expect(validateConnectionExchangeRate(protocol, '1', 'EUR')).toBe('ipdeep_same_rate_mismatch')
      expect(validateConnectionExchangeRate(protocol, 1, undefined)).toBe('ipdeep_same_rate_mismatch')
    }
  })

  it('allows rate 1 on USD sites, realistic FX rates on CNY sites, and skips non-USD protocols', () => {
    for (const protocol of ['ipdeep', 'proxy-cheap'] as const) {
      expect(validateConnectionExchangeRate(protocol, 1, 'USD')).toBeNull()
      expect(validateConnectionExchangeRate(protocol, '1', 'usd')).toBeNull()
      expect(validateConnectionExchangeRate(protocol, 7.2, 'CNY')).toBeNull()
      expect(validateConnectionExchangeRate(protocol, '7.25', 'CNY')).toBeNull()
    }
    expect(validateConnectionExchangeRate('dujiao-next', 1, 'CNY')).toBeNull()
  })
})

describe('low-balance threshold and persisted balance helpers', () => {
  it('parses valid thresholds and rejects negative or non-numeric values', () => {
    expect(parseLowBalanceThreshold('')).toBe(0)
    expect(parseLowBalanceThreshold(null)).toBe(0)
    expect(parseLowBalanceThreshold(0)).toBe(0)
    expect(parseLowBalanceThreshold('25.5')).toBe(25.5)
    expect(parseLowBalanceThreshold(-1)).toBeNull()
    expect(parseLowBalanceThreshold('invalid')).toBeNull()
  })

  it('detects low balance only when threshold is positive and balance is strictly below threshold', () => {
    expect(isConnectionLowBalance('9.99', 10)).toBe(true)
    expect(isConnectionLowBalance('0', '10')).toBe(true)
    expect(isConnectionLowBalance('10.00', 10)).toBe(false)
    expect(isConnectionLowBalance('15.50', 10)).toBe(false)
    expect(isConnectionLowBalance('5.00', 0)).toBe(false)
    expect(isConnectionLowBalance('5.00', -5)).toBe(false)
    expect(isConnectionLowBalance(null, 10)).toBe(false)
    expect(isConnectionLowBalance(undefined, 10)).toBe(false)
    expect(isConnectionLowBalance('', 10)).toBe(false)
  })

  it('resolves persisted connection balance with low-balance flag and falls back to live ping result', () => {
    const persisted = resolveConnectionBalance({
      last_balance: '8.50',
      last_balance_currency: 'USD',
      last_balance_synced_at: '2026-12-02T08:00:00Z',
      low_balance_threshold: 20,
    })
    expect(persisted).toEqual({
      amount: '8.50',
      currency: 'USD',
      formatted: '8.50 USD',
      syncedAt: '2026-12-02T08:00:00Z',
      isLow: true,
    })

    const fallback = resolveConnectionBalance(
      {
        last_balance: null,
        last_balance_currency: '',
        last_balance_synced_at: null,
        low_balance_threshold: 10,
      },
      { balance: '42.00', currency: 'USD' },
    )
    expect(fallback).toEqual({
      amount: '42.00',
      currency: 'USD',
      formatted: '42.00 USD',
      syncedAt: null,
      isLow: false,
    })
  })
})

describe('calculateLocalPricePreview', () => {
  it('returns null when upstream price is empty or non-positive', () => {
    expect(calculateLocalPricePreview('', 7.2, 20, 'none')).toBeNull()
    expect(calculateLocalPricePreview(0, 7.2, 20, 'none')).toBeNull()
    expect(calculateLocalPricePreview(-5, 7.2, 20, 'none')).toBeNull()
  })

  it('matches backend rounding modes including exact integer and tenth boundaries', () => {
    expect(calculateLocalPricePreview('10.126', 1, 0, 'ceil_int')).toBe(10.13)
    expect(calculateLocalPricePreview('10', 0, 20, 'none')).toBe(12)
    expect(calculateLocalPricePreview(10, 1, 10, 'ceil_int')).toBe(11)
    expect(calculateLocalPricePreview(10, 1, 12, 'ceil_int')).toBe(12)
    expect(calculateLocalPricePreview(3, 1, 10, 'ceil_tenth')).toBe(3.3)
    expect(calculateLocalPricePreview('3.01', 1, 10, 'ceil_tenth')).toBe(3.4)
    expect(calculateLocalPricePreview('4.5', 7.2, 25, 'none')).toBe(40.5)
  })

  it('applies Scheme 1B min_profit_per_30d floor and rounding parity with backend', () => {
    expect(
      calculateLocalPricePreview('3.00', '7.2', '20', 'none', {
        durationDays: 30,
        minProfitPer30d: 20,
      }),
    ).toBe(41.6)
    expect(
      calculateLocalPricePreview('20.00', '7.2', '25', 'none', {
        durationDays: 30,
        minProfitPer30d: 20,
      }),
    ).toBe(180)
    expect(
      calculateLocalPricePreview('3.00', '7.2', 0, 'ceil_int', {
        durationDays: 0,
        minProfitPer30d: 20,
      }),
    ).toBe(42)
    expect(
      calculateLocalPricePreview('3.00', '7.2', '20', 'none', {
        durationDays: 30,
        minProfitPer30d: -50,
      }),
    ).toBe(25.92)
    expect(
      calculateLocalPricePreview('10.00', 1, 10, 'ceil_int', {
        durationDays: 20,
        minProfitPer30d: 30,
      }),
    ).toBe(30)
  })

  it('anchors Scheme 1B duration discounts to 30-day retail price without double-discounting', () => {
    const policy = {
      durationDays: 360,
      base30dUpstreamPrice: '3.00',
      minProfitPer30d: 20,
      durationDiscounts: { '360': 85 },
    }
    expect(calculateLocalPricePreview('36.00', '7.2', '20', 'none', policy)).toBe(424.32)
    expect(calculateLocalPricePreview('30.00', '7.2', '20', 'none', policy)).toBe(424.32)
    expect(calculateLocalPricePreview('25.20', '7.2', '20', 'none', policy)).toBe(424.32)

    expect(
      calculateLocalPricePreview('36.00', '7.2', '20', 'none', {
        ...policy,
        durationDiscounts: { '360': 40 },
      }),
    ).toBe(259.2)

    expect(
      calculateLocalPricePreview('30.00', '7.2', '20', 'none', {
        durationDays: 360,
        minProfitPer30d: 20,
        durationDiscounts: { '360': 85 },
      }),
    ).toBe(387.6)

    expect(
      calculateLocalPricePreview('30.00', '7.2', '20', 'none', {
        durationDays: 360,
        base30dUpstreamPrice: '3.00',
        minProfitPer30d: 20,
        durationDiscounts: { '360': 100 },
      }),
    ).toBe(456)

    expect(calculateLocalPricePreview('30.00', '7.2', '20', 'ceil_int', policy)).toBe(429)
    expect(
      calculateLocalPricePreview('30.00', '7.2', '20', 'ceil_tenth', {
        ...policy,
        base30dUpstreamPrice: '3.004',
      }),
    ).toBe(425.4)
    expect(
      calculateLocalPricePreview('36.00', '7.2', 0, 'ceil_int', {
        durationDays: 360,
        base30dUpstreamPrice: '3.33',
        durationDiscounts: { '360': 90 },
      }),
    ).toBe(260)
  })
})

describe('static IP pricing config and discount display helpers', () => {
  it('extracts static_ip_pricing safely from extra_config', () => {
    expect(extractStaticIPPricingConfig(null)).toBeNull()
    expect(extractStaticIPPricingConfig({})).toBeNull()
    expect(extractStaticIPPricingConfig({ static_ip_pricing: ['invalid'] })).toBeNull()
    expect(
      extractStaticIPPricingConfig({
        static_ip_pricing: { min_profit_per_30d: 20, duration_discounts: { '360': 85 } },
      }),
    ).toEqual({ min_profit_per_30d: 20, duration_discounts: { '360': 85 } })
  })

  it('identifies and formats active duration discount rates', () => {
    expect(isActiveStaticIPDiscountRate('85')).toBe(true)
    expect(isActiveStaticIPDiscountRate('95.50')).toBe(true)
    expect(isActiveStaticIPDiscountRate('100')).toBe(false)
    expect(isActiveStaticIPDiscountRate('100.00')).toBe(false)
    expect(isActiveStaticIPDiscountRate('0')).toBe(false)
    expect(isActiveStaticIPDiscountRate(undefined)).toBe(false)

    expect(formatStaticIPDiscountRate('85.00')).toBe('85')
    expect(formatStaticIPDiscountRate('90.50')).toBe('90.5')
    expect(formatStaticIPDiscountRate('')).toBe('')
  })
})

describe('flattenStaticProxyAreas', () => {
  it('flattens nested area/country/city trees sorted by sort_code', () => {
    const tree: AdminStaticProxyAreaNode[] = [
      {
        code: 'NA',
        name: 'North America',
        level: 1,
        sort_code: 2,
        children: [
          {
            code: 'US',
            name: 'United States',
            level: 2,
            sort_code: 1,
            children: [
              { code: 'NYC', name: 'New York', level: 3, sort_code: 2 },
              { code: 'LAX', name: 'Los Angeles', level: 3, sort_code: 1 },
            ],
          },
        ],
      },
      {
        code: 'AP',
        name: 'Asia Pacific',
        level: 1,
        sort_code: 1,
        children: [
          { code: 'SG', name: 'Singapore', level: 2, sort_code: 1 },
        ],
      },
    ]

    const flat = flattenStaticProxyAreas(tree)
    expect(flat).toHaveLength(3)
    expect(flat[0]).toMatchObject({
      key: 'AP:SG:',
      label: 'Asia Pacific / Singapore',
      area_code: 'AP',
      country_code: 'SG',
      city_code: '',
    })
    expect(flat[1]).toMatchObject({
      key: 'NA:US:LAX',
      label: 'North America / United States / Los Angeles',
      area_code: 'NA',
      country_code: 'US',
      city_code: 'LAX',
    })
    expect(flat[2]).toMatchObject({
      key: 'NA:US:NYC',
      city_code: 'NYC',
    })
    expect(flattenStaticProxyAreas([])).toEqual([])
  })
})

describe('payload builders', () => {
  it('buildBindSKUPayload normalizes spec, omits empty optional prices, and builds renew plans', () => {
    const payload = buildBindSKUPayload({
      connection_id: '7',
      local_product_id: '12',
      local_sku_id: '34',
      spec: {
        proxy_type: ' isp ',
        area_code: ' NA ',
        area_name: ' North America ',
        country_code: ' US ',
        country_name: ' United States ',
        city_code: ' LAX ',
        city_name: ' Los Angeles ',
        setmeal_id: ' m30 ',
        duration_days: 30,
        native_type: 1,
        mbps: 100,
        is_special_offer: true,
        protocol: ' socks5 ',
        upstream_product_id: ' p-1 ',
      },
      upstream_price: ' 4.50 ',
      local_price_amount: '   ',
      local_cost_price_amount: '',
      auto_pricing: true,
      replace_renew_plans: true,
      renew_plans: [
        {
          provider_plan_id: ' m30 ',
          name: ' Monthly ',
          duration_days: 30,
          upstream_price: '4.50',
          upstream_currency: ' usd ',
          price_amount: '',
          currency: ' cny ',
          auto_pricing: true,
          is_active: true,
          sort_order: 1,
        },
      ],
    })

    expect(payload.connection_id).toBe(7)
    expect(payload.local_product_id).toBe(12)
    expect(payload.local_sku_id).toBe(34)
    expect(payload.spec.area_code).toBe('NA')
    expect(payload.spec.setmeal_id).toBe('m30')
    expect(payload.upstream_price).toBe('4.50')
    expect(payload.local_price_amount).toBeUndefined()
    expect(payload.local_cost_price_amount).toBeUndefined()
    expect(payload.renew_plans).toEqual([
      {
        provider_plan_id: 'm30',
        name: 'Monthly',
        duration_days: 30,
        upstream_price: '4.50',
        upstream_currency: 'USD',
        currency: 'CNY',
        auto_pricing: true,
        is_active: true,
        sort_order: 1,
      },
    ])
  })

  it('buildSaveRenewPlansPayload omits empty optional fields and preserves explicit false flags', () => {
    const payload = buildSaveRenewPlansPayload({
      connection_id: 9,
      local_sku_id: 55,
      spec_key: '  ',
      renew_plans: [
        {
          provider_plan_id: 'q90',
          name: 'Quarterly',
          duration_days: 90,
          upstream_price: '',
          upstream_currency: '',
          price_amount: '99.90',
          currency: 'CNY',
          auto_pricing: false,
          is_active: false,
          sort_order: 2,
        },
      ],
    })

    expect(payload.local_product_id).toBeUndefined()
    expect(payload.spec_key).toBeUndefined()
    expect(payload.renew_plans).toEqual([
      {
        provider_plan_id: 'q90',
        name: 'Quarterly',
        duration_days: 90,
        price_amount: '99.90',
        currency: 'CNY',
        auto_pricing: false,
        is_active: false,
        sort_order: 2,
      },
    ])
  })

  it('buildSaveRenewPlansPayload preserves trimmed spec_key when provided', () => {
    const payload = buildSaveRenewPlansPayload({
      connection_id: 9,
      local_product_id: 12,
      local_sku_id: 55,
      spec_key: '  staticresidential:NA:US:LAX:0:10  ',
      renew_plans: [
        {
          provider_plan_id: '30',
          name: '30 Days',
          duration_days: 30,
          upstream_price: '3.00',
          upstream_currency: 'USD',
          price_amount: '31.50',
          currency: 'CNY',
          auto_pricing: true,
          is_active: true,
          sort_order: 30,
        },
      ],
    })

    expect(payload.local_product_id).toBe(12)
    expect(payload.spec_key).toBe('staticresidential:NA:US:LAX:0:10')
  })
})

describe('expiry and display formatters', () => {
  it('computes structured expiry state accurately', () => {
    const now = Date.parse('2026-05-01T00:00:00Z')
    expect(formatExpiryRemaining(undefined, now)).toEqual({ state: 'none', days: 0, hours: 0 })
    expect(formatExpiryRemaining('2026-04-30T23:59:59Z', now)).toEqual({ state: 'expired', days: 0, hours: 0 })
    expect(formatExpiryRemaining('2026-05-03T05:30:00Z', now)).toEqual({ state: 'expiring_soon', days: 2, hours: 5 })
    expect(formatExpiryRemaining('2026-05-20T12:00:00Z', now)).toEqual({ state: 'active', days: 19, hours: 12 })
  })

  it('formats region, endpoint, and connection string', () => {
    expect(
      formatStaticIPRegion({
        area_name: 'NA',
        area_code: 'NA',
        country_name: 'USA',
        country_code: 'US',
        city_name: 'Los Angeles',
        city_code: 'LAX',
      }),
    ).toBe('USA / Los Angeles')
    expect(formatStaticIPEndpoint({ host: '1.2.3.4', port: '1080', exit_ip: '5.6.7.8' })).toBe('1.2.3.4:1080')
    expect(
      formatStaticIPConnectionString({
        protocol: 'SOCKS5',
        username: 'alice',
        password: 'secret',
        host: '1.2.3.4',
        exit_ip: '',
        port: '1080',
      }),
    ).toBe('socks5://alice:secret@1.2.3.4:1080')
  })
})

describe('admin i18n 3-locale parity for siteConnections and staticIps', () => {
  const locales = ['zh-CN', 'zh-TW', 'en-US'] as const

  it('has identical leaf keys across zh-CN, zh-TW, and en-US for siteConnections and staticIps', () => {
    const rawMessages = i18n.global.messages.value as Record<string, Record<string, unknown>>
    const zhCN = rawMessages['zh-CN']!

    for (const section of ['siteConnections', 'staticIps', 'staticIpSupply'] as const) {
      const baseKeys = collectLeafKeys(zhCN[section] as Record<string, unknown>)
      expect(baseKeys.length).toBeGreaterThan(0)

      for (const locale of locales) {
        const localeSection = rawMessages[locale]?.[section] as Record<string, unknown> | undefined
        expect(localeSection, `missing ${section} in ${locale}`).toBeDefined()
        expect(collectLeafKeys(localeSection!)).toEqual(baseKeys)
      }
    }

    for (const locale of locales) {
      const navLabel = getNestedValue(rawMessages[locale]!, 'admin.navItems.staticIPs')
      expect(typeof navLabel === 'string' && navLabel.trim().length > 0).toBe(true)

      for (const status of STATIC_IP_STATUSES) {
        const label = getNestedValue(rawMessages[locale]!, STATIC_IP_STATUS_META[status].labelKey)
        expect(typeof label === 'string' && label.trim().length > 0).toBe(true)
      }

      for (const protocol of CONNECTION_PROTOCOLS) {
        const label = getNestedValue(rawMessages[locale]!, protocol.labelKey)
        expect(typeof label === 'string' && label.trim().length > 0).toBe(true)
      }

      for (const cap of STATIC_IP_CAPABILITY_ITEMS) {
        const label = getNestedValue(rawMessages[locale]!, cap.labelKey)
        expect(typeof label === 'string' && label.trim().length > 0).toBe(true)
      }
    }
  })
})

describe('static IP and procurement RBAC permission gating', () => {
  beforeEach(() => {
    localStorage.clear()
    setActivePinia(createPinia())
  })

  const createStoreWithPermissions = (permissions: string[], isSuper = false) => {
    const store = useAdminAuthStore()
    store.isSuper = isSuper
    store.permissions = permissions
    return store
  }

  it('requires both POST /admin/static-ips/bindings and GET /admin/products for canBindSKU', () => {
    const bindOnly = createStoreWithPermissions(['POST:/admin/static-ips/bindings'])
    expect(resolveStaticIPViewPermissions((p) => bindOnly.hasPermission(p)).canBindSKU).toBe(false)

    const productsOnly = createStoreWithPermissions(['GET:/admin/products'])
    expect(resolveStaticIPViewPermissions((p) => productsOnly.hasPermission(p)).canBindSKU).toBe(false)

    const both = createStoreWithPermissions(['POST:/admin/static-ips/bindings', 'GET:/admin/products'])
    const resolved = resolveStaticIPViewPermissions((p) => both.hasPermission(p))
    expect(resolved.canBindSKU).toBe(true)
    expect(resolved.canViewProducts).toBe(true)
    expect(resolved.canViewConnections).toBe(false)
    expect(resolved.canViewOrders).toBe(false)
    expect(resolved.canViewUsers).toBe(false)
  })

  it('resolves role matrices for support, integration, operations, and finance via useAdminAuthStore', () => {
    const supportStore = createStoreWithPermissions([
      'GET:/admin/orders',
      'GET:/admin/orders/:id',
      'GET:/admin/users/:id',
      'GET:/admin/site-connections',
      'GET:/admin/procurement-orders',
      'GET:/admin/procurement-orders/:id',
      'GET:/admin/static-ips',
      'POST:/admin/static-ips/:id/sync',
      'POST:/admin/static-ips/:id/reset-password',
      'POST:/admin/static-ips/:id/release',
    ])
    const supportStaticIP = resolveStaticIPViewPermissions((p) => supportStore.hasPermission(p))
    expect(supportStaticIP).toMatchObject({
      canViewConnections: true,
      canViewOrders: true,
      canViewUsers: true,
      canViewProcurementOrders: true,
      canBindSKU: false,
      canSyncInstance: true,
      canResetPassword: true,
      canReleaseInstance: true,
      canRunExpiryScan: false,
    })
    const supportProcurement = resolveProcurementOrdersViewPermissions((p) => supportStore.hasPermission(p))
    expect(supportProcurement).toEqual({
      canViewConnections: true,
      canViewOrders: true,
      canViewStaticIPs: true,
      canViewStats: true,
      canRetry: false,
      canCancel: false,
      canDownloadPayload: false,
    })
    expect(canQueryOrderProcurement((p) => supportStore.hasPermission(p))).toBe(true)

    const integrationStore = createStoreWithPermissions([
      'GET:/admin/products',
      'GET:/admin/products/:id',
      'GET:/admin/orders',
      'GET:/admin/orders/:id',
      'GET:/admin/users/:id',
      '*:/admin/site-connections',
      'GET:/admin/procurement-orders',
      'GET:/admin/procurement-orders/stats',
      'GET:/admin/procurement-orders/:id',
      'GET:/admin/procurement-orders/:id/upstream-payload/download',
      'POST:/admin/procurement-orders/:id/retry',
      'POST:/admin/procurement-orders/:id/cancel',
      'GET:/admin/static-ips',
      'POST:/admin/static-ips/bindings',
      'PUT:/admin/static-ips/renew-plans',
      'POST:/admin/static-ips/expiry-scan',
    ])
    const integrationStaticIP = resolveStaticIPViewPermissions((p) => integrationStore.hasPermission(p))
    expect(integrationStaticIP).toMatchObject({
      canViewConnections: true,
      canViewProducts: true,
      canViewOrders: true,
      canViewUsers: true,
      canViewProcurementOrders: true,
      canBindSKU: true,
      canSaveRenewPlans: true,
      canRunExpiryScan: true,
    })
    const integrationProcurement = resolveProcurementOrdersViewPermissions((p) => integrationStore.hasPermission(p))
    expect(integrationProcurement).toEqual({
      canViewConnections: true,
      canViewOrders: true,
      canViewStaticIPs: true,
      canViewStats: true,
      canRetry: true,
      canCancel: true,
      canDownloadPayload: true,
    })

    const operationsStore = createStoreWithPermissions([
      '*:/admin/products',
      'GET:/admin/site-connections',
      'GET:/admin/static-ips',
      'GET:/admin/static-ips/:id',
      'POST:/admin/static-ips/:id/release',
    ])
    const operationsStaticIP = resolveStaticIPViewPermissions((p) => operationsStore.hasPermission(p))
    expect(operationsStaticIP).toMatchObject({
      canViewConnections: true,
      canViewProducts: true,
      canViewOrders: false,
      canViewUsers: false,
      canViewProcurementOrders: false,
      canBindSKU: false,
      canReleaseInstance: true,
    })
    expect(canQueryOrderProcurement((p) => operationsStore.hasPermission(p))).toBe(false)

    const financeStore = createStoreWithPermissions([
      'GET:/admin/orders',
      'GET:/admin/orders/:id',
      'POST:/admin/orders/:id/refund-to-wallet',
    ])
    expect(canQueryOrderProcurement((p) => financeStore.hasPermission(p))).toBe(false)
    expect(STATIC_IP_PERMISSIONS.viewProcurementOrders).toBe('GET:/admin/procurement-orders')
    expect(STATIC_IP_PERMISSIONS.viewStaticIPs).toBe('GET:/admin/static-ips')
  })

  it('wires permission guards into StaticIPs, OrderDetailDialog, ProcurementOrders, and StaticIPSupply views', () => {
    const readView = (relPath: string) =>
      readFileSync(resolve(__dirname, '..', 'views', 'admin', relPath), 'utf-8')

    const staticIpsSource = readView('StaticIPs.vue')
    expect(staticIpsSource).toContain('resolveStaticIPViewPermissions')
    expect(staticIpsSource).toContain('if (!canViewConnections.value)')
    expect(staticIpsSource).toContain('if (!canViewProducts.value)')
    expect(staticIpsSource).toContain('v-if="canViewConnections"')
    expect(staticIpsSource).toContain('v-if="item.order_no && canViewOrders"')
    expect(staticIpsSource).toContain('v-if="item.user_id && canViewUsers"')
    expect(staticIpsSource).toContain('v-if="detailInstance.order_no && canViewOrders"')

    const orderDetailSource = readView('components/OrderDetailDialog.vue')
    expect(orderDetailSource).toContain('canQueryOrderProcurement')
    expect(orderDetailSource).toContain('if (canQueryProcurementOrders.value && selectedOrder.value?.order_no)')
    expect(orderDetailSource).toContain("authStore.hasPermission('GET:/admin/orders/:id/fulfillment/download')")
    expect(orderDetailSource).toContain("authStore.hasPermission('POST:/admin/fulfillments')")
    expect(orderDetailSource).toContain("authStore.hasPermission('POST:/admin/orders/:id/refund-to-wallet')")
    expect(orderDetailSource).toContain("authStore.hasPermission('POST:/admin/orders/:id/manual-refund')")
    expect(orderDetailSource).toContain("authStore.hasPermission('POST:/admin/orders/:id/manual-confirm-payment')")
    expect(orderDetailSource).toContain('v-if="canDownloadFulfillment"')
    expect(orderDetailSource).toContain('v-if="canCreateFulfillment && isOrderDirectlyFulfillable(selectedOrder)"')

    const ordersSource = readView('Orders.vue')
    expect(ordersSource).toContain("authStore.hasPermission('PATCH:/admin/orders/:id')")
    expect(ordersSource).toContain("authStore.hasPermission('POST:/admin/fulfillments')")
    expect(ordersSource).toContain('if (!canUpdateOrderStatus.value || !order) return false')
    expect(ordersSource).toContain('v-if="canCreateFulfillment && fulfillmentAction.kind === \'direct\'"')
    expect(ordersSource).toContain('v-if="canUpdateOrderStatus && order.status === \'delivered\'"')

    const userDetailSource = readView('UserDetail.vue')
    expect(userDetailSource).toContain('useAdminAuthStore')
    expect(userDetailSource).toContain("authStore.hasPermission('GET:/admin/users')")
    expect(userDetailSource).toContain("authStore.hasPermission('GET:/admin/settings')")
    expect(userDetailSource).toContain("authStore.hasPermission('GET:/admin/member-levels')")
    expect(userDetailSource).toContain("authStore.hasPermission('PUT:/admin/users/:id/member-level')")
    expect(userDetailSource).toContain("authStore.hasPermission('GET:/admin/orders')")
    expect(userDetailSource).toContain("authStore.hasPermission('GET:/admin/payments')")
    expect(userDetailSource).toContain("authStore.hasPermission('GET:/admin/users/:id/coupon-usages')")
    expect(userDetailSource).toContain("authStore.hasPermission('GET:/admin/users/:id/wallet')")
    expect(userDetailSource).toContain("authStore.hasPermission('GET:/admin/users/:id/wallet/transactions')")
    expect(userDetailSource).toContain("authStore.hasPermission('POST:/admin/users/:id/wallet/adjust')")
    expect(userDetailSource).toContain("authStore.hasPermission('DELETE:/admin/users/:id/2fa')")
    expect(userDetailSource).toContain('v-if="canViewUsersList" to="/users"')
    expect(userDetailSource).toContain('v-if="canAdjustWallet"')

    const siteConnectionsSource = readView('SiteConnections.vue')
    expect(siteConnectionsSource).toContain('useAdminAuthStore')
    expect(siteConnectionsSource).toContain("authStore.hasPermission('POST:/admin/site-connections')")
    expect(siteConnectionsSource).toContain("authStore.hasPermission('PUT:/admin/site-connections/:id')")
    expect(siteConnectionsSource).toContain("authStore.hasPermission('DELETE:/admin/site-connections/:id')")
    expect(siteConnectionsSource).toContain("authStore.hasPermission('POST:/admin/site-connections/:id/ping')")
    expect(siteConnectionsSource).toContain("authStore.hasPermission('PUT:/admin/site-connections/:id/status')")
    expect(siteConnectionsSource).toContain("authStore.hasPermission('POST:/admin/site-connections/:id/reapply-markup')")
    expect(siteConnectionsSource).toContain('v-if="canCreateConnection"')
    expect(siteConnectionsSource).toContain('v-if="canEditConnection"')
    expect(siteConnectionsSource).toContain('v-if="canPingConnection"')
    expect(siteConnectionsSource).toContain('v-if="canToggleConnectionStatus"')
    expect(siteConnectionsSource).toContain('v-if="canDeleteConnection"')

    const procurementSource = readView('ProcurementOrders.vue')
    expect(procurementSource).toContain('resolveProcurementOrdersViewPermissions')
    expect(procurementSource).toContain('if (!permissions.value.canViewConnections)')
    expect(procurementSource).toContain('v-if="permissions.canViewConnections"')
    expect(procurementSource).toContain('v-if="order.local_order_no && permissions.canViewOrders"')
    expect(procurementSource).toContain('v-if="detailOrder.local_order_no && permissions.canViewOrders"')

    const supplySource = readView('StaticIPSupply.vue')
    expect(supplySource).toContain("authStore.hasPermission('GET:/admin/site-connections')")
    expect(supplySource).toContain('v-if="canViewConnections" v-model="routeFilters.connection_id"')
    expect(supplySource).toContain('v-if="canViewConnections" v-model="syncForm.connection_id"')

    expect(procurementSource).toContain('canCancelProcurement && canCancelProcurementOrder(order)')
    expect(procurementSource).toContain('canCancelProcurement && canCancelProcurementOrder(detailOrder)')
    expect(procurementSource).toContain('data-testid="procurement-cancel-btn"')
    expect(procurementSource).toContain('data-testid="procurement-ipdeep-no-cancel-notice"')
    expect(procurementSource).toContain('data-testid="procurement-view-static-ips-link"')
    expect(procurementSource).toContain('permissions.canViewStaticIPs && isStaticIPProcurementOrder(')
    expect(procurementSource).toContain('parseProcurementOrdersRouteQuery')

    expect(staticIpsSource).toContain('data-testid="static-ip-view-procurement-link"')
    expect(staticIpsSource).toContain('data-testid="static-ip-active-procurement-filter"')
    expect(staticIpsSource).toContain('canViewProcurementOrders')
    expect(staticIpsSource).toContain('parseStaticIPsRouteQuery')

    expect(orderDetailSource).toContain('data-testid="order-detail-view-procurement-link"')
    expect(orderDetailSource).toContain('data-testid="order-detail-view-static-ips-link"')
    expect(orderDetailSource).toContain('canViewStaticIPs && isSelectedOrderStaticIP')
    expect(orderDetailSource).toContain('STATIC_IP_PERMISSIONS.viewStaticIPs')
  })
})

describe('canCancelProcurementOrder matrix', () => {
  const statuses = [
    'pending',
    'submitted',
    'accepted',
    'failed',
    'rejected',
    'fulfilled',
    'completed',
    'canceled',
    'failed_definitive',
    'partially_refunded',
    'refunded',
  ] as const

  it('evaluates ipdeep vs dujiao-next across every procurement status', () => {
    const expectedDujiao: Record<(typeof statuses)[number], boolean> = {
      pending: true,
      submitted: false,
      accepted: true,
      failed: true,
      rejected: true,
      fulfilled: false,
      completed: false,
      canceled: false,
      failed_definitive: false,
      partially_refunded: false,
      refunded: false,
    }
    const expectedIPDeep: Record<(typeof statuses)[number], boolean> = {
      pending: true,
      submitted: false,
      accepted: false,
      failed: true,
      rejected: true,
      fulfilled: false,
      completed: false,
      canceled: false,
      failed_definitive: false,
      partially_refunded: false,
      refunded: false,
    }

    for (const status of statuses) {
      expect(
        canCancelProcurementOrder({
          status,
          supports_cancel_order: true,
          connection: { protocol: 'dujiao-next' },
        }),
        `dujiao-next:${status}`,
      ).toBe(expectedDujiao[status])

      expect(
        canCancelProcurementOrder({
          status,
          supports_cancel_order: false,
          connection: { protocol: 'ipdeep' },
        }),
        `ipdeep:${status}`,
      ).toBe(expectedIPDeep[status])
    }
  })

  it('trusts supports_cancel_order directly and handles null inputs safely', () => {
    expect(canCancelProcurementOrder(null)).toBe(false)
    expect(canCancelProcurementOrder(undefined)).toBe(false)
    expect(canCancelProcurementOrder({ status: 'accepted', supports_cancel_order: false })).toBe(false)
    expect(canCancelProcurementOrder({ status: 'accepted', supports_cancel_order: false, connection: { protocol: 'proxy-cheap' } })).toBe(false)
    expect(canCancelProcurementOrder({ status: 'accepted', connection: { protocol: 'dujiao-next' } })).toBe(true)
    expect(canCancelProcurementOrder({ status: 'accepted', supports_cancel_order: true })).toBe(true)
  })
})

describe('static IP order detection and cross-page deep-link helpers', () => {
  it('identifies static IP procurement orders and local orders accurately', () => {
    expect(isStaticIPProcurementOrder({ connection: { protocol: 'ipdeep' } })).toBe(true)
    expect(isStaticIPProcurementOrder({ action_type: 'renew' })).toBe(true)
    expect(isStaticIPProcurementOrder({ action_type: 'change_bandwidth' })).toBe(true)
    expect(isStaticIPProcurementOrder({ upstream_spec: { setmeal_id: 'm30' } })).toBe(true)
    expect(isStaticIPProcurementOrder({ connection: { protocol: 'dujiao-next' }, action_type: 'purchase' })).toBe(false)

    expect(
      isAdminStaticIPOrder(
        { id: 1, order_no: 'ORD-1', fulfillment: { delivery_data: { schema: 'static_ip_v1' } } as any },
        null,
      ),
    ).toBe(true)
    expect(
      isAdminStaticIPOrder(
        {
          id: 2,
          order_no: 'ORD-2',
          items: [{ sku_snapshot: { spec_values: { proxy_type: 'isp' } } } as any],
        },
        null,
      ),
    ).toBe(true)
    expect(
      isAdminStaticIPOrder(
        {
          id: 3,
          order_no: 'ORD-PARENT',
          children: [
            { id: 4, order_no: 'ORD-CHILD-IP', items: [{ sku_snapshot: { action: 'renew' } } as any] } as any,
          ],
        },
        null,
      ),
    ).toBe(true)
    expect(
      resolveAdminOrderStaticIPOrderNo(
        {
          id: 3,
          order_no: 'ORD-PARENT',
          items: [{ sku_snapshot: { spec_values: { proxy_type: 'static_residential' } } } as any],
          children: [
            { id: 4, order_no: 'ORD-CHILD-IP', items: [{ sku_snapshot: { spec_values: { proxy_type: 'static_residential' } } } as any] } as any,
          ],
        },
        null,
      ),
    ).toBe('ORD-CHILD-IP')
    expect(
      resolveAdminOrderStaticIPOrderNo(
        {
          id: 31,
          order_no: 'ORD-STANDALONE-RENEW',
          items: [{ sku_snapshot: { action: 'renew' } } as any],
          children: [],
        },
        null,
      ),
    ).toBe('ORD-STANDALONE-RENEW')
    expect(isAdminStaticIPOrder({ id: 5, order_no: 'ORD-NORMAL', items: [] }, null)).toBe(false)
  })

  it('normalizes procurement orders and static IPs route queries cleanly', () => {
    expect(
      parseProcurementOrdersRouteQuery({
        id: ' 42 ',
        order_no: ' ORD-100 ',
        upstream_order_no: ' UP-200 ',
        connection_id: '7',
        status: 'Accepted',
      }),
    ).toEqual({
      id: '42',
      order_no: 'ORD-100',
      upstream_order_no: 'UP-200',
      connection_id: '7',
      status: 'accepted',
    })

    expect(
      parseProcurementOrdersRouteQuery({
        id: '0',
        connection_id: 'abc',
        status: 'not_a_status',
      }),
    ).toEqual({
      id: '',
      order_no: '',
      upstream_order_no: '',
      connection_id: '__all__',
      status: '__all__',
    })

    expect(
      parseStaticIPsRouteQuery({
        order_no: ' ORD-9 ',
        order_id: '15',
        procurement_order_id: '88',
        upstream_order_no: ' IPD-99 ',
        user_id: '3',
        user_email: ' buyer@example.com ',
        country_code: ' jp ',
        keyword: ' 1.2.3.4 ',
        status: 'active',
        connection_id: '4',
      }),
    ).toEqual({
      tab: 'instances',
      source_type: '__all__',
      status: 'active',
      connection_id: '4',
      order_no: 'ORD-9',
      order_id: '15',
      procurement_order_id: '88',
      upstream_order_no: 'IPD-99',
      user_id: '3',
      user_email: 'buyer@example.com',
      country_code: 'JP',
      exit_ip: '',
      keyword: '1.2.3.4',
    })

    expect(
      parseStaticIPsRouteQuery({
        tab: 'renewals',
        source_type: 'manual',
        status: 'in_stock',
      }),
    ).toMatchObject({
      tab: 'renewals',
      source_type: 'manual',
      status: 'in_stock',
    })

    expect(parseStaticIPsRouteQuery({ procurement_order_id: '-5', order_id: 'abc', user_id: '0' })).toMatchObject({
      tab: 'instances',
      source_type: '__all__',
      procurement_order_id: '',
      order_id: '',
      user_id: '',
      status: '__all__',
      connection_id: '__all__',
    })
  })

  it('builds router locations without /admin prefix', () => {
    expect(buildManualStaticIPRenewalsRouteLocation('ORD-RENEW-1')).toEqual({
      path: '/static-ips',
      query: { tab: 'renewals', order_no: 'ORD-RENEW-1' },
    })
    expect(buildManualStaticIPRenewalsRouteLocation()).toEqual({
      path: '/static-ips',
      query: { tab: 'renewals' },
    })
    expect(buildProcurementOrdersRouteLocation({ id: 99, upstream_order_no: 'UP-1', order_no: 'ORD-1' })).toEqual({
      path: '/procurement-orders',
      query: { id: '99' },
    })
    expect(buildProcurementOrdersRouteLocation({ id: 0, upstream_order_no: ' UP-1 ', order_no: 'ORD-1' })).toEqual({
      path: '/procurement-orders',
      query: { upstream_order_no: 'UP-1' },
    })
    expect(buildProcurementOrdersRouteLocation({ order_no: ' ORD-1 ' })).toEqual({
      path: '/procurement-orders',
      query: { order_no: 'ORD-1' },
    })
    expect(buildStaticIPsRouteLocation({ procurement_order_id: 77 })).toEqual({
      path: '/static-ips',
      query: { procurement_order_id: '77' },
    })
    expect(buildStaticIPsRouteLocation({ order_no: ' ORD-77 ' })).toEqual({
      path: '/static-ips',
      query: { order_no: 'ORD-77' },
    })
  })
})

describe('static IP operator display and spec helpers', () => {
  const catalog: StaticIPCatalogCountryOption[] = [
    {
      code: 'AU',
      region_code: 'APAC',
      name: { 'zh-CN': '澳大利亚', 'zh-TW': '澳洲', 'en-US': 'Australia' },
      cities: [
        { code: 'SYD', name: { 'zh-CN': '悉尼', 'zh-TW': '雪梨', 'en-US': 'Sydney' } },
      ],
    },
    {
      code: 'US',
      region_code: 'NA',
      name: { 'zh-CN': '美国', 'zh-TW': '美國', 'en-US': 'United States' },
      cities: [
        { code: 'LAX', name: { 'zh-CN': '洛杉矶', 'zh-TW': '洛杉磯', 'en-US': 'Los Angeles' } },
      ],
    },
  ]

  it('parses 4-segment and legacy 6-segment spec keys and rejects malformed input', () => {
    expect(parseStaticIPSpecKey('res_test:au:random:10m')).toEqual({
      line_code: 'res_test',
      country_code: 'AU',
      city_code: 'RANDOM',
      bandwidth_mbps: 10,
    })
    expect(parseStaticIPSpecKey('res_std:US:LAX:0m')).toEqual({
      line_code: 'res_std',
      country_code: 'US',
      city_code: 'LAX',
      bandwidth_mbps: 0,
    })
    expect(parseStaticIPSpecKey('staticresidential:APAC:AU:SYD:0:20')).toEqual({
      line_code: 'staticresidential',
      country_code: 'AU',
      city_code: 'SYD',
      bandwidth_mbps: 20,
    })
    expect(parseStaticIPSpecKey('staticresidential:NA:US:LAX:1:10m')).toEqual({
      line_code: 'staticresidential',
      country_code: 'US',
      city_code: 'LAX',
      bandwidth_mbps: 10,
    })
    expect(parseStaticIPSpecKey('')).toBeNull()
    expect(parseStaticIPSpecKey('not-a-spec-key')).toBeNull()
    expect(parseStaticIPSpecKey('res_std:US:LAX:abc')).toBeNull()
    expect(parseStaticIPSpecKey('a:b:c:d:notnum:10')).toBeNull()
  })

  it('parses SKU codes with and without bandwidth segment', () => {
    expect(parseStaticIPSKUCode('AU-RANDOM-10M-30D')).toEqual({
      country_code: 'AU',
      city_code: 'RANDOM',
      bandwidth_mbps: 10,
      duration_days: 30,
    })
    expect(parseStaticIPSKUCode('us-new_york-90d')).toEqual({
      country_code: 'US',
      city_code: 'NEW_YORK',
      bandwidth_mbps: 0,
      duration_days: 90,
    })
    expect(parseStaticIPSKUCode('AU-RANDOM-0D')).toBeNull()
    expect(parseStaticIPSKUCode('INVALID')).toBeNull()
  })

  it('builds canonical renew spec keys matching backend normalization', () => {
    expect(buildStaticIPRenewSpecKey(' Res_Std ', 'us', 'lax', 10)).toBe('res_std:US:LAX:10m')
    expect(buildStaticIPRenewSpecKey('res_std', 'au', '', -5)).toBe('res_std:AU:RANDOM:0m')
    expect(buildStaticIPRenewSpecKey('', 'US', 'LAX', 10)).toBe('')
    expect(buildStaticIPRenewSpecKey('res_std', '', 'LAX', 10)).toBe('')
  })

  it('resolves country display names with localized map, catalog, Intl, and raw fallback priority', () => {
    expect(
      resolveStaticIPCountryDisplayName('AU', { 'zh-CN': '澳洲定制', 'en-US': 'AU Custom' }, 'zh-CN', catalog),
    ).toBe('澳洲定制')
    expect(resolveStaticIPCountryDisplayName('AU', 'AU', 'zh-TW', catalog)).toBe('澳洲')
    expect(resolveStaticIPCountryDisplayName('AU', undefined, 'en-US', catalog)).toBe('Australia')
    expect(resolveStaticIPCountryDisplayName('PT', undefined, 'zh-CN', catalog)).toBe('葡萄牙')
    expect(resolveStaticIPCountryDisplayName('PT', undefined, 'en-US', catalog)).toBe('Portugal')
    expect(resolveStaticIPCountryDisplayName('CUSTOM', undefined, 'zh-CN', catalog)).toBe('CUSTOM')
  })

  it('resolves city display names across localized map, catalog, RANDOM label, and fallback', () => {
    expect(
      resolveStaticIPCityDisplayName('AU', 'SYD', { 'zh-CN': '悉尼专享', 'en-US': 'Sydney VIP' }, 'zh-CN', catalog, '随机城市'),
    ).toBe('悉尼专享')
    expect(resolveStaticIPCityDisplayName('AU', 'SYD', 'SYD', 'zh-CN', catalog, '随机城市')).toBe('悉尼')
    expect(resolveStaticIPCityDisplayName('AU', 'SYD', undefined, 'zh-TW', catalog, '隨機城市')).toBe('雪梨')
    expect(resolveStaticIPCityDisplayName('AU', 'RANDOM', 'RANDOM', 'zh-CN', catalog, '随机城市')).toBe('随机城市')
    expect(resolveStaticIPCityDisplayName('AU', 'MEL', undefined, 'zh-CN', catalog, '随机城市')).toBe('MEL')
  })

  it('formats operator-facing spec summaries with and without duration and bandwidth', () => {
    expect(
      formatStaticIPSpecSummary(
        {
          country_code: 'AU',
          country_name: { 'zh-CN': '澳大利亚', 'en-US': 'Australia' },
          city_code: 'RANDOM',
          bandwidth_mbps: 10,
          duration_days: 30,
        },
        {
          locale: 'zh-CN',
          catalogCountries: catalog,
          randomCityLabel: '随机城市',
          formatDuration: (days) => `${days} 天`,
          includeDuration: true,
        },
      ),
    ).toBe('澳大利亚 · 随机城市 · 10M · 30 天')

    expect(
      formatStaticIPSpecSummary(
        {
          spec_key: 'res_test:AU:SYD:10m',
          duration_days: 30,
        },
        {
          locale: 'zh-CN',
          catalogCountries: catalog,
          randomCityLabel: '随机城市',
          formatDuration: (days) => `${days} 天`,
          includeDuration: false,
        },
      ),
    ).toBe('澳大利亚 · 悉尼 · 10M')

    expect(
      formatStaticIPSpecSummary(
        {
          sku_code: 'PT-RANDOM-30D',
        },
        {
          locale: 'zh-CN',
          catalogCountries: catalog,
          randomCityLabel: '随机城市',
          formatDuration: (days) => `${days} 天`,
        },
      ),
    ).toBe('葡萄牙 · 随机城市 · 30 天')

    expect(
      formatStaticIPSpecSummary(
        { spec_key: 'legacy-unstructured' },
        { locale: 'zh-CN', catalogCountries: catalog },
      ),
    ).toBe('legacy-unstructured')
  })

  it('resolves country filter input from ISO codes, localized names, English names, and labels', () => {
    expect(resolveStaticIPCountryCodeInput('au', 'zh-CN', catalog)).toBe('AU')
    expect(resolveStaticIPCountryCodeInput('澳大利亚', 'zh-CN', catalog)).toBe('AU')
    expect(resolveStaticIPCountryCodeInput('澳洲', 'zh-TW', catalog)).toBe('AU')
    expect(resolveStaticIPCountryCodeInput('Australia', 'zh-CN', catalog)).toBe('AU')
    expect(resolveStaticIPCountryCodeInput('葡萄牙', 'zh-CN', catalog)).toBe('PT')
    expect(resolveStaticIPCountryCodeInput('美国 (US)', 'zh-CN', catalog)).toBe('US')
    expect(resolveStaticIPCountryCodeInput('unknown-place', 'zh-CN', catalog)).toBe('UNKNOWN-PLACE')
    expect(isValidStaticIPCountryCode('PT', catalog)).toBe(true)
    expect(isValidStaticIPCountryCode('ZZ', catalog)).toBe(false)
  })

  it('localizes formatStaticIPRegion when options are supplied while preserving 1-arg compatibility', () => {
    expect(
      formatStaticIPRegion({
        area_name: 'APAC',
        area_code: 'APAC',
        country_name: 'AU',
        country_code: 'AU',
        city_name: 'RANDOM',
        city_code: 'RANDOM',
      }),
    ).toBe('AU / RANDOM')

    expect(
      formatStaticIPRegion(
        {
          area_name: 'APAC',
          area_code: 'APAC',
          country_name: 'AU',
          country_code: 'AU',
          city_name: 'RANDOM',
          city_code: 'RANDOM',
        },
        { locale: 'zh-CN', randomCityLabel: '随机城市', catalogCountries: catalog },
      ),
    ).toBe('澳大利亚 / 随机城市')

    expect(
      formatStaticIPRegion(
        {
          area_name: 'NA',
          area_code: 'NA',
          country_name: '美国（原生住宅）',
          country_code: 'US',
          city_name: '洛杉矶',
          city_code: 'LAX',
        },
        { locale: 'zh-CN', randomCityLabel: '随机城市' },
      ),
    ).toBe('美国（原生住宅） / 洛杉矶')

    expect(
      formatStaticIPRegion(
        {
          area_name: 'AP',
          area_code: 'AP',
          country_name: 'Singapore',
          country_code: 'SG',
          city_name: '新加坡',
          city_code: 'SIN',
        },
        { locale: 'zh-CN' },
      ),
    ).toBe('新加坡')

    const localizedFlat = flattenStaticProxyAreas(
      [
        {
          code: 'NA',
          name: '北美',
          level: 1,
          sort_code: 1,
          children: [
            {
              code: 'US',
              name: 'US',
              level: 2,
              sort_code: 1,
              children: [{ code: 'LAX', name: 'Los Angeles', level: 3, sort_code: 1 }],
            },
          ],
        },
      ],
      'zh-CN',
    )
    expect(localizedFlat[0]?.label).toBe('北美 / 美国 / Los Angeles')
  })

  it('maps proxy types, rounding modes, and connection protocols to i18n keys', () => {
    expect(getStaticIPProxyTypeLabelKey('residential')).toBe('staticIpSupply.lines.categories.residential')
    expect(getStaticIPProxyTypeLabelKey('staticresidential')).toBe('staticIpSupply.lines.categories.residential')
    expect(getStaticIPProxyTypeLabelKey('ISP')).toBe('staticIpSupply.lines.categories.residential')
    expect(getStaticIPProxyTypeLabelKey('datacenter')).toBe('staticIpSupply.lines.categories.datacenter')
    expect(getStaticIPProxyTypeLabelKey('staticdatacenter')).toBe('staticIpSupply.lines.categories.datacenter')
    expect(getStaticIPProxyTypeLabelKey('dc')).toBe('staticIpSupply.lines.categories.datacenter')
    expect(getStaticIPProxyTypeLabelKey('mobile')).toBe('staticIpSupply.lines.categories.mobile')
    expect(getStaticIPProxyTypeLabelKey('staticmobile')).toBe('staticIpSupply.lines.categories.mobile')
    expect(getStaticIPProxyTypeLabelKey('unknown')).toBe('')

    expect(getPriceRoundingModeLabelKey('none')).toBe('siteConnections.form.roundingNone')
    expect(getPriceRoundingModeLabelKey('ceil_int')).toBe('siteConnections.form.roundingCeilInt')
    expect(getPriceRoundingModeLabelKey('ceil_tenth')).toBe('siteConnections.form.roundingCeilTenth')
    expect(getPriceRoundingModeLabelKey(undefined)).toBe('siteConnections.form.roundingNone')

    expect(getConnectionProtocolLabelKey('ipdeep')).toBe('siteConnections.protocols.ipdeep')
    expect(getConnectionProtocolLabelKey('proxy-cheap')).toBe('siteConnections.protocols.proxyCheap')
    expect(getConnectionProtocolLabelKey('dujiao-next')).toBe('siteConnections.protocols.dujiaoNext')
    expect(getConnectionProtocolLabelKey('custom')).toBe('')
  })
})

describe('manual static IP lifecycle and datetime helpers', () => {
  it('distinguishes manual instances and gates assign/reclaim rules', () => {
    const now = Date.parse('2026-06-01T00:00:00Z')
    expect(isManualStaticIPInstance({ source_type: 'manual' })).toBe(true)
    expect(isManualStaticIPInstance({ source_type: 'upstream' })).toBe(false)
    expect(isManualStaticIPInstance({ source_type: undefined })).toBe(false)

    expect(
      canAssignManualStaticIP(
        { source_type: 'manual', status: 'in_stock', expire_at: '2026-07-01T00:00:00Z', pending_operation_id: 0 },
        now,
      ),
    ).toBe(true)
    expect(
      canAssignManualStaticIP(
        { source_type: 'manual', status: 'in_stock', expire_at: '2026-05-01T00:00:00Z', pending_operation_id: 0 },
        now,
      ),
    ).toBe(false)
    expect(
      canAssignManualStaticIP(
        { source_type: 'manual', status: 'active', expire_at: '2026-07-01T00:00:00Z', pending_operation_id: 0 },
        now,
      ),
    ).toBe(false)
    expect(
      canAssignManualStaticIP(
        { source_type: 'upstream', status: 'in_stock', expire_at: '2026-07-01T00:00:00Z', pending_operation_id: 0 },
        now,
      ),
    ).toBe(false)

    expect(
      canReclaimManualStaticIP({ source_type: 'manual', status: 'active', user_id: 5, pending_operation_id: 0 }),
    ).toBe(true)
    expect(
      canReclaimManualStaticIP({ source_type: 'manual', status: 'expiring_soon', user_id: 5, pending_operation_id: 12 }),
    ).toBe(false)
    expect(
      canReclaimManualStaticIP({ source_type: 'manual', status: 'in_stock', user_id: 0, pending_operation_id: 0 }),
    ).toBe(false)
    expect(
      canReclaimManualStaticIP({ source_type: 'manual', status: 'released', user_id: 5, pending_operation_id: 0 }),
    ).toBe(false)
    expect(
      canReclaimManualStaticIP({ source_type: 'upstream', status: 'active', user_id: 5, pending_operation_id: 0 }),
    ).toBe(false)
  })

  it('round-trips datetime-local input strings with ISO timestamps', () => {
    const iso = '2026-08-15T10:30:00.000Z'
    const localInput = formatDateTimeLocalInput(iso)
    expect(localInput).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/)
    expect(parseDateTimeLocalToISO(localInput)).toBe(iso)
    expect(formatDateTimeLocalInput('')).toBe('')
    expect(formatDateTimeLocalInput('not-a-date')).toBe('')
    expect(parseDateTimeLocalToISO('')).toBeNull()
    expect(parseDateTimeLocalToISO('invalid')).toBeNull()
  })
})

describe('ProxyCheapSyncConfig parse, validate, serialize, and extra_config preservation', () => {
  it('exposes all supported services including dedicated-mobile dedicated and premium', () => {
    const keys = PROXY_CHEAP_SERVICE_OPTIONS.map((opt) => `${opt.service_id}:${opt.plan_id}`)
    expect(keys).toContain('static-residential-ipv4:basic')
    expect(keys).toContain('static-residential-ipv4:standard')
    expect(keys).toContain('static-residential-ipv4:premium')
    expect(keys).toContain('static-datacenter-ipv4:basic')
    expect(keys).toContain('static-datacenter-ipv4:standard')
    expect(keys).toContain('static-datacenter-ipv4:premium')
    expect(keys).toContain('dedicated-mobile:dedicated')
    expect(keys).toContain('dedicated-mobile:premium')
  })

  it('parses defaults and sanitizes persisted proxy_cheap config cleanly', () => {
    expect(parseProxyCheapSyncConfig(null)).toEqual({
      services: [{ service_id: 'static-residential-ipv4', plan_id: 'standard' }],
      countries: [],
      location_granularity: 'country',
      city_countries: [],
      periods_months: [1, 2, 3],
      coupon_code: '',
    })

    const parsed = parseProxyCheapSyncConfig({
      custom_key: 'keep-me',
      proxy_cheap: {
        services: [
          { service_id: 'dedicated-mobile', plan_id: 'premium' },
          { service_id: 'static-residential-ipv4', plan_id: 'standard' },
          { service_id: 'static-residential-ipv4', plan_id: 'standard' },
          { service_id: 'invalid-service', plan_id: 'basic' },
        ],
        countries: ['us', 'GB', 'us', 'INVALID'],
        location_granularity: 'city',
        city_countries: ['us'],
        periods_months: [6, 1, 3, 1, 99],
        coupon_code: '  SAVE10  ',
      },
    })
    expect(parsed).toEqual({
      services: [
        { service_id: 'dedicated-mobile', plan_id: 'premium' },
        { service_id: 'static-residential-ipv4', plan_id: 'standard' },
      ],
      countries: ['US', 'GB'],
      location_granularity: 'city',
      city_countries: ['US'],
      periods_months: [1, 3, 6],
      coupon_code: 'SAVE10',
    })
  })

  it('validates draft inputs and serializes while preserving unknown extra_config keys', () => {
    const invalid = validateAndSerializeProxyCheapSyncConfig({
      serviceKeys: [],
      countriesText: 'US, INVALID',
      location_granularity: 'city',
      cityCountriesText: '',
      periods_months: [],
      coupon_code: 'x'.repeat(65),
    })
    expect(invalid.valid).toBe(false)
    expect(invalid.errors).toEqual({
      services: 'required',
      countries: 'invalid_codes',
      city_countries: 'required',
      periods_months: 'required',
      coupon_code: 'too_long',
    })

    const draft = toProxyCheapSyncFormDraft(
      parseProxyCheapSyncConfig({
        proxy_cheap: {
          services: [{ service_id: 'dedicated-mobile', plan_id: 'dedicated' }],
          countries: ['US', 'DE'],
          location_granularity: 'city',
          city_countries: ['US'],
          periods_months: [1, 3],
          coupon_code: 'VIP5',
        },
      }),
    )
    const valid = validateAndSerializeProxyCheapSyncConfig(draft)
    expect(valid.valid).toBe(true)
    expect(valid.config).toEqual({
      services: [{ service_id: 'dedicated-mobile', plan_id: 'dedicated' }],
      countries: ['US', 'DE'],
      location_granularity: 'city',
      city_countries: ['US'],
      periods_months: [1, 3],
      coupon_code: 'VIP5',
    })

    const preserved = extractPreservedExtraConfig({
      static_ip_pricing: { min_profit_per_30d: 20 },
      proxy_cheap: { services: [] },
      webhook_secret_note: 'custom-value',
      nested_meta: { flag: true },
    })
    expect(preserved).toEqual({
      webhook_secret_note: 'custom-value',
      nested_meta: { flag: true },
    })

    const merged = mergeConnectionExtraConfig(preserved, {
      staticIpPricing: { min_profit_per_30d: 25 },
      proxyCheap: valid.config,
    })
    expect(merged).toEqual({
      webhook_secret_note: 'custom-value',
      nested_meta: { flag: true },
      static_ip_pricing: { min_profit_per_30d: 25 },
      proxy_cheap: valid.config,
    })
  })
})

describe('structured capability_contract parse and sync helpers', () => {
  it('parses full contract including legacy udp key and preserves unknown keys on write-back', () => {
    const base = {
      native_type: 1,
      custom_hint: 'preserve-me',
      service_tier: 'dedicated',
      badge_text: { 'zh-CN': '高速推荐', 'zh-TW': '高速推薦', 'en-US': 'High Speed', 'ja-JP': '高速' },
      badge_style: 'primary',
      bandwidth_label: { 'zh-CN': '高速带宽', 'en-US': 'High Speed' },
      bandwidth_desc: { 'zh-CN': '原生独享 ISP' },
      use_case: { 'zh-CN': '直播推流' },
      high_bandwidth: true,
      protocols: ['socks5', 'HTTP'],
      supports_change_password: true,
      supports_change_bandwidth: false,
      whitelist: false,
      udp: true,
    }

    const draft = parseCapabilityContractToDraft(base)
    expect(draft.service_tier).toBe('dedicated')
    expect(draft.badge_style).toBe('primary')
    expect(draft.high_bandwidth).toBe(true)
    expect(draft.protocols).toEqual(['HTTP', 'SOCKS5'])
    expect(draft.supports_change_password).toBe(true)
    expect(draft.supports_change_bandwidth).toBe(false)
    expect(draft.supports_udp).toBe(true)

    draft.protocols = ['HTTP', 'HTTPS', 'SOCKS5']
    draft.supports_udp = false
    const updated = applyCapabilityDraftToContract(base, draft)
    expect(updated.native_type).toBe(1)
    expect(updated.custom_hint).toBe('preserve-me')
    expect(updated.badge_text).toEqual({
      'ja-JP': '高速',
      'zh-CN': '高速推荐',
      'zh-TW': '高速推薦',
      'en-US': 'High Speed',
    })
    expect(updated.protocols).toEqual(['HTTP', 'HTTPS', 'SOCKS5'])
    expect(updated.udp).toBeUndefined()
    expect(updated.supports_udp).toBeUndefined()
    expect(updated.supports_change_bandwidth).toBe(false)
  })

  it('keeps untouched empty capability draft as empty object', () => {
    expect(applyCapabilityDraftToContract({}, createEmptyCapabilityDraft())).toEqual({})
  })
})

describe('instance auth_mode, ISP, and multi-port extractors', () => {
  it('extracts auth_mode, isp_name, and non-zero ports in canonical order', () => {
    const inst = {
      auth_mode: 'userpass',
      provider_meta: {
        isp_name: 'AT&T',
        ports: { socks5: '31114', http: 31112, https: '0' },
      },
    }
    expect(extractStaticIPAuthMode(inst)).toBe('userpass')
    expect(extractStaticIPISPName(inst)).toBe('AT&T')
    expect(extractStaticIPPorts(inst)).toEqual([
      { protocol: 'http', label: 'HTTP', port: '31112' },
      { protocol: 'socks5', label: 'SOCKS5', port: '31114' },
    ])
    expect(extractStaticIPAuthMode({ provider_meta: { auth_mode: 'WHITELIST' } })).toBe('whitelist')
    expect(extractStaticIPPorts({ provider_meta: {} })).toEqual([])
  })
})
