import { BellRing, History, KeyRound, LayoutDashboard, ListChecks, Network } from 'lucide-react'
import { AccountIcon, CertificateIcon, DomainIcon } from '@/components/icons/nav-icons'
import { type SidebarData } from '../types'

/**
 * What is reachable from the sidebar.
 *
 * The first group is the work itself. The second is credentials and API
 * access. The third is deployment configuration - notifications and detection
 * sources - which is global and therefore not part of personal settings.
 * Personal settings are not here: the footer user and the profile menu already
 * lead to them.
 *
 * The groups are told apart by their labels alone; the separators the layout
 * used to draw between them are gone, because a labelled group already reads
 * as its own section.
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
      titleKey: 'nav.access',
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
      titleKey: 'nav.settingsGroup',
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
}
