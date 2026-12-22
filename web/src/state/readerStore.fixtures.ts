import { act, renderHook, waitFor } from '@testing-library/react'
import { expect, vi } from 'vitest'
import type {
  Article,
  AuthStatus,
  Edition,
  PreviousCoverage,
  SidebarData,
  StreamItem,
  StreamPage,
  TopicBadge,
} from '../api/types'
import { useReaderStore } from './readerStore'

export type FetchRoute = (context: { url: URL; init?: RequestInit }) => Response | Promise<Response>
export type Routes = Record<string, FetchRoute>

export function clone<T>(value: T): T {
  return JSON.parse(JSON.stringify(value)) as T
}

export function jsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: async () => body,
  } as unknown as Response
}

export function installFetch(routes: Routes) {
  const mock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const raw =
      typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url
    const url = new URL(raw, 'http://localhost')
    const method = (init?.method ?? 'GET').toUpperCase()
    const key = `${method} ${url.pathname}`
    const route = routes[key]
    if (!route) {
      return Promise.reject(new Error(`No mock route for ${key}`))
    }
    return Promise.resolve(route({ url, init }))
  })
  vi.stubGlobal('fetch', mock)
  return mock
}

export function postBodies(
  fetchMock: ReturnType<typeof installFetch>,
  path: string,
): unknown[] {
  return fetchMock.mock.calls
    .filter(
      ([input, init]) =>
        String(input) === path &&
        (init?.method ?? 'GET').toUpperCase() === 'POST',
    )
    .map(([, init]) => JSON.parse(String(init?.body)))
}

export function streamCalls(fetchMock: ReturnType<typeof installFetch>) {
  return fetchMock.mock.calls.filter(([input]) =>
    String(input).startsWith('/api/stream'),
  )
}

export const authFixture: AuthStatus = { auth_enabled: false, authenticated: true }

export function topicBadge(id: number, slug: string, name: string): TopicBadge {
  return { id, slug, name, confidence: 0.9 }
}

export function articleFixture(id: number, feedId: number, title: string): Article {
  return {
    id,
    feed_id: feedId,
    feed_title: `Feed ${feedId}`,
    guid: `guid-${id}`,
    url: `https://example.com/${id}`,
    title,
    published_at: '2026-11-27T10:00:00Z',
    fetched_at: '2026-11-27T10:05:00Z',
    is_read: false,
    is_saved: false,
    is_dimmed: false,
    affinity_score: 0,
    feedback_value: 0,
    topics: [],
  }
}

export const nixieBadge = topicBadge(7, 'nixie', 'Nixie')
export const otherBadge = topicBadge(9, 'other', 'Other')

export const sidebarFixture: SidebarData = {
  all_unread: 2,
  saved_count: 0,
  saved_total: 0,
  topics: [
    {
      id: 7,
      slug: 'nixie',
      name: 'Nixie',
      description: '',
      unread_count: 1,
      feedback_value: 0,
      is_dimmed: false,
      sort_score: 1,
    },
    {
      id: 9,
      slug: 'other',
      name: 'Other',
      description: '',
      unread_count: 1,
      feedback_value: 0,
      is_dimmed: false,
      sort_score: 1,
    },
  ],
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
      id: 2,
      kind: 'rss',
      title: 'Feed Two',
      url: 'https://example.com/two',
      unread_count: 1,
      error_count: 0,
      paused: false,
    },
  ],
  categories: [],
}

export const clusterItem: StreamItem = {
  kind: 'cluster',
  id: 100,
  headline: 'Cluster One',
  published_at: '2026-11-27T10:00:00Z',
  is_read: false,
  is_saved: false,
  is_dimmed: false,
  affinity_score: 0.5,
  rank_score: 0.9,
  feedback_value: 0,
  distinct_feed_count: 1,
  article_count: 2,
  topics: [nixieBadge],
  articles: [articleFixture(10, 1, 'Article Ten'), articleFixture(11, 1, 'Article Eleven')],
}

