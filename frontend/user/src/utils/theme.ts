import { ref, watch } from 'vue'
import { legacyNamespace } from '../../../shared/retired.ts'

const THEME_KEY = 'uuuaigc_theme'
// Read existing preferences without overwriting the settings of older builds.
const LEGACY_THEME_KEY = legacyNamespace + '_theme'

type Theme = 'light' | 'dark'

const getSystemTheme = (): Theme => {
    return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

const getSavedTheme = (): Theme | null => {
    try {
        for (const key of [THEME_KEY, LEGACY_THEME_KEY]) {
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
