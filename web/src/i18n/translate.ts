import { dictionaries, INTL_EXTENSION, INTL_TAG, type Locale, type Message, type MessageKey } from './messages'

/** Values for `{name}` placeholders. A number is formatted for the locale; pass anything else as a string. */
export type Params = Record<string, string | number>

export type TranslateFn = (key: MessageKey, params?: Params) => string

const pluralRules = new Map<string, Intl.PluralRules>()
const numberFormats = new Map<string, Intl.NumberFormat>()

function cached<T>(cache: Map<string, T>, key: string, make: () => T): T {
  let v = cache.get(key)
  if (!v) cache.set(key, (v = make()))
  return v
}

/**
 * Renders one message: picks the plural form for `params.count` when the
 * message has forms, then fills `{name}` placeholders. A placeholder with no
 * parameter is left as written, so the gap is visible instead of silent.
 * `intlLocale` is any BCP 47 tag; the app passes INTL_TAG[locale].
 */
export function formatMessage(message: Message, intlLocale: string, params: Params = {}): string {
  let text: string
  if (typeof message === 'string') {
    text = message
  } else {
    const count = params.count
    if (typeof count !== 'number') throw new Error('a plural message needs a numeric "count" parameter')
    const rules = cached(pluralRules, intlLocale, () => new Intl.PluralRules(intlLocale))
    text = message[rules.select(count)] ?? message.other
  }
  const nf = cached(numberFormats, intlLocale, () => new Intl.NumberFormat(intlLocale + INTL_EXTENSION))
  return text.replace(/\{(\w+)\}/g, (whole, name: string) => {
    const v = params[name]
    return v === undefined ? whole : typeof v === 'number' ? nf.format(v) : v
  })
}

/** `t()` for a locale: the message for `key`, falling back to French, then to the key itself. */
export function translate(locale: Locale, key: MessageKey, params?: Params): string {
  const message = dictionaries[locale][key] ?? dictionaries.fr[key]
  return message === undefined ? key : formatMessage(message, INTL_TAG[locale], params)
}
