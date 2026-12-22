import { useCallback, useEffect, useState } from 'react'
import type { RefObject } from 'react'
import { apiClient, ApiError } from '../api/client'
import type {
  AuthStatus,
  PasskeyRecord,
} from '../api/types'
import type { OfflineStore } from '../lib/offlineStore'
import {
  isPasskeySupported,
  startPasskeyLogin,
  startPasskeyRegistration,
} from '../lib/webauthn'
import { describeError, isBrowserOffline } from './readerShared'

const LOCAL_SIGNOUT_WARNING =
  'Signed out on this device. Could not reach server to end the remote session.'

interface AuthSliceOptions {
  offlineStore: OfflineStore
  setError: (error: string | null) => void
  setIsOffline: (offline: boolean) => void
  /** Wipes every slice on sign-out. A ref, because those slices are created later. */
  clearLocalSessionRef: RefObject<() => Promise<void>>
}

export function useAuthSlice({
  offlineStore,
  setError,
  setIsOffline,
  clearLocalSessionRef,
}: AuthSliceOptions) {
  const [auth, setAuth] = useState<AuthStatus | null>(null)
  const [authLoading, setAuthLoading] = useState(true)
  const [authVerified, setAuthVerified] = useState(false)
  const [offerPasskeyEnrollment, setOfferPasskeyEnrollment] = useState(false)

  const refreshAuth = useCallback(async () => {
    const cachedAuth = await offlineStore.loadAuth()
    const hydratedFromCache = Boolean(
      cachedAuth &&
        !cachedAuth.setup_required &&
        (!cachedAuth.auth_enabled || cachedAuth.authenticated),
    )
    if (hydratedFromCache && cachedAuth) {
      setAuth(cachedAuth)
      setAuthLoading(false)
    } else {
      setAuthLoading(true)
    }

    if (isBrowserOffline() && cachedAuth) {
      setAuth(cachedAuth)
      setIsOffline(true)
      setAuthLoading(false)
      setAuthVerified(true)
      return
    }

    try {
      const status = await apiClient.getAuthStatus()
      setAuth(status)
      setIsOffline(false)
      void offlineStore.saveAuth(status)
    } catch (err) {
      if (cachedAuth && !(err instanceof ApiError)) {
        setAuth(cachedAuth)
        setIsOffline(true)
      } else {
        setError(describeError(err, 'check sign-in status'))
      }
    } finally {
      setAuthLoading(false)
      setAuthVerified(true)
    }
  }, [offlineStore])

  useEffect(() => {
    void refreshAuth()
  }, [refreshAuth])

  const isAuthenticated = Boolean(
    auth && !auth.setup_required && (!auth.auth_enabled || auth.authenticated),
  )

  const applyAuth = useCallback(
    (status: AuthStatus, offerPasskey: boolean) => {
      setAuth(status)
      setError(null)
      setAuthVerified(true)
      void offlineStore.saveAuth(status)
      setOfferPasskeyEnrollment(offerPasskey)
    },
    [offlineStore],
  )

  const setup = useCallback(async (username: string, password: string) => {
    const status = await apiClient.setupOwner(username, password)
    applyAuth(
      status,
      isPasskeySupported() && Boolean(status.passkeys_enabled),
    )
  }, [applyAuth])

  const login = useCallback(
    async (password: string, username?: string): Promise<boolean> => {
      setError(null)
      try {
        const status = await apiClient.login(password, username)
        applyAuth(
          status,
          Boolean(status.authenticated) &&
            status.auth_method !== 'passkey' &&
            isPasskeySupported() &&
            Boolean(status.passkeys_enabled),
        )
        return true
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) {
          return false
        }
        setError(
          err instanceof Error && err.message.length > 0
            ? err.message
            : 'Could not sign in.',
        )
        return false
      }
    },
    [applyAuth],
  )

  const loginWithPasskey = useCallback(async (username?: string) => {
    const challenge = await apiClient.beginPasskeyLogin(username)
    const credential = await startPasskeyLogin(challenge.options)
    const status = await apiClient.finishPasskeyLogin(
      challenge.challenge_id,
      credential,
    )
    applyAuth(status, false)
  }, [applyAuth])

  const registerPasskey = useCallback(
    async (name: string): Promise<PasskeyRecord> => {
      const challenge = await apiClient.beginPasskeyRegistration()
      const credential = await startPasskeyRegistration(challenge.options)
      const result = await apiClient.finishPasskeyRegistration(
        challenge.challenge_id,
        name,
        credential,
      )
      applyAuth(result.auth, false)
      return result.passkey
    },
    [applyAuth],
  )

  const dismissPasskeyPrompt = useCallback(() => {
    setOfferPasskeyEnrollment(false)
  }, [])

  const finishLocalSignOut = useCallback(async (failure: unknown) => {
    try {
      await clearLocalSessionRef.current()
    } finally {
      setAuth((prev) => {
        const next = prev ? { ...prev, authenticated: false, auth_method: undefined } : { auth_enabled: true, authenticated: false }
        void offlineStore.saveAuth(next).catch(() => {})
        return next
      })
      setOfferPasskeyEnrollment(false)
      setError(failure ? LOCAL_SIGNOUT_WARNING : null)
    }
  }, [clearLocalSessionRef, offlineStore, setError])

  const logout = useCallback(async () => {
    let failure: unknown = null
    try {
      await apiClient.logout()
    } catch (err) {
      failure = err
    } finally {
      await finishLocalSignOut(failure)
    }
  }, [finishLocalSignOut])

  const logoutAll = useCallback(async () => {
    let failure: unknown = null
    try {
      await apiClient.logoutAll()
    } catch (err) {
      failure = err
    } finally {
      await finishLocalSignOut(failure)
    }
  }, [finishLocalSignOut])

  return {
    auth,
    setAuth,
    authLoading,
    authVerified,
    offerPasskeyEnrollment,
    isAuthenticated,
    refreshAuth,
    setup,
    login,
    loginWithPasskey,
    registerPasskey,
    dismissPasskeyPrompt,
    logout,
    logoutAll,
  }
}
