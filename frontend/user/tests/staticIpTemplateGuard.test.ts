import test from 'node:test'
import assert from 'node:assert/strict'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { dirname, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

const testDir = dirname(fileURLToPath(import.meta.url))
const SRC_ROOT = resolve(testDir, '../src')
const GUARDED_DIRS = ['views', 'templates'] as const

const DUPLICATE_HELPER_DECL = /\b(?:const|let|var|function)\s+(?:isStaticIPOrderItem|isStaticIPOrderRecord|isStaticIPFulfillment|isStaticIPFulfillmentContext)\b/
const INLINE_SNAPSHOT_SNIFF = /\bsku_snapshot\b[\s\S]{0,400}\b(?:renew_plan_id|renew_spec_key|target_instance_ids|next_spec_key)\b/

function walkFiles(dir: string, out: string[] = []): string[] {
  for (const entry of readdirSync(dir)) {
    const fullPath = join(dir, entry)
    const stat = statSync(fullPath)
    if (stat.isDirectory()) {
      walkFiles(fullPath, out)
    } else if ((entry.endsWith('.vue') || entry.endsWith('.ts')) && !entry.endsWith('.test.ts')) {
      out.push(fullPath)
    }
  }
  return out
}

function checkTemplateStaticIPSource(relPath: string, source: string): string[] {
  const issues: string[] = []
  if (DUPLICATE_HELPER_DECL.test(source)) {
    issues.push(
      `frontend/user/src/${relPath} declares a local static IP order/fulfillment helper; import from utils/staticIp instead`,
    )
  }
  if (INLINE_SNAPSHOT_SNIFF.test(source)) {
    issues.push(
      `frontend/user/src/${relPath} inspects static IP sku_snapshot fields inline; use isStaticIPOrderItem or isStaticIPOrderRecord from utils/staticIp`,
    )
  }
  return issues
}

test('storefront views and templates share static IP order detection through utils/staticIp', () => {
  const violations: string[] = []
  for (const dir of GUARDED_DIRS) {
    for (const file of walkFiles(join(SRC_ROOT, dir))) {
      const rel = relative(SRC_ROOT, file).replace(/\\/g, '/')
      violations.push(...checkTemplateStaticIPSource(rel, readFileSync(file, 'utf-8')))
    }
  }
  assert.deepEqual(violations, [])
})

test('static IP template guard catches duplicated order item helpers and inline snapshot sniffing', () => {
  const duplicateSample = `
const isStaticIPOrderItem = (item: any) => Boolean(item?.sku_snapshot?.renew_plan_id)
`
  const inlineSample = `
const isStatic = Boolean(orderItem.sku_snapshot?.spec_values?.renew_spec_key)
`
  const cleanSample = `
import { isStaticIPOrderRecord } from '../../../utils/staticIp'
const isStaticIPOrder = computed(() => isStaticIPOrderRecord(order.value))
`
  assert.equal(checkTemplateStaticIPSource('templates/vault/Payment.vue', duplicateSample).length, 2)
  assert.equal(checkTemplateStaticIPSource('templates/atelier/OrderDetail.vue', inlineSample).length, 1)
  assert.deepEqual(checkTemplateStaticIPSource('templates/vault/Payment.vue', cleanSample), [])
})
