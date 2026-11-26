import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'

// The student app shell (M1-T06): Classes · Grades · Me, the classes home
// and the student's class page.

const STUDENT: Account = {
  ...PROFESSOR,
  id: 's1',
  kind: 'student',
  email: 'amina@etu.test',
  display_name: 'Amina',
  active_org_id: 'org-a',
  email_verified: true,
}
const TD2 = { id: 'g1', kind: 'td' as const, name: 'TD2' }
const ACTIVE = {
  member_id: 'm1',
  class_id: 'k1',
  title: 'L3 Info',
  professor_name: 'Nadia Prof',
  status: 'active',
  joined_at: '2026-10-31T10:00:00Z',
  groups: [TD2],
  timezone: 'Africa/Casablanca',
}
const PENDING = {
  member_id: 'm2',
  class_id: 'k2',
  title: 'L2 Réseaux',
  professor_name: 'Omar Prof',
  status: 'pending',
  joined_at: '2026-10-31T11:00:00Z',
  groups: [],
  read_only: false,
  timezone: 'Africa/Casablanca',
}

test('the classes home: cards with group and status open the class page; the tabs lead to Grades and Me', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [ACTIVE, PENDING] }),
      'GET /app/me/classes/k1': () => json(200, { class: ACTIVE }),
      'GET /app/me/classes/k1/grades': () =>
        json(200, { rules: { scale: 20, pass_mark: 10 }, categories: [], columns: [], final_ready: false, final: null, passed: null, server_time: '2026-11-01T10:00:00Z' }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
    },
  })
  const { container } = renderApp('/home')
  expect(await screen.findByTestId('home-class-title-k1')).toHaveTextContent('L3 Info')
  expect(screen.getByTestId('home-header-title')).toHaveTextContent('Mes classes')
  expect(screen.getByTestId('home-class-groups-k1-g1')).toHaveTextContent('TD TD2')
  expect(screen.getByTestId('home-class-groups-k1-g1')).toHaveAttribute('title', 'TD')
  expect(screen.queryByTestId('home-class-groups-k2')).not.toBeInTheDocument()
  expect(screen.getByTestId('home-class-status-k2')).toHaveTextContent('En attente')
  expect(screen.getByTestId('home-join')).toHaveAttribute('href', '/join')
  // The entries in the bottom nav (phones) and the icon rail (from 768px), Classes current.
  const bar = screen.getByTestId('home-shell-tabbar')
  expect(
    within(bar)
      .getAllByRole('link')
      .map((a) => a.getAttribute('href')),
  ).toEqual(['/home', '/home/grades', '/home/calendar', '/account']) // no project, no PhD record (PX-T07)
  expect(screen.getByTestId('home-shell-tabbar-item-classes')).toHaveAttribute('aria-current', 'page')
  expect(screen.getByTestId('home-shell-rail-item-grades')).toBeInTheDocument()
  expect(screen.queryByTestId('home-shell-menu')).not.toBeInTheDocument() // no drawer menu button any more
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('home-class-link-k1'))
  expect(await screen.findByTestId('student-class-header-title')).toHaveTextContent('L3 Info')
  expect(screen.getByTestId('student-class-header-description')).toHaveTextContent('Nadia Prof')
  expect(screen.getByTestId('student-class-groups-g1')).toHaveTextContent('TD2')
  // Attendance and grades are mounted at once, not after the syllabus and the materials (M2-T10a).
  expect(screen.getByTestId('student-class-section-attendance')).toBeInTheDocument()
  // One heading per section; no nested empty-state headings.
  await screen.findByTestId('student-materials-title')
  expect(screen.getAllByRole('heading', { level: 2 }).map((h) => h.textContent)).toEqual(['Annonces', 'Supports', 'Présence', 'Notes'])
  expect(screen.getByTestId('student-class-section-attendance-title')).toHaveTextContent('Présence')
  expect(screen.getByTestId('student-class-shell-tabbar-item-classes')).toHaveAttribute('aria-current', 'page')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('student-class-shell-tabbar-item-grades'))
  // The Grades tab (M3-T17): the enrolled class (not the pending one), nothing published yet.
  expect(await screen.findByTestId('grades-k1-none')).toHaveTextContent('Aucune note publiée pour l’instant.')
  expect(screen.getByTestId('grades-class-k1-link')).toHaveAttribute('href', '/home/classes/k1')
  expect(screen.queryByTestId('grades-class-k2')).not.toBeInTheDocument()
  expect(screen.getByTestId('grades-shell-tabbar-item-grades')).toHaveAttribute('aria-current', 'page')

  // Me is the account page, in the student shell.
  fireEvent.click(screen.getByTestId('grades-shell-tabbar-item-me'))
  expect(await screen.findByTestId('account-header')).toBeInTheDocument()
  expect(screen.getByTestId('account-shell-tabbar-item-me')).toHaveAttribute('aria-current', 'page')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)
})

