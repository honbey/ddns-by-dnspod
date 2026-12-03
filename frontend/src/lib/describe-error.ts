/**
 * What to show a person for a failed call.
 *
 * Beside the kernel rather than inside it because it needs the dictionary:
 * `lib/http.ts` hands back an `ApiError` and this turns it into a sentence.
 * Server wording is an internal detail, never user-facing copy: a stable code
 * or a known message maps to a translated sentence; anything unmapped falls
 * back to the caller's hint, then to a status-appropriate generic sentence.
 */
import type { components } from '@/api-types.gen'
import { i18n } from '@/i18n'
import { ApiError } from '@/lib/http'

type ErrorCode = NonNullable<components['schemas']['Error']['code']>

/**
 * Failures the client reacts to by code. The wording may change; these do not.
 * Null-prototype tables cannot be poisoned by a server message named like an
 * Object.prototype property.
 */
export const CODE_TEXT: Partial<Record<ErrorCode, () => string>> = Object.assign(
  Object.create(null),
  {
    duplicate_task: () => i18n.t('common.duplicateTask'),
    no_account: () => i18n.t('common.accountNotFound'),
    channel_in_use: () => i18n.t('common.resourceInUse', { name: i18n.t('bindings.channelLabel') }),
    template_in_use: () => i18n.t('common.resourceInUse', { name: i18n.t('common.templateLabel') }),
  }
)

/** Common free-text failures, mapped by the server's exact sentence. */
export const MESSAGE_TEXT: Record<string, () => string> = Object.assign(Object.create(null), {
  'name is required': () => i18n.t('common.nameRequired'),
  'invalid request body': () => i18n.t('common.invalidRequest'),
  'invalid resource id': () => i18n.t('common.invalidRequest'),
  'invalid account_id': () => i18n.t('common.invalidRequest'),
  'invalid record id': () => i18n.t('common.invalidRequest'),
  'domain is required': () => i18n.t('common.domainRequired'),
  'invalid cron expression': () => i18n.t('common.cronInvalid'),
  'account not found': () => i18n.t('common.accountMissing'),
  'task not found': () => i18n.t('common.taskNotFound'),
  'certificate not found': () => i18n.t('common.certificateNotFound'),
  'channel not found': () => i18n.t('common.channelNotFound'),
  'template not found': () => i18n.t('common.templateNotFound'),
  'record not found': () => i18n.t('common.recordNotFound'),
  'internal server error': () => i18n.t('common.serverRejected'),
  'database is not ready': () => i18n.t('common.serverRejected'),
  'identity provider is not ready': () => i18n.t('common.serverRejected'),
  'DNSPod rate limit reached, retry later': () => i18n.t('common.rateLimited'),
  'DNSPod call failed': () => i18n.t('common.upstreamFailed'),
  'send failed, check the channel configuration': () => i18n.t('common.sendFailed'),
  'this account is still referenced by DDNS tasks, update or delete them first': () =>
    i18n.t('common.accountInUse'),
  'this account is still referenced by certificates, update or delete them first': () =>
    i18n.t('common.accountInUse'),
  'an issuance for this certificate is already running': () => i18n.t('common.issueRunning'),
})

function defaultText(status: number): string {
  if (status >= 500) return i18n.t('common.serverRejected')
  if (status === 0) return i18n.t('common.networkFailed')
  return i18n.t('common.somethingWentWrong')
}

/**
 * `fallback` names the action that just failed, which a generic string cannot.
 * It wins over a generic sentence but never over a mapped server failure.
 */
export function describeError(error: unknown, fallback?: string): string {
  if (!(error instanceof ApiError)) {
    const message = error instanceof Error ? error.message : ''
    const known = message ? MESSAGE_TEXT[message] : undefined
    return known?.() ?? fallback ?? i18n.t('common.somethingWentWrong')
  }

  const translate = error.code ? CODE_TEXT[error.code] : undefined
  const byMessage = error.message ? MESSAGE_TEXT[error.message] : undefined
  const text = translate?.() ?? byMessage?.() ?? fallback ?? defaultText(error.status)
  return error.requestId
    ? i18n.t('common.withRequestId', { message: text, requestId: error.requestId })
    : text
}
