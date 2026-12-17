import { useCallback, useEffect, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { toIntlLocale } from '@/i18n/languages'
import { api } from '@/lib/api'
import { formatLogQuota, formatNumber } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { ROLE } from '@/lib/roles'
import { requireServerSuccess } from '@/lib/server-error-message'
import { useAuthStore } from '@/stores/auth-store'

type ProfitRow = {
  channel_id: number
  channel_name: string
  group: string
  model_name: string
  recorded_requests: number
  excluded_requests: number
  revenue: number
  cost: number
  profit: number
  margin_pct: number | null
  low_profit: boolean
}

type ProfitReport = {
  items: ProfitRow[]
  channels: { id: number; name: string }[]
  threshold: number
}

export function ChannelProfit() {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const isRoot = useAuthStore(
    (state) => state.auth.user?.role === ROLE.SUPER_ADMIN
  )
  const [report, setReport] = useState<ProfitReport>()
  const [threshold, setThreshold] = useState('')
  const [msg, setMsg] = useState('')
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const [form, setForm] = useState({ channelId: '', model: '', cost: '' })

  const load = useCallback(async () => {
    setFailed(false)
    try {
      const { data } = await api.get<{ success: boolean; data: ProfitReport }>(
        '/api/channel-cost/profits?basis=recorded'
      )
      const result = requireServerSuccess(data).data
      setReport(result)
      setThreshold(String(result.threshold))
    } catch (error) {
      setFailed(true)
      handleServerError(error)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const saveThreshold = async () => {
    try {
      const { data } = await api.put('/api/option/', {
        key: 'ChannelProfitThreshold',
        value: String(Number(threshold)),
      })
      requireServerSuccess(data)
      setMsg(t('Saved successfully'))
      await load()
    } catch (error) {
      handleServerError(error)
    }
  }

  const pull = async () => {
    if (!report) return
    setBusy(true)
    setMsg('')
    try {
      const notices: string[] = []
      let saved = 0
      for (const channel of report.channels) {
        try {
          const { data } = await api.post(
            `/api/channel-cost/pricing/${channel.id}/fetch`,
            { format: 'auto' }
          )
          if (!data.success) {
            notices.push(`${channel.name}: ${data.message}`)
            continue
          }
          if (data.data.needs_group) {
            notices.push(
              `${channel.name}: ${t('Select an upstream group in channel cost settings')}`
            )
            continue
          }
          saved += data.data.saved
          for (const reason of data.data.skipped ?? []) {
            notices.push(`${channel.name}: ${reason}`)
          }
        } catch (error) {
          handleServerError(error)
          notices.push(`${channel.name}: ${t('Failed to load')}`)
        }
      }
      setMsg(
        [
          t('Saved {{total}} pricing rules', {
            total: formatNumber(saved, locale),
          }),
          ...notices,
        ].join(' · ')
      )
    } finally {
      setBusy(false)
    }
  }

  const saveCost = async () => {
    setMsg('')
    try {
      const { data } = await api.post('/api/channel-cost/costs', {
        channel_id: Number(form.channelId),
        model_name: form.model,
        cost_ratio: Number(form.cost),
      })
      requireServerSuccess(data)
      setForm({ channelId: '', model: '', cost: '' })
      setMsg(t('Saved successfully'))
    } catch (error) {
      handleServerError(error)
    }
  }

  const sorted = useMemo(
    () =>
      report &&
      [...report.items].sort((a, b) => {
        if (a.margin_pct === null) return b.margin_pct === null ? 0 : 1
        if (b.margin_pct === null) return -1
        return a.margin_pct - b.margin_pct
      }),
    [report]
  )

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Channel profit')}</SectionPageLayout.Title>
      <SectionPageLayout.Actions>
        <Button size='sm' variant='outline' onClick={load}>
          {t('Refresh')}
        </Button>
      </SectionPageLayout.Actions>
      <SectionPageLayout.Content>
        <div className='flex flex-col gap-4'>
          {report && (
            <Card>
              <CardContent className='space-y-3 p-4'>
                {isRoot && (
                  <div className='flex flex-wrap items-end gap-2'>
                    <Button
                      size='sm'
                      disabled={busy || !report.channels.length}
                      onClick={pull}
                    >
                      {busy ? t('Loading') : t('Fetch upstream prices')}
                    </Button>
                    <label className='flex items-center gap-2 text-sm'>
                      {t('Margin threshold (%)')}
                      <Input
                        type='number'
                        value={threshold}
                        onChange={(e) => setThreshold(e.target.value)}
                        className='w-24'
                      />
                    </label>
                    <Button
                      size='sm'
                      variant='outline'
                      disabled={
                        !threshold ||
                        !Number.isSafeInteger(Number(threshold)) ||
                        Number(threshold) === report.threshold
                      }
                      onClick={saveThreshold}
                    >
                      {t('Save')}
                    </Button>
                  </div>
                )}
                {msg && (
                  <div role='status' className='text-muted-foreground text-sm'>
                    {msg}
                  </div>
                )}
                <div className='flex flex-wrap items-end gap-2'>
                  <NativeSelect
                    aria-label={t('Select a channel')}
                    value={form.channelId}
                    onChange={(e) =>
                      setForm({ ...form, channelId: e.target.value })
                    }
                  >
                    <NativeSelectOption value=''>
                      {t('Select a channel')}
                    </NativeSelectOption>
                    {report.channels.map((channel) => (
                      <NativeSelectOption
                        key={channel.id}
                        value={String(channel.id)}
                      >
                        {channel.name} (#{channel.id})
                      </NativeSelectOption>
                    ))}
                  </NativeSelect>
                  <Input
                    aria-label={t('Model name')}
                    placeholder={t('Model name')}
                    value={form.model}
                    onChange={(e) =>
                      setForm({ ...form, model: e.target.value })
                    }
                    className='w-52'
                  />
                  <Input
                    type='number'
                    min={0}
                    step='any'
                    aria-label={t('Legacy cost ratio')}
                    placeholder={t('Legacy cost ratio')}
                    value={form.cost}
                    onChange={(e) => setForm({ ...form, cost: e.target.value })}
                    className='w-48'
                  />
                  <Button
                    size='sm'
                    disabled={
                      !form.channelId ||
                      !form.model.trim() ||
                      !form.cost ||
                      !Number.isFinite(Number(form.cost)) ||
                      Number(form.cost) < 0
                    }
                    onClick={saveCost}
                  >
                    {t('Save')}
                  </Button>
                </div>
              </CardContent>
            </Card>
          )}
          <Card>
            <CardContent className='space-y-3 p-4'>
              <p className='text-muted-foreground text-sm'>
                {t(
                  'Only consumption logs with recorded upstream costs are included. Legacy ratios do not affect these totals.'
                )}
              </p>
              {failed && <p role='alert'>{t('Failed to load')}</p>}
              {!failed && !sorted && <p role='status'>{t('Loading')}</p>}
              {!failed && sorted && sorted.length === 0 && (
                <p>{t('No data available')}</p>
              )}
              {!failed && sorted && sorted.length > 0 && (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t('Channel')}</TableHead>
                      <TableHead>{t('Group')}</TableHead>
                      <TableHead>{t('Model')}</TableHead>
                      <TableHead>{t('Recorded requests')}</TableHead>
                      <TableHead>{t('Excluded requests')}</TableHead>
                      <TableHead>{t('Revenue')}</TableHead>
                      <TableHead>{t('Cost')}</TableHead>
                      <TableHead>{t('Gross profit')}</TableHead>
                      <TableHead>{t('Gross margin')}</TableHead>
                      <TableHead>{t('Status')}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {sorted.map((row) => (
                      <TableRow
                        key={JSON.stringify([
                          row.channel_id,
                          row.group,
                          row.model_name,
                        ])}
                      >
                        <TableCell>
                          {row.channel_name} #{row.channel_id}
                        </TableCell>
                        <TableCell>{row.group}</TableCell>
                        <TableCell>{row.model_name}</TableCell>
                        <TableCell>
                          {formatNumber(row.recorded_requests, locale)}
                        </TableCell>
                        <TableCell>
                          {formatNumber(row.excluded_requests, locale)}
                        </TableCell>
                        <TableCell>
                          {row.recorded_requests
                            ? formatLogQuota(row.revenue)
                            : '—'}
                        </TableCell>
                        <TableCell>
                          {row.recorded_requests
                            ? formatLogQuota(row.cost)
                            : '—'}
                        </TableCell>
                        <TableCell>
                          {row.recorded_requests
                            ? formatLogQuota(row.profit)
                            : '—'}
                        </TableCell>
                        <TableCell>
                          {row.margin_pct === null
                            ? '—'
                            : `${formatNumber(row.margin_pct, locale)}%`}
                        </TableCell>
                        <TableCell>
                          {row.profit < 0 && (
                            <Badge variant='destructive'>{t('Loss')}</Badge>
                          )}
                          {row.profit >= 0 && row.margin_pct === null && (
                            <Badge variant='outline'>{t('Unavailable')}</Badge>
                          )}
                          {row.profit >= 0 &&
                            row.margin_pct !== null &&
                            row.low_profit && (
                              <Badge variant='outline'>{t('Low margin')}</Badge>
                            )}
                          {row.profit >= 0 &&
                            row.margin_pct !== null &&
                            !row.low_profit && (
                              <Badge variant='secondary'>{t('Healthy')}</Badge>
                            )}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              )}
            </CardContent>
          </Card>
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
