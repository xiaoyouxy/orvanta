export const DEFAULT_BRAND_NAME = 'ORVANTA'
export const DEFAULT_BRAND_INITIAL = 'O'
export const DEFAULT_SITE_ICON = '/orvanta.svg'

export function resolveBrandSiteName(siteName: unknown): string {
  if (typeof siteName === 'string') {
    const trimmed = siteName.trim()
    if (trimmed !== '') return trimmed
  }
  return DEFAULT_BRAND_NAME
}
