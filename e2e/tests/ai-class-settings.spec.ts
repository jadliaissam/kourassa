import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, joinAs, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// A class's AI settings (M9-T07; docs/specs/ai.md "Class AI settings"): the
// comment language is saved on the class's Overview. The students' AI notice
// and its switch are gone (AI-T01s): the class's student never sees it.
// Needs AI_KEYRING (the card shows only where AI is set up) and the mail
// catcher.

test('the professor sets the comment language; the students see no AI notice', async ({ page, browser }) => {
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
  await prof.getByTestId('invite-name-first').fill('Test IA')
  await prof.getByTestId('invite-name-last').fill('Classe')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'IA', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const created = await prof.request.post('/app/classes', { data: { title: 'L3 IA', course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id, join_auto_approve: true } })
  const cls = ((await created.json()) as { class: { id: string; join_code: string } }).class

  const student = await joinAs(browser, cls.join_code, 'Salma Idrissi', `ai-class-s-${stamp}@e2e.test`)
  await student.goto(`/home/classes/${cls.id}`)
  await expect(student.getByTestId('student-class-header-title')).toHaveText('L3 IA')
  await expect(student.getByTestId('student-class-ai-notice')).toHaveCount(0)

  // The professor: Arabic comments; no notice switch, no notice field.
  await prof.goto(`/workspace/${orgId}/classes/${cls.id}?tab=settings`)
  await expect(prof.getByTestId('class-ai-language')).toBeVisible()
  await expect(prof.getByTestId('class-ai-notice')).toHaveCount(0)
  await prof.getByTestId('class-ai-language').selectOption('ar')
  await expect.poll(async () => ((await (await prof.request.get(`/app/classes/${cls.id}`)).json()) as { class: { ai_language: string } }).class.ai_language).toBe('ar')
  expect(Object.keys(((await (await prof.request.get(`/app/classes/${cls.id}`)).json()) as { class: object }).class)).not.toContain('ai_notice_enabled')
  expect((await prof.request.put(`/app/classes/${cls.id}/ai-settings`, { data: { ai_notice_enabled: false } })).status()).toBe(400)

  // In Arabic, the professor's card follows the language.
  await prof.getByTestId(/-shell-topbar-language$/).click()
  await expect(prof.locator('html')).toHaveAttribute('dir', 'rtl')
  await expect(prof.getByTestId('class-ai-title')).toHaveText('المساعد الذكي')
})
