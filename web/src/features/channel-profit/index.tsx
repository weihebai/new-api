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
      const chRes = await api.get('/api/ratio_sync/channels')
      const channels = (chRes.data?.data as UpstreamChannel[]) || []
      if (channels.length === 0) {
        setMsg('没有可拉取的渠道')
        return
      }
      const ids = channels.map((c) => c.id)
      const res = await api.post('/api/ratio_sync/fetch', {
        channel_ids: ids,
        timeout: 10,
        include_unchanged: true,
      })
      const prices = (res.data?.data?.prices || {}) as Record<
        string,
        { upstreams?: Record<string, Record<string, number | string>> }
      >
      const nameToId = new Map(channels.map((c) => [`${c.name}(${c.id})`, c.id]))
      const byChannel: Record<number, Record<string, number>> = {}
      for (const [model, value] of Object.entries(prices)) {
        for (const [upName, values] of Object.entries(value.upstreams || {})) {
          const id = nameToId.get(upName)
          if (!id) continue
          const ratio = Number(values.model_ratio)
          if (!Number.isFinite(ratio) || ratio <= 0) continue
          byChannel[id] = byChannel[id] || {}
          byChannel[id][model] = ratio
        }
      }
      let saved = 0
      for (const [id, ratios] of Object.entries(byChannel)) {
        if (Object.keys(ratios).length === 0) continue
        await api.post('/api/channel-cost/costs/bulk', {
          channel_id: Number(id),
          ratios,
        })
        saved += Object.keys(ratios).length
      }
      const failed = ((res.data?.data?.test_results || []) as any[]).filter(
        (item) => item.status === 'error'
      )
      await load()
      setMsg(
        `已拉取并保存 ${saved} 条成本倍率` +
          (failed.length > 0
            ? `；${failed.length} 个渠道不支持拉取（${failed
                .map((x) => x.name)
                .join('、')}），请手工录入`
            : '')
      )
    } catch {
      setMsg('拉取失败')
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
                  {busy ? '拉取中…' : '拉取上游倍率'}
                </Button>
                <Input
                  type='number'
                  value={threshold}
                  onChange={(e) => setThreshold(e.target.value)}
                  className='w-24'
                  placeholder='阈值%'
                />
                <span className='text-muted-foreground text-xs'>毛利率低于该值预警</span>
                <Button size='sm' variant='outline' onClick={saveThreshold}>
                  保存阈值
                </Button>
                <Button size='sm' variant='ghost' onClick={load}>
                  刷新
                </Button>
              </div>
              <div className='text-muted-foreground text-xs'>
                拉取失败的上游渠道需手工录入成本倍率；成本倍率填上游的 model_ratio。
              </div>
              <div className='flex flex-wrap items-end gap-2'>
                <select
                  value={form.channelId}
                  onChange={(e) => setForm({ ...form, channelId: e.target.value })}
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
              <div className='text-sm font-semibold'>利润概览（{sorted.length}）</div>
              <div className='rounded-md border'>
                <Table>
                  <TableHeader>
                    <TableRow className='bg-muted/40 hover:bg-muted/40'>
                      <TableHead className='h-9 px-4 text-xs'>渠道</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>分组</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>模型</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>售价倍率</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>成本倍率</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>毛利率</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>状态</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {sorted.map((row) => (
                      <TableRow key={`${row.channel_id}-${row.group}-${row.model_name}`}>
                        <TableCell className='px-4 py-3 text-sm'>
                          {row.channel_name}
                          <span className='text-muted-foreground'> #{row.channel_id}</span>
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm'>{row.group}</TableCell>
                        <TableCell className='px-4 py-3 text-sm'>{row.model_name}</TableCell>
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
                          <Badge variant={row.margin_pct < 0 ? 'destructive' : row.low_profit ? 'outline' : 'secondary'}>
                            {row.margin_pct < 0 ? '亏损' : row.low_profit ? '低毛利' : '正常'}
                          </Badge>
                        </TableCell>
                      </TableRow>
                    ))}
                    {sorted.length === 0 ? (
                      <TableRow>
                        <TableCell className='text-muted-foreground px-4 py-6 text-center text-sm' colSpan={7}>
                          暂无数据，先拉取上游倍率或手工录入成本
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
