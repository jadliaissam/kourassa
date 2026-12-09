import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { entriesByDay, gridDays, monthDays, windowOf, zonedDay, type CalendarItem } from '../app/calendar-api'
import type { Account } from '../auth/session'
import { events } from '../realtime/registry'
import { PROFESSOR, apiError, fakeApi, inZone, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The calendar (M7-T05a): the professor's and the student's month grid and
// agenda, every day and time in the org's zone (ROADMAP 2.9 rule 13; a
// student's items each in their class's), prev / next / today, links to each
// item's place, the nav entries.

const HNL = 'Pacific/Honolulu'
const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }

const base = { class_id: 'k', class_title: 'L3 Info', group: null, status: '', extended: false, timezone: HNL } as const
// 05:00 UTC on Dec 2 is 19:00 on Dec 1 in Honolulu (UTC−10), 05:00 on Dec 2 in Casablanca.
const QUIZ: CalendarItem = { ...base, kind: 'quiz', id: 'q1', title: 'Quiz SQL', start: '2026-12-02T05:00:00Z', end: '2026-12-02T07:00:00Z' }
const DUE: CalendarItem = { ...base, kind: 'assignment', id: 'a1', title: 'Rapport', start: '2026-12-05T09:59:00Z', end: null }
const LAB: CalendarItem = { ...base, kind: 'lab', id: 'l1', title: 'TP Index', start: '2026-12-03T18:00:00Z', end: '2026-12-10T18:00:00Z' }
const SESSION: CalendarItem = {
  ...base,
  kind: 'session',
  id: 's1',
  title: '',
  start: '2026-12-08T18:00:00Z',
  end: '2026-12-08T20:00:00Z',
  group: { id: 'g1', kind: 'td', name: 'G1' },
  status: 'planned',
}

function backend(account: Account, path: string, items: CalendarItem[]) {
  return inZone(
    fakeApi({
      account,
      routes: { [`GET ${path}`]: (_init, url) => json(200, { from: url!.searchParams.get('from'), to: url!.searchParams.get('to'), items }) },
    }),
    HNL,
  )
}

const params = (call: unknown[]) => new URL(String(call[0]), 'http://localhost').searchParams

