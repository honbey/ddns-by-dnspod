import { type CSSProperties, type ReactNode, useLayoutEffect, useRef, useState } from 'react'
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

  // The global table body hides the last row's border to avoid a double line
  // with the container. Restore it only when short rows leave empty space
  // below, so the end of the list is still visible.
  const containerRef = useRef<HTMLDivElement | null>(null)
  const [tailBorder, setTailBorder] = useState(false)
  useLayoutEffect(() => {
    const container = containerRef.current
    if (!container || loading) return
    const update = () => {
      const lastRow = container.querySelector('tbody tr:last-child')
      if (!lastRow) {
        setTailBorder(false)
        return
      }
      const gap = container.getBoundingClientRect().bottom - lastRow.getBoundingClientRect().bottom
      // Hysteresis: turning the border on adds 1px to the last row, which
      // shrinks the gap again; without it the state oscillates at the
      // threshold. Row height can change without the container resizing,
      // so the body is observed too.
      setTailBorder((prev) => (prev ? gap > 2 : gap > 4))
    }
    update()
    const observer = new ResizeObserver(update)
    observer.observe(container)
    const body = container.querySelector('tbody')
    if (body) observer.observe(body)
    return () => observer.disconnect()
  }, [loading, rows.length])

  return (
    <div className='flex min-h-0 flex-1 flex-col gap-4'>
      <TableComponent
        containerRef={containerRef}
        containerClassName={cn(
          'min-h-0 flex-1 rounded-md border',
          tailBorder && 'show-tail-border'
        )}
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
      {footer ? <div className='flex flex-col gap-2'>{footer}</div> : null}
    </div>
  )
}
