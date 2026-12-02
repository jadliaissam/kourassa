import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import type { Announcement, MyAnnouncement } from '../app/announcements-api'
import type { Account } from '../auth/session'
import { events } from '../realtime/registry'
import { PROFESSOR, apiError, fakeApi, inZone, json, wallToInstant } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'

stubDesktopViewport()

// Announcements (M7-T02b): the professor's "Annonces" tab (list, create now
// or scheduled, edit, a published one's locked group and date, delete after
// a confirmation, errors, read only) and the student's card (newest first,
// "modifiée", load more, live refresh).

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const STUDENT: Account = {
  ...PROFESSOR,
  id: 's1',
  kind: 'student',
  email: 'amina@etu.test',
  display_name: 'Amina',
  active_org_id: 'org-a',
  email_verified: true,
}
const CLASS = {
  id: 'k',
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
  email: {
    announcements: false,
    grades: false,
    absence: false,
    activity: false,
    join_decisions: false,
  },
  absence_limit: null,
}
const G1 = { id: 'g1', kind: 'td' as const, name: 'G1' }

const ann = (id: string, over: Partial<Announcement> = {}): Announcement => ({
  id,
  group: null,
  title: `Annonce ${id}`,
  body_md: `Texte **${id}**`,
  state: 'published',
  publish_at: '2026-11-10T09:00:00Z',
  published_at: '2026-11-10T09:00:00Z',
  edited_at: null,
  created_at: '2026-11-10T09:00:00Z',
  ...over,
})

type Body = {
  title: string
  body_md: string
  group_id: string | null
  publish_at: string
}

function professor({
  account = PROF,
  archived = false,
  zone = '',
  more = [] as Announcement[],
  list = [
    ann('a1'),
    ann('a2', {
      state: 'scheduled',
      group: G1,
      publish_at: '2026-12-01T09:00:00Z',
      published_at: null,
    }),
  ],
} = {}) {
  const state = { list, more, fail: null as null | { status: number; code: string }, failList: false }
  const api = fakeApi({
    account,
    routes: {
      'GET /app/me/orgs': () =>
        json(200, {
          orgs: [
            {
              id: 'org-a',
              name: 'UH2',
              slug: 'uh2',
              timezone: 'Africa/Casablanca',
            },
          ],
        }),
      'GET /app/classes/k': () =>
        json(200, {
          class: {
            ...CLASS,
            archived_at: archived ? '2026-11-01T00:00:00Z' : null,
          },
        }),
      'GET /app/classes/k/groups': () => json(200, { groups: [{ ...G1, members: 12 }] }),
      // A second page when `more` is given (its cursor: 'p2').
      'GET /app/classes/k/announcements': (_init, url) =>
        state.failList
          ? apiError(404, 'not_found')
          : url.searchParams.get('before') === 'p2'
            ? json(200, { announcements: state.more, next: '' })
            : json(200, { announcements: state.list, next: state.more.length ? 'p2' : '' }),
      'POST /app/classes/k/announcements': (init) => {
        if (state.fail) return apiError(state.fail.status, state.fail.code)
        const b = JSON.parse(String(init!.body)) as Body
        const a = ann(`n${state.list.length}`, {
          title: b.title,
          body_md: b.body_md,
          group: b.group_id ? G1 : null,
          state: b.publish_at ? 'scheduled' : 'published',
          // With a zone (M7-T09): the wall clock read in it.
          publish_at: b.publish_at ? (zone ? wallToInstant(b.publish_at, zone) : '2026-12-02T07:30:00Z') : '2026-11-15T10:00:00Z',
          published_at: b.publish_at ? null : '2026-11-15T10:00:00Z',
        })
        state.list = [a, ...state.list]
        return json(201, { announcement: a })
      },
      'PUT /app/classes/k/announcements/*': (init, url) => {
        if (state.fail) return apiError(state.fail.status, state.fail.code)
        const id = url.pathname.split('/').pop()!
        const b = JSON.parse(String(init!.body)) as Body
        state.list = state.list.map((a) =>
          a.id === id
            ? {
                ...a,
                title: b.title,
                body_md: b.body_md,
                edited_at: a.state === 'published' ? '2026-11-15T10:00:00Z' : null,
                // A scheduled one set to now is published.
                ...(a.state === 'scheduled' && b.publish_at === '' ? { state: 'published' as const, published_at: '2026-11-15T10:00:00Z', publish_at: '2026-11-15T10:00:00Z' } : {}),
              }
            : a,
        )
        return json(200, { announcement: state.list.find((a) => a.id === id) })
      },
      'DELETE /app/classes/k/announcements/*': (_init, url) => {
        if (state.fail) return apiError(state.fail.status, state.fail.code)
        const id = url.pathname.split('/').pop()!
        state.list = state.list.filter((a) => a.id !== id)
        return new Response(null, { status: 204 })
      },
    },
  })
  return { ...api, state }
}