export const articleItem: StreamItem = {
  kind: 'article',
  id: 20,
  headline: 'Article Twenty',
  published_at: '2026-11-27T09:00:00Z',
  feed_id: 2,
  feed_title: 'Feed Two',
  url: 'https://example.com/20',
  is_read: false,
  is_saved: false,
  is_dimmed: false,
  affinity_score: 0.2,
  rank_score: 0.4,
  feedback_value: 0,
  distinct_feed_count: 1,
  article_count: 1,
  topics: [otherBadge],
  articles: [articleFixture(20, 2, 'Article Twenty')],
}

export const manualArticleFixture: Article = {
  ...articleFixture(40, 3, 'Manual bookmark'),
  feed_kind: 'manual',
  feed_title: 'Saved URLs',
  is_saved: true,
  saved_at: '2026-11-28T09:00:00Z',
  note: 'Later',
  extraction_status: 'ok',
  topics: [nixieBadge],
}

export const manualItemFixture: StreamItem = {
  kind: 'article',
  id: 40,
  headline: 'Manual bookmark',
  published_at: '2026-11-28T09:00:00Z',
  feed_id: 3,
  feed_title: 'Saved URLs',
  feed_kind: 'manual',
  url: 'https://example.com/40',
  is_read: false,
  is_saved: true,
  saved_at: '2026-11-28T09:00:00Z',
  note: 'Later',
  extraction_status: 'ok',
  is_dimmed: false,
  affinity_score: 0,
  rank_score: 0.2,
  feedback_value: 0,
  distinct_feed_count: 1,
  article_count: 1,
  topics: [nixieBadge],
  articles: [manualArticleFixture],
}

export const streamPageFixture: StreamPage = {
  items: [clusterItem, articleItem],
  next_cursor: 'cursor-1',
  has_more: true,
}

export function standaloneItem(id: number, feedId: number): StreamItem {
  return {
    kind: 'article',
    id,
    headline: `Standalone ${id}`,
    published_at: '2026-11-27T09:00:00Z',
    feed_id: feedId,
    feed_title: `Feed ${feedId}`,
    url: `https://example.com/${id}`,
    is_read: false,
    is_saved: false,
    is_dimmed: false,
    affinity_score: 0.1,
    rank_score: 0.1,
    feedback_value: 0,
    distinct_feed_count: 1,
    article_count: 1,
    topics: [],
    articles: [],
  }
}

export function makeEdition(id: number, overrides: Partial<Edition> = {}): Edition {
  return {
    id,
    cadence: 'edition',
    title: `Edition ${id}`,
    period_start: '2026-11-28T00:00:00Z',
    period_end: '2026-11-29T00:00:00Z',
    source_article_count: 12,
    created_at: '2026-11-29T00:05:00Z',
    summary_md: 'Morning summary',
    summary_html: '<p>Morning summary</p>',
    topic_briefs: [],
    ...overrides,
  }
}

export const previousCoverageFixture: PreviousCoverage = {
  items: [
    {
      kind: 'cluster',
      id: 55,
      article_id: 550,
      headline: 'Earlier Coverage',
      feed_title: 'History Feed',
      source_count: 2,
      url: 'https://example.com/earlier',
      snippet: 'Earlier snippet',
      published_at: '2026-11-01T09:00:00Z',
      is_read: false,
      confidence: 0.88,
    },
  ],
  cached: true,
  embedded_coverage_pct: 42,
}

export function readerRoutes(overrides: Routes = {}): Routes {
  return {
    'GET /api/auth/status': () => jsonResponse(clone(authFixture)),
    'GET /api/sidebar': () => jsonResponse(clone(sidebarFixture)),
    'GET /api/stream': () => jsonResponse(clone(streamPageFixture)),
    'GET /api/editions/latest': () =>
      jsonResponse({ edition: null, generating: false, ai_enabled: true }),
    'GET /api/editions': () => jsonResponse([]),
    ...overrides,
  }
}

export async function renderLoadedStore() {
  const hook = renderHook(() => useReaderStore())
  await waitFor(() => expect(hook.result.current.authLoading).toBe(false))
  act(() => {
    hook.result.current.selectScope('all', null)
  })
  await act(async () => {
    await hook.result.current.refresh()
  })
  return hook
}

export function findItem(items: StreamItem[], kind: StreamItem['kind'], id: number): StreamItem {
  const item = items.find((candidate) => candidate.kind === kind && candidate.id === id)
  if (!item) {
    throw new Error(`Expected ${kind} ${id} in stream`)
  }
  return item
}
