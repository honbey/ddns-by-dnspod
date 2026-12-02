import { useState } from 'react'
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
import { type HistoryEntry } from '@/lib/types'
import {
  DataTablePagination,
  DataTableShell,
  DataTableToolbar,
  type FacetedOption,
} from '@/components/data-table'
import { useTranslation } from 'react-i18next'
import { useHistoryColumns } from './history-columns'

type HistoryTableProps = {
  data: HistoryEntry[]
  /** Every matching entry on the server, of which `data` is the newest slice. */
  total: number
  loading: boolean
  domainOptions: FacetedOption[]
}

export function HistoryTable({ data, total, loading, domainOptions }: HistoryTableProps) {
  const [sorting, setSorting] = useState<SortingState>([{ id: 'created_at', desc: true }])
  // 'domain' stays available to the filter without taking a column of its own
  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>({
    domain: false,
  })
  const [globalFilter, setGlobalFilter] = useState('')

  const { t } = useTranslation()
  // SKIP is never recorded, so it is not offered as a filter.
  const statusOptions: FacetedOption[] = [
    { label: t('common.resultOk'), value: 'OK' },
    { label: t('common.resultFail'), value: 'FAIL' },
  ]
  const columns = useHistoryColumns()

  const table = useReactTable({
    data,
    columns,
    // Keyed by id so a new sort does not re-key every row.
    getRowId: (row) => String(row.id),
    state: { sorting, columnVisibility, globalFilter },
    onSortingChange: setSorting,
    onColumnVisibilityChange: setColumnVisibility,
    onGlobalFilterChange: setGlobalFilter,
    globalFilterFn: (row, _columnId, filterValue) => {
      const needle = String(filterValue).toLowerCase()
      const entry = row.original
      return [entry.domain, entry.host, entry.old_ip, entry.new_ip, entry.message]
        .join(' ')
        .toLowerCase()
        .includes(needle)
    },
    getCoreRowModel: getCoreRowModel(),
    getFacetedRowModel: getFacetedRowModel(),
    getFacetedUniqueValues: getFacetedUniqueValues(),
    getFilteredRowModel: getFilteredRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    getSortedRowModel: getSortedRowModel(),
  })

  return (
    <div className='flex min-h-0 flex-1 flex-col gap-4'>
      <DataTableToolbar
        table={table}
        searchPlaceholder={t('table.filter')}
        filters={[
          {
            columnId: 'domain',
            title: t('ui.domain'),
            options: domainOptions,
          },
          {
            columnId: 'result',
            title: t('history.resultColumn'),
            options: statusOptions,
          },
        ]}
      />
      <DataTableShell
        table={table}
        loading={loading}
        empty={data.length === 0 ? t('history.empty') : t('common.nothingMatches')}
        footer={
          <>
            {/* The footer counts what this table loaded, not what the server
                holds: say so when the window is full and older entries were
                left behind. */}
            {total > data.length ? (
              <p className='text-muted-foreground text-xs'>
                {t('history.windowNotice', { shown: data.length, total })}
              </p>
            ) : null}
            <DataTablePagination table={table} className='mt-auto' />
          </>
        }
      />
    </div>
  )
}
