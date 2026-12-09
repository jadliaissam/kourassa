import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// UX5-T04: the Presence tab on a 390 px phone: the slot bottom sheet creates a
// slot, the week strip shows it, Escape closes the sheet, and the page does
// not scroll sideways. (The desktop timetable is timetable.spec.ts.)

test.use({ viewport: { width: 390, height: 844 }, hasTouch: true })

test('phone: the slot sheet creates a slot that shows in the week strip; the page does not scroll sideways', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
  test.setTimeout(90_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-timetable-phone', 'E2E Emploi du temps mobile')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true })).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `ttp-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Phone')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Réseaux', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const created = await prof.request.post('/app/classes', { data: { title: 'L3 Réseaux', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id } })
  expect(created.status()).toBe(201)
  const cls = ((await created.json()) as { class: { id: string } }).class

  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=attendance`)
  await expect(prof.getByTestId('timetable-empty')).toBeVisible()
  // The three views stay reachable; the grid and the statistics render.
  await prof.getByTestId('attendance-view-grid').click()
  await expect(prof.getByTestId('attendance-panel-grid')).toBeVisible()
  await prof.getByTestId('attendance-view-sessions').click()

  await prof.getByTestId('timetable-add').click()
  const sheet = prof.getByTestId('timetable-modal')
  await expect(sheet).toBeVisible()
  await sheet.getByTestId('timetable-weekday-3').click()
  await sheet.getByTestId('timetable-start').fill('14:00')
  await sheet.getByTestId('timetable-room').fill('RC3')
  await sheet.getByTestId('timetable-modal-submit').click()
  await expect(sheet).toBeHidden()
  await expect(prof.locator('li[data-testid^="timetable-slot-"]')).toHaveCount(1)
  await expect(prof.getByTestId('timetable-phone-week')).toContainText('14:00')
  // The selected slot's chevron reopens the sheet with its values; Escape closes it.
  await prof.locator('[data-testid^="timetable-slot-"][data-testid$="-edit"]').click()
  await expect(sheet.getByTestId('timetable-start')).toHaveValue('14:00')
  await expect(sheet.getByTestId('timetable-weekday-3')).toHaveAttribute('aria-checked', 'true')
  await prof.keyboard.press('Escape')
  await expect(sheet).toBeHidden()
  const overflow = await prof.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow).toBeLessThanOrEqual(0)
})
