import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { api } from '@/lib/api'
import { requireServerSuccess } from '@/lib/server-error-message'

import type { Channel } from '../../types'

type CostPricing = {
  channel_id: number
  model_name: string
  billing_mode: 'token' | 'fixed' | 'tiered_expr'
  input_price: number | null
  output_price: number | null
  cache_read_price: number | null
  cache_create_price: number | null
  cache_create_1h_price: number | null
  cache_create_12h_price: number | null
  fixed_price: number | null
  expression: string
  group_ratio: number
  source: string
  source_url: string
  upstream_group: string
  updated_at: number
}
type CostGroup = { id: string; name: string; ratio: number }
type FetchResult = {
  success: boolean
  message: string
  data: {
    items: CostPricing[]
    groups: CostGroup[]
    needs_group: boolean
    skipped: string[]
    saved: number
  }
}
type Props = {
  open: boolean
  onOpenChange: (open: boolean) => void
  channel: Channel
}
const priceFields = [
  ['input_price', 'Input price'],
  ['output_price', 'Output price'],
  ['cache_read_price', 'Cache read price'],
  ['cache_create_price', 'Cache write price'],
  ['cache_create_1h_price', 'Cache write price (1h)'],
  ['cache_create_12h_price', 'Cache write price (12h)'],
] as const