const sent = (calls: ReturnType<typeof fakeApi>['calls'], key: string, i = 0) => JSON.parse(String(calls(key)[i]![1]!.body)) as Body

test('the professor lists, writes now to a group, schedules one, and every element has a testid', async () => {
  const { calls } = professor()
  const { container } = renderApp('/workspace/org-a/classes/k?tab=announcements')
  expect(await screen.findByTestId('announcements-a-a1-title')).toHaveTextContent('Annonce a1')
  expect(screen.getByTestId('class-tabs-tab-announcements')).toHaveTextContent('Annonces')
  expect(screen.getByTestId('announcements-a-a1-state')).toHaveTextContent('Publiée')
  expect(screen.getByTestId('announcements-a-a1-group')).toHaveTextContent('Toute la classe')
  expect(screen.getByTestId('announcements-a-a1-meta')).toHaveTextContent('Publiée le')
  expect(screen.getByTestId('announcements-a-a2-state')).toHaveTextContent('Programmée')
  expect(screen.getByTestId('announcements-a-a2-group')).toHaveTextContent('TD · G1')
  expect(screen.getByTestId('announcements-a-a2-meta')).toHaveTextContent('Prévue le')
  expect(await screen.findByTestId('announcements-a-a1-body')).toHaveTextContent('Texte a1')
  expect(screen.queryByTestId('announcements-a-a1-edited')).not.toBeInTheDocument()

  // Now, to one group. While the form is open nothing else opens one.
  fireEvent.click(screen.getByTestId('announcements-new'))
  expect(screen.getByTestId('announcements-form-submit')).toBeDisabled()
  expect(screen.getByTestId('announcements-form-name')).toHaveFocus()
  expect(screen.getByTestId('announcements-new')).toBeDisabled()
  expect(screen.getByTestId('announcements-a-a1-edit')).toBeDisabled()
  expect(screen.getByTestId('announcements-a-a1-delete')).toBeDisabled()
  fireEvent.change(screen.getByTestId('announcements-form-name'), {
    target: { value: 'Salle changée' },
  })
  fireEvent.change(await screen.findByTestId('announcements-form-body'), {
    target: { value: 'En **B12**.' },
  })
  await screen.findByTestId('announcements-form-group-option-g1')
  fireEvent.change(screen.getByTestId('announcements-form-group'), {
    target: { value: 'g1' },
  })
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
  expect(screen.getByTestId('announcements-form-submit')).toHaveTextContent('Publier')
  fireEvent.click(screen.getByTestId('announcements-form-submit'))
  await waitFor(() => expect(screen.queryByTestId('announcements-form')).not.toBeInTheDocument())
  expect(screen.getByTestId('announcements-a-a1-edit')).toBeEnabled()
  expect(sent(calls, 'POST /app/classes/k/announcements')).toEqual({
    title: 'Salle changée',
    body_md: 'En **B12**.',
    group_id: 'g1',
    publish_at: '',
  })
  expect(await screen.findByTestId('announcements-a-n2-title')).toHaveTextContent('Salle changée')
  expect(await screen.findByText('Annonce publiée.')).toBeInTheDocument()

  // Scheduled, to the whole class: the date is required, in the org's zone.
  fireEvent.click(screen.getByTestId('announcements-new'))
  fireEvent.change(screen.getByTestId('announcements-form-name'), {
    target: { value: 'Partiel' },
  })
  fireEvent.change(screen.getByTestId('announcements-form-when'), {
    target: { value: 'scheduled' },
  })
  expect(screen.getByTestId('announcements-form-date-label')).toHaveTextContent('Africa/Casablanca')
  expect(screen.getByTestId('announcements-form-submit')).toBeDisabled()
  fireEvent.change(screen.getByTestId('announcements-form-date'), {
    target: { value: '2026-12-02T08:30' },
  })
  expect(screen.getByTestId('announcements-form-submit')).toHaveTextContent('Programmer')
  fireEvent.click(screen.getByTestId('announcements-form-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/announcements')).toHaveLength(2))
  expect(sent(calls, 'POST /app/classes/k/announcements', 1)).toEqual({
    title: 'Partiel',
    body_md: '',
    group_id: null,
    publish_at: '2026-12-02T08:30',
  })
  expect(await screen.findByTestId('announcements-a-n3-state')).toHaveTextContent('Programmée')
  expect(await screen.findByText(/Annonce programmée pour le/)).toBeInTheDocument()
})

