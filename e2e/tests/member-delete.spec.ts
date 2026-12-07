import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// A professor deletes a student from their class permanently (M10-T07c2; spec
// docs/specs/class-members.md): the student has an attendance record; the
// dialog counts it, a wrong password stops the delete, then the right one
// deletes and the student's home no longer lists the class. The server's
// coverage of every reference is in the backend tests.
test('the professor deletes a student with an attendance record after a wrong password', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(120_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-member-delete', 'E2E Member Delete')
  await ensureSemester(page, orgId)

  const profPassword = 'e2e-prof-password'
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `del-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Delete')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill(profPassword)
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Suppression', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const created = await prof.request.post('/app/classes', { data: { title: 'Suppression A', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })
  expect(created.status()).toBe(201)
  const cls = ((await created.json()) as { class: { id: string; join_code: string } }).class
  const base = `/app/classes/${cls.id}`

  const stamp = Date.now()
  const name = 'Suppression Amina'
  const amina = await joinAs(browser, cls.join_code, name, `del-a-${stamp}@e2e.test`)
  const members = async () => ((await (await prof.request.get(`${base}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  const member = (await members()).find((m) => m.display_name === name)!.id

  // An absence: a whole-class session started and closed without her.
  const started = await prof.request.post(`${base}/attendance/sessions`, { data: {} })
  expect(started.status()).toBe(201)
  const sessionId = ((await started.json()) as { session: { id: string } }).session.id
  expect((await prof.request.post(`${base}/attendance/sessions/${sessionId}/close`)).status()).toBe(200)

  await amina.goto('/home')
  await expect(amina.getByTestId(`home-class-link-${cls.id}`)).toBeVisible()

  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/students/${member}`)
  await prof.getByTestId('member-delete-open').click()
  await expect(prof.getByTestId('member-delete-name')).toHaveText(name)
  await expect(prof.getByTestId('member-delete-count-attendance-value')).toHaveText('1')

  // A typed name and a wrong password: nothing is deleted.
  await prof.getByTestId('member-delete-name-input').fill(name)
  await prof.getByTestId('member-delete-password').fill('not-the-password')
  await prof.getByTestId('member-delete-submit').click()
  await expect(prof.getByTestId('member-delete-error')).toBeVisible()
  await expect(prof.getByTestId('member-delete-password')).toHaveValue('')
  expect((await members()).some((m) => m.id === member)).toBe(true)

  // The right one deletes; the professor is back on the students.
  await prof.getByTestId('member-delete-password').fill(profPassword)
  await prof.getByTestId('member-delete-submit').click()
  await expect(prof.getByTestId('member-delete-dialog')).toHaveCount(0)
  await expect(prof).toHaveURL(new RegExp(`/workspace/${orgId}/classes/${cls.id}\\?tab=students$`))
  expect((await members()).some((m) => m.id === member)).toBe(false)

  // The student's home no longer lists the class (the socket tells it, or a reload does).
  await amina.reload()
  await expect(amina.getByTestId(`home-class-link-${cls.id}`)).toHaveCount(0)
})
