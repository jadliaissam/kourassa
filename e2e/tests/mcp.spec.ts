import { expect, test } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The AI connector's screens (MCP-T04; docs/specs/mcp.md): the consent page's
// error view, the admin page and its providers, a new professor's empty
// "Assistants IA connectés" card. The OAuth flow itself needs a real AI
// client and is not run here.

// The seeded "Local tools" provider (migration 00176), off by default.
const LOCAL_TOOLS = '01940000-0000-7000-8000-000000000004'
const unique = () => `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`

test('the consent page explains an authorization error without sending anyone away', async ({ page }) => {
  await page.goto('/oauth/consent?error=unauthorized_client')
  await expect(page.getByTestId('consent-error-view')).toHaveAttribute('data-code', 'unauthorized_client')
  await expect(page.getByTestId('consent-error')).toContainText("n'est pas autorisé")
  await expect(page.getByTestId('consent-home')).toBeVisible()
})

test('the admin opens the connector page and switches a provider on and back off', async ({ page }) => {
  await signIn(page, '/admin/mcp')
  await expect(page.getByTestId('mcp-header')).toBeVisible()
  await expect(page.getByTestId('mcp-usage-total-calls')).toBeVisible()

  await page.getByTestId('mcp-tabs-tab-providers').click()
  await expect(page).toHaveURL(/tab=providers/)
  const toggle = page.getByTestId(`mcp-provider-${LOCAL_TOOLS}-enabled`)
  await expect(toggle).toBeVisible()
  const wasOn = await toggle.isChecked()

  const switchOff = async () => {
    await toggle.click()
    await expect(page.getByTestId('mcp-provider-off-confirm')).toBeVisible()
    await page.getByTestId('mcp-provider-off-confirm-submit').click()
    await expect(toggle).not.toBeChecked()
  }
  const switchOn = async () => {
    await toggle.click()
    await expect(toggle).toBeChecked()
  }
  // Leave it as it was found.
  if (wasOn) {
    await switchOff()
    await switchOn()
  } else {
    await switchOn()
    await switchOff()
  }

  await page.getByTestId('mcp-tabs-tab-settings').click()
  await expect(page.getByTestId('mcp-kill-switch')).toBeVisible()
  await expect(page.getByTestId('mcp-settings-effective')).not.toBeEmpty()
})

test('a new professor has no connected assistant and sees how to connect one', async ({ page, browser }) => {
  test.setTimeout(60_000)
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-mcp', 'E2E MCP')
  await ensureSemester(page, orgId)

  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `mcp-${unique()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test MCP')
  await prof.getByTestId('invite-name-last').fill('Connecteur')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()

  await prof.goto('/account')
  await expect(prof.getByTestId('account-mcp-empty-text')).toBeVisible()
  await expect(prof.getByTestId('account-mcp-empty-url')).toHaveValue(/\/mcp$/)
})
