import type { StreamItem } from '../api/types'

export function connectionsSources(item: StreamItem, trackedUpdatesEnabled: boolean) {
  const newSourceIds = trackedUpdatesEnabled && item.is_tracked ? item.updates?.article_ids : undefined
  if (!newSourceIds?.length) return item.articles

  const newSources = new Set(newSourceIds)
  return [...item.articles].sort((a, b) => Number(newSources.has(b.id)) - Number(newSources.has(a.id)))
}
