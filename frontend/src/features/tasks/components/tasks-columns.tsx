import { type ColumnDef } from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'
import { MoreHorizontal, Pencil, Play, Trash2 } from 'lucide-react'
import { type DDNSTask } from '@/lib/types'
import { describeCron } from '@/lib/cron'
import { formatDuration } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { DataTableColumnHeader } from '@/components/data-table'
import { LastRunCell } from '@/components/data-table/last-run-cell'
import { RowSwitch } from '@/components/data-table/row-switch'
import { hostLabel, primaryHost } from '../hosts'

export type TaskRowActions = {
  onEdit: (task: DDNSTask) => void
  onRun: (task: DDNSTask) => void
  /** Resolves when the change has landed, so the switch knows it can let go. */
  onToggle: (task: DDNSTask) => Promise<unknown>
  onDelete: (task: DDNSTask) => void
}

export function useTasksColumns(
  actions: TaskRowActions,
  accountNames: Map<number, string>
): ColumnDef<DDNSTask>[] {
  const { t } = useTranslation()
  return [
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
      id: 'host',
      accessorFn: hostLabel,
      header: ({ column }) => <DataTableColumnHeader column={column} title={t('ui.host')} />,
      cell: ({ row }) => (
        <div className='min-w-0'>
          <div className='truncate font-medium' title={primaryHost(row.original)}>
            {primaryHost(row.original)}
          </div>
          <div
            className='text-muted-foreground truncate text-xs'
            title={`${row.original.hosts.join(', ')}, ${row.original.record_line || t('ui.defaultLine')}`}
          >
            {row.original.hosts.join(', ')}, {row.original.record_line || t('ui.defaultLine')}
          </div>
        </div>
      ),
      enableHiding: false,
    },
    {
      id: 'record_type',
      accessorFn: (task) => task.record_type,
      filterFn: (row, id, value: string[]) => value.includes(row.getValue(id)),
      header: ({ column }) => <DataTableColumnHeader column={column} title={t('ui.type')} />,
      cell: ({ row }) => (
        <Badge variant='outline' className='font-mono'>
          {row.original.record_type}
        </Badge>
      ),
      meta: { className: 'w-20' },
    },
    {
      id: 'account',
      accessorFn: (task) => accountNames.get(task.account_id) ?? `#${task.account_id}`,
      header: ({ column }) => <DataTableColumnHeader column={column} title={t('ui.account')} />,
      cell: ({ row }) => (
        <span
          className='text-muted-foreground block truncate text-sm'
          title={accountNames.get(row.original.account_id) ?? `#${row.original.account_id}`}
        >
          {accountNames.get(row.original.account_id) ?? `#${row.original.account_id}`}
        </span>
      ),
    },
    {
      id: 'address',
      accessorFn: (task) => task.current_ip,
      header: () => <div className='text-sm font-medium'>{t('tasks.addressColumn')}</div>,
      cell: ({ row }) => {
        const duration = row.original.ip_since
          ? t('ui.duration', {
              duration: formatDuration(
                Math.floor((Date.now() - new Date(row.original.ip_since).getTime()) / 1000)
              ),
            })
          : null
        return (
          <div className='min-w-0'>
            <div
              className='truncate font-mono text-xs'
              title={row.original.current_ip || undefined}
            >
              {row.original.current_ip || '-'}
            </div>
            {duration ? (
              <div className='text-muted-foreground truncate text-xs' title={duration}>
                {duration}
              </div>
            ) : null}
          </div>
        )
      },
      enableSorting: false,
    },
    {
      id: 'cron_expr',
      accessorFn: (task) => task.cron_expr,
      header: () => <div className='text-sm font-medium'>{t('tasks.scheduleLabel')}</div>,
      // The words are what the column is for; the expression itself is one
      // hover away for anyone who wants to check the schedule as written.
      cell: ({ row }) => (
        <Tooltip>
          <TooltipTrigger asChild>
            {/* Focusable, because the expression is otherwise a mouse-only detail. */}
            <span
              tabIndex={0}
              className='block cursor-help truncate rounded-sm focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:outline-none'
            >
              {describeCron(row.original.cron_expr, t)}
            </span>
          </TooltipTrigger>
          <TooltipContent className='font-mono'>{row.original.cron_expr}</TooltipContent>
        </Tooltip>
      ),
      enableSorting: false,
      meta: { className: 'w-40' },
    },
    {
      id: 'last_run',
      accessorFn: (task) => task.last_run_at ?? '',
      header: ({ column }) => <DataTableColumnHeader column={column} title={t('ui.lastRun')} />,
      cell: ({ row }) => (
        <LastRunCell
          at={row.original.last_run_at}
          status={row.original.last_status}
          message={row.original.last_message}
          failCount={row.original.fail_count}
        />
      ),
    },
    {
      id: 'enabled',
      accessorFn: (task) => (task.enabled ? 'enabled' : 'paused'),
      filterFn: (row, id, value: string[]) => value.includes(row.getValue(id)),
      header: () => <div className='text-sm font-medium'>{t('ui.status')}</div>,
      cell: ({ row }) => (
        <RowSwitch
          checked={row.original.enabled}
          onToggle={() => actions.onToggle(row.original)}
          label={t(row.original.enabled ? 'tasks.pause' : 'tasks.resume', {
            host: hostLabel(row.original),
          })}
        />
      ),
      enableSorting: false,
      meta: { className: 'w-20' },
    },
    {
      id: 'actions',
      cell: ({ row }) => (
        <DropdownMenu modal={false}>
          <DropdownMenuTrigger asChild>
            <Button variant='ghost' size='icon' className='size-8'>
              <MoreHorizontal className='size-4' />
              <span className='sr-only'>{t('common.openMenu')}</span>
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align='end' className='w-44'>
            <DropdownMenuItem onClick={() => actions.onEdit(row.original)}>
              <Pencil />
              {t('common.edit')}
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => actions.onRun(row.original)}>
              <Play />
              {t('tasks.runNow')}
            </DropdownMenuItem>
            <DropdownMenuSeparator />
            <DropdownMenuItem variant='destructive' onClick={() => actions.onDelete(row.original)}>
              <Trash2 />
              {t('common.delete')}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      ),
      enableSorting: false,
      enableHiding: false,
      meta: { className: 'w-10' },
    },
  ]
}
