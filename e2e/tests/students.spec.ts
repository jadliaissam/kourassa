import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// A student (M1-T04a) opens a class's join link, creates an account with email
// and password, confirms the address with the emailed code, signs out and
// signs back in; it joins the class and the professor approves it (M1-T05),
// which the student sees live; it checks in with the typed code and with
// the QR deep link (M1-T13). The professor and the verification code come
// from the mail catcher.
// Where E2E_SHOTS asks for screenshots (local review only).
const shots = process.env.E2E_SHOTS

test('a student signs up from a join link, verifies the address and logs in again', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir)')

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-students', 'E2E Students')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `students-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Students')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
  const course = (await (await prof.request.post('/app/courses', { data: { title: 'Algo', language: 'fr' } })).json()) as { course: { id: string } }
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const res = await prof.request.post('/app/classes', { data: { title: 'L3 Étudiants', course_id: course.course.id, semester_id: years.years[0]!.semesters[0]!.id } })
  expect(res.status()).toBe(201)
  const created = ((await res.json()) as { class: { id: string; join_code: string } }).class
  const code = created.join_code

  // The student, on a phone, from the join link.
  const student = await (await browser.newContext({ viewport: { width: 390, height: 844 } })).newPage()
  const email = `student-${Date.now()}@e2e.test`
  await student.goto(`/join?code=${code}`)
  await expect(student.getByTestId('join-class-title')).toHaveText('L3 Étudiants')
  await student.getByTestId('join-signup').click()
  await student.getByTestId('signup-name-first').fill('Amina')
  await student.getByTestId('signup-name-last').fill('Benali')
  await student.getByTestId('signup-email').fill(email)
  await student.getByTestId('signup-password').fill('e2e-student-password')
  await student.getByTestId('signup-submit').click()
  await expect(student.getByTestId('verify-form')).toBeVisible()
  const mail = await findMail(email, 'verify_email', '')
  const sent = /\b(\d{6})\b/.exec(mail.text)![1]!
  await student.getByTestId('verify-code').fill(sent)
  await student.getByTestId('verify-submit').click()

  // Joins (M1-T05): pending until the professor approves on the class's
  // overview; the student's home turns active live, without a reload.
  await student.getByTestId('join-submit').click()
  await expect(student.getByTestId('join-status')).toContainText('Test Students Prof')
  await student.getByTestId('join-home').click()
  await expect(student.getByTestId(`home-class-status-${created.id}`)).toHaveText('En attente')
  await prof.goto(`/workspace/${orgId}/classes/${created.id}`)
  await prof.getByTestId('overview-todo-item-join-requests-action').click()
  await expect(prof.getByTestId('join-queue-list')).toContainText('Amina Benali')
  await prof.getByTestId('join-queue-approve').click()
  await expect(prof.getByTestId('join-queue')).toHaveCount(0)
  await expect(student.getByTestId(`home-class-status-${created.id}`)).toHaveText('Inscrit')

  // The student shell (M1-T06): the class page, then the Grades and Me tabs
  // from the bottom bar. E2E_SHOTS saves phone and laptop screenshots in
  // French and Arabic for review.
  await student.getByTestId(`home-class-link-${created.id}`).click()
  await expect(student.getByTestId('student-class-header-title')).toHaveText('L3 Étudiants')
  await expect(student.getByTestId('student-class-sections')).toBeVisible()
  await student.getByTestId('student-class-shell-tabbar-item-grades').click()
  // Enrolled, nothing published yet (M3-T17).
  await expect(student.getByTestId(`grades-${created.id}-none`)).toBeVisible()
  await student.getByTestId('grades-shell-tabbar-item-me').click()
  await expect(student.getByTestId('account-header')).toBeVisible()

  // The Me tab's institutional identity (M1-T07a): the ID, then an
  // institutional address confirmed with the emailed code.
  await student.getByTestId('account-phone-row-profil').click()
  await student.getByTestId('profile-id').fill('r130 045')
  await student.getByTestId('profile-id-save').click()
  await expect(student.getByTestId('profile-id')).toHaveValue('R130045')
  const institutional = `inst-${Date.now()}@uni.e2e.test`
  await student.getByTestId('profile-email-input').fill(institutional)
  await student.getByTestId('profile-email-send').click()
  await expect(student.getByTestId('profile-email-sent')).toContainText(institutional)
  const instMail = await findMail(institutional, 'institutional_email', '')
  await student.getByTestId('profile-email-code').fill(/\b(\d{6})\b/.exec(instMail.text)![1]!)
  await student.getByTestId('profile-email-verify').click()
  await expect(student.getByTestId('profile-email-value')).toHaveText(institutional)

  // Roster matching (M1-T09): the professor imports an official list with
  // the student's ID (another form of it), sees the suggestion and confirms
  // it; the student lands in the list's TD group.
  const csv = Buffer.from('Nom;N° Apogée;Groupe TD\nBenali Amina;R13-0045;TD1\n')
  const signed = (await (await prof.request.post('/app/files', { data: { purpose: 'roster', name: 'liste.csv', size: csv.length } })).json()) as {
    file: { id: string }
    upload: { url: string; headers: Record<string, string> }
  }
  expect((await prof.request.put(signed.upload.url, { headers: signed.upload.headers, data: csv })).ok()).toBeTruthy()
  const draft = await prof.request.post(`/app/classes/${created.id}/roster-imports`, { data: { file_id: signed.file.id } })
  expect(draft.status()).toBe(201)
  const importId = ((await draft.json()) as { import: { id: string } }).import.id
  const mapping = { name: [0], institutional_id: 1, email: null, cours: null, td: 2, tp: null }
  const commit = await prof.request.post(`/app/classes/${created.id}/roster-imports/${importId}/commit`, { data: { mapping, create_groups: true } })
  expect(commit.status()).toBe(200)
  await prof.goto(`/workspace/${orgId}/classes/${created.id}?tab=students`)
  await prof.getByTestId('students-view-matches').click()
  const suggestion = prof.getByTestId(/^matches-row-.*-confirm$/)
  await expect(suggestion).toHaveCount(1)
  await suggestion.click()
  await expect(prof.getByTestId('matches-empty')).toBeVisible()
  await prof.getByTestId('students-view-members').click()
  await expect(prof.getByTestId('students-table')).toContainText('TD1')

  // The sign-in sheet (M1-T19), as printed, in French and in Arabic.
  const sheet = `/workspace/${orgId}/classes/${created.id}/sheet`
  await prof.goto(sheet)
  await prof.emulateMedia({ media: 'print' })
  await expect(prof.getByTestId('sheet-table')).toContainText('Amina Benali')
  await expect(prof.getByTestId('sheet-th-signature')).toHaveText('Signature')
  await expect(prof.getByTestId('sheet-actions')).toBeHidden()
  await prof.emulateMedia({ media: 'screen' })
  await prof.goto(`/workspace/${orgId}/classes/${created.id}`)
  // The language is saved to the account: wait for the save, so the next load reads Arabic.
  const toArabic = prof.waitForResponse((r) => r.url().endsWith('/app/me/preferences') && r.request().method() === 'PUT')
  await prof.getByTestId(/-shell-topbar-language$/).click()
  await toArabic
  await expect(prof.locator('html')).toHaveAttribute('dir', 'rtl')
  await prof.goto(sheet)
  await prof.emulateMedia({ media: 'print' })
  await expect(prof.getByTestId('sheet-th-signature')).toHaveText('التوقيع')
  await expect(prof.getByTestId('sheet-table')).toContainText('Amina Benali')
  if (shots) await prof.screenshot({ path: `${shots}/sheet-ar-print.png`, fullPage: true })
  await prof.emulateMedia({ media: 'screen' })
  await prof.goto(`/workspace/${orgId}/classes/${created.id}`)
  const toFrench = prof.waitForResponse((r) => r.url().endsWith('/app/me/preferences') && r.request().method() === 'PUT')
  await prof.getByTestId(/-shell-topbar-language$/).click()
  await toFrench
  await expect(prof.locator('html')).toHaveAttribute('dir', 'ltr')

  // Check-in (M1-T13), on the phone. A session for the whole class: the
  // class page shows it live, and the typed code checks in.
  const sessions = `/app/classes/${created.id}/attendance/sessions`
  await student.goto(`/home/classes/${created.id}?tab=attendance`)
  await expect(student.getByTestId('student-attendance-none')).toBeVisible()
  const whole = ((await (await prof.request.post(sessions, { data: {} })).json()) as { session: { id: string } }).session.id
  const card = `student-attendance-session-${whole}`
  await student.getByTestId(`${card}-check-in`).click()
  const typed = ((await (await prof.request.get(`${sessions}/${whole}/code`)).json()) as { code: { code: string } }).code.code
  await student.getByTestId(`${card}-panel-code`).fill(`${typed.slice(0, 3).toLowerCase()} ${typed.slice(3)}`)
  // The professor's screens (M1-T14): the projector and the live roster on
  // the laptop, and the roster on a phone signed in to the same account.
  const live = `/workspace/${orgId}/classes/${created.id}/sessions/${whole}`
  const projector = await prof.context().newPage()
  await projector.goto(`${live}/projector`)
  await expect(projector.getByTestId('projector-code')).toBeVisible()
  await prof.goto(`${live}/live`)
  const remote = await (await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true, storageState: await prof.context().storageState() })).newPage()
  await remote.goto(`${live}/live`)
  const row = /^live-row-.*-status$/
  for (const p of [prof, remote]) await expect(p.getByTestId('live-count-missing-value')).toHaveText('1')
  await student.getByTestId(`${card}-panel-submit`).click()
  await expect(student.getByTestId('checkin-confirmation')).toHaveAttribute('data-status', 'present')
  // Within 1 s of the confirmation on every screen (the Go test TestLiveRoster
  // times it from the check-in).
  await expect(projector.getByTestId('projector-present-count')).toHaveText('1', { timeout: 1000 })
  for (const p of [prof, remote]) await expect(p.getByTestId(row)).toContainText('Présent', { timeout: 1000 })
  // The phone remote steps through the roster one student at a time (UX5-T03):
  // a participation point, then a correction with a reason.
  await remote.getByTestId('live-remote').click()
  await expect(remote.getByTestId('live-step-status')).toContainText('Présent')
  await remote.getByTestId('live-step-plus').click()
  await expect(remote.getByTestId('live-step-net')).toContainText('+1')
  await remote.getByTestId('live-step-set-late').click()
  await remote.getByTestId('live-step-preset-late').click()
  await remote.getByTestId('live-step-reason-save').click()
  await expect(remote.getByTestId('live-step-status')).toContainText('En retard')
  await projector.close()
  await expect(student.getByTestId('checkin-confirmation-class')).toHaveText('L3 Étudiants')
  await student.getByTestId('checkin-confirmation-dismiss').click()
  await expect(student.getByTestId(`${card}-status`)).toContainText('Présent')

  // A TD1 session's QR deep link, opened signed out on another phone: the
  // token becomes a ticket, the login comes back and checks in.
  const mine = (await (await student.request.get(`/app/me/classes/${created.id}`)).json()) as { class: { groups: { id: string; name: string }[] } }
  const td1 = mine.class.groups.find((g) => g.name === 'TD1')!.id
  const tdSession = ((await (await prof.request.post(sessions, { data: { group_id: td1 } })).json()) as { session: { id: string } }).session.id
  const { url } = (await (await prof.request.get(`${sessions}/${tdSession}/code`)).json()) as { url: string }
  const phone = await (await browser.newContext({ viewport: { width: 390, height: 844 }, isMobile: true, hasTouch: true })).newPage()
  await phone.goto(new URL(url).pathname + new URL(url).hash)
  await expect(phone.getByTestId('login-form')).toBeVisible()
  // The token never stays in the address.
  expect(new URL(phone.url()).hash).toBe('')
  await phone.getByTestId('login-email').fill(email)
  await phone.getByTestId('login-password').fill('e2e-student-password')
  await phone.getByTestId('login-submit').click()
  await expect(phone.getByTestId('checkin-confirmation')).toHaveAttribute('data-status', 'present')
  await expect(phone.getByTestId('checkin-confirmation-group')).toHaveText('TD1')
  await phone.getByTestId('checkin-confirmation-dismiss').click()
  await expect(phone.getByTestId(`student-attendance-session-${tdSession}-status`)).toContainText('Présent')
  for (const id of [whole, tdSession]) expect((await prof.request.post(`${sessions}/${id}/close`)).status()).toBe(200)
  if (shots) {
    await prof.goto(`/workspace/${orgId}/classes/${created.id}?tab=attendance`)
    await prof.getByTestId('attendance-view-stats').click()
    await expect(prof.getByTestId('attendance-trend-chart')).toBeVisible()
    await prof.screenshot({ path: `${shots}/stats-fr.png`, fullPage: true })
  }
  if (shots) {
    for (const locale of ['fr', 'ar']) {
      for (const [size, viewport] of [['phone', { width: 390, height: 844 }], ['laptop', { width: 1280, height: 800 }]] as const) {
        await student.setViewportSize(viewport)
        for (const [name, path] of [['classes', '/home'], ['class', `/home/classes/${created.id}`], ['grades', '/home/grades'], ['me', '/account']] as const) {
          await student.goto(path)
          await student.waitForLoadState('networkidle')
          await student.screenshot({ path: `${shots}/student-${name}-${size}-${locale}.png` })
        }
      }
      if (locale === 'fr') await student.getByTestId(/-shell-topbar-language$/).click()
    }
    await student.getByTestId(/-shell-topbar-language$/).click()
  }

  // Signed out, then back in with email and password.
  await student.request.post('/app/auth/logout')
  await student.goto('/login')
  await student.getByTestId('login-email').fill(email)
  await student.getByTestId('login-password').fill('e2e-student-password')
  await student.getByTestId('login-submit').click()
  await expect(student.getByTestId('home-header')).toBeVisible()
  await expect(student.getByTestId('home-verify')).toHaveCount(0)
})
