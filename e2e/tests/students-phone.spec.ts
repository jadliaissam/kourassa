import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The phone Students tab and profile (UX4-T07), at a 390 px viewport: the
// roster rows and chips, a selection, the action sheet's +1 point, the row
// that opens the profile and the profile's section nav. The layouts and the
// other actions are covered by web/src/pages/StudentsPhone.test.tsx.

const PHONE = { width: 390, height: 844 }

test('phone students: list, a filter chip, a selection, +1 point from the sheet, the profile and its section nav', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(180_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-students-phone', 'E2E Etudiants mobile')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext({ viewport: PHONE, hasTouch: true })).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `students-phone-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Students Phone')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Systèmes', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const cls = ((await (await prof.request.post('/app/classes', { data: { title: 'L2 Systèmes', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })).json()) as {
    class: { id: string; join_code: string }
  }).class
  const stamp = Date.now()
  await joinAs(browser, cls.join_code, 'Amina Benali', `sp-a-${stamp}@e2e.test`)
  await joinAs(browser, cls.join_code, 'Youssef Alami', `sp-y-${stamp}@e2e.test`)

  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=students`)
  const list = prof.getByTestId('students-phone-list')
  await expect(list).toBeVisible()
  await expect(list.locator('[data-testid^="students-phone-item-"]')).toHaveCount(2)
  await expect(prof.getByTestId('students-chip-muted-count')).toHaveText('0')

  // A filter chip: nobody is muted yet, so the list is empty and the reset brings it back.
  await prof.getByTestId('students-chip-muted').click()
  await expect(prof.getByTestId('students-empty')).toBeVisible()
  await prof.getByTestId('students-empty-reset').click()
  await expect(list.locator('[data-testid^="students-phone-item-"]')).toHaveCount(2)

  // Selection by the "Sélectionner" button: the bar counts the rows ticked.
  await prof.getByTestId('students-phone-select').click()
  await list.locator('[data-testid^="students-select-"]').first().click()
  await list.locator('[data-testid^="students-select-"]').nth(1).click()
  await expect(prof.getByTestId('students-bulk-count')).toHaveText('2 sélectionnés')
  await prof.getByTestId('students-bulk-clear').click()
  await expect(prof.getByTestId('students-bulk')).toHaveCount(0)

  // The action sheet: +1 point is one request for that student.
  const first = list.locator('[data-testid^="students-phone-actions-"]').first()
  await first.click()
  await expect(prof.getByTestId('students-phone-sheet')).toBeVisible()
  const awarded = prof.waitForResponse((r) => r.url().includes('/students/bulk/points') && r.request().method() === 'POST')
  await prof.getByTestId('students-phone-sheet-plus').click()
  expect((await awarded).status()).toBe(201)
  await expect(prof.getByTestId('students-phone-sheet')).toHaveCount(0)

  // A tap on the row opens the profile; the section nav scrolls to a section.
  await list.locator('[data-testid^="students-phone-row-"]').first().click()
  await expect(prof.getByTestId('student-details-page')).toBeVisible()
  await expect(prof.getByTestId('student-details-sections')).toBeVisible()
  await prof.getByTestId('student-details-sections-identity').click()
  await expect(prof.getByTestId('student-details-sections-identity')).toHaveAttribute('aria-current', 'location')
  await expect(prof.getByTestId('student-details-identity')).toBeInViewport()
})
