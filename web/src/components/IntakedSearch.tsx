import { useEffect, useRef, useState, type FormEvent, type JSX } from 'react'
import { apiClient } from '../api/client'
import type {
  IntakedDocument,
  IntakedSearchHit,
  IntakedSearchMode,
  IntakedSourceCount,
} from '../api/types'
import { safeExternalUrl } from '../lib/url'

const SHOWN_AT_FIRST = 8
const fieldClass =
  'min-h-[44px] min-w-0 rounded-lg border border-border bg-canvas px-3 text-sm text-ink placeholder:text-subtle focus:border-cobalt focus:outline-none disabled:opacity-50 sm:min-h-[34px]'
const selectClass =
  'min-h-[44px] max-w-full min-w-0 rounded-lg border border-border bg-canvas px-2.5 text-[13px] text-prose focus:border-cobalt focus:outline-none disabled:opacity-50 sm:min-h-[34px]'
const primaryButtonClass =
  'inline-flex min-h-[44px] shrink-0 items-center rounded-lg bg-cobalt-fill px-3.5 text-[13px] font-medium text-white transition-colors duration-150 hover:bg-cobalt-fill-hover focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:cursor-not-allowed disabled:opacity-50 sm:min-h-[34px]'
const secondaryButtonClass =
  'inline-flex min-h-[44px] shrink-0 items-center rounded-lg border border-border bg-canvas px-3 text-[13px] font-medium text-prose transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:opacity-50 sm:min-h-[34px]'
const linkClass =
  'inline-flex min-h-11 items-center break-words text-[13px] text-cobalt underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-cobalt sm:min-h-0'

function formatDate(value?: string): string {
  if (!value) return ''
  const parsed = new Date(value)
  if (Number.isNaN(parsed.getTime())) return ''
  return parsed.toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' })
}

function formatSourceOption(entry: IntakedSourceCount): string {
  const formatted = entry.count.toLocaleString('en-US')
  return `${entry.source} (${formatted}${entry.estimated ? '+' : ''})`
}

export interface IntakedSearchProps {
  isOffline?: boolean
}

