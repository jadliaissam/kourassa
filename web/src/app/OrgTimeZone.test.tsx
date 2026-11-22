import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, renderHook, screen, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import type { Account } from '../auth/session'
import { DEFAULT_TIME_ZONE, PLACEHOLDER } from '../i18n/format'
import { I18nProvider } from '../i18n/I18nProvider'
import { useFormat, useTimeZone } from '../i18n/time-zone'
import { TimeZoneProvider } from '../i18n/TimeZoneProvider'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId } from '../test/testids'
import { ClassTimeZone } from './ClassTimeZone'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()
import type { SchoolClass } from '../workspace/classes-api'

// The org's time zone everywhere (M7-T09, ROADMAP 2.9 rule 13): a
// professor's dates in the active org's zone (the switcher changes it), a
// student's in each class's org zone, nothing shown or filled while the zone
// is unknown; the default only for signed-out pages.

const CLASS: SchoolClass = {
  id: 'k', title: 'L3 Info', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10,
  qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null, created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
}
// 19:00 UTC: 19:00 in Casablanca (UTC+0), 09:00 in Honolulu (UTC−10).
const PLANNED = {
  id: 's1', group_id: null, group_name: '', group_kind: '', status: 'planned', planned_for: '2026-12-01T19:00:00Z', opened_at: null,
  ends_at: '2026-12-01T21:00:00Z', late_after_minutes: 10, closed_at: null, present: 0, late: 0, absent: 0, excused: 0,
}
const ORG_A = { id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }
const ORG_B = { id: 'org-b', name: 'UH Manoa', slug: 'uhm', timezone: 'Pacific/Honolulu' }

