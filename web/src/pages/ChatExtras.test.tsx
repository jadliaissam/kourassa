import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { ChatMessage, ClassChat } from '../app/chat-api'
import type { Account } from '../auth/session'
import { events } from '../realtime/registry'
import { PROFESSOR, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// The Discussion screen's additions (UX3-T05): reactions, replies, pins,
// answers, the three-column layout's filters, the details panel (reports
// summary, shared files), "Répondre en privé", and the student's side.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina Alaoui', active_org_id: 'org-a', email_verified: true }
const CH = 'ch1'
const EMOJIS = ['👍', '❤️', '😂']

const CLASS = {
  id: 'k1', title: 'L3 Info', course_id: 'c1', semester_id: 's1', course_title: 'Algo', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20, grade_release: 'manual',
  archived_at: null, purge_at: null, created_at: '', updated_at: '', email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false },
  absence_limit: null, chat_class_enabled: true,
}
const MYCLASS = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '', groups: [], read_only: false, timezone: 'Africa/Casablanca' }

const msg = (id: string, over: Partial<ChatMessage> = {}): ChatMessage => ({
  id, channel_id: CH, sender: { id: 's2', name: 'Youssef Benali', role: 'student' }, mine: false, body: `Texte ${id}`, file: null,
  created_at: '2026-11-16T10:00:00Z', deleted: null, reactions: [], reply_to: null, pinned: false, answer: null, answer_id: null, ...over,
})

const chatOn = (over: Partial<ClassChat> = {}): ClassChat => ({
  class_enabled: true, dm_enabled: true, read_only: '', channels: [{ id: CH, kind: 'class', enabled: true, can_send: true }], reaction_emojis: EMOJIS, ...over,
})

type Routes = NonNullable<NonNullable<Parameters<typeof fakeApi>[0]>['routes']>

function page(messages: ChatMessage[]) {
  return (_i: unknown, url: URL) => {
    const after = url.searchParams.get('after')
    if (after) return json(200, { messages: messages.filter((m) => m.id > after), more: false })
    return json(200, { messages: [...messages].reverse(), more: false })
  }
}

function professor({ messages = [] as ChatMessage[], chat = chatOn(), extra = {} as Routes, reportsOpen = 0, account = PROF } = {}) {
  const st = { messages, pins: [] as ChatMessage[] }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/classes/k1/chat': () => json(200, { chat }),
      'GET /app/classes/k1/chat/dms': () => json(200, { dms: [], more: false }),
      'GET /app/classes/k1/chat/presence': () => json(200, { online_member_ids: [], online_count: 3 }),
      'GET /app/classes/k1/chat/reports': () => json(200, { reports: [], more: false, counts: { open: reportsOpen, handled: 0 } }),
      'GET /app/chat/channels/ch1/messages': (i, url) => page(st.messages)(i, url),
      'GET /app/chat/channels/ch1/pins': () => json(200, { messages: st.pins }),
      'GET /app/chat/channels/ch1/files': () => json(200, { files: [], more: false }),
      ...extra,
    },
  })
  return { ...api, st }
}

const P = 'class-chat-conversation'

