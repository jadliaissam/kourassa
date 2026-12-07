// The server's per-part name errors (backend/internal/names) mapped to the
// field they belong to and their copy (`names.error.*`, fr and ar).
import { isApiError } from '../api/client'
import type { MessageKey } from '../i18n/messages'

export interface NameErrors {
  /** Message key per field. */
  first?: MessageKey
  last?: MessageKey
  firstAr?: MessageKey
  lastAr?: MessageKey
}

type Field = keyof NameErrors

const FIELDS: Record<string, [Field, MessageKey]> = {
  invalid_first_name: ['first', 'names.error.invalid_first_name'],
  first_name_not_latin: ['first', 'names.error.first_name_not_latin'],
  invalid_last_name: ['last', 'names.error.invalid_last_name'],
  last_name_not_latin: ['last', 'names.error.last_name_not_latin'],
  invalid_first_name_ar: ['firstAr', 'names.error.invalid_first_name_ar'],
  first_name_ar_not_arabic: ['firstAr', 'names.error.first_name_ar_not_arabic'],
  invalid_last_name_ar: ['lastAr', 'names.error.invalid_last_name_ar'],
  last_name_ar_not_arabic: ['lastAr', 'names.error.last_name_ar_not_arabic'],
  // The composed full name (over 200) and the older single-field codes belong to the last name of their script.
  invalid_name: ['last', 'names.error.invalid_name'],
  invalid_display_name: ['last', 'names.error.invalid_name'],
  name_not_latin: ['last', 'names.error.name_not_latin'],
  invalid_name_ar: ['lastAr', 'names.error.invalid_name_ar'],
  name_ar_not_arabic: ['lastAr', 'names.error.name_ar_not_arabic'],
}

/** The field errors an API error stands for ({} when it is about something else). */
export function nameErrors(err: unknown): NameErrors {
  if (!isApiError(err)) return {}
  const hit = FIELDS[err.code]
  return hit ? { [hit[0]]: hit[1] } : {}
}

/** The error is about a name field (so the form shows it there, not in a general message). */
export const hasNameErrors = (e: NameErrors): boolean => Object.keys(e).length > 0
