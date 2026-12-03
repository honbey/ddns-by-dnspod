import { useCallback, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useLocation, useNavigate } from '@tanstack/react-router'
import { BellRing, Loader2, Send } from 'lucide-react'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'
import {
  createChannel,
  deleteChannel,
  listChannels,
  testChannel,
  type ChannelInput,
  updateChannel,
} from '@/features/notifications/api'
import { type MessageKey } from '@/i18n'
import { handleServerError } from '@/lib/handle-server-error'
import { swallowReportedError } from '@/lib/query-client'
import { BULK_ACTION_CONCURRENCY, deleteBounded, mapBounded } from '@/lib/lists'
import { useBulkProgress } from '@/lib/use-bulk-progress'
import { finishRemoval, submitAndKeepOpen } from '@/lib/dialogs'
import { type NotifyChannel } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { AddIcon } from '@/components/icons/add-icon'
import { ErrorState } from '@/components/error-state'
import { Header } from '@/components/layout/header'
import { TabActions, TabActionsProvider } from '@/components/layout/tab-actions'
import { Main } from '@/components/layout/main'
import { PageHeading } from '@/components/layout/page-heading'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { TemplatesPanel } from '@/features/templates'
import { ChannelDialog } from './components/channel-dialog'
import { type ChannelRowActions } from './components/channels-columns'
import { ChannelsTable } from './components/channels-table'
import { channelTypeLabel, parseConfig } from './components/channel-types'
import { DefaultsPanel } from './components/defaults-panel'
import { LogPanel } from './components/log-panel'

/** How many test messages may be in flight at once; each one goes out over the network. */
const TEST_CONCURRENCY = 2

/**
 * Where a change is announced.
 *
 * Nothing here is required - a deployment with no channels simply does not
 * announce anything. The test button is the only way to know a channel works
 * before it matters.
 */
export function ChannelsPanel() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const channelsQuery = useQuery({
    queryKey: ['channels'],
    queryFn: listChannels,
  })
  const channels = channelsQuery.data ?? []

  const [editing, setEditing] = useState<NotifyChannel | null>(null)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [removing, setRemoving] = useState<NotifyChannel[] | null>(null)

  const invalidate = useCallback(
    () => queryClient.invalidateQueries({ queryKey: ['channels'] }),
    [queryClient]
  )

  const { mutateAsync: save, isPending: saving } = useMutation({
    mutationFn: async ({ id, input }: { id?: number; input: ChannelInput }) =>
      id ? updateChannel(id, input) : createChannel(input),
    onSuccess: async () => {
      await invalidate()
      setDialogOpen(false)
      toast.success(t('notifications.saved'))
    },
  })

  const { mutateAsync: testAsync, isPending: testing } = useMutation({
    mutationFn: (id: number) => testChannel(id),
    onSuccess: () => toast.success(t('notifications.messageSent')),
    onError: (error) => handleServerError(error, t('notifications.nothingDelivered')),
  })

  const {
    progress: testProgress,
    start: startTest,
    tick: tickTest,
    clear: clearTest,
  } = useBulkProgress()

  const testMany = async (ids: number[]) => {
    if (ids.length === 0 || testProgress) return
    startTest(ids.length)
    try {
      await mapBounded(ids, TEST_CONCURRENCY, async (id) => {
        try {
          await testAsync(id)
        } catch (error) {
          swallowReportedError(error)
        } finally {
          tickTest()
        }
      })
      // The outcome is stored on each channel row. Read the list once after
      // the batch instead of once per channel: with "Test All" that used to
      // be twenty refetches for twenty channels.
      await invalidate()
    } finally {
      // Runs even when the refresh fails: a progress state left behind would
      // keep the button disabled until the page is reloaded.
      clearTest()
    }
  }

  const { mutateAsync: toggle } = useMutation({
    mutationFn: (channel: NotifyChannel) =>
      updateChannel(channel.id, {
        name: channel.name,
        type: channel.type,
        enabled: !channel.enabled,
        // Written back unchanged: only the flag is being changed. Parsed with
        // the tolerant reader, so a channel whose stored config is malformed can
        // still be switched off instead of failing on the way out.
        config: parseConfig(channel),
      }),
    onSuccess: async (_updated, channel) => {
      await invalidate()
      toast.success(t(channel.enabled ? 'notifications.switchedOff' : 'notifications.switchedOn'))
    },
    onError: (error) => handleServerError(error, t('notifications.switchFailed')),
  })

  const { mutateAsync: remove, isPending: removingPending } = useMutation({
    mutationFn: async (selected: NotifyChannel[]) => {
      return deleteBounded(selected, (channel) => deleteChannel(channel.id))
    },
    onSuccess: ({ deleted, failed, firstError }) => {
      if (deleted === 0 && failed === 0) return
      if (failed === 0) toast.success(t('notifications.removed'))
      else if (deleted === 0) {
        if (firstError) handleServerError(firstError, t('common.removeFailed'))
        else toast.error(t('common.removeFailed'))
      } else {
        toast.warning(t('common.removedPartial', { deleted, failed }))
        if (firstError) handleServerError(firstError, t('common.removeFailed'))
      }
    },
    onSettled: () => finishRemoval(invalidate, () => setRemoving(null)),
  })

  const actions = useMemo<ChannelRowActions>(
    () => ({
      onEdit: (channel) => {
        setEditing(channel)
        setDialogOpen(true)
      },
      // The "last test" column lives on the channel row, so read it again
      // after a single test too. The batch path invalidates at the end.
      onTest: (channel) =>
        void testAsync(channel.id)
          .then(() => invalidate())
          .catch(swallowReportedError),
      onToggle: (channel) => toggle(channel),
      onDelete: (channel) => setRemoving([channel]),
    }),
    [testAsync, toggle, invalidate]
  )

  return (
    <>
      <TabActions>
        <Button
          size='sm'
          variant='outline'
          disabled={testProgress !== null || channels.length === 0}
          onClick={() => void testMany(channels.map((channel) => channel.id))}
        >
          {testProgress || testing ? (
            <Loader2 className='size-4 animate-spin' />
          ) : (
            <Send className='size-4' />
          )}
          {testProgress
            ? t('notifications.testing', {
                done: testProgress.done,
                total: testProgress.total,
              })
            : t('notifications.testAll')}
        </Button>
        <Button
          size='sm'
          onClick={() => {
            setEditing(null)
            setDialogOpen(true)
          }}
        >
          <AddIcon icon={BellRing} plusPosition='top-left' />
          {t('notifications.add')}
        </Button>
      </TabActions>

      {channelsQuery.isError && !channelsQuery.data ? (
        <ErrorState onRetry={() => void channelsQuery.refetch()} />
      ) : (
        <ChannelsTable
          data={channels}
          loading={channelsQuery.isPending}
          actions={actions}
          onBulkTest={(selected) => void testMany(selected.map((channel) => channel.id))}
          onBulkSetEnabled={(selected, enabled) =>
            void mapBounded(
              selected.filter((channel) => channel.enabled !== enabled),
              BULK_ACTION_CONCURRENCY,
              async (channel) => {
                await toggle(channel).catch(swallowReportedError)
              }
            )
          }
          onBulkDelete={setRemoving}
        />
      )}

      <ChannelDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        channel={editing}
        saving={saving}
        onSubmit={(input) => submitAndKeepOpen(() => save({ id: editing?.id, input }))}
      />

      <ConfirmDialog
        open={removing !== null}
        onOpenChange={(open) => {
          if (!open) setRemoving(null)
        }}
        destructive
        isLoading={removingPending}
        title={
          removing?.length === 1
            ? t('common.deleteOne', { name: removing[0]?.name ?? '' })
            : t('notifications.removeMany', { count: removing?.length ?? 0 })
        }
        desc={
          removing?.length === 1
            ? t('notifications.stopOne', {
                type: channelTypeLabel(removing[0]?.type ?? ''),
              })
            : t('notifications.stopMany')
        }
        confirmText={t('common.delete')}
        handleConfirm={() => void remove(removing ?? []).catch(swallowReportedError)}
      />
    </>
  )
}

