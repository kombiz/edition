import type { JSX } from 'react'
import { sameView, type PinnedViews, type ViewShape } from '../state/pinnedViews'

/** Keeps the open subject, filter and order in the sidebar, or takes them off it. */
export function PinViewButton({ view, pins }: { view: ViewShape; pins: PinnedViews }): JSX.Element | null {
  if (!pins.views) return null
  const pinned = pins.views.some((candidate) => sameView(candidate, view))
  return (
    <span className="inline-flex flex-wrap items-center gap-2">
      <button
        type="button"
        disabled={pins.busy}
        onClick={() => void pins.toggle(view)}
        className={`inline-flex min-h-11 items-center rounded-lg border px-3 text-sm text-cobalt hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-cobalt disabled:opacity-50 sm:min-h-8 ${pinned ? 'border-cobalt bg-cobalt-soft' : 'border-border bg-canvas'}`}
      >
        {pinned ? 'Remove pin' : 'Pin this view'}
      </button>
      <span role="status" className="text-xs text-crimson empty:hidden">{pins.failed && sameView(pins.failed, view) ? `Couldn’t ${pinned ? 'remove' : 'save'} this pin. Try again.` : ''}</span>
    </span>
  )
}
