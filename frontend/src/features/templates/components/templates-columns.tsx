import { useTranslation } from 'react-i18next'
import { type ColumnDef } from '@tanstack/react-table'
import { MoreHorizontal, Pencil, Trash2 } from 'lucide-react'
import { type NotifyTemplate } from '@/lib/types'
import { formatTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { DataTableColumnHeader } from '@/components/data-table'
import { eventLabelKey } from '@/features/notifications/components/channel-types'

export type TemplateRowActions = {
  onEdit: (template: NotifyTemplate) => void
  onDelete: (template: NotifyTemplate) => void
}

export function useTemplatesColumns(actions: TemplateRowActions): ColumnDef<NotifyTemplate>[] {
  const { t } = useTranslation()
  return [
    {
      id: 'name',
      accessorFn: (template) => template.name,
      header: ({ column }) => <DataTableColumnHeader column={column} title={t('common.name')} />,
      cell: ({ row }) => (
        <span className='block truncate font-medium' title={row.original.name}>
          {row.original.name}
        </span>
      ),
      enableHiding: false,
    },
    {
      id: 'event',
      accessorFn: (template) => template.event,
      header: ({ column }) => (
        <DataTableColumnHeader column={column} title={t('templates.eventLabel')} />
      ),
      cell: ({ row }) => (
        <Badge variant='outline'>
          {t(eventLabelKey(row.original.event as 'ddns' | 'certificate'))}
        </Badge>
      ),
      meta: { className: 'w-40' },
    },
    {
      id: 'updated_at',
      accessorFn: (template) => template.updated_at,
      header: ({ column }) => <DataTableColumnHeader column={column} title={t('common.updated')} />,
      cell: ({ row }) => (
        <span className='text-muted-foreground whitespace-nowrap text-sm'>
          {formatTime(row.original.updated_at)}
        </span>
      ),
    },
    {
      id: 'actions',
      cell: ({ row }) => (
        <DropdownMenu modal={false}>
          <DropdownMenuTrigger asChild>
            <Button variant='ghost' size='icon' className='size-8'>
              <span className='sr-only'>{t('common.openMenu')}</span>
              <MoreHorizontal className='size-4' />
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
      meta: { className: 'w-16' },
    },
  ]
}
