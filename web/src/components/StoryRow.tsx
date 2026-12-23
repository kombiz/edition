import type { JSX } from 'react'
import type { Article, StreamItem } from '../api/types'
import { formatAge, storyLine } from '../lib/format'
import type { SwipeAction } from '../lib/uxSettings'
import { useFeatures } from '../state/features'
import { CommentMatch } from './CommentMatch'
import { IconBookmark, IconLayers } from './Icons'
import { TagMatch } from './TagMatch'
import { clusterSourceLabel, SwipeRowFrame, unreadDotClass } from './StoryCard'
import type { SwipeRowHandlers } from './StreamList'

export interface StoryRowProps {
  item: StreamItem
  index: number
  focused: boolean
  articlesById: Record<number, Article>
  swipeHandlers?: SwipeRowHandlers
  swipeOffsetX?: number
  swipeThreshold?: number
  swipeRightAction?: SwipeAction
  swipeLeftAction?: SwipeAction
  onOpen: () => void
  onSave: (articleId: number, isSaved: boolean) => void
  onTagSelect?: (tag: string) => void
}

/** One story in List: a single line on wide screens, a headline over details on a phone. */
export function StoryRow({
  item,
  index,
  focused,
  articlesById,
  swipeHandlers,
  swipeOffsetX,
  swipeThreshold,
  swipeRightAction,
  swipeLeftAction,
  onOpen,
  onSave,
  onTagSelect,
}: StoryRowProps): JSX.Element {
  const features = useFeatures()
  const isCluster = item.kind === 'cluster'
  const headline = (features.ai_headlines && item.ai_headline) || item.headline
  const line = storyLine(item)
  const updates = features.tracked_updates && item.is_tracked ? item.updates : undefined
  const newCount = (updates?.article_ids?.length ?? 0) + (updates?.post_ids?.length ?? 0)
  const tag = features.ai_tags && onTagSelect ? (item.my_tags?.[0] ?? item.ai_tags?.[0]) : undefined
  const isSaved = isCluster
    ? item.is_saved || item.articles.some((article) => articlesById[article.id]?.is_saved ?? article.is_saved)
    : (articlesById[item.id]?.is_saved ?? item.is_saved)
  const surface = focused ? 'bg-cobalt-soft' : item.is_read ? 'bg-surface-read' : 'bg-canvas'

  return (
    <li
      data-focus-key={`item-${index}`}
      data-focus-index={index}
      data-read={item.is_read ? 'true' : undefined}
      aria-selected={focused}
      style={{ touchAction: 'pan-y' }}
      {...swipeHandlers}
      className={`edition-story-row border-l-2 ${focused ? 'border-l-cobalt' : 'border-l-transparent'}`}
    >
      <SwipeRowFrame
        offsetX={swipeOffsetX}
        threshold={swipeThreshold}
        isRead={item.is_read}
        isSaved={isSaved}
        isMuted={item.is_dimmed}
        swipeRightAction={swipeRightAction}
        swipeLeftAction={swipeLeftAction}
        surfaceClassName={surface}
      >
        <div className="relative grid min-h-11 grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-2.5 py-2 pl-2.5 md:min-h-10 md:grid-cols-[auto_8.5rem_minmax(0,1fr)_auto_2.25rem_auto] md:py-0">
          <span aria-hidden="true" className={unreadDotClass(item.is_read)} />
          <span className="sr-only">{item.is_read ? 'Read' : 'Unread'}</span>

          <div className="col-start-2 min-w-0 items-baseline md:col-start-3 md:flex">
            <h2 className={`line-clamp-2 min-w-0 text-[15px] leading-snug md:block md:max-w-full md:shrink-0 md:truncate md:text-[14px] ${item.is_read ? 'font-normal text-muted' : 'font-semibold text-ink'}`}>
              {/* The headline button covers the row. Other controls sit above it. */}
              <button
                type="button"
                aria-expanded={false}
                title={headline === item.headline ? undefined : `Original headline: ${item.headline}`}
                onClick={onOpen}
                className="max-w-full text-left after:absolute after:inset-0 focus:outline-none focus-visible:after:outline-2 focus-visible:after:-outline-offset-2 focus-visible:after:outline-cobalt md:truncate"
              >
                {headline}
              </button>
            </h2>
            {line ? <p className={`min-w-0 flex-1 truncate text-[13px] text-muted md:ml-2 md:block ${features.pinned_views ? 'mt-0.5 md:mt-0' : 'hidden'}`}>{line}</p> : null}
          </div>

          <div className="col-start-2 row-start-2 flex min-w-0 items-center gap-1.5 text-[12px] text-muted md:row-start-1 md:text-[13px]">
            {isCluster ? <IconLayers className="h-3.5 w-3.5 shrink-0" /> : null}
            <span className="truncate">{isCluster ? clusterSourceLabel(item) : (item.feed_title ?? 'Source')}</span>
            <span aria-hidden="true" className="shrink-0 md:hidden">·</span>
            <time dateTime={item.published_at} className="shrink-0 tabular-nums md:hidden">{formatAge(item.published_at)}</time>
            {newCount > 0 ? <span className="shrink-0 font-semibold text-cobalt md:hidden">{newCount} new</span> : null}
          </div>

          <div className="hidden items-center gap-2 md:col-start-4 md:row-start-1 md:flex">
            {newCount > 0 ? <span className="shrink-0 text-[12px] font-semibold text-cobalt">{newCount} new</span> : null}
            {item.tag_match ? <TagMatch match={item.tag_match} className="hidden max-w-52 truncate lg:block" /> : tag ? (
              <button
                type="button"
                onClick={() => onTagSelect?.(tag)}
                className={`relative z-10 hidden max-w-32 truncate rounded px-1.5 py-0.5 text-[12px] lg:block ${item.my_tags?.includes(tag) ? 'bg-cobalt-soft font-medium text-cobalt' : 'bg-surface text-muted hover:bg-surface-hover hover:text-ink'}`}
              >
                {tag}
              </button>
            ) : null}
          </div>

          <time dateTime={item.published_at} className="col-start-5 row-start-1 hidden text-right text-[12px] tabular-nums text-subtle md:block">
            {formatAge(item.published_at)}
          </time>

          <div className="col-start-3 row-span-2 row-start-1 flex h-full w-11 items-center justify-center md:col-start-6 md:row-span-1 md:min-h-9 md:w-9">
            {isCluster ? (
              // Saving needs a named source, so a grouped row only shows state.
              isSaved ? (
                <span className="text-amber-save">
                  <IconBookmark filled className="h-4 w-4" />
                  <span className="sr-only">Has a saved source</span>
                </span>
              ) : null
            ) : (
              <button
                type="button"
                aria-label={`${isSaved ? 'Remove from saved' : 'Save'}: ${headline}`}
                onClick={() => onSave(item.id, !isSaved)}
                className={`relative z-10 flex h-11 w-11 items-center justify-center rounded focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-cobalt md:h-9 md:w-9 ${isSaved ? 'text-amber-save' : 'text-subtle hover:text-ink'}`}
              >
                <IconBookmark filled={isSaved} className="h-4 w-4" />
              </button>
            )}
          </div>
          {/* Below lg the headline needs the width, so the reason gets its own line. */}
          {item.tag_match ? <TagMatch match={item.tag_match} className="col-start-2 min-w-0 truncate md:col-start-3 md:pb-2 lg:hidden" /> : null}
          {item.match ? <CommentMatch match={item.match} className="col-start-2 md:col-start-3 md:pb-2" /> : null}
        </div>
      </SwipeRowFrame>
    </li>
  )
}
