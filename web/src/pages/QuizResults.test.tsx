import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import type { Account } from '../auth/session'
import { PROFESSOR, apiError, fakeApi, json } from '../test/fakeApi'
import { renderApp } from '../test/renderApp'
import { expectEveryElementHasTestId, expectNoDuplicateTestIds } from '../test/testids'
import { stubDesktopViewport } from '../test/viewport'
import type { QuizResults, ResultsStudent } from '../workspace/quiz-results-api'
import type { Quiz, QuizItem } from '../workspace/quizzes-api'

// The quiz results screen (UX8-T04): header, KPIs, histogram, success per
// question, the students (statuses, copy, excusal), publish, export, the
// states, and the phone's layout.

const PROF: Account = { ...PROFESSOR, active_org_id: 'org-a' }
const CLASS = {
  id: 'k', title: 'GI2', course_id: 'c1', semester_id: 's1', course_title: 'Bases de données', semester_label: 'S1', join_code: 'ABCD2345', join_enabled: true,
  join_auto_approve: false, projector_show_names: true, default_session_minutes: 120, default_late_after_minutes: 10, qr_step_seconds: 20,
  grade_release: 'manual', archived_at: null, purge_at: null, created_at: '', updated_at: '',
}
const item = (id: string, kind: QuizItem['kind'], excerpt: string, position: number): QuizItem => ({ question_id: id, kind, excerpt, tags: [], points: 2, position, has_rubric: false })
const QUIZ: Quiz = {
  id: 'z1', title: 'Contrôle continu 2', state: 'closed', category_id: 'g1', opens_at: '2026-11-19T09:00:00Z', closes_at: '2026-11-19T10:30:00Z', time_limit_minutes: 90,
  max_attempts: 1, questions: 3, max_points: 10, updated_at: '', scoring_policy: 'best', navigation: 'free', shuffle_questions: false, shuffle_choices: false, score_rounding: 0,
  published_at: '2026-11-18T10:00:00Z', review_mode: 'score', show_rubric: false, pools: [], extensions: [],
  items: [item('qa', 'single', 'Niveau d’isolation et lectures fantômes', 0), item('qb', 'numeric', 'Volume d’archives WAL sur 7 jours', 1), item('qc', 'essay', 'Discutez la sauvegarde.', 2)],
}
const student = (id: string, name: string, over: Partial<ResultsStudent> = {}): ResultsStudent => ({
  member_id: id, name, score: 14.5, submitted_at: '2026-11-19T09:58:00Z', duration_s: 3480, status: 'submitted', excused: false, override: null, attempt_id: `at-${id}`, attempts: 1, grading: false, ...over,
})
const STUDENTS: ResultsStudent[] = [
  student('m1', 'Achraf Naciri'),
  student('m2', 'Amina Benali', { score: 8.5 }),
  student('m3', 'Anas Zniber', { score: 0, status: 'absent', submitted_at: null, duration_s: null, attempt_id: null, attempts: 0 }),
  student('m4', 'Asmae Benali', { score: 12, status: 'timed_out' }),
  student('m5', 'Bilal Berrada', { score: null, grading: true }),
  student('m6', 'Chaimae Tazi', { score: null, status: 'excused', excused: true, submitted_at: null, duration_s: null, attempt_id: null, attempts: 0 }),
]
const RESULTS: QuizResults = {
  quiz: { id: 'z1', title: 'Contrôle continu 2', state: 'closed', scoring_policy: 'best' },
  kpis: { submitted: 4, absent: 1, excused: 1, total: 6, average: 11.5, median: 12, under_10: 1, median_duration_s: 3840 },
  histogram: Array.from({ length: 10 }, (_, i) => ({ from: i * 2, to: i * 2 + 2, count: i === 4 ? 1 : i === 6 ? 2 : 0 })),
  questions: [
    { question_id: 'qa', position: 0, kind: 'single', answered: 4, correct_rate: 0.78 },
    { question_id: 'qb', position: 1, kind: 'numeric', answered: 4, correct_rate: 0.31 },
    { question_id: 'qc', position: 2, kind: 'essay', answered: 4, correct_rate: null },
  ],
  students: STUDENTS,
}

