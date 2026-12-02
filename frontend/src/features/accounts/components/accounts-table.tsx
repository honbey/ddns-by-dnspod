import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  type SortingState,
  type VisibilityState,
  getCoreRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { CheckCircle2, Trash2 } from 'lucide-react'
import { type Account } from '@/lib/types'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  DataTableBulkActions,
  DataTablePagination,
  DataTableShell,
  DataTableToolbar,
} from '@/components/data-table'
import { useAccountsColumns, type AccountRowActions } from './accounts-columns'

type AccountsTableProps = {
  data: Account[]
  loading: boolean
  actions: AccountRowActions
  onBulkVerify: (accounts: Account[]) => void
  onBulkDelete: (accounts: Account[]) => void
}

export function AccountsTable({
  data,
  loading,
  actions,
  onBulkVerify,
  onBulkDelete,
}: AccountsTableProps) {
  const [rowSelection, setRowSelection] = useState({})
  const [sorting, setSorting] = useState<SortingState>([{ id: 'name', desc: false }])
  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>({})
  const [globalFilter, setGlobalFilter] = useState('')

  const columns = useAccountsColumns(actions)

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
      const account = row.original
      return [account.name, account.secret_id, account.key_hint]
        .join(' ')
        .toLowerCase()
        .includes(needle)
    },
    getCoreRowModel: getCoreRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    getSortedRowModel: getSortedRowModel(),
  })

  const { t } = useTranslation()
  const selectedRows = table.getFilteredSelectedRowModel().rows

  return (
    <div
      className={cn('max-sm:has-[div[role="toolbar"]]:mb-16', 'flex min-h-0 flex-1 flex-col gap-4')}
    >
      <DataTableToolbar table={table} searchPlaceholder={t('table.filter')} filters={[]} />
      <DataTableShell
        table={table}
        loading={loading}
        empty={data.length === 0 ? t('accounts.empty') : t('common.nothingMatches')}
        footer={<DataTablePagination table={table} className='mt-auto' />}
      />
      <DataTableBulkActions table={table} entityName={t('entity.account')}>
        <Button
          variant='outline'
          size='sm'
          onClick={() => onBulkVerify(selectedRows.map((row) => row.original))}
        >
          <CheckCircle2 />
          {t('common.verify')}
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
