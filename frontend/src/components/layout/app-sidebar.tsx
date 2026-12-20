import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Braces, Code2 } from 'lucide-react'
import { useAuthStore } from '@/stores/auth-store'
import { displayName } from '@/lib/auth'
import { repoUrl } from '@/lib/config'
import { useLayout } from '@/context/layout-provider'
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  SidebarRail,
} from '@/components/ui/sidebar'
import { AppBrand } from './app-brand'
import { sidebarData } from './data/sidebar-data'
import { NavGroup } from './nav-group'
import { NavUser } from './nav-user'
import { type NavGroup as NavGroupData, type NavLink } from './types'

export function AppSidebar() {
  const { t } = useTranslation()
  const { collapsible, variant } = useLayout()
  const user = useAuthStore((state) => state.auth.user)
  const repository = repoUrl()
  // The reference ships with the binary, so it is always offered; the source
  // link comes from the runtime configuration and is left out when empty. Both
  // are plain files outside the router, hence the external flag.
  const groups = useMemo<NavGroupData[]>(() => {
    const items: NavLink[] = [
      {
        titleKey: 'nav.apiDocs',
        url: '/docs/api/reference.html',
        icon: Braces,
        external: true,
      },
    ]
    if (repository) {
      items.push({
        titleKey: 'nav.repo',
        url: repository,
        icon: Code2,
        external: true,
      })
    }
    return [...sidebarData.navGroups, { titleKey: 'nav.other', items }]
  }, [repository])

  return (
    <Sidebar collapsible={collapsible} variant={variant}>
      <SidebarHeader>
        <AppBrand />
      </SidebarHeader>
      <SidebarContent className='gap-1'>
        <nav aria-label={t('ui.sidebar')} className='flex flex-col gap-1'>
          {groups.map((group) => (
            <NavGroup key={group.titleKey ?? group.items[0]?.titleKey ?? 'group'} {...group} />
          ))}
        </nav>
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
