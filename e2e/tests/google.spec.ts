import { expect, test, type Page } from '@playwright/test'
import { ensureOrg, ensureSemester, invite, mailDir, requireAdminEnv, signIn } from './helpers'

test.beforeAll(requireAdminEnv)

// The fake provider (backend/cmd/fakegoogle), when the API runs against it
// (scripts/e2e-local.sh); a deployed site has none.
const fakeGoogle = process.env.E2E_GOOGLE_FAKE_URL

/** Consents at the fake provider's form, as this address. */
async function consent(page: Page, email: string, name: string) {
  await page.getByTestId('fake-google-email').fill(email)
  await page.getByTestId('fake-google-name').fill(name)
  await page.getByTestId('fake-google-submit').click()
}

test('a student signs up with Google from a join link and signs in with Google again', async ({ page, browser }) => {
  test.skip(!fakeGoogle || !mailDir, 'needs the fake Google provider and E2E_MAIL_DIR')

  await signIn(page, '/admin')
  await expect(page.getByTestId('admin-home-header')).toBeVisible()
  const orgId = await ensureOrg(page, 'e2e-google', 'E2E Google')
  await ensureSemester(page, orgId)
  const prof = await (await browser.newContext()).newPage()
  await prof.goto(`/invite#${await invite(page, orgId, `google-prof-${Date.now()}@e2e.test`)}`)
  await prof.getByTestId('invite-name-first').fill('Test Google')
  await prof.getByTestId('invite-name-last').fill('Prof')
  await prof.getByTestId('invite-password').fill('e2e-prof-password')
  await prof.getByTestId('invite-submit').click()
  await expect(prof.getByTestId('classes-to-courses')).toBeVisible()
  const course = (await (await prof.request.post('/app/courses', { data: { title: 'Algo', language: 'fr' } })).json()) as { course: { id: string } }
  const years = (await (await page.request.get(`/app/admin/orgs/${orgId}/years`)).json()) as { years: { semesters: { id: string }[] }[] }
  const res = await prof.request.post('/app/classes', { data: { title: 'L3 Google', course_id: course.course.id, semester_id: years.years[0]!.semesters[0]!.id } })
  expect(res.status()).toBe(201)
  const created = ((await res.json()) as { class: { id: string; join_code: string } }).class

  // A Gmail address: Google is authoritative for it, so no verification step.
  const email = `student-${Date.now()}@gmail.com`
  const student = await (await browser.newContext({ viewport: { width: 390, height: 844 } })).newPage()
  await student.goto(`/join?code=${created.join_code}`)
  await student.getByTestId('join-google').click()
  await consent(student, email, 'Amina Benali')
  await student.getByTestId('join-submit').click()
  await expect(student.getByTestId('join-status')).toBeVisible()

  // Signed out, then back in with Google: the same account, with its class.
  await student.request.post('/app/auth/logout')
  await student.goto('/login')
  await student.getByTestId('login-google').click()
  await consent(student, email, 'Amina Benali')
  await expect(student.getByTestId('home-header')).toBeVisible()
  await expect(student.getByTestId(`home-class-status-${created.id}`)).toBeVisible()
})
