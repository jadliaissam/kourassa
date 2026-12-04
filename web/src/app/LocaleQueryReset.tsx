import { useQueryClient } from '@tanstack/react-query'
import { useContext, useEffect, useRef } from 'react'
import { meQuery } from '../auth/session'
import { useI18n } from '../i18n/i18n-context'
import { SocketContext } from '../realtime/socket-context'

/**
 * Names (and sort orders and cursors) come from the server in the request's
 * language (NAMES.md decisions 5 and 6): on a language switch every query is
 * reset, not invalidated, so an infinite list restarts from its first page
 * instead of paging with a cursor of the other language. The account itself
 * is the exception: it holds both names whatever the language, and resetting
 * it would read as a sign-out. So is a query marked `meta: { sameInEveryLanguage:
 * true }` (no name nor text from the server, e.g. the AI keys and a key test's
 * result): resetting it would unmount what it feeds and lose that screen's
 * state (the key test's result). The socket's language is the one of its
 * upgrade, so it reconnects first: queries asked over it (the live roster)
 * then go over a connection in the new language. Renders nothing.
 */
export function LocaleQueryReset() {
  const { locale } = useI18n()
  const qc = useQueryClient()
  const socket = useContext(SocketContext)
  const last = useRef(locale)
  // EFFECT_JUSTIFIED: reacts to a change of the locale (an external setting) by reconnecting the socket and resetting the cache once, after the cookie the server reads is written.
  useEffect(() => {
    if (last.current === locale) return
    last.current = locale
    socket?.reconnect()
    void qc.resetQueries({
      predicate: (q) => (q.queryKey.length !== 1 || q.queryKey[0] !== meQuery.queryKey[0]) && q.meta?.sameInEveryLanguage !== true,
    })
  }, [locale, qc, socket])
  return null
}
