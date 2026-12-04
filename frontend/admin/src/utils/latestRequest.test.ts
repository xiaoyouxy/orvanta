import { describe, expect, it } from 'vitest'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative, resolve } from 'node:path'
import { createLatestRequestGuard, resolveClampedPage } from './latestRequest'

const SRC_ROOT = resolve(__dirname, '..')
const MANUAL_SEQ_DECL_REGEX = /\b(?:let|const|var)\s+[A-Za-z0-9_]+Seq\s*=\s*(?:0|ref\s*\(\s*0\s*\))/g

const LEGACY_MANUAL_SEQ_BASELINE: Record<string, number> = {
  'views/admin/ResellerProductSettings.vue': 1,
}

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

function checkManualSeqDeclarations(relPath: string, source: string, maxAllowed: number): string | null {
  const matches = source.match(MANUAL_SEQ_DECL_REGEX)
  const count = matches ? matches.length : 0
  if (count > maxAllowed) {
    return (
      `frontend/admin/src/${relPath} declares ${count} hand-rolled *Seq counter(s) (baseline: ${maxAllowed}); ` +
      'use createLatestRequestGuard() from @/utils/latestRequest instead of duplicating manual seq boilerplate'
    )
  }
  return null
}

describe('admin latestRequest guard and ratchet', () => {
  it('tracks latest request token and invalidates in-flight calls', () => {
    const guard = createLatestRequestGuard()
    const first = guard.next()
    expect(guard.isLatest(first)).toBe(true)

    const second = guard.next()
    expect(guard.isLatest(first)).toBe(false)
    expect(guard.isLatest(second)).toBe(true)

    guard.invalidate()
    expect(guard.isLatest(second)).toBe(false)
  })

  it('clamps out-of-range empty pages to total_page', () => {
    expect(resolveClampedPage(3, 0, 2)).toBe(2)
    expect(resolveClampedPage(2, 0, 1)).toBe(1)
    expect(resolveClampedPage(1, 0, 1)).toBeNull()
    expect(resolveClampedPage(2, 5, 2)).toBeNull()
    expect(resolveClampedPage(2, 0, 0)).toBeNull()
    expect(resolveClampedPage(2, 0, undefined)).toBeNull()
  })

  it('forbids introducing new hand-rolled *Seq counters in admin views', () => {
    const violations: string[] = []
    for (const file of walkSourceFiles(SRC_ROOT)) {
      const rel = relative(SRC_ROOT, file).replace(/\\/g, '/')
      const allowed = LEGACY_MANUAL_SEQ_BASELINE[rel] ?? 0
      const violation = checkManualSeqDeclarations(rel, readFileSync(file, 'utf-8'), allowed)
      if (violation) {
        violations.push(violation)
      }
    }
    expect(violations).toEqual([])
  })

  it('catches the 17edf93 hand-rolled referralsSeq boilerplate', () => {
    const historicalSnippet = `
let referralsSeq = 0
const fetchProfileReferrals = async (page = 1) => {
  const seq = ++referralsSeq
}
`
    const violation = checkManualSeqDeclarations('views/admin/AffiliateUsers.vue', historicalSnippet, 0)
    expect(violation).not.toBeNull()
    expect(violation).toContain('createLatestRequestGuard')
  })
})
