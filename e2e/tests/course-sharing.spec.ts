import { expect, test, type Browser } from '@playwright/test'
import { ensureOrg, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

async function professor(browser: Browser, admin: Parameters<typeof invite>[0], orgId: string, email: string, name: string) {
  const page = await (await browser.newContext()).newPage()
  await page.goto(`/invite#${await invite(admin, orgId, email)}`)
  await page.getByTestId('invite-name-first').fill(name.split(' ').slice(0, -1).join(' ') || name)
  await page.getByTestId('invite-name-last').fill(name.split(' ').slice(-1)[0]!)
  await page.getByTestId('invite-password').fill('e2e-prof-password')
  await page.getByTestId('invite-submit').click()
  await expect(page.getByTestId('classes-empty')).toBeVisible()
  return page
}

// M10-T04c1: a professor shares a course with a colleague of the same org;
// the colleague finds it under "Partagés avec moi" and reads it; ending the
// share removes it. Two professors are created through invites: mail catcher.
test('a professor shares a course with a colleague, then ends the share', async ({ page, browser }) => {
  test.skip(!mailDir, 'needs E2E_MAIL_DIR (API with MAILER=dir) to create the professors')
  test.setTimeout(90_000)

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-sharing', 'E2E Sharing')
  const stamp = Date.now()
  const colleagueEmail = `share-b-${stamp}@e2e.test`
  const owner = await professor(browser, page, orgId, `share-a-${stamp}@e2e.test`, 'Owner Prof')
  const colleague = await professor(browser, page, orgId, colleagueEmail, 'Colleague Prof')

  await owner.goto(`/workspace/${orgId}/courses`)
  await owner.getByTestId('courses-new').click()
  await owner.getByTestId('course-new-title').fill('Cours partagé')
  await owner.getByTestId('course-create-submit').click()
  await owner.locator('[data-testid^="courses-link-"]', { hasText: 'Cours partagé' }).click()
  await owner.getByTestId('outline-add-section').click()
  await owner.getByTestId('outline-add-section-title').fill('Chapitre partagé')
  await owner.getByTestId('outline-add-section-submit').click()
  await expect(owner.locator('[data-testid^="outline-item-"][data-testid$="-title"]')).toHaveText('Chapitre partagé')

  await owner.getByTestId('course-share').click()
  await owner.getByTestId('share-email').fill('nobody-here@e2e.test')
  await owner.getByTestId('share-find').click()
  await expect(owner.getByTestId('share-not-found')).toBeVisible()
  await owner.getByTestId('share-email').fill(colleagueEmail)
  await owner.getByTestId('share-find').click()
  await expect(owner.getByTestId('share-found')).toContainText('Colleague Prof')
  await owner.getByTestId('share-role').selectOption('read')
  await owner.getByTestId('share-add').click()
  await expect(owner.locator('[data-testid^="share-row-"][data-testid$="-name"]')).toHaveText('Colleague Prof')

  await colleague.goto(`/workspace/${orgId}/courses`)
  await colleague.getByTestId('courses-lists-tab-shared').click()
  const link = colleague.locator('[data-testid^="courses-shared-link-"]', { hasText: 'Cours partagé' })
  await expect(link).toBeVisible()
  await link.click()
  await expect(colleague.getByTestId('course-shared-by')).toContainText('Owner Prof')
  await colleague.getByTestId('course-info-open').click()
  await expect(colleague.getByTestId('course-title')).toHaveAttribute('readonly', '')
  await colleague.getByTestId('course-info-close').click()
  await expect(colleague.getByTestId('course-share')).toHaveCount(0)
  // The role's limits: the outline and the bank offer no write controls.
  await expect(colleague.locator('[data-testid^="outline-item-"][data-testid$="-title"]')).toHaveText('Chapitre partagé')
  await expect(colleague.getByTestId('outline-add-section')).toHaveCount(0)
  await expect(colleague.getByTestId('outline-copy')).toHaveCount(0)

  // Raised to `copy`: the colleague copies the section into a course of their own.
  await owner.locator('[data-testid^="share-row-"][data-testid$="-role"]').selectOption('copy')
  await expect(owner.getByText('modifié')).toBeVisible()
  await colleague.goto(`/workspace/${orgId}/courses`)
  await colleague.getByTestId('courses-new').click()
  await colleague.getByTestId('course-new-title').fill('Mon cours')
  await colleague.getByTestId('course-create-submit').click()
  await colleague.locator('[data-testid^="courses-link-"]', { hasText: 'Mon cours' }).click()
  await colleague.getByTestId('outline-copy').click()
  await colleague.getByTestId('copy-sections-source').selectOption({ label: 'Cours partagé — Owner Prof' })
  await colleague.locator('input[data-testid^="copy-sections-section-"]').first().check()
  await colleague.getByTestId('copy-sections-submit').click()
  await expect(colleague.locator('[data-testid^="outline-item-"][data-testid$="-title"]')).toHaveText('Chapitre partagé')

  // Ending the share: the colleague's list is empty at once.
  await owner.locator('[data-testid^="share-row-"][data-testid$="-remove"]').click()
  await expect(owner.getByTestId('share-empty')).toBeVisible()
  await colleague.goto(`/workspace/${orgId}/courses`)
  await colleague.getByTestId('courses-lists-tab-shared').click()
  await expect(colleague.getByTestId('courses-shared-empty')).toBeVisible()
})
