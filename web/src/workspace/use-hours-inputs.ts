import { useState } from 'react'
import type { MessageKey } from '../i18n/messages'
import { useFieldErrors } from '../ui/useFieldErrors'
import type { ClassSettings } from './classes-api'
import { HOURS_FIELDS, parseHours, type HoursField } from './hours'

type Typed = Partial<Record<HoursField, string>>

const check = (field: HoursField, typed: Typed): MessageKey | undefined =>
  typed[field] !== undefined && parseHours(typed[field]) === undefined ? 'class.error.hours' : undefined

/**
 * The state of the allocated hours' fields: the text as typed (an untouched
 * field keeps the stored minutes), its errors, and the minutes written into
 * the form's draft as soon as the text is valid.
 */
export function useHoursInputs(setDraft: (update: (draft: ClassSettings) => ClassSettings) => void) {
  const [typed, setTyped] = useState<Typed>({})
  const errors = useFieldErrors(typed, HOURS_FIELDS, check)
  return {
    typed,
    error: errors.error,
    blur: (field: HoursField) => errors.blur(field, typed[field] !== undefined),
    change(field: HoursField, text: string) {
      const next = { ...typed, [field]: text }
      setTyped(next)
      errors.input(next)
      const minutes = parseHours(text)
      if (minutes !== undefined) setDraft((d) => ({ ...d, [field]: minutes }))
    },
    /** A field holds text that is not an allocation: the draft does not say what is typed. */
    invalid: HOURS_FIELDS.some((f) => check(f, typed)),
    /** True when every field is valid; else shows the errors and focuses the first invalid field of `form`. */
    submit: errors.submit,
    reset() {
      setTyped({})
      errors.input({})
    },
  }
}

export type HoursInputs = ReturnType<typeof useHoursInputs>
