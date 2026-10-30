import { expect, type Page } from '@playwright/test'

// The seeded platform admin (CapRover SEED_ADMIN_*), given to CI as secrets.
export const adminEmail = process.env.E2E_ADMIN_EMAIL
export const adminPassword = process.env.E2E_ADMIN_PASSWORD

export function requireAdminEnv() {
  if (!process.env.PUBLIC_BASE_URL) throw new Error('set PUBLIC_BASE_URL to the deployed site')
  if (!adminEmail || !adminPassword) throw new Error('set E2E_ADMIN_EMAIL and E2E_ADMIN_PASSWORD to the seeded admin')
}

export async function signIn(page: Page, returnTo: string) {
  await page.goto(`/login?returnTo=${encodeURIComponent(returnTo)}`)
  await page.getByTestId('login-email').fill(adminEmail!)
  await page.getByTestId('login-password').fill(adminPassword!)
  await page.getByTestId('login-submit').click()
}

/** The org's id, found through the API across every page of the list (null if absent). */
export async function findOrgId(page: Page, slug: string): Promise<string | null> {
  let cursor = ''
  for (let i = 0; i < 100; i++) {
    const res = await page.request.get(`/app/admin/orgs?status=all${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`)
    expect(res.ok()).toBeTruthy()
    const body = (await res.json()) as { orgs: { id: string; slug: string }[]; next: string }
    const found = body.orgs.find((o) => o.slug === slug)
    if (found) return found.id
    if (!body.next) return null
    cursor = body.next
  }
  throw new Error('orgs list does not end')
}

/** The id of the fixed test org `slug`, created through the API when missing. */
export async function ensureOrg(page: Page, slug: string, name: string): Promise<string> {
  const id = await findOrgId(page, slug)
  if (id) return id
  const res = await page.request.post('/app/admin/orgs', { data: { name, slug } })
  // Two runs at once (a deploy during the nightly run) may both create it.
  if (res.status() === 409) {
    const again = await findOrgId(page, slug)
    if (again) return again
  }
  expect(res.status()).toBe(201)
  return ((await res.json()) as { org: { id: string } }).org.id
}
