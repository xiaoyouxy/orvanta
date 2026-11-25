import test from 'node:test'
import assert from 'node:assert/strict'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { dirname, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const testDir = dirname(fileURLToPath(import.meta.url))
const SRC_ROOT = resolve(testDir, '../src')
const EMPTY_CATCH_REGEX = /\bcatch\s*(?:\([^)]*\))?\s*\{\s*(?:(?:\/\/[^\n]*|\/\*[\s\S]*?\*\/)\s*)*\}/g

const LEGACY_EMPTY_CATCH_BASELINE: Record<string, number> = {
  'components/reseller-console/ResellerCopyButton.vue': 1,
  'components/security/TwoFactorSection.vue': 1,
  'composables/useAnnouncement.ts': 5,
  'composables/useGuestOrderDetail.ts': 1,
  'composables/useOrderDetail.ts': 1,
  'composables/useOrderDisplayHelpers.ts': 1,
  'composables/usePayment.ts': 1,
  'composables/useProductDetail.ts': 1,
  'templates/registry.ts': 3,
  'utils/affiliate.ts': 1,
  'utils/cartStock.ts': 1,
  'utils/content.ts': 1,
  'utils/guestOrderAuth.ts': 2,
  'views/personal/ResellerProductSettingsPanel.vue': 1,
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

function checkEmptyCatches(relPath: string, source: string, maxAllowed: number): string | null {
  const matches = source.match(EMPTY_CATCH_REGEX)
  const count = matches ? matches.length : 0
  if (count > maxAllowed) {
    return (
      `frontend/user/src/${relPath} has ${count} empty/comment-only catch block(s) (baseline: ${maxAllowed}); ` +
      'handle or surface the error explicitly (or branch on the expected error status) instead of swallowing all errors silently'
    )
  }
  return null
}

test('user storefront forbids introducing new empty or comment-only catch blocks', () => {
  const violations: string[] = []
  for (const file of walkSourceFiles(SRC_ROOT)) {
    const rel = relative(SRC_ROOT, file).replace(/\\/g, '/')
    const allowed = LEGACY_EMPTY_CATCH_BASELINE[rel] ?? 0
    const violation = checkEmptyCatches(rel, readFileSync(file, 'utf-8'), allowed)
    if (violation) {
      violations.push(violation)
    }
  }
  assert.deepEqual(violations, [])
})

test('user storefront empty catch guard catches newly added silent catch blocks', () => {
  const sample = `
async function loadPanel() {
  try {
    await staticIPAPI.list()
  } catch {
    // ignore load failure
  }
}
`
  const violation = checkEmptyCatches('components/StaticIPPanel.vue', sample, 0)
  assert.ok(violation !== null)
  assert.ok(violation.includes('empty/comment-only catch'))
})
