// The name to show for a person who has two stored names (docs/plans/NAMES.md
// decisions 2 and 7): the Arabic interface shows the Arabic-script name when
// there is one, every other case the Latin one. The server picks for its own
// lists; this picks for what it sends to many viewers at once (sockets) and
// for the own account's two fields.
import type { Locale } from './messages'

export function personName(locale: Locale, name: string, nameAr?: string | null): string {
  const ar = nameAr?.trim()
  return locale === 'ar' && ar ? ar : name
}
