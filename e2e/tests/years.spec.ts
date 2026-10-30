import { expect, test, type Page } from '@playwright/test'
import { ensureOrg, requireAdminEnv, signIn } from './helpers'

// A fixed org of its own (the orgs journey archives e2e-org meanwhile). The
// journey removes what it creates, and first clears what a stopped run left.
const SLUG = 'e2e-years'
const LABEL = 'E2E 2098-2099'

test.beforeAll(requireAdminEnv)

async function clearLeftovers(page: Page, orgId: string) {
  const res = await page.request.get(`/app/admin/orgs/${orgId}/years`)
  expect(res.ok()).toBeTruthy()
  const { years } = (await res.json()) as { years: { id: string; label: string; semesters: { id: string }[] }[] }
  for (const y of years.filter((y) => y.label.startsWith('E2E'))) {
    for (const s of y.semesters) await page.request.delete(`/app/admin/orgs/${orgId}/years/${y.id}/semesters/${s.id}`)
    expect((await page.request.delete(`/app/admin/orgs/${orgId}/years/${y.id}`)).status()).toBe(204)
  }
}

async function fill(page: Page, prefix: string, label: string, starts: string, ends: string) {
  await page.getByTestId(`${prefix}-label`).fill(label)
  await page.getByTestId(`${prefix}-starts`).fill(starts)
  await page.getByTestId(`${prefix}-ends`).fill(ends)
}

test('the admin manages an academic year and its semesters; overlaps are refused', async ({ page }) => {
  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, SLUG, 'E2E Years')
  await clearLeftovers(page, orgId)

  await page.goto(`/admin/orgs/${orgId}/years`)
  await page.getByTestId('years-new').click()
  await fill(page, 'year-create', LABEL, '2098-09-01', '2099-08-31')
  await page.getByTestId('year-create-submit').click()
  // Create → the list.
  const link = page.getByRole('link', { name: LABEL })
  await expect(link).toBeVisible()
  await expect(page).toHaveURL(new RegExp(`/admin/orgs/${orgId}/years$`))

  // An overlapping year is refused under the dates.
  await page.getByTestId('years-new').click()
  await fill(page, 'year-create', 'E2E clash', '2099-08-31', '2100-06-30')
  await page.getByTestId('year-create-submit').click()
  await expect(page.getByTestId('year-create-ends-error')).toBeVisible()
  await page.getByTestId('year-create-cancel').click()

  await link.click()
  await expect(page.getByTestId('year-form')).toBeVisible()
  await page.getByTestId('semesters-new').click()
  await fill(page, 'semester-create', 'E2E S1', '2098-09-15', '2099-01-31')
  await page.getByTestId('semester-create-submit').click()
  const semLink = page.getByRole('link', { name: 'E2E S1' })
  await expect(semLink).toBeVisible()

  // A semester outside the year is refused.
  await page.getByTestId('semesters-new').click()
  await fill(page, 'semester-create', 'E2E S9', '2099-07-01', '2099-09-30')
  await page.getByTestId('semester-create-submit').click()
  await expect(page.getByTestId('semester-create-ends-error')).toBeVisible()
  await page.getByTestId('semester-create-cancel').click()

  // Edit → stays on the semester; delete → back to the year.
  await semLink.click()
  await page.getByTestId('semester-label').fill('E2E Semestre 1')
  await page.getByTestId('semester-save').click()
  await expect(page.getByTestId('semester-header-title')).toHaveText('E2E Semestre 1')
  await page.reload()
  await expect(page.getByTestId('semester-label')).toHaveValue('E2E Semestre 1')
  await page.getByTestId('semester-delete').click()
  await page.getByTestId('semester-delete-confirm-submit').click()
  await expect(page.getByTestId('semesters-empty')).toBeVisible()

  // Delete the year → back to the list.
  await page.getByTestId('year-delete').click()
  await page.getByTestId('year-delete-confirm-submit').click()
  await expect(page).toHaveURL(new RegExp(`/admin/orgs/${orgId}/years$`))
  await expect(page.getByRole('link', { name: LABEL })).toHaveCount(0)
})
