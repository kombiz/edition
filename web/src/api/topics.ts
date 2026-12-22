import { jsonRequest, request } from './http'

export interface SidebarTopic {
  id: number
  slug: string
  name: string
  description: string
  source?: 'auto' | 'manual'
  prompt?: string
  unread_count: number
  feedback_value: -1 | 0 | 1
  is_dimmed: boolean
  sort_score: number
}

export interface TopicRecord {
  id: number
  slug: string
  name: string
  description: string
  source: 'auto' | 'manual'
  prompt?: string
  status: string
}

export interface TopicPreviewArticle {
  id: number
  title: string
  feed_title: string
  url: string
  snippet?: string
  published_at: string
  confidence: number
}

export interface TopicPreview {
  matches: TopicPreviewArticle[]
  scanned_count: number
  total_recent: number
  lookback_days: number
}

export interface TopicCreateInput {
  name: string
  prompt: string
}

export interface TopicPatch {
  name?: string
  prompt?: string
}

export interface SubjectFollows {
  topics: number[]
  tags: string[]
}

export interface TagRule {
  slug: string
  alias_of?: string
  parent_slug?: string
}

export interface TagReview {
  candidates: string[]
  rules: TagRule[]
  last_review?: string
  due: boolean
}

export const topicsApi = {
  createTopic(input: TopicCreateInput): Promise<TopicRecord> {
    return jsonRequest<TopicRecord>('/api/topics', 'POST', input)
  },

  previewTopic(
    input: TopicCreateInput,
    opts?: { signal?: AbortSignal },
  ): Promise<TopicPreview> {
    return request<TopicPreview>('/api/topics/preview', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(input),
      signal: opts?.signal,
    })
  },

  updateTopic(id: number, patch: TopicPatch): Promise<TopicRecord> {
    return jsonRequest<TopicRecord>(`/api/topics/${id}`, 'PATCH', patch)
  },

  deleteTopic(id: number): Promise<void> {
    return request<void>(`/api/topics/${id}`, { method: 'DELETE' })
  },

  getSubjectFollows(signal: AbortSignal): Promise<SubjectFollows> {
    return request<SubjectFollows>('/api/subject-follows', { signal })
  },

  setSubjectFollow(kind: 'topic' | 'tag', subject: number | string, following: boolean): Promise<void> {
    return request<void>(`/api/subject-follows/${kind}/${encodeURIComponent(subject)}`, {
      method: following ? 'PUT' : 'DELETE',
    })
  },

  getTagReview(signal?: AbortSignal): Promise<TagReview> {
    return request<TagReview>('/api/settings/tag-review', { signal })
  },

  saveTagRule(rule: TagRule): Promise<void> {
    return jsonRequest<void>('/api/settings/tag-review/rule', 'PUT', rule)
  },

  finishTagReview(): Promise<void> {
    return request<void>('/api/settings/tag-review/finish', { method: 'POST' })
  },
}
