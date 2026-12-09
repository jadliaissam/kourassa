import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// AI caps and usage (M9-T06; docs/specs/ai.md "Caps and usage"): a professor
// saves a key with prices, tests it twice against the local fake provider
// (12 tokens in, 3 out each), and the usage card counts both requests, their
// tokens and the estimate, live from ai.request_done. The admin sets the org
// key's monthly budget on the org's page. Needs AI_KEYRING, the fake
// (E2E_AI_FAKE_URL) and the mail catcher.

const aiFake = process.env.E2E_AI_FAKE_URL
const unique = () => `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`

test('a professor sees their AI usage; the admin sets the org budget', async ({ page, browser }) => {
  test.setTimeout(90_000)
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
  test.skip(!aiFake, 'needs E2E_AI_FAKE_URL (the fake AI provider, make e2e-local)')
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-ai', 'E2E IA')
  test.skip((await page.request.get(`/app/admin/orgs/${orgId}/ai/keys`)).status() === 503, 'AI_KEYRING is not set on this server')
  await ensureSemester(page, orgId)

  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `ai-usage-${unique()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test IA')
  await prof.getByTestId('invite-name-last').fill('Usage')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  // A new professor: nothing used yet.
  await prof.goto('/account')
  await expect(prof.getByTestId('account-ai-usage-requests-value')).toHaveText(/^0 \/ \d/)
  await expect(prof.getByTestId('account-ai-usage-empty-text')).toBeVisible()

  // A key with prices (a comma is accepted): 1.5 USD per million in, 2 out.
  await prof.getByTestId('account-ai-keys-openai-add').click()
  await prof.getByTestId('account-ai-keys-dialog-key').fill(`sk-e2e-good-${unique()}`)
  await prof.getByTestId('account-ai-keys-dialog-base-url').fill(aiFake!)
  await prof.getByTestId('account-ai-keys-dialog-price-in').fill('1,5')
  await prof.getByTestId('account-ai-keys-dialog-price-out').fill('2')
  await prof.getByTestId('account-ai-keys-dialog-submit').click()
  await expect(prof.getByTestId('account-ai-keys-dialog')).toHaveCount(0)

  const result = prof.getByTestId('account-ai-keys-openai-test-result')
  for (let i = 0; i < 2; i++) {
    await prof.getByTestId('account-ai-keys-openai-test').click()
    await expect(result).toHaveAttribute('data-state', 'ok')
  }
  // Live: the card follows the settled requests without a reload.
  await expect(prof.getByTestId('account-ai-usage-requests-value')).toHaveText(/^2 \/ \d/)
  await expect(prof.getByTestId('account-ai-usage-tokens-in-value')).toHaveText('24')
  await expect(prof.getByTestId('account-ai-usage-tokens-out-value')).toHaveText('6')
  // 24 × 1.5 + 6 × 2 = 48 per million: 0.000048, which the server rounds to 0.0000.
  await expect(prof.getByTestId('account-ai-usage-estimate-openai-professor')).toHaveText(/^0,00\s\$US$/)
  await expect(prof.getByTestId('account-ai-usage-source-openai-professor')).toHaveText('Votre clé')

  // A label-only edit keeps the prices (the dialog sends them back).
  await prof.getByTestId('account-ai-keys-openai-edit').click()
  await expect(prof.getByTestId('account-ai-keys-dialog-price-in')).toHaveValue('1.5')
  await prof.getByTestId('account-ai-keys-dialog-label').fill('Cours')
  await prof.getByTestId('account-ai-keys-dialog-submit').click()
  await expect(prof.getByTestId('account-ai-keys-dialog')).toHaveCount(0)
  const keys = (await (await prof.request.get('/app/ai/keys')).json()) as { keys: { provider: string; price_in_per_mtok: number; price_out_per_mtok: number }[] }
  expect(keys.keys.find((k) => k.provider === 'openai')).toMatchObject({ price_in_per_mtok: 1.5, price_out_per_mtok: 2 })

  // In Arabic the card follows the language.
  await prof.getByTestId(/-shell-topbar-language$/).click()
  await expect(prof.locator('html')).toHaveAttribute('dir', 'rtl')
  await expect(prof.getByTestId('account-ai-usage-title')).toHaveText('المساعد الذكي: الاستهلاك')
  await prof.getByTestId(/-shell-topbar-language$/).click()
  await expect(prof.locator('html')).toHaveAttribute('dir', 'ltr')

  // The admin's budget: refused when not a whole number, then saved.
  await page.goto(`/admin/orgs/${orgId}`)
  const input = page.getByTestId('org-ai-budget-input')
  await expect(input).toBeVisible()
  await input.fill('12,5')
  await page.getByTestId('org-ai-budget-save').click()
  await expect(page.getByTestId('org-ai-budget-input-error')).toBeVisible()
  const budget = String(1_000_000 + Math.floor(Math.random() * 1000))
  const [saved] = await Promise.all([
    page.waitForResponse((r) => r.url().endsWith(`/app/admin/orgs/${orgId}/ai/budget`) && r.request().method() === 'PUT'),
    (async () => {
      await input.fill(budget)
      await page.getByTestId('org-ai-budget-save').click()
    })(),
  ])
  expect(saved.status()).toBe(200)
  await expect(page.getByText('Budget enregistré.')).toBeVisible()
  await page.reload()
  await expect(page.getByTestId('org-ai-budget-input')).toHaveValue(budget)
  await expect(page.getByTestId('org-ai-usage-budget-reached')).toHaveCount(0)
})
