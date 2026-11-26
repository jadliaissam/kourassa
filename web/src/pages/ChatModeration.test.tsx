import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { ChatMessage, ChatReport, ClassChat } from '../app/chat-api'
import type { Account } from '../auth/session'
import { events } from '../realtime/registry'
import { PROFESSOR, apiError, fakeApi, inZone, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

// The columns of the Discussion are the desktop layout; the phone flow has its own tests (DiscussionPhone.test.tsx).
stubDesktopViewport()

// Moderation screens (M8-T04b): the owner's delete of another's message
// (confirm, tombstone "par l'enseignant"), the mute from a message's author,
// "Signalements" (open/handled, "Plus", handled, the jump to the message),
// the student's muted composer (class channel only, told live) and
// "Signaler" (reason counter, already reported); a student sees no owner action.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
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
  archived_at: null as string | null,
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

/** A channel's server side: messages ascending; pages as the API cuts them. */
function channel(initial: ChatMessage[]) {
  const state = { messages: initial }
  const page = (url: URL) => {
    const before = url.searchParams.get('before')
    const after = url.searchParams.get('after')
    const limit = Number(url.searchParams.get('limit') ?? 50)
    if (after) {
      const rest = state.messages.filter((m) => m.id > after)
      return json(200, { messages: rest.slice(0, limit), more: rest.length > limit })
    }
    const below = state.messages.filter((m) => !before || m.id < before).reverse()
    return json(200, { messages: below.slice(0, limit), more: below.length > limit })
  }
  return { state, page }
}

const report = (id: string, message: ChatMessage, over: Partial<ChatReport> = {}): ChatReport => ({
  id,
  message,
  reporter: { id: 'acc-a', name: 'Amina Alaoui' },
  reason: null,
  created_at: '2026-11-16T10:30:00Z',
  handled_at: null,
  ...over,
})

function professor({ messages = [] as ChatMessage[], reports = [] as ChatReport[], archived = false, account = PROF, dmMessages = [] as ChatMessage[] } = {}) {
  const ch = channel(messages)
  const dm = channel(dmMessages)
  const chat: ClassChat = {
    class_enabled: true,
    dm_enabled: dmMessages.length > 0,
    read_only: archived ? 'class_archived' : '',
    channels: [{ id: CH, kind: 'class', enabled: true, can_send: !archived && !account.impersonator_id }],
  }
  const st = { reports, muted: null as string | null, failOlder: false }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k1': () => json(200, { class: { ...CLASS, archived_at: archived ? '2026-11-01T00:00:00Z' : null } }),
      'GET /app/classes/k1/chat': () => json(200, { chat }),
      'GET /app/classes/k1/chat/dms': () =>
        json(200, {
          dms: dmMessages.length ? [{ channel_id: DM, member_id: 'mem-y', name: 'Youssef Benali', last_message_id: dmMessages.at(-1)!.id, last_message_at: '2026-11-16T10:00:00Z' }] : [],
          more: false,
        }),
      'GET /app/chat/channels/dm1/messages': (_init, url) => dm.page(url),
      'GET /app/classes/k1/members': () =>
        json(200, {
          members: [
            { id: 'mem-y', account_id: 'acc-y', display_name: 'Youssef Benali', email: 'y@etu.test', status: 'active', joined_at: '', groups: [], chat_muted_at: st.muted },
          ],
          next: '',
        }),
      'PUT /app/classes/k1/members/mem-y/chat-mute': (init) => {
        const { muted } = JSON.parse(String(init!.body)) as { muted: boolean }
        st.muted = muted ? '2026-11-18T10:00:00Z' : null
        return json(200, { mute: { member_id: 'mem-y', muted, muted_at: st.muted } })
      },
      'DELETE /app/chat/messages/*': (_init, url) => {
        const id = url.pathname.split('/').at(-1)!
        for (const c of [ch, dm]) c.state.messages = c.state.messages.map((m) => (m.id === id ? { ...m, body: '', deleted: { at: '', by: m.mine ? 'author' : 'professor' } } : m))
        return new Response(null, { status: 204 })
      },
      'GET /app/classes/k1/chat/reports': (_init, url) => {
        const status = url.searchParams.get('status')
        const before = url.searchParams.get('before')
        const limit = Number(url.searchParams.get('limit'))
        const rows = st.reports.filter((r) => (status === 'handled') === (r.handled_at !== null) && (!before || r.id < before))
        return json(200, { reports: rows.slice(0, limit), more: rows.length > limit, counts: { open: st.reports.filter((r) => r.handled_at === null).length, handled: st.reports.filter((r) => r.handled_at !== null).length } })
      },
      'GET /app/classes/k1/chat/reports/*': (_init, url) => {
        const r = st.reports.find((x) => x.id === url.pathname.split('/').at(-1))
        if (!r) return apiError(404, 'not_found')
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
      'PUT /app/classes/k1/chat/reports/*/handled': (_init, url) => {
        const id = url.pathname.split('/').at(-2)!
        st.reports = st.reports.map((r) => (r.id === id ? { ...r, handled_at: '2026-11-18T11:00:00Z' } : r))
        return json(200, { report: { id, handled_at: '2026-11-18T11:00:00Z' } })
      },
      'GET /app/chat/channels/ch1/messages': (_init, url) => (st.failOlder && url.searchParams.get('before') ? apiError(500, 'internal') : ch.page(url)),
    },
  })
  return { ...api, ch, st }
}

