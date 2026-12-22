import { request } from './http'
import type { Edition } from './editions'
import type { SidebarData } from './feeds'
import type { Article, TopicBadge } from './stream'

export interface SyncCluster {
  id: number
  headline: string
  overview_html?: string
  image_url?: string
  published_at: string
  updated_at: string
  is_read: boolean
  is_saved: boolean
  is_dimmed: boolean
  affinity_score: number
  feedback_value: -1 | 0 | 1
  distinct_feed_count: number
  article_count: number
  topics?: TopicBadge[]
  article_ids: number[]
}

export interface SyncSnapshot {
  server_time: string
  full: boolean
  sidebar: SidebarData | null
  latest_edition?: Edition | null
  clusters: SyncCluster[]
  active_cluster_ids: number[]
  articles: Article[]
}

export interface SyncMeta {
  cursor: string | null
  lastSyncedAt: string | null
  articleCount: number
  clusterCount: number
}

export const syncApi = {
  async getSync(opts?: { since?: string | null; limit?: number }): Promise<SyncSnapshot> {
    const params = new URLSearchParams()
    if (opts?.since) {
      params.set('since', opts.since)
    }
    if (opts?.limit !== undefined) {
      params.set('limit', String(opts.limit))
    }
    const suffix = params.toString()
    return request<SyncSnapshot>(suffix ? `/api/sync?${suffix}` : '/api/sync')
  },
}
