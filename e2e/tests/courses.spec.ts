import { expect, test } from '@playwright/test'
import { ensureOrg, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// A professor creates a course, then edits it on its page (M1-T01). The
// professor is created through an invite, so it needs the mail catcher.
test('a professor creates a course and edits it', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
  // One professor for the course, the copy and the question bank: a long journey.
  test.setTimeout(90_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-courses', 'E2E Courses')
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `courses-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name').fill('E2E Courses Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-confirm').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-empty')).toBeVisible()

  await prof.goto(`/workspace/${orgId}/courses`)
  await expect(prof.getByTestId('courses-empty')).toBeVisible()
  await prof.getByTestId('courses-new').click()
  await prof.getByTestId('course-new-title').fill('Algorithmique')
  await prof.getByTestId('course-new-description').fill('Tri et graphes')
  await prof.getByTestId('course-new-language').selectOption('ar')
  await prof.getByTestId('course-create-submit').click()

  // Created: back on the list (owner rule), then its page.
  const link = prof.locator('[data-testid^="courses-link-"]', { hasText: 'Algorithmique' })
  await expect(link).toBeVisible()
  await link.click()
  await expect(prof.getByTestId('course-header')).toHaveText('Algorithmique')
  await expect(prof.getByTestId('course-language')).toHaveValue('ar')

  // Edited: the page stays (owner rule) and shows the new title.
  await prof.getByTestId('course-title').fill('Algorithmique avancée')
  await prof.getByTestId('course-save').click()
  await expect(prof.getByTestId('course-header')).toHaveText('Algorithmique avancée')
  await prof.reload()
  await expect(prof.getByTestId('course-title')).toHaveValue('Algorithmique avancée')

  // M2-T09: a section with a chapter, copied into a second course.
  await prof.getByTestId('outline-add-section-title').fill('Tris')
  await prof.getByTestId('outline-add-section-submit').click()
  const tris = prof.locator('[data-testid^="outline-section-"]', { hasText: 'Tris' })
  await expect(tris).toBeVisible()
  await tris.locator('[data-testid^="outline-add-chapter-"][data-testid$="-title"]').fill('Tri rapide')
  await tris.locator('[data-testid^="outline-add-chapter-"][data-testid$="-submit"]').click()
  await expect(tris).toContainText('Tri rapide')

  await prof.goto(`/workspace/${orgId}/courses`)
  await prof.getByTestId('courses-new').click()
  await prof.getByTestId('course-new-title').fill('Algorithmique 2')
  await prof.getByTestId('course-create-submit').click()
  await prof.locator('[data-testid^="courses-link-"]', { hasText: 'Algorithmique 2' }).click()
  await expect(prof.getByTestId('outline-empty')).toBeVisible()
  await prof.getByTestId('outline-copy').click()
  await prof.getByTestId('copy-sections-source').selectOption({ label: 'Algorithmique avancée' })
  await prof.getByRole('checkbox', { name: 'Tris' }).check()
  await expect(prof.getByRole('checkbox', { name: 'Tri rapide' })).toBeChecked()
  await prof.getByTestId('copy-sections-submit').click()
  const copied = prof.locator('[data-testid^="outline-section-"]', { hasText: 'Tris' })
  await expect(copied).toContainText('Tri rapide')
  await expect(prof.getByTestId('copy-sections-panel')).toBeHidden()

  // M3-T01: the question bank. A single-choice question created from its
  // form, listed, filtered by tag, edited (choices reordered), deleted.
  await prof.getByTestId('course-tabs-tab-questions').click()
  await expect(prof.getByTestId('bank-empty')).toBeVisible()
  await prof.getByTestId('bank-new').click()
  await prof.getByTestId('question-prompt').fill('Complexité du **tri fusion** ?')
  await expect(prof.getByTestId('question-prompt-preview')).toContainText('tri fusion')
  await prof.getByTestId('question-choice-0-text').fill('O(n)')
  await prof.getByTestId('question-choice-1-text').fill('O(n log n)')
  await prof.getByTestId('question-choice-add').click()
  await prof.getByTestId('question-choice-2-text').fill('O(n²)')
  await prof.getByTestId('question-choice-1-correct').check()
  await prof.getByTestId('question-points').fill('2')
  await prof.getByTestId('question-tags').fill('Tris, Chapitre 1')
  await prof.getByTestId('question-save').click()
  const question = prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]', { hasText: 'Complexité du tri fusion ?' })
  await expect(question).toBeVisible()

  await prof.getByTestId('bank-new').click()
  await prof.getByTestId('question-kind').selectOption('true_false')
  await prof.getByTestId('question-prompt').fill('Un tas est un arbre binaire complet.')
  await prof.getByTestId('question-value-true').check()
  await prof.getByTestId('question-save').click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(2)

  // M3-T02: a numeric question and a short-text one.
  await prof.getByTestId('bank-new').click()
  await prof.getByTestId('question-kind').selectOption('numeric')
  await prof.getByTestId('question-prompt').fill('log₂(1024) ?')
  await prof.getByTestId('question-number').fill('10')
  await prof.getByTestId('question-save').click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(3)
  await prof.getByTestId('bank-new').click()
  await prof.getByTestId('question-kind').selectOption('short_text')
  await prof.getByTestId('question-prompt').fill('Structure « dernier entré, premier sorti » ?')
  await prof.getByTestId('question-accepted-0-text').fill('pile')
  await prof.getByTestId('question-accepted-add').click()
  await prof.getByTestId('question-accepted-1-text').fill('مكدس')
  await prof.getByTestId('question-save').click()
  const short = prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]', { hasText: 'dernier entré' })
  await short.click()
  await expect(prof.getByTestId('question-accepted-1-text')).toHaveValue('مكدس')
  await prof.getByTestId('question-back').click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(4)

  await prof.getByTestId('bank-tag').selectOption('Tris')
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(1)

  // Edited: the right choice moved first; after a reload it is still the right one.
  await question.click()
  await expect(prof.getByTestId('question-choice-1-text')).toHaveValue('O(n log n)')
  await prof.getByTestId('question-choice-1-up').click()
  // Saved from the keyboard: the toasts of the questions just created sit over the button.
  await prof.getByTestId('question-points').press('Enter')
  await expect(prof.getByTestId('question-save')).toBeDisabled()
  await prof.reload()
  await expect(prof.getByTestId('question-choice-0-text')).toHaveValue('O(n log n)')
  await expect(prof.getByTestId('question-choice-0-correct')).toBeChecked()
  await expect(prof.getByTestId('question-choice-1-correct')).not.toBeChecked()

  await prof.getByTestId('question-back').click()
  await prof.locator('[data-testid^="bank-q-"][data-testid$="-delete"]').first().click()
  await prof.getByTestId('bank-delete-submit').click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(3)
})
