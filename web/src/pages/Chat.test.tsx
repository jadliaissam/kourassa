import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { ChatMessage, ClassChat } from '../app/chat-api'
import type { Account } from '../auth/session'
import { events } from '../realtime/registry'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// Class chat screens (M8-T01b): the professor's "Discussion" tab (the switch,
// the conversation, read-only states) and the student's card (shown while on,
// optimistic send with its ack, a retry keeping the client_id, REST when the
// socket is not online, tombstones, links as text, day separators in the
// org's zone, own delete, live catch-up).

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina Alaoui', active_org_id: 'org-a', email_verified: true }
const CH = 'ch1'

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

const on = (over: Partial<ClassChat> = {}, canSend = true): ClassChat => ({
  class_enabled: true,
  dm_enabled: false,
  read_only: '',
  channels: [{ id: CH, kind: 'class', enabled: true, can_send: canSend }],
  ...over,
})

/** The channel's server side: messages ascending; pages as the API cuts them. */
function channel(initial: ChatMessage[]) {
  const state = { messages: initial, more: false }
  const page = (url: URL) => {
    const before = url.searchParams.get('before')
    const after = url.searchParams.get('after')
    const limit = Number(url.searchParams.get('limit') ?? 50)
    if (after) {
      const rest = state.messages.filter((m) => m.id > after)
      return json(200, { messages: rest.slice(0, limit), more: rest.length > limit })
    }
    const below = state.messages.filter((m) => !before || m.id < before).reverse()
    return json(200, { messages: below.slice(0, limit), more: below.length > limit || (!before && state.more) })
  }
  return { state, page }
}

function student({ chat = on(), messages = [] as ChatMessage[], account = STUDENT, zone = 'Africa/Casablanca', extra = {} } = {}) {
  const ch = channel(messages)
  const st = { chat }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [{ ...MYCLASS, timezone: zone }] }),
      'GET /app/me/classes/k1': () => json(200, { class: { ...MYCLASS, timezone: zone } }),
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
      'GET /app/classes/k1/chat': () => json(200, { chat: st.chat }),
      'GET /app/chat/channels/ch1/messages': (_init, url) => ch.page(url),
      ...extra,
    },
  })
  return { ...api, ch, st }
}

function professor({ chat = { class_enabled: false, dm_enabled: false, read_only: '', channels: [] } as ClassChat, messages = [] as ChatMessage[], account = PROF, archived = false } = {}) {
  const ch = channel(messages)
  const st = { chat }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k1': () => json(200, { class: { ...CLASS, archived_at: archived ? '2026-11-01T00:00:00Z' : null, chat_class_enabled: st.chat.class_enabled } }),
      'GET /app/classes/k1/chat': () => json(200, { chat: st.chat }),
      'GET /app/classes/k1/chat/dms': () => json(200, { dms: [], more: false }),
      'PUT /app/classes/k1/chat-settings': (init) => {
        const b = JSON.parse(String(init!.body)) as { class_enabled: boolean }
        st.chat = { class_enabled: b.class_enabled, dm_enabled: false, read_only: '', channels: [{ id: CH, kind: 'class', enabled: b.class_enabled, can_send: b.class_enabled }] }
        return json(200, { chat: st.chat })
      },
      'GET /app/chat/channels/ch1/messages': (_init, url) => ch.page(url),
    },
  })
  return { ...api, ch, st }
}

/** A counter's numbers, without the locale's group separators. */
const digits = (id: string) => screen.getByTestId(id).textContent!.replace(/[^\d/]/g, '')
const input = () => screen.getByTestId('student-chat-conversation-composer-input')
const type = (value: string) => fireEvent.change(input(), { target: { value } })
const enter = (shiftKey = false) => fireEvent.keyDown(input(), { key: 'Enter', shiftKey })

async function online(r: ReturnType<typeof renderApp>) {
  await waitFor(() => expect(r.sockets.sockets).toHaveLength(1))
  act(() => r.sockets.last.accept(['user:s1', 'class:k1']))
}

