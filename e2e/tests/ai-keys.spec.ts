import { expect, test, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The AI keys (M9-T01b; docs/specs/ai.md "Keys"): a professor saves a key on
// /account and only `•••• last4` comes back, in the page and in the API; the
// admin saves an org key and turns it on for one class. Needs AI_KEYRING on
// the server (make e2e-local sets one) and the mail catcher for the account:
// skipped where either is missing (production has no keyring yet).

const unique = () => `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`
/** The class's switch on the admin's org page, loading more pages until it shows (the org is shared across runs). */
async function findClassToggle(page: Page, classId: string) {
  await expect(page.getByTestId('org-ai-classes-list')).toBeVisible()
  const toggle = page.getByTestId(`org-ai-class-${classId}-toggle`)
  const more = page.getByTestId('org-ai-classes-more')
  while (!(await toggle.isVisible()) && (await more.isVisible())) {
    const before = await page.getByTestId('org-ai-classes-list').locator('li').count()
    await more.click()
    // The next page is in (or the button is gone) before looking again.
    await expect.poll(async () => (await page.getByTestId('org-ai-classes-list').locator('li').count()) > before).toBe(true)
  }
  return toggle
}

const SECRET = 'sk-e2e-never-shown-1234'

test('a key is shown only by its last four characters; the admin turns the org key on for one class', async ({ page, browser }) => {
  test.setTimeout(90_000)
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-ai', 'E2E IA')
  test.skip((await page.request.get(`/app/admin/orgs/${orgId}/ai/keys`)).status() === 503, 'AI_KEYRING is not set on this server')
  await ensureSemester(page, orgId)

  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `ai-prof-${unique()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test IA')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  // 1. The professor's own key.
  await prof.goto('/account')
  await expect(prof.getByTestId('account-ai-keys-openai-none')).toBeVisible()
  await prof.getByTestId('account-ai-keys-openai-add').click()
  await prof.getByTestId('account-ai-keys-dialog-key').fill(SECRET)
  await prof.getByTestId('account-ai-keys-dialog-label').fill('Mon compte')
  await prof.getByTestId('account-ai-keys-dialog-submit').click()
  await expect(prof.getByTestId('account-ai-keys-openai-last4')).toHaveText('•••• 1234')
  await expect(prof.getByTestId('account-ai-keys-dialog')).toHaveCount(0)
  expect(await prof.content()).not.toContain(SECRET)
  await prof.reload()
  await expect(prof.getByTestId('account-ai-keys-openai-label')).toHaveText('Mon compte')
  expect(await prof.content()).not.toContain(SECRET)
  const read = await prof.request.get('/app/ai/keys')
  expect(read.status()).toBe(200)
  expect(await read.text()).not.toContain(SECRET)

  // A new base URL without the key: refused in the page, nothing sent.
  await prof.getByTestId('account-ai-keys-openai-edit').click()
  await prof.getByTestId('account-ai-keys-dialog-base-url').fill('https://llm.example.org/v1')
  await prof.getByTestId('account-ai-keys-dialog-submit').click()
  await expect(prof.getByTestId('account-ai-keys-dialog-key-error')).toBeVisible()
  await prof.getByTestId('account-ai-keys-dialog-cancel').click()

  // In Arabic, right to left, the key's end still reads left to right.
  await prof.getByTestId(/-shell-topbar-language$/).click()
  await expect(prof.locator('html')).toHaveAttribute('dir', 'rtl')
  await expect(prof.getByTestId('account-ai-keys-title')).toHaveText('المساعد الذكي: مفاتيحك')
  await expect(prof.getByTestId('account-ai-keys-openai-last4-text')).toHaveAttribute('dir', 'ltr')
  await prof.getByTestId(/-shell-topbar-language$/).click()
  await expect(prof.locator('html')).toHaveAttribute('dir', 'ltr')

  await prof.getByTestId('account-ai-keys-openai-delete').click()
  await prof.getByTestId('account-ai-keys-confirm-submit').click()
  await expect(prof.getByTestId('account-ai-keys-openai-add')).toBeVisible()

  // 2. The admin: an org key, and the switch for one class only.
  const course = ((await (await prof.request.post('/app/courses', { data: { title: 'IA', language: 'fr' } })).json()) as { course: { id: string } }).course
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const title = `IA classe ${unique()}`
  const res = await prof.request.post('/app/classes', { data: { title, course_id: course.id, semester_id: years.years[0]!.semesters[0]!.id } })
  expect(res.status()).toBe(201)
  const cls = ((await res.json()) as { class: { id: string } }).class

  await page.goto(`/admin/orgs/${orgId}`)
  // The org's key may be left from an earlier run (the org is shared): replace or add.
  const gemini = page.getByTestId('org-ai-keys-gemini')
  await gemini.getByTestId(/^org-ai-keys-gemini-(add|edit)$/).click()
  // A fresh end each run: an org key left by an earlier run cannot pass for this save.
  const last4 = String(Math.floor(1000 + Math.random() * 9000))
  await page.getByTestId('org-ai-keys-dialog-key').fill(`AIza-e2e-org-${last4}`)
  await page.getByTestId('org-ai-keys-dialog-submit').click()
  await expect(page.getByTestId('org-ai-keys-dialog')).toHaveCount(0)
  await expect(page.getByTestId('org-ai-keys-gemini-last4')).toHaveText(`•••• ${last4}`)

  let toggle = await findClassToggle(page, cls.id)
  await expect(toggle).not.toBeChecked()
  await toggle.click()
  await expect(toggle).toBeChecked()
  await page.reload()
  toggle = await findClassToggle(page, cls.id)
  await expect(toggle).toBeChecked()
  await expect(page.getByTestId(`org-ai-class-${cls.id}-owner`)).toHaveText('Test IA Prof')
})
