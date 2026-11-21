// The search page (UX1-T02): the phone's search, as MobileSearch draws it (a
// pill field with its clear button and "Annuler", the groups of hits as rows
// below, no bottom nav). From 768px, where the header has the field, the same
// page opens inside the workspace shell. The results are the header popover's
// (SearchResults), the field is a combobox with the same keys.
import { getRouteApi, useNavigate, useRouter } from '@tanstack/react-router'
import { useId } from 'react'
import { SEARCH_MAX } from '../app/search-api'
import { optionId, useSearchBox } from '../app/search-box'
import { SearchLive, SearchResults } from '../app/SearchResults'
import { useI18n } from '../i18n/i18n-context'
import { PageHeader } from '../layouts/PageHeader'
import { SearchField } from '../ui/SearchField'
import { useIsPhone } from '../ui/useIsPhone'
import { ProfessorShell } from '../workspace/ProfessorShell'

const route = getRouteApi('/workspace/$orgId/search')

export function SearchPage() {
  const { orgId } = route.useParams()
  const phone = useIsPhone()
  const { t } = useI18n()
  const navigate = useNavigate()
  const router = useRouter()
  const listId = useId()
  const box = useSearchBox({ orgId, alwaysOpen: true })
  const active = box.active >= 0 && box.rows.length > 0 ? optionId(listId, box.active) : undefined

  const field = (
    <SearchField
      testId="search-page-input"
      label={t('search.label')}
      placeholder={t('search.placeholder')}
      value={box.text}
      onChange={box.setText}
      variant="bordered"
      size="lg"
      pill={phone}
      clearLabel={t('search.clear')}
      role="combobox"
      aria-expanded
      aria-controls={box.rows.length > 0 ? listId : undefined}
      aria-activedescendant={active}
      aria-autocomplete="list"
      aria-haspopup="listbox"
      autoComplete="off"
      spellCheck={false}
      maxLength={SEARCH_MAX}
      autoFocus
      onKeyDown={box.onKeyDown}
    />
  )
  const results = (
    <>
      <SearchResults box={box} testId="search-page" listId={listId} variant="page" />
      <SearchLive box={box} testId="search-page" />
    </>
  )

  if (!phone) {
    return (
      <ProfessorShell orgId={orgId} active="search">
        <PageHeader testId="search-page-header" title={t('search.label')} />
        <div data-testid="search-page-column" className="max-w-2xl">
          {field}
          <div data-testid="search-page-results-panel" className="mt-3 rounded-xl border border-border bg-surface p-1.5">
            {results}
          </div>
        </div>
      </ProfessorShell>
    )
  }

  // "Annuler" goes back to where the search was opened from, else to the workspace.
  const cancel = () => (router.history.length > 1 ? router.history.back() : void navigate({ to: `/workspace/${encodeURIComponent(orgId)}` }))
  return (
    <div data-testid="search-page" className="flex min-h-dvh flex-col bg-surface text-fg">
      <header
        data-testid="search-page-bar"
        className="sticky top-[var(--banner-h,0px)] z-20 flex items-center gap-2 bg-surface pe-3 ps-4 pb-1 pt-[max(0.625rem,env(safe-area-inset-top))]"
      >
        <h1 data-testid="search-page-title" className="sr-only">{t('search.label')}</h1>
        <div data-testid="search-page-field" className="min-w-0 flex-1">
          {field}
        </div>
        <button
          type="button"
          data-testid="search-page-cancel"
          onClick={cancel}
          className="flex min-h-11 shrink-0 items-center rounded-md px-1 text-body-sm font-semibold text-accent focus-visible:shadow-glow focus-visible:outline-hidden"
        >
          {t('common.cancel')}
        </button>
      </header>
      <main data-testid="search-page-main" className="flex-1 px-1 pb-4">
        {results}
      </main>
    </div>
  )
}
