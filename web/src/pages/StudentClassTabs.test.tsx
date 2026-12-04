import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, test, vi, afterEach, beforeEach } from 'vitest'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { DESKTOP_QUERY } from '../ui/useIsPhone'
import { studentClassTabOfHash, studentClassTabParam } from './student-class-tabs'

// The student class page's tabs (docs/specs/web-app.md, "Student class page
// tabs"): which tabs show, the URL and the anchors, the badges and the
// overview's "open now", the phone's section bar, and what stays mounted.

type Routes = NonNullable<NonNullable<Parameters<typeof fakeApi>[0]>['routes']>

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const CLASS = {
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
const QUIZ = {
  id: 'z1',
  title: 'Quiz SQL',
  state: 'open',
  opens_at: '2026-01-01T00:00:00Z',
  closes_at: '2099-01-01T00:00:00Z',
  extension_minutes: 0,
  time_limit_minutes: null,
  max_attempts: 2,
  attempts_used: 0,
  questions: 3,
  attempt_id: null,
  attempt_deadline_at: null,
}
const ASSIGNMENT = { id: 'a1', title: 'Rapport', max_points: 20, opens_at: null, closes_at: '2099-01-01T00:00:00Z', body_md: '', submission: null }
const LAB = { id: 'l1', kind: 'normal', title: 'TP 1', state: 'open', opens_at: null, closes_at: null, exercises: 1 }
const SESSION = { id: 'se1', group_name: '', group_kind: '', opened_at: null, ends_at: '2099-01-01T00:00:00Z', late_after_minutes: 10, check_in: null }
const CHAT = { class_enabled: true, dm_enabled: true, read_only: '', channels: [{ id: 'ch1', kind: 'class', enabled: true, can_send: true, unread: 2 }], upload: null }

interface Options {
  cls?: object
  chat?: object
  quizzes?: object[]
  assignments?: object[]
  labs?: object[]
  sessions?: object[]
  extra?: Routes
}

function backend({ cls = CLASS, chat = CHAT, quizzes = [QUIZ], assignments = [ASSIGNMENT], labs = [LAB], sessions = [SESSION], extra = {} }: Options = {}) {
  return fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [cls] }),
      'GET /app/me/classes/k1': () => json(200, { class: cls }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus: { course_title: 'Algo', syllabus_md: '', updated_at: '' } }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes }),
      'GET /app/me/classes/k1/quiz-results': () => json(200, { results: [] }),
      'GET /app/me/classes/k1/labs': () => json(200, { labs }),
      'GET /app/me/classes/k1/assignments': () => json(200, { assignments, server_time: '' }),
      'GET /app/me/classes/k1/attendance': () => json(200, { sessions }),
      'GET /app/me/classes/k1/justifications': () => json(200, { records: [] }),
      'GET /app/me/classes/k1/grades': () =>
        json(200, { rules: { scale: 20, pass_mark: 10 }, categories: [], columns: [], final_ready: false, final: null, passed: null, server_time: '2026-11-01T10:00:00Z' }),
      'GET /app/me/classes/k1/announcements': () => json(200, { announcements: [], next: '' }),
      'GET /app/classes/k1/chat': () => json(200, { chat }),
      'GET /app/chat/channels/ch1/messages': () => json(200, { messages: [], has_more: false, last_read_id: '' }),
      'GET /app/chat/channels/ch1/pins': () => json(200, { messages: [] }),
      ...extra,
    },
  })
}

const loaded = () => screen.findByTestId('student-class-sections')
const NOTHING = { quizzes: [], assignments: [], labs: [], sessions: [], chat: { class_enabled: false, dm_enabled: false, read_only: '', channels: [] } }

test('the URL value and the anchors name known tabs only', () => {
  expect(studentClassTabParam('grades')).toBe('grades')
  expect(studentClassTabParam('overview')).toBeUndefined()
  expect(studentClassTabParam('settings')).toBeUndefined()
  expect(studentClassTabParam(3)).toBeUndefined()
  expect(studentClassTabOfHash('private')).toBe('discussion')
  expect(studentClassTabOfHash('announcements')).toBe('overview')
  expect(studentClassTabOfHash('toString')).toBeUndefined()
})