test('the professor turns the discussion on: the channel opens, empty; every element has a testid', async () => {
  const { calls } = professor()
  const { container } = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  expect(await screen.findByTestId('class-tabs-tab-discussion')).toHaveTextContent('Discussion')
  const sw = await screen.findByTestId('class-chat-switch')
  expect(sw).not.toBeChecked()
  expect(sw).toHaveAttribute('role', 'switch')
  expect(screen.getByTestId('class-chat-never')).toBeInTheDocument()
  fireEvent.click(sw)
  await waitFor(() => expect(calls('PUT /app/classes/k1/chat-settings')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/classes/k1/chat-settings')[0]![1]!.body))).toEqual({ class_enabled: true })
  expect(await screen.findByTestId('class-chat-conversation-empty')).toHaveTextContent('Aucun message')
  expect(screen.getByTestId('class-chat-switch')).toBeChecked()
  expect(screen.getByTestId('class-chat-conversation-composer-input')).toBeInTheDocument()
  expect(await screen.findByText('Discussion activée.')).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the professor with the discussion off reads the history with a notice and cannot send', async () => {
  professor({ chat: on({ class_enabled: false, channels: [{ id: CH, kind: 'class', enabled: false, can_send: false }] }), messages: [msg('m01')] })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  expect(await screen.findByTestId('class-chat-conversation-m-m01-body')).toHaveTextContent('Texte m01')
  expect(screen.getByTestId('class-chat-conversation-notice')).toHaveTextContent('les étudiants ne la voient plus')
  expect(screen.queryByTestId('class-chat-conversation-composer')).not.toBeInTheDocument()
  expect(screen.getByTestId('class-chat-switch')).not.toBeChecked()
})

test.each([
  ['an archived class', { archived: true, chat: on({ read_only: 'class_archived' }, false) }, 'Classe archivée'],
  ['an impersonation', { account: { ...PROF, impersonator_id: 'admin-1' }, chat: on({}, false) }, 'Consultation'],
  ['an archived org', { chat: on({ read_only: 'org_archived' }, false) }, 'La classe est en lecture seule'],
  ['an inactive owner', { chat: on({ read_only: 'owner_inactive' }, false) }, 'La classe est en lecture seule'],
])('the professor in %s: the switch is disabled, the history readable, no composer', async (_name, opts, notice) => {
  professor({ ...opts, messages: [msg('m01')] })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  expect(await screen.findByTestId('class-chat-conversation-m-m01')).toBeInTheDocument()
  expect(screen.getByTestId('class-chat-switch')).toBeDisabled()
  expect(screen.getByTestId('class-chat-conversation-notice')).toHaveTextContent(notice)
  expect(screen.queryByTestId('class-chat-conversation-composer')).not.toBeInTheDocument()
})

test('the student sends over the socket: pending at once, the ack puts the stored message in its place; Shift+Enter is a new line', async () => {
  const { calls } = student({ messages: [msg('m01')] })
  const r = renderApp('/home/classes/k1?tab=discussion')
  await online(r)
  expect(await screen.findByTestId('student-chat')).toHaveAttribute('id', 'discussion')
  await screen.findByTestId('student-chat-conversation-m-m01')
  expect(screen.getByTestId('student-chat-conversation-m-m01-name')).toHaveTextContent('Youssef Benali')
  expect(screen.getByTestId('student-chat-conversation-m-m01-avatar')).toHaveTextContent('YB')

  expect(screen.getByTestId('student-chat-conversation-composer-send')).toBeDisabled()
  type('Bonjour\n')
  enter(true)
  expect(r.sockets.last.lastSent('chat.send')).toBeUndefined()
  type('  Bonjour à tous  ')
  expect(digits('student-chat-conversation-composer-counter')).toBe('14/2000')
  // Enter that confirms an IME composition (keyCode 229, Safari's order) does not send (M8-T07).
  fireEvent.keyDown(input(), { key: 'Enter', keyCode: 229 })
  expect(input()).toHaveValue('  Bonjour à tous  ')
  enter()
  expect(input()).toHaveValue('')
  await waitFor(() => expect(r.sockets.last.lastSent('chat.send')).toBeDefined())
  const sent = r.sockets.last.lastSent('chat.send')!
  const data = sent.data as { channel_id: string; client_id: string; body: string }
  expect(data.channel_id).toBe(CH)
  expect(data.body).toBe('  Bonjour à tous  ')
  expect(data.client_id).toMatch(/^[A-Za-z0-9_-]{1,64}$/)
  const pending = await screen.findByTestId(`student-chat-conversation-p-${data.client_id}`)
  expect(within(pending).getByTestId(`student-chat-conversation-p-${data.client_id}-status`)).toHaveTextContent('Envoi…')

  const stored = msg('m02', { mine: true, body: 'Bonjour à tous', sender: { id: 's1', name: 'Amina Alaoui', role: 'student' } })
  act(() => r.sockets.last.receive({ type: 'ack', id: sent.id, ok: true, data: { message: stored } }))
  expect(await screen.findByTestId('student-chat-conversation-m-m02')).toHaveAttribute('data-mine', 'true')
  expect(screen.queryByTestId(`student-chat-conversation-p-${data.client_id}`)).not.toBeInTheDocument()
  // Own messages: no name or avatar, on the end side.
  expect(screen.queryByTestId('student-chat-conversation-m-m02-name')).not.toBeInTheDocument()
  expect(calls('POST /app/chat/channels/ch1/messages')).toHaveLength(0)
})

test('a refused send fails with its reason; the retry sends the same client_id', async () => {
  student()
  const r = renderApp('/home/classes/k1?tab=discussion')
  await online(r)
  await screen.findByTestId('student-chat-conversation-empty')
  type('Salut')
  enter()
  await waitFor(() => expect(r.sockets.last.lastSent('chat.send')).toBeDefined())
  const first = r.sockets.last.lastSent('chat.send')!
  const cid = (first.data as { client_id: string }).client_id
  act(() => r.sockets.last.receive({ type: 'ack', id: first.id, ok: false, error: { code: 'rate_limited', message: '7' } }))
  expect(await screen.findByTestId(`student-chat-conversation-p-${cid}-error`)).toHaveTextContent('Trop de messages. Réessayez dans 7 s.')
  expect(screen.getByTestId(`student-chat-conversation-p-${cid}-status`)).toHaveTextContent('Non envoyé')

  fireEvent.click(screen.getByTestId(`student-chat-conversation-p-${cid}-retry`))
  await waitFor(() => expect(r.sockets.last.sent.filter((m) => m.type === 'chat.send')).toHaveLength(2))
  const second = r.sockets.last.lastSent('chat.send')!
  expect(second.data).toEqual(first.data)
  act(() => r.sockets.last.receive({ type: 'ack', id: second.id, ok: true, data: { message: msg('m01', { mine: true, body: 'Salut' }) } }))
  expect(await screen.findByTestId('student-chat-conversation-m-m01')).toBeInTheDocument()
  expect(screen.queryByTestId(`student-chat-conversation-p-${cid}`)).not.toBeInTheDocument()
})

test.each([
  ['chat_disabled', 403, 'La discussion est désactivée.'],
  ['class_read_only', 409, 'La classe est en lecture seule'],
  ['invalid_body', 400, 'Le message est vide, trop long'],
])('REST when the socket is not online; %s is told', async (code, status, text) => {
  let n = 0
  const { calls } = student({
    extra: {
      'POST /app/chat/channels/ch1/messages': (init: RequestInit | undefined) => {
        n++
        if (n === 1) return apiError(status, code)
        const b = JSON.parse(String(init!.body)) as { body: string }
        return json(200, { message: msg('m01', { mine: true, body: b.body }) })
      },
    },
  })
  renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-chat-conversation-empty')
  type('Salut')
  enter()
  await waitFor(() => expect(calls('POST /app/chat/channels/ch1/messages')).toHaveLength(1))
  const body = JSON.parse(String(calls('POST /app/chat/channels/ch1/messages')[0]![1]!.body)) as { client_id: string; body: string }
  expect(body.body).toBe('Salut')
  expect(await screen.findByTestId(`student-chat-conversation-p-${body.client_id}-error`)).toHaveTextContent(text)
  fireEvent.click(screen.getByTestId(`student-chat-conversation-p-${body.client_id}-retry`))
  await waitFor(() => expect(calls('POST /app/chat/channels/ch1/messages')).toHaveLength(2))
  expect(JSON.parse(String(calls('POST /app/chat/channels/ch1/messages')[1]![1]!.body))).toEqual(body)
  expect(await screen.findByTestId('student-chat-conversation-m-m01')).toBeInTheDocument()
})

test('the composer counts 2,000 characters and refuses more', async () => {
  student()
  renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-chat-conversation-empty')
  type('é'.repeat(2000))
  expect(screen.getByTestId('student-chat-conversation-composer-send')).toBeEnabled()
  type('é'.repeat(2001))
  expect(digits('student-chat-conversation-composer-counter')).toBe('2001/2000')
  expect(screen.getByTestId('student-chat-conversation-composer-send')).toBeDisabled()
  type('   ')
  expect(screen.getByTestId('student-chat-conversation-composer-send')).toBeDisabled()
})

test('tombstones, the professor marked, and links rendered as anchors with the HTML left as text', async () => {
  student({
    messages: [
      msg('m01', { body: '', deleted: { at: '2026-11-16T10:01:00Z', by: 'author' } }),
      msg('m02', { body: '', deleted: { at: '2026-11-16T10:01:00Z', by: 'professor' } }),
      msg('m03', { sender: null, body: '', deleted: { at: '2026-11-16T10:01:00Z', by: 'account' } }),
      msg('m04', { sender: { id: 'p1', name: 'Nadia Prof', role: 'professor' }, body: 'Voir <b>ici</b> <img src=x onerror=alert(1)> https://ex.test/a?b=1. et (http://ex.test/x_(y)) javascript:alert(1)' }),
    ],
  })
  const { container } = renderApp('/home/classes/k1?tab=discussion')
  expect(await screen.findByTestId('student-chat-conversation-m-m01-tombstone')).toHaveTextContent('Message supprimé par l’auteur')
  expect(screen.getByTestId('student-chat-conversation-m-m02-tombstone')).toHaveTextContent('Message supprimé par l’enseignant')
  expect(screen.getByTestId('student-chat-conversation-m-m03-tombstone')).toHaveTextContent('Message d’un compte supprimé')
  expect(screen.getByTestId('student-chat-conversation-m-m03-name')).toHaveTextContent('Compte supprimé')
  expect(screen.getByTestId('student-chat-conversation-m-m04-professor')).toHaveTextContent('Enseignant')
  const body = screen.getByTestId('student-chat-conversation-m-m04-body')
  expect(body.querySelector('b, img')).toBeNull()
  expect(body).toHaveTextContent('Voir <b>ici</b> <img src=x onerror=alert(1)>')
  const links = within(body).getAllByRole('link')
  expect(links.map((a) => a.getAttribute('href'))).toEqual(['https://ex.test/a?b=1', 'http://ex.test/x_(y)'])
  expect(links.map((a) => a.textContent)).toEqual(['https://ex.test/a?b=1', 'http://ex.test/x_(y)'])
  for (const a of links) {
    expect(a).toHaveAttribute('target', '_blank')
    expect(a).toHaveAttribute('rel', 'noopener noreferrer nofollow')
  }
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('day separators and times are in the org zone (Pacific/Honolulu, UTC−10)', async () => {
  student({
    zone: 'Pacific/Honolulu',
    messages: [msg('m01', { created_at: '2026-11-16T09:00:00Z' }), msg('m02', { created_at: '2026-11-16T11:00:00Z' })],
  })
  renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-chat-conversation-m-m02')
  // 09:00 UTC is 23:00 on the 15th in Honolulu; 11:00 UTC is 01:00 on the 16th.
  expect(screen.getByTestId('student-chat-conversation-day-2026-11-15-label')).toHaveTextContent('15 novembre 2026')
  expect(screen.getByTestId('student-chat-conversation-day-2026-11-16-label')).toHaveTextContent('16 novembre 2026')
  expect(screen.getByTestId('student-chat-conversation-m-m01-time')).toHaveTextContent('23:00')
  expect(screen.getByTestId('student-chat-conversation-m-m02-time')).toHaveTextContent('01:00')
})

test('live: a new message is read with after=, a deletion becomes a tombstone; own delete asks in a dialog', async () => {
  const { ch, calls } = student({ messages: [msg('m01'), msg('m02', { mine: true, body: 'À moi' })], extra: { 'DELETE /app/chat/messages/m02': () => new Response(null, { status: 204 }) } })
  const r = renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-chat-conversation-m-m02')
  ch.state.messages = [...ch.state.messages, msg('m03', { body: 'Nouveau' })]
  act(() => events.apply({ type: 'chat.message', topic: 'class:k1', seq: 1, ts: '', data: { channel: CH, id: 'm03' } }, r.app.queryClient))
  expect(await screen.findByTestId('student-chat-conversation-m-m03-body')).toHaveTextContent('Nouveau')
  expect(calls('GET /app/chat/channels/ch1/messages').some(([u]) => new URL(String(u), 'http://x').searchParams.get('after') === 'm02')).toBe(true)

  ch.state.messages = ch.state.messages.map((m) => (m.id === 'm01' ? { ...m, body: '', deleted: { at: '2026-11-16T10:02:00Z', by: 'author' } } : m))
  act(() => events.apply({ type: 'chat.deleted', topic: 'class:k1', seq: 2, ts: '', data: { channel: CH, id: 'm01' } }, r.app.queryClient))
  expect(await screen.findByTestId('student-chat-conversation-m-m01-tombstone')).toBeInTheDocument()

  // Own delete: only one's own message has the button; a dialog, never confirm().
  expect(screen.queryByTestId('student-chat-conversation-m-m03-delete')).not.toBeInTheDocument()
  const confirmSpy = vi.spyOn(window, 'confirm')
  fireEvent.click(screen.getByTestId('student-chat-conversation-m-m02-delete'))
  expect(screen.getByTestId('student-chat-conversation-delete-quote')).toHaveTextContent('À moi')
  fireEvent.click(screen.getByTestId('student-chat-conversation-delete-confirm'))
  expect(await screen.findByTestId('student-chat-conversation-m-m02-tombstone')).toHaveTextContent('Message supprimé par l’auteur')
  expect(calls('DELETE /app/chat/messages/m02')).toHaveLength(1)
  expect(confirmSpy).not.toHaveBeenCalled()
})

test('older messages are read with before= on demand', async () => {
  const all = Array.from({ length: 55 }, (_, i) => msg(`m${String(i).padStart(3, '0')}`))
  student({ messages: all })
  renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-chat-conversation-m-m054')
  expect(screen.queryByTestId('student-chat-conversation-m-m004')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('student-chat-conversation-older'))
  expect(await screen.findByTestId('student-chat-conversation-m-m000')).toBeInTheDocument()
  expect(screen.queryByTestId('student-chat-conversation-older')).not.toBeInTheDocument()
})

test('the student: hidden while off, shown live by chat.settings; read only under impersonation', async () => {
  const { st } = student({ chat: { class_enabled: false, dm_enabled: false, read_only: '', channels: [] } })
  const r = renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-announcements')
  expect(screen.queryByTestId('student-chat')).not.toBeInTheDocument()
  st.chat = on()
  act(() => events.apply({ type: 'chat.settings', topic: 'class:k1', seq: 1, ts: '', data: { class: 'k1' } }, r.app.queryClient))
  expect(await screen.findByTestId('student-chat')).toBeInTheDocument()
  st.chat = { class_enabled: false, dm_enabled: false, read_only: '', channels: [] }
  act(() => events.apply({ type: 'chat.settings', topic: 'class:k1', seq: 2, ts: '', data: { class: 'k1' } }, r.app.queryClient))
  await waitFor(() => expect(screen.queryByTestId('student-chat')).not.toBeInTheDocument())
})

test('the student under impersonation reads with no composer', async () => {
  student({ account: { ...STUDENT, impersonator_id: 'admin-1' }, chat: on({}, false), messages: [msg('m01', { mine: true })] })
  renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-chat-conversation-m-m01')
  expect(screen.queryByTestId('student-chat-conversation-composer')).not.toBeInTheDocument()
  expect(screen.queryByTestId('student-chat-conversation-m-m01-delete')).not.toBeInTheDocument()
  expect(screen.getByTestId('student-chat-conversation-notice')).toHaveTextContent('Consultation')
})

test('the student card in Arabic, right to left', async () => {
  student({ messages: [msg('m01'), msg('m02', { mine: true })] })
  const { container } = renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-chat-conversation-m-m02')
  fireEvent.click(await screen.findByTestId('student-class-shell-topbar-language'))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
  try {
    // The switch resets the queries (NAMES.md decision 6): the screen reloads before it reads.
    expect(await screen.findByTestId('student-chat-title')).toHaveTextContent('النقاش')
    await screen.findByTestId('student-chat-conversation-composer-send')
    expect(screen.getByTestId('student-chat-conversation-composer-send')).toHaveTextContent('إرسال')
    expect(screen.getByTestId('student-chat-conversation-composer-input')).toHaveAttribute('placeholder', 'اكتب رسالة…')
    // Logical layout only: own messages go to the end side, which is the left in RTL.
    expect(screen.getByTestId('student-chat-conversation-m-m02')).toHaveClass('flex-row-reverse')
    expectEveryElementHasTestId(container)
  } finally {
    fireEvent.click(screen.getByTestId('student-class-shell-topbar-language'))
    await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'ltr'))
  }
})

test('the student card is a flat kit card: border, no shadow, heading in the heading style, divider head', async () => {
  student({ messages: [msg('m01')] })
  renderApp('/home/classes/k1?tab=discussion')
  const card = await screen.findByTestId('student-chat')
  expect(card).toHaveClass('border')
  expect(card).not.toHaveClass('shadow-sm')
  expect(screen.getByTestId('student-chat-title')).toHaveClass('text-heading')
  expect(screen.getByTestId('student-chat-head')).toHaveClass('border-divider')
})

test('one’s own message listed before its ack shows once', async () => {
  const { ch } = student({ messages: [msg('m01')] })
  const r = renderApp('/home/classes/k1?tab=discussion')
  await online(r)
  await screen.findByTestId('student-chat-conversation-m-m01')
  type('Salut')
  enter()
  await waitFor(() => expect(r.sockets.last.lastSent('chat.send')).toBeDefined())
  const sent = r.sockets.last.lastSent('chat.send')!
  const cid = (sent.data as { client_id: string }).client_id
  const stored = msg('m02', { mine: true, body: 'Salut' })
  ch.state.messages = [...ch.state.messages, stored]
  act(() => events.apply({ type: 'chat.message', topic: 'class:k1', seq: 1, ts: '', data: { channel: CH, id: 'm02' } }, r.app.queryClient))
  await screen.findByTestId('student-chat-conversation-m-m02')
  expect(screen.queryByTestId(`student-chat-conversation-p-${cid}`)).not.toBeInTheDocument()
  act(() => r.sockets.last.receive({ type: 'ack', id: sent.id, ok: true, data: { message: stored } }))
  await waitFor(() => expect(screen.getAllByTestId(/^student-chat-conversation-(m-m02|p-.*)$/)).toHaveLength(1))
})

test('the composer keeps its place, disabled, while the messages load', async () => {
  const gate: { open?: () => void } = {}
  student({
    extra: {
      'GET /app/chat/channels/ch1/messages': () =>
        new Promise<Response>((resolve) => {
          gate.open = () => resolve(json(200, { messages: [], more: false }))
        }),
    },
  })
  renderApp('/home/classes/k1?tab=discussion')
  expect(await screen.findByTestId('student-chat-conversation-composer-input')).toBeDisabled()
  expect(screen.getByTestId('student-chat-conversation-loading')).toBeInTheDocument()
  await waitFor(() => expect(gate.open).toBeDefined())
  act(() => gate.open!())
  await screen.findByTestId('student-chat-conversation-empty')
  expect(screen.getByTestId('student-chat-conversation-composer-input')).toBeEnabled()
})
