import { createFileRoute } from '@tanstack/react-router'
import { Notifications } from '@/features/notifications'

export const Route = createFileRoute('/_authenticated/settings/notifications')({
  component: Notifications,
})
