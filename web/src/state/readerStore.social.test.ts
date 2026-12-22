import { act } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { StreamPage, StoryVoicesSummary } from '../api/types'
import {
  isPasskeySupported,
  startPasskeyLogin,
  startPasskeyRegistration,
} from '../lib/webauthn'
import {
  clone,
  jsonResponse,
  installFetch,
  postBodies,
  streamCalls,
  clusterItem,
  articleItem,
  readerRoutes,
  renderLoadedStore,
  findItem,
} from './readerStore.fixtures'

vi.mock('../lib/webauthn', () => ({
  isPasskeySupported: vi.fn(() => false),
  startPasskeyLogin: vi.fn(),
  startPasskeyRegistration: vi.fn(),
}))

describe('useReaderStore social', () => {
  beforeEach(() => {
    vi.unstubAllGlobals()
    vi.mocked(isPasskeySupported).mockReturnValue(false)
    vi.mocked(startPasskeyLogin).mockReset()
    vi.mocked(startPasskeyRegistration).mockReset()
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('TestLoadStoryVoicesUpdatesMatchingItem', async () => {
    const voices: StoryVoicesSummary = {
      total_voices: 2,
      followed_count: 1,
      inline_voices: [
        {
          post_id: 1,
          account_id: 501,
          platform: 'bluesky',
          remote_id: 'at://did:plc:501/app.bsky.feed.post/1',
          post_url: 'https://bsky.app/profile/alice.bsky.social/post/1',
          handle: 'alice.bsky.social',
          is_followed: true,
          text: 'Great read',
          match_kind: 'link',
          like_count: 5,
          repost_count: 1,
          reply_count: 0,
          quote_count: 0,
          posted_at: '2026-12-07T01:00:00Z',
        },
      ],
      also_voices: [
        {
          account_id: 502,
          platform: 'bluesky',
          handle: 'carol.bsky.social',
          post_url: 'https://bsky.app/profile/carol.bsky.social/post/2',
          is_followed: false,
        },
      ],
    }
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/stories/cluster/100/voices': () => jsonResponse(clone(voices)),
      }),
    )

    const { result } = await renderLoadedStore()

    let loaded!: StoryVoicesSummary
    await act(async () => {
      loaded = await result.current.loadStoryVoices('cluster', 100, true)
    })

    expect(loaded).toEqual(voices)
    expect(findItem(result.current.items, 'cluster', 100).voices).toEqual(voices)
    expect(findItem(result.current.items, 'article', 20).voices).toBeUndefined()
    const call = fetchMock.mock.calls.find(([input]) =>
      String(input).startsWith('/api/stories/cluster/100/voices'),
    )
    expect(String(call?.[0])).toBe('/api/stories/cluster/100/voices?refresh=1')
  })

  it('TestMuteSocialAccountOptimisticallyRemovesVoicesAndRollsBackOnError', async () => {
    const initialVoices: StoryVoicesSummary = {
      total_voices: 3,
      followed_count: 2,
      inline_voices: [
        {
          post_id: 1,
          account_id: 501,
          platform: 'bluesky',
          remote_id: 'at://did:plc:501/app.bsky.feed.post/1',
          post_url: 'https://bsky.app/profile/alice.bsky.social/post/1',
          handle: 'alice.bsky.social',
          is_followed: true,
          match_kind: 'link',
          like_count: 5,
          repost_count: 1,
          reply_count: 0,
          quote_count: 0,
          posted_at: '2026-12-07T01:00:00Z',
        },
        {
          post_id: 2,
          account_id: 502,
          platform: 'bluesky',
          remote_id: 'at://did:plc:502/app.bsky.feed.post/2',
          post_url: 'https://bsky.app/profile/bob.bsky.social/post/2',
          handle: 'bob.bsky.social',
          is_followed: true,
          match_kind: 'quote_link',
          like_count: 2,
          repost_count: 0,
          reply_count: 0,
          quote_count: 0,
          posted_at: '2026-12-07T01:10:00Z',
        },
      ],
      also_voices: [
        {
          account_id: 503,
          platform: 'bluesky',
          handle: 'carol.bsky.social',
          post_url: 'https://bsky.app/profile/carol.bsky.social/post/3',
          is_followed: false,
        },
      ],
    }
    let settleMute!: {
      resolve: (r: Response) => void
      reject: (e: unknown) => void
    }
    const mutePage: StreamPage = {
      items: [{ ...clone(clusterItem), voices: clone(initialVoices) }, clone(articleItem)],
      has_more: false,
    }
    installFetch(
      readerRoutes({
        'GET /api/stream': () => jsonResponse(clone(mutePage)),
        'POST /api/social/accounts/501/mute': () =>
          new Promise<Response>((resolve, reject) => {
            settleMute = { resolve, reject }
          }),
      }),
    )

    const { result } = await renderLoadedStore()

    let mutePromise!: Promise<boolean>
    act(() => {
      mutePromise = result.current.muteSocialAccount(501)
    })

    const optimisticVoices = findItem(result.current.items, 'cluster', 100).voices!
    expect(optimisticVoices.total_voices).toBe(2)
    expect(optimisticVoices.followed_count).toBe(1)
    expect(optimisticVoices.inline_voices?.map((v) => v.account_id)).toEqual([502])
    expect(optimisticVoices.also_voices?.map((v) => v.account_id)).toEqual([503])

    await act(async () => {
      settleMute.reject(new Error('network error'))
      await mutePromise
    })

    const rolledBackVoices = findItem(result.current.items, 'cluster', 100).voices!
    expect(rolledBackVoices).toEqual(initialVoices)
    expect(result.current.error).toBe("Couldn't mute Bluesky account. Please try again.")
  })

  it('TestUnmuteSocialAccountRestoresMutedSnapshotAndCallsApi', async () => {
    const initialVoices: StoryVoicesSummary = {
      total_voices: 3,
      followed_count: 2,
      inline_voices: [
        {
          post_id: 1,
          account_id: 501,
          platform: 'bluesky',
          remote_id: 'at://did:plc:501/app.bsky.feed.post/1',
          post_url: 'https://bsky.app/profile/alice.bsky.social/post/1',
          handle: 'alice.bsky.social',
          is_followed: true,
          match_kind: 'link',
          like_count: 5,
          repost_count: 1,
          reply_count: 0,
          quote_count: 0,
          posted_at: '2026-12-07T01:00:00Z',
        },
        {
          post_id: 2,
          account_id: 502,
          platform: 'bluesky',
          remote_id: 'at://did:plc:502/app.bsky.feed.post/2',
          post_url: 'https://bsky.app/profile/bob.bsky.social/post/2',
          handle: 'bob.bsky.social',
          is_followed: true,
          match_kind: 'quote_link',
          like_count: 2,
          repost_count: 0,
          reply_count: 0,
          quote_count: 0,
          posted_at: '2026-12-07T01:10:00Z',
        },
      ],
      also_voices: [
        {
          account_id: 503,
          platform: 'bluesky',
          handle: 'carol.bsky.social',
          post_url: 'https://bsky.app/profile/carol.bsky.social/post/3',
          is_followed: false,
        },
      ],
    }
    const muteBodies: boolean[] = []
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/stream': () =>
          jsonResponse({
            items: [{ ...clone(clusterItem), voices: clone(initialVoices) }, clone(articleItem)],
            has_more: false,
          }),
        'POST /api/social/accounts/501/mute': ({ init }) => {
          const body = JSON.parse(String(init?.body)) as { muted: boolean }
          muteBodies.push(body.muted)
          return jsonResponse({ account: { id: 501, muted: body.muted } })
        },
        'POST /api/social/accounts/502/mute': ({ init }) => {
          const body = JSON.parse(String(init?.body)) as { muted: boolean }
          return jsonResponse({ account: { id: 502, muted: body.muted } })
        },
      }),
    )

    const { result } = await renderLoadedStore()
    const streamCallsBefore = streamCalls(fetchMock).length

    await act(async () => {
      await result.current.muteSocialAccount(501)
      await result.current.muteSocialAccount(502)
    })
    expect(findItem(result.current.items, 'cluster', 100).voices?.inline_voices).toEqual([])
    expect(findItem(result.current.items, 'cluster', 100).voices?.total_voices).toBe(1)

    await act(async () => {
      await result.current.unmuteSocialAccount(501)
    })

    expect(muteBodies).toEqual([true, false])
    const restored = findItem(result.current.items, 'cluster', 100).voices!
    expect(restored.total_voices).toBe(2)
    expect(restored.followed_count).toBe(1)
    expect(restored.inline_voices?.map((v) => v.account_id)).toEqual([501])
    expect(restored.also_voices?.map((v) => v.account_id)).toEqual([503])
    expect(streamCalls(fetchMock).length).toBe(streamCallsBefore)
  })

  it('TestUnmuteSocialAccountRollsBackOnErrorAndRefreshesWhenNoSnapshotExists', async () => {
    const initialVoices: StoryVoicesSummary = {
      total_voices: 1,
      followed_count: 1,
      inline_voices: [
        {
          post_id: 1,
          account_id: 501,
          platform: 'bluesky',
          remote_id: 'at://did:plc:501/app.bsky.feed.post/1',
          post_url: 'https://bsky.app/profile/alice.bsky.social/post/1',
          handle: 'alice.bsky.social',
          is_followed: true,
          match_kind: 'link',
          like_count: 5,
          repost_count: 1,
          reply_count: 0,
          quote_count: 0,
          posted_at: '2026-12-07T01:00:00Z',
        },
      ],
      also_voices: [],
    }
    let shouldRejectUnmute = true
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/stream': () =>
          jsonResponse({
            items: [{ ...clone(clusterItem), voices: clone(initialVoices) }],
            has_more: false,
          }),
        'POST /api/social/accounts/501/mute': ({ init }) => {
          const body = JSON.parse(String(init?.body)) as { muted: boolean }
          if (!body.muted && shouldRejectUnmute) {
            return Promise.reject(new Error('network error'))
          }
          return jsonResponse({ account: { id: 501, muted: body.muted } })
        },
        'POST /api/social/accounts/999/mute': () =>
          jsonResponse({ account: { id: 999, muted: false } }),
      }),
    )

    const { result } = await renderLoadedStore()
    await act(async () => {
      await result.current.muteSocialAccount(501)
    })
    await act(async () => {
      await result.current.unmuteSocialAccount(501)
    })
    expect(findItem(result.current.items, 'cluster', 100).voices?.total_voices).toBe(0)
    expect(result.current.error).toBe("Couldn't unmute social account. Please try again.")

    shouldRejectUnmute = false
    const streamCallsBefore = streamCalls(fetchMock).length
    let unmute999Ok = false
    await act(async () => {
      unmute999Ok = await result.current.unmuteSocialAccount(999)
    })
    expect(unmute999Ok).toBe(true)
    expect(streamCalls(fetchMock).length).toBeGreaterThan(streamCallsBefore)
    expect(postBodies(fetchMock, '/api/social/accounts/999/mute')).toEqual([{ muted: false }])
  })

  it('TestMuteSocialAccountReturnsResultAndCountsUniqueFollowedAuthor', async () => {
    const multiPostVoices: StoryVoicesSummary = {
      total_voices: 2,
      followed_count: 1,
      inline_voices: [
        {
          post_id: 1,
          account_id: 501,
          platform: 'bluesky',
          remote_id: 'at://did:plc:501/app.bsky.feed.post/1',
          post_url: 'https://bsky.app/profile/alice.bsky.social/post/1',
          handle: 'alice.bsky.social',
          is_followed: true,
          match_kind: 'link',
          like_count: 5,
          repost_count: 1,
          reply_count: 0,
          quote_count: 0,
          posted_at: '2026-12-07T01:00:00Z',
        },
        {
          post_id: 2,
          account_id: 501,
          platform: 'bluesky',
          remote_id: 'at://did:plc:501/app.bsky.feed.post/2',
          post_url: 'https://bsky.app/profile/alice.bsky.social/post/2',
          handle: 'alice.bsky.social',
          is_followed: true,
          match_kind: 'quote_link',
          like_count: 2,
          repost_count: 0,
          reply_count: 0,
          quote_count: 0,
          posted_at: '2026-12-07T01:10:00Z',
        },
      ],
      also_voices: [
        {
          account_id: 502,
          platform: 'bluesky',
          handle: 'bob.bsky.social',
          post_url: 'https://bsky.app/profile/bob.bsky.social/post/502',
          is_followed: false,
        },
      ],
    }

    let failMute = true
    installFetch(
      readerRoutes({
        'GET /api/stream': () =>
          jsonResponse({
            items: [{ ...clone(clusterItem), voices: clone(multiPostVoices) }],
            has_more: false,
          }),
        'POST /api/social/accounts/501/mute': ({ init }) => {
          const body = JSON.parse(String(init?.body)) as { muted: boolean }
          if (body.muted && failMute) return Promise.reject(new Error('offline'))
          return jsonResponse({ account: { id: 501, muted: body.muted } })
        },
      }),
    )

    const { result } = await renderLoadedStore()

    let muteFailedOk = true
    await act(async () => {
      muteFailedOk = await result.current.muteSocialAccount(501)
    })
    expect(muteFailedOk).toBe(false)
    expect(findItem(result.current.items, 'cluster', 100).voices?.followed_count).toBe(1)

    failMute = false
    let muteSucceededOk = false
    await act(async () => {
      muteSucceededOk = await result.current.muteSocialAccount(501)
    })
    expect(muteSucceededOk).toBe(true)
    expect(findItem(result.current.items, 'cluster', 100).voices?.total_voices).toBe(1)
    expect(findItem(result.current.items, 'cluster', 100).voices?.followed_count).toBe(0)

    let unmuteOk = false
    await act(async () => {
      unmuteOk = await result.current.unmuteSocialAccount(501)
    })
    expect(unmuteOk).toBe(true)
    const restored = findItem(result.current.items, 'cluster', 100).voices!
    expect(restored.total_voices).toBe(2)
    expect(restored.followed_count).toBe(1)
  })
})
