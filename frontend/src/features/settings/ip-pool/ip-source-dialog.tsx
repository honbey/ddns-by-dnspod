import { useEffect, useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { type TFunction } from 'i18next'
import { z } from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Loader2 } from 'lucide-react'
import { type IPSource, type IPSourceInput } from '@/lib/types'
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
import { Switch } from '@/components/ui/switch'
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

function sourceSchema(t: TFunction) {
  return z.object({
    name: z.string().trim().min(1, t('common.nameRequired')),
    url: z.string().trim().url(t('ipPool.urlInvalid')),
    family: z.enum(['v4', 'v6']),
    path: z.string().trim(),
    enabled: z.boolean(),
    comment: z.string().trim(),
    // Kept as text in the form: a number input still hands the form a string,
    // and coercing it here would change the resolver's input type.
    timeout_sec: z
      .string()
      .trim()
      .refine((value) => value === '' || (/^\d+$/.test(value) && Number(value) <= 300), {
        message: t('ipPool.timeoutInvalid'),
      }),
  })
}

type FormValues = z.infer<ReturnType<typeof sourceSchema>>

const EMPTY: FormValues = {
  name: '',
  url: '',
  family: 'v4',
  path: '',
  enabled: true,
  comment: '',
  timeout_sec: '',
}

type IPSourceDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  source: IPSource | null
  saving: boolean
  onSubmit: (input: IPSourceInput) => Promise<void>
}

export function IPSourceDialog({
  open,
  onOpenChange,
  source,
  saving,
  onSubmit,
}: IPSourceDialogProps) {
  const { t } = useTranslation()
  const schema = useMemo(() => sourceSchema(t), [t])
  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: EMPTY,
  })

  useEffect(() => {
    if (!open) return
    form.reset(
      source
        ? {
            name: source.name,
            url: source.url,
            family: source.family as FormValues['family'],
            path: source.path ?? '',
            enabled: source.enabled,
            comment: source.comment ?? '',
            timeout_sec: source.timeout_sec ? String(source.timeout_sec) : '',
          }
        : EMPTY
    )
  }, [open, source, form])

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className='w-full gap-0 p-0 sm:max-w-xl'>
        <SheetHeader className='pe-10'>
          <SheetTitle>{source ? t('ipPool.editTitle') : t('ipPool.add')}</SheetTitle>
          <SheetDescription>{t('ipPool.dialogDescription')}</SheetDescription>
        </SheetHeader>

        <Form {...form}>
          <form
            onSubmit={form.handleSubmit(
              (values) =>
                void onSubmit({
                  ...values,
                  timeout_sec: values.timeout_sec === '' ? 0 : Number(values.timeout_sec),
                })
            )}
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
                        <Input placeholder={t('ipPool.namePlaceholder')} {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='family'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t('ipPool.familyLabel')}</FormLabel>
                      <Select name={field.name} value={field.value} onValueChange={field.onChange}>
                        <FormControl>
                          <SelectTrigger className='w-full'>
                            <SelectValue />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          <SelectItem value='v4'>IPv4</SelectItem>
                          <SelectItem value='v6'>IPv6</SelectItem>
                        </SelectContent>
                      </Select>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>

              <FormField
                control={form.control}
                name='url'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('ipPool.urlLabel')}</FormLabel>
                    <FormControl>
                      <Input placeholder={t('ipPool.urlPlaceholder')} {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='path'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('ipPool.pathLabel')}</FormLabel>
                    <FormControl>
                      <Input placeholder={t('ipPool.pathPlaceholder')} {...field} />
                    </FormControl>
                    <p className='text-xs text-muted-foreground'>{t('ipPool.pathHint')}</p>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='comment'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('ipPool.commentLabel')}</FormLabel>
                    <FormControl>
                      <Input placeholder={t('ipPool.commentPlaceholder')} {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='timeout_sec'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('ipPool.timeoutLabel')}</FormLabel>
                    <FormControl>
                      <Input type='number' min={0} max={300} {...field} />
                    </FormControl>
                    <p className='text-xs text-muted-foreground'>{t('ipPool.timeoutHint')}</p>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='enabled'
                render={({ field }) => (
                  <FormItem className='flex items-center justify-between rounded-md border p-3'>
                    <div>
                      <FormLabel>{t('ipPool.enabledLabel')}</FormLabel>
                      <p className='text-xs text-muted-foreground'>{t('ipPool.enabledHint')}</p>
                    </div>
                    <FormControl>
                      <Switch
                        name={field.name}
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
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
                {source ? t('common.save') : t('ipPool.add')}
              </Button>
            </SheetFooter>
          </form>
        </Form>
      </SheetContent>
    </Sheet>
  )
}
