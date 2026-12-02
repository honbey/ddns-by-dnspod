import { useTranslation } from 'react-i18next'
import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { z } from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Loader2 } from 'lucide-react'
import { listRecordLines, type RecordInput } from '@/features/records/api'
import { currentIP } from '@/features/system/api'
import { RECORD_TYPES, TTL_OPTIONS } from '@/lib/cron'
import { MAX_BATCH_ITEMS } from '@/lib/limits'
import { type DnsRecord, type Group } from '@/lib/types'
import { FieldHelp, HelpTip } from '@/components/field-help'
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
import { Textarea } from '@/components/ui/textarea'

/**
 * The types this dialog writes. The batch dialog keeps to the address types,
 * because it fills the value in from this host's detected address.
 */
const WRITABLE_TYPES = ['A', 'AAAA', 'CNAME', 'MX', 'TXT', 'HTTPS', 'SVCB'] as const

/** True for the types this dialog can write; the rest are shown as they are. */
function isWritable(type: string): boolean {
  return (WRITABLE_TYPES as readonly string[]).includes(type)
}

/** The types DNSPod refuses without a priority. */
const PRIORITY_TYPES = new Set<string>(['MX', 'HTTPS', 'SVCB'])

/** What the priority starts at, so an MX record is writable without a guess. */
const DEFAULT_PRIORITY = 10

const formSchema = z.object({
  // The API will not file a record with no host, and neither will DNSPod: the
  // apex is written "@", not left blank, so an empty field is a missing answer
  // rather than an implied one.
  sub_domain: z.string().trim().min(1, 'A host is required; @ is the apex.'),
  // Not an enum: a record of a type this dialog does not offer is opened for
  // editing with its own type kept, and telling that apart from an invalid one
  // is the Select's job, not the schema's.
  record_type: z.string().trim().min(1, 'A type is required.'),
  value: z.string().trim().min(1, 'A value is required.'),
  line: z.string(),
  ttl: z.number().int().positive(),
  mx: z.number().int().min(0),
  weight: z.number().int().min(0),
  status: z.enum(['ENABLE', 'DISABLE']),
  remark: z.string(),
  /** 0 is no group chosen; the field only exists while creating. */
  group_id: z.number().int().min(0),
})

type FormValues = z.infer<typeof formSchema>

const EMPTY: FormValues = {
  sub_domain: '',
  record_type: 'A',
  value: '',
  line: '',
  ttl: 600,
  mx: DEFAULT_PRIORITY,
  weight: 0,
  status: 'ENABLE',
  remark: '',
  group_id: 0,
}

function valuesFor(record: DnsRecord | null): FormValues {
  if (!record) return EMPTY
  return {
    sub_domain: record.sub_domain,
    // Kept as it is, rather than folded back onto A: a record of a type this
    // dialog cannot write would otherwise be saved over the original as an
    // address record. The Type control is read-only for those, so the value
    // cannot drift while it sits in the form.
    record_type: record.record_type,
    value: record.value,
    line: record.line,
    ttl: record.ttl || 600,
    // A priority of zero is not one, and only the types DNSPod requires one for
    // carry it. Defaulting the rest would put a setting on them they do not
    // have, which is exactly what the dialog must not do to a type it cannot
    // write in the first place.
    mx: record.mx || 0,
    weight: record.weight || 0,
    status: record.status === 'DISABLE' ? 'DISABLE' : 'ENABLE',
    remark: record.remark,
    // The listing cannot report a record's group, so an edit has none to show -
    // and the provider's modify call has no field for one either.
    group_id: 0,
  }
}

type RecordDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  domain: string
  /** The domain's record groups, offered when a record is created. */
  groups: Group[]
  /** Which account holds the domain: its lines are read per account too. */
  accountId?: number
  /** The record being edited, or null when a new one is being added. */
  record: DnsRecord | null
  saving: boolean
  onSubmit: (values: RecordInput) => Promise<void>
}

