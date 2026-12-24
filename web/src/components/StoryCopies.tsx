import { useEffect, useState, type JSX } from 'react'
import { apiClient } from '../api/client'
import type { StoryCopyPart, StoryCopyResult, StoryCopySummary } from '../api/types'
import { sanitizeHtml } from '../lib/sanitizeHtml'
import { forgetStoryCopies } from '../lib/syncClient'
import { safeExternalUrl } from '../lib/url'
import { STORY_COPY_SAVED } from './SaveCopyButton'
import { SendToIntaked } from './SendToIntaked'

const SHOWN_AT_FIRST = 5
const buttonClass = 'min-h-11 rounded-lg border border-border bg-canvas px-3 text-[13px] font-medium text-prose transition-colors duration-150 hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-cobalt disabled:opacity-50 sm:min-h-9'
const linkClass = 'break-words text-cobalt underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-cobalt'
const keptLabels = { article: 'Article text', feed: 'Feed text only', link: 'Link only' }

function formatDate(value: string): string {
  return new Date(value).toLocaleString('en-US', {
    month: 'short', day: 'numeric', year: 'numeric', hour: 'numeric', minute: '2-digit',
  })
}

function count(n: number, noun: string): string {
  return `${n} ${noun}${n === 1 ? '' : 's'}`
}

function matchLabel(match: NonNullable<StoryCopySummary['match']>): string {
  if (match.kind === 'summary') return 'In the summary'
  return match.kind === 'reaction' ? `Reaction by ${match.author}` : `In “${match.title}”`
}

interface StoryCopiesProps {
  /** The page's search text. Empty lists every copy, newest first. */
  query: string
  /** The page's tag filter, if any. */
  tag?: string
  isOffline: boolean
  onTagSelect?: (tag: string) => void
}

