import { useEffect, useLayoutEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  listIPChanges,
  listIPHistory,
  type IPFamily,
  type IPHistoryQuery,
} from '@/features/history/api'
import { type IPHistoryPoint, type PagedIPHistory } from '@/lib/types'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ErrorState } from '@/components/error-state'
import { IPChangeChart } from '@/components/ip-change-chart'
import { IPHistoryTable } from './ip-history-table'

/** Rows the horizontal chart can show before the bars get too thin to read. */
const CHART_BARS = 7

/**
 * Below this viewport height the plot's y axis has no room left to say
 * anything, so the chart hides and the list gets the whole tab. The dashboard's
 * chart has no such constraint and is always visible.
 */
const MIN_VIEWPORT_HEIGHT = 640

/** Shared empty lists, so an absent answer does not rebuild the arrays. */
const NO_POINTS: IPHistoryPoint[] = []
const NO_CHANGES: PagedIPHistory['items'] = []

/**
 * This host's public address over time, independent of any domain or task.
 *
 * Two readings of the same rows: the chart answers "how long did that address
 * last", the table answers "when did it change, and to what". They are fetched
 * separately on purpose - the chart always shows the newest changes, while the
 * table pages through the whole history, imported rows included.
 */
export function IPHistory() {
  const { t } = useTranslation()
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [family, setFamily] = useState<IPFamily | undefined>(undefined)
  // The input answers immediately; only the server query settles, so typing a
  // whole address issues one request instead of one per keystroke. Query and
  // page reset are set together to avoid a fetch at the old page in between.
  const [searchInput, setSearchInput] = useState('')
  const [query, setQuery] = useState('')
  const [showChart, setShowChart] = useState(true)

  useEffect(() => {
    const timer = window.setTimeout(() => {
      setQuery(searchInput)
      setPage(1)
    }, 300)
    return () => window.clearTimeout(timer)
  }, [searchInput])

  useLayoutEffect(() => {
    const update = () => setShowChart(window.innerHeight >= MIN_VIEWPORT_HEIGHT)
    update()
    window.addEventListener('resize', update)
    return () => window.removeEventListener('resize', update)
  }, [])

  const params = useMemo<IPHistoryQuery>(
    () => ({
      page,
      page_size: pageSize,
      ...(family ? { family } : {}),
      ...(query ? { q: query } : {}),
    }),
    [page, pageSize, family, query]
  )
  const history = useQuery({
    queryKey: ['ip-changes', 'history', params],
    queryFn: () => listIPHistory(params),
  })

  // Not the dashboard's `['ip-changes']` key: it plots a different number of
  // bars, and sharing a key with a different limit would hand one page the
  // other's slice. The import invalidates both, because it matches the prefix.
  const changes = useQuery({
    queryKey: ['ip-changes', 'history-chart', CHART_BARS],
    queryFn: () => listIPChanges(CHART_BARS),
    staleTime: 60_000,
  })

  const items = history.data?.items ?? NO_CHANGES
  const total = history.data?.total ?? 0

  return (
    <div className='flex min-h-0 flex-1 flex-col gap-2'>
      {showChart && (
        <Card className='flex flex-col gap-3 py-3'>
          <CardHeader>
            <CardTitle>{t('dashboard.addressLifetime')}</CardTitle>
          </CardHeader>
          <CardContent className='flex h-[clamp(8rem,22vh,18rem)] items-center justify-center'>
            {/* A failed refresh keeps the last chart on screen; only a failed
                first load has nothing to show. */}
            {changes.isError && !changes.data ? (
              <ErrorState onRetry={() => void changes.refetch()} />
            ) : (
              <IPChangeChart points={changes.data ?? NO_POINTS} max={CHART_BARS} compact />
            )}
          </CardContent>
        </Card>
      )}

      {history.isError && !history.data ? (
        <ErrorState onRetry={() => void history.refetch()} />
      ) : (
        <>
          <div className='flex items-center justify-between gap-2'>
            {/* A failed refresh keeps the rows on screen; the retry sits
                beside them instead of replacing them. */}
            {history.isError ? (
              <Button variant='ghost' size='sm' onClick={() => void history.refetch()}>
                {t('common.retry')}
              </Button>
            ) : null}
          </div>
          <IPHistoryTable
            data={items}
            total={total}
            page={page}
            pageSize={pageSize}
            loading={history.isPending}
            onPageChange={setPage}
            onPageSizeChange={(size) => {
              setPageSize(size)
              setPage(1)
            }}
            onFamilyChange={(next) => {
              setFamily(next)
              setPage(1)
            }}
            onQueryChange={setSearchInput}
          />
        </>
      )}
    </div>
  )
}
