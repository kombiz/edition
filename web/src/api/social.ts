import { arrayOrEmpty, jsonRequest, request } from './http'
import type { ShareWindow } from './stream'

export type SocialVoiceScope = 'follows_and_network' | 'follows_only'

export interface FeedbackDiscoveredSource {
  platform: string
  kind: string
  title: string
  slug: string
  stored_item_count: number
  last_error?: string
}

export interface SocialSourceConfig {
  voice_scope: SocialVoiceScope
  include_reposts: boolean
  include_replies: boolean
  show_inline_desktop: boolean
  disabled_sources?: string[]
  discovered_sources?: FeedbackDiscoveredSource[]
}

export interface SocialSource {
  id: number
  platform: string
  account_id: string
  handle: string
  service_url?: string
  auth_mode: string
  config: SocialSourceConfig
  follows_count: number
  last_post_at?: string
  follows_synced_at?: string
  last_synced_at?: string
  last_error?: string
  error_count: number
  enabled: boolean
  created_at: string
  updated_at: string
}

export interface SocialAccount {
  id: number
  platform: string
  remote_id: string
  handle: string
  display_name?: string
  avatar_url?: string
  profile_url?: string
  is_followed: boolean
  muted: boolean
}

export interface SocialVoice {
  post_id: number
  account_id: number
  platform: string
  remote_id: string
  post_url: string
  handle: string
  display_name?: string
  avatar_url?: string
  profile_url?: string
  is_followed: boolean
  text?: string
  quoted_text?: string
  quoted_url?: string
  quoted_author_handle?: string
  reposted_by?: string[]
  match_kind: 'link' | 'quote_link' | 'semantic'
  like_count: number
  repost_count: number
  reply_count: number
  quote_count: number
  posted_at: string
}

export interface SocialVoiceRef {
  account_id: number
  platform: string
  handle: string
  display_name?: string
  avatar_url?: string
  profile_url?: string
  post_url: string
  is_followed: boolean
}

export interface StoryVoicesSummary {
  total_voices: number
  followed_count: number
  inline_voices?: SocialVoice[]
  also_voices?: SocialVoiceRef[]
  fetched_at?: string
}

export interface SocialSourcesResponse {
  sources: SocialSource[]
  muted_accounts: SocialAccount[]
}

export interface ConnectBlueskyInput {
  handle: string
  app_password: string
  voice_scope?: SocialVoiceScope
  include_reposts?: boolean
  include_replies?: boolean
}

export interface ConnectJSONFeedInput {
  feed_url: string
  label?: string
  treat_as_followed?: boolean
  voice_scope?: SocialVoiceScope
  include_reposts?: boolean
  include_replies?: boolean
  show_inline_desktop?: boolean
}

export interface ConnectFeedbackInput {
  url: string
  token?: string
  label?: string
  include_reposts?: boolean
  include_replies?: boolean
}

export interface UpdateSocialSourceInput {
  enabled?: boolean
  voice_scope?: SocialVoiceScope
  include_reposts?: boolean
  include_replies?: boolean
  show_inline_desktop?: boolean
  disabled_sources?: string[]
  config?: Partial<SocialSourceConfig>
}

export interface SocialBriefResult {
  takeaways: Array<{
    text: string
    sources: Array<{ platform: string; handle: string; url: string; reposts: number }>
  }>
  post_count: number
}

export function normalizeStoryVoices(voices: StoryVoicesSummary): StoryVoicesSummary {
  return {
    ...voices,
    inline_voices: arrayOrEmpty(voices.inline_voices).map((voice) =>
      voice.reposted_by !== undefined ? { ...voice, reposted_by: arrayOrEmpty(voice.reposted_by) } : voice,
    ),
    also_voices: arrayOrEmpty(voices.also_voices),
  }
}

export const socialApi = {
  async listSocialSources(): Promise<SocialSourcesResponse> {
    const data = await request<SocialSourcesResponse>('/api/social/sources')
    return { sources: arrayOrEmpty(data.sources), muted_accounts: arrayOrEmpty(data.muted_accounts) }
  },

  connectBluesky: async (input: ConnectBlueskyInput): Promise<SocialSource> =>
    (await jsonRequest<{ source: SocialSource }>('/api/social/sources/bluesky', 'POST', input)).source,

  connectJSONFeed: async (input: ConnectJSONFeedInput): Promise<SocialSource> =>
    (await jsonRequest<{ source: SocialSource }>('/api/social/sources/jsonfeed', 'POST', input)).source,

  connectFeedback: async (input: ConnectFeedbackInput): Promise<SocialSource> =>
    (await jsonRequest<{ source: SocialSource }>('/api/social/sources/feedback', 'POST', input)).source,

  updateSocialSource: async (id: number, patch: UpdateSocialSourceInput): Promise<SocialSource> => {
    const { config, ...top } = patch
    const body: UpdateSocialSourceInput = config
      ? {
          ...(config.voice_scope !== undefined ? { voice_scope: config.voice_scope } : {}),
          ...(config.include_reposts !== undefined ? { include_reposts: config.include_reposts } : {}),
          ...(config.include_replies !== undefined ? { include_replies: config.include_replies } : {}),
          ...(config.show_inline_desktop !== undefined
            ? { show_inline_desktop: config.show_inline_desktop }
            : {}),
          ...(config.disabled_sources !== undefined ? { disabled_sources: config.disabled_sources } : {}),
          ...top,
        }
      : top
    return (await jsonRequest<{ source: SocialSource }>(`/api/social/sources/${id}`, 'PATCH', body)).source
  },

  disconnectSocialSource: (id: number): Promise<{ status: string }> =>
    request<{ status: string }>(`/api/social/sources/${id}`, { method: 'DELETE' }),

  syncSocialSource: (id: number): Promise<{ status: string }> =>
    request<{ status: string }>(`/api/social/sources/${id}/sync`, { method: 'POST' }),

  setSocialAccountMuted: async (id: number, muted: boolean): Promise<SocialAccount> =>
    (await jsonRequest<{ account: SocialAccount }>(`/api/social/accounts/${id}/mute`, 'POST', { muted })).account,

  getStoryVoices: async (kind: 'cluster' | 'article', id: number, refresh = false): Promise<StoryVoicesSummary> =>
    normalizeStoryVoices(await request<StoryVoicesSummary>(`/api/stories/${kind}/${id}/voices?refresh=${refresh ? '1' : '0'}`)),

  generateSocialBrief(window: ShareWindow, signal: AbortSignal): Promise<SocialBriefResult> {
    return request<SocialBriefResult>('/api/social/brief', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ window }),
      signal,
    })
  },
}