export function StoryCopies({ query, tag = '', isOffline, onTagSelect }: StoryCopiesProps): JSX.Element | null {
  const [results, setResults] = useState<{ search: string; tag: string; items: StoryCopySummary[] } | null>(null)
  const [failed, setFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const [showAll, setShowAll] = useState(false)
  const [openId, setOpenId] = useState<number | null>(null)
  const search = query.trim()

  useEffect(() => {
    const controller = new AbortController()
    const timer = window.setTimeout(() => {
      apiClient.listStoryCopies(search, tag, controller.signal)
        .then((items) => {
          if (controller.signal.aborted) return
          setResults({ search, tag, items })
          setFailed(false)
        })
        .catch(() => {
          if (controller.signal.aborted) return
          setResults(null)
          setFailed(true)
        })
    }, search ? 200 : 0)
    return () => {
      window.clearTimeout(timer)
      controller.abort()
    }
  }, [search, tag, attempt])

  const reload = (): void => setAttempt((value) => value + 1)
  useEffect(() => {
    window.addEventListener(STORY_COPY_SAVED, reload)
    return () => window.removeEventListener(STORY_COPY_SAVED, reload)
  }, [])
  // Never show one search's copies under another.
  const current = results?.search === search && results.tag === tag
  const searching = Boolean(results?.items.length) && !current
  const copies = current ? results.items : null
  if (!failed && !searching && !copies?.length) return null
  const shown = showAll ? copies : copies?.slice(0, SHOWN_AT_FIRST)

  return (
    <section
      aria-labelledby="story-copies-heading"
      className="mx-auto w-full max-w-[780px] safe-px-stream"
      // The reader's shortcuts for the selected story do not apply in here.
      data-outside-stories=""
    >
      <div className="border-b border-border py-3">
        <h2 id="story-copies-heading" className="font-serif text-xl text-ink">
          {search ? 'Found in story copies' : 'Story copies'}
        </h2>
        {failed ? (
          <div className="mt-1 flex flex-wrap items-center gap-3">
            <p role="alert" className="text-sm text-muted">
              {isOffline ? 'These story copies aren’t available offline.' : 'Story copies couldn’t load.'}
            </p>
            {isOffline ? null : <button type="button" onClick={reload} className={buttonClass}>Try again</button>}
          </div>
        ) : null}
        {searching ? <p role="status" className="mt-1 text-sm text-muted">Searching story copies…</p> : null}
        <ul className="mt-1 divide-y divide-border-subtle">
          {shown?.map((item) => (
            <li key={item.id} className="py-1">
              <button
                type="button"
                aria-expanded={openId === item.id}
                onClick={() => setOpenId(openId === item.id ? null : item.id)}
                className="block min-h-11 w-full rounded py-1.5 text-left hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-cobalt"
              >
                <span className="block break-words font-medium leading-snug text-ink">{item.title}</span>
                <span className="mt-0.5 block text-xs text-muted">
                  Copied {formatDate(item.created_at)} · {count(item.source_count, 'source')} · {count(item.reaction_count, 'reaction')}
                  {item.version > 1 ? ` · Version ${item.version}` : ''}
                </span>
                {item.match ? (
                  <span className="mt-1 block break-words text-sm text-prose">
                    <span className="text-muted">{matchLabel(item.match)}:</span> {item.match.snippet.replaceAll('**', '')}
                  </span>
                ) : null}
              </button>
              {openId === item.id ? (
                <CopyContents
                  summary={item}
                  isOffline={isOffline}
                  onTagSelect={onTagSelect}
                  onNewVersion={(id) => {
                    setOpenId(id)
                    reload()
                  }}
                  onDeleted={() => {
                    setOpenId(null)
                    reload()
                  }}
                />
              ) : null}
            </li>
          ))}
        </ul>
        {copies && copies.length > SHOWN_AT_FIRST && !showAll ? (
          <button type="button" onClick={() => setShowAll(true)} className={buttonClass}>Show all {copies.length}</button>
        ) : null}
      </div>
    </section>
  )
}

interface CopyContentsProps {
  summary: StoryCopySummary
  isOffline: boolean
  onTagSelect?: (tag: string) => void
  onNewVersion: (id: number) => void
  onDeleted: () => void
}

function CopyContents({ summary, isOffline, onTagSelect, onNewVersion, onDeleted }: CopyContentsProps): JSX.Element {
  const [loaded, setLoaded] = useState<StoryCopyResult | null>(null)
  const copy = loaded?.copy
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)
  const [confirming, setConfirming] = useState(false)

  useEffect(() => {
    const controller = new AbortController()
    apiClient.getStoryCopy(summary.id, controller.signal)
      .then((result) => { if (!controller.signal.aborted) setLoaded(result) })
      .catch(() => {
        if (!controller.signal.aborted) {
          setNotice(isOffline ? 'Open this copy once while online to read it offline.' : 'This copy couldn’t load. Close it and try again.')
        }
      })
    return () => controller.abort()
  }, [summary.id, isOffline])

  async function run(action: () => Promise<void>, failure: string): Promise<void> {
    setBusy(true)
    setNotice('')
    try {
      await action()
    } catch {
      setNotice(failure)
    } finally {
      setBusy(false)
    }
  }
  const checkForChanges = (): Promise<void> => run(async () => {
    const result = await apiClient.saveStoryCopy(summary.kind, summary.target_id)
    if (result.created) onNewVersion(result.copy.id)
    else setNotice(result.copy.id === summary.id ? 'Nothing new since this copy.' : 'You already have a newer copy of this story.')
  }, 'Couldn’t check the live story. Try again.')
  const remove = (): Promise<void> => run(async () => {
    await apiClient.deleteStoryCopy(summary.id)
    await forgetStoryCopies(summary.id).catch(() => {})
    onDeleted()
  }, 'Couldn’t delete this copy. Try again.')

  return (
    <div data-testid="story-copy" className="mb-3 mt-1 rounded-lg border border-border-subtle bg-surface/60 px-4 py-3">
      {onTagSelect && summary.tags.length > 0 ? (
        <div aria-label="Tags" role="group" className="mb-3 flex flex-wrap gap-1.5">
          {summary.tags.map((tag) => (
            <button key={tag} type="button" onClick={() => onTagSelect(tag)} className="min-h-11 rounded-full border border-border px-2.5 text-xs text-muted hover:bg-surface-hover hover:text-ink focus-visible:outline-2 focus-visible:outline-cobalt sm:min-h-7">{tag}</button>
          ))}
        </div>
      ) : null}
      {copy ? (
        <>
          {copy.summary_html ? (
            <div>
              <h3 className="text-xs font-semibold text-muted">Edition’s summary</h3>
              <div className="edition-prose edition-summary mt-1" dangerouslySetInnerHTML={{ __html: sanitizeHtml(copy.summary_html) }} />
            </div>
          ) : null}
          <PartList title="Sources" parts={copy.sources} match={summary.match} />
          <PartList title="Reactions" parts={copy.reactions} match={summary.match} />
          <SendToIntaked key={copy.id} copyId={copy.id} sent={loaded.sent} disabled={isOffline} buttonClass={buttonClass} className="mt-3 border-t border-border-subtle pt-3" />
        </>
      ) : notice ? null : <p role="status" className="text-sm text-muted">Loading copy…</p>}
      <div className="mt-3 flex flex-wrap items-center gap-2 border-t border-border-subtle pt-3">
        {summary.live ? (
          <button type="button" disabled={busy || isOffline} onClick={() => void checkForChanges()} className={buttonClass}>Check for changes</button>
        ) : <span className="text-[13px] text-muted">The live story has been cleaned up. This copy stays.</span>}
        {confirming ? (
          <>
            <button type="button" disabled={busy || isOffline} onClick={() => void remove()} className={`${buttonClass} border-crimson text-crimson hover:text-crimson`}>Delete this copy for good</button>
            <button type="button" disabled={busy} onClick={() => setConfirming(false)} className={buttonClass}>Keep it</button>
          </>
        ) : <button type="button" disabled={busy || isOffline} onClick={() => setConfirming(true)} className={buttonClass}>Delete copy</button>}
        <span role="status" className="text-[13px] text-muted">{notice}</span>
      </div>
    </div>
  )
}

