import { useEffect, useRef, useState, type JSX } from 'react'
import type { PromptSetting } from '../api/types'
import { errorText, promptPrimaryClass, promptSecondaryClass } from './settingsShared'

// The modal owns this state so drafts and loaded prompts survive a tab change.
export function usePromptsSettings({
  open,
  active,
  isOffline,
  onLoadPrompts,
  onSavePrompt,
  onResetPrompt,
}: {
  open: boolean
  active: boolean
  isOffline: boolean
  onLoadPrompts?: () => Promise<PromptSetting[]>
  onSavePrompt?: (key: string, prompt: string) => Promise<PromptSetting>
  onResetPrompt?: (key: string) => Promise<PromptSetting>
}) {
  const [prompts, setPrompts] = useState<PromptSetting[] | null>(null)
  const [promptsLoading, setPromptsLoading] = useState(false)
  const [promptsError, setPromptsError] = useState<string | null>(null)
  const [drafts, setDrafts] = useState<Record<string, string>>({})
  const [busyKey, setBusyKey] = useState<string | null>(null)
  const [savedKey, setSavedKey] = useState<string | null>(null)
  const [promptErrors, setPromptErrors] = useState<Record<string, string>>({})
  const sessionGenRef = useRef(0)

  useEffect(() => {
    sessionGenRef.current += 1
    if (open) return
    setPrompts(null)
    setPromptsLoading(false)
    setPromptsError(null)
    setDrafts({})
    setBusyKey(null)
    setSavedKey(null)
    setPromptErrors({})
  }, [open])

  const hasUnsavedDrafts =
    prompts?.some((item) => {
      const value = drafts[item.key] ?? item.prompt
      return value.trim() !== item.prompt.trim()
    }) ?? false

  useEffect(() => {
    if (open && active && !isOffline && prompts === null && !promptsLoading && !promptsError) void loadPrompts()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, active, isOffline, prompts, promptsLoading, promptsError])

  async function loadPrompts(): Promise<void> {
    if (!onLoadPrompts || promptsLoading) return
    const gen = sessionGenRef.current
    setPromptsLoading(true)
    setPromptsError(null)
    try {
      const loaded = await onLoadPrompts()
      if (gen !== sessionGenRef.current) return
      setPrompts(loaded)
    } catch (error) {
      if (gen !== sessionGenRef.current) return
      setPromptsError(errorText(error, 'Could not load prompts.'))
    } finally {
      if (gen === sessionGenRef.current) setPromptsLoading(false)
    }
  }

  function dropDraft(key: string): void {
    setDrafts((current) => {
      const next = { ...current }
      delete next[key]
      return next
    })
  }

  function updateDraft(key: string, value: string): void {
    setDrafts((current) => ({ ...current, [key]: value }))
    if (savedKey === key) setSavedKey(null)
  }

  function replacePrompt(updated: PromptSetting): void {
    setPrompts((current) => current?.map((item) => (item.key === updated.key ? updated : item)) ?? current)
    dropDraft(updated.key)
  }

  async function savePrompt(item: PromptSetting): Promise<void> {
    if (!onSavePrompt || isOffline || busyKey !== null) return
    const value = drafts[item.key] ?? item.prompt
    if (value.trim().length === 0 || value.trim() === item.prompt.trim()) return
    const gen = sessionGenRef.current
    setBusyKey(item.key)
    setSavedKey(null)
    setPromptErrors({})
    try {
      const updated = await onSavePrompt(item.key, value)
      if (gen !== sessionGenRef.current) return
      replacePrompt(updated)
      setSavedKey(item.key)
    } catch (error) {
      if (gen !== sessionGenRef.current) return
      setPromptErrors((current) => ({ ...current, [item.key]: errorText(error, 'Could not save prompt.') }))
    } finally {
      if (gen === sessionGenRef.current) setBusyKey(null)
    }
  }

  async function resetPromptItem(item: PromptSetting): Promise<void> {
    if (!onResetPrompt || isOffline || busyKey !== null) return
    const gen = sessionGenRef.current
    setBusyKey(item.key)
    setSavedKey(null)
    setPromptErrors({})
    try {
      const updated = await onResetPrompt(item.key)
      if (gen !== sessionGenRef.current) return
      replacePrompt(updated)
    } catch (error) {
      if (gen !== sessionGenRef.current) return
      setPromptErrors((current) => ({ ...current, [item.key]: errorText(error, 'Could not reset prompt.') }))
    } finally {
      if (gen === sessionGenRef.current) setBusyKey(null)
    }
  }

  function clearSaved(): void {
    setSavedKey(null)
  }

  function discardDrafts(): void {
    setDrafts({})
    setPromptErrors({})
  }

  return {
    prompts,
    promptsLoading,
    promptsError,
    drafts,
    busyKey,
    savedKey,
    promptErrors,
    hasUnsavedDrafts,
    loadPrompts,
    dropDraft,
    updateDraft,
    savePrompt,
    resetPromptItem,
    clearSaved,
    discardDrafts,
  }
}

