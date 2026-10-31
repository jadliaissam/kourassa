import { expect, test, type Page } from '@playwright/test'
import { adminEmail, ensureOrg, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

/** A semester of the org, created through the admin API when the org has none. */
async function ensureSemester(admin: Page, orgId: string) {
  const base = `/app/admin/orgs/${orgId}/years`
  const { years } = (await (await admin.request.get(base)).json()) as { years: { id: string; semesters: unknown[] }[] }
  let year = years[0]
  if (!year) {
    const res = await admin.request.post(base, { data: { label: '2025-2026', starts_on: '2025-09-01', ends_on: '2026-08-31' } })
    expect(res.status()).toBe(201)
    year = ((await res.json()) as { year: { id: string; semesters: unknown[] } }).year
  }
  if (year.semesters.length === 0) {
    const res = await admin.request.post(`${base}/${year.id}/semesters`, { data: { label: 'S1', starts_on: '2025-09-01', ends_on: '2026-01-31' } })
    expect(res.status()).toBe(201)
  }
}

// A professor creates a course and a class, edits it on its page, gets a
// new join code (M1-T02) and runs an attendance session (M1-T10) with its
// projector (M1-T12), then sends feedback (M1-T24). The professor comes
// from an invite: mail catcher.
test('a professor creates a class, edits it, regenerates its join code and runs a session', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-classes', 'E2E Classes')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `classes-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name').fill('E2E Classes Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-confirm').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()

  // No course yet: the classes page points to the courses.
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
  expect((await prof.request.post('/app/courses', { data: { title: 'Algorithmique', language: 'fr' } })).status()).toBe(201)
  await prof.reload()

  await prof.getByTestId('classes-new').click()
  await prof.getByTestId('class-new-title').fill('L3 Info')
  await prof.getByTestId('class-new-course').selectOption({ label: 'Algorithmique' })
  await prof.getByTestId('class-new-semester').selectOption({ index: 1 })
  await prof.getByTestId('class-create-submit').click()
  const link = prof.locator('[data-testid^="classes-link-"]', { hasText: 'L3 Info' })
  await expect(link).toBeVisible()
  await link.click()

  await expect(prof.getByTestId('class-header-title')).toHaveText('L3 Info')
  const code = prof.getByTestId('class-join-code')
  await expect(code).toHaveText(/^[A-HJ-NP-Z2-9]{8}$/)
  const before = await code.textContent()

  await prof.getByTestId('class-join-auto-approve').check()
  await prof.getByTestId('class-save').click()
  await expect(prof.getByTestId('class-join-state')).toContainText('sans validation')

  await prof.getByTestId('class-join-regenerate').click()
  await prof.getByTestId('class-join-confirm-submit').click()
  await expect(code).not.toHaveText(before!)

  await prof.getByTestId('class-tabs-tab-students').click()
  await expect(prof).toHaveURL(/tab=students$/)
  await expect(prof.getByTestId('students-empty')).toBeVisible()
  await prof.reload()
  await expect(prof.getByTestId('students-empty')).toBeVisible()

  // An attendance session (M1-T10): started from the header for the whole
  // class, listed on the Attendance tab, then closed.
  await prof.getByTestId('attendance-start').click()
  await expect(prof.getByTestId('attendance-minutes')).toHaveValue('120')
  await prof.getByTestId('attendance-modal-submit').click()
  await expect(prof).toHaveURL(/tab=attendance$/)
  const session = prof.locator('[data-testid^="attendance-session-"][data-testid$="-status"]')
  await expect(session).toHaveText('En cours')
  // The projector (M1-T12): the QR code and the typed code over the socket.
  await prof.locator('[data-testid^="attendance-session-"][data-testid$="-project"]').click()
  await expect(prof.getByTestId('projector-code')).toHaveText(/^[A-HJ-NP-Z2-9]{6}$/)
  await expect(prof.getByTestId('projector-qr')).toHaveAttribute('data-value', /\/c\/[0-9a-f-]{36}#t=[\w-]{16}$/)
  await prof.getByTestId('projector-back').click()
  await expect(prof).toHaveURL(/tab=attendance$/)
  await prof.locator('[data-testid^="attendance-session-"][data-testid$="-close"]').click()
  await prof.locator('[data-testid^="attendance-session-"][data-testid$="-confirm-submit"]').click()
  await expect(prof.getByTestId('attendance-empty')).toBeVisible()

  // Feedback (M1-T24): from the account menu, emailed to the admin, listed for them.
  const marker = `e2e feedback ${Date.now()}`
  await prof.getByTestId('prof-shell-topbar-user').click()
  await prof.getByTestId('prof-shell-topbar-user-feedback').click()
  await prof.getByTestId('feedback-body').fill(marker)
  await prof.getByTestId('feedback-submit').click()
  await expect(prof.getByText('Merci, votre retour a été envoyé.')).toBeVisible()
  const mail = await findMail(adminEmail!, 'feedback', marker)
  expect(mail.subject).toContain('E2E Classes Prof')
  await page.goto('/admin/feedback')
  await expect(page.locator('[data-testid^="feedback-"][data-testid$="-body"]', { hasText: marker })).toBeVisible()
})
