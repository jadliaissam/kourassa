import { expect, test, type Browser, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The phone Discussion (UX3-T07), at a 390 px viewport: the conversation list,
// a thread with its composer above the bottom edge, back (the button and the
// browser's), a reload at the thread's address; a student's report from the
// sheet (kind and details) and the professor's decision on the phone (one report
// per screen, "Classer sans suite" confirmed in a sheet). The layouts and the
// other decisions are covered by web/src/pages/DiscussionPhone.test.tsx.

const PHONE = { width: 390, height: 844 }

async function joinAs(browser: Browser, code: string, name: string, email: string): Promise<Page> {
  const s = await (await browser.newContext({ viewport: PHONE })).newPage()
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

async function send(p: Page, composer: string, text: string) {
  const input = p.getByTestId(`${composer}-composer-input`)
  await input.fill(text)
  await input.press('Enter')
  await expect(input).toHaveValue('')
}

test('phone discussion: list → thread → back, the composer on screen, a report decided on the phone', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(180_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-chat-phone', 'E2E Discussion mobile')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext({ viewport: PHONE })).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `phone-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Phone')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Réseaux', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const cls = ((await (await prof.request.post('/app/classes', { data: { title: 'L2 Réseaux', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })).json()) as {
    class: { id: string; join_code: string }
  }).class
  const stamp = Date.now()
  const amina = await joinAs(browser, cls.join_code, 'Amina Benali', `phone-a-${stamp}@e2e.test`)
  const youssef = await joinAs(browser, cls.join_code, 'Youssef Alami', `phone-y-${stamp}@e2e.test`)

  // The discussion was never on: the list's settings sheet has the switches (no thread to open yet).
  const base = `/workspace/${orgId}/classes/${cls.id}?tab=discussion`
  await prof.goto(base)
  await expect(prof.getByTestId('class-phone-discussion')).toBeVisible()
  await prof.getByTestId('class-phone-discussion-settings').click()
  await prof.getByTestId('class-chat-switch').check()
  await prof.getByTestId('class-dm-switch').check()
  await prof.getByTestId('class-phone-discussion-settings-sheet-close').click()
  for (const s of [amina, youssef]) await s.goto(`/home/classes/${cls.id}?tab=discussion`)
  await send(amina, 'student-chat-conversation', 'Bonjour la classe')
  // A student cannot report her own message: Youssef writes the one Amina reports.
  await send(youssef, 'student-chat-conversation', 'Propos à signaler')

  // List → thread: the address names the thread, the composer is on screen, a send reaches the student.
  await prof.getByTestId('class-chat-row-open').click()
  await expect(prof).toHaveURL(/thread=class/)
  await expect(prof.getByTestId('class-phone-thread-bar-title')).toHaveText('Toute la classe')
  await expect(prof.getByText('Bonjour la classe')).toBeVisible()
  const composer = await prof.getByTestId('class-chat-conversation-composer-input').boundingBox()
  expect(composer!.y + composer!.height).toBeLessThanOrEqual(PHONE.height)
  await send(prof, 'class-chat-conversation', 'Bienvenue à toutes et à tous')
  await expect(amina.getByText('Bienvenue à toutes et à tous')).toBeVisible()

  // A reload at the thread's address opens the thread; back (the bar's button) is the list; the thread is opened again and the browser's back returns to the list.
  await prof.reload()
  await expect(prof.getByTestId('class-phone-thread-bar-title')).toHaveText('Toute la classe')
  await prof.getByTestId('class-phone-thread-bar-back').click()
  await expect(prof.getByTestId('class-phone-discussion')).toBeVisible()
  await expect(prof).not.toHaveURL(/thread=/)
  await prof.getByTestId('class-chat-row-open').click()
  await expect(prof.getByTestId('class-phone-thread-bar-title')).toBeVisible()
  await prof.goBack()
  await expect(prof.getByTestId('class-phone-discussion')).toBeVisible()

  // Amina reports from the sheet.
  await amina.locator('[data-testid^="student-chat-conversation-m-"][data-message-id]').filter({ hasText: 'Propos à signaler' }).locator('[data-testid$="-report"]').click()
  await amina.getByTestId('student-chat-conversation-report-kind-spam-option').click()
  await amina.getByTestId('student-chat-conversation-report-reason').fill('Hors sujet')
  await amina.getByTestId('student-chat-conversation-report-submit').click()
  await expect(amina.getByText('Message signalé à l’enseignant.')).toBeVisible()

  // The professor decides on the phone: the banner opens the review, the sheet confirms.
  await expect(prof.getByTestId('class-discussion-reports-banner')).toBeVisible()
  await prof.getByTestId('class-discussion-reports-banner').click()
  await expect(prof).toHaveURL(/chat=reports/)
  await expect(prof.getByTestId('class-reports-bar-position')).toHaveText('1 sur 1 à traiter')
  await expect(prof.getByTestId('class-report-review-chip-kind')).toHaveText('Spam')
  await expect(prof.getByTestId('class-report-review-reporters-text')).toContainText('Amina B.')
  await expect(prof.getByTestId('class-report-review-note')).toContainText('Hors sujet')
  await prof.screenshot({ path: test.info().outputPath('phone-report-review.png') })
  await prof.getByTestId('class-report-phone-decision-dismiss').click()
  await expect(prof.getByTestId('class-report-phone-sheet')).toBeVisible()
  await prof.getByTestId('class-report-phone-sheet-apply').click()
  await expect(prof.getByText('Signalement classé sans suite.')).toBeVisible()
  await expect(prof.getByTestId('class-report-review-empty')).toBeVisible()
  await prof.getByTestId('class-reports-bar-back').click()
  await expect(prof.getByTestId('class-phone-discussion')).toBeVisible()
  await expect(prof.getByTestId('class-discussion-reports-banner')).toHaveCount(0)
})