function student({ chat, messages = [] as ChatMessage[], account = STUDENT, reportAnswer = () => json(201, { report: { id: 'r1', created_at: '' } }) }: { chat: ClassChat; messages?: ChatMessage[]; account?: Account; reportAnswer?: () => Response }) {
  const ch = channel(messages)
  const st = { chat }
  const api = fakeApi({
    account,
    routes: {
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
      'GET /app/classes/k1/chat': () => json(200, { chat: st.chat }),
      'GET /app/chat/channels/ch1/messages': (_init, url) => ch.page(url),
      'GET /app/chat/channels/dm1/messages': () => json(200, { messages: [], more: false }),
      'POST /app/chat/messages/*/report': () => reportAnswer(),
      'GET /app/classes/k1/chat/search': () =>
        json(200, {
          query: 'texte',
          scope: 'all',
          totals: { all: 1, messages: 1, people: 0, files: 0, capped: false },
          channels: [{ id: CH, kind: 'class', matches: 1, partial: false, searched_from: '2026-09-01T00:00:00Z' }],
          messages: {
            hits: [{ id: 'm01', channel_id: CH, channel_kind: 'class', sender: { id: 'acc-y', name: 'Youssef Benali', role: 'student' }, mine: false, created_at: '2026-11-16T10:00:00Z', excerpt: { text: 'Texte m01', cut_start: false, cut_end: false, matches: [{ start: 0, end: 5 }] }, file: null }],
            more: false,
            next_cursor: '',
          },
          files: { hits: [], more: false, next_cursor: '' },
          people: [],
        }),
      'GET /app/chat/channels/ch1/around/*': () => json(200, { messages: [msg('m01')], more: false, more_after: false, target: 'm01' }),
    },
  })
  return { ...api, ch, st }
}

const on = (over: Partial<ClassChat> = {}): ClassChat => ({
  class_enabled: true,
  dm_enabled: true,
  read_only: '',
  muted: false,
  channels: [
    { id: CH, kind: 'class', enabled: true, can_send: true },
    { id: DM, kind: 'dm', enabled: true, can_send: true, member_id: 'm1' },
  ],
  ...over,
})
const muted = (): ClassChat =>
  on({
    muted: true,
    channels: [
      { id: CH, kind: 'class', enabled: true, can_send: false },
      { id: DM, kind: 'dm', enabled: true, can_send: true, member_id: 'm1' },
    ],
  })

