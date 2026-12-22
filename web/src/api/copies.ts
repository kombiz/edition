import { request } from './http'

export interface StoryCopySummary {
  id: number
  kind: 'cluster' | 'article'
  target_id: number
  version: number
  title: string
  tags: string[]
  source_count: number
  reaction_count: number
  /** False once cleanup has removed the story this copy came from. */
  live: boolean
  created_at: string
  match?: { kind: 'summary' | 'source' | 'reaction'; title: string; author: string; url: string; snippet: string }
}

export interface StoryCopyPart {
  title?: string
  url: string
  publisher: string
  author?: string
  published_at?: string
  body: string
  kept?: 'article' | 'feed' | 'link'
  quoted_author?: string
  quoted_text?: string
  quoted_url?: string
}

export interface StoryCopy extends StoryCopySummary {
  summary_html: string
  sources: StoryCopyPart[]
  reactions: StoryCopyPart[]
}

export const copiesApi = {
  saveStoryCopy: (kind: 'cluster' | 'article', id: number): Promise<{ copy: StoryCopy; created: boolean }> =>
    request(`/api/stories/${kind}/${id}/copies`, { method: 'POST' }),
  listStoryCopies: async (query: string, signal: AbortSignal): Promise<StoryCopySummary[]> =>
    (await request<{ items: StoryCopySummary[] }>(`/api/copies${query ? `?q=${encodeURIComponent(query)}` : ''}`, { signal })).items,
  getStoryCopy: async (id: number, signal: AbortSignal): Promise<StoryCopy> =>
    (await request<{ copy: StoryCopy }>(`/api/copies/${id}`, { signal })).copy,
  deleteStoryCopy: (id: number): Promise<void> =>
    request<void>(`/api/copies/${id}`, { method: 'DELETE' }),
}