test('a pending class shows only its header and a note; a class that is not theirs is not found', async () => {
  const asked: string[] = []
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes/k2': () => json(200, { class: PENDING }),
      'GET /app/me/classes/zz': () => apiError(404, 'not_found'),
      // A pending member does not ask for these (M2-T10a).
      'GET /app/me/classes/k2/syllabus': () => {
        asked.push('syllabus')
        return apiError(404, 'not_found')
      },
      'GET /app/me/classes/k2/materials': () => {
        asked.push('materials')
        return apiError(404, 'not_found')
      },
    },
  })
  const { unmount } = renderApp('/home/classes/k2')
  expect(await screen.findByTestId('student-class-pending')).toHaveTextContent('attend la validation')
  expect(screen.getByTestId('student-class-status')).toHaveTextContent('En attente')
  expect(screen.queryByTestId('student-class-sections')).not.toBeInTheDocument()
  expect(screen.queryByTestId('student-class-content-loading')).not.toBeInTheDocument()
  expect(asked).toEqual([])
  unmount()

  renderApp('/home/classes/zz')
  expect(await screen.findByRole('heading', { level: 1 })).toHaveTextContent('Classe introuvable')
  expect(screen.getByTestId('student-class-back')).toHaveAttribute('href', '/home')
})

test('removed while on the class page: it turns into "not found" live', async () => {
  let removed = false
  fakeApi({
    account: STUDENT,
    routes: { 'GET /app/me/classes/k1': () => (removed ? apiError(404, 'not_found') : json(200, { class: ACTIVE })) },
  })
  const { sockets } = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-class-sections')).toBeInTheDocument()
  await waitFor(() => expect(sockets.sockets).toHaveLength(1))
  act(() => sockets.last.accept(['user:s1', 'class:k1']))
  removed = true
  act(() => sockets.last.receive({ type: 'membership.changed', topic: 'user:s1', seq: 1, data: { class: 'k1', status: 'removed' } }))
  expect(await screen.findByTestId('student-class-missing')).toBeInTheDocument()
})

test('Arabic: the shell is right-to-left and the tabs are translated', async () => {
  fakeApi({ account: STUDENT, routes: { 'GET /app/me/classes': () => json(200, { classes: [] }) } })
  renderApp('/home')
  expect(await screen.findByTestId('home-classes-empty')).toBeInTheDocument()
  // The skip link (M8-T07) leads, in both languages.
  expect(screen.getByTestId('home-shell-skip')).toHaveTextContent('Aller au contenu')
  fireEvent.click(screen.getByTestId('home-shell-topbar-language'))
  expect(document.documentElement).toHaveAttribute('dir', 'rtl')
  expect(screen.getByTestId('home-shell-skip')).toHaveTextContent('الانتقال إلى المحتوى')
  // The bar is a flow-column grid: RTL mirrors it, Classes at the right.
  expect(screen.getByTestId('home-shell-tabbar')).toHaveClass('grid-flow-col')
  expect(screen.getByTestId('home-shell-tabbar-item-grades')).toHaveTextContent('النقط')
  expect(screen.getByTestId('home-shell-tabbar-item-me')).toHaveTextContent('أنا')
  fireEvent.click(screen.getByTestId('home-shell-topbar-language'))
  expect(document.documentElement).toHaveAttribute('dir', 'ltr')
})

