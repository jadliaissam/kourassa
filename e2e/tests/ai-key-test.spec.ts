import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// "Tester la clé" (M9-T02c, M9-T03; docs/specs/ai.md "Key test screen"): a
// professor tests an OpenAI-compatible, an Anthropic and a Gemini key against
// the local fake provider
// (cmd/aifake, started by make e2e-local): a good key works, a key the
// provider refuses names the reason and the provider's code, the result
// arrives over the socket (ai.request_done), and the key never comes back.
// Needs AI_KEYRING, the fake (E2E_AI_FAKE_URL) and the mail catcher.

const aiFake = process.env.E2E_AI_FAKE_URL
const unique = () => `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`

test('a professor tests a key: it works, a refused key says why', async ({ page, browser }) => {
  test.setTimeout(90_000)
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
  test.skip(!aiFake, 'needs E2E_AI_FAKE_URL (the fake AI provider, make e2e-local)')
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-ai', 'E2E IA')
  test.skip((await page.request.get(`/app/admin/orgs/${orgId}/ai/keys`)).status() === 503, 'AI_KEYRING is not set on this server')
  await ensureSemester(page, orgId)

  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `ai-test-${unique()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test IA')
  await prof.getByTestId('invite-name-last').fill('Test')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  // 1. A key the fake accepts.
  const good = `sk-e2e-good-${unique()}`
  await prof.goto('/account')
  await prof.getByTestId('account-ai-keys-openai-add').click()
  await prof.getByTestId('account-ai-keys-dialog-key').fill(good)
  await prof.getByTestId('account-ai-keys-dialog-base-url').fill(aiFake!)
  await prof.getByTestId('account-ai-keys-dialog-submit').click()
  await expect(prof.getByTestId('account-ai-keys-dialog')).toHaveCount(0)

  const [started] = await Promise.all([
    prof.waitForResponse((r) => r.url().endsWith('/app/ai/keys/openai/test') && r.request().method() === 'POST'),
    prof.getByTestId('account-ai-keys-openai-test').click(),
  ])
  expect(started.status()).toBe(202)
  const result = prof.getByTestId('account-ai-keys-openai-test-result')
  await expect(result).toHaveAttribute('data-state', 'ok')
  await expect(result).toHaveText('La clé fonctionne : le fournisseur a répondu.')
  const { id } = (await started.json()) as { id: string }
  const read = await prof.request.get(`/app/ai/requests/${id}`)
  expect(read.status()).toBe(200)
  const body = await read.text()
  expect(body).not.toContain(good)
  expect(JSON.parse(body)).toMatchObject({ kind: 'key_test', provider: 'openai', status: 'done', error_code: null, tokens_in: 12, tokens_out: 3 })
  expect(await prof.content()).not.toContain(good)

  // 2. A key the provider refuses: replaced (the old result goes), then tested.
  await prof.getByTestId('account-ai-keys-openai-edit').click()
  await prof.getByTestId('account-ai-keys-dialog-key').fill(`sk-e2e-reject-${unique()}`)
  await prof.getByTestId('account-ai-keys-dialog-submit').click()
  await expect(prof.getByTestId('account-ai-keys-dialog')).toHaveCount(0)
  await expect(result).toHaveCount(0)
  await prof.getByTestId('account-ai-keys-openai-test').click()
  await expect(result).toHaveAttribute('data-state', 'failed')
  await expect(result).toContainText('Échec du test : le fournisseur refuse la clé')
  await expect(prof.getByTestId('account-ai-keys-openai-test-result-code-value')).toHaveText('invalid_api_key')

  // In Arabic, the result follows the language; the provider's code reads left to right.
  await prof.getByTestId(/-shell-topbar-language$/).click()
  await expect(prof.locator('html')).toHaveAttribute('dir', 'rtl')
  await expect(result).toContainText('فشل الاختبار')
  await expect(prof.getByTestId('account-ai-keys-openai-test-result-code-value')).toHaveAttribute('dir', 'ltr')
  await prof.getByTestId(/-shell-topbar-language$/).click()
  await expect(prof.locator('html')).toHaveAttribute('dir', 'ltr')

  // 3. Anthropic and Gemini (M9-T03): their fixed hosts are the fake here
  // (AI_ANTHROPIC_BASE_URL, AI_GEMINI_BASE_URL). A good Anthropic key works;
  // a Gemini key the provider refuses says so with Gemini's own code.
  const claude = `sk-ant-e2e-${unique()}`
  await prof.getByTestId('account-ai-keys-anthropic-add').click()
  await prof.getByTestId('account-ai-keys-dialog-key').fill(claude)
  await prof.getByTestId('account-ai-keys-dialog-submit').click()
  await expect(prof.getByTestId('account-ai-keys-dialog')).toHaveCount(0)
  await prof.getByTestId('account-ai-keys-anthropic-test').click()
  await expect(prof.getByTestId('account-ai-keys-anthropic-test-result')).toHaveAttribute('data-state', 'ok')
  await expect(prof.getByTestId('account-ai-keys-anthropic-test-result')).toHaveText('La clé fonctionne : le fournisseur a répondu.')

  await prof.getByTestId('account-ai-keys-gemini-add').click()
  await prof.getByTestId('account-ai-keys-dialog-key').fill(`AIza-e2e-reject-${unique()}`)
  await prof.getByTestId('account-ai-keys-dialog-submit').click()
  await expect(prof.getByTestId('account-ai-keys-dialog')).toHaveCount(0)
  await prof.getByTestId('account-ai-keys-gemini-test').click()
  await expect(prof.getByTestId('account-ai-keys-gemini-test-result')).toHaveAttribute('data-state', 'failed')
  await expect(prof.getByTestId('account-ai-keys-gemini-test-result')).toContainText('Échec du test : le fournisseur refuse la clé')
  await expect(prof.getByTestId('account-ai-keys-gemini-test-result-code-value')).toHaveText('API_KEY_INVALID')
  expect(await prof.content()).not.toContain(claude)
})
