import test from 'node:test'
import assert from 'node:assert/strict'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { dirname, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { createLatestRequestGuard, resolveClampedPage } from '../src/utils/latestRequest.ts'

const testDir = dirname(fileURLToPath(import.meta.url))
const SRC_ROOT = resolve(testDir, '../src')
const MANUAL_SEQ_DECL_REGEX = /\b(?:let|const|var)\s+[A-Za-z0-9_]+Seq\s*=\s*(?:0|ref\s*\(\s*0\s*\))/g

const LEGACY_MANUAL_SEQ_BASELINE: Record<string, number> = {
  'components/StaticIPPanel.vue': 1,
  'views/personal/ResellerProductSettingsPanel.vue': 1,
  'views/personal/WalletPanel.vue': 1,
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
      `frontend/user/src/${relPath} declares ${count} hand-rolled *Seq counter(s) (baseline: ${maxAllowed}); ` +
      'use createLatestRequestGuard() from utils/latestRequest instead of duplicating manual seq boilerplate'
    )
  }
  return null
}

test('latestRequest guard tracks latest token and invalidates stale responses', () => {
  const guard = createLatestRequestGuard()
  const first = guard.next()
  assert.equal(guard.isLatest(first), true)

  const second = guard.next()
  assert.equal(guard.isLatest(first), false)
  assert.equal(guard.isLatest(second), true)

  guard.invalidate()
  assert.equal(guard.isLatest(second), false)
})

test('resolveClampedPage clamps out-of-range empty pages to total_page', () => {
  assert.equal(resolveClampedPage(3, 0, 2), 2)
  assert.equal(resolveClampedPage(2, 0, 1), 1)
  assert.equal(resolveClampedPage(1, 0, 1), null)
  assert.equal(resolveClampedPage(2, 4, 2), null)
  assert.equal(resolveClampedPage(2, 0, 0), null)
  assert.equal(resolveClampedPage(2, 0, undefined), null)
})

test('user storefront forbids introducing new hand-rolled *Seq counters', () => {
  const violations: string[] = []
  for (const file of walkSourceFiles(SRC_ROOT)) {
    const rel = relative(SRC_ROOT, file).replace(/\\/g, '/')
    const allowed = LEGACY_MANUAL_SEQ_BASELINE[rel] ?? 0
    const violation = checkManualSeqDeclarations(rel, readFileSync(file, 'utf-8'), allowed)
    if (violation) {
      violations.push(violation)
    }
  }
  assert.deepEqual(violations, [])
})

test('user manual seq guard catches the 17edf93 AffiliatePanel hand-rolled boilerplate', () => {
  const historicalSnippet = `
let commissionsSeq = 0
let withdrawsSeq = 0
`
  const violation = checkManualSeqDeclarations('views/personal/AffiliatePanel.vue', historicalSnippet, 0)
  assert.ok(violation)
  assert.match(violation, /createLatestRequestGuard/)
})
