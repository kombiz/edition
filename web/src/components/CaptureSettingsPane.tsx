import { useEffect, useRef, useState, type JSX } from 'react'
import type { APIToken, CreateTokenResult } from '../api/types'
import { useFeatures } from '../state/features'
import { IntakedAutoSend } from './IntakedAutoSend'
import { errorText, promptPrimaryClass, promptSecondaryClass } from './settingsShared'

const SHORTCUT_BODY = '{"url":"<Shortcut Input>","saved_via":"shortcut","wait":false}'

// The modal owns this state so a new token stays visible after a tab change.
export function useCaptureSettings({
  open,
  active,
  isOffline,
  onLoadTokens,
  onCreateToken,
  onDeleteToken,
}: {
  open: boolean
  active: boolean
  isOffline: boolean
  onLoadTokens?: () => Promise<APIToken[]>
  onCreateToken?: (name: string) => Promise<CreateTokenResult>
  onDeleteToken?: (id: number) => Promise<void>
}) {
  const [tokens, setTokens] = useState<APIToken[] | null>(null)
  const [tokensLoading, setTokensLoading] = useState(false)
  const [tokensError, setTokensError] = useState<string | null>(null)
  const [tokenName, setTokenName] = useState('')
  const [created, setCreated] = useState<{ id: number; plaintext: string } | null>(null)
  const [copiedField, setCopiedField] = useState<string | null>(null)
  const [tokenBusy, setTokenBusy] = useState<'create' | number | null>(null)
  const [tokenActionError, setTokenActionError] = useState<string | null>(null)
  const sessionGenRef = useRef(0)

  useEffect(() => {
    sessionGenRef.current += 1
    if (open) return
    setTokens(null)
    setTokensLoading(false)
    setTokensError(null)
    setTokenName('')
    setCreated(null)
    setCopiedField(null)
    setTokenBusy(null)
    setTokenActionError(null)
  }, [open])

  useEffect(() => {
    if (open && active && !isOffline && tokens === null && !tokensLoading && !tokensError) void loadTokens()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, active, isOffline, tokens, tokensLoading, tokensError])

  async function loadTokens(): Promise<void> {
    if (!onLoadTokens || tokensLoading) return
    const gen = sessionGenRef.current
    setTokensLoading(true)
    setTokensError(null)
    try {
      const loaded = await onLoadTokens()
      if (gen !== sessionGenRef.current) return
      setTokens(loaded)
    } catch (error) {
      if (gen === sessionGenRef.current) setTokensError(errorText(error, 'Could not load tokens.'))
    } finally {
      if (gen === sessionGenRef.current) setTokensLoading(false)
    }
  }

  async function copyField(field: string, text: string): Promise<void> {
    setTokenActionError(null)
    try {
      if (!navigator.clipboard) throw new Error('Clipboard unavailable')
      await navigator.clipboard.writeText(text)
      setCopiedField(field)
    } catch {
      setCopiedField(null)
      setTokenActionError('Could not copy automatically. Select the text and copy it instead.')
    }
  }

  async function createToken(): Promise<void> {
    if (!onCreateToken || isOffline || tokenBusy !== null) return
    const name = tokenName.trim()
    if (name.length === 0) return
    const gen = sessionGenRef.current
    setTokenBusy('create')
    setTokenActionError(null)
    setCopiedField(null)
    try {
      const result = await onCreateToken(name)
      if (gen !== sessionGenRef.current) return
      setTokens((current) => [result.token, ...(current ?? [])])
      setTokenName('')
      setCreated({ id: result.token.id, plaintext: result.plaintext })
    } catch (error) {
      if (gen === sessionGenRef.current) setTokenActionError(errorText(error, 'Could not create token.'))
    } finally {
      if (gen === sessionGenRef.current) setTokenBusy(null)
    }
  }

  async function revokeToken(token: APIToken): Promise<void> {
    if (!onDeleteToken || isOffline || tokenBusy !== null) return
    const gen = sessionGenRef.current
    setTokenBusy(token.id)
    setTokenActionError(null)
    setCopiedField(null)
    try {
      await onDeleteToken(token.id)
      if (gen !== sessionGenRef.current) return
      setTokens((current) => current?.filter((item) => item.id !== token.id) ?? current)
      setCreated((current) => (current?.id === token.id ? null : current))
    } catch (error) {
      if (gen === sessionGenRef.current) setTokenActionError(errorText(error, 'Could not revoke token.'))
    } finally {
      if (gen === sessionGenRef.current) setTokenBusy(null)
    }
  }

  return {
    tokens,
    tokensLoading,
    tokensError,
    tokenName,
    setTokenName,
    createdPlaintext: created?.plaintext ?? null,
    copiedField,
    tokenBusy,
    tokenActionError,
    loadTokens,
    copyField,
    createToken,
    revokeToken,
  }
}

