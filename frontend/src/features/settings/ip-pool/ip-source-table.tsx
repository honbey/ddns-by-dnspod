import { useMemo, useState } from 'react'
import {
  type ColumnDef,
  type SortingState,
  type VisibilityState,
  flexRender,
  getCoreRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  useReactTable,
} from '@tanstack/react-table'
import { MoreHorizontal, Pencil, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { type IPSource } from '@/lib/types'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Skeleton } from '@/components/ui/skeleton'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import {
  DataTableColumnHeader,
  DataTablePagination,
  DataTableToolbar,
} from '@/components/data-table'
import { RowSwitch } from '@/components/data-table/row-switch'

export type IPSourceRowActions = {
  onEdit: (source: IPSource) => void
  onToggle: (source: IPSource) => Promise<unknown>
  onDelete: (source: IPSource) => void
}

function useIPSourceColumns(actions: IPSourceRowActions): ColumnDef<IPSource>[] {
  const { t } = useTranslation()
  return useMemo(
    () => [
      {
        id: 'select',
        header: ({ table }) => (
          <Checkbox
            checked={
              table.getIsAllPageRowsSelected() ||
              (table.getIsSomePageRowsSelected() && 'indeterminate')
            }
            onCheckedChange={(value) => table.toggleAllPageRowsSelected(!!value)}
            aria-label={t('common.selectAll')}
            className='translate-y-[2px]'
          />
        ),
        cell: ({ row }) => (
          <Checkbox
            checked={row.getIsSelected()}
            onCheckedChange={(value) => row.toggleSelected(!!value)}
            aria-label={t('common.selectRow')}
            className='translate-y-[2px]'
          />
        ),
        enableSorting: false,
        enableHiding: false,
        meta: { className: 'w-8' },
      },
      {
        id: 'name',
        accessorFn: (source) => source.name,
        header: ({ column }) => <DataTableColumnHeader column={column} title={t('common.name')} />,
        cell: ({ row }) => <span className='block truncate font-medium'>{row.original.name}</span>,
        enableHiding: false,
      },
      {
        id: 'url',
        accessorFn: (source) => source.url,
        header: ({ column }) => (
          <DataTableColumnHeader column={column} title={t('ipPool.urlLabel')} />
        ),
        cell: ({ row }) => (
          <span className='block max-w-64 truncate font-mono text-xs'>{row.original.url}</span>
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
            <span className='block max-w-32 truncate font-mono text-xs'>{row.original.path}</span>
          ) : (
            <span className='text-muted-foreground text-xs'>{t('ipPool.pathText')}</span>
          ),
      },
      {
        id: 'status',
        accessorFn: (source) => (source.status ? 'on' : 'off'),
        filterFn: (row, id, value: string[]) => value.includes(row.getValue(id)),
        header: ({ column }) => <DataTableColumnHeader column={column} title={t('ui.status')} />,
        cell: ({ row }) => (
          <RowSwitch
            checked={row.original.status}
            onToggle={() => actions.onToggle(row.original)}
            label={t('ipPool.statusLabel')}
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
          <span className='text-muted-foreground block max-w-40 truncate text-xs'>
            {row.original.comment || '-'}
          </span>
        ),
      },
      {
        id: 'actions',
        header: () => <span className='sr-only'>{t('common.openMenu')}</span>,
        cell: ({ row }) => {
          const source = row.original
          return (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant='ghost' className='h-8 w-8 p-0'>
                  <MoreHorizontal className='size-4' />
                  <span className='sr-only'>{t('common.openMenu')}</span>
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align='end'>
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
    [actions, t]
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
  const [sorting, setSorting] = useState<SortingState>([{ id: 'id', desc: false }])
  const [columnVisibility, setColumnVisibility] = useState<VisibilityState>({})
  const [globalFilter, setGlobalFilter] = useState('')
  const columns = useIPSourceColumns(actions)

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

  const selected = table.getFilteredSelectedRowModel().rows.map((row) => row.original)

  return (
    <div className='flex flex-1 flex-col gap-4'>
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
            columnId: 'status',
            title: t('ui.status'),
            options: [
              { label: t('status.enabled'), value: 'on' },
              { label: t('status.disabled'), value: 'off' },
            ],
          },
        ]}
      >
        {selected.length ? (
          <Button variant='destructive' size='sm' onClick={() => onBulkDelete(selected)}>
            <Trash2 />
            {t('common.delete')}
          </Button>
        ) : undefined}
      </DataTableToolbar>
      <div className='overflow-x-auto rounded-md border'>
        <Table>
          <TableHeader>
            {table.getHeaderGroups().map((group) => (
              <TableRow key={group.id}>
                {group.headers.map((header) => (
                  <TableHead key={header.id} className={header.column.columnDef.meta?.className}>
                    {header.isPlaceholder
                      ? null
                      : flexRender(header.column.columnDef.header, header.getContext())}
                  </TableHead>
                ))}
              </TableRow>
            ))}
          </TableHeader>
          <TableBody>
            {loading ? (
              Array.from({ length: 3 }).map((_, i) => (
                <TableRow key={`skeleton-${i}`}>
                  {columns.map((_, j) => (
                    <TableCell key={j}>
                      <Skeleton className='h-5 w-full' />
                    </TableCell>
                  ))}
                </TableRow>
              ))
            ) : table.getRowModel().rows.length ? (
              table.getRowModel().rows.map((row) => (
                <TableRow key={row.id}>
                  {row.getVisibleCells().map((cell) => (
                    <TableCell key={cell.id} className={cell.column.columnDef.meta?.className}>
                      {flexRender(cell.column.columnDef.cell, cell.getContext())}
                    </TableCell>
                  ))}
                </TableRow>
              ))
            ) : (
              <TableRow>
                <TableCell
                  colSpan={columns.length}
                  className='text-muted-foreground h-24 text-center'
                >
                  {data.length === 0 ? t('ipPool.empty') : t('common.nothingMatches')}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>
      <DataTablePagination table={table} className={cn('mt-auto')} />
    </div>
  )
}
