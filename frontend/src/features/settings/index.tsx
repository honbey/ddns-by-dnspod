import { useTranslation } from 'react-i18next'
import { Palette, UserCog } from 'lucide-react'
import { SettingsShell, type SettingsNavItem } from './components/settings-shell'

/** Personal preferences: the identity the provider gave you, and how it looks. */
export function Settings() {
  const { t } = useTranslation()
  const items: SettingsNavItem[] = [
    {
      title: t('nav.profile'),
      href: '/me/profile',
      icon: <UserCog aria-hidden='true' size={18} />,
    },
    {
      title: t('nav.appearance'),
      href: '/me/appearance',
      icon: <Palette aria-hidden='true' size={18} />,
    },
  ]

  return <SettingsShell title={t('nav.settings')} subtitle={t('settings.subtitle')} items={items} />
}
