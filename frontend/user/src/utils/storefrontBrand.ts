const stockName = /^(?:dujiao(?:[- ]?next|ka)?|[独獨]角(?:[数數]?卡|[獸兽])?|D&J(?: Studio)?)(?: · D&N)?$/i
const stockIcon = /(?:^|\/)dj\.svg(?:[?#]|$)/i

// Old installations can still send the original defaults in /public/config.
// Resolve display values locally without changing saved reseller settings.
export function isLegacySiteUrl(value: unknown): boolean {
    const link = String(value || '').trim()
    if (!link) return false
    try {
        const { hostname, pathname: encodedPath, protocol, searchParams } = new URL(link, 'https://example.invalid')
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

// Template contents are inert. Review decoded attributes before inserting
// store-managed markup, keeping unrelated HTML byte-for-byte unchanged.
export function filterLegacyHtml(html: string): string {
    if (!html || typeof document === 'undefined' || !/(?:src(?:set)?|href|poster)\s*=/i.test(html)) return html
    const template = document.createElement('template')
    template.innerHTML = html
    let changed = false
    for (const element of template.content.querySelectorAll('[href],[src],[poster],[srcset]')) {
        for (const name of ['href', 'src', 'poster', 'srcset']) {
            const raw = element.getAttribute(name)
            if (!raw) continue
            const urls = name === 'srcset' ? raw.split(',').map(item => item.trim().split(/\s+/)[0]) : [raw]
            if (urls.some(isLegacySiteUrl)) {
                element.removeAttribute(name)
                changed = true
            }
        }
    }
    return changed ? template.innerHTML : html
}

// Only clear the disallowed fields on a display copy. The payment ID and status
// are still needed for polling even if no payable link remains.
export function filterPaymentTargets<T extends { pay_url?: unknown; qr_code?: unknown }>(payment: T): T {
    if (!payment) return payment
    const blockLink = isLegacySiteUrl(payment.pay_url)
    const blockQR = isLegacySiteUrl(payment.qr_code)
    if (!blockLink && !blockQR) return payment
    return {
        ...payment,
        ...(blockLink ? { pay_url: '' } : {}),
        ...(blockQR ? { qr_code: '' } : {}),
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
    const urls = code.replace(/\\\//g, '/').match(/(?:https?:|tg:)?\/\/[^\s"'<>]+/gi)
    return Boolean(urls?.some(isLegacySiteUrl)) || (code.includes('<') && filterLegacyHtml(code) !== code)
}

export function resolveStoreTitle(value: unknown, fallback: string): string {
    const title = String(value || '').trim()
    return title && !stockName.test(title) ? title : fallback
}
