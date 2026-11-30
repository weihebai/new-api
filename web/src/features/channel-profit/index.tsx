import { useCallback, useEffect, useMemo, useState } from 'react'

import { SectionPageLayout } from '@/components/layout'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { api } from '@/lib/api'

type ProfitRow = {
  channel_id: number
  channel_name: string
  group: string
  model_name: string
  sale_ratio: number
  cost_ratio: number
  margin_pct: number
  low_profit: boolean
}

type UpstreamChannel = {
  id: number
  name: string
}

export function ChannelProfit() {
  const [rows, setRows] = useState<ProfitRow[]>([])
  const [channels, setChannels] = useState<UpstreamChannel[]>([])
  const [threshold, setThreshold] = useState('10')
  const [msg, setMsg] = useState('')
  const [busy, setBusy] = useState(false)
  const [form, setForm] = useState({ channelId: '', model: '', cost: '' })

  const load = useCallback(async () => {
    try {
      const [res, chRes] = await Promise.all([
        api.get('/api/channel-cost/profits'),
        api.get('/api/ratio_sync/channels'),
      ])
      setRows((res.data?.data?.items as ProfitRow[]) || [])
      setThreshold(String(res.data?.data?.threshold ?? 10))
      setChannels((chRes.data?.data as UpstreamChannel[]) || [])
    } catch {
      setMsg('加载失败')
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const saveThreshold = async () => {
    setMsg('')
    try {
      await api.post('/api/option', {
        key: 'ChannelProfitThreshold',
        value: String(Number(threshold)),
      })
      await load()
      setMsg('阈值已保存')
    } catch {
      setMsg('保存失败')
    }
  }

  const pull = async () => {
    setBusy(true)
    setMsg('')
    try {
      const notices: string[] = []
      let saved = 0
      for (const channel of channels.filter((channel) => channel.id > 0)) {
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
            notices.push(`${channel.name}: 请在渠道成本配置中选择上游分组`)
            continue
          }
          saved += data.data.saved
          notices.push(
            ...data.data.skipped.map(
              (reason: string) => `${channel.name}: ${reason}`
            )
          )
        } catch {
          notices.push(`${channel.name}: 拉取失败，原价格快照已保留`)
        }
      }
      await load()
      setMsg(`已保存 ${saved} 条上游价格规则。${notices.join('；')}`)
    } finally {
      setBusy(false)
    }
  }

  const saveCost = async () => {
    setMsg('')
    try {
      const res = await api.post('/api/channel-cost/costs', {
        channel_id: Number(form.channelId),
        model_name: form.model,
        cost_ratio: Number(form.cost),
      })
      if (res.data?.success) {
        setForm({ channelId: '', model: '', cost: '' })
        await load()
        setMsg('已保存')
      } else {
        setMsg(res.data?.message || '保存失败')
      }
    } catch {
      setMsg('保存失败')
    }
  }

  const sorted = useMemo(
    () => [...rows].sort((a, b) => a.margin_pct - b.margin_pct),
    [rows]
  )

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>渠道利润</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='flex flex-col gap-4'>
          {msg ? <div className='text-xs text-amber-600'>{msg}</div> : null}

          <Card>
            <CardContent className='space-y-3 p-4'>
              <div className='text-sm font-semibold'>拉取与阈值</div>
              <div className='flex flex-wrap items-end gap-2'>
                <Button size='sm' disabled={busy} onClick={pull}>
                  {busy ? '拉取中…' : '拉取完整上游价格'}
                </Button>
                <Input
                  type='number'
                  value={threshold}
                  onChange={(e) => setThreshold(e.target.value)}
                  className='w-24'
                  placeholder='阈值%'
                />
                <span className='text-muted-foreground text-xs'>
                  毛利率低于该值预警
                </span>
                <Button size='sm' variant='outline' onClick={saveThreshold}>
                  保存阈值
                </Button>
                <Button size='sm' variant='ghost' onClick={load}>
                  刷新
                </Button>
              </div>
              <div className='text-muted-foreground text-xs'>
                完整价格及计费方式请在「渠道管理 →
                成本倍率」维护。下方为旧版倍率概览；旧倍率不用于新日志成本计算。
              </div>
              <div className='flex flex-wrap items-end gap-2'>
                <select
                  value={form.channelId}
                  onChange={(e) =>
                    setForm({ ...form, channelId: e.target.value })
                  }
                  className='h-9 rounded-md border bg-transparent px-2 text-sm'
                >
                  <option value=''>选择渠道</option>
                  {channels.map((channel) => (
                    <option key={channel.id} value={String(channel.id)}>
                      {channel.name}（#{channel.id}）
                    </option>
                  ))}
                </select>
                <Input
                  placeholder='模型名'
                  value={form.model}
                  onChange={(e) => setForm({ ...form, model: e.target.value })}
                  className='w-52'
                />
                <Input
                  placeholder='成本倍率'
                  value={form.cost}
                  onChange={(e) => setForm({ ...form, cost: e.target.value })}
                  className='w-28'
                />
                <Button size='sm' onClick={saveCost}>
                  手工保存
                </Button>
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardContent className='space-y-3 p-4'>
              <div className='text-sm font-semibold'>
                利润概览（{sorted.length}）
              </div>
              <div className='rounded-md border'>
                <Table>
                  <TableHeader>
                    <TableRow className='bg-muted/40 hover:bg-muted/40'>
                      <TableHead className='h-9 px-4 text-xs'>渠道</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>分组</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>模型</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>
                        售价倍率
                      </TableHead>
                      <TableHead className='h-9 px-4 text-xs'>
                        成本倍率
                      </TableHead>
                      <TableHead className='h-9 px-4 text-xs'>毛利率</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>状态</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {sorted.map((row) => (
                      <TableRow
                        key={`${row.channel_id}-${row.group}-${row.model_name}`}
                      >
                        <TableCell className='px-4 py-3 text-sm'>
                          {row.channel_name}
                          <span className='text-muted-foreground'>
                            {' '}
                            #{row.channel_id}
                          </span>
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm'>
                          {row.group}
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm'>
                          {row.model_name}
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>
                          {row.sale_ratio.toFixed(3)}
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>
                          {row.cost_ratio.toFixed(3)}
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>
                          {row.margin_pct.toFixed(1)}%
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm'>
                          {row.margin_pct < 0 && (
                            <Badge variant='destructive'>亏损</Badge>
                          )}
                          {row.margin_pct >= 0 && row.low_profit && (
                            <Badge variant='outline'>低毛利</Badge>
                          )}
                          {row.margin_pct >= 0 && !row.low_profit && (
                            <Badge variant='secondary'>正常</Badge>
                          )}
                        </TableCell>
                      </TableRow>
                    ))}
                    {sorted.length === 0 ? (
                      <TableRow>
                        <TableCell
                          className='text-muted-foreground px-4 py-6 text-center text-sm'
                          colSpan={7}
                        >
                          暂无数据，先拉取完整上游价格或手工录入成本
                        </TableCell>
                      </TableRow>
                    ) : null}
                  </TableBody>
                </Table>
              </div>
            </CardContent>
          </Card>
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
