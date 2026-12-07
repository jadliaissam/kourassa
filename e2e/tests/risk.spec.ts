import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// At-risk flags (M11-T03b; docs/specs/early-warning.md). On by default: a
// student with two unexcused absences (two closed sessions with no mark) is
// under "À suivre" with the sessions' dates; the professor snoozes the flag
// from the student's page and it leaves the list; lifting the snooze brings it
// back. The student sees nothing of it. The return after the 14 days is
// covered by the server and component tests (the clock cannot be moved here).
// Every rule, threshold and edge is covered by the backend and component tests.

test('risk: two unexcused absences are flagged with their dates; a snooze removes them from "À suivre", lifting it brings them back', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(120_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-risk', 'E2E Risk')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `risk-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Risk')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Réseaux', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const created = await prof.request.post('/app/classes', { data: { title: 'L3 Réseaux', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })
  expect(created.status()).toBe(201)
  const cls = ((await created.json()) as { class: { id: string; join_code: string } }).class
  const base = `/app/classes/${cls.id}`

  // The rules card: on by default, the four rules with their text, and the professor-only note.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=settings`)
  await expect(prof.getByTestId('class-risk-enabled')).toBeChecked()
  await expect(prof.getByTestId('class-risk-professor-only')).toContainText('jamais envoyés aux étudiants')
  await expect(prof.getByTestId('class-risk-absences-count')).toHaveValue('2')

  // Amina is absent twice (two sessions closed with no mark); Karim attends both.
  const stamp = Date.now()
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `risk-a-${stamp}@e2e.test`)
  const karim = await joinAs(browser, cls.join_code, 'Karim Alaoui', `risk-k-${stamp}@e2e.test`)
  const members = ((await (await prof.request.get(`${base}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  const aminaId = members.find((m) => m.display_name === 'Amina Benali')!.id
  const karimId = members.find((m) => m.display_name === 'Karim Alaoui')!.id
  for (let i = 0; i < 2; i++) {
    const started = await prof.request.post(`${base}/attendance/sessions`, { data: {} })
    expect(started.status()).toBe(201)
    const session = ((await started.json()) as { session: { id: string } }).session.id
    expect((await prof.request.post(`${base}/attendance/sessions/${session}/mark`, { data: { member_id: karimId } })).status()).toBe(200)
    expect((await prof.request.post(`${base}/attendance/sessions/${session}/close`)).status()).toBe(200)
  }

  // Students tab, on a phone: the count, the flag with its reasons and the two dates.
  await prof.setViewportSize({ width: 360, height: 740 })
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=students`)
  await expect(prof.getByTestId('students-filter-risk-count')).toHaveText('1')
  const flag = prof.getByTestId(`students-risk-${aminaId}-flag-absences`)
  await expect(flag.getByTestId(`students-risk-${aminaId}-flag-absences-trigger`)).toHaveAccessibleName(/^Absences, Absences non justifiées : 2 \(seuil : 2\)/)
  // A click on the icon opens the tooltip: the rule, the reason and the records (focus and touch are covered by the unit tests).
  await flag.getByTestId(`students-risk-${aminaId}-flag-absences-trigger`).click()
  await expect(flag.getByTestId(`students-risk-${aminaId}-flag-absences-rule`)).toHaveText('Absences')
  await expect(flag.getByTestId(`students-risk-${aminaId}-flag-absences-reason-0`)).toHaveText('Absences non justifiées : 2 (seuil : 2)')
  const risk = ((await (await prof.request.get(`${base}/risk`)).json()) as { members: { member_id: string; flags: { records: { at: string }[] }[] }[] }).members
  expect(risk.map((m) => m.member_id)).toEqual([aminaId])
  expect(risk[0]!.flags[0]!.records).toHaveLength(2)
  for (const i of [0, 1]) {
    await expect(prof.getByTestId(`students-risk-${aminaId}-flag-absences-record-${i}-text`)).toContainText('Absence non justifiée à la séance du')
    await expect(prof.getByTestId(`students-risk-${aminaId}-flag-absences-record-${i}-date`)).toContainText(new Intl.DateTimeFormat('fr-FR', { day: 'numeric', month: 'short', year: 'numeric', timeZone: 'Africa/Casablanca' }).format(new Date(risk[0]!.flags[0]!.records[i]!.at)).replace(/\.$/, ''))
  }
  await expect(prof.getByTestId(`students-risk-${karimId}`)).toHaveCount(0)
  expect(await prof.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true)

  // "À suivre" lists her alone.
  await prof.getByTestId('students-filter-risk').click()
  await expect(prof.getByTestId(`students-phone-item-${aminaId}`)).toBeVisible()
  await expect(prof.getByTestId(`students-phone-item-${karimId}`)).toHaveCount(0)

  // The student's page: snooze with a note; she leaves "À suivre" and the snooze shows with its note.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/students/${aminaId}`)
  await expect(prof.getByTestId('student-details-risk-flag-absences')).toBeVisible()
  await prof.getByTestId('student-details-risk-flag-absences-snooze').click()
  await prof.getByTestId('student-details-risk-flag-absences-snooze-dialog-note').fill('Justificatif attendu')
  await prof.getByTestId('student-details-risk-flag-absences-snooze-dialog-confirm').click()
  await expect(prof.getByTestId('student-details-risk-flag-absences')).toHaveCount(0)
  await expect(prof.getByTestId('student-details-risk-snoozed-absences-note')).toHaveText('Justificatif attendu')
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=students`)
  await expect(prof.getByTestId('students-filter-risk-count')).toHaveText('0')
  await expect(prof.getByTestId(`students-risk-${aminaId}-snoozed-absences-trigger`)).toBeVisible()
  await prof.getByTestId('students-filter-risk').click()
  await expect(prof.getByTestId('students-empty')).toBeVisible()

  // Lifting the snooze brings the flag back.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/students/${aminaId}`)
  await prof.getByTestId('student-details-risk-snoozed-absences-lift').click()
  await expect(prof.getByTestId('student-details-risk-flag-absences')).toBeVisible()

  // Professor-only: the student has no route to it.
  expect((await amina.request.get(`${base}/risk`)).status()).toBe(403)
})
