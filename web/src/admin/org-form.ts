import { isApiError } from '../api/client'
import { errorMessageKey } from '../api/messages'
import type { MessageKey } from '../i18n/messages'

export type OrgField = 'name' | 'slug' | 'timezone' | 'locale_default' | 'upload_max_bytes' | 'upload_types'

const FIELD_ERRORS: Record<string, [OrgField, MessageKey]> = {
  invalid_name: ['name', 'org.error.invalid_name'],
  invalid_slug: ['slug', 'org.error.invalid_slug'],
  slug_taken: ['slug', 'org.error.slug_taken'],
  invalid_timezone: ['timezone', 'org.error.invalid_timezone'],
  invalid_upload_max_bytes: ['upload_max_bytes', 'org.error.invalid_upload_max_bytes'],
  invalid_upload_types: ['upload_types', 'org.error.invalid_upload_types'],
}

/** Where a failed save is shown: under one field, or as a form-level message. */
export function orgSaveError(err: unknown): { field?: OrgField; key: MessageKey } | null {
  if (!err) return null
  const known = isApiError(err) ? FIELD_ERRORS[err.code] : undefined
  return known ? { field: known[0], key: known[1] } : { key: errorMessageKey(err) }
}
