import { arrayOrEmpty, request } from './http'

export interface KarakeepHighlight {
  text: string
  note: string
}

export interface KarakeepNotes {
  note: string
  tags: string[]
  highlights: KarakeepHighlight[]
}

export const karakeepApi = {
  async getKarakeepNotes(articleId: number, signal?: AbortSignal): Promise<KarakeepNotes> {
    const data = await request<KarakeepNotes>(`/api/karakeep/articles/${articleId}`, { signal })
    return {
      note: data.note ?? '',
      tags: arrayOrEmpty(data.tags),
      highlights: arrayOrEmpty(data.highlights),
    }
  },
}
