const stockName = /^(?:dujiao(?:[- ]?next)?|[独獨]角(?:[卡獸兽])?|D&J Studio)(?: · D&N)?$/i
const stockIcon = /(?:^|\/)dj\.svg(?:[?#]|$)/i

// Old installations can still send the original defaults in /public/config.
// Resolve display values locally without changing saved reseller settings.
export function isLegacySiteUrl(value: unknown): boolean {
    const link = String(value || '').trim()
    if (!link) return false
    try {
        const { hostname, pathname } = new URL(link, 'https://example.invalid')
        return /(?:^|\.)(?:dujiao-?next\.com|dujiao(?:-api)?\.ymd\.cc|dujiaopay\.com)$/i.test(hostname) ||
            (hostname === 'github.com' && /^\/dujiao-next(?:\/|$)/i.test(pathname)) ||
            (/^(?:telegram\.me|t\.me)$/.test(hostname) && /^\/dujiaoka\/?$/i.test(pathname))
    } catch {
        return false
    }
}

export function resolveStorefrontBrand(brand?: { site_name?: string; site_icon?: string; site_logo?: string }) {
    const name = String(brand?.site_name || '').trim()
    const asset = (value?: string) => {
        const path = String(value || '').trim()
        return stockIcon.test(path) || isLegacySiteUrl(path) ? '' : path
    }
    const siteName = !name || stockName.test(name) ? 'UuUAiGC' : name
    const logo = asset(brand?.site_logo)
    const useWordmark = (!logo && siteName === 'UuUAiGC') || /\/logo-uuuaigc-transparent-v2\.svg(?:[?#]|$)/.test(logo)
    return { siteName, logo, useWordmark, icon: asset(brand?.site_icon) }
}
