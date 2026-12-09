import { expect, test, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// Announcements (M7-T02b): the professor writes one in the "Annonces" tab to
// one group; that group's student sees it live on the class page, another
// group's student does not. Scheduling, edits,
// deletes and read-only modes are covered by the component and backend
// tests (docs/specs/announcements.md).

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

test('an announcement to one group reaches only that group', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(120_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-announcements', 'E2E Annonces')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `ann-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Annonces')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Réseaux', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const created = await prof.request.post('/app/classes', { data: { title: 'L3 Réseaux', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })
  const cls = ((await created.json()) as { class: { id: string; join_code: string } }).class
  const base = `/app/classes/${cls.id}`
  const group = async (name: string) => ((await (await prof.request.post(`${base}/groups`, { data: { kind: 'td', name } })).json()) as { group: { id: string } }).group.id
  const g1 = await group('G1')
  const g2 = await group('G2')

  const stamp = Date.now()
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `ann-a-${stamp}@e2e.test`)
  const youssef = await joinAs(browser, cls.join_code, 'Youssef Alami', `ann-y-${stamp}@e2e.test`)
  const members = ((await (await prof.request.get(`${base}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  const member = (name: string) => members.find((m) => m.display_name === name)!.id
  expect((await prof.request.post(`${base}/members/move`, { data: { member_ids: [member('Amina Benali')], group_id: g1 } })).status()).toBeLessThan(300)
  expect((await prof.request.post(`${base}/members/move`, { data: { member_ids: [member('Youssef Alami')], group_id: g2 } })).status()).toBeLessThan(300)

  // Both students on the class page: nothing yet.
  for (const s of [amina, youssef]) {
    await s.goto(`/home/classes/${cls.id}`)
    await expect(s.getByTestId('student-announcements-empty')).toBeVisible()
  }

  // The professor writes to G1, now.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=announcements`)
  await expect(prof.getByTestId('announcements-empty')).toBeVisible()
  await prof.getByTestId('announcements-new').click()
  await prof.getByTestId('announcements-form-name').fill('TD déplacé en salle B12')
  await prof.getByTestId('announcements-form-body').fill('Le TD de **jeudi** a lieu en salle B12.')
  await prof.getByTestId('announcements-form-group').selectOption(g1)
  await prof.getByTestId('announcements-form-submit').click()
  await expect(prof.locator('[data-testid^="announcements-a-"][data-testid$="-state"]')).toHaveText(['Publiée'])
  await expect(prof.locator('[data-testid^="announcements-a-"][data-testid$="-group"]')).toHaveText(['TD · G1'])

  // G1's student sees it live; G2's does not (in the page and in the API).
  await expect(amina.locator('[data-testid^="student-announcement-"][data-testid$="-title"]')).toHaveText(['TD déplacé en salle B12'])
  await expect(amina.locator('[data-testid^="student-announcement-"][data-testid$="-body"]')).toContainText('a lieu en salle B12')
  await youssef.reload()
  await expect(youssef.getByTestId('student-announcements-empty')).toBeVisible()
  await expect(youssef.locator('[data-testid^="student-announcement-"][data-testid$="-title"]')).toHaveCount(0)
  const ids = ((await (await amina.request.get(`/app/me/classes/${cls.id}/announcements`)).json()) as { announcements: { id: string }[] }).announcements
  expect(ids).toHaveLength(1)
  const other = ((await (await youssef.request.get(`/app/me/classes/${cls.id}/announcements`)).json()) as { announcements: unknown[] }).announcements
  expect(other).toHaveLength(0)
})
