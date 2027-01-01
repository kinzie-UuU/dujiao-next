import { expect, it } from 'vitest'
import { resolveSiteIconHref } from './favicon'
import { getImageUrl, isLegacySiteUrl } from './image'
import { independentLink, legacy, legacyAccountLinks, legacyChannel } from '../../../testdata/legacyLinks.test.ts'

it('replaces legacy icon paths in both the tab and the settings preview', () => {
  for (const icon of ['/dj.svg?v=1', `https://${legacy.host}/icon.png`, `//${legacy.mirror}/brand.svg`]) {
    expect(resolveSiteIconHref(icon)).toBe(resolveSiteIconHref(''))
  }
  expect(resolveSiteIconHref('/uploads/brand.png')).toBe(getImageUrl('/uploads/brand.png'))
})

it('does not request vendor images or hide custom store links', () => {
  expect(getImageUrl(`https://www.${legacy.payment}/logo.svg`)).toBe('')
  expect(isLegacySiteUrl(legacyChannel)).toBe(true)
  expect(isLegacySiteUrl(independentLink)).toBe(false)
  expect(getImageUrl('https://example.com/logo.svg')).toBe('https://example.com/logo.svg')
})

it('checks the actual image address including escaped paths and protocol-relative hosts', () => {
  expect(getImageUrl(`HTTPS://CDN.${legacy.payment.toUpperCase()}.:443/image.svg`)).toBe('')
  expect(getImageUrl(`//${legacy.escapedHost}/logo.svg`)).toBe('')
  expect(getImageUrl(`https://github.com/${legacy.escapedOwner}/image.png`)).toBe('')
  expect(getImageUrl(`\\${legacy.host}/logo.png`)).toBe('')
  const independentImage = `https://${legacy.payment}.example.org/logo.svg`
  expect(getImageUrl(independentImage)).toBe(independentImage)
})

it('applies the shared account policy to user lookups and native messaging links', () => {
  for (const value of legacyAccountLinks) {
    expect(isLegacySiteUrl(value)).toBe(true)
  }
  expect(isLegacySiteUrl('https://api.github.com/users/example')).toBe(false)
  expect(isLegacySiteUrl('tg://resolve?domain=example')).toBe(false)
})
