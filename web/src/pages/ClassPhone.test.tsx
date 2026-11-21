import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, expect, test, vi } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { overviewFixture } from '../test/overview'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { SchoolClass } from '../workspace/classes-api'
import type { ClassOverview } from '../workspace/overview-api'

// The phone's class home (UX2-T04): the section nav, the "Sections de la
// classe" sheet with its summaries and the pinned four, the join card's share.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'MPE8NWM6',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false }, absence_limit: null,
}
const busy = (): ClassOverview =>
  overviewFixture({
    counts: { students: 48, pending_requests: 3, to_grade: 12, unread: 4, materials: 14, quizzes: 4, assignments: 6, labs: 1, drafts: 2 },
    kpis: { attendance: { rate: 87.3, sessions: 8 }, to_grade: { count: 12, assessment: null }, last_quiz: null },
    todo: [{ type: 'discussion', count: 4 }],
    join: { code: 'MPE8NWM6', enabled: true, auto_approve: false, created_at: '2026-09-02T09:00:00Z', uses: 51 },
  })

function phone(on = true) {
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: !on && query === '(min-width: 48rem)', media: query, addEventListener: () => {}, removeEventListener: () => {} }))
}
function setShare(share: unknown) {
  Object.defineProperty(navigator, 'share', { value: share, configurable: true, writable: true })
}
afterEach(() => {
  vi.unstubAllGlobals()
  Reflect.deleteProperty(navigator, 'share')
})

function setup(account: Account = PROF) {
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/overview': () => json(200, busy()),
      'PUT /app/me/pinned-sections': (init) => json(200, { account: { ...account, pinned_sections: (JSON.parse(String(init!.body)) as { sections: string[] }).sections } }),
    },
  })
  return { ...api, ...renderApp('/workspace/org-a/classes/k') }
}

const navIds = () => within(screen.getByTestId('class-section-nav')).getAllByRole('link').map((a) => a.getAttribute('data-testid')!.replace('class-section-nav-item-', ''))

