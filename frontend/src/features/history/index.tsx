import { useState } from 'react'
import { useLocation, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Header } from '@/components/layout/header'
import { TabActionsProvider } from '@/components/layout/tab-actions'
import { Main } from '@/components/layout/main'
import { PageHeading } from '@/components/layout/page-heading'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { IPHistory } from './components/ip-history'
import { TaskHistory } from './components/task-history'

const TAB_TASKS = 'tasks'
const TAB_IP = 'ip'
const TABS = [TAB_TASKS, TAB_IP] as const

/**
 * Two timelines under one heading.
 *
 * They answer different questions - what the tasks wrote to DNS, and what this
 * host's address was when they wrote it - but they are read the same way and
 * a sidebar entry each would say they are separate concerns. Tabs keep the
 * address history next to the task history without making either the parent.
 * The URL hash selects the tab, so a reload or a link lands on the same one.
 */
export function History() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  // The hash is the source of truth: a link, the back button and a click all
  // land on the same tab.
  const hash = useLocation({ select: (location) => location.hash })
  const tab = TABS.find((value) => value === hash) ?? TAB_TASKS
  // The IP tab's import button belongs in the title row, not the table toolbar.
  const [actionsSlot, setActionsSlot] = useState<HTMLDivElement | null>(null)

  const selectTab = (value: string) => {
    void navigate({ to: '/history', hash: value, replace: true })
  }

  return (
    <>
      <Header>
        <Search className='me-auto' />
        <ThemeSwitch />
        <ProfileDropdown />
      </Header>

      <Main fixed className='flex min-h-0 flex-1 flex-col gap-4'>
        <PageHeading
          title={t('nav.history')}
          subtitle={t('history.pageSubtitle')}
          actions={<div ref={(node) => setActionsSlot(node)} className='flex items-center gap-2' />}
        />

        <TabActionsProvider slot={actionsSlot}>
          <Tabs
            value={tab}
            onValueChange={selectTab}
            className='flex min-h-0 flex-1 flex-col gap-4'
          >
            <TabsList aria-label={t('history.tabsAria')}>
              <TabsTrigger value={TAB_TASKS}>{t('history.tabTasks')}</TabsTrigger>
              <TabsTrigger value={TAB_IP}>{t('history.tabIP')}</TabsTrigger>
            </TabsList>

            <TabsContent value={TAB_TASKS} className='flex min-h-0 flex-1 flex-col'>
              <TaskHistory />
            </TabsContent>
            <TabsContent value={TAB_IP} className='flex min-h-0 flex-1 flex-col'>
              <IPHistory />
            </TabsContent>
          </Tabs>
        </TabActionsProvider>
      </Main>
    </>
  )
}