test('a published one keeps its group and date: they are locked and sent unchanged; marked "modifiée" after', async () => {
  const { calls } = professor({ list: [ann('a1', { group: G1 })] })
  renderApp('/workspace/org-a/classes/k?tab=announcements')
  fireEvent.click(await screen.findByTestId('announcements-a-a1-edit'))
  expect(screen.getByTestId('announcements-form-title')).toHaveTextContent('Modifier l’annonce')
  expect(screen.getByTestId('announcements-form-name')).toHaveValue('Annonce a1')
  expect(screen.getByTestId('announcements-form-group')).toBeDisabled()
  expect(screen.getByTestId('announcements-form-group')).toHaveValue('g1')
  expect(screen.getByTestId('announcements-form-when')).toBeDisabled()
  expect(screen.queryByTestId('announcements-form-date')).not.toBeInTheDocument()
  expect(screen.getByTestId('announcements-form-locked')).toHaveTextContent('ne changent plus')
  fireEvent.change(screen.getByTestId('announcements-form-name'), {
    target: { value: 'Annonce a1 (corrigée)' },
  })
  fireEvent.click(screen.getByTestId('announcements-form-submit'))
  await waitFor(() => expect(screen.getByTestId('announcements-a-a1-title')).toHaveTextContent('Annonce a1 (corrigée)'))
  expect(sent(calls, 'PUT /app/classes/k/announcements/a1')).toEqual({
    title: 'Annonce a1 (corrigée)',
    body_md: 'Texte **a1**',
    group_id: 'g1',
    publish_at: '',
  })
  expect(screen.getByTestId('announcements-a-a1-edited')).toHaveTextContent('modifiée')
})

// The tab in an org far from UTC (M7-T09): the professor's org zone comes
// from their org list, as in the app; the default zone (Casablanca) would
// show and send the UTC clock.
test('a scheduled one opens with its date as the org wall clock and sends it back unchanged (Honolulu, UTC−10)', async () => {
  const { calls } = inZone(professor({ list: [ann('a2', { state: 'scheduled', publish_at: '2026-12-01T19:00:00Z', published_at: null })] }), 'Pacific/Honolulu')
  renderApp('/workspace/org-a/classes/k?tab=announcements')
  fireEvent.click(await screen.findByTestId('announcements-a-a2-edit'))
  expect(screen.getByTestId('announcements-form-when')).toHaveValue('scheduled')
  expect(screen.getByTestId('announcements-form-group')).not.toBeDisabled()
  expect(screen.getByTestId('announcements-form-date-label')).toHaveTextContent('Pacific/Honolulu')
  // 19:00 UTC is 09:00 in Honolulu.
  expect(screen.getByTestId('announcements-form-date')).toHaveValue('2026-12-01T09:00')
  expect(screen.getByTestId('announcements-a-a2-state')).toHaveTextContent('Programmée')
  fireEvent.click(screen.getByTestId('announcements-form-submit'))
  await waitFor(() => expect(calls('PUT /app/classes/k/announcements/a2')).toHaveLength(1))
  // The same wall clock goes back: the server keeps the date (no publish_at_past).
  expect(sent(calls, 'PUT /app/classes/k/announcements/a2').publish_at).toBe('2026-12-01T09:00')
  expect(await screen.findByText('Annonce enregistrée.')).toBeInTheDocument()
})