describe('the professor', () => {
  test('a month grid and an agenda in the org zone, with links to each item; prev, next, today', async () => {
    const api = backend(PROF, '/app/calendar', [QUIZ, LAB, DUE, SESSION])
    const { app, container } = renderApp('/workspace/org-a/calendar?month=2026-12')
    const quiz = await screen.findByTestId('calendar-grid-quiz-q1-single')
    // The window: Monday Nov 30 to Sunday Jan 3, from midnight in Honolulu.
    const [call] = api.calls('GET /app/calendar')
    expect(params(call!).get('from')).toBe('2026-11-30T10:00:00.000Z')
    expect(params(call!).get('to')).toBe('2027-01-04T10:00:00.000Z')
    // 19:00–21:00 on Dec 1 in Honolulu (never Dec 2, 05:00).
    expect(within(screen.getByTestId('calendar-day-2026-12-01')).getByTestId('calendar-grid-quiz-q1-single')).toBe(quiz)
    expect(screen.getByTestId('calendar-grid-quiz-q1-single-link-when')).toHaveTextContent('19:00–21:00')
    expect(screen.getByTestId('calendar-grid-quiz-q1-single-link')).toHaveAttribute('href', '/workspace/org-a/classes/k/quizzes/q1')
    // A window over several days: its start and its end.
    expect(within(screen.getByTestId('calendar-day-2026-12-03')).getByTestId('calendar-grid-lab-l1-start-link-when')).toHaveTextContent('Début 08:00')
    expect(within(screen.getByTestId('calendar-day-2026-12-10')).getByTestId('calendar-grid-lab-l1-end-link-when')).toHaveTextContent('Fin 08:00')
    expect(screen.getByTestId('calendar-grid-lab-l1-start-link')).toHaveAttribute('href', '/workspace/org-a/classes/k/labs/l1')
    // A due date; a session with its group, linking to the attendance tab.
    expect(within(screen.getByTestId('calendar-day-2026-12-04')).getByTestId('calendar-grid-assignment-a1-single-link-when')).toHaveTextContent('À rendre 23:59')
    expect(screen.getByTestId('calendar-grid-assignment-a1-single-link')).toHaveAttribute('href', '/workspace/org-a/classes/k/assignments/a1')
    expect(screen.getByTestId('calendar-grid-session-s1-single-link-title')).toHaveTextContent('Séance · TD G1')
    expect(screen.getByTestId('calendar-grid-session-s1-single-link')).toHaveAttribute('href', '/workspace/org-a/classes/k?tab=attendance')
    // The agenda (phones): the same days.
    expect(within(screen.getByTestId('calendar-agenda-2026-12-01')).getByTestId('calendar-agenda-quiz-q1-single-link-when')).toHaveTextContent('19:00–21:00')
    expect(screen.getByTestId('calendar-agenda-quiz-q1-single-link-class')).toHaveTextContent('L3 Info')
    expect(screen.queryByTestId('calendar-agenda-2026-12-02')).not.toBeInTheDocument()
    expect(screen.getByTestId('calendar-month')).toHaveTextContent('décembre 2026')
    // The nav entry.
    expect(screen.getByTestId('prof-shell-rail-item-calendar')).toHaveAttribute('aria-current', 'page')
    expectEveryElementHasTestId(container)
    expectNoDuplicateTestIds(container)

    // Next: January, its own window.
    fireEvent.click(screen.getByTestId('calendar-next'))
    await waitFor(() => expect(screen.getByTestId('calendar-month')).toHaveTextContent('janvier 2027'))
    expect(app.router.state.location.search).toEqual({ month: '2027-01' })
    await waitFor(() => expect(api.calls('GET /app/calendar').some((c) => params(c).get('from') === '2026-12-28T10:00:00.000Z')).toBe(true))
    fireEvent.click(screen.getByTestId('calendar-prev'))
    await waitFor(() => expect(screen.getByTestId('calendar-month')).toHaveTextContent('décembre 2026'))
    fireEvent.click(screen.getByTestId('calendar-prev'))
    await waitFor(() => expect(screen.getByTestId('calendar-month')).toHaveTextContent('novembre 2026'))
    // Today: this month in the org's zone (no month in the URL).
    await app.router.navigate({ to: '/workspace/$orgId/calendar', params: { orgId: 'org-a' }, search: { month: '2020-01' } })
    await waitFor(() => expect(screen.getByTestId('calendar-today')).toBeEnabled())
    fireEvent.click(screen.getByTestId('calendar-today'))
    await waitFor(() => expect(app.router.state.location.search).toEqual({}))
    expect(screen.getByTestId('calendar-today')).toBeDisabled()
    const [y, m] = zonedDay(Date.now(), HNL).split('-').map(Number) as [number, number]
    expect(screen.getByTestId('calendar-month')).toHaveTextContent(new Intl.DateTimeFormat('fr', { month: 'long', year: 'numeric', timeZone: 'UTC' }).format(Date.UTC(y, m - 1, 1)))
  })

  test('a failed read says so; a session event reads it again', async () => {
    let fail = true
    const api = fakeApi({
      account: PROF,
      routes: { 'GET /app/calendar': () => (fail ? apiError(500, 'internal') : json(200, { items: [QUIZ] })) },
    })
    inZone(api, HNL)
    const { app } = renderApp('/workspace/org-a/calendar?month=2026-12')
    expect(await screen.findByTestId('calendar-error')).toBeInTheDocument()
    fail = false
    act(() => events.apply({ type: 'attendance.session', topic: 'class:k', seq: 1, ts: '' }, app.queryClient))
    expect(await screen.findByTestId('calendar-grid-quiz-q1-single')).toBeInTheDocument()
  })
})

