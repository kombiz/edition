import { useEffect, useState } from 'react'
import { apiClient } from '../api/client'
import type { StreamItem } from '../api/types'
import { storyUpdatesLabel } from '../lib/storySources'
import { useFeatures } from '../state/features'
import { IconChevron } from './Icons'
import { WeeklyBriefing } from './WeeklyBriefing'

interface FollowedUpdatesProps {
  onOpenStory: (story: Pick<StreamItem, 'kind' | 'id'>) => void
  onOpenAll: () => void
}

export function FollowedUpdates({ onOpenStory, onOpenAll }: FollowedUpdatesProps) {
  const { ai_headlines: showAIHeadlines, weekly_briefing: showWeeklyBriefing } = useFeatures()
  const [stories, setStories] = useState<StreamItem[]>([])
  const [hasMore, setHasMore] = useState(false)

  useEffect(() => {
    const controller = new AbortController()
    apiClient.getStream({ scope: 'tracked', filter: 'updates', limit: 5 }, controller.signal)
      .then((page) => {
        if (!controller.signal.aborted) {
          setStories(page.items)
          setHasMore(page.has_more)
        }
      })
      .catch(() => {
        // Other Front Page sections remain available if this request fails.
      })
    return () => controller.abort()
  }, [])

  if (stories.length === 0 && !showWeeklyBriefing) return null

  return (
    <section aria-labelledby="followed-updates-heading" className="border-b border-border py-5">
      <div className="flex flex-wrap items-center justify-between gap-x-3">
        <h2 id="followed-updates-heading" className="font-serif text-[21px] font-medium text-ink">
          Updates you follow
        </h2>
        {hasMore ? (
          <button
            type="button"
            onClick={onOpenAll}
            className="min-h-11 rounded text-sm font-medium text-cobalt hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-cobalt"
          >
            See all updates
          </button>
        ) : null}
      </div>
      {showWeeklyBriefing ? <WeeklyBriefing /> : null}
      {stories.length > 0 ? (
        <ul className="mt-2 divide-y divide-border-subtle">
          {stories.map((story) => (
            <li key={`${story.kind}:${story.id}`}>
              <button
                type="button"
                onClick={() => onOpenStory(story)}
                className="flex min-h-11 w-full items-center justify-between gap-3 rounded px-2 py-2.5 text-left hover:bg-surface-hover focus-visible:outline-2 focus-visible:outline-cobalt"
              >
                <span className="min-w-0 break-words">
                  <span className="block font-medium leading-snug text-ink">
                    {(showAIHeadlines && story.ai_headline) || story.headline}
                  </span>
                  {story.updates ? (
                    <span className="mt-1 block text-xs text-cobalt">{storyUpdatesLabel(story.updates)}</span>
                  ) : null}
                  {story.followed_subjects?.length ? (
                    <span className="mt-1 block text-xs text-muted">New in {story.followed_subjects.join(' · ')}</span>
                  ) : null}
                </span>
                <IconChevron className="h-3 w-3 -rotate-90 shrink-0 text-subtle" />
              </button>
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}
