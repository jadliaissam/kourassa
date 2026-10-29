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