test('a reaction: the picker lists the class emoji, the chip shows the answer, events set the count and mine', async () => {
  const { calls } = professor({
    messages: [msg('m01')],
    extra: { 'PUT /app/chat/messages/m01/reaction': () => json(200, { message_id: 'm01', emoji: '👍', active: true, reactions: [{ emoji: '👍', count: 1, mine: true }] }) },
  })
  const r = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId(`${P}-m-m01`)
  fireEvent.click(screen.getByTestId(`${P}-m-m01-react`))
  expect(within(screen.getByTestId(`${P}-m-m01-react-list`)).getAllByRole('button')).toHaveLength(3)
  fireEvent.click(screen.getByTestId(`${P}-m-m01-react-0`))
  await waitFor(() => expect(calls('PUT /app/chat/messages/m01/reaction')).toHaveLength(1))
  expect(JSON.parse(String(calls('PUT /app/chat/messages/m01/reaction')[0]![1]!.body))).toEqual({ emoji: '👍' })
  const chip = await screen.findByTestId(`${P}-m-m01-reaction-0-button`)
  expect(chip).toHaveAttribute('aria-pressed', 'true')
  expect(screen.getByTestId(`${P}-m-m01-reaction-0-count`)).toHaveTextContent('1')
  // Others react: the count; a new emoji; mine from another tab.
  act(() => events.apply({ type: 'chat.message_reaction', topic: 'class:k1', seq: 1, ts: '', data: { channel: CH, id: 'm01', emoji: '👍', count: 4 } }, r.app.queryClient))
  await waitFor(() => expect(screen.getByTestId(`${P}-m-m01-reaction-0-count`)).toHaveTextContent('4'))
  act(() => events.apply({ type: 'chat.message_reaction', topic: 'class:k1', seq: 2, ts: '', data: { channel: CH, id: 'm01', emoji: '❤️', count: 2 } }, r.app.queryClient))
  await waitFor(() => expect(screen.getByTestId(`${P}-m-m01-reaction-1-count`)).toHaveTextContent('2'))
  expect(screen.getByTestId(`${P}-m-m01-reaction-1-button`)).toHaveAttribute('aria-pressed', 'false')
  act(() => events.apply({ type: 'chat.reaction_mine', topic: 'user:x', seq: 3, ts: '', data: { channel: CH, id: 'm01', emoji: '❤️', active: true } }, r.app.queryClient))
  await waitFor(() => expect(screen.getByTestId(`${P}-m-m01-reaction-1-button`)).toHaveAttribute('aria-pressed', 'true'))
  // Back to 0: the chip leaves.
  act(() => events.apply({ type: 'chat.message_reaction', topic: 'class:k1', seq: 4, ts: '', data: { channel: CH, id: 'm01', emoji: '❤️', count: 0 } }, r.app.queryClient))
  await waitFor(() => expect(screen.queryByTestId(`${P}-m-m01-reaction-1`)).not.toBeInTheDocument())
  expectEveryElementHasTestId(r.container)
  expectNoDuplicateTestIds(r.container)
})

