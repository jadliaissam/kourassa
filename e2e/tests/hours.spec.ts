import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, openClassTab, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// Teaching hours and session cancellation (H-T05; docs/plans/HOURS.md): the
// professor creates a class with hours of cours, closes one session and cancels
// another with a reason; the overview counts them apart; the student sees that
// the session is cancelled, never why. The professor and the student come from
// the mail catcher. Planned sessions, the phone remote, sessions awaiting
// confirmation and the exclusion from every figure are covered by the backend
// and component tests (docs/specs/attendance.md, "Cancellation (H-T01s)").
test('hours of a class: one session counts, a cancelled one does not, the student never sees the reason', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor and the student')
  test.setTimeout(90_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-hours', 'E2E Heures')
  await ensureSemester(page, orgId)
  const stamp = Date.now()
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `hours-prof-${stamp}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Hours')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
  expect((await prof.request.post('/app/courses', { data: { title: 'Automates', language: 'fr' } })).status()).toBe(201)
  await prof.reload()

  // The class, with 30 h of cours and nothing for TD and TP.
  await prof.getByTestId('classes-new').click()
  await prof.getByTestId('class-new-title').fill('L2 Automates')
  await prof.getByTestId('class-new-course').selectOption({ label: 'Automates' })
  await prof.getByTestId('class-new-semester').selectOption({ index: 1 })
  await prof.getByTestId('class-new-allocated-cours-minutes').fill('30')
  await prof.getByTestId('class-create-submit').click()
  await prof.locator('[data-testid^="classes-link-"]', { hasText: 'L2 Automates' }).click()
  await expect(prof.getByTestId('class-header-title')).toHaveText('L2 Automates')
  const classId = /\/classes\/([0-9a-f-]{36})/.exec(prof.url())![1]!
  const classPage = `/workspace/${orgId}/classes/${classId}`
  const base = `/app/classes/${classId}`

  await expect(prof.getByTestId('overview-hours-cours-allocated-value')).toHaveText('30 h')
  await expect(prof.getByTestId('overview-hours-cours-sessions')).toHaveText('0 séance comptée')
  // No allocation, group or session of TD: the type is not listed.
  await expect(prof.getByTestId('overview-hours-td')).toHaveCount(0)

  // A student joins and stays on the class's attendance tab.
  expect((await prof.request.put(base, { data: { join_auto_approve: true } })).ok()).toBeTruthy()
  const cls = (await (await prof.request.get(base)).json()) as { class: { join_code: string } }
  const student = await joinAs(browser, cls.class.join_code, 'Salma Idrissi', `hours-s-${stamp}@e2e.test`)
  await student.goto(`/home/classes/${classId}`)
  await openClassTab(student, 'attendance')

  const start = async () => {
    const res = await prof.request.post(`${base}/attendance/sessions`, { data: {} })
    expect(res.status()).toBe(201)
    return ((await res.json()) as { session: { id: string } }).session.id
  }

  // A session closed by hand counts, even with nobody checked in.
  const held = await start()
  expect((await prof.request.post(`${base}/attendance/sessions/${held}/close`)).status()).toBe(200)

  // A second one, cancelled while open: the reason is required.
  const cancelled = await start()
  await expect(student.getByTestId('student-attendance-sessions')).toBeVisible()
  await prof.goto(`${classPage}?tab=attendance`)
  const row = `attendance-session-${cancelled}`
  const dialog = `${row}-cancel-dialog`
  const reason = `Grève des transports ${stamp}`
  await prof.getByTestId(`${row}-cancel`).click()
  await prof.getByTestId(`${dialog}-submit`).click()
  await expect(prof.getByTestId(`${dialog}-reason-error`)).toBeVisible()
  await prof.getByTestId(`${dialog}-reason`).fill(reason)
  await prof.getByTestId(`${dialog}-submit`).click()
  await expect(prof.getByTestId(dialog)).toBeHidden()

  // The student's open page says so, without the reason.
  const line = student.getByTestId(`student-attendance-cancelled-${cancelled}`)
  await expect(line).toContainText('Séance annulée')
  await expect(line).not.toContainText(reason)
  await expect(student.getByTestId('student-attendance-sessions')).toHaveCount(0)
  const bell = 'student-class-shell-topbar-bell'
  await student.getByTestId(bell).click()
  const notice = student.locator(`[data-testid^="${bell}-item-"][data-kind="attendance.session_cancelled"]`)
  await expect(notice).toHaveCount(1)
  await expect(notice).toContainText('est annulée')
  await expect(notice).not.toContainText(reason)

  // The professor keeps it on record with its reason, and no action.
  await expect(prof.getByTestId(`${row}-status`)).toHaveText('Annulée')
  await expect(prof.getByTestId(`${row}-cancel-reason`)).toContainText(reason)
  await expect(prof.getByTestId(`${row}-actions`)).toHaveCount(0)

  // One session counted, one cancelled.
  await prof.goto(classPage)
  await expect(prof.getByTestId('overview-hours-cours-sessions')).toHaveText('1 séance comptée')
  await expect(prof.getByTestId('overview-hours-cours-cancelled')).toHaveText('1 séance annulée')

  // The allocation changes later, in the settings.
  await prof.getByTestId('class-tabs-tab-settings').click()
  await expect(prof.getByTestId('class-allocated-cours-minutes')).toHaveValue('30')
  await prof.getByTestId('class-allocated-cours-minutes').fill('40')
  await prof.getByTestId('class-save').click()
  await expect(prof.getByText('Classe enregistrée.')).toBeVisible()
  await prof.getByTestId('class-tabs-tab-overview').click()
  await expect(prof.getByTestId('overview-hours-cours-allocated-value')).toHaveText('40 h')
})
