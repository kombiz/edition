import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type {
  Article,
  SidebarData,
  StreamItem,
  StreamPage,
  SyncSnapshot,
} from '../api/types'
import { createMemoryOfflineStore } from '../lib/offlineStore'
import {
  isPasskeySupported,
  startPasskeyLogin,
  startPasskeyRegistration,
} from '../lib/webauthn'
import { useReaderStore } from './readerStore'
import {
  clone,
  jsonResponse,
  installFetch,
  postBodies,
  articleFixture,
  nixieBadge,
  otherBadge,
  sidebarFixture,
  clusterItem,
  streamPageFixture,
  standaloneItem,
  previousCoverageFixture,
  readerRoutes,
  renderLoadedStore,
  findItem,
} from './readerStore.fixtures'

vi.mock('../lib/webauthn', () => ({
  isPasskeySupported: vi.fn(() => false),
  startPasskeyLogin: vi.fn(),
  startPasskeyRegistration: vi.fn(),
}))

describe('useReaderStore', () => {
  beforeEach(() => {
    vi.unstubAllGlobals()
    vi.mocked(isPasskeySupported).mockReturnValue(false)
    vi.mocked(startPasskeyLogin).mockReset()
    vi.mocked(startPasskeyRegistration).mockReset()
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('says stories cannot be kept until a later write works', async () => {
    const store = createMemoryOfflineStore()
    let report: (kept: boolean) => void = () => {}
    store.onStoryWrite = (listener) => {
      report = listener
      return () => {}
    }
    const apply = vi.spyOn(store, 'applySyncSnapshot').mockResolvedValue(null)
    const snapshot: SyncSnapshot = {
      server_time: '2026-11-28T12:00:00Z', full: true, sidebar: sidebarFixture, clusters: [], articles: [], active_cluster_ids: [],
    }
    installFetch(readerRoutes({ 'GET /api/sync': () => jsonResponse(snapshot) }))
    const { result } = renderHook(() => useReaderStore(store))
    await waitFor(() => expect(result.current.storageFailed).toBe(true))
    // One kept page does not bring back the library the sync could not store.
    act(() => report(true))
    expect(result.current.storageFailed).toBe(true)
    apply.mockRestore()
    await act(() => result.current.syncNow())
    expect(result.current.storageFailed).toBe(false)

    act(() => report(false))
    expect(result.current.storageFailed).toBe(true)
    act(() => report(true))
    expect(result.current.storageFailed).toBe(false)

    // The last sync worked, but that says nothing about a change that cannot be queued now.
    vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false)
    vi.spyOn(store, 'enqueueMutation').mockImplementation(async (input) => {
      report(false)
      return { ...input, key: 'lost', updatedAt: 1 }
    })
    await act(() => result.current.toggleSave(20, true))
    expect(result.current.storageFailed).toBe(true)
  })

  it('keeps the live counts when a sync cannot store its stories', async () => {
    const store = createMemoryOfflineStore()
    const snapshot: SyncSnapshot = {
      server_time: new Date().toISOString(), full: true, sidebar: { ...clone(sidebarFixture), all_unread: 99 },
      clusters: [], articles: [articleFixture(1, 1, 'Kept earlier')], active_cluster_ids: [],
    }
    await store.applySyncSnapshot(snapshot)
    // The disk is now full, so the old library stays as it was.
    vi.spyOn(store, 'saveSidebar').mockResolvedValue()
    const apply = vi.spyOn(store, 'applySyncSnapshot').mockResolvedValue(null)
    installFetch(readerRoutes({ 'GET /api/sync': () => jsonResponse(snapshot) }))
    const { result } = renderHook(() => useReaderStore(store))
    await waitFor(() => expect(result.current.storageFailed).toBe(true))
    await act(() => result.current.refresh())
    expect(result.current.sidebar?.all_unread).toBe(sidebarFixture.all_unread)
    // An automatic sync does not load the page again afterwards.
    const syncByItself = () => act(async () => {
      const before = apply.mock.calls.length
      window.dispatchEvent(new Event('online'))
      await vi.waitFor(() => expect(apply.mock.calls.length).toBeGreaterThan(before))
      await new Promise((resolve) => setTimeout(resolve, 20))
    })
    await syncByItself()
    expect(result.current.sidebar?.all_unread).toBe(sidebarFixture.all_unread)
    expect(result.current.syncMeta?.articleCount).toBe(1)

    // When the old library cannot be read either, there is nothing to report.
    vi.spyOn(store, 'loadSyncMeta').mockResolvedValue(null)
    await syncByItself()
    expect(result.current.syncMeta).toBeNull()
  })

  it('TestOptimisticReadAndRollbackOnFailure', async () => {
    let settleRead: { resolve: (response: Response) => void; reject: (error: unknown) => void }
    const readResponse = new Promise<Response>((resolve, reject) => {
      settleRead = { resolve, reject }
    })
    installFetch(
      readerRoutes({
        'POST /api/clusters/100/read': () => readResponse,
      }),
    )

    const { result } = await renderLoadedStore()
    const cluster = findItem(result.current.items, 'cluster', 100)
    expect(cluster.is_read).toBe(false)

    let mutation!: Promise<void>
    act(() => {
      mutation = result.current.toggleClusterRead(100, { item: cluster })
    })

    const optimistic = findItem(result.current.items, 'cluster', 100)
    expect(optimistic.is_read).toBe(true)
    expect(optimistic.articles.every((member) => member.is_read)).toBe(true)
    expect(result.current.sidebar?.all_unread).toBe(1)
    expect(result.current.sidebar?.topics.find((topic) => topic.id === 7)?.unread_count).toBe(0)
    expect(result.current.sidebar?.feeds.find((feed) => feed.id === 1)?.unread_count).toBe(0)

    await act(async () => {
      settleRead!.reject(new Error('network down'))
      await mutation
    })

    const rolledBack = findItem(result.current.items, 'cluster', 100)
    expect(rolledBack.is_read).toBe(false)
    expect(rolledBack.articles.every((member) => !member.is_read)).toBe(true)
    expect(result.current.sidebar?.all_unread).toBe(2)
    expect(result.current.sidebar?.topics.find((topic) => topic.id === 7)?.unread_count).toBe(1)
    expect(result.current.sidebar?.feeds.find((feed) => feed.id === 1)?.unread_count).toBe(2)
    expect(result.current.error).toBeTruthy()
    expect(result.current.error).not.toContain('network down')
  })

  it('TestSoftDimDoesNotMarkRead', async () => {
    installFetch(
      readerRoutes({
        'POST /api/feedback': () =>
          jsonResponse({
            target_type: 'cluster',
            target_id: 100,
            value: -1,
            is_dimmed: true,
          }),
      }),
    )

    const { result } = await renderLoadedStore()

    await act(async () => {
      await result.current.setFeedback('cluster', 100, -1)
    })

    const item = findItem(result.current.items, 'cluster', 100)
    expect(item.is_dimmed).toBe(true)
    expect(item.feedback_value).toBe(-1)
    expect(item.is_read).toBe(false)
    expect(result.current.sidebar?.all_unread).toBe(2)
    expect(result.current.error).toBeNull()
  })

  it('TestSortFilterScopeQueryParams', async () => {
    const fetchMock = installFetch(readerRoutes())
    const { result } = renderHook(() => useReaderStore())
    await waitFor(() => expect(result.current.authLoading).toBe(false))

    act(() => {
      result.current.selectScope('topic', 7)
      result.current.setSort('chrono')
      result.current.setFilter('all')
      result.current.setQuery('nixie')
    })
    await act(async () => {
      await result.current.refresh()
    })

    const streamCalls = fetchMock.mock.calls.filter(([input]) =>
      String(input).startsWith('/api/stream'),
    )
    expect(streamCalls.length).toBeGreaterThan(0)
    const lastCall = streamCalls[streamCalls.length - 1]
    const url = new URL(String(lastCall[0]), 'http://localhost')
    expect(url.searchParams.get('scope')).toBe('topic')
    expect(url.searchParams.get('id')).toBe('7')
    expect(url.searchParams.get('sort')).toBe('chrono')
    expect(url.searchParams.get('filter')).toBe('all')
    expect(url.searchParams.get('q')).toBe('nixie')
  })

  it('TestDefaultScopeFiltersForTopicFeedSavedAndAll', async () => {
    const fetchMock = installFetch(readerRoutes())
    const { result } = renderHook(() => useReaderStore())
    await waitFor(() => expect(result.current.authLoading).toBe(false))

    expect(result.current.scope).toBe('frontpage')
    expect(result.current.filter).toBe('all')

    act(() => {
      result.current.selectScope('topic', 7)
    })
    expect(result.current.scope).toBe('topic')
    expect(result.current.scopeId).toBe(7)
    expect(result.current.filter).toBe('unread')

    act(() => {
      result.current.selectScope('feed', 1)
    })
    expect(result.current.scope).toBe('feed')
    expect(result.current.filter).toBe('all')

    act(() => {
      result.current.selectScope('saved', null)
    })
    expect(result.current.filter).toBe('all')
    expect(result.current.sort).toBe('chrono')

    act(() => {
      result.current.setFilter('unread')
    })
    expect(result.current.filter).toBe('unread')

    act(() => {
      result.current.selectScope('saved', null)
    })
    expect(result.current.filter).toBe('all')

    act(() => {
      result.current.selectScope('all', null)
    })
    expect(result.current.scope).toBe('all')
    expect(result.current.filter).toBe('unread')
    expect(result.current.sort).toBe('ranked')

    act(() => {
      result.current.selectScope('saved', null)
    })
    expect(result.current.sort).toBe('chrono')

    act(() => {
      result.current.selectScope('feed', 1)
    })
    expect(result.current.sort).toBe('chrono')

    act(() => {
      result.current.selectScope('saved', null)
    })
    act(() => {
      result.current.selectScope('topic', 7)
    })
    expect(result.current.filter).toBe('unread')
    expect(result.current.sort).toBe('ranked')

    fetchMock.mockClear()
    act(() => {
      result.current.selectScope('frontpage', null)
    })
    await act(async () => {
      await result.current.refresh()
    })
    expect(fetchMock.mock.calls).not.toHaveLength(0)
    expect(
      fetchMock.mock.calls.some(([input]) => String(input).startsWith('/api/stream')),
    ).toBe(false)
  })

  it('TestLoadPreviousCoverageCachesPerTargetAndServesOfflineColdBoot', async () => {
    const offlineStore = createMemoryOfflineStore()
    let online = true
    const onLineSpy = vi
      .spyOn(navigator, 'onLine', 'get')
      .mockImplementation(() => online)
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/clusters/100/previous-coverage': ({ url }) =>
          jsonResponse({
            ...clone(previousCoverageFixture),
            cached: url.searchParams.get('refresh') !== '1',
          }),
      }),
    )

    try {
      const { result, unmount } = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(result.current.authLoading).toBe(false))

      await act(async () => {
        await result.current.loadPreviousCoverage('cluster', 100)
      })
      expect(
        result.current.previousCoverageByKey['cluster:100']?.items[0]?.headline,
      ).toBe('Earlier Coverage')
      expect(result.current.loadingCoverageKeys['cluster:100']).toBeUndefined()
      expect(result.current.coverageErrorsByKey['cluster:100']).toBeUndefined()
      expect(
        (await offlineStore.loadPreviousCoverage('cluster:100'))?.items[0]?.headline,
      ).toBe('Earlier Coverage')

      await act(async () => {
        await result.current.loadPreviousCoverage('cluster', 100, true)
      })
      const coverageCalls = fetchMock.mock.calls.filter(([input]) =>
        String(input).startsWith('/api/clusters/100/previous-coverage'),
      )
      expect(coverageCalls).toHaveLength(2)
      expect(String(coverageCalls[1][0])).toContain('refresh=1')
      unmount()

      online = false
      const offlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() =>
        expect(offlineHook.result.current.authLoading).toBe(false),
      )
      await act(async () => {
        await offlineHook.result.current.loadPreviousCoverage('cluster', 100)
      })
      expect(
        offlineHook.result.current.previousCoverageByKey['cluster:100']
          ?.items[0]?.headline,
      ).toBe('Earlier Coverage')
      offlineHook.unmount()
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestMarkAllReadUndo', async () => {
    const fetchMock = installFetch(
      readerRoutes({
        'POST /api/stream/mark-all-read': () =>
          jsonResponse({ affected_article_ids: [10, 11, 20] }),
        'POST /api/articles/read-bulk': () =>
          jsonResponse({ affected_article_ids: [10, 11, 20] }),
      }),
    )

    const { result } = await renderLoadedStore()

    await act(async () => {
      await result.current.markAllRead()
    })

    expect(result.current.items.every((item) => item.is_read)).toBe(true)
    expect(result.current.canUndoMarkAll).toBe(true)
    expect(result.current.unreadBeforeMarkAll).toBe(2)
    expect(result.current.toast?.message).toBe('Marked 3 articles read')
    expect(result.current.toast?.undo).toBeTypeOf('function')

    await act(async () => {
      await result.current.undoMarkAllRead()
    })

    const bulkCall = fetchMock.mock.calls.find(
      ([input, init]) =>
        String(input) === '/api/articles/read-bulk' && init?.method === 'POST',
    )
    expect(bulkCall).toBeDefined()
    const body = JSON.parse(String(bulkCall![1]?.body)) as {
      article_ids: number[]
      is_read: boolean
    }
    expect(body.article_ids).toEqual([10, 11, 20])
    expect(body.is_read).toBe(false)
    expect(result.current.items.every((item) => !item.is_read)).toBe(true)
    expect(result.current.canUndoMarkAll).toBe(false)
  })

  it('TestMarkAllReadNoAffectedArticlesShowsNoUnreadToastWithoutUndo', async () => {
    installFetch(
      readerRoutes({
        'POST /api/stream/mark-all-read': () =>
          jsonResponse({ affected_article_ids: [] }),
      }),
    )

    const { result } = await renderLoadedStore()

    await act(async () => {
      await result.current.markAllRead()
    })

    expect(result.current.toast?.message).toBe('No unread articles to mark read')
    expect(result.current.toast?.undo).toBeUndefined()
    expect(result.current.canUndoMarkAll).toBe(false)
  })

  it('TestMarkTopicReadUsesTopicScopeAndRefreshesSidebar', async () => {
    const fetchMock = installFetch(
      readerRoutes({
        'POST /api/stream/mark-all-read': () =>
          jsonResponse({ affected_article_ids: [] }),
      }),
    )

    const { result } = await renderLoadedStore()
    expect(
      result.current.sidebar?.topics.find((topic) => topic.id === 7)
        ?.unread_count,
    ).toBe(1)

    await act(async () => {
      await result.current.markTopicRead(7)
    })

    const call = fetchMock.mock.calls.find(
      ([input, init]) =>
        String(input) === '/api/stream/mark-all-read' &&
        init?.method === 'POST',
    )
    expect(call).toBeDefined()
    const body = JSON.parse(String(call![1]?.body)) as {
      scope: string
      id: number
      before_timestamp: string
    }
    expect(body.scope).toBe('topic')
    expect(body.id).toBe(7)
    expect(Number.isNaN(Date.parse(body.before_timestamp))).toBe(false)
    expect(result.current.toast?.message).toBe('Marked Nixie read')
    expect(result.current.error).toBeNull()
  })

  it('TestOfflineMarkTopicReadQueuesMutation', async () => {
    const offlineStore = createMemoryOfflineStore()
    let online = true
    const onLineSpy = vi
      .spyOn(navigator, 'onLine', 'get')
      .mockImplementation(() => online)
    installFetch(readerRoutes())

    try {
      const { result, unmount } = renderHook(() =>
        useReaderStore(offlineStore),
      )
      await waitFor(() => expect(result.current.authLoading).toBe(false))
      act(() => {
        result.current.selectScope('all', null)
      })
      await act(async () => {
        await result.current.refresh()
      })
      await waitFor(() =>
        expect(
          result.current.sidebar?.topics.find((topic) => topic.id === 9),
        ).toBeDefined(),
      )

      online = false
      await act(async () => {
        await result.current.markTopicRead(9)
      })

      expect(result.current.pendingSyncCount).toBe(1)
      expect(result.current.toast?.message).toBe(
        'Marked Other read (will sync when online)',
      )
      unmount()
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestPrefetchCachesArticleBodies', async () => {
    const prefetchPage: StreamPage = {
      items: [standaloneItem(21, 2), standaloneItem(22, 2), standaloneItem(23, 2)],
      has_more: false,
    }
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/stream': () => jsonResponse(clone(prefetchPage)),
        'GET /api/articles/21': () =>
          jsonResponse(articleFixture(21, 2, 'Fetched Twenty One')),
        'GET /api/articles/22': () =>
          jsonResponse(articleFixture(22, 2, 'Fetched Twenty Two')),
        'GET /api/articles/23': () => Promise.reject(new Error('prefetch exploded')),
      }),
    )

    const { result } = await renderLoadedStore()

    await act(async () => {
      await result.current.prefetchArticles(0, 2)
    })

    expect(result.current.getCachedArticle(21)?.title).toBe('Fetched Twenty One')
    expect(result.current.getCachedArticle(22)?.title).toBe('Fetched Twenty Two')

    await act(async () => {
      await result.current.prefetchArticles(0, 2)
    })
    const refetched = fetchMock.mock.calls.filter(([input]) =>
      String(input).startsWith('/api/articles/21'),
    )
    expect(refetched).toHaveLength(1)

    await act(async () => {
      await result.current.prefetchArticles(2, 1)
    })

    expect(result.current.getCachedArticle(23)).toBeUndefined()
    expect(result.current.error).toBeNull()
  })

  it('TestLoadMoreAppendsAndAdvancesCursor', async () => {
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/stream': ({ url }) =>
          url.searchParams.get('cursor') === 'cursor-1'
            ? jsonResponse({ items: [standaloneItem(30, 1)], has_more: false })
            : jsonResponse(clone(streamPageFixture)),
      }),
    )

    const { result } = await renderLoadedStore()
    expect(result.current.items).toHaveLength(2)
    expect(result.current.hasMore).toBe(true)

    await act(async () => {
      await result.current.loadMore()
    })

    expect(result.current.items.map((item) => item.id)).toEqual([100, 20, 30])
    expect(result.current.hasMore).toBe(false)
    const streamCalls = fetchMock.mock.calls.filter(([input]) =>
      String(input).startsWith('/api/stream'),
    )
    expect(String(streamCalls[streamCalls.length - 1][0])).toContain('cursor=cursor-1')
  })

  it('TestLoadMoreDeduplicatesOverlappingItems', async () => {
    installFetch(
      readerRoutes({
        'GET /api/stream': ({ url }) =>
          url.searchParams.get('cursor') === 'cursor-1'
            ? jsonResponse({
                items: [clone(clusterItem), standaloneItem(30, 1)],
                next_cursor: 'cursor-2',
                has_more: false,
              })
            : jsonResponse(clone(streamPageFixture)),
      }),
    )

    const { result } = await renderLoadedStore()

    await act(async () => {
      await result.current.loadMore()
    })

    expect(
      result.current.items.map((item) => `${item.kind}:${item.id}`),
    ).toEqual(['cluster:100', 'article:20', 'article:30'])
    expect(result.current.loadMoreError).toBeNull()
  })

  it('TestLoadMoreFailureSetsLoadMoreErrorUntilRetry', async () => {
    let failing = true
    installFetch(
      readerRoutes({
        'GET /api/stream': ({ url }) => {
          if (url.searchParams.get('cursor') !== 'cursor-1') {
            return jsonResponse(clone(streamPageFixture))
          }
          return failing
            ? Promise.reject(new Error('network blip'))
            : jsonResponse({
                items: [standaloneItem(30, 1)],
                next_cursor: 'cursor-2',
                has_more: false,
              })
        },
      }),
    )

    const { result } = await renderLoadedStore()

    await act(async () => {
      await result.current.loadMore()
    })
    expect(result.current.loadMoreError).toBeTruthy()
    expect(result.current.error).toBeTruthy()
    expect(result.current.items).toHaveLength(2)

    failing = false
    await act(async () => {
      await result.current.loadMore()
    })
    expect(result.current.loadMoreError).toBeNull()
    expect(result.current.items).toHaveLength(3)
  })

  it('TestLoadMoreDiscardsStaleResponseAfterScopeChange', async () => {
    let settleStalePage!: (response: Response) => void
    const stalePage = new Promise<Response>((resolve) => {
      settleStalePage = resolve
    })
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/stream': ({ url }) => {
          if (url.searchParams.get('cursor') === 'cursor-1') {
            return stalePage
          }
          if (url.searchParams.get('cursor') === 'topic-cursor') {
            return jsonResponse({
              items: [standaloneItem(41, 1)],
              has_more: false,
            })
          }
          if (url.searchParams.get('scope') === 'topic') {
            return jsonResponse({
              items: [standaloneItem(40, 1)],
              next_cursor: 'topic-cursor',
              has_more: true,
            })
          }
          return jsonResponse(clone(streamPageFixture))
        },
      }),
    )

    const { result } = await renderLoadedStore()
    expect(result.current.hasMore).toBe(true)

    let staleLoad!: Promise<void>
    act(() => {
      staleLoad = result.current.loadMore()
    })
    expect(result.current.loadingMore).toBe(true)

    act(() => {
      result.current.selectScope('topic', 7)
    })
    await act(async () => {
      await result.current.refresh()
    })
    expect(result.current.items.map((item) => item.id)).toEqual([40])
    expect(result.current.hasMore).toBe(true)

    await act(async () => {
      settleStalePage(
        jsonResponse({
          items: [standaloneItem(30, 1)],
          next_cursor: 'cursor-2',
          has_more: false,
        }),
      )
      await staleLoad
    })

    expect(result.current.items.map((item) => item.id)).toEqual([40])
    expect(result.current.hasMore).toBe(true)
    expect(result.current.loadMoreError).toBeNull()
    expect(result.current.error).toBeNull()
    expect(result.current.loadingMore).toBe(false)

    // The stale response must not replace the new scope's cursor either.
    await act(async () => {
      await result.current.loadMore()
    })
    const streamCalls = fetchMock.mock.calls.filter(([input]) =>
      String(input).startsWith('/api/stream'),
    )
    expect(String(streamCalls[streamCalls.length - 1][0])).toContain(
      'cursor=topic-cursor',
    )
    expect(result.current.items.map((item) => item.id)).toEqual([40, 41])
  })

  it('TestMarkAllReadWholeFeedSendsAllFlagZeroesSidebarAndToastsAffectedCount', async () => {
    let settleMark!: (response: Response) => void
    const markResponse = new Promise<Response>((resolve) => {
      settleMark = resolve
    })
    const fetchMock = installFetch(
      readerRoutes({
        'POST /api/stream/mark-all-read': () => markResponse,
      }),
    )

    const { result } = await renderLoadedStore()
    act(() => {
      result.current.selectScope('feed', 1)
    })
    await act(async () => {
      await result.current.refresh()
    })

    let markPromise!: Promise<void>
    act(() => {
      markPromise = result.current.markAllRead()
    })

    expect(
      result.current.sidebar?.feeds.find((feed) => feed.id === 1)?.unread_count,
    ).toBe(0)
    expect(result.current.sidebar?.all_unread).toBe(0)
    expect(result.current.items.every((item) => item.is_read)).toBe(true)

    await act(async () => {
      settleMark(
        jsonResponse({
          affected_article_ids: Array.from({ length: 67 }, (_, index) => index + 1),
        }),
      )
      await markPromise
    })

    const body = postBodies(fetchMock, '/api/stream/mark-all-read')[0] as {
      scope: string
      id: number
      all: boolean
    }
    expect(body.scope).toBe('feed')
    expect(body.id).toBe(1)
    expect(body.all).toBe(true)
    expect(result.current.toast?.message).toBe('Marked 67 articles read')
  })

  it('TestMarkAllReadWholeTopicZeroesTopicUnreadOptimistically', async () => {
    let settleMark!: (response: Response) => void
    const markResponse = new Promise<Response>((resolve) => {
      settleMark = resolve
    })
    installFetch(
      readerRoutes({
        'POST /api/stream/mark-all-read': () => markResponse,
      }),
    )

    const { result } = await renderLoadedStore()
    act(() => {
      result.current.selectScope('topic', 7)
    })
    await act(async () => {
      await result.current.refresh()
    })

    let markPromise!: Promise<void>
    act(() => {
      markPromise = result.current.markAllRead()
    })

    expect(
      result.current.sidebar?.topics.find((topic) => topic.id === 7)?.unread_count,
    ).toBe(0)
    expect(
      result.current.sidebar?.topics.find((topic) => topic.id === 9)?.unread_count,
    ).toBe(1)
    expect(result.current.sidebar?.all_unread).toBe(1)

    await act(async () => {
      settleMark(jsonResponse({ affected_article_ids: [10, 11] }))
      await markPromise
    })
    expect(result.current.toast?.message).toBe('Marked 2 articles read')
  })

  it('TestMarkLoadedReadMarksOnlyLoadedUnreadArticlesAndSupportsUndo', async () => {
    let settleBulk!: (response: Response) => void
    const bulkResponse = new Promise<Response>((resolve) => {
      settleBulk = resolve
    })
    const fetchMock = installFetch(
      readerRoutes({
        'POST /api/articles/read-bulk': () => bulkResponse,
      }),
    )

    const { result } = await renderLoadedStore()

    let markPromise!: Promise<void>
    act(() => {
      markPromise = result.current.markLoadedRead()
    })

    expect(result.current.items.every((item) => item.is_read)).toBe(true)
    expect(result.current.sidebar?.all_unread).toBe(0)

    await act(async () => {
      settleBulk(jsonResponse({ affected_article_ids: [10, 11, 20] }))
      await markPromise
    })

    expect(postBodies(fetchMock, '/api/articles/read-bulk')[0]).toEqual({
      article_ids: [10, 11, 20],
      is_read: true,
    })
    expect(result.current.toast?.message).toBe('Marked 2 loaded items read')
    expect(result.current.canUndoMarkAll).toBe(true)

    await act(async () => {
      await result.current.undoMarkAllRead()
    })

    const bulkBodies = postBodies(fetchMock, '/api/articles/read-bulk')
    expect(bulkBodies[bulkBodies.length - 1]).toEqual({
      article_ids: [10, 11, 20],
      is_read: false,
    })
    expect(result.current.items.every((item) => !item.is_read)).toBe(true)
  })

  it('TestArticleReadAndSaveAreOptimistic', async () => {
    installFetch(
      readerRoutes({
        'POST /api/articles/20/read': () =>
          jsonResponse({ is_read: true, article_id: 20 }),
        'POST /api/articles/20/save': ({ init }) => {
          const body = JSON.parse(String(init?.body ?? '{}')) as {
            is_saved?: boolean
          }
          return jsonResponse({ article_id: 20, is_saved: body.is_saved === true })
        },
      }),
    )

    const { result } = await renderLoadedStore()

    await act(async () => {
      await result.current.toggleSave(20, true)
    })
    expect(findItem(result.current.items, 'article', 20).is_saved).toBe(true)
    expect(result.current.sidebar?.saved_count).toBe(1)
    expect(result.current.sidebar?.saved_total).toBe(1)

    let readPromise!: Promise<void>
    act(() => {
      readPromise = result.current.toggleArticleRead(20, true)
    })
    const optimisticRead = findItem(result.current.items, 'article', 20)
    expect(optimisticRead.is_read).toBe(true)
    expect(result.current.sidebar?.all_unread).toBe(1)
    expect(result.current.sidebar?.feeds.find((feed) => feed.id === 2)?.unread_count).toBe(0)
    expect(result.current.sidebar?.topics.find((topic) => topic.id === 9)?.unread_count).toBe(0)
    expect(result.current.sidebar?.saved_count).toBe(0)
    await act(async () => {
      await readPromise
    })

    await act(async () => {
      await result.current.toggleSave(20, false)
    })
    expect(findItem(result.current.items, 'article', 20).is_saved).toBe(false)
    expect(result.current.sidebar?.saved_count).toBe(0)
    expect(result.current.sidebar?.saved_total).toBe(0)
    expect(result.current.error).toBeNull()
  })

  it('TestMarkAllReadFailureRollsBackAndShowsBanner', async () => {
    installFetch(
      readerRoutes({
        'POST /api/stream/mark-all-read': () =>
          Promise.reject(new Error('server down')),
      }),
    )

    const { result } = await renderLoadedStore()
    await act(async () => {
      await result.current.markAllRead()
    })

    expect(result.current.items.every((item) => !item.is_read)).toBe(true)
    expect(result.current.sidebar?.all_unread).toBe(2)
    expect(result.current.canUndoMarkAll).toBe(false)
    expect(result.current.toast).toBeNull()
    expect(result.current.error).toBeTruthy()
  })

  it('TestOfflineCacheServesStreamsArticlesAndSyncsQueuedTriageOnReconnect', async () => {
    const offlineStore = createMemoryOfflineStore()
    let online = true
    const onLineSpy = vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online)

    const syncedCalls: string[] = []
    installFetch(
      readerRoutes({
        'GET /api/articles/20': () =>
          jsonResponse({ ...articleFixture(20, 2, 'Article Twenty'), content_html: '<p>Full offline body</p>' }),
        'POST /api/articles/20/read': () => {
          syncedCalls.push('article_read:20')
          return jsonResponse({ article_id: 20, is_read: true })
        },
        'POST /api/articles/20/save': () => {
          syncedCalls.push('article_save:20')
          return jsonResponse({ article_id: 20, is_saved: true })
        },
        'POST /api/feedback': () => {
          syncedCalls.push('feedback:cluster:100')
          return jsonResponse({ target_type: 'cluster', target_id: 100, value: -1, is_dimmed: true })
        },
      }),
    )

    try {
      // 1. Prime cache while online.
      const { result, unmount } = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(result.current.authLoading).toBe(false))
      act(() => {
        result.current.selectScope('all', null)
      })
      await act(async () => {
        await result.current.refresh()
        await result.current.prefetchArticles(0, 2)
      })
      expect(result.current.items).toHaveLength(2)
      unmount()

      // 2. Go offline and cold-boot a fresh store instance -> loads cached auth, sidebar, stream, and article.
      online = false
      const offlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(offlineHook.result.current.auth?.authenticated).toBe(true))
      act(() => {
        offlineHook.result.current.selectScope('all', null)
      })
      await act(async () => {
        await offlineHook.result.current.refresh()
        await offlineHook.result.current.loadArticle(20)
      })
      expect(offlineHook.result.current.isOffline).toBe(true)
      expect(offlineHook.result.current.error).toBeNull()
      expect(offlineHook.result.current.items).toHaveLength(2)
      expect(offlineHook.result.current.articles[20]?.content_html).toBe('<p>Full offline body</p>')

      // 3. Triage offline -> optimistic updates stick and queue in outbox without rolling back.
      await act(async () => {
        await offlineHook.result.current.toggleArticleRead(20, true)
        await offlineHook.result.current.toggleSave(20, true)
        await offlineHook.result.current.setFeedback('cluster', 100, -1)
      })
      expect(findItem(offlineHook.result.current.items, 'article', 20).is_read).toBe(true)
      expect(findItem(offlineHook.result.current.items, 'article', 20).is_saved).toBe(true)
      expect(findItem(offlineHook.result.current.items, 'cluster', 100).is_dimmed).toBe(true)
      expect(offlineHook.result.current.pendingSyncCount).toBe(3)
      expect(syncedCalls).toHaveLength(0)

      // 4. Reconnect -> browser 'online' event automatically flushes all 3 queued changes.
      online = true
      await act(async () => {
        window.dispatchEvent(new Event('online'))
      })
      await waitFor(() => expect(offlineHook.result.current.pendingSyncCount).toBe(0))
      expect(syncedCalls).toEqual([
        'article_read:20',
        'article_save:20',
        'feedback:cluster:100',
      ])
      expect(offlineHook.result.current.isOffline).toBe(false)
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestOfflineReloadReappliesOutboxAndOnlineReloadAutoSyncs', async () => {
    const offlineStore = createMemoryOfflineStore()
    let online = true
    const onLineSpy = vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online)
    const synced: string[] = []

    installFetch(
      readerRoutes({
        'POST /api/articles/20/read': () => {
          synced.push('read:20')
          return jsonResponse({ article_id: 20, is_read: true })
        },
        'POST /api/feedback': () => {
          synced.push('mute:100')
          return jsonResponse({ target_type: 'cluster', target_id: 100, value: -1, is_dimmed: true })
        },
      }),
    )

    try {
      // Prime cache online, then unmount.
      const initial = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(initial.result.current.authLoading).toBe(false))
      act(() => {
        initial.result.current.selectScope('all', null)
      })
      await act(async () => {
        await initial.result.current.refresh()
      })
      initial.unmount()

      // Go offline, perform triage, unmount (simulate closing PWA while offline).
      online = false
      const offlineSession = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(offlineSession.result.current.auth?.authenticated).toBe(true))
      act(() => {
        offlineSession.result.current.selectScope('all', null)
      })
      await act(async () => {
        await offlineSession.result.current.refresh()
      })
      await act(async () => {
        await offlineSession.result.current.toggleArticleRead(20, true)
        await offlineSession.result.current.setFeedback('cluster', 100, -1)
      })
      offlineSession.unmount()

      // Cold-reload STILL offline -> queued edits remain visible on cached stream.
      const offlineReload = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(offlineReload.result.current.auth?.authenticated).toBe(true))
      act(() => {
        offlineReload.result.current.selectScope('all', null)
      })
      await act(async () => {
        await offlineReload.result.current.refresh()
      })
      expect(findItem(offlineReload.result.current.items, 'article', 20).is_read).toBe(true)
      expect(findItem(offlineReload.result.current.items, 'cluster', 100).is_dimmed).toBe(true)
      expect(offlineReload.result.current.pendingSyncCount).toBe(2)
      offlineReload.unmount()

      // Cold-reload back ONLINE -> auto-sync flushes queued mutations automatically without manual click.
      online = true
      const onlineReload = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => {
        expect(synced).toEqual(['read:20', 'mute:100'])
        expect(onlineReload.result.current.pendingSyncCount).toBe(0)
      })
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestLocalFirstBootQueriesAnyScopeSortFilterAndSearchOffline', async () => {
    const offlineStore = createMemoryOfflineStore()
    let online = true
    const onLineSpy = vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online)

    const syncSnapshot: SyncSnapshot = {
      server_time: '2026-11-28T16:00:00Z',
      full: true,
      sidebar: clone(sidebarFixture),
      clusters: [
        {
          id: 100,
          headline: 'Cluster One',
          overview_html: '<p>Cluster overview about nixie tubes</p>',
          published_at: '2026-11-28T15:00:00Z',
          updated_at: '2026-11-28T15:00:00Z',
          is_read: false,
          is_saved: false,
          is_dimmed: false,
          affinity_score: 0.5,
          feedback_value: 0,
          distinct_feed_count: 1,
          article_count: 2,
          topics: [nixieBadge],
          article_ids: [10, 11],
        },
      ],
      active_cluster_ids: [100],
      articles: [
        {
          ...articleFixture(10, 1, 'Nixie Tube Restoration'),
          content_html: '<p>Full local body for article 10</p>',
          content_text: 'Full local body for article 10',
          topics: [nixieBadge],
        },
        {
          ...articleFixture(11, 1, 'Vintage Cathode Clocks'),
          content_html: '<p>Full local body for article 11</p>',
          topics: [nixieBadge],
        },
        {
          ...articleFixture(20, 2, 'Quantum Keyboards Deep Dive'),
          content_html: '<p>Full local body for article 20</p>',
          content_text: 'Full local body for article 20',
          is_saved: true,
          topics: [otherBadge],
        },
      ],
    }

    installFetch(
      readerRoutes({
        'GET /api/sync': () => jsonResponse(clone(syncSnapshot)),
      }),
    )

    try {
      // 1. Boot online -> background sync populates local corpus automatically.
      const onlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() =>
        expect(onlineHook.result.current.syncMeta?.articleCount).toBe(3),
      )
      onlineHook.unmount()

      // 2. Cold-boot completely OFFLINE -> every scope, feed, saved, and search works locally!
      online = false
      const offlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(offlineHook.result.current.auth?.authenticated).toBe(true))

      // Switch to topic 7 (never visited while online)
      act(() => {
        offlineHook.result.current.selectScope('topic', 7)
      })
      await act(async () => {
        await offlineHook.result.current.refresh()
      })
      expect(offlineHook.result.current.items.map((i) => `${i.kind}:${i.id}`)).toEqual([
        'cluster:100',
      ])

      // Switch to feed 2 (never visited while online)
      act(() => {
        offlineHook.result.current.selectScope('feed', 2)
      })
      await act(async () => {
        await offlineHook.result.current.refresh()
      })
      expect(offlineHook.result.current.items.map((i) => `${i.kind}:${i.id}`)).toEqual([
        'article:20',
      ])

      // Switch to Saved (never visited while online)
      act(() => {
        offlineHook.result.current.selectScope('saved', null)
      })
      await act(async () => {
        await offlineHook.result.current.refresh()
      })
      expect(offlineHook.result.current.items.map((i) => i.id)).toEqual([20])

      // Full-text offline search across all stories
      act(() => {
        offlineHook.result.current.selectScope('all', null)
        offlineHook.result.current.setQuery('quantum')
      })
      await act(async () => {
        await offlineHook.result.current.refresh()
      })
      expect(offlineHook.result.current.items.map((i) => i.id)).toEqual([20])

      // Full article body is immediately available from local corpus with zero network calls
      expect(offlineHook.result.current.articles[10]?.content_html).toBe(
        '<p>Full local body for article 10</p>',
      )
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestOfflineMarkAllReadQueuesMutationSupportsUndoAndSyncsOnReconnect', async () => {
    const offlineStore = createMemoryOfflineStore()
    let online = true
    const onLineSpy = vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online)
    let markAllCalled = 0

    const syncSnapshot: SyncSnapshot = {
      server_time: '2026-11-28T16:00:00Z',
      full: true,
      sidebar: clone(sidebarFixture),
      clusters: [],
      active_cluster_ids: [],
      articles: [
        articleFixture(10, 1, 'Article Ten'),
        articleFixture(20, 2, 'Article Twenty'),
      ],
    }

    installFetch(
      readerRoutes({
        'GET /api/sync': () => jsonResponse(clone(syncSnapshot)),
        'POST /api/stream/mark-all-read': () => {
          markAllCalled += 1
          return jsonResponse({ affected_article_ids: [10, 20] })
        },
      }),
    )

    try {
      const onlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() =>
        expect(onlineHook.result.current.syncMeta?.articleCount).toBe(2),
      )
      onlineHook.unmount()

      online = false
      const offlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(offlineHook.result.current.auth?.authenticated).toBe(true))
      act(() => {
        offlineHook.result.current.selectScope('all', null)
      })
      await act(async () => {
        await offlineHook.result.current.refresh()
      })
      expect(offlineHook.result.current.items).toHaveLength(2)

      // Mark all read offline -> queues mutation, no error, supports offline undo
      await act(async () => {
        await offlineHook.result.current.markAllRead()
      })
      expect(offlineHook.result.current.error).toBeNull()
      expect(offlineHook.result.current.items.every((i) => i.is_read)).toBe(true)
      expect(offlineHook.result.current.pendingSyncCount).toBe(1)
      expect(offlineHook.result.current.canUndoMarkAll).toBe(true)
      expect(markAllCalled).toBe(0)

      // Undo offline -> removes queued mutation and restores unread state
      await act(async () => {
        await offlineHook.result.current.undoMarkAllRead()
      })
      expect(offlineHook.result.current.items.every((i) => !i.is_read)).toBe(true)
      expect(offlineHook.result.current.pendingSyncCount).toBe(0)

      // Mark all read offline again and reconnect -> replays POST /api/stream/mark-all-read
      await act(async () => {
        await offlineHook.result.current.markAllRead()
      })
      expect(offlineHook.result.current.pendingSyncCount).toBe(1)

      online = true
      await act(async () => {
        window.dispatchEvent(new Event('online'))
      })
      await waitFor(() => expect(offlineHook.result.current.pendingSyncCount).toBe(0))
      expect(markAllCalled).toBe(1)
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestSocialScopeFilterSortUnreadAndOfflineStreamCache', async () => {
    const offlineStore = createMemoryOfflineStore()
    let online = true
    const onLineSpy = vi
      .spyOn(navigator, 'onLine', 'get')
      .mockImplementation(() => online)

    const socialItem: StreamItem = {
      ...standaloneItem(90, 50),
      feed_kind: 'social',
      feed_title: 'Bluesky',
      headline: 'Shared link from Bluesky',
    }
    const socialSidebar: SidebarData = {
      ...clone(sidebarFixture),
      social_unread: 3,
      social_connected: true,
      feeds: [
        ...clone(sidebarFixture.feeds),
        {
          id: 50,
          kind: 'social',
          title: 'Bluesky',
          url: 'https://bsky.app',
          unread_count: 3,
          error_count: 0,
          paused: false,
        },
      ],
    }

    let socialUnread = 3
    let settleMark!: (r: Response) => void
    installFetch(
      readerRoutes({
        'GET /api/sidebar': () =>
          jsonResponse(clone({ ...socialSidebar, social_unread: socialUnread })),
        'GET /api/stream': ({ url }) =>
          url.searchParams.get('scope') === 'social'
            ? jsonResponse({
                items: [clone(socialItem)],
                next_cursor: null,
                has_more: false,
              })
            : jsonResponse(clone(streamPageFixture)),
        'POST /api/articles/90/read': () => {
          socialUnread = 2
          return jsonResponse({ is_read: true, article_id: 90 })
        },
        'POST /api/stream/mark-all-read': () =>
          new Promise<Response>((resolve) => {
            settleMark = resolve
          }),
        'GET /api/sync': () =>
          jsonResponse({
            server_time: '2026-12-07T01:00:00Z',
            full: true,
            sidebar: clone(socialSidebar),
            clusters: [],
            articles: [articleFixture(10, 1, 'Non-social corpus item')],
            active_cluster_ids: [],
          }),
      }),
    )

    try {
      const { result, unmount } = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(result.current.authLoading).toBe(false))
      await waitFor(() =>
        expect(result.current.syncMeta?.articleCount).toBe(1),
      )

      // Leaving saved -> social restores ranked sort and unread filter.
      act(() => {
        result.current.selectScope('saved', null)
      })
      expect(result.current.sort).toBe('chrono')
      act(() => {
        result.current.selectScope('social', null)
      })
      expect(result.current.scope).toBe('social')
      expect(result.current.filter).toBe('unread')
      expect(result.current.sort).toBe('ranked')

      await act(async () => {
        await result.current.refresh()
      })
      expect(result.current.items.map((i) => i.id)).toEqual([90])
      expect(result.current.sidebar?.social_unread).toBe(3)

      // Reading a social item decrements social_unread.
      await act(async () => {
        await result.current.toggleArticleRead(90, true)
      })
      expect(result.current.sidebar?.social_unread).toBe(2)

      // Mark all read in social scope zeroes social_unread.
      let markPromise!: Promise<void>
      act(() => {
        markPromise = result.current.markAllRead()
      })
      expect(result.current.sidebar?.social_unread).toBe(0)
      await act(async () => {
        socialUnread = 0
        settleMark(jsonResponse({ affected_article_ids: [90] }))
        await markPromise
      })
      expect(result.current.sidebar?.social_unread).toBe(0)
      unmount()

      // Offline cold boot with populated corpus still falls back to cached social stream.
      online = false
      const offlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() =>
        expect(offlineHook.result.current.auth?.authenticated).toBe(true),
      )
      act(() => {
        offlineHook.result.current.selectScope('social', null)
      })
      await act(async () => {
        await offlineHook.result.current.refresh()
      })
      expect(offlineHook.result.current.items.map((i) => i.id)).toEqual([90])
      offlineHook.unmount()
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestOfflineAndOptimisticPerPlatformSocialLinkFeeds', async () => {
    const offlineStore = createMemoryOfflineStore()
    let online = true
    const onLineSpy = vi
      .spyOn(navigator, 'onLine', 'get')
      .mockImplementation(() => online)

    const platformSidebar: SidebarData = {
      all_unread: 3,
      saved_count: 0,
      social_unread: 2,
      social_connected: true,
      topics: [],
      feeds: [
        {
          id: 1,
          kind: 'rss',
          title: 'Feed One',
          url: 'https://example.com/one',
          unread_count: 2,
          error_count: 0,
          paused: false,
        },
        {
          id: 50,
          kind: 'social',
          title: 'X Links',
          url: 'edition://social-links/x',
          category_id: 9,
          category_name: 'Social Links',
          unread_count: 2,
          error_count: 0,
          paused: false,
        },
      ],
      categories: [{ id: 9, name: 'Social Links' }],
    }

    const xPromoted: Article = {
      ...articleFixture(90, 50, 'Promoted X Article'),
      feed_kind: 'social',
      feed_title: 'Ars Technica',
      published_at: '2026-12-09T11:00:00Z',
      social_link_platforms: ['x'],
    }
    const rssShared: Article = {
      ...articleFixture(91, 1, 'RSS Story Shared On X'),
      feed_kind: 'rss',
      feed_title: 'Feed One',
      published_at: '2026-12-09T10:00:00Z',
      social_link_platforms: ['x'],
    }
    const rssPlain: Article = {
      ...articleFixture(92, 1, 'Plain RSS Story'),
      feed_kind: 'rss',
      feed_title: 'Feed One',
      published_at: '2026-12-09T09:00:00Z',
    }

    installFetch(
      readerRoutes({
        'GET /api/sidebar': () => jsonResponse(clone(platformSidebar)),
        'GET /api/sync': () =>
          jsonResponse({
            server_time: '2026-12-09T12:00:00Z',
            full: true,
            sidebar: clone(platformSidebar),
            clusters: [],
            active_cluster_ids: [],
            articles: [clone(xPromoted), clone(rssShared), clone(rssPlain)],
          }),
      }),
    )

    try {
      const onlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() =>
        expect(onlineHook.result.current.syncMeta?.articleCount).toBe(3),
      )
      onlineHook.unmount()

      // Offline cold boot: never visited X Links or Social Links online, yet local corpus serves both!
      online = false
      const offlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() =>
        expect(offlineHook.result.current.auth?.authenticated).toBe(true),
      )

      act(() => {
        offlineHook.result.current.selectScope('feed', 50)
      })
      await act(async () => {
        await offlineHook.result.current.refresh()
      })
      expect(offlineHook.result.current.items.map((i) => i.id)).toEqual([90, 91])

      // Switching to scope: 'social' offline uses local corpus when social articles are synced.
      act(() => {
        offlineHook.result.current.selectScope('social', null)
      })
      await act(async () => {
        await offlineHook.result.current.refresh()
      })
      expect(offlineHook.result.current.items.map((i) => i.id)).toEqual([90, 91])

      // Reading RSS article 91 offline decrements both RSS Feed One and X Links plus social_unread.
      await act(async () => {
        await offlineHook.result.current.toggleArticleRead(91, true)
      })
      expect(
        offlineHook.result.current.sidebar?.feeds.find((f) => f.id === 1)?.unread_count,
      ).toBe(1)
      expect(
        offlineHook.result.current.sidebar?.feeds.find((f) => f.id === 50)?.unread_count,
      ).toBe(1)
      expect(offlineHook.result.current.sidebar?.social_unread).toBe(1)
      offlineHook.unmount()
    } finally {
      onLineSpy.mockRestore()
    }
  })
})
