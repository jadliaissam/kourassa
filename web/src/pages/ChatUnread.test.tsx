import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, test } from 'vitest'
import type { ChatMessage, ClassChat, DmSummary } from '../app/chat-api'
import { clearTyping } from '../app/chat-live'
import type { Account } from '../auth/session'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { overviewFixture } from '../test/overview'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// Unread, typing, presence screens (M8-T05b): the badges (navigation, the
// Discussion tab, the class channel, each DM, the student's cards; "99+"
// above 99, read as "N messages non lus"), the read mark (a second after the
// newest message is in view, forward only, never hidden or under
// impersonation), chat.read from another tab, the counts after a reconnect,
// the typing frames and line, presence on both sides.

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

const msg = (id: string, over: Partial<ChatMessage> = {}): ChatMessage => ({
  id,
  channel_id: CH,
  sender: { id: 's2', name: 'Youssef Benali', role: 'student' },
  mine: false,
  body: `Texte ${id}`,
  file: null,
  created_at: '2026-11-16T10:00:00Z',
  deleted: null,
  ...over,
})

/** A channel's messages (ascending) served as the API pages them. */
function pages(messages: () => ChatMessage[]) {
  return (url: URL) => {
    const after = url.searchParams.get('after')
    const before = url.searchParams.get('before')
    if (after) return json(200, { messages: messages().filter((m) => m.id > after), more: false })
    return json(200, { messages: messages().filter((m) => !before || m.id < before).reverse(), more: false })
  }
}

const setVisibility = (state: 'visible' | 'hidden') => {
  Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => state })
  document.dispatchEvent(new Event('visibilitychange'))
}

afterEach(() => {
  setVisibility('visible')
  clearTyping()
})

const dm = (over: Partial<DmSummary> = {}): DmSummary => ({
  channel_id: DM,
  member_id: 'mem-y',
  name: 'Youssef Benali',
  last_message_id: 'd01',
  last_message_at: '2026-11-16T10:00:00Z',
  unread: 0,
  ...over,
})

function professor({ account = PROF, unread = 3, dmUnread = 2, total = 5, online = ['mem-y'], messages = [msg('m01'), msg('m02')] } = {}) {
  const st = { unread, dmUnread, total, online, messages }
  const chat = (): ClassChat => ({
    class_enabled: true,
    dm_enabled: true,
    read_only: '',
    channels: [{ id: CH, kind: 'class', enabled: true, can_send: !account.impersonator_id, unread: st.unread }],
  })
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k1': () => json(200, { class: CLASS }),
      // The tab counts (UX2-T02): the Discussion tab's is the overview's unread, the same sum as the navigation's for this class.
      'GET /app/classes/k1/overview': () =>
        json(200, overviewFixture({ counts: { unread: st.total } })),
      'GET /app/classes/k1/chat': () => json(200, { chat: chat() }),
      'GET /app/classes/k1/chat/dms': () => json(200, { dms: [dm({ unread: st.dmUnread })], more: false }),
      'GET /app/classes/k1/chat/presence': () => json(200, { online_member_ids: st.online }),
      'GET /app/chat/unread': () => json(200, { classes: st.total ? [{ class_id: 'k1', unread: st.total }] : [], total: st.total }),
      'GET /app/classes/k1/members': () =>
        json(200, {
          members: [
            { id: 'mem-y', account_id: 's2', display_name: 'Youssef Benali', email: 'y@etu.test', status: 'active', joined_at: '', groups: [], chat_muted_at: null },
            { id: 'mem-a', account_id: 's1', display_name: 'Amina Alaoui', email: 'a@etu.test', status: 'active', joined_at: '', groups: [], chat_muted_at: null },
          ],
          next: '',
        }),
      'GET /app/chat/channels/ch1/messages': (_i, url) => pages(() => st.messages)(url),
      'GET /app/chat/channels/dm1/messages': (_i, url) => pages(() => [msg('d01', { channel_id: DM })])(url),
      'PUT /app/chat/channels/*/read': (init, url) => {
        const { last_read_id } = JSON.parse(String(init!.body)) as { last_read_id: string }
        if (url.pathname.includes(CH)) st.unread = 0
        st.total = st.unread + st.dmUnread
        return json(200, { read: { channel_id: url.pathname.split('/')[4], last_read_id } })
      },
    },
  })
  return { ...api, st }
}

