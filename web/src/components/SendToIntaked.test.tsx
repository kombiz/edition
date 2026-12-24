import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { JSX } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '../api/client'
import type { StoryCopySend } from '../api/types'
import { disabledFeatures, FeaturesContext } from '../state/features'
import { SendToIntaked } from './SendToIntaked'

const url = 'https://intaked.example/flow/doc/doc-1'

function button(sent?: StoryCopySend | null, props: { on?: boolean; disabled?: boolean } = {}): JSX.Element {
  return (
    <FeaturesContext.Provider value={{ ...disabledFeatures, intaked: props.on ?? true }}>
      <SendToIntaked copyId={7} sent={sent} disabled={props.disabled} buttonClass="" />
    </FeaturesContext.Provider>
  )
}

describe('SendToIntaked', () => {
  afterEach(() => vi.restoreAllMocks())

  it('is not there when sending is off', () => {
    const { container } = render(button({ url, updated_at: '' }, { on: false }))
    expect(container).toBeEmptyDOMElement()
  })

  it('sends only when asked, and never claims a failed send worked', async () => {
    const send = vi.spyOn(apiClient, 'sendStoryCopy').mockResolvedValueOnce({ error: 'Intaked didn’t answer.', updated_at: '' })
    render(button(null))
    expect(send).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Send to intaked' }))
    expect(send).toHaveBeenCalledWith(7)
    expect(await screen.findByText('Not sent. Intaked didn’t answer.')).toBeInTheDocument()

    send.mockRejectedValueOnce(new Error('offline'))
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByText('Not sent. Edition didn’t answer.')).toBeInTheDocument()

    send.mockResolvedValueOnce({ url, updated_at: '' })
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByRole('link', { name: 'Open it there' })).toHaveAttribute('href', url)
    expect(screen.queryByRole('button', { name: 'Send to intaked' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Remove from intaked' })).toBeInTheDocument()
  })

  it('follows a newer answer from the server', () => {
    const { rerender } = render(button(null))
    expect(screen.getByRole('button', { name: 'Send to intaked' })).toBeInTheDocument()
    rerender(button({ url, updated_at: '' }))
    expect(screen.getByRole('link', { name: 'Open it there' })).toHaveAttribute('href', url)
  })

  it('shows the last result again', () => {
    const { unmount } = render(button({ url, partly_searchable: true, updated_at: '' }))
    expect(screen.getByRole('status')).toHaveTextContent('Sent to intaked. Open it there It’s a very long story, so keyword search there can miss the end.')
    unmount()
    render(button({ error: 'Intaked refused Edition’s key.', updated_at: '' }, { disabled: true }))
    expect(screen.getByText('Not sent. Intaked refused Edition’s key.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Try again' })).toBeDisabled()
  })

  it('updates an existing document and keeps its link if updating fails', async () => {
    const send = vi.spyOn(apiClient, 'sendStoryCopy')
      .mockResolvedValueOnce({ url, older_in_intaked: true, error: 'Intaked had a problem (HTTP 503).', updated_at: '' })
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ url, updated_at: '' })

    render(button({ url, older_in_intaked: true, updated_at: '' }))
    expect(screen.getByRole('status')).toHaveTextContent('An older copy is in intaked. Open it there')
    expect(screen.getByRole('link', { name: 'Open it there' })).toHaveAttribute('href', url)

    await userEvent.click(screen.getByRole('button', { name: 'Update in intaked' }))
    expect(send).toHaveBeenCalledWith(7)
    expect(await screen.findByRole('status')).toHaveTextContent('Not updated. Intaked had a problem (HTTP 503). Open it there')
    expect(screen.getByRole('link', { name: 'Open it there' })).toHaveAttribute('href', url)

    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByRole('status')).toHaveTextContent('Not updated. Edition didn’t answer. Open it there')
    expect(screen.getByRole('link', { name: 'Open it there' })).toHaveAttribute('href', url)

    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(await screen.findByRole('status')).toHaveTextContent('Updated in intaked. Open it there')
    expect(screen.getByRole('link', { name: 'Open it there' })).toHaveAttribute('href', url)
    expect(screen.queryByRole('button', { name: 'Update in intaked' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Remove from intaked' })).toBeInTheDocument()
  })

  it('does not offer to overwrite or remove a newer copy in intaked', () => {
    render(button({ url, newer_in_intaked: true, updated_at: '' }))
    expect(screen.getByRole('status')).toHaveTextContent('A newer copy is in intaked. Open it there')
    expect(screen.getByRole('link', { name: 'Open it there' })).toHaveAttribute('href', url)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('asks before removing from intaked and keeps the link if removal fails', async () => {
    const remove = vi.spyOn(apiClient, 'removeStoryCopyFromIntaked')
      .mockResolvedValueOnce({ sent: { url, updated_at: '' }, error: 'Intaked had a problem (HTTP 503).' })
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ sent: null })

    render(button({ url, updated_at: '' }))
    await userEvent.click(screen.getByRole('button', { name: 'Remove from intaked' }))
    expect(remove).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Keep it' }))
    expect(screen.getByRole('button', { name: 'Remove from intaked' })).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Remove from intaked' }))
    await userEvent.click(screen.getByRole('button', { name: 'Remove from intaked for good' }))
    expect(remove).toHaveBeenCalledWith(7)
    expect(await screen.findByRole('status')).toHaveTextContent('Not removed. Intaked had a problem (HTTP 503). Open it there')
    expect(screen.getByRole('link', { name: 'Open it there' })).toHaveAttribute('href', url)

    await userEvent.click(screen.getByRole('button', { name: 'Remove from intaked' }))
    await userEvent.click(screen.getByRole('button', { name: 'Remove from intaked for good' }))
    expect(await screen.findByRole('status')).toHaveTextContent('Not removed. Edition didn’t answer. Open it there')

    await userEvent.click(screen.getByRole('button', { name: 'Remove from intaked' }))
    await userEvent.click(screen.getByRole('button', { name: 'Remove from intaked for good' }))
    expect(await screen.findByRole('status')).toHaveTextContent('Removed from intaked.')
    expect(screen.queryByRole('link', { name: 'Open it there' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Send to intaked' })).toBeInTheDocument()
  })
})
