import { afterEach, expect, it, vi } from 'vitest'
import { createApp, nextTick, type App } from 'vue'
import i18n from '@/i18n'
import { fangfangOrigin, fangfangProtocol } from '@/utils/fangfangSupplier'
import SiteConnections from './SiteConnections.vue'
import { legacy } from '../../../../testdata/legacyLinks.test.ts'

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

it('creates UuUAiGC connections and preserves the saved protocol on edit', async () => {
  const path = '/api/v1/admin/site-connections'
  const writes: Array<[string, string, string]> = []
  const legacyProtocol = legacy.project
  const connections = [legacyProtocol, 'uuuaigc', '', undefined].map((protocol, i) => ({
    id: i + 1, protocol, status: 'active', name: 'Store ' + i, base_url: 'https://example.org', api_key: 'fixture',
  }))
  vi.stubGlobal('fetch', async (input: string, options: RequestInit) => {
    const url = new URL(input, 'http://localhost')
    if (options.method !== 'GET') {
      writes.push([options.method!, url.pathname, JSON.parse(String(options.body)).protocol])
    }
    return Response.json({ status_code: 0, data: options.method === 'GET' ? connections : {} })
  })
  const root = document.createElement('div')
  document.body.append(root)
  app = createApp(SiteConnections)
  app.use(i18n)
  app.mount(root)
  const open = async (key: string, index = 0) => {
    const label = i18n.global.t(key)
    const buttons = Array.from(root.querySelectorAll('button')).filter(item => item.textContent?.trim() === label)
    buttons[index]!.click()
    await vi.waitFor(() => expect(document.querySelector('form')).toBeTruthy())
    return document.querySelector('form')!
  }
  const submit = async (form: HTMLFormElement) => {
    form.dispatchEvent(new Event('submit', { cancelable: true, bubbles: true }))
    await vi.waitFor(() => expect(document.querySelector('form')).toBeNull())
  }
  await vi.waitFor(() => expect(root.textContent).toContain('UuUAiGC API'))
  expect(root.textContent).not.toContain(legacyProtocol)
  for (const [index, connection] of connections.entries()) {
    const form = await open('admin.common.edit', index)
    const trigger = form.querySelector('button[role="combobox"]')!
    expect(trigger.hasAttribute('disabled')).toBe(true)
    expect(trigger.textContent).toContain('API')
    expect(trigger.textContent).not.toContain(legacyProtocol)
    const expected = connection.protocol || 'uuuaigc'
    if (expected === 'uuuaigc') expect(trigger.textContent).toContain('UuUAiGC API')
    await submit(form)
    expect(writes[index]).toEqual(['PUT', path + '/' + connection.id, expected])
  }
  const form = await open('siteConnections.createButton')
  expect(form.querySelector('button[role="combobox"]')?.textContent).toContain('UuUAiGC API')
  for (const [index, value] of ['Example', 'https://example.org', 'fixture'].entries()) {
    const input = form.querySelectorAll('input')[index]!
    input.value = value
    input.dispatchEvent(new Event('input', { bubbles: true }))
  }
  await nextTick()
  await submit(form)
  expect(writes[connections.length]).toEqual(['POST', path, 'uuuaigc'])
  expect(writes).toHaveLength(connections.length + 1)
})
