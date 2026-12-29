import { afterEach, expect, it, vi } from 'vitest'
import { createApp, nextTick, type App } from 'vue'
import i18n from '@/i18n'
import { fangfangOrigin, fangfangProtocol } from '@/utils/fangfangSupplier'
import SiteConnections from './SiteConnections.vue'

let app: App | undefined

afterEach(() => {
  app?.unmount()
  document.body.innerHTML = ''
  vi.unstubAllGlobals()
})

it('tests and edits a live supplier without toggling its status', async () => {
  const path = '/api/v1/admin/site-connections'
  const calls: string[] = []
  const connection = { id: 14, name: 'Supplier', protocol: fangfangProtocol, status: 'active', base_url: fangfangOrigin }
  vi.stubGlobal('fetch', async (input: string, options: RequestInit) => {
    const url = new URL(input, 'http://localhost')
    calls.push([options.method, url.pathname].join(' '))
    return Response.json({ status_code: 0, data: url.pathname === path ? [connection] : {} })
  })
  const root = document.createElement('div')
  document.body.append(root)
  app = createApp(SiteConnections)
  app.use(i18n)
  app.mount(root)
  await vi.waitFor(() => expect(root.textContent).toContain(connection.name))
  const click = (label: string) => {
    const button = Array.from(root.querySelectorAll('button')).find(item => item.textContent?.trim() === label)
    expect(button).toBeDefined()
    button!.click()
  }
  click('Ping')
  await vi.waitFor(() => expect(calls).toHaveLength(3))
  await nextTick()
  click(i18n.global.t('admin.common.edit'))
  await vi.waitFor(() => expect(document.querySelector('form')).toBeTruthy())
  document.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true, bubbles: true }))
  await vi.waitFor(() => expect(calls).toHaveLength(5))
  expect(calls).toEqual([
    'GET ' + path, 'POST ' + path + '/14/ping', 'GET ' + path,
    'PUT ' + path + '/14', 'GET ' + path,
  ])
})
