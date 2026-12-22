import { useEffect, useRef, useState, type JSX } from 'react'
import type { AuthStatus, PasskeyRecord } from '../api/types'
import { isPasskeySupported, suggestedPasskeyDeviceName } from '../lib/webauthn'
import { errorText, promptPrimaryClass, promptSecondaryClass } from './settingsShared'

const accountFieldClass =
  'min-h-[44px] w-full rounded-lg border border-border bg-canvas px-3 text-sm text-ink placeholder:text-subtle focus:border-cobalt focus:outline-none sm:min-h-[34px]'

// The modal owns this state so messages and loaded passkeys survive a tab change.
export function useAccountSettings({
  open,
  active,
  isOffline,
  auth,
  onLoadPasskeys,
  onRegisterPasskey,
  onDeletePasskey,
  onChangePassword,
  onClose,
}: {
  open: boolean
  active: boolean
  isOffline: boolean
  auth?: AuthStatus | null
  onLoadPasskeys?: () => Promise<PasskeyRecord[]>
  onRegisterPasskey?: (name: string) => Promise<PasskeyRecord>
  onDeletePasskey?: (id: number) => Promise<void>
  onChangePassword?: (currentPassword: string, newPassword: string) => Promise<void>
  onClose: () => void
}) {
  const [passkeys, setPasskeys] = useState<PasskeyRecord[] | null>(null)
  const [passkeysLoading, setPasskeysLoading] = useState(false)
  const [passkeysError, setPasskeysError] = useState<string | null>(null)
  const [passkeyName, setPasskeyName] = useState('')
  const [passkeyBusy, setPasskeyBusy] = useState<'register' | number | null>(null)
  const [passkeyMessage, setPasskeyMessage] = useState<string | null>(null)
  const [passkeyActionError, setPasskeyActionError] = useState<string | null>(null)
  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirmPassword, setConfirmPassword] = useState('')
  const [passwordBusy, setPasswordBusy] = useState(false)
  const [passwordMessage, setPasswordMessage] = useState<string | null>(null)
  const [passwordError, setPasswordError] = useState<string | null>(null)
  const [logoutBusy, setLogoutBusy] = useState(false)
  const canUsePasskeys = isPasskeySupported() && Boolean(auth?.passkeys_enabled)
  const sessionGenRef = useRef(0)

  useEffect(() => {
    sessionGenRef.current += 1
    setPasskeys(null)
    setPasskeysLoading(false)
    setPasskeysError(null)
    setPasskeyName('')
    setPasskeyBusy(null)
    setPasskeyMessage(null)
    setPasskeyActionError(null)
    setCurrentPassword('')
    setNewPassword('')
    setConfirmPassword('')
    setPasswordBusy(false)
    setPasswordMessage(null)
    setPasswordError(null)
    setLogoutBusy(false)
  }, [open])

  useEffect(() => {
    if (open && active && !isOffline && passkeys === null && !passkeysLoading && !passkeysError) void loadPasskeys()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, active, isOffline, passkeys, passkeysLoading, passkeysError])

  async function loadPasskeys(): Promise<void> {
    if (!onLoadPasskeys || passkeysLoading) return
    const gen = sessionGenRef.current
    setPasskeysLoading(true)
    setPasskeysError(null)
    try {
      const loaded = await onLoadPasskeys()
      if (gen !== sessionGenRef.current) return
      setPasskeys(loaded)
    } catch (error) {
      if (gen === sessionGenRef.current) setPasskeysError(errorText(error, 'Could not load passkeys.'))
    } finally {
      if (gen === sessionGenRef.current) setPasskeysLoading(false)
    }
  }

  async function registerPasskey(): Promise<void> {
    if (!onRegisterPasskey || isOffline || passkeyBusy !== null || !canUsePasskeys) return
    const gen = sessionGenRef.current
    setPasskeyBusy('register')
    setPasskeyMessage(null)
    setPasskeyActionError(null)
    try {
      const created = await onRegisterPasskey(passkeyName.trim() || suggestedPasskeyDeviceName())
      if (gen !== sessionGenRef.current) return
      setPasskeys((current) => [...(current ?? []), created])
      setPasskeyName('')
      setPasskeyMessage('Passkey added')
    } catch (error) {
      if (gen === sessionGenRef.current) setPasskeyActionError(errorText(error, 'Could not add passkey.'))
    } finally {
      if (gen === sessionGenRef.current) setPasskeyBusy(null)
    }
  }

  async function removePasskey(item: PasskeyRecord): Promise<void> {
    if (!onDeletePasskey || isOffline || passkeyBusy !== null) return
    const gen = sessionGenRef.current
    setPasskeyBusy(item.id)
    setPasskeyMessage(null)
    setPasskeyActionError(null)
    try {
      await onDeletePasskey(item.id)
      if (gen !== sessionGenRef.current) return
      setPasskeys((current) => current?.filter((entry) => entry.id !== item.id) ?? current)
    } catch (error) {
      if (gen === sessionGenRef.current) setPasskeyActionError(errorText(error, 'Could not remove passkey.'))
    } finally {
      if (gen === sessionGenRef.current) setPasskeyBusy(null)
    }
  }

  async function updatePassword(): Promise<void> {
    if (!onChangePassword || isOffline || passwordBusy) return
    setPasswordMessage(null)
    setPasswordError(null)
    if (newPassword !== confirmPassword) return setPasswordError('New password and confirmation do not match.')
    if (new TextEncoder().encode(newPassword).length < 8 || new TextEncoder().encode(newPassword).length > 72) return setPasswordError('New password must be 8-72 bytes.')
    const gen = sessionGenRef.current
    setPasswordBusy(true)
    try {
      await onChangePassword(currentPassword, newPassword)
      if (gen !== sessionGenRef.current) return
      setCurrentPassword('')
      setNewPassword('')
      setConfirmPassword('')
      setPasswordMessage('Password updated. Other sessions were signed out.')
    } catch (error) {
      if (gen === sessionGenRef.current) setPasswordError(errorText(error, 'Could not update password.'))
    } finally {
      if (gen === sessionGenRef.current) setPasswordBusy(false)
    }
  }

  async function signOut(handler: () => Promise<void> | void): Promise<void> {
    if (logoutBusy) return
    const gen = sessionGenRef.current
    setLogoutBusy(true)
    setPasskeyActionError(null)
    try {
      await handler()
      if (gen !== sessionGenRef.current) return
      onClose()
    } catch (error) {
      if (gen === sessionGenRef.current) setPasskeyActionError(errorText(error, 'Could not sign out.'))
    } finally {
      if (gen === sessionGenRef.current) setLogoutBusy(false)
    }
  }

  return {
    passkeys,
    passkeysLoading,
    passkeysError,
    passkeyName,
    setPasskeyName,
    passkeyBusy,
    passkeyMessage,
    passkeyActionError,
    currentPassword,
    setCurrentPassword,
    newPassword,
    setNewPassword,
    confirmPassword,
    setConfirmPassword,
    passwordBusy,
    passwordMessage,
    passwordError,
    logoutBusy,
    canUsePasskeys,
    loadPasskeys,
    registerPasskey,
    removePasskey,
    updatePassword,
    signOut,
  }
}

