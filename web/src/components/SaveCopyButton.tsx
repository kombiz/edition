import { useState, type JSX } from 'react'
import { apiClient } from '../api/client'
import type { StoryCopy, StoryCopyResult, StreamItem } from '../api/types'
import { IconBookmark } from './Icons'
import { SendToIntaked } from './SendToIntaked'

/** Tells an open list of story copies to load again. */
export const STORY_COPY_SAVED = 'edition:story-copy-saved'

function count(n: number, noun: string): string {
  return `${n} ${noun}${n === 1 ? '' : 's'}`
}

function describe(copy: StoryCopy, created: boolean): string {
  if (!created) {
    const date = new Date(copy.created_at).toLocaleDateString('en-US', { month: 'short', day: 'numeric', year: 'numeric' })
    return `Nothing new since your copy from ${date}. It’s in Saved.`
  }
  const feedOnly = copy.sources.filter((source) => source.kept === 'feed').length
  const linkOnly = copy.sources.filter((source) => source.kept === 'link').length
  const gaps = [feedOnly ? `${feedOnly} with feed text only` : '', linkOnly ? `${linkOnly} with a link only` : ''].filter(Boolean).join(', ')
  return `Copy saved: ${count(copy.source_count, 'source')}${gaps ? ` (${gaps})` : ''}, ${count(copy.reaction_count, 'reaction')}. Find it in Saved.`
}

export function SaveCopyButton({ item, className }: { item: StreamItem; className: string }): JSX.Element {
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const [saved, setSaved] = useState<StoryCopyResult | null>(null)

  async function save(): Promise<void> {
    setBusy(true)
    setMessage('')
    setSaved(null)
    try {
      const { copy, created, sent } = await apiClient.saveStoryCopy(item.kind, item.id)
      setMessage(describe(copy, created))
      setSaved({ copy, sent })
      if (created) window.dispatchEvent(new Event(STORY_COPY_SAVED))
    } catch {
      setMessage('Couldn’t save a copy. Try again.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <button
        type="button"
        disabled={busy}
        title="Keep a dated copy of this story as it is now"
        onClick={() => void save()}
        className={className}
      >
        <IconBookmark className="h-3.5 w-3.5 shrink-0" />
        <span>{busy ? 'Saving copy…' : 'Save story copy'}</span>
      </button>
      <p role="status" className="order-last basis-full text-[12.5px] leading-[1.45] text-muted empty:hidden">{message}</p>
      {saved ? <SendToIntaked key={saved.copy.id} copyId={saved.copy.id} sent={saved.sent} buttonClass={className} className="order-last basis-full" /> : null}
    </>
  )
}
