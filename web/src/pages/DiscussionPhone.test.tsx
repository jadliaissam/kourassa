import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { ChatMessage, ChatReport, ClassChat } from '../app/chat-api'
import type { ChatMessageHit } from '../app/chat-search-api'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The phone flow of the Discussion (UX3-T07): the default test viewport is a
// phone (jsdom matches no media query), so nothing is stubbed here. List,
// thread, back, the address (reload and deep link), the details sheet, the
// message search with its filters sheet and result navigation, the reports
// review with its decision sheets, and the student's report sheet.

const PROF: Account = { ...PROFESSOR, id: 'acc-p', active_org_id: 'org-a' }
const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina Alaoui', active_org_id: 'org-a', email_verified: true }
const CH = 'ch1'
const DM = 'dm1'
const CLASS = {
  id: 'k1',
  title: 'L3 Info',
  course_id: 'c1',
  semester_id: 's1',
  course_title: 'Algo',
  semester_label: 'S1',
  join_code: 'ABCD2345',
  join_enabled: true,
  join_auto_approve: false,
  projector_show_names: true,
  default_session_minutes: 120,
  default_late_after_minutes: 10,
  qr_step_seconds: 20,
  grade_release: 'manual',
  archived_at: null,
  purge_at: null,
  created_at: '',
  updated_at: '',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null,
  chat_class_enabled: true,
}
const MYCLASS = {
  member_id: 'm1',
  class_id: 'k1',
  title: 'L3 Info',
  professor_name: 'Nadia Prof',
  status: 'active',
  joined_at: '',
  groups: [],
  read_only: false,
  timezone: 'Africa/Casablanca',
}
const URL_BASE = '/workspace/org-a/classes/k1?tab=discussion'

const msg = (id: string, over: Partial<ChatMessage> = {}): ChatMessage => ({
  id,
  channel_id: CH,
  sender: { id: 'acc-y', name: 'Youssef Benali', role: 'student' },
  mine: false,
  body: `Texte ${id}`,
  file: null,
  created_at: '2026-11-16T10:00:00Z',
  deleted: null,
  ...over,
})

const report = (id: string, message: ChatMessage, over: Partial<ChatReport> = {}): ChatReport => ({
  id,
  message,
  reporter: { id: 'acc-a', name: 'Amina Alaoui' },
  reason: null,
  created_at: '2026-11-16T10:30:00Z',
  handled_at: null,
  ...over,
})

const hit = (id: string, body: string): ChatMessageHit => ({
  id,
  channel_id: CH,
  channel_kind: 'class',
  sender: { id: 'acc-y', name: 'Youssef Benali', role: 'student' },
  mine: false,
  created_at: '2026-11-16T10:00:00Z',
  excerpt: { text: body, cut_start: false, cut_end: false, matches: [{ start: body.indexOf('tri'), end: body.indexOf('tri') + 3 }] },
  file: null,
})

interface Setup {
  messages?: ChatMessage[]
  dmMessages?: ChatMessage[]
  reports?: ChatReport[]
  hits?: ChatMessageHit[]
  dms?: boolean
}