function student({ account = STUDENT, unread = 2, dmUnread = 1, professorOnline = true, messages = [msg('m01'), msg('m02')] } = {}) {
  const st = { unread, dmUnread, messages }
  const chat = (): ClassChat => ({
    class_enabled: true,
    dm_enabled: true,
    read_only: '',
    channels: [
      { id: CH, kind: 'class', enabled: true, can_send: !account.impersonator_id, unread: st.unread },
      { id: DM, kind: 'dm', enabled: true, can_send: !account.impersonator_id, member_id: 'm1', unread: st.dmUnread },
    ],
  })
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
      'GET /app/me/classes/k1/grades': () =>
        json(200, { rules: {}, categories: [], columns: [], final_ready: false, final: null, passed: null, server_time: '' }),
      'GET /app/me/classes/k1/announcements': () => json(200, { announcements: [], next: '' }),
      'GET /app/classes/k1/chat': () => json(200, { chat: chat() }),
      'GET /app/classes/k1/chat/presence': () => json(200, { professor_online: professorOnline }),
      'GET /app/chat/unread': () => {
        const total = st.unread + st.dmUnread
        return json(200, { classes: total ? [{ class_id: 'k1', unread: total }] : [], total })
      },
      'GET /app/chat/channels/ch1/messages': (_i, url) => pages(() => st.messages)(url),
      'GET /app/chat/channels/dm1/messages': (_i, url) => pages(() => [])(url),
      'PUT /app/chat/channels/*/read': (init, url) => {
        const { last_read_id } = JSON.parse(String(init!.body)) as { last_read_id: string }
        if (url.pathname.includes(CH)) st.unread = 0
        return json(200, { read: { channel_id: url.pathname.split('/')[4], last_read_id } })
      },
    },
  })
  return { ...api, st }
}

async function online(r: ReturnType<typeof renderApp>, topics: string[]) {
  await waitFor(() => expect(r.sockets.sockets.length).toBeGreaterThan(0))
  act(() => r.sockets.last.accept(topics))
}

const readBodies = (calls: (key: string) => [unknown, RequestInit?][], channel = CH) =>
  calls(`PUT /app/chat/channels/${channel}/read`).map((c) => (JSON.parse(String(c[1]!.body)) as { last_read_id: string }).last_read_id)

const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

