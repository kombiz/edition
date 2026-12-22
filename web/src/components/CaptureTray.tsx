import { useEffect, useId, useState } from 'react'
import type { JSX } from 'react'
import { apiClient } from '../api/client'
import type { StreamItem } from '../api/types'
import { useFeatures } from '../state/features'
import type { StoryPatch } from '../state/readerStore'
import { IconCopy, IconLayers } from './Icons'
import { pillBaseClass, pillQuietClass } from './pillClasses'
import { SaveCopyButton } from './SaveCopyButton'

const exporterNames = { markdown: 'Markdown', karakeep: 'Karakeep', webhook: 'Webhook' }

interface CaptureOptions {
  item: StreamItem
  onTrackingChange?: () => void
  onStoryPatch?: (item: StreamItem, patch: StoryPatch) => void
}

// The toggle and the tray sit in different parts of the card, so their shared
// state lives in this hook. It also survives closing the tray.
export function useCapture({ item, onTrackingChange, onStoryPatch }: CaptureOptions) {
  const features = useFeatures()
  const exporters = features.exporters.map((name) => exporterNames[name]).join(' + ')
  const [open, setOpen] = useState(false)
  const [tracked, setTracked] = useState(Boolean(item.is_tracked))
  const [trackingBusy, setTrackingBusy] = useState(false)
  const [exportError, setExportError] = useState('')
  const [copiedMd, setCopiedMd] = useState<'idle' | 'copied' | 'downloaded'>('idle')
  const panelId = useId()

  useEffect(() => {
    setTracked(Boolean(item.is_tracked))
  }, [item.is_tracked, item.kind, item.id])

  const toggleTrack = async (): Promise<void> => {
    if (trackingBusy) return
    setTrackingBusy(true)
    setExportError('')
    try {
      if (tracked) {
        await apiClient.untrackStory(item.kind, item.id)
        setTracked(false)
        onStoryPatch?.(item, { is_tracked: false })
      } else {
        const story = await apiClient.trackStory(item.kind, item.id)
        setTracked(true)
        // The server keeps tracking when an export fails, and reports it here.
        setExportError(story.last_error ?? '')
        onStoryPatch?.(item, { is_tracked: true })
      }
      onTrackingChange?.()
    } catch {
      // Keep previous state on transient network errors.
    } finally {
      setTrackingBusy(false)
    }
  }

  const copyMarkdown = async (): Promise<void> => {
    try {
      const doc = await apiClient.getStoryMarkdown(item.kind, item.id)
      try {
        if (!navigator.clipboard?.writeText) {
          throw new Error('clipboard unavailable')
        }
        await navigator.clipboard.writeText(doc.markdown)
        setCopiedMd('copied')
      } catch {
        // Fallback when clipboard access is unavailable (e.g., plain HTTP or Safari gesture timeout).
        const blob = new Blob([doc.markdown], { type: 'text/markdown;charset=utf-8' })
        const url = URL.createObjectURL(blob)
        const link = document.createElement('a')
        link.href = url
        link.download = doc.filename || `edition-${item.kind}-${item.id}.md`
        link.click()
        URL.revokeObjectURL(url)
        setCopiedMd('downloaded')
      }
      window.setTimeout(() => setCopiedMd('idle'), 2000)
    } catch {
      // Ignore fetch errors.
    }
  }

  return {
    item,
    storyCopies: features.story_copies,
    open,
    toggleOpen: () => setOpen((value) => !value),
    tracked,
    trackingBusy,
    toggleTrack,
    exportError,
    copiedMd,
    copyMarkdown,
    panelId,
    exportLabel: exporters ? ` (${exporters})` : '',
  }
}

type Capture = ReturnType<typeof useCapture>

export function CaptureToggle({
  capture,
  className,
}: {
  capture: Capture
  className: string
}): JSX.Element {
  const { open, tracked } = capture
  return (
    <button
      type="button"
      aria-expanded={open}
      aria-controls={capture.panelId}
      aria-label={
        tracked
          ? 'Captured story dossier options'
          : 'Capture story, articles, and social reactions'
      }
      title={
        tracked
          ? `Tracking live dossier${capture.exportLabel}. Open capture options.`
          : 'Capture full story, linked articles, and social reactions together.'
      }
      onClick={capture.toggleOpen}
      className={`${className} ${tracked || open ? 'edition-action-btn-active-blue' : ''}`}
    >
      <IconLayers className="h-3.5 w-3.5 shrink-0" />
      <span>{tracked ? 'Captured' : 'Capture'}</span>
    </button>
  )
}

export function CaptureTray({ capture }: { capture: Capture }): JSX.Element {
  const { tracked, trackingBusy, exportError, copiedMd, exportLabel } = capture
  return (
    <div
      id={capture.panelId}
      data-testid="story-capture-panel"
      className="mt-2 rounded-lg border border-border-subtle bg-surface/60 px-3 py-2.5"
    >
      <p className="text-[12.5px] leading-[1.45] text-muted">
        Capture this story&apos;s summary, all linked articles, and social
        reactions in one place.
      </p>
      <div className="mt-2 flex flex-wrap items-center gap-2">
        {capture.storyCopies ? <SaveCopyButton item={capture.item} className={`${pillBaseClass} ${pillQuietClass}`} /> : null}
        <button
          type="button"
          aria-pressed={tracked}
          disabled={trackingBusy}
          onClick={() => void capture.toggleTrack()}
          className={`${pillBaseClass} ${
            tracked
              ? 'border-cobalt/30 bg-cobalt-soft text-cobalt hover:bg-cobalt-soft/80'
              : pillQuietClass
          }`}
        >
          <IconLayers className="h-3.5 w-3.5 shrink-0" />
          <span>
            {trackingBusy
              ? 'Updating...'
              : tracked
                ? `Tracking live${exportLabel} · Stop`
                : `Track live dossier${exportLabel}`}
          </span>
        </button>
        <button
          type="button"
          onClick={() => void capture.copyMarkdown()}
          className={`${pillBaseClass} ${
            copiedMd !== 'idle'
              ? 'border-cobalt/30 bg-cobalt-soft text-cobalt'
              : pillQuietClass
          }`}
        >
          <IconCopy className="h-3.5 w-3.5 shrink-0" />
          <span>
            {copiedMd === 'copied'
              ? 'Copied Markdown'
              : copiedMd === 'downloaded'
                ? 'Downloaded MD'
                : 'Copy Markdown'}
          </span>
        </button>
      </div>
      {exportError ? (
        <p role="alert" className="mt-2 break-words text-[12.5px] leading-[1.45] text-crimson">
          Tracking is on, but the export failed: {exportError}
        </p>
      ) : null}
    </div>
  )
}
