import { describe, expect, it } from 'vitest'
import type { AdminFulfillment, AdminOrder, AdminOrderItem, AdminOrderProcurementSummary } from '@/api/types'
import {
  getFailedProcurementSummary,
  hasPendingProcurementFallback,
  isOrderDirectlyFulfillable,
  procurementStatusLabel,
  resolveOrderListFulfillmentAction,
} from './orderFulfillment'

const makeItem = (fulfillmentType: string, id = 1): AdminOrderItem =>
  ({ id, fulfillment_type: fulfillmentType }) as unknown as AdminOrderItem

const makeFulfillment = (orderId = 1): AdminFulfillment =>
  ({ id: 100, order_id: orderId, type: 'manual', status: 'delivered', content: 'ok' }) as unknown as AdminFulfillment

const makeProcurement = (patch: Partial<AdminOrderProcurementSummary>): AdminOrderProcurementSummary => ({
  id: 50,
  status: 'rejected',
  can_manual_fulfill: true,
  ...patch,
})

const makeOrder = (patch: Partial<AdminOrder> = {}): AdminOrder =>
  ({
    id: 1,
    order_no: 'ORD-1',
    status: 'paid',
    ...patch,
  }) as unknown as AdminOrder

describe('isOrderDirectlyFulfillable', () => {
  it('allows standalone paid/fulfilling manual orders and orders with empty items', () => {
    expect(isOrderDirectlyFulfillable(makeOrder({ status: 'paid', items: [makeItem('manual')] }))).toBe(true)
    expect(isOrderDirectlyFulfillable(makeOrder({ status: 'fulfilling', items: [makeItem('manual')] }))).toBe(true)
    expect(isOrderDirectlyFulfillable(makeOrder({ status: 'paid', items: [] }))).toBe(true)
    expect(isOrderDirectlyFulfillable(makeOrder({ status: 'paid', items: undefined }))).toBe(true)
  })

  it('rejects null, parent containers with children, fulfilled orders, and non-fulfillable statuses', () => {
    expect(isOrderDirectlyFulfillable(null)).toBe(false)
    expect(isOrderDirectlyFulfillable(makeOrder({ status: 'pending_payment', items: [makeItem('manual')] }))).toBe(false)
    expect(isOrderDirectlyFulfillable(makeOrder({ status: 'completed', items: [makeItem('manual')] }))).toBe(false)
    expect(isOrderDirectlyFulfillable(makeOrder({ status: 'refunded', items: [makeItem('manual')] }))).toBe(false)
    expect(isOrderDirectlyFulfillable(makeOrder({ status: 'paid', fulfillment: makeFulfillment(), items: [makeItem('manual')] }))).toBe(false)
    expect(
      isOrderDirectlyFulfillable(
        makeOrder({
          status: 'paid',
          children: [makeOrder({ id: 2, parent_id: 1, items: [makeItem('manual')] })],
        }),
      ),
    ).toBe(false)
  })

  it('rejects auto fulfillment orders even when procurement fallback is present', () => {
    expect(
      isOrderDirectlyFulfillable(
        makeOrder({
          status: 'paid',
          items: [makeItem('auto')],
          procurement: makeProcurement({ can_manual_fulfill: true }),
        }),
      ),
    ).toBe(false)
    expect(
      isOrderDirectlyFulfillable(
        makeOrder({
          status: 'paid',
          items: [makeItem('manual', 1), makeItem('auto', 2)],
        }),
      ),
    ).toBe(false)
  })

  it('allows upstream orders only when procurement.can_manual_fulfill is true', () => {
    expect(
      isOrderDirectlyFulfillable(
        makeOrder({
          status: 'paid',
          items: [makeItem('upstream')],
          procurement: makeProcurement({ status: 'rejected', can_manual_fulfill: true }),
        }),
      ),
    ).toBe(true)
    expect(
      isOrderDirectlyFulfillable(
        makeOrder({
          status: 'fulfilling',
          items: [makeItem('upstream')],
          procurement: makeProcurement({ status: 'failed', can_manual_fulfill: true }),
        }),
      ),
    ).toBe(true)
    expect(
      isOrderDirectlyFulfillable(
        makeOrder({
          status: 'paid',
          items: [makeItem('upstream')],
          procurement: makeProcurement({ status: 'pending', can_manual_fulfill: false }),
        }),
      ),
    ).toBe(false)
    expect(
      isOrderDirectlyFulfillable(
        makeOrder({
          status: 'paid',
          items: [makeItem('upstream')],
        }),
      ),
    ).toBe(false)
  })

  it('rejects unrecognized item fulfillment types', () => {
    expect(isOrderDirectlyFulfillable(makeOrder({ status: 'paid', items: [makeItem('unknown')] }))).toBe(false)
  })
})

