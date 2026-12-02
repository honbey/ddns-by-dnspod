import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { ListChecks } from 'lucide-react'
import { type HistoryEntry } from '@/lib/types'
import { formatTime } from '@/lib/format'
import { Avatar, AvatarFallback } from '@/components/ui/avatar'
import { EmptyState } from '@/components/ui/empty-state'
import { StatusBadge } from '@/components/data-table/status-badge'
import { Card, CardAction, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Button } from '@/components/ui/button'

type RecentChangesProps = {
  /** The newest entries, already cut to what the card will scroll through. */
  entries: HistoryEntry[]
  loading: boolean
}

/**
 * What the tasks did, as a list rather than a table.
 *
 * The card scrolls instead of growing: the chart beside it sets the height of
 * the row, and a list that kept pushing it down would drag the chart taller
 * every time history accumulated.
 */
export function RecentChanges({ entries, loading }: RecentChangesProps) {
  const { t } = useTranslation()
  return (
    <Card className='flex h-full w-full flex-col'>
      <CardHeader>
        <CardTitle>{t('dashboard.latestChanges')}</CardTitle>
        <CardAction>
          <Button asChild variant='ghost' size='sm'>
            <Link to='/history'>{t('dashboard.seeAll')}</Link>
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className='min-h-0 flex-1'>
        {loading ? (
          <div className='space-y-6'>
            {Array.from({ length: 5 }).map((_, index) => (
              <div key={index} className='flex items-center gap-3'>
                <Skeleton className='size-9 rounded-full' />
                <div className='flex-1 space-y-2'>
                  <Skeleton className='h-4 w-32' />
                  <Skeleton className='h-3 w-24' />
                </div>
              </div>
            ))}
          </div>
        ) : entries.length === 0 ? (
          <EmptyState
            compact
            icon={ListChecks}
            message={t('dashboard.nothingRecorded')}
            className='min-h-64'
          />
        ) : (
          <ul className='max-h-88 space-y-4 overflow-y-auto pe-1'>
            {entries.map((entry) => {
              const host = entry.host ? `${entry.host}.${entry.domain}` : entry.domain
              return (
                <li
                  key={entry.id}
                  className='after:bg-border after:absolute after:top-9 after:-bottom-4 after:left-[18px] after:w-px after:content-[""] last:after:hidden relative flex items-center gap-3'
                >
                  <Avatar className='size-9'>
                    {/* Three letters rather than initials: a host is one word,
                        and the first label is what tells them apart. */}
                    <AvatarFallback className='text-xs font-medium'>
                      {host.slice(0, 3).toUpperCase()}
                    </AvatarFallback>
                  </Avatar>
                  <div className='min-w-0 flex-1 space-y-0.5'>
                    <p className='truncate text-sm font-medium' title={host}>
                      {host}
                    </p>
                    <p
                      className='text-muted-foreground truncate text-xs'
                      title={`${entry.record_type} · ${formatTime(entry.created_at)}`}
                    >
                      {entry.record_type} · {formatTime(entry.created_at)}
                    </p>
                  </div>
                  <div className='shrink-0 space-y-0.5 text-end'>
                    <p className='truncate font-mono text-xs' title={entry.new_ip || undefined}>
                      {entry.new_ip || '-'}
                    </p>
                    <StatusBadge status={entry.result} />
                  </div>
                </li>
              )
            })}
          </ul>
        )}
      </CardContent>
    </Card>
  )
}
