import { createFileRoute } from '@tanstack/react-router'
import { SettingsIPPool } from '@/features/settings/ip-pool'

export const Route = createFileRoute('/_authenticated/settings/ip-pool')({
  component: SettingsIPPool,
})
