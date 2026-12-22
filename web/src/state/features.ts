import { createContext, useContext, useEffect, useState } from 'react'
import { apiClient } from '../api/client'
import type { Features } from '../api/types'

export const disabledFeatures: Features = {
  list_view: false,
  story_copies: false,
  story_graph: false,
  tracked_updates: false,
  subject_follows: false,
  tag_taxonomy: false,
  weekly_briefing: false,
  followed_updates: false,
  ai_headlines: false,
  ai_tags: false,
  social_most_shared: false,
  social_brief: false,
  story_archive: false,
  story_archive_full_text: false,
  exporters: [],
  karakeep_mode: '',
}

const LIST_VIEW_KEY = 'edition.listView.v1'
const listViewOnly: Features = { ...disabledFeatures, list_view: true }

/** List must survive being offline. Cards would mark stories read on scroll. */
function rememberedFeatures(): Features {
  try {
    return window.localStorage.getItem(LIST_VIEW_KEY) === 'true' ? listViewOnly : disabledFeatures
  } catch {
    return disabledFeatures
  }
}

function rememberListView(enabled: boolean): void {
  try {
    window.localStorage.setItem(LIST_VIEW_KEY, String(enabled))
  } catch {
    // Without storage, being offline shows Cards.
  }
}

export const FeaturesContext = createContext(disabledFeatures)

export function useFeatures(): Features {
  return useContext(FeaturesContext)
}

export function useServerFeatures(enabled: boolean): Features {
  const [features, setFeatures] = useState(rememberedFeatures)
  useEffect(() => {
    if (!enabled) {
      setFeatures(rememberedFeatures())
      return
    }
    const controller = new AbortController()
    apiClient.getFeatures(controller.signal).then((result) => {
      if (controller.signal.aborted) return
      rememberListView(result.list_view === true)
      setFeatures(result)
    }).catch(() => {
      // Older servers and offline boots leave other optional controls disabled.
    })
    return () => controller.abort()
  }, [enabled])
  return enabled ? features : rememberedFeatures()
}
