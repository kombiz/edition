import { useCallback } from 'react'
import type { RefObject } from 'react'
import { apiClient } from '../api/client'
import type {
  Article,
  SaveUrlInput,
  SaveUrlResult,
  SidebarData,
  StreamFilter,
  StreamScope,
  UpdateSavedInput,
} from '../api/types'
import { PERSONAL_TAGS_CHANGED } from '../components/StoryTags'
import { articleToStreamItem } from '../lib/localStream'
import type { OfflineMutation, OfflineMutationInput, OfflineStore } from '../lib/offlineStore'
import type { SyncClient } from '../lib/syncClient'
import { adjustSavedCounts, applyArticlesSaved, describeError, isBrowserOffline, withArticleSaved } from './readerShared'
import type { StreamAccess } from './readerShared'

interface SavedSliceOptions {
  stream: StreamAccess
  offlineStore: OfflineStore
  syncClient: SyncClient
  scope: StreamScope
  scopeRef: RefObject<StreamScope>
  filterRef: RefObject<StreamFilter>
  queryRef: RefObject<string>
  setError: (error: string | null) => void
  setIsOffline: (offline: boolean) => void
  queueOfflineMutation: (input: OfflineMutationInput) => Promise<OfflineMutation>
  refreshSidebar: () => Promise<void>
}

