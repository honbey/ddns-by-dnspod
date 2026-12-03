import { useState } from 'react'
import {
  type SortingState,
  type VisibilityState,
  getCoreRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { Power, PowerOff, Trash2 } from 'lucide-react'
import { type APIKey } from '@/lib/types'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  DataTableBulkActions,
  DataTablePagination,
  DataTableShell,
  DataTableToolbar,
} from '@/components/data-table'
import { useTranslation } from 'react-i18next'
import { useApiKeysColumns, type APIKeyRowActions } from './api-keys-columns'

type APIKeysTableProps = {
  data: APIKey[]
  loading: boolean
  actions: APIKeyRowActions
  accountNames: Map<number, string>
  onBulkSetEnabled: (keys: APIKey[], enabled: boolean) => void
  onBulkDelete: (keys: APIKey[]) => void
}

/** Credentials issued to scripts. */
export function APIKeysTable({
  data,
  loading,
  actions,
  accountNames,
  onBulkSetEnabled,
  onBulkDelete,
}: APIKeysTableProps) {
  const [rowSelection, setRowSelection] = useState({})
  const [sorting, setSorting] = useState<SortingState>([{ id: 'name', desc: false }])
  // 'enabled' is the column id; 'state' matched nothing, so the column stayed
  // visible and the toggle in the toolbar never reflected it.
  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>({
    enabled: false,
  })
  const [globalFilter, setGlobalFilter] = useState('')

  const { t } = useTranslation()
  const columns = useApiKeysColumns(actions, accountNames)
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
      const key = row.original
      return [key.name, key.domain, key.key_prefix].join(' ').toLowerCase().includes(needle)
    },
    getCoreRowModel: getCoreRowModel(),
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
          {
            columnId: 'enabled',
            title: t('ui.status'),
            options: stateOptions,
          },
        ]}
      />
      <DataTableShell
        table={table}
        loading={loading}
        empty={data.length === 0 ? t('apiKeys.empty') : t('common.nothingMatches')}
        footer={<DataTablePagination table={table} className='mt-auto' />}
      />
      <DataTableBulkActions table={table} entityName={t('entity.key')}>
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
