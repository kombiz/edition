import { useEffect, useState, type JSX } from 'react'
import { apiClient } from '../api/client'
import { SwitchRow } from './SwitchRow'

/** The one switch that lets Edition send tracked stories to intaked by itself. */
export function IntakedAutoSend({ isOffline }: { isOffline: boolean }): JSX.Element {
  // Null until the server says which way the switch is.
  const [on, setOn] = useState<boolean | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (isOffline) return
    const controller = new AbortController()
    apiClient.getIntakedSettings(controller.signal).then((settings) => {
      setOn(settings.auto_send)
      setError('')
    }).catch(() => {
      if (!controller.signal.aborted) setError('Couldn’t load this setting.')
    })
    return () => controller.abort()
  }, [isOffline])

  async function toggle(next: boolean): Promise<void> {
    setBusy(true)
    setError('')
    try {
      setOn((await apiClient.saveIntakedSettings({ auto_send: next })).auto_send)
    } catch {
      setError('Couldn’t save this setting. Try again.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <section aria-label="Send to intaked" className="rounded-xl border border-border bg-surface/40">
      <SwitchRow
        id="settings-intaked-auto-send"
        label="Send stories you track to intaked"
        description="Anyone on your tailnet can read what is sent. Edition sends each story in Tracked Stories and updates it when its sources or reactions change, at most every 6 hours. Your notes and tags stay in Edition."
        checked={on === true}
        disabled={isOffline || busy || on === null}
        onToggle={(next) => void toggle(next)}
      />
      <p className="max-w-[60ch] px-4 pb-3 text-[13px] leading-[1.45] text-muted sm:px-5">
        If you stop tracking a story, its document stays in intaked. To take it out, save a copy of the story and select Remove from intaked. Edition won’t send it by itself again.
      </p>
      {error ? <p role="alert" className="px-4 pb-3 text-[13px] text-crimson sm:px-5">{error}</p> : null}
    </section>
  )
}
