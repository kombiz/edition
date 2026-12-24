import { arrayOrEmpty, jsonRequest, request } from './http'

export interface Features {
  list_view: boolean
  story_copies: boolean
  intaked: boolean
  intaked_read: boolean
  weekly_briefing: boolean
  tag_taxonomy: boolean
  subject_follows: boolean
  social_brief: boolean
  followed_updates: boolean
  story_graph: boolean
  tracked_updates: boolean
  ai_headlines: boolean
  ai_tags: boolean
  pinned_views: boolean
  personal_tags: boolean
  social_most_shared: boolean
  story_archive: boolean
  story_archive_full_text: boolean
  exporters: ('markdown' | 'karakeep' | 'webhook')[]
  karakeep_mode: '' | 'note' | 'list'
  karakeep_archive_read: boolean
  karakeep_notes: boolean
}

export interface HealthStatus {
  status: string
  version?: string
  db_ok: boolean
  pending_jobs: number
  feed_count: number
  article_count: number
  last_cluster_run?: string
}

export interface PromptSetting {
  key: string
  title: string
  description: string
  output_contract: string
  default_prompt: string
  prompt: string
  is_custom: boolean
  updated_at?: string
}

export interface PromptSettingsResponse {
  prompts: PromptSetting[]
}

export const settingsApi = {
  getFeatures(signal: AbortSignal): Promise<Features> {
    return request<Features>('/api/features', { signal })
  },

  getHealth(): Promise<HealthStatus> {
    return request<HealthStatus>('/api/health')
  },

  async getPrompts(): Promise<PromptSetting[]> {
    const data = await request<PromptSettingsResponse>('/api/settings/prompts')
    return arrayOrEmpty(data.prompts)
  },

  updatePrompt(key: string, prompt: string): Promise<PromptSetting> {
    return jsonRequest<PromptSetting>(
      `/api/settings/prompts/${encodeURIComponent(key)}`,
      'PUT',
      { prompt },
    )
  },

  resetPrompt(key: string): Promise<PromptSetting> {
    return request<PromptSetting>(
      `/api/settings/prompts/${encodeURIComponent(key)}`,
      { method: 'DELETE' },
    )
  },
}
