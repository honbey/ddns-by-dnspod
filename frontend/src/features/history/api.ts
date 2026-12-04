/**
 * The two change histories: one per task, one per host.
 *
 * They answer different questions, which is why they are separate endpoints -
 * what this service wrote to DNS, and what the address was when it wrote it.
 */
import { request, type Query } from '@/lib/http'
import type {
  IPHistoryPoint,
  IPHistoryImportResult,
  PagedHistoryEntry,
  PagedIPHistory,
} from '@/lib/types'

export interface HistoryQuery {
  page?: number
  page_size?: number
  task_id?: number
  domain?: string
  result?: 'OK' | 'FAIL'
}

export function listHistory(query: HistoryQuery = {}): Promise<PagedHistoryEntry> {
  return request<PagedHistoryEntry>({ method: 'get', url: '/history', params: query })
}

/**
 * Recent public address periods, oldest first; the chart puts the newest on
 * top. The address still current carries no duration yet.
 */
/** The two timelines; the contract's family enum. */
export type IPFamily = 'v4' | 'v6'

export function listIPChanges(limit = 30, family?: IPFamily): Promise<IPHistoryPoint[]> {
  const params: Query = { limit, ...(family ? { family } : {}) }
  return request<IPHistoryPoint[]>({
    method: 'get',
    url: '/stats/ip-changes',
    params,
  })
}

export interface IPHistoryQuery {
  page?: number
  page_size?: number
  family?: IPFamily
  /** Case-insensitive substring matched against the address and family. */
  q?: string
}

/**
 * Every address period, newest first, including the one still current - the
 * table shows all of them even though the chart only plots finished ones.
 */
export function listIPHistory(query: IPHistoryQuery = {}): Promise<PagedIPHistory> {
  return request<PagedIPHistory>({ method: 'get', url: '/history/ip-changes', params: query })
}

/**
 * Merges a CSV of `time,ip[,family]` into the timeline. The family is inferred
 * from the address when the column is missing; rows that cannot be read are
 * reported in the result rather than failing the whole file.
 */
export function importIPHistory(file: File): Promise<IPHistoryImportResult> {
  const form = new FormData()
  form.append('file', file)
  // No Content-Type here: the browser has to add the multipart boundary.
  return request<IPHistoryImportResult>({
    method: 'post',
    url: '/history/ip-changes/import',
    data: form,
  })
}
