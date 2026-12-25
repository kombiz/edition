import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { apiClient } from '../api/client'
import { IntakedAutoSend } from './IntakedAutoSend'

afterEach(() => vi.restoreAllMocks())

const autoSend = () => screen.getByRole('switch', { name: 'Send stories you track to intaked' })

it('says who can read what is sent, and saves the switch', async () => {
  vi.spyOn(apiClient, 'getIntakedSettings').mockResolvedValue({ auto_send: false })
  const save = vi.spyOn(apiClient, 'saveIntakedSettings').mockImplementation(async (settings) => settings)
  render(<IntakedAutoSend isOffline={false} />)
  expect(screen.getByText(/Anyone on your tailnet can read what is sent/)).toBeInTheDocument()
  expect(autoSend()).toBeDisabled()
  await waitFor(() => expect(autoSend()).toBeEnabled())
  expect(autoSend()).toHaveAttribute('aria-checked', 'false')

  await userEvent.click(autoSend())
  await waitFor(() => expect(autoSend()).toHaveAttribute('aria-checked', 'true'))
  await userEvent.click(autoSend())
  await waitFor(() => expect(autoSend()).toHaveAttribute('aria-checked', 'false'))
  expect(save.mock.calls).toEqual([[{ auto_send: true }], [{ auto_send: false }]])
})

it('keeps showing the stored value when saving fails', async () => {
  vi.spyOn(apiClient, 'getIntakedSettings').mockResolvedValue({ auto_send: true })
  vi.spyOn(apiClient, 'saveIntakedSettings').mockRejectedValue(new Error('down'))
  render(<IntakedAutoSend isOffline={false} />)
  await waitFor(() => expect(autoSend()).toBeEnabled())
  await userEvent.click(autoSend())
  expect(await screen.findByRole('alert')).toHaveTextContent('Couldn’t save this setting.')
  expect(autoSend()).toHaveAttribute('aria-checked', 'true')
})
