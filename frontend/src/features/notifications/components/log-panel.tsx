import { useQuery } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { ContentSection } from '@/features/settings/components/content-section'
import { formatTime } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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

/** Badge colour per delivery status. */
const statusVariant = (status: string) => {
  if (status === 'SENT') return 'secondary' as const
  if (status === 'FAIL') return 'destructive' as const
  return 'outline' as const
}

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
        <div className='overflow-x-auto rounded-md border'>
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
              {rows.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className='text-muted-foreground h-24 text-center'>
                    {t('notifyLog.empty')}
                  </TableCell>
                </TableRow>
              ) : (
                rows.map((entry) => (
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
                      <span className='block truncate font-medium'>{entry.channel_name}</span>
                      <span className='text-muted-foreground font-mono text-xs'>
                        {entry.channel_type}
                      </span>
                    </TableCell>
                    <TableCell>
                      <Badge variant={statusVariant(entry.status)}>{entry.status}</Badge>
                    </TableCell>
                    <TableCell
                      className='text-muted-foreground max-w-96 truncate text-xs'
                      title={entry.error || undefined}
                    >
                      {entry.error || '-'}
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </div>
      )}
    </ContentSection>
  )
}
