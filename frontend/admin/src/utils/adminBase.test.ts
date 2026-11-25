import { describe, expect, it } from 'vitest'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative, resolve } from 'node:path'

const SRC_ROOT = resolve(__dirname, '..')

const FORBIDDEN_PATTERNS: Array<{ pattern: RegExp; message: string }> = [
  {
    pattern: /\brouter\.(?:push|replace)\(\s*(?:['"`]\/admin(?:\/|['"`])|\{\s*path\s*:\s*['"`]\/admin(?:\/|['"`]))/g,
    message: 'do not prefix vue-router paths with "/admin"; vue-router history already includes the admin base path',
  },
  {
    pattern: /<router-link\b[^>]*\b:?to\s*=\s*["']\s*'?\/admin(?:\/|["'])/gi,
    message: 'do not prefix <router-link :to> with "/admin"; vue-router history already includes the admin base path',
  },
  {
    pattern: /\bwindow\.location(?:\.href)?\s*=\s*['"`]\/admin(?:\/|['"`])/g,
    message: 'use adminUrl(...) from "@/utils/adminBase" instead of hardcoding "/admin/..." on window.location',
  },
  {
    pattern: /\bwindow\.location\.(?:assign|replace)\(\s*['"`]\/admin(?:\/|['"`])/g,
    message: 'use adminUrl(...) from "@/utils/adminBase" instead of hardcoding "/admin/..." on window.location',
  },
  {
    pattern: /<a\b[^>]*\bhref\s*=\s*["']\/admin(?:\/|["'])/gi,
    message: 'use :href="adminUrl(...)" from "@/utils/adminBase" instead of hardcoding href="/admin/..."',
  },
]

function walkSourceFiles(dir: string, out: string[] = []): string[] {
  for (const entry of readdirSync(dir)) {
    const fullPath = join(dir, entry)
    const stat = statSync(fullPath)
    if (stat.isDirectory()) {
      walkSourceFiles(fullPath, out)
    } else if ((entry.endsWith('.vue') || entry.endsWith('.ts')) && !entry.endsWith('.test.ts')) {
      out.push(fullPath)
    }
  }
  return out
}

function inspectAdminPathSource(relPath: string, source: string): string[] {
  const violations: string[] = []
  const lines = source.split('\n')
  lines.forEach((line, index) => {
    const trimmed = line.trim()
    if (trimmed.startsWith('//') || trimmed.startsWith('*') || trimmed.startsWith('/*')) {
      return
    }
    for (const rule of FORBIDDEN_PATTERNS) {
      rule.pattern.lastIndex = 0
      if (rule.pattern.test(line)) {
        violations.push(`${relPath}:${index + 1}: ${rule.message}`)
      }
    }
  })
  return violations
}

describe('admin runtime base path guard', () => {
  it('contains no hardcoded /admin prefixes in vue-router calls or native links', () => {
    const files = walkSourceFiles(SRC_ROOT)
    const violations: string[] = []
    for (const file of files) {
      const rel = relative(SRC_ROOT, file).replace(/\\/g, '/')
      if (rel === 'utils/adminBase.ts') continue
      violations.push(...inspectAdminPathSource(`frontend/admin/src/${rel}`, readFileSync(file, 'utf-8')))
    }
    expect(violations).toEqual([])
  })

  it('catches duplicate /admin router prefixes and raw window.location assignments', () => {
    const sample = [
      `router.push('/admin/static-ips')`,
      `<router-link to="/admin/orders">Orders</router-link>`,
      `window.location.href = '/admin/login'`,
      `<a href="/admin/users/1">User</a>`,
    ].join('\n')
    const violations = inspectAdminPathSource('frontend/admin/src/views/admin/Demo.vue', sample)
    expect(violations).toHaveLength(4)
    expect(violations[0]).toContain('vue-router')
    expect(violations[2]).toContain('adminUrl')
    expect(violations[3]).toContain('adminUrl')
  })
})
