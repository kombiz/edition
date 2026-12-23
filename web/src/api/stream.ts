import { arrayOrEmpty, jsonRequest, request } from './http'
import { normalizeStoryVoices } from './social'
import type { StoryVoicesSummary } from './social'

export interface TopicBadge {
  id: number
  slug: string
  name: string
  confidence: number
}

export interface Article {
  ai_headline?: string
  ai_tags?: string[]
  my_tags?: string[]
  id: number
  feed_id: number
  feed_title: string
  feed_kind?: string
  guid: string
  url: string
  canonical_url?: string
  linked_urls?: string[]
  preview_html?: string
  image_url?: string
  title: string
  author?: string
  content_html?: string
  content_text?: string
  extracted_html?: string
  extracted_text?: string
  extraction_status?: string
  snippet?: string
  published_at: string
  fetched_at: string
  is_read: boolean
  is_saved: boolean
  is_tracked?: boolean
  saved_at?: string | null
  note?: string
  extraction_error?: string
  is_dimmed: boolean
  affinity_score: number
  feedback_value: -1 | 0 | 1
  topics: TopicBadge[]
  social_link_platforms?: string[]
}

export interface StoryUpdates {
  article_ids?: number[]
  post_ids?: number[]
  through: string
}

export interface StreamItem {
  followed_subjects?: string[]
  updates?: StoryUpdates
  ai_headline?: string
  ai_tags?: string[]
  my_tags?: string[]
  kind: 'cluster' | 'article'
  id: number
  headline: string
  overview_html?: string
  preview_html?: string
  image_url?: string
  snippet?: string
  published_at: string
  feed_id?: number
  feed_title?: string
  feed_kind?: string
  url?: string
  author?: string
  is_read: boolean
  is_saved: boolean
  is_tracked?: boolean
  saved_at?: string | null
  note?: string
  extraction_status?: string
  is_dimmed: boolean
  affinity_score: number
  rank_score: number
  feedback_value: -1 | 0 | 1
  distinct_feed_count: number
  article_count: number
  share_count?: number
  topics: TopicBadge[]
  articles: Article[]
  voices?: StoryVoicesSummary
  /** In a list filtered by tag: what put the story there. */
  tag_match?: { kind: 'mine' | 'ai' | 'topic'; name: string }
  /** On a Saved search result: the comment that matched. */
  match?: { author: string; url: string; snippet: string }
}

export type StreamScope = 'frontpage' | 'all' | 'topic' | 'feed' | 'saved' | 'social' | 'tracked'

export type StreamSort = 'ranked' | 'chrono' | 'shares'

export type ShareWindow = '6h' | '24h' | '7d'

export type StreamFilter = 'unread' | 'all' | 'updates'

export interface StreamPage {
  items: StreamItem[]
  next_cursor?: string
  has_more: boolean
}

export interface StreamQuery {
  tag?: string
  scope: StreamScope
  id?: number | null
  sort?: StreamSort
  window?: ShareWindow
  filter?: StreamFilter
  q?: string
  cursor?: string
  limit?: number
}

export type CoverageKind = 'cluster' | 'article'

export interface PreviousCoverageItem {
  kind: CoverageKind
  id: number
  article_id: number
  headline: string
  feed_title: string
  source_count: number
  url: string
  snippet: string
  published_at: string
  is_read: boolean
  confidence: number
}

export interface PreviousCoverage {
  items: PreviousCoverageItem[]
  cached: boolean
  embedded_coverage_pct: number
}

export interface MarkAllReadResponse {
  affected_article_ids: number[]
}

export interface MarkAllReadRequest {
  scope: StreamScope
  id?: number | null
  before_timestamp: string
  all?: boolean
}

export interface FeedbackResponse {
  target_type: 'article' | 'cluster' | 'topic'
  target_id: number
  value: -1 | 0 | 1
  is_dimmed: boolean
}

export interface ReadStateResult {
  is_read: boolean
  article_id?: number
  cluster_id?: number
  affected_article_ids?: number[]
}

export interface BulkReadResult {
  updated?: number
  affected_article_ids?: number[]
}

function normalizeStreamItem(item: StreamItem): StreamItem {
  return {
    ...item,
    articles: arrayOrEmpty(item.articles),
    topics: arrayOrEmpty(item.topics),
    ...(item.voices ? { voices: normalizeStoryVoices(item.voices) } : {}),
  }
}

function normalizeCoverage(coverage: PreviousCoverage): PreviousCoverage {
  return {
    ...coverage,
    items: arrayOrEmpty(coverage.items),
  }
}

export const streamApi = {
  async getStream(query: StreamQuery, signal?: AbortSignal): Promise<StreamPage> {
    const params = new URLSearchParams()
    params.set('scope', query.scope)
    if (query.id !== undefined && query.id !== null) {
      params.set('id', String(query.id))
    }
    if (query.sort !== undefined) {
      params.set('sort', query.sort)
    }
    if (query.sort === 'shares' && query.window) {
      params.set('window', query.window)
    }
    if (query.filter !== undefined) {
      params.set('filter', query.filter)
    }
    if (query.q !== undefined) {
      params.set('q', query.q)
    }
    if (query.tag) {
      params.set('tag', query.tag)
    }
    if (query.cursor !== undefined) {
      params.set('cursor', query.cursor)
    }
    if (query.limit !== undefined) {
      params.set('limit', String(query.limit))
    }
    const page = await request<StreamPage>(`/api/stream?${params.toString()}`, { signal })
    return {
      items: arrayOrEmpty(page.items).map(normalizeStreamItem),
      next_cursor: page.next_cursor ?? undefined,
      has_more: Boolean(page.has_more),
    }
  },

  getArticle(id: number): Promise<Article> {
    return request<Article>(`/api/articles/${id}`)
  },

  async getClusterPreviousCoverage(
    id: number,
    refresh = false,
  ): Promise<PreviousCoverage> {
    return normalizeCoverage(
      await request<PreviousCoverage>(
        `/api/clusters/${id}/previous-coverage${refresh ? '?refresh=1' : ''}`,
      ),
    )
  },

  async getArticlePreviousCoverage(
    id: number,
    refresh = false,
  ): Promise<PreviousCoverage> {
    return normalizeCoverage(
      await request<PreviousCoverage>(
        `/api/articles/${id}/previous-coverage${refresh ? '?refresh=1' : ''}`,
      ),
    )
  },

  setArticleRead(id: number, isRead: boolean): Promise<ReadStateResult> {
    return jsonRequest<ReadStateResult>(`/api/articles/${id}/read`, 'POST', {
      is_read: isRead,
    })
  },

  setClusterRead(id: number, isRead: boolean): Promise<ReadStateResult> {
    return jsonRequest<ReadStateResult>(`/api/clusters/${id}/read`, 'POST', {
      is_read: isRead,
    })
  },

  markAllRead(payload: MarkAllReadRequest): Promise<MarkAllReadResponse> {
    return jsonRequest<MarkAllReadResponse>('/api/stream/mark-all-read', 'POST', payload)
  },

  setArticlesRead(articleIds: number[], isRead: boolean): Promise<BulkReadResult> {
    return jsonRequest<BulkReadResult>('/api/articles/read-bulk', 'POST', {
      article_ids: articleIds,
      is_read: isRead,
    })
  },

  setFeedback(
    targetType: 'article' | 'cluster' | 'topic',
    targetId: number,
    value: -1 | 0 | 1,
  ): Promise<FeedbackResponse> {
    return jsonRequest<FeedbackResponse>('/api/feedback', 'POST', {
      target_type: targetType,
      target_id: targetId,
      value,
    })
  },
}
