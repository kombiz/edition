import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '../api/client'
import type { StreamItem, TrackedStory } from '../api/types'
import { disabledFeatures, FeaturesContext } from '../state/features'
import type { StoryPatch } from '../state/readerStore'
import { CaptureToggle, CaptureTray, useCapture } from './CaptureTray'

const story: StreamItem = {
  kind: 'cluster',
  id: 500,
  headline: 'Big story',
  published_at: '2026-11-27T20:42:00.000Z',
  is_read: false,
  is_saved: false,
  is_dimmed: false,
  rank_score: 0,
  affinity_score: 0,
  distinct_feed_count: 1,
  article_count: 1,
  feedback_value: 0,
  articles: [],
  topics: [],
}

interface HarnessProps {
  item?: StreamItem
  onTrackingChange?: () => void
  onStoryPatch?: (item: StreamItem, patch: StoryPatch) => void
}

function Harness({ item = story, ...callbacks }: HarnessProps) {
  const capture = useCapture({ item, ...callbacks })
  return (
    <>
      <CaptureToggle capture={capture} className="action" />
      {capture.open ? <CaptureTray capture={capture} /> : null}
    </>
  )
}

function harness(props: HarnessProps = {}) {
  return (
    <FeaturesContext.Provider
      value={{ ...disabledFeatures, story_archive: true, exporters: ['markdown', 'karakeep'] }}
    >
      <Harness {...props} />
    </FeaturesContext.Provider>
  )
}

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('CaptureTray', () => {
  it('links the toggle to the tray it opens and closes', () => {
    render(harness())
    const toggle = screen.getByRole('button', { name: /^Capture story/ })
    expect(screen.queryByTestId('story-capture-panel')).not.toBeInTheDocument()

    fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByTestId('story-capture-panel').id).toBe(
      toggle.getAttribute('aria-controls'),
    )

    fireEvent.click(toggle)
    expect(screen.queryByTestId('story-capture-panel')).not.toBeInTheDocument()
  })

  it('stays busy until tracking finishes, then reports the change', async () => {
    let finish: (value: TrackedStory) => void = () => undefined
    const track = vi.spyOn(apiClient, 'trackStory').mockReturnValue(
      new Promise((resolve) => {
        finish = resolve
      }),
    )
    const onTrackingChange = vi.fn()
    const onStoryPatch = vi.fn()
    render(harness({ onTrackingChange, onStoryPatch }))
    fireEvent.click(screen.getByRole('button', { name: /^Capture story/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Track live dossier (Markdown + Karakeep)' }))

    expect(screen.getByRole('button', { name: 'Updating...' })).toBeDisabled()
    expect(onStoryPatch).not.toHaveBeenCalled()

    finish({ kind: 'cluster', id: 500, title: '', filename: '', karakeep_configured: true })
    expect(
      await screen.findByRole('button', { name: 'Tracking live (Markdown + Karakeep) · Stop' }),
    ).toBeEnabled()
    expect(track).toHaveBeenCalledWith('cluster', 500)
    expect(onStoryPatch).toHaveBeenCalledWith(story, { is_tracked: true })
    expect(onTrackingChange).toHaveBeenCalledOnce()
  })

  it('keeps tracking and shows why when the export fails', async () => {
    vi.spyOn(apiClient, 'trackStory').mockResolvedValue({
      kind: 'cluster', id: 500, title: '', filename: '', karakeep_configured: true, last_error: 'webhook: status 503',
    })
    const onStoryPatch = vi.fn()
    render(harness({ onStoryPatch }))
    fireEvent.click(screen.getByRole('button', { name: /^Capture story/ }))
    fireEvent.click(screen.getByRole('button', { name: /^Track live dossier/ }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Tracking is on, but the export failed: webhook: status 503')
    expect(screen.getByRole('button', { name: /· Stop$/ })).toBeEnabled()
    expect(onStoryPatch).toHaveBeenCalledWith(story, { is_tracked: true })
  })

  it('keeps the tracked state when stopping fails', async () => {
    vi.spyOn(apiClient, 'untrackStory').mockRejectedValue(new Error('offline'))
    const onStoryPatch = vi.fn()
    render(harness({ item: { ...story, is_tracked: true }, onStoryPatch }))
    fireEvent.click(screen.getByRole('button', { name: 'Captured story dossier options' }))
    fireEvent.click(screen.getByRole('button', { name: /· Stop$/ }))

    await waitFor(() => expect(screen.getByRole('button', { name: /· Stop$/ })).toBeEnabled())
    expect(onStoryPatch).not.toHaveBeenCalled()
  })

  it('follows tracked state refreshed from the server', () => {
    const { rerender } = render(harness())
    rerender(harness({ item: { ...story, is_tracked: true } }))
    expect(screen.getByRole('button', { name: 'Captured story dossier options' })).toHaveTextContent('Captured')
  })

  it('downloads the Markdown when the clipboard is unavailable', async () => {
    vi.spyOn(apiClient, 'getStoryMarkdown').mockResolvedValue({
      kind: 'cluster',
      id: 500,
      title: 'Big story',
      filename: 'big-story.md',
      markdown: '# Big story',
      content_hash: 'abc',
      source_count: 1,
      voice_count: 0,
    })
    // jsdom has no clipboard, so the copy falls back to a download.
    vi.stubGlobal('URL', class extends URL {
      static createObjectURL = vi.fn(() => 'blob:story')
      static revokeObjectURL = vi.fn()
    })
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined)
    render(harness())
    fireEvent.click(screen.getByRole('button', { name: /^Capture story/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Copy Markdown' }))

    expect(await screen.findByRole('button', { name: 'Downloaded MD' })).toBeInTheDocument()
    expect((click.mock.contexts[0] as HTMLAnchorElement).download).toBe('big-story.md')
  })
})
