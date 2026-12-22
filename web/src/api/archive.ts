import { jsonRequest, request } from './http'

export interface StoryMarkdown {
  kind: 'cluster' | 'article'
  id: number
  title: string
  filename: string
  summary?: string
  markdown: string
  content_hash: string
  topics?: string[]
  source_count: number
  voice_count: number
}

export interface TrackedStory {
  kind: 'cluster' | 'article'
  id: number
  title: string
  filename: string
  karakeep_bookmark_id?: string
  karakeep_configured: boolean
  last_synced_at?: string
  last_error?: string
  source_count?: number
  voice_count?: number
}

export const archiveApi = {
  getStoryMarkdown: (kind: 'cluster' | 'article', id: number): Promise<StoryMarkdown> =>
    request<StoryMarkdown>(`/api/stories/${kind}/${id}/markdown`),
  markStoryUpdatesSeen: (kind: 'cluster' | 'article', id: number, through: string): Promise<void> =>
    jsonRequest<void>(`/api/stories/${kind}/${id}/updates/seen`, 'POST', { through }),
  trackStory: (kind: 'cluster' | 'article', id: number): Promise<TrackedStory> =>
    request<TrackedStory>(`/api/stories/${kind}/${id}/track`, { method: 'POST' }),
  untrackStory: (kind: 'cluster' | 'article', id: number): Promise<{ tracked: boolean }> =>
    request<{ tracked: boolean }>(`/api/stories/${kind}/${id}/track`, { method: 'DELETE' }),
}
