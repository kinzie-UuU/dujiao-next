// The saved wire protocol is also the namespace for old links and local preferences.
// Keep this independent of test fixtures and never use it as an outbound destination.
export const legacyStandardProtocol = 'dujiao-next'
export const legacyNamespace = legacyStandardProtocol.slice(0, legacyStandardProtocol.indexOf('-'))

const retiredHosts = [
  legacyStandardProtocol + '.com',
  legacyStandardProtocol.replace('-', '') + '.com',
  legacyNamespace + 'ka.com',
  legacyNamespace + 'pay.com',
  legacyNamespace + '.ymd.cc',
  legacyNamespace + '-api.ymd.cc',
]
const githubOwner = new RegExp('^/(?:repos/|orgs/|users/)?' + legacyStandardProtocol + '(?:/|$)', 'i')
const telegramAccount = new RegExp('^' + legacyNamespace + '(?:ka|next_official)$', 'i')

export function isLegacySiteUrl(value: string): boolean {
  try {
    const { hostname, pathname: encodedPath, protocol, searchParams } = new URL(value, 'https://example.invalid')
    const host = hostname.toLowerCase().replace(/\.+$/, '').replace(/^www\./, '')
    if (retiredHosts.some(domain => host === domain || host.endsWith('.' + domain))) return true
    const pathname = encodedPath.replace(/%([\da-f]{2})/gi, (_, hex) => String.fromCharCode(parseInt(hex, 16)))
    if (/^(?:github\.com|raw\.githubusercontent\.com|codeload\.github\.com|api\.github\.com)$/.test(host)) {
      return githubOwner.test(pathname)
    }
    if (protocol === 'tg:' && host === 'resolve') return telegramAccount.test(searchParams.get('domain') || '')
    if (/^(?:telegram\.me|t\.me)$/.test(host)) return telegramAccount.test(pathname.split('/', 2)[1] || '')
    return false
  } catch {
    return false
  }
}
