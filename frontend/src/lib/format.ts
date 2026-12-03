/** Formatting shared by the pages and the tables. */
import type { TFunction } from 'i18next'

/**
 * A duration in seconds, in the units a person would say it in.
 *
 * Two units at most: "6h 20m" rather than "6h 20m 5s". Kept here rather than in
 * the chart because both the axis labels and the cells use it, and they have to
 * agree or a tooltip contradicts the scale next to it.
 */
export function formatDuration(sec?: number | null): string {
  if (sec == null || !Number.isFinite(sec)) return '-'
  if (sec < 60) return `${Math.round(sec)}s`
  if (sec < 3600) {
    const m = Math.floor(sec / 60)
    const s = Math.round(sec % 60)
    return s ? `${m}m ${s}s` : `${m}m`
  }
  if (sec < 86400) {
    const h = Math.floor(sec / 3600)
    const m = Math.floor((sec % 3600) / 60)
    return m ? `${h}h ${m}m` : `${h}h`
  }
  const d = Math.floor(sec / 86400)
  const h = Math.floor((sec % 86400) / 3600)
  return h ? `${d}d ${h}h` : `${d}d`
}

/** Account name from a lookup map, falling back to its numeric id. */
export function accountLabel(names: Map<number, string>, id?: number): string {
  return id == null ? '-' : (names.get(id) ?? `#${id}`)
}

/** Date and time of a timestamp, in the viewer's locale. */
export function formatTime(value?: string | null): string {
  if (!value) return '-'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return new Intl.DateTimeFormat(undefined, {
    dateStyle: 'medium',
    timeStyle: 'short',
  }).format(date)
}

/**
 * The label for every status the app stores, from one place.
 *
 * The same success is spelled OK for a run and SENT for a delivery, the same
 * skip SKIP or SKIPPED, and the provider answers ENABLE for records but enable
 * for domains. Callers should not have to know that: this is the one mapping.
 */
export function statusLabel(t: TFunction, status: string): string {
  switch (status) {
    case 'OK':
    case 'SENT':
      return t('common.resultOk')
    case 'FAIL':
      return t('common.resultFail')
    case 'SKIP':
    case 'SKIPPED':
      return t('common.statusSkipped')
    case 'RUNNING':
      return t('common.statusRunning')
    case 'ENABLE':
    case 'enable':
      return t('status.enabled')
    case 'DISABLE':
    case 'disable':
      return t('status.disabled')
    default:
      return status
  }
}

/**
 * Maps a status onto a badge variant, using statusLabel's spellings.
 *
 * One map, so the same state cannot be green on one page and grey on the next.
 */
export function statusVariant(status: string): 'default' | 'secondary' | 'destructive' | 'outline' {
  switch (status) {
    case 'OK':
    case 'SENT':
    case 'ENABLE':
    case 'enable':
      return 'default'
    case 'FAIL':
      return 'destructive'
    case 'SKIP':
    case 'SKIPPED':
    case 'RUNNING':
    case 'DISABLE':
    case 'disable':
      return 'secondary'
    default:
      return 'outline'
  }
}
