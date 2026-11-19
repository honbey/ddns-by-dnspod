import { Webhook } from 'lucide-react'
import { NtfyIcon } from '@/components/icons/ntfy-icon'
import { type NotifyChannel } from '@/lib/types'

/** ntfy, as the notifier reads it. */
export interface NtfyConfig {
  server?: string
  topic?: string
  username?: string
  password?: string
  priority?: number
  skip_tls_verify?: boolean
}

/** A generic webhook: where the request goes and how it is sent. */
export interface WebhookConfig {
  url?: string
  method?: string
  skip_tls_verify?: boolean
}

export const CHANNEL_TYPES = [
  { id: 'ntfy', label: 'ntfy', icon: NtfyIcon, hint: 'publishes to a topic' },
  { id: 'webhook', label: 'Webhook', icon: Webhook, hint: 'posts JSON' },
] as const

export type ChannelType = (typeof CHANNEL_TYPES)[number]['id']

export const NOTIFY_EVENTS = ['ddns', 'certificate'] as const

export type NotifyEvent = (typeof NOTIFY_EVENTS)[number]

export function eventLabelKey(
  event: NotifyEvent
): 'notifications.eventDDNS' | 'notifications.eventCertificate' {
  return event === 'ddns' ? 'notifications.eventDDNS' : 'notifications.eventCertificate'
}

/** The label to show for a stored type; unknown types are shown as stored. */
export function channelTypeLabel(type: string): string {
  return CHANNEL_TYPES.find((item) => item.id === type)?.label ?? type
}

/**
 * The stored configuration, parsed.
 *
 * It arrives as one JSON string because that is what keeps two different shapes
 * in one column; a malformed one is treated as empty rather than thrown away,
 * because a broken config still has to be editable to be fixed.
 */
export function parseConfig(channel: NotifyChannel): Record<string, unknown> {
  try {
    const parsed = JSON.parse(channel.config) as unknown
    return typeof parsed === 'object' && parsed !== null ? (parsed as Record<string, unknown>) : {}
  } catch {
    return {}
  }
}

/** Where the message goes, which is what identifies a channel at a glance. */
export function channelTarget(channel: NotifyChannel): string {
  const config = parseConfig(channel)
  if (channel.type === 'ntfy') {
    const server = String(config.server ?? '')
    const topic = String(config.topic ?? '')
    return topic ? `${server.replace(/\/$/, '')}/${topic}` : server || '-'
  }
  return String(config.url ?? '-')
}

export function ntfyOf(channel: NotifyChannel): NtfyConfig {
  return parseConfig(channel) as NtfyConfig
}

export function webhookOf(channel: NotifyChannel): WebhookConfig {
  return parseConfig(channel) as WebhookConfig
}
