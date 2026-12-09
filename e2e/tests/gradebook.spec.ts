import { expect, test, type Browser } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// M3-T14's acceptance: grades are entered with the keyboard only, and an
// override shows its marker and its audit entry. M3-T15: a rattrapage column.
// M3-T17: the student's Grades tab after the publication. A professor's class with
// two students (signed up from the join link: mail catcher) and a published
// quiz, built through the API; the grid is used in the browser.

const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10)

// gradesEmail: the student turns the grades email on in "Me" (every
// notification email is off by default, M7-T01d3; the class's switch too,
// turned on by the professor below, M7-T01d4).
async function join(browser: Browser, code: string, name: string, gradesEmail = false): Promise<string> {
  const page = await (await browser.newContext()).newPage()
  const email = `grades-${Date.now()}-${Math.random().toString(36).slice(2, 7)}@e2e.test`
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
  if (gradesEmail) {
    await page.goto('/account')
    const toggle = page.getByTestId('account-email-pref-grades')
    await expect(toggle).not.toBeChecked()
    const saved = page.waitForResponse((r) => r.url().endsWith('/app/notifications/prefs') && r.request().method() === 'PUT' && r.ok())
    await toggle.click()
    await saved
    await expect(toggle).toBeChecked()
  }
  await page.context().close()
  return email
}

