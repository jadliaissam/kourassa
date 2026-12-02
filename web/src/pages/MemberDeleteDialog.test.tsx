import { fireEvent, screen, waitFor } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { DeleteCounts, DeletionPreview } from '../workspace/member-delete-api'
import type { MemberDetails } from '../workspace/member-details-api'

// A professor deletes a student from their class permanently (M10-T07c2; spec
// docs/specs/class-members.md).

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const D: MemberDetails = {
  member: {
    member_id: 'm1', name: 'Amina Benali', email: 'amina@etu.test', status: 'active', joined_at: '2026-01-10T10:00:00Z',
    institutional_id: null, institutional_id_confirmed: false, institutional_email: null, roster_matched: false, groups: [],
  },
  attendance: { rate: null, groups: [], records: [] },
  participation: { plus: 0, minus: 0, net: 0 },
  note: null,
}
const ZERO: DeleteCounts = { attendance: 0, participation: 0, justifications: 0, attempts: 0, grades: 0, submissions: 0, lab_answers: 0, chat_messages: 0, files: 0 }
const PREVIEW: DeletionPreview = {
  member: { id: 'm1', account_id: 'u1', display_name: 'Amina Benali', email: 'amina@etu.test', status: 'active' },
  counts: { ...ZERO, attendance: 7, grades: 3, files: 1 },
  read_only: false,
}
const PAGE = '/workspace/org-a/classes/k/students/m1'

function backend(opts: { account?: Account; readOnly?: string; preview?: () => Response; del?: () => Response; reauth?: () => Response } = {}) {
  const bodies: Record<string, unknown[]> = {}
  const order: string[] = []
  const record = (key: string, init: RequestInit | undefined) => {
    order.push(key)
    ;(bodies[key] ??= []).push(init?.body ? JSON.parse(String(init.body)) : undefined)
  }
  const api = fakeApi({
    account: opts.account ?? PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k/members/m1': () => json(200, D),
      'GET /app/classes/k/members/m1/grades': () => json(200, { listed: false, rules: { scale: 20, pass_mark: 10 }, categories: [], columns: [], final: null, final_rounded: null, passed: null, quizzes: [] }),
      'GET /app/classes/k/participation': () => json(200, { marks: [], next: '' }),
      'GET /app/classes/k/members/m1/progress': () => json(200, { released: 0, done: 0, items: [] }),
      'GET /app/classes/k/chat': () => json(200, { chat: { class_enabled: false, dm_enabled: false, read_only: opts.readOnly ?? '', channels: [] } }),
      'GET /app/classes/k/members/m1/deletion-preview': () => (opts.preview ? opts.preview() : json(200, PREVIEW)),
      'POST /app/auth/reauth': (init) => {
        record('reauth', init)
        return opts.reauth ? opts.reauth() : new Response(null, { status: 204 })
      },
      'POST /app/classes/k/members/m1/delete': (init) => {
        record('delete', init)
        return opts.del ? opts.del() : json(200, { counts: PREVIEW.counts })
      },
    },
  })
  return { ...api, bodies, order }
}

async function openDialog() {
  fireEvent.click(await screen.findByTestId('member-delete-open'))
  await screen.findByTestId('member-delete-form')
}

const fill = (name: string, password: string) => {
  fireEvent.change(screen.getByTestId('member-delete-name-input'), { target: { value: name } })
  fireEvent.change(screen.getByTestId('member-delete-password'), { target: { value: password } })
}

