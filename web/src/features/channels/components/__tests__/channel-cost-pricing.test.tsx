import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { toast } from 'sonner'
import { afterEach, expect, it, vi } from 'vitest'

import { usageLogSchema } from '@/features/usage-logs/data/schema'
import zh from '@/i18n/locales/zh.json'
import { api } from '@/lib/api'

import { channelSchema } from '../../types'
import { ChannelCostDialog } from '../dialogs/channel-cost-dialog'

const { translate } = vi.hoisted(() => ({ translate: (key: string) => key }))
vi.mock('react-i18next', () => ({ useTranslation: () => ({ t: translate }) }))
it('reopens the saved price using the mapped upstream model name', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: {
      success: true,
      data: {
        items: [
          {
            channel_id: 8,
            model_name: 'remote',
            billing_mode: 'tiered_expr',
            expression: 'tier("remote",p*2)',
            group_ratio: 0.06,
            upstream_group: 'vip',
          },
        ],
      },
    },
  })
  render(
    <ChannelCostDialog
      open
      onOpenChange={() => {}}
      channel={channelSchema.parse({
        id: 8,
        name: 'upstream',
        type: 1,
        status: 1,
        models: 'alias',
        model_mapping: '{"alias":"remote"}',
        key: '',
        created_time: 0,
        test_time: 0,
        response_time: 0,
        balance_updated_time: 0,
      })}
    />
  )
  expect(
    await screen.findByDisplayValue('tier("remote",p*2)')
  ).toBeInTheDocument()
  expect(screen.queryByText('alias')).not.toBeInTheDocument()
})

it('shows a success notification only after manual prices are saved', async () => {
  const notify = vi.spyOn(toast, 'success')
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { items: [] } },
  })
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: true, data: { saved: 1 } },
  })
  render(
    <ChannelCostDialog
      open
      onOpenChange={() => {}}
      channel={channelSchema.parse({
        id: 8,
        name: 'upstream',
        type: 1,
        status: 1,
        models: 'm',
        key: '',
        created_time: 0,
        test_time: 0,
        response_time: 0,
        balance_updated_time: 0,
      })}
    />
  )
  const save = screen.getByRole('button', { name: 'Save manual prices' })
  await waitFor(() => expect(save).not.toBeDisabled())
  await userEvent.type(
    screen.getByRole('spinbutton', { name: 'Input price' }),
    '2'
  )
  await userEvent.click(save)
  await waitFor(() => expect(notify).toHaveBeenCalledWith('Saved successfully'))
})

it('resolves the upstream price interface from the Chinese translation namespace', async () => {
  const instance = createInstance()
  await instance.init({ lng: 'zhCN', resources: { zhCN: zh } })
  expect(instance.t('Upstream cost pricing')).toBe('上游成本价格')
  expect(instance.t('Fetch and save upstream pricing')).toBe(
    '拉取并保存上游价格'
  )
  expect(instance.t('Save manual prices')).toBe('保存手工价格')
  expect(
    instance.t(
      'Save upstream selling prices and billing rules as channel costs. Local selling prices are unchanged.'
    )
  ).toContain('不修改本站售价')
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

it('saves configured models without submitting untouched blank models and restores them on reopen', async () => {
  const channel = channelSchema.parse({
    id: 8,
    name: 'upstream',
    type: 1,
    status: 1,
    models: 'priced,unpriced',
    key: '',
    created_time: 0,
    test_time: 0,
    response_time: 0,
    balance_updated_time: 0,
  })
  let stored = [
    {
      channel_id: 8,
      model_name: 'priced',
      billing_mode: 'tiered_expr',
      expression: 'tier("base",p*2)',
      group_ratio: 0.06,
      updated_at: 100,
    },
  ]
  vi.spyOn(api, 'get').mockImplementation(async () => ({
    data: { success: true, data: { items: stored } },
  }))
  const post = vi
    .spyOn(api, 'post')
    .mockImplementation(async (_url, payload) => {
      const items = (payload as { items: typeof stored }).items
      if (items.some((item) => item.model_name === 'unpriced')) {
        return { data: { success: false, message: 'blank price' } }
      }
      stored = items
      return { data: { success: true, data: { saved: items.length } } }
    })
  const view = render(
    <ChannelCostDialog open onOpenChange={() => {}} channel={channel} />
  )
  const expression = await screen.findByDisplayValue('tier("base",p*2)')
  await userEvent.clear(expression)
  await userEvent.type(expression, 'tier("base",p*3)')
  await userEvent.click(
    screen.getByRole('button', { name: 'Save manual prices' })
  )
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/channel-cost/pricing/8',
      expect.objectContaining({
        items: [
          expect.objectContaining({
            model_name: 'priced',
            expression: 'tier("base",p*3)',
          }),
        ],
      })
    )
  )
  view.rerender(
    <ChannelCostDialog open={false} onOpenChange={() => {}} channel={channel} />
  )
  view.rerender(
    <ChannelCostDialog open onOpenChange={() => {}} channel={channel} />
  )
  expect(
    await screen.findByDisplayValue('tier("base",p*3)')
  ).toBeInTheDocument()
  expect(screen.getByText('unpriced')).toBeInTheDocument()
})

