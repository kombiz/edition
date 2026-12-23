import { jsonRequest, request } from './http'

export interface PinnedView {
  id: number
  scope: 'all' | 'topic' | 'feed' | 'saved'
  scope_id?: number
  /** The topic or feed name. Empty for a view of one tag. */
  title?: string
  tag?: string
  filter: 'unread' | 'all'
  sort: 'ranked' | 'chrono'
}

type PinnedViews = { views: PinnedView[] }

export const viewsApi = {
  getPinnedViews: (signal?: AbortSignal): Promise<PinnedView[]> =>
    request<PinnedViews>('/api/pinned-views', { signal }).then(({ views }) => views),

  pinView: (view: Omit<PinnedView, 'id' | 'title'>): Promise<PinnedView[]> =>
    jsonRequest<PinnedViews>('/api/pinned-views', 'POST', view).then(({ views }) => views),

  unpinView: (id: number): Promise<PinnedView[]> =>
    request<PinnedViews>(`/api/pinned-views/${id}`, { method: 'DELETE' }).then(({ views }) => views),
}
