import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// M3-T10's acceptance: a student's class list shows a quiz's badge live when
// its window opens and drops it at close, without a reload. The opening here
// is a publish of a quiz already open (announced at once); openings and
// closings that come with the clock go through the sweeper the same way
// (backend: internal/quizzes/windows_test.go).
test('the open-quiz badge appears live, sorts the class first, and goes at close', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(90_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-badges', 'E2E Badges')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `badges-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Badges')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Algo', language: 'fr' } })).json()) as { course: { id: string } }).course
  const question = await prof.request.post(`/app/courses/${course.id}/questions`, { data: { kind: 'true_false', prompt_md: 'Un tas est complet.', value: true } })
  const qid = ((await question.json()) as { question: { id: string } }).question.id
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const semester = years.years[0]!.semesters[0]!.id
  const make = async (title: string) => {
    const res = await prof.request.post('/app/classes', { data: { title, course_id: course.id, semester_id: semester, join_auto_approve: true } })
    return ((await res.json()) as { class: { id: string; join_code: string } }).class
  }
  // Two classes: the one with the quiz is created first, so without a quiz it comes last.
  const quizClass = await make('L3 Quiz')
  const other = await make('L2 Autre')

  // The student joins both, on a phone.
  const s = await (await browser.newContext({ viewport: { width: 390, height: 844 } })).newPage()
  const email = `badges-${Date.now()}@e2e.test`
  await s.goto(`/join?code=${quizClass.join_code}`)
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
  await s.goto(`/join?code=${other.join_code}`)
  await s.getByTestId('join-submit').click()
  await expect(s.getByTestId('join-status')).toBeVisible()
  await s.getByTestId('join-home').click()
  const titles = s.locator('[data-testid^="home-class-title-"]')
  await expect(titles).toHaveText(['L2 Autre', 'L3 Quiz'])
  await expect(s.getByTestId(`home-class-quiz-${quizClass.id}`)).toHaveCount(0)

  // The professor publishes a quiz open since yesterday: the badge appears, the class comes first.
  const quizzes = `/app/classes/${quizClass.id}/quizzes`
  const quiz = ((await (await prof.request.post(quizzes, { data: { title: 'Quiz 1' } })).json()) as { quiz: { id: string } }).quiz
  await prof.request.put(`${quizzes}/${quiz.id}/items`, { data: { items: [{ question_id: qid, points: 1 }] } })
  const day = (d: number) => new Date(Date.now() + d * 86_400_000).toISOString().slice(0, 10)
  await prof.request.put(`${quizzes}/${quiz.id}`, {
    data: { title: 'Quiz 1', category_id: null, opens_at: `${day(-1)}T08:00`, closes_at: `${day(1)}T20:00`, time_limit_minutes: null, max_attempts: 1, scoring_policy: 'best', navigation: 'free', shuffle_questions: true, shuffle_choices: true, score_rounding: 0 },
  })
  expect((await prof.request.post(`${quizzes}/${quiz.id}/publish`)).status()).toBe(200)
  await expect(s.getByTestId(`home-class-quiz-${quizClass.id}`)).toContainText('Quiz ouvert · jusqu’à')
  await expect(titles).toHaveText(['L3 Quiz', 'L2 Autre'])

  // Closed by hand: the badge goes, the order comes back.
  expect((await prof.request.post(`${quizzes}/${quiz.id}/close`)).status()).toBe(200)
  await expect(s.getByTestId(`home-class-quiz-${quizClass.id}`)).toHaveCount(0)
  await expect(titles).toHaveText(['L2 Autre', 'L3 Quiz'])
})
