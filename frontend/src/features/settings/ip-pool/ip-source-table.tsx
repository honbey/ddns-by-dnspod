import { useMemo, useState } from 'react'
import {
  type ColumnDef,
  type SortingState,
  type VisibilityState,
  getCoreRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { ArrowDown, ArrowUp, MoreHorizontal, Pencil, Send, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatTime } from '@/lib/format'
import { type IPSource } from '@/lib/types'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { selectColumn } from '@/components/data-table/select-column'
import {
  DataTableBulkActions,
  DataTableColumnHeader,
  DataTablePagination,
  DataTableShell,
  DataTableToolbar,
} from '@/components/data-table'
import { RowSwitch } from '@/components/data-table/row-switch'

export type IPSourceRowActions = {
  onEdit: (source: IPSource) => void
  onToggle: (source: IPSource) => Promise<unknown>
  onDelete: (source: IPSource) => void
  onTest: (source: IPSource) => void
  /** delta is -1 for up, +1 for down. */
  onMove: (source: IPSource, delta: -1 | 1) => void
}

function useIPSourceColumns(actions: IPSourceRowActions, order: IPSource[]): ColumnDef<IPSource>[] {
  const { t } = useTranslation()
  return useMemo(
    () => [
      selectColumn<IPSource>(t),
      {
        id: 'name',
        accessorFn: (source) => source.name,
        header: ({ column }) => <DataTableColumnHeader column={column} title={t('common.name')} />,
        cell: ({ row }) => (
          <span className='block truncate font-medium' title={row.original.name}>
            {row.original.name}
          </span>
        ),
        enableHiding: false,
      },
      {
        id: 'url',
        accessorFn: (source) => source.url,
        header: ({ column }) => (
          <DataTableColumnHeader column={column} title={t('ipPool.urlLabel')} />
        ),
        cell: ({ row }) => (
          <span className='block max-w-64 truncate font-mono text-xs' title={row.original.url}>
            {row.original.url}
          </span>
        ),
      },
      {
        id: 'family',
        accessorFn: (source) => source.family,
        filterFn: (row, id, value: string[]) => value.includes(row.getValue(id)),
        header: ({ column }) => (
          <DataTableColumnHeader column={column} title={t('ipPool.familyLabel')} />
        ),
        cell: ({ row }) => (
          <Badge variant='outline' className='font-mono'>
            IPv{row.original.family === 'v6' ? '6' : '4'}
          </Badge>
        ),
        meta: { className: 'w-24' },
      },
      {
        id: 'path',
        accessorFn: (source) => source.path,
        header: ({ column }) => (
          <DataTableColumnHeader column={column} title={t('ipPool.pathLabel')} />
        ),
        cell: ({ row }) =>
          row.original.path ? (
            <span className='block max-w-32 truncate font-mono text-xs' title={row.original.path}>
              {row.original.path}
            </span>
          ) : (
            <span className='text-muted-foreground text-xs'>{t('ipPool.pathText')}</span>
          ),
      },
      {
        id: 'health',
        accessorFn: (source) => (source.fail_count > 0 ? 'failing' : 'healthy'),
        header: ({ column }) => (
          <DataTableColumnHeader column={column} title={t('ipPool.healthLabel')} />
        ),
        cell: ({ row }) => {
          const source = row.original
          const failing = source.fail_count > 0
          return (
            <span className='flex flex-col gap-1' title={source.last_error || undefined}>
              <Badge variant={failing ? 'destructive' : 'secondary'}>
                {failing ? t('ipPool.failing', { count: source.fail_count }) : t('ipPool.healthy')}
              </Badge>
              <span className='text-muted-foreground whitespace-nowrap text-xs'>
                {source.last_success_at
                  ? t('ipPool.lastSuccess', { time: formatTime(source.last_success_at) })
                  : t('ipPool.neverProbed')}
              </span>
            </span>
          )
        },
        meta: { className: 'w-44' },
      },
      {
        id: 'enabled',
        accessorFn: (source) => (source.enabled ? 'on' : 'off'),
        filterFn: (row, id, value: string[]) => value.includes(row.getValue(id)),
        header: ({ column }) => <DataTableColumnHeader column={column} title={t('ui.status')} />,
        cell: ({ row }) => (
          <RowSwitch
            checked={row.original.enabled}
            onToggle={() => actions.onToggle(row.original)}
            label={t('ipPool.enabledLabel')}
          />
        ),
        meta: { className: 'w-20' },
      },
      {
        id: 'comment',
        accessorFn: (source) => source.comment,
        header: ({ column }) => (
          <DataTableColumnHeader column={column} title={t('ipPool.commentLabel')} />
        ),
        cell: ({ row }) => (
          <span
            className='text-muted-foreground block max-w-40 truncate text-xs'
            title={row.original.comment || undefined}
          >
            {row.original.comment || '-'}
          </span>
        ),
      },
      {
        id: 'actions',
        header: () => <span className='sr-only'>{t('common.openMenu')}</span>,
        cell: ({ row }) => {
          const source = row.original
          const position = order.findIndex((item) => item.id === source.id)
          return (
            <DropdownMenu modal={false}>
              <DropdownMenuTrigger asChild>
                <Button variant='ghost' size='icon' className='size-8'>
                  <MoreHorizontal className='size-4' />
                  <span className='sr-only'>{t('common.openMenu')}</span>
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align='end' className='w-44'>
                <DropdownMenuItem onClick={() => actions.onTest(source)}>
                  <Send />
                  {t('ipPool.test')}
                </DropdownMenuItem>
                <DropdownMenuItem
                  disabled={position <= 0}
                  onClick={() => actions.onMove(source, -1)}
                >
                  <ArrowUp />
                  {t('ipPool.moveUp')}
                </DropdownMenuItem>
                <DropdownMenuItem
                  disabled={position < 0 || position >= order.length - 1}
                  onClick={() => actions.onMove(source, 1)}
                >
                  <ArrowDown />
                  {t('ipPool.moveDown')}
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem onClick={() => actions.onEdit(source)}>
                  <Pencil />
                  {t('common.edit')}
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem variant='destructive' onClick={() => actions.onDelete(source)}>
                  <Trash2 />
                  {t('common.delete')}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          )
        },
        enableSorting: false,
        enableHiding: false,
        meta: { className: 'w-12' },
      },
    ],
    [actions, order, t]
  )
}

type IPSourceTableProps = {
  data: IPSource[]
  loading: boolean
  actions: IPSourceRowActions
  onBulkDelete: (sources: IPSource[]) => void
}

export function IPSourceTable({ data, loading, actions, onBulkDelete }: IPSourceTableProps) {
  const { t } = useTranslation()
  const [rowSelection, setRowSelection] = useState({})
  const [sorting, setSorting] = useState<SortingState>([])
  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>({})
  const [globalFilter, setGlobalFilter] = useState('')
  // The walk order, independent of the table's own sorting and filtering:
  // moving a row means swapping neighbours in the list the server stores.
  const order = useMemo(
    () => [...data].sort((a, b) => a.position - b.position || a.id - b.id),
    [data]
  )
  const columns = useIPSourceColumns(actions, order)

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
      const source = row.original
      return [source.name, source.url, source.path, source.comment]
        .join(' ')
        .toLowerCase()
        .includes(needle)
    },
    getCoreRowModel: getCoreRowModel(),
    getFilteredRowModel: getFilteredRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    getSortedRowModel: getSortedRowModel(),
  })

  return (
    <div
      className={cn('max-sm:has-[div[role="toolbar"]]:mb-16', 'flex min-h-0 flex-1 flex-col gap-4')}
    >
      <DataTableToolbar
        table={table}
        searchPlaceholder={t('table.filter')}
        filters={[
          {
            columnId: 'family',
            title: t('ipPool.familyLabel'),
            options: [
              { label: 'IPv4', value: 'v4' },
              { label: 'IPv6', value: 'v6' },
            ],
          },
          {
            columnId: 'enabled',
            title: t('ui.status'),
            options: [
              { label: t('status.enabled'), value: 'on' },
              { label: t('status.disabled'), value: 'off' },
            ],
          },
        ]}
      />
      <DataTableShell
        table={table}
        loading={loading}
        empty={data.length === 0 ? t('ipPool.empty') : t('common.nothingMatches')}
        footer={<DataTablePagination table={table} className='mt-auto' />}
      />
      <DataTableBulkActions table={table} entityName={t('entity.ipSource')}>
        <Button
          variant='destructive'
          size='sm'
          onClick={() =>
            onBulkDelete(table.getFilteredSelectedRowModel().rows.map((row) => row.original))
          }
        >
          <Trash2 />
          {t('common.delete')}
        </Button>
      </DataTableBulkActions>
    </div>
  )
}
