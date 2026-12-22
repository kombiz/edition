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

/**
 * Prefer the focused story. Use the first visible one if it is off screen.
 *
 * A story whose top is hidden returns just below the sticky header. Its old
 * offset could be hundreds of pixels up a tall card, where a short row would
 * be out of sight.
 */
export function captureStreamAnchor(
  items: readonly StreamItem[],
  focusIndex: number,
): StreamAnchor | null {
  const cutoff = visibleStickyCutoff()
  for (const index of [focusIndex, ...items.keys()]) {
    const rect = rowAt(index)?.getBoundingClientRect()
    if (!rect || rect.bottom <= cutoff || rect.top >= window.innerHeight) continue
    const item = items[index]
    return { key: `${item.kind}:${item.id}`, top: Math.max(rect.top, cutoff) }
  }
  return null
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
