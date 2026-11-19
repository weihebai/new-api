import { createFileRoute } from '@tanstack/react-router'

import { ChannelProfit } from '@/features/channel-profit'

export const Route = createFileRoute('/_authenticated/channel-profit/')({
  component: ChannelProfit,
})
