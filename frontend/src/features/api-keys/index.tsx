import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyRound } from 'lucide-react'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'
import { listAccounts } from '@/features/accounts/api'
import {
  createAPIKey,
  deleteAPIKey,
  listAPIKeys,
  type APIKeyInput,
  updateAPIKey,
} from '@/features/api-keys/api'
import { handleServerError } from '@/lib/handle-server-error'
import { finishRemoval } from '@/lib/dialogs'
import { BULK_ACTION_CONCURRENCY, deleteBounded, mapBounded } from '@/lib/lists'
import { swallowReportedError } from '@/lib/query-client'
import { type APIKey } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { AddIcon } from '@/components/icons/add-icon'
import { Header } from '@/components/layout/header'
import { Main } from '@/components/layout/main'
import { ErrorState } from '@/components/error-state'
import { PageHeading } from '@/components/layout/page-heading'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'
import { APIKeyCreatedDialog } from './components/api-key-created'
import { APIKeyDialog } from './components/api-key-dialog'
import { type APIKeyRowActions } from './components/api-keys-columns'
import { APIKeysTable } from './components/api-keys-table'

/**
 * Credentials for scripts.
 *
 * Created rather than edited into existence: the plaintext comes back once, at
 * creation, because only a prefix is stored.
 */
export function APIKeys() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const keys = useQuery({ queryKey: ['keys'], queryFn: listAPIKeys })
  const accounts = useQuery({ queryKey: ['accounts'], queryFn: () => listAccounts() })

  const [editing, setEditing] = useState<APIKey | null>(null)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [created, setCreated] = useState<{ name: string; domain: string; secret: string } | null>(
    null
  )
  const [removing, setRemoving] = useState<APIKey[] | null>(null)

  const accountNames = useMemo(
    () => new Map((accounts.data ?? []).map((account) => [account.id, account.name])),
    [accounts.data]
  )

  const invalidate = () => queryClient.invalidateQueries({ queryKey: ['keys'] })

  const { mutateAsync: save, isPending: saving } = useMutation({
    mutationFn: async ({ id, input }: { id?: number; input: APIKeyInput }) =>
      id ? updateAPIKey(id, input) : createAPIKey(input),
    onSuccess: async (result) => {
      await invalidate()
      setDialogOpen(false)
      if ('key' in result) {
        // The one moment the plaintext exists, so it is surfaced before the list
        // is even looked at again.
        setCreated({
          name: result.api_key.name,
          domain: result.api_key.domain,
          secret: result.key,
        })
        return
      }
      toast.success(t('apiKeys.saved'))
    },
  })

  const { mutateAsync: toggle } = useMutation({
    mutationFn: (apiKey: APIKey) => updateAPIKey(apiKey.id, { enabled: !apiKey.enabled }),
    onSuccess: async (_updated, apiKey) => {
      await invalidate()
      toast.success(t(apiKey.enabled ? 'apiKeys.switchedOff' : 'apiKeys.switchedOn'))
    },
    onError: (error) => handleServerError(error, t('apiKeys.switchFailed')),
  })

  const { mutateAsync: remove, isPending: removingPending } = useMutation({
    mutationFn: async (selected: APIKey[]) => {
      return deleteBounded(selected, (apiKey) => deleteAPIKey(apiKey.id))
    },
    onSuccess: ({ deleted, failed, firstError }) => {
      if (deleted === 0 && failed === 0) return
      if (failed === 0) toast.success(t('apiKeys.deleted'))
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

  const actions = useMemo<APIKeyRowActions>(
    () => ({
      onEdit: (apiKey) => {
        setEditing(apiKey)
        setDialogOpen(true)
      },
      onToggle: (apiKey) => toggle(apiKey),
      onDelete: (apiKey) => setRemoving([apiKey]),
    }),
    [toggle]
  )

  return (
    <>
      <Header>
        <Search className='me-auto' />
        <ThemeSwitch />
        <ProfileDropdown />
      </Header>

      <Main fixed className='flex min-h-0 flex-1 flex-col gap-4'>
        <PageHeading
          title={t('nav.apiKeys')}
          subtitle={t('apiKeys.subtitle')}
          actions={
            <Button
              size='sm'
              onClick={() => {
                setEditing(null)
                setDialogOpen(true)
              }}
            >
              <AddIcon icon={KeyRound} plusPosition='top-left' />
              {t('apiKeys.createKey')}
            </Button>
          }
        />

        {keys.isError && !keys.data ? (
          <ErrorState onRetry={() => void keys.refetch()} />
        ) : (
          <APIKeysTable
            data={keys.data ?? []}
            loading={keys.isPending}
            actions={actions}
            accountNames={accountNames}
            onBulkSetEnabled={(selected, enabled) =>
              void mapBounded(
                selected.filter((apiKey) => apiKey.enabled !== enabled),
                BULK_ACTION_CONCURRENCY,
                async (apiKey) => {
                  await toggle(apiKey).catch(swallowReportedError)
                }
              )
            }
            onBulkDelete={setRemoving}
          />
        )}
      </Main>

      <APIKeyDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        apiKey={editing}
        saving={saving}
        onSubmit={async (input) => {
          await save({ id: editing?.id, input }).catch(swallowReportedError)
        }}
      />

      <APIKeyCreatedDialog
        open={created !== null}
        onOpenChange={(open) => {
          if (!open) setCreated(null)
        }}
        domain={created?.domain ?? ''}
        secret={created?.secret ?? ''}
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
            : t('apiKeys.deleteMany', { count: removing?.length ?? 0 })
        }
        desc={t('apiKeys.deleteDescription')}
        confirmText={t('common.delete')}
        handleConfirm={() => void remove(removing ?? []).catch(swallowReportedError)}
      />
    </>
  )
}
