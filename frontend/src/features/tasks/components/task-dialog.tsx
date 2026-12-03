import { useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { z } from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useTranslation } from 'react-i18next'
import { type TFunction } from 'i18next'
import { Loader2 } from 'lucide-react'
import { toast } from 'sonner'
import { listAccounts } from '@/features/accounts/api'
import { listDomains } from '@/features/domains/api'
import { listRecordLines } from '@/features/records/api'
import { type TaskInput } from '@/features/tasks/api'
import { describeCron, isValidCron, RECORD_TYPES, taskCronPresets, TTL_OPTIONS } from '@/lib/cron'
import { fitsTaskHosts, MAX_TASK_HOSTS } from '@/lib/limits'
import { type DDNSTask } from '@/lib/types'
import { parseHosts } from '../hosts'
import { FieldHelp } from '@/components/field-help'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormDescription,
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
import { NotificationBindingsField } from '@/features/notifications/components/notification-bindings-field'
import {
  bindingsFrom,
  bindingsToInput,
  validateBindings,
  type BindingValue,
} from '@/features/notifications/components/binding-types'

/** Checked field by field in lib/cron, the way the scheduler reads it. */

/**
 * Built per render so the validation messages are translated too.
 */
function taskSchema(t: TFunction) {
  return z.object({
    account_id: z.number().int().positive(t('common.selectAccount')),
    domain: z.string().trim().min(1, t('common.domainRequired')),
    // One task owns every host typed here; the server enforces the same cap.
    hosts: z
      .string()
      .trim()
      .refine((value) => fitsTaskHosts(parseHosts(value).length), {
        message: t('tasks.tooManyHosts', { max: MAX_TASK_HOSTS }),
      }),
    record_type: z.enum(RECORD_TYPES),
    record_line: z.string(),
    ttl: z.number().int().positive(),
    cron_expr: z
      .string()
      .trim()
      .min(1, t('tasks.scheduleRequired'))
      .refine(isValidCron, t('tasks.scheduleInvalid')),
    enabled: z.boolean(),
    notify_on_change: z.boolean(),
  })
}

type FormValues = z.infer<ReturnType<typeof taskSchema>>

const EMPTY: FormValues = {
  account_id: 0,
  domain: '',
  hosts: '',
  record_type: 'A',
  record_line: '',
  ttl: 600,
  cron_expr: '*/5 * * * *',
  enabled: true,
  notify_on_change: false,
}

function valuesFor(task: DDNSTask | null): FormValues {
  if (!task) return EMPTY
  return {
    account_id: task.account_id,
    domain: task.domain,
    hosts: task.hosts.join(' '),
    record_type: (RECORD_TYPES as readonly string[]).includes(task.record_type)
      ? (task.record_type as FormValues['record_type'])
      : 'A',
    record_line: task.record_line,
    ttl: task.ttl || 600,
    cron_expr: task.cron_expr,
    enabled: task.enabled,
    notify_on_change: task.notify_on_change,
  }
}

type TaskDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** The task being edited, or null when a new one is being added. */
  task: DDNSTask | null
  saving: boolean
  onSubmit: (values: TaskInput) => Promise<void>
}

/**
 * One task: which record, and how often it is compared against the address this
 * host has.
 *
 * The address itself is never entered - a task exists to follow it - which is
 * why nothing here asks for one.
 */
