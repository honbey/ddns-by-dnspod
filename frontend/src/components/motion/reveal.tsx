import { type CSSProperties, type ReactNode, useState } from 'react'
import { cn } from '@/lib/utils'
import { useReducedMotion } from '@/lib/use-reduced-motion'

type RevealProps = {
  children: ReactNode
  /** Milliseconds after the previous block; keeps the first paint to one rhythm. */
  delay?: number
  className?: string
}

/** A short one-shot entrance, skipped when the OS asks for less motion. */
export function Reveal({ children, delay = 0, className }: RevealProps) {
  const reduced = useReducedMotion()
  // Freeze the choice at mount: a later OS toggle must not replay the entrance.
  const [animate] = useState(() => !reduced)
  const style = animate ? ({ '--reveal-delay': `${delay}ms` } as CSSProperties) : undefined

  return (
    <div className={cn(animate && 'reveal', className)} style={style}>
      {children}
    </div>
  )
}