test('a phone gets the section nav in place of the tabs, and the overview in one column', async () => {
  phone()
  setShare(vi.fn())
  const { container } = setup()
  await screen.findByTestId('overview-hero-empty')
  expect(screen.queryByTestId('class-tabs')).not.toBeInTheDocument()
  expect(navIds()).toEqual(['overview', 'students', 'assignments', 'discussion', 'more'])
  expect(screen.getByTestId('class-section-nav-item-overview')).toHaveAttribute('aria-current', 'page')
  expect(screen.getByTestId('class-section-nav-item-discussion-badge')).toHaveTextContent('4')
  expect(screen.getByTestId('class-section-nav-item-assignments-badge')).toHaveTextContent('12')
  // The artboard's order: hero, join card, KPIs, then the to-do list and the chart.
  const order = ['overview-hero', 'overview-join', 'overview-kpis', 'overview-todo', 'overview-attendance']
  const nodes = order.map((id) => screen.getByTestId(id))
  nodes.slice(1).forEach((n, i) => expect(nodes[i]!.compareDocumentPosition(n) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy())
  expect(screen.queryByTestId('overview-aside')).not.toBeInTheDocument()
  expect(screen.getByTestId('class-join-project')).toHaveTextContent('Plein écran')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('Partager calls the share sheet with the class, the code and the link; a closed sheet is not an error', async () => {
  phone()
  const share = vi.fn().mockRejectedValueOnce(new DOMException('closed', 'AbortError')).mockRejectedValueOnce(new Error('boom'))
  setShare(share)
  setup()
  fireEvent.click(await screen.findByTestId('class-join-share'))
  await waitFor(() => expect(share).toHaveBeenCalledTimes(1))
  expect(share).toHaveBeenCalledWith({ title: 'L3 Info', text: 'Rejoignez la classe L3 Info avec le code MPE8NWM6.', url: `${location.origin}/join?code=MPE8NWM6` })
  expect(screen.queryByText('Partage impossible.')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('class-join-share'))
  expect(await screen.findByText('Partage impossible.')).toBeInTheDocument()
})

test('Partager is hidden where the browser cannot share, and on a desktop', async () => {
  phone()
  const first = setup()
  await screen.findByTestId('class-join-copy')
  expect(screen.queryByTestId('class-join-share')).not.toBeInTheDocument()
  first.unmount()
  phone(false)
  setShare(vi.fn())
  setup()
  await screen.findByTestId('class-join-copy')
  expect(screen.queryByTestId('class-join-share')).not.toBeInTheDocument()
  expect(screen.getByTestId('class-join-project')).toHaveTextContent('Projeter')
  expect(screen.getByTestId('class-tabs')).toBeInTheDocument()
})

test('Plus opens the sections sheet with the summaries from the counts only, and a tile opens its section', async () => {
  phone()
  const { container } = setup()
  fireEvent.click(await screen.findByTestId('class-section-nav-item-more'))
  const sheet = await screen.findByTestId('class-sections-sheet')
  expect(within(sheet).getByTestId('class-sections-sheet-title')).toHaveTextContent('Sections de la classe')
  const sum = (id: string) => screen.queryByTestId(`class-sections-tile-${id}-summary`)?.textContent
  expect(sum('overview')).toBe('Tableau de bord')
  expect(sum('students')).toBe('48 inscrits')
  expect(sum('discussion')).toBe('4 nouvelles')
  expect(sum('assignments')).toBe('12 à corriger')
  expect(sum('materials')).toBe('14 éléments')
  expect(sum('quizzes')).toBe('4 quiz')
  expect(sum('labs')).toBe('1 TP')
  // No source in the read: nothing is invented.
  for (const id of ['announcements', 'attendance', 'grades']) expect(sum(id)).toBeUndefined()
  expect(screen.getByTestId('class-sections-tile-assignments-badge')).toHaveTextContent('12')
  expect(screen.getByTestId('class-sections-tile-overview')).toHaveAttribute('aria-current', 'page')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('class-sections-tile-grades'))
  await screen.findByTestId('class-phone-panel-grades')
  // A section outside the pinned four marks "Plus" as the current one.
  expect(screen.getByTestId('class-section-nav-item-more')).toHaveAttribute('aria-current', 'page')
  await waitFor(() => expect(screen.queryByTestId('class-sections-sheet-panel')).not.toBeInTheDocument())
})

test('the four pinned sections are chosen in the sheet, saved on the account and drawn in the nav', async () => {
  phone()
  const api = setup()
  fireEvent.click(await screen.findByTestId('class-section-nav-item-more'))
  fireEvent.click(await screen.findByTestId('class-sections-pin-open'))
  expect(screen.getByTestId('class-sections-sheet-title')).toHaveTextContent('Sections épinglées')
  expect(screen.getByTestId('class-sections-pin-count')).toHaveTextContent('4 sur 4 choisies')
  // The default four are ticked; the others are locked until one is unticked.
  expect(screen.getByTestId('class-sections-pin-students')).toBeChecked()
  expect(screen.getByTestId('class-sections-pin-labs')).toBeDisabled()
  fireEvent.click(screen.getByTestId('class-sections-pin-students'))
  expect(screen.getByTestId('class-sections-pin-save')).toBeDisabled()
  expect(screen.getByTestId('class-sections-pin-labs')).toBeEnabled()
  fireEvent.click(screen.getByTestId('class-sections-pin-labs'))
  fireEvent.click(screen.getByTestId('class-sections-pin-save'))
  await waitFor(() => expect(api.calls('PUT /app/me/pinned-sections')).toHaveLength(1))
  expect(JSON.parse(String(api.calls('PUT /app/me/pinned-sections')[0]![1]!.body))).toEqual({ sections: ['overview', 'assignments', 'discussion', 'labs'] })
  await waitFor(() => expect(navIds()).toEqual(['overview', 'assignments', 'discussion', 'labs', 'more']))
  // Back on the list of sections.
  expect(screen.getByTestId('class-sections-sheet-title')).toHaveTextContent('Sections de la classe')
})

test('a saved choice shows at once, a failed save keeps the sheet open, and an impersonation cannot choose', async () => {
  phone()
  const failing = fakeApi({
    account: { ...PROF, pinned_sections: ['grades', 'labs', 'quizzes', 'materials'] },
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [] }),
      'GET /app/classes/k': () => json(200, { class: CLASS }),
      'GET /app/classes/k/overview': () => json(200, busy()),
      'PUT /app/me/pinned-sections': () => apiError(500, 'internal'),
    },
  })
  const view = renderApp('/workspace/org-a/classes/k')
  await screen.findByTestId('class-section-nav')
  expect(navIds()).toEqual(['grades', 'labs', 'quizzes', 'materials', 'more'])
  fireEvent.click(screen.getByTestId('class-section-nav-item-more'))
  fireEvent.click(await screen.findByTestId('class-sections-pin-open'))
  fireEvent.click(screen.getByTestId('class-sections-pin-grades'))
  fireEvent.click(screen.getByTestId('class-sections-pin-overview'))
  fireEvent.click(screen.getByTestId('class-sections-pin-save'))
  await waitFor(() => expect(failing.calls('PUT /app/me/pinned-sections')).toHaveLength(1))
  await waitFor(() => expect(screen.getByTestId('class-sections-pin-save')).toBeEnabled())
  expect(navIds()).toEqual(['grades', 'labs', 'quizzes', 'materials', 'more'])
  view.unmount()
  fakeApi({
    account: { ...PROF, impersonator_id: 'admin-1' },
    routes: { 'GET /app/me/orgs': () => json(200, { orgs: [] }), 'GET /app/classes/k': () => json(200, { class: CLASS }), 'GET /app/classes/k/overview': () => json(200, busy()) },
  })
  renderApp('/workspace/org-a/classes/k')
  fireEvent.click(await screen.findByTestId('class-section-nav-item-more'))
  expect(await screen.findByTestId('class-sections-pin-open')).toBeDisabled()
})
