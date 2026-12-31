export function isLegacySiteUrl(value: string): boolean {
  try {
    const { hostname, pathname: encodedPath, protocol, searchParams } = new URL(value, 'https://example.invalid')
    const host = hostname.toLowerCase().replace(/\.+$/, '').replace(/^www\./, '')
    const pathname = encodedPath.replace(/%([\da-f]{2})/gi, (_, hex) => String.fromCharCode(parseInt(hex, 16)))
    return /(?:^|\.)(?:dujiao(?:-?next|ka|pay)\.com|dujiao(?:-api)?\.ymd\.cc)$/i.test(host) ||
      (/^(?:github\.com|raw\.githubusercontent\.com|codeload\.github\.com|api\.github\.com)$/.test(host) &&
        /^\/(?:repos\/|orgs\/|users\/)?dujiao-next(?:\/|$)/i.test(pathname)) ||
      (protocol === 'tg:' && host === 'resolve' && /^(?:dujiaoka|dujiaonext_official)$/i.test(searchParams.get('domain') || '')) ||
      (/^(?:telegram\.me|t\.me)$/.test(host) && /^\/(?:dujiaoka|dujiaonext_official)(?:\/|$)/i.test(pathname))
  } catch {
    return false
  }
}

export function getImageUrl(path: string | undefined | null): string {
  if (!path || isLegacySiteUrl(path)) return ''

  if (/^https?:\/\//i.test(path)) {
    return path
  }

  const apiBaseUrl = import.meta.env.VITE_API_BASE_URL || ''
  const normalizedPath = path.startsWith('/') ? path : `/${path}`

  const src = `${apiBaseUrl}${normalizedPath}`
  return isLegacySiteUrl(src) ? '' : src
}

export function getFirstImageUrl(images: any): string {
  if (!images) return ''

  let imageUrl = ''

  if (Array.isArray(images)) {
    imageUrl = images[0] || ''
  } else if (images.images && Array.isArray(images.images)) {
    imageUrl = images.images[0] || ''
  }

  return getImageUrl(imageUrl)
}