function professor({ messages = [msg('m01'), msg('m02', { mine: true, sender: { id: 'acc-p', name: 'Nadia Prof', role: 'professor' } })], dmMessages = [msg('d01', { channel_id: DM })], reports = [], hits = [hit('h1', 'Le tri fusion est stable'), hit('h2', 'Voir le tri rapide')], dms = true }: Setup = {}) {
  const chat: ClassChat = { class_enabled: true, dm_enabled: dms, read_only: '', channels: [{ id: CH, kind: 'class', enabled: true, can_send: true }] }
  const st = { reports }
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/classes/k1/chat': () => json(200, { chat }),
      'GET /app/classes/k1/chat/dms': () => json(200, { dms: [{ channel_id: DM, member_id: 'mem-y', name: 'Youssef Benali', last_message_id: 'd01', last_message_at: '2026-11-16T10:00:00Z' }], more: false }),
      'POST /app/classes/k1/chat/dms': () => json(200, { channel: { id: DM, kind: 'dm', member_id: 'mem-y', enabled: true, can_send: true } }),
      'GET /app/chat/channels/ch1/messages': () => json(200, { messages: [...messages].reverse(), more: false }),
      'GET /app/chat/channels/dm1/messages': () => json(200, { messages: [...dmMessages].reverse(), more: false }),
      'GET /app/classes/k1/members': () =>
        json(200, { members: [{ id: 'mem-y', account_id: 'acc-y', display_name: 'Youssef Benali', email: 'y@etu.test', status: 'active', joined_at: '', groups: [], chat_muted_at: null }], next: '' }),
      'GET /app/classes/k1/chat/reports': (_init, url) => {
        const status = url.searchParams.get('status')
        const rows = st.reports.filter((r) => (status === 'handled') === (r.handled_at !== null))
        return json(200, { reports: rows, more: false, counts: { open: st.reports.filter((r) => r.handled_at === null).length, handled: st.reports.filter((r) => r.handled_at !== null).length } })
      },
      'GET /app/classes/k1/chat/reports/*': (_init, url) => {
        const r = st.reports.find((x) => x.id === url.pathname.split('/').at(-1))!
        return json(200, {
          report: r,
          author: r.message.sender && { member_id: 'mem-y', name: r.message.sender.name },
          stats: { semester: 'S1', since: '', until: '', messages: 3, reports: 1, deleted: 0, muted: 0, warned: 0, dismissed: 0 },
          history: [],
          context: { messages: [r.message], more: false, more_after: false, target: r.message.id },
        })
      },
      'GET /app/classes/k1/chat/decisions': () => json(200, { decisions: [], more: false }),
      'POST /app/classes/k1/chat/reports/*/decision': (init, url) => {
        const id = url.pathname.split('/').at(-2)!
        const body = JSON.parse(String(init!.body)) as { decision: 'dismiss' }
        const decision = { kind: body.decision, warned: false, mute_until: null, at: '2026-11-18T11:00:00Z' }
        st.reports = st.reports.map((r) => (r.id === id ? { ...r, handled_at: decision.at, decision } : r))
        return json(200, { report: { id, handled_at: decision.at, decision } })
      },
      'GET /app/classes/k1/chat/search': () =>
        json(200, {
          query: 'tri',
          scope: 'all',
          totals: { all: hits.length, messages: hits.length, people: 0, files: 0, capped: false },
          channels: [{ id: CH, kind: 'class', matches: hits.length, partial: false, searched_from: '2026-09-01T00:00:00Z' }],
          messages: { hits, more: false, next_cursor: '' },
          files: { hits: [], more: false, next_cursor: '' },
          people: [],
        }),
      'GET /app/chat/channels/*/around/*': (_init, url) => {
        const id = url.pathname.split('/').at(-1)!
        return json(200, { messages: [msg(id, { body: 'Bonjour le tri fusion' })], more: false, more_after: false, target: id })
      },
    },
  })
  return { ...api, st }
}

const search = (app: { router: { state: { location: { search: unknown } } } }) => app.router.state.location.search as Record<string, string | undefined>

test('the list screen: filters with counts, the class card, the private messages, the reports banner; every element has a testid', async () => {
  professor({ reports: [report('r1', msg('m01'))] })
  const { container } = renderApp(URL_BASE)
  const list = await screen.findByTestId('class-phone-discussion')
  expect(within(list).getByTestId('class-phone-discussion-header-title')).toHaveTextContent('Discussions')
  expect(within(list).getByTestId('class-phone-discussion-header-context')).toHaveTextContent('L3 Info')
  expect(await within(list).findByTestId('class-chat-row-open')).toBeInTheDocument()
  expect(within(list).getByTestId('class-dm-row-mem-y-open')).toBeInTheDocument()
  // Signalés 1 and the banner.
  expect(await within(list).findByTestId('class-discussion-filter-reported-count')).toHaveTextContent('1')
  expect(within(list).getByTestId('class-discussion-reports-banner')).toHaveTextContent('Message signalé à examiner')
  // The desktop columns are not drawn.
  expect(screen.queryByTestId('class-discussion-details')).not.toBeInTheDocument()
  expect(screen.queryByTestId('class-discussion-thread')).not.toBeInTheDocument()
  expectEveryElementHasTestId(list)
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(document.body)
})

