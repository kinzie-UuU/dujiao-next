import { adminUrl } from './adminBase'
import { getImageUrl } from './image'

const SITE_ICON_LINK_ID = 'site-favicon'
const DEFAULT_SITE_ICON = adminUrl('/favicon.png')

export function resolveSiteIconHref(value: unknown): string {
  const icon = String(value || '').trim()
  if (!icon || /(?:^|\/)dj\.svg(?:[?#]|$)/i.test(icon) || isLegacySiteUrl(icon)) return DEFAULT_SITE_ICON
  return getImageUrl(icon)
}

export function isLegacySiteUrl(value: string): boolean {
  try {
    const { hostname, pathname } = new URL(value, 'https://example.invalid')
    return /(?:^|\.)(?:dujiao-?next\.com|dujiao(?:-api)?\.ymd\.cc|dujiaopay\.com)$/i.test(hostname) ||
      (hostname === 'github.com' && /^\/dujiao-next(?:\/|$)/i.test(pathname))
  } catch {
    return false
  }
}

export function applySiteIcon(value: unknown) {
  const link = document.getElementById(SITE_ICON_LINK_ID) as HTMLLinkElement | null
  if (link) {
    link.href = resolveSiteIconHref(value)
  }
}
