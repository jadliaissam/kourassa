import { fireEvent, screen, waitFor } from '@testing-library/react'
import { describe, expect, test } from 'vitest'
import type { Account } from '../auth/session'
import type { StudentSurvey } from '../auth/student-surveys-api'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { FormQuestion, QuestionType } from '../workspace/surveys-api'

// The student class page's Polls tab (SV-T04): the open surveys, the form
// (validation as the server's, the draft, the submit, the edit) and the
// anonymity notice.

type Routes = NonNullable<NonNullable<Parameters<typeof fakeApi>[0]>['routes']>

const STUDENT: Account = { ...PROFESSOR, id: 's1', kind: 'student', email: 'amina@etu.test', display_name: 'Amina', active_org_id: 'org-a', email_verified: true }
const CLASS = { member_id: 'm1', class_id: 'k1', title: 'L3 Info', professor_name: 'Nadia Prof', status: 'active', joined_at: '', groups: [], read_only: false, timezone: 'Africa/Casablanca' }
const q = (key: string, type: QuestionType, extra: Partial<FormQuestion> = {}): FormQuestion => ({
  id: key, key, type, label: `Q ${key}`, help: '', placeholder: '', required: false, default_value: null, institutional_id: false, settings: {}, options: [], rows: [], logic: null, ...extra,
})
const opt = (value: string) => ({ id: value, value, label: `Opt ${value}` })
const FORM = {
  pages: [
    { id: 'p1', title: 'Page un', description: '', logic: null, questions: [q('name', 'short_text', { required: true, settings: { max_length: 10 } }), q('age', 'number', { settings: { min: 18, integer: true } }), q('pick', 'single_choice', { options: [opt('a'), opt('b')] })] },
    { id: 'p2', title: 'Page deux', description: '', logic: null, questions: [q('rate', 'rating', { required: true }), q('tags', 'multiple_choice', { options: [opt('x'), opt('y')], settings: { allow_other: true } })] },
  ],
}
const survey = (patch: Partial<StudentSurvey> = {}): StudentSurvey => ({
  id: 'sv1', class_id: 'k1', title: 'Evaluation', description: 'Dites-nous.', thanks_message: 'Merci beaucoup', closes_at: '2099-01-01T10:00:00Z', timezone: 'Africa/Casablanca', anonymous: false, max_responses: 1,
  allow_edit: true, allow_draft: true, submitted: 0, can_submit: true, has_draft: false, ...patch,
})

function backend(list: StudentSurvey[] | 'fail', detail: StudentSurvey, extra: Routes = {}) {
  const bodies: { key: string; body: unknown }[] = []
  const api = fakeApi({
    account: STUDENT,
    routes: {
      'GET /app/me/classes': () => json(200, { classes: [CLASS] }),
      'GET /app/me/classes/k1': () => json(200, { class: CLASS }),
      'GET /app/me/sessions': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/syllabus': () => json(200, { syllabus: { course_title: 'Algo', syllabus_md: '', updated_at: '' } }),
      'GET /app/me/classes/k1/materials': () => json(200, { sections: [] }),
      'GET /app/me/classes/k1/quizzes': () => json(200, { quizzes: [] }),
      'GET /app/me/classes/k1/quiz-results': () => json(200, { results: [] }),
      'GET /app/me/classes/k1/labs': () => json(200, { labs: [] }),
      'GET /app/me/classes/k1/assignments': () => json(200, { assignments: [], server_time: '' }),
      'GET /app/me/classes/k1/attendance': () => json(200, { sessions: [] }),
      'GET /app/me/classes/k1/justifications': () => json(200, { records: [] }),
      'GET /app/me/classes/k1/grades': () => json(200, { rules: { scale: 20, pass_mark: 10 }, categories: [], columns: [], final_ready: false, final: null, passed: null, server_time: '' }),
      'GET /app/me/classes/k1/announcements': () => json(200, { announcements: [], next: '' }),
      'GET /app/classes/k1/chat': () => json(200, { chat: { class_enabled: false, dm_enabled: false, read_only: '', channels: [] } }),
      'GET /app/me/classes/k1/surveys': () => (list === 'fail' ? apiError(403, 'forbidden') : json(200, { surveys: list })),
      'GET /app/me/classes/k1/surveys/sv1': () => json(200, { survey: { ...detail, form: FORM } }),
      'PUT /app/me/classes/k1/surveys/sv1/draft': (init) => {
        bodies.push({ key: 'draft', body: JSON.parse(String(init?.body)) })
        return json(200, { survey: { ...detail, form: FORM, has_draft: true } })
      },
      'POST /app/me/classes/k1/surveys/sv1/responses': (init) => {
        bodies.push({ key: 'submit', body: JSON.parse(String(init?.body)) })
        return json(201, { survey: { ...detail, form: FORM, submitted: 1, can_submit: false } })
      },
      'PUT /app/me/classes/k1/surveys/sv1/responses/r1': (init) => {
        bodies.push({ key: 'edit', body: JSON.parse(String(init?.body)) })
        return json(200, { survey: { ...detail, form: FORM, submitted: 1, can_submit: false } })
      },
      ...extra,
    },
  })
  return { api, bodies }
}

