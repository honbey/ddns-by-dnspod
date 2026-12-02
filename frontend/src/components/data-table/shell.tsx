import { type CSSProperties, type ReactNode, useRef } from 'react'
import { type Table, flexRender } from '@tanstack/react-table'
import {
  Table as TableComponent,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Skeleton } from '@/components/ui/skeleton'
import { EmptyState } from '@/components/ui/empty-state'
import { cn } from '@/lib/utils'

type DataTableShellProps<TData> = {
  table: Table<TData>
  /** Shows skeleton rows instead of the body. */
  loading: boolean
  /** Shown in the one empty row; the feature decides which wording fits. */
  empty: ReactNode
  /** Rendered under the table: pagination, a note, or nothing. */
  footer?: ReactNode
}

/** One loading height for every list, so a page does not jump between tables. */
const SKELETON_ROWS = 4

/**
 * The markup every list table shares: header rendering, the loading skeleton,
 * the empty row and the footer slot. Column definitions, toolbars and bulk
 * actions stay in the feature, because those legitimately differ.
 */
export function DataTableShell<TData>({
  table,
  loading,
  empty,
  footer,
}: DataTableShellProps<TData>) {
  // The skeleton and the empty row must span what the body actually renders,
  // not the columns that happen to be hidden by the view options.
  const columns = table.getVisibleLeafColumns()
  const rows = table.getRowModel().rows
  const showEmptyState = !loading && rows.length === 0
  // Only the first batch of real rows enters once. The skeleton owns the body
  // while loading, so there is nothing to snapshot until it leaves; a render
  // that gets discarded under concurrent mode can only change which ids enter.
  const initialRows = useRef<Set<string> | null>(null)
  if (!loading && rows.length > 0 && initialRows.current === null) {
    initialRows.current = new Set(rows.map((row) => row.id))
  }
  return (
    <div className='flex min-h-0 flex-1 flex-col'>
      <TableComponent
        containerClassName='min-h-0 flex-1 rounded-md border'
        className={showEmptyState ? 'h-full' : undefined}
      >
        <TableHeader sticky>
          {table.getHeaderGroups().map((headerGroup) => (
            <TableRow key={headerGroup.id}>
              {headerGroup.headers.map((header) => (
                <TableHead
                  key={header.id}
                  colSpan={header.colSpan}
                  // The sort is drawn as an arrow by the header button, which
                  // a screen reader never sees.
                  aria-sort={
                    header.column.getIsSorted() === 'asc'
                      ? 'ascending'
                      : header.column.getIsSorted() === 'desc'
                        ? 'descending'
                        : undefined
                  }
                  className={cn(
                    header.column.columnDef.meta?.className,
                    header.column.columnDef.meta?.thClassName
                  )}
                >
                  {header.isPlaceholder
                    ? null
                    : flexRender(header.column.columnDef.header, header.getContext())}
                </TableHead>
              ))}
            </TableRow>
          ))}
        </TableHeader>
        <TableBody className={showEmptyState ? 'h-full' : undefined}>
          {loading ? (
            Array.from({ length: SKELETON_ROWS }).map((_, rowIndex) => (
              <TableRow key={`skeleton-${rowIndex}`}>
                {columns.map((column) => (
                  <TableCell key={column.id}>
                    <Skeleton className='h-5 w-full' />
                  </TableCell>
                ))}
              </TableRow>
            ))
          ) : rows.length ? (
            rows.map((row, index) => (
              <TableRow
                key={row.id}
                data-state={row.getIsSelected() ? 'selected' : undefined}
                className={initialRows.current?.has(row.id) ? 'reveal' : undefined}
                style={
                  initialRows.current?.has(row.id)
                    ? ({ '--reveal-delay': `${Math.min(index, 6) * 25}ms` } as CSSProperties)
                    : undefined
                }
              >
                {row.getVisibleCells().map((cell) => (
                  <TableCell
                    key={cell.id}
                    className={cn(
                      cell.column.columnDef.meta?.className,
                      cell.column.columnDef.meta?.tdClassName
                    )}
                  >
                    {flexRender(cell.column.columnDef.cell, cell.getContext())}
                  </TableCell>
                ))}
              </TableRow>
            ))
          ) : (
            <TableRow className='h-full'>
              <TableCell colSpan={columns.length} className='h-full text-center align-middle'>
                <EmptyState inline message={empty} />
              </TableCell>
            </TableRow>
          )}
        </TableBody>
      </TableComponent>
      {footer}
    </div>
  )
}
