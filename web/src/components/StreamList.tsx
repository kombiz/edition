import { Fragment, useEffect, useState } from 'react'
import type { JSX, PointerEventHandler } from 'react'
import type {
  Article,
  CoverageKind,
  PreviousCoverage,
  StoryVoicesSummary,
  StreamItem,
  StreamSort,
} from '../api/types'
import type { FocusTarget } from '../hooks/useKeyboardNav'
import type { SwipeAction } from '../lib/uxSettings'
import { StoryCard, type StoryCardProps } from './StoryCard'
import { StoryRow } from './StoryRow'

export interface SwipeRowHandlers {
  onPointerDown: PointerEventHandler<HTMLElement>
  onPointerMove: PointerEventHandler<HTMLElement>
  onPointerUp: PointerEventHandler<HTMLElement>
  onPointerCancel: PointerEventHandler<HTMLElement>
}

export interface StreamSwipe {
  activeIndex: number | null
  offsetX: number
  threshold?: number
  getRowHandlers: (index: number) => SwipeRowHandlers
}

export interface StreamListProps {
  items: StreamItem[]
  sort: StreamSort
  focus: FocusTarget
  openSubArticles: ReadonlySet<number>
  openArticles: ReadonlySet<number>
  foldedClusters: ReadonlySet<number>
  peekUnfolded: ReadonlySet<number>
  articlesById: Record<number, Article>
  loadingArticleIds?: ReadonlySet<number>
  previousCoverageByKey?: Record<string, PreviousCoverage>
  loadingCoverageKeys?: Record<string, boolean>
  coverageErrorsByKey?: Record<string, string>
  onLoadPreviousCoverage?: (
    kind: CoverageKind,
    id: number,
    refresh?: boolean,
  ) => void
  loading?: boolean
  emptyMessage?: string
  swipe?: StreamSwipe | null
  onTrackingChange?: () => void
  onStoryPatch?: StoryCardProps['onStoryPatch']
  onTagSelect?: (tag: string) => void
  onSelect: (target: FocusTarget) => void
  onToggleSubArticles: (clusterId: number) => void
  onToggleSubArticle: (articleId: number) => void
  onToggleStandalone: (articleId: number) => void
  onPeek: (itemId: number) => void
  onArticleRead: (articleId: number, isRead: boolean) => void
  onClusterRead: (item: StreamItem, isRead: boolean) => void
  onSave: (articleId: number, isSaved: boolean) => void
  onRefetchSaved?: (articleId: number) => Promise<void> | void
  onUpdateSavedNote?: (articleId: number, note: string) => Promise<void> | void
  onDeleteSaved?: (articleId: number) => Promise<void> | void
  onFeedback: (
    targetType: 'article' | 'cluster',
    targetId: number,
    value: -1 | 0 | 1,
  ) => void
  /** Dense rows instead of cards. Muted stories keep their existing strip. */
  listView?: boolean
  /** The itemKey of the List row opened in place. */
  openStoryKey?: string | null
  onToggleStory?: (index: number) => void
  compactCards?: boolean
  defaultSourcesCollapsed?: boolean
  expandedClusters?: ReadonlySet<number>
  swipeRightAction?: SwipeAction
  swipeLeftAction?: SwipeAction
  onLoadAllVoices?: (kind: 'cluster' | 'article', id: number, refresh?: boolean) => Promise<StoryVoicesSummary>
  onMuteSocialAccount?: (accountId: number) => Promise<boolean | void> | boolean | void
  onUnmuteSocialAccount?: (accountId: number) => Promise<boolean | void> | boolean | void
}

export function itemKey(item: StreamItem): string {
  return `${item.kind}:${item.id}`
}

const COMPACT_VIEWPORT_QUERY = '(max-width: 767px)'

function useCompactViewport(): boolean {
  const [compact, setCompact] = useState(
    () =>
      typeof window !== 'undefined' &&
      window.matchMedia?.(COMPACT_VIEWPORT_QUERY).matches === true,
  )

  useEffect(() => {
    if (
      typeof window === 'undefined' ||
      typeof window.matchMedia !== 'function'
    ) {
      return
    }
    const media = window.matchMedia(COMPACT_VIEWPORT_QUERY)
    const update = (): void => setCompact(media.matches)
    update()
    media.addEventListener?.('change', update)
    return () => media.removeEventListener?.('change', update)
  }, [])

  return compact
}

