import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { ChatMessage, ClassChat, DmSummary } from '../app/chat-api'
import type { Account } from '../auth/session'
import { events } from '../realtime/registry'
import { PROFESSOR, apiError, fakeApi, inZone, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { MemberDetails } from '../workspace/member-details-api'
import { stubDesktopViewport } from '../test/viewport'

// The columns of the Discussion are the desktop layout; the phone flow has its own tests (DiscussionPhone.test.tsx).
stubDesktopViewport()

// DM screens (M8-T02b): the professor's "Messages privés" (switch, list,
// "Plus", live refetch, the conversation), "Écrire" on the student's page,
// the student's "Écrire à l'enseignant" (hidden while off, live), and the
// read-only states.

const PROF: Account = { ...PROFESSOR, id: 'p1', active_org_id: 'org-a' }
const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina Alaoui', active_org_id: 'org-a', email_verified: true }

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
  chat_class_enabled: false,
  chat_dm_enabled: false,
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

const dmRow = (n: number, over: Partial<DmSummary> = {}): DmSummary => ({
  channel_id: `dm${n}`,
  member_id: `m${n}`,
  name: `Étudiant ${n}`,
  last_message_id: `l${String(n).padStart(3, '0')}`,
  last_message_at: '2026-11-16T10:00:00Z',
  ...over,
})

const msg = (id: string, channel: string, over: Partial<ChatMessage> = {}): ChatMessage => ({
  id,
  channel_id: channel,
  sender: { id: 's1', name: 'Amina Alaoui', role: 'student' },
  mine: false,
  body: `Texte ${id}`,
  file: null,
  created_at: '2026-11-16T10:00:00Z',
  deleted: null,
  ...over,
})

/** A channel's messages (ascending) served as the API pages them. */
function pages(messages: ChatMessage[]) {
  return (url: URL) => {
    const after = url.searchParams.get('after')
    const before = url.searchParams.get('before')
    if (after) return json(200, { messages: messages.filter((m) => m.id > after), more: false })
    return json(200, { messages: messages.filter((m) => !before || m.id < before).reverse(), more: false })
  }
}

type Routes = NonNullable<NonNullable<Parameters<typeof fakeApi>[0]>['routes']>

const profChat = (over: Partial<ClassChat> = {}): ClassChat => ({ class_enabled: false, dm_enabled: true, read_only: '', channels: [], ...over })

/**
 * The professor's side: `dms` is the whole list newest first (served by
 * pages of `limit`, keyset on last_message_id descending).
 */
function professor({ chat = profChat(), dms = [] as DmSummary[], account = PROF, limit = 50, messages = {} as Record<string, ChatMessage[]>, extra = {} as Routes } = {}) {
  const st = { chat, dms, messages }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k1': () => json(200, { class: { ...CLASS, chat_dm_enabled: st.chat.dm_enabled } }),
      'GET /app/classes/k1/chat': () => json(200, { chat: st.chat }),
      'GET /app/classes/k1/chat/dms': (_i, url) => {
        const before = url.searchParams.get('before')
        const rest = st.dms.filter((d) => !before || d.last_message_id < before)
        return json(200, { dms: rest.slice(0, limit), more: rest.length > limit })
      },
      'PUT /app/classes/k1/chat-settings': (init) => {
        const b = JSON.parse(String(init!.body)) as { dm_enabled?: boolean }
        st.chat = { ...st.chat, dm_enabled: b.dm_enabled ?? st.chat.dm_enabled }
        return json(200, { chat: st.chat })
      },
      'GET /app/chat/channels/*/messages': (_i, url) => pages(st.messages[url.pathname.split('/')[4]!] ?? [])(url),
      ...extra,
    },
  })
  return { ...api, st }
}

