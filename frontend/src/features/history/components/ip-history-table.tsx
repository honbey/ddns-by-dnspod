import { useState } from 'react'
import {
  type ColumnFiltersState,
  type PaginationState,
  type VisibilityState,
  getCoreRowModel,
  getFacetedRowModel,
  getFacetedUniqueValues,
  getFilteredRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'
import { type IPFamily } from '@/features/history/api'
import { type IPHistory } from '@/lib/types'
import {
  DataTablePagination,
  DataTableShell,
  DataTableToolbar,
  type FacetedOption,
} from '@/components/data-table'
import { TabActions } from '@/components/layout/tab-actions'
import { IPHistoryImport } from './ip-history-import'
import { useIPHistoryColumns } from './ip-history-columns'

type IPHistoryTableProps = {
  data: IPHistory[]
  total: number
  page: number
  pageSize: number
  loading: boolean
  onPageChange: (page: number) => void
  onPageSizeChange: (pageSize: number) => void
  onFamilyChange: (family: IPFamily | undefined) => void
  onQueryChange: (query: string) => void
}

/**
 * The table half of the address timeline.
 *
 * Pagination is the server's: the timeline has no natural upper bound once a
 * CSV is imported, and a client window would silently stop at whatever the
 * first request returned. The family filter and the search box are query
 * parameters for the same reason - filtering one page would answer about that
 * page, not the history. Its toolbar matches the other lists so the page does
 * not read as a one-off.
 */
export function IPHistoryTable({
  data,
  total,
  page,
  pageSize,
  loading,
  onPageChange,
  onPageSizeChange,
  onFamilyChange,
  onQueryChange,
}: IPHistoryTableProps) {
  const { t } = useTranslation()
  const columns = useIPHistoryColumns()
  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>({})
  const [columnFilters, setColumnFilters] = useState<ColumnFiltersState>([])
  const [globalFilter, setGlobalFilter] = useState('')

  const familyOptions: FacetedOption[] = [
    { label: 'IPv4', value: 'v4' },
    { label: 'IPv6', value: 'v6' },
  ]

  const table = useReactTable({
    data,
    columns,
    getRowId: (row) => String(row.id),
    manualPagination: true,
    pageCount: Math.max(1, Math.ceil(total / pageSize)),
    state: {
      pagination: { pageIndex: page - 1, pageSize },
      columnVisibility,
      columnFilters,
      globalFilter,
    },
    onPaginationChange: (updater) => {
      const current: PaginationState = { pageIndex: page - 1, pageSize }
      const next = typeof updater === 'function' ? updater(current) : updater
      if (next.pageSize !== current.pageSize) {
        onPageSizeChange(next.pageSize)
        return
      }
      onPageChange(next.pageIndex + 1)
    },
    onColumnVisibilityChange: setColumnVisibility,
    onColumnFiltersChange: (updater) => {
      const next = typeof updater === 'function' ? updater(columnFilters) : updater
      setColumnFilters(next)
      // The family selection lives on the server query; the column filter is
      // only the control's state. Selecting both values means every family,
      // so only a single selection narrows the query.
      const selected = next.find((filter) => filter.id === 'family')?.value
      const values = Array.isArray(selected) ? selected : selected ? [selected] : []
      const value = values.length === 1 ? values[0] : undefined
      onFamilyChange(value === 'v4' || value === 'v6' ? value : undefined)
      onPageChange(1)
    },
    onGlobalFilterChange: (updater) => {
      const next = typeof updater === 'function' ? updater(globalFilter) : updater
      setGlobalFilter(next)
      // Send the trimmed value: the server trims too, so the query and the
      // "nothing matches" copy below cannot disagree over a stray space.
      onQueryChange(next.trim())
    },
    // The search is the server's; re-filtering the current page here would
    // disagree with rows the server matched outside this page.
    globalFilterFn: () => true,
    getCoreRowModel: getCoreRowModel(),
    getFacetedRowModel: getFacetedRowModel(),
    getFacetedUniqueValues: getFacetedUniqueValues(),
    getFilteredRowModel: getFilteredRowModel(),
  })

  // Every family selected leaves the server query unfiltered, so it is not an
  // active filter. Same for a whitespace-only search: the server ignores it.
  const selectedFamilies = columnFilters.find((filter) => filter.id === 'family')?.value
  const familyCount = Array.isArray(selectedFamilies)
    ? selectedFamilies.length
    : selectedFamilies
      ? 1
      : 0
  const hasActiveFilter =
    (familyCount > 0 && familyCount < familyOptions.length) || Boolean(globalFilter.trim())

  return (
    <div className='flex min-h-0 flex-1 flex-col gap-2'>
      <TabActions>
        <IPHistoryImport />
      </TabActions>
      <DataTableToolbar
        table={table}
        searchPlaceholder={t('table.filter')}
        filtered={hasActiveFilter}
        filters={[
          { columnId: 'family', title: t('history.ipFamilyColumn'), options: familyOptions },
        ]}
      />
      <DataTableShell
        table={table}
        loading={loading}
        empty={hasActiveFilter ? t('common.nothingMatches') : t('history.ipEmpty')}
        footer={<DataTablePagination table={table} totalRows={total} className='mt-auto' />}
      />
    </div>
  )
}