test('list → thread → back: the class thread fills the screen, the address follows, back returns to the list', async () => {
  professor()
  const { app } = renderApp(URL_BASE)
  fireEvent.click(await screen.findByTestId('class-chat-row-open'))
  expect(await screen.findByTestId('class-phone-thread-bar-title')).toHaveTextContent('Toute la classe')
  expect(await screen.findByTestId('class-chat-conversation-m-m01-body')).toHaveTextContent('Texte m01')
  expect(screen.queryByTestId('class-phone-discussion')).not.toBeInTheDocument()
  await waitFor(() => expect(search(app).thread).toBe('class'))
  expect(search(app).tab).toBe('discussion')
  // The composer: attach, emoji, counter once typing.
  const input = screen.getByTestId('class-chat-conversation-composer-input')
  fireEvent.change(input, { target: { value: 'Bonjour' } })
  expect(screen.getByTestId('class-chat-conversation-composer-counter')).not.toHaveClass('sr-only')
  expect(screen.getByTestId('class-chat-conversation-composer-emoji')).toBeInTheDocument()
  // The shorter placeholder holds on one line beside attach, emoji and send.
  expect(input).toHaveAttribute('placeholder', 'Message à la classe…')
  // The help line shows on a phone (the desktop hides it under 640 px).
  expect(screen.getByTestId('class-chat-conversation-composer-hint')).not.toHaveClass('max-sm:hidden')
  expectNoDuplicateTestIds(document.body)

  fireEvent.click(screen.getByTestId('class-phone-thread-bar-back'))
  expect(await screen.findByTestId('class-phone-discussion')).toBeInTheDocument()
  await waitFor(() => expect(search(app).thread).toBeUndefined())
})

test('a student’s DM opens as a thread and a reload at its address opens it again', async () => {
  professor()
  const first = renderApp(URL_BASE)
  fireEvent.click(await screen.findByTestId('class-dm-row-mem-y-open'))
  expect(await screen.findByTestId('class-phone-thread-bar-title')).toHaveTextContent('Youssef Benali')
  await waitFor(() => expect(search(first.app).thread).toBe('mem-y'))
  expect(await screen.findByTestId('class-dm-conversation-m-d01-body')).toBeInTheDocument()
  first.unmount()
  // A reload (a fresh app at the same address).
  renderApp(`${URL_BASE}&thread=mem-y`)
  expect(await screen.findByTestId('class-phone-thread-bar-title')).toHaveTextContent('Youssef Benali')
  expect(await screen.findByTestId('class-dm-conversation-m-d01-body')).toBeInTheDocument()
})

test('a message has an "Actions" button (44 px hit area, aria-expanded) that shows its actions under it; Esc closes and returns the focus', async () => {
  professor()
  renderApp(`${URL_BASE}&thread=class`)
  const P = 'class-chat-conversation-m-m01'
  await screen.findByTestId(`${P}-body`)
  expect(screen.queryByTestId(`${P}-toolbar`)).not.toBeInTheDocument()
  const toggle = screen.getByTestId(`${P}-actions-toggle`)
  // 32 px drawn, 44 px to tap (6 px all round).
  expect(toggle).toHaveClass('size-8', 'after:-inset-1.5')
  expect(toggle).toHaveAccessibleName('Actions du message')
  expect(toggle).toHaveAttribute('aria-expanded', 'false')
  // Mobile first: a wider column, and a long word or link breaks inside its bubble.
  expect(screen.getByTestId(`${P}-column`)).toHaveClass('max-w-[88%]')
  expect(screen.getByTestId(`${P}-body`)).toHaveClass('max-w-full', 'wrap-anywhere')
  fireEvent.click(toggle)
  const bar = await screen.findByTestId(`${P}-toolbar`)
  expect(toggle).toHaveAttribute('aria-expanded', 'true')
  expect(toggle).toHaveAttribute('aria-controls', bar.id)
  expect(bar).toHaveAttribute('role', 'group')
  expect(within(bar).getByTestId(`${P}-reply`)).toHaveClass('size-11')
  expect(within(bar).getByTestId(`${P}-reply-private`)).toHaveClass('h-11')
  fireEvent.keyDown(within(bar).getByTestId(`${P}-reply`), { key: 'Escape' })
  expect(screen.queryByTestId(`${P}-toolbar`)).not.toBeInTheDocument()
  expect(toggle).toHaveFocus()
  // A tap on the bubble itself does nothing (no nested interaction).
  fireEvent.click(screen.getByTestId(`${P}-bubble-box`))
  expect(screen.queryByTestId(`${P}-toolbar`)).not.toBeInTheDocument()
  // A reply is quoted above the composer.
  fireEvent.click(toggle)
  fireEvent.click(screen.getByTestId(`${P}-reply`))
  expect(await screen.findByTestId('class-chat-conversation-composer-reply')).toBeInTheDocument()
})

