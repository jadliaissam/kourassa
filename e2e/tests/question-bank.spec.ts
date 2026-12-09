import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The question bank screen (UX7-T02), at a desktop width and at 390 px: counts
// by type and tag, the never-used view, the uses of a row, retiring, paging.
for (const [name, viewport] of [['desktop', { width: 1280, height: 900 }], ['phone 390', { width: 390, height: 844 }]] as const) {
  test(`question bank: counts, filters, uses, retired view and paging (${name})`, async ({ page, browser }) => {
    test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
    test.setTimeout(120_000)
    await signIn(page, '/admin')
    await expect(page.getByTestId('admin-home-header')).toBeVisible()
    const orgId = await ensureOrg(page, `e2e-qbank-${viewport.width}`, `E2E QBank ${viewport.width}`)
    await ensureSemester(page, orgId)
    const prof = await (await browser.newContext({ viewport })).newPage()
    await prof.goto(`/invite#${await invite(page, orgId, `qbank-prof-${Date.now()}@e2e.test`)}`)
    await prof.getByTestId('invite-name-first').fill('Test QBank')
    await prof.getByTestId('invite-name-last').fill('Prof')
    await prof.getByTestId('invite-password').fill('e2e-prof-password')
    await prof.getByTestId('invite-submit').click()
    await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
    const api = prof.request

    const course = ((await (await api.post('/app/courses', { data: { title: 'Algo', language: 'fr' } })).json()) as { course: { id: string } }).course.id
    const make = async (data: Record<string, unknown>) => {
      const res = await api.post(`/app/courses/${course}/questions`, { data: { points: 1, ...data } })
      expect(res.status(), await res.text()).toBe(201)
      return ((await res.json()) as { question: { id: string } }).question.id
    }
    const used = await make({ kind: 'true_false', prompt_md: 'Question utilisée', value: true, tags: ['Tris'] })
    await make({ kind: 'true_false', prompt_md: 'Question libre', value: true, tags: ['Tris'] })
    await make({ kind: 'numeric', prompt_md: 'Question sans étiquette', number: 4 })
    for (let n = 0; n < 50; n++) await make({ kind: 'true_false', prompt_md: `Remplissage ${n}`, value: true })
    const gone = await make({ kind: 'short_text', prompt_md: 'Question à retirer', accepted: ['x'], tags: ['Piles'] })

    // One quiz holds the first question.
    const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
    const cls = ((await (await api.post('/app/classes', { data: { title: 'L3 Bank', course_id: course, semester_id: years.years[0]!.semesters[0]!.id } })).json()) as { class: { id: string } }).class.id
    const quiz = ((await (await api.post(`/app/classes/${cls}/quizzes`, { data: { title: 'Quiz banque' } })).json()) as { quiz: { id: string } }).quiz.id
    const put = await api.put(`/app/classes/${cls}/quizzes/${quiz}/items`, { data: { items: [{ question_id: used, points: 1 }] } })
    expect(put.status(), await put.text()).toBe(200)

    await prof.goto(`/workspace/${orgId}/courses/${course}?tab=questions`)
    await expect(prof.getByTestId('bank-list')).toBeVisible()
    await expect(prof.getByTestId('bank-status-active-count')).toHaveText('54')
    await expect(prof.getByTestId('bank-status-unused-count')).toHaveText('53')
    await expect(prof.getByTestId('bank-kind-numeric-count')).toHaveText('1')
    await expect(prof.getByTestId('bank-tag-none-count')).toHaveText('51')
    expect(await prof.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)

    // Paging: 50 on the first page, the rest after "Afficher plus".
    await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(50)
    await prof.getByTestId('bank-load-more').click()
    await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(54)
    await expect(prof.getByTestId('bank-load-more')).toHaveCount(0)
    await expect(prof.getByTestId(`bank-q-${used}-uses`)).toContainText('1 quiz')

    // Never used: all but the used one.
    await prof.getByTestId('bank-status-unused').click()
    await expect(prof).toHaveURL(/unused=true/)
    await expect(prof.getByTestId(`bank-q-${used}`)).toHaveCount(0)
    await expect(prof.getByTestId('bank-q-' + gone)).toBeVisible()
    // A tag, then the type of that tag's other question.
    await prof.getByTestId('bank-tags').getByRole('button', { name: /Piles/ }).click()
    await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(1)
    await prof.getByTestId('bank-kind-numeric').click()
    await expect(prof.getByTestId('bank-empty')).toBeVisible()
    await prof.getByTestId('bank-clear').click()

    // Retire one: it leaves the active list and shows in the retired view.
    await prof.getByTestId('bank-status-active').click()
    await prof.getByTestId(`bank-q-${gone}-retire`).click()
    await expect(prof.getByTestId('bank-status-retired-count')).toHaveText('1')
    await prof.getByTestId('bank-status-retired').click()
    await expect(prof.locator('[data-testid^="bank-q-"][data-testid$="-open"]')).toHaveCount(1)
    await expect(prof.getByTestId(`bank-q-${gone}-uses`)).toContainText('Non utilisée')
    await expect(prof.getByTestId('course-tabs-tab-questions-badge')).toHaveText('53')
  })
}