const TAB_CHANNELS = 'channels'
const TAB_TEMPLATES = 'templates'
const TAB_DEFAULTS = 'defaults'
const TAB_LOG = 'log'

const TABS = [TAB_CHANNELS, TAB_TEMPLATES, TAB_DEFAULTS, TAB_LOG] as const

// Each tab's own description is the page subtitle; the panels do not repeat it.
const SUBTITLE_KEYS: Record<(typeof TABS)[number], MessageKey> = {
  [TAB_CHANNELS]: 'notifications.subtitle',
  [TAB_TEMPLATES]: 'templates.subtitle',
  [TAB_DEFAULTS]: 'notifyDefaults.subtitle',
  [TAB_LOG]: 'notifyLog.subtitle',
}

/**
 * Notifications is one page for the whole sending path: channels (where to
 * send and how to authenticate), templates (what the message body says), the
 * defaults (what an owner without its own bindings announces through) and the
 * delivery log (what actually left). The URL hash selects the tab so any of
 * them can be linked to directly.
 */
export function Notifications() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  // The hash is the source of truth: a link, the back button and a click all
  // land on the same tab.
  const hash = useLocation({ select: (location) => location.hash })
  const tab = TABS.find((value) => value === hash) ?? TAB_CHANNELS
  // The mounted tab renders its own buttons into this slot in the title row.
  const [actionsSlot, setActionsSlot] = useState<HTMLDivElement | null>(null)

  const selectTab = (value: string) => {
    void navigate({
      to: '/settings/notifications',
      hash: value,
      replace: true,
    })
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
          title={t('nav.notifications')}
          subtitle={t(SUBTITLE_KEYS[tab])}
          actions={<div ref={(node) => setActionsSlot(node)} className='flex items-center gap-2' />}
        />

        <TabActionsProvider slot={actionsSlot}>
          <Tabs
            value={tab}
            onValueChange={selectTab}
            className='flex min-h-0 flex-1 flex-col gap-4'
          >
            <TabsList aria-label={t('notifications.tabsAria')}>
              <TabsTrigger value={TAB_CHANNELS}>{t('notifications.tabChannels')}</TabsTrigger>
              <TabsTrigger value={TAB_TEMPLATES}>{t('notifications.tabTemplates')}</TabsTrigger>
              <TabsTrigger value={TAB_DEFAULTS}>{t('notifications.tabDefaults')}</TabsTrigger>
              <TabsTrigger value={TAB_LOG}>{t('notifications.tabLog')}</TabsTrigger>
            </TabsList>
            <TabsContent value={TAB_CHANNELS} className='flex min-h-0 flex-1 flex-col'>
              <ChannelsPanel />
            </TabsContent>
            <TabsContent value={TAB_TEMPLATES} className='flex min-h-0 flex-1 flex-col'>
              <TemplatesPanel />
            </TabsContent>
            <TabsContent value={TAB_DEFAULTS} className='flex min-h-0 flex-1 flex-col'>
              <DefaultsPanel />
            </TabsContent>
            <TabsContent value={TAB_LOG} className='flex min-h-0 flex-1 flex-col'>
              <LogPanel />
            </TabsContent>
          </Tabs>
        </TabActionsProvider>
      </Main>
    </>
  )
}
