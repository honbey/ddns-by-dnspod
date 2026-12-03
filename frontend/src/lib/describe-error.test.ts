import { afterAll, beforeAll, describe, expect, it } from 'vitest'
import { i18n, i18nReady } from '@/i18n'
import { ApiError } from '@/lib/http'
import { describeError, MESSAGE_TEXT } from './describe-error'

const SERVER_WORDING = 'a task for this host already exists'

describe('describeError', () => {
  let originalLanguage: string

  beforeAll(async () => {
    await i18nReady
    originalLanguage = i18n.language
    await i18n.changeLanguage('zh')
  })

  afterAll(async () => {
    await i18n.changeLanguage(originalLanguage)
  })

  it('translates a duplicate task by its code, not the server wording', () => {
    const shown = describeError(new ApiError(SERVER_WORDING, 409, { code: 'duplicate_task' }))
    expect(shown).toBe(i18n.t('common.duplicateTask'))
    expect(shown).not.toBe(SERVER_WORDING)
  })

  it('hides unmapped server wording behind a generic sentence', () => {
    const shown = describeError(new ApiError('an account with this name already exists', 409))
    expect(shown).toBe(i18n.t('common.somethingWentWrong'))
    expect(shown).not.toContain('an account with this name')
  })

  it('names a network failure instead of blaming the input', () => {
    expect(describeError(new ApiError('', 0))).toBe(i18n.t('common.networkFailed'))
  })

  it('translates a known free-text failure without a code', () => {
    expect(describeError(new ApiError('name is required', 400))).toBe(i18n.t('common.nameRequired'))
  })

  it('uses the generic server refusal for a 500 with no mapped message', () => {
    expect(describeError(new ApiError('unexpected panic details', 500))).toBe(
      i18n.t('common.serverRejected')
    )
  })

  it('honours the caller fallback for statusless and 5xx errors', () => {
    expect(describeError(new ApiError('', 0), 'backend hint')).toBe('backend hint')
    expect(describeError(new ApiError('boom', 500), 'dashboard hint')).toBe('dashboard hint')
  })

  it('honours the caller fallback for a non-HTTP error', () => {
    expect(describeError(new Error('internal detail'), 'save failed')).toBe('save failed')
  })

  it('keeps missing and unconfigured accounts distinct', () => {
    expect(describeError(new ApiError('account not found', 404))).toBe(
      i18n.t('common.accountMissing')
    )
    expect(describeError(new ApiError('x', 400, { code: 'no_account' }))).toBe(
      i18n.t('common.accountNotFound')
    )
  })

  it('translates a resource already used by a binding', () => {
    expect(describeError(new ApiError('in use', 409, { code: 'template_in_use' }))).toBe(
      i18n.t('common.resourceInUse', { name: i18n.t('common.templateLabel') })
    )
  })

  it('maps every known server sentence to a non-empty localized message', () => {
    for (const [serverText, translate] of Object.entries(MESSAGE_TEXT)) {
      const shown = translate()
      expect(shown.length, serverText).toBeGreaterThan(0)
      expect(shown, serverText).not.toBe(serverText)
    }
  })

  it('does not mistake a prototype property for a server message', () => {
    expect(describeError(new ApiError('constructor', 400))).toBe(
      i18n.t('common.somethingWentWrong')
    )
  })

  it('still names the request id after translating', () => {
    const shown = describeError(
      new ApiError('x', 409, { code: 'duplicate_task', requestId: 'rid-1' })
    )
    expect(shown).toBe(
      i18n.t('common.withRequestId', {
        message: i18n.t('common.duplicateTask'),
        requestId: 'rid-1',
      })
    )
  })
})