test('a professor types grades with the keyboard and overrides a quiz cell; the override is marked and audited', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(120_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-grades', 'E2E Grades')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `grades-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Grades')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Algo', language: 'fr' } })).json()) as { course: { id: string } }).course
  const question = await prof.request.post(`/app/courses/${course.id}/questions`, { data: { kind: 'true_false', prompt_md: 'Un tas est un arbre.', value: true } })
  expect(question.status(), await question.text()).toBe(201)
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const created = await prof.request.post('/app/classes', {
    data: { title: 'L3 Notes', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true },
  })
  expect(created.status()).toBe(201)
  const cls = ((await created.json()) as { class: { id: string; join_code: string } }).class
  const root = `/app/classes/${cls.id}`
  const grading = (await (await prof.request.post(`${root}/grade-categories`, { data: { name: 'Examens', weight: 1 } })).json()) as { categories: { id: string }[] }
  const category = grading.categories[0]!.id
  const quiz = ((await (await prof.request.post(`${root}/quizzes`, { data: { title: 'Quiz 1' } })).json()) as { quiz: { id: string } }).quiz
  const qid = ((await question.json()) as { question: { id: string } }).question.id
  expect((await prof.request.put(`${root}/quizzes/${quiz.id}/items`, { data: { items: [{ question_id: qid, points: 1 }] } })).status()).toBe(200)
  const saved = await prof.request.put(`${root}/quizzes/${quiz.id}`, {
    data: {
      title: 'Quiz 1', category_id: category, opens_at: `${day(-1)}T08:00`, closes_at: `${day(1)}T20:00`, time_limit_minutes: 30, max_attempts: 1,
      scoring_policy: 'best', navigation: 'free', shuffle_questions: true, shuffle_choices: true, score_rounding: 0,
    },
  })
  expect(saved.status(), await saved.text()).toBe(200)
  expect((await prof.request.post(`${root}/quizzes/${quiz.id}/publish`)).status()).toBe(200)
  const amina = await join(browser, cls.join_code, 'Amina Benali', true)
  await join(browser, cls.join_code, 'Youssef Alami')

  // The class lets its students be emailed about grades (off by default,
  // M7-T01d4): the professor turns it on in the class's Réglages tab.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=settings`)
  const classGrades = prof.getByTestId('class-email-grades')
  await expect(classGrades).not.toBeChecked()
  const switched = prof.waitForResponse((r) => r.url().endsWith(`${root}/email-settings`) && r.request().method() === 'PUT' && r.ok())
  await classGrades.click()
  await switched
  await expect(classGrades).toBeChecked()

  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=grades`)
  await expect(prof.getByTestId('gradebook-corner')).toHaveText('2 étudiants')
  // A manual column, over 40, in the category.
  await prof.getByTestId('gradebook-add-column').click()
  await prof.getByTestId('gradebook-column-title').fill('Examen écrit')
  await prof.getByTestId('gradebook-column-points').fill('40')
  await prof.getByTestId('gradebook-column-category').selectOption(category)
  await prof.getByTestId('gradebook-column-save').click()
  const head = prof.locator('[data-testid^="gradebook-col-"][data-kind="manual"]')
  await expect(head).toContainText('Examen écrit')
  const col = (await head.getAttribute('data-testid'))!.replace('gradebook-col-', '')
  const rows = prof.locator('[data-testid^="gradebook-row-"][role="row"]')
  await expect(rows).toHaveCount(2)
  const members = await rows.evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('gradebook-row-', '')))
  const cell = (m: number, c: string) => prof.getByTestId(`gradebook-cell-${members[m]}-${c}`)

  // Keyboard only from here: the names are in order, Amina first.
  await expect(prof.getByTestId(`gradebook-row-${members[0]}-label`)).toHaveText('Amina Benali')
  await cell(0, quiz.id).focus()
  await prof.keyboard.press('ArrowRight')
  await expect(cell(0, col)).toBeFocused()
  await prof.keyboard.type('30')
  await prof.keyboard.press('Enter')
  await expect(cell(1, col)).toBeFocused()
  await prof.keyboard.type('12,5')
  await prof.keyboard.press('Enter')
  await expect(prof.getByTestId(`gradebook-cell-${members[0]}-${col}-value`)).toHaveText('30')
  await expect(prof.getByTestId(`gradebook-cell-${members[1]}-${col}-value`)).toHaveText('12,5')
  // 30 / 40 is 15 on 20, 12,5 / 40 is 6,25: under the pass mark, marked.
  await expect(prof.getByTestId(`gradebook-final-${members[0]}-value`)).toHaveText('15')
  await expect(prof.getByTestId(`gradebook-final-${members[1]}-value`)).toHaveText('6,25')
  await expect(prof.getByTestId(`gradebook-final-${members[1]}-below`)).toBeVisible()
  await expect(cell(1, col)).toHaveAttribute('data-below', 'true')

  // The quiz cell is read-only: Enter opens its override.
  await prof.keyboard.press('ArrowLeft')
  await expect(cell(1, quiz.id)).toBeFocused()
  await prof.keyboard.type('9')
  await expect(prof.getByTestId(`gradebook-cell-${members[1]}-${quiz.id}-input`)).toHaveCount(0)
  await prof.keyboard.press('Enter')
  await prof.getByTestId('gradebook-override-value').fill('16')
  await prof.getByTestId('gradebook-override-reason').fill('Passé sur papier')
  await prof.getByTestId('gradebook-override-save').click()
  await expect(cell(1, quiz.id)).toHaveAttribute('data-overridden', 'true')
  await expect(prof.getByTestId(`gradebook-cell-${members[1]}-${quiz.id}-override`)).toBeVisible()
  await expect(prof.getByTestId(`gradebook-cell-${members[1]}-${quiz.id}-value`)).toHaveText('16')
  // (16 + 6,25) / 2
  await expect(prof.getByTestId(`gradebook-final-${members[1]}-value`)).toHaveText('11,13')
  await expect(prof.getByTestId('gradebook-active-override')).toContainText('Passé sur papier')

  // M3-T15: the exam's rattrapage column, right after it. 15 / 20 for the
  // student who failed the exam (6,25): best of two, the exam counts 15.
  await prof.getByTestId('gradebook-add-column').click()
  await prof.getByTestId('gradebook-column-replaces').selectOption(col)
  await expect(prof.getByTestId('gradebook-column-category')).toHaveCount(0)
  await prof.getByTestId('gradebook-column-title').fill('Rattrapage')
  await prof.getByTestId('gradebook-column-save').click()
  const rattHead = prof.locator('[data-testid^="gradebook-col-"][data-rattrapage="true"]')
  await expect(rattHead).toContainText('Rattrapage')
  const ratt = (await rattHead.getAttribute('data-testid'))!.replace('gradebook-col-', '')
  await cell(1, col).focus()
  await prof.keyboard.press('ArrowRight')
  await expect(cell(1, ratt)).toBeFocused()
  await prof.keyboard.type('15')
  await prof.keyboard.press('Enter')
  await expect(prof.getByTestId(`gradebook-cell-${members[1]}-${col}-counts`)).toHaveText('15/20')
  await expect(prof.getByTestId(`gradebook-cell-${members[1]}-${col}-value`)).toHaveText('12,5')
  // (16 + 15) / 2; the other student, without a rattrapage grade, keeps 15.
  await expect(prof.getByTestId(`gradebook-final-${members[1]}-value`)).toHaveText('15,5')
  await expect(prof.getByTestId(`gradebook-final-${members[0]}-value`)).toHaveText('15')

  // M3-T16: everything is a draft until published; one action, one email
  // per student, without a grade in it.
  await expect(prof.getByTestId(`gradebook-col-${col}-published`)).toHaveText('Brouillon')
  await prof.getByTestId('gradebook-publish').click()
  await expect(prof.getByTestId('gradebook-publish-submit')).toHaveText('Publier 3 colonnes')
  await prof.getByTestId('gradebook-publish-submit').click()
  await expect(prof.getByTestId(`gradebook-col-${col}-published`)).toHaveText('Publiée')
  await expect(prof.getByTestId(`gradebook-col-${quiz.id}-published`)).toHaveText('Publiée')
  await expect(prof.getByTestId('gradebook-publish')).toBeDisabled()
  const mail = await findMail(amina, 'grades_published', 'L3 Notes')
  expect(mail.subject).toContain('L3 Notes')
  expect(mail.text).not.toMatch(/\b(30|15)\b/)
  // Undone at any time: the rattrapage is a draft again; the others stay published.
  await prof.getByTestId(`gradebook-col-${ratt}-published`).click()
  await prof.getByTestId('gradebook-withdraw-submit').click()
  await expect(prof.getByTestId(`gradebook-col-${ratt}-published`)).toHaveText('Brouillon')
  await expect(prof.getByTestId(`gradebook-col-${col}-published`)).toHaveText('Publiée')
  await expect(prof.getByTestId('gradebook-publish')).toBeEnabled()

  // M3-T17: the student's Grades tab shows the published grades and nothing
  // of the withdrawn column; with two students, no class numbers.
  const student = await (await browser.newContext()).newPage()
  await student.goto(`/login?returnTo=${encodeURIComponent('/home/grades')}`)
  await student.getByTestId('login-email').fill(amina)
  await student.getByTestId('login-password').fill('e2e-student-password')
  await student.getByTestId('login-submit').click()
  const mine = `grades-${cls.id}`
  await expect(student.getByTestId(`${mine}-col-${col}-value`)).toHaveText('30 / 40')
  await expect(student.getByTestId(`${mine}-col-${col}-on20`)).toHaveText('soit 15 / 20')
  await expect(student.getByTestId(`${mine}-col-${col}-stats-hidden`)).toBeVisible()
  await expect(student.getByTestId(`${mine}-col-${quiz.id}-status`)).toHaveText('En attente')
  await expect(student.getByTestId(`${mine}-col-${ratt}`)).toHaveCount(0)
  await expect(student.getByTestId(mine)).not.toContainText('Rattrapage')
  // The rattrapage is a draft: no average of its category, no final.
  await expect(student.getByTestId(`${mine}-final-pending`)).toBeVisible()
  await expect(student.getByTestId(`${mine}-final-value`)).toHaveCount(0)
  // Live: the professor withdraws the exam too; it leaves the student's screen, then comes back.
  await prof.getByTestId(`gradebook-col-${col}-published`).click()
  await prof.getByTestId('gradebook-withdraw-submit').click()
  await expect(prof.getByTestId(`gradebook-col-${col}-published`)).toHaveText('Brouillon')
  await expect(student.getByTestId(`${mine}-col-${col}`)).toHaveCount(0)
  await prof.getByTestId('gradebook-publish').click()
  await prof.getByTestId('gradebook-publish-submit').click()
  await expect(prof.getByTestId(`gradebook-col-${col}-published`)).toHaveText('Publiée')
  await expect(prof.getByTestId(`gradebook-col-${ratt}-published`)).toHaveText('Publiée')
  // Everything is published now: the exam's grade again, and the final (15: her quiz is still open).
  await expect(student.getByTestId(`${mine}-col-${col}-value`)).toHaveText('30 / 40')
  await expect(student.getByTestId(`${mine}-final-value`)).toHaveText('15 / 20')
  await student.context().close()

  // Kept after a reload, and in the institution's audit log.
  await prof.reload()
  await expect(cell(1, quiz.id)).toHaveAttribute('data-overridden', 'true')
  await expect(prof.getByTestId(`gradebook-cell-${members[0]}-${col}-value`)).toHaveText('30')
  await expect(prof.getByTestId(`gradebook-cell-${members[1]}-${col}-counts`)).toHaveText('15/20')
  await page.goto('/admin/audit')
  await page.getByTestId('audit-action').selectOption('gradebook.')
  await page.getByTestId('audit-apply').click()
  await expect(page.locator('[data-testid^="audit-row-action-"]', { hasText: 'gradebook.override_set' }).first()).toBeVisible()
  // Its details name the class and the cell by their IDs (shortened), not the grade or the reason.
  const details = page.locator('[data-testid^="audit-row-meta-"]', { hasText: 'excused=false' }).first()
  await expect(details).toContainText(`class:${cls.id.slice(0, 8)}`)
  await expect(details).not.toContainText('Passé sur papier')
})