export function ChannelCostDialog(props: Props) {
  const { t } = useTranslation()
  const [rows, setRows] = useState<CostPricing[]>([])
  const [groups, setGroups] = useState<CostGroup[]>([])
  const [group, setGroup] = useState('')
  const [multiplier, setMultiplier] = useState('')
  const [busy, setBusy] = useState(true)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  useEffect(() => {
    if (!props.open) return
    let cancelled = false
    setBusy(true)
    setError('')
    setMessage('')
    setGroup('')
    setGroups([])
    setMultiplier('')
    api
      .get<{
        success: boolean
        message: string
        data: { items: CostPricing[] }
      }>(`/api/channel-cost/pricing/${props.channel.id}`)
      .then(({ data }) => {
        const saved = requireServerSuccess(data).data.items
        if (cancelled) return
        const byName = new Map(saved.map((row) => [row.model_name, row]))
        const mapping: Record<string, string> = props.channel.model_mapping
          ? JSON.parse(props.channel.model_mapping)
          : {}
        const names = new Set([
          ...saved.map((row) => row.model_name),
          ...props.channel.models
            .split(',')
            .map((name) => name.trim())
            .filter(Boolean)
            .map((name) => mapping[name] ?? name),
        ])
        setRows(
          [...names].map(
            (name) =>
              byName.get(name) ?? {
                channel_id: props.channel.id,
                model_name: name,
                billing_mode: 'token',
                input_price: null,
                output_price: null,
                cache_read_price: null,
                cache_create_price: null,
                cache_create_1h_price: null,
                cache_create_12h_price: null,
                fixed_price: null,
                expression: '',
                group_ratio: 1,
                source: 'manual',
                source_url: '',
                upstream_group: '',
                updated_at: 0,
              }
          )
        )
        if (saved.length > 0) setGroup(saved[0].upstream_group)
      })
      .finally(() => {
        if (!cancelled) setBusy(false)
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : t('Failed to load'))
        }
      })
    return () => {
      cancelled = true
    }
  }, [
    props.open,
    props.channel.id,
    props.channel.models,
    props.channel.model_mapping,
    t,
  ])

  const fetchPrices = async () => {
    setBusy(true)
    setError('')
    setMessage('')
    try {
      const { data } = await api.post<FetchResult>(
        `/api/channel-cost/pricing/${props.channel.id}/fetch`,
        {
          format: 'auto',
          upstream_group: group,
          ...(multiplier.trim() === ''
            ? {}
            : { group_ratio: Number(multiplier) }),
        }
      )
      const result = requireServerSuccess(data).data
      setGroups(result.groups)
      if (result.needs_group) {
        setMessage(t('Select the upstream group, then fetch again.'))
        return
      }
      setRows((previous) => {
        const imported = new Map(
          result.items.map((row) => [row.model_name, row])
        )
        return [
          ...previous.map((row) => imported.get(row.model_name) ?? row),
          ...result.items.filter(
            (row) =>
              !previous.some(
                (existing) => existing.model_name === row.model_name
              )
          ),
        ]
      })
      toast.success(
        t('Upstream pricing saved: {{count}} models.', { count: result.saved })
      )
      setMessage(
        t('Upstream pricing saved: {{count}} models.', {
          count: result.saved,
        }) + (result.skipped.length > 0 ? ' ' + result.skipped.join('; ') : '')
      )
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('Failed to load'))
    } finally {
      setBusy(false)
    }
  }
  const save = async () => {
    setBusy(true)
    setError('')
    setMessage('')
    try {
      const configured = rows.filter((row) => {
        const untouched =
          row.updated_at === 0 &&
          row.source === 'manual' &&
          row.expression.trim() === '' &&
          row.fixed_price === null &&
          priceFields.every(([key]) => row[key] === null)
        return !untouched
      })
      if (configured.length === 0) {
        setMessage(t('No changes to save'))
        return
      }
      const items = configured.map((row) => ({
        ...row,
        ...(multiplier.trim() === ''
          ? {}
          : { group_ratio: Number(multiplier) }),
      }))
      const { data } = await api.post(
        `/api/channel-cost/pricing/${props.channel.id}`,
        { items }
      )
      requireServerSuccess(data)
      setMessage(t('Saved successfully'))
      toast.success(t('Saved successfully'))
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : t('Failed to update'))
    } finally {
      setBusy(false)
    }
  }
  const update = (index: number, patch: Partial<CostPricing>) =>
    setRows((previous) =>
      previous.map((row, i) => (i === index ? { ...row, ...patch } : row))
    )
  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Upstream cost pricing') + ' · ' + props.channel.name}
      description={t(
        'Save upstream selling prices and billing rules as channel costs. Local selling prices are unchanged.'
      )}
      contentClassName='sm:max-w-4xl'
      footer={
        <>
          <Button variant='outline' onClick={() => props.onOpenChange(false)}>
            {t('Close')}
          </Button>
          <Button onClick={save} disabled={busy || rows.length === 0}>
            {t('Save manual prices')}
          </Button>
        </>
      }
    >
      <div className='space-y-4'>
        {error && (
          <p role='alert' className='text-destructive text-sm'>
            {error}
          </p>
        )}
        {message && (
          <p role='status' className='text-muted-foreground text-sm'>
            {message}
          </p>
        )}
        <div className='flex flex-wrap items-end gap-3'>
          <Button onClick={fetchPrices} disabled={busy}>
            {t('Fetch and save upstream pricing')}
          </Button>
          {groups.length > 0 && (
            <div className='space-y-1'>
              <Label>{t('Upstream group')}</Label>
              <Combobox
                options={groups.map((g) => ({ value: g.id, label: g.name }))}
                value={group}
                onValueChange={(value) => {
                  setGroup(value ?? '')
                  setMultiplier('')
                }}
                aria-label={t('Upstream group')}
                disabled={busy}
              />
            </div>
          )}
          <div className='space-y-1'>
            <Label htmlFor='upstream-cost-multiplier'>
              {t('Upstream group multiplier override')}
            </Label>
            <Input
              id='upstream-cost-multiplier'
              type='number'
              min='0'
              step='any'
              className='w-44'
              placeholder={t('Use upstream group rate')}
              value={multiplier}
              onChange={(e) => setMultiplier(e.target.value)}
              disabled={busy}
            />
          </div>
        </div>
        <p className='text-muted-foreground text-xs'>
          {t(
            'Token prices are USD per 1M tokens; fixed prices are USD per request. The group multiplier is applied once.'
          )}
        </p>
        <div className='max-h-[50vh] space-y-3 overflow-y-auto'>
          {rows.map((row, index) => (
            <div
              key={row.model_name}
              className='space-y-2 rounded-md border p-3'
            >
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <span className='text-sm font-medium'>
                  {row.model_name}
                  {row.updated_at === 0 &&
                    row.expression.trim() === '' &&
                    row.fixed_price === null &&
                    priceFields.every(([key]) => row[key] === null) && (
                      <span className='text-muted-foreground ml-2 text-xs'>
                        {t('Not configured')}
                      </span>
                    )}
                </span>
                <Combobox
                  value={row.billing_mode}
                  disabled={busy}
                  options={[
                    { value: 'token', label: t('Token pricing') },
                    { value: 'fixed', label: t('Per-request pricing') },
                    { value: 'tiered_expr', label: t('Tiered expression') },
                  ]}
                  onValueChange={(value) => {
                    if (
                      value === 'token' ||
                      value === 'fixed' ||
                      value === 'tiered_expr'
                    ) {
                      update(index, { billing_mode: value })
                    }
                  }}
                  aria-label={t('Billing Mode') + ' ' + row.model_name}
                />
              </div>
              {row.billing_mode === 'token' && (
                <div className='grid grid-cols-2 gap-2 sm:grid-cols-3'>
                  {priceFields.map(([key, label]) => (
                    <div key={key} className='space-y-1'>
                      <Label htmlFor={key + '-' + index}>{t(label)}</Label>
                      <Input
                        id={key + '-' + index}
                        type='number'
                        min='0'
                        step='any'
                        value={row[key] ?? ''}
                        disabled={busy}
                        onChange={(e) =>
                          update(index, {
                            [key]:
                              e.target.value === ''
                                ? null
                                : Number(e.target.value),
                          })
                        }
                      />
                    </div>
                  ))}
                </div>
              )}
              {row.billing_mode === 'fixed' && (
                <Input
                  type='number'
                  min='0'
                  step='any'
                  aria-label={t('Fixed price') + ' ' + row.model_name}
                  value={row.fixed_price ?? ''}
                  onChange={(e) =>
                    update(index, {
                      fixed_price:
                        e.target.value === '' ? null : Number(e.target.value),
                    })
                  }
                  disabled={busy}
                />
              )}
              {row.billing_mode === 'tiered_expr' && (
                <Textarea
                  aria-label={t('Tiered expression') + ' ' + row.model_name}
                  value={row.expression}
                  onChange={(e) =>
                    update(index, { expression: e.target.value })
                  }
                  disabled={busy}
                  className='font-mono text-xs'
                />
              )}
              <p className='text-muted-foreground text-xs'>
                {t('Upstream group')}: {row.upstream_group} · {t('Multiplier')}:{' '}
                {row.group_ratio} · {row.source}
              </p>
            </div>
          ))}
        </div>
      </div>
    </Dialog>
  )
}
