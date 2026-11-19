import { createFileRoute } from '@tanstack/react-router'

import { AgentCenter } from '@/features/agent-center'

export const Route = createFileRoute('/_authenticated/agent-center/')({
  component: AgentCenter,
})
