import { type DDNSTask } from '@/lib/types'

/**
 * Splits the host field into names, on spaces or English commas.
 *
 * An empty field still means the apex: the server stores an empty host as "@",
 * and the form uses that to keep the input forgiving.
 */
export function parseHosts(raw: string): string[] {
  const parts = raw
    .split(/[\s,]+/)
    .map((part) => part.trim())
    .filter(Boolean)
  if (parts.length === 0) return ['@']
  return [...new Set(parts)]
}

/** The fully qualified name of one host, as a person reads it. */
export function hostName(host: string, domain: string): string {
  return host === '@' ? domain : `${host}.${domain}`
}

/** The first host as a full name, used where one label has to stand for the task. */
export function primaryHost(task: Pick<DDNSTask, 'hosts' | 'domain'>): string {
  const first = task.hosts[0] ?? '@'
  return hostName(first, task.domain)
}

/**
 * One label for a task that may own several hosts: the first name plus how many
 * more it carries. Toasts and confirmations have room for this, not for a list.
 */
export function hostLabel(task: Pick<DDNSTask, 'hosts' | 'domain'>): string {
  const extra = task.hosts.length - 1
  return extra > 0 ? `${primaryHost(task)} +${extra}` : primaryHost(task)
}

/** The bare stored hosts, joined for the task list's host column. */
export function hostsText(task: Pick<DDNSTask, 'hosts'>): string {
  return task.hosts.join(', ')
}
