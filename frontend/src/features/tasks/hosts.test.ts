import { describe, expect, it } from 'vitest'
import { hostLabel, hostName, hostsText, parseHosts, primaryHost } from './hosts'

describe('parseHosts', () => {
  it('splits on spaces or commas and deduplicates', () => {
    expect(parseHosts('www git,@ www')).toEqual(['www', 'git', '@'])
  })

  it('treats an empty field as the apex', () => {
    expect(parseHosts('')).toEqual(['@'])
    expect(parseHosts('  ')).toEqual(['@'])
  })
})

describe('hostName', () => {
  it('renders the apex as the domain itself', () => {
    expect(hostName('@', 'example.com')).toBe('example.com')
    expect(hostName('www', 'example.com')).toBe('www.example.com')
  })
})

describe('hostLabel', () => {
  it('names one host and counts the rest', () => {
    const task = { domain: 'example.com', hosts: ['@', 'www', 'git'] }
    expect(hostLabel(task)).toBe('example.com +2')
    expect(hostLabel({ domain: 'example.com', hosts: ['www'] })).toBe('www.example.com')
    expect(primaryHost(task)).toBe('example.com')
    expect(hostsText(task)).toBe('@, www, git')
  })
})
