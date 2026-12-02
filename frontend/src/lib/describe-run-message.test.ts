import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import { i18n, i18nReady } from '@/i18n'
import { describeRunMessage } from './describe-run-message'

describe('describeRunMessage', () => {
  let originalLanguage: string

  beforeAll(async () => {
    await i18nReady
    originalLanguage = i18n.language
    await i18n.changeLanguage('zh')
  })

  afterAll(async () => {
    await i18n.changeLanguage(originalLanguage)
  })

  it('translates the phrases the executor generates', () => {
    expect(describeRunMessage(i18n.t, 'updated 2 host(s)')).toBe('已更新 2 条主机记录')
    expect(describeRunMessage(i18n.t, 'IP unchanged (203.0.113.7)')).toBe(
      i18n.t('runMessage.addressUnchanged', { ip: '203.0.113.7' })
    )
    expect(describeRunMessage(i18n.t, 'previous run still in flight, skipped')).toBe(
      i18n.t('runMessage.superseded')
    )
  })

  it('keeps the counts when a run fails part-way', () => {
    const shown = describeRunMessage(
      i18n.t,
      '1 of 3 hosts failed: no matching record found, check the domain, host record and line'
    )
    expect(shown).toContain('1/3')
    expect(shown).toContain(i18n.t('runMessage.noMatchingRecord'))
  })

  it('translates the certificate phrases, including the file path form', () => {
    expect(
      describeRunMessage(
        i18n.t,
        'issued, valid until 2027-01-01 00:00:00, files in /data/acme/site'
      )
    ).toBe(
      i18n.t('runMessage.certIssuedWithFiles', {
        until: '2027-01-01 00:00:00',
        dir: '/data/acme/site',
      })
    )
  })

  it('translates the delivery-log skip reasons, including the event mismatch', () => {
    expect(describeRunMessage(i18n.t, 'the channel is disabled')).toBe(
      i18n.t('runMessage.channelDisabled')
    )
    expect(
      describeRunMessage(i18n.t, 'the template is for the "ddns" event, not "certificate"')
    ).toBe(
      i18n.t('runMessage.eventMismatch', {
        template: i18n.t('notifications.eventDDNS'),
        event: i18n.t('notifications.eventCertificate'),
      })
    )
  })

  it('leaves provider wording alone, since only the provider can explain it', () => {
    const upstream = 'the record could not be added: 域名记录已存在'
    expect(describeRunMessage(i18n.t, upstream)).toBe(upstream)
  })

  it('returns an empty string for an empty message', () => {
    expect(describeRunMessage(i18n.t, '')).toBe('')
    expect(describeRunMessage(i18n.t, undefined)).toBe('')
  })
})