describe('the professor', () => {
  function backend(orgs = [ORG_A, ORG_B], { pendingOrgs = false, failOrgs = { n: 0 }, account = {} as Partial<Account> } = {}) {
    const prof: Account = { ...PROFESSOR, active_org_id: 'org-a', ...account }
    const api = fakeApi({
      account: prof,
      routes: {
        'GET /app/me/orgs': () => {
          if (pendingOrgs) return new Promise<Response>(() => {})
          if (failOrgs.n > 0) {
            failOrgs.n--
            return apiError(500, 'internal')
          }
          return json(200, { orgs })
        },
        'POST /app/me/active-org': (init) => {
          const { org_id } = JSON.parse(String(init!.body)) as { org_id: string }
          if (!orgs.some((o) => o.id === org_id)) return apiError(404, 'not_found')
          api.state.account = { ...prof, active_org_id: org_id }
          return json(200, { account: api.state.account })
        },
        'GET /app/classes/k': () => json(200, { class: CLASS }),
        'GET /app/classes/k/groups': () => json(200, { groups: [] }),
        'GET /app/classes/k/attendance/sessions': () => json(200, { sessions: [PLANNED] }),
      },
    })
    return api
  }

  test('reads dates in the active org zone; switching the org switches the zone', async () => {
    const { calls } = backend()
    const { app, container } = renderApp('/workspace/org-a/classes/k?tab=attendance')
    expect(await screen.findByTestId('attendance-session-s1-when')).toHaveTextContent('19:00')
    fireEvent.click(screen.getByTestId('attendance-session-s1-menu'))
    fireEvent.click(await screen.findByTestId('attendance-session-s1-edit'))
    expect(await screen.findByTestId('attendance-planned-for')).toHaveValue('2026-12-01T19:00')
    expect(screen.getByTestId('attendance-planned-for-label')).toHaveTextContent('Africa/Casablanca')
    expectEveryElementHasTestId(container)
    fireEvent.click(screen.getByTestId('attendance-modal-cancel'))

    // The switcher: org B (Honolulu).
    fireEvent.click(screen.getByTestId('prof-shell-topbar-org'))
    fireEvent.click(screen.getByTestId('prof-shell-topbar-org-option-org-b'))
    await waitFor(() => expect(app.router.state.location.pathname).toBe('/workspace/org-b'))
    expect(calls('POST /app/me/active-org')).toHaveLength(1)
    await app.router.navigate({ to: '/workspace/$orgId/classes/$classId', params: { orgId: 'org-b', classId: 'k' }, search: { tab: 'attendance' } })
    await waitFor(() => expect(screen.getByTestId('attendance-session-s1-when')).toHaveTextContent('09:00'))
    expect(screen.getByTestId('attendance-session-s1-when')).not.toHaveTextContent('19:00')
    fireEvent.click(screen.getByTestId('attendance-session-s1-menu'))
    fireEvent.click(await screen.findByTestId('attendance-session-s1-edit'))
    expect(await screen.findByTestId('attendance-planned-for')).toHaveValue('2026-12-01T09:00')
    expect(screen.getByTestId('attendance-planned-for-label')).toHaveTextContent('Pacific/Honolulu')
  })

  test('while the org zone is unknown: no date shown, no wall-clock field drawn, nothing sent', async () => {
    const { calls } = backend([ORG_A], { pendingOrgs: true })
    const { container } = renderApp('/workspace/org-a/classes/k?tab=attendance')
    expect(await screen.findByTestId('attendance-session-s1-when')).toHaveTextContent(PLACEHOLDER)
    expect(screen.getByTestId('attendance-session-s1-when')).not.toHaveTextContent('19:00')
    fireEvent.click(screen.getByTestId('attendance-session-s1-menu'))
    fireEvent.click(await screen.findByTestId('attendance-session-s1-edit'))
    expect(await screen.findByTestId('attendance-modal-zone-loading')).toBeInTheDocument()
    expect(screen.queryByTestId('attendance-planned-for')).not.toBeInTheDocument()
    expect(calls('PUT /app/classes/k/attendance/sessions/s1')).toHaveLength(0)
    expectEveryElementHasTestId(container)
  })
  test('an archived active org (not in the org list) still reads in its zone, from /app/me', async () => {
    // The list leaves archived orgs out; the account's answer carries the active org's zone.
    backend([], { account: { active_org_timezone: 'Pacific/Honolulu' } })
    renderApp('/workspace/org-a/classes/k?tab=attendance')
    await waitFor(() => expect(screen.getByTestId('attendance-session-s1-when')).toHaveTextContent('09:00'))
    fireEvent.click(screen.getByTestId('attendance-session-s1-menu'))
    fireEvent.click(await screen.findByTestId('attendance-session-s1-edit'))
    expect(await screen.findByTestId('attendance-planned-for')).toHaveValue('2026-12-01T09:00')
    expect(screen.getByTestId('attendance-planned-for-label')).toHaveTextContent('Pacific/Honolulu')
  })

  test('a zone that cannot be loaded says so, with a retry, never a placeholder for good', async () => {
    const failOrgs = { n: 99 }
    const { calls } = backend([ORG_B], { failOrgs })
    const { container } = renderApp('/workspace/org-a/classes/k?tab=attendance')
    fireEvent.click(await screen.findByTestId('attendance-session-s1-menu'))
    fireEvent.click(await screen.findByTestId('attendance-session-s1-edit'))
    expect(await screen.findByTestId('attendance-modal-zone-failed')).toHaveTextContent('n’a pas pu être chargé')
    expect(screen.queryByTestId('attendance-modal-zone-loading')).not.toBeInTheDocument()
    expectEveryElementHasTestId(container)
    // Retried: the list answers, but org-a is not in it: still told.
    failOrgs.n = 0
    fireEvent.click(screen.getByTestId('attendance-modal-zone-retry'))
    await waitFor(() => expect(calls('GET /app/me/orgs').length).toBeGreaterThan(1))
    expect(await screen.findByTestId('attendance-modal-zone-failed')).toBeInTheDocument()
    expect(screen.queryByTestId('attendance-planned-for')).not.toBeInTheDocument()
  })

  test('a failed load retried successfully draws the form', async () => {
    const failOrgs = { n: 99 }
    backend([ORG_A], { failOrgs })
    renderApp('/workspace/org-a/classes/k?tab=attendance')
    fireEvent.click(await screen.findByTestId('attendance-session-s1-menu'))
    fireEvent.click(await screen.findByTestId('attendance-session-s1-edit'))
    const retry = await screen.findByTestId('attendance-modal-zone-retry')
    failOrgs.n = 0
    fireEvent.click(retry)
    expect(await screen.findByTestId('attendance-planned-for')).toHaveValue('2026-12-01T19:00')
  })
})

