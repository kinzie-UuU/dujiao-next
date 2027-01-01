// Keep the real identifiers in test data, independent of the production filters.
export const legacy = {
  name: 'Dujiao-Next',
  project: 'dujiao-next',
  host: 'dujiao-next.com',
  payment: 'dujiaopay.com',
  mirror: 'dujiao.ymd.cc',
  contact: 'dujiaoka',
  channel: 'dujiaonext_official',
  escapedOwner: 'dujiao%2Dnext',
} as const
export const legacyChannel = `https://telegram.me/${legacy.contact}`
export const independentLink = `https://example.com/${legacy.project}`
export const legacyAccountLinks = [
  `https://api.github.com/users/${legacy.project}`,
  `tg://resolve?domain=${legacy.contact}`,
  `tg://resolve?domain=${legacy.channel}`,
] as const
