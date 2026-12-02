import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef } from 'react'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'

/**
 * Names (and sort orders and cursors) come from the server in the request's
 * language (NAMES.md decisions 5 and 6): on a language switch every query is
 * reset, not invalidated, so an infinite list restarts from its first page
 * instead of paging with a cursor of the other language. The account itself
 * is the exception: it holds both names whatever the language, and resetting
 * it would read as a sign-out. Renders nothing.
 */
export function LocaleQueryReset() {
  const { locale } = useI18n()
  const qc = useQueryClient()
  const last = useRef(locale)
  // EFFECT_JUSTIFIED: reacts to a change of the locale (an external setting) by resetting the cache once, after the cookie the server reads is written.
  useEffect(() => {
    if (last.current === locale) return
    last.current = locale
    void qc.resetQueries({ predicate: (q) => q.queryKey.length !== 1 || q.queryKey[0] !== meQuery.queryKey[0] })
  }, [locale, qc])
  return null
}
