import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { apiClient, ApiError } from '../api/client'
import type { StreamQuery } from '../api/client'
import type {
  Article,
  AuthStatus,
  CoverageKind,
  Edition,
  EditionSummary,
  PasskeyRecord,
  PinnedView,
  PreviousCoverage,
  ReadStateResult,
  SaveUrlInput,
  SaveUrlResult,
  ShareWindow,
  SidebarData,
  StoryVoicesSummary,
  StreamFilter,
  StreamItem,
  StreamScope,
  StreamSort,
  SyncMeta,
  UpdateSavedInput,
} from '../api/types'
import {
  isSocialArticle,
  queryLocalStream,
  socialLinkPlatformFromFeedURL,
} from '../lib/localStream'
import {
  defaultOfflineStore,
  streamCacheKey,
  type OfflineMutation,
  type OfflineMutationInput,
  type OfflineStore,
} from '../lib/offlineStore'
import { createSyncClient } from '../lib/syncClient'
import type { SyncPhase } from '../lib/syncEngine'
import { useAuthSlice } from './authSlice'
import { useEditionsSlice } from './editionsSlice'
import {
  adjustSavedCounts,
  clampZero,
  describeError,
  isBrowserOffline,
  withArticleSaved,
} from './readerShared'
import type { StoreSnapshot, StreamAccess } from './readerShared'
import { useSavedSlice } from './savedSlice'
import { useSocialSlice } from './socialSlice'

export interface ReaderToast {
  message: string
  undo?: () => void | Promise<void>
}

export type StoryPatch = Pick<StreamItem, 'is_tracked'> | Pick<StreamItem, 'updates'> | Pick<StreamItem, 'my_tags'>

export type ViewOptions = Pick<PinnedView, 'filter' | 'sort'>

export interface ReaderStore {
  auth: AuthStatus | null
  authLoading: boolean
  authVerified: boolean
  offerPasskeyEnrollment: boolean
  refreshAuth: () => Promise<void>
  setup: (username: string, password: string) => Promise<void>
  login: (password: string, username?: string) => Promise<boolean>
  loginWithPasskey: (username?: string) => Promise<void>
  registerPasskey: (name: string) => Promise<PasskeyRecord>
  dismissPasskeyPrompt: () => void
  logout: () => Promise<void>
  logoutAll: () => Promise<void>

  scope: StreamScope
  scopeId: number | null
  sort: StreamSort
  shareWindow: ShareWindow
  filter: StreamFilter
  query: string
  tag: string
  setTag: (tag: string) => void
  /** With a tag, opens every story that has it, read or not. */
  /** A pinned view also sets the filter and the order. */
  selectScope: (scope: StreamScope, scopeId?: number | null, tag?: string, view?: ViewOptions) => void
  setSort: (sort: StreamSort) => void
  setShareWindow: (window: ShareWindow) => void
  toggleSort: () => void
  setFilter: (filter: StreamFilter) => void
  toggleFilter: () => void
  setQuery: (query: string) => void

  sidebar: SidebarData | null
  items: StreamItem[]
  articles: Record<number, Article>
  loading: boolean
  loadingMore: boolean
  loadMoreError: string | null
  hasMore: boolean
  error: string | null
  clearError: () => void
  refresh: () => Promise<void>
  refreshSidebar: () => Promise<void>
  loadMore: () => Promise<void>
  prefetchArticles: (fromIndex: number, count?: number) => Promise<void>
  /** Record a change the server accepted, so every view of the story shows it. */
  patchStory: (story: Pick<StreamItem, 'kind' | 'id'>, patch: StoryPatch) => void
  getCachedArticle: (articleId: number) => Article | undefined
  loadArticle: (articleId: number) => Promise<void>

  edition: Edition | null
  editionList: EditionSummary[]
  selectedEditionId: number | null
  editionLoading: boolean
  editionGenerating: boolean
  aiEnabled: boolean
  selectEdition: (id: number | null) => Promise<void>
  refreshEdition: () => Promise<void>
  previousCoverageByKey: Record<string, PreviousCoverage>
  loadingCoverageKeys: Record<string, boolean>
  coverageErrorsByKey: Record<string, string>
  loadPreviousCoverage: (
    kind: CoverageKind,
    id: number,
    refresh?: boolean,
  ) => Promise<void>
  loadStoryVoices: (kind: 'cluster' | 'article', id: number, refresh?: boolean) => Promise<StoryVoicesSummary>
  muteSocialAccount: (accountId: number) => Promise<boolean>
  unmuteSocialAccount: (accountId: number) => Promise<boolean>

  toggleArticleRead: (articleId: number, isRead?: boolean) => Promise<void>
  toggleClusterRead: (
    clusterId: number,
    opts?: { item?: StreamItem; isRead?: boolean },
  ) => Promise<void>
  toggleSave: (articleId: number, isSaved?: boolean) => Promise<void>
  saveUrl: (input: SaveUrlInput) => Promise<SaveUrlResult>
  updateSavedMeta: (articleId: number, patch: UpdateSavedInput) => Promise<Article>
  refetchSaved: (articleId: number) => Promise<Article>
  deleteSaved: (articleId: number) => Promise<void>
  setFeedback: (
    targetType: 'article' | 'cluster' | 'topic',
    targetId: number,
    value: -1 | 0 | 1,
  ) => Promise<void>
  markAllRead: () => Promise<void>
  markLoadedRead: () => Promise<void>
  markTopicRead: (topicId: number) => Promise<void>
  undoMarkAllRead: () => Promise<void>
  canUndoMarkAll: boolean
  unreadBeforeMarkAll: number

  toast: ReaderToast | null
  showToast: (toast: ReaderToast) => void
  dismissToast: () => void

  isOffline: boolean
  /** True while this browser cannot keep stories for offline reading. */
  storageFailed: boolean
  pendingSyncCount: number
  syncing: boolean
  syncPhase: SyncPhase
  syncMeta: SyncMeta | null
  syncNow: () => Promise<void>
}

interface MarkAllSnapshot {
  items: Array<{ kind: StreamItem['kind']; id: number; is_read: boolean }>
  articles: Array<{ id: number; is_read: boolean }>
  sidebar: SidebarData | null
}

function defaultFilterForScope(scope: StreamScope): StreamFilter {
  return scope === 'feed' || scope === 'frontpage' || scope === 'saved' || scope === 'tracked'
    ? 'all'
    : 'unread'
}

export function coverageCacheKey(kind: CoverageKind, id: number): string {
  return `${kind}:${id}`
}

function withItemRead(item: StreamItem, isRead: boolean): StreamItem {
  return {
    ...item,
    is_read: isRead,
    articles: item.articles.map((article) =>
      article.is_read === isRead ? article : { ...article, is_read: isRead },
    ),
  }
}

function applyArticlesRead(
  cache: Record<number, Article>,
  articleIds: number[],
  isRead: boolean,
): Record<number, Article> {
  let next = cache
  for (const id of articleIds) {
    const article = next[id]
    if (!article || article.is_read === isRead) {
      continue
    }
    if (next === cache) {
      next = { ...cache }
    }
    next[id] = { ...article, is_read: isRead }
  }
  return next
}

function withFeedback<
  T extends { is_dimmed: boolean; feedback_value: -1 | 0 | 1 },
>(target: T, value: -1 | 0 | 1, isDimmed: boolean): T {
  return { ...target, is_dimmed: isDimmed, feedback_value: value }
}