test('the owner deletes a student’s message after a confirmation: the tombstone says "par l’enseignant"; every element has a testid', async () => {
  const { calls } = professor({ messages: [msg('m01'), msg('m02', { mine: true, sender: { id: 'p1', name: 'Nadia Prof', role: 'professor' } })] })
  const { container } = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  const P = 'class-chat-conversation-m-m01'
  await screen.findByTestId(`${P}-body`)
  // Own message: the trash; another's: the actions menu.
  expect(screen.getByTestId('class-chat-conversation-m-m02-delete')).toBeInTheDocument()
  expect(screen.queryByTestId('class-chat-conversation-m-m02-actions')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId(`${P}-actions`))
  expect(screen.getByTestId(`${P}-actions-menu`)).toHaveAttribute('role', 'menu')
  fireEvent.click(screen.getByTestId(`${P}-actions-delete`))
  expect(screen.getByTestId('class-chat-conversation-delete-title')).toHaveTextContent('Supprimer ce message ?')
  expect(screen.getByTestId('class-chat-conversation-delete-text')).toHaveTextContent('Le message de Youssef Benali sera remplacé par « Message supprimé par l’enseignant »')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('class-chat-conversation-delete-confirm'))
  expect(await screen.findByTestId(`${P}-tombstone`)).toHaveTextContent('Message supprimé par l’enseignant')
  expect(calls('DELETE /app/chat/messages/m01')).toHaveLength(1)
  expect(screen.queryByTestId(`${P}-actions`)).not.toBeInTheDocument()
})