test('the details open in a sheet: switches, shared files, the search entry and the reports summary', async () => {
  professor({ reports: [report('r1', msg('m01'))] })
  const { app } = renderApp(`${URL_BASE}&thread=class`)
  fireEvent.click(await screen.findByTestId('class-phone-thread-info'))
  const sheet = await screen.findByTestId('class-phone-thread-details')
  expect(within(sheet).getByTestId('class-discussion-card-name')).toHaveTextContent('Toute la classe')
  expect(within(sheet).getByTestId('class-chat-switch')).toBeInTheDocument()
  expect(within(sheet).getByTestId('class-discussion-files')).toBeInTheDocument()
  expect(await within(sheet).findByTestId('class-discussion-reports-count')).toHaveTextContent('1')
  // "Examiner" leaves for the reports screen.
  fireEvent.click(within(sheet).getByTestId('class-discussion-reports-examine'))
  expect(await screen.findByTestId('class-phone-reports')).toBeInTheDocument()
  await waitFor(() => expect(search(app).chat).toBe('reports'))
})

test('search: the list’s field opens it, scopes and the filters sheet, a result opens its thread with result navigation, then jumps into the conversation', async () => {
  const { calls } = professor()
  const { app } = renderApp(URL_BASE)
  const field = await screen.findByTestId('class-discussion-search')
  fireEvent.change(field, { target: { value: 'tri' } })
  fireEvent.click(await screen.findByTestId('class-discussion-search-messages'))
  expect(await screen.findByTestId('discussion-search-phone')).toBeInTheDocument()
  await waitFor(() => expect(search(app).chat).toBe('search'))
  expect(screen.getByTestId('discussion-search-input')).toHaveValue('tri')
  expect(await screen.findByTestId('discussion-search-scope-messages-count')).toHaveTextContent('2')
  // The filters are in a sheet: "Filtres" shows how many are on.
  fireEvent.click(screen.getByTestId('discussion-search-filters-open'))
  const sheet = await screen.findByTestId('discussion-search-filters-sheet')
  fireEvent.change(within(sheet).getByTestId('discussion-search-period'), { target: { value: 'week' } })
  fireEvent.click(within(sheet).getByTestId('discussion-search-filters-done'))
  await waitFor(() => expect(calls('GET /app/classes/k1/chat/search').some(([u]) => new URL(String(u), 'http://x').searchParams.has('since'))).toBe(true))
  expect(await screen.findByTestId('discussion-search-filters-open-count')).toHaveTextContent('1')
  // A result opens the thread around it, with "Résultat 2 sur 2".
  fireEvent.click(await screen.findByTestId('discussion-search-hit-h2'))
  expect(await screen.findByTestId('discussion-search-banner-position')).toHaveTextContent('2 sur 2')
  expect(await screen.findByTestId('discussion-search-msg-h2-bubble')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('discussion-search-prev'))
  expect(await screen.findByTestId('discussion-search-banner-position')).toHaveTextContent('1 sur 2')
  // Back to the results, then forward again and into the conversation.
  fireEvent.click(screen.getByTestId('discussion-search-thread-head-back'))
  expect(await screen.findByTestId('discussion-search-phone')).toBeInTheDocument()
  fireEvent.click(await screen.findByTestId('discussion-search-hit-h1'))
  fireEvent.click(await screen.findByTestId('discussion-search-open'))
  expect(await screen.findByTestId('class-phone-thread-bar-title')).toHaveTextContent('Toute la classe')
  await waitFor(() => expect(search(app).thread).toBe('class'))
  expect(search(app).chat).toBeUndefined()
  // The browser's back returns to the result preview, then to the results.
  await act(() => app.router.history.back())
  expect(await screen.findByTestId('discussion-search-thread')).toBeInTheDocument()
  await act(() => app.router.history.back())
  expect(await screen.findByTestId('discussion-search-phone')).toBeInTheDocument()
})

