import { useEffect, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { type TFunction } from 'i18next'
import { z } from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Loader2 } from 'lucide-react'
import { type NotifyTemplate } from '@/lib/types'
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
import { Textarea } from '@/components/ui/textarea'
import { NOTIFY_EVENTS, eventLabelKey } from '@/features/notifications/components/channel-types'

function templateSchema(t: TFunction) {
  return z.object({
    name: z.string().trim().min(1, t('common.nameRequired')),
    event: z.enum(['ddns', 'certificate']),
    body: z.string().trim().min(1, t('templates.bodyRequired')),
  })
}

type FormValues = z.infer<ReturnType<typeof templateSchema>>

const EMPTY: FormValues = { name: '', event: 'ddns', body: '' }

export interface TemplateInput {
  name: string
  event: 'ddns' | 'certificate'
  body: string
}

type TemplateDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  template: NotifyTemplate | null
  saving: boolean
  onSubmit: (input: TemplateInput) => Promise<void>
}

export function TemplateDialog({
  open,
  onOpenChange,
  template,
  saving,
  onSubmit,
}: TemplateDialogProps) {
  const { t } = useTranslation()
  const schema = useMemo(() => templateSchema(t), [t])
  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: EMPTY,
  })

  useEffect(() => {
    if (!open) return
    form.reset(
      template
        ? {
            name: template.name,
            event: template.event as FormValues['event'],
            body: template.body,
          }
        : EMPTY
    )
  }, [open, template, form])

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className='w-full gap-0 p-0 sm:max-w-xl'>
        <SheetHeader className='pe-10'>
          <SheetTitle>{template ? t('templates.editTitle') : t('templates.add')}</SheetTitle>
          <SheetDescription>{t('templates.dialogDescription')}</SheetDescription>
        </SheetHeader>

        <Form {...form}>
          <form
            onSubmit={form.handleSubmit((values) => void onSubmit(values))}
            className='flex min-h-0 flex-1 flex-col'
          >
            <div className='min-h-0 flex-1 space-y-6 overflow-y-auto p-4'>
              <div className='grid items-start gap-4 sm:grid-cols-2'>
                <FormField
                  control={form.control}
                  name='name'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('common.name')}</FormLabel>
                      <FormControl>
                        <Input placeholder={t('templates.namePlaceholder')} {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='event'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('templates.eventLabel')}</FormLabel>
                      <Select name={field.name} value={field.value} onValueChange={field.onChange}>
                        <FormControl>
                          <SelectTrigger className='w-full'>
                            <SelectValue />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          {NOTIFY_EVENTS.map((event) => (
                            <SelectItem key={event} value={event}>
                              {t(eventLabelKey(event))}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>

              <FormField
                control={form.control}
                name='body'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('templates.bodyLabel')}</FormLabel>
                    <FormControl>
                      <Textarea
                        rows={12}
                        className='font-mono text-xs'
                        placeholder={'{{.Content}}'}
                        {...field}
                      />
                    </FormControl>
                    <p className='text-xs text-muted-foreground'>
                      {t('templates.bodyHint')} <code>{'{{.Content}}'}</code>{' '}
                      <code>{'{{json .}}'}</code>
                    </p>
                    <FormMessage />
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
                {template ? t('common.save') : t('templates.add')}
              </Button>
            </SheetFooter>
          </form>
        </Form>
      </SheetContent>
    </Sheet>
  )
}
