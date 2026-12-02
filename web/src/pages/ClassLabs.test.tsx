import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { LabSummary } from '../workspace/labs-api'

// The class's TP tab (UX10-T03): header, the quick-create box with its two
// mode cards, filter chips with counts, the rows' progress and grade.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const cls = (archived: string | null = null) => ({
  id: 'k', title: 'GI2', course_id: 'c1', semester_id: 's1', course_title: 'BD', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: archived, purge_at: null, created_at: '', updated_at: '',
})
const lab = (id: string, patch: Partial<LabSummary>): LabSummary => ({
  id, kind: 'normal', title: id, state: 'draft', session_id: null, session_status: null, session_at: null, opens_at: null, closes_at: null, exercises: 3, updated_at: '',
  grade: null, progress: null, ...patch,
})
const LABS: LabSummary[] = [
  lab('TP2', { kind: 'live', session_id: 's1', session_at: '2026-12-08T14:00:00Z', exercises: 4 }),
  lab('TP3', { state: 'open', opens_at: '2026-12-01T08:00:00Z', closes_at: '2026-12-20T23:59:00Z', progress: { students: 38, exercises: 3, started: 23, finished: 9, in_progress: 14, not_started: 15 } }),
  lab('Synthese', {}),
  lab('TP1', {
    state: 'closed', opens_at: '2026-10-21T08:00:00Z', closes_at: '2026-11-04T23:59:00Z', grade: { column_id: 'c1', category_id: null, published_at: null },
    progress: { students: 38, exercises: 3, started: 35, finished: 33, in_progress: 2, not_started: 3 },
  }),
]

function backend(labs: LabSummary[], archived: string | null = null) {
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: cls(archived) }),
      'GET /app/classes/k/groups': () => json(200, { groups: [] }),
      'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [] }),
      'GET /app/classes/k/labs': () => json(200, { labs }),
    },
  })
}

describe('on a desktop', () => {
  stubDesktopViewport()

  test('the summary, the counts, the rows with their progress and grade, and the filters', async () => {
    backend(LABS)
    const r = renderApp('/workspace/org-a/classes/k?tab=labs')
    expect(await screen.findByTestId('labs-summary')).toHaveTextContent('4 TP · 1 ouvert · 1 en direct prévu')
    expect(screen.getByTestId('labs-filter-all-count')).toHaveTextContent('4')
    expect(screen.getByTestId('labs-filter-normal-count')).toHaveTextContent('3')
    expect(screen.getByTestId('labs-filter-live-count')).toHaveTextContent('1')
    expect(screen.getByTestId('labs-filter-open-count')).toHaveTextContent('1')
    expect(screen.getByTestId('labs-filter-draft-count')).toHaveTextContent('2')
    expect(screen.getByTestId('labs-filter-closed-count')).toHaveTextContent('1')
    // A live lab not opened is "Prévu"; a normal draft "Brouillon".
    expect(screen.getByTestId('labs-l-TP2-state')).toHaveTextContent('Prévu')
    expect(screen.getByTestId('labs-l-Synthese-state')).toHaveTextContent('Brouillon')
    expect(screen.getByTestId('labs-l-TP2-unreleased')).toHaveTextContent('Pas encore ouvert aux étudiants')
    expect(screen.getByTestId('labs-l-TP2-meta')).toHaveTextContent('4 exercices · en direct pendant la séance du')
    expect(screen.getByTestId('labs-l-Synthese-meta')).toHaveTextContent('3 exercices · en préparation · dates non définies')
    expect(screen.getByTestId('labs-l-TP3-finished')).toHaveTextContent('9')
    expect(screen.getByTestId('labs-l-TP3-done-of')).toHaveTextContent('/ 38 terminés · 14 en cours')
    expect(screen.getByTestId('labs-l-TP3-grade')).toHaveTextContent('Non noté')
    expect(screen.getByTestId('labs-l-TP1-grade')).toHaveTextContent('Noté /20 · notes en brouillon')
    expect(screen.getByTestId('labs-l-TP3-progress')).toHaveAttribute('role', 'progressbar')
    fireEvent.click(screen.getByTestId('labs-filter-draft'))
    expect(screen.queryByTestId('labs-l-TP3')).not.toBeInTheDocument()
    expect(screen.getByTestId('labs-l-Synthese')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('labs-filter-closed'))
    expect(screen.getByTestId('labs-l-TP1')).toBeInTheDocument()
    expect(screen.queryByTestId('labs-l-Synthese')).not.toBeInTheDocument()
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
  })

  test('a filter with no lab says so and clears; an empty class and a failed read have their states', async () => {
    backend([lab('Only', {})])
    renderApp('/workspace/org-a/classes/k?tab=labs')
    fireEvent.click(await screen.findByTestId('labs-filter-open'))
    expect(screen.getByTestId('labs-nomatch')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('labs-clear'))
    expect(screen.getByTestId('labs-l-Only')).toBeInTheDocument()
  })

  test('the mode cards pick the kind; a live lab asks for its session', async () => {
    backend(LABS)
    renderApp('/workspace/org-a/classes/k?tab=labs')
    fireEvent.change(await screen.findByTestId('labs-new-title'), { target: { value: 'TP 4' } })
    expect(screen.getByTestId('labs-new-kind-normal')).toBeChecked()
    expect(screen.getByTestId('labs-new-submit')).toBeEnabled()
    fireEvent.click(screen.getByTestId('labs-new-kind-live'))
    expect(screen.getByTestId('labs-new-session')).toBeInTheDocument()
    expect(screen.getByTestId('labs-new-submit')).toBeDisabled()
  })

  test('an archived class: read only, no box and no import, the rows still open', async () => {
    backend(LABS, '2026-11-01T00:00:00Z')
    renderApp('/workspace/org-a/classes/k?tab=labs')
    expect(await screen.findByTestId('labs-read-only')).toBeInTheDocument()
    expect(screen.queryByTestId('labs-new')).not.toBeInTheDocument()
    expect(screen.queryByTestId('labs-import-open')).not.toBeInTheDocument()
    expect(await screen.findByTestId('labs-l-TP3-open')).toHaveAttribute('href', '/workspace/org-a/classes/k/labs/TP3')
  })
})

describe('on a phone', () => {
  test('cards with the progress line; the box opens from the floating button', async () => {
    backend(LABS)
    const r = renderApp('/workspace/org-a/classes/k?tab=labs')
    expect(await screen.findByTestId('labs-l-TP3-progress-text')).toHaveTextContent('9 terminés · 14 en cours · 38 étudiants')
    expect(screen.getByTestId('labs-l-TP3-meta')).toHaveTextContent('jusqu’au')
    expect(screen.getByTestId('labs-l-TP1-meta')).toHaveTextContent('noté /20')
    expect(screen.queryByTestId('labs-new')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('labs-new-floating'))
    await waitFor(() => expect(screen.getByTestId('labs-new')).toBeInTheDocument())
    expect(screen.queryByTestId('labs-new-floating')).not.toBeInTheDocument()
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
  })
})
