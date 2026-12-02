// The server's per-script name errors (backend/internal/names) mapped to the
// field they belong to and their copy (`names.error.*`, fr and ar).
import { isApiError } from '../api/client'
import type { MessageKey } from '../i18n/messages'

export interface NameErrors {
  /** Message key for the Latin field. */
  latin?: MessageKey
  /** Message key for the Arabic field. */
  arabic?: MessageKey
}

const LATIN: Record<string, MessageKey> = {
  invalid_name: 'names.error.invalid_name',
  // The invite page's code for the same empty or too long Latin name.
  invalid_display_name: 'names.error.invalid_name',
  name_not_latin: 'names.error.name_not_latin',
}

const ARABIC: Record<string, MessageKey> = {
  invalid_name_ar: 'names.error.invalid_name_ar',
  name_ar_not_arabic: 'names.error.name_ar_not_arabic',
}

/** The field errors an API error stands for ({} when it is about something else). */
export function nameErrors(err: unknown): NameErrors {
  if (!isApiError(err)) return {}
  const latin = LATIN[err.code]
  const arabic = ARABIC[err.code]
  return { ...(latin && { latin }), ...(arabic && { arabic }) }
}
