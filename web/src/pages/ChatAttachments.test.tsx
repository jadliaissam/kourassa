import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { ChatMessage, ClassChat } from '../app/chat-api'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { FakeXhr, installFakeXhr, uploadsSent } from '../test/fakeXhr'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// Chat attachments' screens (M8-T03b): the composer's attach button (checked
// in the browser first), the local preview and the upload's progress and
// cancel on the pending row, images inline in a fixed lazy box, other files
// as a download chip, a refused upload told with a retry.

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina Alaoui', active_org_id: 'org-a', email_verified: true }
const CH = 'ch1'
const P = 'student-chat-conversation'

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
  body: '',
  file: null,
  created_at: '2026-11-16T10:00:00Z',
  deleted: null,
  ...over,
})

const CHAT: ClassChat = { class_enabled: true, dm_enabled: false, read_only: '', channels: [{ id: CH, kind: 'class', enabled: true, can_send: true }] }

const signed = (id: string, name: string, mime: string, size: number) =>
  json(201, {
    file: { id, purpose: 'chat_attachment', name, mime, size, url: `/app/files/${id}`, created_at: '' },
    upload: { method: 'PUT', url: `http://bucket.test/b/${id}`, headers: { 'Content-Type': mime }, expires_at: '' },
  })

function student({ messages = [] as ChatMessage[], extra = {}, account = STUDENT } = {}) {
  return fakeApi({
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
      'GET /app/classes/k1/chat': () => json(200, { chat: CHAT }),
      'GET /app/chat/channels/ch1/messages': () => json(200, { messages: [...messages].reverse(), more: false }),
      ...extra,
    },
  })
}

const pick = (file: File) => fireEvent.change(screen.getByTestId(`${P}-composer-file-input`), { target: { files: [file] } })
const photo = () => new File([new Uint8Array(2048)], 'tableau.png', { type: 'image/png' })

beforeEach(() => {
  // jsdom has no object URLs.
  let n = 0
  URL.createObjectURL = vi.fn(() => `blob:local-${++n}`)
  URL.revokeObjectURL = vi.fn()
})
afterEach(() => {
  delete (URL as { createObjectURL?: unknown }).createObjectURL
  delete (URL as { revokeObjectURL?: unknown }).revokeObjectURL
})