test('a new one scheduled in a Pacific/Honolulu org: 09:00 there is sent, named in the label, and listed as 09:00', async () => {
  const { calls } = inZone(professor({ list: [], zone: 'Pacific/Honolulu' }), 'Pacific/Honolulu')
  renderApp('/workspace/org-a/classes/k?tab=announcements')
  fireEvent.click(await screen.findByTestId('announcements-new'))
  fireEvent.change(screen.getByTestId('announcements-form-name'), { target: { value: 'Partiel' } })
  fireEvent.change(screen.getByTestId('announcements-form-when'), { target: { value: 'scheduled' } })
  expect(screen.getByTestId('announcements-form-date-label')).toHaveTextContent('Pacific/Honolulu')
  fireEvent.change(screen.getByTestId('announcements-form-date'), { target: { value: '2026-12-02T09:00' } })
  fireEvent.click(screen.getByTestId('announcements-form-submit'))
  await waitFor(() => expect(calls('POST /app/classes/k/announcements')).toHaveLength(1))
  expect(sent(calls, 'POST /app/classes/k/announcements').publish_at).toBe('2026-12-02T09:00')
  // Stored as 19:00 UTC; listed as 09:00 Honolulu.
  expect(await screen.findByTestId('announcements-a-n0-meta')).toHaveTextContent('Prévue le 02/12/2026 09:00')
})

test('a scheduled one set to "Maintenant" is published: the toast says so', async () => {
  const { calls } = professor({ list: [ann('a2', { state: 'scheduled', publish_at: '2026-12-01T09:00:00Z', published_at: null })] })
  renderApp('/workspace/org-a/classes/k?tab=announcements')
  fireEvent.click(await screen.findByTestId('announcements-a-a2-edit'))
  fireEvent.change(screen.getByTestId('announcements-form-when'), { target: { value: 'now' } })
  fireEvent.click(screen.getByTestId('announcements-form-submit'))
  await waitFor(() => expect(calls('PUT /app/classes/k/announcements/a2')).toHaveLength(1))
  expect(sent(calls, 'PUT /app/classes/k/announcements/a2').publish_at).toBe('')
  expect(await screen.findByText('Annonce publiée.')).toBeInTheDocument()
  expect(await screen.findByTestId('announcements-a-a2-state')).toHaveTextContent('Publiée')
})

test('"Modifier" brings the form into view with its title focused', async () => {
  professor()
  const scroll = vi.fn()
  Element.prototype.scrollIntoView = scroll
  try {
    renderApp('/workspace/org-a/classes/k?tab=announcements')
    fireEvent.click(await screen.findByTestId('announcements-a-a2-edit'))
    expect(scroll.mock.contexts).toContain(screen.getByTestId('announcements-form'))
    expect(screen.getByTestId('announcements-form-name')).toHaveFocus()
    expect(screen.getByTestId('announcements-a-a2-delete')).toBeDisabled()
    fireEvent.click(screen.getByTestId('announcements-form-cancel'))
    expect(screen.getByTestId('announcements-a-a2-delete')).toBeEnabled()
  } finally {
    delete (Element.prototype as Partial<Element>).scrollIntoView
  }
})

test.each([
  ['publish_at_past', 400, 'Cette date est passée'],
  ['invalid_title', 400, 'Le titre est obligatoire'],
  ['invalid_group', 400, 'Ce groupe n’existe plus'],
  ['invalid_body', 400, 'Le texte dépasse 20 000 caractères'],
  ['invalid_publish_at', 400, 'Date de publication invalide'],
  ['announcement_published', 409, 'déjà publiée'],
  ['class_read_only', 409, 'lecture seule'],
  ['read_only_impersonation', 403, 'pendant une consultation'],
])('the error %s is told in the form', async (code, status, text) => {
  const { state } = professor()
  state.fail = { status, code }
  renderApp('/workspace/org-a/classes/k?tab=announcements')
  fireEvent.click(await screen.findByTestId('announcements-new'))
  fireEvent.change(screen.getByTestId('announcements-form-name'), {
    target: { value: 'X' },
  })
  fireEvent.click(screen.getByTestId('announcements-form-submit'))
  expect(await screen.findByTestId('announcements-form-error')).toHaveTextContent(text)
  expect(screen.getByTestId('announcements-form')).toBeInTheDocument()
})