test('the owner mutes and unmutes a student from her message (the class channel)', async () => {
  const { calls } = professor({ messages: [msg('m01'), msg('m02', { sender: { id: 'acc-gone', name: 'Ancien', role: 'student' } })] })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  const P = 'class-chat-conversation-m-m01'
  await screen.findByTestId(`${P}-body`)
  await waitFor(() => expect(calls('GET /app/classes/k1/members').length).toBeGreaterThan(0))
  fireEvent.click(screen.getByTestId(`${P}-actions`))
  expect(await screen.findByTestId(`${P}-actions-mute`)).toHaveTextContent('Empêcher Youssef Benali d’écrire dans la discussion')
  fireEvent.click(screen.getByTestId(`${P}-actions-mute`))
  await waitFor(() => expect(calls('PUT /app/classes/k1/members/mem-y/chat-mute')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k1/members/mem-y/chat-mute')[0]![1]!.body))).toEqual({ muted: true })
  expect(await screen.findByText('Youssef Benali ne peut plus écrire dans la discussion de la classe.')).toBeInTheDocument()
  // The members list is read again: the menu now unmutes.
  await waitFor(() => expect(calls('GET /app/classes/k1/members').length).toBeGreaterThan(1))
  fireEvent.click(screen.getByTestId(`${P}-actions`))
  expect(await screen.findByTestId(`${P}-actions-mute`)).toHaveTextContent('Autoriser Youssef Benali à écrire de nouveau')
  fireEvent.click(screen.getByTestId(`${P}-actions-mute`))
  await waitFor(() => expect(calls('PUT /app/classes/k1/members/mem-y/chat-mute')).toHaveLength(2))
  // An author who is not an active member: delete only.
  fireEvent.click(screen.getByTestId('class-chat-conversation-m-m02-actions'))
  expect(screen.getByTestId('class-chat-conversation-m-m02-actions-delete')).toBeInTheDocument()
  expect(screen.queryByTestId('class-chat-conversation-m-m02-actions-mute')).not.toBeInTheDocument()
})

test('an archived class: no moderation action in the thread; the reports read and their decisions are off', async () => {
  professor({ messages: [msg('m01')], reports: [report('r1', msg('m01'))], archived: true })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId('class-chat-conversation-m-m01-body')
  expect(screen.queryByTestId('class-chat-conversation-m-m01-actions')).not.toBeInTheDocument()
  fireEvent.click(await screen.findByTestId('class-discussion-reports-examine'))
  expect(await screen.findByTestId('class-reports-row-r1-body')).toBeInTheDocument()
  expect(await screen.findByTestId('class-report-review-readonly')).toBeInTheDocument()
  expect(screen.getByTestId('class-report-review-apply')).toBeDisabled()
})

test('"Signalements": the message or its tombstone, the date in the org’s zone, "Plus", dismissed from the review', async () => {
  const many = Array.from({ length: 51 }, (_, i) => report(`r${String(100 - i).padStart(3, '0')}`, msg('m01')))
  const { calls } = inZone(professor({
    messages: [msg('m01'), msg('m02', { body: '', deleted: { at: '', by: 'professor' } })],
    reports: [
      report('r900', msg('m01'), { reason: 'Insultant' }),
      report('r800', msg('m02', { body: '', deleted: { at: '', by: 'professor' } })),
      ...many,
      report('r010', msg('m01'), { handled_at: '2026-11-17T09:00:00Z' }),
    ],
  }), 'Asia/Tokyo')
  const { container } = renderApp('/workspace/org-a/classes/k1?tab=discussion&chat=reports')
  const R = 'class-reports-row-r900'
  expect(await screen.findByTestId(`${R}-body`)).toHaveTextContent('Texte m01')
  expect(screen.getByTestId(`${R}-sender`)).toHaveTextContent('Youssef Benali')
  // The reporter and his note are the owner's review, not the list's.
  expect(await screen.findByTestId('class-report-review-fact-reporters-value')).toHaveTextContent('Amina A.')
  expect(screen.getByTestId('class-report-review-note')).toHaveTextContent('Insultant')
  // In the org's zone (rule 13): 10:00 UTC is 19:00 in Tokyo.
  expect(screen.getByTestId('class-report-review-sub')).toHaveTextContent('19:00')
  expect(screen.getByTestId('class-reports-row-r800-tombstone')).toHaveTextContent('Message supprimé')
  expect(screen.queryByTestId('class-reports-row-r800-body')).not.toBeInTheDocument()
  expect(screen.getByTestId('class-reports-filter-open')).toHaveAttribute('aria-selected', 'true')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // "Plus": the next page by the last row's id.
  fireEvent.click(screen.getByTestId('class-reports-more'))
  expect(await screen.findByTestId('class-reports-row-r050-body')).toHaveTextContent('Texte m01')
  await waitFor(() => expect(calls('GET /app/classes/k1/chat/reports').some(([u]) => new URL(String(u), 'http://x').searchParams.get('before') !== null)).toBe(true))
  expect(screen.queryByTestId('class-reports-more')).not.toBeInTheDocument()

  fireEvent.click(screen.getByTestId('class-report-review-decision-dismiss'))
  fireEvent.click(screen.getByTestId('class-report-review-apply'))
  await waitFor(() => expect(calls('POST /app/classes/k1/chat/reports/r900/decision')).toHaveLength(1))
  await waitFor(() => expect(screen.queryByTestId(R)).not.toBeInTheDocument())
  expect(await screen.findByText('Signalement classé sans suite.')).toBeInTheDocument()

  fireEvent.click(screen.getByTestId('class-reports-filter-handled'))
  expect(await screen.findByTestId(`${R}-handled`)).toHaveTextContent('Traité le')
  expect(screen.getByTestId('class-reports-row-r010-handled')).toBeInTheDocument()
})

test('"Voir dans la conversation" reads older pages until the message is held, then highlights it; a missing one is told', async () => {
  const all = Array.from({ length: 120 }, (_, i) => msg(`m${String(i).padStart(3, '0')}`))
  const { calls } = professor({ messages: all, reports: [report('r2', all[5]!), report('r1', msg('m0001x'))] })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId('class-chat-conversation-m-m119-body')
  expect(screen.queryByTestId('class-chat-conversation-m-m005')).not.toBeInTheDocument()
  fireEvent.click(await screen.findByTestId('class-discussion-reports-examine'))
  fireEvent.click(await screen.findByTestId('class-report-review-jump'))
  await waitFor(() => expect(screen.getByTestId('class-chat-conversation-m-m005')).toHaveAttribute('data-highlighted', 'true'))
  // Two older pages read (50 + 50 + the first).
  expect(calls('GET /app/chat/channels/ch1/messages').filter(([u]) => String(u).includes('before='))).toHaveLength(2)
  await waitFor(() => expect(document.activeElement).toBe(screen.getByTestId('class-chat-conversation-m-m005')))
  expect(screen.queryByTestId('class-chat-focus-missing')).not.toBeInTheDocument()

  fireEvent.click(await screen.findByTestId('class-discussion-reports-examine'))
  fireEvent.click(await screen.findByTestId('class-reports-row-r1-open'))
  fireEvent.click(await screen.findByTestId('class-report-review-jump'))
  expect(await screen.findByTestId('class-chat-focus-missing')).toHaveTextContent('Ce message n’est plus dans la discussion.')
})

test('"Voir dans la conversation" when an older page cannot be read: told it was not reached, not that it is gone', async () => {
  const all = Array.from({ length: 120 }, (_, i) => msg(`m${String(i).padStart(3, '0')}`))
  const { st } = professor({ messages: all, reports: [report('r2', all[5]!)] })
  st.failOlder = true
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId('class-chat-conversation-m-m119-body')
  fireEvent.click(await screen.findByTestId('class-discussion-reports-examine'))
  fireEvent.click(await screen.findByTestId('class-report-review-jump'))
  expect(await screen.findByTestId('class-chat-focus-missing')).toHaveTextContent('Ce message est trop ancien ou n’a pas pu être chargé')
})

test('an impersonation: the owner’s view has no action in the thread and no decision; the student’s no "Signaler"', async () => {
  professor({ messages: [msg('m01')], reports: [report('r1', msg('m01'))], account: { ...PROF, impersonator_id: 'admin-1' } })
  const r = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  // The thread: no action on a student's message.
  await screen.findByTestId('class-chat-conversation-m-m01-body')
  expect(screen.queryByTestId('class-chat-conversation-m-m01-actions')).not.toBeInTheDocument()
  fireEvent.click(await screen.findByTestId('class-discussion-reports-examine'))
  expect(await screen.findByTestId('class-reports-row-r1-body')).toBeInTheDocument()
  expect(await screen.findByTestId('class-report-review-readonly')).toBeInTheDocument()
  expect(screen.getByTestId('class-report-review-apply')).toBeDisabled()
  r.unmount()

  student({ chat: on(), messages: [msg('m01')], account: { ...STUDENT, impersonator_id: 'admin-1' } })
  renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-chat-conversation-m-m01-body')
  expect(screen.queryByTestId('student-chat-conversation-m-m01-report')).not.toBeInTheDocument()
})

test('the bell’s link (?chat=reports) opens the Discussion tab at the reports review', async () => {
  professor({ messages: [msg('m01')], reports: [report('r1', msg('m01'))] })
  renderApp('/workspace/org-a/classes/k1?tab=discussion&chat=reports')
  expect(await screen.findByTestId('class-reports')).toBeInTheDocument()
  expect(await screen.findByTestId('class-report-review-form')).toBeInTheDocument()
  expect(screen.queryByTestId('class-discussion-list')).not.toBeInTheDocument()
})

test('the owner deletes a student’s message in her DM', async () => {
  const { calls } = professor({ messages: [msg('m01')], dmMessages: [msg('d01', { channel_id: DM, body: 'Message privé' })] })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('class-dm-row-mem-y-open'))
  const P = 'class-dm-conversation-m-d01'
  await screen.findByTestId(`${P}-body`)
  fireEvent.click(screen.getByTestId(`${P}-actions`))
  // A DM has no mute.
  expect(screen.queryByTestId(`${P}-actions-mute`)).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId(`${P}-actions-delete`))
  fireEvent.click(screen.getByTestId('class-dm-conversation-delete-confirm'))
  expect(await screen.findByTestId(`${P}-tombstone`)).toHaveTextContent('Message supprimé par l’enseignant')
  expect(calls('DELETE /app/chat/messages/d01')).toHaveLength(1)
})

