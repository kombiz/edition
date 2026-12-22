import { useEffect, useRef, useState } from 'react'
import { apiClient } from '../api/client'
import type { ShareWindow, SocialBriefResult } from '../api/types'
import { safeExternalUrl } from '../lib/url'

interface SocialBriefProps {
  initialWindow: ShareWindow
  isOffline: boolean
}

export function SocialBrief({ initialWindow, isOffline }: SocialBriefProps) {
  const [window, setWindow] = useState(initialWindow)
  const [brief, setBrief] = useState<SocialBriefResult | null>(null)
  const [loading, setLoading] = useState(false)
  const [failed, setFailed] = useState(false)
  const activeRequest = useRef<AbortController | null>(null)
  useEffect(() => () => activeRequest.current?.abort(), [])

  async function generate() {
    if (activeRequest.current || isOffline) return
    const controller = new AbortController()
    activeRequest.current = controller
    setFailed(false)
    setBrief(null)
    setLoading(true)
    try {
      const result = await apiClient.generateSocialBrief(window, controller.signal)
      if (!controller.signal.aborted) setBrief(result)
    } catch {
      if (!controller.signal.aborted) setFailed(true)
    } finally {
      activeRequest.current = null
      if (!controller.signal.aborted) setLoading(false)
    }
  }

  return (
    <section aria-label="Social brief" className="safe-px-stream">
      <div className="mx-auto max-w-[780px] border-b border-border py-3">
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            onClick={() => void generate()}
            disabled={loading || isOffline}
            className="min-h-11 rounded-lg border border-border bg-surface px-3 text-sm font-medium text-ink hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-cobalt disabled:opacity-50 sm:min-h-9"
          >
            Summarize shared posts
          </button>
          <select
            aria-label="Social brief time window"
            value={window}
            disabled={loading}
            onChange={(event) => {
              setWindow(event.target.value as ShareWindow)
              setBrief(null)
              setFailed(false)
            }}
            className="min-h-11 rounded-lg border border-border bg-canvas px-2 text-sm text-ink focus-visible:outline-2 focus-visible:outline-cobalt sm:min-h-9"
          >
            <option value="6h">Last 6 hours</option>
            <option value="24h">Last 24 hours</option>
            <option value="7d">Last 7 days</option>
          </select>
        </div>
        <div aria-live="polite">
          {loading ? <p className="mt-3 text-sm text-muted">Summarizing the most reposted posts…</p> : null}
          {failed ? <p className="mt-3 text-sm text-crimson">The brief couldn’t be generated. Try again.</p> : null}
          {brief?.post_count === 0 ? <p className="mt-3 text-sm text-muted">No reposted posts in this window.</p> : null}
          {brief && brief.post_count > 0 ? (
            <div className="mt-4">
              <h2 className="font-serif text-xl text-ink">AI brief</h2>
              <p className="mt-1 text-xs text-muted">
                {brief.post_count === 1 ? 'Based on 1 post' : `Based on ${brief.post_count} posts`}
              </p>
              <ul className="mt-2 divide-y divide-border-subtle">
                {brief.takeaways.map((takeaway, index) => (
                  <li key={index} className="py-2.5">
                    <p className="break-words text-sm leading-relaxed text-prose">{takeaway.text}</p>
                    <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1">
                      {takeaway.sources.map((source) => {
                        const href = safeExternalUrl(source.url)
                        return href ? (
                          <a
                            key={href}
                            href={href}
                            target="_blank"
                            rel="noreferrer"
                            className="min-w-0 break-all text-xs text-cobalt underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-cobalt"
                          >
                            @{source.handle.replace(/^@/, '')} · {source.reposts} {source.reposts === 1 ? 'repost' : 'reposts'}
                          </a>
                        ) : null
                      })}
                    </div>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
        </div>
      </div>
    </section>
  )
}
