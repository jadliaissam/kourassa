import { expect, test } from '@playwright/test'
import { adminPassword, ensureOrg, ensureSemester, invite, joinAs, mailDir, nameStamp, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The admin merges two accounts of one student (M10-T07b; spec
// docs/specs/student-merge.md): look-up, preview, a wrong password, the merge,
// and a refusal when both accounts are active in one class. Students and the
// professor come from the mail catcher.
test('the admin merges two accounts of a student and is stopped when both are in one class', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir)')

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-student-merge', 'E2E Student Merge')
  await ensureSemester(page, orgId)

  // A professor with two classes; the first one approves joins by itself.
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `merge-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Merge')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
  const course = (await (await prof.request.post('/app/courses', { data: { title: 'Fusion', language: 'fr' } })).json()) as { course: { id: string } }
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const makeClass = async (title: string) => {
    const res = await prof.request.post('/app/classes', { data: { title, course_id: course.course.id, semester_id: years.years[0]!.semesters[0]!.id } })
    expect(res.status()).toBe(201)
    return ((await res.json()) as { class: { id: string; join_code: string } }).class
  }
  const one = await makeClass('Fusion A')
  const two = await makeClass('Fusion B')
  for (const c of [one, two]) {
    const res = await prof.request.put(`/app/classes/${c.id}`, { data: { join_auto_approve: true } })
    expect(res.ok()).toBeTruthy()
  }

  // Two accounts of one student, in different classes; two of another student, both in class A.
  const stamp = Date.now()
  const name = `Fusion Amina ${nameStamp(stamp)}`
  const duoName = `Fusion Duo ${nameStamp(stamp)}`
  await joinAs(browser, one.join_code, name, `merge-keep-${stamp}@e2e.test`)
  await joinAs(browser, two.join_code, `${name} bis`, `merge-absorb-${stamp}@e2e.test`)
  await joinAs(browser, one.join_code, duoName, `merge-duo1-${stamp}@e2e.test`)
  await joinAs(browser, one.join_code, `${duoName} bis`, `merge-duo2-${stamp}@e2e.test`)

  const classesOf = async (q: string) =>
    ((await (await page.request.get(`/app/admin/orgs/${orgId}/students?q=${encodeURIComponent(q)}`)).json()) as { students: { display_name: string; classes: number }[] }).students

  // The screen is linked from the org page.
  await page.goto(`/admin/orgs/${orgId}`)
  await page.getByTestId('org-student-merge').click()
  await expect(page.getByTestId('merge-header')).toBeVisible()

  // Keep the first, absorb the second (an admin may start with either).
  await page.getByTestId('merge-keep-query').fill(name)
  await page.getByTestId('merge-keep-search').click()
  const keepRow = page.getByTestId('merge-keep-list').locator('li', { hasText: `${name}` }).filter({ hasNotText: 'bis' })
  await keepRow.getByRole('button').click()
  await page.getByTestId('merge-absorb-query').fill(`${name} bis`)
  await page.getByTestId('merge-absorb-search').click()
  await page.getByTestId('merge-absorb-list').getByRole('button').click()

  await expect(page.getByTestId('merge-preview')).toBeVisible()
  await expect(page.getByTestId('merge-account-keep-name')).toHaveText(name)
  await expect(page.getByTestId('merge-account-absorb-name')).toHaveText(`${name} bis`)
  await expect(page.getByTestId('merge-count-memberships-value')).toHaveText('1')
  await expect(page.getByTestId('merge-conflicts')).toHaveCount(0)

  // A wrong password stops it before anything is written.
  await page.getByTestId('merge-start').click()
  await page.getByTestId('merge-confirm-password').fill('not-the-password')
  await page.getByTestId('merge-confirm-submit').click()
  await expect(page.getByTestId('merge-confirm-error')).toBeVisible()
  expect(await classesOf(name)).toHaveLength(2)

  // The right one merges.
  await page.getByTestId('merge-confirm-password').fill(adminPassword!)
  await page.getByTestId('merge-confirm-submit').click()
  await expect(page.getByTestId('merge-done')).toBeVisible()
  await expect(page.getByTestId('merge-done-count-memberships-value')).toHaveText('1')
  const left = await classesOf(name)
  expect(left).toHaveLength(1)
  expect(left[0]).toMatchObject({ display_name: name, classes: 2 })

  // Both accounts of the other student are active in class A: the preview refuses.
  await page.getByTestId('merge-again').click()
  await page.getByTestId('merge-keep-query').fill(duoName)
  await page.getByTestId('merge-keep-search').click()
  await page.getByTestId('merge-keep-list').locator('li', { hasText: duoName }).filter({ hasNotText: 'bis' }).getByRole('button').click()
  await page.getByTestId('merge-absorb-query').fill(`${duoName} bis`)
  await page.getByTestId('merge-absorb-search').click()
  await page.getByTestId('merge-absorb-list').getByRole('button').click()
  await expect(page.getByTestId(`merge-conflict-${one.id}`)).toContainText('Fusion A')
  await expect(page.getByTestId('merge-start')).toBeDisabled()
})
