import { expect, test } from '@playwright/test'
import { adminEmail, ensureOrg, ensureSemester, findMail, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)


// A professor creates a course and a class, edits it on its page, gets a
// new join code (M1-T02) and runs an attendance session (M1-T10) with its
// projector (M1-T12), then sends feedback (M1-T24). The professor comes
// from an invite: mail catcher.
test('a professor creates a class, edits it, regenerates its join code and runs a session', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
  // A long journey: the class, its grading, a quiz, a session.
  test.setTimeout(90_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-classes', 'E2E Classes')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `classes-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Classes')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()

  // No course yet: the classes page points to the courses.
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
  const created = await prof.request.post('/app/courses', { data: { title: 'Algorithmique', language: 'fr' } })
  expect(created.status()).toBe(201)
  // Two questions in its bank, for the quiz (M3-T05).
  const courseId = ((await created.json()) as { course: { id: string } }).course.id
  for (const prompt of ['Le tri fusion est stable.', 'Un tas est un arbre binaire complet.']) {
    const q = await prof.request.post(`/app/courses/${courseId}/questions`, { data: { kind: 'true_false', prompt_md: prompt, value: true, tags: ['Tris'] } })
    expect(q.status()).toBe(201)
  }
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
  await expect(code).toHaveAttribute('data-code', /^[A-HJ-NP-Z2-9]{8}$/)
  const before = await code.getAttribute('data-code')

  // The settings are in the Réglages tab (UX2-T02); the join card stays on the overview.
  await prof.getByTestId('class-tabs-tab-settings').click()
  await prof.getByTestId('class-join-auto-approve').check()
  await prof.getByTestId('class-save').click()
  await expect(prof.getByText('Classe enregistrée.')).toBeVisible()
  await prof.getByTestId('class-tabs-tab-overview').click()
  await expect(prof.getByTestId('overview-join-state')).toContainText('acceptation automatique')

  await prof.getByTestId('class-join-regenerate').click()
  await prof.getByTestId('class-join-confirm-submit').click()
  await expect(code).not.toHaveAttribute('data-code', before!)

  // M3-T04: grade categories with relative weights, and the grading rules.
  await prof.getByTestId('class-tabs-tab-grades').click()
  await prof.getByTestId('gradebook-views-tab-rules').click()
  await expect(prof.getByTestId('grading-categories-empty')).toBeVisible()
  for (const [name, weight] of [['Contrôle continu', '40'], ['Examen', '60']] as const) {
    await prof.getByTestId('grading-category-add-name').fill(name)
    await prof.getByTestId('grading-category-add-weight').fill(weight)
    await prof.getByTestId('grading-category-add-submit').click()
    await expect(prof.locator('[data-testid^="grading-category-"][data-testid$="-label"]', { hasText: name })).toBeVisible()
  }
  const shares = prof.locator('[data-testid^="grading-category-"][data-testid$="-share"]')
  await expect(shares).toHaveText(['40 %', '60 %'])
  await expect(prof.getByTestId('grading-pass-mark')).toHaveValue('10')
  await prof.getByTestId('grading-rounding').selectOption('0.5')
  await prof.getByTestId('grading-rattrapage').selectOption('replace_exam')
  await prof.getByTestId('grading-rules-save').click()
  await expect(prof.getByText('Règles enregistrées.')).toBeVisible()
  await prof.reload()
  await prof.getByTestId('gradebook-views-tab-rules').click()
  await expect(prof.getByTestId('grading-rounding')).toHaveValue('0.5')
  await expect(prof.getByTestId('grading-rattrapage')).toHaveValue('replace_exam')
  await expect(shares).toHaveText(['40 %', '60 %'])

  // M3-T05: a quiz built from the course's bank: it cannot be published
  // empty; with its questions, a window and a category it is published.
  await prof.getByTestId('class-tabs-tab-quizzes').click()
  await expect(prof.getByTestId('quizzes-empty')).toBeVisible()
  await prof.getByTestId('quizzes-new-open').click()
  await prof.getByTestId('quizzes-new-title').fill('Quiz 1 : tris')
  await prof.getByTestId('quizzes-new-submit').click()
  await expect(prof.getByTestId('quiz-state')).toHaveText('Brouillon')
  await prof.getByTestId('quiz-publish').click()
  await prof.getByTestId('quiz-publish-confirm').click()
  await expect(prof.getByTestId('quiz-action-error')).toContainText('au moins une question')
  const addButtons = prof.locator('[data-testid^="quiz-bank-q-"][data-testid$="-add"]')
  await expect(addButtons).toHaveCount(2)
  await addButtons.first().click()
  await addButtons.first().click()
  await prof.getByTestId('quiz-item-1-points').fill('2')
  await prof.getByTestId('quiz-questions-save').click()
  await expect(prof.getByTestId('quiz-questions-save')).toBeDisabled()
  const day = new Date(Date.now() + 86_400_000).toISOString().slice(0, 10)
  await prof.getByTestId('quiz-settings-edit').click()
  await prof.getByTestId('quiz-opens').fill(`${day}T10:00`)
  await prof.getByTestId('quiz-closes').fill(`${day}T11:00`)
  await prof.getByTestId('quiz-limit').fill('20')
  await prof.getByTestId('quiz-category').selectOption({ label: 'Examen' })
  await prof.getByTestId('quiz-settings-save').click()
  await expect(prof.getByTestId('quiz-settings')).toBeHidden()
  await expect(prof.getByTestId('quiz-publish')).toBeEnabled()
  await prof.getByTestId('quiz-publish').click()
  await prof.getByTestId('quiz-publish-confirm').click()
  await expect(prof.getByTestId('quiz-state')).toHaveText('Programmé')
  await prof.reload()
  await expect(prof.getByTestId('quiz-header')).toContainText('3 pts')
  await prof.getByTestId('quiz-settings-edit').click()
  await expect(prof.getByTestId('quiz-opens')).toHaveValue(`${day}T10:00`)
  await prof.getByTestId('quiz-settings-reset').click()
  await prof.getByTestId('quiz-back').click()
  await expect(prof.locator('[data-testid^="quizzes-q-"][data-testid$="-state"]')).toHaveText(['Programmé'])
  // A category a quiz uses cannot be deleted.
  await prof.getByTestId('class-tabs-tab-grades').click()
  await prof.getByTestId('gradebook-views-tab-rules').click()
  const examen = prof.locator('[data-testid^="grading-category-"]', { has: prof.locator('[data-testid$="-label"]', { hasText: 'Examen' }) }).first()
  await examen.locator('[data-testid$="-actions"] [data-testid$="-delete"]').click()
  await prof.getByTestId('grading-category-delete-submit').click()
  await expect(prof.getByTestId('grading-category-delete-error')).toContainText('Des quiz sont dans cette catégorie')
  await prof.getByTestId('grading-category-delete-cancel').click()

  // M3-T05a: a question the published quiz uses cannot be deleted, only
  // retired; the quiz keeps it.
  const classUrl = prof.url()
  await prof.goto(`/workspace/${orgId}/courses/${courseId}?tab=questions`)
  const rows = prof.locator('[data-testid^="bank-q-"][data-testid$="-delete"]')
  await expect(rows).toHaveCount(2)
  await rows.first().click()
  await expect(prof.locator('[data-testid^="bank-delete-use-"][data-testid$="-text"]')).toContainText(['Quiz 1 : tris · L3 Info'])
  await expect(prof.getByTestId('bank-delete-submit')).toBeDisabled()
  await prof.getByTestId('bank-delete-retire').click()
  await expect(rows).toHaveCount(1)
  await prof.getByTestId('bank-status-retired').click()
  await expect(rows).toHaveCount(1)
  await prof.locator('[data-testid^="bank-q-"][data-testid$="-retire"]').click()
  await expect(prof.getByTestId('bank-empty')).toBeVisible()
  await prof.goto(classUrl)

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
  await expect(prof.getByTestId('projector-code')).toHaveAttribute('data-code', /^[A-HJ-NP-Z2-9]{6}$/)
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
  expect(mail.subject).toContain('Test Classes Prof')
  await page.goto('/admin/feedback')
  await expect(page.locator('[data-testid^="feedback-"][data-testid$="-body"]', { hasText: marker })).toBeVisible()
})
