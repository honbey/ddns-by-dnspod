import type { ReactNode } from 'react'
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
  return (
    <>
      <div className='overflow-hidden rounded-md border'>
        <TableComponent>
          <TableHeader>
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
          <TableBody>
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
            ) : table.getRowModel().rows.length ? (
              table.getRowModel().rows.map((row) => (
                <TableRow key={row.id} data-state={row.getIsSelected() ? 'selected' : undefined}>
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
              <TableRow>
                <TableCell
                  colSpan={columns.length}
                  className='text-muted-foreground h-24 text-center'
                >
                  {empty}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </TableComponent>
      </div>
      {footer}
    </>
  )
}
