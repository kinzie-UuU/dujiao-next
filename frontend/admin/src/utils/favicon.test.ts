import { expect, it } from 'vitest'
import { resolveSiteIconHref } from './favicon'
import { getImageUrl, isLegacySiteUrl } from './image'

it('replaces legacy icon paths in both the tab and the settings preview', () => {
  for (const icon of ['/dj.svg?v=1', 'https://dujiao-next.com/icon.png', '//dujiao.ymd.cc/brand.svg']) {
    expect(resolveSiteIconHref(icon)).toBe(resolveSiteIconHref(''))
  }
  expect(resolveSiteIconHref('/uploads/brand.png')).toBe(getImageUrl('/uploads/brand.png'))
})

it('does not request vendor images or hide custom store links', () => {
  expect(getImageUrl('https://www.dujiaopay.com/logo.svg')).toBe('')
  expect(isLegacySiteUrl('https://telegram.me/dujiaoka')).toBe(true)
  expect(isLegacySiteUrl('https://example.com/dujiao-next')).toBe(false)
  expect(getImageUrl('https://example.com/logo.svg')).toBe('https://example.com/logo.svg')
})

it('checks the actual image address including escaped paths and protocol-relative hosts', () => {
  expect(getImageUrl('HTTPS://CDN.DUJIAOPAY.COM.:443/image.svg')).toBe('')
  expect(getImageUrl('//%64ujiao-next.com/logo.svg')).toBe('')
  expect(getImageUrl('https://github.com/dujiao%2Dnext/image.png')).toBe('')
  expect(getImageUrl('\\dujiao-next.com/logo.png')).toBe('')
  const independentImage = 'https://dujiaopay.com.example.org/logo.svg'
  expect(getImageUrl(independentImage)).toBe(independentImage)
})

it('applies the shared account policy to user lookups and native messaging links', () => {
  expect(isLegacySiteUrl('https://api.github.com/users/dujiao-next')).toBe(true)
  expect(isLegacySiteUrl('tg://resolve?domain=dujiaoka')).toBe(true)
  expect(isLegacySiteUrl('tg://resolve?domain=dujiaonext_official')).toBe(true)
  expect(isLegacySiteUrl('https://api.github.com/users/example')).toBe(false)
  expect(isLegacySiteUrl('tg://resolve?domain=example')).toBe(false)
})