describe('the student', () => {
  afterEach(() => {
    document.cookie = 'kourassa-locale=; Max-Age=0; Path=/'
  })

  test('each item in its class zone, the extension marked, links to the class or the lab; the tab', async () => {
    const extended = { ...DUE, extended: true }
    const api = backend(STUDENT, '/app/me/calendar', [QUIZ, LAB, extended, SESSION])
    const { container } = renderApp('/home/calendar?month=2026-12')
    const quiz = await screen.findByTestId('calendar-agenda-quiz-q1-single')
    expect(within(screen.getByTestId('calendar-agenda-2026-12-01')).getByTestId('calendar-agenda-quiz-q1-single')).toBe(quiz)
    expect(screen.getByTestId('calendar-agenda-quiz-q1-single-link-when')).toHaveTextContent('19:00–21:00')
    expect(screen.getByTestId('calendar-agenda-quiz-q1-single-link')).toHaveAttribute('href', '/home/classes/k?tab=quizzes')
    expect(screen.getByTestId('calendar-agenda-lab-l1-start-link')).toHaveAttribute('href', '/home/classes/k/labs/l1')
    expect(screen.getByTestId('calendar-agenda-assignment-a1-single-link-extended')).toHaveTextContent('Prolongé pour vous')
    expect(screen.getByTestId('calendar-grid-session-s1-single-link-when')).toHaveTextContent('08:00–10:00')
    expect(params(api.calls('GET /app/me/calendar')[0]!).get('from')).toBe('2026-11-30T10:00:00.000Z')
    expect(screen.getByTestId('calendar-shell-tabbar-item-calendar')).toHaveAttribute('aria-current', 'page')
    expect(screen.getByTestId('calendar-shell-tabbar-item-calendar-label')).toHaveTextContent('Calendrier')
    // The iCal subscription (M7-T05b) is on the account page.
    expect(screen.getByTestId('calendar-subscribe')).toHaveAttribute('href', '/account#calendar-feed')
    expectEveryElementHasTestId(container)
    expectNoDuplicateTestIds(container)
  })

  test('in Arabic: the copy, the month and the page right to left', async () => {
    backend({ ...STUDENT, locale: 'ar', prefs_saved: true }, '/app/me/calendar', [QUIZ])
    renderApp('/home/calendar?month=2026-12')
    await waitFor(() => expect(screen.getByTestId('calendar-agenda-quiz-q1-single-link-kind-badge')).toHaveTextContent('اختبار'))
    expect(screen.getByTestId('calendar-month')).toHaveTextContent('دجنبر 2026')
    expect(screen.getByTestId('calendar-shell-tabbar-item-calendar-label')).toHaveTextContent('التقويم')
    expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  })

  test('opened directly, an assignment extension reads it again', async () => {
    const api = backend(STUDENT, '/app/me/calendar', [DUE])
    const { app } = renderApp('/home/calendar?month=2026-12')
    await screen.findByTestId('calendar-agenda-assignment-a1-single')
    const before = api.calls('GET /app/me/calendar').length
    act(() => events.apply({ type: 'assignment.extension', topic: 'user:s1', seq: 1, ts: '', data: { class_id: 'k' } }, app.queryClient))
    await waitFor(() => expect(api.calls('GET /app/me/calendar').length).toBeGreaterThan(before))
  })

  test("each item in its own class's zone, not the account's", async () => {
    // The account in Honolulu; this class's org in Casablanca (UTC+0): 05:00 on Dec 2.
    const casa: CalendarItem = { ...QUIZ, id: 'q2', timezone: 'Africa/Casablanca' }
    backend(STUDENT, '/app/me/calendar', [QUIZ, casa])
    renderApp('/home/calendar?month=2026-12')
    const item = await screen.findByTestId('calendar-agenda-quiz-q2-single')
    expect(within(screen.getByTestId('calendar-agenda-2026-12-02')).getByTestId('calendar-agenda-quiz-q2-single')).toBe(item)
    expect(screen.getByTestId('calendar-agenda-quiz-q2-single-link-when')).toHaveTextContent('05:00–07:00')
    expect(within(screen.getByTestId('calendar-day-2026-12-02')).getByTestId('calendar-grid-quiz-q2-single-link-when')).toHaveTextContent('05:00–07:00')
    // The Honolulu one stays on Dec 1, 19:00.
    expect(within(screen.getByTestId('calendar-agenda-2026-12-01')).getByTestId('calendar-agenda-quiz-q1-single-link-when')).toHaveTextContent('19:00–21:00')
  })

  test('a month with nothing says so', async () => {
    backend(STUDENT, '/app/me/calendar', [])
    const { container } = renderApp('/home/calendar?month=2026-12')
    expect(await screen.findByTestId('calendar-empty')).toHaveTextContent('Rien de prévu')
    expectEveryElementHasTestId(container)
  })

  test('the tab is in the student shell', async () => {
    fakeApi({ account: STUDENT, routes: { 'GET /app/me/classes': () => json(200, { classes: [] }) } })
    renderApp('/home')
    expect(await screen.findByTestId('home-shell-tabbar-item-calendar')).toHaveAttribute('href', '/home/calendar')
  })
})

