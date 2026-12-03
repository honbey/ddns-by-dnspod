import { useEffect, useState } from 'react'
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
import { Trash2 } from 'lucide-react'
import { type DnsRecord, type Group } from '@/lib/types'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  DataTableBulkActions,
  DataTablePagination,
  DataTableShell,
  DataTableToolbar,
} from '@/components/data-table'
import { useTranslation } from 'react-i18next'
import { useRecordsColumns, type RecordRowActions } from './records-columns'

/**
 * The stable record types, offered as filters. A hand-written list because the
 * values come back per row, and a faceted list of a thousand rows would offer
 * duplicates.
 */
const TYPE_OPTIONS = [
  { label: 'A', value: 'A' },
  { label: 'AAAA', value: 'AAAA' },
  { label: 'CNAME', value: 'CNAME' },
  { label: 'MX', value: 'MX' },
  { label: 'TXT', value: 'TXT' },
]

type RecordsTableProps = {
  data: DnsRecord[]
  loading: boolean
  /** The domain's record groups, for the filter above the table. */
  groups: Group[]
  /** 0 shows every group. */
  groupId: number
  onGroupChange: (groupId: number) => void
  actions: RecordRowActions
  onBulkDelete: (records: DnsRecord[]) => void
  onBulkMove: (ids: number[], groupId: number) => void
  movePending: boolean
  selectionResetToken: number
}

const ALL_GROUPS = '0'

export function RecordsTable({
  data,
  loading,
  groups,
  groupId,
  onGroupChange,
  actions,
  onBulkDelete,
  onBulkMove,
  movePending,
  selectionResetToken,
}: RecordsTableProps) {
  const [rowSelection, setRowSelection] = useState({})
  useEffect(() => setRowSelection({}), [selectionResetToken])
  const [sorting, setSorting] = useState<SortingState>([{ id: 'sub_domain', desc: false }])
  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>({})
  const [globalFilter, setGlobalFilter] = useState('')

  const { t } = useTranslation()
  const columns = useRecordsColumns(actions)
  const statusOptions = [
    { label: t('status.enabled'), value: 'on' },
    { label: t('status.disabled'), value: 'off' },
  ]

  const table = useReactTable({
    data,
    columns,
    getRowId: (row) => String(row.record_id),
    state: { sorting, columnVisibility, globalFilter, rowSelection },
    enableRowSelection: true,
    onRowSelectionChange: setRowSelection,
    onSortingChange: setSorting,
    onColumnVisibilityChange: setColumnVisibility,
    onGlobalFilterChange: setGlobalFilter,
    globalFilterFn: (row, _columnId, filterValue) => {
      const needle = String(filterValue).toLowerCase()
      const record = row.original
      return [record.sub_domain, record.record_type, record.value, record.line]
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

  const selectedRows = table.getFilteredSelectedRowModel().rows

  return (
    <div
      className={cn('max-sm:has-[div[role="toolbar"]]:mb-16', 'flex min-h-0 flex-1 flex-col gap-4')}
    >
      <DataTableToolbar
        table={table}
        searchPlaceholder={t('table.filter')}
        filters={[
          { columnId: 'record_type', title: t('ui.type'), options: TYPE_OPTIONS },
          {
            columnId: 'status',
            title: t('ui.status'),
            options: statusOptions,
          },
        ]}
      >
        {/* A request parameter rather than a column filter: the listing cannot
            say which group a record is in, so only one group can be asked for
            at a time. */}
        <Select
          value={String(groupId)}
          onValueChange={(value) => onGroupChange(Number(value))}
          disabled={groups.length === 0}
        >
          <SelectTrigger className='h-8 w-40' aria-label={t('records.groupLabel')}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={ALL_GROUPS}>{t('records.groupAll')}</SelectItem>
            {groups.map((group) => (
              <SelectItem key={group.id} value={String(group.id)}>
                {group.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </DataTableToolbar>
      <DataTableShell
        table={table}
        loading={loading}
        empty={data.length === 0 ? t('records.empty') : t('common.nothingMatches')}
        footer={<DataTablePagination table={table} className='mt-auto' />}
      />
      <DataTableBulkActions table={table} entityName={t('entity.record')}>
        {/* One-shot action: the value never sticks, so the placeholder stays. */}
        <Select
          value=''
          onValueChange={(value) => {
            onBulkMove(
              selectedRows.map((row) => row.original.record_id),
              Number(value)
            )
          }}
          disabled={movePending}
        >
          <SelectTrigger className='h-8 w-40' aria-label={t('records.moveToGroup')}>
            <SelectValue placeholder={t('records.moveToGroup')} />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value='0'>{t('records.groupDefault')}</SelectItem>
            {groups.map((group) => (
              <SelectItem key={group.id} value={String(group.id)}>
                {group.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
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
