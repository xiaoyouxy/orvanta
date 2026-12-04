export interface LatestRequestGuard {
  next: () => number
  isLatest: (token: number) => boolean
  invalidate: () => void
}

export function createLatestRequestGuard(): LatestRequestGuard {
  let current = 0
  return {
    next: () => ++current,
    isLatest: (token: number) => token === current,
    invalidate: () => {
      current += 1
    },
  }
}

export function resolveClampedPage(
  requestedPage: number,
  rowCount: number,
  totalPage: number | undefined,
): number | null {
  if (
    requestedPage > 1 &&
    rowCount === 0 &&
    typeof totalPage === 'number' &&
    totalPage >= 1 &&
    requestedPage > totalPage
  ) {
    return totalPage
  }
  return null
}