describe('the days', () => {
  test('the grid covers whole weeks from Monday; the window is its days in the zone', () => {
    expect(gridDays('2026-12')).toHaveLength(35)
    expect(gridDays('2026-12')[0]).toBe('2026-11-30')
    expect(gridDays('2027-02')).toHaveLength(28)
    expect(gridDays('2026-08')).toHaveLength(42)
    expect(monthDays('2026-02')).toHaveLength(28)
    expect(windowOf(gridDays('2026-12'), 'Africa/Casablanca')).toEqual({ from: '2026-11-30T00:00:00.000Z', to: '2027-01-04T00:00:00.000Z' })
  })

  test('an item is placed by its zone, and one running past both ends shows once', () => {
    expect(zonedDay('2026-12-02T05:00:00Z', HNL)).toBe('2026-12-01')
    expect(zonedDay('2026-12-02T05:00:00Z', 'Africa/Casablanca')).toBe('2026-12-02')
    const long: CalendarItem = { ...LAB, start: '2026-11-01T00:00:00Z', end: '2027-02-01T00:00:00Z' }
    const days = monthDays('2026-12')
    const by = entriesByDay([long, QUIZ], days, () => HNL)
    expect(by.get('2026-12-01')!.map((e) => e.part)).toEqual(['ongoing', 'single'])
    expect([...by.values()].flat()).toHaveLength(2)
  })
})

describe('the professor: views, filters, grouping, aside', () => {
  const twin: CalendarItem = { ...QUIZ, id: 'q2', class_id: 'k2', class_title: 'L3 Réseaux' }

  test('week view: seven days, its own window; agenda view; the aside counts', async () => {
    // Today before the first week's end, so the week view starts on the week of Dec 1.
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-12-01T20:00:00Z'))
    onTestFinished(() => {
      vi.useRealTimers()
    })
    const api = backend(PROF, '/app/calendar', [QUIZ, SESSION])
    const { container } = renderApp('/workspace/org-a/calendar?month=2026-12')
    await screen.findByTestId('calendar-grid-quiz-q1-single')
    expect(screen.getByTestId('calendar-aside-count-quiz-value')).toHaveTextContent('1')
    fireEvent.click(screen.getByTestId('calendar-view-week'))
    // The week of Dec 1 (Mon Nov 30 to Sun Dec 6), from midnight in Honolulu.
    await waitFor(() => expect(api.calls('GET /app/calendar').some((c) => params(c).get('from') === '2026-11-30T10:00:00.000Z' && params(c).get('to') === '2026-12-07T10:00:00.000Z')).toBe(true))
    expect(await screen.findByTestId('calendar-week')).toBeInTheDocument()
    expect(screen.queryByTestId('calendar-grid')).not.toBeInTheDocument()
    expect(within(screen.getByTestId('calendar-week-day-2026-12-01')).getByTestId('calendar-week-quiz-q1-single-link')).toHaveAttribute('href', '/workspace/org-a/classes/k/quizzes/q1')
    fireEvent.click(screen.getByTestId('calendar-next'))
    await waitFor(() => expect(screen.getByTestId('calendar-week-day-2026-12-08')).toBeInTheDocument())
    expect(await screen.findByTestId('calendar-week-session-s1-single')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('calendar-view-agenda'))
    expect(await screen.findByTestId('calendar-agenda-2026-12-08')).toBeInTheDocument()
    expect(screen.queryByTestId('calendar-week')).not.toBeInTheDocument()
    expectEveryElementHasTestId(container)
    expectNoDuplicateTestIds(container)
  })

  test('filters by class and kind; grouping the same assessment of several classes', async () => {
    backend(PROF, '/app/calendar', [QUIZ, twin, SESSION])
    renderApp('/workspace/org-a/calendar?month=2026-12')
    await screen.findByTestId('calendar-grid-quiz-q1-single')
    expect(screen.getByTestId('calendar-grid-quiz-q2-single')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('calendar-group'))
    expect(screen.queryByTestId('calendar-grid-quiz-q2-single')).not.toBeInTheDocument()
    expect(screen.getByTestId('calendar-grid-quiz-q1-single-link-count')).toHaveTextContent('×2')
    expect(screen.getByTestId('calendar-grid-quiz-q1-single-link-class')).toHaveTextContent('L3 Info, L3 Réseaux')
    fireEvent.click(screen.getByTestId('calendar-group'))
    fireEvent.click(screen.getByTestId('calendar-class-k2'))
    expect(screen.queryByTestId('calendar-grid-quiz-q1-single')).not.toBeInTheDocument()
    expect(screen.getByTestId('calendar-grid-quiz-q2-single')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('calendar-class-all'))
    fireEvent.click(screen.getByTestId('calendar-kind-quiz'))
    expect(screen.queryByTestId('calendar-grid-quiz-q1-single')).not.toBeInTheDocument()
    expect(screen.getByTestId('calendar-grid-session-s1-single')).toBeInTheDocument()
  })
})
