import type { TFunction } from 'i18next'

/**
 * Turns the run messages the server writes into localized copy.
 *
 * The backend stores what happened as one line of text (ddns/executor.go and
 * acme/manager.go) because the same line is also a notification body, where the
 * reader's language is not the console's. The phrases it generates itself are
 * fixed, so they are translated here; anything that comes from DNSPod or the
 * ACME server is a diagnostic detail and is shown as it arrived.
 */
export function describeRunMessage(t: TFunction, message?: string | null): string {
  const text = message?.trim() ?? ''
  if (!text) return ''

  const eventLabel = (event: string) =>
    event === 'ddns'
      ? t('notifications.eventDDNS')
      : event === 'certificate'
        ? t('notifications.eventCertificate')
        : event

  // The delivery log explains a skip in the same way, so it lives here too.
  const skipped = /^the template is for the "(.+)" event, not "(.+)"$/.exec(text)
  if (skipped) {
    return t('runMessage.eventMismatch', {
      template: eventLabel(skipped[1]),
      event: eventLabel(skipped[2]),
    })
  }

  // Check the longer form first: it starts with the short one.
  let match = /^issued, valid until (.*), files in (.*)$/.exec(text)
  if (match) return t('runMessage.certIssuedWithFiles', { until: match[1], dir: match[2] })

  match = /^issued, valid until (.*)$/.exec(text)
  if (match) return t('runMessage.certIssued', { until: match[1] })

  match = /^updated (\d+) host\(s\)$/.exec(text)
  if (match) return t('runMessage.updatedHosts', { count: Number(match[1]) })

  match = /^(\d+) of (\d+) hosts failed: (.*)$/.exec(text)
  if (match) {
    return t('runMessage.partialFailure', {
      failed: Number(match[1]),
      attempted: Number(match[2]),
      reason: describeRunMessage(t, match[3]),
    })
  }

  match = /^IP unchanged \((.*)\)$/.exec(text)
  if (match) return t('runMessage.addressUnchanged', { ip: match[1] })

  switch (text) {
    case 'the run ended before this record was written':
      return t('runMessage.runEnded')
    case 'previous run still in flight, skipped':
      return t('runMessage.superseded')
    case 'the record could not be updated':
      return t('runMessage.recordUpdateFailed')
    case 'no matching record found, check the domain, host record and line':
      return t('runMessage.noMatchingRecord')
    case 'issuing':
      return t('runMessage.certIssuing')
    case 'the issuance ran out of time before it could start':
      return t('runMessage.certTimedOut')
    case 'the DNSPod credentials of this account could not be read':
      return t('runMessage.credentialsUnreadable')
    case 'the ACME account key could not be prepared':
      return t('runMessage.accountKeyFailed')
    case 'the domains of this account could not be listed':
      return t('runMessage.domainsUnreadable')
    case 'this certificate has no usable domain list':
      return t('runMessage.certNoDomains')
    case 'the channel is disabled':
      return t('runMessage.channelDisabled')
    case 'the notification budget for this run ran out':
      return t('runMessage.budgetSpent')
    default:
      return text
  }
}
