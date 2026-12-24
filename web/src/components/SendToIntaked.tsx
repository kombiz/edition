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

/** Sends, updates, or removes one story copy in intaked when the reader asks. */
export function SendToIntaked({ copyId, sent, disabled = false, buttonClass, className = '' }: SendToIntakedProps): JSX.Element | null {
  const { intaked } = useFeatures()
  // What happened here wins over what the page loaded (including null after removal).
  const [own, setOwn] = useState<StoryCopySend | null | undefined>(undefined)
  const [updatedHere, setUpdatedHere] = useState(false)
  const [removedHere, setRemovedHere] = useState(false)
  const [removeError, setRemoveError] = useState('')
  const [confirmingRemove, setConfirmingRemove] = useState(false)
  const result = own === undefined ? sent : own
  const [busy, setBusy] = useState<'send' | 'remove' | null>(null)
  if (!intaked) return null

  const hasDoc = Boolean(result?.url)
  const settled = Boolean(result && !result.error && !result.older_in_intaked)
  const canRemove = hasDoc && !result?.newer_in_intaked

  async function send(): Promise<void> {
    const replacing = Boolean(result?.url)
    setBusy('send')
    setRemoveError('')
    setRemovedHere(false)
    setConfirmingRemove(false)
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
      setBusy(null)
    }
  }

  async function remove(): Promise<void> {
    setBusy('remove')
    setRemoveError('')
    setRemovedHere(false)
    try {
      const next = await apiClient.removeStoryCopyFromIntaked(copyId)
      setOwn(next.sent)
      setUpdatedHere(false)
      setConfirmingRemove(false)
      if (next.error) {
        setRemoveError(next.error)
      } else if (!next.sent) {
        setRemovedHere(true)
      }
    } catch {
      setRemoveError('Edition didn’t answer.')
      setConfirmingRemove(false)
    } finally {
      setBusy(null)
    }
  }

  const href = result?.url ? safeExternalUrl(result.url) : null
  const link = href ? (
    <> <a href={href} target="_blank" rel="noreferrer" className="inline-flex min-h-11 items-center text-cobalt underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-cobalt sm:min-h-0">Open it there</a></>
  ) : null
  const label = busy === 'send'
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
          disabled={busy !== null || disabled}
          title="Anyone on your private network can read it in intaked"
          onClick={() => void send()}
          className={buttonClass}
        >
          {label}
        </button>
      )}
      {canRemove ? (
        confirmingRemove ? (
          <>
            <button
              type="button"
              disabled={busy !== null || disabled}
              onClick={() => void remove()}
              className={`${buttonClass} border-crimson text-crimson hover:text-crimson`}
            >
              {busy === 'remove' ? 'Removing…' : 'Remove from intaked for good'}
            </button>
            <button
              type="button"
              disabled={busy !== null}
              onClick={() => setConfirmingRemove(false)}
              className={buttonClass}
            >
              Keep it
            </button>
          </>
        ) : (
          <button
            type="button"
            disabled={busy !== null || disabled}
            onClick={() => setConfirmingRemove(true)}
            className={buttonClass}
          >
            {busy === 'remove' ? 'Removing…' : 'Remove from intaked'}
          </button>
        )
      ) : null}
      <p role="status" className="min-w-0 break-words text-[13px] text-muted empty:hidden">
        {busy !== null ? null : removeError ? (
          <>
            Not removed. {removeError}
            {link}
          </>
        ) : removedHere ? (
          'Removed from intaked.'
        ) : !result ? null : result.error ? (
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
