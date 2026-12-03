// Wire types of the Go API.
//
// These are aliases of `backend/openapi.yml`, which is the only place a
// payload shape is written: openapi-typescript turns it into
// `api-types.gen.ts` (see `npm run types`) and this module gives the
// application its own names. Nothing here is invented - a field that is not in
// the document does not compile.
import type { components } from '@/api-types.gen'

export type Account = components['schemas']['Account']
export type Domain = components['schemas']['Domain']
export type DnsRecord = components['schemas']['DnsRecord']
export type Line = components['schemas']['Line']
export type Group = components['schemas']['Group']
export type DomainGroup = components['schemas']['DomainGroup']
export type ImportResult = components['schemas']['ImportResult']
export type DDNSTask = components['schemas']['DDNSTask']
export type HistoryEntry = components['schemas']['HistoryEntry']
export type IPHistory = components['schemas']['IPHistory']
export type IPHistoryPoint = components['schemas']['IPHistoryPoint']
export type IPHistoryImportResult = components['schemas']['IPHistoryImportResult']
export type Certificate = components['schemas']['Certificate']
export type NotifyChannel = components['schemas']['NotifyChannel']
export type NotifyTemplate = components['schemas']['NotifyTemplate']
export type NotifyTemplateInput = components['schemas']['NotifyTemplateInput']
export type NotifyBindingInput = components['schemas']['NotifyBindingInput']
export type NotifyBindingView = components['schemas']['NotifyBindingView']
export type NotifyDefaultView = components['schemas']['NotifyDefaultView']
export type NotificationLog = components['schemas']['NotificationLog']
export type RunResult = components['schemas']['RunResult']
export type BatchCreateResult = components['schemas']['BatchCreateResult']
export type BatchDeleteResult = components['schemas']['BatchDeleteResult']
export type IPSource = components['schemas']['IPSource']
export type IPSourceInput = components['schemas']['IPSourceInput']
export type APIKey = components['schemas']['APIKey']
export type APIKeyCreated = components['schemas']['APIKeyCreated']
export type PublicIP = components['schemas']['PublicIP']

// The document binds `items` to one schema per listing rather than leaving it
// generic, so a page carries the name of what it holds.
export type PagedAccount = components['schemas']['PagedAccount']
export type PagedCertificate = components['schemas']['PagedCertificate']
export type PagedAPIKey = components['schemas']['PagedAPIKey']
export type PagedNotifyChannel = components['schemas']['PagedNotifyChannel']
export type PagedNotifyTemplate = components['schemas']['PagedNotifyTemplate']
export type PagedNotificationLog = components['schemas']['PagedNotificationLog']
export type PagedDnsRecord = components['schemas']['PagedDnsRecord']
export type PagedDDNSTask = components['schemas']['PagedDDNSTask']
export type PagedHistoryEntry = components['schemas']['PagedHistoryEntry']
export type PagedIPHistory = components['schemas']['PagedIPHistory']
export type PagedIPSource = components['schemas']['PagedIPSource']
