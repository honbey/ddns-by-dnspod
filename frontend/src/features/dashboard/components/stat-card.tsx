import { Card, CardAction, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'

type StatCardProps = {
  title: string
  value: number | string
  icon: React.ElementType
  /** Marks a non-zero count that deserves attention without turning it into an alarm. */
  tone?: 'default' | 'warning'
  loading?: boolean
}

/**
 * One number, with the label above it and the icon opposite.
 *
 * Nothing under the number on purpose: a caption there competes with it for
 * attention and rarely says more than the page it links to already does.
 */
export function StatCard({ title, value, icon: Icon, tone = 'default', loading }: StatCardProps) {
  return (
    <Card className='h-full w-full'>
      <CardHeader className='flex flex-row items-center justify-between gap-2 space-y-0'>
        <CardTitle className='text-sm font-medium'>{title}</CardTitle>
        <CardAction>
          <Icon aria-hidden='true' className='text-muted-foreground size-4' />
        </CardAction>
      </CardHeader>
      <CardContent>
        {loading ? (
          <Skeleton className='h-9 w-16' />
        ) : (
          <div
            className={cn(
              'text-3xl font-semibold tracking-tight tabular-nums',
              tone === 'warning' && 'text-warning'
            )}
          >
            {value}
          </div>
        )}
      </CardContent>
    </Card>
  )
}
