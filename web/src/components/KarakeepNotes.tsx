import { useEffect, useState, type JSX } from 'react'
import { apiClient, ApiError } from '../api/client'
import type { KarakeepNotes as Notes } from '../api/types'

/**
 * What the reader wrote and marked on this page in Karakeep. It loads each time
 * the page opens and is kept nowhere, so it says nothing when offline.
 */
export function KarakeepNotes({ articleId }: { articleId: number }): JSX.Element | null {
  const [notes, setNotes] = useState<Notes | null>(null)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    const controller = new AbortController()
    setNotes(null)
    setFailed(false)
    apiClient
      .getKarakeepNotes(articleId, controller.signal)
      .then((loaded) => {
        if (!controller.signal.aborted) setNotes(loaded)
      })
      .catch((error: unknown) => {
        // The server answers 503 only for a page that is in Karakeep.
        if (!controller.signal.aborted) setFailed(error instanceof ApiError && error.status === 503)
      })
    return () => controller.abort()
  }, [articleId])

  if (failed) {
    return (
      <p role="status" className="mt-4 text-[13px] text-muted">
        Your Karakeep notes couldn’t be loaded. Open the page again to retry.
      </p>
    )
  }
  if (!notes || (!notes.note.trim() && notes.tags.length + notes.highlights.length === 0)) return null

  return (
    <section
      aria-label="From Karakeep"
      className="mt-4 rounded-lg border border-border-subtle bg-surface px-4 py-3 text-[13.5px] leading-[1.5] text-prose"
    >
      <h3 className="text-[13px] font-medium text-muted">From Karakeep</h3>
      {notes.note.trim() ? <p className="mt-1.5 whitespace-pre-wrap break-words">{notes.note}</p> : null}
      {notes.tags.length > 0 ? (
        <ul aria-label="Karakeep tags" className="mt-2 flex flex-wrap gap-1.5">
          {notes.tags.map((tag) => (
            <li key={tag} className="max-w-full break-words rounded-full border border-border px-2 py-0.5 text-xs text-muted">
              {tag}
            </li>
          ))}
        </ul>
      ) : null}
      {notes.highlights.length > 0 ? (
        <details open className="mt-2">
          <summary className="cursor-pointer text-[13px] font-medium text-muted hover:text-ink focus-visible:outline-2 focus-visible:outline-cobalt">
            {notes.highlights.length === 1 ? '1 highlight' : `${notes.highlights.length} highlights`}
          </summary>
          <ul aria-label="Karakeep highlights" className="mt-1.5 space-y-2.5">
            {notes.highlights.map((highlight, index) => (
              <li key={index} className="break-words">
                {highlight.text ? (
                  <blockquote className="whitespace-pre-wrap border-l-2 border-amber-save pl-3">{highlight.text}</blockquote>
                ) : null}
                {highlight.note ? <p className="mt-1 whitespace-pre-wrap pl-3.5 text-muted">{highlight.note}</p> : null}
              </li>
            ))}
          </ul>
        </details>
      ) : null}
    </section>
  )
}
