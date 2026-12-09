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
  // Touch on: the word bag is tapped at phone width further down.
  const prof = await (await browser.newContext({ hasTouch: true })).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `courses-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Courses')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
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
  await expect(prof.getByTestId('course-header-title')).toHaveText('Algorithmique')

  // Edited: the page stays (owner rule) and shows the new title.
  await prof.getByTestId('course-info-open').click()
  await expect(prof.getByTestId('course-language')).toHaveValue('ar')
  await prof.getByTestId('course-title').fill('Algorithmique avancée')
  await prof.getByTestId('course-save').click()
  await expect(prof.getByTestId('course-header-title')).toHaveText('Algorithmique avancée')
  await prof.reload()
  await prof.getByTestId('course-info-open').click()
  await expect(prof.getByTestId('course-title')).toHaveValue('Algorithmique avancée')
  await prof.getByTestId('course-info-close').click()

  // M2-T09: a section with a chapter, copied into a second course.
  await prof.getByTestId('outline-add-section').click()
  await prof.getByTestId('outline-add-section-title').fill('Tris')
  await prof.getByTestId('outline-add-section-submit').click()
  const tris = prof.locator('[data-testid^="outline-section-"]', { hasText: 'Tris' })
  await expect(tris).toBeVisible()
  // The chapter is added from the section's own card.
  await tris.locator('[data-testid$="-add-chapter"]').first().click()
  await prof.getByTestId('outline-add-chapter-title').fill('Tri rapide')
  await prof.getByTestId('outline-add-chapter-submit').click()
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
  await prof.getByTestId('question-kind-true_false-option').click()
  await prof.getByTestId('question-prompt').fill('Un tas est un arbre binaire complet.')
  await prof.getByTestId('question-value-true').check()
  await prof.getByTestId('question-save').click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(2)

  // M3-T02: a numeric question and a short-text one.
  await prof.getByTestId('bank-new').click()
  await prof.getByTestId('question-kind-numeric-option').click()
  await prof.getByTestId('question-prompt').fill('log₂(1024) ?')
  await prof.getByTestId('question-number').fill('10')
  await prof.getByTestId('question-save').click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(3)
  await prof.getByTestId('bank-new').click()
  await prof.getByTestId('question-kind-short_text-option').click()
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

  // M3-T03: a word-bag question, written and tried on a 360 px phone: the
  // preview is answered by tapping, and nothing overflows.
  await prof.setViewportSize({ width: 360, height: 740 })
  await prof.getByTestId('bank-new').click()
  await prof.getByTestId('question-kind-word_bag-option').click()
  await prof.getByTestId('question-prompt').fill('Le tri [[fusion]] est en O(n [[log]] n) ; le tri par [[insertion]] est quadratique.')
  await prof.getByTestId('question-distractors').fill('bulles, tas, linéaire')
  await expect(prof.getByTestId('wordbag-blank-3')).toBeVisible()
  await expect(prof.getByTestId('wordbag-text')).not.toContainText('fusion')
  for (const word of ['fusion', 'log', 'tas']) {
    const tile = prof.getByTestId('wordbag-bag').getByRole('button', { name: word, exact: true })
    const box = (await tile.boundingBox())!
    expect(box.height).toBeGreaterThanOrEqual(40)
    await tile.tap()
  }
  await expect(prof.getByTestId('wordbag-blank-1')).toHaveText('fusion')
  await expect(prof.getByTestId('wordbag-blank-3')).toHaveText('tas')
  await expect(prof.getByTestId('question-wordbag-preview-score')).toContainText('2 / 3')
  // A wrong word tapped comes back; the right one takes its blank.
  await prof.getByTestId('wordbag-blank-3').tap()
  await prof.getByTestId('wordbag-bag').getByRole('button', { name: 'insertion', exact: true }).tap()
  await expect(prof.getByTestId('question-wordbag-preview-score')).toContainText('3 / 3')
  expect(await prof.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)
  await prof.getByTestId('question-points').press('Enter')
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(5)
  await prof.setViewportSize({ width: 1280, height: 720 })
  // The bank shows its blanks, not its words; its form gives the words back.
  const bagRow = prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]', { hasText: 'quadratique' })
  await expect(bagRow).toHaveText('Le tri … est en O(n … n) ; le tri par … est quadratique.')
  await bagRow.click()
  await expect(prof.getByTestId('question-prompt')).toHaveValue('Le tri [[fusion]] est en O(n [[log]] n) ; le tri par [[insertion]] est quadratique.')
  await expect(prof.getByTestId('question-distractors')).toHaveValue('bulles, linéaire, tas')
  await prof.getByTestId('question-back').click()

  await prof.getByTestId('bank-tags').getByRole('button', { name: /Tris/ }).click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(1)

  // Edited: the right choice moved first; after a reload it is still the right one.
  await question.click()
  await expect(prof.getByTestId('question-choice-1-text')).toHaveValue('O(n log n)')
  await prof.getByTestId('question-choice-1-up').click()
  // Saved from the keyboard: the toasts of the questions just created sit over the button.
  await prof.getByTestId('question-points').press('Enter')
  await expect(prof.getByText('Question enregistrée.')).toBeVisible()
  await prof.reload()
  await expect(prof.getByTestId('question-choice-0-text')).toHaveValue('O(n log n)')
  await expect(prof.getByTestId('question-choice-0-correct')).toBeChecked()
  await expect(prof.getByTestId('question-choice-1-correct')).not.toBeChecked()

  await prof.getByTestId('question-back').click()
  await prof.locator('[data-testid^="bank-q-"][data-testid$="-delete"]').first().click()
  await prof.getByTestId('bank-delete-submit').click()
  await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(4)
})
