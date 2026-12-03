import { useTranslation } from 'react-i18next'
import { type TFunction } from 'i18next'
import { useEffect, useMemo } from 'react'
import { z } from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Loader2 } from 'lucide-react'
import { type ChannelInput } from '@/features/notifications/api'
import { type NotifyChannel } from '@/lib/types'
import { FieldHelp } from '@/components/field-help'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { CHANNEL_TYPES, ntfyOf, webhookOf } from './channel-types'

/** ntfy priorities, from the highest to the lowest. */
const PRIORITY_VALUES = ['5', '4', '3', '2', '1'] as const

const METHODS = ['POST', 'PUT', 'PATCH']

/** Built per render so the validation messages are translated too. */
function channelSchema(t: TFunction) {
  return z.object({
    name: z.string().trim().min(1, t('common.nameRequired')),
    type: z.enum(['ntfy', 'webhook']),
    enabled: z.boolean(),
    server: z.string(),
    topic: z.string(),
    username: z.string(),
    password: z.string(),
    priority: z.string(),
    url: z.string(),
    method: z.string(),
    skip_tls_verify: z.boolean(),
  })
}

type FormValues = z.infer<ReturnType<typeof channelSchema>>

const EMPTY: FormValues = {
  name: '',
  type: 'ntfy',
  enabled: true,
  server: '',
  topic: '',
  username: '',
  password: '',
  priority: '3',
  url: '',
  method: 'POST',
  skip_tls_verify: false,
}

function valuesFor(channel: NotifyChannel | null): FormValues {
  if (!channel) return EMPTY
  if (channel.type === 'ntfy') {
    const config = ntfyOf(channel)
    return {
      ...EMPTY,
      name: channel.name,
      type: 'ntfy',
      enabled: channel.enabled,
      server: config.server ?? '',
      topic: config.topic ?? '',
      username: config.username ?? '',
      priority: String(config.priority ?? 3),
      skip_tls_verify: config.skip_tls_verify ?? false,
    }
  }
  const config = webhookOf(channel)
  return {
    ...EMPTY,
    name: channel.name,
    type: 'webhook',
    enabled: channel.enabled,
    url: config.url ?? '',
    method: config.method ?? 'POST',
    skip_tls_verify: config.skip_tls_verify ?? false,
  }
}

type ChannelDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** The channel being edited, or null when a new one is being added. */
  channel: NotifyChannel | null
  saving: boolean
  onSubmit: (input: ChannelInput) => Promise<void>
}

/**
 * Where a change is announced.
 *
 * The channel is transport only: where the message goes and how the request is
 * authenticated. The wording, title, tags and extra headers belong to the
 * binding a task or certificate owns, so they are not here.
 *
 * The test button is not here either: it belongs to the row, because what needs
 * proving is that a saved channel works, and a dialog closes before it can be
 * answered.
 */