const AT = '/home/classes/k1?tab=surveys'
const type = (id: string, value: string) => fireEvent.change(screen.getByTestId(id), { target: { value } })

describe('on a desktop', () => {
  stubDesktopViewport()

  test('the list shows the open surveys with their state; every element has a testid', async () => {
    backend([survey(), survey({ id: 'sv2', title: 'Autre', submitted: 1, anonymous: true })], survey())
    const r = renderApp(AT)
    expect(await screen.findByTestId('student-survey-sv1-open')).toHaveTextContent('Evaluation')
    expect(screen.getByTestId('student-survey-sv1-status')).toHaveTextContent('À répondre')
    expect(screen.getByTestId('student-survey-sv2-status')).toHaveTextContent('Répondu')
    expect(screen.getByTestId('student-survey-sv2-anonymous')).toBeInTheDocument()
    expect(screen.getByTestId('student-class-tabs-tab-surveys')).toBeInTheDocument()
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
  })

  test('the class page banner counts the unanswered polls, shows the soonest closing and opens the tab', async () => {
    backend(
      [
        survey({ closes_at: '2099-03-01T10:00:00Z' }),
        survey({ id: 'sv2', title: 'Autre', closes_at: '2099-02-01T10:00:00Z' }),
        survey({ id: 'sv3', title: 'Fait', submitted: 1, can_submit: false, closes_at: '2098-01-01T10:00:00Z' }),
      ],
      survey(),
    )
    const r = renderApp('/home/classes/k1')
    expect(await screen.findByTestId('student-polls-banner')).toBeInTheDocument()
    expect(screen.getByTestId('student-polls-banner-count')).toHaveTextContent('2 polls ouverts')
    expect(screen.getByTestId('student-polls-banner-closing')).toHaveTextContent('2099')
    expect(screen.getByTestId('student-polls-banner-closing')).not.toHaveTextContent('2098')
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
    fireEvent.click(screen.getByTestId('student-polls-banner-open'))
    expect(await screen.findByTestId('student-survey-sv1-open')).toBeInTheDocument()
    expect(screen.queryByTestId('student-polls-banner')).not.toBeInTheDocument()
  })

  test('no banner when every poll is answered', async () => {
    backend([survey({ submitted: 1, can_submit: false })], survey())
    renderApp('/home/classes/k1')
    await screen.findByTestId('student-class-tabs-tab-surveys')
    expect(screen.queryByTestId('student-polls-banner')).not.toBeInTheDocument()
  })

  test('a class with no survey has no tab', async () => {
    backend([], survey())
    renderApp('/home/classes/k1')
    await screen.findByTestId('student-class-sections')
    expect(screen.queryByTestId('student-class-tabs-tab-surveys')).not.toBeInTheDocument()
  })

  test('inline validation, page by page, a draft, then the submit and the thanks', async () => {
    const { bodies } = backend([survey()], survey({ anonymous: true }))
    const r = renderApp(AT)
    fireEvent.click(await screen.findByTestId('student-survey-sv1-open'))
    expect(await screen.findByTestId('student-survey-form-notice')).toHaveTextContent('anonymes')
    // The required question blocks the next page, in the server's words.
    fireEvent.click(screen.getByTestId('student-survey-form-next'))
    expect(await screen.findByTestId('student-survey-form-q-name-input-error')).toHaveTextContent('obligatoire')
    expect(screen.getByTestId('student-survey-form-errors')).toHaveTextContent('1 question')
    type('student-survey-form-q-name-input', 'x'.repeat(11))
    type('student-survey-form-q-age-input', '17')
    fireEvent.click(screen.getByTestId('student-survey-form-next'))
    expect(await screen.findByTestId('student-survey-form-q-name-input-error')).toHaveTextContent('au plus 10')
    expect(screen.getByTestId('student-survey-form-q-age-input-error')).toHaveTextContent('au moins 18')
    type('student-survey-form-q-name-input', 'Amina')
    type('student-survey-form-q-age-input', '20')
    expect(screen.queryByTestId('student-survey-form-q-name-input-error')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('student-survey-form-draft'))
    expect(await screen.findByTestId('student-survey-form-saved')).toBeInTheDocument()
    expect(bodies[0]).toEqual({ key: 'draft', body: { answers: { name: 'Amina', age: 20 } } })
    fireEvent.click(screen.getByTestId('student-survey-form-next'))
    expect(await screen.findByTestId('student-survey-form-q-rate')).toBeInTheDocument()
    expect(screen.getByTestId('student-survey-form-step')).toHaveTextContent('Page 2 sur 2')
    fireEvent.click(screen.getByTestId('student-survey-form-submit'))
    expect(await screen.findByTestId('student-survey-form-q-rate-error')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('student-survey-form-q-rate-rate-4'))
    fireEvent.click(screen.getByTestId('student-survey-form-q-tags-option-x'))
    fireEvent.click(screen.getByTestId('student-survey-form-q-tags-option-other'))
    type('student-survey-form-q-tags-other', 'Autre chose')
    expectNoDuplicateTestIds(r.container)
    expectEveryElementHasTestId(r.container)
    fireEvent.click(screen.getByTestId('student-survey-form-submit'))
    expect(await screen.findByTestId('student-survey-thanks-message')).toHaveTextContent('Merci beaucoup')
    expect(bodies[1]).toEqual({ key: 'submit', body: { answers: { name: 'Amina', age: 20, rate: 4, tags: { values: ['x'], other: 'Autre chose' } } } })
  })

  test('the server refusals land on their questions', async () => {
    backend([survey()], survey(), {
      'POST /app/me/classes/k1/surveys/sv1/responses': () => json(400, { error: { code: 'invalid_answers', message: 'x', fields: [{ key: 'name', code: 'pattern_mismatch' }] } }),
    })
    renderApp(AT)
    fireEvent.click(await screen.findByTestId('student-survey-sv1-open'))
    await screen.findByTestId('student-survey-form-q-name-input')
    type('student-survey-form-q-name-input', 'Amina')
    fireEvent.click(screen.getByTestId('student-survey-form-next'))
    fireEvent.click(await screen.findByTestId('student-survey-form-q-rate-rate-3'))
    fireEvent.click(screen.getByTestId('student-survey-form-submit'))
    expect(await screen.findByTestId('student-survey-form-q-name-input-error')).toHaveTextContent('format')
    expect(screen.getByTestId('student-survey-form-q-name-input')).toBeInTheDocument()
  })

  test('an answered survey lists the response, edits it while allowed and thanks', async () => {
    const { bodies } = backend(
      [survey({ submitted: 1 })],
      survey({ submitted: 1, can_submit: false, responses: [{ id: 'r1', submitted_at: '2026-12-01T10:00:00Z', updated_at: '2026-12-01T10:00:00Z', editable: true, answers: { name: 'Amina', rate: 2 } }] }),
    )
    renderApp(AT)
    fireEvent.click(await screen.findByTestId('student-survey-sv1-open'))
    expect(await screen.findByTestId('student-survey-status')).toHaveTextContent('1 fois')
    expect(screen.queryByTestId('student-survey-answer')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('student-survey-response-r1-edit'))
    expect(await screen.findByTestId('student-survey-form-q-name-input')).toHaveValue('Amina')
    type('student-survey-form-q-name-input', 'Amina B')
    fireEvent.click(screen.getByTestId('student-survey-form-next'))
    fireEvent.click(await screen.findByTestId('student-survey-form-submit'))
    await waitFor(() => expect(bodies[0]?.key).toBe('edit'))
    expect(bodies[0]!.body).toEqual({ answers: { name: 'Amina B', rate: 2 } })
    expect(await screen.findByTestId('student-survey-done')).toBeInTheDocument()
  })

  test('a failed list says so and offers a retry', async () => {
    backend('fail', survey())
    renderApp(AT)
    expect(await screen.findByTestId('student-surveys-error')).toBeInTheDocument()
    expect(screen.getByTestId('student-surveys-retry')).toBeInTheDocument()
  })
})
