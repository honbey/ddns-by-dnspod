import { type ReactNode } from 'react'
import { Separator } from '@/components/ui/separator'
import { cn } from '@/lib/utils'

type ContentSectionProps = {
  title: string
  /** Omitted when the heading already says everything the section needs. */
  desc?: string
  /** Page-level controls, placed on the right of the heading. */
  actions?: ReactNode
  /** Tables need the content width; forms stay at a readable measure. */
  wide?: boolean
  children: React.JSX.Element
}

export function ContentSection({ title, desc, actions, wide, children }: ContentSectionProps) {
  return (
    <div className='flex flex-1 flex-col'>
      <div className='flex flex-wrap items-end justify-between gap-2'>
        <div className='flex-none'>
          <h3 className='text-lg font-medium'>{title}</h3>
          {desc ? <p className='text-sm text-muted-foreground'>{desc}</p> : null}
        </div>
        {actions ? <div className='flex items-center gap-2'>{actions}</div> : null}
      </div>
      <Separator className='my-4 flex-none' />
      <div className='faded-bottom h-full w-full overflow-y-auto scroll-smooth pe-4 pb-12'>
        <div className={cn('-mx-1 px-1.5', !wide && 'lg:max-w-xl')}>{children}</div>
      </div>
    </div>
  )
}
