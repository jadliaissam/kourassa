// The recent searches of the header field (UX1-T02): the last five distinct
// texts, kept in this browser only and never sent anywhere; only the text is
// stored, never a hit. They hold names of students, so they are the account's
// storage and not the device's: the key is scoped by account id and is NOT
// among DEVICE_KEYS (device-storage.ts puts those back after a logout), so
// the sign-out's Clear-Site-Data drops it. A blocked or full storage is
// tolerated: the list is then just empty.
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { meQuery } from '../auth/session'
import { SEARCH_MAX, searchable } from './search-api'

/** How many are kept. */
export const RECENTS_MAX = 5
const KEY_PREFIX = 'kourassa.search-recents.'

export const recentsKey = (accountId: string) => `${KEY_PREFIX}${accountId}`

/** The saved texts, newest first; anything unreadable is an empty list. */
export function readRecents(accountId: string): string[] {
  try {
    const raw = localStorage.getItem(recentsKey(accountId))
    if (!raw) return []
    const list: unknown = JSON.parse(raw)
    if (!Array.isArray(list)) return []
    return normalise(list.filter((v): v is string => typeof v === 'string'))
  } catch {
    return []
  }
}

/** Trimmed, long enough, distinct (case-sensitive as typed), at most RECENTS_MAX. */
function normalise(list: string[]): string[] {
  const out: string[] = []
  for (const v of list) {
    const t = v.trim()
    if (searchable(t) && t.length <= SEARCH_MAX && !out.includes(t)) out.push(t)
  }
  return out.slice(0, RECENTS_MAX)
}

function write(accountId: string, list: string[]): void {
  try {
    if (list.length === 0) localStorage.removeItem(recentsKey(accountId))
    else localStorage.setItem(recentsKey(accountId), JSON.stringify(list))
  } catch {
    // storage blocked or full: the list lives in memory for this page only
  }
}

/** `list` with `text` first (moved up when already there). A text under the minimum is not kept. */
export function withRecent(list: string[], text: string): string[] {
  return normalise([text, ...list])
}

/**
 * The recent searches of the signed-in account. During an impersonation
 * nothing is read or written (the admin's typing must not land in the
 * professor's list).
 */
export function useRecentSearches() {
  const me = useQuery({ ...meQuery, enabled: false }).data
  const accountId = me && !me.impersonator_id ? me.id : null
  // Read once per account; kept in state afterwards (the field is the only writer on this page).
  const [state, setState] = useState<{ accountId: string | null; list: string[] }>(() => ({ accountId, list: accountId ? readRecents(accountId) : [] }))
  let list = state.list
  if (state.accountId !== accountId) {
    list = accountId ? readRecents(accountId) : []
    setState({ accountId, list })
  }
  const commit = (next: string[]) => {
    if (!accountId) return
    write(accountId, next)
    setState({ accountId, list: next })
  }
  return {
    recents: list,
    add: (text: string) => commit(withRecent(list, text)),
    remove: (text: string) => commit(list.filter((v) => v !== text)),
    clear: () => commit([]),
  }
}
