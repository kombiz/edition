import { createContext, useContext, useEffect, useMemo, useState } from 'react'
import { apiClient } from '../api/client'
import type { Features } from '../api/types'

export const disabledFeatures: Features = {
  list_view: false,
  story_copies: false,
  intaked: false,
  intaked_read: false,
  story_graph: false,
  tracked_updates: false,
  subject_follows: false,
  tag_taxonomy: false,
  weekly_briefing: false,
  followed_updates: false,
  ai_headlines: false,
  ai_tags: false,
  personal_tags: false,
  pinned_views: false,
  social_most_shared: false,
  social_brief: false,
  story_archive: false,
  story_archive_full_text: false,
  exporters: [],
  karakeep_mode: '',
  karakeep_archive_read: false,
  karakeep_notes: false,
}

// Features that still work without a network, and where each browser remembers
// them. List must survive, because Cards would mark stories read on scroll.
// Story copies are read from the service worker's cache. Pinned views keeps the
// line under each headline. The pins themselves need a connection.
const offlineFeatures = {
  list_view: 'edition.listView.v1',
  story_copies: 'edition.storyCopies.v1',
  pinned_views: 'edition.pinnedViews.v1',
} as const
const offlineFeatureNames = Object.keys(offlineFeatures) as (keyof typeof offlineFeatures)[]

function rememberedFeatures(): Features {
  const remembered = { ...disabledFeatures }
  try {
    for (const name of offlineFeatureNames) {
      remembered[name] = window.localStorage.getItem(offlineFeatures[name]) === 'true'
    }
  } catch {
    // Without storage, being offline turns them off.
  }
  return remembered
}

function rememberFeatures(result: Features): void {
  try {
    for (const name of offlineFeatureNames) {
      window.localStorage.setItem(offlineFeatures[name], String(result[name] === true))
    }
  } catch {
    // See rememberedFeatures.
  }
}

export const FeaturesContext = createContext(disabledFeatures)

export function useFeatures(): Features {
  return useContext(FeaturesContext)
}

export function useServerFeatures(enabled: boolean): Features {
  const [features, setFeatures] = useState(rememberedFeatures)
  // Read again when the network drops, so the first offline render is right.
  const remembered = useMemo(rememberedFeatures, [enabled])
  useEffect(() => {
    if (!enabled) {
      setFeatures(rememberedFeatures())
      return
    }
    const controller = new AbortController()
    apiClient.getFeatures(controller.signal).then((result) => {
      if (controller.signal.aborted) return
      rememberFeatures(result)
      setFeatures(result)
    }).catch(() => {
      // Older servers and offline boots leave other optional controls disabled.
    })
    return () => controller.abort()
  }, [enabled])
  return enabled ? features : remembered
}