test('a muted student: the class channel says so in place of the composer, her DM keeps its composer; lifted live by chat.mute', async () => {
  const { st } = student({ chat: muted(), messages: [msg('m01'), msg('m02', { mine: true, sender: { id: 's1', name: 'Amina Alaoui', role: 'student' } })] })
  const r = renderApp('/home/classes/k1?tab=discussion')
  expect(await screen.findByTestId('student-chat-conversation-notice')).toHaveTextContent('Vous ne pouvez plus écrire dans ce canal. Vous pouvez toujours le lire et écrire en privé')
  expect(screen.queryByTestId('student-chat-conversation-composer')).not.toBeInTheDocument()
  // Her own delete stays (the server allows it).
  expect(await screen.findByTestId('student-chat-conversation-m-m02-delete')).toBeInTheDocument()
  // She still reports.
  expect(await screen.findByTestId('student-chat-conversation-m-m01-report')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('student-dm-open'))
  expect(await screen.findByTestId('student-dm-conversation-composer-input')).toBeInTheDocument()

  st.chat = on()
  act(() => events.apply({ type: 'chat.mute', topic: 'user:s1', seq: 1, ts: '', data: { class: 'k1' } }, r.app.queryClient))
  expect(await screen.findByTestId('student-chat-conversation-composer-input')).toBeInTheDocument()
  expect(screen.queryByTestId('student-chat-conversation-notice')).not.toBeInTheDocument()
})

