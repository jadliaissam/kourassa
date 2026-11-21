// The state of a search field, shared by the header's combobox and the phone
// page (UX1-T02): the text, its debounced search, the rows the keyboard walks
// (the hits, or the recent searches while the text is too short), the active
// row and the keys. The views draw it; this file holds no markup.
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { useEffect, useState, type KeyboardEvent } from 'react'
import { isInvalidQuery, resultOptions, searchQuery, searchable, SEARCH_KINDS, type SearchOption, type SearchResult } from './search-api'
import { useRecentSearches } from './search-recents'

/** How long the text rests before it is searched. */
export const SEARCH_DEBOUNCE_MS = 200

/** `value`, after it has stopped changing for `ms`. */
export function useDebounced<T>(value: T, ms: number): T {
  const [settled, setSettled] = useState(value)
  useEffect(() => {
    const id = setTimeout(() => setSettled(value), ms)
    return () => clearTimeout(id)
  }, [value, ms])
  return settled
}

/** The id of the option at `index`, which the field's aria-activedescendant names. */
export const optionId = (listId: string, index: number) => `${listId}-opt-${index}`

/** A row the arrow keys land on: a hit, or a recent search while the text is short. */
export type SearchRow = ({ type: 'hit' } & SearchOption) | { type: 'recent'; text: string }

export type SearchView =
  /** Under three characters: the recent searches, or the hint. */
  | { name: 'short' }
  /** Nothing to show yet: the skeleton. */
  | { name: 'loading' }
  | { name: 'error'; invalid: boolean; error: unknown }
  | { name: 'empty'; q: string }
  /** `busy`: the answer is for an earlier text and a newer one is on its way. */
  | { name: 'results'; result: SearchResult; busy: boolean }

export interface SearchBoxOptions {
  orgId: string
  /** The results are always shown (the phone page): no open state, no Escape to close. */
  alwaysOpen?: boolean
  /** Called after a hit was opened (the header closes its popover and leaves the field). */
  onOpened?: () => void
}

const isHit = (row: SearchRow | undefined): row is { type: 'hit' } & SearchOption => row?.type === 'hit'

export function useSearchBox({ orgId, alwaysOpen = false, onOpened }: SearchBoxOptions) {
  const navigate = useNavigate()
  const recent = useRecentSearches()
  const [text, setTextState] = useState('')
  const [open, setOpen] = useState(false)
  // The row the arrow keys moved to; null: none yet (the first hit counts as active while results show).
  const [moved, setMoved] = useState<number | null>(null)

  const q = text.trim()
  const short = !searchable(q)
  const debounced = useDebounced(q, SEARCH_DEBOUNCE_MS)
  const query = useQuery({ ...searchQuery(orgId, debounced), enabled: searchable(debounced) })
  const stale = debounced !== q || query.isPlaceholderData

  const data = query.data
  let view: SearchView
  if (short || data === null) view = { name: 'short' }
  else if (query.isError) view = { name: 'error', invalid: isInvalidQuery(query.error), error: query.error }
  else if (data === undefined) view = { name: 'loading' }
  else {
    const total = SEARCH_KINDS.reduce((n, k) => n + data[k].length, 0)
    // An empty answer to an earlier text is not shown as "no results" for the new one.
    view = total === 0 && stale ? { name: 'loading' } : total === 0 ? { name: 'empty', q: data.q } : { name: 'results', result: data, busy: stale }
  }

  const rows: SearchRow[] =
    view.name === 'results'
      ? resultOptions(orgId, view.result).map((o) => ({ type: 'hit' as const, ...o }))
      : view.name === 'short'
        ? recent.recents.map((t) => ({ type: 'recent' as const, text: t }))
        : []
  const base = moved ?? (view.name === 'results' ? 0 : -1)
  const active = rows.length === 0 ? -1 : Math.min(base, rows.length - 1)
  const expanded = alwaysOpen || open

  const setText = (value: string) => {
    setTextState(value)
    setMoved(null)
    setOpen(true)
  }

  const choose = (row: SearchRow) => {
    if (row.type === 'recent') {
      setText(row.text)
      return
    }
    if (!short) recent.add(q)
    setOpen(false)
    setTextState('')
    setMoved(null)
    void navigate({ to: row.href })
    onOpened?.()
  }

  const go = (to: number) => {
    if (rows.length === 0) return
    setMoved(((to % rows.length) + rows.length) % rows.length)
  }

  const onKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing) return
    switch (e.key) {
      case 'ArrowDown':
      case 'ArrowUp': {
        e.preventDefault()
        if (!expanded) {
          setOpen(true)
          return
        }
        const dir = e.key === 'ArrowDown' ? 1 : -1
        // From "none" the first Down lands on the first row and the first Up on the last.
        go(active < 0 ? (dir > 0 ? 0 : -1) : active + dir)
        return
      }
      case 'Home':
      case 'End':
        if (!expanded || rows.length === 0) return
        e.preventDefault()
        go(e.key === 'Home' ? 0 : -1)
        return
      case 'Enter': {
        const row = rows[active]
        if (!expanded || !row) return
        e.preventDefault()
        // Not on an answer to an earlier text: the row under the cursor may be gone in a moment.
        if (isHit(row) && stale) return
        choose(row)
        return
      }
      case 'Escape':
        // The first one closes the popover, a second one (the kit's field) clears the text.
        if (open && !alwaysOpen) {
          e.preventDefault()
          e.stopPropagation()
          setOpen(false)
        }
        return
    }
  }

  return {
    orgId,
    text,
    setText,
    q,
    short,
    view,
    rows,
    active,
    setActive: setMoved,
    expanded,
    setOpen,
    choose,
    onKeyDown,
    retry: () => void query.refetch(),
    recents: recent.recents,
    removeRecent: recent.remove,
    clearRecents: recent.clear,
    /** The number of hits to announce, once the answer is for the text on screen. */
    announce: view.name === 'results' && !view.busy ? rows.length : view.name === 'empty' ? 0 : null,
  }
}

export type SearchBox = ReturnType<typeof useSearchBox>