/**
 * One record.
 *
 * The value is an address in practice, so the host's own address is offered as
 * the starting point rather than typed from memory.
 */
export function RecordDialog({
  open,
  onOpenChange,
  domain,
  groups,
  accountId,
  record,
  saving,
  onSubmit,
}: RecordDialogProps) {
  const { t } = useTranslation()
  const form = useForm<FormValues>({
    resolver: zodResolver(formSchema),
    defaultValues: EMPTY,
  })

  useEffect(() => {
    if (open) form.reset(valuesFor(record))
  }, [open, record, form])

  const type = form.watch('record_type')
  const typeWritable = isWritable(type)
  // Only an address record has anything to say about this host's address
  const addressType = type === 'A' || type === 'AAAA'
  const lines = useQuery({
    queryKey: ['lines', domain, accountId],
    queryFn: () => listRecordLines(domain, accountId),
    enabled: open,
  })
  const detected = useQuery({
    queryKey: ['ip', type === 'A' ? 'v4' : 'v6'],
    queryFn: () => currentIP(type === 'A' ? 'v4' : 'v6'),
    enabled: open && addressType,
  })

  function submit(values: FormValues) {
    // Checked here rather than left to the API: a zero priority is not one, and
    // sending it resets the priority a record already has.
    if (PRIORITY_TYPES.has(values.record_type) && !values.mx) {
      form.setError('mx', {
        message: t('records.priorityRequired'),
      })
      return
    }
    // An edit has to name its line. Blank is what a create means by "the
    // default", and letting an edit say the same thing would move a record that
    // lives on another line without anything on screen saying so.
    if (record && !values.line.trim()) {
      form.setError('line', { message: t('records.lineRequired') })
      return
    }
    void onSubmit({
      sub_domain: values.sub_domain,
      record_type: values.record_type,
      value: values.value,
      line: values.line,
      ttl: values.ttl,
      // A record that takes no priority gets none: a fresh MX record starts at
      // DEFAULT_PRIORITY, and anything else sends zero, which the API reads as
      // "leave what is there alone".
      mx: PRIORITY_TYPES.has(values.record_type) ? values.mx : 0,
      weight: values.weight,
      status: values.status,
      remark: values.remark,
      ...(record ? {} : { group_id: values.group_id }),
    })
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className='w-full gap-0 p-0 sm:max-w-lg'>
        <SheetHeader className='pe-10'>
          <SheetTitle>{record ? t('records.editTitle') : t('records.addRecord')}</SheetTitle>
          <SheetDescription>{t('records.dialogHint')}</SheetDescription>
        </SheetHeader>

        <Form {...form}>
          <form onSubmit={form.handleSubmit(submit)} className='flex min-h-0 flex-1 flex-col'>
            <div className='min-h-0 flex-1 space-y-6 overflow-y-auto p-4'>
              <div className='grid items-start gap-4 sm:grid-cols-2'>
                <FormField
                  control={form.control}
                  name='sub_domain'
                  render={({ field }) => (
                    <FormItem>
                      <div className='flex items-center gap-1.5'>
                        <FormLabel>{t('records.hostLabel')}</FormLabel>
                        <FieldHelp field={t('records.hostLabel')}>
                          {t('records.hostHint')}
                        </FieldHelp>
                      </div>
                      <FormControl>
                        <Input autoFocus placeholder={t('records.hostPlaceholder')} {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='record_type'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('records.typeLabel')}</FormLabel>
                      {typeWritable ? (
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
                            {WRITABLE_TYPES.map((option) => (
                              <SelectItem key={option} value={option}>
                                {option}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      ) : (
                        // Shown as it is, not as a choice: offering only the
                        // types this dialog can write would let the record be
                        // re-typed the moment it is saved.
                        //
                        // readOnly, not disabled: the type cannot change, but
                        // it must stay in the tab order and copyable, which is
                        // what the a11y pass gave every other control here.
                        <FormControl>
                          <Input
                            name={field.name}
                            value={field.value}
                            readOnly
                            aria-label={t('records.typeLabel')}
                            className='bg-muted text-muted-foreground font-mono'
                          />
                        </FormControl>
                      )}
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>

              <FormField
                control={form.control}
                name='value'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('records.valueColumn')}</FormLabel>
                    <FormControl>
                      <Input {...field} className='font-mono' />
                    </FormControl>
                    {addressType && detected.data?.available ? (
                      <div>
                        <button
                          type='button'
                          className='text-muted-foreground text-sm underline underline-offset-4'
                          onClick={() => field.onChange(detected.data?.ip)}
                        >
                          {t('records.useHostAddress', { ip: detected.data.ip })}
                        </button>
                      </div>
                    ) : null}
                    <FormMessage />
                  </FormItem>
                )}
              />

              {/* Only these types carry one, and DNSPod refuses them without it. */}
              {PRIORITY_TYPES.has(type) && (
                <FormField
                  control={form.control}
                  name='mx'
                  render={({ field }) => (
                    <FormItem>
                      <div className='flex items-center gap-1.5'>
                        <FormLabel>{t('ui.priority')}</FormLabel>
                        <FieldHelp field={t('ui.priority')}>
                          {t('records.priorityHint', { type })}
                        </FieldHelp>
                      </div>
                      <FormControl>
                        <Input
                          type='number'
                          min={1}
                          {...field}
                          onChange={(event) => field.onChange(Number(event.target.value) || 0)}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              )}

              <div className='grid items-start gap-4 sm:grid-cols-2'>
                <FormField
                  control={form.control}
                  name='line'
                  render={({ field }) => (
                    <FormItem>
                      <div className='flex items-center gap-1.5'>
                        <FormLabel>{t('ui.line')}</FormLabel>
                        {lines.data?.length ? (
                          <FieldHelp field={t('ui.line')}>
                            {t('ui.availableLines', {
                              lines: lines.data.map((line) => line.name).join(', '),
                            })}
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
                <FormField
                  control={form.control}
                  name='weight'
                  render={({ field }) => (
                    <FormItem>
                      <div className='flex items-center gap-1.5'>
                        <FormLabel>{t('records.weightLabel')}</FormLabel>
                        <FieldHelp field={t('records.weightLabel')}>
                          {t('records.weightHint')}
                        </FieldHelp>
                      </div>
                      <FormControl>
                        <Input
                          type='number'
                          min={0}
                          {...field}
                          onChange={(event) => field.onChange(Number(event.target.value) || 0)}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>

              <FormField
                control={form.control}
                name='remark'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('records.remarkLabel')}</FormLabel>
                    <FormControl>
                      <Input placeholder={t('notifications.optionalPlaceholder')} {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              {/* Only while creating: a record cannot be moved between groups
                  after it exists, so offering the field on an edit would be a
                  setting that silently does nothing. */}
              {record ? null : (
                <FormField
                  control={form.control}
                  name='group_id'
                  render={({ field }) => (
                    <FormItem>
                      <div className='flex items-center gap-1.5'>
                        <FormLabel>{t('records.groupLabel')}</FormLabel>
                        <FieldHelp field={t('records.groupLabel')}>
                          {t('records.groupHint')}
                        </FieldHelp>
                      </div>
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
                          <SelectItem value='0'>{t('records.groupDefault')}</SelectItem>
                          {groups.map((group) => (
                            <SelectItem key={group.id} value={String(group.id)}>
                              {group.name}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              )}

              <FormField
                control={form.control}
                name='status'
                render={({ field }) => (
                  <FormItem className='flex items-center justify-between gap-3 rounded-md border p-3'>
                    <div className='space-y-0.5'>
                      <FormLabel>{t('status.enabled')}</FormLabel>
                    </div>
                    <FormControl>
                      <Switch
                        name={field.name}
                        checked={field.value === 'ENABLE'}
                        onCheckedChange={(checked) =>
                          field.onChange(checked ? 'ENABLE' : 'DISABLE')
                        }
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
                {t('common.confirm')}
              </Button>
            </SheetFooter>
          </form>
        </Form>
      </SheetContent>
    </Sheet>
  )
}

type BatchDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  saving: boolean
  onSubmit: (items: RecordInput[]) => void
}

/**
 * Several hosts at once, each pointing at whatever this host has right now.
 *
 * One per line, because that is how a list of hostnames arrives - pasted from a
 * note rather than typed one dialog at a time.
 */
export function BatchDialog({ open, onOpenChange, saving, onSubmit }: BatchDialogProps) {
  const { t } = useTranslation()
  const [hosts, setHosts] = useState('')
  const [recordType, setRecordType] = useState<'A' | 'AAAA'>('A')

  const detected = useQuery({
    queryKey: ['ip', recordType === 'A' ? 'v4' : 'v6'],
    queryFn: () => currentIP(recordType === 'A' ? 'v4' : 'v6'),
    enabled: open,
  })

  // Both halves of the form, not just the hosts: a type picked last time would
  // otherwise stay chosen when the dialog is opened again.
  useEffect(() => {
    if (open) {
      setHosts('')
      setRecordType('A')
    }
  }, [open])

  // Capped to what the API accepts in one call (maxBatchItems). The overflow is
  // counted rather than dropped silently: a paste of 150 hosts used to report
  // "100 records to create" and quietly lose the rest.
  const pasted = hosts
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean)
  const names = pasted.slice(0, MAX_BATCH_ITEMS)
  const dropped = pasted.length - names.length

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className='w-full gap-0 p-0 sm:max-w-lg'>
        <SheetHeader className='pe-10'>
          <SheetTitle>{t('records.addToDdns')}</SheetTitle>
          <SheetDescription>
            {detected.data?.ip
              ? t('records.batchHint', { ip: detected.data.ip })
              : t('records.batchHintPending')}
          </SheetDescription>
        </SheetHeader>

        <div className='flex-1 space-y-6 overflow-y-auto p-4'>
          <div className='space-y-2'>
            <label htmlFor='batch-hosts' className='text-sm font-medium'>
              {t('records.hostsLabel')}
            </label>
            <Textarea
              id='batch-hosts'
              rows={8}
              placeholder={'home\nvpn\nnas'}
              value={hosts}
              onChange={(event) => setHosts(event.target.value)}
            />
            <p className='text-muted-foreground text-xs'>
              {dropped > 0
                ? t('records.batchDropped', { max: MAX_BATCH_ITEMS, total: pasted.length })
                : names.length
                  ? t('records.batchCount', { count: names.length })
                  : t('records.batchEmpty')}
            </p>
          </div>

          <div className='space-y-2'>
            <div className='flex items-center gap-1.5'>
              <label htmlFor='batch-type' className='text-sm font-medium'>
                {t('records.typeLabel')}
              </label>
              <HelpTip field={t('records.typeLabel')}>{t('records.typeHint')}</HelpTip>
            </div>
            <Select
              value={recordType}
              onValueChange={(value) => setRecordType(value as 'A' | 'AAAA')}
            >
              <SelectTrigger id='batch-type' className='w-full'>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {RECORD_TYPES.map((option) => (
                  <SelectItem key={option} value={option}>
                    {option}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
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
          <Button
            size='sm'
            disabled={saving || names.length === 0 || !detected.data?.ip}
            onClick={() =>
              onSubmit(
                names.map((name) => ({
                  sub_domain: name,
                  record_type: recordType,
                  value: detected.data?.ip ?? '',
                  line: '',
                  ttl: 600,
                  mx: 0,
                  status: 'ENABLE',
                  remark: '',
                }))
              )
            }
          >
            {saving && <Loader2 className='animate-spin' />}
            {t('common.confirm')}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}
