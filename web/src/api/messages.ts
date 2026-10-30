import type { MessageKey } from '../i18n/messages'
import { isApiError, NETWORK_ERROR } from './client'

/**
 * Dictionary key for a failed request. `byCode` maps the API codes a screen
 * expects (`invalid_credentials`…); the rest fall back to the shared messages.
 */
export function errorMessageKey(err: unknown, byCode: Partial<Record<string, MessageKey>> = {}): MessageKey {
  if (!isApiError(err)) return 'errors.generic'
  const own = byCode[err.code]
  if (own) return own
  if (err.code === NETWORK_ERROR) return 'errors.network'
  if (err.code === 'rate_limited') return 'errors.rateLimited'
  if (err.code === 'read_only_impersonation') return 'errors.readOnlyImpersonation'
  return 'errors.generic'
}
