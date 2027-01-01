// Keep the real identifiers in test data, independent of the production filters.
const name = 'Dujiao-Next'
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
export const legacyChannel = `https://telegram.me/${legacy.contact}`
export const independentLink = `https://example.com/${legacy.project}`
export const legacyAccountLinks = [
  `https://api.github.com/users/${legacy.project}`,
  `tg://resolve?domain=${legacy.contact}`,
  `tg://resolve?domain=${legacy.channel}`,
] as const
