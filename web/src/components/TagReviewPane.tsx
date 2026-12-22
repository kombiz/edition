import { useEffect, useId, useState } from 'react'
import { apiClient } from '../api/client'
import type { TagReview, TagRule } from '../api/types'

type RuleAction = 'keep' | 'alias' | 'parent'

const fieldClass = 'min-h-11 w-full rounded-lg border border-border bg-canvas px-3 text-sm text-ink sm:min-h-9'
const buttonClass = 'min-h-11 rounded-lg border border-border bg-canvas px-3 text-sm text-cobalt hover:bg-surface-hover disabled:opacity-50 sm:min-h-9'

export function TagReviewPane({ isOffline, onRuleSaved }: { isOffline: boolean; onRuleSaved?: () => void }) {
  const [review, setReview] = useState<TagReview | null>(null)
  const [slug, setSlug] = useState('')
  const [target, setTarget] = useState('')
  const [action, setAction] = useState<RuleAction>('keep')
  const [busy, setBusy] = useState(false)
  const [message, setMessage] = useState('')
  const suggestionsId = useId()

  useEffect(() => {
    if (isOffline) return
    const controller = new AbortController()
    apiClient.getTagReview(controller.signal).then(setReview).catch(() => {
      if (!controller.signal.aborted) setMessage('Couldn’t load tag review.')
    })
    return () => controller.abort()
  }, [isOffline])

  function selectRule(rule: TagRule) {
    setSlug(rule.slug)
    setTarget(rule.alias_of || rule.parent_slug || '')
    setAction(rule.alias_of ? 'alias' : rule.parent_slug ? 'parent' : 'keep')
    setMessage('')
  }

  async function updateReview(apply: () => Promise<void>, success: string) {
    if (busy || isOffline) return
    setBusy(true)
    setMessage('')
    try {
      await apply()
      setReview(await apiClient.getTagReview())
      setMessage(success)
    } catch (error) {
      setMessage(error instanceof Error ? error.message : 'Couldn’t save the review.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="mx-auto w-full max-w-2xl px-4 py-4 sm:px-5">
      {isOffline ? <p className="text-sm text-muted">Connect to the server to review tags.</p> : null}
      {!review && !message && !isOffline ? <p role="status" className="text-sm text-muted">Loading tag review…</p> : null}
      {review ? (
        <>
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border pb-4">
            <div>
              <p className="font-medium text-ink">{review.due ? 'Weekly review due' : 'Weekly review complete'}</p>
              {review.last_review ? (
                <p className="mt-1 text-xs text-muted">
                  Last reviewed {new Date(review.last_review).toLocaleDateString()}
                </p>
              ) : null}
            </div>
            <button type="button" className={buttonClass} disabled={busy || isOffline || !review.due}
              onClick={() => void updateReview(() => apiClient.finishTagReview(), 'Weekly review completed.')}>
              Finish weekly review
            </button>
          </div>

          <section aria-label="Tags awaiting review" className="py-4">
            <h3 className="text-sm font-semibold text-ink">Tags awaiting review</h3>
            {review.candidates?.length ? (
              <ul className="mt-2 flex flex-wrap gap-2">
                {review.candidates.map((candidate) => (
                  <li key={candidate}>
                    <button type="button" className={buttonClass} disabled={busy || isOffline} onClick={() => selectRule({ slug: candidate })}>
                      {candidate}
                    </button>
                  </li>
                ))}
              </ul>
            ) : <p className="mt-2 text-sm text-muted">No new tags to review.</p>}
          </section>

          <form className="grid gap-3 rounded-lg border border-border p-3" onSubmit={(event) => {
            event.preventDefault()
            void updateReview(async () => {
              await apiClient.saveTagRule({
                slug,
                alias_of: action === 'alias' ? target : undefined,
                parent_slug: action === 'parent' ? target : undefined,
              })
              onRuleSaved?.()
            }, 'Tag rule saved.')
          }}>
            <label className="space-y-1 text-sm text-ink">
              Tag or topic slug
              <input required value={slug} onChange={(event) => setSlug(event.target.value)} className={fieldClass} disabled={busy || isOffline} />
            </label>
            <label className="space-y-1 text-sm text-ink">
              Rule
              <select className={fieldClass} value={action} onChange={(event) => setAction(event.target.value as RuleAction)} disabled={busy || isOffline}>
                <option value="keep">Keep this tag</option>
                <option value="alias">Use another tag for this spelling</option>
                <option value="parent">Add a broader topic</option>
              </select>
            </label>
            {action !== 'keep' ? (
              <label className="space-y-1 text-sm text-ink">
                {action === 'alias' ? 'Standard tag' : 'Broader topic slug'}
                <input required list={suggestionsId} value={target} onChange={(event) => setTarget(event.target.value)} className={fieldClass} disabled={busy || isOffline} />
              </label>
            ) : null}
            <datalist id={suggestionsId}>
              {[...new Set([...(review.candidates ?? []), ...(review.rules ?? []).filter((rule) => !rule.alias_of).map((rule) => rule.slug)])]
                .filter((suggestion) => suggestion !== slug)
                .map((suggestion) => <option key={suggestion} value={suggestion} />)}
            </datalist>
            <button type="submit" className={`${buttonClass} justify-self-start`} disabled={busy || isOffline}>Save tag rule</button>
          </form>

          <section aria-label="Saved tag rules" className="mt-4">
            <h3 className="text-sm font-semibold text-ink">Saved rules</h3>
            <ul className="mt-2 divide-y divide-border">
              {review.rules?.map((rule) => (
                <li key={rule.slug}>
                  <button type="button" disabled={busy || isOffline} onClick={() => selectRule(rule)}
                    className="flex min-h-11 w-full flex-wrap items-center justify-between gap-x-3 break-all py-2 text-left text-sm hover:bg-surface-hover">
                    <span className="text-ink">{rule.slug}</span>
                    <span className="text-muted">
                      {rule.alias_of ? `Uses ${rule.alias_of}` : rule.parent_slug ? `Broader topic ${rule.parent_slug}` : 'Kept'}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          </section>
        </>
      ) : null}
      <p aria-live="polite" className="mt-3 text-sm text-muted">{message}</p>
    </div>
  )
}
