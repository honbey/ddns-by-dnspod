import { useTranslation } from 'react-i18next'

export type HeaderRow = {
  name: string
  value: string
}

export type BindingValue = {
  channel_id: number
  template_id: number
  title: string
  tags: string
  headers: HeaderRow[]
}

/** The maximum one owner may address; the server refuses a longer list. */
export const MAX_BINDINGS = 20

type Translator = ReturnType<typeof useTranslation>['t']

export function emptyBinding(): BindingValue {
  return { channel_id: 0, template_id: 0, title: '', tags: '', headers: [] }
}

/** Turns a stored binding into the editable shape. */
export function bindingsFrom(
  stored: {
    channel_id: number
    template_id: number
    title: string
    tags: string
    headers?: Record<string, string> | null
  }[]
): BindingValue[] {
  return stored.map((item) => ({
    channel_id: item.channel_id,
    template_id: item.template_id,
    title: item.title,
    tags: item.tags,
    headers: Object.entries(item.headers ?? {}).map(([name, value]) => ({ name, value })),
  }))
}

/** Turns the editable shape into the payload, dropping blank header rows. */
export function bindingsToInput(value: BindingValue[]) {
  return value.map((item) => ({
    channel_id: item.channel_id,
    template_id: item.template_id,
    title: item.title.trim(),
    tags: item.tags.trim(),
    headers: Object.fromEntries(
      item.headers
        .map((row) => ({ ...row, name: row.name.trim() }))
        .filter((row) => row.name !== '')
        .map((row) => [row.name, row.value])
    ),
  }))
}

/**
 * Returns a translated problem with the selection, or null when it is usable.
 * The server checks the same rules; naming the offending row here keeps the
 * message next to the form instead of in a toast.
 */
export function validateBindings(value: BindingValue[], t: Translator): string | null {
  const seen = new Set<number>()
  for (const item of value) {
    if (item.channel_id === 0) return t('bindings.channelRequired')
    if (seen.has(item.channel_id)) return t('bindings.duplicateChannel')
    seen.add(item.channel_id)
    if (item.template_id === 0) return t('bindings.templateRequired')
  }
  return null
}
