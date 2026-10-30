import { expect, test } from '@playwright/test'
import { requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The orgs journey edits e2e-org on every run, so org actions are in the log.
test('the admin reads org actions in the audit log', async ({ page }) => {
  await signIn(page, '/admin/audit')
  await expect(page.getByTestId('audit-header')).toBeVisible()
  await page.getByTestId('audit-action').selectOption('org.')
  await page.getByTestId('audit-apply').click()
  await expect(page.getByTestId('audit-table')).toBeVisible()
  await expect(page.locator('[data-testid^="audit-row-action-"]').first()).toHaveText(/^org\./)
})
