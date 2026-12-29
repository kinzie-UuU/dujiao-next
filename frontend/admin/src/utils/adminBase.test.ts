import { afterEach, expect, it, vi } from 'vitest'

afterEach(() => {
  document.querySelector('base')?.remove()
  vi.resetModules()
})

it.each([
  ['__UUUAIGC_ADMIN_BASE__/', '/orders'],
  ['/uuuaigc-admin/', '/uuuaigc-admin/orders'],
  ['/', '/orders'],
])('resolves the admin prefix from %s', async (href, expected) => {
  const base = document.createElement('base')
  base.setAttribute('href', href)
  document.head.append(base)
  const { adminUrl } = await import('./adminBase')
  expect(adminUrl('orders')).toBe(expected)
  expect(adminUrl('/orders')).toBe(expected)
})
