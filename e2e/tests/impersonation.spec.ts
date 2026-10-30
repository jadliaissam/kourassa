import { expect, test } from '@playwright/test'
import { adminPassword, ensureOrg, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

test('the admin impersonates a professor read-only, under the banner, and stops', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professor')

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-impersonate', 'E2E Impersonate')
  const email = `imp-${Date.now()}@e2e.test`

  // A professor of the org, created through an invite in a separate browser.
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, email)}`)
  await prof.getByTestId('invite-name').fill('E2E Impersonated')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-confirm').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-empty')).toBeVisible()

  const list = await page.request.get(`/app/admin/professors?q=${encodeURIComponent(email)}`)
  const professorId = ((await list.json()) as { professors: { id: string }[] }).professors[0]!.id

  // Start: a reason and the admin's password.
  await page.goto(`/admin/professors/${professorId}`)
  await page.getByTestId(`professor-impersonate-${orgId}`).click()
  await page.getByTestId('impersonate-reason').fill('E2E support check')
  await page.getByTestId('impersonate-password').fill(adminPassword!)
  await page.getByTestId('impersonate-submit').click()
  await expect(page).toHaveURL(new RegExp(`/workspace/${orgId}$`))
  await expect(page.getByTestId('impersonation-banner')).toBeVisible()
  await expect(page.getByTestId('impersonation-banner-name')).toHaveText('E2E Impersonated')
  await expect(page.getByTestId('classes-header-description')).toHaveText('E2E Impersonate')

  // Every write is refused while impersonating.
  const write = await page.request.post('/app/me/active-org', { data: { org_id: orgId } })
  expect(write.status()).toBe(403)
  expect(((await write.json()) as { error: { code: string } }).error.code).toBe('read_only_impersonation')

  // Stop: back on the professor's page as the admin.
  await page.getByTestId('impersonation-banner-stop').click()
  await expect(page).toHaveURL(new RegExp(`/admin/professors/${professorId}$`))
  await expect(page.getByTestId('impersonation-banner')).toHaveCount(0)
  await expect(page.getByTestId('professor-header-title')).toHaveText('E2E Impersonated')

  // Start and stop are in the audit log.
  const audit = await page.request.get(`/app/admin/audit?action=impersonation.&org=${orgId}`)
  const actions = ((await audit.json()) as { entries: { action: string; target_id: string }[] }).entries
    .filter((e) => e.target_id === professorId)
    .map((e) => e.action)
  expect(actions).toEqual(['impersonation.stopped', 'impersonation.started'])
})
