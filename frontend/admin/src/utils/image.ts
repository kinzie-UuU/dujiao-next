import { isLegacySiteUrl } from '../../../shared/retired.ts'

export { isLegacySiteUrl }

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
