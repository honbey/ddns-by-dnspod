/** Notification templates: the message body for one event. */
import { request } from '@/lib/http'
import { API_PAGE_SIZE, collectPages } from '@/lib/lists'
import type { NotifyTemplate, NotifyTemplateInput, PagedNotifyTemplate } from '@/lib/types'

export function listTemplates(event?: string): Promise<NotifyTemplate[]> {
  return collectPages((page) =>
    request<PagedNotifyTemplate>({
      method: 'get',
      url: '/notify/templates',
      params: { page, page_size: API_PAGE_SIZE, event },
    })
  ).then((list) => list.items)
}

export function createTemplate(input: NotifyTemplateInput): Promise<NotifyTemplate> {
  return request<NotifyTemplate>({ method: 'post', url: '/notify/templates', data: input })
}

export function updateTemplate(id: number, input: NotifyTemplateInput): Promise<NotifyTemplate> {
  return request<NotifyTemplate>({ method: 'put', url: `/notify/templates/${id}`, data: input })
}

export function deleteTemplate(id: number): Promise<null> {
  return request<null>({ method: 'delete', url: `/notify/templates/${id}` })
}
