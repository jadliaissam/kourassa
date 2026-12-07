import { expect, test, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// Absence alerts (M7-T07b): the professor sets the class's limit to 4 in the
// Overview; the student's third unexcused absence warns them (bell, and the
// count in their Présence section), the fourth tells them and the professor
// (whose bell names the student and leads to their page); an excuse (a
// correction to excused) brings the count below the limit and re-arms it, so
// the next absence tells both again. Levels, limit changes, emails and races
// are covered by the backend and component tests (docs/specs/attendance.md,
// "Absence alerts (M7-T07)").

async function joinAs(browser: Browser, code: string, name: string, email: string): Promise<Page> {
  const s = await (await browser.newContext({ viewport: { width: 390, height: 844 } })).newPage()
  await s.goto(`/join?code=${code}`)
  await s.getByTestId('join-signup').click()
  await s.getByTestId('signup-name-first').fill(name.split(' ').slice(0, -1).join(' ') || name)
  await s.getByTestId('signup-name-last').fill(name.split(' ').slice(-1)[0]!)
  await s.getByTestId('signup-email').fill(email)
  await s.getByTestId('signup-password').fill('e2e-student-password')
  await s.getByTestId('signup-submit').click()
  const mail = await findMail(email, 'verify_email', '')
  await s.getByTestId('verify-code').fill(/\b(\d{6})\b/.exec(mail.text)![1]!)
  await s.getByTestId('verify-submit').click()
  await s.getByTestId('join-submit').click()
  await expect(s.getByTestId('join-status')).toBeVisible()
  return s
}

test('limit 4: the third absence warns, the fourth tells the student and the professor, an excuse re-arms', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(120_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-absences', 'E2E Absences')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `abs-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Absences')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Compilation', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const created = await prof.request.post('/app/classes', { data: { title: 'M1 Compilation', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })
  expect(created.status()).toBe(201)
  const cls = ((await created.json()) as { class: { id: string; join_code: string } }).class
  const base = `/app/classes/${cls.id}`

  // The limit, in the Overview: off by default, then 4.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=settings`)
  await expect(prof.getByTestId('class-absence-limit-state')).toHaveText('Désactivée : aucune alerte d’absences.')
  await prof.getByTestId('class-absence-limit-input').fill('4')
  await prof.getByTestId('class-absence-limit-save').click()
  await expect(prof.getByText('Limite d’absences enregistrée.')).toBeVisible()
  await expect(prof.getByTestId('class-absence-limit-state')).toContainText('une absence avant la limite (3), puis prévenu à la limite (4)')

  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `abs-a-${Date.now()}@e2e.test`)
  const members = ((await (await prof.request.get(`${base}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  const member = members.find((m) => m.display_name === 'Amina Benali')!.id

  // An absence: a whole-class session started and closed without her.
  const absent = async () => {
    const started = await prof.request.post(`${base}/attendance/sessions`, { data: {} })
    expect(started.status()).toBe(201)
    const id = ((await started.json()) as { session: { id: string } }).session.id
    expect((await prof.request.post(`${base}/attendance/sessions/${id}/close`)).status()).toBe(200)
    return id
  }

  await amina.goto(`/home/classes/${cls.id}?tab=attendance`)
  await absent()
  await absent()
  await expect(amina.getByTestId('student-absence-count')).toHaveText('Absences non justifiées : 2 / 4')
  await expect(amina.getByTestId('student-absence')).toHaveAttribute('data-level', 'ok')

  // The third warns her: the count turns to a warning, the bell tells her.
  const bell = 'student-class-shell-topbar-bell'
  const items = (p: Page, shell: string, kind: string) => p.locator(`[data-testid^="${shell}-item-"][data-kind="${kind}"]`)
  await absent()
  await expect(amina.getByTestId('student-absence-count')).toHaveText('Absences non justifiées : 3 / 4')
  await expect(amina.getByTestId('student-absence')).toHaveAttribute('data-level', 'warning')
  await expect(amina.getByTestId(`${bell}-badge`)).toBeVisible()
  await expect(amina.getByTestId(bell)).toHaveAccessibleName('Notifications, 1 non lue')
  await amina.getByTestId(bell).click()
  await expect(items(amina, bell, 'absence.warning')).toHaveCount(1)
  await expect(items(amina, bell, 'absence.warning')).toContainText('Attention, 3 absences non justifiées en')
  await amina.keyboard.press('Escape')

  // The fourth: the limit, for her and for the professor (by name).
  const fourth = await absent()
  await expect(amina.getByTestId('student-absence')).toHaveAttribute('data-level', 'limit')
  await expect(amina.getByTestId('student-absence-note')).toContainText('Vous avez atteint la limite')
  await amina.getByTestId(bell).click()
  await expect(items(amina, bell, 'absence.limit')).toHaveCount(1)
  await expect(items(amina, bell, 'absence.limit')).toContainText('Limite d’absences atteinte en')
  await expect(items(amina, bell, 'absence.warning')).toHaveCount(1)
  await amina.keyboard.press('Escape')

  const pbell = 'prof-shell-topbar-bell'
  await prof.reload()
  await prof.getByTestId(pbell).click()
  const reached = items(prof, pbell, 'absence.limit_reached')
  await expect(reached).toHaveCount(1)
  // The name and the class title are isolated (FSI … PDI) in the sentence.
  await expect(reached).toContainText(/Amina Benali\u2069? a atteint la limite d’absences en/)
  await expect(reached).toContainText('4 absences non justifiées (limite : 4)')
  await reached.click()
  await expect(prof).toHaveURL(new RegExp(`/workspace/${orgId}/classes/${cls.id}/students/${member}$`))

  // An excuse (a correction to excused) brings her to 3: the limit re-arms
  // silently (the warning is still held), and the next absence tells again.
  const excused = await prof.request.put(`${base}/attendance/sessions/${fourth}/records/${member}`, { data: { status: 'excused', reason: 'Certificat médical' } })
  expect(excused.status()).toBe(200)
  // A re-arm tells nothing (no bell item, no session event reaches her), so
  // her page shows the new count only once read again: a reload (spec, Open).
  await amina.reload()
  await expect(amina.getByTestId('student-absence-count')).toHaveText('Absences non justifiées : 3 / 4')
  await expect(amina.getByTestId('student-absence')).toHaveAttribute('data-level', 'warning')

  await absent()
  await expect(amina.getByTestId('student-absence-count')).toHaveText('Absences non justifiées : 4 / 4')
  await amina.getByTestId(bell).click()
  await expect(items(amina, bell, 'absence.limit')).toHaveCount(2)
  await expect(items(amina, bell, 'absence.warning')).toHaveCount(1)
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}`)
  await prof.getByTestId(pbell).click()
  await expect(items(prof, pbell, 'absence.limit_reached')).toHaveCount(2)
})
