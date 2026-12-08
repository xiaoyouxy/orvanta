import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createApp, defineComponent, h, nextTick, ref, type App } from 'vue'
import ProductEditModal from './ProductEditModal.vue'
import { adminAPI } from '@/api/admin'
import type { AdminCategory, AdminProduct } from '@/api/types'
import { notifyError } from '@/utils/notify'
import {
  createAdminCategoryChildCountMap,
  createAdminCategoryMap,
  validateAdminProductCategorySelection,
} from '@/utils/category'

const mockLocale = ref('zh-CN')

vi.mock('vue-i18n', async (importOriginal) => {
  const actual = await importOriginal<typeof import('vue-i18n')>()
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: Record<string, unknown>) =>
        params?.message ? `${key}: ${params.message}` : key,
      locale: mockLocale,
    }),
  }
})

vi.mock('@/api/admin', () => ({
  adminAPI: {
    getProduct: vi.fn(),
    getPaymentChannels: vi.fn(),
    createProduct: vi.fn(),
    updateProduct: vi.fn(),
  },
}))

vi.mock('@/utils/notify', () => ({
  notifyError: vi.fn(),
}))

vi.mock('@/components/admin/MediaPicker.vue', () => ({
  default: defineComponent({
    setup() {
      return () => h('div')
    },
  }),
}))

vi.mock('@/components/RichEditor.vue', () => ({
  default: defineComponent({
    setup() {
      return () => h('div')
    },
  }),
}))

vi.mock('@/components/ui/dialog', () => ({
  Dialog: defineComponent({
    props: ['open'],
    setup(props, { slots }) {
      return () => (props.open ? h('div', { 'data-testid': 'mock-dialog' }, slots.default?.()) : null)
    },
  }),
  DialogScrollContent: defineComponent({
    setup(_, { slots }) {
      return () => h('div', slots.default?.())
    },
  }),
  DialogHeader: defineComponent({
    setup(_, { slots }) {
      return () => h('div', slots.default?.())
    },
  }),
  DialogTitle: defineComponent({
    setup(_, { slots }) {
      return () => h('h2', slots.default?.())
    },
  }),
}))

vi.mock('@/components/ui/select', () => {
  const Select = defineComponent({
    props: ['modelValue'],
    emits: ['update:modelValue'],
    setup(props, { emit, slots }) {
      return () =>
        h('div', { 'data-mock-select': String(props.modelValue ?? '') }, [
          h('select', {
            value: String(props.modelValue ?? ''),
            onChange: (event: Event) => {
              emit('update:modelValue', (event.target as HTMLSelectElement).value)
            },
          }),
          slots.default?.(),
        ])
    },
  })
  const pass = defineComponent({
    setup(_, { slots }) {
      return () => h('div', slots.default?.())
    },
  })
  return { Select, SelectTrigger: pass, SelectValue: pass, SelectContent: pass, SelectItem: pass }
})

const categories: AdminCategory[] = [
  { id: 1, parent_id: 0, slug: 'root', name: { 'zh-CN': '一级分类' }, icon: '', sort_order: 1, is_active: true, created_at: '2026-01-01T00:00:00Z' },
  { id: 2, parent_id: 1, slug: 'child', name: { 'zh-CN': '二级分类' }, icon: '', sort_order: 1, is_active: true, created_at: '2026-01-01T00:00:00Z' },
  { id: 3, parent_id: 0, slug: 'leaf-root', name: { 'zh-CN': '末级一级分类' }, icon: '', sort_order: 2, is_active: true, created_at: '2026-01-01T00:00:00Z' },
]

let app: App | undefined
let root: HTMLDivElement

beforeEach(() => {
  vi.clearAllMocks()
  mockLocale.value = 'zh-CN'
  vi.mocked(adminAPI.getPaymentChannels).mockResolvedValue({ data: { data: [] } } as never)
})

afterEach(() => {
  app?.unmount()
  app = undefined
  root?.remove()
})

