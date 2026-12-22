import type { StreamItem } from '../api/types'
import { visibleStickyCutoff } from '../hooks/useScrollAutoRead'

/** The story a reader was looking at, and its distance from the viewport top. */
export interface StreamAnchor {
  key: string
  top: number
}

function rowAt(index: number): HTMLElement | null {
  return document.querySelector<HTMLElement>(`[data-focus-key="item-${index}"]`)
}

/** The bottom of the reading area, above the phone tab bar when it is shown. */
function visibleBottom(): number {
  const tabs = document
    .querySelector('[data-testid="mobile-tab-bar"]:not([data-duo-gutter])')
    ?.getBoundingClientRect()
  return tabs && tabs.height > 0 ? tabs.top : window.innerHeight
}

/** The focused row, or the first visible row if the focused one is off screen. */
export function visibleStreamIndex(count: number, focusIndex: number): number | null {
  const cutoff = visibleStickyCutoff()
  const bottom = visibleBottom()
  const isVisible = (index: number): boolean => {
    const rect = rowAt(index)?.getBoundingClientRect()
    return rect !== undefined && rect.bottom > cutoff && rect.top < bottom
  }
  if (isVisible(focusIndex)) return focusIndex
  for (let index = 0; index < count; index++) {
    if (isVisible(index)) return index
  }
  return null
}

/**
 * A story whose top is hidden returns just below the sticky header. Its old
 * offset could be hundreds of pixels up a tall card, where a short row would
 * be out of sight.
 */
export function captureStreamAnchor(
  items: readonly StreamItem[],
  focusIndex: number,
): StreamAnchor | null {
  const index = visibleStreamIndex(items.length, focusIndex)
  if (index === null) return null
  const item = items[index]
  const top = rowAt(index)!.getBoundingClientRect().top
  return { key: `${item.kind}:${item.id}`, top: Math.max(top, visibleStickyCutoff()) }
}

/** Scroll the anchored story back into place and return its current index. */
export function restoreStreamAnchor(
  anchor: StreamAnchor,
  items: readonly StreamItem[],
): number | null {
  const index = items.findIndex((item) => `${item.kind}:${item.id}` === anchor.key)
  const row = rowAt(index)
  if (!row) return null
  window.scrollBy({ top: row.getBoundingClientRect().top - anchor.top, behavior: 'instant' })
  return index
}
