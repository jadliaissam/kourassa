import { useState } from 'react'
import { flushSync } from 'react-dom'

/**
 * Client-side field errors shown at the right moments (M8-T07, forms/forms §4):
 * a field's error shows once the user leaves it edited (`blur`) or after a
 * submit, never on each keystroke; it clears as soon as an edit fixes it
 * (`input`). The submit button stays enabled: `submit` shows every error and
 * focuses the first invalid field, whose error the screen reader then reads.
 *
 * `check(field, values)` returns the field's error (a message key) or undefined.
 */
export function useFieldErrors<V, F extends string, E extends string>(
  values: V,
  fields: readonly F[],
  check: (field: F, values: V) => E | undefined,
) {
  const [flagged, setFlagged] = useState<ReadonlySet<F>>(() => new Set())

  /** The error to show on `field` now. */
  const error = (field: F): E | undefined => (flagged.has(field) ? check(field, values) : undefined)

  /** The user left `field`: show its error, if it was edited (an untouched empty field stays quiet). */
  const blur = (field: F, edited = true) => {
    if (edited && check(field, values)) setFlagged((s) => new Set(s).add(field))
  }

  /** After an edit, with the new values: drop the errors it fixed. */
  const input = (next: V) =>
    setFlagged((s) => {
      const kept = [...s].filter((f) => check(f, next))
      return kept.length === s.size ? s : new Set(kept)
    })

  /** On submit: true when every field is valid; else shows the errors, focuses the first invalid field in `form` and returns false. */
  const submit = (form: HTMLElement | null): boolean => {
    const bad = fields.filter((f) => check(f, values))
    if (bad.length === 0) return true
    flushSync(() => setFlagged(new Set(bad)))
    focusFirstInvalid(form)
    return false
  }

  return { error, blur, input, submit }
}

/** Focuses the first field marked `aria-invalid="true"` inside `root` (after a failed submit). */
export function focusFirstInvalid(root: ParentNode | null) {
  root?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus()
}
