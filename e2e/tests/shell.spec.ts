import { expect, test } from '@playwright/test'

test.beforeAll(() => {
  if (!process.env.PUBLIC_BASE_URL) throw new Error('set PUBLIC_BASE_URL to the deployed site')
})

test('the shell page shows the deployed web and API revisions', async ({ page }) => {
  await page.goto('/')

  await expect(page.getByTestId('shell-page')).toBeVisible()
  const web = page.getByTestId('shell-revision-web')
  await expect(web).toHaveText(/^[0-9a-f]{7,40}$/)
  await expect(page.getByTestId('shell-revision-api')).toHaveText(/^[0-9a-f]{7,40}$/)

  const expected = process.env.EXPECTED_REVISION
  if (expected) {
    await expect(web).toHaveText(expected)
    await expect(page.getByTestId('shell-revision-api')).toHaveText(expected)
  }
})

test('the language toggle switches the shell to Arabic (rtl) and back, and survives a reload', async ({ page }) => {
  await page.goto('/')
  const html = page.locator('html')
  await expect(page.getByTestId('shell-page')).toBeVisible()

  await page.getByTestId('shell-language-ar').click()
  await expect(html).toHaveAttribute('lang', 'ar')
  await expect(html).toHaveAttribute('dir', 'rtl')
  await expect(page.getByTestId('shell-language-ar')).toHaveAttribute('aria-pressed', 'true')

  // The choice is a cookie: a reload keeps it, and lang/dir are set before first paint.
  await page.reload()
  await expect(html).toHaveAttribute('dir', 'rtl')
  await expect(page.getByTestId('shell-language-ar')).toHaveAttribute('aria-pressed', 'true')

  await page.getByTestId('shell-language-fr').click()
  await expect(html).toHaveAttribute('lang', 'fr')
  await expect(html).toHaveAttribute('dir', 'ltr')
})
