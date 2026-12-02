import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { ContentSection } from '@/features/settings/components/content-section'
import { listTemplates } from '@/features/templates/api'
import { handleServerError } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { ErrorState } from '@/components/error-state'
import { listChannels, listNotifyDefaults, saveNotifyDefaults } from '../api'
import { eventLabelKey } from './channel-types'

// Keep the whole binding, not just the two ids: the form cannot edit title,
// tags or headers, but saving a default must not clear what an API caller set.
type DefaultRow = {
  channel_id: number
  template_id: number
  title: string
  tags: string
  headers: Record<string, string>
}

const BUILTIN = 'builtin'

/**
 * The channels a task or certificate without bindings of its own announces
 * through: one setting instead of one edit per task.
 *
 * The template is optional here. A default is shared by the DDNS and
 * certificate paths, so leaving it empty sends the built-in message for
 * whichever event fires.
 */
export function DefaultsPanel() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()

  const channelsQuery = useQuery({ queryKey: ['channels'], queryFn: listChannels })
  const templatesQuery = useQuery({ queryKey: ['templates'], queryFn: () => listTemplates() })
  const defaultsQuery = useQuery({ queryKey: ['notify-defaults'], queryFn: listNotifyDefaults })

  const channels = channelsQuery.data ?? []
  const templates = templatesQuery.data ?? []
  const [rows, setRows] = useState<DefaultRow[]>([])

  // The stored list is the starting point; it is replaced whenever the query
  // answers again, which is also what a save does.
  useEffect(() => {
    if (!defaultsQuery.data) return
    setRows(
      defaultsQuery.data.notifications.map((item) => ({
        channel_id: item.channel_id,
        template_id: item.template_id,
        title: item.title ?? '',
        tags: item.tags ?? '',
        headers: item.headers ?? {},
      }))
    )
  }, [defaultsQuery.data])

  const { mutateAsync: save, isPending: saving } = useMutation({
    mutationFn: (value: DefaultRow[]) =>
      saveNotifyDefaults(
        value.map(({ channel_id, template_id, title, tags, headers }) => ({
          channel_id,
          template_id,
          title,
          tags,
          headers,
        }))
      ),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['notify-defaults'] })
      toast.success(t('notifyDefaults.saved'))
    },
    onError: (error) => handleServerError(error, t('notifyDefaults.saveFailed')),
  })

  const unusedChannels = channels.filter(
    (channel) => !rows.some((row) => row.channel_id === channel.id)
  )
  const invalid = rows.some((row) => row.channel_id === 0)

  // Any of the three queries failing leaves the panel unusable: the stored
  // list cannot be rendered without the rows it points at.
  const failed = channelsQuery.isError || templatesQuery.isError || defaultsQuery.isError
  const retry = () => {
    void channelsQuery.refetch()
    void templatesQuery.refetch()
    void defaultsQuery.refetch()
  }

  return (
    <ContentSection
      wide
      title={t('notifyDefaults.title')}
      desc={t('notifyDefaults.subtitle')}
      actions={
        <Button
          size='sm'
          // An empty rows state is not the stored state while the query is
          // still loading or has failed: saving it would wipe the defaults.
          disabled={saving || invalid || failed || defaultsQuery.isPending}
          onClick={() =>
            void save(rows).catch(() => {
              // Reported by the mutation's own onError.
            })
          }
        >
          {t('common.saveChanges')}
        </Button>
      }
    >
      {failed ? (
        <ErrorState onRetry={retry} />
      ) : (
        <div className='space-y-4'>
          {templates.length === 0 ? (
            <p className='text-sm text-muted-foreground'>
              {t('notifyDefaults.noTemplates')}{' '}
              <Link to='/settings/templates' className='underline'>
                {t('nav.notificationTemplates')}
              </Link>
            </p>
          ) : null}

          {rows.length === 0 ? (
            <p className='text-sm text-muted-foreground'>{t('notifyDefaults.empty')}</p>
          ) : null}

          {rows.map((row, index) => (
            <div key={index} className='flex items-end gap-2 rounded-md border p-3'>
              <div className='flex-1 space-y-1'>
                <span className='text-sm font-medium'>{t('bindings.channelLabel')}</span>
                <Select
                  value={row.channel_id ? String(row.channel_id) : ''}
                  onValueChange={(next) =>
                    setRows(
                      rows.map((item, i) =>
                        i === index ? { ...item, channel_id: Number(next) } : item
                      )
                    )
                  }
                >
                  <SelectTrigger className='w-full'>
                    <SelectValue placeholder={t('bindings.selectChannel')} />
                  </SelectTrigger>
                  <SelectContent>
                    {channels
                      .filter(
                        (channel) =>
                          channel.id === row.channel_id ||
                          unusedChannels.some((usable) => usable.id === channel.id)
                      )
                      .map((channel) => (
                        <SelectItem key={channel.id} value={String(channel.id)}>
                          {channel.name}
                        </SelectItem>
                      ))}
                  </SelectContent>
                </Select>
              </div>

              <div className='flex-1 space-y-1'>
                <span className='text-sm font-medium'>{t('bindings.templateLabel')}</span>
                <Select
                  value={row.template_id ? String(row.template_id) : BUILTIN}
                  onValueChange={(next) =>
                    setRows(
                      rows.map((item, i) =>
                        i === index
                          ? { ...item, template_id: next === BUILTIN ? 0 : Number(next) }
                          : item
                      )
                    )
                  }
                >
                  <SelectTrigger className='w-full'>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={BUILTIN}>{t('notifyDefaults.builtinTemplate')}</SelectItem>
                    {templates.map((template) => (
                      <SelectItem key={template.id} value={String(template.id)}>
                        {/* The event is part of the label: a default shared by
                          both events skips a template written for the other
                          one, which is invisible unless the label says so. */}
                        {template.name} ({t(eventLabelKey(template.event))})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>

              <Button
                type='button'
                variant='ghost'
                size='icon'
                className='text-muted-foreground size-9 shrink-0'
                onClick={() => setRows(rows.filter((_, i) => i !== index))}
              >
                <Trash2 />
                <span className='sr-only'>{t('bindings.remove')}</span>
              </Button>
            </div>
          ))}

          <Button
            type='button'
            size='sm'
            variant='outline'
            disabled={unusedChannels.length === 0}
            onClick={() =>
              setRows([
                ...rows,
                {
                  channel_id: unusedChannels[0]?.id ?? 0,
                  template_id: 0,
                  title: '',
                  tags: '',
                  headers: {},
                },
              ])
            }
          >
            <Plus />
            {t('notifyDefaults.add')}
          </Button>
        </div>
      )}
    </ContentSection>
  )
}
