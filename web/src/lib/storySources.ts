import type { StoryUpdates, StreamItem } from '../api/types'

export function connectionsSources(item: StreamItem, trackedUpdatesEnabled: boolean) {
  const newSourceIds = trackedUpdatesEnabled && item.is_tracked ? item.updates?.article_ids : undefined
  if (!newSourceIds?.length) return item.articles

  const newSources = new Set(newSourceIds)
  return [...item.articles].sort((a, b) => Number(newSources.has(b.id)) - Number(newSources.has(a.id)))
}

export function storyUpdatesLabel(updates?: StoryUpdates): string {
  const sources = updates?.article_ids?.length ?? 0
  const posts = updates?.post_ids?.length ?? 0
  return [
    sources ? `${sources} new ${sources === 1 ? 'source' : 'sources'}` : '',
    posts ? `${posts} new discussion ${posts === 1 ? 'post' : 'posts'}` : '',
  ].filter(Boolean).join(' · ')
}