export function IntakedSearch({ isOffline = false }: IntakedSearchProps): JSX.Element {
  const [query, setQuery] = useState('')
  const [source, setSource] = useState('')
  const [mode, setMode] = useState<IntakedSearchMode>('hybrid')
  const [sources, setSources] = useState<IntakedSourceCount[]>([])
  const [searching, setSearching] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [results, setResults] = useState<{ query: string; mode: string; items: IntakedSearchHit[] } | null>(null)
  const [showAll, setShowAll] = useState(false)
  const [openId, setOpenId] = useState<string | null>(null)
  const searchAbortRef = useRef<AbortController | null>(null)

  useEffect(() => {
    if (isOffline) return
    const controller = new AbortController()
    apiClient
      .getIntakedSources(controller.signal)
      .then((list) => {
        if (!controller.signal.aborted) setSources(list)
      })
      .catch(() => {
        // Search still works across all sources even if the source counts fail to load.
      })
    return () => controller.abort()
  }, [isOffline])

  useEffect(() => {
    return () => {
      searchAbortRef.current?.abort()
    }
  }, [])

  async function runSearch(event: FormEvent<HTMLFormElement>): Promise<void> {
    event.preventDefault()
    const trimmed = query.trim()
    if (!trimmed || isOffline) return
    searchAbortRef.current?.abort()
    const controller = new AbortController()
    searchAbortRef.current = controller
    setSearching(true)
    setError(null)
    setOpenId(null)
    setShowAll(false)
    try {
      const response = await apiClient.searchIntaked(
        { query: trimmed, source: source || undefined, mode },
        controller.signal,
      )
      if (controller.signal.aborted) return
      setResults({ query: response.query, mode: response.mode, items: response.items })
    } catch {
      if (controller.signal.aborted) return
      setResults(null)
      setError('Intaked couldn’t be reached. Try again.')
    } finally {
      if (!controller.signal.aborted) setSearching(false)
    }
  }

  function clearResults(): void {
    searchAbortRef.current?.abort()
    setQuery('')
    setResults(null)
    setError(null)
    setOpenId(null)
    setShowAll(false)
    setSearching(false)
  }

  const shown = results
    ? showAll
      ? results.items
      : results.items.slice(0, SHOWN_AT_FIRST)
    : []

  return (
    <section
      aria-labelledby="intaked-search-heading"
      data-outside-stories=""
      className="mx-auto w-full min-w-0 max-w-[780px] safe-px-stream pb-2"
    >
      <div className="min-w-0 rounded-xl border border-border bg-surface/40 p-2.5 shadow-[0_1px_2px_rgba(17,19,24,0.04)] dark:shadow-[0_1px_2px_rgba(0,0,0,0.45)]">
        <div className="mb-2 flex items-center justify-between gap-2">
          <h2 id="intaked-search-heading" className="font-serif text-base font-semibold text-ink">
            Search intaked
          </h2>
          {results || error ? (
            <button type="button" onClick={clearResults} className="text-xs font-medium text-muted hover:text-ink focus-visible:outline-2 focus-visible:outline-cobalt">
              Clear
            </button>
          ) : null}
        </div>
        <form onSubmit={(event) => void runSearch(event)} className="min-w-0">
          <div className="flex min-w-0 items-center gap-2">
            <input
              type="search"
              aria-label="Search intaked documents"
              placeholder="Search intaked documents..."
              value={query}
              disabled={isOffline}
              onChange={(event) => setQuery(event.target.value)}
              className={`${fieldClass} flex-1`}
            />
            <button
              type="submit"
              disabled={searching || isOffline || !query.trim()}
              className={primaryButtonClass}
            >
              {searching ? 'Searching…' : 'Search'}
            </button>
          </div>
          <div className="mt-2 flex min-w-0 flex-wrap items-center gap-2">
            <select
              aria-label="Intaked source"
              value={source}
              disabled={isOffline}
              onChange={(event) => setSource(event.target.value)}
              className={`${selectClass} min-w-0 flex-1 sm:flex-none`}
            >
              <option value="">All sources</option>
              {sources.map((entry) => (
                <option key={entry.source} value={entry.source}>
                  {formatSourceOption(entry)}
                </option>
              ))}
            </select>
            <select
              aria-label="Intaked search mode"
              value={mode}
              disabled={isOffline}
              onChange={(event) => setMode(event.target.value as IntakedSearchMode)}
              className={selectClass}
            >
              <option value="hybrid">Hybrid</option>
              <option value="keyword">Keyword</option>
              <option value="semantic">Semantic</option>
            </select>
          </div>
        </form>

        {isOffline ? (
          <p role="status" className="mt-2 text-[13px] text-muted">
            Connect to search intaked.
          </p>
        ) : null}
        {error ? (
          <p role="alert" className="mt-2 text-[13px] text-crimson">
            {error}
          </p>
        ) : null}
        {results ? (
          <div className="mt-3 border-t border-border-subtle pt-2">
            {results.items.length === 0 ? (
              <p role="status" className="py-1 text-sm text-muted">
                No intaked documents matched.
              </p>
            ) : (
              <>
                <p role="status" className="text-xs text-muted">
                  {results.items.length} {results.items.length === 1 ? 'document' : 'documents'} · {results.mode}
                </p>
                <ul className="mt-1 divide-y divide-border-subtle">
                  {shown.map((item) => (
                    <li key={item.document_id} className="py-1">
                      <button
                        type="button"
                        aria-expanded={openId === item.document_id}
                        onClick={() => setOpenId(openId === item.document_id ? null : item.document_id)}
                        className="block min-h-11 w-full rounded px-2 py-1.5 text-left hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-cobalt"
                      >
                        <span className="block break-words font-medium leading-snug text-ink">
                          {item.title || 'Untitled document'}
                        </span>
                        <span className="mt-0.5 block text-xs text-muted">
                          {item.source}
                        </span>
                        {item.snippet ? (
                          <span className="mt-1 line-clamp-2 block break-words text-sm text-prose">
                            {item.snippet}
                          </span>
                        ) : null}
                      </button>
                      {openId === item.document_id ? (
                        <IntakedDocumentView documentId={item.document_id} isOffline={isOffline} />
                      ) : null}
                    </li>
                  ))}
                </ul>
                {results.items.length > SHOWN_AT_FIRST && !showAll ? (
                  <button
                    type="button"
                    onClick={() => setShowAll(true)}
                    className={`${secondaryButtonClass} mt-2`}
                  >
                    Show all {results.items.length}
                  </button>
                ) : null}
              </>
            )}
          </div>
        ) : null}
      </div>
    </section>
  )
}

