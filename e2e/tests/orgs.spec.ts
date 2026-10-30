import { expect, test, type Page } from '@playwright/test'

// The seeded platform admin (CapRover SEED_ADMIN_*), given to CI as secrets.
const email = process.env.E2E_ADMIN_EMAIL
const password = process.env.E2E_ADMIN_PASSWORD

// One fixed org, reused by every run (after each deploy and nightly), so the
// production list does not fill up with test orgs. It is left active.
const SLUG = 'e2e-org'

test.beforeAll(() => {
  if (!process.env.PUBLIC_BASE_URL) throw new Error('set PUBLIC_BASE_URL to the deployed site')
  if (!email || !password) throw new Error('set E2E_ADMIN_EMAIL and E2E_ADMIN_PASSWORD to the seeded admin')
})

async function signIn(page: Page, returnTo: string) {
  await page.goto(`/login?returnTo=${encodeURIComponent(returnTo)}`)
  await page.getByTestId('login-email').fill(email!)
  await page.getByTestId('login-password').fill(password!)
  await page.getByTestId('login-submit').click()
}

test('the admin creates (or reopens) an org, edits it, archives and restores it', async ({ page }) => {
  await signIn(page, '/admin/orgs?status=all')
  await expect(page.getByTestId('orgs-header')).toBeVisible()
  await expect(page.getByTestId('orgs-loading')).toHaveCount(0)

  if ((await page.getByTestId(`orgs-link-${SLUG}`).count()) === 0) {
    await page.getByTestId('orgs-new').click()
    await page.getByTestId('org-create-name').fill('E2E Org')
    await page.getByTestId('org-create-slug').fill(SLUG)
    await page.getByTestId('org-create-submit').click()
  } else {
    await page.getByTestId(`orgs-link-${SLUG}`).click()
  }
  await expect(page.getByTestId('org-form')).toBeVisible()

  // A previous run may have stopped while it was archived.
  if (await page.getByTestId('org-unarchive').isVisible()) {
    await page.getByTestId('org-unarchive').click()
    await expect(page.getByTestId('org-archive')).toBeVisible()
  }

  const name = `E2E Org ${Date.now()}`
  await page.getByTestId('org-name').fill(name)
  await page.getByTestId('org-upload-types').fill('pdf, docx')
  await page.getByTestId('org-save').click()
  await expect(page.getByTestId('org-header-title')).toHaveText(name)
  await expect(page.getByTestId('org-save')).toBeDisabled()

  // The change is stored: a reload shows it.
  await page.reload()
  await expect(page.getByTestId('org-name')).toHaveValue(name)
  await expect(page.getByTestId('org-upload-types')).toHaveValue('pdf, docx')

  await page.getByTestId('org-archive').click()
  await page.getByTestId('org-archive-confirm-submit').click()
  await expect(page.getByTestId('org-badge-archived')).toBeVisible()
  await page.getByTestId('org-unarchive').click()
  await expect(page.getByTestId('org-archive')).toBeVisible()

  await page.getByTestId('org-back').click()
  await expect(page.getByTestId(`orgs-link-${SLUG}`)).toHaveText(name)
})
