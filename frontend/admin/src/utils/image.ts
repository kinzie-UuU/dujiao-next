export function isLegacySiteUrl(value: string): boolean {
  try {
    const { hostname, pathname } = new URL(value, 'https://example.invalid')
    const host = hostname.replace(/\.$/, '').replace(/^www\./, '')
    return /(?:^|\.)(?:dujiao(?:-?next|ka|pay)\.com|dujiao(?:-api)?\.ymd\.cc)$/i.test(host) ||
      (/^(?:github\.com|raw\.githubusercontent\.com|codeload\.github\.com|api\.github\.com)$/.test(host) &&
        /^\/(?:repos\/|orgs\/)?dujiao-next(?:\/|$)/i.test(pathname)) ||
      (/^(?:telegram\.me|t\.me)$/.test(host) && /^\/(?:dujiaoka|dujiaonext_official)(?:\/|$)/i.test(pathname))
  } catch {
    return false
  }
}

export function getImageUrl(path: string | undefined | null): string {
  if (!path || (/^(?:https?:)?\/\//i.test(path) && isLegacySiteUrl(path))) return ''

  if (path.startsWith('http://') || path.startsWith('https://')) {
    return path
  }

  const apiBaseUrl = import.meta.env.VITE_API_BASE_URL || ''
  const normalizedPath = path.startsWith('/') ? path : `/${path}`

  return `${apiBaseUrl}${normalizedPath}`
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
