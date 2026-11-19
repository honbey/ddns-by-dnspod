import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { listTemplates } from '@/features/templates/api'
import { listChannels } from '@/features/notifications/api'
import { type NotifyEvent, eventLabelKey } from './channel-types'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { HeadersField } from './headers-field'
import { MAX_BINDINGS, emptyBinding, type BindingValue } from './binding-types'

type NotificationBindingsFieldProps = {
  value: BindingValue[]
  onChange: (value: BindingValue[]) => void
  event: NotifyEvent
}

/**
 * The channels one task or certificate announces through.
 *
 * Each selection carries its own template, title, tags and headers: the same
 * run can say one thing to a phone and another to a webhook. The channels
 * themselves only hold where to send.
 */
export function NotificationBindingsField({
  value,
  onChange,
  event,
}: NotificationBindingsFieldProps) {
  const { t } = useTranslation()
  const channelsQuery = useQuery({ queryKey: ['channels'], queryFn: listChannels })
  const templatesQuery = useQuery({
    queryKey: ['templates', event],
    queryFn: () => listTemplates(event),
  })

  const channels = channelsQuery.data ?? []
  const templates = templatesQuery.data ?? []

  const channelById = new Map(channels.map((channel) => [channel.id, channel]))
  const unusedChannels = channels.filter(
    (channel) => !value.some((item) => item.channel_id === channel.id)
  )

  return (
    <div className='space-y-4'>
      <div>
        <h4 className='text-sm font-medium'>{t('bindings.title')}</h4>
        <p className='text-sm text-muted-foreground'>{t('bindings.description')}</p>
      </div>

      {templates.length === 0 ? (
        <p className='text-sm text-muted-foreground'>
          {t('bindings.noTemplates', { event: t(eventLabelKey(event)) })}{' '}
          <Link to='/settings/templates' className='underline'>
            {t('nav.notificationTemplates')}
          </Link>
        </p>
      ) : null}

      {value.length === 0 ? (
        <p className='text-sm text-muted-foreground'>{t('bindings.empty')}</p>
      ) : null}

      {value.map((binding, index) => (
        <div key={index} className='space-y-4 rounded-md border p-3'>
          <div className='flex items-start gap-2'>
            <div className='flex-1 space-y-1'>
              <span className='text-sm font-medium'>{t('bindings.channelLabel')}</span>
              <Select
                value={binding.channel_id ? String(binding.channel_id) : ''}
                onValueChange={(next) =>
                  onChange(
                    value.map((item, i) =>
                      i === index ? { ...item, channel_id: Number(next) } : item
                    )
                  )
                }
              >
                <SelectTrigger className='w-full'>
                  <SelectValue placeholder={t('bindings.selectChannel')} />
                </SelectTrigger>
                <SelectContent>
                  {[
                    ...unusedChannels,
                    ...(binding.channel_id
                      ? [channelById.get(binding.channel_id)].filter(Boolean)
                      : []),
                  ]
                    .filter(Boolean)
                    .map((channel) => (
                      <SelectItem key={channel!.id} value={String(channel!.id)}>
                        {channel!.name}
                      </SelectItem>
                    ))}
                </SelectContent>
              </Select>
            </div>
            <Button
              type='button'
              variant='ghost'
              size='icon'
              className='text-muted-foreground mt-6 size-9 shrink-0'
              onClick={() => onChange(value.filter((_, i) => i !== index))}
            >
              <Trash2 />
              <span className='sr-only'>{t('bindings.remove')}</span>
            </Button>
          </div>

          <div className='space-y-1'>
            <span className='text-sm font-medium'>{t('bindings.templateLabel')}</span>
            <Select
              value={binding.template_id ? String(binding.template_id) : ''}
              onValueChange={(next) =>
                onChange(
                  value.map((item, i) =>
                    i === index ? { ...item, template_id: Number(next) } : item
                  )
                )
              }
            >
              <SelectTrigger className='w-full'>
                <SelectValue placeholder={t('bindings.selectTemplate')} />
              </SelectTrigger>
              <SelectContent>
                {templates.map((template) => (
                  <SelectItem key={template.id} value={String(template.id)}>
                    {template.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          <div className='grid items-start gap-4 sm:grid-cols-2'>
            <div className='space-y-1'>
              <span className='text-sm font-medium'>{t('bindings.titleLabel')}</span>
              <Input
                placeholder={t('bindings.titlePlaceholder')}
                value={binding.title}
                onChange={(event) =>
                  onChange(
                    value.map((item, i) =>
                      i === index ? { ...item, title: event.target.value } : item
                    )
                  )
                }
              />
            </div>
            <div className='space-y-1'>
              <span className='text-sm font-medium'>{t('notifications.tagsLabel')}</span>
              <Input
                placeholder={t('notifications.tagsPlaceholder')}
                value={binding.tags}
                onChange={(event) =>
                  onChange(
                    value.map((item, i) =>
                      i === index ? { ...item, tags: event.target.value } : item
                    )
                  )
                }
              />
            </div>
          </div>

          <HeadersField
            rows={binding.headers}
            onChange={(headers) =>
              onChange(value.map((item, i) => (i === index ? { ...item, headers } : item)))
            }
          />
        </div>
      ))}

      <Button
        type='button'
        size='sm'
        variant='outline'
        disabled={value.length >= MAX_BINDINGS || unusedChannels.length === 0}
        onClick={() =>
          onChange([
            ...value,
            {
              ...emptyBinding(),
              channel_id: unusedChannels[0]?.id ?? 0,
              template_id: templates[0]?.id ?? 0,
            },
          ])
        }
      >
        <Plus />
        {t('bindings.add')}
      </Button>
    </div>
  )
}
