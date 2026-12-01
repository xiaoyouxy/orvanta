import { afterEach, expect, it, vi } from 'vitest'
import { createApp, nextTick, type App } from 'vue'
import StaticIPImportWizard from './StaticIPImportWizard.vue'
import { adminAPI } from '@/api/admin'

vi.mock('vue-i18n', async () => {
  const { ref } = await import('vue')
  return { useI18n: () => ({ t: (key: string) => key, locale: ref('zh-CN') }) }
})
vi.mock('@/api/admin', () => ({
  adminAPI: {
    getStaticIPImportOffers: vi.fn(),
    importStaticIPOffers: vi.fn(),
    getPublicConfig: vi.fn(),
  },
}))
vi.mock('@/utils/format', () => ({ getLocalizedText: () => 'Category' }))
let app: App | undefined
let root: HTMLDivElement
afterEach(() => { app?.unmount(); root?.remove(); vi.clearAllMocks() })

it('binds the suggested SKU with site currency pricing and retries only failed items', async () => {
  const spec = { proxy_type: 'staticResidential', country_code: 'US', country_name: 'United States', city_code: 'LA', city_name: 'LA', duration_days: 30, mbps: 10 }
  const offer = { id: 'offer-1', name: 'Los Angeles', spec, quote: '3.85', quote_currency: 'USD', quote_basis: 'catalog', imported: false, existing: { product_id: 9, sku_id: 10, sku_code: 'US-LA-ISP-30D', price: '40.50' } }
  vi.mocked(adminAPI.getPublicConfig).mockResolvedValue({ data: { data: { currency: 'USD' } } } as never)
  vi.mocked(adminAPI.getStaticIPImportOffers).mockResolvedValue({ data: { data: [offer] } } as never)
  vi.mocked(adminAPI.importStaticIPOffers)
    .mockResolvedValueOnce({ data: { data: [{ offer_id: 'offer-1', status: 'failed', message: 'Try again' }] } } as never)
    .mockResolvedValueOnce({ data: { data: [{ offer_id: 'offer-1', status: 'bound', product_id: 9, sku_id: 10 }] } } as never)
  root = document.createElement('div')
  document.body.append(root)
  app = createApp(StaticIPImportWizard, { connectionId: 3, categories: [] })
  app.mount(root)
  await vi.waitFor(() => expect(root.textContent).toContain('Los Angeles'))
  expect(root.textContent).toContain('美国')
  expect(root.textContent).toContain('productMappings.staticImport.catalogQuote')
  expect(root.querySelector('#import-product-type')).not.toBeNull()
  root.querySelector<HTMLButtonElement>('#offer-offer-1')!.click()
  await nextTick()
  const click = async (suffix: string) => {
    const button = [...root.querySelectorAll('button')].find(node => node.textContent?.trim() === `productMappings.staticImport.${suffix}`)!
    expect(button).toBeDefined()
    expect(button.disabled).toBe(false)
    button.click()
    await nextTick()
  }
  await click('next')
  const price = root.querySelector<HTMLInputElement>('#price-offer-1')!
  expect(price.value).toBe('40.50')
  price.value = '0.001'
  price.dispatchEvent(new Event('input', { bubbles: true }))
  await nextTick()
  expect(root.querySelector('[aria-invalid="true"]')).not.toBeNull()
  price.value = '45.25'
  price.dispatchEvent(new Event('input', { bubbles: true }))
  await nextTick()
  await click('next')
  expect(root.textContent).toContain('USD 45.25')
  expect(root.textContent).not.toContain('CNY 45.25')
  await click('save')
  await vi.waitFor(() => expect(root.textContent).toContain('Try again'))
  expect(adminAPI.importStaticIPOffers).toHaveBeenCalledWith({ connection_id: 3, category_id: 0, publish: false, items: [{ offer_id: 'offer-1', price: '45.25', local_product_id: 9, local_sku_id: 10 }] })
  await click('save')
  await vi.waitFor(() => expect(root.textContent).toContain('productMappings.staticImport.done'))
  expect(adminAPI.importStaticIPOffers).toHaveBeenCalledTimes(2)
})

it('falls back to CNY when public site currency cannot be loaded', async () => {
  const spec = { proxy_type: 'staticResidential', country_code: 'US', country_name: 'United States', city_code: 'LA', city_name: 'LA', duration_days: 30, mbps: 10 }
  const offer = { id: 'offer-2', name: 'New York', spec, quote: '4.00', quote_currency: 'USD', quote_basis: 'package', imported: false, existing: { product_id: 9, sku_id: 11, sku_code: 'US-NY-ISP-30D', price: '30.00' } }
  vi.mocked(adminAPI.getPublicConfig).mockRejectedValue(new Error('network error'))
  vi.mocked(adminAPI.getStaticIPImportOffers).mockResolvedValue({ data: { data: [offer] } } as never)
  root = document.createElement('div')
  document.body.append(root)
  app = createApp(StaticIPImportWizard, { connectionId: 3, categories: [] })
  app.mount(root)
  await vi.waitFor(() => expect(root.textContent).toContain('New York'))
  root.querySelector<HTMLButtonElement>('#offer-offer-2')!.click()
  await nextTick()
  const click = async (suffix: string) => {
    const button = [...root.querySelectorAll('button')].find(node => node.textContent?.trim() === `productMappings.staticImport.${suffix}`)!
    button.click()
    await nextTick()
  }
  await click('next')
  await click('next')
  expect(root.textContent).toContain('CNY 30.00')
})
