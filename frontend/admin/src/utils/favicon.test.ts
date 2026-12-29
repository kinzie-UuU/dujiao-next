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