export function ChannelDialog({
  open,
  onOpenChange,
  channel,
  saving,
  onSubmit,
}: ChannelDialogProps) {
  const { t } = useTranslation()
  const schema = useMemo(() => channelSchema(t), [t])
  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: EMPTY,
  })

  useEffect(() => {
    if (open) form.reset(valuesFor(channel))
  }, [open, channel, form])

  const type = form.watch('type')

  function submit(values: FormValues) {
    const config =
      values.type === 'ntfy'
        ? {
            server: values.server.trim(),
            topic: values.topic.trim(),
            priority: Number(values.priority),
            skip_tls_verify: values.skip_tls_verify,
            ...(values.username.trim() ? { username: values.username.trim() } : {}),
            // A blank password on an existing channel means keep the stored one.
            ...(values.password ? { password: values.password } : {}),
          }
        : {
            url: values.url.trim(),
            method: values.method,
            skip_tls_verify: values.skip_tls_verify,
          }

    void onSubmit({
      name: values.name,
      type: values.type,
      enabled: values.enabled,
      config,
    })
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className='w-full gap-0 p-0 sm:max-w-xl'>
        <SheetHeader className='pe-10'>
          <SheetTitle>{channel ? t('notifications.editTitle') : t('notifications.add')}</SheetTitle>
          <SheetDescription>{t('notifications.description')}</SheetDescription>
        </SheetHeader>

        <Form {...form}>
          <form onSubmit={form.handleSubmit(submit)} className='flex min-h-0 flex-1 flex-col'>
            <div className='min-h-0 flex-1 space-y-6 overflow-y-auto p-4'>
              <div className='grid items-start gap-4 sm:grid-cols-2'>
                <FormField
                  control={form.control}
                  name='name'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('common.name')}</FormLabel>
                      <FormControl>
                        <Input placeholder={t('notifications.namePlaceholder')} {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='type'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('ui.type')}</FormLabel>
                      <Select name={field.name} value={field.value} onValueChange={field.onChange}>
                        <FormControl>
                          <SelectTrigger className='w-full'>
                            <SelectValue />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          {CHANNEL_TYPES.map((option) => (
                            <SelectItem key={option.id} value={option.id}>
                              {option.label}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>

              {type === 'ntfy' ? (
                <>
                  <div className='grid items-start gap-4 sm:grid-cols-2'>
                    <FormField
                      control={form.control}
                      name='server'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t('notifications.serverLabel')}</FormLabel>
                          <FormControl>
                            <Input placeholder={t('notifications.serverPlaceholder')} {...field} />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name='topic'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t('notifications.topicLabel')}</FormLabel>
                          <FormControl>
                            <Input placeholder={t('notifications.topicPlaceholder')} {...field} />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>

                  <div className='grid items-start gap-4 sm:grid-cols-2'>
                    <FormField
                      control={form.control}
                      name='priority'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t('ui.priority')}</FormLabel>
                          <Select
                            name={field.name}
                            value={field.value}
                            onValueChange={field.onChange}
                          >
                            <FormControl>
                              <SelectTrigger className='w-full'>
                                <SelectValue />
                              </SelectTrigger>
                            </FormControl>
                            <SelectContent>
                              {PRIORITY_VALUES.map((value) => (
                                <SelectItem key={value} value={value}>
                                  {t(`notifications.priority${value}`)}
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>

                  <div className='grid items-start gap-4 sm:grid-cols-2'>
                    <FormField
                      control={form.control}
                      name='username'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t('notifications.usernameLabel')}</FormLabel>
                          <FormControl>
                            <Input
                              placeholder={t('notifications.optionalPlaceholder')}
                              {...field}
                            />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name='password'
                      render={({ field }) => (
                        <FormItem>
                          <div className='flex items-center gap-1.5'>
                            <FormLabel>{t('notifications.passwordLabel')}</FormLabel>
                            <FieldHelp field={t('notifications.passwordLabel')}>
                              {t('notifications.passwordHint')}
                            </FieldHelp>
                          </div>
                          <FormControl>
                            <Input
                              type='password'
                              autoComplete='new-password'
                              placeholder={
                                channel
                                  ? t('notifications.passwordKeep')
                                  : t('notifications.optionalPlaceholder')
                              }
                              {...field}
                            />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>
                </>
              ) : (
                <div className='grid items-start gap-4 sm:grid-cols-[1fr_9rem]'>
                  <FormField
                    control={form.control}
                    name='url'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('notifications.addressLabel')}</FormLabel>
                        <FormControl>
                          <Input placeholder={t('notifications.addressPlaceholder')} {...field} />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                  <FormField
                    control={form.control}
                    name='method'
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t('notifications.methodLabel')}</FormLabel>
                        <Select
                          name={field.name}
                          value={field.value}
                          onValueChange={field.onChange}
                        >
                          <FormControl>
                            <SelectTrigger className='w-full'>
                              <SelectValue />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent>
                            {METHODS.map((method) => (
                              <SelectItem key={method} value={method}>
                                {method}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>
              )}

              <FormField
                control={form.control}
                name='skip_tls_verify'
                render={({ field }) => (
                  <FormItem className='flex items-center justify-between gap-3 rounded-md border p-3'>
                    <div>
                      <FormLabel>{t('notifications.skipTLSVerifyLabel')}</FormLabel>
                      <p className='text-sm text-muted-foreground'>
                        {t('notifications.skipTLSVerifyHint')}
                      </p>
                    </div>
                    <FormControl>
                      <Switch
                        name={field.name}
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='enabled'
                render={({ field }) => (
                  <FormItem className='flex items-center justify-between gap-3 rounded-md border p-3'>
                    <FormLabel>{t('status.enabled')}</FormLabel>
                    <FormControl>
                      <Switch
                        name={field.name}
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </FormItem>
                )}
              />
            </div>

            <SheetFooter className='border-t'>
              <Button
                type='button'
                size='sm'
                variant='outline'
                disabled={saving}
                onClick={() => onOpenChange(false)}
              >
                {t('common.close')}
              </Button>
              <Button type='submit' size='sm' disabled={saving}>
                {saving && <Loader2 className='animate-spin' />}
                {channel ? t('common.save') : t('notifications.add')}
              </Button>
            </SheetFooter>
          </form>
        </Form>
      </SheetContent>
    </Sheet>
  )
}