export function CaptureSettingsPane({
  state,
  isOffline,
}: {
  state: ReturnType<typeof useCaptureSettings>
  isOffline: boolean
}): JSX.Element {
  const {
    tokens,
    tokensLoading,
    tokensError,
    tokenName,
    setTokenName,
    createdPlaintext,
    copiedField,
    tokenBusy,
    tokenActionError,
    loadTokens,
    copyField,
    createToken,
    revokeToken,
  } = state
  const { intaked } = useFeatures()
  const origin = typeof window !== 'undefined' ? window.location.origin : ''
  const bookmarklet = `javascript:void(window.open('${origin}/#share=1&url='+encodeURIComponent(location.href)+'&title='+encodeURIComponent(document.title),'_blank','noreferrer,noopener,width=520,height=640'))`

  function copyRow(text: string, field: string, label: string, testId?: string): JSX.Element {
    return (
      <div className="flex flex-wrap items-center gap-2">
        <code data-testid={testId} className="min-w-0 flex-1 break-all rounded-md border border-border bg-canvas px-2 py-1.5 font-mono text-[12px] text-ink">{text}</code>
        <button type="button" onClick={() => void copyField(field, text)} className={promptSecondaryClass}>{label}</button>
        {copiedField === field ? <span role="status" className="text-[13px] text-muted">Copied</span> : null}
      </div>
    )
  }

  return (
    <div className="mx-auto w-full max-w-2xl space-y-3.5 px-4 py-4 sm:px-5">
      {isOffline ? <p role="status" className="rounded-lg border border-border-subtle bg-surface/60 px-3.5 py-3 text-[13px] leading-[1.45] text-muted">Connect to the server to manage API tokens.</p> : null}
      {intaked ? <IntakedAutoSend isOffline={isOffline} /> : null}
      <section aria-label="API tokens" className="rounded-xl border border-border bg-surface/40 px-4 py-3.5 sm:px-5">
        <h3 className="text-sm font-semibold text-ink">API tokens</h3>
        <p className="mt-1 text-[13px] leading-[1.45] text-muted">Create a token for Apple Shortcuts, scripts, or other clients. Revoking a token blocks it immediately.</p>
        <div className="mt-2.5 flex flex-wrap items-center gap-2">
          <input aria-label="Token name" placeholder="e.g. iPhone Shortcut" value={tokenName} onChange={(event) => setTokenName(event.target.value)} disabled={isOffline || tokenBusy !== null} className="min-h-[44px] min-w-0 flex-1 rounded-lg border border-border bg-canvas px-3 text-sm text-ink placeholder:text-subtle focus:border-cobalt focus:outline-none sm:min-h-[34px]" />
          <button type="button" onClick={() => void createToken()} disabled={isOffline || tokenBusy !== null || tokenName.trim().length === 0} className={promptPrimaryClass}>{tokenBusy === 'create' ? 'Creating...' : 'Create token'}</button>
        </div>
        {createdPlaintext ? (
          <div className="mt-3 rounded-lg border border-amber-save/30 bg-amber-soft px-3 py-2.5">
            <p className="text-[12px] font-medium text-amber-ink">Copy this token now. It will not be shown again.</p>
            <div className="mt-1.5">{copyRow(createdPlaintext, 'created', 'Copy token', 'created-token-plaintext')}</div>
          </div>
        ) : null}
        {tokensLoading ? <p role="status" className="mt-3 text-[13px] text-muted">Loading tokens...</p> : null}
        {tokensError ? (
          <div role="alert" className="mt-3 rounded-lg border border-crimson-border bg-crimson-soft px-3.5 py-3">
            <p className="text-[13px] leading-[1.45] text-crimson">{tokensError}</p><button type="button" onClick={() => void loadTokens()} className={`${promptSecondaryClass} mt-2`}>Retry</button>
          </div>
        ) : null}
        {!tokensLoading && !tokensError && tokens !== null && tokens.length === 0 ? <p className="mt-3 rounded-lg border border-border-subtle bg-canvas px-3 py-2.5 text-[13px] text-muted">No API tokens yet.</p> : null}
        {tokens !== null && tokens.length > 0 ? (
          <ul className="mt-3 divide-y divide-border-subtle rounded-lg border border-border-subtle bg-canvas">
            {tokens.map((token) => (
              <li key={token.id} className="flex items-center justify-between gap-2 px-3 py-2">
                <div className="min-w-0">
                  <p className="truncate text-sm font-medium text-ink">{token.name}</p>
                  <p className="mt-0.5 truncate text-[12px] text-subtle">{token.token_prefix}... · Created {token.created_at.slice(0, 10)} · Last used {token.last_used_at ? token.last_used_at.slice(0, 10) : 'Never'}</p>
                </div>
                <button type="button" onClick={() => void revokeToken(token)} disabled={isOffline || tokenBusy !== null} className={`${promptSecondaryClass} shrink-0`}>{tokenBusy === token.id ? 'Revoking...' : 'Revoke'}</button>
              </li>
            ))}
          </ul>
        ) : null}
        {tokenActionError ? <p role="alert" className="mt-2 text-[13px] leading-[1.45] text-crimson">{tokenActionError}</p> : null}
      </section>
      <section aria-label="iOS Shortcut" className="rounded-xl border border-border bg-surface/40 px-4 py-3.5 sm:px-5">
        <h3 className="text-sm font-semibold text-ink">iOS / iPadOS / iPhone Duo Shortcut</h3>
        <ol className="mt-2 list-decimal space-y-1 pl-5 text-[13px] leading-[1.45] text-muted">
          <li>Receive URLs from Share Sheet</li>
          <li>Get Contents of URL: POST to the endpoint with header Authorization: Bearer &lt;token&gt; and the JSON body.</li>
          <li>Show Result</li>
        </ol>
        <div className="mt-2.5 space-y-2">
          {copyRow(`POST ${origin}/api/saved`, 'endpoint', 'Copy endpoint')}
          {copyRow(SHORTCUT_BODY, 'body', 'Copy body')}
        </div>
      </section>
      <section aria-label="Browser bookmarklet" className="rounded-xl border border-border bg-surface/40 px-4 py-3.5 sm:px-5">
        <h3 className="text-sm font-semibold text-ink">Browser bookmarklet</h3>
        <p className="mt-1 text-[13px] leading-[1.45] text-muted">Save the current page with your existing browser session. Copy and save as a browser bookmark.</p>
        <div className="mt-2">{copyRow(bookmarklet, 'bookmarklet', 'Copy bookmarklet', 'bookmarklet-snippet')}</div>
      </section>
    </div>
  )
}
