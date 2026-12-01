import test from 'node:test'
import assert from 'node:assert/strict'
import {
  DEFAULT_BRAND_INITIAL,
  DEFAULT_BRAND_NAME,
  DEFAULT_SITE_ICON,
  resolveBrandSiteName,
} from '../src/utils/brand.ts'

test('resolveBrandSiteName returns trimmed string or default brand name', () => {
  assert.equal(DEFAULT_BRAND_NAME, 'ORVANTA')
  assert.equal(DEFAULT_BRAND_INITIAL, 'O')
  assert.equal(DEFAULT_SITE_ICON, '/orvanta.svg')
  assert.equal(resolveBrandSiteName('  Custom Store  '), 'Custom Store')
  assert.equal(resolveBrandSiteName('   '), DEFAULT_BRAND_NAME)
  assert.equal(resolveBrandSiteName(''), DEFAULT_BRAND_NAME)
  assert.equal(resolveBrandSiteName(null), DEFAULT_BRAND_NAME)
  assert.equal(resolveBrandSiteName(undefined), DEFAULT_BRAND_NAME)
  assert.equal(resolveBrandSiteName(123), DEFAULT_BRAND_NAME)
})
