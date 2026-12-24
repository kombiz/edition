import { useState, type JSX } from 'react'
import { apiClient } from '../api/client'
import type { StoryCopySend } from '../api/types'
import { safeExternalUrl } from '../lib/url'
import { useFeatures } from '../state/features'

interface SendToIntakedProps {
  copyId: number
  /** The last try or existing intaked document for this story, if any. */
  sent?: StoryCopySend | null
  disabled?: boolean
  buttonClass: string
  className?: string
}

/** Sends or updates one story copy in intaked when the reader asks. */
export function SendToIntaked({ copyId, sent, disabled = false, buttonClass, className = '' }: SendToIntakedProps): JSX.Element | null {
  const { intaked } = useFeatures()
  // What happened here wins over what the page loaded.
  const [own, setOwn] = useState<StoryCopySend | null>(null)
  const [updatedHere, setUpdatedHere] = useState(false)
  const result = own ?? sent
  const [busy, setBusy] = useState(false)
  if (!intaked) return null

  const hasDoc = Boolean(result?.url)
  const settled = Boolean(result && !result.error && !result.older_in_intaked)

  async function send(): Promise<void> {
    const replacing = Boolean(result?.url)
    setBusy(true)
    try {
      const next = await apiClient.sendStoryCopy(copyId)
      setOwn(next)
      setUpdatedHere(replacing && !next.error && !next.older_in_intaked && !next.newer_in_intaked)
    } catch {
      setOwn({
        ...(result?.url ? { url: result.url, older_in_intaked: result.older_in_intaked, newer_in_intaked: result.newer_in_intaked } : {}),
        error: 'Edition didn’t answer.',
        updated_at: '',
      })
      setUpdatedHere(false)
    } finally {
      setBusy(false)
    }
  }

  const href = result?.url ? safeExternalUrl(result.url) : null
  const link = href ? (
    <> <a href={href} target="_blank" rel="noreferrer" className="inline-flex min-h-11 items-center text-cobalt underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-cobalt sm:min-h-0">Open it there</a></>
  ) : null
  const label = busy
    ? (hasDoc ? 'Updating…' : 'Sending…')
    : result?.error
      ? 'Try again'
      : hasDoc
        ? 'Update in intaked'
        : 'Send to intaked'

  return (
    <div className={`flex flex-wrap items-center gap-x-3 gap-y-2 ${className}`}>
      {settled ? null : (
        <button
          type="button"
          disabled={busy || disabled}
          title="Anyone on your private network can read it in intaked"
          onClick={() => void send()}
          className={buttonClass}
        >
          {label}
        </button>
      )}
      <p role="status" className="min-w-0 break-words text-[13px] text-muted empty:hidden">
        {busy || !result ? null : result.error ? (
          <>
            {hasDoc ? 'Not updated.' : 'Not sent.'} {result.error}
            {link}
          </>
        ) : result.newer_in_intaked ? (
          <>
            A newer copy is in intaked.
            {link}
          </>
        ) : result.older_in_intaked ? (
          <>
            An older copy is in intaked.
            {link}
          </>
        ) : (
          <>
            {updatedHere ? 'Updated in intaked.' : 'Sent to intaked.'}
            {link}
            {result.partly_searchable ? ' It’s a very long story, so keyword search there can miss the end.' : null}
          </>
        )}
      </p>
    </div>
  )
}
