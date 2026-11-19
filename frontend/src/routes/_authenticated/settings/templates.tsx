import { createFileRoute, redirect } from '@tanstack/react-router'

// Templates moved into the Notifications page's second tab.
export const Route = createFileRoute('/_authenticated/settings/templates')({
  beforeLoad: () => {
    throw redirect({ to: '/settings/notifications', hash: 'templates' })
  },
})
