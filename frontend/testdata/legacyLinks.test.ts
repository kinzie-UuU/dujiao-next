import { createHash } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

// Pin the exact historical specimen used by the Go migration and egress tests.
const notice = readFileSync(resolve(import.meta.dirname, '../../testsupport/retired/NOTICE.md'), 'utf8')
const name = /^UuUAiGC is based on the work of the original ([a-zA-Z0-9-]+) authors and contributors\.\n$/.exec(notice)?.[1]
if (!name || createHash('sha256').update(name + '\n').digest('hex') !== 'd94a0a91072e9968f8e60b29f212205012fac332fa44d6ef12dbbc8fd7b8a338') {
  throw new Error('Unreviewed attribution fixture')
}
const project = name.toLowerCase()
const namespace = project.slice(0, project.indexOf('-'))
const host = `${project}.com`
const contact = `${namespace}ka`

export const legacy = {
  name,
  project,
  host,
  payment: `${namespace}pay.com`,
  mirror: `${namespace}.ymd.cc`,
  contact,
  channel: `${namespace}next_official`,
  themeKey: `${namespace}_theme`,
  escapedOwner: project.replace('-', '%2D'),
  escapedHost: host.replace(/^d/, '%64'),
  escapedContact: contact.replace(/^d/, '%64'),
} as const
export const legacyHosts = [
  host, host.replace('-', ''), legacy.payment, legacy.mirror,
  `${contact}.com`, `${namespace}-api.ymd.cc`,
] as const
export const legacyChannel = `https://telegram.me/${legacy.contact}`
export const independentLink = `https://example.com/${legacy.project}`
export const legacyAccountLinks = [
  `https://api.github.com/users/${legacy.project}`,
  `tg://resolve?domain=${legacy.contact}`,
  `tg://resolve?domain=${legacy.channel}`,
] as const
