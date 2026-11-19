import {
  BellRing,
  History,
  KeyRound,
  LayoutDashboard,
  ListChecks,
  Network,
  Settings2,
} from 'lucide-react'
import { AccountIcon, CertificateIcon, DomainIcon } from '@/components/icons/nav-icons'
import { type SidebarData } from '../types'

/**
 * What is reachable from the sidebar.
 *
 * The first group is the work itself. The second is credentials and API
 * access. The third is a single collapsible "Settings" menu for deployment
 * configuration - notifications and detection sources - which is global and
 * therefore not part of personal settings. Personal settings are not here:
 * the footer user and the profile menu already lead to them.
 *
 * The titles are message keys, not text - see `NavGroup` for why the
 * translation has to happen at render.
 */
export const sidebarData: SidebarData = {
  navGroups: [
    {
      items: [
        {
          titleKey: 'nav.dashboard',
          url: '/',
          icon: LayoutDashboard,
        },
        {
          titleKey: 'nav.domains',
          url: '/domains',
          icon: DomainIcon,
        },
        {
          titleKey: 'nav.tasks',
          url: '/tasks',
          icon: ListChecks,
        },
        {
          titleKey: 'nav.certificates',
          url: '/certificates',
          icon: CertificateIcon,
        },
        {
          titleKey: 'nav.history',
          url: '/history',
          icon: History,
        },
      ],
    },
    {
      items: [
        {
          titleKey: 'nav.accounts',
          url: '/accounts',
          icon: AccountIcon,
        },
        {
          titleKey: 'nav.apiKeys',
          url: '/api-keys',
          icon: KeyRound,
        },
      ],
    },
    {
      items: [
        {
          titleKey: 'nav.settingsGroup',
          icon: Settings2,
          items: [
            {
              titleKey: 'nav.notifications',
              url: '/settings/notifications',
              icon: BellRing,
            },
            {
              titleKey: 'nav.ipPool',
              url: '/settings/ip-pool',
              icon: Network,
            },
          ],
        },
      ],
    },
  ],
}