it('retains the cost snapshot and explicit zero when parsing a usage log', () => {
  const log = usageLogSchema.parse({
    id: 1,
    user_id: 1,
    created_at: 1,
    type: 2,
    content: '',
    upstream_cost_status: 'recorded',
    upstream_cost: 0,
    upstream_input_cost: 0,
  })
  expect(log.upstream_cost_status).toBe('recorded')
  expect(log.upstream_cost).toBe(0)
})

it('fetches and saves upstream rules for the current channel without changing retail pricing', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { items: [] } },
  })
  const post = vi.spyOn(api, 'post').mockResolvedValue({
    data: {
      success: true,
      data: {
        saved: 1,
        needs_group: false,
        groups: [],
        skipped: [],
        items: [
          {
            channel_id: 8,
            model_name: 'm',
            billing_mode: 'tiered_expr',
            expression: 'tier("base",p*2+c*10)',
            group_ratio: 0.06,
          },
        ],
      },
    },
  })
  render(
    <ChannelCostDialog
      open
      onOpenChange={() => {}}
      channel={channelSchema.parse({
        id: 8,
        name: 'upstream',
        type: 1,
        status: 1,
        models: 'm',
        key: '',
        created_time: 0,
        test_time: 0,
        response_time: 0,
        balance_updated_time: 0,
      })}
    />
  )
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Fetch and save upstream pricing' })
    ).not.toBeDisabled()
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Fetch and save upstream pricing' })
  )
  await waitFor(() =>
    expect(post).toHaveBeenCalledWith(
      '/api/channel-cost/pricing/8/fetch',
      expect.objectContaining({ format: 'auto' })
    )
  )
  expect(
    post.mock.calls.every(([url]) => !String(url).includes('/api/option'))
  ).toBe(true)
  expect(
    await screen.findByDisplayValue('tier("base",p*2+c*10)')
  ).toBeInTheDocument()
})

it('keeps a useful failure state when the upstream does not publish pricing', async () => {
  vi.spyOn(api, 'get').mockResolvedValue({
    data: { success: true, data: { items: [] } },
  })
  vi.spyOn(api, 'post').mockResolvedValue({
    data: { success: false, message: 'Upstream pricing unavailable' },
  })
  render(
    <ChannelCostDialog
      open
      onOpenChange={() => {}}
      channel={channelSchema.parse({
        id: 8,
        name: 'upstream',
        type: 1,
        status: 1,
        models: 'm',
        key: '',
        created_time: 0,
        test_time: 0,
        response_time: 0,
        balance_updated_time: 0,
      })}
    />
  )
  await waitFor(() =>
    expect(
      screen.getByRole('button', { name: 'Fetch and save upstream pricing' })
    ).not.toBeDisabled()
  )
  await userEvent.click(
    screen.getByRole('button', { name: 'Fetch and save upstream pricing' })
  )
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Upstream pricing unavailable'
  )
})
