import { arrayOrEmpty, jsonRequest, request } from './http'

export type IntakedSearchMode = 'hybrid' | 'keyword' | 'semantic'

export interface IntakedSourceCount {
  source: string
  count: number
  estimated?: boolean
}

export interface IntakedSearchHit {
  document_id: string
  source: string
  title: string
  snippet: string
  url?: string
  intaked_url: string
  similarity: number
  snippet_source?: string
}

export interface IntakedSearchResponse {
  query: string
  mode: string
  source?: string
  items: IntakedSearchHit[]
}

export interface IntakedDocument {
  document_id: string
  source: string
  title: string
  url?: string
  author?: string
  published_at?: string
  ingested_at?: string
  summary?: string
  tags: string[]
  text: string
  text_bytes: number
  word_count?: number
  truncated?: boolean
  intaked_url: string
}

export interface IntakedSettings {
  /** Tracked stories go to intaked without asking. */
  auto_send: boolean
}

export const intakedApi = {
  getIntakedSettings: (signal?: AbortSignal): Promise<IntakedSettings> =>
    request<IntakedSettings>('/api/settings/intaked', { signal }),
  saveIntakedSettings: (settings: IntakedSettings): Promise<IntakedSettings> =>
    jsonRequest<IntakedSettings>('/api/settings/intaked', 'PUT', settings),

  async getIntakedSources(signal?: AbortSignal): Promise<IntakedSourceCount[]> {
    const data = await request<{ sources?: IntakedSourceCount[] }>('/api/intaked/sources', { signal })
    return arrayOrEmpty(data.sources)
  },

  async searchIntaked(
    params: { query: string; source?: string; mode?: IntakedSearchMode; limit?: number },
    signal?: AbortSignal,
  ): Promise<IntakedSearchResponse> {
    const query = new URLSearchParams({ q: params.query })
    if (params.source) query.set('source', params.source)
    if (params.mode) query.set('mode', params.mode)
    if (params.limit) query.set('limit', String(params.limit))
    const data = await request<IntakedSearchResponse>(`/api/intaked/search?${query.toString()}`, { signal })
    return {
      ...data,
      items: arrayOrEmpty(data.items),
    }
  },

  async getIntakedDocument(id: string, signal?: AbortSignal): Promise<IntakedDocument> {
    const data = await request<{ document: IntakedDocument }>(
      `/api/intaked/documents/${encodeURIComponent(id)}`,
      { signal },
    )
    return {
      ...data.document,
      tags: arrayOrEmpty(data.document.tags),
    }
  },
}
