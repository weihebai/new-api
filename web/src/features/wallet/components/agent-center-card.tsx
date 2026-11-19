import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { api } from '@/lib/api'
import { formatQuota } from '@/lib/format'

import type { UserWalletData } from '../types'

type AgentDomain = {
  id: number
  domain: string
  system_name: string
  logo: string
  footer: string
  home_content: string
  test_quota_budget: number
  test_quota_used: number
  test_quota_remaining: number
  status: number
}

type AgentSelf = {
  is_agent: boolean
  rate_percent: number
  level_id: number
  level_name: string
  share_to_invitee_percent: number
  domain: AgentDomain | null
}

type RebateRecord = {
  invitee_id: number
  invitee_name: string
  base_quota: number
  rate_percent: number
  rebate_quota: number
  invitee_rebate_quota: number
  created_at: number
}

type AgentAffiliates = {
  summary: {
    invitee_count: number
    total_rebate_quota: number
    total_invitee_rebate_quota: number
  }
  items: RebateRecord[]
}

interface AgentCenterCardProps {
  user: UserWalletData | null
  affiliateLink: string
  onTransfer: () => void
}

export function AgentCenterCard({
  user,
  affiliateLink,
  onTransfer,
}: AgentCenterCardProps) {
  const { t } = useTranslation()
  const [info, setInfo] = useState<AgentSelf | null>(null)
  const [affiliates, setAffiliates] = useState<AgentAffiliates | null>(null)
  const [loading, setLoading] = useState(true)
  const [saving, setSaving] = useState(false)
  const [message, setMessage] = useState('')

  const [domain, setDomain] = useState('')
  const [systemName, setSystemName] = useState('')
  const [logo, setLogo] = useState('')
  const [footer, setFooter] = useState('')
  const [homeContent, setHomeContent] = useState('')
  const [share, setShare] = useState('0')
  const [grantUser, setGrantUser] = useState('')
  const [grantQuota, setGrantQuota] = useState('')
  const [withdrawAmount, setWithdrawAmount] = useState('')
  const [withdrawQr, setWithdrawQr] = useState('')
  const [withdraws, setWithdraws] = useState<any[]>([])
  const [withdrawMeta, setWithdrawMeta] = useState<{
    min_quota?: number
    fee_percent?: number
    can_withdraw_today?: boolean
  }>({})

  const load = useCallback(async () => {
    setLoading(true)
    try {
      const [selfRes, affRes, wdRes] = await Promise.all([
        api.get('/api/user/agent'),
        api.get('/api/user/agent/affiliates'),
        api.get('/api/user/agent/withdraws'),
      ])
      setWithdraws((wdRes.data?.data?.items as any[]) || [])
      setWithdrawMeta({
        min_quota: wdRes.data?.data?.min_quota,
        fee_percent: wdRes.data?.data?.fee_percent,
        can_withdraw_today: wdRes.data?.data?.can_withdraw_today,
      })
      const self = selfRes.data?.data as AgentSelf
      setInfo(self)
      if (self?.domain) {
        setDomain(self.domain.domain || '')
        setSystemName(self.domain.system_name || '')
        setLogo(self.domain.logo || '')
        setFooter(self.domain.footer || '')
        setHomeContent(self.domain.home_content || '')
      }
      setShare(String(self?.share_to_invitee_percent ?? 0))
      setAffiliates(affRes.data?.data as AgentAffiliates)
    } catch {
      setMessage(t('Failed to load agent info'))
    } finally {
      setLoading(false)
    }
  }, [t])

  useEffect(() => {
    void load()
  }, [load])

  const saveDomain = async () => {
    setSaving(true)
    setMessage('')
    try {
      const res = await api.post('/api/user/agent/domain', {
        domain,
        system_name: systemName,
        logo,
        footer,
        home_content: homeContent,
      })
      if (res.data?.success) {
        setMessage(t('Saved'))
        void load()
      } else {
        setMessage(res.data?.message || t('Save failed'))
      }
    } catch {
      setMessage(t('Save failed'))
    } finally {
      setSaving(false)
    }
  }

  const saveShare = async () => {
    setSaving(true)
    setMessage('')
    try {
      const res = await api.post('/api/user/agent/share', {
        share_to_invitee_percent: Number(share),
      })
      if (res.data?.success) {
        setMessage(t('Saved'))
        void load()
      } else {
        setMessage(res.data?.message || t('Save failed'))
      }
    } catch {
      setMessage(t('Save failed'))
    } finally {
      setSaving(false)
    }
  }

  const grant = async () => {
    setSaving(true)
    setMessage('')
    try {
      const res = await api.post('/api/user/agent/grant_test_quota', {
        username: grantUser,
        quota: Number(grantQuota),
      })
      if (res.data?.success) {
        setMessage('已发放')
        setGrantQuota('')
        void load()
      } else {
        setMessage(res.data?.message || '发放失败')
      }
    } catch {
      setMessage('发放失败')
    } finally {
      setSaving(false)
    }
  }

  const pickQr = (file: File | null) => {
    if (!file) return
    if (!file.type.startsWith('image/')) {
      setMessage('请选择图片文件')
      return
    }
    if (file.size > 2 * 1024 * 1024) {
      setMessage('二维码图片不能超过 2MB')
      return
    }
    const reader = new FileReader()
    reader.onload = () => setWithdrawQr(String(reader.result || ''))
    reader.readAsDataURL(file)
  }

  const submitWithdraw = async () => {
    setSaving(true)
    setMessage('')
    try {
      const res = await api.post('/api/user/agent/withdraw', {
        amount_quota: Number(withdrawAmount),
        qr_image: withdrawQr,
      })
      if (res.data?.success) {
        setMessage('提现申请已提交，等待管理员打款')
        setWithdrawAmount('')
        setWithdrawQr('')
        void load()
      } else {
        setMessage(res.data?.message || '提交失败')
      }
    } catch (e: any) {
      setMessage(e?.response?.data?.message || '提交失败')
    } finally {
      setSaving(false)
    }
  }

  return (
    <Card data-card-hover='false' className='bg-muted/20 py-0'>
      <CardContent className='space-y-4 p-3 sm:p-4'>
        <div className='flex flex-wrap items-center justify-between gap-2'>
          <div>
            <h3 className='text-sm font-semibold'>代理中心</h3>
            <p className='text-muted-foreground text-xs'>
              等级：{info?.level_name || '—'}　返利比例：
              {info?.rate_percent ?? user?.aff_rebate_rate_percent ?? 0}%
              {info?.domain?.domain
                ? `　绑定域名：${info.domain.domain}`
                : '　未绑定域名'}
            </p>
          </div>
          <Button variant='outline' size='sm' onClick={onTransfer}>
            转余额
          </Button>
        </div>

        <div className='grid gap-1.5 text-center sm:grid-cols-3'>
          <div>
            <div className='text-muted-foreground text-[10px] uppercase'>
              可提返利
            </div>
            <div className='text-sm font-semibold'>
              {formatQuota(user?.aff_quota ?? 0)}
            </div>
          </div>
          <div>
            <div className='text-muted-foreground text-[10px] uppercase'>
              累计返利
            </div>
            <div className='text-sm font-semibold'>
              {formatQuota(user?.aff_history_quota ?? 0)}
            </div>
          </div>
          <div>
            <div className='text-muted-foreground text-[10px] uppercase'>
              邀请人数
            </div>
            <div className='text-sm font-semibold'>
              {affiliates?.summary?.invitee_count ?? user?.aff_count ?? 0}
            </div>
          </div>
        </div>

        <div className='space-y-2 rounded-lg border p-3'>
          <div className='text-xs font-semibold'>绑定专属域名与品牌</div>
          <Input
            placeholder='域名，如 api.example.com'
            value={domain}
            onChange={(e) => setDomain(e.target.value)}
          />
          <div className='grid gap-2 sm:grid-cols-2'>
            <Input
              placeholder='站名'
              value={systemName}
              onChange={(e) => setSystemName(e.target.value)}
            />
            <Input
              placeholder='Logo 图片 URL'
              value={logo}
              onChange={(e) => setLogo(e.target.value)}
            />
          </div>
          <Input
            placeholder='页脚文字'
            value={footer}
            onChange={(e) => setFooter(e.target.value)}
          />
          <Input
            placeholder='首页内容（支持 Markdown，可留空）'
            value={homeContent}
            onChange={(e) => setHomeContent(e.target.value)}
          />
          <Button size='sm' disabled={saving} onClick={saveDomain}>
            保存域名与品牌
          </Button>
        </div>

        <div className='space-y-2 rounded-lg border p-3'>
          <div className='text-xs font-semibold'>
            回馈被邀请人比例（占我返利的 0–50%）
          </div>
          <div className='flex items-center gap-2'>
            <Input
              type='number'
              min={0}
              max={50}
              value={share}
              onChange={(e) => setShare(e.target.value)}
              className='w-32'
            />
            <Button size='sm' disabled={saving} onClick={saveShare}>
              保存回馈比例
            </Button>
          </div>
          {message ? (
            <div className='text-muted-foreground text-xs'>{message}</div>
          ) : null}
        </div>

        <div className='space-y-2 rounded-lg border p-3'>
          <div className='text-xs font-semibold'>
            发放测试额度（剩余 {info?.domain?.test_quota_remaining ?? 0}）
          </div>
          <div className='flex items-center gap-2'>
            <Input
              placeholder='用户名'
              value={grantUser}
              onChange={(e) => setGrantUser(e.target.value)}
              className='w-40'
            />
            <Input
              type='number'
              min={0}
              placeholder='额度'
              value={grantQuota}
              onChange={(e) => setGrantQuota(e.target.value)}
              className='w-28'
            />
            <Button size='sm' disabled={saving || !info?.domain} onClick={grant}>
              发放
            </Button>
          </div>
          {!info?.domain ? (
            <div className='text-muted-foreground text-xs'>请先绑定域名后再发放测试额度</div>
          ) : null}
        </div>

        <div className='space-y-2 rounded-lg border p-3'>
          <div className='flex items-center justify-between'>
            <div className='text-xs font-semibold'>返利提现</div>
            <div className='text-muted-foreground text-[11px]'>
              {withdrawMeta.can_withdraw_today ? '今日可提现' : '今日已提交过'}
              {withdrawMeta.min_quota ? `　最低 ${withdrawMeta.min_quota}` : ''}
              {withdrawMeta.fee_percent ? `　手续费 ${withdrawMeta.fee_percent}%` : ''}
            </div>
          </div>
          <div className='flex flex-wrap items-center gap-2'>
            <Input
              type='number'
              min={0}
              placeholder='提现额度'
              value={withdrawAmount}
              onChange={(e) => setWithdrawAmount(e.target.value)}
              className='w-32'
            />
            <input
              type='file'
              accept='image/*'
              onChange={(e) => pickQr(e.target.files?.[0] || null)}
              className='text-xs'
            />
            <Button
              size='sm'
              disabled={saving || !withdrawMeta.can_withdraw_today || !withdrawQr}
              onClick={submitWithdraw}
            >
              提交提现
            </Button>
          </div>
          {withdrawQr ? (
            <img src={withdrawQr} alt='收款码' className='h-24 w-24 rounded border object-contain' />
          ) : (
            <div className='text-muted-foreground text-[11px]'>请上传收款二维码（每次提现单独上传）</div>
          )}
          {withdraws.length > 0 ? (
            <div className='overflow-x-auto'>
              <table className='w-full text-xs'>
                <thead>
                  <tr className='text-muted-foreground text-left'>
                    <th className='py-1 pr-2'>时间</th>
                    <th className='py-1 pr-2'>额度</th>
                    <th className='py-1 pr-2'>状态</th>
                    <th className='py-1 pr-2'>备注</th>
                  </tr>
                </thead>
                <tbody>
                  {withdraws.map((w) => (
                    <tr key={w.id} className='border-t'>
                      <td className='py-1 pr-2'>
                        {new Date(w.created_at * 1000).toLocaleString()}
                      </td>
                      <td className='py-1 pr-2 tabular-nums'>{formatQuota(w.amount_quota)}</td>
                      <td className='py-1 pr-2'>
                        {w.status === 'pending' ? '待打款' : w.status === 'paid' ? '已打款' : '已驳回'}
                      </td>
                      <td className='py-1 pr-2'>{w.admin_remark || '-'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : null}
        </div>

        <div className='space-y-2 rounded-lg border p-3'>
          <div className='text-xs font-semibold'>我的邀请与返利明细</div>
          {loading ? (
            <div className='text-muted-foreground text-xs'>加载中…</div>
          ) : null}
          {affiliates && affiliates.items.length === 0 ? (
            <div className='text-muted-foreground text-xs'>暂无记录</div>
          ) : null}
          {affiliates && affiliates.items.length > 0 ? (
            <div className='overflow-x-auto'>
              <table className='w-full text-xs'>
                <thead>
                  <tr className='text-muted-foreground text-left'>
                    <th className='py-1 pr-2'>被邀请人</th>
                    <th className='py-1 pr-2'>充值额度</th>
                    <th className='py-1 pr-2'>返利比例</th>
                    <th className='py-1 pr-2'>我的返利</th>
                    <th className='py-1 pr-2'>回馈对方</th>
                  </tr>
                </thead>
                <tbody>
                  {affiliates.items.map((it, idx) => (
                    <tr key={idx} className='border-t'>
                      <td className='py-1 pr-2'>
                        {it.invitee_name || `#${it.invitee_id}`}
                      </td>
                      <td className='py-1 pr-2 tabular-nums'>
                        {formatQuota(it.base_quota)}
                      </td>
                      <td className='py-1 pr-2 tabular-nums'>
                        {it.rate_percent}%
                      </td>
                      <td className='py-1 pr-2 tabular-nums'>
                        {formatQuota(it.rebate_quota)}
                      </td>
                      <td className='py-1 pr-2 tabular-nums'>
                        {formatQuota(it.invitee_rebate_quota)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : null}
        </div>

        <div className='text-muted-foreground text-[11px]'>
          推广链接：<span className='font-mono'>{affiliateLink}</span>
        </div>
      </CardContent>
    </Card>
  )
}