test('a professor on the account page keeps the professor shell', async () => {
  fakeApi({ account: PROFESSOR, routes: { 'GET /app/me/sessions': () => json(200, { sessions: [] }) } })
  renderApp('/account')
  expect(await screen.findByTestId('account-header')).toBeInTheDocument()
  // A professor's account page: home and account entries, not the student's four tabs.
  expect(screen.getByTestId('account-shell-rail-item-home')).toBeInTheDocument()
  expect(screen.getByTestId('account-shell-rail-item-account')).toHaveAttribute('aria-current', 'page')
  expect(screen.queryByTestId('account-shell-rail-item-grades')).not.toBeInTheDocument()
})

test('the class page shows the course syllabus, folded, rendered when opened (M2-T01, M2-T10a)', async () => {
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes/k1': () => json(200, { class: { ...ACTIVE, read_only: false, timezone: 'Africa/Casablanca' } }),
      'GET /app/me/classes/k1/syllabus': () =>
        json(200, {
          syllabus: { course_title: 'Algo', syllabus_md: '## Semaine 1\n\n[Moodle](https://moodle.test) <script>alert(1)</script>', updated_at: '' },
        }),
      'GET /app/me/classes/k1/attendance': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/justifications': () => json(200, { records: [] }),
    },
  })
  const { container } = renderApp('/home/classes/k1')
  // Folded by default: the materials list stays near the top on a phone.
  expect(await screen.findByTestId('student-class-syllabus')).not.toHaveAttribute('open')
  expect(screen.queryByTestId('student-class-syllabus-body')).toBeNull()
  fireEvent.click(screen.getByTestId('student-class-syllabus-title'))
  const content = await screen.findByTestId('student-class-syllabus-content')
  expect(content.querySelector('h2')).toHaveTextContent('Semaine 1')
  expect(content.querySelector('a')).toHaveAttribute('rel', 'noopener noreferrer')
  expect(content.querySelector('script')).toBeNull()
  expectEveryElementHasTestId(container)
})

test('materials (M2-T07): released sections with their items; done toggles; a page opens in the reader; content.released and content.updated refetch', async () => {
  const page = { id: 'i1', kind: 'page', title: 'Bienvenue', url: null, file: null, done: false }
  const file = {
    id: 'i2',
    kind: 'file',
    title: 'Polycopié',
    url: null,
    file: { id: 'f1', name: 'poly.pdf', mime: 'application/pdf', size: 20480, url: '/app/files/f1' },
    done: true,
  }
  const link = { id: 'i3', kind: 'link', title: 'Wikipédia', url: 'https://fr.wikipedia.org', file: null, done: false }
  let sections: unknown[] = [{ id: 's1', title: 'Introduction', items: [page, file], chapters: [{ id: 'c1', title: 'Histoire', items: [link] }] }]
  const puts: unknown[] = []
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [{ ...ACTIVE, read_only: false, timezone: 'Africa/Casablanca' }] }),
      'GET /app/me/classes/k1': () => json(200, { class: { ...ACTIVE, read_only: false, timezone: 'Africa/Casablanca' } }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections }),
      'PUT /app/me/classes/k1/items/i1/done': (init) => {
        puts.push(JSON.parse(String(init?.body)))
        return json(200, { done: true })
      },
      'GET /app/me/classes/k1/items/i1': () => json(200, { item: { ...page, section: 'Introduction', body_md: '# Bonjour' } }),
    },
  })
  const { container, app } = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-materials-section-s1-title')).toHaveTextContent('Introduction')
  expect(screen.getByTestId('student-materials-section-s1-progress')).toHaveTextContent('1/3')
  expect(screen.getByTestId('student-materials-chapter-c1-title')).toHaveTextContent('Histoire')
  expect(screen.getByTestId('student-item-i2-open')).toHaveAttribute('href', '/app/files/f1')
  expect(screen.getByTestId('student-item-i2-open')).toHaveAttribute('target', '_blank')
  expect(screen.getByTestId('student-item-i3-open')).toHaveAttribute('href', 'https://fr.wikipedia.org')
  expect(screen.getByTestId('student-item-i2-done')).toHaveAttribute('aria-pressed', 'true')
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  fireEvent.click(screen.getByTestId('student-item-i1-done'))
  await waitFor(() => expect(screen.getByTestId('student-item-i1-done')).toHaveAttribute('aria-pressed', 'true'))
  expect(puts).toEqual([{ done: true }])
  expect(screen.getByTestId('student-materials-section-s1-progress')).toHaveTextContent('2/3')

  // A new section is released: the list follows without a reload.
  sections = [...sections, { id: 's2', title: 'Tris', items: [], chapters: [] }]
  const { events } = await import('../realtime/registry')
  act(() => events.apply({ type: 'content.released', topic: 'class:k1', ts: '', data: { section: 's2' } }, app.queryClient))
  expect(await screen.findByTestId('student-materials-section-s2-title')).toHaveTextContent('Tris')

  // The professor renamed a section (M2-T10a): content.updated, no payload.
  sections = sections.map((s) => (s && typeof s === 'object' && 'id' in s && s.id === 's2' ? { ...s, title: 'Tris rapides' } : s))
  act(() => events.apply({ type: 'content.updated', topic: 'class:k1', ts: '', data: {} }, app.queryClient))
  await waitFor(() => expect(screen.getByTestId('student-materials-section-s2-title')).toHaveTextContent('Tris rapides'))

  fireEvent.click(screen.getByTestId('student-item-i1-open'))
  expect(await screen.findByTestId('student-item-header-title')).toHaveTextContent('Bienvenue')
  expect(await screen.findByTestId('student-item-content')).toHaveTextContent('Bonjour')
})

