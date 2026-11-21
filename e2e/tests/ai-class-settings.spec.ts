import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// A class's AI settings (M9-T07; docs/specs/ai.md "Class AI settings"): the
// class's student sees the AI notice by default; the professor turns it off
// on the class's Overview and it is gone; the comment language is saved.
// Needs AI_KEYRING (the notice shows only where AI is set up) and the mail
// catcher.

test('the students see the AI notice until the professor turns it off', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the accounts')
  test.setTimeout(120_000)
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-ai', 'E2E IA')
  test.skip((await page.request.get(`/app/admin/orgs/${orgId}/ai/keys`)).status() === 503, 'AI_KEYRING is not set on this server')
  await ensureSemester(page, orgId)

  const stamp = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `ai-class-${stamp}@e2e.test`)}`)
  await prof.getByTestId('invite-name').fill('E2E IA Classe')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'IA', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const created = await prof.request.post('/app/classes', { data: { title: 'L3 IA', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })
  const cls = ((await created.json()) as { class: { id: string; join_code: string } }).class

  const student = await joinAs(browser, cls.join_code, 'Salma Idrissi', `ai-class-s-${stamp}@e2e.test`)
  await student.goto(`/home/classes/${cls.id}`)
  await expect(student.getByTestId('student-class-ai-notice-text')).toHaveText(
    'Votre enseignant peut utiliser un assistant IA pour préparer des questions et l’aider à corriger. La note finale est toujours décidée par votre enseignant.',
  )

  // The professor: Arabic comments, then the notice off.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=settings`)
  await expect(prof.getByTestId('class-ai-notice')).toBeChecked()
  await prof.getByTestId('class-ai-language').selectOption('ar')
  await expect.poll(async () => ((await (await prof.request.get(`/app/classes/${cls.id}`)).json()) as { class: { ai_language: string } }).class.ai_language).toBe('ar')
  await prof.getByTestId('class-ai-notice').click()
  await expect(prof.getByTestId('class-ai-notice')).not.toBeChecked()
  await expect.poll(async () => ((await (await prof.request.get(`/app/classes/${cls.id}`)).json()) as { class: { ai_notice_enabled: boolean } }).class.ai_notice_enabled).toBe(false)

  await student.reload()
  await expect(student.getByTestId('student-class-header-title')).toHaveText('L3 IA')
  await expect(student.getByTestId('student-class-ai-notice')).toHaveCount(0)

  // In Arabic, the professor's card follows the language.
  await prof.getByTestId(/-shell-topbar-language$/).click()
  await expect(prof.locator('html')).toHaveAttribute('dir', 'rtl')
  await expect(prof.getByTestId('class-ai-title')).toHaveText('المساعد الذكي')
})
