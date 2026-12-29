import { adminUrl } from './adminBase'
import { getImageUrl, isLegacySiteUrl } from './image'

const SITE_ICON_LINK_ID = 'site-favicon'
const DEFAULT_SITE_ICON = adminUrl('/favicon.png')

export function resolveSiteIconHref(value: unknown): string {
  const icon = String(value || '').trim()
  if (!icon || /(?:^|\/)dj\.svg(?:[?#]|$)/i.test(icon) || isLegacySiteUrl(icon)) return DEFAULT_SITE_ICON
  return getImageUrl(icon)
}

export function applySiteIcon(value: unknown) {
  const link = document.getElementById(SITE_ICON_LINK_ID) as HTMLLinkElement | null
  if (link) {
    link.href = resolveSiteIconHref(value)
  }
}
