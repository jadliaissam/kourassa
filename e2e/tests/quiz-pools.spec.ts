import { expect, test, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn, openClassTab } from './helpers'

test.beforeAll(requireAdminEnv)

// M10-T01c's acceptance: a professor builds a quiz with two fixed questions
// and a draw of 3 among 6 in the builder, publishes it; students on a 360 px
// phone (French and Arabic) each get 5 questions, the draws differ, the
// totals are the same, and the professor's attempt view names the draw.

const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10)

async function student(browser: Browser, code: string, name: string): Promise<Page> {
  const page = await (await browser.newContext({ viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true })).newPage()
  const email = `pool-${Date.now()}-${Math.random().toString(36).slice(2, 7)}@e2e.test`
  await page.goto(`/join?code=${code}`)
  await page.getByTestId('join-signup').click()
  await page.getByTestId('signup-name-first').fill(name.split(' ').slice(0, -1).join(' ') || name)
  await page.getByTestId('signup-name-last').fill(name.split(' ').slice(-1)[0]!)
  await page.getByTestId('signup-email').fill(email)
  await page.getByTestId('signup-password').fill('e2e-student-password')
  await page.getByTestId('signup-submit').click()
  const mail = await findMail(email, 'verify_email', '')
  await page.getByTestId('verify-code').fill(/\b(\d{6})\b/.exec(mail.text)![1]!)
  await page.getByTestId('verify-submit').click()
  await page.getByTestId('join-submit').click()
  await page.getByTestId('join-home').click()
  return page
}

interface Started {
  id: string
  questions: { question_id: string; points: number }[]
}

