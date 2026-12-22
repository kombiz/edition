import { ApiError, arrayOrEmpty, jsonRequest, request } from './http'
import type { SidebarTopic } from './topics'

export interface Category {
  id: number
  name: string
}

export interface SidebarFeed {
  id: number
  kind: string
  title: string
  url: string
  category_id?: number
  category_name?: string
  unread_count: number
  last_error?: string
  error_count: number
  paused: boolean
}

export interface SidebarData {
  all_unread: number
  saved_count: number
  saved_total?: number
  social_unread?: number
  social_connected?: boolean
  topics: SidebarTopic[]
  feeds: SidebarFeed[]
  categories: Category[]
}

export interface DiscoveredFeed {
  url: string
  title: string
  type: string
}

export interface FeedCreateInput {
  url: string
  title?: string
  category_id?: number | null
}

export interface FeedPatch {
  title?: string
  url?: string
  paused?: boolean
  category_id?: number | null
  category_name?: string
  clear_category?: boolean
}

function unwrapFeed(
  data: SidebarFeed | SidebarFeed[] | { feed?: SidebarFeed | null },
): SidebarFeed {
  if (Array.isArray(data)) {
    const feed = data[0]
    if (!feed) {
      throw new ApiError(502, 'Feed response was empty')
    }
    return feed
  }
  if ('feed' in data) {
    if (data.feed) {
      return data.feed
    }
    throw new ApiError(502, 'Feed response was empty')
  }
  return data as SidebarFeed
}

export const feedsApi = {
  async getSidebar(): Promise<SidebarData> {
    const data = await request<SidebarData>('/api/sidebar')
    return {
      ...data,
      topics: arrayOrEmpty(data.topics),
      feeds: arrayOrEmpty(data.feeds),
      categories: arrayOrEmpty(data.categories),
    }
  },

  async getFeeds(): Promise<{ feeds: SidebarFeed[]; categories: Category[] }> {
    const data = await request<
      { feeds?: SidebarFeed[] | null; categories?: Category[] | null } | SidebarFeed[]
    >('/api/feeds')
    if (Array.isArray(data)) {
      return { feeds: data, categories: [] }
    }
    return {
      feeds: arrayOrEmpty(data.feeds),
      categories: arrayOrEmpty(data.categories),
    }
  },

  async discoverFeeds(url: string): Promise<DiscoveredFeed[]> {
    const data = await jsonRequest<DiscoveredFeed[] | { feeds?: DiscoveredFeed[] | null }>(
      '/api/feeds/discover',
      'POST',
      { url },
    )
    if (Array.isArray(data)) {
      return data
    }
    return arrayOrEmpty(data.feeds)
  },

  async createFeed(input: FeedCreateInput): Promise<SidebarFeed> {
    const data = await jsonRequest<
      SidebarFeed | SidebarFeed[] | { feed?: SidebarFeed | null }
    >('/api/feeds', 'POST', input)
    return unwrapFeed(data)
  },

  async updateFeed(id: number, patch: FeedPatch): Promise<SidebarFeed> {
    const data = await jsonRequest<
      SidebarFeed | SidebarFeed[] | { feed?: SidebarFeed | null }
    >(`/api/feeds/${id}`, 'PATCH', patch)
    return unwrapFeed(data)
  },

  deleteFeed(id: number): Promise<void> {
    return request<void>(`/api/feeds/${id}`, { method: 'DELETE' })
  },

  importOPML(file: File): Promise<{ imported: number }> {
    const form = new FormData()
    form.append('file', file)
    return request<{ imported: number }>('/api/feeds/opml', {
      method: 'POST',
      body: form,
    })
  },

  exportOPMLUrl: '/api/feeds/opml',
}
