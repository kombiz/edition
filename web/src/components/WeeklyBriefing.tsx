import { useEffect, useState } from 'react'
import { apiClient } from '../api/client'
import type { WeeklyBriefing as Briefing } from '../api/types'
import { safeExternalUrl } from '../lib/url'

const linkClass = 'break-words text-cobalt hover:underline focus-visible:outline-2 focus-visible:outline-cobalt'

export function WeeklyBriefing() {
  const [open, setOpen] = useState(false)

  return (
    <div className="mt-2">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={open ? 'weekly-briefing' : undefined}
        onClick={() => setOpen(!open)}
        className="min-h-11 rounded-lg border border-border px-3 text-sm font-medium text-cobalt hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-cobalt"
      >
        Weekly briefing
      </button>
      {open ? <BriefingContents /> : null}
    </div>
  )
}

function BriefingContents() {
  const [result, setResult] = useState<Briefing | null>(null)
  const [failed, setFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    apiClient.getWeeklyBriefing(controller.signal)
      .then((briefing) => {
        if (!controller.signal.aborted) setResult(briefing)
      })
      .catch(() => {
        if (!controller.signal.aborted) setFailed(true)
      })
    return () => controller.abort()
  }, [attempt])

  const groups = new Map<string, Briefing['stories']>()
  for (const story of result?.stories ?? []) {
    const subject = story.subjects[0]
    const group = groups.get(subject)
    if (group) group.push(story)
    else groups.set(subject, [story])
  }

  return (
    <section id="weekly-briefing" aria-labelledby="weekly-briefing-heading" className="mt-3 rounded-lg border border-border bg-surface px-4 py-3">
      <h3 id="weekly-briefing-heading" className="font-serif text-xl text-ink">Weekly briefing</h3>
      <p className="mt-1 text-xs text-muted">Last 7 days · Topics and tags you follow</p>
      {!result && !failed ? <p role="status" className="mt-3 text-sm text-muted">Loading briefing…</p> : null}
      {failed ? (
        <div className="mt-3">
          <p role="alert" className="text-sm text-crimson">The briefing couldn’t load.</p>
          <button type="button" className={`min-h-11 text-sm ${linkClass}`} onClick={() => {
            setFailed(false)
            setAttempt(attempt + 1)
          }}>Try again</button>
        </div>
      ) : null}
      {result?.stories.length === 0 ? (
        <p className="mt-3 text-sm text-muted">No stories from your followed topics and tags this week.</p>
      ) : null}
      {[...groups].map(([subject, stories]) => (
        <div key={subject} className="mt-4 border-t border-border pt-3">
          <h4 className="break-words text-sm font-semibold text-ink">{subject}</h4>
          <ul className="mt-1 divide-y divide-border-subtle">
            {stories.map((story) => {
              const source = safeExternalUrl(story.source_url)
              return (
                <li key={`${story.kind}:${story.id}`} className="py-2.5">
                  <p className="break-words font-medium leading-snug text-ink">{story.headline}</p>
                  {story.subjects.length > 1 ? (
                    <p className="mt-1 break-words text-xs text-muted">Also in {story.subjects.slice(1).join(' · ')}</p>
                  ) : null}
                  {story.excerpt ? <p className="mt-1 break-words text-sm leading-relaxed text-prose">{story.excerpt}</p> : null}
                  <div className="mt-1 flex flex-wrap gap-x-3 text-xs">
                    {source ? (
                      <a href={source} target="_blank" rel="noreferrer" className={linkClass}>Source · {story.source_name}</a>
                    ) : null}
                    {story.discussion?.map((post) => {
                      const href = safeExternalUrl(post.url)
                      return href ? (
                        <a key={href} href={href} target="_blank" rel="noreferrer" className={linkClass}>Discussion · {post.handle}</a>
                      ) : null
                    })}
                  </div>
                </li>
              )
            })}
          </ul>
        </div>
      ))}
    </section>
  )
}
