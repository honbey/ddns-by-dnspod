import { type JSX } from 'react'
import { Outlet } from '@tanstack/react-router'
import { Separator } from '@/components/ui/separator'
import { Header } from '@/components/layout/header'
import { Main } from '@/components/layout/main'
import { PageHeading } from '@/components/layout/page-heading'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'
import { SidebarNav } from './sidebar-nav'

export type SettingsNavItem = {
  title: string
  href: string
  icon: JSX.Element
}

type SettingsShellProps = {
  title: string
  subtitle: string
  items: SettingsNavItem[]
}

/**
 * The personal-settings frame: a heading, a section nav on the left and the
 * routed page on the right. Deployment settings are ordinary pages now, so the
 * heading reuses PageHeading with every other page.
 */
export function SettingsShell({ title, subtitle, items }: SettingsShellProps) {
  return (
    <>
      <Header>
        <Search className='me-auto' />
        <ThemeSwitch />
        <ProfileDropdown />
      </Header>

      <Main fixed>
        <PageHeading title={title} subtitle={subtitle} />
        <Separator className='my-4 lg:my-6' />
        <div className='flex flex-1 flex-col space-y-2 overflow-hidden md:space-y-2 lg:flex-row lg:space-y-0 lg:space-x-12'>
          <aside className='top-0 lg:sticky lg:w-64'>
            <SidebarNav items={items} />
          </aside>
          <div className='flex w-full overflow-y-hidden p-1'>
            <Outlet />
          </div>
        </div>
      </Main>
    </>
  )
}