describe('resolveOrderListFulfillmentAction', () => {
  it('resolves direct procurement fallback for a parent with 1 rejected upstream child', () => {
    const child = makeOrder({
      id: 11,
      parent_id: 10,
      order_no: 'ORD-10-1',
      status: 'fulfilling',
      items: [makeItem('upstream')],
      procurement: makeProcurement({ id: 99, status: 'rejected', error_message: 'not sufficient funds', can_manual_fulfill: true }),
    })
    const parent = makeOrder({ id: 10, order_no: 'ORD-10', status: 'fulfilling', children: [child] })

    expect(resolveOrderListFulfillmentAction(parent)).toEqual({
      kind: 'direct',
      target: child,
      parentId: 10,
      isProcurementFallback: true,
    })
  })

  it('returns none for a parent with 1 upstream child whose procurement is pending or accepted', () => {
    for (const status of ['pending', 'accepted']) {
      const child = makeOrder({
        id: 11,
        parent_id: 10,
        status: 'paid',
        items: [makeItem('upstream')],
        procurement: makeProcurement({ status, can_manual_fulfill: false }),
      })
      const parent = makeOrder({ id: 10, status: 'paid', children: [child] })
      expect(resolveOrderListFulfillmentAction(parent)).toEqual({ kind: 'none' })
    }
  })

  it('resolves detail action with count when a parent has 2 fulfillable children', () => {
    const child1 = makeOrder({
      id: 11,
      parent_id: 10,
      status: 'paid',
      items: [makeItem('manual', 1)],
    })
    const child2 = makeOrder({
      id: 12,
      parent_id: 10,
      status: 'fulfilling',
      items: [makeItem('upstream', 2)],
      procurement: makeProcurement({ status: 'failed', can_manual_fulfill: true }),
    })
    const parent = makeOrder({ id: 10, status: 'fulfilling', children: [child1, child2] })

    expect(resolveOrderListFulfillmentAction(parent)).toEqual({
      kind: 'detail',
      target: parent,
      count: 2,
      isProcurementFallback: true,
    })
  })

  it('returns none when children are already fulfilled, refunded, or completed', () => {
    const parent = makeOrder({
      id: 10,
      status: 'completed',
      children: [
        makeOrder({
          id: 11,
          parent_id: 10,
          status: 'paid',
          items: [makeItem('upstream')],
          fulfillment: makeFulfillment(11),
          procurement: makeProcurement({ can_manual_fulfill: true }),
        }),
        makeOrder({
          id: 12,
          parent_id: 10,
          status: 'refunded',
          items: [makeItem('upstream')],
          procurement: makeProcurement({ can_manual_fulfill: true }),
        }),
        makeOrder({
          id: 13,
          parent_id: 10,
          status: 'completed',
          items: [makeItem('manual')],
        }),
      ],
    })

    expect(resolveOrderListFulfillmentAction(parent)).toEqual({ kind: 'none' })
  })

  it('resolves direct manual fulfillment for standalone and single-child manual orders', () => {
    const standalone = makeOrder({ id: 20, status: 'paid', items: [makeItem('manual')] })
    expect(resolveOrderListFulfillmentAction(standalone)).toEqual({
      kind: 'direct',
      target: standalone,
      isProcurementFallback: false,
    })

    const child = makeOrder({ id: 22, parent_id: 21, status: 'paid', items: [makeItem('manual')] })
    const parent = makeOrder({ id: 21, status: 'paid', children: [child] })
    expect(resolveOrderListFulfillmentAction(parent)).toEqual({
      kind: 'direct',
      target: child,
      parentId: 21,
      isProcurementFallback: false,
    })
  })

  it('returns none for auto fulfillment orders and null input', () => {
    const autoStandalone = makeOrder({ id: 30, status: 'paid', items: [makeItem('auto')] })
    expect(resolveOrderListFulfillmentAction(autoStandalone)).toEqual({ kind: 'none' })

    const autoChild = makeOrder({ id: 32, parent_id: 31, status: 'paid', items: [makeItem('auto')] })
    const autoParent = makeOrder({ id: 31, status: 'paid', children: [autoChild] })
    expect(resolveOrderListFulfillmentAction(autoParent)).toEqual({ kind: 'none' })

    expect(resolveOrderListFulfillmentAction(null)).toEqual({ kind: 'none' })
  })
})

describe('getFailedProcurementSummary & helpers', () => {
  it('returns procurement summary from standalone order or first matching child', () => {
    const summary = makeProcurement({ id: 77, status: 'rejected', error_message: 'not sufficient funds', can_manual_fulfill: true })
    const standalone = makeOrder({ id: 1, status: 'paid', procurement: summary })
    expect(getFailedProcurementSummary(standalone)).toEqual(summary)
    expect(hasPendingProcurementFallback(standalone)).toBe(true)

    const parent = makeOrder({
      id: 2,
      status: 'partially_delivered',
      children: [
        makeOrder({
          id: 3,
          parent_id: 2,
          status: 'delivered',
          fulfillment: makeFulfillment(3),
          procurement: makeProcurement({ id: 76, status: 'fulfilled', can_manual_fulfill: false }),
        }),
        makeOrder({
          id: 4,
          parent_id: 2,
          status: 'fulfilling',
          procurement: summary,
        }),
      ],
    })
    expect(getFailedProcurementSummary(parent)).toEqual(summary)
  })

  it('returns null when order is already fulfilled, not in paid/fulfilling, or cannot manual fulfill', () => {
    expect(getFailedProcurementSummary(null)).toBeNull()
    expect(
      getFailedProcurementSummary(
        makeOrder({
          status: 'paid',
          fulfillment: makeFulfillment(),
          procurement: makeProcurement({ can_manual_fulfill: true }),
        }),
      ),
    ).toBeNull()
    expect(
      getFailedProcurementSummary(
        makeOrder({
          status: 'refunded',
          procurement: makeProcurement({ can_manual_fulfill: true }),
        }),
      ),
    ).toBeNull()
    expect(
      getFailedProcurementSummary(
        makeOrder({
          status: 'paid',
          procurement: makeProcurement({ status: 'accepted', can_manual_fulfill: false }),
        }),
      ),
    ).toBeNull()
  })

  it('translates procurement status and falls back gracefully', () => {
    const t = (key: string) => (key === 'procurement.status.rejected' ? '已拒绝' : key)
    expect(procurementStatusLabel(t, 'rejected')).toBe('已拒绝')
    expect(procurementStatusLabel(t, 'custom_status')).toBe('custom_status')
    expect(procurementStatusLabel(t, undefined)).toBe('-')
  })
})
