import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import {
  DEFAULT_ORDER_POLL_INTERVAL_MS,
  DEFAULT_ORDER_POLL_MAX_ATTEMPTS,
  createOrderFulfillmentPoller,
  shouldPollOrderFulfillment,
} from '../src/utils/orderPolling.ts'

const __dirname = dirname(fileURLToPath(import.meta.url))

interface ScheduledTimer {
  id: number
  ms: number
  fn: () => void
  cleared: boolean
}

function createManualTimerHarness() {
  let nextId = 1
  const timers: ScheduledTimer[] = []

  const scheduleTimer = (fn: () => void, ms: number) => {
    const entry: ScheduledTimer = { id: nextId++, ms, fn, cleared: false }
    timers.push(entry)
    return entry.id as unknown as ReturnType<typeof setTimeout>
  }

  const clearTimer = (id: ReturnType<typeof setTimeout>) => {
    const numericId = id as unknown as number
    const found = timers.find((t) => t.id === numericId)
    if (found) found.cleared = true
  }

  const pendingTimers = () => timers.filter((t) => !t.cleared)

  const fireNext = async () => {
    const next = timers.find((t) => !t.cleared)
    assert.ok(next, 'Expected a pending timer to fire')
    next.cleared = true
    next.fn()
    await Promise.resolve()
    await Promise.resolve()
  }

  return { scheduleTimer, clearTimer, pendingTimers, fireNext, timers }
}

test('shouldPollOrderFulfillment detects paid/fulfilling parent or child orders and excludes terminal states', () => {
  assert.equal(shouldPollOrderFulfillment({ status: 'paid' }), true)
  assert.equal(shouldPollOrderFulfillment({ status: 'fulfilling' }), true)
  assert.equal(
    shouldPollOrderFulfillment({
      status: 'partially_delivered',
      children: [{ status: 'delivered' }, { status: 'fulfilling' }],
    }),
    true,
  )
  assert.equal(shouldPollOrderFulfillment({ status: 'pending_payment' }), false)
  assert.equal(shouldPollOrderFulfillment({ status: 'delivered' }), false)
  assert.equal(shouldPollOrderFulfillment({ status: 'completed' }), false)
  assert.equal(shouldPollOrderFulfillment({ status: 'canceled' }), false)
  assert.equal(shouldPollOrderFulfillment({ status: 'refunded' }), false)
  assert.equal(shouldPollOrderFulfillment({ status: 'partially_refunded' }), false)
  assert.equal(shouldPollOrderFulfillment(null), false)
})

test('order fulfillment poller polls while paid/fulfilling and stops once delivered', async () => {
  const timers = createManualTimerHarness()
  const responses = [
    { order_no: 'DJ-1', status: 'fulfilling' },
    { order_no: 'DJ-1', status: 'delivered' },
  ]
  let fetchCount = 0
  const observedStatuses: string[] = []
  const pollingStates: boolean[] = []

  const poller = createOrderFulfillmentPoller({
    fetchOrder: async () => {
      fetchCount += 1
      return responses.shift()
    },
    onOrder: (order) => observedStatuses.push(order.status),
    onPollingChange: (polling) => pollingStates.push(polling),
    isDocumentHidden: () => false,
    subscribeVisibility: () => () => {},
    scheduleTimer: timers.scheduleTimer,
    clearTimer: timers.clearTimer,
  })

  poller.sync({ order_no: 'DJ-1', status: 'paid' })
  assert.equal(poller.isPolling(), true)
  assert.equal(timers.pendingTimers().length, 1)
  assert.equal(timers.pendingTimers()[0]?.ms, DEFAULT_ORDER_POLL_INTERVAL_MS)

  await timers.fireNext()
  assert.equal(fetchCount, 1)
  assert.deepEqual(observedStatuses, ['fulfilling'])
  assert.equal(poller.isPolling(), true)
  assert.equal(timers.pendingTimers().length, 1)

  await timers.fireNext()
  assert.equal(fetchCount, 2)
  assert.deepEqual(observedStatuses, ['fulfilling', 'delivered'])
  assert.equal(poller.isPolling(), false)
  assert.equal(timers.pendingTimers().length, 0)
  assert.deepEqual(pollingStates, [true, false])
})