/** Starts the quiz from the class page and answers every question (all true), then submits. */
async function takeQuiz(s: Page, quizId: string): Promise<Started> {
  const started = s.waitForResponse((r) => r.request().method() === 'POST' && /\/quizzes\/[^/]+\/attempts$/.test(r.url()))
  await s.getByTestId(`student-quiz-${quizId}-start`).click()
  const attempt = ((await (await started).json()) as { attempt: Started }).attempt
  await expect(s.getByTestId('attempt-question-title')).toBeVisible()
  // Five questions: the two fixed ones and three drawn.
  await expect(s.getByTestId('attempt-map-5')).toBeVisible()
  await expect(s.getByTestId('attempt-map-6')).toHaveCount(0)
  for (let i = 1; i <= 5; i++) {
    await s.getByTestId('attempt-answer-choice-true').click()
    if (i < 5) await s.getByTestId('attempt-next').click()
  }
  expect(await s.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
  await s.getByTestId('attempt-finish').click()
  await s.getByTestId('attempt-confirm-submit').click()
  await expect(s.getByTestId(`student-quiz-${quizId}-start`)).toBeVisible()
  return attempt
}

test('a professor builds a draw, two students get different draws of the right size and the same total', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(240_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-pools', 'E2E Pools')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `pool-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Pool')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Algo', language: 'fr' } })).json()) as { course: { id: string } }).course
  const question = async (n: number, tags: string[]) => {
    const res = await prof.request.post(`/app/courses/${course.id}/questions`, { data: { kind: 'true_false', prompt_md: `Affirmation numéro ${n}.`, value: true, tags } })
    expect(res.status(), await res.text()).toBe(201)
    return ((await res.json()) as { question: { id: string } }).question.id
  }
  const fixed = [await question(1, ['fixe']), await question(2, ['fixe'])]
  const candidates: string[] = []
  for (let n = 3; n <= 8; n++) candidates.push(await question(n, ['tirage']))

  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const res = await prof.request.post('/app/classes', {
    data: { title: 'L3 Tirages', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true },
  })
  expect(res.status()).toBe(201)
  const cls = ((await res.json()) as { class: { id: string; join_code: string } }).class
  const quizzes = `/app/classes/${cls.id}/quizzes`
  const quiz = ((await (await prof.request.post(quizzes, { data: { title: 'Quiz tirage' } })).json()) as { quiz: { id: string } }).quiz
  // Open since yesterday, until tomorrow: open as soon as it is published, whatever the org's zone.
  const saved = await prof.request.put(`${quizzes}/${quiz.id}`, {
    data: {
      title: 'Quiz tirage', category_id: null, opens_at: `${day(-1)}T08:00`, closes_at: `${day(1)}T20:00`, time_limit_minutes: 30, max_attempts: 5,
      scoring_policy: 'best', navigation: 'free', shuffle_questions: true, shuffle_choices: true, score_rounding: 0,
    },
  })
  expect(saved.status(), await saved.text()).toBe(200)

  // The builder: two fixed questions, then a draw of 3 among the 6 questions of a tag.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/quizzes/${quiz.id}`)
  for (const id of fixed) await prof.getByTestId(`quiz-bank-q-${id}-add`).click()
  await prof.getByTestId('quiz-pool-add').click()
  await prof.getByTestId('quiz-pool-0-title').fill('Tirage de tris')
  await prof.getByTestId('quiz-pool-0-picker-toggle').click()
  await prof.getByTestId('quiz-pool-0-bank-tag').selectOption('tirage')
  await prof.getByTestId('quiz-pool-0-add-tag').click()
  await expect(prof.locator('[data-testid^="quiz-pool-0-c-"][data-testid$="-text"]')).toHaveCount(6)
  // A draw of 4 among 6 is advised against, one of 7 refused before any request, one of 3 is fine.
  await prof.getByTestId('quiz-pool-0-pick').fill('4')
  await expect(prof.getByTestId('quiz-pool-0-advice')).toBeVisible()
  await prof.getByTestId('quiz-pool-0-pick').fill('7')
  await expect(prof.getByTestId('quiz-pool-0-error')).toContainText('Tirez de 1 à 6 questions')
  await expect(prof.getByTestId('quiz-questions-save')).toBeDisabled()
  await prof.getByTestId('quiz-pool-0-pick').fill('3')
  await expect(prof.getByTestId('quiz-pool-0-advice')).toHaveCount(0)
  await expect(prof.getByTestId('quiz-total')).toHaveText('Total : 5 pts, 5 questions par tentative')
  await prof.getByTestId('quiz-questions-save').click()
  await expect(prof.getByText('Questions enregistrées.')).toBeVisible()
  await prof.reload()
  await expect(prof.getByTestId('quiz-pool-0-pick')).toHaveValue('3')
  await expect(prof.getByTestId('quiz-pool-0-title')).toHaveValue('Tirage de tris')
  await expect(prof.getByTestId('quiz-header')).toContainText('5 questions')
  await prof.getByTestId('quiz-publish').click()
  await prof.getByTestId('quiz-publish-confirm').click()
  await expect(prof.getByTestId('quiz-state')).toHaveText('Ouvert')
  // Open: the page is the results screen (UX8-T04); the draw is locked like the questions, in its "Questions" tab.
  await prof.getByTestId('qres-tabs-tab-questions').click()
  await expect(prof.getByTestId('quiz-pool-0-pick')).toBeDisabled()
  await expect(prof.getByTestId('quiz-pool-add')).toHaveCount(0)

  // Two students on a 360 px phone, in French and in Arabic.
  const attempts: Started[] = []
  const sA = await student(browser, cls.join_code, 'Amina Benali')
  await sA.getByTestId(`home-class-link-${cls.id}`).click()
  await openClassTab(sA, 'quizzes')
  attempts.push(await takeQuiz(sA, quiz.id))
  const sB = await student(browser, cls.join_code, 'Youssef Alami')
  await sB.getByTestId('home-shell-topbar-language').click()
  await expect(sB.locator('html')).toHaveAttribute('dir', 'rtl')
  await sB.getByTestId(`home-class-link-${cls.id}`).click()
  await openClassTab(sB, 'quizzes')
  attempts.push(await takeQuiz(sB, quiz.id))
  const drawn = (a: Started) => a.questions.map((q) => q.question_id).filter((id) => !fixed.includes(id)).sort().join()
  // Two draws of 3 among 6 are the same one time in 20: the first student tries again until they differ.
  for (let i = 0; i < 3 && drawn(attempts[0]!) === drawn(attempts[1]!); i++) attempts.push(await takeQuiz(sA, quiz.id))
  expect(new Set(attempts.map(drawn)).size).toBeGreaterThan(1)

  // The same size and the same total; the fixed questions in every attempt, the drawn ones from the candidates.
  for (const a of attempts) {
    expect(a.questions).toHaveLength(5)
    expect(a.questions.reduce((s, q) => s + q.points, 0)).toBe(5)
    for (const id of fixed) expect(a.questions.map((q) => q.question_id)).toContain(id)
    const picked = a.questions.map((q) => q.question_id).filter((id) => !fixed.includes(id))
    expect(new Set(picked).size).toBe(3)
    for (const id of picked) expect(candidates).toContain(id)
    // The student never reads the draw.
    expect(JSON.stringify(a)).not.toContain('pool')
  }

  // The professor's view of an attempt: "Tirage : <titre>" under a drawn question only.
  const read = ((await (await prof.request.get(`${quizzes}/${quiz.id}/attempts/${attempts[0]!.id}`)).json()) as { attempt: { max_points: number } }).attempt
  expect(read.max_points).toBe(5)
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/quizzes/${quiz.id}/attempts/${attempts[0]!.id}`)
  await expect(prof.getByTestId('review-score')).toContainText('/ 5 points')
  await expect(prof.locator('[data-testid^="review-q-"][data-testid$="-pool"]')).toHaveCount(3)
  await expect(prof.locator('[data-testid^="review-q-"][data-testid$="-pool"]').first()).toHaveText('Tirage : Tirage de tris')
  for (const id of fixed) await expect(prof.getByTestId(`review-q-${id}-pool`)).toHaveCount(0)
})
