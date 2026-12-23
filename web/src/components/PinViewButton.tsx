import type { JSX } from 'react'
import { sameView, type PinnedViews, type ViewShape } from '../state/pinnedViews'
import { IconCheck } from './Icons'

/** Keeps the open subject, filter and order in the sidebar. */
export function PinViewButton({ view, pins }: { view: ViewShape; pins: PinnedViews }): JSX.Element | null {
  if (!pins.views) return null
  const pinned = pins.views.some((candidate) => sameView(candidate, view))
  return (
    <span className="inline-flex flex-wrap items-center gap-2">
      <button
        type="button"
        aria-pressed={pinned}
        disabled={pins.busy}
        onClick={() => void pins.toggle(view)}
        className="inline-flex min-h-11 items-center gap-1.5 rounded-lg border border-border bg-canvas px-3 text-sm text-cobalt hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-cobalt disabled:opacity-50 aria-pressed:border-cobalt aria-pressed:bg-cobalt-soft sm:min-h-8"
      >
        {pinned ? <IconCheck className="h-3.5 w-3.5" aria-hidden="true" /> : null}
        Pin this view
      </button>
      <span role="status" className="text-xs text-crimson empty:hidden">{pins.failed && sameView(pins.failed, view) ? 'Couldn’t save this pin. Try again.' : ''}</span>
    </span>
  )
}
