import test from 'node:test'
import assert from 'node:assert/strict'
import { hasLegacyEmbed, isLegacySiteUrl, resolveStorefrontBrand, resolveStoreTitle } from '../src/utils/storefrontBrand.ts'

test('stock branding uses the store wordmark without requesting a remote icon', () => {
    const expected = { siteName: 'UuUAiGC', icon: '', logo: '', useWordmark: true }
    assert.deepEqual(resolveStorefrontBrand(), expected)
    assert.deepEqual(resolveStorefrontBrand({
        site_name: 'Dujiao-Next', site_icon: '/dj.svg?v=2', site_logo: 'https://dujiao-next.com/logo.png',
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
    assert.equal(resolveStoreTitle('Dujiao-Next', 'UuUAiGC'), 'UuUAiGC')
    assert.equal(resolveStoreTitle('Example Shop', 'UuUAiGC'), 'Example Shop')
})
