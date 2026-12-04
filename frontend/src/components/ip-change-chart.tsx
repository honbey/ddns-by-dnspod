import { useMemo } from 'react'
import { useTranslation } from 'react-i18next'
import { Bar, BarChart, CartesianGrid, XAxis, YAxis } from 'recharts'
import { ChartContainer, ChartTooltip, type ChartConfig } from '@/components/ui/chart'
import { formatDuration, formatTime } from '@/lib/format'
import { useReducedMotion } from '@/lib/use-reduced-motion'
import { type IPHistoryPoint } from '@/lib/types'
import { cn } from '@/lib/utils'

// One colour, taken from the theme: the chart has nothing to encode beyond the
// lifetime, so hue would only be decoration. The label is set at render - the
// series name is interface copy like any other.
const chartColor = 'var(--foreground)'

/**
 * Intervals a person reads without effort. Seconds are what the API returns and
 * what nobody can picture, so the axis picks the first of these that fits and
 * labels them in words instead.
 */
const NICE_STEPS = [
  60, 300, 900, 1800, 3600, 7200, 21600, 43200, 86400, 172800, 604800, 1209600, 2592000,
]

/** At most six ticks, each landing on a step from the list above. */
function niceTicks(maximum: number): number[] {
  if (maximum <= 0) return [60]

  const step = NICE_STEPS.find((candidate) => maximum / candidate <= 5) ?? 2592000
  const ticks: number[] = []
  for (let value = 0; value <= maximum + step; value += step) ticks.push(value)
  return ticks
}

/**
 * An address shortened to fit beside its bar.
 *
 * IPv6 in full is longer than the room a y-axis label has, so the middle falls
 * away and the two ends that say what it is are kept: the prefix identifies the
 * network, the last group distinguishes one host from another.
 */
function shortAddress(address: string): string {
  if (address.includes(':')) {
    const groups = address.split(':')
    if (groups.length <= 3) return address
    return `${groups.slice(0, 2).join(':')}:..:${groups[groups.length - 1]}`
  }
  return address
}

/**
 * Seconds since the address took effect, for a row that is still current: its
 * lifetime is not over, so the bar shows how long it has held so far.
 */
function elapsedSince(time: string): number {
  return Math.max(0, Math.round((Date.now() - new Date(time).getTime()) / 1000))
}

type IPChangeChartProps = {
  points: IPHistoryPoint[]
  /**
   * How many recent changes to plot. More rows than this leave bars too thin
   * to label, so a shorter honest timeline beats a crowd of addresses.
   */
  max?: number
  /** Lets the host page size the plot; the dashboard keeps its own minimum. */
  compact?: boolean
}

/**
 * How long each public address lived before it changed.
 *
 * The address labels the y axis because that is what the reader recognises;
 * the lifetime runs along the x axis so lengths can be compared directly. The
 * newest change is at the top, in the same order the table lists it.
 */
export function IPChangeChart({ points, max = 7, compact = false }: IPChangeChartProps) {
  const { t } = useTranslation()
  const reduced = useReducedMotion()
  const chartConfig = {
    lifetime: { label: t('ui.lifetime'), color: chartColor },
  } satisfies ChartConfig
  const recent = useMemo(() => points.slice(-max), [points, max])

  const data = recent.map((point) => ({
    label: shortAddress(point.ip),
    address: point.ip,
    lifetime: point.duration_sec ?? elapsedSince(point.time),
    since: point.time,
    family: point.family,
    ongoing: point.duration_sec == null,
  }))

  const ticks = niceTicks(Math.max(...data.map((point) => point.lifetime), 0))

  if (data.length === 0) {
    return (
      <p
        className={cn(
          'text-muted-foreground flex items-center justify-center text-sm',
          compact ? 'h-full' : 'h-64'
        )}
      >
        {t('history.ipEmpty')}
      </p>
    )
  }

  return (
    <ChartContainer
      config={chartConfig}
      className={cn('h-full w-full', compact ? 'min-h-0' : 'min-h-72')}
    >
      <BarChart
        data={data}
        layout='vertical'
        margin={{ left: 8, right: 16, top: 8, bottom: 8 }}
        barCategoryGap='28%'
        // Off by default in recharts: without it the values exist only in the
        // hover tooltip, which a keyboard or screen-reader user never reaches.
        accessibilityLayer
      >
        <CartesianGrid horizontal={false} strokeDasharray='3 3' />
        <XAxis
          type='number'
          tickLine={false}
          axisLine={false}
          tickMargin={8}
          domain={[0, ticks[ticks.length - 1]]}
          ticks={ticks}
          tickFormatter={(value: number) => formatDuration(value)}
          tick={{ fontSize: 11 }}
        />
        <YAxis
          type='category'
          dataKey='label'
          tickLine={false}
          axisLine={false}
          tickMargin={8}
          width={120}
          // Every address is labelled and the newest sits at the top; skipping
          // either would hide the point of reading the timeline off directly.
          interval={0}
          reversed
          tick={{ fontSize: 11 }}
        />
        <ChartTooltip
          cursor={{ fill: 'var(--muted)', opacity: 0.35 }}
          content={({ active, payload }) => {
            if (!active || !payload?.length) return null
            const point = payload[0]?.payload as
              | {
                  address: string
                  since: string
                  family: string
                  lifetime: number
                  ongoing: boolean
                }
              | undefined
            if (!point) return null
            return (
              <div className='bg-popover text-popover-foreground rounded-md border px-3 py-2 text-xs shadow-md'>
                {/* The full address belongs here: the tooltip has the room the axis does not. */}
                <p className='font-medium'>
                  {point.address} (IPv{point.family === 'v6' ? '6' : '4'})
                </p>
                <p className='text-muted-foreground'>
                  {t('history.sinceTime', { time: formatTime(point.since) })}
                </p>
                <p className='mt-1 font-medium'>
                  {formatDuration(point.lifetime)}
                  {point.ongoing && (
                    <span className='text-muted-foreground font-normal'>
                      {' '}
                      ({t('history.ongoing')})
                    </span>
                  )}
                </p>
              </div>
            )
          }}
        />
        <Bar
          dataKey='lifetime'
          fill='var(--color-lifetime)'
          radius={4}
          isAnimationActive={!reduced}
          animationDuration={280}
        />
      </BarChart>
    </ChartContainer>
  )
}
