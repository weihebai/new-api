import { cleanup, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'

import { AgentAdmin } from '..'

vi.mock('@/lib/api', () => ({ api: { get: vi.fn(), post: vi.fn() } }))

afterEach(() => {
  cleanup()
  vi.resetAllMocks()
  vi.restoreAllMocks()
})

it('shows recorded payout amounts after fee changes and leaves unknown historical amounts blank', async () => {
  const withdrawal = {
    id: 1,
    user_id: 7,
    created_at: 1700000000,
    status: 'paid',
    amount_quota: 100,
    fee_percent: 3,
    fee_quota: 3,
    payout_quota: 97,
    qr_image: '',
    admin_remark: 'settled',
    payout_proof: '',
  }
  const legacy = {
    ...withdrawal,
    id: 2,
    admin_remark: 'legacy',
    fee_percent: null,
    fee_quota: null,
    payout_quota: null,
  }
  vi.mocked(api.get).mockImplementation(async (url) => ({
    data: {
      success: true,
      data: url.endsWith('/withdraw/requests')
        ? { items: [withdrawal, legacy], fee_percent: 10, min_quota: 0 }
        : [],
    },
  }))
  render(<AgentAdmin />)
  const paid = within(await screen.findByRole('row', { name: /settled/ }))
  expect(paid.getByText('97')).toBeTruthy()
  expect(paid.getByText(/3%/)).toBeTruthy()
  const old = within(screen.getByRole('row', { name: /legacy/ }))
  expect(old.queryByText('90')).toBeNull()
  expect(old.queryByText(/10%/)).toBeNull()
})

it('leaves the pending request untouched when the admin cancels either prompt', async () => {
  const user = userEvent.setup()
  vi.spyOn(window, 'prompt').mockReturnValue(null)
  vi.mocked(api.get).mockImplementation(async (url) => ({
    data: {
      success: true,
      data: url.endsWith('/withdraw/requests')
        ? {
            items: [
              {
                id: 2,
                user_id: 7,
                created_at: 1700000000,
                status: 'pending',
                amount_quota: 100,
                fee_percent: 0,
                fee_quota: 0,
                payout_quota: 100,
                qr_image: '',
                admin_remark: 'awaiting review',
                payout_proof: '',
              },
            ],
            fee_percent: 10,
            min_quota: 0,
          }
        : [],
    },
  }))
  render(<AgentAdmin />)
  const row = within(
    await screen.findByRole('row', { name: /awaiting review/ })
  )
  expect(row.getByText('0 (0%)')).toBeTruthy()
  await user.click(row.getByRole('button', { name: '已打款' }))
  await user.click(row.getByRole('button', { name: '驳回' }))
  expect(api.post).not.toHaveBeenCalled()
})
