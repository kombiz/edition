import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { LatestEditionResponse } from '../api/types'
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
  makeEdition,
  readerRoutes,
} from './readerStore.fixtures'

vi.mock('../lib/webauthn', () => ({
  isPasskeySupported: vi.fn(() => false),
  startPasskeyLogin: vi.fn(),
  startPasskeyRegistration: vi.fn(),
}))

describe('useReaderStore editions', () => {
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

  it('TestEditionRefreshPollsUntilCompleteAndHydratesOffline', async () => {
    const offlineStore = createMemoryOfflineStore()
    const editionOne = makeEdition(1)
    const editionTwo = makeEdition(2, { title: 'Edition 2' })
    const latestResponses: LatestEditionResponse[] = [
      { edition: clone(editionOne), generating: false, ai_enabled: true },
      { edition: clone(editionOne), generating: true, ai_enabled: true },
      { edition: clone(editionOne), generating: true, ai_enabled: true },
      { edition: clone(editionTwo), generating: false, ai_enabled: true },
    ]
    let latestCalls = 0
    const fetchMock = installFetch(
      readerRoutes({
        'GET /api/editions/latest': () =>
          jsonResponse(
            clone(
              latestResponses[
                Math.min(latestCalls++, latestResponses.length - 1)
              ],
            ),
          ),
        'POST /api/editions/refresh': () =>
          jsonResponse({ status: 'queued' }, 202),
      }),
    )

    const { result, unmount } = renderHook(() => useReaderStore(offlineStore))
    await waitFor(() => expect(result.current.authLoading).toBe(false))
    await waitFor(() => expect(result.current.edition?.id).toBe(1))
    expect(latestCalls).toBe(1)

    vi.useFakeTimers()
    try {
      await act(async () => {
        await result.current.refreshEdition()
      })
      expect(result.current.editionGenerating).toBe(true)
      expect(result.current.aiEnabled).toBe(true)

      await act(async () => {
        await vi.advanceTimersByTimeAsync(4000)
      })
      expect(result.current.editionGenerating).toBe(true)
      expect(latestCalls).toBe(2)

      await act(async () => {
        await vi.advanceTimersByTimeAsync(4000)
      })
      expect(result.current.editionGenerating).toBe(true)
      expect(latestCalls).toBe(3)

      await act(async () => {
        await vi.advanceTimersByTimeAsync(4000)
      })
      expect(result.current.editionGenerating).toBe(false)
      expect(result.current.edition?.id).toBe(2)
      expect((await offlineStore.loadLatestEdition())?.id).toBe(2)
    } finally {
      unmount()
      vi.useRealTimers()
    }

    const onLineSpy = vi
      .spyOn(navigator, 'onLine', 'get')
      .mockImplementation(() => false)
    try {
      const latestCallsBefore = fetchMock.mock.calls.filter(
        ([input]) => String(input) === '/api/editions/latest',
      ).length
      const offlineHook = renderHook(() => useReaderStore(offlineStore))
      await waitFor(() =>
        expect(offlineHook.result.current.edition?.id).toBe(2),
      )
      expect(offlineHook.result.current.editionGenerating).toBe(false)
      const latestCallsAfter = fetchMock.mock.calls.filter(
        ([input]) => String(input) === '/api/editions/latest',
      ).length
      expect(latestCallsAfter).toBe(latestCallsBefore)
      offlineHook.unmount()
    } finally {
      onLineSpy.mockRestore()
    }
  })
})
