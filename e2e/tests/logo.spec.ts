import { expect, test } from '@playwright/test'
import { ensureOrg, requireAdminEnv, signIn } from './helpers'

// The org logo (M0-T21) on the fixed e2e org: upload straight to the bucket,
// display through GET /app/files/{id} (a redirect to a presigned URL), remove.
// Skipped while the deployed API has no file storage (503
// files_not_configured: R2 credentials not set yet, gate G6).
const SLUG = 'e2e-org'

// A 1x1 transparent PNG.
const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==', 'base64')

test.beforeAll(requireAdminEnv)

test('the admin uploads an org logo, sees it, and removes it', async ({ page }) => {
  await signIn(page, '/admin/orgs')
  await expect(page.getByTestId('orgs-header')).toBeVisible()
  const id = await ensureOrg(page, SLUG, 'E2E Org')
  await page.goto(`/admin/orgs/${id}`)
  await expect(page.getByTestId('org-logo')).toBeVisible()

  const signed = page.waitForResponse((r) => r.request().method() === 'POST' && new URL(r.url()).pathname === '/app/files')
  await page.getByTestId('org-logo-input').setInputFiles({ name: 'e2e-logo.png', mimeType: 'image/png', buffer: PNG })
  const res = await signed
  test.skip(res.status() === 503, 'file storage is not configured on this deployment (gate G6)')
  expect(res.status()).toBe(201)

  // Shown from the bucket: the image actually loaded (CSP img-src, the
  // redirect and the presigned GET all worked).
  const img = page.getByTestId('org-logo-image')
  await expect(img).toBeVisible()
  await expect.poll(() => img.evaluate((el: HTMLImageElement) => el.complete && el.naturalWidth)).toBe(1)

  // Still there after a reload.
  await page.reload()
  await expect(page.getByTestId('org-logo-image')).toBeVisible()

  await page.getByTestId('org-logo-remove').click()
  await expect(page.getByTestId('org-logo-placeholder')).toBeVisible()
})
