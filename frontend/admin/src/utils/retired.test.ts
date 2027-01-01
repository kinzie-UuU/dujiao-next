import { expect, it } from 'vitest'
import { legacy, legacyHosts } from '../../../testdata/legacyLinks.test.ts'
import { isLegacyProtocol, isLegacySiteUrl } from './retired'

it('matches only the original stored protocol while preserving its wire value', () => {
  expect(isLegacyProtocol(legacy.project)).toBe(true)
  for (const value of ['uuuaigc', 'newzoe', legacy.name, legacy.project + '-custom']) {
    expect(isLegacyProtocol(value)).toBe(false)
  }
})

it('matches entire labels on each historical host', () => {
  for (const host of legacyHosts) {
    expect(isLegacySiteUrl('https://img.' + host.toUpperCase() + './banner')).toBe(true)
    expect(isLegacySiteUrl('https://other' + host)).toBe(false)
    expect(isLegacySiteUrl('https://' + host + '.example.org')).toBe(false)
  }
})
