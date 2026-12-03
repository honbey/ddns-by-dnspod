import { type ColumnDef } from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'
import { MoreHorizontal, Pencil, Trash2 } from 'lucide-react'
import { type DnsRecord } from '@/lib/types'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { RowSwitch } from '@/components/data-table/row-switch'
import { selectColumn } from '@/components/data-table/select-column'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { DataTableColumnHeader } from '@/components/data-table'

export type RecordRowActions = {
  onEdit: (record: DnsRecord) => void
  onToggle: (record: DnsRecord) => Promise<unknown>
  onDelete: (record: DnsRecord) => void
}

/**
 * The records one domain holds, which is what DNSPod will answer with.
 *
 * DNSPod's own names ("@" for the apex, its own name for the default line) are
 * shown as it sends them: translating them into a friendlier form would leave anyone
 * comparing against the console unable to match rows up.
 */
export function useRecordsColumns(actions: RecordRowActions): ColumnDef<DnsRecord>[] {
  const { t } = useTranslation()
  return [
    selectColumn<DnsRecord>(t),
    {
      id: 'sub_domain',
      accessorFn: (record) => record.sub_domain,
      header: ({ column }) => <DataTableColumnHeader column={column} title={t('ui.host')} />,
      cell: ({ row }) => (
        <span className='block truncate font-medium' title={row.original.sub_domain}>
          {row.original.sub_domain}
        </span>
      ),
      enableHiding: false,
    },
    {
      id: 'record_type',
      accessorFn: (record) => record.record_type,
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
      id: 'value',
      accessorFn: (record) => record.value,
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('records.valueColumn')} />
      ),
      cell: ({ row }) => (
        <span className='block max-w-64 truncate font-mono text-xs' title={row.original.value}>
          {row.original.value}
        </span>
      ),
    },
    {
      id: 'line',
      accessorFn: (record) => record.line,
      header: () => <div className='text-sm font-medium'>{t('ui.line')}</div>,
      cell: ({ row }) => (
        <span className='text-muted-foreground block truncate text-sm' title={row.original.line}>
          {row.original.line}
        </span>
      ),
      enableSorting: false,
      meta: { className: 'w-32' },
    },
    {
      id: 'ttl',
      accessorFn: (record) => record.ttl,
      header: ({ column }) => <DataTableColumnHeader column={column} title={t('ui.ttl')} />,
      cell: ({ row }) => (
        <span className='text-muted-foreground tabular-nums'>{row.original.ttl}</span>
      ),
      meta: { className: 'w-20' },
    },
    {
      id: 'status',
      // The provider spells this ENABLE/DISABLE; the filter speaks on/off like
      // every other table, and the switch shows the same on/off state.
      accessorFn: (record) => (record.status === 'ENABLE' ? 'on' : 'off'),
      filterFn: (row, id, value: string[]) => value.includes(row.getValue(id)),
      header: ({ column }) => <DataTableColumnHeader column={column} title={t('ui.status')} />,
      cell: ({ row }) => (
        <RowSwitch
          checked={row.original.status === 'ENABLE'}
          onToggle={() => actions.onToggle(row.original)}
          label={`${row.original.status === 'ENABLE' ? t('ui.disable') : t('ui.enable')} ${
            row.original.sub_domain
          }`}
        />
      ),
      enableSorting: false,
      meta: { className: 'w-24' },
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