test('the professor turns the private messages on; the list is empty; every element has a testid', async () => {
  const { calls } = professor({ chat: profChat({ dm_enabled: false }) })
  const { container } = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  const sw = await screen.findByTestId('class-dm-switch')
  expect(sw).toHaveAttribute('role', 'switch')
  expect(sw).not.toBeChecked()
  expect(screen.getByTestId('class-dm-title')).toHaveTextContent('Messages privés')
  expect(await screen.findByTestId('class-dm-empty')).toHaveTextContent('Aucun message privé')
  expect(screen.getByTestId('class-dm-off')).toHaveTextContent('les étudiants ne peuvent plus vous écrire')
  fireEvent.click(sw)
  await waitFor(() => expect(calls('PUT /app/classes/k1/chat-settings')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k1/chat-settings')[0]![1]!.body))).toEqual({ dm_enabled: true })
  expect(await screen.findByText('Messages privés activés.')).toBeInTheDocument()
  expect(screen.getByTestId('class-dm-switch')).toBeChecked()
  expect(screen.queryByTestId('class-dm-off')).not.toBeInTheDocument()
  // The class channel's switch is untouched.
  expect(screen.getByTestId('class-chat-switch')).not.toBeChecked()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the list: names with initials, the time in the org zone, "Plus" for older ones; a row opens its conversation', async () => {
  const api = professor({
    limit: 2,
    dms: [dmRow(3, { name: 'Youssef Benali', last_message_at: '2026-11-16T09:05:00Z' }), dmRow(2), dmRow(1)],
    messages: { dm3: [msg('a1', 'dm3', { sender: { id: 's3', name: 'Youssef Benali', role: 'student' }, body: 'Bonjour madame' })] },
  })
  const { calls } = inZone(api, 'Pacific/Honolulu')
  const { container } = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  const row = await screen.findByTestId('class-dm-row-m3')
  expect(within(row).getByTestId('class-dm-row-m3-name')).toHaveTextContent('Youssef Benali')
  expect(within(row).getByTestId('class-dm-row-m3-avatar')).toHaveTextContent('YB')
  // 09:05 UTC is 23:05 on the 15th in Honolulu (UTC−10).
  expect(within(row).getByTestId('class-dm-row-m3-time')).toHaveAttribute('title', '15 nov. 2026, 23:05')
  expect(screen.queryByTestId('class-dm-row-m1')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('class-dm-more'))
  expect(await screen.findByTestId('class-dm-row-m1')).toBeInTheDocument()
  expect(calls('GET /app/classes/k1/chat/dms').map(([u]) => new URL(String(u), 'http://x').searchParams.get('before'))).toEqual([null, 'l002'])
  expect(screen.queryByTestId('class-dm-more')).not.toBeInTheDocument()

  fireEvent.click(screen.getByTestId('class-dm-row-m3-open'))
  expect(await screen.findByTestId('class-dm-conversation-m-a1-body')).toHaveTextContent('Bonjour madame')
  expect(screen.getByTestId('class-dm-open-title')).toHaveTextContent('Youssef Benali')
  expect(screen.getByTestId('class-dm-conversation-list')).toHaveAccessibleName('Conversation avec Youssef Benali')
  expect(screen.getByTestId('class-dm-row-m3-open')).toHaveAttribute('aria-current', 'true')
  expect(screen.getByTestId('class-dm-conversation-composer-input')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('live: a DM event on the user topic reads the first page again and appends to the open DM', async () => {
  const { st, calls } = professor({ dms: [dmRow(1)], messages: { dm1: [msg('a1', 'dm1')] } })
  const r = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('class-dm-row-m1-open'))
  await screen.findByTestId('class-dm-conversation-m-a1')
  // A new student writes: a DM the list did not hold.
  st.dms = [dmRow(2, { name: 'Sara Idrissi' }), dmRow(1)]
  act(() => events.apply({ type: 'chat.message', topic: 'user:p1', seq: 1, ts: '', data: { channel: 'dm2', id: 'b1' } }, r.app.queryClient))
  expect(await screen.findByTestId('class-dm-row-m2')).toHaveTextContent('Sara Idrissi')
  const ids = () => screen.getAllByTestId(/^class-dm-row-m\d$/).map((e) => e.dataset.testid)
  expect(ids()).toEqual(['class-dm-row-m2', 'class-dm-row-m1'])
  // The open DM gets a message: read with after=, the DM moves to the top.
  st.messages.dm1 = [msg('a1', 'dm1'), msg('a2', 'dm1', { body: 'Une question' })]
  st.dms = [dmRow(1, { last_message_id: 'l900' }), dmRow(2, { name: 'Sara Idrissi' })]
  const before = calls('GET /app/classes/k1/chat/dms').length
  act(() => events.apply({ type: 'chat.message', topic: 'user:p1', seq: 2, ts: '', data: { channel: 'dm1', id: 'a2' } }, r.app.queryClient))
  expect(await screen.findByTestId('class-dm-conversation-m-a2-body')).toHaveTextContent('Une question')
  await waitFor(() => expect(ids()).toEqual(['class-dm-row-m1', 'class-dm-row-m2']))
  expect(calls('GET /app/classes/k1/chat/dms').length).toBe(before + 1)
  // A class channel's event does not touch the DM list.
  act(() => events.apply({ type: 'chat.message', topic: 'class:k1', seq: 1, ts: '', data: { channel: 'ch1', id: 'c1' } }, r.app.queryClient))
  await new Promise((res) => setTimeout(res, 20))
  expect(calls('GET /app/classes/k1/chat/dms').length).toBe(before + 1)
})

test('off: the list stays readable with a notice; an open DM has no composer', async () => {
  professor({ chat: profChat({ dm_enabled: false }), dms: [dmRow(1)], messages: { dm1: [msg('a1', 'dm1')] } })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('class-dm-row-m1-open'))
  await screen.findByTestId('class-dm-conversation-m-a1')
  expect(screen.getByTestId('class-dm-off')).toBeInTheDocument()
  expect(screen.queryByTestId('class-dm-conversation-composer')).not.toBeInTheDocument()
  expect(screen.getByTestId('class-dm-conversation-notice')).toHaveTextContent('l’étudiant ne voit plus cette conversation')
})

test.each([
  ['an impersonation', { account: { ...PROF, impersonator_id: 'admin-1' } }, 'Consultation'],
  ['an archived class', { chat: profChat({ read_only: 'class_archived' }) }, 'Classe archivée'],
])('the professor in %s: the DM switch is disabled, the DM read without a composer', async (_n, opts, notice) => {
  professor({ ...opts, dms: [dmRow(1)], messages: { dm1: [msg('a1', 'dm1')] } })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  expect(await screen.findByTestId('class-dm-switch')).toBeDisabled()
  fireEvent.click(await screen.findByTestId('class-dm-row-m1-open'))
  await screen.findByTestId('class-dm-conversation-m-a1')
  expect(screen.queryByTestId('class-dm-conversation-composer')).not.toBeInTheDocument()
  expect(screen.getByTestId('class-dm-conversation-notice')).toHaveTextContent(notice)
})

// The professor's page for one student (M1-T20): "Écrire".
const D: MemberDetails = {
  member: {
    member_id: 'm1', name: 'Amina Benali', email: 'amina@etu.test', status: 'active', joined_at: '2026-01-10T10:00:00Z',
    institutional_id: null, institutional_id_confirmed: false, institutional_email: null, roster_matched: false, groups: [],
  },
  attendance: { rate: 0, groups: [], records: [] },
  participation: { plus: 0, minus: 0, net: 0 },
  note: null,
}

function detailsPage({ chat = profChat(), account = PROF, extra = {} as Routes } = {}) {
  return fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k1/members/m1': () => json(200, D),
      'GET /app/classes/k1/members/m1/grades': () => json(200, { listed: false, rules: { scale: 20, pass_mark: 10 }, categories: [], columns: [], final: null, final_rounded: null, passed: null, quizzes: [] }),
      'GET /app/classes/k1/participation': () => json(200, { marks: [], next: '' }),
      'GET /app/classes/k1/members/m1/progress': () => json(200, { released: 0, done: 0, items: [] }),
      'GET /app/classes/k1/members/m1/justifications': () => json(200, { records: [] }),
      'GET /app/classes/k1/chat': () => json(200, { chat }),
      'POST /app/classes/k1/chat/dms': () => json(201, { channel: { id: 'dm1', kind: 'dm', enabled: true, can_send: true, member_id: 'm1' } }),
      'GET /app/chat/channels/dm1/messages': () => json(200, { messages: [msg('a1', 'dm1', { body: 'Déjà écrit' })], more: false }),
      ...extra,
    },
  })
}