test('order fulfillment poller pauses while document is hidden and resumes on visibilitychange', async () => {
  const timers = createManualTimerHarness()
  let hidden = false
  let visibilityHandler: (() => void) | null = null
  let fetchCount = 0

  const poller = createOrderFulfillmentPoller({
    fetchOrder: async () => {
      fetchCount += 1
      return { order_no: 'DJ-2', status: fetchCount >= 1 ? 'delivered' : 'fulfilling' }
    },
    isDocumentHidden: () => hidden,
    subscribeVisibility: (handler) => {
      visibilityHandler = handler
      return () => {
        visibilityHandler = null
      }
    },
    scheduleTimer: timers.scheduleTimer,
    clearTimer: timers.clearTimer,
  })

  poller.sync({ order_no: 'DJ-2', status: 'paid' })
  assert.equal(timers.pendingTimers().length, 1)

  hidden = true
  await timers.fireNext()
  assert.equal(fetchCount, 0)
  assert.equal(poller.getAttempts(), 0)
  assert.equal(timers.pendingTimers().length, 0)
  assert.equal(poller.isPolling(), true)

  hidden = false
  assert.ok(visibilityHandler)
  visibilityHandler()
  await Promise.resolve()
  await Promise.resolve()

  assert.equal(fetchCount, 1)
  assert.equal(poller.isPolling(), false)
  poller.dispose()
  assert.equal(visibilityHandler, null)
})

test('order fulfillment poller respects maxAttempts, supports refreshNow reset, and cleans up on dispose', async () => {
  const timers = createManualTimerHarness()
  let fetchCount = 0
  const refreshingStates: boolean[] = []

  const poller = createOrderFulfillmentPoller({
    maxAttempts: 2,
    fetchOrder: async () => {
      fetchCount += 1
      return { order_no: 'DJ-3', status: 'fulfilling' }
    },
    onRefreshingChange: (refreshing) => refreshingStates.push(refreshing),
    isDocumentHidden: () => false,
    subscribeVisibility: () => () => {},
    scheduleTimer: timers.scheduleTimer,
    clearTimer: timers.clearTimer,
  })

  assert.equal(DEFAULT_ORDER_POLL_MAX_ATTEMPTS, 48)
  poller.sync({ order_no: 'DJ-3', status: 'paid' })

  await timers.fireNext()
  assert.equal(poller.getAttempts(), 1)
  assert.equal(poller.isPolling(), true)

  await timers.fireNext()
  assert.equal(poller.getAttempts(), 2)
  assert.equal(poller.isPolling(), false)
  assert.equal(timers.pendingTimers().length, 0)

  await poller.refreshNow()
  assert.equal(fetchCount, 3)
  assert.deepEqual(refreshingStates, [true, false])
  assert.equal(poller.getAttempts(), 0)
  assert.equal(poller.isPolling(), true)
  assert.equal(timers.pendingTimers().length, 1)

  poller.dispose()
  assert.equal(poller.isPolling(), false)
  assert.equal(timers.pendingTimers().length, 0)
})

test('all three OrderDetail templates wire accessible live-region fulfilling banner and refresh button', () => {
  const composableSrc = readFileSync(resolve(__dirname, '../src/composables/useOrderDetail.ts'), 'utf8')
  assert.ok(composableSrc.includes('isPollingFulfillment'))
  assert.ok(composableSrc.includes('isRefreshing'))
  assert.ok(composableSrc.includes('refreshOrder'))
  assert.ok(composableSrc.includes('poller.dispose()'))

  const templates = [
    '../src/views/OrderDetail.vue',
    '../src/templates/atelier/OrderDetail.vue',
    '../src/templates/vault/OrderDetail.vue',
  ]
  for (const relPath of templates) {
    const src = readFileSync(resolve(__dirname, relPath), 'utf8')
    assert.ok(src.includes('role="status"'), `${relPath} must include role="status"`)
    assert.ok(src.includes('aria-live="polite"'), `${relPath} must include aria-live="polite"`)
    assert.ok(src.includes('data-testid="order-detail-fulfilling-banner"'), `${relPath} must include fulfilling banner`)
    assert.ok(src.includes('data-testid="order-detail-refresh-btn"'), `${relPath} must include refresh button`)
    assert.ok(src.includes(':disabled="isRefreshing"'), `${relPath} must disable refresh button while refreshing`)
    assert.ok(src.includes('@click="refreshOrder"'), `${relPath} must bind refreshOrder`)
  }
})
