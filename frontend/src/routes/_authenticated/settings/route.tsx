import { createFileRoute, Outlet } from '@tanstack/react-router'

// Settings pages are ordinary pages now: navigation lives in the main
// sidebar's Settings submenu, not in a second column inside the page.
export const Route = createFileRoute('/_authenticated/settings')({
  component: () => <Outlet />,
})
