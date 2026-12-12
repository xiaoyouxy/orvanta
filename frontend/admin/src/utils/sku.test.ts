import { describe, expect, it } from 'vitest'
import {
  formatCurrentLocaleSkuSpec,
  formatSkuDisplayLabel,
  formatSkuSpecValues,
} from './sku'

describe('admin sku display formatting', () => {
  it('formats static IP purchase specs with localized country and RANDOM city while stripping internal keys', () => {
    const specValues = {
      country_code: 'US',
      city_code: 'RANDOM',
      bandwidth_mbps: 10,
      duration_days: 30,
      renew_spec_key: 'res_pro:US:RANDOM:10m',
      connection_id: 7,
    }
    expect(formatSkuSpecValues(specValues, 'zh-CN')).toBe('美国 / 随机城市 · 10 Mbps · 30 天')
    expect(formatSkuSpecValues(specValues, 'zh-TW')).toBe('美國 / 隨機城市 · 10 Mbps · 30 天')
    expect(formatSkuSpecValues(specValues, 'en-US')).toBe('United States / Random City · 10 Mbps · 30 days')
  })

  it('formats static IP renew and bandwidth upgrade snapshots', () => {
    expect(
      formatSkuDisplayLabel(
        {
          sku_code: 'RENEW-30D',
          spec_values: { action: 'renew', duration_days: 30, target_instance_ids: [1, 2] },
        },
        'zh-CN',
      ),
    ).toBe('静态 IP 续费 · 30 天 · 2 台 · RENEW-30D')

    expect(
      formatSkuDisplayLabel(
        {
          action: 'change_bandwidth',
          target_mbps: 20,
        },
        'zh-TW',
      ),
    ).toBe('靜態 IP 升配頻寬 · 20 Mbps')
  })

  it('does not misclassify regular products with duration_days or localized card-secret specs', () => {
    expect(
      formatSkuSpecValues({ 套餐: '月卡', duration_days: 30, connection_id: 3 }, 'zh-CN'),
    ).toBe('套餐: 月卡 / duration_days: 30')

    expect(
      formatCurrentLocaleSkuSpec({ 'zh-CN': '标准版', 'en-US': 'Standard' }, 'zh-CN'),
    ).toBe('标准版')
  })

  it('localizes non-catalog ISO codes and preserves custom operator labels', () => {
    expect(
      formatSkuSpecValues(
        { country_code: 'CZ', country_name: 'Czechia', city_code: 'RANDOM', duration_days: 30 },
        'zh-CN',
      ),
    ).toBe('捷克 / 随机城市 · 30 天')

    expect(
      formatSkuSpecValues(
        { country_code: 'HK', country_name: 'Hong Kong', city_code: 'HKG', duration_days: 30 },
        'zh-TW',
      ),
    ).toBe('中國香港 / 香港 · 30 天')

    expect(
      formatSkuSpecValues(
        { country_code: 'US', country_name: '美国（原生住宅）', city_code: 'LAX', duration_days: 30 },
        'zh-CN',
      ),
    ).toBe('美国（原生住宅） / 洛杉矶 · 30 天')
  })
})
