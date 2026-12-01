import type { AdminOrder, AdminOrderProcurementSummary } from '@/api/types'
import type { TranslateFn } from './status'

export type OrderListFulfillmentAction =
  | { kind: 'none' }
  | { kind: 'direct'; target: AdminOrder; parentId?: number; isProcurementFallback: boolean }
  | { kind: 'detail'; target: AdminOrder; count: number; isProcurementFallback: boolean }

const isParentWithChildren = (order: AdminOrder): boolean =>
  order.parent_id == null && Array.isArray(order.children) && order.children.length > 0

const isFulfillableOrderStatus = (status?: string): boolean =>
  status === 'paid' || status === 'fulfilling'

export const hasPendingProcurementFallback = (order: AdminOrder | null): boolean => {
  if (!order) return false
  if (order.fulfillment) return false
  if (!isFulfillableOrderStatus(order.status)) return false
  return Boolean(order.procurement?.can_manual_fulfill)
}

export const isOrderDirectlyFulfillable = (order: AdminOrder | null): boolean => {
  if (!order) return false
  if (order.fulfillment) return false
  if (!isFulfillableOrderStatus(order.status)) return false
  if (isParentWithChildren(order)) return false

  if (!Array.isArray(order.items) || order.items.length === 0) {
    return true
  }
  if (order.items.some((item) => item.fulfillment_type === 'auto')) {
    return false
  }
  if (order.items.every((item) => item.fulfillment_type === 'manual')) {
    return true
  }
  if (order.items.some((item) => item.fulfillment_type === 'upstream')) {
    return Boolean(order.procurement?.can_manual_fulfill)
  }
  return false
}

export const resolveOrderListFulfillmentAction = (order: AdminOrder | null): OrderListFulfillmentAction => {
  if (!order) return { kind: 'none' }

  if (isParentWithChildren(order)) {
    const fulfillableChildren = (order.children || []).filter(isOrderDirectlyFulfillable)
    if (fulfillableChildren.length === 1) {
      const target = fulfillableChildren[0]!
      return {
        kind: 'direct',
        target,
        parentId: order.id,
        isProcurementFallback: Boolean(target.procurement?.can_manual_fulfill),
      }
    }
    if (fulfillableChildren.length > 1) {
      return {
        kind: 'detail',
        target: order,
        count: fulfillableChildren.length,
        isProcurementFallback: fulfillableChildren.some((child) => Boolean(child.procurement?.can_manual_fulfill)),
      }
    }
    return { kind: 'none' }
  }

  if (isOrderDirectlyFulfillable(order)) {
    return {
      kind: 'direct',
      target: order,
      isProcurementFallback: Boolean(order.procurement?.can_manual_fulfill),
    }
  }

  return { kind: 'none' }
}

export const getFailedProcurementSummary = (order: AdminOrder | null): AdminOrderProcurementSummary | null => {
  if (!order) return null
  if (hasPendingProcurementFallback(order) && order.procurement) {
    return order.procurement
  }
  if (Array.isArray(order.children)) {
    for (const child of order.children) {
      if (hasPendingProcurementFallback(child) && child.procurement) {
        return child.procurement
      }
    }
  }
  return null
}

export const procurementStatusLabel = (t: TranslateFn, status?: string): string => {
  if (!status) return '-'
  const key = `procurement.status.${status}`
  const translated = t(key)
  return translated === key ? status : translated
}
