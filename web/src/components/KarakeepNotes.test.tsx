import { render, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiClient, ApiError } from '../api/client'
import type { Article, KarakeepNotes } from '../api/types'
import { disabledFeatures, FeaturesContext } from '../state/features'
import { ExpandedArticle } from './ExpandedArticle'

const article = {
  id: 7, title: 'Story', feed_title: 'Feed', published_at: '2026-12-20T10:00:00Z',
  content_html: '<p>Page text</p>', topics: [], my_tags: ['mine-in-edition'],
} as unknown as Article

function open(enabled = true) {
  const page = (id: number) => (
    <FeaturesContext.Provider value={{ ...disabledFeatures, karakeep_notes: enabled }}>
      <ExpandedArticle article={{ ...article, id }} onToggleRead={vi.fn()} onToggleSave={vi.fn()} onFeedback={vi.fn()} />
    </FeaturesContext.Provider>
  )
  const view = render(page(7))
  return (id: number) => view.rerender(page(id))
}

const answer = (notes: Partial<KarakeepNotes>) =>
  vi.spyOn(apiClient, 'getKarakeepNotes').mockResolvedValue({ note: '', tags: [], highlights: [], ...notes })

afterEach(() => vi.restoreAllMocks())

describe('KarakeepNotes', () => {
  it('shows the note, tags and highlights beside the page', async () => {
    answer({
      note: 'Compare with last year',
      tags: ['Garden Plans'],
      highlights: [{ text: 'A marked line', note: 'Why it matters' }, { text: 'Another line', note: '' }],
    })
    open()
    const section = await screen.findByRole('region', { name: 'From Karakeep' })
    expect(section).toHaveTextContent('Compare with last year')
    expect(within(section).getByRole('list', { name: 'Karakeep tags' })).toHaveTextContent('Garden Plans')
    expect(within(section).getByText('2 highlights')).toBeInTheDocument()
    expect(section).toHaveTextContent('Why it matters')
    expect(section).not.toHaveTextContent('mine-in-edition')
    expect(within(section).queryByRole('button')).not.toBeInTheDocument()
  })

  it('forgets the last page when another one opens', async () => {
    const load = answer({ note: 'Only for page 7' })
    const show = open()
    await screen.findByText('Only for page 7')
    load.mockReturnValue(new Promise(() => {}))
    show(8)
    expect(screen.queryByText('Only for page 7')).not.toBeInTheDocument()
    expect(load).toHaveBeenLastCalledWith(8, expect.any(AbortSignal))
  })

  it('keeps the page readable and says so when Karakeep fails', async () => {
    vi.spyOn(apiClient, 'getKarakeepNotes').mockRejectedValue(new ApiError(503, 'service unavailable'))
    open()
    expect(await screen.findByText(/Karakeep notes couldn’t be loaded/)).toBeInTheDocument()
    expect(screen.getByText('Page text')).toBeInTheDocument()
  })

  it.each([
    ['the page has nothing in Karakeep', () => answer({})],
    ['there is no connection', () => vi.spyOn(apiClient, 'getKarakeepNotes').mockRejectedValue(new TypeError('Failed to fetch'))],
  ])('shows nothing when %s', async (_, setup) => {
    const load = setup()
    open()
    await waitFor(() => expect(load).toHaveBeenCalled())
    await Promise.allSettled(load.mock.results.map((result) => result.value))
    expect(screen.queryByText(/Karakeep/)).not.toBeInTheDocument()
  })

  it('asks for nothing when the feature is off', () => {
    const load = answer({ note: 'Hidden' })
    open(false)
    expect(load).not.toHaveBeenCalled()
  })
})
