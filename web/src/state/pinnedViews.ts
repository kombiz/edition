import { useCallback, useEffect, useRef, useState } from 'react'
import { apiClient } from '../api/client'
import type { PinnedView, StreamFilter, StreamScope, StreamSort } from '../api/types'

export type ViewShape = Omit<PinnedView, 'id' | 'title'>

export function sameView(a: ViewShape, b: ViewShape): boolean {
  return a.scope === b.scope && (a.scope_id ?? 0) === (b.scope_id ?? 0) &&
    (a.tag ?? '') === (b.tag ?? '') && a.filter === b.filter && a.sort === b.sort
}

/** The open page as a view to pin, or null when it has no subject, or is a search. */
export function pinnableView(page: {
  scope: StreamScope
  scopeId: number | null
  tag: string
  filter: StreamFilter
  sort: StreamSort
  query: string
}): ViewShape | null {
  const { scope, scopeId, tag, filter, sort } = page
  if (page.query.trim() || filter === 'updates' || sort === 'shares') return null
  if (scope === 'topic' || scope === 'feed') {
    return scopeId === null ? null : { scope, scope_id: scopeId, tag: tag || undefined, filter, sort }
  }
  return (scope === 'all' || scope === 'saved') && tag ? { scope, tag, filter, sort } : null
}

export interface PinnedViews {
  /** Null until the list loads. A failed load keeps the last list. */
  views: PinnedView[] | null
  busy: boolean
  /** The view whose pin could not be saved or removed, and which of the two it was. */
  failed: { view: ViewShape; action: 'save' | 'remove' } | null
  toggle: (view: ViewShape) => Promise<void>
}

/** The reader's pins. They load again when `subjects` changes, because a pin is named after its subject. */
export function usePinnedViews(enabled: boolean, subjects: string): PinnedViews {
  const [views, setViews] = useState<PinnedView[] | null>(null)
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState<PinnedViews['failed']>(null)
  const loading = useRef<AbortController | null>(null)

  useEffect(() => {
    if (!enabled) {
      setFailed(null)
      return
    }
    const controller = new AbortController()
    loading.current = controller
    apiClient.getPinnedViews(controller.signal)
      .then((next) => { if (!controller.signal.aborted) setViews(next) })
      .catch(() => {})
    return () => controller.abort()
  }, [enabled, subjects])

  const toggle = useCallback(async (view: ViewShape) => {
    if (busy || !views) return
    const pinned = views.find((candidate) => sameView(candidate, view))
    setBusy(true)
    setFailed(null)
    try {
      const next = await (pinned ? apiClient.unpinView(pinned.id) : apiClient.pinView(view))
      // A load that started before this answer must not undo it.
      loading.current?.abort()
      setViews(next)
    } catch {
      setFailed({ view, action: pinned ? 'remove' : 'save' })
    } finally {
      setBusy(false)
    }
  }, [busy, views])

  return { views: enabled ? views : null, busy, failed, toggle }
}
