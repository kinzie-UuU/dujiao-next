import { test } from 'node:test'
import assert from 'node:assert/strict'
import { loadBuyNow, saveBuyNow } from '../src/utils/buyNowSelection.ts'

const key = 'uuuaigc-buy-now-selection-v1'
function storage() {
    const values = new Map<string, string>()
    return { getItem: (k: string) => values.get(k) ?? null, setItem: (k: string, v: string) => { values.set(k, v) }, removeItem: (k: string) => { values.delete(k) } }
}
const item = { productId: 4, skuId: 68, slug: 'claude-pro-recharge', title: { 'zh-CN': 'Claude Pro' }, priceAmount: '349.00', quantity: 1 }

test('selection survives a fresh document while credentials and form inputs are excluded', () => {
    const tab = storage()
    saveBuyNow({ ...item, email: 'private@example.test', password: 'secret', token: 'secret', manualFormValues: { password: 'secret' } } as typeof item, tab)
    assert.deepEqual(loadBuyNow(tab), item)
    assert.equal(tab.getItem(key)?.includes('secret'), false)
    assert.equal(loadBuyNow(storage()), null)
})

test('order completion clears the persisted selection', () => {
    const tab = storage()
    saveBuyNow(item, tab)
    saveBuyNow(null, tab)
    assert.equal(loadBuyNow(tab), null)
    assert.equal(tab.getItem(key), null)
})

test('stale, future, malformed and invalid selections fail closed', () => {
    for (const value of [
        { savedAt: Date.now() - 1800001, item },
        { savedAt: Date.now() + 60000, item },
        { savedAt: Date.now(), item: { ...item, quantity: 0 } },
        { savedAt: Date.now(), item: { ...item, productId: '4' } },
        null,
    ]) {
        const tab = storage()
        tab.setItem(key, JSON.stringify(value))
        assert.equal(loadBuyNow(tab), null)
        assert.equal(tab.getItem(key), null)
    }
    const tab = storage()
    tab.setItem(key, '{')
    assert.equal(loadBuyNow(tab), null)
})

test('unavailable session storage never breaks checkout', () => {
    const fail = () => { throw new Error('Storage disabled') }
    const tab = { getItem: fail, setItem: fail, removeItem: fail }
    assert.doesNotThrow(() => saveBuyNow(item, tab))
    assert.doesNotThrow(() => saveBuyNow(null, tab))
    assert.equal(loadBuyNow(tab), null)
})

test('replacement quota failure removes the previously saved selection', () => {
    const tab = storage()
    assert.equal(saveBuyNow(item, tab), true)
    tab.setItem = () => { throw new Error('QuotaExceededError') }
    assert.equal(saveBuyNow({ ...item, productId: 5, slug: 'gpt-plus-ios-us' }, tab), false)
    assert.equal(tab.getItem(key), null)
    assert.equal(loadBuyNow(tab), null)
})

test('clear still works with denied writes and later successful saves remain recoverable', () => {
    const tab = storage()
    saveBuyNow(item, tab)
    const write = tab.setItem
    tab.setItem = () => { throw new Error('QuotaExceededError') }
    assert.equal(saveBuyNow(null, tab), true)
    assert.equal(loadBuyNow(tab), null)
    tab.setItem = write
    const replacement = { ...item, productId: 5, slug: 'gpt-plus-ios-us' }
    assert.equal(saveBuyNow(replacement, tab), true)
    assert.deepEqual(loadBuyNow(tab), replacement)
})

test('write and removal denial reports failure without promising persistence revocation', () => {
    const tab = storage()
    saveBuyNow(item, tab)
    tab.setItem = tab.removeItem = () => { throw new Error('Storage denied') }
    assert.equal(saveBuyNow({ ...item, productId: 5, slug: 'gpt-plus-ios-us' }, tab), false)
    assert.equal(saveBuyNow(null, tab), false)
    // The current-page store keeps its own value; a new document cannot revoke
    // a readable previous value when every storage mutation is prohibited.
    assert.deepEqual(loadBuyNow(tab), item)
})
