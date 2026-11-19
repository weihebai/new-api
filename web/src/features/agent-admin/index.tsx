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

type UserOption = {
  id: number
  username: string
  email?: string
}

type AgentRow = {
  user_id: number
  username: string
  email: string
  level_id: number
  level_name: string
  rate_percent: number
  rate2_percent: number
  share_to_invitee_percent: number
  aff_quota: number
  aff_history_quota: number
  aff_count: number
  domain: string
}

export function AgentAdmin() {
  const [levels, setLevels] = useState<Level[]>([])
  const [domains, setDomains] = useState<DomainRow[]>([])
  const [agents, setAgents] = useState<AgentRow[]>([])
  const [name, setName] = useState('')
  const [rate, setRate] = useState('20')
  const [rate2, setRate2] = useState('5')
  const [sort, setSort] = useState('0')

  const [assignLevelId, setAssignLevelId] = useState('')
  const [userKeyword, setUserKeyword] = useState('')
  const [userResults, setUserResults] = useState<UserOption[]>([])
  const [selectedUser, setSelectedUser] = useState<UserOption | null>(null)

  const [msg, setMsg] = useState('')

  const load = useCallback(async () => {
    try {
      const [l, d, a] = await Promise.all([
        api.get('/api/user/agent/levels'),
        api.get('/api/user/agent/domains'),
        api.get('/api/user/agent/agents'),
      ])
      setLevels((l.data?.data as Level[]) || [])
      setDomains((d.data?.data as DomainRow[]) || [])
      setAgents((a.data?.data as AgentRow[]) || [])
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

  const searchUsers = async () => {
    setMsg('')
    try {
      const res = await api.get('/api/user/search', {
        params: { keyword: userKeyword, p: 1, page_size: 10 },
      })
      const items = (res.data?.data?.items as UserOption[]) || []
      setUserResults(items)
      if (items.length === 0) setMsg('未找到用户')
    } catch {
      setMsg('搜索失败')
    }
  }

  const assign = async () => {
    setMsg('')
    if (!selectedUser) {
      setMsg('请先搜索并选择一个用户')
      return
    }
    if (!assignLevelId) {
      setMsg('请选择等级')
      return
    }
    try {
      const res = await api.post('/api/user/agent/assign', {
        user_id: selectedUser.id,
        level_id: Number(assignLevelId),
      })
      if (res.data?.success) {
        setMsg(`已将用户 ${selectedUser.username} 设为代理并分配等级`)
        setSelectedUser(null)
        setUserResults([])
        setUserKeyword('')
      } else {
        setMsg(res.data?.message || '分配失败')
      }
    } catch {
      setMsg('分配失败')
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

  const revoke = async (a: AgentRow) => {
    if (!window.confirm(`确定取消代理 ${a.username} 吗？将同时停用其域名。`)) return
    try {
      await api.post(`/api/user/agent/${a.user_id}/revoke`)
      void load()
    } catch {
      setMsg('操作失败')
    }
  }

  return (
    <div className='mx-auto w-full max-w-5xl space-y-4 p-4'>
      <h1 className='text-lg font-semibold'>代理管理</h1>
      {msg ? <div className='text-xs text-amber-600'>{msg}</div> : null}

      <Card>
        <CardContent className='space-y-2 p-3'>
          <div className='text-sm font-semibold'>代理列表（{agents.length}）</div>
          <div className='overflow-x-auto'>
            <table className='w-full text-xs'>
              <thead>
                <tr className='text-muted-foreground text-left'>
                  <th className='py-1 pr-2'>用户</th>
                  <th className='py-1 pr-2'>等级</th>
                  <th className='py-1 pr-2'>一级%</th>
                  <th className='py-1 pr-2'>二级%</th>
                  <th className='py-1 pr-2'>回馈%</th>
                  <th className='py-1 pr-2'>域名</th>
                  <th className='py-1 pr-2'>累计返利</th>
                  <th className='py-1 pr-2'>邀请数</th>
                  <th className='py-1 pr-2'>操作</th>
                </tr>
              </thead>
              <tbody>
                {agents.map((a) => (
                  <tr key={a.user_id} className='border-t'>
                    <td className='py-1 pr-2'>{a.username}（#{a.user_id}）</td>
                    <td className='py-1 pr-2'>{a.level_name || '—'}</td>
                    <td className='py-1 pr-2 tabular-nums'>{a.rate_percent}</td>
                    <td className='py-1 pr-2 tabular-nums'>{a.rate2_percent}</td>
                    <td className='py-1 pr-2 tabular-nums'>{a.share_to_invitee_percent}</td>
                    <td className='py-1 pr-2'>{a.domain || '—'}</td>
                    <td className='py-1 pr-2 tabular-nums'>{a.aff_history_quota}</td>
                    <td className='py-1 pr-2 tabular-nums'>{a.aff_count}</td>
                    <td className='py-1 pr-2'>
                      <Button size='sm' variant='outline' onClick={() => revoke(a)}>取消代理</Button>
                    </td>
                  </tr>
                ))}
                {agents.length === 0 ? (
                  <tr>
                    <td className='text-muted-foreground py-1' colSpan={9}>暂无代理</td>
                  </tr>
                ) : null}
              </tbody>
            </table>
          </div>
        </CardContent>
      </Card>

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

          <div className='space-y-2 border-t pt-2'>
            <div className='text-xs font-semibold'>给用户分配等级（分配即成为代理）</div>
            <div className='flex flex-wrap items-end gap-2'>
              <Input
                placeholder='搜索用户名/邮箱'
                value={userKeyword}
                onChange={(e) => setUserKeyword(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter') void searchUsers()
                }}
                className='w-56'
              />
              <Button size='sm' variant='outline' onClick={searchUsers}>搜索</Button>
              <select
                value={assignLevelId}
                onChange={(e) => setAssignLevelId(e.target.value)}
                className='h-9 rounded-md border bg-transparent px-2 text-sm'
              >
                <option value=''>选择等级</option>
                {levels.map((l) => (
                  <option key={l.id} value={String(l.id)}>
                    {l.name}（一级{l.rate_percent}% / 二级{l.rate2_percent}%）
                  </option>
                ))}
              </select>
              <Button size='sm' onClick={assign}>分配等级</Button>
            </div>
            {selectedUser ? (
              <div className='text-xs'>
                已选用户：{selectedUser.username}（ID {selectedUser.id}）
                <Button size='sm' variant='ghost' onClick={() => setSelectedUser(null)}>清除</Button>
              </div>
            ) : null}
            {userResults.length > 0 ? (
              <div className='max-h-40 overflow-y-auto rounded-md border'>
                {userResults.map((u) => (
                  <button
                    key={u.id}
                    type='button'
                    onClick={() => {
                      setSelectedUser(u)
                      setUserResults([])
                    }}
                    className='block w-full px-2 py-1 text-left text-xs hover:bg-muted'
                  >
                    {u.username}（ID {u.id}）{u.email ? ` · ${u.email}` : ''}
                  </button>
                ))}
              </div>
            ) : null}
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
