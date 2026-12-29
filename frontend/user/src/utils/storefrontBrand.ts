const stockName = /^(?:dujiao(?:[- ]?next|ka)?|[独獨]角(?:[数數]?卡|[獸兽])?|D&J(?: Studio)?)(?: · D&N)?$/i
const stockIcon = /(?:^|\/)dj\.svg(?:[?#]|$)/i

// Old installations can still send the original defaults in /public/config.
// Resolve display values locally without changing saved reseller settings.
export function isLegacySiteUrl(value: unknown): boolean {
    const link = String(value || '').trim()
    if (!link) return false
    try {
        const { hostname, pathname } = new URL(link, 'https://example.invalid')
        const host = hostname.replace(/\.$/, '').replace(/^www\./, '')
        return /(?:^|\.)(?:dujiao(?:-?next|ka|pay)\.com|dujiao(?:-api)?\.ymd\.cc)$/i.test(host) ||
            (/^(?:github\.com|raw\.githubusercontent\.com|codeload\.github\.com|api\.github\.com)$/.test(host) &&
                /^\/(?:repos\/|orgs\/)?dujiao-next(?:\/|$)/i.test(pathname)) ||
            (/^(?:telegram\.me|t\.me)$/.test(host) && /^\/(?:dujiaoka|dujiaonext_official)(?:\/|$)/i.test(pathname))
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

// Ignore legacy links embedded in previously saved script snippets without rewriting the source.
export function hasLegacyEmbed(code: string): boolean {
    const urls = code.match(/(?:https?:)?\/\/[^\s"'<>]+/gi)
    return urls?.some(isLegacySiteUrl) ?? false
}

export function resolveStoreTitle(value: unknown, fallback: string): string {
    const title = String(value || '').trim()
    return title && !stockName.test(title) ? title : fallback
}