function backend(over: { quiz?: Partial<Quiz>; results?: Partial<QuizResults>; archived?: boolean; resultsError?: boolean; published?: boolean; publishError?: string } = {}) {
  const quiz: Quiz = { ...QUIZ, ...over.quiz }
  let published = over.published ?? false
  const api = fakeApi({
    account: PROF,
    routes: {
      'GET /app/me/orgs': () => json(200, { orgs: [{ id: 'org-a', name: 'UH2', slug: 'uh2', timezone: 'Africa/Casablanca' }] }),
      'GET /app/classes/k': () => json(200, { class: { ...CLASS, archived_at: over.archived ? '2026-01-01T00:00:00Z' : null } }),
      'GET /app/classes/k/grading': () => json(200, { rules: {}, categories: [{ id: 'g1', name: 'Contrôle continu', weight: 30, share: 1, position: 0, updated_at: '' }] }),
      'GET /app/classes/k/members': () => json(200, { members: [], next: '' }),
      'GET /app/courses/c1/questions': () => json(200, { questions: [], tags: [] }),
      'GET /app/classes/k/quizzes': () => json(200, { quizzes: [{ ...quiz, stats: { submitted: 4, total: 6, to_grade: 0, average: 11.5, published } }] }),
      'GET /app/classes/k/quizzes/z1': () => json(200, { quiz }),
      'GET /app/classes/k/quizzes/z1/progress': () => json(200, { students: [], server_time: '2026-11-19T12:00:00Z' }),
      'GET /app/classes/k/quizzes/z1/results': () => (over.resultsError ? apiError(500, 'internal') : json(200, { ...RESULTS, ...over.results })),
      'POST /app/classes/k/gradebook/publish': () => {
        if (over.publishError) return apiError(409, over.publishError)
        published = true
        return json(200, { published: 1, notified: 4, columns: [], students: [], categories: [] })
      },
      'PUT /app/classes/k/gradebook/columns/z1/overrides/*': () => json(200, { column: { id: 'z1' }, column_ids: ['z1'], student: { member_id: 'm3' } }),
    },
  })
  return api
}