describe('the student', () => {
  const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
  const base = { professor_name: 'Nadia Prof', status: 'active', joined_at: '2026-10-31T10:00:00Z', groups: [], read_only: false, open_labs: [] }
  // Far ahead: the badge shows the date and time.
  const CLOSES = '2099-12-01T19:00:00Z'

  test('each class is read in its own org zone', async () => {
    fakeApi({
      account: STUDENT,
      routes: {
        'GET /app/me/classes': () =>
          json(200, {
            classes: [
              { ...base, member_id: 'm1', class_id: 'k1', title: 'L3 Info', timezone: 'Pacific/Honolulu', open_quizzes: [{ id: 'z1', closes_at: CLOSES }] },
              { ...base, member_id: 'm2', class_id: 'k2', title: 'M1 Réseaux', timezone: 'Asia/Tokyo', open_quizzes: [{ id: 'z2', closes_at: CLOSES }] },
              { ...base, member_id: 'm3', class_id: 'k3', title: 'L1 Maths', timezone: 'Africa/Casablanca', open_quizzes: [{ id: 'z3', closes_at: CLOSES }] },
            ],
          }),
      },
    })
    renderApp('/home')
    expect(await screen.findByTestId('home-class-quiz-k1')).toHaveTextContent('1 déc. 2099, 09:00')
    // 19:00 UTC is 04:00 the next day in Tokyo; Casablanca reads it as it is.
    expect(screen.getByTestId('home-class-quiz-k2')).toHaveTextContent('2 déc. 2099, 04:00')
    expect(screen.getByTestId('home-class-quiz-k3')).toHaveTextContent('1 déc. 2099, 19:00')
  })
  test.each([
    ['its own zone', () => json(200, { class: { class_id: 'k1', timezone: 'Asia/Tokyo' } }), 'Asia/Tokyo'],
    ['the account zone when the class read fails (no longer theirs)', () => apiError(404, 'not_found'), 'Pacific/Honolulu'],
  ])('a class page: %s', async (_name, answer, want) => {
    fakeApi({ account: STUDENT, routes: { 'GET /app/me/classes/k1': answer } })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const { result } = renderHook(() => useTimeZone(), {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={qc}>
          <TimeZoneProvider timeZone="Pacific/Honolulu">
            <ClassTimeZone classId="k1">{children}</ClassTimeZone>
          </TimeZoneProvider>
        </QueryClientProvider>
      ),
    })
    // Before the class answers: the account's zone, never none.
    expect(result.current).toBe('Pacific/Honolulu')
    await waitFor(() => expect(qc.getQueryState(['me', 'classes', 'k1'])?.status).not.toBe('pending'))
    expect(result.current).toBe(want)
  })
})

describe('the zone context', () => {
  const wrap = (tz: string | null | undefined, inside: boolean) =>
    function Wrapper({ children }: { children: ReactNode }) {
      return <I18nProvider initialLocale="fr">{inside ? <TimeZoneProvider timeZone={tz}>{children}</TimeZoneProvider> : children}</I18nProvider>
    }

  test('signed out (no provider): the default zone', () => {
    const { result } = renderHook(() => useTimeZone(), { wrapper: wrap(undefined, false) })
    expect(result.current).toBe(DEFAULT_TIME_ZONE)
  })

  test.each([undefined, null, 'Mars/Olympus'])('a zone not known yet (%s) is never the default: instants wait', (tz) => {
    const { result } = renderHook(() => ({ zone: useTimeZone(), fmt: useFormat() }), { wrapper: wrap(tz, true) })
    expect(result.current.zone).toBeNull()
    expect(result.current.fmt.time('2026-12-01T19:00:00Z')).toBe(PLACEHOLDER)
    expect(result.current.fmt.dateTime('2026-12-01T19:00:00Z')).toBe(PLACEHOLDER)
    expect(result.current.fmt.relative('2026-12-01T19:00:00Z')).toBe(PLACEHOLDER)
    // A bare calendar date has no zone: it still reads.
    expect(result.current.fmt.date('2026-12-01')).toBe('1 déc. 2026')
  })

  test("a student's own dates (bell, devices) in their org's zone, from the profile", async () => {
    fakeApi({
      account: { ...PROFESSOR, id: 's1', kind: 'student', active_org_id: 'org-a', email_verified: true },
      routes: {
        'GET /app/me/classes': () => json(200, { classes: [] }),
        'GET /app/me/profile': () => json(200, { profile: { display_name: 'Amina', email: 'a@x.test', timezone: 'Pacific/Honolulu' } }),
        'GET /app/me/sessions': () =>
          json(200, { sessions: [{ id: 'd1', current: true, user_agent: 'Firefox', ip: '', created_at: '2026-01-02T05:00:00Z', last_used_at: '2026-01-02T05:00:00Z' }] }),
      },
    })
    renderApp('/account')
    // Beyond six days the relative time is a date: 2 Jan 05:00 UTC is still 1 Jan (19:00) in Honolulu.
    await waitFor(() => expect(screen.getByTestId('account-device-d1-meta')).toHaveTextContent('1 janv. 2026'))
})
})
