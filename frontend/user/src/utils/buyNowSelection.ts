import type { CartItem } from '../stores/cart'

const key = 'uuuaigc-buy-now-selection-v1'
const lifetime = 30 * 60 * 1000
const fields = ['productId', 'skuId', 'skuCode', 'skuSpecValues', 'slug', 'title', 'priceAmount', 'wholesalePrices', 'image', 'quantity', 'minPurchaseQuantity', 'maxPurchaseQuantity', 'purchaseType', 'fulfillmentType', 'manualFormSchema', 'paymentChannelIds', 'skuManualStockTotal', 'skuManualStockLocked', 'skuManualStockSold', 'skuAutoStockAvailable', 'skuUpstreamStock', 'skuStockStatus', 'skuStockDisplayMode', 'skuStockDisplay', 'skuStockRangeMin', 'skuStockRangeMax', 'skuStockQuantityHidden', 'skuStockEnforced', 'skuStockSnapshotAt']
type SelectionStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>

function selection(value: unknown): CartItem | null {
    if (!value || typeof value !== 'object') return null
    const item = value as Record<string, unknown>
    if (!Number.isSafeInteger(item.productId) || Number(item.productId) <= 0 ||
        !Number.isSafeInteger(item.quantity) || Number(item.quantity) <= 0 ||
        typeof item.slug !== 'string' || !item.slug) return null
    return Object.fromEntries(fields.filter(field => Object.prototype.hasOwnProperty.call(item, field)).map(field => [field, item[field]])) as unknown as CartItem
}

// Persist only the public selection in this tab, never checkout inputs or credentials.
export function saveBuyNow(value: CartItem | null, storage?: SelectionStorage): boolean {
    let target: SelectionStorage | undefined
    try {
        target = storage ?? globalThis.sessionStorage
        const item = selection(value)
        if (item) target.setItem(key, JSON.stringify({ savedAt: Date.now(), item }))
        else target.removeItem(key)
        return true
    } catch {
        // A failed replacement must not leave a readable previous selection.
        // If deletion is also denied, only the current-page selection is reliable.
        try { target?.removeItem(key) } catch { /* No writable storage remains. */ }
        return false
    }
}

export function loadBuyNow(storage?: SelectionStorage): CartItem | null {
    try {
        const target = storage ?? globalThis.sessionStorage
        const saved = JSON.parse(target.getItem(key) || 'null')
        if (saved && Number.isFinite(saved.savedAt) && saved.savedAt <= Date.now() && Date.now() - saved.savedAt < lifetime) {
            const item = selection(saved.item)
            if (item) return item
        }
        target.removeItem(key)
    } catch { /* Missing or malformed data is an empty selection. */ }
    return null
}
