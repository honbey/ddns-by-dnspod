/** What this deployment itself looks like from the outside. */
import { request } from '@/lib/http'

/** The current public address of one family, or that it could not be detected. */
export interface PublicIP {
  ip: string
  family: string
  available: boolean
}

/** What the host is reachable as right now. */
export function currentIP(family: 'v4' | 'v6'): Promise<PublicIP> {
  return request<PublicIP>({ method: 'get', url: '/ip', params: { family } })
}
