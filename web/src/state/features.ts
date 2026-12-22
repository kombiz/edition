import { createContext, useContext, useEffect, useState } from 'react'
import { apiClient } from '../api/client'
import type { Features } from '../api/types'

export const disabledFeatures: Features = {
  list_view: false,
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

export const FeaturesContext = createContext(disabledFeatures)

export function useFeatures(): Features {
  return useContext(FeaturesContext)
}

export function useServerFeatures(enabled: boolean): Features {
  const [features, setFeatures] = useState(disabledFeatures)
  useEffect(() => {
    if (!enabled) {
      setFeatures(disabledFeatures)
      return
    }
    const controller = new AbortController()
    apiClient.getFeatures(controller.signal).then((result) => {
      if (!controller.signal.aborted) setFeatures(result)
    }).catch(() => {
      // Older servers and offline boots leave optional controls disabled.
    })
    return () => controller.abort()
  }, [enabled])
  return enabled ? features : disabledFeatures
}