test('a student reports a classmate’s message: optional reason with its counter; not her own, not a tombstone; no owner action', async () => {
  const { calls, fetchMock } = student({
    chat: on(),
    messages: [
      msg('m01'),
      msg('m02', { mine: true, sender: { id: 's1', name: 'Amina Alaoui', role: 'student' } }),
      msg('m03', { body: '', deleted: { at: '', by: 'author' } }),
      msg('m04', { sender: { id: 'p1', name: 'Nadia Prof', role: 'professor' } }),
    ],
  })
  const { container } = renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-chat-conversation-m-m01-body')
  expect(screen.getByTestId('student-chat-conversation-m-m01-report')).toBeInTheDocument()
  expect(screen.getByTestId('student-chat-conversation-m-m04-report')).toBeInTheDocument()
  expect(screen.queryByTestId('student-chat-conversation-m-m02-report')).not.toBeInTheDocument()
  expect(screen.queryByTestId('student-chat-conversation-m-m03-report')).not.toBeInTheDocument()
  // No owner action anywhere.
  expect(screen.getByTestId('student-chat').querySelector('[data-testid^="student-chat-conversation-m-"][data-testid$="-actions"]')).toBeNull()
  expect(screen.queryByTestId('student-chat-conversation-m-m01-delete')).not.toBeInTheDocument()

  fireEvent.click(screen.getByTestId('student-chat-conversation-m-m01-report'))
  const dialog = screen.getByTestId('student-chat-conversation-report')
  expect(within(dialog).getByTestId('student-chat-conversation-report-quote')).toHaveTextContent('Texte m01')
  const reason = within(dialog).getByTestId('student-chat-conversation-report-reason')
  fireEvent.change(reason, { target: { value: 'x'.repeat(301) } })
  expect(screen.getByTestId('student-chat-conversation-report-counter').textContent!.replace(/[^\d/]/g, '')).toBe('301/300')
  expect(screen.getByTestId('student-chat-conversation-report-submit')).toBeDisabled()
  fireEvent.change(reason, { target: { value: '  Propos insultants  ' } })
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('student-chat-conversation-report-submit'))
  await waitFor(() => expect(calls('POST /app/chat/messages/m01/report')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/chat/messages/m01/report')[0]![1]!.body))).toEqual({ reason: 'Propos insultants' })
  expect(await screen.findByText('Message signalé à l’enseignant.')).toBeInTheDocument()
  // Anonymity: the reporter's name lives in the owner's reads only; a student never reads them.
  expect(fetchMock.mock.calls.some(([u]) => /\/chat\/(reports|decisions)/.test(String(u)))).toBe(false)
})

test('a second report of the same message is told plainly (409 already_reported)', async () => {
  student({ chat: on(), messages: [msg('m01')], reportAnswer: () => apiError(409, 'already_reported') })
  renderApp('/home/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('student-chat-conversation-m-m01-report'))
  fireEvent.click(screen.getByTestId('student-chat-conversation-report-submit'))
  expect(await screen.findByTestId('student-chat-conversation-report-error')).toHaveTextContent('Vous avez déjà signalé ce message.')
  expect(screen.getByTestId('student-chat-conversation-report')).toBeVisible()
})

test('a student’s private result is labelled with the professor, never with her own name, and opens her DM card', async () => {
  const api = student({ chat: on(), messages: [msg('m01')] })
  const base = api.fetchMock.getMockImplementation()!
  api.fetchMock.mockImplementation(async (input, init) => {
    const url = new URL(String(input), 'http://localhost')
    if (url.pathname === '/app/classes/k1/chat/search') {
      return json(200, {
        query: 'texte',
        scope: 'all',
        totals: { all: 2, messages: 1, people: 1, files: 0, capped: false },
        // The API names the DM's student: here, herself.
        channels: [{ id: DM, kind: 'dm', member_id: 'm1', member_name: 'Amina Alaoui', matches: 1, partial: false, searched_from: null }],
        messages: {
          hits: [{ id: 'd1', channel_id: DM, channel_kind: 'dm', sender: { id: 'p1', name: 'Nadia Prof', role: 'professor' }, mine: false, created_at: '2026-11-16T10:00:00Z', excerpt: { text: 'Texte privé', cut_start: false, cut_end: false, matches: [{ start: 0, end: 5 }] }, file: null }],
          more: false,
          next_cursor: '',
        },
        files: { hits: [], more: false, next_cursor: '' },
        people: [{ id: 'p1', name: { text: 'Nadia Prof', cut_start: false, cut_end: false, matches: [] }, role: 'professor', dm_channel_id: DM }],
      })
    }
    if (url.pathname === '/app/chat/channels/dm1/around/d1') return json(200, { messages: [msg('d1', { channel_id: DM, body: 'Texte privé' })], more: false, more_after: false, target: 'd1' })
    return base(input, init)
  })
  renderApp('/home/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('student-chat-search-open'))
  fireEvent.change(await screen.findByTestId('discussion-search-input'), { target: { value: 'texte' } })
  expect(await screen.findByTestId('discussion-search-hit-d1-channel')).toHaveTextContent('Privé · Enseignant')
  expect(screen.getByTestId('discussion-search-conversation-dm1-name')).toHaveTextContent('Enseignant')
  expect(document.body.textContent).not.toContain('Amina Alaoui')
  expect(await screen.findByTestId('discussion-search-thread-title')).toHaveTextContent('Enseignant')
  // The thread's button opens her DM card, which shows its conversation.
  fireEvent.click(screen.getByTestId('discussion-search-open'))
  expect(await screen.findByTestId('student-dm-conversation')).toBeInTheDocument()
  expect(screen.queryByTestId('discussion-search')).not.toBeInTheDocument()
})

test('in Arabic the muted notice and the report are translated', async () => {
  student({ chat: muted(), messages: [msg('m01')], account: { ...STUDENT, locale: 'ar', prefs_saved: true } })
  renderApp('/home/classes/k1?tab=discussion')
  expect(await screen.findByTestId('student-chat-conversation-notice')).toHaveTextContent('لم يعد بإمكانك الكتابة في هذه القناة')
  expect(await screen.findByTestId('student-chat-conversation-m-m01-report')).toHaveAttribute('aria-label', 'الإبلاغ عن هذه الرسالة')
})

test('a student searches what she can read in the same panel, in her card', async () => {
  const { calls } = student({ chat: on(), messages: [msg('m01')] })
  renderApp('/home/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('student-chat-search-open'))
  fireEvent.change(await screen.findByTestId('discussion-search-input'), { target: { value: 'texte' } })
  expect(await screen.findByTestId('discussion-search-hit-m01-excerpt-mark-0')).toHaveTextContent('Texte')
  expect(await screen.findByTestId('discussion-search-msg-m01')).toHaveAttribute('data-highlighted', 'true')
  expect(calls('GET /app/classes/k1/chat/search')).toHaveLength(1)
  // The student's thread stays under the panel, hidden while searching; "Annuler" brings it back.
  expect(screen.getByTestId('student-chat-body')).not.toBeVisible()
  fireEvent.click(screen.getByTestId('discussion-search-cancel'))
  expect(await screen.findByTestId('student-chat-conversation-m-m01-body')).toBeVisible()
  expect(screen.queryByTestId('discussion-search')).not.toBeInTheDocument()
})
