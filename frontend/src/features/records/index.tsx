import { useEffect, useMemo, useState } from 'react'
import { Link, useParams, useSearch } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { FileText, Folder, Layers } from 'lucide-react'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'
import {
  batchCreateRecords,
  batchDeleteRecords,
  createRecord,
  deleteRecord,
  listAllRecords,
  listRecordGroups,
  moveRecordsToGroup,
  setRecordStatus,
  type RecordInput,
  updateRecord,
} from '@/features/records/api'
import { handleServerError } from '@/lib/handle-server-error'
import { finishRemoval } from '@/lib/dialogs'
import { swallowReportedError } from '@/lib/query-client'
import { fitsOneBatch, MAX_BATCH_ITEMS } from '@/lib/limits'
import { type DnsRecord } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { AddIcon } from '@/components/icons/add-icon'
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from '@/components/ui/breadcrumb'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { Header } from '@/components/layout/header'
import { Main } from '@/components/layout/main'
import { ErrorState } from '@/components/error-state'
import { PageHeading } from '@/components/layout/page-heading'
import { ProfileDropdown } from '@/components/profile-dropdown'
import { Search } from '@/components/search'
import { ThemeSwitch } from '@/components/theme-switch'
import { GroupDialog } from './components/group-dialog'
import { BatchDialog, RecordDialog } from './components/record-dialog'
import { type RecordRowActions } from './components/records-columns'
import { RecordsTable } from './components/records-table'

/**
 * The records of one domain.
 *
 * Everything here reaches DNSPod the moment it is saved, which is why the
 * destructive actions ask first.
 */
