import { getCoreRowModel, useReactTable, type PaginationState } from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'
import { type IPFamily } from '@/features/history/api'
import { type IPHistory } from '@/lib/types'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { DataTablePagination, DataTableShell } from '@/components/data-table'
import { TabActions } from '@/components/layout/tab-actions'
import { IPHistoryImport } from './ip-history-import'
import { useIPHistoryColumns } from './ip-history-columns'

const ALL_FAMILIES = 'all'

type IPHistoryTableProps = {
  data: IPHistory[]
  total: number
  page: number
  pageSize: number
  family: IPFamily | undefined
  loading: boolean
  onPageChange: (page: number) => void
  onPageSizeChange: (pageSize: number) => void
  onFamilyChange: (family: IPFamily | undefined) => void
}

/**
 * The table half of the address timeline.
 *
 * Pagination is the server's: the timeline has no natural upper bound once a
 * CSV is imported, and a client window would silently stop at whatever the
 * first request returned. The family filter is a query parameter for the same
 * reason - filtering one page would answer about that page, not the history.
 */
export function IPHistoryTable({
  data,
  total,
  page,
  pageSize,
  family,
  loading,
  onPageChange,
  onPageSizeChange,
  onFamilyChange,
}: IPHistoryTableProps) {
  const { t } = useTranslation()
  const columns = useIPHistoryColumns()

  const table = useReactTable({
    data,
    columns,
    getRowId: (row) => String(row.id),
    manualPagination: true,
    pageCount: Math.max(1, Math.ceil(total / pageSize)),
    state: { pagination: { pageIndex: page - 1, pageSize } },
    onPaginationChange: (updater) => {
      const current: PaginationState = { pageIndex: page - 1, pageSize }
      const next = typeof updater === 'function' ? updater(current) : updater
      if (next.pageSize !== current.pageSize) {
        onPageSizeChange(next.pageSize)
        return
      }
      onPageChange(next.pageIndex + 1)
    },
    getCoreRowModel: getCoreRowModel(),
  })

  return (
    <div className='flex min-h-0 flex-1 flex-col gap-4'>
      <TabActions>
        <IPHistoryImport />
      </TabActions>
      {/* Server-side filter, so it sits outside the client-side toolbar. */}
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <Select
          value={family ?? ALL_FAMILIES}
          onValueChange={(value) =>
            onFamilyChange(value === 'v4' || value === 'v6' ? value : undefined)
          }
        >
          <SelectTrigger className='h-8 w-32' aria-label={t('history.ipFamilyColumn')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL_FAMILIES}>{t('history.ipAllFamilies')}</SelectItem>
            <SelectItem value='v4'>IPv4</SelectItem>
            <SelectItem value='v6'>IPv6</SelectItem>
          </SelectContent>
        </Select>
      </div>
      <DataTableShell
        table={table}
        loading={loading}
        empty={family ? t('common.nothingMatches') : t('history.ipEmpty')}
        footer={<DataTablePagination table={table} totalRows={total} className='mt-auto' />}
      />
    </div>
  )
}