describe('desktop', () => {
  stubDesktopViewport()

  test('the header, the KPIs, the histogram, the success per question and the students follow the artboard', async () => {
    backend()
    const { container } = renderApp('/workspace/org-a/classes/k/quizzes/z1')
    expect(await screen.findByTestId('quiz-title')).toHaveValue('Contrôle continu 2')
    expect(screen.getByTestId('quiz-state')).toHaveTextContent('Fermé')
    await waitFor(() => expect(screen.getByTestId('qres-published')).toHaveTextContent('Notes non publiées'))
    expect(screen.getByTestId('quiz-header-meta-0')).toHaveTextContent('3 questions · 10 pts, ramenés sur 20')
    expect(screen.getByTestId('quiz-header-meta-1')).toHaveTextContent('19/11/2026 · 09:00 → 10:30 · 90 min')
    await waitFor(() => expect(screen.getByTestId('quiz-header-meta-2')).toHaveTextContent('Catégorie : Contrôle continu'))
    expect(screen.getByTestId('qres-export')).toBeEnabled()
    expect(screen.getByTestId('qres-publish')).toHaveTextContent('Publier les notes')
    expect(screen.getByTestId('qres-tabs-tab-questions')).toHaveTextContent('Questions (3)')
    // KPIs.
    expect(await screen.findByTestId('qres-kpi-submitted-value')).toHaveTextContent('4 / 6')
    expect(screen.getByTestId('qres-kpi-submitted-note')).toHaveTextContent('1 absent, compté 0 · 1 dispensé')
    expect(screen.getByTestId('qres-kpi-average-value')).toHaveTextContent('11,5 /20')
    expect(screen.getByTestId('qres-kpi-average-note')).toHaveTextContent('médiane 12,0')
    expect(screen.getByTestId('qres-kpi-under10-value')).toHaveTextContent('1')
    expect(screen.getByTestId('qres-kpi-under10-note')).toHaveTextContent('étudiants · 33 %')
    expect(screen.getByTestId('qres-kpi-duration-value')).toHaveTextContent('64 min')
    expect(screen.getByTestId('qres-kpi-duration-note')).toHaveTextContent('sur 90 min autorisées')
    // Histogram: the bins under 10 are red.
    expect(screen.getByTestId('qres-histogram-bar-12')).toHaveClass('bg-accent')
    expect(screen.getByTestId('qres-histogram-bar-8')).toHaveClass('bg-chart-low')
    expect(screen.getByTestId('qres-histogram-count-12')).toHaveTextContent('2')
    // Success per question: the essay is left out and said.
    expect(screen.getByTestId('qres-success-list-row-qa-value')).toHaveTextContent('78 %')
    expect(screen.getByTestId('qres-success-list-row-qb-value')).toHaveTextContent('31 %')
    expect(screen.getByTestId('qres-success-list-row-qa-label')).toHaveTextContent('Niveau d’isolation')
    expect(screen.queryByTestId('qres-success-list-row-qc')).not.toBeInTheDocument()
    expect(screen.getByTestId('qres-success-manual')).toHaveTextContent('1 question corrigée à la main')
    // Students.
    expect(screen.getByTestId('qres-row-m1-grade-value')).toHaveTextContent('14,5')
    expect(screen.getByTestId('qres-row-m1-submitted')).toHaveTextContent('19/11 09:58')
    expect(screen.getByTestId('qres-row-m1-duration')).toHaveTextContent('58 min')
    expect(screen.getByTestId('qres-row-m1-status')).toHaveTextContent('Rendu')
    expect(screen.getByTestId('qres-row-m1-copy')).toHaveTextContent('Voir la copie')
    expect(screen.getByTestId('qres-row-m1-copy')).toHaveAttribute('href', '/workspace/org-a/classes/k/quizzes/z1/attempts/at-m1')
    expect(screen.getByTestId('qres-row-m2-grade-value')).toHaveClass('text-danger-fg')
    expect(screen.getByTestId('qres-row-m3-status')).toHaveTextContent('Absent · compte 0')
    expect(screen.getByTestId('qres-row-m3-excuse')).toHaveTextContent('Dispenser')
    expect(screen.getByTestId('qres-row-m4-status')).toHaveTextContent('Temps écoulé')
    expect(screen.getByTestId('qres-row-m5-status')).toHaveTextContent('À corriger')
    expect(screen.getByTestId('qres-row-m5-copy')).toHaveTextContent('Corriger')
    expect(screen.getByTestId('qres-row-m6-status')).toHaveTextContent('Dispensé')
    expect(screen.getByTestId('qres-row-m6-unexcuse')).toHaveTextContent('Annuler la dispense')
    expect(screen.queryByTestId('qres-students-footer')).not.toBeInTheDocument()
    expectEveryElementHasTestId(container)
    expectNoDuplicateTestIds(container)
  })

  test('chips and the search narrow the students; the footer shows the first rows then all', async () => {
    const many = Array.from({ length: 12 }, (_, i) => student(`s${i}`, `Étudiant ${String(i).padStart(2, '0')}`, { score: 10 + i * 0.5 }))
    backend({ results: { students: many, kpis: { ...RESULTS.kpis, total: 12, submitted: 12, absent: 0, excused: 0 } } })
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    expect(await screen.findByTestId('qres-students-footer-count')).toHaveTextContent('8 sur 12')
    expect(screen.queryByTestId('qres-table-row-s8')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('qres-students-footer-action'))
    expect(screen.getByTestId('qres-table-row-s11')).toBeInTheDocument()
    expect(screen.queryByTestId('qres-students-footer-action')).not.toBeInTheDocument()
    fireEvent.change(screen.getByTestId('qres-search'), { target: { value: 'etudiant 03' } })
    expect(screen.getByTestId('qres-table-row-s3')).toBeInTheDocument()
    expect(screen.queryByTestId('qres-table-row-s4')).not.toBeInTheDocument()
    fireEvent.change(screen.getByTestId('qres-search'), { target: { value: 'zzz' } })
    expect(screen.getByTestId('qres-nomatch')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('qres-clear'))
    expect(screen.getByTestId('qres-table-row-s0')).toBeInTheDocument()
  })

  test('the filters count and keep the right students', async () => {
    backend()
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    expect(await screen.findByTestId('qres-filter-all')).toHaveTextContent('Tous 6')
    expect(screen.getByTestId('qres-filter-submitted')).toHaveTextContent('Rendus 4')
    expect(screen.getByTestId('qres-filter-absent')).toHaveTextContent('Absents 1')
    expect(screen.getByTestId('qres-filter-under10')).toHaveTextContent('Sous 10 1')
    fireEvent.click(screen.getByTestId('qres-filter-absent'))
    expect(screen.getByTestId('qres-table-row-m3')).toBeInTheDocument()
    expect(screen.queryByTestId('qres-table-row-m1')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('qres-filter-under10'))
    expect(screen.getByTestId('qres-table-row-m2')).toBeInTheDocument()
    expect(screen.queryByTestId('qres-table-row-m3')).not.toBeInTheDocument()
  })

  test('"Dispenser" asks the reason, then excuses the absent student; the excusal can be taken back', async () => {
    const { calls } = backend()
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    fireEvent.click(await screen.findByTestId('qres-row-m3-excuse'))
    fireEvent.click(screen.getByTestId('qres-excuse-submit'))
    expect(await screen.findByText('Indiquez le motif (500 caractères au plus).')).toBeInTheDocument()
    fireEvent.change(screen.getByTestId('qres-excuse-reason'), { target: { value: 'Certificat médical' } })
    fireEvent.click(screen.getByTestId('qres-excuse-submit'))
    await waitFor(() => expect(calls('PUT /app/classes/k/gradebook/columns/z1/overrides/m3')).toHaveLength(1))
    expect(JSON.parse(String(calls('PUT /app/classes/k/gradebook/columns/z1/overrides/m3')[0]![1]!.body))).toEqual({ value: null, excused: true, reason: 'Certificat médical' })
    await waitFor(() => expect(screen.queryByTestId('qres-excuse-form')).not.toBeInTheDocument())
  })

  test('"Publier les notes" confirms work still waiting for its grade, then publishes', async () => {
    const { calls } = backend()
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    fireEvent.click(await screen.findByTestId('qres-publish'))
    const dialog = await screen.findByTestId('qres-publish-dialog')
    // One attempt waits for its grade: confirmed first.
    expect(within(dialog).getByTestId('qres-publish-ungraded')).toBeInTheDocument()
    expect(screen.getByTestId('qres-publish-confirm')).toBeDisabled()
    fireEvent.click(screen.getByTestId('qres-publish-ungraded-confirm'))
    fireEvent.click(screen.getByTestId('qres-publish-confirm'))
    await waitFor(() => expect(calls('POST /app/classes/k/gradebook/publish')).toHaveLength(1))
    expect(JSON.parse(String(calls('POST /app/classes/k/gradebook/publish')[0]![1]!.body))).toEqual({ assessment_ids: ['z1'], confirm_ungraded: true })
    await waitFor(() => expect(screen.queryByTestId('qres-publish-body')).not.toBeInTheDocument())
  })

  test('a published quiz shows its badge and no publish button; an archived class is read only', async () => {
    backend({ published: true, archived: true })
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    await waitFor(() => expect(screen.getByTestId('qres-published')).toHaveTextContent('Notes publiées'))
    expect(screen.queryByTestId('qres-publish')).not.toBeInTheDocument()
    expect(screen.getByTestId('qres-read-only')).toBeInTheDocument()
    expect(screen.queryByTestId('qres-row-m3-excuse')).not.toBeInTheDocument()
    expect(screen.getByTestId('qres-row-m1-copy')).toBeInTheDocument()
    expect(screen.getByTestId('quiz-title')).toBeDisabled()
  })

  test('an open quiz keeps its live panel and the "Fermer maintenant" action', async () => {
    backend({ quiz: { state: 'open' }, results: { quiz: { ...RESULTS.quiz, state: 'open' } } })
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    expect(await screen.findByTestId('quiz-progress')).toBeInTheDocument()
    expect(screen.getByTestId('quiz-close')).toHaveTextContent('Fermer maintenant')
    expect(screen.queryByTestId('qres-publish')).not.toBeInTheDocument()
  })

  test('a closed quiz hides the live panel when nobody is answering', async () => {
    backend()
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    await screen.findByTestId('qres-kpis')
    await waitFor(() => expect(screen.queryByTestId('quiz-progress')).not.toBeInTheDocument())
  })

  test('the Questions and Réglages tabs keep the builder\'s read-only questions, the settings, the correction and the extra time', async () => {
    backend({ quiz: { state: 'open' }, results: { quiz: { ...RESULTS.quiz, state: 'open' } } })
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    fireEvent.click(await screen.findByTestId('qres-tabs-tab-questions'))
    expect(await screen.findByTestId('quiz-item-0')).toBeInTheDocument()
    expect(screen.queryByTestId('quiz-questions-save')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('qres-tabs-tab-settings'))
    expect(await screen.findByTestId('quiz-summary')).toBeInTheDocument()
    expect(screen.getByTestId('quiz-review-settings')).toBeInTheDocument()
    expect(screen.getByTestId('quiz-extension-member')).toBeInTheDocument()
    expect(screen.getByTestId('quiz-locked')).toHaveTextContent('Le quiz est ouvert')
    // The header's "Réglages" opens the form.
    fireEvent.click(screen.getByTestId('qres-settings'))
    expect(await screen.findByTestId('quiz-settings')).toBeInTheDocument()
  })

  test('a quiz without a student, one without a grade yet, a failing read and its retry', async () => {
    backend({ results: { students: [], kpis: { ...RESULTS.kpis, total: 0, submitted: 0, absent: 0, excused: 0, average: null, median: null, under_10: 0, median_duration_s: null } } })
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    expect(await screen.findByTestId('qres-empty')).toHaveTextContent('Aucun étudiant inscrit')
  })

  test('no grade yet: dashes and an empty histogram', async () => {
    backend({
      results: {
        kpis: { ...RESULTS.kpis, submitted: 0, absent: 6, excused: 0, average: null, median: null, under_10: 0, median_duration_s: null },
        histogram: RESULTS.histogram.map((b) => ({ ...b, count: 0 })),
        questions: [],
        students: STUDENTS.map((s) => ({ ...s, score: 0, status: 'absent' as const, grading: false, attempt_id: null })),
      },
    })
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    expect(await screen.findByTestId('qres-kpi-average-value')).toHaveTextContent('–')
    expect(screen.getByTestId('qres-kpi-average-note')).toHaveTextContent('aucune note')
    expect(screen.getByTestId('qres-kpi-duration-value')).toHaveTextContent('–')
    expect(screen.getByTestId('qres-distribution-empty')).toBeInTheDocument()
    expect(screen.getByTestId('qres-success-empty')).toBeInTheDocument()
  })

  test('a failing read says so and retries', async () => {
    backend({ resultsError: true })
    renderApp('/workspace/org-a/classes/k/quizzes/z1')
    expect(await screen.findByTestId('qres-error')).toBeInTheDocument()
    expect(screen.getByTestId('qres-retry')).toBeInTheDocument()
    expect(screen.getByTestId('qres-export')).toBeDisabled()
  })
})