export function Records() {
  const { t } = useTranslation()
  const { domain } = useParams({ from: '/_authenticated/domains/$domain' })
  // Missing means the default account, which is what the API answers with.
  const { account_id: accountId } = useSearch({
    from: '/_authenticated/domains/$domain',
  })
  const queryClient = useQueryClient()
  // 0 is "every group". The filter is a request parameter rather than a table
  // state, because the record listing does not report which group a record is
  // in - the provider can only answer about one group at a time.
  const [groupId, setGroupId] = useState(0)
  // The whole listing at once: the table filters and paginates client side, so
  // a round trip per filter change would only add latency - but the first page
  // alone is not the listing, and everything past it used to be unreachable.
  const recordsQuery = useQuery({
    queryKey: ['records', domain, accountId, groupId],
    queryFn: () => listAllRecords(domain, accountId, groupId),
  })
  const groupsQuery = useQuery({
    queryKey: ['record-groups', domain, accountId],
    queryFn: () => listRecordGroups(domain, accountId),
    // Local writes invalidate this query; a tab switch is not a reason to ask
    // again, and console-side changes appear within five minutes.
    staleTime: 5 * 60_000,
    refetchOnWindowFocus: false,
  })
  // The router reuses this component across domains, so a group picked under one
  // domain would otherwise filter the next one - where it may not even exist.
  useEffect(() => setGroupId(0), [domain, accountId])

  const [editing, setEditing] = useState<DnsRecord | null>(null)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [batchOpen, setBatchOpen] = useState(false)
  const [groupDialogOpen, setGroupDialogOpen] = useState(false)
  const [moveTarget, setMoveTarget] = useState<{ ids: number[]; groupId: number } | null>(null)
  const [selectionResetToken, setSelectionResetToken] = useState(0)
  const [removing, setRemoving] = useState<DnsRecord[] | null>(null)

  const records = recordsQuery.data?.items ?? []
  const total = recordsQuery.data?.total ?? 0
  // The provider's default group carries id 0 and must not appear as a second
  // "all groups" option or be editable.
  const groups = (groupsQuery.data ?? []).filter(
    (group) => group.id !== 0 && group.type !== 'system'
  )

  const invalidate = async () => {
    await Promise.all([
      queryClient.invalidateQueries({ queryKey: ['records', domain] }),
      queryClient.invalidateQueries({ queryKey: ['record-groups', domain] }),
      queryClient.invalidateQueries({ queryKey: ['domains'] }),
    ])
  }

  const { mutateAsync: save, isPending: saving } = useMutation({
    mutationFn: async (input: RecordInput) =>
      editing
        ? updateRecord(domain, editing.record_id, input, accountId)
        : createRecord(domain, input, accountId),
    onSuccess: async () => {
      await invalidate()
      setDialogOpen(false)
      toast.success(t('records.saved'))
    },
  })

  const { mutateAsync: toggle } = useMutation({
    mutationFn: (record: DnsRecord) =>
      setRecordStatus(domain, record.record_id, record.status !== 'ENABLE', accountId),
    onSuccess: async (_result, record) => {
      await invalidate()
      toast.success(t(record.status === 'ENABLE' ? 'records.switchedOff' : 'records.switchedOn'))
    },
  })

  const { mutateAsync: moveToGroup, isPending: movingToGroup } = useMutation({
    mutationFn: ({ ids, groupId }: { ids: number[]; groupId: number }) =>
      moveRecordsToGroup(domain, ids, groupId, accountId),
    onSuccess: (_result, variables) => {
      setMoveTarget(null)
      setSelectionResetToken((value) => value + 1)
      toast.success(t('records.recordsMoved', { count: variables.ids.length }))
      // A failed background refetch must not turn a completed move into an error.
      void invalidate().catch(() => undefined)
    },
    onError: (error: unknown) => handleServerError(error),
  })

  const { mutateAsync: removeSelected, isPending: removingPending } = useMutation({
    mutationFn: async (selected: DnsRecord[]) => {
      if (selected.length === 1) {
        await deleteRecord(domain, selected[0].record_id, accountId)
        return { deleted: 1, failed: 0 }
      }
      // One call rather than N, so a slip cannot leave half of them gone.
      const result = await batchDeleteRecords(
        domain,
        selected.map((record) => record.record_id),
        accountId
      )
      // A partial failure is a 200, not an error, so no handler anywhere sees
      // it: the count is the only thing that can reach the user, and a batch
      // that lost three of five did not "remove" them.
      return { deleted: result.deleted, failed: result.failed?.length ?? 0 }
    },
    onSuccess: ({ deleted, failed }) => {
      if ((deleted ?? 0) > 0) setSelectionResetToken((value) => value + 1)
      if (failed === 0) toast.success(t('records.removed'))
      else if (deleted === 0) toast.error(t('common.removeFailed'))
      else toast.warning(t('common.removedPartial', { deleted, failed }))
    },
    onSettled: () => finishRemoval(invalidate, () => setRemoving(null)),
  })

  const { mutate: createMany, isPending: creatingMany } = useMutation({
    mutationFn: (items: RecordInput[]) => batchCreateRecords(domain, items, accountId),
    onSuccess: async (result) => {
      await invalidate()
      setBatchOpen(false)
      const done = result.succeeded?.length ?? 0
      const failed = result.failed?.length ?? 0
      toast.success(
        failed
          ? t('records.createdPartial', { done, failed })
          : t('records.created', { count: done })
      )
    },
    onError: (error) => handleServerError(error, t('records.createFailed')),
  })

  const actions = useMemo<RecordRowActions>(
    () => ({
      onEdit: (record) => {
        setEditing(record)
        setDialogOpen(true)
      },
      onToggle: (record) => toggle(record),
      onDelete: (record) => setRemoving([record]),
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
          title={domain}
          subtitle={
            <div className='flex flex-wrap items-center gap-x-3 gap-y-1'>
              <Breadcrumb>
                <BreadcrumbList>
                  <BreadcrumbItem>
                    <BreadcrumbLink asChild>
                      <Link to='/domains'>{t('nav.domains')}</Link>
                    </BreadcrumbLink>
                  </BreadcrumbItem>
                  <BreadcrumbSeparator />
                  <BreadcrumbItem>
                    <BreadcrumbPage>{domain}</BreadcrumbPage>
                  </BreadcrumbItem>
                </BreadcrumbList>
              </Breadcrumb>
              <span className='text-xs text-muted-foreground'>
                {records.length < total
                  ? t('common.showingFirst', { shown: records.length, total })
                  : t('records.count', { count: total })}
              </span>
            </div>
          }
          actions={
            <>
              <Button size='sm' variant='outline' onClick={() => setGroupDialogOpen(true)}>
                <Folder className='size-4' />
                {t('records.manageGroups')}
              </Button>
              <Button size='sm' variant='outline' onClick={() => setBatchOpen(true)}>
                <Layers className='size-4' />
                {t('records.addToDdns')}
              </Button>
              <Button
                size='sm'
                onClick={() => {
                  setEditing(null)
                  setDialogOpen(true)
                }}
              >
                <AddIcon icon={FileText} plusPosition='top-left' />
                {t('records.addRecord')}
              </Button>
            </>
          }
        />

        {recordsQuery.isError && !recordsQuery.data ? (
          <ErrorState onRetry={() => void recordsQuery.refetch()} />
        ) : (
          <RecordsTable
            data={records}
            loading={recordsQuery.isPending}
            groups={groups}
            groupId={groupId}
            onGroupChange={setGroupId}
            actions={actions}
            onBulkDelete={(selected) => {
              // The API refuses a longer list, and a confirmation it cannot carry
              // out is worse than saying so now: the selection is still on screen
              // to narrow, which it is not once the call has come back a 400.
              if (!fitsOneBatch(selected.length)) {
                toast.error(
                  t('records.batchTooLarge', {
                    max: MAX_BATCH_ITEMS,
                    selected: selected.length,
                  })
                )
                return
              }
              setRemoving(selected)
            }}
            onBulkMove={(ids, targetGroupId) => {
              if (!fitsOneBatch(ids.length)) {
                toast.error(
                  t('records.batchTooLarge', { max: MAX_BATCH_ITEMS, selected: ids.length })
                )
                return
              }
              setMoveTarget({ ids, groupId: targetGroupId })
            }}
            movePending={movingToGroup}
            selectionResetToken={selectionResetToken}
          />
        )}
      </Main>

      <RecordDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        domain={domain}
        groups={groups}
        accountId={accountId}
        record={editing}
        saving={saving}
        onSubmit={async (input) => {
          await save(input).catch(swallowReportedError)
        }}
      />

      <GroupDialog
        open={groupDialogOpen}
        onOpenChange={setGroupDialogOpen}
        domain={domain}
        accountId={accountId}
        groups={groups}
        onChanged={invalidate}
        onDeleted={(id) => {
          if (groupId === id) setGroupId(0)
        }}
      />

      <BatchDialog
        open={batchOpen}
        onOpenChange={setBatchOpen}
        saving={creatingMany}
        onSubmit={(items) => {
          createMany(items)
        }}
      />

      <ConfirmDialog
        open={moveTarget !== null}
        onOpenChange={(open) => {
          if (!open) setMoveTarget(null)
        }}
        title={t('records.moveToGroupConfirm', { count: moveTarget?.ids.length ?? 0 })}
        desc={t('records.moveToGroupDescription')}
        isLoading={movingToGroup}
        handleConfirm={() => {
          if (moveTarget) void moveToGroup(moveTarget).catch(swallowReportedError)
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
            ? t('common.deleteOne', { name: removing[0]?.sub_domain ?? '' })
            : t('records.deleteMany', { count: removing?.length ?? 0 })
        }
        desc={t('records.deleteDescription')}
        confirmText={t('common.delete')}
        handleConfirm={() => void removeSelected(removing ?? []).catch(swallowReportedError)}
      />
    </>
  )
}
