import { request } from './http'

export interface PersonalTags {
  mine: { tag: string; count: number }[]
  /** Your tags first, then the most used ones. */
  suggestions: string[]
}

export const tagsApi = {
  getPersonalTags: (signal?: AbortSignal): Promise<PersonalTags> => request<PersonalTags>('/api/tags', { signal }),
  /** Adds or removes your tag on a story. Returns all your tags on it. */
  setPersonalTag: async (kind: 'cluster' | 'article', id: number, tag: string, on: boolean): Promise<string[]> =>
    (await request<{ my_tags: string[] }>(`/api/stories/${kind}/${id}/tags/${encodeURIComponent(tag)}`, { method: on ? 'PUT' : 'DELETE' })).my_tags,
}
