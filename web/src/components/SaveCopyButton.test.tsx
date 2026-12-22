import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '../api/client'
import type { StoryCopy, StreamItem } from '../api/types'
import { SaveCopyButton, STORY_COPY_SAVED } from './SaveCopyButton'
import { StoryCopies } from './StoryCopies'

const item = { kind: 'cluster', id: 100 } as StreamItem
const copy = {
  id: 7, kind: 'cluster', target_id: 100, version: 1, title: 'Battery pilot', tags: [], live: true,
  source_count: 3, reaction_count: 1, created_at: '2026-12-20T18:00:00Z', summary_html: '', reactions: [],
  sources: ['article', 'feed', 'link'].map((kept) => ({ url: 'https://example.com', publisher: 'Feed', body: '', kept })),
} as StoryCopy

describe('SaveCopyButton', () => {
  afterEach(() => vi.restoreAllMocks())

  it('says what the copy holds and what it lacks', async () => {
    const save = vi.spyOn(apiClient, 'saveStoryCopy').mockResolvedValueOnce({ copy, created: true })
    render(<SaveCopyButton item={item} className="" />)
    await userEvent.click(screen.getByRole('button', { name: 'Save story copy' }))
    expect(save).toHaveBeenCalledWith('cluster', 100)
    expect(await screen.findByText('Copy saved: 3 sources (1 with feed text only, 1 with a link only), 1 reaction. Find it in Saved.')).toBeInTheDocument()

    save.mockResolvedValueOnce({ copy, created: false })
    await userEvent.click(screen.getByRole('button', { name: 'Save story copy' }))
    expect(await screen.findByText('Nothing new since your copy from Dec 20, 2026. It’s in Saved.')).toBeInTheDocument()
  })

  it('never claims a failed save worked', async () => {
    vi.spyOn(apiClient, 'saveStoryCopy').mockRejectedValue(new Error('offline'))
    const announced = vi.fn()
    window.addEventListener(STORY_COPY_SAVED, announced)
    render(<SaveCopyButton item={item} className="" />)
    await userEvent.click(screen.getByRole('button', { name: 'Save story copy' }))
    expect(await screen.findByText('Couldn’t save a copy. Try again.')).toBeInTheDocument()
    expect(announced).not.toHaveBeenCalled()
    window.removeEventListener(STORY_COPY_SAVED, announced)
  })

  it('updates the list of copies on the same page', async () => {
    const list = vi.spyOn(apiClient, 'listStoryCopies').mockResolvedValue([])
    render(<StoryCopies query="" isOffline={false} />)
    await waitFor(() => expect(list).toHaveBeenCalledOnce())
    list.mockResolvedValue([copy])
    act(() => { window.dispatchEvent(new Event(STORY_COPY_SAVED)) })
    expect(await screen.findByRole('button', { name: /Battery pilot/ })).toBeInTheDocument()
  })
})