export function PromptsSettingsPane({
  state,
  isOffline,
}: {
  state: ReturnType<typeof usePromptsSettings>
  isOffline: boolean
}): JSX.Element {
  const {
    prompts,
    promptsLoading,
    promptsError,
    drafts,
    busyKey,
    savedKey,
    promptErrors,
    loadPrompts,
    dropDraft,
    updateDraft,
    savePrompt,
    resetPromptItem,
    clearSaved,
  } = state

  return (
    <div className="mx-auto w-full max-w-2xl space-y-3.5 px-4 py-4 sm:px-5">
      <p className="rounded-lg border border-border-subtle bg-surface/60 px-3.5 py-3 text-[13px] leading-[1.45] text-muted">
        Changes apply to the next generated story overview, Front Page edition, or topic
        refresh. Existing summaries keep their current text until regenerated.
      </p>
      {isOffline ? (
        <p role="status" className="rounded-lg border border-border-subtle bg-surface/60 px-3.5 py-3 text-[13px] leading-[1.45] text-muted">
          Connect to the server to edit summarization prompts.
        </p>
      ) : null}
      {promptsLoading ? <p role="status" className="text-[13px] text-muted">Loading prompts...</p> : null}
      {promptsError ? (
        <div role="alert" className="rounded-lg border border-crimson-border bg-crimson-soft px-3.5 py-3">
          <p className="text-[13px] leading-[1.45] text-crimson">{promptsError}</p>
          <button type="button" onClick={() => void loadPrompts()} className={`${promptSecondaryClass} mt-2`}>
            Retry
          </button>
        </div>
      ) : null}
      {prompts?.map((item) => {
        const value = drafts[item.key] ?? item.prompt
        const changed = value !== item.prompt
        const dirty = value.trim() !== item.prompt.trim()
        const busy = busyKey !== null
        return (
          <section key={item.key} aria-label={item.title} className="rounded-xl border border-border bg-surface/40 px-4 py-3.5 sm:px-5">
            <div className="flex flex-wrap items-center gap-2">
              <h4 className="text-sm font-semibold text-ink">{item.title}</h4>
              {item.is_custom ? <span className="inline-flex items-center rounded-full bg-cobalt-soft px-2 py-0.5 text-[11px] font-semibold uppercase tracking-[0.06em] text-cobalt">Customized</span> : null}
            </div>
            <p className="mt-1 text-[13px] leading-[1.45] text-muted">{item.description}</p>
            <p className="mt-1 text-[12px] leading-[1.5] text-subtle">{item.output_contract}</p>
            <textarea aria-label={item.title} rows={6} value={value} readOnly={busyKey === item.key} onChange={(event) => updateDraft(item.key, event.target.value)}
              className="mt-2.5 w-full resize-y rounded-lg border border-border bg-canvas px-3 py-2 text-sm leading-relaxed text-ink focus:border-cobalt focus:outline-none" />
            <div className="mt-2.5 flex flex-wrap items-center gap-2">
              <button type="button" onClick={() => void savePrompt(item)} disabled={!dirty || value.trim().length === 0 || isOffline || busy}
                className={promptPrimaryClass}>{busyKey === item.key ? 'Saving...' : 'Save prompt'}</button>
              {changed ? <button type="button" onClick={() => { dropDraft(item.key); clearSaved() }} disabled={busy} className={promptSecondaryClass}>Discard</button> : null}
              {item.is_custom ? <button type="button" onClick={() => void resetPromptItem(item)} disabled={isOffline || busy} className={promptSecondaryClass}>Reset to default</button> : null}
              {savedKey === item.key ? <span role="status" className="text-[13px] text-muted">Saved</span> : null}
            </div>
            {promptErrors[item.key] ? <p role="alert" className="mt-2 text-[13px] leading-[1.45] text-crimson">{promptErrors[item.key]}</p> : null}
          </section>
        )
      })}
    </div>
  )
}