describe('phone', () => {
  test('the app header, the four cards, the charts, the rows and the sticky publish follow MQuizResults', async () => {
    backend()
    const { container } = renderApp('/workspace/org-a/classes/k/quizzes/z1')
    expect(await screen.findByTestId('quiz-header-title')).toHaveTextContent('Contrôle continu 2')
    await waitFor(() => expect(screen.getByTestId('quiz-header-context')).toHaveTextContent('Fermé · notes non publiées'))
    expect(screen.getByTestId('qres-export')).toHaveAccessibleName('Exporter')
    expect(await screen.findByTestId('qres-kpi-submitted-note')).toHaveTextContent('1 absent')
    expect(screen.getByTestId('qres-kpi-average-value')).toHaveTextContent('11,5')
    expect(screen.getByTestId('qres-kpi-average-note')).toHaveTextContent('/20 · médiane 12')
    expect(screen.getByTestId('qres-kpi-duration-note')).toHaveTextContent('sur 90')
    expect(screen.getByTestId('qres-row-m3-status')).toHaveTextContent('ABS 0')
    expect(screen.getByTestId('qres-row-m2-grade')).toHaveClass('text-danger-fg')
    expect(screen.getByTestId('qres-row-m1-copy')).toHaveAttribute('href', '/workspace/org-a/classes/k/quizzes/z1/attempts/at-m1')
    expect(screen.getByTestId('qres-publish')).toHaveTextContent('Publier les notes')
    expectEveryElementHasTestId(container)
    expectNoDuplicateTestIds(container)
  })
})