export function AccountSettingsPane({
  state,
  auth,
  isOffline,
  showPasskeys,
  showChangePassword,
  onLogout,
  onLogoutAll,
}: {
  state: ReturnType<typeof useAccountSettings>
  auth?: AuthStatus | null
  isOffline: boolean
  showPasskeys: boolean
  showChangePassword: boolean
  onLogout?: () => Promise<void> | void
  onLogoutAll?: () => Promise<void> | void
}): JSX.Element {
  const {
    passkeys,
    passkeysLoading,
    passkeysError,
    passkeyName,
    setPasskeyName,
    passkeyBusy,
    passkeyMessage,
    passkeyActionError,
    currentPassword,
    setCurrentPassword,
    newPassword,
    setNewPassword,
    confirmPassword,
    setConfirmPassword,
    passwordBusy,
    passwordMessage,
    passwordError,
    logoutBusy,
    canUsePasskeys,
    loadPasskeys,
    registerPasskey,
    removePasskey,
    updatePassword,
    signOut,
  } = state
  const signInMethod =
    auth?.auth_method === 'passkey'
      ? 'Signed in with passkey'
      : auth?.auth_method === 'password'
        ? 'Signed in with password'
        : auth?.auth_method === 'oidc'
          ? `Signed in with ${auth?.oidc_provider_name || 'SSO'}`
          : 'Signed in'

  return (
    <div className="mx-auto w-full max-w-2xl space-y-3.5 px-4 py-4 sm:px-5">
      <section aria-label="Session" className="rounded-xl border border-border bg-surface/40 px-4 py-3.5 sm:px-5">
        <h3 className="text-sm font-semibold text-ink">Session</h3>
        {auth?.username ? <p className="mt-1 text-[13px] leading-[1.45] text-muted">Signed in as <span className="font-medium text-ink">{auth.username}</span></p> : null}
        <p className="mt-1 text-[13px] leading-[1.45] text-muted">{signInMethod}</p>
        <div className="mt-2.5 flex flex-wrap items-center gap-2">
          {onLogout ? <button type="button" onClick={() => void signOut(onLogout)} disabled={logoutBusy} className={promptSecondaryClass}>{logoutBusy ? 'Signing out...' : 'Sign out'}</button> : null}
          {onLogoutAll && auth?.username ? <button type="button" onClick={() => void signOut(onLogoutAll)} disabled={logoutBusy} className={promptSecondaryClass}>Sign out everywhere</button> : null}
        </div>
      </section>

      {showPasskeys && !auth?.oidc_only ? (
        <section aria-label="Passkeys" className="rounded-xl border border-border bg-surface/40 px-4 py-3.5 sm:px-5">
          <h3 className="text-sm font-semibold text-ink">Passkeys</h3>
          <p className="mt-1 text-[13px] leading-[1.45] text-muted">Sign in without a password using this device's screen lock.</p>
          {!canUsePasskeys ? <p role="status" className="mt-2 rounded-lg border border-border-subtle bg-surface/60 px-3 py-2 text-[13px] leading-[1.45] text-muted">Passkeys require HTTPS (open Edition over Tailscale HTTPS).</p> : null}
          {isOffline ? <p role="status" className="mt-2 rounded-lg border border-border-subtle bg-surface/60 px-3 py-2 text-[13px] leading-[1.45] text-muted">Connect to the server to manage passkeys.</p> : null}
          <div className="mt-2.5 flex flex-wrap items-center gap-2">
            <input aria-label="Passkey name" placeholder="e.g. MacBook Pro or iPhone Duo" value={passkeyName} onChange={(event) => setPasskeyName(event.target.value)} disabled={isOffline || passkeyBusy !== null} className={`${accountFieldClass} flex-1`} />
            <button type="button" onClick={() => void registerPasskey()} disabled={isOffline || passkeyBusy !== null || !canUsePasskeys} className={promptPrimaryClass}>{passkeyBusy === 'register' ? 'Adding...' : 'Add passkey'}</button>
          </div>
          {passkeyMessage ? <p role="status" className="mt-2 text-[13px] leading-[1.45] text-muted">{passkeyMessage}</p> : null}
          {passkeyActionError ? <p role="alert" className="mt-2 text-[13px] leading-[1.45] text-crimson">{passkeyActionError}</p> : null}
          {passkeysError ? <div role="alert" className="mt-3 rounded-lg border border-crimson-border bg-crimson-soft px-3.5 py-3"><p className="text-[13px] leading-[1.45] text-crimson">{passkeysError}</p><button type="button" onClick={() => void loadPasskeys()} className={`${promptSecondaryClass} mt-2`}>Retry</button></div> : null}
          {!passkeysLoading && !passkeysError && passkeys !== null && passkeys.length === 0 ? <p className="mt-3 rounded-lg border border-border-subtle bg-canvas px-3 py-2.5 text-[13px] text-muted">No passkeys registered yet.</p> : null}
          {passkeys !== null && passkeys.length > 0 ? (
            <ul className="mt-3 divide-y divide-border-subtle rounded-lg border border-border-subtle bg-canvas">
              {passkeys.map((item) => (
                <li key={item.id} className="flex items-center justify-between gap-2 px-3 py-2">
                  <div className="min-w-0">
                    <p className="truncate text-sm font-medium text-ink">{item.name}</p>
                    <p className="mt-0.5 truncate text-[12px] text-subtle">Created {item.created_at.slice(0, 10)} · Last used {item.last_used_at ? item.last_used_at.slice(0, 10) : 'Never'}</p>
                  </div>
                  <button type="button" onClick={() => void removePasskey(item)} disabled={isOffline || passkeyBusy !== null} className={`${promptSecondaryClass} shrink-0`}>{passkeyBusy === item.id ? 'Removing...' : 'Remove'}</button>
                </li>
              ))}
            </ul>
          ) : null}
        </section>
      ) : null}

      {showChangePassword && auth?.username && !auth?.oidc_only ? (
        <section aria-label="Change password" className="rounded-xl border border-border bg-surface/40 px-4 py-3.5 sm:px-5">
          <h3 className="text-sm font-semibold text-ink">Change password</h3>
          <p className="mt-1 text-[13px] leading-[1.45] text-muted">Updating your password signs out every other session.</p>
          <div className="mt-2.5 space-y-2">
            <input aria-label="Current password" placeholder="Current password" type="password" autoComplete="current-password" value={currentPassword} onChange={(event) => setCurrentPassword(event.target.value)} disabled={isOffline || passwordBusy} className={accountFieldClass} />
            <input aria-label="New password" placeholder="New password (8+ characters)" type="password" autoComplete="new-password" value={newPassword} onChange={(event) => setNewPassword(event.target.value)} disabled={isOffline || passwordBusy} className={accountFieldClass} />
            <input aria-label="Confirm new password" placeholder="Confirm new password" type="password" autoComplete="new-password" value={confirmPassword} onChange={(event) => setConfirmPassword(event.target.value)} disabled={isOffline || passwordBusy} className={accountFieldClass} />
            <button type="button" onClick={() => void updatePassword()} disabled={isOffline || passwordBusy} className={promptPrimaryClass}>{passwordBusy ? 'Updating...' : 'Update password'}</button>
          </div>
          {passwordMessage ? <p role="status" className="mt-2 text-[13px] leading-[1.45] text-muted">{passwordMessage}</p> : null}
          {passwordError ? <p role="alert" className="mt-2 text-[13px] leading-[1.45] text-crimson">{passwordError}</p> : null}
        </section>
      ) : null}
    </div>
  )
}
