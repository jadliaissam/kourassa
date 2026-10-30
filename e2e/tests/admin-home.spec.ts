import { expect, test } from '@playwright/test'
import { requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The admin home (M0-T23) renders on the deployed site. Its live refresh
// after an invite is accepted is checked in invite-accept.spec.ts (it needs
// the mail catcher).
test('the admin home shows health, onboarding, activity and recent audit', async ({ page }) => {
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-body')).toBeVisible()
  for (const id of ['orgs', 'professors', 'seen', 'accepted']) {
    await expect(page.getByTestId(`admin-home-stat-${id}-value`)).toHaveText(/^\d/)
  }
  await expect(page.getByTestId('admin-home-db-value')).not.toBeEmpty()
  // This page holds a socket itself: at least one connection.
  await expect(page.getByTestId('admin-home-ws-value')).toHaveText(/^[1-9]/)
  await expect(page.getByTestId('admin-home-revision-api')).not.toHaveText(/^(…)?$/)
  await expect(page.getByTestId('admin-home-onboarding')).toBeVisible()
  await expect(page.getByTestId('admin-home-audit')).toBeVisible()
})