test('delete asks first (no browser confirm), then the announcement is gone', async () => {
  const { calls } = professor()
  const confirm = vi.spyOn(window, 'confirm')
  renderApp('/workspace/org-a/classes/k?tab=announcements')
  fireEvent.click(await screen.findByTestId('announcements-a-a2-delete'))
  expect(await screen.findByTestId('announcements-delete-text')).toHaveTextContent('Elle ne sera jamais publiée')
  fireEvent.click(screen.getByTestId('announcements-delete-cancel'))
  expect(calls('DELETE /app/classes/k/announcements/a2')).toHaveLength(0)
  fireEvent.click(screen.getByTestId('announcements-a-a1-delete'))
  expect(await screen.findByTestId('announcements-delete-text')).toHaveTextContent('Les étudiants ne la verront plus')
  fireEvent.click(screen.getByTestId('announcements-delete-confirm'))
  await waitFor(() => expect(screen.queryByTestId('announcements-a-a1')).not.toBeInTheDocument())
  expect(calls('DELETE /app/classes/k/announcements/a1')).toHaveLength(1)
  expect(screen.getByTestId('announcements-a-a2')).toBeInTheDocument()
  expect(confirm).not.toHaveBeenCalled()
})

test('an edit of an announcement deleted meanwhile says it no longer exists', async () => {
  const { state } = professor()
  renderApp('/workspace/org-a/classes/k?tab=announcements')
  fireEvent.click(await screen.findByTestId('announcements-a-a1-edit'))
  state.fail = { status: 404, code: 'not_found' }
  fireEvent.click(screen.getByTestId('announcements-form-submit'))
  expect(await screen.findByTestId('announcements-form-error')).toHaveTextContent('Cette annonce n’existe plus.')
})

test.each([
  ['class_read_only', 409, 'lecture seule'],
  ['not_found', 404, 'Cette annonce n’existe plus.'],
])('a failed delete (%s) is told in the dialog and the list is read again', async (code, status, text) => {
  const { state, calls } = professor()
  renderApp('/workspace/org-a/classes/k?tab=announcements')
  fireEvent.click(await screen.findByTestId('announcements-a-a1-delete'))
  state.fail = { status, code }
  const before = calls('GET /app/classes/k/announcements').length
  fireEvent.click(await screen.findByTestId('announcements-delete-confirm'))
  expect(await screen.findByTestId('announcements-delete-error')).toHaveTextContent(text)
  await waitFor(() => expect(calls('GET /app/classes/k/announcements').length).toBeGreaterThan(before))
  expect(screen.getByTestId('announcements-delete')).toHaveAttribute('open')
})

test('"Afficher plus" reads the next page', async () => {
  const { calls } = professor({ list: [ann('a1')], more: [ann('a0', { publish_at: '2026-11-01T09:00:00Z' })] })
  renderApp('/workspace/org-a/classes/k?tab=announcements')
  expect(await screen.findByTestId('announcements-a-a1')).toBeInTheDocument()
  expect(screen.queryByTestId('announcements-a-a0')).not.toBeInTheDocument()
  fireEvent.click(screen.getByTestId('announcements-more'))
  expect(await screen.findByTestId('announcements-a-a0')).toBeInTheDocument()
  expect(screen.queryByTestId('announcements-more')).not.toBeInTheDocument()
  expect(new URL(String(calls('GET /app/classes/k/announcements').at(-1)![0]), 'http://x').searchParams.get('before')).toBe('p2')
})

test('a list that fails to load shows the generic error, never "no longer exists"', async () => {
  const { state } = professor()
  state.failList = true
  renderApp('/workspace/org-a/classes/k?tab=announcements')
  // The class page loads; only the list fails.
  const error = await screen.findByTestId('announcements-error')
  expect(error).toHaveTextContent('Une erreur est survenue.')
  expect(error).not.toHaveTextContent('n’existe plus')
})

/** Switches to Arabic with the header's toggle, runs `check`, and back to French (the choice persists). */
async function inArabic(toggle: string, check: () => Promise<void> | void, ready?: string) {
  fireEvent.click(await screen.findByTestId(toggle))
  await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
  // The switch resets the queries (NAMES.md decision 6): the screen reloads before it is read.
  if (ready) await screen.findByTestId(ready)
  try {
    await check()
  } finally {
    fireEvent.click(screen.getByTestId(toggle))
    await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'ltr'))
  }
}

