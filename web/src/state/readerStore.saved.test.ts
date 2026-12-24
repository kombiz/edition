import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { Article, SidebarData, StreamItem } from '../api/types'
import { PERSONAL_TAGS_CHANGED } from '../components/StoryTags'
import { createMemoryOfflineStore } from '../lib/offlineStore'
import { queryLocalStream } from '../lib/localStream'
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
  streamCalls,
  articleFixture,
  sidebarFixture,
  clusterItem,
  articleItem,
  manualArticleFixture,
  manualItemFixture,
  streamPageFixture,
  readerRoutes,
  renderLoadedStore,
  findItem,
} from './readerStore.fixtures'

vi.mock('../lib/webauthn', () => ({
  isPasskeySupported: vi.fn(() => false),
  startPasskeyLogin: vi.fn(),
  startPasskeyRegistration: vi.fn(),
}))

describe('useReaderStore saved', () => {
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

  it('keeps a story saved after opening Saved, using the offline library copy', async () => {
    const offlineStore = createMemoryOfflineStore()
    // The library synced this story before the reader saved it.
    await offlineStore.saveArticles([articleFixture(20, 2, 'Article Twenty')])
    installFetch(
      readerRoutes({
        'POST /api/articles/20/save': ({ init }) =>
          jsonResponse({ article_id: 20, ...(JSON.parse(String(init?.body)) as { is_saved: boolean }) }),
        'GET /api/stream': ({ url }) =>
          url.searchParams.get('scope') === 'saved'
            ? jsonResponse({ items: [{ ...clone(articleItem), is_saved: true }], next_cursor: null, has_more: false })
            : jsonResponse(clone(streamPageFixture)),
      }),
    )
    const { result } = renderHook(() => useReaderStore(offlineStore))
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    act(() => result.current.selectScope('all', null))
    await act(async () => { await result.current.refresh() })
    await act(async () => { await result.current.toggleSave(20, true) })

    act(() => result.current.selectScope('saved', null))
    await act(async () => { await result.current.refresh() })
    expect(result.current.items[0].is_saved).toBe(true)
    expect(result.current.articles[20]?.is_saved ?? true).toBe(true)
    const local = queryLocalStream(await offlineStore.loadCorpus(), { scope: 'saved', sort: 'chrono', filter: 'all' })
    expect(local.page.items.map((item) => item.id)).toEqual([20])

    await act(async () => { await result.current.toggleSave(20, false) })
    expect((await offlineStore.loadArticle(20))?.is_saved).toBe(false)
  })

  it('TestSavedScopeDefaultsToAllShowingReadSavesAndUnreadFilterExcludesThem', async () => {
    const readSavedItem: StreamItem = {
      ...articleItem,
      is_read: true,
      is_saved: true,
      saved_at: '2026-11-28T12:00:00Z',
    }
    const fetchMock = installFetch(
      readerRoutes({
        'POST /api/articles/20/read': () =>
          jsonResponse({ article_id: 20, is_read: true }),
        'POST /api/articles/20/save': () =>
          jsonResponse({ article_id: 20, is_saved: true }),
        'GET /api/stream': ({ url }) => {
          if (url.searchParams.get('scope') !== 'saved') {
            return jsonResponse(clone(streamPageFixture))
          }
          return jsonResponse({
            items:
              url.searchParams.get('filter') === 'unread'
                ? [clone(manualItemFixture)]
                : [clone(readSavedItem), clone(manualItemFixture)],
            next_cursor: null,
            has_more: false,
          })
        },
      }),
    )

    const { result } = renderHook(() => useReaderStore())
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    act(() => {
      result.current.selectScope('all', null)
    })
    await act(async () => {
      await result.current.refresh()
    })

    // Reading then saving keeps the article read, so it must still be visible.
    await act(async () => {
      await result.current.toggleArticleRead(20, true)
    })
    await act(async () => {
      await result.current.toggleSave(20, true)
    })

    act(() => {
      result.current.selectScope('saved', null)
    })
    expect(result.current.filter).toBe('all')
    expect(result.current.sort).toBe('chrono')
    await act(async () => {
      await result.current.refresh()
    })

    const savedUrls = () =>
      streamCalls(fetchMock)
        .map(([input]) => new URL(String(input), 'http://localhost'))
        .filter((url) => url.searchParams.get('scope') === 'saved')
    expect(savedUrls().at(-1)?.searchParams.get('filter')).toBe('all')
    expect(result.current.items.map((item) => item.id)).toEqual([20, 40])

    act(() => {
      result.current.setFilter('unread')
    })
    await act(async () => {
      await result.current.refresh()
    })
    expect(savedUrls().at(-1)?.searchParams.get('filter')).toBe('unread')
    expect(result.current.items.map((item) => item.id)).toEqual([40])
  })

  it('TestToggleSaveOnClusterLeadUpdatesClusterAndSavedCount', async () => {
    installFetch(
      readerRoutes({
        'POST /api/articles/10/save': ({ init }) => {
          const body = JSON.parse(String(init?.body ?? '{}')) as {
            is_saved?: boolean
          }
          return jsonResponse({ article_id: 10, is_saved: body.is_saved === true })
        },
      }),
    )

    const { result } = await renderLoadedStore()
    const initialCluster = findItem(result.current.items, 'cluster', 100)
    expect(initialCluster.is_saved).toBe(false)
    expect(initialCluster.articles[0]?.is_saved).toBe(false)
    expect(result.current.sidebar?.saved_count).toBe(0)

    await act(async () => {
      await result.current.toggleSave(10, true)
    })

    const savedCluster = findItem(result.current.items, 'cluster', 100)
    expect(savedCluster.is_saved).toBe(true)
    expect(savedCluster.articles[0]?.is_saved).toBe(true)
    expect(savedCluster.articles[1]?.is_saved).toBe(false)
    expect(result.current.sidebar?.saved_count).toBe(1)
    expect(result.current.sidebar?.saved_total).toBe(1)
    expect(result.current.error).toBeNull()

    await act(async () => {
      await result.current.toggleSave(10, false)
    })

    const unsavedCluster = findItem(result.current.items, 'cluster', 100)
    expect(unsavedCluster.is_saved).toBe(false)
    expect(unsavedCluster.articles[0]?.is_saved).toBe(false)
    expect(result.current.sidebar?.saved_count).toBe(0)
    expect(result.current.sidebar?.saved_total).toBe(0)
    expect(result.current.error).toBeNull()
  })

  it('TestManualSavedArticleReadSkipsUnreadCountsButArchivesSavedItem', async () => {
    const manualSidebar: SidebarData = {
      ...clone(sidebarFixture),
      saved_count: 1,
      saved_total: 1,
    }
    installFetch(
      readerRoutes({
        'GET /api/sidebar': () => jsonResponse(clone(manualSidebar)),
        'GET /api/stream': () =>
          jsonResponse({
            items: [clone(manualItemFixture)],
            next_cursor: null,
            has_more: false,
          }),
        'POST /api/articles/40/read': () =>
          jsonResponse({ is_read: true, article_id: 40 }),
      }),
    )

    const { result } = await renderLoadedStore()
    await act(async () => {
      await result.current.toggleArticleRead(40, true)
    })

    expect(result.current.sidebar?.all_unread).toBe(2)
    expect(
      result.current.sidebar?.topics.find((topic) => topic.id === 7)?.unread_count,
    ).toBe(1)
    expect(
      result.current.sidebar?.feeds.find((feed) => feed.id === 1)?.unread_count,
    ).toBe(2)
    expect(result.current.sidebar?.saved_count).toBe(0)
    expect(result.current.sidebar?.saved_total).toBe(1)
    expect(result.current.error).toBeNull()
  })

  it('TestSavedClusterMemberReadDecrementsSavedCountWithoutReadingCluster', async () => {
    const savedMemberCluster: StreamItem = {
      ...clone(clusterItem),
      is_saved: true,
      articles: [
        { ...articleFixture(10, 1, 'Article Ten'), is_saved: true },
        articleFixture(11, 1, 'Article Eleven'),
      ],
    }
    const savedMemberSidebar: SidebarData = {
      ...clone(sidebarFixture),
      saved_count: 1,
      saved_total: 1,
    }
    installFetch(
      readerRoutes({
        'GET /api/sidebar': () => jsonResponse(clone(savedMemberSidebar)),
        'GET /api/stream': () =>
          jsonResponse({
            items: [savedMemberCluster],
            next_cursor: null,
            has_more: false,
          }),
        'POST /api/articles/10/read': () =>
          jsonResponse({ is_read: true, article_id: 10 }),
      }),
    )

    const { result } = await renderLoadedStore()
    await act(async () => {
      await result.current.toggleArticleRead(10, true)
    })

    expect(findItem(result.current.items, 'cluster', 100).is_read).toBe(false)
    expect(result.current.sidebar?.all_unread).toBe(2)
    expect(result.current.sidebar?.saved_count).toBe(0)
    expect(result.current.sidebar?.saved_total).toBe(1)
    expect(result.current.error).toBeNull()
  })

  it('TestSavedCountDecrementsOnlyForSavedMembersWhoseReadStateChanges', async () => {
    const partialCluster: StreamItem = {
      ...clone(clusterItem),
      is_saved: true,
      articles: [
        {
          ...articleFixture(10, 1, 'Article Ten'),
          is_read: true,
          is_saved: true,
        },
        {
          ...articleFixture(11, 1, 'Article Eleven'),
          is_saved: true,
        },
      ],
    }
    const partialSidebar: SidebarData = {
      ...clone(sidebarFixture),
      saved_count: 2,
      saved_total: 3,
    }
    installFetch(
      readerRoutes({
        'GET /api/sidebar': () => jsonResponse(clone(partialSidebar)),
        'GET /api/stream': () =>
          jsonResponse({
            items: [partialCluster],
            next_cursor: null,
            has_more: false,
          }),
        'POST /api/clusters/100/read': () =>
          jsonResponse({ is_read: true, article_id: 100 }),
      }),
    )

    const { result } = await renderLoadedStore()
    expect(result.current.sidebar?.saved_count).toBe(2)

    await act(async () => {
      await result.current.toggleClusterRead(100)
    })

    expect(result.current.sidebar?.saved_count).toBe(1)
    expect(result.current.sidebar?.saved_total).toBe(3)
    expect(result.current.error).toBeNull()
  })

  it('TestMarkingOneSavedMemberUnreadIncrementsSavedCountOnce', async () => {
    const fullyReadSavedCluster: StreamItem = {
      ...clone(clusterItem),
      is_read: true,
      is_saved: true,
      articles: [
        {
          ...articleFixture(10, 1, 'Article Ten'),
          is_read: true,
          is_saved: true,
        },
        {
          ...articleFixture(11, 1, 'Article Eleven'),
          is_read: true,
          is_saved: true,
        },
      ],
    }
    installFetch(
      readerRoutes({
        'GET /api/sidebar': () =>
          jsonResponse(
            clone({ ...sidebarFixture, saved_count: 0, saved_total: 2 }),
          ),
        'GET /api/stream': () =>
          jsonResponse({
            items: [fullyReadSavedCluster],
            next_cursor: null,
            has_more: false,
          }),
        'POST /api/articles/10/read': () =>
          jsonResponse({ is_read: false, article_id: 10 }),
      }),
    )

    const { result } = await renderLoadedStore()
    expect(result.current.sidebar?.saved_count).toBe(0)
    expect(result.current.sidebar?.saved_total).toBe(2)

    await act(async () => {
      await result.current.toggleArticleRead(10, false)
    })

    expect(findItem(result.current.items, 'cluster', 100).is_read).toBe(false)
    expect(result.current.sidebar?.saved_count).toBe(1)
    expect(result.current.sidebar?.saved_total).toBe(2)
    expect(result.current.error).toBeNull()
  })

  it('TestUnsaveRemovesManualBookmarkFromOfflineCacheAndPersistsRssUnsave', async () => {
    const offlineStore = createMemoryOfflineStore()
    const rssSaved: Article = {
      ...articleFixture(20, 2, 'Article Twenty'),
      is_saved: true,
      saved_at: '2026-11-28T10:00:00Z',
    }
    await offlineStore.saveArticles([manualArticleFixture, rssSaved])
    installFetch(
      readerRoutes({
        'GET /api/sidebar': () =>
          jsonResponse(
            clone({ ...sidebarFixture, saved_count: 2, saved_total: 2 }),
          ),
        'GET /api/stream': () =>
          jsonResponse({
            items: [clone(manualItemFixture), clone(articleItem)],
            next_cursor: null,
            has_more: false,
          }),
        'POST /api/articles/40/save': ({ init }) => {
          const body = JSON.parse(String(init?.body ?? '{}')) as {
            is_saved?: boolean
          }
          return jsonResponse({ article_id: 40, is_saved: body.is_saved === true })
        },
        'POST /api/articles/20/save': ({ init }) => {
          const body = JSON.parse(String(init?.body ?? '{}')) as {
            is_saved?: boolean
          }
          return jsonResponse({ article_id: 20, is_saved: body.is_saved === true })
        },
      }),
    )

    const { result } = renderHook(() => useReaderStore(offlineStore))
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    act(() => {
      result.current.selectScope('saved', null)
    })
    await act(async () => {
      await result.current.refresh()
    })

    await act(async () => {
      await result.current.toggleSave(40, false)
    })
    expect(await offlineStore.loadArticle(40)).toBeNull()

    await act(async () => {
      await result.current.toggleSave(20, false)
    })
    expect((await offlineStore.loadArticle(20))?.is_saved).toBe(false)

    const corpus = await offlineStore.loadCorpus()
    const saved = queryLocalStream(corpus, {
      scope: 'saved',
      sort: 'chrono',
      filter: 'all',
    })
    expect(saved.page.items.map((item) => item.id)).not.toContain(40)
    expect(saved.page.items.map((item) => item.id)).not.toContain(20)
  })

  it('TestOnlineUnsaveAndDeletePersistSidebarForOfflineSavedQueries', async () => {
    const offlineStore = createMemoryOfflineStore()
    const secondManual: Article = {
      ...manualArticleFixture,
      id: 41,
      guid: 'guid-41',
      url: 'https://example.com/41',
      title: 'Second bookmark',
      saved_at: '2026-11-28T08:00:00Z',
    }
    const secondManualItem: StreamItem = {
      ...manualItemFixture,
      id: 41,
      headline: 'Second bookmark',
      url: 'https://example.com/41',
      published_at: '2026-11-28T08:00:00Z',
      saved_at: '2026-11-28T08:00:00Z',
      articles: [secondManual],
    }
    await offlineStore.saveArticles([manualArticleFixture, secondManual])
    await offlineStore.saveSidebar({
      ...clone(sidebarFixture),
      saved_count: 2,
      saved_total: 2,
    })
    installFetch(
      readerRoutes({
        'GET /api/sidebar': () =>
          jsonResponse(
            clone({ ...sidebarFixture, saved_count: 2, saved_total: 2 }),
          ),
        'GET /api/stream': () =>
          jsonResponse({
            items: [clone(manualItemFixture), clone(secondManualItem)],
            next_cursor: null,
            has_more: false,
          }),
        'POST /api/articles/40/save': ({ init }) => {
          const body = JSON.parse(String(init?.body ?? '{}')) as {
            is_saved?: boolean
          }
          return jsonResponse({ article_id: 40, is_saved: body.is_saved === true })
        },
        'DELETE /api/saved/41': () => jsonResponse(null, 204),
      }),
    )
    const { result } = renderHook(() => useReaderStore(offlineStore))
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    act(() => {
      result.current.selectScope('saved', null)
    })
    await act(async () => {
      await result.current.refresh()
    })

    await offlineStore.enqueueMutation({
      kind: 'article_save',
      articleId: 40,
      isSaved: true,
    })
    await act(async () => {
      await result.current.toggleSave(40, false)
    })
    await act(async () => {
      await result.current.deleteSaved(41)
    })

    const mutationKeys = (await offlineStore.listMutations()).map((m) => m.key)
    expect(mutationKeys).not.toContain('article_save:40')
    expect(mutationKeys).not.toContain('article_save:41')
    const corpus = await offlineStore.loadCorpus()
    const saved = queryLocalStream(corpus, {
      scope: 'saved',
      sort: 'chrono',
      filter: 'all',
    })
    expect(saved.page.items).toEqual([])
    expect(saved.sidebar?.saved_count).toBe(0)
    expect(saved.sidebar?.saved_total).toBe(0)
  })

  it('counts every article when a grouped story with two saves is unsaved at once', async () => {
    const offlineStore = createMemoryOfflineStore()
    const counts = { saved_count: 2, saved_total: 2 }
    const second = { ...manualArticleFixture, id: 41, guid: 'guid-41' }
    const unsaved = ({ init }: { init?: RequestInit }) =>
      jsonResponse({ is_saved: JSON.parse(String(init?.body ?? '{}')).is_saved === true })
    installFetch(
      readerRoutes({
        'GET /api/sidebar': () => jsonResponse(clone({ ...sidebarFixture, ...counts })),
        'GET /api/stream': () =>
          jsonResponse({
            items: [clone(manualItemFixture), { ...clone(manualItemFixture), id: 41, articles: [second] }],
            next_cursor: null,
            has_more: false,
          }),
        'POST /api/articles/40/save': unsaved,
        'POST /api/articles/41/save': unsaved,
      }),
    )
    const { result } = renderHook(() => useReaderStore(offlineStore))
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    act(() => {
      result.current.selectScope('saved', null)
    })
    await act(async () => {
      await result.current.refresh()
    })
    expect(result.current.sidebar).toMatchObject(counts)

    await act(async () => {
      await Promise.all([40, 41].map((id) => result.current.toggleSave(id, false)))
    })

    expect(result.current.sidebar).toMatchObject({ saved_count: 0, saved_total: 0 })
    expect(await offlineStore.loadSidebar()).toMatchObject({ saved_count: 0, saved_total: 0 })
  })

  it('TestOfflineUnsaveReconcilesSavedCountsFromUntouchedCacheAndOutbox', async () => {
    const offlineStore = createMemoryOfflineStore()
    const secondManual: Article = {
      ...manualArticleFixture,
      id: 41,
      guid: 'guid-41',
      url: 'https://example.com/41',
      title: 'Second bookmark',
      saved_at: '2026-11-28T08:00:00Z',
    }
    await offlineStore.saveArticles([manualArticleFixture, secondManual])
    await offlineStore.saveSidebar({
      ...clone(sidebarFixture),
      saved_count: 2,
      saved_total: 2,
    })
    const onLineSpy = vi
      .spyOn(navigator, 'onLine', 'get')
      .mockImplementation(() => false)
    installFetch(readerRoutes())

    try {
      const { result } = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(result.current.authLoading).toBe(false))
      act(() => {
        result.current.selectScope('saved', null)
      })
      await act(async () => {
        await result.current.refresh()
      })
      expect(
        result.current.items.map((item) => item.id).sort(),
      ).toEqual([40, 41])

      await act(async () => {
        await result.current.toggleSave(40, false)
      })

      // The cached server article must stay untouched so the outbox mutation
      // alone drives both visibility and saved_count/saved_total deltas.
      expect(await offlineStore.loadArticle(40)).toMatchObject({ is_saved: true })
      const corpus = await offlineStore.loadCorpus()
      const saved = queryLocalStream(corpus, {
        scope: 'saved',
        sort: 'chrono',
        filter: 'all',
      })
      expect(saved.page.items.map((item) => item.id)).toEqual([41])
      expect(saved.sidebar?.saved_count).toBe(1)
      expect(saved.sidebar?.saved_total).toBe(1)
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestSaveUrlCachesManualItemPrependsInSavedScopeAndUpdatesCounts', async () => {
    const freshArticle: Article = {
      ...articleFixture(41, 9, 'Fresh bookmark'),
      feed_kind: 'manual',
      feed_title: 'Saved URLs',
      is_saved: true,
      saved_at: '2026-11-28T12:00:00Z',
      note: 'Queued read',
      extraction_status: 'ok',
    }
    let created = true
    let savedOnServer = false
    installFetch(
      readerRoutes({
        'GET /api/sidebar': () =>
          jsonResponse(
            clone({
              ...sidebarFixture,
              saved_count: savedOnServer ? 1 : 0,
              saved_total: savedOnServer ? 1 : 0,
            }),
          ),
        'POST /api/saved': () => {
          savedOnServer = true
          const response = jsonResponse(
            {
              article: clone(freshArticle),
              created,
              deduplicated: !created,
            },
            created ? 201 : 200,
          )
          created = false
          return response
        },
      }),
    )
    const { result } = renderHook(() => useReaderStore())
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    act(() => {
      result.current.selectScope('saved', null)
    })
    await act(async () => {
      await result.current.refresh()
    })
    expect(result.current.items.map((item) => item.id)).toEqual([100, 20])

    let saveResult: Awaited<ReturnType<typeof result.current.saveUrl>> | undefined
    await act(async () => {
      saveResult = await result.current.saveUrl({
        url: 'https://example.com/41',
        saved_via: 'web',
      })
    })

    expect(saveResult).toMatchObject({ created: true, deduplicated: false })
    expect(result.current.items[0]).toMatchObject({
      kind: 'article',
      id: 41,
      headline: 'Fresh bookmark',
      note: 'Queued read',
      feed_kind: 'manual',
    })
    expect(result.current.articles[41]?.saved_at).toBe(
      '2026-11-28T12:00:00Z',
    )
    await waitFor(() => expect(result.current.sidebar?.saved_count).toBe(1))
    expect(result.current.sidebar?.saved_total).toBe(1)

    // Re-saving the same URL keeps it at the top without double counting.
    await act(async () => {
      await result.current.saveUrl({ url: 'https://example.com/41' })
    })
    expect(result.current.items.filter((item) => item.id === 41)).toHaveLength(1)
    expect(result.current.items[0].id).toBe(41)
    expect(result.current.sidebar?.saved_count).toBe(1)
    expect(result.current.sidebar?.saved_total).toBe(1)
  })

  it('TestSaveUrlStartedBeforeSelectScopePrependsIntoCurrentSavedScope', async () => {
    const freshArticle: Article = {
      ...articleFixture(41, 9, 'Fresh bookmark'),
      feed_kind: 'manual',
      feed_title: 'Saved URLs',
      is_saved: true,
      saved_at: '2026-11-28T12:00:00Z',
      extraction_status: 'ok',
    }
    let resolveSave!: (response: Response) => void
    let savedOnServer = false
    const saveResponse = new Promise<Response>((resolve) => {
      resolveSave = resolve
    })
    installFetch(
      readerRoutes({
        'GET /api/sidebar': () =>
          jsonResponse(
            clone({
              ...sidebarFixture,
              saved_count: savedOnServer ? 1 : 0,
              saved_total: savedOnServer ? 1 : 0,
            }),
          ),
        'GET /api/stream': ({ url }) =>
          url.searchParams.get('scope') === 'saved'
            ? jsonResponse({
                items: [clone(manualItemFixture)],
                next_cursor: null,
                has_more: false,
              })
            : jsonResponse(clone(streamPageFixture)),
        'POST /api/saved': () => saveResponse,
      }),
    )
    const { result } = renderHook(() => useReaderStore())
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    // Prime the store on Front Page so the saveUrl closure captured below
    // still closes over the pre-switch scope.
    await act(async () => {
      await result.current.refresh()
    })
    expect(result.current.scope).toBe('frontpage')

    // App.tsx calls selectScope('saved') and then saveUrl on the *same*
    // pre-switch store object (QuickSwitcher and the PWA share target both
    // do this). Hold the POST open until the Saved stream has resolved.
    let savePromise: Promise<Awaited<ReturnType<typeof result.current.saveUrl>>> | undefined
    act(() => {
      result.current.selectScope('saved', null)
      savePromise = result.current.saveUrl({
        url: 'https://example.com/41',
        saved_via: 'web',
      })
    })
    await act(async () => {
      await result.current.refresh()
    })
    expect(result.current.items.map((item) => item.id)).toEqual([40])

    resolveSave(
      jsonResponse(
        { article: clone(freshArticle), created: true, deduplicated: false },
        201,
      ),
    )
    savedOnServer = true
    let saveResult: Awaited<ReturnType<typeof result.current.saveUrl>> | undefined
    await act(async () => {
      saveResult = await savePromise
    })

    expect(saveResult).toMatchObject({ created: true, deduplicated: false })
    expect(result.current.items[0]).toMatchObject({
      kind: 'article',
      id: 41,
      headline: 'Fresh bookmark',
      feed_kind: 'manual',
    })
    expect(result.current.articles[41]?.saved_at).toBe('2026-11-28T12:00:00Z')
    await waitFor(() => expect(result.current.sidebar?.saved_count).toBe(1))
  })

  it('TestSaveUrlDeduplicatedPersistsOfflineRefreshesSidebarAndSkipsPrependDuringSearch', async () => {
    const offlineStore = createMemoryOfflineStore()
    let savedOnServer = false
    const dedupArticle: Article = {
      ...articleFixture(41, 9, 'Deduplicated bookmark'),
      feed_kind: 'manual',
      feed_title: 'Saved URLs',
      is_saved: true,
      saved_at: '2026-11-28T12:00:00Z',
    }
    installFetch(
      readerRoutes({
        'GET /api/sidebar': () =>
          jsonResponse(
            clone({
              ...sidebarFixture,
              saved_count: savedOnServer ? 1 : 0,
              saved_total: savedOnServer ? 1 : 0,
            }),
          ),
        'POST /api/saved': () => {
          savedOnServer = true
          return jsonResponse({
            article: clone(dedupArticle),
            created: false,
            deduplicated: true,
          })
        },
      }),
    )

    const { result } = renderHook(() => useReaderStore(offlineStore))
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    act(() => {
      result.current.selectScope('saved', null)
    })
    await act(async () => {
      await result.current.refresh()
    })
    act(() => {
      result.current.setQuery('nothing matches')
    })
    const before = result.current.items.map((item) => `${item.kind}:${item.id}`)

    await act(async () => {
      await result.current.saveUrl({ url: 'https://example.com/41' })
    })

    expect(result.current.items.map((item) => `${item.kind}:${item.id}`)).toEqual(
      before,
    )
    expect((await offlineStore.loadArticle(41))?.title).toBe(
      'Deduplicated bookmark',
    )
    await waitFor(() => expect(result.current.sidebar?.saved_count).toBe(1))
    expect(result.current.sidebar?.saved_total).toBe(1)
  })

  it('TestUpdateSavedMetaAndRefetchSavedUpdateItemsAndCache', async () => {
    const offlineStore = createMemoryOfflineStore()
    const updatedArticle: Article = {
      ...articleFixture(20, 2, 'Renamed story'),
      is_saved: true,
      note: 'My note',
    }
    const refetchedArticle: Article = {
      ...updatedArticle,
      snippet: 'Fresh snippet',
      image_url: 'https://example.com/fresh.png',
      feed_title: 'Saved URLs',
      extraction_status: 'ok',
    }
    installFetch(
      readerRoutes({
        'PATCH /api/saved/20': () =>
          jsonResponse({ article: clone(updatedArticle) }),
        'POST /api/saved/20/refetch': () =>
          jsonResponse({ article: clone(refetchedArticle) }),
      }),
    )

    const { result } = renderHook(() => useReaderStore(offlineStore))
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    act(() => {
      result.current.selectScope('all', null)
    })
    await act(async () => {
      await result.current.refresh()
    })
    await act(async () => {
      await result.current.updateSavedMeta(20, {
        title: 'Renamed story',
        note: 'My note',
      })
    })
    expect(result.current.articles[20]).toMatchObject({
      title: 'Renamed story',
      note: 'My note',
    })
    expect(findItem(result.current.items, 'article', 20)).toMatchObject({
      headline: 'Renamed story',
      note: 'My note',
    })
    expect(await offlineStore.loadArticle(20)).toMatchObject({
      title: 'Renamed story',
      note: 'My note',
    })

    await act(async () => {
      await result.current.refetchSaved(20)
    })
    expect(result.current.articles[20]?.extraction_status).toBe('ok')
    expect(findItem(result.current.items, 'article', 20)).toMatchObject({
      headline: 'Renamed story',
      snippet: 'Fresh snippet',
      image_url: 'https://example.com/fresh.png',
      extraction_status: 'ok',
      feed_title: 'Saved URLs',
    })
    expect((await offlineStore.loadArticle(20))?.extraction_status).toBe('ok')
  })

  it('TestDeleteSavedRemovesManualItemAndUpdatesSavedCounts', async () => {
    const manualSidebar: SidebarData = {
      ...clone(sidebarFixture),
      saved_count: 1,
      saved_total: 1,
    }
    installFetch(
      readerRoutes({
        'GET /api/sidebar': () => jsonResponse(clone(manualSidebar)),
        'GET /api/stream': () =>
          jsonResponse({
            items: [clone(manualItemFixture)],
            next_cursor: null,
            has_more: false,
          }),
        'GET /api/articles/40': () =>
          jsonResponse(clone(manualArticleFixture)),
        'DELETE /api/saved/40': () => jsonResponse(null, 204),
      }),
    )

    const { result } = renderHook(() => useReaderStore())
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    act(() => {
      result.current.selectScope('saved', null)
    })
    await act(async () => {
      await result.current.refresh()
    })
    expect(result.current.items).toHaveLength(1)
    await act(async () => {
      await result.current.loadArticle(40)
    })
    expect(result.current.articles[40]?.feed_kind).toBe('manual')

    await act(async () => {
      await result.current.deleteSaved(40)
    })

    expect(result.current.items).toHaveLength(0)
    expect(result.current.articles[40]).toBeUndefined()
    expect(result.current.sidebar?.saved_count).toBe(0)
    expect(result.current.sidebar?.saved_total).toBe(0)
    expect(result.current.error).toBeNull()
  })

  it.each([
    { how: 'Delete', route: 'DELETE /api/saved/40', ok: () => jsonResponse(null, 204) },
    { how: 'unsaving', route: 'POST /api/articles/40/save', ok: () => jsonResponse({ article_id: 40, is_saved: false }) },
  ])('loads your tags again once $how has removed a saved page, and not when it fails', async ({ how, route, ok }) => {
    let respond = () => jsonResponse({ error: 'down' }, 500)
    installFetch(
      readerRoutes({
        'GET /api/stream': () =>
          jsonResponse({ items: [clone(manualItemFixture)], next_cursor: null, has_more: false }),
        [route]: () => respond(),
      }),
    )
    const tagsChanged = vi.fn()
    window.addEventListener(PERSONAL_TAGS_CHANGED, tagsChanged)
    const { result } = await renderLoadedStore()
    const remove = () => act(async () => {
      if (how === 'Delete') await result.current.deleteSaved(40).catch(() => {})
      else await result.current.toggleSave(40, false)
    })

    await remove()
    expect(tagsChanged).not.toHaveBeenCalled()
    expect(result.current.items).toHaveLength(1)
    respond = ok
    await remove()
    expect(tagsChanged).toHaveBeenCalledTimes(1)
    window.removeEventListener(PERSONAL_TAGS_CHANGED, tagsChanged)
  })

  it('TestOfflineDeleteSavedRemovesManualBookmarkAndQueuesUnsave', async () => {
    const offlineStore = createMemoryOfflineStore()
    await offlineStore.saveArticles([manualArticleFixture])
    await offlineStore.saveSidebar({
      ...sidebarFixture,
      saved_count: 1,
      saved_total: 1,
    })
    const onLineSpy = vi
      .spyOn(navigator, 'onLine', 'get')
      .mockImplementation(() => false)
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/sidebar': () =>
          jsonResponse(
            clone({ ...sidebarFixture, saved_count: 1, saved_total: 1 }),
          ),
        'GET /api/stream': () =>
          jsonResponse({
            items: [clone(manualItemFixture)],
            next_cursor: null,
            has_more: false,
          }),
      }),
    )

    try {
      const { result } = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(result.current.authLoading).toBe(false))
      act(() => {
        result.current.selectScope('saved', null)
      })
      await act(async () => {
        await result.current.refresh()
      })
      expect(result.current.items).toHaveLength(1)

      await act(async () => {
        await result.current.deleteSaved(40)
      })

      expect(result.current.items).toHaveLength(0)
      expect(result.current.articles[40]).toBeUndefined()
      expect(result.current.sidebar?.saved_count).toBe(0)
      expect(result.current.sidebar?.saved_total).toBe(0)
      expect(result.current.pendingSyncCount).toBe(1)
      expect(await offlineStore.listMutations()).toMatchObject([
        { kind: 'article_save', articleId: 40, isSaved: false },
      ])
      // The cached server row stays untouched; the outbox mutation alone
      // hides the bookmark and decrements the saved counts after reload.
      expect((await offlineStore.loadArticle(40))?.is_saved).toBe(true)
      const corpus = await offlineStore.loadCorpus()
      const saved = queryLocalStream(corpus, {
        scope: 'saved',
        sort: 'chrono',
        filter: 'all',
      })
      expect(saved.page.items).toEqual([])
      expect(saved.sidebar?.saved_count).toBe(0)
      expect(saved.sidebar?.saved_total).toBe(0)
      const deleteCalls = fetchMock.mock.calls.filter(
        ([input, init]) =>
          String(input) === '/api/saved/40' &&
          (init?.method ?? 'GET').toUpperCase() === 'DELETE',
      )
      expect(deleteCalls).toHaveLength(0)
    } finally {
      onLineSpy.mockRestore()
    }
  })
})
