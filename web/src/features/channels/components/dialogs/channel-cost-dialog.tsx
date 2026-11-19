import { useEffect, useState } from 'react'

import { Dialog } from '@/components/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'

import type { Channel } from '../../types'

type ChannelCostDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  channel: Channel
}

type CostItem = {
  channel_id: number
  model_name: string
  cost_ratio: number
}

export function ChannelCostDialog({
  open,
  onOpenChange,
  channel,
}: ChannelCostDialogProps) {
  const [values, setValues] = useState<Record<string, string>>({})
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)
  const [msg, setMsg] = useState('')

  const modelList = channel.models
    .split(',')
    .map((item) => item.trim())
    .filter(Boolean)

  useEffect(() => {
    if (!open) return
    const models = channel.models
      .split(',')
      .map((item) => item.trim())
      .filter(Boolean)
    const next: Record<string, string> = {}
    for (const model of models) next[model] = ''
    setValues(next)
    setMsg('')
    setLoading(true)
    api
      .get('/api/channel-cost/costs')
      .then((res) => {
        const items = (res.data?.data?.items as CostItem[]) || []
        const merged: Record<string, string> = { ...next }
        for (const item of items) {
          if (item.channel_id === channel.id && merged[item.model_name] !== undefined) {
            merged[item.model_name] = String(item.cost_ratio)
          }
        }
        setValues(merged)
      })
      .catch(() => setMsg('加载失败'))
      .finally(() => setLoading(false))
  }, [open, channel.id, channel.models])

  const save = async () => {
    setSaving(true)
    setMsg('')
    try {
      for (const model of modelList) {
        const raw = values[model]
        if (!raw) continue
        await api.post('/api/channel-cost/costs', {
          channel_id: channel.id,
          model_name: model,
          cost_ratio: Number(raw),
        })
      }
      setMsg('已保存')
    } catch {
      setMsg('保存失败')
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      title={`成本倍率 · ${channel.name}`}
      description='填写上游模型倍率（model_ratio），用于计算该渠道毛利率。留空表示不设置。'
      footer={
        <>
          <Button variant='outline' onClick={() => onOpenChange(false)} disabled={saving}>
            关闭
          </Button>
          <Button onClick={save} disabled={saving || loading}>
            {saving ? '保存中…' : '保存'}
          </Button>
        </>
      }
    >
      <div className='space-y-3 py-2'>
        {msg ? <div className='text-xs text-amber-600'>{msg}</div> : null}
        {loading ? (
          <div className='text-muted-foreground text-xs'>加载中…</div>
        ) : null}
        {modelList.length === 0 ? (
          <div className='text-muted-foreground text-xs'>
            该渠道还没有配置模型
          </div>
        ) : (
          <div className='max-h-[420px] space-y-2 overflow-y-auto pr-1'>
            {modelList.map((model) => (
              <div key={model} className='flex items-center gap-3'>
                <div className='min-w-0 flex-1 truncate text-sm'>{model}</div>
                <Input
                  className='w-32'
                  placeholder='成本倍率'
                  value={values[model] ?? ''}
                  onChange={(e) =>
                    setValues({ ...values, [model]: e.target.value })
                  }
                />
              </div>
            ))}
          </div>
        )}
      </div>
    </Dialog>
  )
}
