import { expect, test, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// M5's journey (M5-T07b, the demo checklist in short). An assignment: the
// professor attaches a rubric (3 criteria × 4 levels); a student on a phone
// submits text and a PDF before the due date; a late assignment is refused,
// then extended for that student, who submits; the professor speed-grades
// from the keyboard with the rubric and a comment, ticks "Montrer la
// grille" and publishes; the student reads the total, the comment and the
// criteria. A quiz with an essay question in the `key` review mode: the
// attempt shows "En attente de correction" until the professor grades the
// answer in the question's speed grader; no "Revoir mes réponses" before the
// close and the publication, the review with the key after. Data rights,
// overrides and the refusals of other callers are the backend's tests
// (docs/releases/v1.2.md).

// Unique across parallel workers (two runs in the same millisecond took the same address).
const unique = () => `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`
const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10)

/** A keystroke on the page, never inside a field (the grader's shortcuts). */
async function press(page: Page, ...keys: string[]) {
  for (const k of keys) await page.keyboard.press(k)
}

test('an assignment graded with a rubric, and a quiz essay reviewed with its key', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(180_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-m5', 'E2E M5')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `m5-prof-${unique()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Cinq')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  // Through the API: the course, the class, a category, the rubric, the questions and the quiz.
  const post = async <T,>(url: string, data: unknown): Promise<T> => {
    const res = await prof.request.post(url, { data })
    expect(res.status(), await res.text()).toBeLessThan(300)
    return (await res.json()) as T
  }
  const put = async (url: string, data: unknown) => {
    const res = await prof.request.put(url, { data })
    expect(res.status(), await res.text()).toBe(200)
  }
  const course = (await post<{ course: { id: string } }>('/app/courses', { title: 'Génie logiciel', language: 'fr' })).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const cls = (
    await post<{ class: { id: string; join_code: string } }>('/app/classes', {
      title: 'L3 GL',
      course_id: course.id,
      semester_id: years.years[0]!.semesters[0]!.id,
      join_auto_approve: true,
    })
  ).class
  const root = `/app/classes/${cls.id}`
  const category = (await post<{ categories: { id: string }[] }>(`${root}/grade-categories`, { name: 'Devoirs', weight: 1 })).categories[0]!.id
  const levels = (points: number[]) => points.map((p, i) => ({ title: ['Insuffisant', 'Passable', 'Bien', 'Très bien'][i], description: '', points: p }))
  const rubric = (
    await post<{ rubric: { id: string } }>('/app/rubrics', {
      title: 'Rapport écrit',
      description: '',
      criteria: [
        { title: 'Fond', description: '', levels: levels([0, 3, 5, 7]) },
        { title: 'Forme', description: '', levels: levels([0, 2, 4, 6]) },
        { title: 'Code', description: '', levels: levels([0, 3, 5, 7]) },
      ],
    })
  ).rubric
  const assignments = `${root}/assignments`
  const makeAssignment = async (title: string, closes: string) => {
    const a = (await post<{ assignment: { id: string } }>(assignments, { title, max_points: 20, category_id: category, opens_at: '', closes_at: closes, body_md: 'Rendez votre rapport.' })).assignment
    await post(`${assignments}/${a.id}/open`, {})
    return a.id
  }
  const report = await makeAssignment('Rapport de projet', `${day(7)}T18:00`)
  // Due yesterday: a save is refused until the professor extends it.
  const late = await makeAssignment('Compte rendu de TP', `${day(-1)}T08:00`)

  const question = async (body: unknown) => (await post<{ question: { id: string } }>(`/app/courses/${course.id}/questions`, body)).question.id
  const essay = await question({ kind: 'essay', prompt_md: 'Expliquez le principe **ouvert/fermé**.', max_words: 200, guidance: 'Ouvert à l’extension, fermé à la modification.' })
  const tf = await question({ kind: 'true_false', prompt_md: 'Un test unitaire touche la base de données.', value: false })
  const quizzes = `${root}/quizzes`
  const quiz = (await post<{ quiz: { id: string } }>(quizzes, { title: 'Quiz SOLID' })).quiz.id
  await put(`${quizzes}/${quiz}/items`, { items: [{ question_id: essay, points: 4 }, { question_id: tf, points: 1 }] })
  await put(`${quizzes}/${quiz}`, {
    title: 'Quiz SOLID', category_id: category, opens_at: `${day(-1)}T08:00`, closes_at: `${day(1)}T20:00`, time_limit_minutes: 30, max_attempts: 1,
    scoring_policy: 'best', navigation: 'free', shuffle_questions: false, shuffle_choices: false, score_rounding: 0,
  })
  await post(`${quizzes}/${quiz}/publish`, {})

  // The student joins on a phone.
  const s = await (await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true })).newPage()
  const email = `m5-${unique()}@e2e.test`
  await s.goto(`/join?code=${cls.join_code}`)
  await s.getByTestId('join-signup').click()
  await s.getByTestId('signup-name-first').fill('Amina')
  await s.getByTestId('signup-name-last').fill('Benali')
  await s.getByTestId('signup-email').fill(email)
  await s.getByTestId('signup-password').fill('e2e-student-password')
  await s.getByTestId('signup-submit').click()
  const mail = await findMail(email, 'verify_email', '')
  await s.getByTestId('verify-code').fill(/\b(\d{6})\b/.exec(mail.text)![1]!)
  await s.getByTestId('verify-submit').click()
  await s.getByTestId('join-submit').click()
  await expect(s.getByTestId('join-status')).toBeVisible()
  await s.getByTestId('join-home').click()
  await expect(s.getByTestId(`home-class-title-${cls.id}`)).toBeVisible()
  const subs = (await (await prof.request.get(`${assignments}/${report}/submissions`)).json()) as { students: { member_id: string }[] }
  const member = subs.students[0]!.member_id

  // The professor attaches the rubric from the assignment's page.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/assignments/${report}`)
  await prof.getByTestId('assignment-tabs-tab-rubric').click()
  await prof.getByTestId('assignment-rubric-picker').selectOption(rubric.id)
  await prof.getByTestId('assignment-rubric-submit').click()
  await expect(prof.getByTestId('assignment-rubric-name')).toHaveText('Rapport écrit')
  await expect(prof.locator('[data-testid^="assignment-rubric-c"][data-testid$="-levels"]')).toHaveCount(3)

  // The student submits text and a PDF before the due date.
  await s.goto(`/home/classes/${cls.id}?tab=assignments`)
  const item = `student-assignment-${report}`
  await s.getByTestId(`${item}-toggle`).click()
  await s.getByTestId(`${item}-form-text`).fill('Voici mon rapport : architecture hexagonale, tests et CI.')
  const pdf = Buffer.from('%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n')
  await s.getByTestId(`${item}-form-add`).setInputFiles({ name: 'rapport.pdf', mimeType: 'application/pdf', buffer: pdf })
  await expect(s.locator(`[data-testid^="${item}-form-file-"][data-testid$="-name"]`)).toContainText('rapport.pdf')
  await s.getByTestId(`${item}-form-save`).click()
  await expect(s.getByTestId(`${item}-done`)).toBeVisible()

  // The late assignment: no form, and a save is refused by the server.
  const lateItem = `student-assignment-${late}`
  await expect(s.getByTestId(`${lateItem}-todo`)).toHaveText('Non rendu')
  await s.getByTestId(`${lateItem}-toggle`).click()
  await expect(s.getByTestId(`${lateItem}-form-none`)).toBeVisible()
  const refused = await s.request.put(`/app/me/classes/${cls.id}/assignments/${late}/submission`, { data: { rev: 0, text_md: 'En retard', file_ids: [] } })
  expect(refused.status()).toBe(409)
  expect(((await refused.json()) as { error: { code: string } }).error.code).toBe('assignment_closed')
  // Extended for that student until the day after tomorrow: the form opens.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/assignments/${late}`)
  await prof.getByTestId(`assignment-sub-${member}-extension`).click()
  await prof.getByTestId('assignment-extension-until').fill(`${day(2)}T18:00`)
  await prof.getByTestId('assignment-extension-submit').click()
  await expect(prof.getByTestId(`assignment-sub-${member}-extension`)).toContainText('Prolongé')
  await s.reload()
  await expect(s.getByTestId(`${lateItem}-extension`)).toBeVisible()
  await s.getByTestId(`${lateItem}-toggle`).click()
  await s.getByTestId(`${lateItem}-form-text`).fill('Compte rendu rendu avec la prolongation.')
  await s.getByTestId(`${lateItem}-form-save`).click()
  await expect(s.getByTestId(`${lateItem}-done`)).toBeVisible()

  // Speed grading from the keyboard: a level per criterion (4, 3, 4 → 7 + 4 + 7), then the comment.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/assignments/${report}`)
  await prof.getByTestId('assignment-grader').click()
  await expect(prof.getByTestId('grader-c0')).toBeVisible()
  await expect(prof.getByTestId('grader-position')).toHaveText('1 / 1')
  await press(prof, '4', '3', '4')
  await expect(prof.getByTestId('grader-total')).toContainText('18')
  await press(prof, 'c')
  await expect(prof.getByTestId('grader-comment')).toBeFocused()
  await prof.keyboard.type('Bon rapport, soignez la mise en page.')
  await press(prof, 'Escape')
  await expect(prof.getByTestId('grader-status')).toHaveText('Enregistré')
  await expect
    .poll(async () => {
      const q = (await (await prof.request.get(`${assignments}/${report}/grading`)).json()) as { students: { value: number | null; comment: string }[] }
      return q.students[0]
    })
    .toEqual(expect.objectContaining({ value: 18, comment: 'Bon rapport, soignez la mise en page.' }))

  // "Montrer la grille" ticked, then published.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/assignments/${report}`)
  // Controlled: it turns checked once the server has saved it.
  await prof.getByTestId('assignment-show-rubric').click()
  await expect(prof.getByTestId('assignment-show-rubric')).toBeChecked()
  await post(`${root}/gradebook/publish`, { assessment_ids: [report] })

  // The student reads the total, the comment and the criteria.
  await s.goto(`/home/classes/${cls.id}?tab=grades`)
  const col = `student-class-grades-col-${report}`
  await expect(s.getByTestId(`${col}-grade`)).toContainText('18')
  await expect(s.getByTestId(`${col}-feedback-comment-text`)).toHaveText('Bon rapport, soignez la mise en page.')
  await s.getByTestId(`${col}-feedback-rubric-toggle`).click()
  await expect(s.locator(`[data-testid^="${col}-feedback-criterion-"][data-testid$="-title"]`)).toHaveText(['Fond', 'Forme', 'Code'])
  await expect(s.getByTestId(`${col}-feedback-criterion-1-level`)).toContainText('Bien')
  await expect(s.getByTestId(`${col}-feedback-rubric-total`)).toContainText('18')

  // The quiz in the `key` review mode, set on the quiz's page.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/quizzes/${quiz}`)
  // An open quiz is its results screen (UX8-T04): the correction is in its "Réglages" tab.
  await prof.getByTestId('qres-tabs-tab-settings').click()
  await prof.getByTestId('quiz-review-settings-mode-key-option').click()
  await expect.poll(async () => ((await (await prof.request.get(`${quizzes}/${quiz}`)).json()) as { quiz: { review_mode: string } }).quiz.review_mode).toBe('key')

  // The student answers the essay and the true/false on the phone, and submits.
  await s.goto(`/home/classes/${cls.id}?tab=quizzes`)
  await s.getByTestId(`student-quiz-${quiz}-start`).click()
  await expect(s.getByTestId('attempt-question-title')).toHaveText('Question 1 / 2')
  await s.getByTestId('attempt-answer-essay-text').fill('Une classe est ouverte à l’extension et fermée à la modification.')
  await s.getByTestId('attempt-next').click()
  await s.getByTestId('attempt-answer-choice-false').click()
  await expect(s.getByTestId('attempt-save-state')).toHaveAttribute('data-state', 'saved')
  await s.getByTestId('attempt-finish').click()
  await s.getByTestId('attempt-confirm-submit').click()
  // Pending until the essay is graded; no review.
  await expect(s.getByTestId(`student-result-${quiz}-grading`)).toHaveText('En attente de correction')
  await expect(s.getByTestId(`student-result-${quiz}-review`)).toHaveCount(0)

  // The professor grades the answer in the question's speed grader: points and a comment, from the keyboard.
  await prof.getByTestId('qres-tabs-tab-questions').click()
  await prof.getByTestId('quiz-item-0-grade').click()
  await expect(prof.getByTestId('grader-position')).toHaveText('1 / 1')
  await press(prof, 'g')
  await expect(prof.getByTestId('grader-points')).toBeFocused()
  await prof.keyboard.type('3,5')
  await press(prof, 'Escape', 'c')
  await expect(prof.getByTestId('grader-comment')).toBeFocused()
  await prof.keyboard.type('Juste ; donnez un exemple.')
  await press(prof, 'Escape')
  await expect(prof.getByTestId('grader-status')).toHaveText('Enregistré')

  // Scored, not published: still no review, the route says 404.
  await s.goto(`/home/classes/${cls.id}?tab=quizzes`)
  await expect(s.getByTestId(`student-result-${quiz}-pending`)).toBeVisible()
  await expect(s.getByTestId(`student-result-${quiz}-review`)).toHaveCount(0)
  // Closed for everyone but not published: still nothing.
  await post(`${quizzes}/${quiz}/close`, {})
  expect((await s.request.get(`/app/me/classes/${cls.id}/quizzes/${quiz}/review`)).status()).toBe(404)
  await s.reload()
  await expect(s.getByTestId(`student-result-${quiz}-pending`)).toBeVisible()
  await expect(s.getByTestId(`student-result-${quiz}-review`)).toHaveCount(0)

  // Published: the score, "Revoir mes réponses", the essay with its grade and comment, the key.
  await post(`${root}/gradebook/publish`, { assessment_ids: [quiz] })
  await s.reload()
  await expect(s.getByTestId(`student-result-${quiz}-score`)).toBeVisible()
  await s.getByTestId(`student-result-${quiz}-review`).click()
  await expect(s.getByTestId('quiz-review-header')).toContainText('Quiz SOLID')
  const cards = s.locator('[data-testid^="quiz-review-attempt-1-q-"]')
  await expect(cards.locator('[data-testid$="-essay"]')).toHaveText('Une classe est ouverte à l’extension et fermée à la modification.')
  await expect(cards.locator('[data-testid$="-feedback-comment-text"]')).toHaveText('Juste ; donnez un exemple.')
  await expect(cards.locator('[data-testid$="-earned"]').first()).toContainText('3,5')
  await expect(cards.locator('[data-testid$="-expected-text"]')).toHaveText('Faux')
  // The grading notes never reach the student.
  await expect(s.getByTestId('quiz-review')).not.toContainText('Ouvert à l’extension')
})
