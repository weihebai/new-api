import { cleanup, render, screen, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import { formatLogQuota } from '@/lib/format'

import { ChannelProfit } from '..'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key, i18n: { language: 'en' } }),
}))

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

it('shows a distinct empty state after loading an empty report', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { items: [], threshold: 10, channels: [] } },
  })
  render(<ChannelProfit />)
  expect(screen.getByRole('status').textContent).toBe('Loading')
  expect(await screen.findByText('No data available')).toBeTruthy()
  expect(screen.queryByRole('table')).toBeNull()
})

it('reports rejected queries instead of showing an empty report', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: false, message: 'Failure' },
  })
  render(<ChannelProfit />)
  expect((await screen.findByRole('alert')).textContent).toBe('Failed to load')
  expect(screen.queryByText('No data available')).toBeNull()
})

it('distinguishes a recorded loss from unavailable costs', async () => {
  const loss = {
    channel_id: 7,
    channel_name: 'Test',
    group: 'vip',
    model_name: 'paid-model',
    recorded_requests: 2,
    excluded_requests: 3,
    revenue: 400,
    cost: 500,
    profit: -100,
    margin_pct: -25,
    low_profit: true,
  }
  const missing = {
    ...loss,
    model_name: 'old-model',
    recorded_requests: 0,
    excluded_requests: 4,
    revenue: 0,
    cost: 0,
    profit: 0,
    margin_pct: null,
    low_profit: false,
  }
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: { items: [missing, loss], threshold: 10, channels: [] },
    },
  })
  render(<ChannelProfit />)
  const paid = within(await screen.findByRole('row', { name: /paid-model/ }))
  expect(paid.getByText(formatLogQuota(-100))).toBeTruthy()
  expect(paid.getByText('-25%')).toBeTruthy()
  expect(paid.getByText('Loss')).toBeTruthy()
  const unknown = within(screen.getByRole('row', { name: /old-model/ }))
  expect(unknown.getByText('Unavailable')).toBeTruthy()
  expect(unknown.getByText('4')).toBeTruthy()
  expect(unknown.queryByText(formatLogQuota(0))).toBeNull()
})
