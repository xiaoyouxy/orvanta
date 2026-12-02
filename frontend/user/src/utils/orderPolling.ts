export const DEFAULT_ORDER_POLL_INTERVAL_MS = 2500
export const DEFAULT_ORDER_POLL_MAX_ATTEMPTS = 48

const FULFILLMENT_POLLING_STATUSES = new Set(['paid', 'fulfilling'])
const TERMINAL_ORDER_STATUSES = new Set([
  'delivered',
  'completed',
  'canceled',
  'refunded',
  'partially_refunded',
])

export function shouldPollOrderFulfillment(order: any): boolean {
  if (!order || typeof order !== 'object') return false
  const status = String(order.status || '').trim()
  if (TERMINAL_ORDER_STATUSES.has(status)) return false
  if (FULFILLMENT_POLLING_STATUSES.has(status)) return true
  if (Array.isArray(order.children)) {
    return order.children.some((child: any) =>
      FULFILLMENT_POLLING_STATUSES.has(String(child?.status || '').trim()),
    )
  }
  return false
}

export interface OrderFulfillmentPollerOptions {
  intervalMs?: number
  maxAttempts?: number
  fetchOrder: () => Promise<any>
  onOrder?: (order: any) => void
  onPollingChange?: (polling: boolean) => void
  onRefreshingChange?: (refreshing: boolean) => void
  onError?: (error: unknown, isManual: boolean) => void
  isDocumentHidden?: () => boolean
  subscribeVisibility?: (handler: () => void) => () => void
  scheduleTimer?: (fn: () => void, ms: number) => ReturnType<typeof setTimeout>
  clearTimer?: (id: ReturnType<typeof setTimeout>) => void
}

export interface OrderFulfillmentPoller {
  sync: (order: any) => void
  refreshNow: () => Promise<void>
  stop: () => void
  dispose: () => void
  isPolling: () => boolean
  getAttempts: () => number
}

const defaultIsDocumentHidden = (): boolean => {
  return typeof document !== 'undefined' && Boolean(document.hidden)
}

const defaultSubscribeVisibility = (handler: () => void): (() => void) => {
  if (typeof document === 'undefined' || typeof document.addEventListener !== 'function') {
    return () => {}
  }
  document.addEventListener('visibilitychange', handler)
  return () => {
    document.removeEventListener('visibilitychange', handler)
  }
}

export function createOrderFulfillmentPoller(options: OrderFulfillmentPollerOptions): OrderFulfillmentPoller {
  const intervalMs = options.intervalMs ?? DEFAULT_ORDER_POLL_INTERVAL_MS
  const maxAttempts = options.maxAttempts ?? DEFAULT_ORDER_POLL_MAX_ATTEMPTS
  const isDocumentHidden = options.isDocumentHidden ?? defaultIsDocumentHidden
  const subscribeVisibility = options.subscribeVisibility ?? defaultSubscribeVisibility
  const scheduleTimer = options.scheduleTimer ?? ((fn, ms) => setTimeout(fn, ms))
  const clearTimer = options.clearTimer ?? ((id) => clearTimeout(id))

  let disposed = false
  let active = false
  let polling = false
  let pausedForHidden = false
  let attempts = 0
  let timer: ReturnType<typeof setTimeout> | null = null
  let inFlightPromise: Promise<void> | null = null
  let manualRefreshing = false

  const setPolling = (next: boolean) => {
    if (polling === next) return
    polling = next
    options.onPollingChange?.(next)
  }

  const clearPendingTimer = () => {
    if (timer !== null) {
      clearTimer(timer)
      timer = null
    }
  }

  const stop = () => {
    active = false
    pausedForHidden = false
    attempts = 0
    clearPendingTimer()
    setPolling(false)
  }

  const scheduleNext = () => {
    if (disposed || !active || inFlightPromise !== null) return
    if (attempts >= maxAttempts) {
      active = false
      pausedForHidden = false
      clearPendingTimer()
      setPolling(false)
      return
    }
    clearPendingTimer()
    if (isDocumentHidden()) {
      pausedForHidden = true
      setPolling(true)
      return
    }
    pausedForHidden = false
    setPolling(true)
    timer = scheduleTimer(() => {
      timer = null
      void runTick()
    }, intervalMs)
  }

  const runTick = async () => {
    if (disposed || !active || inFlightPromise !== null) return
    if (isDocumentHidden()) {
      pausedForHidden = true
      return
    }
    if (attempts >= maxAttempts) {
      active = false
      pausedForHidden = false
      setPolling(false)
      return
    }

    attempts += 1
    const task = (async () => {
      try {
        const nextOrder = await options.fetchOrder()
        if (disposed) return
        options.onOrder?.(nextOrder)
        if (!shouldPollOrderFulfillment(nextOrder)) {
          stop()
        }
      } catch (err) {
        if (!disposed) {
          options.onError?.(err, false)
        }
      }
    })()

    inFlightPromise = task
    try {
      await task
    } finally {
      if (inFlightPromise === task) {
        inFlightPromise = null
      }
      if (!disposed && active) {
        if (attempts >= maxAttempts) {
          active = false
          pausedForHidden = false
          setPolling(false)
        } else {
          scheduleNext()
        }
      }
    }
  }

  const sync = (order: any) => {
    if (disposed) return
    if (!shouldPollOrderFulfillment(order)) {
      stop()
      return
    }
    active = true
    if (inFlightPromise === null && timer === null && !pausedForHidden) {
      scheduleNext()
    }
  }

  const refreshNow = async () => {
    if (disposed || manualRefreshing) return
    manualRefreshing = true
    options.onRefreshingChange?.(true)
    clearPendingTimer()
    pausedForHidden = false
    attempts = 0

    try {
      if (inFlightPromise !== null) {
        await inFlightPromise
      }
      if (disposed) return

      let fetchedOrder: any
      let succeeded = false
      const task = (async () => {
        try {
          fetchedOrder = await options.fetchOrder()
          succeeded = true
        } catch (err) {
          if (!disposed) {
            options.onError?.(err, true)
          }
        }
      })()

      inFlightPromise = task
      try {
        await task
      } finally {
        if (inFlightPromise === task) {
          inFlightPromise = null
        }
      }

      if (disposed) return
      if (succeeded) {
        options.onOrder?.(fetchedOrder)
        if (shouldPollOrderFulfillment(fetchedOrder)) {
          active = true
          scheduleNext()
        } else {
          stop()
        }
      } else if (active) {
        scheduleNext()
      }
    } finally {
      manualRefreshing = false
      options.onRefreshingChange?.(false)
    }
  }

  const unsubscribeVisibility = subscribeVisibility(() => {
    if (disposed || !active) return
    if (!isDocumentHidden() && pausedForHidden && inFlightPromise === null && timer === null) {
      pausedForHidden = false
      void runTick()
    }
  })

  const dispose = () => {
    disposed = true
    stop()
    unsubscribeVisibility()
  }

  return {
    sync,
    refreshNow,
    stop,
    dispose,
    isPolling: () => polling,
    getAttempts: () => attempts,
  }
}
