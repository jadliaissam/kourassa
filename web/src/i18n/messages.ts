// Locales and dictionaries. One flat JSON file per language; fr.json is the
// source of truth for the key set (MessageKey), and assigning ar.json to the
// same Dictionary type makes a missing key a compile error as well as a test
// failure (i18n.test.ts).
import ar from './ar.json'
import fr from './fr.json'

export const LOCALES = ['fr', 'ar'] as const
export type Locale = (typeof LOCALES)[number]
export const DEFAULT_LOCALE: Locale = 'fr'

export function isLocale(v: unknown): v is Locale {
  return v === 'fr' || v === 'ar'
}

export const DIRECTION: Record<Locale, 'ltr' | 'rtl'> = { fr: 'ltr', ar: 'rtl' }

/** BCP 47 tag handed to Intl for plural rules, numbers and dates. */
export const INTL_TAG: Record<Locale, string> = { fr: 'fr', ar: 'ar-MA' }

/**
 * Digits are Latin (0-9) in both languages and the calendar is Gregorian, on
 * purpose: grades, codes and dates are copied between screens, exports and
 * French-speaking staff, and mixing Arabic-Indic digits would make that error
 * prone. `-u-nu-latn-ca-gregory` pins this even where a browser's default for
 * the locale differs.
 */
export const INTL_EXTENSION = '-u-nu-latn-ca-gregory'

/** A message with plural forms, chosen by Intl.PluralRules from the `count` parameter. */
export type PluralMessage = Partial<Record<Intl.LDMLPluralRule, string>> & { other: string }
export type Message = string | PluralMessage

export type MessageKey = keyof typeof fr
export type Dictionary = Record<MessageKey, Message>

export const dictionaries: Record<Locale, Dictionary> = { fr, ar }
