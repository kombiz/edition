import { renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '../api/client'
import { disabledFeatures, useServerFeatures } from './features'

describe('useServerFeatures', () => {
  afterEach(() => {
    vi.restoreAllMocks()
    window.localStorage.clear()
  })

  it('keeps List and story copies available offline after the server enabled it', async () => {
    const getFeatures = vi.spyOn(apiClient, 'getFeatures')
      .mockResolvedValueOnce({ ...disabledFeatures, list_view: true, story_copies: true, ai_tags: true })
    const online = renderHook(() => useServerFeatures(true))
    await waitFor(() => expect(online.result.current.ai_tags).toBe(true))
    online.unmount()

    // The app passes false while offline, and the reader may lose the network mid-story.
    getFeatures.mockResolvedValueOnce({ ...disabledFeatures, list_view: true, story_copies: true, ai_tags: true })
    const dropped = renderHook(({ enabled }) => useServerFeatures(enabled), { initialProps: { enabled: true } })
    await waitFor(() => expect(dropped.result.current.ai_tags).toBe(true))
    dropped.rerender({ enabled: false })
    expect(dropped.result.current).toEqual({ ...disabledFeatures, list_view: true, story_copies: true })
    dropped.unmount()

    getFeatures.mockRejectedValueOnce(new Error('offline'))
    const offline = renderHook(() => useServerFeatures(true))
    // Known from the first render, so Cards never flash up or mark stories read.
    expect(offline.result.current).toEqual({ ...disabledFeatures, list_view: true, story_copies: true })
    await waitFor(() => expect(getFeatures).toHaveBeenCalledTimes(3))
    expect(offline.result.current.list_view).toBe(true)
    offline.unmount()

    getFeatures.mockResolvedValueOnce(disabledFeatures)
    const turnedOff = renderHook(() => useServerFeatures(true))
    await waitFor(() => expect(turnedOff.result.current.list_view).toBe(false))
    turnedOff.unmount()

    getFeatures.mockRejectedValueOnce(new Error('offline'))
    expect(renderHook(() => useServerFeatures(true)).result.current).toEqual(disabledFeatures)
  })
})