describe('desktop', () => {
  beforeEach(() => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: query === DESKTOP_QUERY, media: query, addEventListener: () => {}, removeEventListener: () => {} }))
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  const tabIds = () => screen.getAllByRole('tab').map((el) => el.getAttribute('data-testid')!.replace('student-class-tabs-tab-', ''))

  test('the overview first: every tab the class has, its badges and what is open now; no AI notice on any tab', async () => {
    backend()
    const r = renderApp('/home/classes/k1')
    await loaded()
    expect(tabIds()).toEqual(['overview', 'discussion', 'course', 'quizzes', 'assignments', 'labs', 'attendance', 'grades'])
    expect(screen.getByTestId('student-class-tabs-tab-overview')).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByTestId('student-class-tabs-tab-course')).toHaveTextContent('Cours')
    expect(screen.getByTestId('student-class-tabs-tab-discussion-badge')).toHaveTextContent('2')
    for (const id of ['quizzes', 'assignments', 'labs', 'attendance']) expect(screen.getByTestId(`student-class-tabs-tab-${id}-badge`)).toHaveTextContent('1')
    expect(screen.getByTestId('student-class-tabs-tab-quizzes')).toHaveAccessibleName('Quiz 1 à faire')
    expect(screen.queryByTestId('student-class-tabs-tab-course-badge')).not.toBeInTheDocument()
    expect(screen.getByTestId('student-announcements-empty')).toBeInTheDocument()
    expect(screen.getByTestId('student-open-session-se1')).toHaveAttribute('href', '/home/classes/k1?tab=attendance')
    expect(screen.getByTestId('student-open-quiz-z1')).toHaveAttribute('href', '/home/classes/k1?tab=quizzes')
    expect(screen.getByTestId('student-open-assignment-a1')).toHaveAttribute('href', '/home/classes/k1?tab=assignments')
    expect(screen.getByTestId('student-open-lab-l1')).toHaveAttribute('href', '/home/classes/k1/labs/l1')
    // The discussion is not drawn behind the overview: nothing is read or marked.
    expect(screen.queryByTestId('student-chat')).not.toBeInTheDocument()
    expectEveryElementHasTestId(r.container)
    expectNoDuplicateTestIds(r.container)

    fireEvent.click(screen.getByTestId('student-open-quiz-z1'))
    expect(await screen.findByTestId('student-quiz-z1')).toBeInTheDocument()
    expect(r.app.router.state.location.search).toEqual({ tab: 'quizzes' })
    expect(screen.queryByTestId('student-class-ai-notice')).toBeNull()

    fireEvent.click(screen.getByTestId('student-class-tabs-tab-overview'))
    await waitFor(() => expect(r.app.router.state.location.href).toBe('/home/classes/k1'))
  })

  test('the overview is flat cards under one page header with one h1', async () => {
    backend()
    renderApp('/home/classes/k1')
    await loaded()
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1)
    expect(screen.getByTestId('student-class-header')).toBeInTheDocument()
    for (const id of ['student-announcements', 'student-open-now']) {
      const card = screen.getByTestId(id)
      expect(card).toHaveClass('border', 'bg-surface')
      expect(card.className).not.toMatch(/shadow/)
    }
  })

  test('materials and assignments are flat cards with no shadow, in French then in Arabic (RTL)', async () => {
    backend()
    renderApp('/home/classes/k1?tab=assignments')
    fireEvent.click(await screen.findByTestId('student-assignment-a1-toggle'))
    const flat = (card: HTMLElement) => {
      expect(card).toHaveClass('border', 'bg-surface')
      expect(card.className).not.toMatch(/shadow/)
    }
    flat(await screen.findByTestId('student-assignments'))
    expectEveryElementHasTestId(screen.getByTestId('student-assignments'))
    fireEvent.click(screen.getByTestId('student-class-tabs-tab-course'))
    flat(await screen.findByTestId('student-materials'))
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1)
    fireEvent.click(screen.getByTestId('student-class-shell-topbar-language'))
    await waitFor(() => expect(document.documentElement).toHaveAttribute('dir', 'rtl'))
    expect(await screen.findByTestId('student-materials-title')).toBeInTheDocument()
    expect(screen.getAllByRole('heading', { level: 1 })).toHaveLength(1)
  })

  test('nothing to do, no discussion, no quiz, assignment or lab: only the four tabs that always apply', async () => {
    backend(NOTHING)
    renderApp('/home/classes/k1?tab=quizzes')
    await loaded()
    expect(tabIds()).toEqual(['overview', 'course', 'attendance', 'grades'])
    // A tab the class does not have (and an unknown one) shows the overview.
    expect(screen.getByTestId('student-class-tabs-tab-overview')).toHaveAttribute('aria-selected', 'true')
    expect(screen.queryByTestId('student-open-now')).not.toBeInTheDocument()
  })

  test('a read-only class has nothing to do', async () => {
    backend({ cls: { ...CLASS, read_only: true } })
    renderApp('/home/classes/k1')
    await loaded()
    expect(screen.getByTestId('student-class-read-only')).toBeInTheDocument()
    expect(screen.queryByTestId('student-open-now')).not.toBeInTheDocument()
    expect(screen.queryByTestId('student-class-tabs-tab-quizzes-badge')).not.toBeInTheDocument()
    expect(screen.getByTestId('student-class-tabs-tab-quizzes')).toBeInTheDocument()
  })

  test.each([
    ['announcements', 'overview', 'student-announcements'],
    ['discussion', 'discussion', 'student-chat'],
    ['private', 'discussion', 'student-dm'],
    ['attendance', 'attendance', 'student-class-section-attendance'],
    ['grades', 'grades', 'student-class-section-grades'],
  ])('the anchor #%s opens the %s tab and scrolls to it', async (hash, tab, testId) => {
    const scrolled: string[] = []
    const original = HTMLElement.prototype.scrollIntoView
    HTMLElement.prototype.scrollIntoView = function (this: HTMLElement) {
      scrolled.push(this.id)
    }
    try {
      backend()
      renderApp(`/home/classes/k1#${hash}`)
      await loaded()
      expect(screen.getByTestId(`student-class-tabs-tab-${tab}`)).toHaveAttribute('aria-selected', 'true')
      expect(screen.getByTestId(testId)).toHaveAttribute('id', hash)
      await waitFor(() => expect(scrolled).toContain(hash))
    } finally {
      HTMLElement.prototype.scrollIntoView = original
    }
  })

  test('a typed submission survives a visit to another tab', async () => {
    backend()
    renderApp('/home/classes/k1?tab=assignments')
    fireEvent.click(await screen.findByTestId('student-assignment-a1-toggle'))
    fireEvent.change(screen.getByTestId('student-assignment-a1-form-text'), { target: { value: 'Brouillon.' } })
    fireEvent.click(screen.getByTestId('student-class-tabs-tab-course'))
    expect(await screen.findByTestId('student-materials')).toBeInTheDocument()
    expect(screen.getByTestId('student-class-tabs-panel-assignments')).toHaveAttribute('hidden')
    fireEvent.click(screen.getByTestId('student-class-tabs-tab-assignments'))
    await waitFor(() => expect(screen.getByTestId('student-class-tabs-panel-assignments')).not.toHaveAttribute('hidden'))
    expect(screen.getByTestId('student-assignment-a1-form-text')).toHaveValue('Brouillon.')
  })

  test('a failed attendance read shows its error in its tab, without going back to the skeleton', async () => {
    backend({ extra: { 'GET /app/me/classes/k1/attendance': () => apiError(500, 'internal') } })
    renderApp('/home/classes/k1?tab=attendance')
    expect(await screen.findByTestId('student-attendance-error')).toBeInTheDocument()
    await new Promise((r) => setTimeout(r, 50))
    expect(screen.queryByTestId('student-class-content-loading')).not.toBeInTheDocument()
    expect(screen.getByTestId('student-class-tabs-tab-attendance')).toHaveAttribute('aria-selected', 'true')
  })

  test('the class channel switched off live: its tab goes and the overview shows', async () => {
    let off = false
    backend({
      extra: { 'GET /app/classes/k1/chat': () => json(200, { chat: off ? NOTHING.chat : CHAT }) },
    })
    const r = renderApp('/home/classes/k1?tab=discussion')
    expect(await screen.findByTestId('student-chat')).toBeInTheDocument()
    off = true
    const { events } = await import('../realtime/registry')
    act(() => events.apply({ type: 'chat.settings', topic: 'class:k1', ts: '', data: { class: 'k1' } }, r.app.queryClient))
    await waitFor(() => expect(screen.queryByTestId('student-class-tabs-tab-discussion')).not.toBeInTheDocument())
    expect(screen.getByTestId('student-announcements')).toBeInTheDocument()
  })
})

