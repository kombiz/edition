import { useEffect } from 'react'
import type { CoverageKind, PreviousCoverage, StreamItem } from '../api/types'
import { safeExternalUrl } from '../lib/url'
import { PreviousCoveragePanel } from './PreviousCoveragePanel'

interface StoryConnectionsProps {
  item: StreamItem
  coverage: PreviousCoverage | null
  loading: boolean
  error: string | null
  onLoadCoverage?: (kind: CoverageKind, id: number, refresh?: boolean) => void
}

export function StoryConnections({ item, coverage, loading, error, onLoadCoverage }: StoryConnectionsProps) {
  const { kind, id } = item
  useEffect(() => {
    onLoadCoverage?.(kind, id)
  }, [kind, id, onLoadCoverage])

  const memberByURL = new Map<string, (typeof item.articles)[number]>()
  for (const article of item.articles) {
    if (article.url) memberByURL.set(article.url, article)
    if (article.canonical_url) memberByURL.set(article.canonical_url, article)
  }

  const links = new Map<string, { from: string; title: string; href: string }>()
  if (kind === 'cluster') {
    for (const article of item.articles) {
      for (const url of article.linked_urls ?? []) {
        const target = memberByURL.get(url)
        const href = safeExternalUrl(target?.url)
        if (target && target.id !== article.id && href) {
          links.set(`${article.id}:${target.id}`, {
            from: article.feed_title || article.title,
            title: target.title,
            href,
          })
        }
      }
    }
  }
  const original = kind === 'article' ? safeExternalUrl(item.url) : null
  const linkClass = 'break-words text-cobalt hover:underline focus-visible:outline-2 focus-visible:outline-cobalt'

  return (
    <div className="min-w-0 px-3.5 pb-3">
      {original ? (
        <a href={original} target="_blank" rel="noopener noreferrer" className={`mt-3 inline-block text-sm ${linkClass}`}>
          Read the original article
        </a>
      ) : null}
      {links.size > 0 ? (
        <section aria-label="Links between sources" className="pt-3">
          <h3 className="text-[12px] font-semibold uppercase tracking-[0.08em] text-subtle">Links between sources</h3>
          <ul className="mt-1 space-y-1 text-[13px] text-muted">
            {Array.from(links, ([key, link]) => (
              <li key={key} className="break-words">
                {link.from} links to{' '}
                <a href={link.href} target="_blank" rel="noopener noreferrer" className={linkClass}>{link.title}</a>
              </li>
            ))}
          </ul>
        </section>
      ) : null}
      <PreviousCoveragePanel
        coverage={coverage}
        loading={loading || (!coverage && !error && Boolean(onLoadCoverage))}
        error={error}
        onRetry={() => onLoadCoverage?.(kind, id, true)}
      />
    </div>
  )
}
