import { sha256 } from '@noble/hashes/sha2.js'
import { bytesToHex, utf8ToBytes } from '@noble/hashes/utils.js'
import { createRetiredPolicy } from '../../../shared/retired.ts'

export const { isLegacyProtocol, isLegacySiteUrl } = createRetiredPolicy(
  value => bytesToHex(sha256(utf8ToBytes(value)))
)
