import test from 'node:test'
import assert from 'node:assert/strict'
import { filterPaymentTargets, hasLegacyEmbed, isLegacySiteUrl, resolveStorefrontBrand, resolveStoreTitle } from '../src/utils/storefrontBrand.ts'

const stockSiteName = 'Dujiao-Next'

test('stock branding uses the store wordmark without requesting a remote icon', () => {
    const expected = { siteName: 'UuUAiGC', icon: '', logo: '', useWordmark: true }
    assert.deepEqual(resolveStorefrontBrand(), expected)
    assert.deepEqual(resolveStorefrontBrand({
        site_name: stockSiteName, site_icon: '/dj.svg?v=2', site_logo: 'https://dujiao-next.com/logo.png',
    }), expected)
    assert.equal(isLegacySiteUrl('https://telegram.me/dujiaoka'), true)
    assert.equal(isLegacySiteUrl('https://github.com/dujiao-next'), true)
})

test('custom reseller names, images and links are preserved', () => {
    const custom = { site_name: 'Example Store', site_icon: '/custom.ico', site_logo: 'https://example.com/logo.svg' }
    assert.deepEqual(resolveStorefrontBrand(custom), {
        siteName: custom.site_name, icon: custom.site_icon, logo: custom.site_logo, useWordmark: false,
    })
    assert.equal(resolveStorefrontBrand({ site_name: custom.site_name }).useWordmark, false)
    assert.equal(isLegacySiteUrl('https://telegram.me/another_store'), false)
    assert.equal(isLegacySiteUrl('https://example.com/dujiao-next'), false)
})

test('legacy script tags, release feeds and promotional links are excluded without blocking other hosts', () => {
    assert.equal(hasLegacyEmbed('<script src="//ads-gateway.dujiao-next.com/banner.js"></script>'), true)
    assert.equal(hasLegacyEmbed("fetch('https://api.github.com/repos/dujiao-next/releases')"), true)
    assert.equal(hasLegacyEmbed('<script src="https://example.com/banner.js"></script>'), false)
    assert.equal(isLegacySiteUrl('https://t.me/dujiaonext_official'), true)
    assert.equal(isLegacySiteUrl('https://dujiao-next.com.example.org/'), false)
    assert.equal(resolveStoreTitle(stockSiteName, 'UuUAiGC'), 'UuUAiGC')
    assert.equal(resolveStoreTitle('Example Shop', 'UuUAiGC'), 'Example Shop')
})

test('checks the normalized destination before redirecting or rendering a QR image', () => {
    for (const url of [
        '  HTTPS://CDN.DUJIAOPAY.COM.:443/checkout  ',
        '//pay.dujiao-next.com/image.png',
        'https://user@%64ujiao-next.com/example',
        String.raw`https:\\dujiao.ymd.cc\image.png`,
        'https://t.me/%64ujiaoka',
        'https://api.github.com/repos/dujiao%2Dnext/releases',
    ]) {
        const original = Object.freeze({ payment_id: 9, interaction_mode: 'redirect', pay_url: url, qr_code: url })
        const display = filterPaymentTargets(original)
        assert.deepEqual(display, { payment_id: 9, interaction_mode: 'redirect', pay_url: '', qr_code: '' })
        assert.equal(original.pay_url, url)
    }
    assert.equal(hasLegacyEmbed(String.raw`fetch("https:\/\/dujiao-next.com\/config")`), true)
})

test('preserves independent valid links, payment protocols, and non-link QR payloads', () => {
    const retired = '//dujiaopay.com/a'
    const pay = 'alipays://platformapi/startapp?appId=123'
    const qr = 'weixin://wxpay/bizpayurl?pr=fixture'
    assert.deepEqual(filterPaymentTargets({ pay_url: retired, qr_code: qr }), { pay_url: '', qr_code: qr })
    assert.deepEqual(filterPaymentTargets({ pay_url: pay, qr_code: retired }), { pay_url: pay, qr_code: '' })
    for (const payload of [
        '00020101021226EXAMPLE-QR-REFERENCE',
        'data:image/png;base64,ZmFrZQ==',
        'https://example.org/dujiao-next?code=1',
        'https://checkout.example.net/?next=dujiaopay.com',
        'https://dujiaopay.com.example.org/pay',
    ]) {
        const original = { pay_url: pay, qr_code: payload }
        assert.equal(filterPaymentTargets(original), original)
    }
})

test('shared service aliases match the server policy and preserve independent origins', () => {
    for (const value of ['https://api.github.com/users/dujiao-next', 'tg://resolve?domain=dujiaoka', 'tg://resolve?domain=dujiaonext_official']) {
        assert.equal(isLegacySiteUrl(value), true)
        assert.equal(hasLegacyEmbed('open("' + value + '")'), true)
    }
    assert.equal(isLegacySiteUrl('https://api.github.com/users/example'), false)
    assert.equal(isLegacySiteUrl('tg://resolve?domain=example'), false)
})