test('"Écrire" on the student page opens the DM with that member and shows the conversation', async () => {
  const { calls } = detailsPage()
  const { container } = renderApp('/workspace/org-a/classes/k1/students/m1')
  fireEvent.click(await screen.findByTestId('student-details-write'))
  await waitFor(() => expect(calls('POST /app/classes/k1/chat/dms')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k1/chat/dms')[0]![1]!.body))).toEqual({ member_id: 'm1' })
  expect(await screen.findByTestId('student-details-dm-conversation-m-a1-body')).toHaveTextContent('Déjà écrit')
  expect(screen.getByTestId('student-details-dm-title')).toHaveTextContent('Conversation avec Amina Benali')
  expect(screen.getByTestId('student-details-dm-conversation-composer-input')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  fireEvent.click(screen.getByTestId('student-details-dm-close'))
  expect(screen.queryByTestId('student-details-dm')).not.toBeInTheDocument()
})

test.each([
  ['the DMs are off', { chat: profChat({ dm_enabled: false }) }],
  ['an impersonation', { account: { ...PROF, impersonator_id: 'admin-1' } }],
  ['a read-only class', { chat: profChat({ read_only: 'class_archived' }) }],
])('no "Écrire" when %s', async (_n, opts) => {
  detailsPage(opts)
  renderApp('/workspace/org-a/classes/k1/students/m1')
  await screen.findByTestId('student-details-header')
  await new Promise((res) => setTimeout(res, 20))
  expect(screen.queryByTestId('student-details-write')).not.toBeInTheDocument()
})

// The student's side.
const studentChat = (over: Partial<ClassChat> = {}): ClassChat => ({ class_enabled: false, dm_enabled: true, read_only: '', channels: [], ...over })
const DM = { id: 'dm1', kind: 'dm' as const, enabled: true, can_send: true, member_id: 'm1' }

function student({ chat = studentChat(), account = STUDENT, messages = [] as ChatMessage[], extra = {} as Routes } = {}) {
  const st = { chat, messages }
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
      'POST /app/classes/k1/chat/dms': () => {
        st.chat = { ...st.chat, channels: [...st.chat.channels, DM] }
        return json(201, { channel: DM })
      },
      'GET /app/chat/channels/dm1/messages': (_i, url) => pages(st.messages)(url),
      ...extra,
    },
  })
  return { ...api, st }
}