function adjustSidebarReadCounts(
  sidebar: SidebarData | null,
  item: StreamItem,
  isRead: boolean,
  feedIdOverride?: number,
  savedFlipOverride?: number,
  opts?: {
    articlesCache?: Record<number, Article>
    activeScope?: StreamScope
    activeScopeId?: number | null
    memberArticleId?: number
    memberSocialPlatforms?: string[]
  },
): SidebarData | null {
  if (!sidebar) {
    return sidebar
  }
  const delta = isRead ? -1 : 1
  const manual = item.feed_kind === 'manual'
  const savedCount = savedFlipOverride ?? (item.kind === 'cluster'
    ? item.articles.filter(
        (article) => article.is_saved && article.is_read !== isRead,
      ).length
    : item.is_saved && item.is_read !== isRead ? 1 : 0)
  const savedDelta = savedCount * delta
  const topicIds = new Set(item.topics.map((topic) => topic.id))
  const socialFeedIdByPlatform = new Map<string, number>()
  for (const feed of sidebar.feeds) {
    if (feed.kind !== 'social') continue
    const plat = socialLinkPlatformFromFeedURL(feed.url)
    if (plat) socialFeedIdByPlatform.set(plat, feed.id)
  }
  let activeSocialFeedId: number | undefined
  if (opts?.activeScope === 'feed' && opts.activeScopeId != null) {
    const activeFeed = sidebar.feeds.find((f) => f.id === opts.activeScopeId)
    if (activeFeed?.kind === 'social' && socialLinkPlatformFromFeedURL(activeFeed.url)) {
      activeSocialFeedId = activeFeed.id
    }
  }

  const feedDeltas = new Map<number, number>()
  const recordArticleFeedDeltas = (
    articleId: number,
    feedId: number,
    platforms?: string[],
  ) => {
    const affected = new Set<number>([feedId])
    const resolvedPlatforms =
      platforms ?? opts?.articlesCache?.[articleId]?.social_link_platforms ?? []
    for (const plat of resolvedPlatforms) {
      const socialFeedId = socialFeedIdByPlatform.get(plat.toLowerCase())
      if (socialFeedId !== undefined) affected.add(socialFeedId)
    }
    if (activeSocialFeedId !== undefined) affected.add(activeSocialFeedId)
    for (const fid of affected) {
      feedDeltas.set(fid, (feedDeltas.get(fid) ?? 0) + delta)
    }
  }

  if (feedIdOverride !== undefined) {
    recordArticleFeedDeltas(
      opts?.memberArticleId ?? item.id,
      feedIdOverride,
      opts?.memberSocialPlatforms,
    )
  } else if (item.articles.length > 0) {
    for (const article of item.articles) {
      recordArticleFeedDeltas(
        article.id,
        article.feed_id,
        article.social_link_platforms,
      )
    }
  } else if (item.feed_id !== undefined) {
    recordArticleFeedDeltas(item.id, item.feed_id)
  }
  const hasSocialSignal =
    item.feed_kind === 'social' ||
    item.articles.some(
      (article) =>
        article.feed_kind === 'social' ||
        (article.social_link_platforms?.length ??
          opts?.articlesCache?.[article.id]?.social_link_platforms?.length ??
          0) > 0,
    ) ||
    (opts?.articlesCache?.[item.id]?.social_link_platforms?.length ?? 0) > 0 ||
    opts?.activeScope === 'social' ||
    activeSocialFeedId !== undefined
  return {
    ...sidebar,
    all_unread: manual ? sidebar.all_unread : clampZero(sidebar.all_unread + delta),
    ...(hasSocialSignal && !manual && sidebar.social_unread !== undefined
      ? { social_unread: clampZero(sidebar.social_unread + delta) }
      : {}),
    saved_count: clampZero(sidebar.saved_count + savedDelta),
    topics: manual ? sidebar.topics : sidebar.topics.map((topic) =>
      topicIds.has(topic.id)
        ? { ...topic, unread_count: clampZero(topic.unread_count + delta) }
        : topic,
    ),
    feeds: manual ? sidebar.feeds : sidebar.feeds.map((feed) => {
      const feedDelta = feedDeltas.get(feed.id)
      return feedDelta === undefined
        ? feed
        : { ...feed, unread_count: clampZero(feed.unread_count + feedDelta) }
    }),
  }
}

function zeroScopeUnread(
  sidebar: SidebarData | null,
  scope: StreamScope,
  scopeId: number | null,
): SidebarData | null {
  if (!sidebar) {
    return sidebar
  }
  if (scope === 'all') {
    return {
      ...sidebar,
      all_unread: 0,
      ...(sidebar.social_unread === undefined ? {} : { social_unread: 0 }),
      topics: sidebar.topics.map((topic) => ({ ...topic, unread_count: 0 })),
      feeds: sidebar.feeds.map((feed) => ({ ...feed, unread_count: 0 })),
    }
  }
  if (scope === 'feed') {
    const unread =
      sidebar.feeds.find((feed) => feed.id === scopeId)?.unread_count ?? 0
    return {
      ...sidebar,
      all_unread: clampZero(sidebar.all_unread - unread),
      feeds: sidebar.feeds.map((feed) =>
        feed.id === scopeId ? { ...feed, unread_count: 0 } : feed,
      ),
    }
  }
  if (scope === 'topic') {
    const unread =
      sidebar.topics.find((topic) => topic.id === scopeId)?.unread_count ?? 0
    return {
      ...sidebar,
      all_unread: clampZero(sidebar.all_unread - unread),
      topics: sidebar.topics.map((topic) =>
        topic.id === scopeId ? { ...topic, unread_count: 0 } : topic,
      ),
    }
  }
  if (scope === 'social') {
    return {
      ...sidebar,
      ...(sidebar.social_unread === undefined ? {} : { social_unread: 0 }),
      feeds: sidebar.feeds.map((feed) =>
        feed.kind === 'social' ? { ...feed, unread_count: 0 } : feed,
      ),
    }
  }
  return sidebar
}

function applyQueuedMutationsToItems(
  items: StreamItem[],
  mutations: OfflineMutation[],
): StreamItem[] {
  if (mutations.length === 0 || items.length === 0) {
    return items
  }
  let next = items
  for (const m of mutations) {
    if (m.kind === 'article_read') {
      next = next.map((item) => {
        if (item.kind === 'article' && item.id === m.articleId) {
          return withItemRead(item, m.isRead)
        }
        if (!item.articles.some((a) => a.id === m.articleId)) {
          return item
        }
        const members = item.articles.map((a) =>
          a.id === m.articleId ? { ...a, is_read: m.isRead } : a,
        )
        const allRead = members.length > 0 && members.every((a) => a.is_read)
        return { ...item, is_read: allRead, articles: members }
      })
    } else if (m.kind === 'cluster_read') {
      next = next.map((item) =>
        item.kind === 'cluster' && item.id === m.clusterId
          ? withItemRead(item, m.isRead)
          : item,
      )
    } else if (m.kind === 'article_save') {
      next = next.map((item) =>
        withArticleSaved(item, m.articleId, m.isSaved),
      )
    } else if (m.kind === 'feedback') {
      if (m.targetType === 'cluster') {
        next = next.map((item) =>
          item.kind === 'cluster' && item.id === m.targetId
            ? withFeedback(item, m.value, m.value === -1)
            : item,
        )
      } else if (m.targetType === 'article') {
        next = next.map((item) => {
          if (item.kind === 'article' && item.id === m.targetId) {
            return withFeedback(item, m.value, m.value === -1)
          }
          if (!item.articles.some((a) => a.id === m.targetId)) {
            return item
          }
          return {
            ...item,
            articles: item.articles.map((a) =>
              a.id === m.targetId
                ? withFeedback(a, m.value, m.value === -1)
                : a,
            ),
          }
        })
      }
    }
  }
  return next
}

function applyQueuedMutationsToArticle(
  article: Article,
  mutations: OfflineMutation[],
): Article {
  let next = article
  for (const m of mutations) {
    if (m.kind === 'article_read' && m.articleId === article.id) {
      next = { ...next, is_read: m.isRead }
    } else if (m.kind === 'article_save' && m.articleId === article.id) {
      next = { ...next, is_saved: m.isSaved }
    } else if (
      m.kind === 'feedback' &&
      m.targetType === 'article' &&
      m.targetId === article.id
    ) {
      next = withFeedback(next, m.value, m.value === -1)
    }
  }
  return next
}

function applyQueuedMutationsToSidebar(
  sidebar: SidebarData | null,
  mutations: OfflineMutation[],
): SidebarData | null {
  if (!sidebar || mutations.length === 0) {
    return sidebar
  }
  let next = sidebar
  for (const m of mutations) {
    if (m.kind === 'feedback' && m.targetType === 'topic') {
      next = {
        ...next,
        topics: next.topics.map((topic) =>
          topic.id === m.targetId
            ? withFeedback(topic, m.value, m.value === -1)
            : topic,
        ),
      }
    }
  }
  return next
}

function mergeArticlesCache(
  prev: Record<number, Article>,
  incoming: Record<number, Article>,
): Record<number, Article> {
  const keys = Object.keys(incoming)
  if (keys.length === 0) return prev
  let next = prev
  for (const key of keys) {
    const id = Number(key)
    const fresh = incoming[id]
    const existing = prev[id]
    const prevPlats = existing?.social_link_platforms ?? []
    const nextPlats = fresh.social_link_platforms ?? []
    const samePlats =
      prevPlats.length === nextPlats.length &&
      prevPlats.every((p, idx) => p === nextPlats[idx])
    if (
      existing &&
      existing.is_read === fresh.is_read &&
      existing.is_saved === fresh.is_saved &&
      existing.feedback_value === fresh.feedback_value &&
      existing.is_dimmed === fresh.is_dimmed &&
      existing.content_html === fresh.content_html &&
      existing.extracted_html === fresh.extracted_html &&
      samePlats
    ) {
      continue
    }
    if (next === prev) {
      next = { ...prev }
    }
    next[id] = fresh
  }
  return next
}