test('the section opens a dialog with the counts above zero, the effect on the class and the export link', async () => {
  backend()
  const { container } = renderApp(PAGE)

  expect(await screen.findByTestId('member-delete-title')).toHaveTextContent('Zone sensible')
  await openDialog()
  expect(screen.getByTestId('member-delete-name')).toHaveTextContent('Amina Benali')
  expect(screen.getByTestId('member-delete-email')).toHaveTextContent('amina@etu.test')
  expect(screen.getByTestId('member-delete-count-attendance-value')).toHaveTextContent('7')
  expect(screen.getByTestId('member-delete-count-grades-value')).toHaveTextContent('3')
  expect(screen.getByTestId('member-delete-count-files-value')).toHaveTextContent('1')
  // A kind at zero is not listed.
  expect(screen.queryByTestId('member-delete-count-attempts')).not.toBeInTheDocument()
  expect(screen.getByTestId('member-delete-effect-body')).toHaveTextContent('moyennes du carnet de notes')
  expect(screen.getByTestId('member-delete-irreversible')).toBeInTheDocument()
  expect(screen.getByTestId('member-delete-export')).toHaveAttribute('href', '/app/classes/k/gradebook/export?format=xlsx&lang=fr')
  expect(screen.getByTestId('member-delete-submit')).toBeDisabled()
  expectNoDuplicateTestIds(document.body)
  expectEveryElementHasTestId(container)
  expectEveryElementHasTestId(screen.getByTestId('member-delete-dialog'))
})

test('the button stays disabled until the name matches (trimmed, any case) and a password is typed', async () => {
  backend()
  renderApp(PAGE)
  await openDialog()

  fill('Amina', 'secret')
  expect(screen.getByTestId('member-delete-submit')).toBeDisabled()
  fill('  amina BENALI ', '')
  expect(screen.getByTestId('member-delete-submit')).toBeDisabled()
  fill('  amina BENALI ', 'secret')
  expect(screen.getByTestId('member-delete-submit')).toBeEnabled()
})

test('a wrong password keeps the dialog open with the field cleared; then the right one deletes and goes back to the students', async () => {
  let reauths = 0
  const { bodies, order } = backend({
    reauth: () => (++reauths === 1 ? apiError(403, 'wrong_password') : new Response(null, { status: 204 })),
  })
  renderApp(PAGE)
  await openDialog()

  fill('Amina Benali', 'nope')
  fireEvent.click(screen.getByTestId('member-delete-submit'))
  expect(await screen.findByTestId('member-delete-error')).toHaveTextContent('Mot de passe incorrect.')
  expect(screen.getByTestId('member-delete-password')).toHaveValue('')
  // The delete is not sent when the re-authentication fails.
  expect(bodies.delete).toBeUndefined()
  expect(screen.getByTestId('member-delete-name-input')).toHaveValue('Amina Benali')

  fireEvent.change(screen.getByTestId('member-delete-password'), { target: { value: 'right' } })
  fireEvent.click(screen.getByTestId('member-delete-submit'))
  await waitFor(() => expect(screen.queryByTestId('member-delete-dialog')).not.toBeInTheDocument())
  expect(order).toEqual(['reauth', 'reauth', 'delete'])
  expect(bodies.reauth).toEqual([{ password: 'nope' }, { password: 'right' }])
  expect(bodies.delete).toEqual([{ confirm: 'Amina Benali' }])
  expect(await screen.findByText(/Amina Benali.*a été supprimé de la classe/)).toBeInTheDocument()
  // Back on the class page: the student's own page is gone.
  await waitFor(() => expect(screen.queryByTestId('student-details-header')).not.toBeInTheDocument())
})

test.each([
  ['confirm_mismatch', 400, 'Le nom saisi ne correspond pas'],
  ['member_busy', 409, 'occupé par une autre opération'],
  ['class_read_only', 409, 'lecture seule'],
  ['reauth_required', 403, 'confirmation a expiré'],
  ['not_found', 404, 'n’est plus dans la classe'],
])('a %s refusal is shown in the dialog, which stays open', async (code, status, text) => {
  backend({ del: () => apiError(status, code) })
  renderApp(PAGE)
  await openDialog()

  fill('Amina Benali', 'right')
  fireEvent.click(screen.getByTestId('member-delete-submit'))
  expect(await screen.findByTestId('member-delete-error')).toHaveTextContent(text)
  expect(screen.getByTestId('member-delete-dialog')).toBeInTheDocument()
})

