import { expect, test } from '@playwright/test'
import { ensureOrg, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

test('a professor accepts an invite, joins a second org and switches between them', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir)')

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-body')).toBeVisible()
  const accepted = Number(await page.getByTestId('admin-home-stat-accepted-value').textContent())
  const orgA = await ensureOrg(page, 'e2e-invite-a', 'E2E Invite A')
  const orgB = await ensureOrg(page, 'e2e-invite-b', 'E2E Invite B')
  const email = `prof-${Date.now()}@e2e.test`

  // A new professor, in a separate browser (no admin session).
  const prof = await (await browser.newContext()).newPage()
  const firstToken = await invite(page, orgA, email)
  await prof.goto(`/invite#${firstToken}`)
  await expect(prof.getByTestId('invite-intro')).toContainText('E2E Invite A')
  await prof.getByTestId('invite-name-first').fill('Test')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-empty')).toBeVisible()
  await expect(prof).toHaveURL(new RegExp(`/workspace/${orgA}$`))
  // One org: its name is a plain label, not a menu.
  await expect(prof.getByTestId('prof-shell-topbar-org')).toHaveCount(0)
  await expect(prof.getByTestId('prof-shell-topbar-org-label')).toBeVisible()

  // The admin home, left open, counts the acceptance live (admin.home_changed
  // on the admin's socket; no reload).
  // At least this acceptance: other journeys may accept invites meanwhile.
  await expect.poll(async () => Number(await page.getByTestId('admin-home-stat-accepted-value').textContent())).toBeGreaterThan(accepted)

  // A second org: the existing professor joins without a password and sees the switcher.
  await prof.goto(`/invite#${await invite(page, orgB, email)}`)
  await expect(prof.getByTestId('invite-existing')).toBeVisible()
  await prof.getByTestId('invite-submit').click()
  await expect(prof).toHaveURL(new RegExp(`/workspace/${orgB}$`))
  const switcher = prof.getByTestId('prof-shell-topbar-org')
  await expect(switcher).toBeVisible()
  await switcher.click()
  await prof.getByTestId(`prof-shell-topbar-org-option-${orgA}`).click()
  await expect(prof).toHaveURL(new RegExp(`/workspace/${orgA}$`))
  await expect(prof.getByTestId('classes-header-description')).toHaveText('E2E Invite A')

  // The first link, once used, no longer works.
  await prof.goto(`/invite#${firstToken}`)
  await expect(prof.getByTestId('invite-error')).toContainText('déjà été acceptée')
})
