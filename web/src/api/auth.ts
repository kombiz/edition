import { arrayOrEmpty, jsonRequest, request } from './http'

export interface AuthStatus {
  auth_enabled: boolean
  authenticated: boolean
  setup_required?: boolean
  auth_method?: 'password' | 'passkey' | 'oidc' | ''
  username?: string
  passkey_count?: number
  passkeys_enabled?: boolean
  oidc_enabled?: boolean
  oidc_only?: boolean
  oidc_provider_name?: string
}

export interface PasskeyRecord {
  id: number
  user_id: number
  name: string
  backup_eligible: boolean
  backup_state: boolean
  created_at: string
  last_used_at?: string | null
}

export interface PasskeyChallengeResponse {
  challenge_id: string
  options: unknown
}

export interface PasskeyRegisterFinishResponse {
  passkey: PasskeyRecord
  auth: AuthStatus
}

export interface DeviceAuthLookup {
  user_code: string
  client_name: string
  status: string
  expires_at: string
}

export interface DeviceAuthDecision {
  status: 'approved' | 'denied'
  client_name: string
}

export interface APIToken {
  id: number
  name: string
  token_prefix: string
  created_at: string
  last_used_at?: string | null
}

export interface CreateTokenResult {
  token: APIToken
  plaintext: string
}

export const authApi = {
  getAuthStatus(): Promise<AuthStatus> {
    return request<AuthStatus>('/api/auth/status')
  },

  login(password: string, username?: string): Promise<AuthStatus> {
    return jsonRequest<AuthStatus>(
      '/api/auth/login',
      'POST',
      username ? { username, password } : { password },
    )
  },

  logout(): Promise<AuthStatus> {
    return request<AuthStatus>('/api/auth/logout', { method: 'POST' })
  },

  setupOwner(username: string, password: string): Promise<AuthStatus> {
    return jsonRequest<AuthStatus>('/api/auth/setup', 'POST', {
      username,
      password,
    })
  },

  logoutAll(): Promise<AuthStatus> {
    return request<AuthStatus>('/api/auth/logout-all', { method: 'POST' })
  },

  async changePassword(
    currentPassword: string,
    newPassword: string,
  ): Promise<void> {
    await jsonRequest<{ status: string }>('/api/auth/password', 'POST', {
      current_password: currentPassword,
      new_password: newPassword,
    })
  },

  beginPasskeyRegistration(): Promise<PasskeyChallengeResponse> {
    return request<PasskeyChallengeResponse>('/api/auth/passkey/register/begin', {
      method: 'POST',
    })
  },

  finishPasskeyRegistration(
    challengeId: string,
    name: string,
    credential: Record<string, unknown>,
  ): Promise<PasskeyRegisterFinishResponse> {
    return jsonRequest<PasskeyRegisterFinishResponse>(
      '/api/auth/passkey/register/finish',
      'POST',
      { challenge_id: challengeId, name, credential },
    )
  },

  beginPasskeyLogin(username?: string): Promise<PasskeyChallengeResponse> {
    return username
      ? jsonRequest<PasskeyChallengeResponse>(
          '/api/auth/passkey/login/begin',
          'POST',
          { username },
        )
      : request<PasskeyChallengeResponse>('/api/auth/passkey/login/begin', {
          method: 'POST',
        })
  },

  finishPasskeyLogin(
    challengeId: string,
    credential: Record<string, unknown>,
  ): Promise<AuthStatus> {
    return jsonRequest<AuthStatus>('/api/auth/passkey/login/finish', 'POST', {
      challenge_id: challengeId,
      credential,
    })
  },

  async listPasskeys(): Promise<PasskeyRecord[]> {
    const data = await request<{ passkeys?: PasskeyRecord[] | null }>(
      '/api/settings/passkeys',
    )
    return arrayOrEmpty(data.passkeys)
  },

  deletePasskey(id: number): Promise<void> {
    return request<void>(`/api/settings/passkeys/${id}`, { method: 'DELETE' })
  },

  lookupDeviceCode(code: string): Promise<DeviceAuthLookup> {
    return request<DeviceAuthLookup>(
      `/api/auth/device/lookup?code=${encodeURIComponent(code)}`,
    )
  },

  approveDeviceCode(
    userCode: string,
    approve: boolean,
  ): Promise<DeviceAuthDecision> {
    return jsonRequest<DeviceAuthDecision>(
      '/api/auth/device/approve',
      'POST',
      { user_code: userCode, approve },
    )
  },

  listTokens: async () =>
    arrayOrEmpty(
      (await request<{ tokens?: APIToken[] | null }>('/api/settings/tokens'))
        .tokens,
    ),

  createToken: (name: string) =>
    jsonRequest<CreateTokenResult>('/api/settings/tokens', 'POST', { name }),

  deleteToken: (id: number) =>
    request<void>(`/api/settings/tokens/${id}`, { method: 'DELETE' }),
}
