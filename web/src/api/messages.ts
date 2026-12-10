import type { MessageKey } from '../i18n/messages'
import type { TranslateFn } from '../i18n/translate'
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

/**
 * The text of a failed request: errorMessageKey's, except a rate limit (429
 * or 503 rate_limited) that names its wait when the API or the edge sent a
 * Retry-After. A screen's own rate_limited message, if any, gives way to it.
 */
export function errorMessage(t: TranslateFn, err: unknown, byCode: Partial<Record<string, MessageKey>> = {}): string {
  if (isApiError(err) && err.code === 'rate_limited' && err.retryAfter) return t('errors.rateLimitedIn', { seconds: err.retryAfter })
  return t(errorMessageKey(err, byCode))
}
