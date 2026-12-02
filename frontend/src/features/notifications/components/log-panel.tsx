import { useQuery } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { ContentSection } from '@/features/settings/components/content-section'
import { formatTime } from '@/lib/format'
import { describeRunMessage } from '@/lib/describe-run-message'
import { Button } from '@/components/ui/button'
import { StatusBadge } from '@/components/data-table/status-badge'
import { channelTypeLabel } from './channel-types'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ErrorState } from '@/components/error-state'
import { listNotificationLog } from '../api'

/**
 * The attempts the last runs made, newest first.
 *
 * It answers the one question a change notification cannot: "did it actually
 * reach me". A row that never appears here is a message that was never sent;
 * a FAIL carries the reason the channel gave.
 */
export function LogPanel() {
  const { t } = useTranslation()
  const query = useQuery({ queryKey: ['notification-log'], queryFn: listNotificationLog })
  const rows = query.data ?? []

  return (
    <ContentSection
      wide
      title={t('notifyLog.title')}
      desc={t('notifyLog.subtitle')}
      actions={
        <Button
          size='sm'
          variant='outline'
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
        >
          <RefreshCw className={query.isFetching ? 'animate-spin' : undefined} />
          {t('common.refresh')}
        </Button>
      }
    >
      {query.isError ? (
        <ErrorState onRetry={() => void query.refetch()} />
      ) : (
        <div className='overflow-hidden rounded-md border'>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className='w-40'>{t('notifyLog.timeColumn')}</TableHead>
                <TableHead>{t('notifyLog.ownerColumn')}</TableHead>
                <TableHead>{t('notifyLog.channelColumn')}</TableHead>
                <TableHead className='w-24'>{t('notifyLog.statusColumn')}</TableHead>
                <TableHead>{t('notifyLog.errorColumn')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {query.isPending ? (
                Array.from({ length: 3 }, (_, index) => (
                  <TableRow key={index}>
                    {Array.from({ length: 5 }, (_, cell) => (
                      <TableCell key={cell}>
                        <Skeleton className='h-5 w-full' />
                      </TableCell>
                    ))}
                  </TableRow>
                ))
              ) : rows.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className='text-muted-foreground h-24 text-center'>
                    {t('notifyLog.empty')}
                  </TableCell>
                </TableRow>
              ) : (
                rows.map((entry) => {
                  const detail = describeRunMessage(t, entry.error)
                  return (
                    <TableRow key={entry.id}>
                      <TableCell className='text-muted-foreground whitespace-nowrap text-sm'>
                        {formatTime(entry.created_at)}
                      </TableCell>
                      <TableCell className='text-sm'>
                        {entry.owner_type === 'backup'
                          ? t('notifyLog.ownerBackup')
                          : entry.owner_type === 'task'
                            ? t('notifyLog.ownerTask', { id: entry.owner_id ?? '-' })
                            : entry.owner_type === 'certificate'
                              ? t('notifyLog.ownerCertificate', { id: entry.owner_id ?? '-' })
                              : entry.owner_type}
                      </TableCell>
                      <TableCell>
                        <span className='block truncate font-medium' title={entry.channel_name}>
                          {entry.channel_name}
                        </span>
                        <span className='text-muted-foreground font-mono text-xs'>
                          {channelTypeLabel(entry.channel_type)}
                        </span>
                      </TableCell>
                      <TableCell>
                        <StatusBadge status={entry.status} />
                      </TableCell>
                      <TableCell
                        className='text-muted-foreground max-w-96 truncate text-xs'
                        title={detail || undefined}
                      >
                        {detail || '-'}
                      </TableCell>
                    </TableRow>
                  )
                })
              )}
            </TableBody>
          </Table>
        </div>
      )}
    </ContentSection>
  )
}