test('the student writes to the teacher: the DM is made on the first open, then the conversation', async () => {
  const { calls } = student()
  const { container } = renderApp('/home/classes/k1?tab=discussion')
  const open = await screen.findByTestId('student-dm-open')
  expect(open).toHaveTextContent('Écrire à l’enseignant')
  expect(screen.queryByTestId('student-dm-conversation')).not.toBeInTheDocument()
  fireEvent.click(open)
  await waitFor(() => expect(calls('POST /app/classes/k1/chat/dms')).toHaveLength(1))
  expect(calls('POST /app/classes/k1/chat/dms')[0]![1]!.body).toBeUndefined()
  expect(await screen.findByTestId('student-dm-conversation-empty')).toBeInTheDocument()
  expect(screen.getByTestId('student-dm-conversation-composer-input')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  // Hidden and shown again: the DM is known now, no second open.
  fireEvent.click(screen.getByTestId('student-dm-hide'))
  fireEvent.click(await screen.findByTestId('student-dm-open'))
  await screen.findByTestId('student-dm-conversation-empty')
  expect(calls('POST /app/classes/k1/chat/dms')).toHaveLength(1)
})

test('an existing DM opens from the list without a request; a professor message arrives live', async () => {
  const { st, calls } = student({ chat: studentChat({ channels: [DM] }), messages: [msg('a1', 'dm1', { mine: true })] })
  const r = renderApp('/home/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('student-dm-open'))
  await screen.findByTestId('student-dm-conversation-m-a1')
  expect(calls('POST /app/classes/k1/chat/dms')).toHaveLength(0)
  st.messages = [...st.messages, msg('a2', 'dm1', { sender: { id: 'p1', name: 'Nadia Prof', role: 'professor' }, body: 'Réponse' })]
  act(() => events.apply({ type: 'chat.message', topic: 'user:s1', seq: 1, ts: '', data: { channel: 'dm1', id: 'a2' } }, r.app.queryClient))
  expect(await screen.findByTestId('student-dm-conversation-m-a2-body')).toHaveTextContent('Réponse')
  expect(screen.getByTestId('student-dm-conversation-m-a2-professor')).toBeInTheDocument()
})

test('a DM the professor opened first: its event reads the student’s list again', async () => {
  const { st, calls } = student()
  const r = renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-dm-open')
  const before = calls('GET /app/classes/k1/chat').length
  st.chat = studentChat({ channels: [DM] })
  act(() => events.apply({ type: 'chat.message', topic: 'user:s1', seq: 1, ts: '', data: { channel: 'dm1', id: 'a1' } }, r.app.queryClient))
  await waitFor(() => expect(calls('GET /app/classes/k1/chat').length).toBe(before + 1))
  // Known now: the next event does not read the list again.
  act(() => events.apply({ type: 'chat.message', topic: 'user:s1', seq: 2, ts: '', data: { channel: 'dm1', id: 'a2' } }, r.app.queryClient))
  await new Promise((res) => setTimeout(res, 20))
  expect(calls('GET /app/classes/k1/chat').length).toBe(before + 1)
})

test('the student: hidden while off, shown and hidden live by chat.settings', async () => {
  const { st } = student({ chat: studentChat({ dm_enabled: false }) })
  const r = renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-announcements')
  expect(screen.queryByTestId('student-dm')).not.toBeInTheDocument()
  st.chat = studentChat()
  act(() => events.apply({ type: 'chat.settings', topic: 'class:k1', seq: 1, ts: '', data: { class: 'k1' } }, r.app.queryClient))
  expect(await screen.findByTestId('student-dm-open')).toBeInTheDocument()
  st.chat = studentChat({ dm_enabled: false })
  act(() => events.apply({ type: 'chat.settings', topic: 'class:k1', seq: 2, ts: '', data: { class: 'k1' } }, r.app.queryClient))
  await waitFor(() => expect(screen.queryByTestId('student-dm')).not.toBeInTheDocument())
})

test('the student under impersonation: no DM is opened; an existing one is read without a composer', async () => {
  student({ account: { ...STUDENT, impersonator_id: 'admin-1' } })
  const first = renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-announcements')
  expect(screen.queryByTestId('student-dm')).not.toBeInTheDocument()
  first.unmount()

  student({ account: { ...STUDENT, impersonator_id: 'admin-1' }, chat: studentChat({ channels: [{ ...DM, can_send: false }] }), messages: [msg('a1', 'dm1', { mine: true })] })
  renderApp('/home/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('student-dm-open'))
  await screen.findByTestId('student-dm-conversation-m-a1')
  expect(screen.queryByTestId('student-dm-conversation-composer')).not.toBeInTheDocument()
  expect(screen.getByTestId('student-dm-conversation-notice')).toHaveTextContent('Consultation')
})

test('the student’s DM card in Arabic, right to left', async () => {
  student({ chat: studentChat({ channels: [DM] }) })
  const { container } = renderApp('/home/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('student-dm-open'))
  await screen.findByTestId('student-dm-conversation-empty')
  fireEvent.click(await screen.findByTestId('student-class-shell-topbar-language'))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
  try {
    // The switch resets the queries (NAMES.md decision 6): the screen reloads before it reads.
    expect(await screen.findByTestId('student-dm-title')).toHaveTextContent('رسالة خاصة')
    // (The "hide" button needs the conversation row, which this fake server only knows from the open call the reset dropped.)
    expectEveryElementHasTestId(container)
  } finally {
    fireEvent.click(screen.getByTestId('student-class-shell-topbar-language'))
    await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'ltr'))
  }
})

test('a failed DM send survives switching rows and an off-screen chat.deleted', async () => {
  professor({
    dms: [dmRow(2), dmRow(1)],
    messages: { dm1: [msg('a1', 'dm1')], dm2: [msg('b1', 'dm2')] },
    extra: { 'POST /app/chat/channels/dm1/messages': () => apiError(500, 'internal') },
  })
  const r = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('class-dm-row-m1-open'))
  await screen.findByTestId('class-dm-conversation-m-a1')
  fireEvent.change(screen.getByTestId('class-dm-conversation-composer-input'), { target: { value: 'Pas parti' } })
  fireEvent.keyDown(screen.getByTestId('class-dm-conversation-composer-input'), { key: 'Enter' })
  const failed = await screen.findByText('Non envoyé')
  expect(failed).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('class-dm-row-m2-open'))
  await screen.findByTestId('class-dm-conversation-m-b1')
  act(() => events.apply({ type: 'chat.deleted', topic: 'user:p1', seq: 1, ts: '', data: { channel: 'dm1', id: 'a1' } }, r.app.queryClient))
  fireEvent.click(screen.getByTestId('class-dm-row-m1-open'))
  await screen.findByTestId('class-dm-conversation-m-a1')
  expect(screen.getByText('Pas parti')).toBeInTheDocument()
  expect(screen.getByText('Non envoyé')).toBeInTheDocument()
})

