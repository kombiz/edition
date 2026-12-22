import { afterEach, describe, expect, it, vi } from 'vitest'
import type { StreamItem } from '../api/types'
import { captureStreamAnchor, restoreStreamAnchor, visibleStreamIndex } from './streamAnchor'

const item = (kind: 'article' | 'cluster', id: number) => ({ kind, id }) as StreamItem
const items = [item('article', 7), item('cluster', 7), item('article', 9)]

/** Lay out one row per item. jsdom has no layout, so tests supply it. */
function layout(rows: Array<{ top: number; height: number }>): void {
  document.body.innerHTML = rows
    .map((_, index) => `<div data-focus-key="item-${index}"></div>`)
    .join('')
  document.querySelectorAll('div').forEach((node, index) => {
    const { top, height } = rows[index]
    node.getBoundingClientRect = () => new DOMRect(0, top, 100, height)
  })
}

describe('stream anchor', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    document.body.innerHTML = ''
  })

  it('keeps the focused story at the same height', () => {
    layout([{ top: -200, height: 300 }, { top: 100, height: 300 }, { top: 400, height: 300 }])
    const anchor = captureStreamAnchor(items, 2)
    expect(anchor).toEqual({ key: 'article:9', top: 400 })

    layout([{ top: -10, height: 45 }, { top: 35, height: 45 }, { top: 80, height: 45 }])
    const scrollBy = vi.spyOn(window, 'scrollBy').mockImplementation(() => {})
    expect(restoreStreamAnchor(anchor!, items)).toBe(2)
    expect(scrollBy).toHaveBeenCalledWith({ top: -320, behavior: 'instant' })
  })

  it('uses the first visible story when the focused one is off screen', () => {
    layout([{ top: -900, height: 300 }, { top: -600, height: 800 }, { top: 200, height: 300 }])
    // Row 1 starts far above the header. It returns just below it.
    expect(captureStreamAnchor(items, 0)).toEqual({ key: 'cluster:7', top: 64 })
  })

  it('moves the selection only when its row leaves the screen', () => {
    layout([{ top: 20, height: 40 }, { top: 60, height: 40 }, { top: 100, height: 40 }])
    expect(visibleStreamIndex(3, 2)).toBe(2)
    expect(visibleStreamIndex(3, 0)).toBe(1)
    expect(visibleStreamIndex(0, 0)).toBeNull()
  })

  it('does not count a row hidden behind the phone tab bar as visible', () => {
    layout([{ top: 100, height: 60 }, { top: 700, height: 60 }])
    const tabs = document.createElement('nav')
    tabs.dataset.testid = 'mobile-tab-bar'
    document.body.append(tabs)
    tabs.getBoundingClientRect = () => new DOMRect(0, 690, 390, 58)
    expect(visibleStreamIndex(2, 1)).toBe(0)

    // The side rail and a hidden bar cover nothing at the bottom.
    tabs.dataset.duoGutter = 'right'
    expect(visibleStreamIndex(2, 1)).toBe(1)
    delete tabs.dataset.duoGutter
    tabs.getBoundingClientRect = () => new DOMRect(0, 0, 0, 0)
    expect(visibleStreamIndex(2, 1)).toBe(1)
  })

  it('keeps a half-scrolled tall card in view when it becomes a short row', () => {
    layout([{ top: -600, height: 800 }, { top: 200, height: 300 }, { top: 500, height: 300 }])
    const anchor = captureStreamAnchor(items, 0)!

    layout([{ top: -600, height: 45 }, { top: -555, height: 45 }, { top: -510, height: 45 }])
    const scrollBy = vi.spyOn(window, 'scrollBy').mockImplementation(() => {})
    expect(restoreStreamAnchor(anchor, items)).toBe(0)
    // The row lands at 64, below the header. Its old offset would hide it.
    expect(scrollBy).toHaveBeenCalledWith({ top: -664, behavior: 'instant' })
  })

  it('finds the story by identity after the list changes', () => {
    layout([{ top: 100, height: 300 }, { top: 400, height: 300 }, { top: 700, height: 60 }])
    const anchor = captureStreamAnchor(items, 1)!
    const scrollBy = vi.spyOn(window, 'scrollBy').mockImplementation(() => {})
    const updated = [item('article', 1), ...items]
    layout([0, 45, 90, 135].map((top) => ({ top, height: 45 })))
    expect(restoreStreamAnchor(anchor, updated)).toBe(2)
    expect(scrollBy).toHaveBeenCalledWith({ top: -310, behavior: 'instant' })
    expect(restoreStreamAnchor(anchor, [item('article', 1)])).toBeNull()
  })
})
