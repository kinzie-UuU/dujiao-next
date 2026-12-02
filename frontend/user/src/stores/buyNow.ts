import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import type { CartItem } from './cart'
import { loadBuyNow, saveBuyNow } from '../utils/buyNowSelection'

export const useBuyNowStore = defineStore('buyNow', () => {
    const item = ref<CartItem | null>(loadBuyNow())

    const hasItem = computed(() => item.value !== null)

    const setItem = (newItem: CartItem) => {
        item.value = { ...newItem }
        saveBuyNow(item.value)
    }

    const clear = () => {
        item.value = null
        saveBuyNow(null)
    }

    return {
        item,
        hasItem,
        setItem,
        clear,
    }
})
