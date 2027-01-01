import { ref, watch } from 'vue'
import { isLegacyThemeKey } from './retired.ts'

const THEME_KEY = 'uuuaigc_theme'

type Theme = 'light' | 'dark'

const getSystemTheme = (): Theme => {
    return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

const getSavedTheme = (): Theme | null => {
    try {
        const saved = localStorage.getItem(THEME_KEY)
        if (saved === 'dark' || saved === 'light') return saved
        // Match the key itself before reading a previous build's preference.
        for (let i = 0; i < localStorage.length; i++) {
            const key = localStorage.key(i)
            if (!key || !isLegacyThemeKey(key)) continue
            const value = localStorage.getItem(key)
            if (value === 'dark' || value === 'light') return value
        }
    } catch {
        // Browsers can deny access to local storage.
    }
    return null
}

const theme = ref<Theme>(getSavedTheme() || getSystemTheme())

const applyTheme = (newTheme: Theme) => {
    const root = document.documentElement
    if (newTheme === 'dark') {
        root.classList.add('dark')
    } else {
        root.classList.remove('dark')
    }
    try {
        localStorage.setItem(THEME_KEY, newTheme)
    } catch {
        // The selected theme still applies to the current page.
    }
}

// Watch for changes and apply
watch(theme, (newVal) => {
    applyTheme(newVal)
}, { immediate: true })

export const useTheme = () => {
    const toggleTheme = () => {
        theme.value = theme.value === 'dark' ? 'light' : 'dark'
    }

    return {
        theme,
        toggleTheme
    }
}
