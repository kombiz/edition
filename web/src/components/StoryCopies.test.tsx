import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '../api/client'
import type { StoryCopy, StoryCopySummary } from '../api/types'
import { StoryCopies } from './StoryCopies'

const summary: StoryCopySummary = {
  id: 7, kind: 'cluster', target_id: 100, version: 1, title: 'Battery pilot', tags: [],
  source_count: 2, reaction_count: 1, live: true, created_at: '2026-12-20T10:00:00Z',
}
const full: StoryCopy = {
  ...summary,
  summary_html: '<p>Short <strong>overview</strong><script>alert(1)</script></p>',
  sources: [
    { title: 'Pilot results', url: 'https://example.com/full', publisher: 'Battery Weekly', author: 'Jane', body: 'It held 11% overnight.', kept: 'article' },
    { title: 'Unsafe', url: 'javascript:alert(1)', publisher: 'Other', body: '', kept: 'link' },
  ],
  reactions: [{ url: 'https://bsky.app/1', publisher: 'bluesky', author: '@alice', body: 'The second night was hard.', quoted_author: 'bob', quoted_text: 'Original point' }],
}

function mockApi(items: StoryCopySummary[]) {
  return {
    list: vi.spyOn(apiClient, 'listStoryCopies').mockResolvedValue(items),
    get: vi.spyOn(apiClient, 'getStoryCopy').mockResolvedValue({ copy: full }),
    save: vi.spyOn(apiClient, 'saveStoryCopy'),
    remove: vi.spyOn(apiClient, 'deleteStoryCopy').mockResolvedValue(undefined),
  }
}

describe('StoryCopies', () => {
  afterEach(() => vi.restoreAllMocks())

  it('reads a copy with its gaps, quotes and links', async () => {
    mockApi([summary])
    render(<StoryCopies query="" isOffline={false} />)
    await userEvent.click(await screen.findByRole('button', { name: /Battery pilot.*2 sources · 1 reaction/ }))
    const copy = await screen.findByTestId('story-copy')
    expect(await within(copy).findByText('overview')).toBeInTheDocument()
    expect(copy.querySelector('script')).toBeNull()
    expect(within(copy).getByRole('link', { name: 'Pilot results' })).toHaveAttribute('href', 'https://example.com/full')
    expect(within(copy).queryByRole('link', { name: 'Unsafe' })).not.toBeInTheDocument()
    expect(within(copy).getByText(/Battery Weekly · Jane · Article text/)).toBeInTheDocument()
    expect(within(copy).getByText(/Other · Link only/)).toBeInTheDocument()
    expect(within(copy).getByText('The second night was hard.')).toBeInTheDocument()
    expect(within(copy).getByText('@bob: Original point')).toBeInTheDocument()
  })

  it('searches and names the passage that matched', async () => {
    const api = mockApi([{ ...summary, match: { kind: 'reaction', title: 'Alice', author: '@alice', url: 'https://bsky.app/1', snippet: 'The second night' } }])
    render(<StoryCopies query=" second night " isOffline={false} />)
    expect(await screen.findByRole('heading', { name: 'Found in story copies' })).toBeInTheDocument()
    expect(api.list).toHaveBeenCalledWith('second night', '', expect.any(AbortSignal))
    expect(screen.getByText('Reaction by @alice:')).toBeInTheDocument()
  })

  it('follows the tag filter and offers its own tags', async () => {
    const api = mockApi([{ ...summary, tags: ['energy', 'grid'] }])
    const onTagSelect = vi.fn()
    const { rerender } = render(<StoryCopies query="" isOffline={false} onTagSelect={onTagSelect} />)
    await userEvent.click(await screen.findByRole('button', { name: /Battery pilot/ }))
    await userEvent.click(screen.getByRole('button', { name: 'grid' }))
    expect(onTagSelect).toHaveBeenCalledWith('grid')

    // The unfiltered copy must not stay on screen as if it had the tag.
    let answer: (items: StoryCopySummary[]) => void = () => {}
    api.list.mockReturnValueOnce(new Promise((resolve) => { answer = resolve }))
    rerender(<StoryCopies query="" tag="ferries" isOffline={false} onTagSelect={onTagSelect} />)
    await waitFor(() => expect(api.list).toHaveBeenLastCalledWith('', 'ferries', expect.any(AbortSignal)))
    expect(screen.queryByRole('button', { name: /Battery pilot/ })).not.toBeInTheDocument()
    answer([])
    await waitFor(() => expect(screen.queryByRole('heading', { name: 'Story copies' })).not.toBeInTheDocument())
  })

  it('checks the live story and opens the new version', async () => {
    const api = mockApi([summary])
    api.save.mockResolvedValueOnce({ copy: full, created: false })
    render(<StoryCopies query="" isOffline={false} />)
    await userEvent.click(await screen.findByRole('button', { name: /Battery pilot/ }))
    await userEvent.click(await screen.findByRole('button', { name: 'Check for changes' }))
    expect(await screen.findByText('Nothing new since this copy.')).toBeInTheDocument()

    const second = { ...summary, id: 8, version: 2 }
    api.save.mockResolvedValueOnce({ copy: { ...full, ...second }, created: true })
    api.list.mockResolvedValue([second, summary])
    await userEvent.click(screen.getByRole('button', { name: 'Check for changes' }))
    expect(await screen.findByRole('button', { name: /Version 2/ })).toHaveAttribute('aria-expanded', 'true')
  })

  it('deletes only after a second, clear choice', async () => {
    const api = mockApi([summary])
    render(<StoryCopies query="" isOffline={false} />)
    await userEvent.click(await screen.findByRole('button', { name: /Battery pilot/ }))
    await userEvent.click(await screen.findByRole('button', { name: 'Delete copy' }))
    expect(api.remove).not.toHaveBeenCalled()
    api.list.mockResolvedValue([])
    await userEvent.click(screen.getByRole('button', { name: 'Delete this copy for good' }))
    expect(api.remove).toHaveBeenCalledWith(7)
    await waitFor(() => expect(screen.queryByRole('heading', { name: 'Story copies' })).not.toBeInTheDocument())
  })

  it('never shows one search’s copies under another', async () => {
    const api = mockApi([summary])
    const { rerender } = render(<StoryCopies query="first" isOffline={false} />)
    await screen.findByRole('button', { name: /Battery pilot/ })
    let answer: (items: StoryCopySummary[]) => void = () => {}
    api.list.mockReturnValue(new Promise((resolve) => { answer = resolve }))
    rerender(<StoryCopies query="second" isOffline={false} />)
    expect(screen.queryByRole('button', { name: /Battery pilot/ })).not.toBeInTheDocument()
    expect(screen.getByText('Searching story copies…')).toBeInTheDocument()
    await waitFor(() => expect(api.list).toHaveBeenLastCalledWith('second', '', expect.any(AbortSignal)))
    answer([])
    await waitFor(() => expect(screen.queryByRole('heading', { name: 'Found in story copies' })).not.toBeInTheDocument())
  })

  it('says when copies cannot load', async () => {
    const api = mockApi([])
    api.list.mockRejectedValueOnce(new Error('down'))
    render(<StoryCopies query="" isOffline={false} />)
    expect(await screen.findByRole('alert')).toHaveTextContent('couldn’t load')
    api.list.mockResolvedValue([{ ...summary, live: false }])
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    await userEvent.click(await screen.findByRole('button', { name: /Battery pilot/ }))
    expect(await screen.findByText(/has been cleaned up/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Check for changes' })).not.toBeInTheDocument()
  })
})