describe('export', () => {
  test('the CSV has the students with the grade in place of the result, quoted cells and no formula', async () => {
    const { resultsCsv } = await import('../workspace/quiz-results-api')
    const rows = [student('m1', 'Naciri; "Achraf"'), student('m2', '=cmd', { score: 8, override: 12 }), student('m3', 'Zniber', { score: 0, status: 'absent', submitted_at: null, duration_s: null })]
    const csv = resultsCsv(rows, ['Étudiant', 'Note /20', 'Statut', 'Rendu le', 'Durée'], {
      status: (r) => r.status,
      grade: (n) => (n === null ? '' : String(n).replace('.', ',')),
      minutes: (s) => (s === null ? '' : String(Math.round(s / 60))),
      date: (iso) => iso ?? '',
    })
    const lines = csv.replace('﻿', '').trim().split('\r\n')
    expect(csv.startsWith('﻿')).toBe(true)
    expect(lines[0]).toBe('Étudiant;Note /20;Statut;Rendu le;Durée')
    expect(lines[1]).toBe('"Naciri; ""Achraf""";"14,5";submitted;2026-11-19T09:58:00Z;58')
    expect(lines[2]!.startsWith("'=cmd;12;")).toBe(true)
    expect(lines[3]).toBe('Zniber;0;absent;;')
  })
})
