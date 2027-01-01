import { sha256 } from '@noble/hashes/sha2.js'
import { bytesToHex, utf8ToBytes } from '@noble/hashes/utils.js'
import { createRetiredPolicy } from '../../../shared/retired.ts'

const fingerprint = (value: string) => bytesToHex(sha256(utf8ToBytes(value)))
export const { isLegacySiteUrl } = createRetiredPolicy(fingerprint)

// Only the old default names should fall back to the store wordmark.
// Preserve reseller names, including names with a longer matching prefix.
export function isStockName(value: string): boolean {
    const name = value.replace(/ · D&N$/i, '')
    if (/^D&J(?: Studio)?$/i.test(name)) return true
    const latin = /^([a-z]{6})(?:[- ]?next|ka)?$/i.exec(name)
    if (latin) return fingerprint(latin[1]!.toLowerCase()) === 'de04edf28360bad8736cca55f86562882182ec624f8e943682ef6cf5eabcac24'
    const stock = /^(.{2})(?:[数數]?卡|[獸兽])?$/.exec(name)
    if (!stock) return false
    const digest = fingerprint(stock[1]!)
    return digest === 'f62da75a8dd190a430ae5ae6de999ed56cd638468098c3a0b7cb42bc6918b238'
        || digest === '311cb9bb07e186993c0778128b2e2e43c78b30c4255bb3e884f5254fe2afb5bf'
}

export function isLegacyThemeKey(key: string): boolean {
    return key.length === 12 && key.endsWith('_theme')
        && fingerprint(key) === '5a6c1f6e5528b35a6043a5179eec8616a60e2c94c691f5de8f1da89a6e2458bc'
}