test("the professor's tab in Arabic", async () => {
  professor()
  const { container } = renderApp('/workspace/org-a/classes/k?tab=announcements')
  await screen.findByTestId('announcements-a-a1-state')
  await inArabic('prof-shell-topbar-language', () => {
    expect(screen.getByTestId('announcements-title')).toHaveTextContent('الإعلانات')
    expect(screen.getByTestId('announcements-a-a1-state')).toHaveTextContent('منشور')
    expect(screen.getByTestId('announcements-a-a2-state')).toHaveTextContent('مبرمج')
    expect(screen.getByTestId('announcements-a-a1-group')).toHaveTextContent('القسم كله')
    fireEvent.click(screen.getByTestId('announcements-new'))
    expect(screen.getByTestId('announcements-form-title')).toHaveTextContent('إعلان جديد')
    expect(screen.getByTestId('announcements-form-submit')).toHaveTextContent('نشر')
    expectEveryElementHasTestId(container)
  }, 'announcements-a-a1-state')
})

test.each([
  ['an archived class', { archived: true }],
  ['an impersonation', { account: { ...PROF, impersonator_id: 'admin-1' } }],
])('read only on %s: the list, no writing', async (_name, opts) => {
  professor(opts)
  const { container } = renderApp('/workspace/org-a/classes/k?tab=announcements')
  expect(await screen.findByTestId('announcements-a-a1-title')).toBeInTheDocument()
  expect(screen.queryByTestId('announcements-new')).not.toBeInTheDocument()
  expect(screen.queryByTestId('announcements-a-a1-edit')).not.toBeInTheDocument()
  expect(screen.queryByTestId('announcements-a-a1-delete')).not.toBeInTheDocument()
  expect(screen.queryByTestId('announcements-a-a1-actions')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
})

test('an empty list', async () => {
  professor({ list: [] })
  renderApp('/workspace/org-a/classes/k?tab=announcements')
  expect(await screen.findByTestId('announcements-empty')).toHaveTextContent('Aucune annonce')
})

test("another professor's class: the class page is not found", async () => {
  fakeApi({
    account: PROF,
    routes: { 'GET /app/classes/k': () => apiError(404, 'not_found') },
  })
  renderApp('/workspace/org-a/classes/k?tab=announcements')
  expect(await screen.findByTestId('class-missing')).toBeInTheDocument()
  expect(screen.queryByTestId('announcements')).not.toBeInTheDocument()
})

// --- The student ---

const MYCLASS = {
  member_id: 'm1',
  class_id: 'k1',
  title: 'L3 Info',
  professor_name: 'Nadia Prof',
  status: 'active',
  joined_at: '',
  groups: [G1],
  read_only: false,
  timezone: 'Africa/Casablanca',
}
const mine = (id: string, over: Partial<MyAnnouncement> = {}): MyAnnouncement => ({
  id,
  group: null,
  title: `Annonce ${id}`,
  body_md: `Texte de ${id}`,
  published_at: '2026-11-10T09:00:00Z',
  edited_at: null,
  ...over,
})

function student(pages: MyAnnouncement[][]) {
  const state = { pages }
  const api = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [MYCLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: MYCLASS }),
      'GET /app/me/classes/k1/syllabus': () =>
        json(200, {
          syllabus: { course_title: 'C', syllabus_md: '', updated_at: '' },
        }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes: [] }),
      'GET /app/me/classes/k1/quiz-results': () => json(200, { results: [] }),
      'GET /app/me/classes/k1/labs': () => json(200, { labs: [] }),
      'GET /app/me/classes/k1/assignments': () => json(200, { assignments: [], server_time: '' }),
      'GET /app/me/classes/k1/attendance': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/justifications': () => json(200, { records: [] }),
      'GET /app/me/classes/k1/grades': () =>
        json(200, {
          rules: {},
          categories: [],
          columns: [],
          final_ready: false,
          final: null,
          passed: null,
          server_time: '',
        }),
      'GET /app/me/classes/k1/announcements': (_init, url) => {
        const i = Number(url.searchParams.get('before') || 0)
        return json(200, {
          announcements: state.pages[i] ?? [],
          next: i + 1 < state.pages.length ? String(i + 1) : '',
        })
      },
    },
  })
  // After the spread: fakeApi has its own `state` (the account).
  return { ...api, state }
}

