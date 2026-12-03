import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ListChecks, Loader2, Play } from 'lucide-react'
import { toast } from 'sonner'
import { useTranslation } from 'react-i18next'
import { listAccounts } from '@/features/accounts/api'
import {
  createTask,
  deleteTask,
  listAllTasks,
  runTask,
  type TaskInput,
  updateTask,
} from '@/features/tasks/api'
import { handleServerError } from '@/lib/handle-server-error'
import { swallowReportedError } from '@/lib/query-client'
import { describeRunMessage } from '@/lib/describe-run-message'
import { BULK_ACTION_CONCURRENCY, deleteBounded, mapBounded } from '@/lib/lists'
import { useBulkProgress } from '@/lib/use-bulk-progress'
import { finishRemoval, submitAndKeepOpen } from '@/lib/dialogs'
import { type DDNSTask } from '@/lib/types'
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
import { TaskDialog } from './components/task-dialog'
import { type TaskRowActions } from './components/tasks-columns'
import { hostLabel } from './hosts'
import { TasksTable } from './components/tasks-table'

/** The API takes these fields; everything else on the task is derived. */
function asInput(task: DDNSTask): TaskInput {
  return {
    account_id: task.account_id,
    domain: task.domain,
    hosts: task.hosts,
    record_type: task.record_type,
    record_line: task.record_line,
    ttl: task.ttl,
    cron_expr: task.cron_expr,
    enabled: task.enabled,
    notify_on_change: task.notify_on_change,
  }
}

/**
 * The list of hosts this deployment keeps pointed at itself.
 *
 * Nothing here touches DNS directly: a change is saved to the store and the
 * schedule is rebuilt by the server, which is why "reload" never appears - it is
 * part of the write.
 */