test('search: "Annuler" goes back to the list', async () => {
  professor()
  renderApp(`${URL_BASE}&chat=search`)
  fireEvent.click(await screen.findByTestId('discussion-search-phone-cancel'))
  expect(await screen.findByTestId('class-phone-discussion')).toBeInTheDocument()
})

test('reports: ?chat=reports opens one report per screen; delete asks in a sheet and applies', async () => {
  const { calls } = professor({ reports: [report('r1', msg('m01'), { reason: 'Insultant' }), report('r2', msg('m02'))] })
  renderApp(`${URL_BASE}&chat=reports`)
  expect(await screen.findByTestId('class-phone-reports')).toBeInTheDocument()
  expect(await screen.findByTestId('class-reports-bar-position')).toHaveTextContent('1 sur 2 à traiter')
  expect(await screen.findByTestId('class-report-review-note')).toHaveTextContent('Insultant')
  expect(screen.getByTestId('class-report-review-reporters-text')).toHaveTextContent('Signalé par Amina A.')
  // Nothing is applied by choosing: the sheet confirms.
  fireEvent.click(screen.getByTestId('class-report-phone-decision-delete'))
  const sheet = await screen.findByTestId('class-report-phone-sheet')
  expect(within(sheet).getByTestId('class-report-phone-sheet-text')).toBeInTheDocument()
  expect(calls('POST /app/classes/k1/chat/reports/r1/decision')).toHaveLength(0)
  fireEvent.click(within(sheet).getByTestId('class-report-phone-sheet-apply'))
  await waitFor(() => expect(calls('POST /app/classes/k1/chat/reports/r1/decision')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k1/chat/reports/r1/decision')[0]![1]!.body))).toEqual({ decision: 'delete' })
  // The report left the open list: the next one is under review.
  expect(await screen.findByTestId('class-reports-bar-position')).toHaveTextContent('1 sur 1 à traiter')
  expectNoDuplicateTestIds(document.body)
})

test('reports: mute asks for its end in a sheet (24 h, 7 jours or a date); a warning has its editable text', async () => {
  const { calls } = professor({ reports: [report('r1', msg('m01'))] })
  renderApp(`${URL_BASE}&chat=reports`)
  fireEvent.click(await screen.findByTestId('class-report-phone-decision-mute'))
  const sheet = await screen.findByTestId('class-report-phone-sheet')
  fireEvent.click(within(sheet).getByTestId('class-report-review-mute-choice-d7'))
  // "Prévenir aussi l’auteur" brings the warning text, editable.
  fireEvent.click(within(sheet).getByTestId('class-report-review-also-warn'))
  const text = within(sheet).getByTestId('class-report-review-warn-text')
  expect((text as HTMLTextAreaElement).value).toContain('Youssef')
  fireEvent.change(text, { target: { value: 'Merci de rester respectueux.' } })
  fireEvent.click(within(sheet).getByTestId('class-report-phone-sheet-apply'))
  await waitFor(() => expect(calls('POST /app/classes/k1/chat/reports/r1/decision')).toHaveLength(1))
  const body = JSON.parse(String(calls('POST /app/classes/k1/chat/reports/r1/decision')[0]![1]!.body)) as { decision: string; mute_until: string; warn: { text: string } }
  expect(body.decision).toBe('mute')
  expect(Date.parse(body.mute_until) - Date.now()).toBeGreaterThan(6 * 86_400_000)
  expect(body.warn).toEqual({ text: 'Merci de rester respectueux.' })
})

test('reports: "Plus tard" moves to the next report; "Traités" reads without decisions; an archived class reads only', async () => {
  professor({ reports: [report('r1', msg('m01')), report('r2', msg('m02')), report('r0', msg('m03'), { handled_at: '2026-11-17T09:00:00Z', decision: { kind: 'dismiss', warned: false, mute_until: null, at: '2026-11-17T09:00:00Z' } })] })
  const { app } = renderApp(`${URL_BASE}&chat=reports`)
  expect(await screen.findByTestId('class-reports-bar-position')).toHaveTextContent('1 sur 2 à traiter')
  fireEvent.click(screen.getByTestId('class-report-review-later'))
  expect(await screen.findByTestId('class-reports-bar-position')).toHaveTextContent('2 sur 2 à traiter')
  await waitFor(() => expect(search(app).report).toBe('r2'))
  fireEvent.click(screen.getByTestId('class-reports-filter-handled'))
  expect(await screen.findByTestId('class-report-review-decided')).toBeInTheDocument()
  expect(screen.queryByTestId('class-report-phone-decisions')).not.toBeInTheDocument()
  // The author's history opens in a sheet.
  fireEvent.click(screen.getByTestId('class-report-review-history'))
  expect(await screen.findByTestId('class-report-history')).toBeInTheDocument()
  expect(within(screen.getByTestId('class-report-history')).getByTestId('class-report-aside-title')).toHaveTextContent('Ce semestre')
})

test('reports: back returns to the list (a link has no earlier entry: the entry is replaced)', async () => {
  professor({ reports: [report('r1', msg('m01'))] })
  const { app } = renderApp(`${URL_BASE}&chat=reports`)
  fireEvent.click(await screen.findByTestId('class-reports-bar-back'))
  expect(await screen.findByTestId('class-phone-discussion')).toBeInTheDocument()
  expect(search(app).chat).toBeUndefined()
})

test('the new private message button opens a sheet of the class’s students', async () => {
  professor()
  renderApp(URL_BASE)
  fireEvent.click(await screen.findByTestId('class-discussion-new'))
  const sheet = await screen.findByTestId('class-discussion-new-dialog')
  fireEvent.click(within(sheet).getByTestId('class-discussion-new-pick-mem-y'))
  expect(await screen.findByTestId('class-phone-thread-bar-title')).toHaveTextContent('Youssef Benali')
})

test('the back arrow of the list leaves for the class', async () => {
  professor()
  const { app } = renderApp(`${URL_BASE}`)
  fireEvent.click(await screen.findByTestId('class-phone-discussion-header-back'))
  await waitFor(() => expect(search(app).tab).toBeUndefined())
})

test('a student reports from a sheet: the kind (the first is chosen), details with their counter, anonymous to the class', async () => {
  const chat: ClassChat = { class_enabled: true, dm_enabled: false, read_only: '', channels: [{ id: CH, kind: 'class', enabled: true, can_send: true }] }
  const { calls } = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/me/classes': () => json(200, { classes: [MYCLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: MYCLASS }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus: { course_title: 'C', syllabus_md: '', updated_at: '' } }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes: [] }),
      'GET /app/me/classes/k1/quiz-results': () => json(200, { results: [] }),
      'GET /app/me/classes/k1/labs': () => json(200, { labs: [] }),
      'GET /app/me/classes/k1/assignments': () => json(200, { assignments: [], server_time: '' }),
      'GET /app/me/classes/k1/attendance': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/justifications': () => json(200, { records: [] }),
      'GET /app/me/classes/k1/grades': () => json(200, { rules: {}, categories: [], columns: [], final_ready: false, final: null, passed: null, server_time: '' }),
      'GET /app/me/classes/k1/announcements': () => json(200, { announcements: [], next: '' }),
      'GET /app/classes/k1/chat': () => json(200, { chat }),
      'GET /app/chat/channels/ch1/messages': () => json(200, { messages: [msg('m01')], more: false }),
      'POST /app/chat/messages/m01/report': () => json(201, { report: { id: 'r1', created_at: '' } }),
    },
  })
  renderApp('/home/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('student-chat-conversation-m-m01-report'))
  const sheet = await screen.findByTestId('student-chat-conversation-report')
  expect(within(sheet).getByTestId('student-chat-conversation-report-description')).toHaveTextContent('Seul l’enseignant reçoit votre signalement')
  expect(within(sheet).getByTestId('student-chat-conversation-report-kind-disrespectful')).toBeChecked()
  expect(within(sheet).getByTestId('student-chat-conversation-report-kind-personal-data')).toBeInTheDocument()
  // The details field is not focused on open: the keyboard would cover the kinds.
  expect(within(sheet).getByTestId('student-chat-conversation-report-reason')).not.toHaveFocus()
  fireEvent.click(within(sheet).getByTestId('student-chat-conversation-report-kind-cheating'))
  fireEvent.change(within(sheet).getByTestId('student-chat-conversation-report-reason'), { target: { value: 'Il copie' } })
  expectNoDuplicateTestIds(document.body)
  fireEvent.click(within(sheet).getByTestId('student-chat-conversation-report-submit'))
  await waitFor(() => expect(calls('POST /app/chat/messages/m01/report')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/chat/messages/m01/report')[0]![1]!.body))).toEqual({ kind: 'cheating', reason: 'Il copie' })
  expect(await screen.findByText('Message signalé à l’enseignant.')).toBeInTheDocument()
})

test('the screen follows the visual viewport: with the virtual keyboard up, it ends above it (the composer stays visible)', async () => {
  professor()
  const listeners: Record<string, Array<() => void>> = {}
  const vv = {
    height: 768,
    offsetTop: 0,
    addEventListener: (type: string, fn: () => void) => (listeners[type] = [...(listeners[type] ?? []), fn]),
    removeEventListener: () => {},
  }
  Object.defineProperty(window, 'visualViewport', { configurable: true, value: vv })
  try {
    renderApp(`${URL_BASE}&thread=class`)
    const screenEl = await screen.findByTestId('class-phone-thread')
    expect(screenEl.style.height).toBe('')
    vv.height = 420
    act(() => listeners.resize?.forEach((fn) => fn()))
    await waitFor(() => expect(screenEl.style.height).toContain('420px'))
    vv.height = 768
    act(() => listeners.resize?.forEach((fn) => fn()))
    await waitFor(() => expect(screenEl.style.height).toBe(''))
  } finally {
    Object.defineProperty(window, 'visualViewport', { configurable: true, value: undefined })
  }
})

test('the list’s settings sheet holds the two switches (a class whose discussion was never on has no thread to open)', async () => {
  professor()
  renderApp(URL_BASE)
  fireEvent.click(await screen.findByTestId('class-phone-discussion-settings'))
  const sheet = await screen.findByTestId('class-phone-discussion-settings-sheet')
  expect(within(sheet).getByTestId('class-chat-switch')).toBeInTheDocument()
  expect(within(sheet).getByTestId('class-dm-switch')).toBeInTheDocument()
  expectNoDuplicateTestIds(document.body)
})

test('a forged or unknown thread id falls back to the list (no skeleton for ever)', async () => {
  const { calls } = professor()
  const { app } = renderApp(`${URL_BASE}&thread=forged-id`)
  expect(await screen.findByTestId('class-phone-discussion')).toBeInTheDocument()
  await waitFor(() => expect(search(app).thread).toBeUndefined())
  expect(calls('POST /app/classes/k1/chat/dms')).toHaveLength(0)
})

test('DMs off: a listed DM still opens; a DM not in the list is never made from the address, the list shows', async () => {
  const off = professor({ dms: false })
  const listed = renderApp(`${URL_BASE}&thread=mem-y`)
  expect(await screen.findByTestId('class-phone-thread-bar-title')).toHaveTextContent('Youssef Benali')
  listed.unmount()
  const { calls } = professor({ dms: false })
  const { app } = renderApp(`${URL_BASE}&thread=mem-z`)
  expect(await screen.findByTestId('class-phone-discussion')).toBeInTheDocument()
  await waitFor(() => expect(search(app).thread).toBeUndefined())
  expect(calls('POST /app/classes/k1/chat/dms')).toHaveLength(0)
  expect(off.calls('POST /app/classes/k1/chat/dms')).toHaveLength(0)
})

test('back: a pushed step is the browser’s back (forward returns to the thread); a deep link has nothing before it, the entry is replaced', async () => {
  professor()
  const pushed = renderApp(URL_BASE)
  fireEvent.click(await screen.findByTestId('class-chat-row-open'))
  await screen.findByTestId('class-phone-thread')
  fireEvent.click(screen.getByTestId('class-phone-thread-bar-back'))
  await screen.findByTestId('class-phone-discussion')
  await act(() => pushed.app.router.history.forward())
  expect(await screen.findByTestId('class-phone-thread')).toBeInTheDocument()
  pushed.unmount()
  const linked = renderApp(`${URL_BASE}&thread=class`)
  fireEvent.click(await screen.findByTestId('class-phone-thread-bar-back'))
  await screen.findByTestId('class-phone-discussion')
  await act(() => linked.app.router.history.forward())
  expect(screen.getByTestId('class-phone-discussion')).toBeInTheDocument()
  expect(search(linked.app).thread).toBeUndefined()
})

test('a layer makes the shell inert, takes the focus on its back button, and gives the focus back to what opened it', async () => {
  professor()
  renderApp(URL_BASE)
  const shell = await screen.findByTestId('prof-shell')
  await screen.findByTestId('class-phone-discussion')
  expect(shell).toHaveAttribute('inert')
  const row = await screen.findByTestId('class-chat-row-open')
  row.focus()
  fireEvent.click(row)
  const back = await screen.findByTestId('class-phone-thread-bar-back')
  await waitFor(() => expect(back).toHaveFocus())
  fireEvent.click(back)
  await waitFor(() => expect(screen.getByTestId('class-chat-row-open')).toHaveFocus())
})

test('search preview: it is its own history entry (back returns to the results), Esc leaves it', async () => {
  professor()
  const { app } = renderApp(`${URL_BASE}&chat=search`)
  fireEvent.change(await screen.findByTestId('discussion-search-input'), { target: { value: 'tri' } })
  fireEvent.click(await screen.findByTestId('discussion-search-hit-h1'))
  expect(await screen.findByTestId('discussion-search-thread')).toBeInTheDocument()
  expect(search(app).preview).toBe('1')
  await act(() => app.router.history.back())
  expect(await screen.findByTestId('discussion-search-phone')).toBeInTheDocument()
  expect(screen.queryByTestId('discussion-search-thread')).not.toBeInTheDocument()
  fireEvent.click(await screen.findByTestId('discussion-search-hit-h2'))
  fireEvent.keyDown(await screen.findByTestId('discussion-search-thread'), { key: 'Escape' })
  expect(await screen.findByTestId('discussion-search-phone')).toBeInTheDocument()
})

test('the review says what each decision does in the artboard’s words; testids are kebab-case (personal-data, no underscore)', async () => {
  professor({ reports: [report('r1', msg('m01'))] })
  renderApp(`${URL_BASE}&chat=reports`)
  expect(await screen.findByTestId('class-report-phone-decision-warn-title')).toHaveTextContent('Avertir en privé')
  expect(screen.getByTestId('class-report-phone-decision-warn-desc')).toHaveTextContent('Ouvre un message privé à Youssef')
  expect(screen.getByTestId('class-report-phone-decision-mute-desc')).toHaveTextContent('Youssef peut lire mais plus écrire')
  for (const el of document.body.querySelectorAll('[data-testid]')) expect(el.getAttribute('data-testid')).not.toContain('_')
})

test('the screen ignores a pinch zoom (scale ≠ 1) and removes its listeners', async () => {
  professor()
  const added: Array<[string, () => void]> = []
  const removed: Array<[string, () => void]> = []
  const vv = {
    height: 768,
    offsetTop: 0,
    scale: 1,
    addEventListener: (t: string, fn: () => void) => added.push([t, fn]),
    removeEventListener: (t: string, fn: () => void) => removed.push([t, fn]),
  }
  Object.defineProperty(window, 'visualViewport', { configurable: true, value: vv })
  try {
    const r = renderApp(`${URL_BASE}&thread=class`)
    const el = await screen.findByTestId('class-phone-thread')
    vv.height = 300
    vv.scale = 2
    act(() => added.forEach(([, fn]) => fn()))
    expect(el.style.height).toBe('')
    r.unmount()
    for (const a of added) expect(removed).toContainEqual(a)
  } finally {
    Object.defineProperty(window, 'visualViewport', { configurable: true, value: undefined })
  }
})
