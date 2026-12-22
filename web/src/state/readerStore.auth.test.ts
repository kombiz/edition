import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AuthStatus, PasskeyRecord, SyncSnapshot } from '../api/types'
import { createMemoryOfflineStore } from '../lib/offlineStore'
import {
  isPasskeySupported,
  startPasskeyLogin,
  startPasskeyRegistration,
} from '../lib/webauthn'
import { useReaderStore } from './readerStore'
import {
  clone,
  jsonResponse,
  installFetch,
  authFixture,
  articleFixture,
  nixieBadge,
  sidebarFixture,
  readerRoutes,
} from './readerStore.fixtures'

vi.mock('../lib/webauthn', () => ({
  isPasskeySupported: vi.fn(() => false),
  startPasskeyLogin: vi.fn(),
  startPasskeyRegistration: vi.fn(),
}))

describe('useReaderStore auth', () => {
  beforeEach(() => {
    vi.unstubAllGlobals()
    vi.mocked(isPasskeySupported).mockReturnValue(false)
    vi.mocked(startPasskeyLogin).mockReset()
    vi.mocked(startPasskeyRegistration).mockReset()
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('TestLogin401AndLogoutTransitions', async () => {
    let loginStatus = 401
    let loginBody: unknown = { error: 'invalid password' }
    installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({ auth_enabled: true, authenticated: false }),
        'POST /api/auth/login': () => jsonResponse(loginBody, loginStatus),
        'POST /api/auth/logout': () => jsonResponse({}),
      }),
    )

    const { result } = renderHook(() => useReaderStore())
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    expect(result.current.auth).toEqual({ auth_enabled: true, authenticated: false })

    let accepted = true
    await act(async () => {
      accepted = await result.current.login('wrong')
    })
    expect(accepted).toBe(false)
    expect(result.current.auth).toEqual({ auth_enabled: true, authenticated: false })
    expect(result.current.error).toBeNull()

    loginStatus = 200
    loginBody = { auth_enabled: true, authenticated: true }
    await act(async () => {
      accepted = await result.current.login('right')
    })
    expect(accepted).toBe(true)
    expect(result.current.auth).toEqual({ auth_enabled: true, authenticated: true })

    await act(async () => {
      await result.current.logout()
    })
    expect(result.current.auth).toEqual({ auth_enabled: true, authenticated: false })
  })

  it('TestLoginRateLimitAndNetworkErrorsStayVisible', async () => {
    let mode: 'rate-limit' | 'network' = 'rate-limit'
    installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({ auth_enabled: true, authenticated: false }),
        'POST /api/auth/login': () => {
          if (mode === 'network') {
            return Promise.reject(new Error('Network offline'))
          }
          return jsonResponse(
            { error: 'Too many sign-in attempts. Try again in 60 seconds.' },
            429,
          )
        },
      }),
    )

    const { result } = renderHook(() => useReaderStore())
    await waitFor(() => expect(result.current.authLoading).toBe(false))

    let accepted = true
    await act(async () => {
      accepted = await result.current.login('wrong')
    })
    expect(accepted).toBe(false)
    expect(result.current.error).toBe(
      'Too many sign-in attempts. Try again in 60 seconds.',
    )
    expect(result.current.auth).toEqual({
      auth_enabled: true,
      authenticated: false,
    })

    mode = 'network'
    await act(async () => {
      accepted = await result.current.login('wrong')
    })
    expect(accepted).toBe(false)
    expect(result.current.error).toBe('Network offline')
    expect(result.current.auth).toEqual({
      auth_enabled: true,
      authenticated: false,
    })
  })

  it('TestAuthVerifiedTracksServerVerificationAndOfflineMode', async () => {
    let settleAuth!: (response: Response) => void
    const authResponse = new Promise<Response>((resolve) => {
      settleAuth = resolve
    })
    installFetch(
      readerRoutes({
        'GET /api/auth/status': () => authResponse,
      }),
    )

    const { result, unmount } = renderHook(() => useReaderStore())
    expect(result.current.authVerified).toBe(false)

    await act(async () => {
      settleAuth(jsonResponse(clone(authFixture)))
      await authResponse
    })
    await waitFor(() => expect(result.current.authVerified).toBe(true))
    unmount()

    const offlineStore = createMemoryOfflineStore()
    await offlineStore.saveAuth({ auth_enabled: true, authenticated: true })
    const onLineSpy = vi
      .spyOn(navigator, 'onLine', 'get')
      .mockImplementation(() => false)
    try {
      const offlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() =>
        expect(offlineHook.result.current.authVerified).toBe(true),
      )
      expect(offlineHook.result.current.auth).toMatchObject({
        auth_enabled: true,
        authenticated: true,
      })
      offlineHook.unmount()
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestLogoutWipesOfflineCacheAnd401PreservesOutbox', async () => {
    const offlineStore = createMemoryOfflineStore()
    let online = true
    const onLineSpy = vi.spyOn(navigator, 'onLine', 'get').mockImplementation(() => online)

    installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({ auth_enabled: true, authenticated: true }),
        'POST /api/auth/logout': () => jsonResponse({ ok: true }),
        'POST /api/articles/20/read': () => jsonResponse({ error: 'unauthorized' }, 401),
      }),
    )

    try {
      // Queue an offline change, come online, hit 401 -> outbox stays intact & user prompted to sign in.
      const hook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(hook.result.current.authLoading).toBe(false))
      act(() => {
        hook.result.current.selectScope('all', null)
      })
      await act(async () => {
        await hook.result.current.refresh()
      })

      online = false
      await act(async () => {
        await hook.result.current.toggleArticleRead(20, true)
      })
      expect(hook.result.current.pendingSyncCount).toBe(1)

      online = true
      await act(async () => {
        await hook.result.current.syncNow()
      })
      expect(hook.result.current.pendingSyncCount).toBe(1)
      expect(hook.result.current.auth?.authenticated).toBe(false)
      expect(hook.result.current.toast?.message).toMatch(/Sign in to sync/i)

      // Logout clears all cached sidebar/stream/articles/outbox and marks cached auth signed out.
      await act(async () => {
        await hook.result.current.logout()
      })
      expect(await offlineStore.loadSidebar()).toBeNull()
      expect(await offlineStore.listMutations()).toHaveLength(0)
      expect(await offlineStore.loadAuth()).toEqual({
        auth_enabled: true,
        authenticated: false,
      })
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestOfflineLogoutStillClearsLocalSessionAndWarns', async () => {
    const offlineStore = createMemoryOfflineStore()
    installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({ auth_enabled: true, authenticated: true }),
        'POST /api/auth/logout': () =>
          Promise.reject(new Error('Network offline')),
      }),
    )

    const { result } = renderHook(() => useReaderStore(offlineStore))
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    act(() => {
      result.current.selectScope('all', null)
    })
    await act(async () => {
      await result.current.refresh()
    })
    expect(result.current.items.length).toBeGreaterThan(0)
    expect(await offlineStore.loadSidebar()).not.toBeNull()

    await act(async () => {
      await result.current.logout()
    })

    expect(result.current.auth).toMatchObject({
      auth_enabled: true,
      authenticated: false,
    })
    expect(result.current.auth?.auth_method).toBeUndefined()
    expect(result.current.items).toEqual([])
    expect(result.current.articles).toEqual({})
    expect(result.current.sidebar).toBeNull()
    expect(result.current.offerPasskeyEnrollment).toBe(false)
    expect(result.current.error).toMatch(
      /Signed out on this device\. Could not reach server/i,
    )
    expect(await offlineStore.loadSidebar()).toBeNull()
    expect(await offlineStore.listMutations()).toHaveLength(0)
    expect(await offlineStore.loadAuth()).toMatchObject({
      authenticated: false,
    })
  })

  it('TestOfflineLogoutAllStillClearsLocalSessionAndWarns', async () => {
    const offlineStore = createMemoryOfflineStore()
    installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({ auth_enabled: true, authenticated: true }),
        'POST /api/auth/logout-all': () =>
          Promise.reject(new Error('Network offline')),
      }),
    )

    const { result } = renderHook(() => useReaderStore(offlineStore))
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    act(() => {
      result.current.selectScope('all', null)
    })
    await act(async () => {
      await result.current.refresh()
    })
    expect(result.current.items.length).toBeGreaterThan(0)
    expect(await offlineStore.loadSidebar()).not.toBeNull()

    await act(async () => {
      await result.current.logoutAll()
    })

    expect(result.current.auth).toMatchObject({
      auth_enabled: true,
      authenticated: false,
    })
    expect(result.current.auth?.auth_method).toBeUndefined()
    expect(result.current.items).toEqual([])
    expect(result.current.sidebar).toBeNull()
    expect(result.current.error).toMatch(
      /Signed out on this device\. Could not reach server/i,
    )
    expect(await offlineStore.loadSidebar()).toBeNull()
    expect(await offlineStore.listMutations()).toHaveLength(0)
    expect(await offlineStore.loadAuth()).toMatchObject({
      authenticated: false,
    })
  })

  it('TestLateSyncAfterLogoutDoesNotRehydrateLocalState', async () => {
    const offlineStore = createMemoryOfflineStore()
    let resolveSync!: (response: Response) => void
    let markSyncStarted!: () => void
    const syncStarted = new Promise<void>((resolve) => {
      markSyncStarted = resolve
    })
    const laterSnapshot: SyncSnapshot = {
      server_time: '2026-11-28T16:00:00Z',
      full: true,
      sidebar: clone(sidebarFixture),
      clusters: [],
      articles: [
        {
          ...articleFixture(10, 1, 'Late Article'),
          content_html: '<p>Late body</p>',
          topics: [nixieBadge],
        },
      ],
      active_cluster_ids: [],
    }
    installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({ auth_enabled: true, authenticated: true }),
        'POST /api/auth/logout': () => jsonResponse({ ok: true }),
        'GET /api/sync': () => {
          markSyncStarted()
          return new Promise<Response>((resolve) => {
            resolveSync = resolve
          })
        },
      }),
    )

    const { result } = renderHook(() => useReaderStore(offlineStore))
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    act(() => {
      result.current.selectScope('all', null)
    })
    await act(async () => {
      await result.current.refresh()
    })
    await syncStarted

    await act(async () => {
      await result.current.logout()
    })
    expect(result.current.items).toEqual([])
    expect(result.current.sidebar).toBeNull()

    await act(async () => {
      resolveSync(jsonResponse(clone(laterSnapshot)))
      await new Promise((resolve) => setTimeout(resolve, 0))
    })

    expect(result.current.items).toEqual([])
    expect(result.current.articles).toEqual({})
    expect(result.current.sidebar).toBeNull()
    expect(await offlineStore.loadSyncMeta()).toBeNull()
    expect(await offlineStore.loadCorpus()).toMatchObject({
      sidebar: null,
      articles: [],
    })
  })

  it('TestSetupOffersPasskeyEnrollmentOnSecureContext', async () => {
    vi.mocked(isPasskeySupported).mockReturnValue(true)
    const setupStatus: AuthStatus = {
      auth_enabled: true,
      setup_required: false,
      authenticated: true,
      auth_method: 'password',
      username: 'jesse',
      passkey_count: 0,
      passkeys_enabled: true,
    }
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({
            auth_enabled: true,
            setup_required: true,
            authenticated: false,
          }),
        'POST /api/auth/setup': () => jsonResponse(setupStatus, 201),
      }),
    )
    const offlineStore = createMemoryOfflineStore()

    const { result } = renderHook(() => useReaderStore(offlineStore))
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    expect(result.current.auth?.setup_required).toBe(true)

    await act(async () => {
      await result.current.setup('jesse', 'hunter2!')
    })

    expect(result.current.auth).toEqual(setupStatus)
    expect(result.current.authVerified).toBe(true)
    expect(result.current.offerPasskeyEnrollment).toBe(true)
    expect(await offlineStore.loadAuth()).toEqual(setupStatus)
    const setupCall = fetchMock.mock.calls.find(
      ([input]) => String(input) === '/api/auth/setup',
    )
    expect(JSON.parse(String(setupCall?.[1]?.body))).toEqual({
      username: 'jesse',
      password: 'hunter2!',
    })
  })

  it('TestSetupSkipsPasskeyEnrollmentOnInsecureContext', async () => {
    const setupStatus: AuthStatus = {
      auth_enabled: true,
      setup_required: false,
      authenticated: true,
      auth_method: 'password',
      username: 'jesse',
      passkey_count: 0,
      passkeys_enabled: true,
    }
    installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({
            auth_enabled: true,
            setup_required: true,
            authenticated: false,
          }),
        'POST /api/auth/setup': () => jsonResponse(setupStatus, 201),
      }),
    )

    const { result } = renderHook(() => useReaderStore())
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    await act(async () => {
      await result.current.setup('jesse', 'hunter2!')
    })

    expect(result.current.offerPasskeyEnrollment).toBe(false)
  })

  it('TestPasswordLoginOffersPasskeyEvenWithExistingPasskeys', async () => {
    vi.mocked(isPasskeySupported).mockReturnValue(true)
    const loginStatus: AuthStatus = {
      auth_enabled: true,
      authenticated: true,
      auth_method: 'password',
      passkey_count: 2,
      passkeys_enabled: true,
    }
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({ auth_enabled: true, authenticated: false }),
        'POST /api/auth/login': () => jsonResponse(loginStatus),
      }),
    )

    const { result } = renderHook(() => useReaderStore())
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    await act(async () => {
      await result.current.login('hunter2', 'jesse')
    })

    expect(result.current.auth).toEqual(loginStatus)
    expect(result.current.offerPasskeyEnrollment).toBe(true)
    const loginCall = fetchMock.mock.calls.find(
      ([input]) => String(input) === '/api/auth/login',
    )
    expect(JSON.parse(String(loginCall?.[1]?.body))).toEqual({
      username: 'jesse',
      password: 'hunter2',
    })
  })

  it('TestPasswordLoginSkipsPasskeyOfferOnInsecureContext', async () => {
    const loginStatus: AuthStatus = {
      auth_enabled: true,
      authenticated: true,
      auth_method: 'password',
      passkey_count: 2,
      passkeys_enabled: true,
    }
    installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({ auth_enabled: true, authenticated: false }),
        'POST /api/auth/login': () => jsonResponse(loginStatus),
      }),
    )

    const { result } = renderHook(() => useReaderStore())
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    await act(async () => {
      await result.current.login('hunter2')
    })

    expect(result.current.offerPasskeyEnrollment).toBe(false)
  })

  it('TestPasskeyLoginNeverOffersPasskeyEnrollment', async () => {
    const loginStatus: AuthStatus = {
      auth_enabled: true,
      authenticated: true,
      auth_method: 'passkey',
      passkey_count: 1,
      passkeys_enabled: true,
    }
    const options = { publicKey: { challenge: 'AQID' } }
    vi.mocked(startPasskeyLogin).mockResolvedValue({
      id: 'credential-id',
      rawId: 'AQID',
      type: 'public-key',
    })
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({ auth_enabled: true, authenticated: false }),
        'POST /api/auth/passkey/login/begin': () =>
          jsonResponse({ challenge_id: 'login-1', options }),
        'POST /api/auth/passkey/login/finish': () =>
          jsonResponse(loginStatus),
      }),
    )
    const offlineStore = createMemoryOfflineStore()

    const { result } = renderHook(() => useReaderStore(offlineStore))
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    await act(async () => {
      await result.current.loginWithPasskey('jesse')
    })

    expect(startPasskeyLogin).toHaveBeenCalledWith(options)
    expect(result.current.auth).toEqual(loginStatus)
    expect(result.current.authVerified).toBe(true)
    expect(result.current.offerPasskeyEnrollment).toBe(false)
    expect(await offlineStore.loadAuth()).toEqual(loginStatus)
    const finishCall = fetchMock.mock.calls.find(
      ([input]) => String(input) === '/api/auth/passkey/login/finish',
    )
    expect(JSON.parse(String(finishCall?.[1]?.body))).toEqual({
      challenge_id: 'login-1',
      credential: {
        id: 'credential-id',
        rawId: 'AQID',
        type: 'public-key',
      },
    })
  })

  it('TestRegisterPasskeyClearsPromptAndUpdatesPasskeyCount', async () => {
    vi.mocked(isPasskeySupported).mockReturnValue(true)
    const passwordStatus: AuthStatus = {
      auth_enabled: true,
      authenticated: true,
      auth_method: 'password',
      passkey_count: 0,
      passkeys_enabled: true,
    }
    const passkey: PasskeyRecord = {
      id: 5,
      user_id: 1,
      name: 'MacBook',
      backup_eligible: true,
      backup_state: true,
      created_at: '2026-12-01T10:00:00Z',
      last_used_at: null,
    }
    const passkeyStatus: AuthStatus = {
      ...passwordStatus,
      auth_method: 'passkey',
      passkey_count: 1,
    }
    const options = { publicKey: { challenge: 'AQID' } }
    vi.mocked(startPasskeyRegistration).mockResolvedValue({
      id: 'credential-id',
      rawId: 'AQID',
      type: 'public-key',
    })
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({ auth_enabled: true, authenticated: false }),
        'POST /api/auth/login': () => jsonResponse(passwordStatus),
        'POST /api/auth/passkey/register/begin': () =>
          jsonResponse({ challenge_id: 'register-1', options }),
        'POST /api/auth/passkey/register/finish': () =>
          jsonResponse({ passkey, auth: passkeyStatus }, 201),
      }),
    )
    const offlineStore = createMemoryOfflineStore()

    const { result } = renderHook(() => useReaderStore(offlineStore))
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    await act(async () => {
      await result.current.login('hunter2')
    })
    expect(result.current.offerPasskeyEnrollment).toBe(true)

    let registered!: PasskeyRecord
    await act(async () => {
      registered = await result.current.registerPasskey('MacBook')
    })

    expect(registered).toEqual(passkey)
    expect(result.current.auth).toEqual(passkeyStatus)
    expect(result.current.auth?.passkey_count).toBe(1)
    expect(result.current.offerPasskeyEnrollment).toBe(false)
    expect(await offlineStore.loadAuth()).toEqual(passkeyStatus)
    expect(startPasskeyRegistration).toHaveBeenCalledWith(options)
    const finishCall = fetchMock.mock.calls.find(
      ([input]) => String(input) === '/api/auth/passkey/register/finish',
    )
    expect(JSON.parse(String(finishCall?.[1]?.body))).toEqual({
      challenge_id: 'register-1',
      name: 'MacBook',
      credential: {
        id: 'credential-id',
        rawId: 'AQID',
        type: 'public-key',
      },
    })
  })

  it('TestLogoutAllClearsLocalDataAndSession', async () => {
    const signedIn: AuthStatus = {
      auth_enabled: true,
      authenticated: true,
      passkeys_enabled: true,
    }
    const signedOut: AuthStatus = { ...signedIn, authenticated: false }
    installFetch(
      readerRoutes({
        'GET /api/auth/status': () => jsonResponse(signedIn),
        'POST /api/auth/logout-all': () => jsonResponse(signedOut),
      }),
    )
    const offlineStore = createMemoryOfflineStore()

    const { result } = renderHook(() => useReaderStore(offlineStore))
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    act(() => {
      result.current.selectScope('all', null)
    })
    await act(async () => {
      await result.current.refresh()
    })
    expect(await offlineStore.loadSidebar()).not.toBeNull()

    await act(async () => {
      await result.current.logoutAll()
    })

    expect(result.current.auth).toEqual(signedOut)
    expect(result.current.offerPasskeyEnrollment).toBe(false)
    expect(result.current.items).toEqual([])
    expect(await offlineStore.loadSidebar()).toBeNull()
    expect(await offlineStore.listMutations()).toHaveLength(0)
    expect(await offlineStore.loadAuth()).toEqual(signedOut)
  })

  it('TestSetupRequiredNeverStartsSync', async () => {
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({
            auth_enabled: true,
            setup_required: true,
            authenticated: false,
          }),
      }),
    )

    const { result } = renderHook(() => useReaderStore())
    await waitFor(() => expect(result.current.authLoading).toBe(false))

    expect(result.current.auth).toMatchObject({
      setup_required: true,
      authenticated: false,
    })
    expect(result.current.offerPasskeyEnrollment).toBe(false)
    expect(
      fetchMock.mock.calls.some(([input]) =>
        String(input).startsWith('/api/sync'),
      ),
    ).toBe(false)
  })

  it('TestCachedSetupRequiredNeverHydratesAsAuthenticated', async () => {
    const offlineStore = createMemoryOfflineStore()
    await offlineStore.saveAuth({
      auth_enabled: true,
      setup_required: true,
      authenticated: false,
    })
    const onLineSpy = vi
      .spyOn(navigator, 'onLine', 'get')
      .mockImplementation(() => false)
    installFetch(readerRoutes())

    try {
      const { result } = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() => expect(result.current.authLoading).toBe(false))
      expect(result.current.auth).toMatchObject({ setup_required: true })
      expect(result.current.offerPasskeyEnrollment).toBe(false)
    } finally {
      onLineSpy.mockRestore()
    }
  })

  it('TestLogoutStillSignsOutLocallyWhenClearAllRejects', async () => {
    const baseStore = createMemoryOfflineStore()
    await baseStore.saveAuth({
      auth_enabled: true,
      authenticated: true,
      auth_method: 'password',
      username: 'jesse',
    })
    const failingStore = {
      ...baseStore,
      clearAll: vi.fn().mockRejectedValue(new Error('idb locked')),
    }
    installFetch(
      readerRoutes({
        'GET /api/auth/status': () =>
          jsonResponse({
            auth_enabled: true,
            authenticated: true,
            auth_method: 'password',
            username: 'jesse',
          }),
        'POST /api/auth/logout': () =>
          jsonResponse({ auth_enabled: true, authenticated: false }),
      }),
    )

    const { result } = renderHook(() => useReaderStore(failingStore))
    await waitFor(() => expect(result.current.auth?.authenticated).toBe(true))
    act(() => {
      result.current.selectScope('all', null)
    })
    await act(async () => {
      await result.current.refresh()
    })
    expect(result.current.items.length).toBeGreaterThan(0)
    expect(result.current.sidebar).not.toBeNull()

    await act(async () => {
      await expect(result.current.logout()).resolves.toBeUndefined()
    })

    expect(failingStore.clearAll).toHaveBeenCalledTimes(1)
    expect(result.current.auth?.authenticated).toBe(false)
    expect(result.current.items).toEqual([])
    expect(result.current.sidebar).toBeNull()
    expect(await baseStore.loadAuth()).toMatchObject({ authenticated: false })
  })
})