export function useSavedSlice({
  stream,
  offlineStore,
  syncClient,
  scope,
  scopeRef,
  filterRef,
  queryRef,
  setError,
  setIsOffline,
  queueOfflineMutation,
  refreshSidebar,
}: SavedSliceOptions) {
  const {
    itemsRef,
    articlesRef,
    sidebarRef,
    setItems,
    setArticles,
    setSidebar,
    captureSnapshot,
    restoreSnapshot,
  } = stream

  const toggleSave = useCallback(
    async (articleId: number, isSaved?: boolean) => {
      const snapshot = captureSnapshot()
      const cached = articlesRef.current[articleId]
      const directItem = itemsRef.current.find(
        (item) => item.kind === 'article' && item.id === articleId,
      )
      const clusterMember = itemsRef.current
        .find(
          (item) =>
            item.kind === 'cluster' &&
            item.articles.some((article) => article.id === articleId),
        )
        ?.articles.find((article) => article.id === articleId)
      const current =
        cached?.is_saved ?? directItem?.is_saved ?? clusterMember?.is_saved
      const nextSaved = isSaved ?? !(current ?? false)
      const articleIsRead =
        cached?.is_read ?? directItem?.is_read ?? clusterMember?.is_read ?? false
      const feedKind = cached?.feed_kind ?? directItem?.feed_kind
      const removingManual = feedKind === 'manual' && !nextSaved
      setError(null)
      setArticles((prev) => applyArticlesSaved(prev, [articleId], nextSaved))
      setItems((prev) => prev
        .map((item) => withArticleSaved(item, articleId, nextSaved))
        .filter((item) =>
          !(removingManual && item.kind === 'article' && item.id === articleId)))
      if (removingManual) {
        setArticles((prev) => {
          const next = { ...prev }
          delete next[articleId]
          return next
        })
      }
      const totalDelta = nextSaved ? 1 : -1
      const nextSidebar =
        current !== undefined && current !== nextSaved
          ? adjustSavedCounts(
              sidebarRef.current,
              articleIsRead ? 0 : totalDelta,
              totalDelta,
            )
          : null
      if (nextSidebar) {
        // Unsaving a grouped story starts several saves before React renders.
        // Each one must count from the last.
        sidebarRef.current = nextSidebar
        setSidebar(nextSidebar)
      }
      if (isBrowserOffline()) {
        setIsOffline(true)
        await queueOfflineMutation({
          kind: 'article_save',
          articleId,
          isSaved: nextSaved,
        })
        return
      }
      try {
        const result = await apiClient.setArticleSaved(articleId, nextSaved)
        const resultId = result.article_id ?? articleId
        setArticles((prev) =>
          applyArticlesSaved(prev, [resultId], result.is_saved),
        )
        setItems((prev) =>
          prev.map((item) =>
            withArticleSaved(item, resultId, result.is_saved),
          ),
        )
        if (!result.is_saved && removingManual) {
          // The page is gone, and your tags on it with it.
          window.dispatchEvent(new Event(PERSONAL_TAGS_CHANGED))
          if (current === true) await offlineStore.removeArticle(resultId)
        } else {
          // Opening another list merges the offline library into this cache.
          // An old copy there would undo the save on screen.
          const known = cached ?? (await offlineStore.loadArticle(resultId))
          if (known) {
            await offlineStore.saveArticles([
              {
                ...known,
                is_saved: result.is_saved,
                saved_at: result.is_saved ? new Date().toISOString() : null,
              },
            ])
          }
        }
        if (!result.is_saved && current === true && sidebarRef.current) {
          await offlineStore.saveSidebar(sidebarRef.current)
        }
        await offlineStore.removeMutation(`article_save:${resultId}`)
      } catch (err) {
        restoreSnapshot(snapshot)
        setError(describeError(err, 'save article'))
      }
    },
    [captureSnapshot, offlineStore, queueOfflineMutation, restoreSnapshot],
  )

  const saveUrl = useCallback(
    async (input: SaveUrlInput): Promise<SaveUrlResult> => {
      const result = await apiClient.saveUrl(input)
      const article = result.article
      const prior = articlesRef.current[article.id]
      const wasUnread = Boolean(prior?.is_saved && !prior.is_read)
      const isUnread = Boolean(article.is_saved && !article.is_read)
      const countDelta = Number(isUnread) - Number(wasUnread)
      const totalDelta =
        Number(article.is_saved) - Number(prior?.is_saved ?? false)
      const item = articleToStreamItem(article, Date.now())
      setArticles((prev) => ({ ...prev, [article.id]: article }))
      const savedScope = scopeRef.current === 'saved'
      const blankQuery = queryRef.current.trim() === ''
      const visibleInFilter = filterRef.current === 'all' ||
        (article.is_saved && !article.is_read)
      setItems((prev) => savedScope
        ? visibleInFilter && blankQuery
          ? [item, ...prev.filter((e) => !(e.kind === 'article' && e.id === article.id))]
          : prev
        : prev.map((e) => (e.kind === 'article' && e.id === article.id ? item : e)))
      setSidebar((prev) => adjustSavedCounts(prev, countDelta, totalDelta))
      void offlineStore.saveArticles([article])
      if (!isBrowserOffline()) {
        void refreshSidebar()
      }
      void syncClient.syncNow()
      return result
    },
    [offlineStore, refreshSidebar, syncClient],
  )

  const updateSavedMeta = useCallback(
    async (articleId: number, patch: UpdateSavedInput): Promise<Article> => {
      const article = await apiClient.updateSaved(articleId, patch)
      setArticles((prev) => ({ ...prev, [article.id]: article }))
      setItems((prev) => prev.map((item) => item.kind === 'article' && item.id === article.id
        ? { ...item, headline: article.title, note: article.note }
        : item))
      void offlineStore.saveArticles([article])
      return article
    },
    [offlineStore],
  )

  const refetchSaved = useCallback(
    async (articleId: number): Promise<Article> => {
      const article = await apiClient.refetchSaved(articleId)
      setArticles((prev) => ({ ...prev, [article.id]: article }))
      setItems((prev) =>
        prev.map((item) =>
          item.kind === 'article' && item.id === article.id
            ? {
                ...item,
                headline: article.title,
                snippet: article.snippet,
                image_url: article.image_url,
                extraction_status: article.extraction_status,
                feed_title: article.feed_title,
              }
            : item,
        ),
      )
      void offlineStore.saveArticles([article])
      return article
    },
    [offlineStore],
  )

  const deleteSaved = useCallback(
    async (articleId: number): Promise<void> => {
      const cached = articlesRef.current[articleId]
      const direct = itemsRef.current.find((i) => i.kind === 'article' && i.id === articleId)
      const wasUnread = cached ? cached.is_saved && !cached.is_read
        : Boolean(direct?.is_saved && !direct.is_read)
      const feedKind = cached?.feed_kind ?? direct?.feed_kind
      const applyLocalState = (): SidebarData | null => {
        setArticles((prev) => {
          const article = prev[articleId]
          if (!article) return prev
          const next = { ...prev }
          if (article.feed_kind === 'manual') delete next[articleId]
          else next[articleId] = { ...article, is_saved: false, saved_at: null }
          return next
        })
        setItems((prev) => prev
          .filter((item) => !(scope === 'saved' && item.kind === 'article' && item.id === articleId))
          .map((item) => withArticleSaved(item, articleId, false)))
        const nextSidebar = adjustSavedCounts(
          sidebarRef.current,
          wasUnread ? -1 : 0,
          -1,
        )
        setSidebar(nextSidebar)
        return nextSidebar
      }
      const persistLocalState = async (): Promise<void> => {
        if (feedKind === 'manual') {
          await offlineStore.removeArticle(articleId)
        } else if (cached) {
          await offlineStore.saveArticles([
            { ...cached, is_saved: false, saved_at: null },
          ])
        }
      }
      if (isBrowserOffline()) {
        setIsOffline(true)
        applyLocalState()
        await queueOfflineMutation({
          kind: 'article_save',
          articleId,
          isSaved: false,
        })
        return
      }
      await apiClient.deleteSaved(articleId)
      window.dispatchEvent(new Event(PERSONAL_TAGS_CHANGED))
      const nextSidebar = applyLocalState()
      await persistLocalState()
      if (nextSidebar) {
        await offlineStore.saveSidebar(nextSidebar)
      }
      await offlineStore.removeMutation(`article_save:${articleId}`)
    },
    [offlineStore, queueOfflineMutation, scope],
  )

  return {
    toggleSave,
    saveUrl,
    updateSavedMeta,
    refetchSaved,
    deleteSaved,
  }
}
