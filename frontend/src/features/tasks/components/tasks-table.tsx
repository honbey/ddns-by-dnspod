import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  type SortingState,
  type VisibilityState,
  getCoreRowModel,
  getFacetedRowModel,
  getFacetedUniqueValues,
  getFilteredRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { Play, Power, PowerOff, Trash2 } from 'lucide-react'
import { type DDNSTask } from '@/lib/types'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  DataTableBulkActions,
  DataTablePagination,
  DataTableShell,
  DataTableToolbar,
} from '@/components/data-table'
import { useTasksColumns, type TaskRowActions } from './tasks-columns'

const typeOptions = [
  { label: 'A', value: 'A' },
  { label: 'AAAA', value: 'AAAA' },
]

type TasksTableProps = {
  data: DDNSTask[]
  loading: boolean
  accountNames: Map<number, string>
  actions: TaskRowActions
  onBulkRun: (tasks: DDNSTask[]) => void
  onBulkSetEnabled: (tasks: DDNSTask[], enabled: boolean) => void
  onBulkDelete: (tasks: DDNSTask[]) => void
}

/** Every host this deployment keeps up to date. */
export function TasksTable({
  data,
  loading,
  accountNames,
  actions,
  onBulkRun,
  onBulkSetEnabled,
  onBulkDelete,
}: TasksTableProps) {
  const [rowSelection, setRowSelection] = useState({})
  const [sorting, setSorting] = useState<SortingState>([{ id: 'host', desc: false }])
  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>({})
  const [globalFilter, setGlobalFilter] = useState('')

  const { t } = useTranslation()
  const columns = useTasksColumns(actions, accountNames)
  const stateOptions = [
    { label: t('status.enabled'), value: 'on' },
    { label: t('status.disabled'), value: 'off' },
  ]

  const table = useReactTable({
    data,
    columns,
    getRowId: (row) => String(row.id),
    state: { sorting, columnVisibility, globalFilter, rowSelection },
    enableRowSelection: true,
    onRowSelectionChange: setRowSelection,
    onSortingChange: setSorting,
    onColumnVisibilityChange: setColumnVisibility,
    onGlobalFilterChange: setGlobalFilter,
    globalFilterFn: (row, _columnId, filterValue) => {
      const needle = String(filterValue).toLowerCase()
      const task = row.original
      return (
        task.hosts.some((host) => `${host}.${task.domain}`.toLowerCase().includes(needle)) ||
        task.domain.toLowerCase().includes(needle) ||
        task.current_ip.includes(needle) ||
        task.cron_expr.toLowerCase().includes(needle) ||
        (task.last_message ?? '').toLowerCase().includes(needle)
      )
    },
    getCoreRowModel: getCoreRowModel(),
    getFacetedRowModel: getFacetedRowModel(),
    getFacetedUniqueValues: getFacetedUniqueValues(),
    getFilteredRowModel: getFilteredRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    getSortedRowModel: getSortedRowModel(),
  })

  const selectedRows = table.getFilteredSelectedRowModel().rows

  return (
    <div
      className={cn('max-sm:has-[div[role="toolbar"]]:mb-16', 'flex min-h-0 flex-1 flex-col gap-4')}
    >
      <DataTableToolbar
        table={table}
        searchPlaceholder={t('table.filter')}
        filters={[
          { columnId: 'record_type', title: t('ui.type'), options: typeOptions },
          { columnId: 'enabled', title: t('ui.status'), options: stateOptions },
        ]}
      />
      <DataTableShell
        table={table}
        loading={loading}
        empty={data.length === 0 ? t('tasks.empty') : t('common.nothingMatches')}
        footer={<DataTablePagination table={table} className='mt-auto' />}
      />
      <DataTableBulkActions table={table} entityName={t('entity.task')}>
        <Button
          variant='outline'
          size='sm'
          onClick={() => onBulkRun(selectedRows.map((row) => row.original))}
        >
          <Play />
          {t('common.run')}
        </Button>
        <Button
          variant='outline'
          size='sm'
          onClick={() =>
            onBulkSetEnabled(
              selectedRows.map((row) => row.original),
              false
            )
          }
        >
          <PowerOff />
          {t('ui.disable')}
        </Button>
        <Button
          variant='outline'
          size='sm'
          onClick={() =>
            onBulkSetEnabled(
              selectedRows.map((row) => row.original),
              true
            )
          }
        >
          <Power />
          {t('ui.enable')}
        </Button>
        <Button
          variant='destructive'
          size='sm'
          onClick={() => onBulkDelete(selectedRows.map((row) => row.original))}
        >
          <Trash2 />
          {t('common.delete')}
        </Button>
      </DataTableBulkActions>
    </div>
  )
}