test('a selected DM that leaves the list is no longer shown', async () => {
  const { st } = professor({ dms: [dmRow(2), dmRow(1)], messages: { dm1: [msg('a1', 'dm1')] } })
  const r = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('class-dm-row-m1-open'))
  await screen.findByTestId('class-dm-conversation-m-a1')
  st.dms = [dmRow(2)]
  act(() => events.apply({ type: 'chat.message', topic: 'user:p1', seq: 1, ts: '', data: { channel: 'dm2', id: 'b9' } }, r.app.queryClient))
  await waitFor(() => expect(screen.queryByTestId('class-dm-row-m1')).not.toBeInTheDocument())
  expect(screen.queryByTestId('class-dm-conversation')).not.toBeInTheDocument()
})

test('the student’s open refused 403 chat_disabled: the list is read again and the card goes', async () => {
  const { st, calls } = student({
    extra: {
      'POST /app/classes/k1/chat/dms': () => {
        st.chat = studentChat({ dm_enabled: false })
        return apiError(403, 'chat_disabled')
      },
    },
  })
  renderApp('/home/classes/k1?tab=discussion')
  const open = await screen.findByTestId('student-dm-open')
  const before = calls('GET /app/classes/k1/chat').length
  fireEvent.click(open)
  await waitFor(() => expect(screen.queryByTestId('student-dm')).not.toBeInTheDocument())
  expect(calls('GET /app/classes/k1/chat').length).toBe(before + 1)
  expect(calls('POST /app/classes/k1/chat/dms')).toHaveLength(1)
})