test('the student reads the announcements newest first, "modifiée", the group, more on demand, live', async () => {
  const { state, calls } = student([
    [
      mine('b2', {
        group: G1,
        edited_at: '2026-11-12T09:00:00Z',
        body_md: 'Salle **B12**',
      }),
      mine('b1'),
    ],
    [mine('b0')],
  ])
  const { app, container } = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-announcements-title')).toHaveTextContent('Annonces')
  const titles = () => screen.getAllByTestId(/^student-announcement-b\d-title$/).map((e) => e.textContent)
  expect(titles()).toEqual(['Annonce b2', 'Annonce b1'])
  expect(screen.getByTestId('student-announcement-b2-group')).toHaveTextContent('TD · G1')
  expect(screen.getByTestId('student-announcement-b1-group')).toHaveTextContent('Toute la classe')
  expect(screen.getByTestId('student-announcement-b2-edited')).toHaveTextContent('modifiée')
  expect(screen.queryByTestId('student-announcement-b1-edited')).not.toBeInTheDocument()
  expect(await screen.findByTestId('student-announcement-b2-body')).toHaveTextContent('Salle B12')
  expect(screen.getByTestId('student-announcements')).toHaveAttribute('id', 'announcements')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('student-announcements-more'))
  await waitFor(() => expect(titles()).toEqual(['Annonce b2', 'Annonce b1', 'Annonce b0']))
  expect(screen.queryByTestId('student-announcements-more')).not.toBeInTheDocument()

  // Live: a new one published on the class's topic; a deleted one goes.
  state.pages = [[mine('b3'), mine('b2', { group: G1 }), mine('b1')], [mine('b0')]]
  const before = calls('GET /app/me/classes/k1/announcements').length
  act(() =>
    events.apply(
      {
        type: 'announcement.published',
        topic: 'class:k1',
        seq: 4,
        ts: '',
        data: { announcement: 'b3' },
      },
      app.queryClient,
    ),
  )
  await waitFor(() => expect(calls('GET /app/me/classes/k1/announcements').length).toBeGreaterThan(before))
  await waitFor(() => expect(titles()[0]).toBe('Annonce b3'))
  state.pages = [[mine('b2', { group: G1 }), mine('b1')], [mine('b0')]]
  act(() =>
    events.apply(
      {
        type: 'announcement.deleted',
        topic: 'class:k1',
        seq: 5,
        ts: '',
        data: { announcement: 'b3' },
      },
      app.queryClient,
    ),
  )
  await waitFor(() => expect(screen.queryByTestId('student-announcement-b3')).not.toBeInTheDocument())
})

test("the bell's link (#announcements) scrolls the class page to the card once drawn", async () => {
  student([[mine('b1')]])
  const scroll = vi.fn()
  Element.prototype.scrollIntoView = scroll
  try {
    renderApp('/home/classes/k1#announcements')
    const card = await screen.findByTestId('student-announcements')
    await waitFor(() => expect(scroll.mock.contexts).toContain(card))
  } finally {
    delete (Element.prototype as Partial<Element>).scrollIntoView
  }
})

test("the student's card in Arabic", async () => {
  student([[mine('b2', { group: G1, edited_at: '2026-11-12T09:00:00Z' })], [mine('b1')]])
  const { container } = renderApp('/home/classes/k1')
  await screen.findByTestId('student-announcements-title')
  await inArabic('student-class-shell-topbar-language', () => {
    expect(screen.getByTestId('student-announcements-title')).toHaveTextContent('الإعلانات')
    expect(screen.getByTestId('student-announcement-b2-edited')).toHaveTextContent('معدَّل')
    expect(screen.getByTestId('student-announcement-b2-group')).toHaveTextContent('أعمال موجهة · G1')
    expect(screen.getByTestId('student-announcements-more')).toHaveTextContent('عرض المزيد')
    expectEveryElementHasTestId(container)
  }, 'student-announcements-title')
})

test('the student with no announcement sees the empty card', async () => {
  student([[]])
  renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-announcements-empty')).toHaveTextContent('Aucune annonce pour l’instant.')
  expect(screen.queryByTestId('student-announcements-more')).not.toBeInTheDocument()
})

test("the professor's open tab refetches when the sweeper publishes", async () => {
  const { state } = professor({
    list: [ann('a2', { state: 'scheduled', published_at: null })],
  })
  const { app } = renderApp('/workspace/org-a/classes/k?tab=announcements')
  expect(await screen.findByTestId('announcements-a-a2-state')).toHaveTextContent('Programmée')
  state.list = [ann('a2')]
  act(() =>
    events.apply(
      {
        type: 'announcement.published',
        topic: 'class:k',
        seq: 2,
        ts: '',
        data: { announcement: 'a2' },
      },
      app.queryClient,
    ),
  )
  await waitFor(() => expect(screen.getByTestId('announcements-a-a2-state')).toHaveTextContent('Publiée'))
})
