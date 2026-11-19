import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { SectionPageLayout } from '@/components/layout'
import { AgentCenterCard } from '@/features/wallet/components/agent-center-card'
import type { UserWalletData } from '@/features/wallet/types'
import { useAffiliate } from '@/features/wallet/hooks'
import { getSelf } from '@/lib/api'

export function AgentCenter() {
  const { t } = useTranslation()
  const [user, setUser] = useState<UserWalletData | null>(null)
  const { affiliateLink, transferQuota } = useAffiliate()

  useEffect(() => {
    let mounted = true
    getSelf()
      .then((res) => {
        if (mounted && res.success && res.data) {
          setUser(res.data as UserWalletData)
        }
      })
      .catch(() => {})
    return () => {
      mounted = false
    }
  }, [])

  const handleTransfer = () => {
    const raw = window.prompt('转出返利到余额，请输入额度')
    if (!raw) return
    const amount = Number(raw)
    if (!Number.isFinite(amount) || amount <= 0) return
    void transferQuota(amount)
  }

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('代理中心')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        <div className='flex flex-col gap-4'>
          <AgentCenterCard
            user={user}
            affiliateLink={affiliateLink}
            onTransfer={handleTransfer}
          />
        </div>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
