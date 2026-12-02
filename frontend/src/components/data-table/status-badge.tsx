import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { statusLabel, statusVariant } from '@/lib/format'

/** A status as the same badge everywhere: variant and localized label together. */
export function StatusBadge({ status, className }: { status?: string; className?: string }) {
  const { t } = useTranslation()
  if (!status) return <span className='text-muted-foreground'>-</span>
  return (
    <Badge variant={statusVariant(status)} className={className}>
      {statusLabel(t, status)}
    </Badge>
  )
}
