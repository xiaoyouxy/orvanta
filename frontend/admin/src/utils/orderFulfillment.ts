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

export const isManualStaticIPRenewalOrder = (order: AdminOrder | null | undefined): boolean => {
  if (!order || !Array.isArray(order.items) || order.items.length === 0) {
    return false
  }
  return order.items.some((item) => {
    const snapshot = item?.sku_snapshot
    if (!snapshot || typeof snapshot !== 'object') return false
    const sourceType = String(snapshot.source_type || '').trim().toLowerCase()
    const action = String(snapshot.action || '').trim().toLowerCase()
    return sourceType === 'manual' && action === 'renew'
  })
}

export interface ManualStaticIPPoolEligibility {
  eligible: boolean
  reason?: 'invalid_status' | 'manual_renewal' | 'procurement_fallback' | 'unsupported_items' | 'guest'
  requiredQty: number
}

export const evaluateOrderManualStaticIPPoolEligibility = (
  order: AdminOrder | null | undefined,
): ManualStaticIPPoolEligibility => {
  if (!order || order.fulfillment || !isFulfillableOrderStatus(order.status) || isParentWithChildren(order)) {
    return { eligible: false, reason: 'invalid_status', requiredQty: 0 }
  }
  if (isManualStaticIPRenewalOrder(order)) {
    return { eligible: false, reason: 'manual_renewal', requiredQty: 0 }
  }
  if (order.procurement?.can_manual_fulfill) {
    return { eligible: false, reason: 'procurement_fallback', requiredQty: 0 }
  }
  if (!Array.isArray(order.items) || order.items.length === 0) {
    return { eligible: false, reason: 'unsupported_items', requiredQty: 0 }
  }
  let requiredQty = 0
  for (const item of order.items) {
    const ft = String(item.fulfillment_type || '').trim().toLowerCase()
    if (ft && ft !== 'manual') {
      return { eligible: false, reason: 'unsupported_items', requiredQty: 0 }
    }
    const qty = Math.trunc(Number(item.quantity) || 0)
    if (qty > 0) {
      requiredQty += qty
    }
  }
  if (requiredQty <= 0) {
    return { eligible: false, reason: 'unsupported_items', requiredQty: 0 }
  }
  if (!order.user_id || Number(order.user_id) <= 0) {
    return { eligible: false, reason: 'guest', requiredQty }
  }
  return { eligible: true, requiredQty }
}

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
  if (isManualStaticIPRenewalOrder(order)) return false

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
