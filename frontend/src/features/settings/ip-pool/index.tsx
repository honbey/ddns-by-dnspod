import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Network } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { handleServerError } from '@/lib/handle-server-error'
import { type IPSource, type IPSourceInput } from '@/lib/types'
import { Header } from '@/components/layout/header'
import { Main } from '@/components/layout/main'
import { PageHeading } from '@/components/layout/page-heading'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { AddIcon } from '@/components/icons/add-icon'
import { ErrorState } from '@/components/error-state'
import { createIPSource, deleteIPSource, listIPSources, updateIPSource } from './api'
import { IPSourceDialog } from './ip-source-dialog'
import { IPSourceTable, type IPSourceRowActions } from './ip-source-table'

/** The detection sources this host probes for its public address, as one table. */
export function SettingsIPPool() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const query = useQuery({ queryKey: ['ip-sources'], queryFn: listIPSources })
  const sources = query.data ?? []

  const [editing, setEditing] = useState<IPSource | null>(null)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [removing, setRemoving] = useState<IPSource[] | null>(null)

  const invalidate = () => queryClient.invalidateQueries({ queryKey: ['ip-sources'] })

  const { mutateAsync: save, isPending: saving } = useMutation({
    mutationFn: async ({ id, input }: { id?: number; input: IPSourceInput }) =>
      id ? updateIPSource(id, input) : createIPSource(input),
    onSuccess: async () => {
      await invalidate()
      setDialogOpen(false)
      toast.success(t('ipPool.saved'))
    },
    onError: (error) => handleServerError(error, t('ipPool.saveFailed')),
  })

  const { mutateAsync: toggle } = useMutation({
    mutationFn: (source: IPSource) =>
      updateIPSource(source.id, {
        name: source.name,
        url: source.url,
        family: source.family,
        path: source.path ?? '',
        comment: source.comment ?? '',
        status: !source.status,
      }),
    onSuccess: async (_updated, source) => {
      await invalidate()
      toast.success(t(source.status ? 'ipPool.switchedOff' : 'ipPool.switchedOn'))
    },
    onError: (error) => handleServerError(error, t('ipPool.saveFailed')),
  })

  const { mutateAsync: remove, isPending: removingPending } = useMutation({
    mutationFn: async (selected: IPSource[]) => {
      // Every row is deleted on its own, so one refusal (the last enabled
      // source) must not leave the rest of the selection behind: the rows
      // that could go are gone and the ones that could not are named.
      const failed: string[] = []
      for (const source of selected) {
        try {
          await deleteIPSource(source.id)
        } catch {
          failed.push(source.name)
        }
      }
      if (failed.length > 0) {
        throw new Error(t('ipPool.removeFailedNames', { names: failed.join(', ') }))
      }
    },
    onSuccess: async () => {
      await invalidate()
      setRemoving(null)
      toast.success(t('ipPool.removed'))
    },
    onError: (error) => handleServerError(error, t('ipPool.removeFailed')),
  })

  const actions = useMemo<IPSourceRowActions>(
    () => ({
      onEdit: (source) => {
        setEditing(source)
        setDialogOpen(true)
      },
      onToggle: (source) => toggle(source),
      onDelete: (source) => setRemoving([source]),
    }),
    [toggle]
  )

  return (
    <>
      <Header fixed>
        <Search className='me-auto' />
        <ThemeSwitch />
        <ProfileDropdown />
      </Header>

      <Main className='flex flex-1 flex-col gap-4'>
        <PageHeading
          title={t('nav.ipPool')}
          subtitle={t('ipPool.subtitle')}
          actions={
            <Button
              size='sm'
              onClick={() => {
                setEditing(null)
                setDialogOpen(true)
              }}
            >
              <AddIcon icon={Network} />
              {t('ipPool.add')}
            </Button>
          }
        />

        {query.isError ? (
          <ErrorState onRetry={() => void query.refetch()} />
        ) : (
          <IPSourceTable
            data={sources}
            loading={query.isPending}
            actions={actions}
            onBulkDelete={setRemoving}
          />
        )}
      </Main>

      <IPSourceDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        source={editing}
        saving={saving}
        onSubmit={async (input) => {
          try {
            await save({ id: editing?.id, input })
          } catch {
            // The global mutation handler already reported it; keep the dialog open.
          }
        }}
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
            : t('ipPool.removeMany', { count: removing?.length ?? 0 })
        }
        desc={t('ipPool.removeDescription')}
        confirmText={t('common.delete')}
        handleConfirm={() => void remove(removing ?? []).catch(() => {})}
      />
    </>
  )
}
