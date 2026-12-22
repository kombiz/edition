import { jsonRequest, request } from './http'
import type { Article } from './stream'

export interface SaveResult {
  article_id?: number
  is_saved: boolean
}

export interface SaveUrlInput {
  url: string
  title?: string
  note?: string
  content_html?: string
  saved_via?: 'web' | 'shortcut' | 'share' | 'bookmarklet' | 'api'
  wait?: boolean
}

export interface SaveUrlResult {
  article: Article
  created: boolean
  deduplicated: boolean
}

export interface UpdateSavedInput {
  title?: string
  note?: string
}

export const savedApi = {
  setArticleSaved(id: number, isSaved: boolean): Promise<SaveResult> {
    return jsonRequest<SaveResult>(`/api/articles/${id}/save`, 'POST', {
      is_saved: isSaved,
    })
  },

  saveUrl: (input: SaveUrlInput) =>
    jsonRequest<SaveUrlResult>('/api/saved', 'POST', input),

  updateSaved: async (id: number, patch: UpdateSavedInput) =>
    (await jsonRequest<{ article: Article }>(`/api/saved/${id}`, 'PATCH', patch))
      .article,

  refetchSaved: async (id: number) =>
    (await request<{ article: Article }>(`/api/saved/${id}/refetch`, {
      method: 'POST',
    })).article,

  deleteSaved: (id: number) =>
    request<void>(`/api/saved/${id}`, { method: 'DELETE' }),
}