export function StreamList({
  items,
  sort,
  focus,
  openSubArticles,
  openArticles,
  foldedClusters,
  peekUnfolded,
  articlesById,
  loadingArticleIds = new Set<number>(),
  previousCoverageByKey,
  loadingCoverageKeys,
  coverageErrorsByKey,
  onLoadPreviousCoverage,
  loading = false,
  emptyMessage,
  swipe,
  onTrackingChange,
  onStoryPatch,
  onTagSelect,
  onSelect,
  onToggleSubArticles,
  onToggleSubArticle,
  onToggleStandalone,
  onPeek,
  onArticleRead,
  onClusterRead,
  onSave,
  onRefetchSaved,
  onUpdateSavedNote,
  onDeleteSaved,
  onFeedback,
  listView = false,
  openStoryKey = null,
  onToggleStory,
  compactCards,
  defaultSourcesCollapsed = false,
  expandedClusters,
  swipeRightAction = 'read',
  swipeLeftAction = 'save',
  onLoadAllVoices,
  onMuteSocialAccount,
  onUnmuteSocialAccount,
}: StreamListProps): JSX.Element {
  const compactViewport = useCompactViewport()
  const effectiveCompact = compactCards ?? compactViewport

  if (loading && items.length === 0) {
    return (
      <div
        role="status"
        className="mx-auto max-w-[780px] safe-px-stream py-14 text-sm text-muted"
      >
        Loading...
      </div>
    )
  }

  if (!loading && items.length === 0) {
    return (
      <div className="mx-auto max-w-[780px] safe-px-stream py-14 text-sm text-muted">
        {emptyMessage ?? "You're all caught up."}
      </div>
    )
  }

  const firstDimmedIndex =
    sort === 'ranked' ? items.findIndex((item) => item.is_dimmed) : -1

  return (
    <ul
      role="list"
      data-testid="stream-list"
      className={`mx-auto divide-y divide-border bg-canvas py-2 ${listView ? 'edition-list-view max-w-[1180px] md:px-4' : 'max-w-[780px] safe-px-stream'}`}
    >
      {items.map((item, index) => {
        const isOpen = listView && itemKey(item) === openStoryKey
        return (
        <Fragment key={itemKey(item)}>
          {index === firstDimmedIndex && (
            <li
              role="presentation"
              className="py-3 text-[13px] font-medium text-subtle"
            >
              Muted
            </li>
          )}
          {listView && !item.is_dimmed && !isOpen ? (
            <StoryRow
              item={item}
              index={index}
              focused={focus.itemIndex === index && focus.subIndex === null}
              articlesById={articlesById}
              swipeHandlers={swipe ? swipe.getRowHandlers(index) : undefined}
              swipeOffsetX={swipe?.activeIndex === index ? swipe.offsetX : undefined}
              swipeThreshold={swipe?.threshold}
              swipeRightAction={swipeRightAction}
              swipeLeftAction={swipeLeftAction}
              onOpen={() => onToggleStory?.(index)}
              onSave={onSave}
              onTagSelect={onTagSelect}
            />
          ) : (
          <StoryCard
            item={item}
            index={index}
            focus={focus}
            openSubArticles={openSubArticles}
            openArticles={isOpen ? new Set([item.id]) : openArticles}
            foldedClusters={foldedClusters}
            peekUnfolded={peekUnfolded}
            articlesById={articlesById}
            loadingArticleIds={loadingArticleIds}
            previousCoverageByKey={previousCoverageByKey}
            loadingCoverageKeys={loadingCoverageKeys}
            coverageErrorsByKey={coverageErrorsByKey}
            onLoadPreviousCoverage={onLoadPreviousCoverage}
            swipeHandlers={swipe ? swipe.getRowHandlers(index) : undefined}
            swipeOffsetX={
              swipe && swipe.activeIndex === index ? swipe.offsetX : undefined
            }
            swipeThreshold={swipe?.threshold}
            onTrackingChange={onTrackingChange}
            onStoryPatch={onStoryPatch}
            onTagSelect={onTagSelect}
            onClose={isOpen ? () => onToggleStory?.(index) : undefined}
            onFocus={onSelect}
            onToggleSubArticles={onToggleSubArticles}
            onToggleSubArticle={onToggleSubArticle}
            onToggleStandalone={onToggleStandalone}
            onPeek={onPeek}
            onArticleRead={onArticleRead}
            onClusterRead={onClusterRead}
            onSave={onSave}
            onRefetchSaved={onRefetchSaved}
            onUpdateSavedNote={onUpdateSavedNote}
            onDeleteSaved={onDeleteSaved}
            onFeedback={onFeedback}
            defaultSourcesCollapsed={defaultSourcesCollapsed}
            expandedClusters={expandedClusters}
            swipeRightAction={swipeRightAction}
            swipeLeftAction={swipeLeftAction}
            compactCards={effectiveCompact}
            onLoadAllVoices={onLoadAllVoices}
            onMuteSocialAccount={onMuteSocialAccount}
            onUnmuteSocialAccount={onUnmuteSocialAccount}
          />
          )}
        </Fragment>
        )
      })}
    </ul>
  )
}

export default StreamList
