import { describe, expect, it } from 'vitest'
import i18n from './index'

const LOCALES = ['zh-CN', 'zh-TW', 'en-US'] as const

function flattenLeaves(node: unknown, prefix = '', out: Map<string, string> = new Map()): Map<string, string> {
  if (typeof node === 'string') {
    out.set(prefix, node)
    return out
  }
  if (Array.isArray(node)) {
    node.forEach((item, index) => {
      flattenLeaves(item, `${prefix}[${index}]`, out)
    })
    return out
  }
  if (node && typeof node === 'object') {
    for (const [key, value] of Object.entries(node as Record<string, unknown>)) {
      const next = prefix ? `${prefix}.${key}` : key
      flattenLeaves(value, next, out)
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
    if (token.startsWith("'") && token.endsWith("'")) {
      continue
    }
    names.add(token)
  }
  return [...names].sort()
}

export function validateAdminI18nBundles(bundles: Record<string, unknown>): string[] {
  const errors: string[] = []
  const flattened = new Map<string, Map<string, string>>()
  const unionKeys = new Set<string>()

  for (const locale of LOCALES) {
    const bundle = bundles[locale]
    if (!bundle || typeof bundle !== 'object') {
      errors.push(`frontend/admin/src/i18n/index.ts missing locale bundle ${locale}`)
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
        errors.push(`frontend/admin/src/i18n/index.ts: key "${key}" missing in "${locale}"; sync zh-CN, zh-TW, and en-US together`)
        continue
      }
      const val = leaves.get(key) ?? ''
      if (val.trim() === '') {
        errors.push(`frontend/admin/src/i18n/index.ts: key "${key}" is empty in "${locale}"`)
        continue
      }
      const placeholders = extractPlaceholders(val)
      if (basePlaceholders === null) {
        basePlaceholders = placeholders
      } else if (JSON.stringify(basePlaceholders) !== JSON.stringify(placeholders)) {
        errors.push(
          `frontend/admin/src/i18n/index.ts: key "${key}" placeholder mismatch in "${locale}" (got [${placeholders.join(', ')}], want [${basePlaceholders.join(', ')}])`,
        )
      }
    }
  }

  return errors
}

describe('admin i18n three-locale parity', () => {
  it('keeps zh-CN, zh-TW, and en-US keys, non-empty values, and placeholders in sync', () => {
    const bundles: Record<string, unknown> = {}
    for (const locale of LOCALES) {
      bundles[locale] = i18n.global.getLocaleMessage(locale)
    }
    const errors = validateAdminI18nBundles(bundles)
    expect(errors).toEqual([])
  })

  it('catches missing locale keys and placeholder drift', () => {
    const errors = validateAdminI18nBundles({
      'zh-CN': { staticIps: { count: '共 {count} 条', onlyZh: '仅中文' } },
      'zh-TW': { staticIps: { count: '共 {total} 條' } },
      'en-US': { staticIps: { count: '{count} items', onlyZh: '   ' } },
    })
    expect(errors.some((e) => e.includes('staticIps.onlyZh') && e.includes('zh-TW'))).toBe(true)
    expect(errors.some((e) => e.includes('staticIps.onlyZh') && e.includes('empty'))).toBe(true)
    expect(errors.some((e) => e.includes('staticIps.count') && e.includes('placeholder mismatch'))).toBe(true)
  })
})
