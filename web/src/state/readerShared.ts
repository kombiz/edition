import type { Dispatch, RefObject, SetStateAction } from 'react'
import { ApiError } from '../api/client'
import type {
  Article,
  SidebarData,
  StreamItem,
} from '../api/types'

export interface StoreSnapshot {
  items: StreamItem[]
  articles: Record<number, Article>
  sidebar: SidebarData | null
}

/** The stream state a slice may read and change. The refs always hold the latest values. */
export interface StreamAccess {
  itemsRef: RefObject<StreamItem[]>
  articlesRef: RefObject<Record<number, Article>>
  sidebarRef: RefObject<SidebarData | null>
  setItems: Dispatch<SetStateAction<StreamItem[]>>
  setArticles: Dispatch<SetStateAction<Record<number, Article>>>
  setSidebar: Dispatch<SetStateAction<SidebarData | null>>
  captureSnapshot: () => StoreSnapshot
  restoreSnapshot: (snapshot: StoreSnapshot) => void
}

export function clampZero(value: number): number {
  return value < 0 ? 0 : value
}

export function describeError(error: unknown, action: string): string {
  if (error instanceof ApiError && error.status === 401) {
    return 'Your session has ended. Sign in again.'
  }
  if (error instanceof ApiError && error.message.length > 0 && !/^HTTP \d+$/.test(error.message)) {
    return error.message
  }
  return `Couldn't ${action}. Please try again.`
}

export function isBrowserOffline(): boolean {
  return typeof navigator !== 'undefined' && navigator.onLine === false
}

export function applyArticlesSaved(
  cache: Record<number, Article>,
  articleIds: number[],
  isSaved: boolean,
): Record<number, Article> {
  let next = cache
  for (const id of articleIds) {
    const article = next[id]
    if (!article || article.is_saved === isSaved) {
      continue
    }
    if (next === cache) {
      next = { ...cache }
    }
    next[id] = { ...article, is_saved: isSaved }
  }
  return next
}

export function withArticleSaved(
  item: StreamItem,
  articleId: number,
  isSaved: boolean,
): StreamItem {
  if (item.kind === 'article' && item.id === articleId) {
    return { ...item, is_saved: isSaved }
  }
  if (!item.articles.some((article) => article.id === articleId)) {
    return item
  }
  const articles = item.articles.map((article) =>
    article.id === articleId ? { ...article, is_saved: isSaved } : article,
  )
  if (item.kind === 'cluster') {
    return {
      ...item,
      is_saved: articles.some((article) => article.is_saved),
      articles,
    }
  }
  return { ...item, articles }
}

export function adjustSavedCounts(
  sidebar: SidebarData | null,
  countDelta: number,
  totalDelta: number,
): SidebarData | null {
  if (!sidebar) return sidebar
  return {
    ...sidebar,
    saved_count: clampZero(sidebar.saved_count + countDelta),
    ...(sidebar.saved_total === undefined ? {} : {
      saved_total: clampZero(sidebar.saved_total + totalDelta),
    }),
  }
}
