import { useState, type JSX } from 'react'
import { apiClient } from '../api/client'
import type { StoryCopySend } from '../api/types'
import { safeExternalUrl } from '../lib/url'
import { useFeatures } from '../state/features'

interface SendToIntakedProps {
  copyId: number
  /** The last try, if there was one. */
  sent?: StoryCopySend | null
  disabled?: boolean
  buttonClass: string
  className?: string
}

/** Sends one story copy to intaked, once, when the reader asks. */
export function SendToIntaked({ copyId, sent, disabled = false, buttonClass, className = '' }: SendToIntakedProps): JSX.Element | null {
  const { intaked } = useFeatures()
  // What happened here wins over what the page loaded.
  const [own, setOwn] = useState<StoryCopySend | null>(null)
  const result = own ?? sent
  const [busy, setBusy] = useState(false)
  if (!intaked) return null

  async function send(): Promise<void> {
    setBusy(true)
    try {
      setOwn(await apiClient.sendStoryCopy(copyId))
    } catch {
      setOwn({ error: 'Edition didn’t answer.', updated_at: '' })
    } finally {
      setBusy(false)
    }
  }

  const arrived = result && !result.error
  const href = arrived && result.url ? safeExternalUrl(result.url) : null
  return (
    <div className={`flex flex-wrap items-center gap-x-3 gap-y-2 ${className}`}>
      {arrived ? null : (
        <button
          type="button"
          disabled={busy || disabled}
          title="Anyone on your private network can read it in intaked"
          onClick={() => void send()}
          className={buttonClass}
        >
          {busy ? 'Sending…' : result ? 'Try again' : 'Send to intaked'}
        </button>
      )}
      <p role="status" className="min-w-0 break-words text-[13px] text-muted empty:hidden">
        {busy || !result ? null : arrived ? (
          <>
            Sent to intaked.
            {href ? <> <a href={href} target="_blank" rel="noreferrer" className="inline-flex min-h-11 items-center text-cobalt underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-cobalt sm:min-h-0">Open it there</a></> : null}
            {result.partly_searchable ? ' It’s a very long story, so keyword search there can miss the end.' : null}
          </>
        ) : `Not sent. ${result.error}`}
      </p>
    </div>
  )
}