export function useReaderStore(
  offlineStore: OfflineStore = defaultOfflineStore,
  options?: { initialScope?: StreamScope },
): ReaderStore {

  const initialScope = options?.initialScope ?? 'frontpage'
  const [scope, setScopeState] = useState<StreamScope>(initialScope)
  const [scopeId, setScopeIdState] = useState<number | null>(null)
  const [sort, setSortState] = useState<StreamSort>('ranked')
  const [shareWindow, setShareWindowState] = useState<ShareWindow>('6h')
  const [filter, setFilterState] = useState<StreamFilter>(() =>
    defaultFilterForScope(initialScope),
  )
  // scopeRef/filterRef make scope switches visible to in-flight async work
  // immediately, before React commits the re-render that recreates callbacks
  // like saveUrl. App.tsx calls selectScope('saved') and then the pre-switch
  // store's saveUrl, so a closure over scope would still read the old value
  // when the POST resolves.
  const scopeRef = useRef<StreamScope>(initialScope)
  const filterRef = useRef<StreamFilter>(defaultFilterForScope(initialScope))
  const scopeIdRef = useRef<number | null>(null)
  // A pinned view brings its own order. Leaving it restores the reader's.
  const sortBeforeViewRef = useRef<StreamSort | null>(null)
  const [query, setQueryState] = useState('')
  const [tag, setTagState] = useState('')
  const queryRef = useRef('')

  const [sidebar, setSidebar] = useState<SidebarData | null>(null)
  const [items, setItems] = useState<StreamItem[]>([])
  const [articles, setArticles] = useState<Record<number, Article>>({})
  const [loading, setLoading] = useState(false)
  const [loadingMore, setLoadingMore] = useState(false)
  const [loadMoreError, setLoadMoreError] = useState<string | null>(null)
  const [hasMore, setHasMore] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const [toast, setToast] = useState<ReaderToast | null>(null)
  const [undoIds, setUndoIds] = useState<number[]>([])
  const [unreadBeforeMarkAll, setUnreadBeforeMarkAll] = useState(0)

  const [isOffline, setIsOffline] = useState<boolean>(() => isBrowserOffline())
  const [pendingSyncCount, setPendingSyncCount] = useState(0)
  const [syncing, setSyncing] = useState(false)
  const [syncPhase, setSyncPhase] = useState<SyncPhase>(() =>
    isBrowserOffline() ? 'offline' : 'idle',
  )
  const [syncMeta, setSyncMeta] = useState<SyncMeta | null>(null)
  // The page and the sync each write stories, and either can fail alone.
  const [storageFailed, setStorageFailed] = useState({ page: false, sync: false })

  const [previousCoverageByKey, setPreviousCoverageByKey] = useState<
    Record<string, PreviousCoverage>
  >({})
  const [loadingCoverageKeys, setLoadingCoverageKeys] = useState<
    Record<string, boolean>
  >({})
  const [coverageErrorsByKey, setCoverageErrorsByKey] = useState<
    Record<string, string>
  >({})

  const clearLocalSessionRef = useRef<() => Promise<void>>(async () => {})
  const {
    auth,
    setAuth,
    authLoading,
    authVerified,
    offerPasskeyEnrollment,
    isAuthenticated,
    refreshAuth,
    setup,
    login,
    loginWithPasskey,
    registerPasskey,
    dismissPasskeyPrompt,
    logout,
    logoutAll,
  } = useAuthSlice({ offlineStore, setError, setIsOffline, clearLocalSessionRef })

  const syncClient = useMemo(
    () => createSyncClient({ store: offlineStore }),
    [offlineStore],
  )

  const cursorRef = useRef<string | null>(null)
  const loadingMoreRef = useRef(false)
  const itemsRef = useRef(items)
  const articlesRef = useRef(articles)
  const sidebarRef = useRef(sidebar)
  const undoIdsRef = useRef<number[]>(undoIds)
  const markAllSnapshotRef = useRef<MarkAllSnapshot | null>(null)
  const offlineMarkAllKeyRef = useRef<string | null>(null)
  const prevPendingRef = useRef(0)
  const sessionGenRef = useRef(0)
  const refreshGenRef = useRef(0)
  const streamQueryRef = useRef<StreamQuery>({
    scope,
    id: scopeId ?? undefined,
    sort,
    window: scope === 'social' && sort === 'shares' ? shareWindow : undefined,
    filter,
    q: query || undefined,
    tag: tag || undefined,
  })
  const refreshRef = useRef<(() => Promise<void>) | null>(null)
  const previousCoverageRef = useRef(previousCoverageByKey)
  const loadingCoverageRef = useRef(new Set<string>())

  itemsRef.current = items
  articlesRef.current = articles
  sidebarRef.current = sidebar
  undoIdsRef.current = undoIds
  previousCoverageRef.current = previousCoverageByKey
  scopeRef.current = scope
  filterRef.current = filter
  scopeIdRef.current = scopeId
  queryRef.current = query
  streamQueryRef.current = {
    scope,
    id: scopeId ?? undefined,
    sort,
    window: scope === 'social' && sort === 'shares' ? shareWindow : undefined,
    filter,
    q: query || undefined,
    tag: tag || undefined,
  }

  const queueOfflineMutation = useCallback(
    async (input: OfflineMutationInput): Promise<OfflineMutation> => {
      const record = await offlineStore.enqueueMutation(input)
      const queued = await offlineStore.listMutations()
      setPendingSyncCount(queued.length)
      prevPendingRef.current = queued.length
      syncClient.notifyOutboxChanged()
      return record
    },
    [offlineStore, syncClient],
  )

  useEffect(() => {
    void offlineStore.listMutations().then((queued) => {
      setPendingSyncCount(queued.length)
      prevPendingRef.current = queued.length
    })
    void offlineStore.loadSyncMeta().then((meta) => {
      if (meta) {
        setSyncMeta(meta)
      }
    })
  }, [offlineStore])

  useEffect(
    () => offlineStore.onStoryWrite((kept) => {
      setStorageFailed((prev) => (prev.page === !kept ? prev : { ...prev, page: !kept }))
    }),
    [offlineStore],
  )

  const hydrateFromLocalCorpus = useCallback(
    async (
      streamQuery: StreamQuery,
      opts?: { replaceItems?: boolean },
    ): Promise<boolean> => {
      const sessionGen = sessionGenRef.current
      const isCurrentScope = () =>
        streamQuery.scope === scopeRef.current ||
        (streamQuery.scope !== 'tracked' && scopeRef.current !== 'tracked')
      const corpus = await offlineStore.loadCorpus()
      if (sessionGen !== sessionGenRef.current || !isCurrentScope()) return false
      setPendingSyncCount(corpus.outbox.length)
      prevPendingRef.current = corpus.outbox.length
      if (corpus.syncMeta) {
        setSyncMeta(corpus.syncMeta)
      }

      const hasCorpus = corpus.articles.length > 0 || corpus.clusters.length > 0
      const cacheKey = streamCacheKey(streamQuery)
      const corpusHasSocial = corpus.articles.some(isSocialArticle)
      const useLocalSocial =
        streamQuery.scope !== 'social' ||
        corpusHasSocial ||
        !(await offlineStore.loadStream(cacheKey))
      if (sessionGen !== sessionGenRef.current || !isCurrentScope()) return false
      if (hasCorpus && useLocalSocial && !streamQuery.tag && streamQuery.scope !== 'tracked') {
        const local = queryLocalStream(corpus, { ...streamQuery, limit: 250 })
        if (local.sidebar) {
          setSidebar(local.sidebar)
        }
        setArticles((prev) => mergeArticlesCache(prev, local.articles))
        if (opts?.replaceItems !== false) {
          const existingVoices = new Map(
            itemsRef.current.filter((it) => it.voices).map((it) => [`${it.kind}:${it.id}`, it.voices]),
          )
          const merged = existingVoices.size > 0
            ? local.page.items.map((it) => (it.voices ? it : { ...it, voices: existingVoices.get(`${it.kind}:${it.id}`) }))
            : local.page.items
          itemsRef.current = merged
          setItems(merged)
        }
        return true
      }

      const [cachedSidebar, cachedPage] = await Promise.all([
        offlineStore.loadSidebar(),
        offlineStore.loadStream(cacheKey),
      ])
      if (sessionGen !== sessionGenRef.current || !isCurrentScope()) return false
      let served = false
      if (cachedSidebar) {
        setSidebar(applyQueuedMutationsToSidebar(cachedSidebar, corpus.outbox))
        served = true
      }
      if (cachedPage && opts?.replaceItems !== false) {
        const reconciled = applyQueuedMutationsToItems(cachedPage.items, corpus.outbox)
        itemsRef.current = reconciled
        setItems(reconciled)
        served = true
      }
      return streamQuery.tag || streamQuery.scope === 'tracked' ? Boolean(cachedPage) : served
    },
    [offlineStore],
  )

  useEffect(() => {
    const unsubscribe = syncClient.subscribe((status) => {
      const sessionGen = sessionGenRef.current
      setSyncing(status.phase === 'syncing')
      setSyncPhase(status.phase)
      const previousPending = prevPendingRef.current
      prevPendingRef.current = status.pendingOutbox
      setPendingSyncCount(status.pendingOutbox)
      if (status.syncMeta !== null || status.storageFailed || (status.dataChanged && status.phase === 'idle')) {
        setSyncMeta(status.syncMeta)
      }
      if (status.storageFailed) {
        setStorageFailed((prev) => ({ ...prev, sync: true }))
      } else if (status.storageFailed === false) {
        setStorageFailed({ page: false, sync: false })
      }

      if (status.authExpired) {
        setAuth((prev) =>
          prev && prev.auth_enabled ? { ...prev, authenticated: false } : prev,
        )
        setToast({ message: 'Sign in to sync your offline changes' })
        return
      }

      if (status.phase === 'offline') {
        setIsOffline(true)
        return
      }

      if (status.phase === 'idle' && !isBrowserOffline()) {
        setIsOffline(false)
      }

      if (status.dataChanged) {
        const flushedAll = previousPending > 0 && status.pendingOutbox === 0
        if (flushedAll) {
          setToast({
            message: `Synced ${previousPending} offline ${
              previousPending === 1 ? 'change' : 'changes'
            }`,
          })
        }
        void hydrateFromLocalCorpus(streamQueryRef.current, {
          replaceItems: itemsRef.current.length === 0 || isBrowserOffline(),
        }).then(() => {
          if (sessionGen !== sessionGenRef.current) {
            return
          }
          if (flushedAll && !isBrowserOffline()) {
            void refreshRef.current?.()
          }
        })
      }
    })
    return () => {
      unsubscribe()
      syncClient.stop()
    }
  }, [syncClient, hydrateFromLocalCorpus])

  const captureSnapshot = useCallback(
    (): StoreSnapshot => ({
      items: itemsRef.current,
      articles: articlesRef.current,
      sidebar: sidebarRef.current,
    }),
    [],
  )

  const restoreSnapshot = useCallback((snapshot: StoreSnapshot) => {
    itemsRef.current = snapshot.items
    setItems(snapshot.items)
    setArticles(snapshot.articles)
    setSidebar(snapshot.sidebar)
  }, [])

  const showToast = useCallback((nextToast: ReaderToast) => {
    setToast(nextToast)
  }, [])

  const dismissToast = useCallback(() => {
    setToast(null)
  }, [])

  const clearError = useCallback(() => {
    setError(null)
  }, [])

  useEffect(() => {
    if (isAuthenticated) {
      syncClient.start()
      return
    }
    syncClient.stop()
  }, [isAuthenticated, syncClient])

  const {
    edition,
    setEdition,
    editionRef,
    editionList,
    selectedEditionId,
    editionLoading,
    editionGenerating,
    aiEnabled,
    applyLatestEdition,
    selectEdition,
    refreshEdition,
    resetEditions,
  } = useEditionsSlice({ offlineStore, isAuthenticated, setError })

  const loadPreviousCoverage = useCallback(
    async (kind: CoverageKind, id: number, refresh = false) => {
      const key = coverageCacheKey(kind, id)
      if (loadingCoverageRef.current.has(key)) {
        return
      }
      if (!refresh && previousCoverageRef.current[key]) {
        return
      }

      loadingCoverageRef.current.add(key)
      setLoadingCoverageKeys((prev) => ({ ...prev, [key]: true }))
      setCoverageErrorsByKey((prev) => {
        if (!(key in prev)) {
          return prev
        }
        const next = { ...prev }
        delete next[key]
        return next
      })

      try {
        if (!refresh) {
          const cached = await offlineStore.loadPreviousCoverage(key)
          if (cached) {
            previousCoverageRef.current = {
              ...previousCoverageRef.current,
              [key]: cached,
            }
            setPreviousCoverageByKey((prev) => ({ ...prev, [key]: cached }))
            return
          }
        }
        const coverage =
          kind === 'cluster'
            ? await apiClient.getClusterPreviousCoverage(id, refresh)
            : await apiClient.getArticlePreviousCoverage(id, refresh)
        previousCoverageRef.current = {
          ...previousCoverageRef.current,
          [key]: coverage,
        }
        setPreviousCoverageByKey((prev) => ({ ...prev, [key]: coverage }))
        void offlineStore.savePreviousCoverage(key, coverage)
      } catch (err) {
        const cached = refresh
          ? null
          : await offlineStore.loadPreviousCoverage(key)
        if (cached) {
          previousCoverageRef.current = {
            ...previousCoverageRef.current,
            [key]: cached,
          }
          setPreviousCoverageByKey((prev) => ({ ...prev, [key]: cached }))
          return
        }
        setCoverageErrorsByKey((prev) => ({
          ...prev,
          [key]: describeError(err, 'load previous coverage'),
        }))
      } finally {
        loadingCoverageRef.current.delete(key)
        setLoadingCoverageKeys((prev) => {
          if (!(key in prev)) {
            return prev
          }
          const next = { ...prev }
          delete next[key]
          return next
        })
      }
    },
    [offlineStore],
  )

  const stream: StreamAccess = {
    itemsRef,
    articlesRef,
    sidebarRef,
    setItems,
    setArticles,
    setSidebar,
    captureSnapshot,
    restoreSnapshot,
  }
  const {
    loadStoryVoices,
    muteSocialAccount,
    unmuteSocialAccount,
    forgetVisibleMutes,
    resetSocial,
  } = useSocialSlice({ stream, setError, refreshRef })

  const clearLocalSession = useCallback(async () => {
    sessionGenRef.current += 1
    refreshGenRef.current += 1
    prevPendingRef.current = 0
    try {
      await syncClient.clearLocalData()
    } catch {
      // Best-effort local storage wipe; always continue clearing in-memory state.
    } finally {
      setPendingSyncCount(0)
      setSyncMeta(null)
      setToast(null)
      setItems([])
      setTagState('')
      setArticles({})
      setSidebar(null)
      previousCoverageRef.current = {}
      loadingCoverageRef.current.clear()
      resetSocial()
      resetEditions()
      setPreviousCoverageByKey({})
      setLoadingCoverageKeys({})
      setCoverageErrorsByKey({})
    }
  }, [syncClient, resetSocial, resetEditions])

  clearLocalSessionRef.current = clearLocalSession

  const selectScope = useCallback(
    (nextScope: StreamScope, nextScopeId: number | null = null, nextTag = '', view?: ViewOptions) => {
      const previousScope = scopeRef.current
      const nextFilter = view?.filter ?? (nextTag ? 'all' : defaultFilterForScope(nextScope))
      const newTag = Boolean(nextTag) && nextTag !== streamQueryRef.current.tag
      if (newTag || (nextScope !== previousScope && (nextScope === 'tracked' || previousScope === 'tracked'))) {
        refreshGenRef.current++
        itemsRef.current = []
        setItems([])
        cursorRef.current = null
        setHasMore(false)
        setLoading(true)
      }
      scopeRef.current = nextScope
      scopeIdRef.current = nextScopeId
      filterRef.current = nextFilter
      setScopeState(nextScope)
      setScopeIdState(nextScopeId)
      setTagState(nextTag)
      setFilterState(nextFilter)
      const leavingSaved = streamQueryRef.current.scope === 'saved' &&
        (nextScope === 'all' || nextScope === 'topic' || nextScope === 'social')
      const sortBeforeView = sortBeforeViewRef.current
      if (view) {
        const { scope: from, sort: current = 'ranked' } = streamQueryRef.current
        // Saved, Tracked and Most shared bring an order that belongs only there.
        sortBeforeViewRef.current = sortBeforeView ??
          (from === 'saved' || from === 'tracked' || current === 'shares' ? 'ranked' : current)
        setSortState(view.sort)
        return
      }
      sortBeforeViewRef.current = null
      setSortState((prev) => {
        const base = sortBeforeView ?? prev
        if (nextScope === 'saved' || nextScope === 'tracked') return 'chrono'
        if (base === 'shares' && nextScope !== 'social') return 'ranked'
        return leavingSaved && !sortBeforeView ? 'ranked' : base
      })
    },
    [],
  )

  const setSort = useCallback((nextSort: StreamSort) => {
    sortBeforeViewRef.current = null
    setSortState(nextSort)
  }, [])

  const setShareWindow = useCallback((nextWindow: ShareWindow) => {
    setShareWindowState(nextWindow)
  }, [])

  const toggleSort = useCallback(() => {
    sortBeforeViewRef.current = null
    setSortState((prev) => (prev === 'ranked' ? 'chrono' : 'ranked'))
  }, [])

  const setFilter = useCallback((nextFilter: StreamFilter) => {
    filterRef.current = nextFilter
    setFilterState(nextFilter)
  }, [])

  const toggleFilter = useCallback(() => {
    const nextFilter = filterRef.current === 'unread' ? 'all' : 'unread'
    filterRef.current = nextFilter
    setFilterState(nextFilter)
  }, [])

  const setQuery = useCallback((nextQuery: string) => {
    queryRef.current = nextQuery
    setQueryState(nextQuery)
  }, [])

  const setTag = useCallback((nextTag: string) => {
    if (tag === nextTag) return
    refreshGenRef.current += 1
    cursorRef.current = null
    itemsRef.current = []
    setItems([])
    setTagState(nextTag)
    if (sortBeforeViewRef.current) {
      setSortState(scopeRef.current === 'saved' ? 'chrono' : sortBeforeViewRef.current)
      sortBeforeViewRef.current = null
    }
  }, [tag])

  const refreshSidebar = useCallback(async () => {
    try {
      const fresh = await apiClient.getSidebar()
      setSidebar(fresh)
      setIsOffline(false)
      void offlineStore.saveSidebar(fresh)
    } catch (err) {
      const cached = await offlineStore.loadSidebar()
      if (cached && !(err instanceof ApiError)) {
        setSidebar(cached)
        setIsOffline(true)
        return
      }
      setError(describeError(err, 'refresh the sidebar'))
    }
  }, [offlineStore])

  const refresh = useCallback(async () => {
    if (scope === 'tracked' && scopeRef.current !== scope) return
    const refreshGen = ++refreshGenRef.current
    const gen = sessionGenRef.current
    // A new stream refresh abandons any in-flight loadMore and drops any
    // previous-scope cursor so infinite scroll cannot fetch with a stale token.
    cursorRef.current = null
    setHasMore(false)
    loadingMoreRef.current = false
    setLoadingMore(false)
    setError(null)
    setLoadMoreError(null)
    const streamQuery: StreamQuery = {
      scope,
      id: scopeId ?? undefined,
      sort,
      window: scope === 'social' && sort === 'shares' ? shareWindow : undefined,
      filter,
      q: query || undefined,
      tag: tag || undefined,
    }
    const cacheKey = streamCacheKey(streamQuery)
    const isFrontpage = scope === 'frontpage'

    if (isBrowserOffline()) {
      await hydrateFromLocalCorpus(streamQuery, { replaceItems: true })
      if (refreshGen !== refreshGenRef.current || gen !== sessionGenRef.current) {
        return
      }
      setIsOffline(true)
      cursorRef.current = null
      setHasMore(false)
      setLoading(false)
      return
    }

    // Hydrate instantly from the local IndexedDB corpus before hitting the network
    // so switching scopes, sorts, or cold-booting renders without a spinner.
    const hydratedLocally = await hydrateFromLocalCorpus(streamQuery, {
      replaceItems: true,
    })
    if (refreshGen !== refreshGenRef.current || gen !== sessionGenRef.current) {
      return
    }
    if (!hydratedLocally) {
      setLoading(true)
    }

    const [sidebarResult, streamResult, editionResult] = await Promise.allSettled([
      apiClient.getSidebar(),
      isFrontpage ? Promise.resolve(null) : apiClient.getStream(streamQuery),
      isFrontpage ? apiClient.getLatestEdition() : Promise.resolve(null),
    ])
    if (refreshGen !== refreshGenRef.current || gen !== sessionGenRef.current) {
      return
    }
    const queued = await offlineStore.listMutations()
    if (refreshGen !== refreshGenRef.current || gen !== sessionGenRef.current) {
      return
    }
    if (sidebarResult.status === 'fulfilled') {
      setSidebar(applyQueuedMutationsToSidebar(sidebarResult.value, queued))
      void offlineStore.saveSidebar(sidebarResult.value)
    }
    if (editionResult.status === 'fulfilled' && editionResult.value !== null) {
      applyLatestEdition(editionResult.value)
    }
    if (streamResult.status === 'fulfilled' && streamResult.value !== null) {
      const reconciled = applyQueuedMutationsToItems(streamResult.value.items, queued)
      forgetVisibleMutes(reconciled)
      itemsRef.current = reconciled
      setItems(reconciled)
      cursorRef.current = streamResult.value.next_cursor ?? null
      setHasMore(streamResult.value.has_more)
      setIsOffline(false)
      void offlineStore.saveStream(cacheKey, streamResult.value)
    }
    const failure =
      streamResult.status === 'rejected'
        ? streamResult.reason
        : sidebarResult.status === 'rejected'
          ? sidebarResult.reason
          : null
    if (failure !== null) {
      if (!(failure instanceof ApiError)) {
        const servedFromCache =
          hydratedLocally ||
          (await hydrateFromLocalCorpus(streamQuery, { replaceItems: true }))
        if (refreshGen !== refreshGenRef.current || gen !== sessionGenRef.current) {
          return
        }
        if (servedFromCache) {
          cursorRef.current = null
          setHasMore(false)
          setIsOffline(true)
          setLoading(false)
          return
        }
      }
      setError(describeError(failure, 'load the stream'))
    }
    setLoading(false)
  }, [
    scope,
    scopeId,
    sort,
    shareWindow,
    filter,
    query,
    tag,
    offlineStore,
    hydrateFromLocalCorpus,
    applyLatestEdition,
    forgetVisibleMutes,
  ])

  refreshRef.current = refresh

  const syncNow = useCallback(async () => {
    const sessionGen = sessionGenRef.current
    await syncClient.syncNow()
    if (
      sessionGen !== sessionGenRef.current ||
      syncClient.getStatus().authExpired
    ) {
      return
    }
    if (!isBrowserOffline()) {
      setIsOffline(false)
      await refresh()
    }
  }, [syncClient, refresh])

  useEffect(() => {
    if (typeof window === 'undefined') return
    const handleOffline = () => {
      setIsOffline(true)
    }
    const handleOnline = () => {
      setIsOffline(false)
    }
    window.addEventListener('offline', handleOffline)
    window.addEventListener('online', handleOnline)
    return () => {
      window.removeEventListener('offline', handleOffline)
      window.removeEventListener('online', handleOnline)
    }
  }, [])

  useEffect(() => {
    setLoadMoreError(null)
  }, [scope, scopeId, sort, filter, query])

  const loadMore = useCallback(async () => {
    const cursor = cursorRef.current
    if (scope === 'frontpage' || !cursor || !hasMore || loadingMoreRef.current) {
      return
    }
    if (isBrowserOffline()) {
      setIsOffline(true)
      return
    }
    const sessionGen = sessionGenRef.current
    const refreshGen = refreshGenRef.current
    const isStale = () =>
      sessionGen !== sessionGenRef.current || refreshGen !== refreshGenRef.current
    loadingMoreRef.current = true
    setLoadingMore(true)
    setLoadMoreError(null)
    setError(null)
    try {
      const page = await apiClient.getStream({
        scope,
        id: scopeId ?? undefined,
        sort,
        window: scope === 'social' && sort === 'shares' ? shareWindow : undefined,
        filter,
        q: query || undefined,
        tag: tag || undefined,
        cursor,
      })
      if (isStale()) {
        return
      }
      const queued = await offlineStore.listMutations()
      if (isStale()) {
        return
      }
      const incoming = applyQueuedMutationsToItems(page.items, queued)
      setItems((prev) => {
        const seen = new Set(prev.map((item) => `${item.kind}:${item.id}`))
        const unique = incoming.filter(
          (item) => !seen.has(`${item.kind}:${item.id}`),
        )
        return unique.length === 0 ? prev : [...prev, ...unique]
      })
      cursorRef.current = page.next_cursor ?? null
      setHasMore(page.has_more)
    } catch (err) {
      if (isStale()) {
        return
      }
      const message = describeError(err, 'load more items')
      setLoadMoreError(message)
      if (err instanceof ApiError && err.status === 410) {
        // This cursor cannot be retried. Keep the loaded stories until the
        // reader chooses to refresh the same scope and filter.
        cursorRef.current = null
        setHasMore(false)
      } else {
        setError(message)
      }
    } finally {
      if (!isStale()) {
        loadingMoreRef.current = false
        setLoadingMore(false)
      }
    }
  }, [scope, scopeId, sort, shareWindow, filter, query, tag, hasMore, offlineStore])

  const prefetchArticles = useCallback(async (fromIndex: number, count = 3) => {
    if (isBrowserOffline()) {
      return
    }
    const targets = itemsRef.current.slice(fromIndex, fromIndex + count)
    const cachedIds = new Set(Object.keys(articlesRef.current).map(Number))
    const ids: number[] = []
    for (const item of targets) {
      const candidates =
        item.kind === 'cluster' ? item.articles.map((article) => article.id) : [item.id]
      for (const id of candidates) {
        if (cachedIds.has(id) || ids.includes(id)) {
          continue
        }
        ids.push(id)
      }
    }
    if (ids.length === 0) {
      return
    }
    const results = await Promise.allSettled(ids.map((id) => apiClient.getArticle(id)))
    const loaded: Article[] = []
    setArticles((prev) => {
      let next = prev
      for (const result of results) {
        if (result.status !== 'fulfilled') {
          continue
        }
        loaded.push(result.value)
        if (next === prev) {
          next = { ...prev }
        }
        next[result.value.id] = result.value
      }
      return next
    })
    if (loaded.length > 0) {
      void offlineStore.saveArticles(loaded)
    }
  }, [offlineStore])

  const patchStory = useCallback(
    (story: Pick<StreamItem, 'kind' | 'id'>, patch: StoryPatch) => {
      setItems((prev) => prev.map((item) =>
        item.kind === story.kind && item.id === story.id ? { ...item, ...patch } : item))
    },
    [],
  )

  const getCachedArticle = useCallback(
    (articleId: number): Article | undefined => articles[articleId],
    [articles],
  )

  const loadArticle = useCallback(
    async (articleId: number): Promise<void> => {
      if (articlesRef.current[articleId]) {
        return
      }
      setError(null)
      if (isBrowserOffline()) {
        const [cached, queued] = await Promise.all([
          offlineStore.loadArticle(articleId),
          offlineStore.listMutations(),
        ])
        if (cached) {
          const reconciled = applyQueuedMutationsToArticle(cached, queued)
          setArticles((prev) =>
            prev[reconciled.id] ? prev : { ...prev, [reconciled.id]: reconciled },
          )
          return
        }
      }
      try {
        const article = await apiClient.getArticle(articleId)
        setArticles((prev) =>
          prev[article.id] ? prev : { ...prev, [article.id]: article },
        )
        void offlineStore.saveArticles([article])
      } catch (err) {
        const [cached, queued] = await Promise.all([
          offlineStore.loadArticle(articleId),
          offlineStore.listMutations(),
        ])
        if (cached && !(err instanceof ApiError)) {
          const reconciled = applyQueuedMutationsToArticle(cached, queued)
          setArticles((prev) =>
            prev[reconciled.id] ? prev : { ...prev, [reconciled.id]: reconciled },
          )
          setIsOffline(true)
          return
        }
        setError(describeError(err, 'load the article'))
      }
    },
    [offlineStore],
  )

  const applyFeedbackState = useCallback(
    (
      targetType: 'article' | 'cluster' | 'topic',
      targetId: number,
      value: -1 | 0 | 1,
      isDimmed: boolean,
    ) => {
      if (targetType === 'cluster') {
        setItems((prev) =>
          prev.map((item) =>
            item.kind === 'cluster' && item.id === targetId
              ? withFeedback(item, value, isDimmed)
              : item,
          ),
        )
        return
      }
      if (targetType === 'article') {
        setArticles((prev) => {
          const article = prev[targetId]
          if (!article) {
            return prev
          }
          return { ...prev, [targetId]: withFeedback(article, value, isDimmed) }
        })
        setItems((prev) =>
          prev.map((item) => {
            if (item.kind === 'article' && item.id === targetId) {
              return withFeedback(item, value, isDimmed)
            }
            if (!item.articles.some((article) => article.id === targetId)) {
              return item
            }
            return {
              ...item,
              articles: item.articles.map((article) =>
                article.id === targetId
                  ? withFeedback(article, value, isDimmed)
                  : article,
              ),
            }
          }),
        )
        return
      }
      setSidebar((prev) =>
        prev
          ? {
              ...prev,
              topics: prev.topics.map((topic) =>
                topic.id === targetId
                  ? withFeedback(topic, value, isDimmed)
                  : topic,
              ),
            }
          : prev,
      )
    },
    [],
  )

  const setFeedback = useCallback(
    async (
      targetType: 'article' | 'cluster' | 'topic',
      targetId: number,
      value: -1 | 0 | 1,
    ) => {
      const snapshot = captureSnapshot()
      setError(null)
      applyFeedbackState(targetType, targetId, value, value === -1)
      if (isBrowserOffline()) {
        setIsOffline(true)
        await queueOfflineMutation({
          kind: 'feedback',
          targetType,
          targetId,
          value,
        })
        return
      }
      try {
        const response = await apiClient.setFeedback(targetType, targetId, value)
        applyFeedbackState(
          response.target_type,
          response.target_id,
          response.value,
          response.is_dimmed,
        )
      } catch (err) {
        restoreSnapshot(snapshot)
        setError(describeError(err, 'update feedback'))
      }
    },
    [applyFeedbackState, captureSnapshot, queueOfflineMutation, restoreSnapshot],
  )

  const reconcileArticleRead = useCallback(
    (articleId: number, result: ReadStateResult) => {
      const isRead = result.is_read
      const affected = result.affected_article_ids
      setArticles((prev) => {
        let next = applyArticlesRead(prev, [articleId], isRead)
        if (affected && affected.length > 0) {
          next = applyArticlesRead(next, affected, isRead)
        }
        return next
      })
      setItems((prev) =>
        prev.map((item) => {
          const direct = item.kind === 'article' && item.id === articleId
          const member = item.articles.some((article) => article.id === articleId)
          if (!direct && !member) {
            return item
          }
          const articlesNext = item.articles.map((article) =>
            article.id === articleId || affected?.includes(article.id)
              ? { ...article, is_read: isRead }
              : article,
          )
          const itemRead = direct
            ? isRead
            : articlesNext.length > 0 && articlesNext.every((article) => article.is_read)
          return { ...item, is_read: itemRead, articles: articlesNext }
        }),
      )
    },
    [],
  )

  const toggleArticleRead = useCallback(
    async (articleId: number, isRead?: boolean) => {
      const snapshot = captureSnapshot()
      const directItem = itemsRef.current.find(
        (item) => item.kind === 'article' && item.id === articleId,
      )
      const clusterItem = directItem
        ? undefined
        : itemsRef.current.find(
            (item) =>
              item.kind === 'cluster' &&
              item.articles.some((article) => article.id === articleId),
          )
      const cached = articlesRef.current[articleId]
      if (!directItem && !clusterItem && !cached) {
        return
      }
      const memberArticle = clusterItem?.articles.find(
        (article) => article.id === articleId,
      )
      const currentRead =
        directItem?.is_read ?? memberArticle?.is_read ?? cached?.is_read ?? false
      const nextRead = isRead ?? !currentRead
      if (currentRead === nextRead) {
        return
      }
      setError(null)
      setArticles((prev) => applyArticlesRead(prev, [articleId], nextRead))
      if (directItem) {
        setItems((prev) =>
          prev.map((item) =>
            item.kind === 'article' && item.id === articleId
              ? withItemRead(item, nextRead)
              : item,
          ),
        )
        setSidebar((prev) =>
          directItem.is_read === nextRead
            ? prev
            : adjustSidebarReadCounts(prev, directItem, nextRead, undefined, undefined, {
                articlesCache: articlesRef.current,
                activeScope: scopeRef.current,
                activeScopeId: scopeIdRef.current,
              }),
        )
      } else if (clusterItem) {
        setItems((prev) =>
          prev.map((item) => {
            if (item.kind !== 'cluster' || item.id !== clusterItem.id) {
              return item
            }
            const members = item.articles.map((article) =>
              article.id === articleId
                ? { ...article, is_read: nextRead }
                : article,
            )
            const clusterRead =
              members.length > 0 && members.every((article) => article.is_read)
            return { ...item, is_read: clusterRead, articles: members }
          }),
        )
        setSidebar((prev) => {
          if (clusterItem.is_read === nextRead) {
            return prev
          }
          const updatedMembers = clusterItem.articles.map((article) =>
            article.id === articleId
              ? { ...article, is_read: nextRead }
              : article,
          )
          const clusterRead =
            updatedMembers.length > 0 &&
            updatedMembers.every((article) => article.is_read)
          if (clusterRead !== clusterItem.is_read) {
            return adjustSidebarReadCounts(
              prev,
              clusterItem,
              clusterRead,
              memberArticle?.feed_id,
              clusterRead ? undefined : (memberArticle?.is_saved ? 1 : 0),
              {
                articlesCache: articlesRef.current,
                activeScope: scopeRef.current,
                activeScopeId: scopeIdRef.current,
                memberArticleId: memberArticle?.id,
                memberSocialPlatforms: memberArticle?.social_link_platforms,
              },
            )
          }
          return memberArticle?.is_saved
            ? adjustSavedCounts(prev, nextRead ? -1 : 1, 0)
            : prev
        })
      }
      if (isBrowserOffline()) {
        setIsOffline(true)
        await queueOfflineMutation({
          kind: 'article_read',
          articleId,
          isRead: nextRead,
        })
        return
      }
      try {
        reconcileArticleRead(articleId, await apiClient.setArticleRead(articleId, nextRead))
      } catch (err) {
        restoreSnapshot(snapshot)
        setError(describeError(err, 'update read state'))
      }
    },
    [captureSnapshot, queueOfflineMutation, reconcileArticleRead, restoreSnapshot],
  )

  const toggleClusterRead = useCallback(
    async (clusterId: number, opts?: { item?: StreamItem; isRead?: boolean }) => {
      const snapshot = captureSnapshot()
      const target =
        opts?.item && opts.item.kind === 'cluster' && opts.item.id === clusterId
          ? opts.item
          : itemsRef.current.find(
              (item) => item.kind === 'cluster' && item.id === clusterId,
            )
      if (!target) {
        return
      }
      const nextRead = opts?.isRead ?? !target.is_read
      if (nextRead === target.is_read) {
        return
      }
      setError(null)
      const memberIds = target.articles.map((article) => article.id)
      setItems((prev) =>
        prev.map((item) =>
          item.kind === 'cluster' && item.id === clusterId
            ? withItemRead(item, nextRead)
            : item,
        ),
      )
      setArticles((prev) => applyArticlesRead(prev, memberIds, nextRead))
      setSidebar((prev) =>
        adjustSidebarReadCounts(prev, target, nextRead, undefined, undefined, {
          articlesCache: articlesRef.current,
          activeScope: scopeRef.current,
          activeScopeId: scopeIdRef.current,
        }),
      )
      if (isBrowserOffline()) {
        setIsOffline(true)
        await queueOfflineMutation({
          kind: 'cluster_read',
          clusterId,
          isRead: nextRead,
        })
        return
      }
      try {
        const result = await apiClient.setClusterRead(clusterId, nextRead)
        if (result.is_read !== nextRead) {
          setItems((prev) =>
            prev.map((item) =>
              item.kind === 'cluster' && item.id === clusterId
                ? withItemRead(item, result.is_read)
                : item,
            ),
          )
          setArticles((prev) =>
            applyArticlesRead(
              prev,
              result.affected_article_ids ?? memberIds,
              result.is_read,
            ),
          )
        }
      } catch (err) {
        restoreSnapshot(snapshot)
        setError(describeError(err, 'update read state'))
      }
    },
    [captureSnapshot, queueOfflineMutation, restoreSnapshot],
  )

  const { toggleSave, saveUrl, updateSavedMeta, refetchSaved, deleteSaved } = useSavedSlice({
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
  })

  const restoreMarkSnapshotState = useCallback((snapshot: MarkAllSnapshot) => {
    const itemFlags = new Map(
      snapshot.items.map((entry) => [`${entry.kind}:${entry.id}`, entry.is_read]),
    )
    const articleFlags = new Map(
      snapshot.articles.map((entry) => [entry.id, entry.is_read]),
    )
    setItems((prev) =>
      prev.map((item) => {
        const flag = itemFlags.get(`${item.kind}:${item.id}`)
        return flag === undefined ? item : withItemRead(item, flag)
      }),
    )
    setArticles((prev) => {
      let next = prev
      for (const [id, flag] of articleFlags) {
        const article = next[id]
        if (!article || article.is_read === flag) {
          continue
        }
        if (next === prev) {
          next = { ...prev }
        }
        next[id] = { ...article, is_read: flag }
      }
      return next
    })
    if (snapshot.sidebar) {
      setSidebar(snapshot.sidebar)
    }
  }, [])

  const captureMarkSnapshot = useCallback(
    (): MarkAllSnapshot => ({
      items: itemsRef.current.map((item) => ({
        kind: item.kind,
        id: item.id,
        is_read: item.is_read,
      })),
      articles: Object.values(articlesRef.current).map((article) => ({
        id: article.id,
        is_read: article.is_read,
      })),
      sidebar: sidebarRef.current,
    }),
    [],
  )

  const finishUndoMarkAll = useCallback((): void => {
    markAllSnapshotRef.current = null
    undoIdsRef.current = []
    setUndoIds([])
    setToast(null)
  }, [])

  const undoMarkAllRead = useCallback(async () => {
    const ids = undoIdsRef.current
    const offlineKey = offlineMarkAllKeyRef.current
    const snapshot = markAllSnapshotRef.current
    if (ids.length === 0 && !offlineKey) {
      return
    }
    setError(null)

    if (offlineKey) {
      const pending = await offlineStore.listMutations()
      if (pending.some((m) => m.key === offlineKey)) {
        await offlineStore.removeMutation(offlineKey)
        const remaining = await offlineStore.listMutations()
        setPendingSyncCount(remaining.length)
        prevPendingRef.current = remaining.length
        if (snapshot) {
          restoreMarkSnapshotState(snapshot)
        }
        offlineMarkAllKeyRef.current = null
        finishUndoMarkAll()
        return
      }
      offlineMarkAllKeyRef.current = null
    }

    if (isBrowserOffline()) {
      const pending = await offlineStore.listMutations()
      const idSet = new Set(ids)
      const queued = pending.filter(
        (mutation) =>
          mutation.kind === 'article_read' &&
          mutation.isRead &&
          idSet.has(mutation.articleId),
      )
      if (queued.length > 0) {
        await Promise.all(
          queued.map((mutation) => offlineStore.removeMutation(mutation.key)),
        )
        const remaining = await offlineStore.listMutations()
        setPendingSyncCount(remaining.length)
        prevPendingRef.current = remaining.length
        if (snapshot) {
          restoreMarkSnapshotState(snapshot)
        }
        finishUndoMarkAll()
        return
      }
    }

    try {
      await apiClient.setArticlesRead(ids, false)
      if (snapshot) {
        restoreMarkSnapshotState(snapshot)
      }
      finishUndoMarkAll()
      await refreshSidebar()
    } catch (err) {
      setError(describeError(err, 'undo mark all as read'))
    }
  }, [finishUndoMarkAll, offlineStore, refreshSidebar, restoreMarkSnapshotState])

  const markLoadedRead = useCallback(async () => {
    const snapshotSidebar = sidebarRef.current
    const snapshotItems = itemsRef.current
    const snapshotArticles = articlesRef.current
    const wasUnread = snapshotItems.filter((item) => !item.is_read)
    const loadedArticleIds = [
      ...new Set(
        snapshotItems.flatMap((item) =>
          (item.kind === 'cluster' ? item.articles : [item])
            .filter((article) => !article.is_read)
            .map((article) => article.id),
        ),
      ),
    ]
    if (loadedArticleIds.length === 0) {
      setToast({ message: 'No loaded unread items' })
      return
    }

    const markSnapshot = captureMarkSnapshot()
    setError(null)
    let nextSidebar = snapshotSidebar
    for (const item of wasUnread) {
      nextSidebar = adjustSidebarReadCounts(nextSidebar, item, true, undefined, undefined, {
        articlesCache: articlesRef.current,
        activeScope: scopeRef.current,
        activeScopeId: scopeIdRef.current,
      })
    }
    setItems(snapshotItems.map((item) => withItemRead(item, true)))
    setArticles((prev) => applyArticlesRead(prev, loadedArticleIds, true))
    setSidebar(nextSidebar)
    offlineMarkAllKeyRef.current = null
    markAllSnapshotRef.current = markSnapshot
    undoIdsRef.current = loadedArticleIds
    setUndoIds(loadedArticleIds)
    const markedLabel = `Marked ${wasUnread.length} loaded ${wasUnread.length === 1 ? 'item' : 'items'} read`

    if (isBrowserOffline()) {
      setIsOffline(true)
      for (const articleId of loadedArticleIds) {
        await queueOfflineMutation({
          kind: 'article_read',
          articleId,
          isRead: true,
        })
      }
      setToast({ message: `${markedLabel} (will sync when online)`, undo: undoMarkAllRead })
      return
    }

    try {
      await apiClient.setArticlesRead(loadedArticleIds, true)
      setToast({ message: markedLabel, undo: undoMarkAllRead })
      await refreshSidebar()
    } catch (err) {
      restoreSnapshot({
        items: snapshotItems,
        articles: snapshotArticles,
        sidebar: snapshotSidebar,
      })
      markAllSnapshotRef.current = null
      undoIdsRef.current = []
      setUndoIds([])
      setError(describeError(err, 'mark loaded items read'))
    }
  }, [
    captureMarkSnapshot,
    queueOfflineMutation,
    refreshSidebar,
    restoreSnapshot,
    undoMarkAllRead,
  ])

  const markAllRead = useCallback(async () => {
    if (scope === 'saved' || scope === 'tracked') {
      return
    }
    const snapshotSidebar = sidebarRef.current
    const snapshotItems = itemsRef.current
    const snapshotArticles = articlesRef.current
    const wasUnread = snapshotItems.filter((item) => !item.is_read)
    const markSnapshot = captureMarkSnapshot()
    setError(null)
    setItems(snapshotItems.map((item) => withItemRead(item, true)))
    setArticles((prev) =>
      applyArticlesRead(
        prev,
        Object.values(prev).map((article) => article.id),
        true,
      ),
    )
    setSidebar(zeroScopeUnread(snapshotSidebar, scope, scopeId))
    setUnreadBeforeMarkAll(snapshotSidebar?.all_unread ?? wasUnread.length)
    const beforeTimestamp = new Date().toISOString()

    if (isBrowserOffline()) {
      const affectedIds: number[] = []
      const seen = new Set<number>()
      for (const item of wasUnread) {
        if (item.kind === 'cluster') {
          for (const member of item.articles) {
            if (!member.is_read && !seen.has(member.id)) {
              seen.add(member.id)
              affectedIds.push(member.id)
            }
          }
        } else if (!seen.has(item.id)) {
          seen.add(item.id)
          affectedIds.push(item.id)
        }
      }
      setIsOffline(true)
      // Offline replay intentionally keeps beforeTimestamp so articles
      // published while offline are not wiped out on reconnect.
      const record = await queueOfflineMutation({
        kind: 'mark_all_read',
        scope,
        scopeId,
        beforeTimestamp,
        articleIds: affectedIds,
      })
      offlineMarkAllKeyRef.current = record.key
      markAllSnapshotRef.current = markSnapshot
      undoIdsRef.current = affectedIds
      setUndoIds(affectedIds)
      const markedCount = wasUnread.length
      setToast({
        message: `Marked ${markedCount} ${markedCount === 1 ? 'article' : 'articles'} read (will sync when online)`,
        undo: undoMarkAllRead,
      })
      return
    }

    try {
      const result = await apiClient.markAllRead({
        scope,
        id: scopeId,
        before_timestamp: beforeTimestamp,
        all: true,
      })
      const affected = Array.isArray(result.affected_article_ids)
        ? result.affected_article_ids
        : []
      offlineMarkAllKeyRef.current = null
      if (affected.length === 0) {
        markAllSnapshotRef.current = null
        undoIdsRef.current = []
        setUndoIds([])
        setToast({ message: 'No unread articles to mark read' })
      } else {
        markAllSnapshotRef.current = markSnapshot
        undoIdsRef.current = affected
        setUndoIds(affected)
        setToast({
          message: `Marked ${affected.length} ${
            affected.length === 1 ? 'article' : 'articles'
          } read`,
          undo: undoMarkAllRead,
        })
      }
      await refreshSidebar()
    } catch (err) {
      restoreSnapshot({
        items: snapshotItems,
        articles: snapshotArticles,
        sidebar: snapshotSidebar,
      })
      setError(describeError(err, 'mark all as read'))
    }
  }, [
    scope,
    scopeId,
    captureMarkSnapshot,
    queueOfflineMutation,
    refreshSidebar,
    restoreSnapshot,
    undoMarkAllRead,
  ])

  const markTopicRead = useCallback(
    async (topicId: number) => {
      const topic = sidebarRef.current?.topics.find(
        (entry) => entry.id === topicId,
      )
      const topicName = topic?.name ?? 'topic'
      const snapshotSidebar = sidebarRef.current
      const snapshotEdition = editionRef.current
      const beforeTimestamp = new Date().toISOString()
      setError(null)
      setSidebar((prev) =>
        prev
          ? {
              ...prev,
              topics: prev.topics.map((entry) =>
                entry.id === topicId
                  ? { ...entry, unread_count: 0 }
                  : entry,
              ),
            }
          : prev,
      )
      setEdition((prev) =>
        prev
          ? {
              ...prev,
              topic_briefs: prev.topic_briefs.map((brief) =>
                brief.topic_id === topicId
                  ? { ...brief, unread_count: 0 }
                  : brief,
              ),
            }
          : prev,
      )

      if (isBrowserOffline()) {
        setIsOffline(true)
        await queueOfflineMutation({
          kind: 'mark_all_read',
          scope: 'topic',
          scopeId: topicId,
          beforeTimestamp,
          articleIds: [],
        })
        setToast({
          message: `Marked ${topicName} read (will sync when online)`,
        })
        return
      }

      try {
        await apiClient.markAllRead({
          scope: 'topic',
          id: topicId,
          before_timestamp: beforeTimestamp,
        })
        setToast({ message: `Marked ${topicName} read` })
        await refreshSidebar()
      } catch (err) {
        if (snapshotSidebar) {
          setSidebar(snapshotSidebar)
        }
        if (snapshotEdition) {
          setEdition(snapshotEdition)
        }
        setError(describeError(err, 'mark topic read'))
      }
    },
    [queueOfflineMutation, refreshSidebar],
  )

  return {
    auth,
    authLoading,
    authVerified,
    offerPasskeyEnrollment,
    refreshAuth,
    setup,
    login,
    loginWithPasskey,
    registerPasskey,
    dismissPasskeyPrompt,
    logout,
    logoutAll,

    scope,
    scopeId,
    sort,
    shareWindow,
    filter,
    query,
    tag,
    setTag,
    selectScope,
    setSort,
    setShareWindow,
    toggleSort,
    setFilter,
    toggleFilter,
    setQuery,

    sidebar,
    items,
    articles,
    loading,
    loadingMore,
    loadMoreError,
    hasMore,
    error,
    clearError,
    refresh,
    refreshSidebar,
    loadMore,
    prefetchArticles,
    patchStory,
    getCachedArticle,
    loadArticle,

    edition,
    editionList,
    selectedEditionId,
    editionLoading,
    editionGenerating,
    aiEnabled,
    selectEdition,
    refreshEdition,
    previousCoverageByKey,
    loadingCoverageKeys,
    coverageErrorsByKey,
    loadPreviousCoverage,
    loadStoryVoices,
    muteSocialAccount,
    unmuteSocialAccount,

    toggleArticleRead,
    toggleClusterRead,
    toggleSave,
    saveUrl,
    updateSavedMeta,
    refetchSaved,
    deleteSaved,
    setFeedback,
    markAllRead,
    markLoadedRead,
    markTopicRead,
    undoMarkAllRead,
    canUndoMarkAll: undoIds.length > 0,
    unreadBeforeMarkAll,

    toast,
    showToast,
    dismissToast,

    isOffline,
    storageFailed: storageFailed.page || storageFailed.sync,
    pendingSyncCount,
    syncing,
    syncPhase,
    syncMeta,
    syncNow,
  }
}