export function Tasks() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  // Every task, not the first page: the table filters and paginates client
  // side, and "Run all" can only act on what the page actually holds.
  const tasksQuery = useQuery({
    queryKey: ['tasks', 'all'],
    queryFn: () => listAllTasks(),
  })
  const accountsQuery = useQuery({
    queryKey: ['accounts'],
    queryFn: () => listAccounts(),
  })

  const tasks = tasksQuery.data?.items ?? []
  const accountNames = useMemo(
    () => new Map((accountsQuery.data ?? []).map((account) => [account.id, account.name])),
    [accountsQuery.data]
  )

  const [editing, setEditing] = useState<DDNSTask | null>(null)
  const [dialogOpen, setDialogOpen] = useState(false)
  const [removing, setRemoving] = useState<DDNSTask[] | null>(null)

  const invalidate = () => queryClient.invalidateQueries({ queryKey: ['tasks'] })

  const { mutateAsync: save, isPending: saving } = useMutation({
    mutationFn: async ({ id, input }: { id?: number; input: TaskInput }) =>
      id === undefined ? createTask(input) : updateTask(id, input),
    onSuccess: async (saved) => {
      await invalidate()
      setDialogOpen(false)
      toast.success(t('tasks.saved', { host: hostLabel(saved) }))
    },
    onError: (error) => handleServerError(error, t('tasks.saveFailed')),
  })

  const { mutateAsync: toggle } = useMutation({
    mutationFn: (task: DDNSTask) =>
      updateTask(task.id, { ...asInput(task), enabled: !task.enabled }),
    onSuccess: async (task) => {
      await invalidate()
      toast.success(
        t(task.enabled ? 'tasks.enabledFor' : 'tasks.disabledFor', { host: hostLabel(task) })
      )
    },
  })

  const { mutate: run, mutateAsync: runAsync } = useMutation({
    mutationFn: (id: number) => runTask(id),
    onSuccess: async (result) => {
      await Promise.all([invalidate(), queryClient.invalidateQueries({ queryKey: ['history'] })])
      const task = tasks.find((item) => item.id === result.task_id)
      const host = task ? hostLabel(task) : `#${result.task_id}`
      if (result.status === 'FAIL') {
        // One failing host is what the toast is about; the count message the
        // server wraps around it would read as a second sentence.
        const failed = (result.records ?? []).find((row) => row.result === 'FAIL')
        toast.error(
          t('tasks.runFailedResult', {
            host,
            reason: describeRunMessage(t, failed?.message) || t('tasks.runFailedReason'),
          })
        )
        return
      }
      toast.success(
        result.changed
          ? t('tasks.runChangedCount', {
              host,
              count: (result.records ?? []).filter((row) => row.changed).length,
            })
          : t('tasks.runUnchanged', { host })
      )
    },
    // A manual run that fails on the wire has no other reporter: Run all
    // triggers one mutation per task, and without this the failures are silent.
    onError: (error, id) => {
      const task = tasks.find((item) => item.id === id)
      handleServerError(
        error,
        task ? t('tasks.runFailedOne', { host: hostLabel(task) }) : t('tasks.runFailedMany', { id })
      )
    },
  })

  const {
    progress: runProgress,
    start: startRun,
    tick: tickRun,
    clear: clearRun,
  } = useBulkProgress()

  const runMany = async (ids: number[]) => {
    if (ids.length === 0 || runProgress) return
    startRun(ids.length)
    await mapBounded(ids, BULK_ACTION_CONCURRENCY, async (id) => {
      try {
        await runAsync(id)
      } catch {
        // One failed task must not drain the pool and strand the rest.
      } finally {
        tickRun()
      }
    })
    clearRun()
  }

  const { mutateAsync: remove, isPending: removingPending } = useMutation({
    mutationFn: async (ids: number[]) => deleteBounded(ids, (id) => deleteTask(id)),
    onSuccess: ({ deleted, failed, firstError }) => {
      if (deleted === 0 && failed === 0) return
      if (failed === 0) toast.success(t('tasks.removed'))
      else if (deleted === 0) {
        // The first failure's own wording - in use, network, whatever - says
        // what a count cannot, so it wins over the generic refusal.
        if (firstError) handleServerError(firstError, t('tasks.removeFailed'))
        else toast.error(t('tasks.removeFailed'))
      } else {
        toast.warning(t('common.removedPartial', { deleted, failed }))
        if (firstError) handleServerError(firstError, t('tasks.removeFailed'))
      }
    },
    onSettled: () => finishRemoval(invalidate, () => setRemoving(null)),
  })

  const actions = useMemo<TaskRowActions>(
    () => ({
      onEdit: (task) => {
        setEditing(task)
        setDialogOpen(true)
      },
      onRun: (task) => run(task.id),
      onToggle: (task) => toggle(task),
      onDelete: (task) => setRemoving([task]),
    }),
    [run, toggle]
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
          title={t('nav.tasks')}
          subtitle={t('tasks.subtitle')}
          actions={
            <>
              <Button
                size='sm'
                variant='outline'
                disabled={runProgress !== null || tasks.length === 0}
                onClick={() => void runMany(tasks.map((task) => task.id))}
              >
                {runProgress ? (
                  <Loader2 className='size-4 animate-spin' />
                ) : (
                  <Play className='size-4' />
                )}
                {runProgress
                  ? t('tasks.running', { done: runProgress.done, total: runProgress.total })
                  : t('tasks.runAll')}
              </Button>
              <Button
                size='sm'
                onClick={() => {
                  setEditing(null)
                  setDialogOpen(true)
                }}
              >
                <AddIcon icon={ListChecks} plusPosition='top-left' />
                {t('tasks.add')}
              </Button>
            </>
          }
        />

        {tasksQuery.isError && !tasksQuery.data ? (
          <ErrorState onRetry={() => void tasksQuery.refetch()} />
        ) : (
          <TasksTable
            data={tasks}
            loading={tasksQuery.isPending}
            accountNames={accountNames}
            actions={actions}
            onBulkRun={(selected) => void runMany(selected.map((task) => task.id))}
            onBulkSetEnabled={(selected, enabled) =>
              void mapBounded(
                selected.filter((task) => task.enabled !== enabled),
                BULK_ACTION_CONCURRENCY,
                async (task) => {
                  await toggle(task).catch(swallowReportedError)
                }
              )
            }
            onBulkDelete={setRemoving}
          />
        )}
      </Main>

      <TaskDialog
        open={dialogOpen}
        onOpenChange={setDialogOpen}
        task={editing}
        saving={saving}
        onSubmit={(input) => submitAndKeepOpen(() => save({ id: editing?.id, input }))}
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
            ? t('common.deleteOne', { name: removing[0] ? hostLabel(removing[0]) : '' })
            : t('tasks.removeMany', { count: removing?.length ?? 0 })
        }
        desc={t('tasks.removeDescription')}
        confirmText={t('common.delete')}
        handleConfirm={() =>
          void remove((removing ?? []).map((task) => task.id)).catch(swallowReportedError)
        }
      />
    </>
  )
}