// M10-T06b: a prerequisite item and the section it opens for this student.
test('materials (M10-T06b): the prerequisite shows a hint; a user-topic event with the class refetches the outline; another class does not', async () => {
  const gate = { id: 'i1', kind: 'page', title: 'Bienvenue', url: null, file: null, done: false, unlocks: true }
  let sections: unknown[] = [{ id: 's1', title: 'Introduction', items: [gate], chapters: [] }]
  let opened = false
  let reads = 0
  fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [{ ...ACTIVE, read_only: false, timezone: 'Africa/Casablanca' }] }),
      'GET /app/me/classes/k1': () => json(200, { class: { ...ACTIVE, read_only: false, timezone: 'Africa/Casablanca' } }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/materials': () => {
        reads++
        return json(200, { sections })
      },
      'PUT /app/me/classes/k1/items/i1/done': () => {
        opened = true
        return json(200, { done: true })
      },
    },
  })
  const { container, app } = renderApp('/home/classes/k1')
  expect(await screen.findByTestId('student-item-i1-unlocks')).toHaveTextContent('Terminer cet élément ouvre la suite du cours.')
  // Nothing of the hidden section: no title, no date, no lock line.
  expect(screen.queryByTestId('student-materials-section-s2')).not.toBeInTheDocument()
  expectEveryElementHasTestId(container)
  expectNoDuplicateTestIds(container)

  // Another student's class (a payload of another class) changes nothing here.
  const { events } = await import('../realtime/registry')
  const before = reads
  act(() => events.apply({ type: 'content.released', topic: 'user:acc', ts: '', data: { class: 'other', section: 's2' } }, app.queryClient))
  await new Promise((r) => setTimeout(r, 20))
  expect(reads).toBe(before)

  // The server opens the section once the student is done; its event names the class on the user topic.
  sections = [...sections, { id: 's2', title: 'Tris', items: [], chapters: [] }]
  fireEvent.click(screen.getByTestId('student-item-i1-done'))
  await waitFor(() => expect(opened).toBe(true))
  act(() => events.apply({ type: 'content.released', topic: 'user:acc', ts: '', data: { class: 'k1', section: 's2' } }, app.queryClient))
  expect(await screen.findByTestId('student-materials-section-s2-title')).toHaveTextContent('Tris')

  // Un-marking closes it again (content.hidden on the user topic): the refetch shows the truth.
  sections = sections.slice(0, 1)
  act(() => events.apply({ type: 'content.hidden', topic: 'user:acc', ts: '', data: { class: 'k1', section: 's2' } }, app.queryClient))
  await waitFor(() => expect(screen.queryByTestId('student-materials-section-s2')).not.toBeInTheDocument())
})
