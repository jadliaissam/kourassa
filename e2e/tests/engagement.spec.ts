import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// Class points (M11-T01b; docs/specs/engagement.md). The professor turns
// points on in the Overview with the proposed rules (present 2, plus 1 for a
// +1 participation mark), a student joins on a phone, a +1 mark and an
// attendance session (the student marked present, then closed) give the
// expected total 3, live on the student's class page and in the Students tab
// and the student's page for the professor; a rule saved at 0 removes its
// points live on both. Event rules, the SQL and every edge are covered by the
// backend and component tests.

test('points: the preset, an attendance and a mark give the total live; a rule at 0 removes it', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(120_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-engagement', 'E2E Engagement')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `eng-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Engagement')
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

  // Off by default: the card says so and nothing is saved until "Enregistrer".
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=settings`)
  await expect(prof.getByTestId('class-engagement-never-grades')).toHaveText('Les points ne comptent jamais dans les notes : ni dans le carnet de notes, ni dans l’export, ni dans la note de passage.')
  await expect(prof.getByTestId('class-engagement-enabled')).not.toBeChecked()
  await prof.getByTestId('class-engagement-enabled').check()
  await expect(prof.getByTestId('class-engagement-rule-attendance-present')).toHaveValue('2')
  await expect(prof.getByTestId('class-engagement-rule-participation-plus')).toHaveValue('1')
  await expect(prof.getByTestId('class-engagement-rule-participation-minus')).toHaveValue('0')
  expect(((await (await prof.request.get(`${base}/engagement`)).json()) as { engagement: { enabled: boolean } }).engagement.enabled).toBe(false)
  await prof.getByTestId('class-engagement-save').click()
  await expect(prof.getByText('Points enregistrés.')).toBeVisible()
  expect(((await (await prof.request.get(`${base}/engagement`)).json()) as { engagement: { enabled: boolean } }).engagement.enabled).toBe(true)

  // The student joins (on a phone) and sees "Mes points" at zero.
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `eng-a-${Date.now()}@e2e.test`)
  await amina.setViewportSize({ width: 360, height: 740 })
  await amina.goto(`/home/classes/${cls.id}`)
  await expect(amina.getByTestId('student-points-title')).toHaveText('Mes points')
  await expect(amina.getByTestId('student-points-total-value')).toHaveText('0 point')
  await expect(amina.getByTestId('student-points-empty')).toBeVisible()
  const members = ((await (await prof.request.get(`${base}/members`)).json()) as { members: { id: string; display_name: string }[] }).members
  const member = members.find((m) => m.display_name === 'Amina Benali')!.id

  // The Students tab, open before the points arrive: the column is there.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=students`)
  await expect(prof.getByTestId('students-table-head-points')).toHaveText('Points')
  await expect(prof.getByTestId(`students-points-${member}`)).toHaveText('0')

  // A +1 mark and an attendance session with her marked present, then closed.
  expect((await prof.request.post(`${base}/participation`, { data: { member_id: member, value: 1 } })).status()).toBe(201)
  const started = await prof.request.post(`${base}/attendance/sessions`, { data: {} })
  expect(started.status()).toBe(201)
  const session = ((await started.json()) as { session: { id: string } }).session.id
  expect((await prof.request.post(`${base}/attendance/sessions/${session}/mark`, { data: { member_id: member } })).status()).toBe(200)
  expect((await prof.request.post(`${base}/attendance/sessions/${session}/close`)).status()).toBe(200)

  // 2 (present) + 1 (a +1 mark) = 3, live for the student (no reload), with the lines.
  await expect(amina.getByTestId('student-points-total-value')).toHaveText('3 points')
  await expect(amina.getByTestId('student-points-lines-attendance-present-count')).toHaveText('1 × 2')
  await expect(amina.getByTestId('student-points-lines-attendance-present-points')).toHaveText('+2')
  await expect(amina.getByTestId('student-points-lines-participation-plus-points')).toHaveText('+1')
  // A phone width: nothing runs past the screen.
  expect(await amina.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true)

  // The professor reads the same number in the Students tab, live, and on the student's page.
  await expect(prof.getByTestId(`students-points-${member}`)).toHaveText('3')
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}/students/${member}`)
  await expect(prof.getByTestId('student-details-points-total-value')).toHaveText('3')
  await expect(prof.getByTestId('student-details-points-lines-attendance-present-points')).toHaveText('+2')
  await expect(prof.getByTestId('student-details-points-lines-participation-plus-points')).toHaveText('+1')

  // A rule saved at 0: its points go, live for the student, in the Students tab and on this page.
  const overview = await prof.context().newPage()
  await overview.goto(`/workspace/${orgId}/classes/${cls.id}?tab=settings`)
  await expect(overview.getByTestId('class-engagement-enabled')).toBeChecked()
  await overview.getByTestId('class-engagement-rule-attendance-present').fill('0')
  await overview.getByTestId('class-engagement-save').click()
  await expect(overview.getByText('Points enregistrés.')).toBeVisible()
  await expect(amina.getByTestId('student-points-total-value')).toHaveText('1 point')
  await expect(amina.getByTestId('student-points-lines-attendance-present')).toHaveCount(0)
  await expect(amina.getByTestId('student-points-lines-participation-plus-points')).toHaveText('+1')
  await expect(prof.getByTestId('student-details-points-total-value')).toHaveText('1')
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=students`)
  await expect(prof.getByTestId(`students-points-${member}`)).toHaveText('1')

  // Off: the student's strip and the professor's column go.
  await overview.getByTestId('class-engagement-enabled').uncheck()
  await overview.getByTestId('class-engagement-save').click()
  await expect(overview.getByText('Points désactivés.')).toBeVisible()
  await expect(amina.getByTestId('student-points')).toHaveCount(0)
  await expect(prof.getByTestId('students-table-head-points')).toHaveCount(0)
})