test('a reply: the composer quotes the message, the send carries reply_to, the quote shows on the sent message', async () => {
  const { calls } = professor({
    messages: [msg('m01', { body: 'Pourquoi n log n ?' })],
    extra: {
      'POST /app/chat/channels/ch1/messages': () =>
        json(201, { message: msg('m02', { mine: true, sender: { id: 'p', name: 'Nadia', role: 'professor' }, body: 'Parce que…', reply_to: { id: 'm01', author: 'Youssef Benali', excerpt: 'Pourquoi n log n ?', deleted: false } }) }),
    },
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId(`${P}-m-m01`)
  fireEvent.click(screen.getByTestId(`${P}-m-m01-reply`))
  expect(screen.getByTestId(`${P}-composer-reply-author`)).toHaveTextContent('Réponse à Youssef Benali')
  expect(screen.getByTestId(`${P}-composer-reply-excerpt`)).toHaveTextContent('Pourquoi n log n ?')
  fireEvent.change(screen.getByTestId(`${P}-composer-input`), { target: { value: 'Parce que…' } })
  fireEvent.click(screen.getByTestId(`${P}-composer-send`))
  await waitFor(() => expect(calls('POST /app/chat/channels/ch1/messages')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/chat/channels/ch1/messages')[0]![1]!.body))).toMatchObject({ body: 'Parce que…', reply_to: 'm01' })
  expect(await screen.findByTestId(`${P}-m-m02-quote-excerpt`)).toHaveTextContent('Pourquoi n log n ?')
  expect(screen.queryByTestId(`${P}-composer-reply`)).not.toBeInTheDocument()
  // A reply can be cancelled.
  fireEvent.click(screen.getByTestId(`${P}-m-m01-reply`))
  fireEvent.click(screen.getByTestId(`${P}-composer-reply-cancel`))
  expect(screen.queryByTestId(`${P}-composer-reply`)).not.toBeInTheDocument()
})

test('pins: the owner pins from the menu; the banner and the details list show it; the event and unpin update them', async () => {
  const pinned = msg('m01', { body: 'Règles de la discussion', pinned: true })
  const t = professor({ messages: [msg('m01', { body: 'Règles de la discussion' })], extra: { 'PUT /app/chat/messages/m01/pin': () => json(200, { message: msg('m01') }) } })
  t.st.pins = []
  const { calls } = t
  const r = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId(`${P}-m-m01`)
  expect(screen.queryByTestId('class-chat-pinned')).not.toBeInTheDocument()
  expect(await screen.findByTestId('class-discussion-pins-empty')).toBeInTheDocument()
  // The server pins it; the menu item asks.
  t.st.pins = [pinned]
  t.st.messages = [pinned]
  fireEvent.click(screen.getByTestId(`${P}-m-m01-actions`))
  fireEvent.click(screen.getByTestId(`${P}-m-m01-actions-pin`))
  await waitFor(() => expect(calls('PUT /app/chat/messages/m01/pin')).toHaveLength(1))
  expect(await screen.findByTestId('class-chat-pinned-text')).toHaveTextContent('Épinglé · Règles de la discussion')
  expect(screen.getByTestId('class-discussion-pins-item-m01-text')).toHaveTextContent('Règles de la discussion')
  expect(screen.getByTestId(`${P}-m-m01-pinned`)).toBeInTheDocument()
  // Unpinned elsewhere: the event drops it.
  t.st.pins = []
  act(() => events.apply({ type: 'chat.message_pinned', topic: 'class:k1', seq: 1, ts: '', data: { channel: CH, id: 'm01', pinned: false } }, r.app.queryClient))
  await waitFor(() => expect(screen.queryByTestId('class-chat-pinned')).not.toBeInTheDocument())
  await waitFor(() => expect(screen.queryByTestId(`${P}-m-m01-pinned`)).not.toBeInTheDocument())
})

test('an answer: the owner marks her reply, the chip shows; the event unmarks it', async () => {
  const reply = msg('m02', { mine: true, sender: { id: 'p', name: 'Nadia', role: 'professor' }, body: 'Voici', reply_to: { id: 'm01', author: 'Youssef Benali', excerpt: 'Question', deleted: false } })
  const { calls } = professor({ messages: [msg('m01', { body: 'Question' }), reply], extra: { 'PUT /app/chat/messages/m02/answer': () => json(200, { message: reply }) } })
  const r = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId(`${P}-m-m02`)
  // Only a reply can be marked.
  expect(screen.queryByTestId(`${P}-m-m01-answer`)).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId(`${P}-m-m02-answer`))
  await waitFor(() => expect(calls('PUT /app/chat/messages/m02/answer')).toHaveLength(1))
  expect(await screen.findByTestId(`${P}-m-m02-answered`)).toHaveTextContent('Marqué comme réponse')
  act(() => events.apply({ type: 'chat.message_answered', topic: 'class:k1', seq: 1, ts: '', data: { channel: CH, id: 'm02', question_id: 'm01', answered: false } }, r.app.queryClient))
  await waitFor(() => expect(screen.queryByTestId(`${P}-m-m02-answered`)).not.toBeInTheDocument())
})

test('the details: the reports summary with "Examiner", the shared files with "Voir plus", the online count in the header', async () => {
  const file = (n: number) => ({ message_id: `f0${n}`, file: { id: `file${n}`, name: `doc${n}.pdf`, mime: 'application/pdf', size: 2048 }, sender: null, created_at: '2026-11-16T10:00:00Z' })
  const { calls } = professor({
    messages: [msg('m01')],
    reportsOpen: 2,
    extra: {
      'GET /app/classes/k1/overview': () => json(200, { counts: { unread: 0, students: 48, pending_requests: 0, to_grade: 0, materials: 0, quizzes: 0, assignments: 0, labs: 0, drafts: 0 } }),
      'GET /app/chat/channels/ch1/files': (_i, url) => (url.searchParams.get('before') ? json(200, { files: [file(2)], more: false }) : json(200, { files: [file(1)], more: true })),
    },
  })
  const { container } = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  expect(await screen.findByTestId('class-discussion-reports-summary')).toHaveTextContent('2 messages signalés à traiter')
  expect(screen.getByTestId('class-discussion-reports-count')).toHaveTextContent('2')
  expect(screen.getByTestId('class-discussion-reports-examine')).toBeInTheDocument()
  expect(await screen.findByTestId('class-chat-presence')).toHaveTextContent('3 en ligne · 48 membres')
  expect(await screen.findByTestId('class-discussion-files-item-f01-name')).toHaveTextContent('doc1.pdf')
  fireEvent.click(screen.getByTestId('class-discussion-files-more'))
  expect(await screen.findByTestId('class-discussion-files-item-f02-name')).toHaveTextContent('doc2.pdf')
  expect(new URL(String(calls('GET /app/chat/channels/ch1/files')[1]![0]), 'http://x').searchParams.get('before')).toBe('f01')
  expect(screen.queryByTestId('class-discussion-files-more')).not.toBeInTheDocument()
  expect(screen.getByTestId('class-discussion-filter-reported-count')).toHaveTextContent('2')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the filters: Non lus keeps the rows with unread messages; Privés only the DMs; Signalés the class when reports are open', async () => {
  const dm = (n: number, unread: number) => ({ channel_id: `dm${n}`, member_id: `m${n}`, name: `Étudiant ${n}`, last_message_id: `l00${n}`, last_message_at: '2026-11-16T10:00:00Z', unread })
  professor({
    chat: chatOn({ channels: [{ id: CH, kind: 'class', enabled: true, can_send: true, unread: 4 }] }),
    reportsOpen: 1,
    extra: { 'GET /app/classes/k1/chat/dms': () => json(200, { dms: [dm(1, 2), dm(2, 0)], more: false }) },
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId('class-dm-row-m1')
  expect(screen.getByTestId('class-discussion-filter-unread-count')).toHaveTextContent('6')
  fireEvent.click(screen.getByTestId('class-discussion-filter-unread'))
  expect(screen.getByTestId('class-dm-row-m1')).toBeInTheDocument()
  expect(screen.queryByTestId('class-dm-row-m2')).not.toBeInTheDocument()
  expect(screen.getByTestId('class-chat-row-open')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('class-discussion-filter-private'))
  expect(screen.queryByTestId('class-chat-row-open')).not.toBeInTheDocument()
  expect(screen.getByTestId('class-dm-row-m2')).toBeInTheDocument()
  fireEvent.click(screen.getByTestId('class-discussion-filter-reported'))
  expect(screen.getByTestId('class-chat-row-open')).toBeInTheDocument()
  expect(screen.queryByTestId('class-dm-row-m1')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('class-discussion-filter-all'))
  fireEvent.change(screen.getByTestId('class-discussion-search'), { target: { value: 'etudiant 2' } })
  expect(screen.queryByTestId('class-dm-row-m1')).not.toBeInTheDocument()
  expect(screen.getByTestId('class-dm-row-m2')).toBeInTheDocument()
})

test('"Répondre en privé" opens the student’s DM with the message quoted in the composer', async () => {
  const { calls } = professor({
    messages: [msg('m01', { body: 'Question sur le TP', sender: { id: 'acc-y', name: 'Youssef Benali', role: 'student' } })],
    extra: {
      'GET /app/classes/k1/members': () =>
        json(200, { members: [{ id: 'mem-y', account_id: 'acc-y', display_name: 'Youssef Benali', status: 'active', email: 'y@e.t', groups: [], chat_muted_at: null }], more: false, next_cursor: '' }),
      'POST /app/classes/k1/chat/dms': () => json(200, { channel: { id: 'dmY', kind: 'dm', enabled: true, can_send: true, member_id: 'mem-y' } }),
      'GET /app/chat/channels/dmY/messages': () => json(200, { messages: [], more: false }),
      'GET /app/chat/channels/dmY/files': () => json(200, { files: [], more: false }),
    },
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId(`${P}-m-m01`)
  const btn = await screen.findByTestId(`${P}-m-m01-reply-private`)
  fireEvent.click(btn)
  await waitFor(() => expect(calls('POST /app/classes/k1/chat/dms')).toHaveLength(1))
  expect(JSON.parse(String(calls('POST /app/classes/k1/chat/dms')[0]![1]!.body))).toEqual({ member_id: 'mem-y' })
  expect(await screen.findByTestId('class-dm-open-title')).toHaveTextContent('Youssef Benali')
  await waitFor(() => expect((screen.getByTestId('class-dm-conversation-composer-input') as HTMLTextAreaElement).value).toBe('« Question sur le TP »\n'))
})

test('the student reacts, replies and sees the pinned banner in her card; a muted student has neither button', async () => {
  const pinned = msg('m01', { body: 'Rendu demain', pinned: true })
  const make = (canSend: boolean) =>
    fakeApi({
      account: STUDENT,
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
        'GET /app/classes/k1/chat': () => json(200, { chat: chatOn({ dm_enabled: false, channels: [{ id: CH, kind: 'class', enabled: true, can_send: canSend }] }) }),
        'GET /app/chat/channels/ch1/messages': page([pinned]),
        'GET /app/chat/channels/ch1/pins': () => json(200, { messages: [pinned] }),
      },
    })
  make(true)
  const { unmount } = renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-chat-conversation-m-m01')
  expect(await screen.findByTestId('student-chat-pinned-text')).toHaveTextContent('Épinglé · Rendu demain')
  expect(screen.getByTestId('student-chat-conversation-m-m01-react')).toBeInTheDocument()
  expect(screen.getByTestId('student-chat-conversation-m-m01-reply')).toBeInTheDocument()
  expect(screen.queryByTestId('student-chat-conversation-m-m01-actions')).not.toBeInTheDocument()
  unmount()
  make(false)
  renderApp('/home/classes/k1?tab=discussion')
  await screen.findByTestId('student-chat-conversation-m-m01')
  expect(screen.queryByTestId('student-chat-conversation-m-m01-react')).not.toBeInTheDocument()
  expect(screen.queryByTestId('student-chat-conversation-m-m01-reply')).not.toBeInTheDocument()
})

const quoted = (id: string, excerpt: string) => ({ id, author: 'Youssef Benali', excerpt, deleted: false })

test('a deleted message: the replies quoting it say "Message supprimé"', async () => {
  const t = professor({ messages: [msg('m01', { body: 'Question' }), msg('m02', { body: 'Réponse', reply_to: quoted('m01', 'Question') })] })
  const r = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  expect(await screen.findByTestId(`${P}-m-m02-quote-excerpt`)).toHaveTextContent('Question')
  t.st.messages = [msg('m01', { body: '', deleted: { at: '2026-11-16T10:02:00Z', by: 'author' } }), t.st.messages[1]!]
  act(() => events.apply({ type: 'chat.deleted', topic: 'class:k1', seq: 1, ts: '', data: { channel: CH, id: 'm01' } }, r.app.queryClient))
  await waitFor(() => expect(screen.getByTestId(`${P}-m-m02-quote-excerpt`)).toHaveTextContent('Message supprimé'))
  // A deleted quote is no longer a link.
  expect(screen.getByTestId(`${P}-m-m02-quote`).tagName).toBe('SPAN')
})

test('class switch off: no new pin or answer, but a pin and an answer can still be removed', async () => {
  const reply = (id: string, over: Partial<ChatMessage> = {}) =>
    msg(id, { mine: true, sender: { id: 'p', name: 'Nadia', role: 'professor' }, reply_to: quoted('m01', 'Question'), ...over })
  professor({
    chat: chatOn({ class_enabled: false, channels: [{ id: CH, kind: 'class', enabled: false, can_send: false }] }),
    messages: [msg('m01', { body: 'Question' }), reply('m02', { pinned: true, answer: { question_id: 'm01', at: '' } }), reply('m03'), msg('m04', { pinned: true }), msg('m05')],
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId(`${P}-m-m05`)
  // Own messages: buttons.
  expect(screen.getByTestId(`${P}-m-m02-pin`)).toHaveAccessibleName('Retirer l’épingle')
  expect(screen.getByTestId(`${P}-m-m02-answer`)).toHaveAccessibleName('Retirer la marque de réponse')
  expect(screen.queryByTestId(`${P}-m-m03-pin`)).not.toBeInTheDocument()
  expect(screen.queryByTestId(`${P}-m-m03-answer`)).not.toBeInTheDocument()
  // Others': the menu.
  fireEvent.click(screen.getByTestId(`${P}-m-m04-actions`))
  expect(screen.getByTestId(`${P}-m-m04-actions-pin`)).toHaveTextContent('Retirer l’épingle')
  fireEvent.keyDown(screen.getByTestId(`${P}-m-m04-actions-menu`), { key: 'Escape' })
  fireEvent.click(screen.getByTestId(`${P}-m-m05-actions`))
  expect(screen.queryByTestId(`${P}-m-m05-actions-pin`)).not.toBeInTheDocument()
  expect(screen.getByTestId(`${P}-m-m05-actions-delete`)).toBeInTheDocument()
})

test('an answer moves: the old answer loses its chip when the new answered event arrives', async () => {
  const reply = (id: string, answer: boolean) =>
    msg(id, { mine: true, sender: { id: 'p', name: 'Nadia', role: 'professor' }, reply_to: quoted('m01', 'Question'), answer: answer ? { question_id: 'm01', at: '' } : null })
  professor({ messages: [msg('m01', { body: 'Question', answer_id: 'm02' }), reply('m02', true), reply('m03', false)] })
  const r2 = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  expect(await screen.findByTestId(`${P}-m-m02-answered`)).toBeInTheDocument()
  act(() => events.apply({ type: 'chat.message_answered', topic: 'class:k1', seq: 1, ts: '', data: { channel: CH, id: 'm03', question_id: 'm01', answered: true } }, r2.app.queryClient))
  await waitFor(() => expect(screen.getByTestId(`${P}-m-m03-answered`)).toBeInTheDocument())
  expect(screen.queryByTestId(`${P}-m-m02-answered`)).not.toBeInTheDocument()
})

test('impersonation: no reaction, reply, pin or menu on the thread', async () => {
  professor({
    account: { ...PROF, impersonator_id: 'admin-1' },
    chat: chatOn({ read_only: '', channels: [{ id: CH, kind: 'class', enabled: true, can_send: false }] }),
    messages: [msg('m01'), msg('m02', { mine: true, sender: { id: 'p', name: 'Nadia', role: 'professor' } })],
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId(`${P}-m-m02`)
  for (const id of ['m01', 'm02']) {
    for (const part of ['react', 'reply', 'pin', 'answer', 'actions', 'reply-private']) expect(screen.queryByTestId(`${P}-m-${id}-${part}`)).not.toBeInTheDocument()
  }
})

test('the shared files are read again for a new file message, not for a text one', async () => {
  const t = professor({ messages: [msg('m01')] })
  const r = renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId(`${P}-m-m01`)
  await screen.findByTestId('class-discussion-files-empty')
  const files = () => t.calls('GET /app/chat/channels/ch1/files').length
  const before = files()
  t.st.messages = [...t.st.messages, msg('m02', { body: 'Texte seul' })]
  act(() => events.apply({ type: 'chat.message', topic: 'class:k1', seq: 1, ts: '', data: { channel: CH, id: 'm02' } }, r.app.queryClient))
  await screen.findByTestId(`${P}-m-m02`)
  expect(files()).toBe(before)
  t.st.messages = [...t.st.messages, msg('m03', { body: '', file: { id: 'f', name: 'a.pdf', mime: 'application/pdf', size: 10 } })]
  act(() => events.apply({ type: 'chat.message', topic: 'class:k1', seq: 2, ts: '', data: { channel: CH, id: 'm03' } }, r.app.queryClient))
  await waitFor(() => expect(files()).toBe(before + 1))
})

test('the emoji picker: focus on the first emoji, arrows move, Escape closes and gives the focus back', async () => {
  professor({ messages: [msg('m01')] })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId(`${P}-m-m01`)
  const trigger = screen.getByTestId(`${P}-m-m01-react`)
  expect(trigger).toHaveAttribute('aria-haspopup', 'dialog')
  fireEvent.click(trigger)
  const first = screen.getByTestId(`${P}-m-m01-react-0`)
  await waitFor(() => expect(first).toHaveFocus())
  fireEvent.keyDown(first, { key: 'ArrowRight' })
  expect(screen.getByTestId(`${P}-m-m01-react-1`)).toHaveFocus()
  fireEvent.keyDown(screen.getByTestId(`${P}-m-m01-react-1`), { key: 'End' })
  expect(screen.getByTestId(`${P}-m-m01-react-2`)).toHaveFocus()
  fireEvent.keyDown(screen.getByTestId(`${P}-m-m01-react-2`), { key: 'Escape' })
  expect(screen.queryByTestId(`${P}-m-m01-react-list`)).not.toBeInTheDocument()
  expect(trigger).toHaveFocus()
})

test('"Répondre en privé" is hidden for a sender who is no longer an active member', async () => {
  professor({
    messages: [msg('m01', { sender: { id: 'acc-gone', name: 'Ancien', role: 'student' } })],
    extra: { 'GET /app/classes/k1/members': () => json(200, { members: [], more: false, next_cursor: '' }) },
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId(`${P}-m-m01`)
  expect(screen.queryByTestId(`${P}-m-m01-reply-private`)).not.toBeInTheDocument()
})

test('a reply whose message is gone (invalid_reply): "Envoyer sans la citation" sends the text again without it', async () => {
  const bodies: Record<string, unknown>[] = []
  professor({
    messages: [msg('m01', { body: 'Question' })],
    extra: {
      'POST /app/chat/channels/ch1/messages': (init) => {
        const b = JSON.parse(String(init!.body)) as Record<string, unknown>
        bodies.push(b)
        return b.reply_to ? json(400, { error: { code: 'invalid_reply', message: 'x' } }) : json(201, { message: msg('m02', { mine: true, body: 'Ma réponse' }) })
      },
    },
  })
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  await screen.findByTestId(`${P}-m-m01`)
  fireEvent.click(screen.getByTestId(`${P}-m-m01-reply`))
  fireEvent.change(screen.getByTestId(`${P}-composer-input`), { target: { value: 'Ma réponse' } })
  fireEvent.click(screen.getByTestId(`${P}-composer-send`))
  const plain = await screen.findByTestId(/class-chat-conversation-p-.*-retry-plain/)
  expect(plain).toHaveTextContent('Envoyer sans la citation')
  fireEvent.click(plain)
  expect(await screen.findByTestId(`${P}-m-m02-body`)).toHaveTextContent('Ma réponse')
  expect(bodies).toHaveLength(2)
  expect(bodies[1]!.reply_to).toBeUndefined()
  expect(bodies[1]!.body).toBe('Ma réponse')
})

test('a jump from the pinned banner is used once: switching conversations and back does not jump again', async () => {
  const pinned = msg('m01', { body: 'Règles', pinned: true })
  const t = professor({
    messages: [pinned, msg('m02')],
    extra: {
      'GET /app/classes/k1/chat/dms': () => json(200, { dms: [{ channel_id: 'dm1', member_id: 'mem1', name: 'Étudiant 1', last_message_id: 'l1', last_message_at: '2026-11-16T10:00:00Z', unread: 0 }], more: false }),
      'GET /app/chat/channels/dm1/messages': () => json(200, { messages: [], more: false }),
      'GET /app/chat/channels/dm1/files': () => json(200, { files: [], more: false }),
    },
  })
  t.st.pins = [pinned]
  renderApp('/workspace/org-a/classes/k1?tab=discussion')
  fireEvent.click(await screen.findByTestId('class-chat-pinned'))
  await waitFor(() => expect(screen.getByTestId(`${P}-m-m01`)).toHaveAttribute('data-highlighted', 'true'))
  fireEvent.click(screen.getByTestId('class-dm-row-mem1-open'))
  await screen.findByTestId('class-dm-conversation')
  fireEvent.click(screen.getByTestId('class-chat-row-open'))
  await screen.findByTestId(`${P}-m-m01`)
  expect(screen.getByTestId(`${P}-m-m01`)).not.toHaveAttribute('data-highlighted')
})
