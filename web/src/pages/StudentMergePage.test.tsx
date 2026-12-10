import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Org } from '../admin/orgs-api'
import type { MergeCounts, MergePreview, StudentHit } from '../admin/student-merge-api'
import { ADMIN, PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

const ORG: Org = {
  id: 'org-a',
  name: 'Université Hassan II',
  slug: 'uh2',
  timezone: 'Africa/Casablanca',
  locale_default: 'fr',
  upload_max_bytes: null,
  upload_types: null,
  grade_email_enabled: true,
  public_surveys_enabled: true,
  logo_file_id: null,
  archived_at: null,
  created_at: '2026-10-30T08:00:00Z',
}

const hit = (over: Partial<StudentHit> & Pick<StudentHit, 'id' | 'display_name'>): StudentHit => ({
  email: `${over.id}@example.com`,
  status: 'active',
  institutional_id: null,
  created_at: '2026-09-01T08:00:00Z',
  last_seen_at: null,
  classes: 1,
  ...over,
})

const AMINA = hit({ id: 'a1', display_name: 'Amina Bennani', institutional_id: 'D130012345', classes: 2, last_seen_at: '2026-11-18T10:00:00Z' })
const AMINA2 = hit({ id: 'a2', display_name: 'Amina B.', email: 'amina.b@example.com', classes: 1 })
const OFF = hit({ id: 'a3', display_name: 'Amina Désactivée', status: 'disabled' })
const GONE = hit({ id: 'a4', display_name: 'Amina Partante', status: 'pending_deletion' })

const ZERO: MergeCounts = {
  memberships: 0,
  attendance: 0,
  participation: 0,
  justifications: 0,
  attempts: 0,
  grades: 0,
  submissions: 0,
  lab_answers: 0,
  chat_messages: 0,
  notifications: 0,
  files: 0,
}

const previewOf = (keep: StudentHit, absorb: StudentHit, over: Partial<MergePreview> = {}): MergePreview => ({
  keep: { ...keep, institutional_email: null },
  absorb: { ...absorb, institutional_email: 'amina@univ.ma' },
  classes: [{ id: 'c1', title: 'Algèbre 1', status: 'active' }],
  counts: { ...ZERO, memberships: 1, attendance: 7, grades: 3 },
  dropped_requests: [],
  conflicts: [],
  ...over,
})

function backend(opts: { preview?: (keep: string, absorb: string) => Response; merge?: () => Response; reauth?: () => Response } = {}) {
  const bodies: Record<string, unknown[]> = {}
  const record = (key: string, init: RequestInit | undefined) => (bodies[key] ??= []).push(init?.body ? JSON.parse(String(init.body)) : undefined)
  const all = [AMINA, AMINA2, OFF, GONE]
  const api = fakeApi({
    account: ADMIN,
    routes: {
      'GET /app/admin/orgs/*': () => json(200, { org: ORG }),
      'GET /app/admin/orgs/*/students': (_i, url) => {
        const q = (url.searchParams.get('q') ?? '').toLowerCase()
        record('search', { body: JSON.stringify({ q }) })
        return json(200, { students: all.filter((s) => s.display_name.toLowerCase().includes(q)) })
      },
      'POST /app/admin/orgs/*/student-merges/preview': (init) => {
        record('preview', init)
        const b = JSON.parse(String(init?.body)) as { keep_id: string; absorb_id: string }
        if (opts.preview) return opts.preview(b.keep_id, b.absorb_id)
        const k = all.find((s) => s.id === b.keep_id)!
        const a = all.find((s) => s.id === b.absorb_id)!
        return json(200, previewOf(k, a))
      },
      'POST /app/auth/reauth': (init) => {
        record('reauth', init)
        return opts.reauth ? opts.reauth() : new Response(null, { status: 204 })
      },
      'POST /app/admin/orgs/*/student-merges': (init) => {
        record('merge', init)
        return opts.merge ? opts.merge() : json(200, { kept_id: 'a1', counts: { ...ZERO, memberships: 1, attendance: 7, grades: 3 } })
      },
    },
  })
  return { ...api, bodies }
}

/** Looks `name` up on one side and picks the result. */
async function pick(side: 'keep' | 'absorb', q: string, id: string) {
  fireEvent.change(screen.getByTestId(`merge-${side}-query`), { target: { value: q } })
  fireEvent.click(screen.getByTestId(`merge-${side}-search`))
  fireEvent.click(await screen.findByTestId(`merge-${side}-pick-${id}`))
}

const PAGE = '/admin/orgs/org-a/student-merge'

test('the org page links to the merge screen', async () => {
  backend()
  renderApp('/admin/orgs/org-a')
  expect(await screen.findByTestId('org-student-merge')).toHaveAttribute('href', PAGE)
})

test('a professor cannot open it', async () => {
  fakeApi({ account: PROFESSOR })
  renderApp(PAGE)
  await waitFor(() => expect(screen.queryByTestId('merge-header')).not.toBeInTheDocument())
})

test('looks up two accounts, shows the preview with the counts and what goes with the absorbed account', async () => {
  const { bodies } = backend()
  const { container } = renderApp(PAGE)

  expect(await screen.findByTestId('merge-header')).toHaveTextContent('Fusionner des comptes étudiants')
  // Nothing is asked before 2 characters.
  expect(screen.getByTestId('merge-keep-search')).toBeDisabled()
  fireEvent.change(screen.getByTestId('merge-keep-query'), { target: { value: 'A' } })
  expect(screen.getByTestId('merge-keep-search')).toBeDisabled()

  await pick('keep', 'amina bennani', 'a1')
  expect(screen.getByTestId('merge-keep-chosen-hit-name')).toHaveTextContent('Amina Bennani')
  expect(screen.getByTestId('merge-keep-chosen-hit-apogee-value')).toHaveTextContent('D130012345')
  // The chosen account is not offered on the other side.
  fireEvent.change(screen.getByTestId('merge-absorb-query'), { target: { value: 'amina' } })
  fireEvent.click(screen.getByTestId('merge-absorb-search'))
  expect(await screen.findByTestId('merge-absorb-pick-a1')).toBeDisabled()
  fireEvent.click(screen.getByTestId('merge-absorb-pick-a2'))

  expect(await screen.findByTestId('merge-preview')).toBeInTheDocument()
  expect(bodies.preview).toEqual([{ keep_id: 'a1', absorb_id: 'a2' }])
  expect(screen.getByTestId('merge-account-keep-name')).toHaveTextContent('Amina Bennani')
  expect(screen.getByTestId('merge-account-absorb-institutional-email')).toHaveTextContent('amina@univ.ma')
  expect(screen.getByTestId('merge-count-attendance-value')).toHaveTextContent('7')
  expect(screen.getByTestId('merge-count-grades-value')).toHaveTextContent('3')
  // Only what moves is listed.
  expect(screen.queryByTestId('merge-count-attempts')).not.toBeInTheDocument()
  expect(screen.getByTestId('merge-class-c1')).toHaveTextContent('Algèbre 1')
  expect(screen.getByTestId('merge-goes-body')).toHaveTextContent('déconnecté partout')
  expect(screen.queryByTestId('merge-conflicts')).not.toBeInTheDocument()
  expect(screen.getByTestId('merge-start')).toBeEnabled()
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(container)
})

test('a disabled or deleting account cannot be the one to keep; deleting ones cannot be absorbed either', async () => {
  backend()
  renderApp(PAGE)
  await screen.findByTestId('merge-header')
  fireEvent.change(screen.getByTestId('merge-keep-query'), { target: { value: 'amina' } })
  fireEvent.click(screen.getByTestId('merge-keep-search'))
  expect(await screen.findByTestId('merge-keep-pick-a1')).toBeEnabled()
  expect(screen.getByTestId('merge-keep-pick-a3')).toBeDisabled()
  expect(screen.getByTestId('merge-keep-pick-a4')).toBeDisabled()

  fireEvent.change(screen.getByTestId('merge-absorb-query'), { target: { value: 'amina' } })
  fireEvent.click(screen.getByTestId('merge-absorb-search'))
  // A disabled duplicate may be absorbed.
  expect(await screen.findByTestId('merge-absorb-pick-a3')).toBeEnabled()
  expect(screen.getByTestId('merge-absorb-pick-a4')).toBeDisabled()
})

test('an empty look-up says so', async () => {
  backend()
  renderApp(PAGE)
  await screen.findByTestId('merge-header')
  fireEvent.change(screen.getByTestId('merge-keep-query'), { target: { value: 'zzz' } })
  fireEvent.click(screen.getByTestId('merge-keep-search'))
  expect(await screen.findByTestId('merge-keep-empty')).toHaveTextContent('Aucun compte étudiant')
})

test('a conflict names the classes and blocks the merge; a dropped request is explained', async () => {
  backend({
    preview: (k, a) =>
      json(
        200,
        previewOf(AMINA, AMINA2, {
          conflicts: [{ class_id: 'c9', title: 'Analyse 2', keep_status: 'active', absorb_status: 'active' }],
          dropped_requests: [{ class_id: 'c8', title: 'Physique', side: 'absorb' }],
          // keep/absorb ids are echoed back as asked
          keep: { ...AMINA, id: k, institutional_email: null },
          absorb: { ...AMINA2, id: a, institutional_email: null },
        }),
      ),
  })
  renderApp(PAGE)
  await screen.findByTestId('merge-header')
  await pick('keep', 'amina bennani', 'a1')
  await pick('absorb', 'amina b.', 'a2')

  expect(await screen.findByTestId('merge-conflict-c9')).toHaveTextContent('Analyse 2')
  expect(screen.getByTestId('merge-conflicts-body')).toHaveTextContent('retirer')
  expect(screen.getByTestId('merge-start')).toBeDisabled()
  expect(screen.getByTestId('merge-dropped-c8')).toHaveTextContent('Physique')
  expect(screen.getByTestId('merge-dropped-c8')).toHaveTextContent('compte absorbé')
})

test('a preview whose connection drops is read again and shows the conflict', async () => {
  let calls = 0
  backend({
    preview: () => {
      calls++
      if (calls === 1) throw new TypeError('Failed to fetch')
      return json(200, previewOf(AMINA, AMINA2, { conflicts: [{ class_id: 'c9', title: 'Analyse 2', keep_status: 'active', absorb_status: 'active' }] }))
    },
  })
  renderApp(PAGE, { retry: true })
  await screen.findByTestId('merge-header')
  await pick('keep', 'amina bennani', 'a1')
  await pick('absorb', 'amina b.', 'a2')

  expect(await screen.findByTestId('merge-conflict-c9', {}, { timeout: 4000 })).toHaveTextContent('Analyse 2')
  expect(screen.queryByTestId('merge-preview-error')).toBeNull()
  expect(screen.getByTestId('merge-start')).toBeDisabled()
  expect(calls).toBe(2)
})

test('a refused preview shows its message', async () => {
  backend({ preview: () => apiError(409, 'pending_deletion') })
  renderApp(PAGE)
  await screen.findByTestId('merge-header')
  await pick('keep', 'amina bennani', 'a1')
  await pick('absorb', 'amina b.', 'a2')
  expect(await screen.findByTestId('merge-preview-error')).toHaveTextContent('en cours de suppression')
})

test('swapping exchanges the two sides and reads the preview again', async () => {
  const { bodies } = backend()
  renderApp(PAGE)
  await screen.findByTestId('merge-header')
  await pick('keep', 'amina bennani', 'a1')
  await pick('absorb', 'amina b.', 'a2')
  await screen.findByTestId('merge-preview')
  fireEvent.click(screen.getByTestId('merge-swap'))
  await waitFor(() => expect(bodies.preview).toHaveLength(2))
  expect(bodies.preview![1]).toEqual({ keep_id: 'a2', absorb_id: 'a1' })
  expect(screen.getByTestId('merge-keep-chosen-hit-name')).toHaveTextContent('Amina B.')
})

test('the merge asks for the password, confirms it, merges and shows the result', async () => {
  const { bodies, fetchMock } = backend()
  renderApp(PAGE)
  await screen.findByTestId('merge-header')
  await pick('keep', 'amina bennani', 'a1')
  await pick('absorb', 'amina b.', 'a2')
  fireEvent.click(await screen.findByTestId('merge-start'))

  const dialog = await screen.findByTestId('merge-confirm')
  expect(within(dialog).getByTestId('merge-confirm-irreversible')).toHaveTextContent('définitive')
  // No password, no merge.
  expect(screen.getByTestId('merge-confirm-submit')).toBeDisabled()
  fireEvent.change(screen.getByTestId('merge-confirm-password'), { target: { value: 'secret-pass' } })
  fireEvent.click(screen.getByTestId('merge-confirm-submit'))

  expect(await screen.findByTestId('merge-done')).toBeInTheDocument()
  expect(bodies.reauth).toEqual([{ password: 'secret-pass' }])
  expect(bodies.merge).toEqual([{ keep_id: 'a1', absorb_id: 'a2' }])
  // The password is confirmed first, then the merge.
  const order = fetchMock.mock.calls.map(([i]) => new URL(String(i), 'http://localhost').pathname)
  expect(order.indexOf('/app/auth/reauth')).toBeLessThan(order.indexOf('/app/admin/orgs/org-a/student-merges'))
  expect(screen.getByTestId('merge-done-count-attendance-value')).toHaveTextContent('7')
  expect(screen.getByTestId('merge-done-body')).toHaveTextContent('Amina B.')

  fireEvent.click(screen.getByTestId('merge-again'))
  expect(await screen.findByTestId('merge-keep-query')).toHaveValue('')
  expect(screen.queryByTestId('merge-done')).not.toBeInTheDocument()
})

test('a wrong password keeps the dialog open and does not merge', async () => {
  const { bodies } = backend({ reauth: () => apiError(403, 'wrong_password') })
  renderApp(PAGE)
  await screen.findByTestId('merge-header')
  await pick('keep', 'amina bennani', 'a1')
  await pick('absorb', 'amina b.', 'a2')
  fireEvent.click(await screen.findByTestId('merge-start'))
  fireEvent.change(await screen.findByTestId('merge-confirm-password'), { target: { value: 'nope' } })
  fireEvent.click(screen.getByTestId('merge-confirm-submit'))

  expect(await screen.findByTestId('merge-confirm-error')).toHaveTextContent('Mot de passe incorrect')
  expect(bodies.merge).toBeUndefined()
  expect(screen.getByTestId('merge-confirm-password')).toHaveValue('')
})

test('a merge refused as busy says so and can be tried again', async () => {
  backend({ merge: () => apiError(409, 'merge_busy') })
  renderApp(PAGE)
  await screen.findByTestId('merge-header')
  await pick('keep', 'amina bennani', 'a1')
  await pick('absorb', 'amina b.', 'a2')
  fireEvent.click(await screen.findByTestId('merge-start'))
  fireEvent.change(await screen.findByTestId('merge-confirm-password'), { target: { value: 'secret-pass' } })
  fireEvent.click(screen.getByTestId('merge-confirm-submit'))
  expect(await screen.findByTestId('merge-confirm-error')).toHaveTextContent('occupés')
  expect(screen.queryByTestId('merge-done')).not.toBeInTheDocument()
})

test('a conflict found by the merge closes the dialog and reads the preview again', async () => {
  let calls = 0
  const { bodies } = backend({
    preview: () =>
      json(
        200,
        previewOf(AMINA, AMINA2, ++calls > 1 ? { conflicts: [{ class_id: 'c9', title: 'Analyse 2', keep_status: 'active', absorb_status: 'pending' }] } : {}),
      ),
    merge: () => json(409, { error: { code: 'merge_conflict', message: 'x' }, conflicts: [] }),
  })
  renderApp(PAGE)
  await screen.findByTestId('merge-header')
  await pick('keep', 'amina bennani', 'a1')
  await pick('absorb', 'amina b.', 'a2')
  fireEvent.click(await screen.findByTestId('merge-start'))
  fireEvent.change(await screen.findByTestId('merge-confirm-password'), { target: { value: 'secret-pass' } })
  fireEvent.click(screen.getByTestId('merge-confirm-submit'))

  expect(await screen.findByTestId('merge-conflict-c9')).toBeInTheDocument()
  expect(bodies.preview).toHaveLength(2)
  expect(screen.getByTestId('merge-confirm')).not.toHaveAttribute('open')
  expect(screen.getByTestId('merge-start')).toBeDisabled()
})
