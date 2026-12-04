import { type ColumnDef } from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'
import { type IPHistory } from '@/lib/types'
import { formatDuration, formatTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'

/**
 * What this host's public address was, newest first.
 *
 * Each row is one address and when it took effect. Its lifetime is written once
 * the address is replaced; the one still current shows as ongoing.
 *
 * No column is client sortable: the page holds one slice of a server ordered
 * timeline, and sorting that slice would read as if it were the whole table.
 */
export function useIPHistoryColumns(): ColumnDef<IPHistory>[] {
  const { t } = useTranslation()
  return [
    {
      id: 'created_at',
      accessorFn: (change) => change.created_at,
      header: () => <div className='text-sm font-medium'>{t('history.timeColumn')}</div>,
      cell: ({ row }) => (
        <span
          className='block max-w-40 truncate text-sm'
          title={formatTime(row.original.created_at)}
        >
          {formatTime(row.original.created_at)}
        </span>
      ),
      enableSorting: false,
      meta: { className: 'w-40 whitespace-nowrap' },
    },
    {
      id: 'family',
      accessorFn: (change) => change.family,
      header: () => <div className='text-sm font-medium'>{t('history.ipFamilyColumn')}</div>,
      cell: ({ row }) => (
        <Badge variant='outline' className='font-mono'>
          IPv{row.original.family === 'v6' ? '6' : '4'}
        </Badge>
      ),
      filterFn: (row, id, value: string[]) => value.includes(row.getValue(id)),
      enableSorting: false,
      meta: { className: 'w-24' },
    },
    {
      id: 'ip',
      accessorFn: (change) => change.ip,
      header: () => <div className='text-sm font-medium'>{t('history.ipColumn')}</div>,
      cell: ({ row }) => (
        <span className='block max-w-48 truncate font-mono text-sm' title={row.original.ip}>
          {row.original.ip}
        </span>
      ),
      enableSorting: false,
    },
    {
      id: 'duration_sec',
      accessorFn: (change) => change.duration_sec ?? null,
      header: () => <div className='text-sm font-medium'>{t('ui.lifetime')}</div>,
      cell: ({ row }) => (
        <span className='text-sm'>
          {row.original.duration_sec === null
            ? t('history.ongoing')
            : formatDuration(row.original.duration_sec)}
        </span>
      ),
      enableSorting: false,
      meta: { className: 'w-32' },
    },
  ]
}
