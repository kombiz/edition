import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { apiClient } from '../api/client'
import type { StreamItem } from '../api/types'
import { disabledFeatures, FeaturesContext } from '../state/features'
import { PERSONAL_TAGS_CHANGED, StoryTags } from './StoryTags'

const item = { kind: 'cluster', id: 7, headline: 'Ferries', ai_tags: ['transport', 'boats'], my_tags: ['boats'] } as unknown as StreamItem

function show(story = item, personal = true) {
  const props = { onTagSelect: vi.fn(), onStoryPatch: vi.fn() }
  const { container } = render(
    <FeaturesContext.Provider value={{ ...disabledFeatures, ai_tags: true, personal_tags: personal }}>
      <StoryTags item={story} {...props} />
    </FeaturesContext.Provider>,
  )
  return { ...props, container }
}

describe('StoryTags', () => {
  afterEach(() => vi.restoreAllMocks())

  it('shows your tags first, without repeating them as AI tags', async () => {
    const { onTagSelect } = show()
    expect(screen.getAllByRole('button').map((button) => button.textContent)).toEqual(['boats', 'transport', '+ Tag'])
    await userEvent.click(screen.getByRole('button', { name: 'transport' }))
    expect(onTagSelect).toHaveBeenCalledWith('transport')
  })

  it('adds and removes your tags', async () => {
    vi.spyOn(apiClient, 'getPersonalTags').mockResolvedValue({ mine: [], suggestions: ['boats', 'islands'] })
    const set = vi.spyOn(apiClient, 'setPersonalTag').mockResolvedValueOnce(['boats', 'winter-trips']).mockResolvedValueOnce(['winter-trips'])
    const changed = vi.fn()
    window.addEventListener(PERSONAL_TAGS_CHANGED, changed)
    const { onStoryPatch, container } = show()
    await userEvent.click(screen.getByRole('button', { name: '+ Tag' }))
    const field = screen.getByLabelText('Add your tag')
    expect(field).toHaveFocus()
    await waitFor(() => expect([...container.querySelectorAll('option')].map((option) => option.value)).toEqual(['islands']))

    await userEvent.type(field, 'Winter trips{Enter}')
    expect(set).toHaveBeenLastCalledWith('cluster', 7, 'Winter trips', true)
    expect(await screen.findByRole('button', { name: 'winter-trips' })).toBeInTheDocument()
    expect(field).toHaveValue('')
    expect(onStoryPatch).toHaveBeenLastCalledWith(item, { my_tags: ['boats', 'winter-trips'] })

    await userEvent.click(screen.getByRole('button', { name: 'Remove your tag: boats' }))
    expect(set).toHaveBeenLastCalledWith('cluster', 7, 'boats', false)
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Remove your tag: boats' })).not.toBeInTheDocument())
    expect(changed).toHaveBeenCalledTimes(2)
    window.removeEventListener(PERSONAL_TAGS_CHANGED, changed)
  })

  it('keeps what you typed when saving fails, and Escape only closes the field', async () => {
    vi.spyOn(apiClient, 'getPersonalTags').mockRejectedValue(new Error('offline'))
    vi.spyOn(apiClient, 'setPersonalTag').mockRejectedValue(new Error('offline'))
    const outer = vi.fn()
    window.addEventListener('keydown', outer)
    show()
    await userEvent.click(screen.getByRole('button', { name: '+ Tag' }))
    await userEvent.type(screen.getByLabelText('Add your tag'), 'boats{Enter}')
    expect(await screen.findByText(/Couldn’t add that tag/)).toBeInTheDocument()
    expect(screen.getByLabelText('Add your tag')).toHaveValue('boats')
    outer.mockClear()
    await act(() => userEvent.keyboard('{Escape}'))
    expect(screen.queryByLabelText('Add your tag')).not.toBeInTheDocument()
    expect(outer).not.toHaveBeenCalled()
    window.removeEventListener('keydown', outer)
  })

  it('leaves AI tags as they were when your tags are off', () => {
    show({ ...item, my_tags: undefined }, false)
    expect(screen.getAllByRole('button').map((button) => button.textContent)).toEqual(['transport', 'boats'])
    const { container } = show({ ...item, my_tags: undefined, ai_tags: undefined }, false)
    expect(container).toBeEmptyDOMElement()
  })
})