test('the professor: badges on the navigation, the Discussion tab, the class channel and the DM row; who is online; every element has a testid', async () => {
  // Hidden: no read mark meanwhile, the badges stay as served.
  setVisibility('hidden')
  professor({ unread: 3, dmUnread: 120, total: 100 })
  const { container } = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  const nav = await screen.findByTestId('prof-shell-rail-item-classes-badge')
  expect(nav).toHaveTextContent('99+')
  expect(nav).toHaveAttribute('aria-hidden', 'true')
  expect(screen.getByTestId('prof-shell-rail-item-classes')).toHaveAccessibleName('Classes plus de 99 messages non lus')
  expect(await screen.findByTestId('class-tabs-tab-discussion-badge')).toHaveTextContent('99+')
  expect(screen.getByTestId('class-tabs-tab-discussion')).toHaveAccessibleName('Discussion plus de 99 messages non lus')
  expect(await screen.findByTestId('class-chat-unread-count')).toHaveTextContent('3')
  expect(screen.getByTestId('class-chat-unread-label')).toHaveTextContent('3 messages non lus')
  expect(await screen.findByTestId('class-dm-row-mem-y-unread-count')).toHaveTextContent('99+')
  expect(screen.getByTestId('class-dm-row-mem-y-online')).toBeInTheDocument()
  expect(screen.getByTestId('class-dm-row-mem-y-online-label')).toHaveTextContent('En ligne')
  expect(await screen.findByTestId('class-chat-online-member-mem-y-name')).toHaveTextContent('Youssef Benali')
  expect(screen.getByTestId('class-chat-online-count')).toHaveTextContent('1 étudiant en ligne')
  await screen.findByTestId('class-chat-conversation-m-m02')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('no badge when nothing is unread; nobody online is said', async () => {
  setVisibility('hidden')
  professor({ unread: 0, dmUnread: 0, total: 0, online: [] })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  expect(await screen.findByTestId('class-chat-online-count')).toHaveTextContent('Aucun étudiant en ligne')
  await screen.findByTestId('class-dm-row-mem-y')
  expect(screen.queryByTestId('class-chat-unread')).not.toBeInTheDocument()
  expect(screen.queryByTestId('class-dm-row-mem-y-unread')).not.toBeInTheDocument()
  expect(screen.queryByTestId('class-tabs-tab-discussion-badge')).not.toBeInTheDocument()
  expect(screen.queryByTestId('prof-shell-rail-item-classes-badge')).not.toBeInTheDocument()
  expect(screen.queryByTestId('class-dm-row-mem-y-online')).not.toBeInTheDocument()
})

test('the open channel is marked read a second after its newest message is in view, then only forward; its badges clear', async () => {
  const { calls, st } = professor({ unread: 2, dmUnread: 0, total: 2 })
  const r = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await online(r, ['user:00000000-0000-0000-0000-000000000002', 'class:k1'])
  await screen.findByTestId('class-chat-conversation-m-m02')
  expect(screen.getByTestId('class-chat-unread-count')).toHaveTextContent('2')
  await sleep(500)
  expect(readBodies(calls)).toEqual([])
  await waitFor(() => expect(readBodies(calls)).toEqual(['m02']), { timeout: 2000 })
  await waitFor(() => expect(screen.queryByTestId('class-chat-unread')).not.toBeInTheDocument())
  await waitFor(() => expect(screen.queryByTestId('class-tabs-tab-discussion-badge')).not.toBeInTheDocument())
  // A new message while reading: marked in turn, never a lower id again.
  st.messages = [...st.messages, msg('m03')]
  act(() => r.sockets.last.receive({ type: 'chat.message', topic: 'class:k1', seq: 1, data: { channel: CH, id: 'm03' } }))
  await screen.findByTestId('class-chat-conversation-m-m03')
  // At most one mark per channel every 3 s.
  await sleep(1200)
  expect(readBodies(calls)).toEqual(['m02'])
  await waitFor(() => expect(readBodies(calls)).toEqual(['m02', 'm03']), { timeout: 4000 })
  // One's own newest message needs no mark (the send moved it).
  st.messages = [...st.messages, msg('m04', { mine: true, sender: { id: PROF.id, name: 'Prof', role: 'professor' } })]
  act(() => r.sockets.last.receive({ type: 'chat.message', topic: 'class:k1', seq: 2, data: { channel: CH, id: 'm04' } }))
  await screen.findByTestId('class-chat-conversation-m-m04')
  await sleep(3300)
  expect(readBodies(calls)).toEqual(['m02', 'm03'])
}, 15_000)

test('a hidden tab marks nothing; becoming visible marks the newest', async () => {
  setVisibility('hidden')
  const { calls } = student()
  renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-chat-conversation-m-m02')
  await sleep(1300)
  expect(readBodies(calls)).toEqual([])
  act(() => setVisibility('visible'))
  await waitFor(() => expect(readBodies(calls)).toEqual(['m02']), { timeout: 2000 })
  await waitFor(() => expect(screen.queryByTestId('student-chat-unread')).not.toBeInTheDocument())
})

test('an impersonation never marks anything read nor sends a typing frame', async () => {
  const { calls } = student({ account: { ...STUDENT, impersonator_id: 'admin-1' } })
  const r = renderApp('/home/classes/k1?tab=discussion')
  await online(r, ['user:s1', 'class:k1'])
  await screen.findByTestId('student-chat-conversation-m-m02')
  expect(screen.getByTestId('student-chat-unread-count')).toHaveTextContent('2')
  await sleep(1300)
  expect(readBodies(calls)).toEqual([])
  expect(screen.queryByTestId('student-chat-conversation-composer')).not.toBeInTheDocument()
  expect(r.sockets.last.lastSent('chat.typing')).toBeUndefined()
})

test('the student: the cards carry their badges and the professor’s presence; chat.read from another tab clears the badge', async () => {
  setVisibility('hidden')
  const { st } = student({ unread: 2, dmUnread: 1 })
  const r = renderApp('/home/classes/k1?tab=discussion')
  await online(r, ['user:s1', 'class:k1'])
  expect(await screen.findByTestId('student-chat-unread-count')).toHaveTextContent('2')
  expect(screen.getByTestId('student-chat-unread-label')).toHaveTextContent('2 messages non lus')
  expect(screen.getByTestId('student-dm-unread-label')).toHaveTextContent('1 message non lu')
  expect(await screen.findByTestId('student-class-shell-rail-item-classes-badge')).toHaveTextContent('3')
  expect(await screen.findByTestId('student-chat-presence-text')).toHaveTextContent('Enseignant en ligne')
  expect(screen.getByTestId('student-chat-presence')).toHaveAttribute('data-online', 'true')
  // Shown once: on the class channel's card.
  expect(screen.queryByTestId('student-dm-presence')).not.toBeInTheDocument()
  // Another tab of hers read the class channel.
  st.unread = 0
  act(() => r.sockets.last.receive({ type: 'chat.read', topic: 'user:s1', seq: 1, data: { channel: CH, last_read_id: 'm02' } }))
  await waitFor(() => expect(screen.queryByTestId('student-chat-unread')).not.toBeInTheDocument())
  await waitFor(() => expect(screen.getByTestId('student-class-shell-rail-item-classes-badge')).toHaveTextContent('1'), { timeout: 3000 })
  expect(screen.getByTestId('student-dm-unread-count')).toHaveTextContent('1')
})

test('a message for a channel not on screen reads the counts again (coalesced); a reconnect reads them again', async () => {
  setVisibility('hidden')
  const { calls, st } = student({ unread: 0, dmUnread: 0 })
  const r = renderApp('/home/classes/k1?tab=discussion')
  await online(r, ['user:s1', 'class:k1'])
  await screen.findByTestId('student-chat-conversation-m-m02')
  await waitFor(() => expect(calls('GET /app/chat/unread').length).toBeGreaterThan(0))
  const before = calls('GET /app/chat/unread').length
  st.dmUnread = 2
  act(() => {
    r.sockets.last.receive({ type: 'chat.message', topic: 'user:s1', seq: 1, data: { channel: DM, id: 'd02' } })
    r.sockets.last.receive({ type: 'chat.message', topic: 'user:s1', seq: 2, data: { channel: DM, id: 'd03' } })
  })
  expect(await screen.findByTestId('student-dm-unread-count')).toHaveTextContent('2')
  await waitFor(() => expect(screen.getByTestId('student-class-shell-rail-item-classes-badge')).toHaveTextContent('2'), { timeout: 3000 })
  expect(calls('GET /app/chat/unread').length).toBe(before + 1)
  // The socket drops and comes back.
  st.dmUnread = 4
  act(() => r.sockets.last.drop())
  await waitFor(() => expect(r.sockets.sockets.length).toBe(2))
  act(() => r.sockets.last.accept(['user:s1', 'class:k1']))
  await waitFor(() => expect(screen.getByTestId('student-class-shell-rail-item-classes-badge')).toHaveTextContent('4'))
})

test('typing: one frame per 3 s from the composer; the line names others, never the viewer, and goes after 5 s', async () => {
  setVisibility('hidden')
  student()
  const r = renderApp('/home/classes/k1?tab=discussion')
  await online(r, ['user:s1', 'class:k1'])
  const input = await screen.findByTestId('student-chat-conversation-composer-input')
  await screen.findByTestId('student-chat-conversation-m-m02')
  fireEvent.change(input, { target: { value: 'B' } })
  fireEvent.change(input, { target: { value: 'Bo' } })
  fireEvent.change(input, { target: { value: 'Bon' } })
  const frames = r.sockets.last.sent.filter((m) => m.type === 'chat.typing')
  expect(frames).toHaveLength(1)
  expect(frames[0]!.data).toEqual({ channel_id: CH })
  // Clearing the text sends nothing.
  fireEvent.change(input, { target: { value: '' } })
  expect(r.sockets.last.sent.filter((m) => m.type === 'chat.typing')).toHaveLength(1)

  const line = screen.getByTestId('student-chat-conversation-typing')
  // The class channel's line is plain text (a busy class would be too noisy); a DM's is a polite live region.
  expect(line).not.toHaveAttribute('role')
  expect(line).not.toHaveAttribute('aria-live')
  expect(line).toHaveTextContent('')
  // Her own frame (the class topic sends it back) is never shown.
  act(() => r.sockets.last.receive({ type: 'chat.typing', topic: 'class:k1', data: { channel: CH, account_id: 's1', name: 'Amina Alaoui' } }))
  expect(line).toHaveTextContent('')
  act(() => r.sockets.last.receive({ type: 'chat.typing', topic: 'class:k1', data: { channel: CH, account_id: 's2', name: 'Youssef Benali' } }))
  expect(line).toHaveTextContent('⁨Youssef Benali⁩ est en train d’écrire…')
  act(() => r.sockets.last.receive({ type: 'chat.typing', topic: 'class:k1', data: { channel: CH, account_id: 's3', name: 'Salma' } }))
  expect(line).toHaveTextContent('⁨Youssef Benali⁩ et ⁨Salma⁩ sont en train d’écrire…')
  // A frame without a name: "Quelqu'un". Another channel's frame is not shown here.
  act(() => r.sockets.last.receive({ type: 'chat.typing', topic: 'class:k1', data: { channel: CH, account_id: 's4', name: '' } }))
  expect(line).toHaveTextContent('Plusieurs personnes sont en train d’écrire…')
  act(() => r.sockets.last.receive({ type: 'chat.typing', topic: 'user:s1', data: { channel: DM, account_id: 'p1', name: '' } }))
  expect(line).not.toHaveTextContent('Quelqu’un')
  fireEvent.click(screen.getByTestId('student-dm-open'))
  const dmLine = await screen.findByTestId('student-dm-conversation-typing')
  expect(dmLine).toHaveAttribute('role', 'status')
  expect(dmLine).toHaveAttribute('aria-live', 'polite')
  expect(dmLine).toHaveTextContent('Quelqu’un est en train d’écrire…')
  await waitFor(() => expect(line).toHaveTextContent(''), { timeout: 7000 })
  await waitFor(() => expect(dmLine).toHaveTextContent(''), { timeout: 7000 })
}, 15_000)

test('the professor offline for the student; the card in Arabic', async () => {
  setVisibility('hidden')
  student({ professorOnline: false, unread: 4 })
  const { container } = renderApp('/home/classes/k1?tab=discussion')
  expect(await screen.findByTestId('student-chat-presence-text')).toHaveTextContent('Enseignant hors ligne')
  expect(screen.getByTestId('student-chat-presence')).toHaveAttribute('data-online', 'false')
  await screen.findByTestId('student-chat-conversation-m-m02')
  fireEvent.click(await screen.findByTestId('student-class-shell-topbar-language'))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
  try {
    // The switch resets the queries (NAMES.md decision 6): the screen reloads before it reads.
    expect(await screen.findByTestId('student-chat-presence-text')).toHaveTextContent('الأستاذ غير متصل')
    expect(await screen.findByTestId('student-chat-unread-label')).toHaveTextContent('4 رسائل غير مقروءة')
    await screen.findByTestId('student-class-shell-rail-item-classes')
    expect(screen.getByTestId('student-class-shell-rail-item-classes')).toHaveAccessibleName('الأقسام 5 رسائل غير مقروءة')
    expectEveryElementHasTestId(container)
  } finally {
    fireEvent.click(screen.getByTestId('student-class-shell-topbar-language'))
    await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'ltr'))
  }
})
