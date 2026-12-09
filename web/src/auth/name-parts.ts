// The four name parts (NM-T01; backend: internal/names, docs/specs/profiles.md
// "Name parts"): the Latin first and last name (required) and the Arabic ones
// (optional, both or neither), beside the composed full names.

export interface NameParts {
  first: string
  last: string
  firstAr: string
  lastAr: string
}

/** What the server answers for a name: the full names and the parts (null: unset, an account from before the parts). */
export interface NameSource {
  display_name: string
  display_name_ar?: string | null
  first_name?: string | null
  last_name?: string | null
  first_name_ar?: string | null
  last_name_ar?: string | null
}

export const EMPTY_NAME_PARTS: NameParts = { first: '', last: '', firstAr: '', lastAr: '' }

/**
 * Best-effort split of a full name: the last whitespace-separated token is the
 * last name, the rest the first name; a single token is a first name.
 */
export function splitFullName(full: string): { first: string; last: string } {
  const tokens = full.trim().split(/\s+/).filter(Boolean)
  if (tokens.length === 0) return { first: '', last: '' }
  if (tokens.length === 1) return { first: tokens[0] ?? '', last: '' }
  return { first: tokens.slice(0, -1).join(' '), last: tokens[tokens.length - 1] ?? '' }
}

/** The account's Latin parts are stored. */
const hasLatinParts = (s: NameSource) => Boolean(s.first_name && s.last_name)
const hasArabicParts = (s: NameSource) => Boolean(s.first_name_ar && s.last_name_ar)

/** The form's starting values: the stored parts, else a split of the full names. */
export function namePartsOf(s: NameSource): NameParts {
  const latin = s.first_name && s.last_name ? { first: s.first_name, last: s.last_name } : splitFullName(s.display_name)
  const arabic = s.first_name_ar && s.last_name_ar ? { first: s.first_name_ar, last: s.last_name_ar } : splitFullName(s.display_name_ar ?? '')
  return { first: latin.first, last: latin.last, firstAr: arabic.first, lastAr: arabic.last }
}

/** The parts were guessed from a full name (none stored): the form says so until a save stores them. */
export const namePartsGuessed = (s: NameSource): boolean =>
  (!hasLatinParts(s) && s.display_name.trim() !== '') || (!hasArabicParts(s) && (s.display_name_ar ?? '').trim() !== '')

/** The request keys for the parts; `omitEmptyArabic` leaves the Arabic pair out when empty (a new account), else "" clears it. */
export function namePartsBody(p: NameParts, omitEmptyArabic = false) {
  const firstAr = p.firstAr.trim()
  const lastAr = p.lastAr.trim()
  const arabic = omitEmptyArabic && !firstAr && !lastAr ? {} : { first_name_ar: firstAr, last_name_ar: lastAr }
  return { first_name: p.first.trim(), last_name: p.last.trim(), ...arabic }
}
