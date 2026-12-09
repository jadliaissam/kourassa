import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The question editor (UX7-T03), at a desktop width and at 390 px: the kind
// cards or chips, the student preview, "Créer et ajouter une autre" on a
// desktop, the bank's counters after each create.
for (const [name, viewport] of [['desktop', { width: 1280, height: 900 }], ['phone 390', { width: 390, height: 844 }]] as const) {
  test(`question editor: kinds, preview and create (${name})`, async ({ page, browser }) => {
    test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
    test.setTimeout(120_000)
    const phone = viewport.width < 768
    await signIn(page, '/admin')
    await expect(page.getByTestId('admin-home-header')).toBeVisible()
    const orgId = await ensureOrg(page, `e2e-qedit-${viewport.width}`, `E2E QEdit ${viewport.width}`)
    await ensureSemester(page, orgId)
    const prof = await (await browser.newContext({ viewport })).newPage()
    await prof.goto(`/invite#${await invite(page, orgId, `qedit-prof-${Date.now()}@e2e.test`)}`)
    await prof.getByTestId('invite-name-first').fill('Test QEdit')
    await prof.getByTestId('invite-name-last').fill('Prof')
    await prof.getByTestId('invite-password').fill('e2e-prof-password')
    await prof.getByTestId('invite-submit').click()
    await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
    const course = ((await (await prof.request.post('/app/courses', { data: { title: 'Algo', language: 'fr' } })).json()) as { course: { id: string } }).course.id

    await prof.goto(`/workspace/${orgId}/courses/${course}/questions/new`)
    await expect(prof.getByTestId('question-kind')).toBeVisible()
    await expect(prof.getByTestId('question-kind-single')).toBeChecked()
    await prof.getByTestId('question-kind-multiple-option').click()
    await expect(prof.getByTestId('question-kind-multiple')).toBeChecked()
    await prof.getByTestId('question-prompt').fill('Quels tris sont **stables** ?')
    await prof.getByTestId('question-choice-0-text').fill('Fusion')
    await prof.getByTestId('question-choice-1-text').fill('Rapide')
    await prof.getByTestId('question-choice-0-correct').check()
    await prof.getByTestId('question-points').fill('2')
    await prof.getByTestId('question-tags').fill('Tris')

    // The student preview: always on a desktop, behind a row on a phone.
    if (phone) {
      await expect(prof.getByTestId('question-preview-card')).toHaveCount(0)
      await prof.getByTestId('question-preview-toggle').click()
    } else {
      await expect(prof.getByTestId('question-save-another')).toBeVisible()
      await prof.getByTestId('question-preview-device-phone').click()
      await expect(prof.getByTestId('question-preview-card')).toHaveAttribute('data-device', 'phone')
    }
    await expect(prof.getByTestId('question-preview-prompt-text')).toContainText('Quels tris sont stables ?')
    await expect(prof.getByTestId('question-preview-choice-1')).toHaveText('Rapide')
    await expect(prof.getByTestId('question-preview-points')).toHaveText('2 pts')
    expect(await prof.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)

    if (!phone) {
      // Create and add another: same kind, points and tags; the form is empty.
      await prof.getByTestId('question-save-another').click()
      await expect(prof.getByTestId('question-prompt')).toHaveValue('')
      await expect(prof.getByTestId('question-kind-multiple')).toBeChecked()
      await expect(prof.getByTestId('question-points')).toHaveValue('2')
      await expect(prof.getByTestId('question-tags')).toHaveValue('Tris')
      await expect(prof.getByTestId('question-choice-0-text')).toHaveValue('')
      await prof.getByTestId('question-prompt').fill('Quel tri est en place ?')
      await prof.getByTestId('question-choice-0-text').fill('Tas')
      await prof.getByTestId('question-choice-1-text').fill('Fusion')
      await prof.getByTestId('question-choice-1-correct').check()
    }
    await prof.getByTestId('question-save').click()

    // The bank: counters of the new questions.
    await expect(prof.getByTestId('bank-list')).toBeVisible()
    await expect(prof.getByTestId('bank-status-active-count')).toHaveText(phone ? '1' : '2')
    await prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]').first().click()
    // An existing question: its kind is fixed (no picker), the preview follows.
    await expect(prof.getByTestId('question-kind')).toHaveCount(0)
    await expect(prof.getByTestId('question-header-description')).toHaveText('Choix multiples')
    if (phone) await prof.getByTestId('question-preview-toggle').click()
    await expect(prof.getByTestId('question-preview-choice-0')).toBeVisible()
  })
}
