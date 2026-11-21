// The professor's header search (UX1-T02): Main's 420px field with its "⌘K"
// key, a results popover under it, and on phones an icon that opens the
// search page. One combobox (ARIA 1.2 listbox popup): the field keeps the
// focus, the rows are options named by aria-activedescendant, and the groups
// are role="group"s labelled by their headings. "⌘K" (Ctrl+K elsewhere)
// focuses the field from anywhere but over a modal dialog.
import { useNavigate } from '@tanstack/react-router'
import { useEffect, useId, useRef } from 'react'
import { useI18n } from '../i18n/i18n-context'
import { IconButton } from '../ui/IconButton'
import { SearchField } from '../ui/SearchField'
import { useIsPhone } from '../ui/useIsPhone'
import { SEARCH_MAX, searchPagePath } from './search-api'
import { optionId, useSearchBox } from './search-box'
import { SearchLive, SearchResults } from './SearchResults'

/** "⌘K" on Apple systems, "Ctrl K" elsewhere (the key hint only; both combinations work everywhere). */
function shortcutHint(): string {
  if (typeof navigator === 'undefined') return 'Ctrl K'
  const platform = (navigator as Navigator & { userAgentData?: { platform?: string } }).userAgentData?.platform ?? navigator.platform ?? ''
  return /mac|iphone|ipad/i.test(platform) ? '⌘K' : 'Ctrl K'
}

/** The phone header's search icon: it opens the search page. */
export function PhoneSearchButton({ testId, orgId }: { testId: string; orgId: string }) {
  const { t } = useI18n()
  const navigate = useNavigate()
  return (
    <IconButton
      testId={testId}
      label={t('search.label')}
      icon="search"
      className="md:hidden"
      onClick={() => void navigate({ to: searchPagePath(orgId) })}
    />
  )
}

export function HeaderSearch({ testId, orgId }: { testId: string; orgId: string }) {
  const { t } = useI18n()
  const phone = useIsPhone()
  const navigate = useNavigate()
  const listId = useId()
  const root = useRef<HTMLDivElement>(null)
  const input = () => root.current?.querySelector('input') ?? null
  const box = useSearchBox({ orgId, onOpened: () => input()?.blur() })

  // ⌘K / Ctrl+K from anywhere, except over a modal dialog (it owns the keyboard).
  const { setOpen } = box
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() !== 'k' || !(e.metaKey || e.ctrlKey) || e.altKey || e.shiftKey) return
      if (document.querySelector('dialog[open]')) return
      e.preventDefault()
      if (phone) {
        void navigate({ to: searchPagePath(orgId) })
        return
      }
      const field = root.current?.querySelector('input')
      if (!field) return
      field.focus()
      field.select()
      setOpen(true)
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [phone, navigate, orgId, setOpen])

  // The field of a phone is the search page's.
  if (phone) return null

  const active = box.active >= 0 && box.rows.length > 0 ? optionId(listId, box.active) : undefined
  return (
    <div
      ref={root}
      data-testid={`${testId}-root`}
      className="relative"
      // Focus leaving the field and its popover closes it (a press inside keeps the focus in the field).
      onBlur={(e) => {
        if (!root.current?.contains(e.relatedTarget as Node | null)) setOpen(false)
      }}
    >
      <SearchField
        testId={`${testId}-input`}
        label={t('search.label')}
        placeholder={t('search.placeholder')}
        value={box.text}
        onChange={box.setText}
        shortcut={shortcutHint()}
        clearLabel={t('search.clear')}
        role="combobox"
        aria-expanded={box.expanded}
        aria-controls={box.expanded && box.rows.length > 0 ? listId : undefined}
        aria-activedescendant={box.expanded ? active : undefined}
        aria-autocomplete="list"
        aria-haspopup="listbox"
        aria-keyshortcuts="Control+K Meta+K"
        autoComplete="off"
        spellCheck={false}
        maxLength={SEARCH_MAX}
        onFocus={() => setOpen(true)}
        onClick={() => setOpen(true)}
        onKeyDown={box.onKeyDown}
      />
      {box.expanded && (
        <div
          data-testid={`${testId}-popover`}
          className="absolute start-0 top-full z-30 mt-1.5 max-h-[min(32rem,calc(100dvh-5rem))] w-[min(30rem,calc(100vw-2rem))] min-w-full overflow-y-auto overscroll-contain rounded-xl border border-border bg-surface p-1.5 shadow-md"
        >
          <SearchResults box={box} testId={testId} listId={listId} variant="popover" />
        </div>
      )}
      <SearchLive box={box} testId={testId} />
    </div>
  )
}
