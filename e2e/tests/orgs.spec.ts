import { expect, test } from '@playwright/test'
import { findOrgId, requireAdminEnv, signIn } from './helpers'

// One fixed org, reused by every run (after each deploy and nightly), so the
// production list does not fill up with test orgs. It is left active.
const SLUG = 'e2e-org'

test.beforeAll(requireAdminEnv)

test('the admin creates (or reopens) an org, edits it, archives and restores it', async ({ page }) => {
  await signIn(page, '/admin/orgs')
  await expect(page.getByTestId('orgs-header')).toBeVisible()

  // Looked up through the API, not the first page of the list, which stops
  // showing it once production has more orgs than one page.
  const id = await findOrgId(page, SLUG)
  if (id === null) {
    await page.getByTestId('orgs-new').click()
    await page.getByTestId('org-create-name').fill('E2E Org')
    await page.getByTestId('org-create-slug').fill(SLUG)
    await page.getByTestId('org-create-submit').click()
    // A creation returns to the list (the post-action navigation rule, M0-T11).
    await expect(page.getByTestId('orgs-header')).toBeVisible()
  }
  const orgId = id ?? (await findOrgId(page, SLUG))
  expect(orgId).not.toBeNull()
  await page.goto(`/admin/orgs/${orgId}`)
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
  await expect(page.getByTestId('orgs-header')).toBeVisible()
  expect(await findOrgId(page, SLUG)).not.toBeNull()
})