function PartList({ title, parts, match }: { title: string; parts: StoryCopyPart[]; match?: StoryCopySummary['match'] }): JSX.Element | null {
  if (parts.length === 0) return null
  const reactions = title === 'Reactions'
  return (
    <div className="mt-4 first:mt-0">
      <h3 className="text-xs font-semibold text-muted">{title} ({parts.length})</h3>
      <ul className="mt-1 divide-y divide-border-subtle">
        {parts.map((part, index) => {
          const href = safeExternalUrl(part.url)
          const name = reactions ? part.author : part.title || part.url
          return (
            <li key={index} className="py-2">
              <p className="break-words text-sm font-medium text-ink">
                {href ? <a href={href} target="_blank" rel="noreferrer" className={linkClass}>{name}</a> : name}
              </p>
              <p className="mt-0.5 text-xs text-muted">
                {[part.publisher, reactions ? '' : part.author, part.published_at && formatDate(part.published_at), part.kept && keptLabels[part.kept]]
                  .filter(Boolean).join(' · ')}
              </p>
              {reactions ? (
                <>
                  <p className="mt-1 whitespace-pre-wrap break-words text-sm leading-relaxed text-prose">{part.body}</p>
                  {part.quoted_text ? (
                    <blockquote className="mt-1 whitespace-pre-wrap break-words border-l-2 border-border pl-3 text-sm text-muted">
                      {part.quoted_author ? `@${part.quoted_author.replace(/^@/, '')}: ` : ''}{part.quoted_text}
                    </blockquote>
                  ) : null}
                </>
              ) : part.body ? (
                <details className="mt-1" open={match?.kind === 'source' && match.url === part.url}>
                  <summary className="min-h-11 cursor-pointer content-center text-[13px] text-cobalt sm:min-h-0">Read the kept text</summary>
                  <p className="mt-1 whitespace-pre-wrap break-words text-sm leading-relaxed text-prose">{part.body}</p>
                </details>
              ) : null}
            </li>
          )
        })}
      </ul>
    </div>
  )
}
