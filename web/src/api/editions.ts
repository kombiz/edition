import { arrayOrEmpty, request } from './http'

export interface EditionTopicBrief {
  id: number
  edition_id: number
  topic_id?: number | null
  topic_name: string
  topic_slug: string
  topic_source: string
  sort_order: number
  summary_md: string
  summary_html: string
  cited_article_ids: number[]
  story_count: number
  unread_count: number
  is_dimmed: boolean
  feedback_value: -1 | 0 | 1
  created_at: string
}

export interface EditionSummary {
  id: number
  cadence: string
  title: string
  period_start: string
  period_end: string
  source_article_count: number
  created_at: string
}

export interface Edition extends EditionSummary {
  summary_md: string
  summary_html: string
  topic_briefs: EditionTopicBrief[]
}

export interface LatestEditionResponse {
  edition: Edition | null
  generating: boolean
  ai_enabled: boolean
}

export interface WeeklyBriefing {
  stories: {
    kind: 'article' | 'cluster'
    id: number
    subjects: string[]
    headline: string
    excerpt?: string
    source_url: string
    source_name: string
    discussion?: { url: string; handle: string }[]
  }[]
}

function normalizeEdition(edition: Edition): Edition {
  return {
    ...edition,
    topic_briefs: arrayOrEmpty(edition.topic_briefs).map((brief) => ({
      ...brief,
      cited_article_ids: arrayOrEmpty(brief.cited_article_ids),
    })),
  }
}

export const editionsApi = {
  async getLatestEdition(): Promise<LatestEditionResponse> {
    const data = await request<LatestEditionResponse>('/api/editions/latest')
    return {
      edition: data.edition ? normalizeEdition(data.edition) : null,
      generating: Boolean(data.generating),
      ai_enabled: Boolean(data.ai_enabled),
    }
  },

  async listEditions(): Promise<EditionSummary[]> {
    return arrayOrEmpty(await request<EditionSummary[]>('/api/editions'))
  },

  async getEdition(id: number): Promise<Edition> {
    return normalizeEdition(await request<Edition>(`/api/editions/${id}`))
  },

  refreshEdition(): Promise<{ status: string }> {
    return request<{ status: string }>('/api/editions/refresh', {
      method: 'POST',
    })
  },

  getWeeklyBriefing(signal: AbortSignal): Promise<WeeklyBriefing> {
    return request<WeeklyBriefing>('/api/weekly-briefing', { signal })
  },
}