test('the student’s open refused for another reason shows the error and keeps the card', async () => {
  student({ extra: { 'POST /app/classes/k1/chat/dms': () => apiError(429, 'rate_limited', { 'Retry-After': '7' }) } })
  renderApp('/home/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('student-dm-open'))
  expect(await screen.findByTestId('student-dm-error')).toHaveTextContent('7 s')
  expect(screen.getByTestId('student-dm-open')).toBeInTheDocument()
})

test('"Écrire" refused 404 (the member left): the student page is read again and the action goes', async () => {
  const state = { status: 'active' }
  const { calls } = detailsPage({
    extra: {
      'GET /app/classes/k1/members/m1': () => json(200, { ...D, member: { ...D.member, status: state.status } }),
      'POST /app/classes/k1/chat/dms': () => {
        state.status = 'removed'
        return apiError(404, 'not_found')
      },
    },
  })
  renderApp('/workspace/org-a/classes/k1/students/m1')
  fireEvent.click(await screen.findByTestId('student-details-write'))
  await waitFor(() => expect(screen.queryByTestId('student-details-write')).not.toBeInTheDocument())
  expect(calls('GET /app/classes/k1/members/m1').length).toBe(2)
  expect(screen.queryByTestId('student-details-dm')).not.toBeInTheDocument()
})

test('"Écrire" refused 409 class_read_only: the chat settings are read again and the action goes', async () => {
  const state = { chat: profChat() }
  const { calls } = detailsPage({
    extra: {
      'GET /app/classes/k1/chat': () => json(200, { chat: state.chat }),
      'POST /app/classes/k1/chat/dms': () => {
        state.chat = profChat({ read_only: 'class_archived' })
        return apiError(409, 'class_read_only')
      },
    },
  })
  renderApp('/workspace/org-a/classes/k1/students/m1')
  fireEvent.click(await screen.findByTestId('student-details-write'))
  await waitFor(() => expect(screen.queryByTestId('student-details-write')).not.toBeInTheDocument())
  expect(calls('GET /app/classes/k1/chat').length).toBe(2)
  expect(screen.queryByTestId('student-details-dm')).not.toBeInTheDocument()
})
