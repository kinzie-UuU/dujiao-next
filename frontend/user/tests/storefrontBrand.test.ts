import test from 'node:test'
import assert from 'node:assert/strict'
import { filterPaymentTargets, hasLegacyEmbed, isLegacySiteUrl, resolveStorefrontBrand, resolveStoreTitle } from '../src/utils/storefrontBrand.ts'
import { independentLink, legacy, legacyAccountLinks, legacyChannel, legacyHosts } from '../../testdata/legacyLinks.test.ts'

const stockSiteName = legacy.name

test('stock branding uses the store wordmark without requesting a remote icon', () => {
    const expected = { siteName: 'UuUAiGC', icon: '', logo: '', useWordmark: true }
    assert.deepEqual(resolveStorefrontBrand(), expected)
    assert.deepEqual(resolveStorefrontBrand({
        site_name: stockSiteName, site_icon: '/dj.svg?v=2', site_logo: `https://${legacy.host}/logo.png`,
    }), expected)
    assert.equal(isLegacySiteUrl(legacyChannel), true)
    assert.equal(isLegacySiteUrl(`https://github.com/${legacy.project}`), true)
})

test('matches complete stock names and preserves similar reseller names', () => {
    for (const name of [legacy.project, legacy.name.replace('-', ' '), legacy.contact, 'D&J Studio']) {
        assert.equal(resolveStoreTitle(name + ' · D&N', 'UuUAiGC'), 'UuUAiGC')
        assert.equal(resolveStoreTitle(name + ' Shop', 'UuUAiGC'), name + ' Shop')
    }
})

test('custom reseller names, images and links are preserved', () => {
    const custom = { site_name: 'Example Store', site_icon: '/custom.ico', site_logo: 'https://example.com/logo.svg' }
    assert.deepEqual(resolveStorefrontBrand(custom), {
        siteName: custom.site_name, icon: custom.site_icon, logo: custom.site_logo, useWordmark: false,
    })
    assert.equal(resolveStorefrontBrand({ site_name: custom.site_name }).useWordmark, false)
    assert.equal(isLegacySiteUrl('https://telegram.me/another_store'), false)
    assert.equal(isLegacySiteUrl(independentLink), false)
})

test('legacy script tags, release feeds and promotional links are excluded without blocking other hosts', () => {
    assert.equal(hasLegacyEmbed(`<script src="//ads-gateway.${legacy.host}/banner.js"></script>`), true)
    assert.equal(hasLegacyEmbed(`fetch('https://api.github.com/repos/${legacy.project}/releases')`), true)
    assert.equal(hasLegacyEmbed('<script src="https://example.com/banner.js"></script>'), false)
    assert.equal(isLegacySiteUrl(`https://t.me/${legacy.channel}`), true)
    assert.equal(isLegacySiteUrl(`https://${legacy.host}.example.org/`), false)
    assert.equal(resolveStoreTitle(stockSiteName, 'UuUAiGC'), 'UuUAiGC')
    assert.equal(resolveStoreTitle('Example Shop', 'UuUAiGC'), 'Example Shop')
})

test('checks the normalized destination before redirecting or rendering a QR image', () => {
    for (const url of [
        `  HTTPS://CDN.${legacy.payment.toUpperCase()}.:443/checkout  `,
        `//pay.${legacy.host}/image.png`,
        `https://user@${legacy.escapedHost}/example`,
        String.raw`https:\\${legacy.mirror}\image.png`,
        `https://t.me/${legacy.escapedContact}`,
        `https://api.github.com/repos/${legacy.escapedOwner}/releases`,
    ]) {
        const original = Object.freeze({ payment_id: 9, interaction_mode: 'redirect', pay_url: url, qr_code: url })
        const display = filterPaymentTargets(original)
        assert.deepEqual(display, { payment_id: 9, interaction_mode: 'redirect', pay_url: '', qr_code: '' })
        assert.equal(original.pay_url, url)
    }
    assert.equal(hasLegacyEmbed(String.raw`fetch("https:\/\/${legacy.host}\/config")`), true)
})

test('preserves independent valid links, payment protocols, and non-link QR payloads', () => {
    const retired = `//${legacy.payment}/a`
    const pay = 'alipays://platformapi/startapp?appId=123'
    const qr = 'weixin://wxpay/bizpayurl?pr=fixture'
    assert.deepEqual(filterPaymentTargets({ pay_url: retired, qr_code: qr }), { pay_url: '', qr_code: qr })
    assert.deepEqual(filterPaymentTargets({ pay_url: pay, qr_code: retired }), { pay_url: pay, qr_code: '' })
    for (const payload of [
        '00020101021226EXAMPLE-QR-REFERENCE',
        'data:image/png;base64,ZmFrZQ==',
        `https://example.org/${legacy.project}?code=1`,
        `https://checkout.example.net/?next=${legacy.payment}`,
        `https://${legacy.payment}.example.org/pay`,
    ]) {
        const original = { pay_url: pay, qr_code: payload }
        assert.equal(filterPaymentTargets(original), original)
    }
})

test('matches all retired domain families at hostname boundaries only', () => {
    for (const host of legacyHosts) {
        assert.equal(isLegacySiteUrl(`https://${host}`), true)
        assert.equal(isLegacySiteUrl(`https://x.${host.toUpperCase()}./image`), true)
        assert.equal(isLegacySiteUrl(`https://not-${host}`), false)
        assert.equal(isLegacySiteUrl(`https://${host}.example.org`), false)
    }
    assert.equal(isLegacySiteUrl(`https://t.me/${legacy.channel}/1`), true)
    assert.equal(isLegacySiteUrl(`https://t.me/${legacy.channel}_other`), false)
})

test('shared service aliases match the server policy and preserve independent origins', () => {
    for (const value of legacyAccountLinks) {
        assert.equal(isLegacySiteUrl(value), true)
        assert.equal(hasLegacyEmbed('open("' + value + '")'), true)
    }
    assert.equal(isLegacySiteUrl('https://api.github.com/users/example'), false)
    assert.equal(isLegacySiteUrl('tg://resolve?domain=example'), false)
})