describe('validateAdminProductCategorySelection', () => {
  it('distinguishes missing/deleted categories from existing parent categories with children', () => {
    const map = createAdminCategoryMap(categories)
    const childCountMap = createAdminCategoryChildCountMap(categories)

    expect(validateAdminProductCategorySelection(null, map, childCountMap)).toBe('missing')
    expect(validateAdminProductCategorySelection(0, map, childCountMap)).toBe('missing')
    expect(validateAdminProductCategorySelection(999, map, childCountMap, 999)).toBe('missing')
    expect(validateAdminProductCategorySelection(1, map, childCountMap)).toBe('non_leaf')
    expect(validateAdminProductCategorySelection(1, map, childCountMap, 1)).toBe('ok')
    expect(validateAdminProductCategorySelection(2, map, childCountMap)).toBe('ok')
    expect(validateAdminProductCategorySelection(3, map, childCountMap)).toBe('ok')
  })
})

describe('ProductEditModal category validation errors', () => {
  const mountEditModal = async (product: Partial<AdminProduct>) => {
    vi.mocked(adminAPI.getProduct).mockResolvedValue({
      data: {
        data: {
          id: 10,
          slug: 'sample-product',
          title: { 'zh-CN': '示例商品', 'zh-TW': '', 'en-US': '' },
          description: { 'zh-CN': '', 'zh-TW': '', 'en-US': '' },
          content: { 'zh-CN': '', 'zh-TW': '', 'en-US': '' },
          price_amount: '10.00',
          cost_price_amount: '5.00',
          purchase_type: 'member',
          fulfillment_type: 'manual',
          stock_display_mode: 'exact',
          manual_stock_total: 10,
          skus: [],
          is_active: true,
          sort_order: 0,
          ...product,
        },
      },
    } as never)

    root = document.createElement('div')
    document.body.appendChild(root)
    const modelValue = ref(false)
    app = createApp(
      defineComponent({
        setup() {
          return () =>
            h(ProductEditModal, {
              modelValue: modelValue.value,
              productId: product.id ?? 10,
              categories,
              siteCurrency: 'CNY',
              supportedLocales: ['zh-CN', 'zh-TW', 'en-US'],
              'onUpdate:modelValue': (val: boolean) => {
                modelValue.value = val
              },
            })
        },
      }),
    )
    app.mount(root)
    modelValue.value = true
    await vi.waitFor(() => expect(adminAPI.getProduct).toHaveBeenCalled())
    await nextTick()
    await nextTick()
  }

  it('reports category-required error instead of non-leaf tip when editing a product with a deleted category', async () => {
    await mountEditModal({ id: 10, category_id: 999 })

    const form = root.querySelector('form') as HTMLFormElement | null
    expect(form).not.toBeNull()
    form!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await nextTick()

    expect(adminAPI.updateProduct).not.toHaveBeenCalled()
    expect(notifyError).toHaveBeenCalledWith('admin.products.errors.operationFailed: 请选择商品分类')
  })

  it('reports non-leaf tip when selecting an existing root category that has child categories', async () => {
    await mountEditModal({ id: 11, category_id: 2 })

    const categorySelect = root.querySelector('[data-mock-select="2"] select') as HTMLSelectElement | null
    expect(categorySelect).not.toBeNull()
    const opt = document.createElement('option')
    opt.value = '1'
    categorySelect!.appendChild(opt)
    categorySelect!.value = '1'
    categorySelect!.dispatchEvent(new Event('change', { bubbles: true }))
    await nextTick()

    const form = root.querySelector('form') as HTMLFormElement | null
    form!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }))
    await nextTick()

    expect(adminAPI.updateProduct).not.toHaveBeenCalled()
    expect(notifyError).toHaveBeenCalledWith(
      'admin.products.errors.operationFailed: 已有二级分类的一级分类不能直接挂商品，请选择末级分类',
    )
  })
})
