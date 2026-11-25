import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const LOCALES = ['zh-CN', 'zh-TW', 'en-US'] as const
const testDir = dirname(fileURLToPath(import.meta.url))
const localesDir = resolve(testDir, '../src/i18n/locales')

function flattenLeaves(node: unknown, prefix = '', out: Map<string, string> = new Map()): Map<string, string> {
  if (typeof node === 'string') {
    out.set(prefix, node)
    return out
  }
  if (Array.isArray(node)) {
    node.forEach((item, index) => flattenLeaves(item, `${prefix}[${index}]`, out))
    return out
  }
  if (node && typeof node === 'object') {
    for (const [key, value] of Object.entries(node as Record<string, unknown>)) {
      flattenLeaves(value, prefix ? `${prefix}.${key}` : key, out)
    }
  }
  return out
}

function extractPlaceholders(value: string): string[] {
  const names = new Set<string>()
  const regex = /\{([^{}]+)\}/g
  let match: RegExpExecArray | null
  while ((match = regex.exec(value)) !== null) {
    const raw = match[1]
    if (!raw) continue
    const token = raw.trim()
    if (token.startsWith("'") && token.endsWith("'")) continue
    names.add(token)
  }
  return [...names].sort()
}

function validateUserLocaleBundles(bundles: Record<string, unknown>): string[] {
  const errors: string[] = []
  const flattened = new Map<string, Map<string, string>>()
  const unionKeys = new Set<string>()

  for (const locale of LOCALES) {
    const bundle = bundles[locale]
    if (!bundle || typeof bundle !== 'object') {
      errors.push(`frontend/user/src/i18n/locales/${locale}.json missing or invalid`)
      continue
    }
    const leaves = flattenLeaves(bundle)
    flattened.set(locale, leaves)
    for (const key of leaves.keys()) {
      unionKeys.add(key)
    }
  }

  for (const key of [...unionKeys].sort()) {
    let basePlaceholders: string[] | null = null
    for (const locale of LOCALES) {
      const leaves = flattened.get(locale)
      if (!leaves) continue
      if (!leaves.has(key)) {
        errors.push(`frontend/user/src/i18n/locales/${locale}.json missing key "${key}"; sync all three locale files`)
        continue
      }
      const val = leaves.get(key) ?? ''
      if (val.trim() === '') {
        errors.push(`frontend/user/src/i18n/locales/${locale}.json has empty value for "${key}"`)
        continue
      }
      const placeholders = extractPlaceholders(val)
      if (basePlaceholders === null) {
        basePlaceholders = placeholders
      } else if (JSON.stringify(basePlaceholders) !== JSON.stringify(placeholders)) {
        errors.push(
          `frontend/user/src/i18n/locales/${locale}.json placeholder mismatch for "${key}" (got [${placeholders.join(', ')}], want [${basePlaceholders.join(', ')}])`,
        )
      }
    }
  }

  return errors
}

test('user storefront i18n keeps all three locale files in sync', () => {
  const bundles: Record<string, unknown> = {}
  for (const locale of LOCALES) {
    const content = readFileSync(resolve(localesDir, `${locale}.json`), 'utf-8')
    bundles[locale] = JSON.parse(content)
  }
  const errors = validateUserLocaleBundles(bundles)
  assert.deepEqual(errors, [])
})

test('user storefront i18n guard catches missing key and placeholder drift', () => {
  const errors = validateUserLocaleBundles({
    'zh-CN': { staticIp: { renewTitle: '续费 {count} 台', extraKey: '缺失测试' } },
    'zh-TW': { staticIp: { renewTitle: '續費 {num} 台' } },
    'en-US': { staticIp: { renewTitle: 'Renew {count} instances', extraKey: '' } },
  })
  assert.ok(errors.some((e) => e.includes('zh-TW.json') && e.includes('staticIp.extraKey')))
  assert.ok(errors.some((e) => e.includes('en-US.json') && e.includes('empty value')))
  assert.ok(errors.some((e) => e.includes('zh-TW.json') && e.includes('placeholder mismatch')))
})
