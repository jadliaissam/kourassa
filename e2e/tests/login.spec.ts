import { expect, test } from '@playwright/test'

// The seeded platform admin (CapRover SEED_ADMIN_*), given to CI as secrets.
const email = process.env.E2E_ADMIN_EMAIL
const password = process.env.E2E_ADMIN_PASSWORD

test.beforeAll(() => {
  if (!process.env.PUBLIC_BASE_URL) throw new Error('set PUBLIC_BASE_URL to the deployed site')
  if (!email || !password) throw new Error('set E2E_ADMIN_EMAIL and E2E_ADMIN_PASSWORD to the seeded admin')
})

test('a wrong password is refused and the visitor stays on login', async ({ page }) => {
  await page.goto('/login')
  await page.getByTestId('login-email').fill(email!)
  await page.getByTestId('login-password').fill('not-the-password')
  await page.getByTestId('login-submit').click()

  await expect(page.getByTestId('login-error')).toBeVisible()
  await expect(page).toHaveURL(/\/login/)
})

test('the admin opens a guarded page, signs in, comes back to it, and signs out', async ({ page }) => {
  await page.goto('/admin?from=e2e')
  await expect(page).toHaveURL(/\/login\?returnTo=/)

  await page.getByTestId('login-email').fill(email!)
  await page.getByTestId('login-password').fill(password!)
  await page.getByTestId('login-submit').click()

  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  await expect(page).toHaveURL(/\/admin\?from=e2e$/)
  await page.getByTestId('admin-shell-topbar-user').click()
  await expect(page.getByTestId('admin-shell-topbar-user-email')).toHaveText(email!, { ignoreCase: true })
  await page.keyboard.press('Escape')

  // The session survives a reload (cookie), then logout ends it.
  await page.reload()
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  await page.getByTestId('admin-shell-topbar-user').click()
  await page.getByTestId('admin-shell-topbar-user-logout').click()
  await expect(page.getByTestId('login-form')).toBeVisible()

  await page.goto('/admin')
  await expect(page).toHaveURL(/\/login\?returnTo=/)
})
