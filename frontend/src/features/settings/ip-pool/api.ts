/** Deployment settings: the IP detection sources a run walks. */
import { request } from '@/lib/http'
import { API_PAGE_SIZE, collectPages } from '@/lib/lists'
import type { IPSource, IPSourceInput, PagedIPSource } from '@/lib/types'

/** Every source; the table filters client side, so it reads the pages through. */
export function listIPSources(): Promise<IPSource[]> {
  return collectPages((page) =>
    request<PagedIPSource>({
      method: 'get',
      url: '/settings/ip-pool',
      params: { page, page_size: API_PAGE_SIZE },
    })
  ).then((list) => list.items)
}

export function createIPSource(input: IPSourceInput): Promise<IPSource> {
  return request<IPSource>({ method: 'post', url: '/settings/ip-pool', data: input })
}

export function updateIPSource(id: number, input: IPSourceInput): Promise<IPSource> {
  return request<IPSource>({ method: 'put', url: `/settings/ip-pool/${id}`, data: input })
}

export function deleteIPSource(id: number): Promise<void> {
  return request<void>({ method: 'delete', url: `/settings/ip-pool/${id}` })
}

/** Probes one source once; resolves with the address it answered with. */
export function testIPSource(id: number): Promise<{ ip: string }> {
  return request<{ ip: string }>({ method: 'post', url: `/settings/ip-pool/${id}/test` })
}

/** Rewrites the walk order in one call. */
export function reorderIPSources(ids: number[]): Promise<{ reordered: number }> {
  return request<{ reordered: number }>({
    method: 'post',
    url: '/settings/ip-pool/reorder',
    data: { ids },
  })
}
