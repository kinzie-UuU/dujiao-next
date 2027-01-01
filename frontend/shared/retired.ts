// Same SHA-256 pins as internal/shared/egress. Keep the original test input
// independent of this table. Only whole DNS suffixes and exact accounts match.
const retiredHosts = [
  [15, 'ed50d27c5615d36244a2612f2999919aa94c1cf1fcdc3c14fcabf0c2f9ec8087'],
  [14, 'cb91855b54225c4f19220ccf6e82b0f45e7c86df4ac6310510a1a733786dfdca'],
  [12, '647c9dab6421c0602be9e7b07f6cde59e8464d8bd2a65acade19e2bedd771570'],
  [13, '67b581370da8c1a33d78631f5a774f8d71b34a42cd60b9caf2711e0bf7357753'],
  [13, '6d5bf2b348d13810bb0d16cb963e9489a03f7a66f1525b1033eb9b9b67b5dd2d'],
  [17, 'c6401a879995ffb7d748e580a604a3c4a72ded503ec59350d0d7f6227d9d8ec4'],
] as const
const standardProtocol = 'a98775514a6e4a68385c550e39013a37db9952775f98ab1d9e2898f952dcb3da'
const telegramAccounts = new Set([
  '825d2feb9c3cc6ff6e12fcdbfb9ff3da39110fc478b1a4c9296ac59483746966',
  '59052febda8efb2910a5d568667690c3b2b21b8b84bf44162d600a4fbfb06085',
])

// Each frontend has its own locked dependencies. Link filtering must finish
// synchronously before a browser assigns an image, payment or redirect URL.
export function createRetiredPolicy(fingerprint: (value: string) => string) {
  function isLegacyProtocol(value: string): boolean {
    return value.length === 11 && fingerprint(value) === standardProtocol
  }

  function isTelegramAccount(name: string): boolean {
    return (name.length === 8 || name.length === 19)
      && /^[a-z_]+$/i.test(name) && telegramAccounts.has(fingerprint(name.toLowerCase()))
  }

  function isLegacySiteUrl(value: string): boolean {
    let url: URL
    try {
      url = new URL(value, 'https://example.invalid')
    } catch {
      return false
    }
    const host = url.hostname.toLowerCase().replace(/\.+$/, '').replace(/^www\./, '')
    // Relative URLs resolve to our reserved base, never to a remote service.
    if (host === 'example.invalid') return false
    if (retiredHosts.some(([size, digest]) =>
      (host.length === size || host[host.length - size - 1] === '.') && fingerprint(host.slice(-size)) === digest
    )) return true
    if (url.protocol === 'tg:' && host === 'resolve') return isTelegramAccount(url.searchParams.get('domain') || '')
    const pathname = url.pathname.replace(/%([\da-f]{2})/gi, (_, hex) => String.fromCharCode(parseInt(hex, 16)))
    if (/^(?:github\.com|raw\.githubusercontent\.com|codeload\.github\.com|api\.github\.com)$/.test(host)) {
      const owner = /^\/(?:repos\/|orgs\/|users\/)?([a-z-]{11})(?:\/|$)/i.exec(pathname)?.[1]
      return !!owner && isLegacyProtocol(owner.toLowerCase())
    }
    return /^(?:telegram\.me|t\.me)$/.test(host) && isTelegramAccount(pathname.split('/', 2)[1] || '')
  }

  return { isLegacyProtocol, isLegacySiteUrl }
}
