import { useCallback, useEffect, useState } from 'react'

import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'

type Level = {
  id: number
  name: string
  rate_percent: number
  rate2_percent: number
  sort_order: number
}

type DomainRow = {
  id: number
  domain: string
  agent_user_id: number
  system_name: string
  status: number
  test_quota_budget: number
  test_quota_used: number
}

export function AgentAdmin() {
  const [levels, setLevels] = useState<Level[]>([])
  const [domains, setDomains] = useState<DomainRow[]>([])
  const [name, setName] = useState('')
  const [rate, setRate] = useState('20')
  const [rate2, setRate2] = useState('5')
  const [sort, setSort] = useState('0')
  const [assignUser, setAssignUser] = useState('')
  const [assignLevel, setAssignLevel] = useState('')
  const [msg, setMsg] = useState('')

  const load = useCallback(async () => {
    try {
      const [l, d] = await Promise.all([
        api.get('/api/user/agent/levels'),
        api.get('/api/user/agent/domains'),
      ])
      setLevels((l.data?.data as Level[]) || [])
      setDomains((d.data?.data as DomainRow[]) || [])
    } catch {
      setMsg('加载失败')
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const addLevel = async () => {
    setMsg('')
    try {
      const res = await api.post('/api/user/agent/levels', {
        name,
        rate_percent: Number(rate),
        rate2_percent: Number(rate2),
        sort_order: Number(sort),
      })
      if (res.data?.success) {
        setName('')
        void load()
      } else {
        setMsg(res.data?.message || '新增失败')
      }
    } catch {
      setMsg('新增失败')
    }
  }

  const delLevel = async (id: number) => {
    try {
      await api.delete(`/api/user/agent/levels/${id}`)
      void load()
    } catch {
      setMsg('删除失败')
    }
  }

  const assign = async () => {
    setMsg('')
    try {
      const res = await api.post('/api/user/agent/assign', {
        user_id: Number(assignUser),
        level_id: Number(assignLevel),
      })
      if (res.data?.success) {
        setMsg('已分配等级（该用户即成为代理）')
      } else {
        setMsg(res.data?.message || '分配失败')
      }
    } catch {
      setMsg('分配失败')
    }
  }

  const toggleDomain = async (d: DomainRow) => {
    try {
      await api.post(`/api/user/agent/domains/${d.id}/status`, {
        status: d.status === 1 ? 0 : 1,
      })
      void load()
    } catch {
      setMsg('操作失败')
    }
  }

  const setBudget = async (d: DomainRow) => {
    const raw = window.prompt('设置测试额度预算', String(d.test_quota_budget ?? 0))
    if (raw === null) return
    const budget = Number(raw)
    if (!Number.isFinite(budget) || budget < 0) return
    try {
      await api.post(`/api/user/agent/domains/${d.id}/budget`, { budget })
      void load()
    } catch {
      setMsg('操作失败')
    }
  }

  return (
    <div className='mx-auto w-full max-w-5xl space-y-4 p-4'>
      <h1 className='text-lg font-semibold'>代理管理</h1>
      {msg ? <div className='text-destructive text-xs'>{msg}</div> : null}

      <Card>
        <CardContent className='space-y-3 p-3'>
          <div className='text-sm font-semibold'>代理等级</div>
          <div className='flex flex-wrap items-end gap-2'>
            <Input placeholder='等级名' value={name} onChange={(e) => setName(e.target.value)} className='w-40' />
            <Input placeholder='一级比例%' value={rate} onChange={(e) => setRate(e.target.value)} className='w-24' />
            <Input placeholder='二级比例%' value={rate2} onChange={(e) => setRate2(e.target.value)} className='w-24' />
            <Input placeholder='排序' value={sort} onChange={(e) => setSort(e.target.value)} className='w-20' />
            <Button size='sm' onClick={addLevel}>新增等级</Button>
          </div>
          <table className='w-full text-xs'>
            <thead>
              <tr className='text-muted-foreground text-left'>
                <th className='py-1 pr-2'>等级</th>
                <th className='py-1 pr-2'>一级%</th>
                <th className='py-1 pr-2'>二级%</th>
                <th className='py-1 pr-2'>操作</th>
              </tr>
            </thead>
            <tbody>
              {levels.map((l) => (
                <tr key={l.id} className='border-t'>
                  <td className='py-1 pr-2'>{l.name}</td>
                  <td className='py-1 pr-2 tabular-nums'>{l.rate_percent}</td>
                  <td className='py-1 pr-2 tabular-nums'>{l.rate2_percent}</td>
                  <td className='py-1 pr-2'>
                    <Button size='sm' variant='outline' onClick={() => delLevel(l.id)}>删除</Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          <div className='flex flex-wrap items-end gap-2 border-t pt-2'>
            <Input placeholder='用户ID' value={assignUser} onChange={(e) => setAssignUser(e.target.value)} className='w-28' />
            <Input placeholder='等级ID' value={assignLevel} onChange={(e) => setAssignLevel(e.target.value)} className='w-28' />
            <Button size='sm' onClick={assign}>分配等级</Button>
          </div>
        </CardContent>
      </Card>

      <Card>
        <CardContent className='space-y-2 p-3'>
          <div className='text-sm font-semibold'>代理域名</div>
          <table className='w-full text-xs'>
            <thead>
              <tr className='text-muted-foreground text-left'>
                <th className='py-1 pr-2'>域名</th>
                <th className='py-1 pr-2'>代理用户ID</th>
                <th className='py-1 pr-2'>站名</th>
                <th className='py-1 pr-2'>测试预算/已用</th>
                <th className='py-1 pr-2'>状态</th>
                <th className='py-1 pr-2'>操作</th>
              </tr>
            </thead>
            <tbody>
              {domains.map((d) => (
                <tr key={d.id} className='border-t'>
                  <td className='py-1 pr-2'>{d.domain}</td>
                  <td className='py-1 pr-2 tabular-nums'>{d.agent_user_id}</td>
                  <td className='py-1 pr-2'>{d.system_name}</td>
                  <td className='py-1 pr-2 tabular-nums'>{d.test_quota_budget}/{d.test_quota_used}</td>
                  <td className='py-1 pr-2'>{d.status === 1 ? '启用' : '停用'}</td>
                  <td className='py-1 pr-2'>
                    <div className='flex gap-1'>
                      <Button size='sm' variant='outline' onClick={() => setBudget(d)}>预算</Button>
                      <Button size='sm' variant='outline' onClick={() => toggleDomain(d)}>
                        {d.status === 1 ? '停用' : '启用'}
                      </Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </CardContent>
      </Card>
    </div>
  )
}
