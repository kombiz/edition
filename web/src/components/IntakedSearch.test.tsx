import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '../api/client'
import { IntakedSearch } from './IntakedSearch'

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

describe('IntakedSearch', () => {
  it('loads sources, searches intaked, and opens a document inline', async () => {
    const user = userEvent.setup()
    vi.spyOn(apiClient, 'getIntakedSources').mockResolvedValue([
      { source: 'notes', count: 1691 },
      { source: 'perplexity', count: 1686 },
    ])
    const searchSpy = vi.spyOn(apiClient, 'searchIntaked').mockResolvedValue({
      query: 'battery',
      mode: 'keyword',
      source: 'notes',
      items: [
        {
          document_id: 'doc-1',
          source: 'notes',
          title: 'Battery storage notes',
          snippet: 'Overnight storage held steady.',
          url: 'https://example.com/battery',
          intaked_url: 'https://intaked.example/flow/doc/doc-1',
          similarity: 0.91,
        },
      ],
    })
    vi.spyOn(apiClient, 'getIntakedDocument').mockResolvedValue({
      document_id: 'doc-1',
      source: 'notes',
      title: 'Battery storage notes',
      url: 'https://example.com/battery',
      author: 'Alex',
      published_at: '2026-12-20T12:00:00Z',
      summary: 'Short note summary.',
      tags: ['grid'],
      text: 'Full body of the stored battery note.',
      text_bytes: 37,
      word_count: 7,
      truncated: true,
      intaked_url: 'https://intaked.example/flow/doc/doc-1',
    })

    render(<IntakedSearch />)

    await screen.findByRole('option', { name: 'notes (1,691)' })
    await user.selectOptions(screen.getByLabelText('Intaked source'), 'notes')
    await user.selectOptions(screen.getByLabelText('Intaked search mode'), 'keyword')
    await user.type(screen.getByRole('searchbox', { name: 'Search intaked documents' }), 'battery')
    await user.click(screen.getByRole('button', { name: 'Search' }))

    expect(searchSpy).toHaveBeenCalledWith(
      { query: 'battery', source: 'notes', mode: 'keyword' },
      expect.any(AbortSignal),
    )

    const hitButton = await screen.findByRole('button', { name: /Battery storage notes/ })
    await user.click(hitButton)

    const article = await screen.findByTestId('intaked-document')
    expect(article).toHaveTextContent('Full body of the stored battery note.')
    expect(article).toHaveTextContent('Short note summary.')
    expect(article).toHaveTextContent('Showing the first part of a long document.')
    expect(screen.getByRole('link', { name: 'Open original' })).toHaveAttribute('href', 'https://example.com/battery')
    expect(screen.getByRole('link', { name: 'Open in intaked' })).toHaveAttribute('href', 'https://intaked.example/flow/doc/doc-1')
  })

  it('shows an error when intaked cannot be reached and disables controls offline', async () => {
    const user = userEvent.setup()
    vi.spyOn(apiClient, 'getIntakedSources').mockRejectedValue(new Error('down'))
    vi.spyOn(apiClient, 'searchIntaked').mockRejectedValue(new Error('down'))

    const { rerender } = render(<IntakedSearch />)
    await user.type(screen.getByRole('searchbox', { name: 'Search intaked documents' }), 'ferries')
    await user.click(screen.getByRole('button', { name: 'Search' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Intaked couldn’t be reached. Try again.')

    rerender(<IntakedSearch isOffline />)
    expect(screen.getByRole('searchbox', { name: 'Search intaked documents' })).toBeDisabled()
    expect(screen.getByRole('status')).toHaveTextContent('Connect to search intaked.')
  })
})