function IntakedDocumentView({ documentId, isOffline }: { documentId: string; isOffline: boolean }): JSX.Element {
  const [doc, setDoc] = useState<IntakedDocument | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    const controller = new AbortController()
    setDoc(null)
    setError('')
    apiClient
      .getIntakedDocument(documentId, controller.signal)
      .then((loaded) => {
        if (!controller.signal.aborted) setDoc(loaded)
      })
      .catch(() => {
        if (!controller.signal.aborted) {
          setError(
            isOffline
              ? 'Connect to read this document from intaked.'
              : 'This document couldn’t load. Close it and try again.',
          )
        }
      })
    return () => controller.abort()
  }, [documentId, isOffline])

  if (error) {
    return (
      <div className="mb-3 mt-1 rounded-lg border border-border-subtle bg-canvas px-4 py-3">
        <p role="alert" className="text-sm text-crimson">
          {error}
        </p>
      </div>
    )
  }

  if (!doc) {
    return (
      <div className="mb-3 mt-1 rounded-lg border border-border-subtle bg-canvas px-4 py-3">
        <p role="status" className="text-sm text-muted">
          Loading document…
        </p>
      </div>
    )
  }

  const published = formatDate(doc.published_at)
  const ingested = formatDate(doc.ingested_at)
  const datePart = published ? `Published ${published}` : ingested ? `Added ${ingested}` : ''
  const wordsPart = doc.word_count ? `${doc.word_count.toLocaleString('en-US')} words` : ''
  const metaLine = [doc.source, doc.author, datePart, wordsPart].filter(Boolean).join(' · ')
  const originalHref = safeExternalUrl(doc.url)
  const intakedHref = safeExternalUrl(doc.intaked_url)

  return (
    <article
      data-testid="intaked-document"
      className="mb-3 mt-1 rounded-lg border border-border-subtle bg-canvas px-4 py-3"
    >
      {metaLine ? <p className="text-xs text-muted">{metaLine}</p> : null}
      {doc.tags.length > 0 ? (
        <div aria-label="Document tags" className="mt-2 flex flex-wrap gap-1.5">
          {doc.tags.map((tag) => (
            <span
              key={tag}
              className="rounded-full border border-border px-2 py-0.5 text-xs text-muted"
            >
              {tag}
            </span>
          ))}
        </div>
      ) : null}
      {doc.summary ? (
        <div className="mt-3 rounded-lg bg-surface/60 px-3 py-2">
          <h3 className="text-xs font-semibold text-muted">Summary</h3>
          <p className="mt-1 whitespace-pre-wrap break-words text-sm leading-relaxed text-prose">
            {doc.summary}
          </p>
        </div>
      ) : null}
      <div className="mt-3 whitespace-pre-wrap break-words text-[15px] leading-relaxed text-prose">
        {doc.text || 'No stored text is available for this document.'}
      </div>
      {doc.truncated ? (
        <p role="status" className="mt-3 text-xs text-muted">
          Showing the first part of a long document. Open it in intaked for more.
        </p>
      ) : null}
      {originalHref || intakedHref ? (
        <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 border-t border-border-subtle pt-2">
          {originalHref ? (
            <a href={originalHref} target="_blank" rel="noreferrer" className={linkClass}>
              Open original
            </a>
          ) : null}
          {intakedHref ? (
            <a href={intakedHref} target="_blank" rel="noreferrer" className={linkClass}>
              Open in intaked
            </a>
          ) : null}
        </div>
      ) : null}
    </article>
  )
}