describe('phone', () => {
  test('four sections and "Plus"; the sheet lists them all; the choice goes to the URL', async () => {
    backend()
    const r = renderApp('/home/classes/k1')
    await loaded()
    expect(screen.queryByTestId('student-class-tabs')).not.toBeInTheDocument()
    const bar = screen.getByTestId('student-class-section-nav')
    expect(within(bar).getAllByRole('link').map((a) => a.getAttribute('data-testid'))).toEqual(
      ['overview', 'discussion', 'assignments', 'attendance', 'more'].map((id) => `student-class-section-nav-item-${id}`),
    )
    expect(screen.getByTestId('student-class-section-nav-item-discussion-badge')).toHaveTextContent('2')
    expect(screen.getByTestId('student-class-section-nav-item-more')).toHaveAccessibleName('Plus, Quiz 1 à faire, TP 1 à faire')
    expect(screen.getByTestId('student-class-phone-panel-overview')).toBeInTheDocument()
    expectEveryElementHasTestId(r.container)

    fireEvent.click(screen.getByTestId('student-class-section-nav-item-more'))
    expect(screen.getByTestId('student-class-sections-tile-labs-badge')).toHaveTextContent('1')
    expectEveryElementHasTestId(screen.getByTestId('student-class-sections-sheet'))
    expectNoDuplicateTestIds(document.body)
    fireEvent.click(screen.getByTestId('student-class-sections-tile-grades'))
    expect(await screen.findByTestId('student-class-section-grades')).toBeInTheDocument()
    expect(r.app.router.state.location.search).toEqual({ tab: 'grades' })
    expect(screen.getByTestId('student-class-section-nav-item-more')).toHaveAttribute('aria-current', 'page')
  })

  test('four tabs fit the bar without "Plus"', async () => {
    backend(NOTHING)
    renderApp('/home/classes/k1?tab=course')
    await loaded()
    expect(screen.queryByTestId('student-class-section-nav-item-more')).not.toBeInTheDocument()
    expect(screen.getByTestId('student-class-section-nav-item-course')).toHaveAttribute('aria-current', 'page')
    expect(screen.getByTestId('student-materials')).toBeInTheDocument()
  })
})
