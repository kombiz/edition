import { useCallback, useRef } from 'react'
import type { RefObject } from 'react'
import { apiClient } from '../api/client'
import type {
  SocialVoice,
  SocialVoiceRef,
  StoryVoicesSummary,
  StreamItem,
} from '../api/types'
import { clampZero, describeError } from './readerShared'
import type { StreamAccess } from './readerShared'

interface SocialSliceOptions {
  stream: StreamAccess
  setError: (error: string | null) => void
  refreshRef: RefObject<(() => Promise<void>) | null>
}

export function useSocialSlice({ stream, setError, refreshRef }: SocialSliceOptions) {
  const { itemsRef, setItems, captureSnapshot, restoreSnapshot } = stream
  const mutedAccountVoicesRef = useRef(new Map<number, Map<string, { inline: SocialVoice[]; also: SocialVoiceRef[]; inlineIndex: number; alsoIndex: number; followedDelta: number }>>())

  const loadStoryVoices = useCallback(
    async (kind: 'cluster' | 'article', id: number, refresh = false): Promise<StoryVoicesSummary> => {
      const summary = await apiClient.getStoryVoices(kind, id, refresh)
      setItems((prev) => prev.map((item) => (item.kind === kind && item.id === id ? { ...item, voices: summary } : item)))
      return summary
    },
    [],
  )

  const muteSocialAccount = useCallback(
    async (accountId: number): Promise<boolean> => {
      const snapshot = captureSnapshot()
      setError(null)
      const perItem = new Map<string, { inline: SocialVoice[]; also: SocialVoiceRef[]; inlineIndex: number; alsoIndex: number; followedDelta: number }>()
      const nextItems = itemsRef.current.map((item) => {
        const { voices } = item
        if (!voices) return item
        const inline = voices.inline_voices ?? []
        const also = voices.also_voices ?? []
        const removedInline = inline.filter((v) => v.account_id === accountId)
        const removedAlso = also.filter((v) => v.account_id === accountId)
        if (removedInline.length === 0 && removedAlso.length === 0) return item
        const followedDelta = [...removedInline, ...removedAlso].some((v) => v.is_followed) ? 1 : 0
        perItem.set(`${item.kind}:${item.id}`, { inline: removedInline, also: removedAlso, inlineIndex: inline.findIndex((v) => v.account_id === accountId), alsoIndex: also.findIndex((v) => v.account_id === accountId), followedDelta })
        return { ...item, voices: { ...voices, total_voices: clampZero(voices.total_voices - 1), followed_count: clampZero(voices.followed_count - followedDelta), inline_voices: inline.filter((v) => v.account_id !== accountId), also_voices: also.filter((v) => v.account_id !== accountId) } }
      })
      if (perItem.size > 0) mutedAccountVoicesRef.current.set(accountId, perItem)
      itemsRef.current = nextItems
      setItems(nextItems)
      try {
        await apiClient.setSocialAccountMuted(accountId, true)
        return true
      } catch (err) {
        mutedAccountVoicesRef.current.delete(accountId)
        restoreSnapshot(snapshot)
        setError(describeError(err, 'mute Bluesky account'))
        return false
      }
    },
    [captureSnapshot, restoreSnapshot],
  )

  const unmuteSocialAccount = useCallback(
    async (accountId: number): Promise<boolean> => {
      const snapshot = captureSnapshot()
      const savedByKey = mutedAccountVoicesRef.current.get(accountId)
      setError(null)
      let restoredAny = false
      if (savedByKey && savedByKey.size > 0) {
        const nextItems = itemsRef.current.map((item) => {
          const backup = savedByKey.get(`${item.kind}:${item.id}`)
          if (!backup || !item.voices) return item
          restoredAny = true
          const inline = [...(item.voices.inline_voices ?? [])], also = [...(item.voices.also_voices ?? [])]
          const seenInline = new Set(inline.map((v) => v.post_id)), seenAlso = new Set(also.map((v) => v.account_id))
          inline.splice(backup.inlineIndex >= 0 ? Math.min(backup.inlineIndex, inline.length) : inline.length, 0, ...backup.inline.filter((v) => !seenInline.has(v.post_id)))
          also.splice(backup.alsoIndex >= 0 ? Math.min(backup.alsoIndex, also.length) : also.length, 0, ...backup.also.filter((v) => !seenAlso.has(v.account_id)))
          return { ...item, voices: { ...item.voices, total_voices: item.voices.total_voices + 1, followed_count: item.voices.followed_count + backup.followedDelta, inline_voices: inline, also_voices: also } }
        })
        if (restoredAny) {
          mutedAccountVoicesRef.current.delete(accountId)
          itemsRef.current = nextItems
          setItems(nextItems)
        }
      }
      try {
        await apiClient.setSocialAccountMuted(accountId, false)
        mutedAccountVoicesRef.current.delete(accountId)
        if (!restoredAny) await refreshRef.current?.()
        return true
      } catch (err) {
        if (restoredAny && savedByKey) mutedAccountVoicesRef.current.set(accountId, savedByKey)
        restoreSnapshot(snapshot)
        setError(describeError(err, 'unmute social account'))
        return false
      }
    },
    [captureSnapshot, restoreSnapshot],
  )

  // The server shows these accounts again, so their saved voices are stale.
  const forgetVisibleMutes = useCallback((items: StreamItem[]) => {
    if (mutedAccountVoicesRef.current.size > 0) {
      for (const item of items) {
        for (const v of [...(item.voices?.inline_voices ?? []), ...(item.voices?.also_voices ?? [])]) {
          mutedAccountVoicesRef.current.delete(v.account_id)
        }
      }
    }
  }, [])

  const resetSocial = useCallback(() => {
    mutedAccountVoicesRef.current.clear()
  }, [])

  return {
    loadStoryVoices,
    muteSocialAccount,
    unmuteSocialAccount,
    forgetVisibleMutes,
    resetSocial,
  }
}
