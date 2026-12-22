import { useCallback, useEffect, useRef, useState } from 'react'
import { apiClient } from '../api/client'
import type {
  Edition,
  EditionSummary,
  LatestEditionResponse,
} from '../api/types'
import type { OfflineStore } from '../lib/offlineStore'
import { describeError, isBrowserOffline } from './readerShared'

const EDITION_POLL_INTERVAL_MS = 4000

interface EditionsSliceOptions {
  offlineStore: OfflineStore
  isAuthenticated: boolean
  setError: (error: string | null) => void
}

export function useEditionsSlice({
  offlineStore,
  isAuthenticated,
  setError,
}: EditionsSliceOptions) {
  const [edition, setEdition] = useState<Edition | null>(null)
  const [editionList, setEditionList] = useState<EditionSummary[]>([])
  const [selectedEditionId, setSelectedEditionId] = useState<number | null>(null)
  const [editionLoading, setEditionLoading] = useState(false)
  const [editionGenerating, setEditionGenerating] = useState(false)
  const [aiEnabled, setAiEnabled] = useState(false)

  const editionRef = useRef<Edition | null>(edition)
  const latestEditionRef = useRef<Edition | null>(null)
  const selectedEditionIdRef = useRef<number | null>(selectedEditionId)
  editionRef.current = edition

  const applyLatestEdition = useCallback(
    (latest: LatestEditionResponse) => {
      setAiEnabled(latest.ai_enabled)
      if (latest.edition) {
        latestEditionRef.current = latest.edition
        if (selectedEditionIdRef.current === null) {
          setEdition(latest.edition)
        }
        void offlineStore.saveLatestEdition(latest.edition)
      }
      setEditionGenerating(latest.generating)
    },
    [offlineStore],
  )

  const loadEditionDirectory = useCallback(async () => {
    if (isBrowserOffline()) {
      return
    }
    setEditionLoading(true)
    try {
      const [latestResult, listResult] = await Promise.allSettled([
        apiClient.getLatestEdition(),
        apiClient.listEditions(),
      ])
      if (latestResult.status === 'fulfilled') {
        applyLatestEdition(latestResult.value)
      }
      if (listResult.status === 'fulfilled') {
        setEditionList(listResult.value)
      }
    } finally {
      setEditionLoading(false)
    }
  }, [applyLatestEdition])

  // Render the cached edition immediately so an offline cold boot never
  // flashes the building state while IndexedDB is still opening.
  useEffect(() => {
    let cancelled = false
    void offlineStore.loadLatestEdition().then((cached) => {
      if (cancelled || !cached) {
        return
      }
      latestEditionRef.current = cached
      setEdition((current) => current ?? cached)
    })
    return () => {
      cancelled = true
    }
  }, [offlineStore])

  useEffect(() => {
    if (!isAuthenticated) {
      return
    }
    void loadEditionDirectory()
  }, [isAuthenticated, loadEditionDirectory])

  useEffect(() => {
    if (!editionGenerating) {
      return
    }
    const baselineId = latestEditionRef.current?.id ?? null
    let cancelled = false
    let timer: ReturnType<typeof setTimeout> | null = null

    const poll = async () => {
      try {
        const latest = await apiClient.getLatestEdition()
        if (cancelled) {
          return
        }
        applyLatestEdition(latest)
        const advanced =
          latest.edition !== null && latest.edition.id !== baselineId
        if (advanced || !latest.generating) {
          setEditionGenerating(false)
          return
        }
        timer = setTimeout(() => {
          void poll()
        }, EDITION_POLL_INTERVAL_MS)
      } catch {
        if (!cancelled) {
          timer = setTimeout(() => {
            void poll()
          }, EDITION_POLL_INTERVAL_MS)
        }
      }
    }

    timer = setTimeout(() => {
      void poll()
    }, EDITION_POLL_INTERVAL_MS)
    return () => {
      cancelled = true
      if (timer !== null) {
        clearTimeout(timer)
      }
    }
  }, [applyLatestEdition, editionGenerating])

  const selectEdition = useCallback(async (id: number | null) => {
    selectedEditionIdRef.current = id
    setSelectedEditionId(id)
    if (id === null) {
      const latest = latestEditionRef.current
      if (latest) {
        setEdition(latest)
      }
      return
    }
    if (editionRef.current?.id === id) {
      return
    }
    setEditionLoading(true)
    try {
      const chosen = await apiClient.getEdition(id)
      if (selectedEditionIdRef.current === id) {
        setEdition(chosen)
        editionRef.current = chosen
      }
    } catch (err) {
      setError(describeError(err, 'load the edition'))
    } finally {
      setEditionLoading(false)
    }
  }, [])

  const refreshEdition = useCallback(async () => {
    if (isBrowserOffline()) {
      return
    }
    try {
      await apiClient.refreshEdition()
      setEditionGenerating(true)
    } catch (err) {
      setError(describeError(err, 'refresh the edition'))
    }
  }, [])

  const resetEditions = useCallback(() => {
    latestEditionRef.current = null
    selectedEditionIdRef.current = null
    setEdition(null)
    setEditionList([])
    setSelectedEditionId(null)
    setEditionGenerating(false)
    setEditionLoading(false)
    setAiEnabled(false)
  }, [])

  return {
    edition,
    setEdition,
    editionRef,
    editionList,
    selectedEditionId,
    editionLoading,
    editionGenerating,
    aiEnabled,
    applyLatestEdition,
    selectEdition,
    refreshEdition,
    resetEditions,
  }
}
