import { useMemo, useState } from 'react'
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
import { type Domain, type DomainGroup } from '@/lib/types'
import { DataTablePagination, DataTableShell, DataTableToolbar } from '@/components/data-table'
import { useTranslation } from 'react-i18next'
import { useDomainsColumns, type DomainRowActions } from './domains-columns'

type DomainsTableProps = {
  data: Domain[]
  loading: boolean
  actions: DomainRowActions
  /** Empty while the group list is loading or unavailable; the table still renders. */
  groups: DomainGroup[]
}

export function DomainsTable({ data, loading, actions, groups }: DomainsTableProps) {
  const [sorting, setSorting] = useState<SortingState>([{ id: 'name', desc: false }])
  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>({})
  const [globalFilter, setGlobalFilter] = useState('')

  const { t } = useTranslation()
  const groupNames = useMemo(() => new Map(groups.map((group) => [group.id, group.name])), [groups])
  const groupOptions = useMemo(
    () => groups.map((group) => ({ label: group.name, value: String(group.id) })),
    [groups]
  )
  const columns = useDomainsColumns(actions, groupNames)
  const statusOptions = [
    { label: t('status.enabled'), value: 'on' },
    { label: t('status.disabled'), value: 'off' },
  ]

  const table = useReactTable({
    data,
    columns,
    getRowId: (row) => String(row.domain_id),
    state: { sorting, columnVisibility, globalFilter },
    onSortingChange: setSorting,
    onColumnVisibilityChange: setColumnVisibility,
    onGlobalFilterChange: setGlobalFilter,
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
          { columnId: 'status', title: t('ui.status'), options: statusOptions },
          { columnId: 'group', title: t('domains.groupColumn'), options: groupOptions },
        ]}
      />
      <DataTableShell
        table={table}
        loading={loading}
        empty={data.length === 0 ? t('domains.empty') : t('common.nothingMatches')}
        footer={<DataTablePagination table={table} className='mt-auto' />}
      />
    </div>
  )
}
