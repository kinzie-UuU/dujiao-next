import test from 'node:test'
import assert from 'node:assert/strict'
import { nextTick } from 'vue'
import { legacy as previousSettings } from '../../testdata/legacyLinks.test.ts'

const current = 'uuuaigc_theme'
const legacy = previousSettings.themeKey

for (const [scenario, preferred, previous, expected] of [
    ['keeps an existing dark preference', null, 'dark', 'dark'],
    ['prefers the new setting over an older build', 'light', 'dark', 'light'],
    ['ignores unusable values', 'invalid', 'invalid', 'light'],
    ['supports blocked storage', null, null, 'light'],
] as const) {
    test(scenario, async t => {
        const values = new Map([[current, preferred], [legacy, previous]])
        const classes = new Set<string>()
        const browser = {
            window: { matchMedia: () => ({ matches: false }) },
            document: { documentElement: { classList: {
                add: (key: string) => classes.add(key),
                remove: (key: string) => classes.delete(key),
            } } },
            localStorage: {
                length: values.size + 1,
                key: (i: number) => ['custom_theme', ...values.keys()][i] ?? null,
                getItem: (key: string) => {
                    assert.notEqual(key, 'custom_theme')
                    if (preferred === 'light') assert.equal(key, current)
                    return values.get(key)
                },
                setItem: (key: string, value: string) => values.set(key, value),
            },
        }
        for (const [name, value] of Object.entries(browser)) {
            const original = Object.getOwnPropertyDescriptor(globalThis, name)
            t.after(() => {
                if (original) Object.defineProperty(globalThis, name, original)
                else Reflect.deleteProperty(globalThis, name)
            })
            const blocked = name === 'localStorage' && scenario === 'supports blocked storage'
            Object.defineProperty(globalThis, name, {
                configurable: true,
                get() {
                    if (blocked) throw new Error('storage blocked')
                    return value
                },
            })
        }
        const { useTheme } = await import('../src/utils/theme.ts?' + encodeURIComponent(scenario))
        const { theme, toggleTheme } = useTheme()
        assert.equal(theme.value, expected)
        assert.equal(classes.has('dark'), expected === 'dark')
        if (scenario !== 'supports blocked storage') assert.equal(values.get(current), expected)
        toggleTheme()
        await nextTick()
        assert.equal(classes.has('dark'), expected === 'light')
        assert.equal(values.get(legacy), previous)
        if (scenario !== 'supports blocked storage') assert.equal(values.get(current), theme.value)
    })
}
