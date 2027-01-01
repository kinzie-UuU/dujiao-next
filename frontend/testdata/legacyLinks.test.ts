import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

// Use the same independent specimen as the Go migration and egress tests.
const name = readFileSync(resolve(import.meta.dirname, '../../testsupport/retired/brand.txt'), 'utf8').trim()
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
