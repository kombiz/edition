import { useEffect, useId, useRef, useState, type JSX } from 'react'
import { apiClient } from '../api/client'
import type { StreamItem } from '../api/types'
import { useFeatures } from '../state/features'
import type { StoryPatch } from '../state/readerStore'

/** Tells the sidebar to load your tags again. */
export const PERSONAL_TAGS_CHANGED = 'edition:personal-tags-changed'

const chipClass = 'rounded-full border px-2 py-0.5 text-xs focus-visible:outline-2 focus-visible:outline-cobalt'
const aiChipClass = `${chipClass} border-border text-muted hover:bg-surface-hover hover:text-ink`
const myChipClass = `${chipClass} border-cobalt/30 bg-cobalt-soft font-medium text-cobalt`

interface StoryTagsProps {
  item: StreamItem
  onTagSelect: (tag: string) => void
  onStoryPatch?: (item: StreamItem, patch: StoryPatch) => void
}

/** A story's tags: yours first, then the AI's. Each one filters the page. */
export function StoryTags({ item, onTagSelect, onStoryPatch }: StoryTagsProps): JSX.Element | null {
  const features = useFeatures()
  const [mine, setMine] = useState(item.my_tags ?? [])
  const [editing, setEditing] = useState(false)
  useEffect(() => setMine(item.my_tags ?? []), [item.my_tags])
  const ai = (item.ai_tags ?? []).filter((tag) => !mine.includes(tag))
  if (!features.personal_tags && mine.length + ai.length === 0) return null

  return (
    <div className="mt-1 flex flex-wrap items-center gap-1.5">
      {mine.map((tag) => (
        <button key={tag} type="button" title="Your tag" onClick={() => onTagSelect(tag)} className={myChipClass}>{tag}</button>
      ))}
      {ai.map((tag) => (
        <button key={tag} type="button" onClick={() => onTagSelect(tag)} className={aiChipClass}>{tag}</button>
      ))}
      {features.personal_tags ? (
        <button type="button" aria-expanded={editing} onClick={() => setEditing(!editing)} className={`${chipClass} border-dashed border-border text-subtle hover:bg-surface-hover hover:text-ink`}>
          {editing ? 'Done' : '+ Tag'}
        </button>
      ) : null}
      {editing ? (
        <TagEditor
          item={item}
          mine={mine}
          onChange={(tags) => {
            setMine(tags)
            onStoryPatch?.(item, { my_tags: tags })
            window.dispatchEvent(new Event(PERSONAL_TAGS_CHANGED))
          }}
          onClose={() => setEditing(false)}
        />
      ) : null}
    </div>
  )
}

interface TagEditorProps {
  item: StreamItem
  mine: string[]
  onChange: (tags: string[]) => void
  onClose: () => void
}

function TagEditor({ item, mine, onChange, onClose }: TagEditorProps): JSX.Element {
  const [value, setValue] = useState('')
  const [suggestions, setSuggestions] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const input = useRef<HTMLInputElement>(null)
  const listId = useId()

  useEffect(() => {
    input.current?.focus()
    const controller = new AbortController()
    // Without suggestions the field still works.
    apiClient.getPersonalTags(controller.signal).then((tags) => setSuggestions(tags.suggestions)).catch(() => {})
    return () => controller.abort()
  }, [])

  async function change(tag: string, on: boolean): Promise<void> {
    if (busy) return
    setBusy(true)
    setMessage('')
    try {
      onChange(await apiClient.setPersonalTag(item.kind, item.id, tag, on))
      if (on) setValue('')
    } catch {
      setMessage(on ? 'Couldn’t add that tag. Use letters or numbers, then try again.' : 'Couldn’t remove that tag. Try again.')
    } finally {
      setBusy(false)
      input.current?.focus()
    }
  }

  return (
    <form
      className="flex basis-full flex-wrap items-center gap-1.5"
      onSubmit={(event) => {
        event.preventDefault()
        if (value.trim()) void change(value.trim(), true)
      }}
      onKeyDown={(event) => {
        if (event.key !== 'Escape') return
        event.stopPropagation()
        onClose()
      }}
    >
      <input
        ref={input}
        aria-label="Add your tag"
        placeholder="Your tag"
        maxLength={56}
        list={listId}
        value={value}
        onChange={(event) => setValue(event.target.value)}
        className="min-h-11 w-44 rounded-lg border border-border bg-canvas px-2.5 text-base text-ink focus-visible:outline-2 focus-visible:outline-cobalt sm:min-h-8 sm:text-[13px]"
      />
      <datalist id={listId}>
        {suggestions.filter((tag) => !mine.includes(tag)).map((tag) => <option key={tag} value={tag} />)}
      </datalist>
      <button type="submit" disabled={busy || !value.trim()} className="min-h-11 rounded-lg border border-border bg-canvas px-3 text-[13px] font-medium text-prose hover:bg-surface-hover disabled:opacity-50 sm:min-h-8">Add</button>
      {mine.map((tag) => (
        <button key={tag} type="button" disabled={busy} aria-label={`Remove your tag: ${tag}`} onClick={() => void change(tag, false)} className="min-h-11 rounded-lg px-2 text-[13px] text-cobalt hover:bg-surface-hover disabled:opacity-50 sm:min-h-8">
          {tag} <span aria-hidden="true">×</span>
        </button>
      ))}
      <p role="status" className="basis-full text-[13px] text-muted empty:hidden">{message}</p>
    </form>
  )
}
