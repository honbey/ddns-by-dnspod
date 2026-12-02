import { useTranslation } from 'react-i18next'
import { Loader2 } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { statusLabel, statusVariant } from '@/lib/format'

type StatusBadgeProps = {
  status?: string
  className?: string
  /** Shows a spinner beside the label, for a run that is still in progress. */
  loading?: boolean
}

/** A status as the same badge everywhere: variant and localized label together. */
export function StatusBadge({ status, className, loading = false }: StatusBadgeProps) {
  const { t } = useTranslation()
  if (!status) return <span className='text-muted-foreground'>-</span>
  return (
    <Badge variant={statusVariant(status)} className={className}>
      {loading ? <Loader2 aria-hidden='true' className='size-3 animate-spin' /> : null}
      {statusLabel(t, status)}
    </Badge>
  )
}
