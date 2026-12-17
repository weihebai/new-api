import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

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
import { formatNumber } from '@/lib/format'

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
  session_origin_approved: boolean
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

type WithdrawRow = {
  id: number
  user_id: number
  amount_quota: number
  fee_percent: number | null
  fee_quota: number | null
  payout_quota: number | null
  qr_image: string
  status: 'pending' | 'paid' | 'rejected'
  admin_remark: string
  payout_proof: string
  created_at: number
}

export function AgentAdmin() {
  const { t } = useTranslation()
  const withdrawalStatuses = {
    pending: { variant: 'destructive', label: t('Pending payout') },
    paid: { variant: 'secondary', label: t('Paid') },
    rejected: { variant: 'outline', label: t('Rejected') },
  } as const
  const [levels, setLevels] = useState<Level[]>([])
  const [domains, setDomains] = useState<DomainRow[]>([])
  const [agents, setAgents] = useState<AgentRow[]>([])
  const [withdraws, setWithdraws] = useState<WithdrawRow[]>([])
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
      const [l, d, a, w] = await Promise.all([
        api.get('/api/user/agent/levels'),
        api.get('/api/user/agent/domains'),
        api.get('/api/user/agent/agents'),
        api.get('/api/user/agent/withdraw/requests'),
      ])
      setLevels((l.data?.data as Level[]) || [])
      setDomains((d.data?.data as DomainRow[]) || [])
      setAgents((a.data?.data as AgentRow[]) || [])
      setWithdraws((w.data?.data?.items as WithdrawRow[]) || [])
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
        void load()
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
      const { data } = await api.post(`/api/user/agent/domains/${d.id}/budget`, { budget })
      if (!data.success) setMsg(data.message)
      void load()
    } catch {
      setMsg('操作失败')
    }
  }

  const approveDomainSession = async (d: DomainRow) => {
    if (!window.confirm(`确认已核实 ${d.domain} 的归属，并已为该域名配置 HTTPS？`)) return
    try {
      const { data } = await api.post(`/api/user/agent/domains/${d.id}/session-approval`, {
        domain: d.domain,
      })
      if (!data.success) {
        setMsg(data.message)
        return
      }
      setMsg('已确认分站登录域名')
      void load()
    } catch {
      setMsg('确认域名失败')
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

  const payWithdraw = async (w: WithdrawRow) => {
    const proof = window.prompt('打款凭证（可留空）', '')
    if (proof === null) return
    try {
      const { data } = await api.post(`/api/user/agent/withdraws/${w.id}/pay`, { payout_proof: proof })
      if (!data.success) setMsg(data.message)
      void load()
    } catch {
      setMsg('操作失败')
    }
  }

  const rejectWithdraw = async (w: WithdrawRow) => {
    const remark = window.prompt('驳回原因', '')
    if (remark === null) return
    try {
      const { data } = await api.post(`/api/user/agent/withdraws/${w.id}/reject`, { admin_remark: remark })
      if (!data.success) setMsg(data.message)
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
    <SectionPageLayout>
      <SectionPageLayout.Title>代理管理</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='flex flex-col gap-4'>
          {msg ? <div className='text-xs text-amber-600'>{msg}</div> : null}

          <Card>
            <CardContent className='space-y-3 p-4'>
              <div className='text-sm font-semibold'>代理等级</div>
              <div className='flex flex-wrap items-end gap-2'>
                <Input placeholder='等级名' value={name} onChange={(e) => setName(e.target.value)} className='w-40' />
                <Input placeholder='一级比例%' value={rate} onChange={(e) => setRate(e.target.value)} className='w-24' />
                <Input placeholder='二级比例%' value={rate2} onChange={(e) => setRate2(e.target.value)} className='w-24' />
                <Input placeholder='排序' value={sort} onChange={(e) => setSort(e.target.value)} className='w-20' />
                <Button size='sm' onClick={addLevel}>新增等级</Button>
              </div>
              <div className='rounded-md border'>
                <Table>
                  <TableHeader>
                    <TableRow className='bg-muted/40 hover:bg-muted/40'>
                      <TableHead className='h-9 px-4 text-xs'>等级</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>一级比例</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>二级比例</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>排序</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>操作</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {levels.map((l) => (
                      <TableRow key={l.id}>
                        <TableCell className='px-4 py-3 text-sm'>{l.name}</TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>{l.rate_percent}%</TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>{l.rate2_percent}%</TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>{l.sort_order}</TableCell>
                        <TableCell className='px-4 py-3 text-sm'>
                          <Button size='sm' variant='outline' onClick={() => delLevel(l.id)}>删除</Button>
                        </TableCell>
                      </TableRow>
                    ))}
                    {levels.length === 0 ? (
                      <TableRow>
                        <TableCell className='text-muted-foreground px-4 py-6 text-center text-sm' colSpan={5}>
                          暂无等级
                        </TableCell>
                      </TableRow>
                    ) : null}
                  </TableBody>
                </Table>
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardContent className='space-y-3 p-4'>
              <div className='text-sm font-semibold'>分配代理</div>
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
                <div className='flex items-center gap-2 text-xs'>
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
                      className='hover:bg-muted block w-full px-4 py-2 text-left text-sm'
                    >
                      {u.username}（ID {u.id}）{u.email ? ` · ${u.email}` : ''}
                    </button>
                  ))}
                </div>
              ) : null}
            </CardContent>
          </Card>

          <Card>
            <CardContent className='space-y-3 p-4'>
              <div className='text-sm font-semibold'>代理域名</div>
              <div className='rounded-md border'>
                <Table>
                  <TableHeader>
                    <TableRow className='bg-muted/40 hover:bg-muted/40'>
                      <TableHead className='h-9 px-4 text-xs'>域名</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>代理用户</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>站名</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>测试预算/已用</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>状态</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>操作</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {domains.map((d) => (
                      <TableRow key={d.id}>
                        <TableCell className='px-4 py-3 text-sm'>{d.domain}</TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>{d.agent_user_id}</TableCell>
                        <TableCell className='px-4 py-3 text-sm'>{d.system_name || '-'}</TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>
                          {d.test_quota_budget}/{d.test_quota_used}
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm'>
                          <Badge variant={d.status === 1 ? 'secondary' : 'outline'}>
                            {d.status !== 1 && '停用'}
                            {d.status === 1 &&
                              (d.session_origin_approved ? '登录已确认' : '登录待确认')}
                          </Badge>
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm'>
                          <div className='flex gap-2'>
                            <Button size='sm' variant='outline' onClick={() => setBudget(d)}>预算</Button>
                            {d.status === 1 && !d.session_origin_approved && (
                              <Button size='sm' variant='outline' onClick={() => approveDomainSession(d)}>
                                确认登录域名
                              </Button>
                            )}
                            <Button size='sm' variant='outline' onClick={() => toggleDomain(d)}>
                              {d.status === 1 ? '停用' : '启用'}
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    ))}
                    {domains.length === 0 ? (
                      <TableRow>
                        <TableCell className='text-muted-foreground px-4 py-6 text-center text-sm' colSpan={6}>
                          暂无代理域名
                        </TableCell>
                      </TableRow>
                    ) : null}
                  </TableBody>
                </Table>
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardContent className='space-y-3 p-4'>
              <div className='text-sm font-semibold'>提现审核</div>
              <div className='rounded-md border'>
                <Table>
                  <TableHeader>
                    <TableRow className='bg-muted/40 hover:bg-muted/40'>
                      <TableHead className='h-9 px-4 text-xs'>申请时间</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>用户ID</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>提现额度</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>{t('Fee')}</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>应打款</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>收款码</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>状态</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>备注</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>操作</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {withdraws.map((w) => (
                      <TableRow key={w.id}>
                        <TableCell className='px-4 py-3 text-sm'>
                          {new Date(w.created_at * 1000).toLocaleString()}
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>{w.user_id}</TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>{formatNumber(w.amount_quota)}</TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>
                          {w.fee_percent != null && w.fee_quota != null
                            ? `${formatNumber(w.fee_quota)} (${w.fee_percent}%)`
                            : '-'}
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>
                          {formatNumber(w.payout_quota)}
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm'>
                          {w.qr_image ? (
                            <a href={w.qr_image} target='_blank' rel='noreferrer'>
                              <img src={w.qr_image} alt='收款码' className='h-12 w-12 rounded border object-contain' />
                            </a>
                          ) : (
                            '-'
                          )}
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm'>
                          <Badge variant={withdrawalStatuses[w.status].variant}>
                            {withdrawalStatuses[w.status].label}
                          </Badge>
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm'>{w.admin_remark || '-'}</TableCell>
                        <TableCell className='px-4 py-3 text-sm'>
                          {w.status === 'pending' ? (
                            <div className='flex gap-2'>
                              <Button size='sm' onClick={() => payWithdraw(w)}>已打款</Button>
                              <Button size='sm' variant='outline' onClick={() => rejectWithdraw(w)}>驳回</Button>
                            </div>
                          ) : (
                            '-'
                          )}
                        </TableCell>
                      </TableRow>
                    ))}
                    {withdraws.length === 0 ? (
                      <TableRow>
                        <TableCell className='text-muted-foreground px-4 py-6 text-center text-sm' colSpan={9}>
                          暂无提现申请
                        </TableCell>
                      </TableRow>
                    ) : null}
                  </TableBody>
                </Table>
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardContent className='space-y-3 p-4'>
              <div className='text-sm font-semibold'>代理列表（{agents.length}）</div>
              <div className='rounded-md border'>
                <Table>
                  <TableHeader>
                    <TableRow className='bg-muted/40 hover:bg-muted/40'>
                      <TableHead className='h-9 px-4 text-xs'>用户</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>等级</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>一级比例</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>二级比例</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>回馈比例</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>绑定域名</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>累计返利</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>邀请数</TableHead>
                      <TableHead className='h-9 px-4 text-xs'>操作</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {agents.map((a) => (
                      <TableRow key={a.user_id}>
                        <TableCell className='px-4 py-3 text-sm'>
                          {a.username}
                          <span className='text-muted-foreground'> #{a.user_id}</span>
                        </TableCell>
                        <TableCell className='px-4 py-3 text-sm'>{a.level_name || '-'}</TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>{a.rate_percent}%</TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>{a.rate2_percent}%</TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>{a.share_to_invitee_percent}%</TableCell>
                        <TableCell className='px-4 py-3 text-sm'>{a.domain || '-'}</TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>{a.aff_history_quota}</TableCell>
                        <TableCell className='px-4 py-3 text-sm tabular-nums'>{a.aff_count}</TableCell>
                        <TableCell className='px-4 py-3 text-sm'>
                          <Button size='sm' variant='outline' onClick={() => revoke(a)}>取消代理</Button>
                        </TableCell>
                      </TableRow>
                    ))}
                    {agents.length === 0 ? (
                      <TableRow>
                        <TableCell className='text-muted-foreground px-4 py-6 text-center text-sm' colSpan={9}>
                          暂无代理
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
