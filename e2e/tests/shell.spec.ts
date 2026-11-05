import { expect, test } from '@playwright/test'

test.beforeAll(() => {
  if (!process.env.PUBLIC_BASE_URL) throw new Error('set PUBLIC_BASE_URL to the deployed site')
})

test('a visitor at / sees the landing page (M1-T25), and its login link opens the login page', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByTestId('landing-title')).toBeVisible()
  await expect(page.getByTestId('landing-contact-form')).toBeVisible()
  await page.getByTestId('landing-login').click()
  await expect(page).toHaveURL(/\/login$/)
  await expect(page.getByTestId('login-form')).toBeVisible()
})

test('the login page shows the deployed web and API revisions', async ({ page }) => {
  await page.goto('/login')

  await expect(page.getByTestId('login-form')).toBeVisible()
  const web = page.getByTestId('login-revision-web')
  await expect(web).toHaveText(/^[0-9a-f]{7,40}$/)
  await expect(page.getByTestId('login-revision-api')).toHaveText(/^[0-9a-f]{7,40}$/)

  const expected = process.env.EXPECTED_REVISION
  if (expected) {
    await expect(web).toHaveText(expected)
    await expect(page.getByTestId('login-revision-api')).toHaveText(expected)
  }
})

test('the language toggle switches the login page to Arabic (rtl) and back, and survives a reload', async ({ page }) => {
  await page.goto('/login')
  const html = page.locator('html')
  await expect(page.getByTestId('login-form')).toBeVisible()

  await page.getByTestId('login-prefs-language-ar').click()
  await expect(html).toHaveAttribute('lang', 'ar')
  await expect(html).toHaveAttribute('dir', 'rtl')
  await expect(page.getByTestId('login-prefs-language-ar')).toHaveAttribute('aria-pressed', 'true')

  // The choice is a cookie: a reload keeps it, and lang/dir are set before first paint.
  await page.reload()
  await expect(html).toHaveAttribute('dir', 'rtl')
  await expect(page.getByTestId('login-prefs-language-ar')).toHaveAttribute('aria-pressed', 'true')

  await page.getByTestId('login-prefs-language-fr').click()
  await expect(html).toHaveAttribute('lang', 'fr')
  await expect(html).toHaveAttribute('dir', 'ltr')
})