test('a photo with text: previewed locally, uploaded with progress, then shown inline in its fixed lazy box; every element has a testid', async () => {
  installFakeXhr()
  const { calls } = student({
    extra: {
      'POST /app/files': () => signed('f1', 'tableau.png', 'image/png', 2048),
      'POST /app/chat/channels/ch1/messages': (init: RequestInit | undefined) => {
        const b = JSON.parse(String(init!.body)) as { body: string; file_id: string }
        return json(201, { message: msg('m01', { mine: true, sender: { id: 's1', name: 'Amina Alaoui', role: 'student' }, body: b.body, file: { id: b.file_id, name: 'tableau.png', mime: 'image/png', size: 2048 } }) })
      },
    },
  })
  const { container } = renderApp('/home/classes/k1')
  await screen.findByTestId(`${P}-empty`)
  expect(screen.getByTestId(`${P}-composer-attach`)).toHaveAccessibleName('Joindre un fichier')
  pick(photo())
  expect(screen.getByTestId(`${P}-composer-file-name`)).toHaveTextContent('tableau.png')
  expect(screen.getByTestId(`${P}-composer-file-size`)).toHaveTextContent(/2/)
  expect(screen.getByTestId(`${P}-composer-file-preview`)).toHaveAttribute('src', 'blob:local-1')
  fireEvent.change(screen.getByTestId(`${P}-composer-input`), { target: { value: 'Le tableau' } })
  fireEvent.click(screen.getByTestId(`${P}-composer-send`))
  expect(screen.queryByTestId(`${P}-composer-file`)).not.toBeInTheDocument()

  await uploadsSent(1)
  const cid = document.querySelector(`[data-testid^="${P}-p-"]`)!.getAttribute('data-testid')!.slice(`${P}-p-`.length)
  expect(JSON.parse(String(calls('POST /app/files')[0]![1]!.body))).toEqual({ purpose: 'chat_attachment', channel_id: CH, name: 'tableau.png', size: 2048 })
  const row = `${P}-p-${cid}`
  expect(screen.getByTestId(`${row}-file-preview`)).toHaveAttribute('src', 'blob:local-2')
  expect(screen.getByTestId(`${row}-body`)).toHaveTextContent('Le tableau')
  act(() => FakeXhr.instances[0]!.progress(1024, 2048))
  await waitFor(() => expect(screen.getByTestId(`${row}-status`)).toHaveTextContent(/Envoi du fichier… 50/))
  expect(screen.getByTestId(`${row}-progress`)).toHaveAttribute('value', '0.5')
  expect(screen.getByTestId(`${row}-progress`)).toHaveAccessibleName('Envoi de tableau.png')
  expect(screen.getByTestId(`${row}-cancel`)).toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  act(() => FakeXhr.instances[0]!.respond(200))
  const img = await screen.findByTestId(`${P}-m-m01-file-image-img`)
  expect(img).toHaveAttribute('src', '/app/files/f1')
  expect(img).toHaveAttribute('loading', 'lazy')
  expect(img).toHaveAttribute('width', '256')
  expect(img).toHaveAttribute('height', '192')
  expect(img).toHaveAttribute('alt', 'tableau.png')
  expect(screen.getByTestId(`${P}-m-m01-file-image`)).toHaveAttribute('href', '/app/files/f1')
  expect(screen.getByTestId(`${P}-m-m01-body`)).toHaveTextContent('Le tableau')
  expect(screen.queryByTestId(row)).not.toBeInTheDocument()
  // The local copy's URL is given back once the pending row goes.
  expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:local-2')
  expect(JSON.parse(String(calls('POST /app/chat/channels/ch1/messages')[0]![1]!.body))).toMatchObject({ body: 'Le tableau', file_id: 'f1' })
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('the browser refuses an empty file, one over 10 MiB and one without extension before anything is sent', async () => {
  const { calls } = student()
  renderApp('/home/classes/k1')
  await screen.findByTestId(`${P}-empty`)
  pick(new File([], 'vide.pdf'))
  expect(screen.getByTestId(`${P}-composer-file-error`)).toHaveTextContent('Le fichier est vide.')
  pick(Object.defineProperty(new File(['x'], 'gros.pdf'), 'size', { value: (10 << 20) + 1 }))
  expect(screen.getByTestId(`${P}-composer-file-error`)).toHaveTextContent('Ce fichier dépasse 10 Mo.')
  pick(new File(['x'], 'README'))
  expect(screen.getByTestId(`${P}-composer-file-error`)).toHaveTextContent('Type de fichier non autorisé.')
  expect(screen.queryByTestId(`${P}-composer-file`)).not.toBeInTheDocument()
  expect(screen.getByTestId(`${P}-composer-send`)).toBeDisabled()
  // A good one clears the error; it can go without text; removed, nothing is left to send.
  pick(new File(['%PDF'], 'cours.pdf', { type: 'application/pdf' }))
  expect(screen.queryByTestId(`${P}-composer-file-error`)).not.toBeInTheDocument()
  expect(screen.getByTestId(`${P}-composer-file-icon`)).toBeInTheDocument()
  expect(screen.getByTestId(`${P}-composer-send`)).toBeEnabled()
  fireEvent.click(screen.getByTestId(`${P}-composer-file-remove`))
  expect(screen.getByTestId(`${P}-composer-send`)).toBeDisabled()
  expect(calls('POST /app/files')).toHaveLength(0)
})

test('a cancel during the upload aborts it and removes the pending row', async () => {
  installFakeXhr()
  const { calls } = student({ extra: { 'POST /app/files': () => signed('f1', 'tableau.png', 'image/png', 2048) } })
  renderApp('/home/classes/k1')
  await screen.findByTestId(`${P}-empty`)
  pick(photo())
  fireEvent.click(screen.getByTestId(`${P}-composer-send`))
  await uploadsSent(1)
  const cancel = document.querySelector<HTMLElement>(`[data-testid$="-cancel"][data-testid^="${P}-p-"]`)!
  fireEvent.click(cancel)
  expect(FakeXhr.instances[0]!.aborted).toBe(true)
  await waitFor(() => expect(document.querySelector(`[data-testid^="${P}-p-"]`)).toBeNull())
  expect(screen.getByTestId(`${P}-empty`)).toBeInTheDocument()
  expect(calls('POST /app/chat/channels/ch1/messages')).toHaveLength(0)
})

test('a type the org refuses fails at the signature with its reason; the retry signs again', async () => {
  installFakeXhr()
  let n = 0
  const { calls } = student({
    extra: { 'POST /app/files': () => (++n === 1 ? apiError(400, 'type_not_allowed') : signed('f1', 'notes.zip', 'application/zip', 10)) },
  })
  renderApp('/home/classes/k1')
  await screen.findByTestId(`${P}-empty`)
  pick(new File(['0123456789'], 'notes.zip'))
  fireEvent.click(screen.getByTestId(`${P}-composer-send`))
  const error = await waitFor(() => {
    const el = document.querySelector(`[data-testid^="${P}-p-"][data-testid$="-error"]`)
    expect(el).not.toBeNull()
    return el!
  })
  expect(error).toHaveTextContent('Type de fichier non autorisé.')
  const cid = error.getAttribute('data-testid')!.slice(`${P}-p-`.length, -'-error'.length)
  expect(screen.getByTestId(`${P}-p-${cid}-file-name`)).toHaveTextContent('notes.zip')
  fireEvent.click(screen.getByTestId(`${P}-p-${cid}-retry`))
  await uploadsSent(1)
  expect(calls('POST /app/files')).toHaveLength(2)
})

test('others’ files: a PDF as a download chip, an image inline; an image that fails to load becomes a chip', async () => {
  student({
    messages: [
      msg('m01', { body: 'Le sujet', file: { id: 'f1', name: 'sujet.pdf', mime: 'application/pdf', size: 3 * 1024 * 1024 } }),
      msg('m02', { file: { id: 'f2', name: 'photo.jpg', mime: 'image/jpeg', size: 5000 } }),
      msg('m03', { file: { id: 'f3', name: 'schema.svg', mime: 'image/svg+xml', size: 100 } }),
    ],
  })
  renderApp('/home/classes/k1')
  const chip = await screen.findByTestId(`${P}-m-m01-file-chip`)
  expect(chip).toHaveAttribute('href', '/app/files/f1')
  expect(chip).toHaveAttribute('target', '_blank')
  expect(chip).toHaveAccessibleName('Télécharger sujet.pdf')
  expect(screen.getByTestId(`${P}-m-m01-file-name`)).toHaveTextContent('sujet.pdf')
  expect(screen.getByTestId(`${P}-m-m01-file-size`)).toHaveTextContent(/3/)
  // A file without text has no text bubble.
  expect(screen.queryByTestId(`${P}-m-m02-body`)).not.toBeInTheDocument()
  expect(screen.getByTestId(`${P}-m-m02-file-image`)).toHaveAccessibleName('Ouvrir l’image photo.jpg')
  // Only png, jpg, gif and webp are inline.
  expect(screen.getByTestId(`${P}-m-m03-file-chip`)).toBeInTheDocument()
  fireEvent.error(screen.getByTestId(`${P}-m-m02-file-image-img`))
  expect(await screen.findByTestId(`${P}-m-m02-file-chip`)).toHaveAttribute('href', '/app/files/f2')
})

test('in Arabic the attach button and the chip are translated', async () => {
  student({ messages: [msg('m01', { file: { id: 'f1', name: 'sujet.pdf', mime: 'application/pdf', size: 10 } })], account: { ...STUDENT, locale: 'ar', prefs_saved: true } })
  renderApp('/home/classes/k1')
  expect(await screen.findByTestId(`${P}-m-m01-file-chip`)).toHaveAccessibleName('تنزيل sujet.pdf')
  expect(screen.getByTestId(`${P}-composer-attach`)).toHaveAccessibleName('إرفاق ملف')
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
})
