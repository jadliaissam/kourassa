import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn, openClassTab } from './helpers'

test.beforeAll(requireAdminEnv)

// M4's journey (M4-T09d, the demo checklist in short): a normal lab opened
// by the professor shows "TP en cours" live on the student's phone; the
// student answers with text and a screenshot; the professor's grid fills
// live and their quick feedback reaches the phone live; the lab is graded
// /20 in the TP category from the grid, published, and seen in the
// student's grades; the lab is imported into another class as a draft
// without dates. Live labs, reopens and data rights are covered by the
// backend and component tests (docs/specs/labs.md).
test('a lab from opening to grade and import', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(120_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-labs', 'E2E Labs')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `labs-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Labs')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Bases de données', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const semester = years.years[0]!.semesters[0]!.id
  const make = async (title: string) => {
    const res = await prof.request.post('/app/classes', { data: { title, course_id: course.id, semester_id: semester, join_auto_approve: true } })
    return ((await res.json()) as { class: { id: string; join_code: string } }).class
  }
  const cls = await make('L3 BD')
  const other = await make('L2 BD')
  const cats = (await (await prof.request.post(`/app/classes/${cls.id}/grade-categories`, { data: { name: 'TP', weight: 1 } })).json()) as { categories: { id: string; name: string }[] }
  const tp = cats.categories.find((c) => c.name === 'TP')!.id

  // The student joins on a phone.
  const s = await (await browser.newContext({ viewport: { width: 390, height: 844 } })).newPage()
  const email = `labs-${Date.now()}@e2e.test`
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
  await expect(s.getByTestId(`home-class-lab-${cls.id}`)).toHaveCount(0)

  // A normal lab with one exercise, due in a week; opened: "TP en cours" appears live.
  const labs = `/app/classes/${cls.id}/labs`
  type LabAnswer = { lab: { id: string; exercises_list: { id: string }[]; grade: { column_id: string } | null } }
  const lab = ((await (await prof.request.post(labs, { data: { title: 'TP Jointures', kind: 'normal' } })).json()) as LabAnswer).lab
  const due = new Date(Date.now() + 7 * 86_400_000).toISOString().slice(0, 10)
  expect((await prof.request.put(`${labs}/${lab.id}`, { data: { title: 'TP Jointures', body_md: '# Consignes\n\nÉcrivez la jointure.', opens_at: '', closes_at: `${due}T18:00` } })).status()).toBe(200)
  const ex = ((await (await prof.request.post(`${labs}/${lab.id}/exercises`, { data: { title: 'Jointure interne', body_md: 'Joignez `etudiants` et `notes`.' } })).json()) as LabAnswer).lab.exercises_list[0]!.id
  expect((await prof.request.post(`${labs}/${lab.id}/open`)).status()).toBe(200)
  await expect(s.getByTestId(`home-class-lab-${cls.id}`)).toContainText('TP en cours · jusqu’à')

  // The professor follows the grid.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/labs/${lab.id}`)
  await expect(prof.getByTestId('lab-grid-table')).toBeVisible()

  // The student answers with text and a screenshot.
  await s.getByTestId(`home-class-link-${cls.id}`).click()
  await openClassTab(s, 'labs')
  await s.getByTestId(`student-lab-${lab.id}-open`).click()
  const answer = `student-lab-exercise-${ex}-answer`
  await s.getByTestId(`${answer}-text`).fill('SELECT * FROM etudiants JOIN notes USING (id);')
  // A 1×1 PNG.
  const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==', 'base64')
  await s.getByTestId(`${answer}-add`).setInputFiles({ name: 'capture.png', mimeType: 'image/png', buffer: png })
  await expect(s.locator(`[data-testid^="${answer}-file-"][data-testid$="-link"]`)).toHaveCount(1)
  await s.getByTestId(`${answer}-save`).click()
  await expect(s.getByTestId(`${answer}-status`)).toContainText('Enregistrée')

  // The grid fills live; the professor marks it OK with a comment; the phone shows it live.
  const subs = (await (await prof.request.get(`${labs}/${lab.id}/submissions`)).json()) as { students: { member_id: string }[] }
  const member = subs.students[0]!.member_id
  const cell = prof.getByTestId(`lab-grid-cell-${member}-${ex}-open`)
  await expect(cell).toBeVisible()
  await cell.click()
  const fb = prof.locator('[data-testid^="lab-answer-"][data-testid$="-feedback"]')
  await expect(fb).toBeVisible()
  await prof.locator('[data-testid^="lab-answer-"][data-testid$="-feedback-comment"]').fill('Bien, pensez aux alias.')
  await prof.locator('[data-testid^="lab-answer-"][data-testid$="-feedback-ok"]').click()
  await expect(s.getByTestId(`student-lab-exercise-${ex}-feedback`)).toContainText('Bien, pensez aux alias.')

  // Graded /20 in TP, from the lab; the grade typed in the grid.
  await prof.getByTestId('lab-tabs-tab-settings').click()
  await prof.getByTestId('lab-grade-category').selectOption(tp)
  // Controlled: it turns checked once the server has made the column.
  await prof.getByTestId('lab-grade-on').click()
  await expect(prof.getByTestId('lab-grade-on')).toBeChecked()
  await expect(prof.getByTestId('lab-grade-published')).toHaveText('Notes en brouillon')
  await prof.getByTestId('lab-tabs-tab-answers').click()
  const input = prof.getByTestId(`lab-grid-grade-${member}-input`)
  await input.fill('15,5')
  await input.press('Enter')
  const column = ((await (await prof.request.get(`${labs}/${lab.id}`)).json()) as LabAnswer).lab.grade!.column_id
  await expect
    .poll(async () => {
      const book = (await (await prof.request.get(`/app/classes/${cls.id}/gradebook`)).json()) as { columns: { id: string }[]; students: { cells: { value: number | null }[] }[] }
      return book.students[0]?.cells[book.columns.findIndex((c) => c.id === column)]?.value
    })
    .toBe(15.5)
  // Published (the gradebook's publication): the student sees it.
  expect((await prof.request.post(`/app/classes/${cls.id}/gradebook/publish`, { data: { assessment_ids: [column] } })).status()).toBe(200)
  await s.goto(`/home/classes/${cls.id}?tab=grades`)
  await expect(s.getByTestId(`student-class-grades-col-${column}-grade`)).toContainText('15,5')

  // Imported into the other class: a draft, no dates, no grade.
  await prof.goto(`/workspace/${orgId}/classes/${other.id}?tab=labs`)
  await prof.getByTestId('labs-import-open').click()
  await prof.getByTestId('labs-import-source').selectOption(cls.id)
  await prof.getByTestId(`labs-import-l-${lab.id}`).click()
  await prof.getByTestId('labs-import-submit').click()
  await expect(prof.locator('[data-testid^="labs-l-"][data-testid$="-open"]')).toHaveText(['TP Jointures'])
  const copies = (await (await prof.request.get(`/app/classes/${other.id}/labs`)).json()) as { labs: { state: string; closes_at: string | null; exercises: number }[] }
  expect(copies.labs).toEqual([expect.objectContaining({ state: 'draft', closes_at: null, exercises: 1 })])
})
