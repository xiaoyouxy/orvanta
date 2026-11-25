import { describe, expect, it } from 'vitest'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative, resolve } from 'node:path'

const SRC_ROOT = resolve(__dirname, '..')
const EMPTY_CATCH_REGEX = /\bcatch\s*(?:\([^)]*\))?\s*\{\s*(?:(?:\/\/[^\n]*|\/\*[\s\S]*?\*\/)\s*)*\}/g

const LEGACY_EMPTY_CATCH_BASELINE: Record<string, number> = {
  'components/ComplianceGuardWrapper.vue': 1,
  'components/SystemUpdateDialog.vue': 2,
  'components/admin/DashboardAd.vue': 2,
  'components/admin/MediaPicker.vue': 1,
  'router/index.ts': 1,
  'utils/content.ts': 1,
  'utils/notify.ts': 1,
  'views/admin/CallbackRoutes.vue': 1,
  'views/admin/Coupons.vue': 1,
  'views/admin/InviteCodes.vue': 2,
  'views/admin/Media.vue': 1,
  'views/admin/Orders.vue': 1,
  'views/admin/Payments.vue': 1,
  'views/admin/ProcurementOrders.vue': 4,
  'views/admin/ProductMappings.vue': 1,
  'views/admin/Reconciliation.vue': 1,
  'views/admin/ResellerProductSettings.vue': 1,
  'views/admin/SiteConnections.vue': 1,
  'views/admin/TelegramBotChannelClients.vue': 1,
  'views/admin/UserDetail.vue': 3,
  'views/admin/Users.vue': 1,
  'views/admin/components/OrderDetailDialog.vue': 2,
  'views/admin/components/OrderRefundsDialog.vue': 1,
  'views/admin/components/ProductEditModal.vue': 1,
  'views/admin/components/SettingsHomeAnnouncementTab.vue': 1,
  'views/admin/components/SettingsNavigationTab.vue': 1,
  'views/admin/components/SettingsOrderRiskControlTab.vue': 1,
  'views/admin/components/SettingsUpstreamSyncTab.vue': 1,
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
      `frontend/admin/src/${relPath} has ${count} empty/comment-only catch block(s) (baseline: ${maxAllowed}); ` +
      'for expected HTTP statuses (such as 404 unbound SKU), pass silentStatuses in src/api/client.ts and branch on err.statusCode instead of swallowing all errors'
    )
  }
  return null
}

describe('admin empty catch ratchet guard', () => {
  it('forbids introducing new empty or comment-only catch blocks', () => {
    const violations: string[] = []
    for (const file of walkSourceFiles(SRC_ROOT)) {
      const rel = relative(SRC_ROOT, file).replace(/\\/g, '/')
      const allowed = LEGACY_EMPTY_CATCH_BASELINE[rel] ?? 0
      const violation = checkEmptyCatches(rel, readFileSync(file, 'utf-8'), allowed)
      if (violation) {
        violations.push(violation)
      }
    }
    expect(violations).toEqual([])
  })

  it('catches the P5 handleSelectSku bare catch anti-pattern', () => {
    const historicalSnippet = `
async function handleSelectSku(skuId: number) {
  try {
    await adminAPI.getStaticIPBinding(skuId)
  } catch {
    // 未绑定时后端返回 404，忽略错误
  }
}
`
    const violation = checkEmptyCatches('views/admin/StaticIPs.vue', historicalSnippet, 0)
    expect(violation).not.toBeNull()
    expect(violation).toContain('silentStatuses')
    expect(violation).toContain('err.statusCode')
  })
})
