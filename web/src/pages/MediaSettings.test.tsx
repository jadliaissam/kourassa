// The logo and banner cards on the course page and in a class's settings
// (MD-T02); the org page's are in OrgsPage.test.tsx.
import { fireEvent, screen } from '@testing-library/react'
import { afterEach, vi } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { fakeCanvas } from '../test/fakeCanvas'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import type { SchoolClass } from '../workspace/classes-api'
import type { Course } from '../workspace/courses-api'

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const ORGS = [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }]
// The first render of a page in this file loads its lazy chunk.
const SLOW = { timeout: 10_000 }

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

const COURSE: Course = {
  id: 'algo', title: 'Algorithmique', description: '', language: 'fr', created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  syllabus_md: '', logo_url: null, banner_url: null,
}

const CLASS: SchoolClass = {
  id: 'k', title: 'Algo A', course_id: 'algo', semester_id: 's1', course_title: 'Algorithmique', semester_label: 'S1', join_code: 'ABCD2345',
  join_enabled: true, join_auto_approve: false, projector_show_names: true, default_session_minutes: 120,
  default_late_after_minutes: 10, qr_step_seconds: 20, grade_release: 'manual', archived_at: null, purge_at: null,
  created_at: '2026-10-30T10:00:00Z', updated_at: '2026-10-30T10:00:00Z',
  email: { announcements: false, grades: false, absence: false, activity: false, join_decisions: false }, absence_limit: null,
  logo_url: null, banner_url: null,
  media: { logo_url: null, logo_from: null, banner_url: 'https://bucket.example/course-banner', banner_from: 'course' },
}

const signed = (purpose: string) =>
  json(201, {
    file: { id: 'file-1', purpose, name: 'logo.webp', mime: 'image/webp', size: 4, url: '', created_at: '' },
    upload: { method: 'PUT', url: 'https://bucket.example/up/file-1', headers: { 'Content-Type': 'image/webp' }, expires_at: '' },
  })

function courseBackend(over: Partial<Course> = {}) {
  const course = { ...COURSE, ...over }
  const sent: unknown[] = []
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: ORGS }),
      'GET /app/courses/*': () => json(200, { course }),
      'POST /app/courses/algo/media/logo/upload': (init) => {
        sent.push(JSON.parse(String(init!.body)))
        return signed('course_logo')
      },
      'PUT /up/file-1': () => new Response(null, { status: 200 }),
      'PUT /app/courses/algo/media/logo': (init) => {
        sent.push(JSON.parse(String(init!.body)))
        course.logo_url = 'https://bucket.example/logo'
        return json(200, { course })
      },
      'DELETE /app/courses/algo/media/logo': () => {
        course.logo_url = null
        return json(200, { course })
      },
    },
  })
  return { ...api, sent }
}

const pick = (testId: string) => fireEvent.change(screen.getByTestId(testId), { target: { files: [new File(['x'], 'a.png', { type: 'image/png' })] } })

test('the course owner sets and removes the logo', async () => {
  fakeCanvas()
  const { sent } = courseBackend()
  const { container } = renderApp('/workspace/org-a/courses/algo')
  expect(await screen.findByTestId('course-logo-placeholder', {}, SLOW)).toHaveTextContent('Aucun logo')
  expect(screen.getByTestId('course-banner-placeholder')).toHaveTextContent('Aucune bannière')
  expect(screen.queryByTestId('course-logo-remove')).not.toBeInTheDocument()

  pick('course-logo-input')
  const img = await screen.findByTestId('course-logo-image')
  expect(img).toHaveAttribute('src', 'https://bucket.example/logo')
  expect(img).toHaveAttribute('alt', 'Logo de Algorithmique')
  expect(await screen.findByText('Logo enregistré.')).toBeInTheDocument()
  expect(sent).toEqual([{ name: 'logo.webp', size: 4 }, { file_id: 'file-1' }])
  expectNoDuplicateTestIds(container)
  expectEveryElementHasTestId(screen.getByTestId('course-media'))

  fireEvent.click(screen.getByTestId('course-logo-remove'))
  expect(await screen.findByTestId('course-logo-placeholder')).toBeInTheDocument()
})

test('a collaborator only sees the course images', async () => {
  courseBackend({ access: 'edit', owner: { id: 'p2', display_name: 'Pr. B' }, logo_url: 'https://bucket.example/logo' })
  renderApp('/workspace/org-a/courses/algo')
  expect(await screen.findByTestId('course-logo-image')).toBeInTheDocument()
  expect(screen.getByTestId('course-logo-note')).toHaveTextContent('Seul le propriétaire du cours')
  expect(screen.queryByTestId('course-logo-input')).not.toBeInTheDocument()
  expect(screen.queryByTestId('course-logo-remove')).not.toBeInTheDocument()
})

test('a picture too small for a banner is refused before any upload', async () => {
  const { source } = fakeCanvas()
  Object.assign(source, { width: 400, height: 400 })
  const { sent } = courseBackend()
  renderApp('/workspace/org-a/courses/algo')
  await screen.findByTestId('course-banner-input')
  pick('course-banner-input')
  expect(await screen.findByTestId('course-banner-error')).toHaveTextContent('au moins 900 × 300 px')
  expect(sent).toHaveLength(0)
})

function classBackend(over: Partial<SchoolClass> = {}) {
  const cls = { ...CLASS, ...over }
  return fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: ORGS }),
      'GET /app/classes/*': () => json(200, { class: cls }),
      'GET /app/classes/*/overview': () => apiError(500, 'internal'),
      'POST /app/classes/k/media/logo/upload': () => apiError(409, 'class_read_only'),
      'DELETE /app/classes/k/media/logo': () => {
        cls.logo_url = null
        return json(200, { class: cls })
      },
    },
  })
}

test("a class without its own banner shows the course's, with a link to the course", async () => {
  fakeCanvas()
  classBackend()
  renderApp('/workspace/org-a/classes/k?tab=settings')
  expect(await screen.findByTestId('class-banner-image', {}, SLOW)).toHaveAttribute('src', 'https://bucket.example/course-banner')
  expect(screen.getByTestId('class-banner-inherited-text')).toHaveTextContent('Bannière du cours')
  expect(screen.getByTestId('class-banner-course-link')).toHaveAttribute('href', '/workspace/org-a/courses/algo')
  expect(screen.queryByTestId('class-banner-remove')).not.toBeInTheDocument()
  expect(screen.queryByTestId('class-logo-inherited')).not.toBeInTheDocument()
  // A refusal of the server is explained on the card.
  pick('class-logo-input')
  expect(await screen.findByTestId('class-logo-error')).toHaveTextContent('lecture seule')
})

test('an archived class only lets an image be removed', async () => {
  classBackend({ archived_at: '2026-11-05T10:00:00Z', logo_url: 'https://bucket.example/logo' })
  renderApp('/workspace/org-a/classes/k?tab=settings')
  expect(await screen.findByTestId('class-logo-choose', {}, SLOW)).toBeDisabled()
  expect(screen.getByTestId('class-logo-note')).toHaveTextContent('seulement être retirée')
  fireEvent.click(screen.getByTestId('class-logo-remove'))
  expect(await screen.findByTestId('class-logo-placeholder')).toBeInTheDocument()
})
