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
import { type NotifyTemplate } from '@/lib/types'
import { DataTablePagination, DataTableShell, DataTableToolbar } from '@/components/data-table'
import { useTemplatesColumns, type TemplateRowActions } from './templates-columns'

type TemplatesTableProps = {
  data: NotifyTemplate[]
  loading: boolean
  actions: TemplateRowActions
}

export function TemplatesTable({ data, loading, actions }: TemplatesTableProps) {
  const { t } = useTranslation()
  const [sorting, setSorting] = useState<SortingState>([{ id: 'name', desc: false }])
  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>({})
  const [globalFilter, setGlobalFilter] = useState('')

  const columns = useTemplatesColumns(actions)

  const table = useReactTable({
    data,
    columns,
    getRowId: (row) => String(row.id),
    state: { sorting, columnVisibility, globalFilter },
    onSortingChange: setSorting,
    onColumnVisibilityChange: setColumnVisibility,
    onGlobalFilterChange: setGlobalFilter,
    globalFilterFn: (row, _columnId, filterValue) => {
      const needle = String(filterValue).toLowerCase()
      return [row.original.name, row.original.event].join(' ').toLowerCase().includes(needle)
    },
    getCoreRowModel: getCoreRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    getSortedRowModel: getSortedRowModel(),
  })

  return (
    <div className='flex min-h-0 flex-1 flex-col gap-4'>
      <DataTableToolbar table={table} searchPlaceholder={t('table.filter')} filters={[]} />
      <DataTableShell
        table={table}
        loading={loading}
        empty={data.length === 0 ? t('templates.empty') : t('common.nothingMatches')}
        footer={<DataTablePagination table={table} className='mt-auto' />}
      />
    </div>
  )
}
