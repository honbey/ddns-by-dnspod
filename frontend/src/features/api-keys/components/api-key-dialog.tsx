import { useTranslation } from 'react-i18next'
import { type TFunction } from 'i18next'
import { useEffect, useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { z } from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { Loader2 } from 'lucide-react'
import { listAccounts } from '@/features/accounts/api'
import { API_KEY_ANY_DOMAIN, type APIKeyInput } from '@/features/api-keys/api'
import { listDomains } from '@/features/domains/api'
import { type APIKey } from '@/lib/types'
import { FieldHelp } from '@/components/field-help'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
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
import { Switch } from '@/components/ui/switch'

/** Built per render so the validation messages are translated too. */
function keySchema(t: TFunction) {
  return z.object({
    name: z.string().trim().min(1, t('common.nameRequired')),
    domain: z.string().trim().min(1, t('apiKeys.domainRequired')),
    account_id: z.number().int().positive(t('common.selectAccount')),
    enabled: z.boolean(),
  })
}

type FormValues = z.infer<ReturnType<typeof keySchema>>

const EMPTY: FormValues = {
  name: '',
  domain: API_KEY_ANY_DOMAIN,
  account_id: 0,
  enabled: true,
}

function valuesFor(apiKey: APIKey | null): FormValues {
  if (!apiKey) return EMPTY
  return {
    name: apiKey.name,
    domain: apiKey.domain,
    account_id: apiKey.account_id,
    enabled: apiKey.enabled,
  }
}

type APIKeyDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** The key being edited, or null when a new one is being issued. */
  apiKey: APIKey | null
  saving: boolean
  onSubmit: (values: APIKeyInput) => Promise<void>
}

/**
 * A credential for the public REST API.
 *
 * The scope is one domain, or every one of them: a key that can reach something
 * it was never needed for is how a leaked script becomes a bigger problem than it
 * has to be.
 *
 * Presented as a side sheet like every other form, so the list behind it stays
 * visible and the sheet itself carries a description for assistive technology.
 */
export function APIKeyDialog({ open, onOpenChange, apiKey, saving, onSubmit }: APIKeyDialogProps) {
  const { t } = useTranslation()
  const schema = useMemo(() => keySchema(t), [t])
  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: EMPTY,
  })

  useEffect(() => {
    if (open) form.reset(valuesFor(apiKey))
  }, [open, apiKey, form])

  const accountId = form.watch('account_id')

  const accounts = useQuery({
    queryKey: ['accounts'],
    queryFn: () => listAccounts(),
    enabled: open,
  })
  // Read for the account the key would work through: the pair is what the API
  // stores, and a domain of another account can never be reached by this key.
  const domains = useQuery({
    queryKey: ['domains', accountId],
    queryFn: () => listDomains(accountId || undefined),
    enabled: open && accountId > 0,
  })

  function submit(values: FormValues) {
    void onSubmit({
      name: values.name,
      domain: values.domain,
      account_id: values.account_id,
      enabled: values.enabled,
    })
  }

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent className='w-full gap-0 p-0 sm:max-w-xl'>
        <SheetHeader className='pe-10'>
          <SheetTitle>{apiKey ? t('apiKeys.editTitle') : t('apiKeys.createKey')}</SheetTitle>
          <SheetDescription>{t('apiKeys.dialogHint')}</SheetDescription>
        </SheetHeader>

        <Form {...form}>
          <form onSubmit={form.handleSubmit(submit)} className='flex min-h-0 flex-1 flex-col'>
            <div className='min-h-0 flex-1 space-y-6 overflow-y-auto p-4'>
              <FormField
                control={form.control}
                name='name'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('common.name')}</FormLabel>
                    <FormControl>
                      <Input placeholder={t('apiKeys.namePlaceholder')} {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name='domain'
                render={({ field }) => (
                  <FormItem>
                    <div className='flex items-center gap-1.5'>
                      <FormLabel>{t('ui.domain')}</FormLabel>
                      <FieldHelp field={t('ui.domain')}>
                        {field.value === API_KEY_ANY_DOMAIN
                          ? t('apiKeys.scopeEveryDomain')
                          : t('apiKeys.scopeOneDomain')}
                      </FieldHelp>
                    </div>
                    <Select name={field.name} value={field.value} onValueChange={field.onChange}>
                      <FormControl>
                        <SelectTrigger className='w-full'>
                          <SelectValue placeholder={t('apiKeys.domainPlaceholder')} />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        <SelectItem value={API_KEY_ANY_DOMAIN}>
                          {t('apiKeys.everyDomain')}
                        </SelectItem>
                        {(domains.data ?? []).map((domain) => (
                          <SelectItem key={domain.name} value={domain.name}>
                            {domain.name}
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
                name='account_id'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t('ui.account')}</FormLabel>
                    <Select
                      name={field.name}
                      value={field.value ? String(field.value) : ''}
                      onValueChange={(value) => {
                        field.onChange(Number(value))
                        // A named scope has to be a domain of that account, so
                        // the one picked for the previous account is dropped; the
                        // wildcard covers any account and stays.
                        if (form.getValues('domain') !== API_KEY_ANY_DOMAIN) {
                          form.setValue('domain', '')
                        }
                      }}
                    >
                      <FormControl>
                        <SelectTrigger className='w-full'>
                          <SelectValue placeholder={t('apiKeys.accountPlaceholder')} />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        {(accounts.data ?? []).map((account) => (
                          <SelectItem key={account.id} value={String(account.id)}>
                            {account.name}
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
                {apiKey ? t('common.save') : t('apiKeys.createKey')}
              </Button>
            </SheetFooter>
          </form>
        </Form>
      </SheetContent>
    </Sheet>
  )
}
