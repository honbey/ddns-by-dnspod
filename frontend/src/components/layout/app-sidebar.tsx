import { Fragment } from 'react'
import { useAuthStore } from '@/stores/auth-store'
import { displayName } from '@/lib/auth'
import { useLayout } from '@/context/layout-provider'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarRail,
} from '@/components/ui/sidebar'
import { Separator } from '@/components/ui/separator'
import { AppBrand } from './app-brand'
import { sidebarData } from './data/sidebar-data'
import { NavGroup } from './nav-group'
import { NavUser } from './nav-user'

export function AppSidebar() {
  const { collapsible, variant } = useLayout()
  const user = useAuthStore((state) => state.auth.user)

  return (
    <Sidebar collapsible={collapsible} variant={variant}>
      <SidebarHeader>
        <AppBrand />
      </SidebarHeader>
      <SidebarContent className='gap-1'>
        {sidebarData.navGroups.map((group, index) => (
          <Fragment key={group.titleKey ?? group.items[0]?.titleKey ?? 'group'}>
            {index > 0 ? (
              // Same horizontal inset as SidebarGroup's p-2, so the line spans
              // exactly the width of the menu buttons' rounded highlight.
              <div className='px-2'>
                <Separator className='my-1 bg-sidebar-border' />
              </div>
            ) : null}
            <NavGroup {...group} />
          </Fragment>
        ))}
      </SidebarContent>
      <SidebarFooter>
        <NavUser
          user={{
            name: displayName(user),
            email: user?.profile.email ?? '',
          }}
        />
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  )
}
