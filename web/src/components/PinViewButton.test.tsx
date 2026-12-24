import { act, render, renderHook, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { apiClient } from '../api/client'
import type { PinnedView } from '../api/types'
import { pinnableView, usePinnedViews, type ViewShape } from '../state/pinnedViews'
import { PinViewButton } from './PinViewButton'

const energy: PinnedView = { id: 3, scope: 'all', tag: 'energy', filter: 'unread', sort: 'ranked' }
const view = pinnableView({ scope: 'all', scopeId: null, tag: 'energy', filter: 'unread', sort: 'ranked', query: '' })!

afterEach(() => vi.restoreAllMocks())

function Harness({ enabled = true, open = view, subjects = 'a' }: { enabled?: boolean; open?: ViewShape; subjects?: string }) {
  return <PinViewButton view={open} pins={usePinnedViews(enabled, subjects)} />
}

it('pins the open view, removes it, and says when either fails', async () => {
  vi.spyOn(apiClient, 'getPinnedViews').mockResolvedValueOnce([]).mockResolvedValue([energy])
  const pin = vi.spyOn(apiClient, 'pinView').mockRejectedValueOnce(new Error('down')).mockResolvedValue([energy])
  const unpin = vi.spyOn(apiClient, 'unpinView').mockRejectedValueOnce(new Error('down')).mockResolvedValue([])
  const { rerender } = render(<Harness />)
  const button = await screen.findByRole('button', { name: 'Pin this view' })
  await userEvent.click(button)
  expect(screen.getByRole('status')).toHaveTextContent('Couldn’t save this pin. Try again.')
  expect(button).toHaveAccessibleName('Pin this view')
  await userEvent.click(button)
  expect(pin).toHaveBeenCalledWith({ scope: 'all', tag: 'energy', filter: 'unread', sort: 'ranked' })
  expect(button).toHaveAccessibleName('Remove pin')
  expect(screen.getByRole('status')).toBeEmptyDOMElement()
  await userEvent.click(button)
  expect(screen.getByRole('status')).toHaveTextContent('Couldn’t remove this pin. Try again.')
  expect(button).toHaveAccessibleName('Remove pin')
  // The notice belongs to that view only.
  rerender(<Harness open={{ ...view, tag: 'ferries' }} />)
  expect(screen.getByRole('status')).toBeEmptyDOMElement()
  rerender(<Harness />)
  expect(screen.getByRole('status')).not.toBeEmptyDOMElement()
  // It does not come back after a spell offline.
  rerender(<Harness enabled={false} />)
  rerender(<Harness />)
  expect(screen.getByRole('status')).toBeEmptyDOMElement()
  await userEvent.click(screen.getByRole('button', { name: 'Remove pin' }))
  expect(unpin).toHaveBeenLastCalledWith(3)
  expect(screen.getByRole('button')).toHaveAccessibleName('Pin this view')
  expect(screen.getByRole('status')).toBeEmptyDOMElement()
})

it.each([
  { action: 'remove', before: [energy], after: [], from: 'Remove pin', to: 'Pin this view' },
  { action: 'save', before: [], after: [energy], from: 'Pin this view', to: 'Remove pin' },
])('still says it could not $action a pin after the list loads again', async ({ action, before, after, from, to }) => {
  vi.spyOn(apiClient, 'getPinnedViews').mockResolvedValueOnce(before).mockResolvedValue(after)
  vi.spyOn(apiClient, 'pinView').mockRejectedValue(new Error('down'))
  vi.spyOn(apiClient, 'unpinView').mockRejectedValue(new Error('down'))
  const { rerender } = render(<Harness />)
  await userEvent.click(await screen.findByRole('button', { name: from }))
  const notice = `Couldn’t ${action} this pin. Try again.`
  expect(screen.getByRole('status')).toHaveTextContent(notice)
  rerender(<Harness subjects="b" />)
  await screen.findByRole('button', { name: to })
  expect(screen.getByRole('status')).toHaveTextContent(notice)
})

it('stays hidden while pins are off or not loaded', async () => {
  const load = vi.spyOn(apiClient, 'getPinnedViews').mockRejectedValue(new Error('down'))
  const { rerender } = render(<Harness enabled={false} />)
  expect(load).not.toHaveBeenCalled()
  rerender(<Harness />)
  await waitFor(() => expect(load).toHaveBeenCalled())
  expect(screen.queryByRole('button')).not.toBeInTheDocument()
})

it.each(['before', 'during'])('ignores a slow load that started %s a new pin', async (when) => {
  let finishLoad: (views: PinnedView[]) => void = () => {}
  let finishPin: (views: PinnedView[]) => void = () => {}
  vi.spyOn(apiClient, 'getPinnedViews').mockResolvedValueOnce([])
    .mockImplementationOnce(() => new Promise((resolve) => { finishLoad = resolve }))
  vi.spyOn(apiClient, 'pinView').mockImplementation(() => new Promise((resolve) => { finishPin = resolve }))
  const { result, rerender } = renderHook(({ subjects }) => usePinnedViews(true, subjects), { initialProps: { subjects: 'a' } })
  await waitFor(() => expect(result.current.views).toEqual([]))
  if (when === 'before') rerender({ subjects: 'b' })
  act(() => { void result.current.toggle(view) })
  if (when === 'during') rerender({ subjects: 'b' })
  await act(async () => finishPin([energy]))
  await act(async () => finishLoad([]))
  expect(result.current.views).toEqual([energy])
})

it('offers a pin only for a subject', () => {
  const page = { scope: 'all', scopeId: null, tag: '', filter: 'unread', sort: 'ranked', query: '' } as const
  expect(pinnableView(page)).toBeNull()
  expect(pinnableView({ ...page, tag: 'energy', query: 'wind' })).toBeNull()
  expect(pinnableView({ ...page, scope: 'social', tag: 'energy' })).toBeNull()
  expect(pinnableView({ ...page, scope: 'tracked', tag: 'energy', filter: 'updates' })).toBeNull()
  expect(pinnableView({ ...page, scope: 'feed', scopeId: 4 })).toEqual({ scope: 'feed', scope_id: 4, tag: undefined, filter: 'unread', sort: 'ranked' })
  expect(pinnableView({ ...page, scope: 'saved', tag: 'energy', filter: 'all', sort: 'chrono' })).toEqual({ scope: 'saved', tag: 'energy', filter: 'all', sort: 'chrono' })
})