test('a class that turned read-only since the page loaded blocks the button and says why', async () => {
  backend({ preview: () => json(200, { ...PREVIEW, read_only: true }) })
  renderApp(PAGE)
  await openDialog()

  expect(screen.getByTestId('member-delete-read-only')).toHaveTextContent('lecture seule')
  fill('Amina Benali', 'right')
  expect(screen.getByTestId('member-delete-submit')).toBeDisabled()
})

test('a failed preview says so and offers no form', async () => {
  backend({ preview: () => apiError(404, 'not_found') })
  renderApp(PAGE)
  fireEvent.click(await screen.findByTestId('member-delete-open'))
  expect(await screen.findByTestId('member-delete-preview-error')).toHaveTextContent('n’est plus dans la classe')
  expect(screen.queryByTestId('member-delete-form')).not.toBeInTheDocument()
  expect(screen.getByTestId('member-delete-submit')).toBeDisabled()
})

test('a student with no record: the dialog says only the enrolment goes', async () => {
  backend({ preview: () => json(200, { ...PREVIEW, counts: ZERO }) })
  renderApp(PAGE)
  await openDialog()
  expect(screen.getByTestId('member-delete-counts-empty')).toBeInTheDocument()
})

test('the section is not offered in a read-only class, under impersonation, or when the class state cannot be read', async () => {
  backend({ readOnly: 'class_archived' })
  const first = renderApp(PAGE)
  expect(await screen.findByTestId('student-details-header')).toBeInTheDocument()
  expect(screen.queryByTestId('member-delete')).not.toBeInTheDocument()
  first.unmount()

  backend({ account: { ...PROF, impersonator_id: 'admin-1' } })
  const second = renderApp(PAGE)
  expect(await screen.findByTestId('student-details-header')).toBeInTheDocument()
  expect(screen.queryByTestId('member-delete')).not.toBeInTheDocument()
  second.unmount()
})

test('an account without a password confirms with Google: the dialog reopens and deletes without a password', async () => {
  const { order, bodies } = backend({ account: { ...PROF, has_password: false } })
  renderApp(`${PAGE}?google=reauthenticated`)
  await screen.findByTestId('member-delete-form')
  expect(screen.queryByTestId('member-delete-password')).not.toBeInTheDocument()
  expect(screen.getByTestId('member-delete-google-notice')).toBeInTheDocument()
  fireEvent.change(screen.getByTestId('member-delete-name-input'), { target: { value: 'Amina Benali' } })
  fireEvent.click(screen.getByTestId('member-delete-submit'))
  await waitFor(() => expect(order).toEqual(['delete']))
  expect(bodies.delete).toEqual([{ confirm: 'Amina Benali' }])
})

test('the hint says either version works; the other version is shown and either one unlocks the button', async () => {
  const alt = { ...PREVIEW, member: { ...PREVIEW.member, alt_name: 'أمينة بنعلي' } }
  backend({ preview: () => json(200, alt) })
  renderApp(PAGE)
  await openDialog()
  expect(screen.getByTestId('member-delete-name-input-hint')).toHaveTextContent('lettres latines ou en arabe')
  const alias = screen.getByTestId('member-delete-alt-name')
  expect(alias.tagName).toBe('BDI')
  expect(alias).toHaveTextContent('أمينة بنعلي')
  fill('أمينة بنعلي', 'secret')
  expect(screen.getByTestId('member-delete-submit')).toBeEnabled()
  fill('Amina Benali', 'secret')
  expect(screen.getByTestId('member-delete-submit')).toBeEnabled()
  fill('Amina', 'secret')
  expect(screen.getByTestId('member-delete-submit')).toBeDisabled()
})

test('no other version: no alternative line, the Arabic text does not match', async () => {
  backend()
  renderApp(PAGE)
  await openDialog()
  expect(screen.queryByTestId('member-delete-alt-name')).toBeNull()
  fill('أمينة بنعلي', 'secret')
  expect(screen.getByTestId('member-delete-submit')).toBeDisabled()
})
