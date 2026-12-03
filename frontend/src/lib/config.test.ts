import { describe, expect, it } from 'vitest'
import { safeRepoUrl } from './config'

// The value ends up in an href, so only http(s) may pass: anything else is
// either a dead link or code that runs on click.
describe('safeRepoUrl', () => {
  it('keeps http and https addresses', () => {
    expect(safeRepoUrl('https://cnb.cool/example/ddns')).toBe('https://cnb.cool/example/ddns')
    expect(safeRepoUrl('http://example.com/repo')).toBe('http://example.com/repo')
    expect(safeRepoUrl('HTTPS://Example.com/x')).toBe('HTTPS://Example.com/x')
  })

  it('drops anything that is not an http(s) address', () => {
    expect(safeRepoUrl('javascript:alert(1)')).toBe('')
    expect(safeRepoUrl('data:text/html,hi')).toBe('')
    expect(safeRepoUrl('//example.com/repo')).toBe('')
    expect(safeRepoUrl('cnb.cool/example')).toBe('')
    expect(safeRepoUrl('')).toBe('')
  })
})
