import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { fulfillmentTypeLabel, isAutoFulfillmentType } from '../src/utils/fulfillment.ts'

const __dirname = dirname(fileURLToPath(import.meta.url))

function createLocaleTranslator(locale: 'zh-CN' | 'zh-TW' | 'en-US') {
  const bundle = JSON.parse(
    readFileSync(resolve(__dirname, `../src/i18n/locales/${locale}.json`), 'utf8'),
  ) as Record<string, any>
  return (key: string) => {
    const parts = key.split('.')
    let current: any = bundle
    for (const part of parts) {
      current = current?.[part]
    }
    return typeof current === 'string' ? current : key
  }
}

test('isAutoFulfillmentType treats auto and upstream as instant delivery', () => {
  assert.equal(isAutoFulfillmentType('auto'), true)
  assert.equal(isAutoFulfillmentType('upstream'), true)
  assert.equal(isAutoFulfillmentType('manual'), false)
  assert.equal(isAutoFulfillmentType(''), false)
  assert.equal(isAutoFulfillmentType(undefined), false)
})

test('fulfillmentTypeLabel maps upstream to automated delivery in all three locales', () => {
  const expected: Record<'zh-CN' | 'zh-TW' | 'en-US', { upstream: string; auto: string; manual: string }> = {
    'zh-CN': { upstream: '自动交付', auto: '自动交付', manual: '人工交付' },
    'zh-TW': { upstream: '自動交付', auto: '自動交付', manual: '人工交付' },
    'en-US': { upstream: 'Instant Delivery', auto: 'Auto', manual: 'Manual' },
  }

  for (const locale of ['zh-CN', 'zh-TW', 'en-US'] as const) {
    const t = createLocaleTranslator(locale)
    assert.equal(fulfillmentTypeLabel(t, 'upstream'), expected[locale].upstream)
    assert.equal(fulfillmentTypeLabel(t, 'auto'), expected[locale].auto)
    assert.equal(fulfillmentTypeLabel(t, 'manual'), expected[locale].manual)
    assert.equal(fulfillmentTypeLabel(t, ''), '-')
    assert.equal(fulfillmentTypeLabel(t, undefined), '-')
    assert.equal(fulfillmentTypeLabel(t, 'custom_mode'), 'custom_mode')
  }
})

test('all three storefront Cart templates use isAutoFulfillmentType for icons and labels', () => {
  const cartFiles = [
    '../src/views/Cart.vue',
    '../src/templates/atelier/Cart.vue',
    '../src/templates/vault/Cart.vue',
  ]
  for (const relPath of cartFiles) {
    const src = readFileSync(resolve(__dirname, relPath), 'utf8')
    assert.ok(src.includes('isAutoFulfillmentType'), `${relPath} must use isAutoFulfillmentType`)
    assert.equal(
      src.includes("item.fulfillmentType === 'auto'"),
      false,
      `${relPath} must not compare item.fulfillmentType === 'auto' directly`,
    )
  }
})
