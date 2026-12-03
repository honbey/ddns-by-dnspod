import { useTranslation } from 'react-i18next'
import { Plus, Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { type HeaderRow } from './binding-types'

/** Name/value rows for the headers one binding sends. */
export function HeadersField({
  rows,
  onChange,
}: {
  rows: HeaderRow[]
  onChange: (rows: HeaderRow[]) => void
}) {
  const { t } = useTranslation()

  return (
    <div className='space-y-3'>
      <h4 className='text-sm font-medium'>{t('notifications.headersTitle')}</h4>

      {rows.map((row, index) => (
        <div key={index} className='flex items-start gap-2'>
          <Input
            placeholder={t('notifications.headerNamePlaceholder')}
            aria-label={t('ui.headerName', { index: index + 1 })}
            value={row.name}
            onChange={(event) =>
              onChange(
                rows.map((item, i) => (i === index ? { ...item, name: event.target.value } : item))
              )
            }
          />
          <Input
            placeholder={t('notifications.headerValuePlaceholder')}
            aria-label={t('ui.headerValue', { index: index + 1 })}
            value={row.value}
            onChange={(event) =>
              onChange(
                rows.map((item, i) => (i === index ? { ...item, value: event.target.value } : item))
              )
            }
          />
          <Button
            type='button'
            variant='ghost'
            size='icon'
            className='text-muted-foreground size-9 shrink-0'
            onClick={() => onChange(rows.filter((_, i) => i !== index))}
          >
            <Trash2 />
            <span className='sr-only'>{t('notifications.removeHeader')}</span>
          </Button>
        </div>
      ))}

      <Button
        type='button'
        size='sm'
        variant='outline'
        onClick={() => onChange([...rows, { name: '', value: '' }])}
      >
        <Plus />
        {t('notifications.addHeader')}
      </Button>
    </div>
  )
}