export function TaskDialog({ open, onOpenChange, task, saving, onSubmit }: TaskDialogProps) {
  const { t } = useTranslation()
  const [bindings, setBindings] = useState<BindingValue[]>([])
  const schema = useMemo(() => taskSchema(t), [t])
  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: EMPTY,
  })

  useEffect(() => {
    if (open) {
      form.reset(valuesFor(task))
      setBindings(bindingsFrom(task?.notifications ?? []))
    }
  }, [open, task, form])

  const domain = form.watch('domain')
  const accountId = form.watch('account_id')

  const accounts = useQuery({
    queryKey: ['accounts'],
    queryFn: () => listAccounts(),
    enabled: open,
  })
  // The domains come from DNSPod itself, so the list cannot offer a name this
  // deployment does not control - and it is read for the account the task would
  // use: a name held by another account could be picked and would then fail on
  // every run, because that is where the credentials point.
  const domains = useQuery({
    queryKey: ['domains', accountId],
    queryFn: () => listDomains(accountId || undefined),
    enabled: open && accountId > 0,
  })
  // Which lines exist differs per domain: some regions have more than the default.
  const lines = useQuery({
    queryKey: ['lines', domain, accountId],
    queryFn: () => listRecordLines(domain, accountId || undefined),
    enabled: open && domain.length > 0,
  })

  const lineNames = lines.data?.map((line) => line.name) ?? []
  const knownDomains = domains.data ?? []

  function submit(values: FormValues) {
    const problem = validateBindings(bindings, t)
    if (problem) {
      toast.error(problem)
      return
    }
    void onSubmit({
      account_id: values.account_id,
      domain: values.domain,
      hosts: parseHosts(values.hosts),
      record_type: values.record_type,
      record_line: values.record_line,
      ttl: values.ttl,
      cron_expr: values.cron_expr.trim(),
      enabled: values.enabled,
      notify_on_change: values.notify_on_change,
      notifications: bindingsToInput(bindings),
    })
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className='w-full gap-0 p-0 sm:max-w-xl'>
        <SheetHeader className='pe-10'>
          <SheetTitle>{task ? t('tasks.editTitle') : t('tasks.add')}</SheetTitle>
          <SheetDescription>{t('tasks.dialogHint')}</SheetDescription>
        </SheetHeader>

        <Form {...form}>
          <form onSubmit={form.handleSubmit(submit)} className='flex min-h-0 flex-1 flex-col'>
            <div className='min-h-0 flex-1 space-y-6 overflow-y-auto p-4'>
              <FormField
                control={form.control}
                name='account_id'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('ui.account')}</FormLabel>
                    <Select
                      name={field.name}
                      value={field.value ? String(field.value) : ''}
                      onValueChange={(value) => {
                        field.onChange(Number(value))
                        // Both belong to the account: the domain list is read
                        // from it, and the line exists inside the domain.
                        form.setValue('domain', '')
                        form.setValue('record_line', '')
                      }}
                    >
                      <FormControl>
                        <SelectTrigger className='w-full'>
                          <SelectValue placeholder={t('tasks.accountPlaceholder')} />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        {(accounts.data ?? []).map((account) => (
                          <SelectItem key={account.id} value={String(account.id)}>
                            {account.name}
                            {account.is_default ? t('common.defaultSuffix') : ''}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <div className='grid items-start gap-4 sm:grid-cols-[1fr_9rem]'>
                <FormField
                  control={form.control}
                  name='domain'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('ui.domain')}</FormLabel>
                      {knownDomains.length > 0 ? (
                        <Select
                          name={field.name}
                          value={field.value}
                          onValueChange={field.onChange}
                        >
                          <FormControl>
                            <SelectTrigger className='w-full'>
                              <SelectValue placeholder={t('tasks.domainPlaceholder')} />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent>
                            {knownDomains.map((item) => (
                              <SelectItem key={item.name} value={item.name}>
                                {item.name}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      ) : (
                        <FormControl>
                          <Input placeholder={t('tasks.domainPlaceholder')} {...field} />
                        </FormControl>
                      )}
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='record_type'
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
                          {RECORD_TYPES.map((type) => (
                            <SelectItem key={type} value={type}>
                              {type}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>

              {/* The host, its line and its TTL belong to one record; the last
                  column is the same width as the type select above it. */}
              <div className='grid items-start gap-4 sm:grid-cols-[1fr_1fr_9rem]'>
                <FormField
                  control={form.control}
                  name='hosts'
                  render={({ field }) => (
                    <FormItem>
                      <div className='flex items-center gap-1.5'>
                        <FormLabel>{t('tasks.hostsLabel')}</FormLabel>
                        <FieldHelp field={t('tasks.hostsLabel')}>{t('tasks.hostsHint')}</FieldHelp>
                      </div>
                      <FormControl>
                        <Input placeholder={t('tasks.hostsPlaceholder')} {...field} />
                      </FormControl>
                      <div className='flex flex-wrap gap-1'>
                        {parseHosts(field.value).map((host) => (
                          <span
                            key={host}
                            className='rounded-md border bg-muted px-1.5 py-0.5 font-mono text-xs'
                          >
                            {host}
                          </span>
                        ))}
                      </div>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='record_line'
                  render={({ field }) => (
                    <FormItem>
                      <div className='flex items-center gap-1.5'>
                        <FormLabel>{t('ui.line')}</FormLabel>
                        {lineNames.length ? (
                          <FieldHelp field={t('ui.line')}>
                            {t('ui.availableLines', { lines: lineNames.join(', ') })}
                          </FieldHelp>
                        ) : null}
                      </div>
                      <FormControl>
                        <Input placeholder={t('tasks.linePlaceholder')} {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='ttl'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('ui.ttl')}</FormLabel>
                      <Select
                        name={field.name}
                        value={String(field.value)}
                        onValueChange={(value) => field.onChange(Number(value))}
                      >
                        <FormControl>
                          <SelectTrigger className='w-full'>
                            <SelectValue />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          {TTL_OPTIONS.map((option) => (
                            <SelectItem key={option.value} value={String(option.value)}>
                              {t(option.key)}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>

              {/* The schedule is one block: the expression, what it means, and
                  the presets that fill it in, in the order a person reads them. */}
              <FormField
                control={form.control}
                name='cron_expr'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('tasks.scheduleLabel')}</FormLabel>
                    <FormControl>
                      <Input {...field} className='font-mono' />
                    </FormControl>
                    <FormDescription>{describeCron(field.value, t)}</FormDescription>
                    <div className='space-y-2 pt-1'>
                      <span className='text-muted-foreground text-sm leading-none'>
                        {t('tasks.presets')}
                      </span>
                      <div className='flex flex-wrap gap-2'>
                        {taskCronPresets.map((preset) => (
                          <Button
                            key={preset.value}
                            type='button'
                            size='sm'
                            variant='outline'
                            onClick={() =>
                              form.setValue('cron_expr', preset.value, {
                                shouldValidate: true,
                              })
                            }
                          >
                            {t(preset.key)}
                          </Button>
                        ))}
                      </div>
                    </div>
                    <FormMessage />
                  </FormItem>
                )}
              />

              {/* Two switches of the same kind, side by side. */}
              <div className='grid items-start gap-4 sm:grid-cols-2'>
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
                <FormField
                  control={form.control}
                  name='notify_on_change'
                  render={({ field }) => (
                    <FormItem className='flex items-center justify-between gap-3 rounded-md border p-3'>
                      <FormLabel>{t('tasks.notifyLabel')}</FormLabel>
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

              <NotificationBindingsField value={bindings} onChange={setBindings} event='ddns' />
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
                {task ? t('common.save') : t('tasks.add')}
              </Button>
            </SheetFooter>
          </form>
        </Form>
      </SheetContent>
    </Sheet>
  )
}
