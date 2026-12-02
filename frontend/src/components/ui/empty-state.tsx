import { type ReactNode } from 'react'
import { cn } from '@/lib/utils'

type EmptyStateProps = {
  message: ReactNode
  icon?: React.ElementType
  /** For a table cell: one line, no icon plate. */
  inline?: boolean
  /** For short side panels: less padding but the same shape. */
  compact?: boolean
  className?: string
}

/** The one empty-state shape shared by tables and short side panels. */
export function EmptyState({ message, icon: Icon, inline, compact, className }: EmptyStateProps) {
  if (inline) {
    return (
      <div
        className={cn(
          'text-muted-foreground flex items-center justify-center gap-2 text-sm',
          className
        )}
      >
        {Icon ? <Icon aria-hidden='true' className='size-4 shrink-0' /> : null}
        <span>{message}</span>
      </div>
    )
  }

  return (
    <div
      className={cn(
        'flex flex-col items-center justify-center gap-3 text-center',
        compact ? 'px-4 py-8' : 'px-6 py-10',
        className
      )}
    >
      {Icon ? (
        <div className='bg-muted flex size-10 items-center justify-center rounded-lg'>
          <Icon aria-hidden='true' className='text-muted-foreground size-5' />
        </div>
      ) : null}
      <p className='text-muted-foreground text-sm'>{message}</p>
    </div>
  )
}
